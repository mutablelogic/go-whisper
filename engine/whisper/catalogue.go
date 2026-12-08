package whisper

import (
	_ "embed"
	"encoding/json"
	"sync"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// CatalogueModel is a model which whisper.cpp runs, and where its file is
// downloaded from
type CatalogueModel struct {
	schema.Model
	URL string `json:"url"` // Such as hf://ggerganov/whisper.cpp/ggml-base.bin
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

//go:embed models.json
var catalogueJSON []byte

var catalogue = sync.OnceValues(func() ([]CatalogueModel, error) {
	var models []CatalogueModel
	if err := json.Unmarshal(catalogueJSON, &models); err != nil {
		return nil, err
	}
	for i := range models {
		models[i].OwnedBy = schema.EngineWhisper
	}
	return models, nil
})

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Catalogue returns the models which whisper.cpp runs, which can be
// downloaded, with what each can do
func Catalogue() ([]CatalogueModel, error) {
	models, err := catalogue()
	if err != nil {
		return nil, err
	}
	// A copy, so the caller can't change the catalogue
	result := make([]CatalogueModel, len(models))
	for i, model := range models {
		model.Capabilities = append([]schema.Capability(nil), model.Capabilities...)
		result[i] = model
	}
	return result, nil
}
