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
	}
	data, err := json.Marshal(model)
	assert.NoError(err)
	assert.JSONEq(`{
		"id": "ggml-base.en",
		"object": "model",
		"path": "ggml-base.en.bin",
		"created": 1765195200,
		"owned_by": "whisper"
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
