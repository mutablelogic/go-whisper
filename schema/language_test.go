package schema_test

import (
	"testing"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
)

func TestLanguageCode(t *testing.T) {
	assert := assert.New(t)
	assert.Equal("en", schema.LanguageCode("en"))
	assert.Equal("en", schema.LanguageCode(" English "))
	assert.Equal("en", schema.LanguageCode("en-US"))
	assert.Equal("pt", schema.LanguageCode("pt_BR"))
	assert.Equal("yue", schema.LanguageCode("cantonese"))
	assert.Equal("", schema.LanguageCode("auto"))
	assert.Equal("", schema.LanguageCode(""))
	assert.Equal("xx", schema.LanguageCode("xx"))
}

func TestModelSpeaks(t *testing.T) {
	assert := assert.New(t)
	model := schema.Model{Languages: []string{"en", "de"}}
	assert.True(model.Speaks("de"))
	assert.True(model.Speaks("German"))
	assert.True(model.Speaks("en-gb"))
	assert.True(model.Speaks("auto"))
	assert.True(model.Speaks(""))
	assert.False(model.Speaks("fr"))
	assert.True(schema.Model{}.Speaks("fr"), "languages aren't known")
}
