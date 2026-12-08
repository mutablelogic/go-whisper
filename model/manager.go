// Package model caches models on disk
package model

import (
	"net/http"
	"os"
	"path/filepath"
	"sync"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Manager caches models in a directory, each in its own folder with a
// manifest of its files
type Manager struct {
	*opts
	dir      string
	endpoint string       // Where hf:// files are pulled from
	client   *http.Client // Pulls files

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
	return &Manager{
		opts:     o,
		dir:      dir,
		endpoint: defaultEndpoint,
		client:   http.DefaultClient,
		pulling:  make(map[string]chan struct{}),
	}, nil
}

// Close releases the manager's resources
func (m *Manager) Close() error {
	return nil
}
