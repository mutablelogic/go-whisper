package schema_test

import (
	"testing"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
)

func TestModelHasLanguage(t *testing.T) {
	assert := assert.New(t)
	model := schema.Model{Languages: []string{"en", "de"}}
	assert.True(model.HasLanguage("de"))
	assert.True(model.HasLanguage(" DE "))
	assert.True(model.HasLanguage("auto"))
	assert.True(model.HasLanguage(""))
	assert.False(model.HasLanguage("fr"))
	assert.False(model.HasLanguage("German"), "codes only")
	assert.False(model.HasLanguage("en-gb"), "codes only")
	assert.True(schema.Model{}.HasLanguage("fr"), "languages aren't known")
}
