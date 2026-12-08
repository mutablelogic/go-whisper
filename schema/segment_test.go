package schema_test

import (
	"encoding/json"
	"testing"
	"time"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
)

func Test_Segment_001(t *testing.T) {
	// Times are seconds in JSON, both ways
	assert := assert.New(t)
	seg := schema.Segment{
		Id:    1,
		Start: schema.Timestamp(1500 * time.Millisecond),
		End:   schema.Timestamp(3 * time.Second),
		Text:  "And so my fellow Americans",
	}
	data, err := json.Marshal(seg)
	assert.NoError(err)
	assert.JSONEq(`{"id":1,"start":1.5,"end":3,"text":"And so my fellow Americans"}`, string(data))

	var got schema.Segment
	assert.NoError(json.Unmarshal(data, &got))
	assert.Equal(seg, got)
}

func Test_Segment_002(t *testing.T) {
	// A time which isn't a number is an error
	var seg schema.Segment
	assert.Error(t, json.Unmarshal([]byte(`{"start":"1.5"}`), &seg))
}

func Test_Request_001(t *testing.T) {
	// A transcribe request has the translate request's fields at its top level
	assert := assert.New(t)
	lang := "de"
	req := schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "ggml-base", Language: &lang}}
	data, err := json.Marshal(req)
	assert.NoError(err)
	assert.JSONEq(`{"model":"ggml-base","language":"de"}`, string(data))
}
