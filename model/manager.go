// Package model caches models on disk
package model

import (
	"os"
	"path/filepath"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Manager caches models in a directory
type Manager struct {
	*opts
	dir string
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
	return &Manager{opts: o, dir: dir}, nil
}

// Close releases the manager's resources
func (m *Manager) Close() error {
	return nil
}
