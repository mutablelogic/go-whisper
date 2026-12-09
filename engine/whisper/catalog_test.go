package whisper_test

import (
	"context"
	"path"
	"strings"
	"testing"

	// Packages
	whisper "github.com/mutablelogic/go-whisper/engine/whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
)

func Test_Catalog_001(t *testing.T) {
	// Each model has a unique id, one hf:// file named by its id, and it's
	// owned by the engine
	assert := assert.New(t)
	models, err := catalog(t)
	if !assert.NoError(err) || !assert.NotEmpty(models) {
		t.FailNow()
	}
	ids := make(map[string]bool)
	for _, model := range models {
		assert.NotEmpty(model.Id)
		assert.False(ids[model.Id], "duplicate id %q", model.Id)
		ids[model.Id] = true
		assert.Empty(model.Path, model.Id)
		if assert.Len(model.Files, 1, model.Id) {
			assert.True(strings.HasPrefix(model.Files[0].URL, "hf://"), model.Id)
			assert.Equal(model.Id+".bin", path.Base(model.Files[0].URL), model.Id)
		}
		assert.Equal(schema.EngineWhisper, model.OwnedBy, model.Id)
	}
}

func Test_Catalog_002(t *testing.T) {
	// Every model transcribes. English-only models and turbo don't
	// translate, and only tinydiarize models diarize.
	assert := assert.New(t)
	models, err := catalog(t)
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

func Test_Catalog_003(t *testing.T) {
	// Changing a returned model doesn't change the catalog
	assert := assert.New(t)
	models, err := catalog(t)
	if !assert.NoError(err) || !assert.NotEmpty(models) {
		t.FailNow()
	}
	id := models[0].Id
	models[0].Id = "changed"
	models[0].Capabilities[0] = schema.CapabilityDiarize
	again, err := catalog(t)
	if assert.NoError(err) {
		assert.Equal(id, again[0].Id)
		assert.Equal(schema.CapabilityTranscribe, again[0].Capabilities[0])
	}
}

func Test_Catalog_005(t *testing.T) {
	// English models speak English, multilingual ones whisper.cpp's
	// languages, with Cantonese from large-v3
	assert := assert.New(t)
	models, err := catalog(t)
	if !assert.NoError(err) {
		t.FailNow()
	}
	for _, model := range models {
		switch {
		case strings.Contains(model.Id, ".en"):
			assert.Equal([]string{"en"}, model.Languages, model.Id)
		case strings.Contains(model.Id, "large-v3"):
			assert.Len(model.Languages, 100, model.Id)
			assert.Contains(model.Languages, "yue", model.Id)
		default:
			assert.Len(model.Languages, 99, model.Id)
			assert.NotContains(model.Languages, "yue", model.Id)
		}
	}
}

func Test_Catalog_004(t *testing.T) {
	// A cancelled context returns its error
	engine, err := whisper.New(t.TempDir())
	if !assert.NoError(t, err) {
		t.FailNow()
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = engine.Catalog(ctx)
	assert.ErrorIs(t, err, context.Canceled)
}

func catalog(t *testing.T) ([]schema.Model, error) {
	t.Helper()
	engine, err := whisper.New(t.TempDir())
	if err != nil {
		return nil, err
	}
	return engine.Catalog(context.Background())
}

func contains(models []schema.Model, id string) bool {
	for _, model := range models {
		if model.Id == id {
			return true
		}
	}
	return false
}
