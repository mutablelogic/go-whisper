package httphandler

import (
	"testing"
	"time"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
)

func Test_Spoken_001(t *testing.T) {
	assert := assert.New(t)
	segment := func(language string, start, end int) *schema.Segment {
		return &schema.Segment{Language: language, Start: schema.Timestamp(time.Duration(start) * time.Second), End: schema.Timestamp(time.Duration(end) * time.Second)}
	}

	// No segments, or none with a language
	assert.Equal("", spoken(nil))
	assert.Equal("", spoken([]*schema.Segment{segment("", 0, 1)}))

	// The language with most speech, not most segments
	assert.Equal("de", spoken([]*schema.Segment{segment("en", 0, 1), segment("en", 1, 2), segment("de", 2, 5)}))

	// The first seen, when tied
	assert.Equal("fr", spoken([]*schema.Segment{segment("fr", 0, 2), segment("en", 2, 4)}))
}
