package whisper

import (
	"context"
	_ "embed"
	"encoding/json"
	"slices"
	"sync"

	// Packages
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
		models[i].OwnedBy = schema.EngineWhisper
	}
	return models, nil
})

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Catalog returns the models which whisper.cpp runs, which can be
// downloaded, with what each can do
func (*Engine) Catalog(ctx context.Context) ([]schema.Model, error) {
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
		result[i] = model
	}
	return result, nil
}
