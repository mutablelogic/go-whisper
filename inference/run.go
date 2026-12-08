package inference

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
)

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// UnloadInterval is how often Run unloads the models whose keep-alive has
// passed
const UnloadInterval = 10 * time.Second

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Run unloads the models whose keep-alive has passed since they were pulled
// or last used, and which no task is using, every UnloadInterval, until the context is cancelled, when it
// returns nil. A model without a keep-alive stays loaded until the manager
// is closed. The models unloaded, and errors, are logged with the logger, or
// aren't when it's nil. Returns ErrConflict when it's running already.
func (m *Manager) Run(ctx context.Context, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	if !m.running.CompareAndSwap(false, true) {
		return httpresponse.ErrConflict.With("inference is running already")
	}
	defer m.running.Store(false)
	unload := time.NewTicker(UnloadInterval)
	defer unload.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-unload.C:
			keys, err := m.unloadExpired(now)
			for _, key := range keys {
				logger.InfoContext(ctx, "unloaded model", "model", key)
			}
			if err != nil {
				logger.ErrorContext(ctx, "unloading models", "error", err.Error())
			}
		}
	}
}

// Running returns true while Run runs, once it's started, and until it
// stops
func (m *Manager) Running() bool {
	return m.running.Load()
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// unloadExpired unloads the models whose keep-alive passed before now, and
// which no task is using, and returns their engines and ids
func (m *Manager) unloadExpired(now time.Time) ([]string, error) {
	var expired []*loaded
	m.mu.Lock()
	for key, l := range m.loaded {
		select {
		case <-l.ready:
		default:
			continue
		}
		if l.err == nil && l.users == 0 && !l.expiresAt.IsZero() && now.After(l.expiresAt) {
			delete(m.loaded, key)
			expired = append(expired, l)
		}
	}
	m.mu.Unlock()

	var result error
	keys := make([]string, 0, len(expired))
	for _, l := range expired {
		result = errors.Join(result, l.instance.Close())
		keys = append(keys, l.key)
	}
	slices.Sort(keys)
	return keys, result
}
