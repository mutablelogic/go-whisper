package task

import (
	"context"
	"log/slog"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Run runs until the context is cancelled, when it returns nil. It's where
// the records of tasks which finished long ago will be deleted, which are
// logged with the logger, or aren't when it's nil. Returns ErrConflict when
// it's running already.
func (m *Manager) Run(ctx context.Context, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if !m.loop.CompareAndSwap(false, true) {
		return httpresponse.ErrConflict.With("task manager is running already")
	}
	defer m.loop.Store(false)
	<-ctx.Done()
	return nil
}

// Running returns true while Run runs, once it's started, and until it
// stops
func (m *Manager) Running() bool {
	return m.loop.Load()
}
