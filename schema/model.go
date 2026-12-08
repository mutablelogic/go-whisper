// Package schema has the types which go-whisper's engines and tasks share
package schema

import (
	"slices"

	// Packages
	types "github.com/mutablelogic/go-server/pkg/types"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Model is a model in the cache, same as OpenAI's models
type Model struct {
	Id           string       `json:"id"`
	Object       string       `json:"object,omitempty"`
	Path         string       `json:"path,omitempty"`
	Created      int64        `json:"created,omitempty"`
	OwnedBy      string       `json:"owned_by,omitempty"`     // The engine which this model belongs to
	Capabilities []Capability `json:"capabilities,omitempty"` // What the model can do
	URL          string       `json:"url,omitempty"`          // Where the model is downloaded from, such as hf://ggerganov/whisper.cpp/ggml-base.bin
	Files        []string     `json:"files,omitempty"`        // Where the model's files are pulled from, such as hf://ggerganov/whisper.cpp/ggml-base.bin
}

// Capability is something a model can do
type Capability string

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	CapabilityTranscribe Capability = "transcribe" // Speech to text, in the language spoken
	CapabilityTranslate  Capability = "translate"  // Speech to English text
	CapabilityDiarize    Capability = "diarize"    // Marks where the speaker changes
)

///////////////////////////////////////////////////////////////////////////////
// STRINGIFY

func (m *Model) String() string {
	return types.Stringify(*m)
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Can returns true when the model has the capability
func (m *Model) Can(c Capability) bool {
	return slices.Contains(m.Capabilities, c)
}
