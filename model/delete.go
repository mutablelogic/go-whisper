package model

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	schema "github.com/mutablelogic/go-whisper/schema"
	attribute "go.opentelemetry.io/otel/attribute"
)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// DeleteModel deletes a pulled model's folder, and its repository's and
// owner's folders when they're empty, and returns its manifest. A model
// whose first pull hasn't finished isn't pulled yet. Returns ErrNotFound
// when it isn't pulled, and ErrConflict when more than one repository has a
// model with the id.
func (m *Manager) DeleteModel(ctx context.Context, id string) (_ *schema.Model, err error) {
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "model.DeleteModel",
		attribute.String("arg.id", id),
	)
	defer func() { endSpan(err) }()

	manifest, err := m.find(ctx, id)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(m.dir, filepath.FromSlash(manifest.Path))
	unlock, err := m.lock(ctx, dir)
	if err != nil {
		return nil, err
	}
	defer unlock()

	// The model may have been deleted while waiting
	if _, err := os.Stat(filepath.Join(dir, manifestName)); errors.Is(err, os.ErrNotExist) {
		return nil, httpresponse.ErrNotFound.Withf("model %q", id)
	} else if err != nil {
		return nil, err
	}

	// Without its manifest, the model isn't pulled, whatever's left
	if err := os.Remove(filepath.Join(dir, manifestName)); err != nil {
		return nil, err
	}
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}

	// Remove the repository's and owner's folders when they're empty
	for parent := filepath.Dir(dir); parent != m.dir; parent = filepath.Dir(parent) {
		if os.Remove(parent) != nil {
			break
		}
	}
	return manifest, nil
}
