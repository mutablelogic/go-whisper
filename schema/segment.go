package schema

import (
	"encoding/json"
	"time"

	// Packages
	jsonschema "github.com/mutablelogic/go-server/pkg/jsonschema"
	types "github.com/mutablelogic/go-server/pkg/types"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Segment is a piece of a transcription, with its times from the start of
// the audio
type Segment struct {
	Id          int32     `json:"id"`
	Start       Timestamp `json:"start"`
	End         Timestamp `json:"end"`
	Text        string    `json:"text"`
	Tokens      []string  `json:"tokens,omitempty"`
	Speaker     string    `json:"speaker,omitempty"`
	SpeakerTurn bool      `json:"speaker_turn,omitempty"`
	Language    string    `json:"language,omitempty"` // The language of its text, as it was given, or detected
	Partial     bool      `json:"partial,omitempty"`  // The text of a window so far, which the window's segments replace
}

// Timestamp is a time from the start of the audio, which is in seconds in
// JSON
type Timestamp time.Duration

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// timestampSchema is a timestamp's JSON schema: seconds, not a duration
var timestampSchema = func() *jsonschema.Schema {
	s, err := jsonschema.FromJSON([]byte(`{"type":"number","minimum":0,"description":"Seconds from the start of the audio"}`))
	if err != nil {
		panic(err)
	}
	return s
}()

///////////////////////////////////////////////////////////////////////////////
// STRINGIFY

func (s *Segment) String() string {
	return types.Stringify(*s)
}

///////////////////////////////////////////////////////////////////////////////
// JSON

func (t Timestamp) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(t).Seconds())
}

func (t *Timestamp) UnmarshalJSON(data []byte) error {
	var seconds float64
	if err := json.Unmarshal(data, &seconds); err != nil {
		return err
	}
	*t = Timestamp(time.Duration(seconds * float64(time.Second)))
	return nil
}

// JSONSchema returns a timestamp's schema, which is seconds
func (Timestamp) JSONSchema() *jsonschema.Schema {
	return timestampSchema
}
