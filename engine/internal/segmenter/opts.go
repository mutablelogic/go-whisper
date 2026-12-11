// Package segmenter has the options which go-whisper's engines share, and
// decodes audio and cuts it at pauses into windows for a model to run on
package segmenter

import (
	"time"

	// Packages
	media "github.com/mutablelogic/go-media/segmenter"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	trace "go.opentelemetry.io/otel/trace"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Opt is an option for an engine
type Opt func(*Opts) error

// VAD is how aggressively voice activity detection decides audio isn't
// speech
type VAD int

// Opts are how audio is cut into windows before a model runs on it, and
// how an engine is traced
type Opts struct {
	window    time.Duration // The longest audio the model runs on at once
	pause     time.Duration // The shortest pause audio is cut at
	gap       time.Duration // The shortest silence which isn't transcribed
	live      time.Duration // The step of live audio, or zero for none
	step      time.Duration // How often a window being spoken is run for partial text, or zero for never
	threshold float64       // RMS energy below which audio is silence, zero for the default
	vad       VAD           // Voice activity detection, or VADNone
	tracer    trace.Tracer  // Traces the engine's methods, when it isn't nil
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	// The longest audio a model runs on at once, by default and at most.
	// whisper.cpp decodes it 30 seconds at a time, returning segments as it
	// goes, so a window's length doesn't delay them.
	DefaultWindow = 5 * time.Minute
	MaxWindow     = 30 * time.Minute

	DefaultPause = 500 * time.Millisecond
	DefaultGap   = time.Second

	// How often the window of live audio being spoken is run for its
	// partial text, by default
	DefaultLive = time.Second

	// The default threshold without voice activity detection. With it,
	// there's no threshold by default.
	DefaultThreshold = 0.01

	// The shortest pause the segmenter detects
	minPause = 100 * time.Millisecond

	// The shortest step between partial runs
	minStep = 250 * time.Millisecond
)

const (
	VADNone           VAD = iota // Silence is quiet audio
	VADQuality                   // Least aggressive: the most audio is speech
	VADLowBitrate                //
	VADAggressive                //
	VADVeryAggressive            // Most aggressive: the least audio is speech
)

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// Apply returns the options, with their defaults, or an error when an
// option isn't valid
func Apply(opt ...Opt) (*Opts, error) {
	o := &Opts{
		window: DefaultWindow,
		pause:  DefaultPause,
		gap:    DefaultGap,
		live:   DefaultLive,
	}
	for _, fn := range opt {
		if err := fn(o); err != nil {
			return nil, err
		}
	}
	if o.gap < o.pause {
		return nil, httpresponse.ErrBadRequest.Withf("gap %v is shorter than the pause %v", o.gap, o.pause)
	}
	if o.live > o.window {
		return nil, httpresponse.ErrBadRequest.Withf("live step %v is longer than the window %v", o.live, o.window)
	}
	return o, nil
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// WithWindow sets the longest audio a model runs on at once, which is cut
// at a pause. It's between one second and MaxWindow, and DefaultWindow by
// default.
func WithWindow(d time.Duration) Opt {
	return func(o *Opts) error {
		if d < time.Second || d > MaxWindow {
			return httpresponse.ErrBadRequest.Withf("window must be between 1s and %v, got %v", MaxWindow, d)
		}
		o.window = d
		return nil
	}
}

// WithSilence sets how silence is detected: audio is cut at pauses of at
// least pause, silence of at least gap isn't transcribed, and audio is
// silence where its RMS energy is below threshold (0.0-1.0). Zero for any
// of them is its default; for threshold that's DefaultThreshold, or none with
// voice activity detection.
func WithSilence(pause, gap time.Duration, threshold float64) Opt {
	return func(o *Opts) error {
		if pause != 0 && pause < minPause {
			return httpresponse.ErrBadRequest.Withf("pause must be at least %v, got %v", minPause, pause)
		}
		if gap < 0 {
			return httpresponse.ErrBadRequest.Withf("gap must be positive, got %v", gap)
		}
		if threshold < 0 || threshold > 1 {
			return httpresponse.ErrBadRequest.Withf("threshold must be between 0 and 1, got %v", threshold)
		}
		if pause != 0 {
			o.pause = pause
		}
		if gap != 0 {
			o.gap = gap
		}
		if threshold != 0 {
			o.threshold = threshold
		}
		return nil
	}
}

// For returns the options for audio, which is live or not. Live audio is
// cut into steps of the live option, so the window being spoken is run each
// step for its partial text.
func (o *Opts) For(live bool) *Opts {
	opts := *o
	opts.step = 0
	if live {
		opts.step = o.live
	}
	return &opts
}

// WithLive sets the step of live audio: how often the window being spoken
// is run for its partial text, or zero for never. It's at least 250ms, and
// DefaultLive by default.
func WithLive(d time.Duration) Opt {
	return func(o *Opts) error {
		if d != 0 && d < minStep {
			return httpresponse.ErrBadRequest.Withf("live step must be zero, or at least %v, got %v", minStep, d)
		}
		o.live = d
		return nil
	}
}

// WithTracer sets the tracer of an engine's and its models' methods, with a
// span for each window of audio the model runs on. Without it, or when it's
// nil, they aren't traced.
func WithTracer(tracer trace.Tracer) Opt {
	return func(o *Opts) error {
		o.tracer = tracer
		return nil
	}
}

// WithVAD sets voice activity detection, so silence is audio without speech,
// such as background noise, rather than quiet audio: pauses are found in
// noisy audio, and a gap of noise isn't transcribed. A threshold set with
// WithSilence still makes quiet audio silence. The default is VADNone.
func WithVAD(v VAD) Opt {
	return func(o *Opts) error {
		if v < VADNone || v > VADVeryAggressive {
			return httpresponse.ErrBadRequest.Withf("invalid voice activity detection %d", v)
		}
		o.vad = v
		return nil
	}
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// Tracer returns the tracer, or nil
func (o *Opts) Tracer() trace.Tracer {
	return o.tracer
}

// piece returns the longest piece of audio the segmenter cuts: the step,
// so a window being spoken is seen as it grows, or else the window
func (o *Opts) piece() time.Duration {
	if o.step > 0 {
		return o.step
	}
	return o.window
}

// segmenterOpts returns the segmenter's options
func (o *Opts) segmenterOpts() []media.Opt {
	// The segmenter's default threshold is DefaultThreshold, or none with
	// voice activity detection
	mode := media.ModeSilence
	switch o.vad {
	case VADQuality:
		mode = media.ModeVADQuality
	case VADLowBitrate:
		mode = media.ModeVADLowBitrate
	case VADAggressive:
		mode = media.ModeVADAggressive
	case VADVeryAggressive:
		mode = media.ModeVADVeryAggressive
	}
	return []media.Opt{
		media.WithSegments(o.piece()),
		media.WithMode(mode, o.pause, o.threshold),
	}
}
