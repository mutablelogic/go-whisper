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

// Voice is a clip of someone speaking, stored under a name, which a text to
// speech model clones
type Voice struct {
	VoiceMeta
	Name       string    `json:"name"`                // An identifier, which ignores case
	File       string    `json:"file"`                // The clip, in the voice's folder
	Size       int64     `json:"size"`                // Of the clip, in bytes
	Format     string    `json:"format"`              // wav, mp3 or flac
	SampleRate int       `json:"sample_rate"`         // Of the clip, in Hz, which is resampled to a model's
	Duration   float64   `json:"duration"`            // Of the clip, in seconds
	CreatedAt  time.Time `json:"created_at,omitzero"` // When it was stored
}

// VoiceClip is the clip of a voice which a request clones, and what's known
// of it
type VoiceClip struct {
	Name       string // Of the voice
	Path       string // Of the clip, a WAV, MP3 or FLAC file
	Transcript string // What's said in the clip, when it's known
	Language   string // Spoken in the clip, when it's known
}

// VoiceListRequest is a request to list the stored voices, in the order of
// their names, which returns those which match every filter given
type VoiceListRequest struct {
	Offset   uint64  `json:"offset,omitempty" help:"Voices to skip"`
	Limit    *uint64 `json:"limit,omitempty" help:"Most voices to return"`
	Language string  `json:"language,omitempty" help:"Only the voices in this language"`
}

// VoiceList is a page of the stored voices, and how many match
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
