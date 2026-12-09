package whisper

import (
	"context"
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
	"sync"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	schema "github.com/mutablelogic/go-whisper/schema"
	sys "github.com/mutablelogic/go-whisper/sys/whisper"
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
		if len(models[i].Languages) == 0 {
			models[i].Languages = languages(models[i].Id)
		}
	}
	return models, nil
})

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Catalog returns the models which whisper.cpp runs, which can be
// downloaded, with what each can do, and the languages each supports
func (e *Engine) Catalog(ctx context.Context) (_ []schema.Model, err error) {
	ctx, endSpan := otel.StartSpan(e.opts.Tracer(), ctx, "whisper.Catalog")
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

// languages returns the languages of a multilingual model: whisper.cpp's,
// of which Cantonese came with large-v3
func languages(id string) []string {
	var result []string
	for i := 0; i <= sys.Whisper_lang_max_id(); i++ {
		if code := sys.Whisper_lang_str(i); code != "yue" || strings.Contains(id, "large-v3") {
			result = append(result, code)
		}
	}
	return result
}
