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

// GetModel returns the manifest of a model which is pulled, from its folder,
// owner/repo/id. Returns ErrNotFound when it isn't pulled, and ErrConflict
// when more than one repository has a model with the id.
func (m *Manager) GetModel(ctx context.Context, id string) (_ *schema.Model, err error) {
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "model.GetModel",
		attribute.String("arg.id", id),
	)
	defer func() { endSpan(err) }()
	return m.find(ctx, id)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// find returns the manifest of a model which is pulled, or ErrNotFound, or
// ErrConflict when more than one repository has a model with the id
func (m *Manager) find(ctx context.Context, id string) (*schema.Model, error) {
	if !validId(id) {
		return nil, httpresponse.ErrBadRequest.Withf("model id %q isn't a folder name", id)
	}
	var result *schema.Model
	owners, err := dirs(m.dir)
	if err != nil {
		return nil, err
	}
	for _, owner := range owners {
		repos, err := dirs(filepath.Join(m.dir, owner))
		if err != nil {
			return nil, err
		}
		for _, repo := range repos {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			manifest, err := m.readManifest(filepath.Join(m.dir, owner, repo, id))
			switch {
			case errors.Is(err, os.ErrNotExist):
				continue
			case err != nil:
				return nil, err
			case manifest.Id != id:
				return nil, httpresponse.ErrInternalError.Withf("the manifest in %q is of model %q", manifest.Path, manifest.Id)
			case result != nil:
				return nil, httpresponse.ErrConflict.Withf("model %q is in %q and %q", id, result.Path, manifest.Path)
			}
			result = manifest
		}
	}
	if result == nil {
		return nil, httpresponse.ErrNotFound.Withf("model %q", id)
	}
	return result, nil
}

// validId returns true when a model's id is a folder name
func validId(id string) bool {
	return validName(id)
}

// validName returns true when a name is a folder in the cache: one which
// isn't hidden, and is in its parent folder
func validName(name string) bool {
	return name != "" && name[0] != '.' && name == filepath.Base(name) && filepath.IsLocal(name)
}

// dirs returns the folders in a folder, except hidden ones
func dirs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	result := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() && entry.Name()[0] != '.' {
			result = append(result, entry.Name())
		}
	}
	return result, nil
}
