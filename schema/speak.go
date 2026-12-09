package schema

import (
	// Packages
	types "github.com/mutablelogic/go-server/pkg/types"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// SpeakRequest is a request to speak text in a voice of the model's, or a
// stored voice, which the model clones
type SpeakRequest struct {
	Model    string  `json:"model" help:"Model ID to use for speech"`
	Text     string  `json:"text" help:"Text to speak"`
	Voice    string  `json:"voice,omitempty" help:"Voice of the model's, or a stored voice, which it clones, or the model's default"`
	Language string  `json:"language,omitempty" help:"Language of the text (two-letter code), or the model's"`
	Speed    float32 `json:"speed,omitempty" help:"Speed of the speech, where 1 is the model's pace"`
	Seed     *uint32 `json:"seed,omitempty" help:"Seed of the sampling, or a random one"`
	Format   string  `json:"format,omitempty" enum:"wav,pcm" help:"Format of the audio: wav, or pcm, which is signed 16-bit little-endian samples, its channels interleaved"`

	// The stored voice to clone, rather than one of the model's, and its
	// clip's audio, read with it, or nil to read it from the voice's path
	Clip  *Voice `json:"-"`
	Audio []byte `json:"-"`
}

// SpeakResult is the audio which was spoken
type SpeakResult struct {
	SampleRate int     `json:"sample_rate"` // In Hz
	Channels   int     `json:"channels"`    // Interleaved
	Samples    uint64  `json:"samples"`     // In each channel
	Duration   float64 `json:"duration"`    // In seconds
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// The formats of spoken audio
const (
	FormatWAV = "wav" // WAV, streamed, so its sizes are the most it can hold
	FormatPCM = "pcm" // Signed 16-bit little-endian samples, its channels interleaved
)

///////////////////////////////////////////////////////////////////////////////
// STRINGIFY

func (r SpeakRequest) String() string {
	return types.Stringify(r)
}

func (r SpeakResult) String() string {
	return types.Stringify(r)
}
