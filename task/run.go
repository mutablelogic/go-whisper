package task

import (
	"context"
	"errors"
	"log/slog"
	"time"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// expireInterval is the longest time between deleting the records of tasks
// which finished more than the retention ago
const expireInterval = time.Minute

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Run runs until the context is cancelled, when it cancels the running
// tasks, waits for them to finish, and returns nil: then no more tasks are
// added. With a retention, it deletes the records of tasks which finished
// longer ago than that, when it starts and then every minute, or more often
// when the retention is shorter. Deletes are logged with the logger, or
// aren't when it's nil. Returns ErrConflict when it's running already, or
// it has stopped.
func (m *Manager) Run(ctx context.Context, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if !m.loop.CompareAndSwap(false, true) {
		return httpresponse.ErrConflict.With("task manager is running already")
	}
	defer m.loop.Store(false)
	m.mu.Lock()
	closed := m.closed
	m.mu.Unlock()
	if closed {
		return httpresponse.ErrConflict.With("task manager has stopped")
	}

	// Delete old records now, and then on each tick
	var tick <-chan time.Time
	if m.retention > 0 {
		m.expire(ctx, logger)
		ticker := time.NewTicker(min(m.retention, expireInterval))
		defer ticker.Stop()
		tick = ticker.C
	}
	for {
		select {
		case <-ctx.Done():
			m.close()
			return nil
		case <-tick:
			m.expire(ctx, logger)
		}
	}
}

// Running returns true while Run runs, once it's started, and until it
// stops
func (m *Manager) Running() bool {
	return m.loop.Load()
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// expire deletes the records of tasks which finished longer ago than the
// retention. An error is logged, and the rest are still deleted.
func (m *Manager) expire(ctx context.Context, logger *slog.Logger) {
	before := time.Now().Add(-m.retention)
	for _, state := range []schema.State{schema.StateDone, schema.StateError, schema.StateCancelled} {
		list, err := m.store.ListTasks(ctx, schema.TaskListRequest{State: state})
		if err != nil {
			if ctx.Err() == nil {
				logger.ErrorContext(ctx, "can't list tasks", "state", state, "error", err)
			}
			continue
		}
		for _, t := range list.Body {
			if t.FinishedAt.IsZero() || t.FinishedAt.After(before) {
				continue
			}
			switch _, err := m.Delete(ctx, t.Id); {
			case err == nil:
				logger.DebugContext(ctx, "task deleted", "id", t.Id, "kind", t.Kind, "state", t.State, "finished_at", t.FinishedAt)
			case errors.Is(err, httpresponse.ErrNotFound):
				// Deleted elsewhere
			case ctx.Err() == nil:
				logger.ErrorContext(ctx, "can't delete task", "id", t.Id, "error", err)
			}
		}
	}
}
