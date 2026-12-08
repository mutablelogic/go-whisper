// Package inference makes tasks of requests, which run on the model each
// request names, with the engine which has it
package inference

import (
	"context"
	"errors"
	"sync"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Manager makes tasks of requests, for the engines which have their models,
// which it loads, and keeps loaded until it's closed
type Manager struct {
	engines []gowhisper.Engine

	mu     sync.Mutex
	loaded map[string]*loaded // By engine and model id
	closed bool
}

// loaded is a model which is loaded, or loading until ready is closed
type loaded struct {
	ready    chan struct{}
	instance gowhisper.Instance
	err      error
}

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// New returns a manager of the engines. A model is run with the first engine
// which has it.
func New(engines ...gowhisper.Engine) (*Manager, error) {
	names := make(map[string]bool, len(engines))
	for _, engine := range engines {
		if engine == nil {
			return nil, httpresponse.ErrBadRequest.With("nil engine")
		} else if names[engine.Name()] {
			return nil, httpresponse.ErrBadRequest.Withf("engine %q is there twice", engine.Name())
		}
		names[engine.Name()] = true
	}
	return &Manager{engines: engines, loaded: make(map[string]*loaded)}, nil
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
	return result
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Models returns the models of all the engines, in the engines' order
func (m *Manager) Models(ctx context.Context) ([]schema.Model, error) {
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
// however many tasks want it. Returns the error from loading it, or fn's.
func (m *Manager) WithModel(ctx context.Context, id string, fn func(gowhisper.Instance) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	model, engine, err := m.Model(ctx, id)
	if err != nil {
		return err
	}
	key := engine.Name() + "/" + model.Id

	// Load it, unless it's loaded or loading
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return httpresponse.ErrConflict.With("manager is closed")
	}
	l, ok := m.loaded[key]
	if !ok {
		l = &loaded{ready: make(chan struct{})}
		m.loaded[key] = l
		m.mu.Unlock()
		l.instance, l.err = engine.Load(ctx, model)
		if l.err != nil {
			m.mu.Lock()
			delete(m.loaded, key)
			m.mu.Unlock()
		}
		close(l.ready)
	} else {
		m.mu.Unlock()
	}

	// Wait for it to load
	select {
	case <-l.ready:
	case <-ctx.Done():
		return ctx.Err()
	}
	if l.err != nil {
		return l.err
	}
	return fn(l.instance)
}
