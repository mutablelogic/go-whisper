package parakeet

import (
	"context"
	_ "embed"
	"encoding/json"
	"slices"
	"sync"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

//go:embed models.json
var catalogJSON []byte

var catalog = sync.OnceValues(func() ([]schema.Model, error) {
	var models []schema.Model
	if err := json.Unmarshal(catalogJSON, &models); err != nil {
		return nil, err
	}
	for i := range models {
		models[i].OwnedBy = schema.EngineParakeet
	}
	return models, nil
})

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Catalog returns the models which Parakeet runs, which can be
// downloaded, with what each can do
func (e *Engine) Catalog(ctx context.Context) (_ []schema.Model, err error) {
	ctx, endSpan := otel.StartSpan(e.opts.Tracer(), ctx, "parakeet.Catalog")
	defer func() { endSpan(err) }()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	models, err := catalog()
	if err != nil {
		return nil, err
	}
	// A copy, so the caller can't change the catalog
	result := make([]schema.Model, len(models))
	for i, model := range models {
		model.Capabilities = slices.Clone(model.Capabilities)
		model.Files = slices.Clone(model.Files)
		model.Languages = slices.Clone(model.Languages)
		result[i] = model
	}
	return result, nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// languages returns the languages a model supports, from the catalog, as a
// model pulled before they were in it has none
func languages(model *schema.Model) []string {
	if models, err := catalog(); err == nil {
		for _, m := range models {
			if m.Id == model.Id && len(m.Languages) > 0 {
				return slices.Clone(m.Languages)
			}
		}
	}
	return slices.Clone(model.Languages)
}
