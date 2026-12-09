package inference

import (
	"context"
	"errors"
	"time"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	gowhisper "github.com/mutablelogic/go-whisper"
	model "github.com/mutablelogic/go-whisper/model"
	schema "github.com/mutablelogic/go-whisper/schema"
	attribute "go.opentelemetry.io/otel/attribute"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// entry is a model, and the engine whose catalog has it, which is nil when
// it's only in the cache
type entry struct {
	model  *schema.Model
	engine gowhisper.Engine
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// PullModel pulls a model in an engine's catalog into the cache, unless it's
// there already, calling fn, when it isn't nil, with the progress. When
// keepAlive is more than zero, it's loaded, and kept loaded for that long
// from now, and from each time a task uses it. Returns ErrNotFound when no
// engine has the model.
func (m *Manager) PullModel(ctx context.Context, id string, keepAlive time.Duration, fn model.ProgressFn) (_ *schema.ModelWithStatus, err error) {
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "inference.PullModel",
		attribute.String("arg.id", id),
		attribute.String("arg.keep_alive", keepAlive.String()),
	)
	defer func() { endSpan(err) }()

	catalog, engine, err := m.Model(ctx, id)
	if err != nil {
		return nil, err
	}
	if _, err := m.models.PullModel(ctx, catalog, fn); err != nil {
		return nil, err
	}
	if keepAlive > 0 {
		m.mu.Lock()
		m.keepAlive[engine.Name()+"/"+id] = keepAlive
		m.mu.Unlock()
		l, err := m.instance(ctx, id)
		if err != nil {
			return nil, err
		}
		m.release(l)
	}
	model, err := m.merge(ctx, catalog)
	if err != nil {
		return nil, err
	}
	return m.status(entry{model, engine}), nil
}

// GetModel returns a model in an engine's catalog, with where it is in the
// cache when it's pulled, or a model which is only in the cache, and whether
// it's loaded. Returns ErrNotFound when no engine has it, and it isn't pulled.
func (m *Manager) GetModel(ctx context.Context, id string) (_ *schema.ModelWithStatus, err error) {
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "inference.GetModel",
		attribute.String("arg.id", id),
	)
	defer func() { endSpan(err) }()

	catalog, engine, err := m.Model(ctx, id)
	if errors.Is(err, httpresponse.ErrNotFound) {
		cached, err := m.models.GetModel(ctx, id)
		if err != nil {
			return nil, err
		}
		return m.status(entry{cached, nil}), nil
	} else if err != nil {
		return nil, err
	}
	model, err := m.merge(ctx, catalog)
	if err != nil {
		return nil, err
	}
	return m.status(entry{model, engine}), nil
}

// ListModels returns the models in the engines' catalogs, in the engines'
// order, with where they are in the cache when they're pulled, then the
// models which are only in the cache, and whether each is loaded
func (m *Manager) ListModels(ctx context.Context, req schema.ModelListRequest) (_ *schema.ModelWithStatusList, err error) {
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "inference.ListModels",
		attribute.String("arg.req", types.Stringify(req)),
	)
	defer func() { endSpan(err) }()

	// The models in the cache, by id
	cached, err := m.models.ListModels(ctx, schema.ModelListRequest{})
	if err != nil {
		return nil, err
	}
	pulled := make(map[string]*schema.Model, len(cached.Body))
	for _, model := range cached.Body {
		if _, exists := pulled[model.Id]; !exists {
			pulled[model.Id] = model
		}
	}

	// The models in the catalogs, then those only in the cache
	var entries []entry
	for _, engine := range m.engines {
		models, err := engine.Catalog(ctx)
		if err != nil {
			return nil, err
		}
		for _, model := range models {
			if cached, exists := pulled[model.Id]; exists {
				model = merge(model, cached)
			}
			entries = append(entries, entry{&model, engine})
		}
	}
	listed := make(map[string]bool, len(entries))
	for _, e := range entries {
		listed[e.model.Id] = true
	}
	for _, model := range cached.Body {
		if !listed[model.Id] {
			entries = append(entries, entry{model, nil})
		}
	}

	// Filter and page them
	result := &schema.ModelWithStatusList{ModelListRequest: req, Body: []*schema.ModelWithStatus{}}
	for _, e := range entries {
		if !req.Match(e.model) {
			continue
		}
		if result.Count >= req.Offset && (req.Limit == nil || uint64(len(result.Body)) < *req.Limit) {
			result.Body = append(result.Body, m.status(e))
		}
		result.Count++
	}
	return result, nil
}

