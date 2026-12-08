package schema_test

import (
	"net/url"
	"testing"
	"time"

	// Packages
	jsonschema "github.com/mutablelogic/go-server/pkg/jsonschema"
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
)

func Test_Query_001(t *testing.T) {
	// A request is a query of the values which are set
	assert := assert.New(t)
	limit, prompt, temperature, language, diarize := uint64(0), "names", 0.25, "fr", false
	assert.Empty(schema.ModelListRequest{}.Query())
	assert.Equal(url.Values{"offset": {"2"}, "limit": {"0"}, "owned_by": {"whisper"}}, schema.ModelListRequest{Offset: 2, Limit: &limit, OwnedBy: "whisper"}.Query())
	assert.Empty(schema.TaskListRequest{}.Query())
	assert.Equal(url.Values{"state": {"done"}, "kind": {"transcribe"}}, schema.TaskListRequest{State: schema.StateDone, Kind: "transcribe"}.Query())
	assert.Equal(url.Values{"model": {"tiny"}}, schema.TranslateRequest{Model: "tiny"}.Query())
	assert.Equal(url.Values{
		"model":       {"tiny"},
		"prompt":      {"names"},
		"temperature": {"0.25"},
		"language":    {"fr"},
		"diarize":     {"false"},
	}, schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "tiny", Prompt: &prompt, Temperature: &temperature, Language: &language}, Diarize: &diarize}.Query())
	window, gap, step := 10*time.Second, 500*time.Millisecond, time.Second
	assert.Equal(url.Values{"model": {"tiny"}, "window": {"10s"}, "gap": {"500ms"}, "step": {"1s"}}, schema.TranslateRequest{Model: "tiny", Window: &window, Gap: &gap, Step: &step}.Query())
}

func Test_Timestamp_001(t *testing.T) {
	// A timestamp's schema is seconds, as it's encoded
	assert := assert.New(t)
	s := jsonschema.MustFor[schema.Segment]()
	assert.NoError(s.Validate([]byte(`{"id":0,"start":1.5,"end":2,"text":"hello"}`)))
	assert.Error(s.Validate([]byte(`{"id":0,"start":"1.5s","end":2,"text":"hello"}`)))
}
