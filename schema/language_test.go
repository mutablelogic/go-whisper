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

func TestModelHasLanguage(t *testing.T) {
	assert := assert.New(t)
	model := schema.Model{Languages: []string{"en", "de"}}
	assert.True(model.HasLanguage("de"))
	assert.True(model.HasLanguage("German"))
	assert.True(model.HasLanguage("en-gb"))
	assert.True(model.HasLanguage("auto"))
	assert.True(model.HasLanguage(""))
	assert.False(model.HasLanguage("fr"))
	assert.True(schema.Model{}.HasLanguage("fr"), "languages aren't known")
}
