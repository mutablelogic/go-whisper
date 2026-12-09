package schema

import (
	"time"

	// Packages
	types "github.com/mutablelogic/go-server/pkg/types"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// VoiceMeta is what can be changed about a voice
type VoiceMeta struct {
	Description string `json:"description,omitempty" help:"What the voice sounds like"`
	Transcript  string `json:"transcript,omitempty" help:"What's said in the clip, for models which clone a voice with it"`
	Language    string `json:"language,omitempty" help:"Language spoken in the clip (two-letter code)"`
}

// Voice is a voice which text to speech models speak in: one of a model's
// own, or a clip of someone speaking, stored under a name, which models
// which clone voices speak in. A voice of a model's own has no clip, so no
// file.
type Voice struct {
	VoiceMeta
	Name       string    `json:"name"`                  // An identifier, which ignores case
	Models     []string  `json:"models,omitempty"`      // The models which speak in it, when it's listed
	File       string    `json:"file,omitempty"`        // The clip, in the voice's folder
	Size       int64     `json:"size,omitempty"`        // Of the clip, in bytes
	Format     string    `json:"format,omitempty"`      // wav, mp3 or flac
	SampleRate int       `json:"sample_rate,omitempty"` // Of the clip, in Hz, which is resampled to a model's
	Duration   float64   `json:"duration,omitempty"`    // Of the clip, in seconds
	CreatedAt  time.Time `json:"created_at,omitzero"`   // When it was stored
	Path       string    `json:"-"`                     // The clip's path, on the server
}

// VoiceListRequest is a request to list voices, in the order of their
// names, which returns those which match every filter given
type VoiceListRequest struct {
	Offset   uint64  `json:"offset,omitempty" help:"Voices to skip"`
	Limit    *uint64 `json:"limit,omitempty" help:"Most voices to return"`
	Model    string  `json:"model,omitempty" help:"Only the voices this model speaks in"`
	Language string  `json:"language,omitempty" help:"Only the voices in this language (two-letter code)"`
}

// VoiceList is a page of voices, and how many match
type VoiceList struct {
	VoiceListRequest
	Count uint64   `json:"count"`
	Body  []*Voice `json:"body,omitempty"`
}

///////////////////////////////////////////////////////////////////////////////
// STRINGIFY

func (v VoiceMeta) String() string {
	return types.Stringify(v)
}

func (v Voice) String() string {
	return types.Stringify(v)
}

func (r VoiceListRequest) String() string {
	return types.Stringify(r)
}

func (l VoiceList) String() string {
	return types.Stringify(l)
}
