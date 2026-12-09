package llamacpp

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
		models[i].OwnedBy = schema.EngineLlamaCpp
	}
	return models, nil
})

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Catalog returns the models which llama.cpp speaks with, which can be
// downloaded, with what each can do
func (e *Engine) Catalog(ctx context.Context) (_ []schema.Model, err error) {
	ctx, endSpan := otel.StartSpan(e.tracer, ctx, "llamacpp.Catalog")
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
		result[i] = model
	}
	return result, nil
}
