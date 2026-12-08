package schema

import (
	// Packages
	types "github.com/mutablelogic/go-server/pkg/types"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Transcription is the result of a transcription or translation
type Transcription struct {
	Task     string     `json:"task,omitempty"`     // The capability, such as transcribe
	Language string     `json:"language,omitempty"` // The language of the text
	Duration Timestamp  `json:"duration,omitempty"` // The end of the last segment
	Text     string     `json:"text,omitempty"`
	Segments []*Segment `json:"segments,omitempty"`
}

///////////////////////////////////////////////////////////////////////////////
// STRINGIFY

func (t Transcription) String() string {
	return types.Stringify(t)
}
