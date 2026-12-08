package model

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	schema "github.com/mutablelogic/go-whisper/schema"
	attribute "go.opentelemetry.io/otel/attribute"
)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// ListModels returns the manifests of the models which are pulled, in the
// order of their folders, owner/repo/id. Folders without a manifest, whose
// pull didn't finish, aren't listed.
func (m *Manager) ListModels(ctx context.Context, req schema.ManifestListRequest) (_ *schema.ManifestList, err error) {
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "model.ListModels",
		attribute.String("arg.req", types.Stringify(req)),
	)
	defer func() { endSpan(err) }()

	result := &schema.ManifestList{ManifestListRequest: req, Body: []*schema.Manifest{}}
	err = m.walk(ctx, func(manifest *schema.Manifest) {
		if !req.Match(manifest) {
			return
		}
		if result.Count >= req.Offset && (req.Limit == nil || uint64(len(result.Body)) < *req.Limit) {
			result.Body = append(result.Body, manifest)
		}
		result.Count++
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// walk calls fn with the manifest in each model's folder, owner/repo/id, in
// order, skipping hidden folders and those without a manifest
func (m *Manager) walk(ctx context.Context, fn func(*schema.Manifest)) error {
	owners, err := dirs(m.dir)
	if err != nil {
		return err
	}
	for _, owner := range owners {
		repos, err := dirs(filepath.Join(m.dir, owner))
		if err != nil {
			return err
		}
		for _, repo := range repos {
			ids, err := dirs(filepath.Join(m.dir, owner, repo))
			if err != nil {
				return err
			}
			for _, id := range ids {
				if err := ctx.Err(); err != nil {
					return err
				}
				manifest, err := m.readManifest(filepath.Join(m.dir, owner, repo, id))
				if errors.Is(err, os.ErrNotExist) {
					continue
				} else if err != nil {
					return err
				} else if manifest.Id != id {
					return httpresponse.ErrInternalError.Withf("the manifest in %q is of model %q", manifest.Path, manifest.Id)
				}
				fn(manifest)
			}
		}
	}
	return nil
}