// DeleteModel unloads a model, and deletes it from the cache. Returns
// ErrNotFound when it isn't pulled, and ErrConflict when a task is using it.
func (m *Manager) DeleteModel(ctx context.Context, id string) (_ *schema.ModelWithStatus, err error) {
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "inference.DeleteModel",
		attribute.String("arg.id", id),
	)
	defer func() { endSpan(err) }()

	if _, err := m.models.GetModel(ctx, id); err != nil {
		return nil, err
	}
	if _, engine, err := m.Model(ctx, id); err == nil {
		done, err := m.unload(engine.Name() + "/" + id)
		if err != nil {
			return nil, err
		}
		defer done()
	} else if !errors.Is(err, httpresponse.ErrNotFound) {
		return nil, err
	}
	deleted, err := m.models.DeleteModel(ctx, id)
	if err != nil {
		return nil, err
	}
	return &schema.ModelWithStatus{Model: *deleted}, nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// merge returns a model in an engine's catalog, with where it is in the
// cache when it's pulled
func (m *Manager) merge(ctx context.Context, catalog *schema.Model) (*schema.Model, error) {
	cached, err := m.models.GetModel(ctx, catalog.Id)
	if errors.Is(err, httpresponse.ErrNotFound) {
		return catalog, nil
	} else if err != nil {
		return nil, err
	}
	model := merge(*catalog, cached)
	return &model, nil
}

// merge returns a model in a catalog, with its files, folder and when it was
// pulled from the cache
func merge(catalog schema.Model, cached *schema.Model) schema.Model {
	catalog.Files = cached.Files
	catalog.Path = cached.Path
	catalog.PulledAt = cached.PulledAt
	return catalog
}

// status returns a model, and whether it's loaded
func (m *Manager) status(e entry) *schema.ModelWithStatus {
	result := &schema.ModelWithStatus{Model: *e.model}
	if e.engine == nil {
		return result
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	l, exists := m.loaded[e.engine.Name()+"/"+e.model.Id]
	if !exists {
		return result
	}
	select {
	case <-l.ready:
		if l.err == nil {
			result.Loaded, result.LoadedAt, result.ExpiresAt = true, l.loadedAt, l.expiresAt
			// The loaded speaker's voices, rather than the catalog's
			if speaker, ok := l.instance.(gowhisper.Speaker); ok {
				result.Voices, result.Clones = speaker.Voices(), speaker.Clones()
			}
		}
	default:
	}
	return result
}

// unload unloads a model to delete it, when it's loaded, and returns the
// function to call once it's deleted: until then it isn't loaded again, and
// its keep-alive is forgotten. Returns ErrConflict when a task is using it,
// or it's being deleted.
func (m *Manager) unload(key string) (func(), error) {
	m.mu.Lock()
	l, exists := m.loaded[key]
	if exists && l.users > 0 {
		m.mu.Unlock()
		return nil, httpresponse.ErrConflict.Withf("model %q is in use", key)
	} else if m.deleting[key] {
		m.mu.Unlock()
		return nil, httpresponse.ErrConflict.Withf("model %q is being deleted", key)
	}
	delete(m.loaded, key)
	delete(m.keepAlive, key)
	m.deleting[key] = true
	m.mu.Unlock()
	done := func() {
		m.mu.Lock()
		delete(m.deleting, key)
		m.mu.Unlock()
	}
	if exists {
		if <-l.ready; l.instance != nil {
			if err := l.instance.Close(); err != nil {
				done()
				return nil, err
			}
		}
	}
	return done, nil
}
