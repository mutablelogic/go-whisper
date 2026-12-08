package schema

import (
	"time"

	// Packages
	types "github.com/mutablelogic/go-server/pkg/types"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// TranslateRequest is a request to translate audio to English, from the
// language it's in, when it's known, or else the language is detected
type TranslateRequest struct {
	Model       string         `json:"model" help:"Model ID to use for translation"`
	Prompt      *string        `json:"prompt,omitempty" help:"Text to guide the model's style"`
	Temperature *float64       `json:"temperature,omitempty" help:"Sampling temperature (0-1)"`
	Language    *string        `json:"language,omitempty" help:"Language the audio is in (two-letter code), which is detected when it isn't given. A translation is from it, into English."`
	Window      *time.Duration `json:"window,omitempty" help:"The longest audio the model runs on at once, cut at a pause, such as 10s, which is the server's when it isn't given"`
	Gap         *time.Duration `json:"gap,omitempty" help:"The shortest silence which ends a window, so its text is returned, and isn't transcribed, such as 500ms, which is the server's when it isn't given"`
	Step        *time.Duration `json:"step,omitempty" help:"How often the text of a window being spoken is returned, as a partial segment, such as 1s, or zero for never, which is the default"`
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
