// Package model caches models on disk
package model

import (
	"os"
	"path/filepath"
	"sync"

	// Packages
	client "github.com/mutablelogic/go-client"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Manager caches models in a directory, each in its own folder with a
// manifest of its files
type Manager struct {
	*opts
	dir    string
	client *client.Client // Pulls files

	mu      sync.Mutex
	pulling map[string]chan struct{} // Locks each model's folder
}

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// New returns a manager of the models cached in a directory, which is made
// when it isn't there
func New(dir string, opt ...Opt) (*Manager, error) {
	if dir == "" {
		return nil, httpresponse.ErrBadRequest.With("no directory")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	o, err := applyOpts(opt...)
	if err != nil {
		return nil, err
	}

	// The client pulls from Hugging Face, unless its options say otherwise
	clientOpts := []client.ClientOpt{client.OptEndpoint(defaultEndpoint)}
	if o.tracer != nil {
		clientOpts = append(clientOpts, client.OptTracer(o.tracer))
	}
	c, err := client.New(append(clientOpts, o.clientOpts...)...)
	if err != nil {
		return nil, err
	}
	return &Manager{
		opts:    o,
		dir:     dir,
		client:  c,
		pulling: make(map[string]chan struct{}),
	}, nil
}

// Close releases the manager's resources
func (m *Manager) Close() error {
	return nil
}
