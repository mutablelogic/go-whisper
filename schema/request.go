package schema

import (
	// Packages
	types "github.com/mutablelogic/go-server/pkg/types"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// TranslateRequest is a request to translate audio to English, from the
// language it's in, when it's known, or else the language is detected
type TranslateRequest struct {
	Model       string   `json:"model" help:"Model ID to use for translation"`
	Prompt      *string  `json:"prompt,omitempty" help:"Text to guide the model's style"`
	Temperature *float64 `json:"temperature,omitempty" help:"Sampling temperature (0-1)"`
	Language    *string  `json:"language,omitempty" help:"Language the audio is in (two-letter code), which is detected when it isn't given. A translation is from it, into English."`
	Live        bool     `json:"-"` // The audio is live, so its partial text is returned as it's spoken, which isn't in a request's query or JSON
}

// TranscribeRequest is a request to transcribe audio
type TranscribeRequest struct {
	TranslateRequest
	Diarize *bool `json:"diarize,omitempty" help:"Identify and separate speakers"`
}

///////////////////////////////////////////////////////////////////////////////
// STRINGIFY

func (r TranslateRequest) String() string {
	return types.Stringify(r)
}

func (r TranscribeRequest) String() string {
	return types.Stringify(r)
}
