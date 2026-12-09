// Package inference runs requests as tasks on the task manager, with the
// model each request names, and the engine which has it
package inference

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	model "github.com/mutablelogic/go-whisper/model"
	schema "github.com/mutablelogic/go-whisper/schema"
	task "github.com/mutablelogic/go-whisper/task"
	voice "github.com/mutablelogic/go-whisper/voice"
	attribute "go.opentelemetry.io/otel/attribute"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Manager runs requests as tasks, with the engines which have their models,
// which it loads, and keeps loaded until it's closed. Models are pulled into
// its cache.
type Manager struct {
	*opts
	tasks  *task.Manager
	models *model.Manager

	mu        sync.Mutex
	loaded    map[string]*loaded       // By engine and model id
	keepAlive map[string]time.Duration // How long models are kept loaded after they're used, by engine and model id
	deleting  map[string]bool          // Models which aren't loaded while they're deleted, by engine and model id
	closed    bool
	running   atomic.Bool // While Run runs
}

// loaded is a model which is loaded, or loading until ready is closed
type loaded struct {
	key       string // Its engine and model id
	ready     chan struct{}
	instance  gowhisper.Instance
	err       error
	loadedAt  time.Time // Set before ready is closed
	expiresAt time.Time // When it's kept loaded until, guarded by the manager's lock
	users     int       // How many use it, guarded by the manager's lock
}

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// New returns a manager of the engines set with WithEngine, whose models
// are cached in a directory, which is made when it isn't there, and whose
// tasks the task manager runs
func New(dir string, tasks *task.Manager, opt ...Opt) (*Manager, error) {
	if tasks == nil {
		return nil, httpresponse.ErrBadRequest.With("no task manager")
	}
	o, err := applyOpts(opt...)
	if err != nil {
		return nil, err
	}
	models, err := model.New(dir, model.WithTracer(o.tracer), model.WithClientOpts(o.clientOpts...))
	if err != nil {
		return nil, err
	}
	return &Manager{
		opts:      o,
		tasks:     tasks,
		models:    models,
		loaded:    make(map[string]*loaded),
		keepAlive: make(map[string]time.Duration),
		deleting:  make(map[string]bool),
	}, nil
}

// Tasks returns the task manager
func (m *Manager) Tasks() *task.Manager {
	return m.tasks
}

// Voices returns the stored voices, or nil when there are none
func (m *Manager) Voices() *voice.Manager {
	return m.voices
}

// Cache returns the manager of the models which are pulled
func (m *Manager) Cache() *model.Manager {
	return m.models
}

// Close unloads the models, after the tasks which use them finish. Then
// there are no more tasks.
func (m *Manager) Close() error {
	m.mu.Lock()
	m.closed = true
	all := m.loaded
	m.loaded = make(map[string]*loaded)
	m.mu.Unlock()

	var result error
	for _, l := range all {
		<-l.ready
		if l.instance != nil {
			result = errors.Join(result, l.instance.Close())
		}
	}
	return errors.Join(result, m.models.Close())
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Models returns the models of all the engines, in the engines' order
func (m *Manager) Models(ctx context.Context) (_ []schema.Model, err error) {
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "inference.Models")
	defer func() { endSpan(err) }()
	var result []schema.Model
	for _, engine := range m.engines {
		models, err := engine.Catalog(ctx)
		if err != nil {
			return nil, err
		}
		result = append(result, models...)
	}
	return result, nil
}

// Model returns a model, and its engine: the first which has it. Returns
// ErrNotFound when no engine has it.
func (m *Manager) Model(ctx context.Context, id string) (*schema.Model, gowhisper.Engine, error) {
	if id == "" {
		return nil, nil, httpresponse.ErrBadRequest.With("no model")
	}
	for _, engine := range m.engines {
		models, err := engine.Catalog(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, model := range models {
			if model.Id == id {
				return &model, engine, nil
			}
		}
	}
	return nil, nil, httpresponse.ErrNotFound.Withf("model %q", id)
}

// WithModel calls fn with the model, which is loaded when it isn't, once
// however many tasks want it, from the cache when it's pulled. Returns the
// error from loading it, or fn's.
func (m *Manager) WithModel(ctx context.Context, id string, fn func(gowhisper.Instance) error) error {
	l, err := m.instance(ctx, id)
	if err != nil {
		return err
	}
	defer m.release(l)
	return fn(l.instance)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// instance returns a model which is loaded, loading it when it isn't, from
// the cache when it's pulled, which is used until it's released, so it isn't
// unloaded when its keep-alive passes
func (m *Manager) instance(ctx context.Context, id string) (*loaded, error) {
	for {
		l, err := m.loadOnce(ctx, id)
		if err != nil {
			return nil, err
		}

		// It's used, unless it was unloaded while it loaded
		m.mu.Lock()
		current := m.loaded[l.key] == l
		if current {
			l.users++
		}
		m.mu.Unlock()
		if current {
			return l, nil
		}
	}
}

// release says a model is no longer used, and keeps it loaded for its
// keep-alive from now, when it has one
func (m *Manager) release(l *loaded) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l.users--
	if keepAlive := m.keepAlive[l.key]; keepAlive > 0 {
		l.expiresAt = time.Now().Add(keepAlive)
	}
}

// loadOnce returns a model which is loaded, loading it when it isn't
func (m *Manager) loadOnce(ctx context.Context, id string) (*loaded, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	catalog, engine, err := m.Model(ctx, id)
	if err != nil {
		return nil, err
	}
	key := engine.Name() + "/" + catalog.Id

	// Load it, unless it's loaded or loading
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, httpresponse.ErrConflict.With("manager is closed")
	}
	if m.deleting[key] {
		m.mu.Unlock()
		return nil, httpresponse.ErrConflict.Withf("model %q is being deleted", catalog.Id)
	}
	l, ok := m.loaded[key]
	if !ok {
		l = &loaded{key: key, ready: make(chan struct{})}
		m.loaded[key] = l
		m.mu.Unlock()
		if model, err := m.merge(ctx, catalog); err != nil {
			l.err = err
		} else {
			l.instance, l.err = m.load(ctx, engine, model)
		}
		if l.err != nil {
			m.mu.Lock()
			delete(m.loaded, key)
			m.mu.Unlock()
		} else {
			l.loadedAt = time.Now()
		}
		close(l.ready)
	} else {
		m.mu.Unlock()
	}

	// Wait for it to load
	select {
	case <-l.ready:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if l.err != nil {
		return nil, l.err
	}
	return l, nil
}

// load loads a model with its engine
func (m *Manager) load(ctx context.Context, engine gowhisper.Engine, model *schema.Model) (_ gowhisper.Instance, err error) {
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "inference.Load",
		attribute.String("arg.engine", engine.Name()),
		attribute.String("arg.model", model.Id),
	)
	defer func() { endSpan(err) }()
	return engine.Load(ctx, model)
}
