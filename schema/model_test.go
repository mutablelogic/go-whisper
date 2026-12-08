package schema_test

import (
	"encoding/json"
	"testing"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
)

func Test_Model_001(t *testing.T) {
	// The JSON of a model
	assert := assert.New(t)
	model := schema.Model{
		Id:      "ggml-base.en",
		Object:  "model",
		Path:    "ggml-base.en.bin",
		Created: 1765195200,
		OwnedBy: "whisper",
		Capabilities: []schema.Capability{
			schema.CapabilityTranscribe, schema.CapabilityTranslate,
		},
		URL: "hf://ggerganov/whisper.cpp/ggml-base.en.bin",
	}
	data, err := json.Marshal(model)
	assert.NoError(err)
	assert.JSONEq(`{
		"id": "ggml-base.en",
		"object": "model",
		"path": "ggml-base.en.bin",
		"created": 1765195200,
		"owned_by": "whisper",
		"capabilities": ["transcribe", "translate"],
		"url": "hf://ggerganov/whisper.cpp/ggml-base.en.bin"
	}`, string(data))
	assert.JSONEq(string(data), model.String())
}

func Test_Model_002(t *testing.T) {
	// Empty fields are left out, except the id
	assert := assert.New(t)
	data, err := json.Marshal(schema.Model{Id: "model"})
	assert.NoError(err)
	assert.JSONEq(`{"id":"model"}`, string(data))
}

func Test_Model_003(t *testing.T) {
	// A model can do what's in its capabilities, and nothing else
	assert := assert.New(t)
	model := schema.Model{Capabilities: []schema.Capability{schema.CapabilityTranscribe}}
	assert.True(model.Can(schema.CapabilityTranscribe))
	assert.False(model.Can(schema.CapabilityTranslate))
	assert.False(model.Can(schema.CapabilityDiarize))
	assert.False((&schema.Model{}).Can(schema.CapabilityTranscribe))
}
