package whisper_test

import (
	"path"
	"strings"
	"testing"

	// Packages
	whisper "github.com/mutablelogic/go-whisper/engine/whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
)

func Test_Catalogue_001(t *testing.T) {
	// Each model has a unique id, its file is the end of its hf:// URL, and
	// it's owned by the engine
	assert := assert.New(t)
	models, err := whisper.Catalogue()
	if !assert.NoError(err) || !assert.NotEmpty(models) {
		t.FailNow()
	}
	ids := make(map[string]bool)
	for _, model := range models {
		assert.NotEmpty(model.Id)
		assert.False(ids[model.Id], "duplicate id %q", model.Id)
		ids[model.Id] = true
		assert.Equal(model.Id+".bin", model.Path, model.Id)
		assert.True(strings.HasPrefix(model.URL, "hf://"), model.Id)
		assert.Equal(model.Path, path.Base(model.URL), model.Id)
		assert.Equal(schema.EngineWhisper, model.OwnedBy, model.Id)
	}
}

func Test_Catalogue_002(t *testing.T) {
	// Every model transcribes. English-only models and turbo don't
	// translate, and only tinydiarize models diarize.
	assert := assert.New(t)
	models, err := whisper.Catalogue()
	if !assert.NoError(err) {
		t.FailNow()
	}
	for _, model := range models {
		assert.True(model.Can(schema.CapabilityTranscribe), model.Id)
		translates := !strings.Contains(model.Id, ".en") && !strings.Contains(model.Id, "turbo")
		assert.Equal(translates, model.Can(schema.CapabilityTranslate), model.Id)
		assert.Equal(strings.Contains(model.Id, "tdrz"), model.Can(schema.CapabilityDiarize), model.Id)
	}
	assert.True(contains(models, "ggml-small.en-tdrz"))
	assert.True(contains(models, "ggml-large-v3"))
}

func Test_Catalogue_003(t *testing.T) {
	// Changing a returned model doesn't change the catalogue
	assert := assert.New(t)
	models, err := whisper.Catalogue()
	if !assert.NoError(err) || !assert.NotEmpty(models) {
		t.FailNow()
	}
	id := models[0].Id
	models[0].Id = "changed"
	models[0].Capabilities[0] = schema.CapabilityDiarize
	again, err := whisper.Catalogue()
	if assert.NoError(err) {
		assert.Equal(id, again[0].Id)
		assert.Equal(schema.CapabilityTranscribe, again[0].Capabilities[0])
	}
}

func contains(models []whisper.CatalogueModel, id string) bool {
	for _, model := range models {
		if model.Id == id {
			return true
		}
	}
	return false
}
