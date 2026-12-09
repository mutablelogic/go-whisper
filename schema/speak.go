package schema

import (
	"fmt"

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
	Format   string  `json:"format,omitempty" enum:"wav,pcm,mp3,opus,flac" help:"Format of the audio: wav, the default, pcm, which is signed 16-bit little-endian samples, its channels interleaved, mp3, opus, in Ogg, or flac"`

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
	FormatWAV  = "wav"  // WAV, streamed, so its sizes are the most it can hold
	FormatPCM  = "pcm"  // Signed 16-bit little-endian samples, its channels interleaved
	FormatMP3  = "mp3"  // MP3
	FormatOpus = "opus" // Opus, in Ogg
	FormatFLAC = "flac" // FLAC
)

// Formats are the formats of spoken audio, the first the default
var Formats = []string{FormatWAV, FormatPCM, FormatMP3, FormatOpus, FormatFLAC}

///////////////////////////////////////////////////////////////////////////////
// STRINGIFY

func (r SpeakRequest) String() string {
	return types.Stringify(r)
}

func (r SpeakResult) String() string {
	return types.Stringify(r)
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC FUNCTIONS

// ContentType returns the content type of spoken audio in a format, which is
// WAV when it's empty, with the sample rate and channels of PCM, which
// hasn't a header, or empty when the format isn't one
func ContentType(format string, sampleRate, channels int) string {
	switch format {
	case "", FormatWAV:
		return "audio/wav"
	case FormatPCM:
		return fmt.Sprintf("audio/pcm;rate=%d;channels=%d", sampleRate, channels)
	case FormatMP3:
		return "audio/mpeg"
	case FormatOpus:
		return "audio/ogg;codecs=opus"
	case FormatFLAC:
		return "audio/flac"
	default:
		return ""
	}
}
