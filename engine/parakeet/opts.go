package parakeet

import (
	"time"

	// Packages
	segmenter "github.com/mutablelogic/go-whisper/engine/internal/segmenter"
	trace "go.opentelemetry.io/otel/trace"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Opt is an option for the engine. The engines share their options.
type Opt = segmenter.Opt

// VAD is how aggressively voice activity detection decides audio isn't
// speech
type VAD = segmenter.VAD

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	DefaultWindow    = segmenter.DefaultWindow    // The longest audio the model runs on at once, by default
	MaxWindow        = segmenter.MaxWindow        // The longest audio the model runs on at once, at most
	DefaultPause     = segmenter.DefaultPause     // The shortest pause audio is cut at, by default
	DefaultGap       = segmenter.DefaultGap       // The shortest silence which isn't transcribed, by default
	DefaultLive      = segmenter.DefaultLive      // How often live audio's window being spoken is run for partial text, by default
	DefaultThreshold = segmenter.DefaultThreshold // RMS energy below which audio is silence, without voice activity detection
)

const (
	VADNone           = segmenter.VADNone           // Silence is quiet audio
	VADQuality        = segmenter.VADQuality        // Least aggressive: the most audio is speech
	VADLowBitrate     = segmenter.VADLowBitrate     //
	VADAggressive     = segmenter.VADAggressive     //
	VADVeryAggressive = segmenter.VADVeryAggressive // Most aggressive: the least audio is speech
)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// WithWindow sets the longest audio the model runs on at once, which is cut
// at a pause. It's between one second and MaxWindow, and DefaultWindow by
// default.
func WithWindow(d time.Duration) Opt {
	return segmenter.WithWindow(d)
}

// WithSilence sets how silence is detected: audio is cut at pauses of at
// least pause, silence of at least gap isn't transcribed, and audio is
// silence where its RMS energy is below threshold (0.0-1.0). Zero for any
// of them is its default; for threshold that's DefaultThreshold, or none with
// voice activity detection.
func WithSilence(pause, gap time.Duration, threshold float64) Opt {
	return segmenter.WithSilence(pause, gap, threshold)
}

// WithLive sets the step of live audio: how often the window being spoken
// is run for its partial text, or zero for never. It's at least 250ms, and
// DefaultLive by default.
func WithLive(d time.Duration) Opt {
	return segmenter.WithLive(d)
}

// WithVAD sets voice activity detection, so silence is audio without speech,
// such as background noise, rather than quiet audio. The default is VADNone.
func WithVAD(v VAD) Opt {
	return segmenter.WithVAD(v)
}

// WithTracer sets the tracer of the engine's and its models' methods, with a
// span for each window of audio the model runs on. Without it, or when it's
// nil, they aren't traced.
func WithTracer(tracer trace.Tracer) Opt {
	return segmenter.WithTracer(tracer)
}
