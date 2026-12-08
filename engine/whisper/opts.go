package whisper

import (
	"time"

	// Packages
	segmenter "github.com/mutablelogic/go-media/segmenter"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	trace "go.opentelemetry.io/otel/trace"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Opt is an option for the engine
type Opt func(*opts) error

// VAD is how aggressively voice activity detection decides audio isn't
// speech
type VAD int

// opts are how audio is segmented before the model runs on it
type opts struct {
	window    time.Duration // The longest audio the model runs on at once
	pause     time.Duration // The shortest pause audio is cut at
	gap       time.Duration // The shortest silence which isn't transcribed
	threshold float64       // RMS energy below which audio is silence, zero for the default
	vad       VAD           // Voice activity detection, or VADNone
	tracer    trace.Tracer  // Traces the engine's methods, when it isn't nil
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	// The longest audio the model runs on at once, by default and at most.
	// whisper.cpp slides its own 30 second window across it, but segments
	// are returned only when it ends.
	DefaultWindow = 5 * time.Minute
	MaxWindow     = 30 * time.Minute

	DefaultPause = 500 * time.Millisecond
	DefaultGap   = time.Second

	// The default threshold without voice activity detection. With it,
	// there's no threshold by default.
	DefaultThreshold = 0.01

	// The shortest pause the segmenter detects
	minPause = 100 * time.Millisecond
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

func applyOpts(opt ...Opt) (*opts, error) {
	o := &opts{
		window: DefaultWindow,
		pause:  DefaultPause,
		gap:    DefaultGap,
	}
	for _, fn := range opt {
		if err := fn(o); err != nil {
			return nil, err
		}
	}
	if o.gap < o.pause {
		return nil, httpresponse.ErrBadRequest.Withf("gap %v is shorter than the pause %v", o.gap, o.pause)
	}
	return o, nil
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// WithWindow sets the longest audio the model runs on at once, which is cut
// at a pause. It's between one second and MaxWindow, and DefaultWindow by
// default. A shorter window returns segments sooner.
func WithWindow(d time.Duration) Opt {
	return func(o *opts) error {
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
	return func(o *opts) error {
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

// WithTracer sets the tracer of the engine's and its models' methods, with a
// span for each window of audio the model runs on. Without it, or when it's
// nil, they aren't traced.
func WithTracer(tracer trace.Tracer) Opt {
	return func(o *opts) error {
		o.tracer = tracer
		return nil
	}
}

// WithVAD sets voice activity detection, so silence is audio without speech,
// such as background noise, rather than quiet audio: pauses are found in
// noisy audio, and a gap of noise isn't transcribed. A threshold set with
// WithSilence still makes quiet audio silence. The default is VADNone.
func WithVAD(v VAD) Opt {
	return func(o *opts) error {
		if v < VADNone || v > VADVeryAggressive {
			return httpresponse.ErrBadRequest.Withf("invalid voice activity detection %d", v)
		}
		o.vad = v
		return nil
	}
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// segmenterOpts returns the segmenter's options
func (o *opts) segmenterOpts() []segmenter.Opt {
	// The segmenter's default threshold is DefaultThreshold, or none with
	// voice activity detection
	mode := segmenter.ModeSilence
	switch o.vad {
	case VADQuality:
		mode = segmenter.ModeVADQuality
	case VADLowBitrate:
		mode = segmenter.ModeVADLowBitrate
	case VADAggressive:
		mode = segmenter.ModeVADAggressive
	case VADVeryAggressive:
		mode = segmenter.ModeVADVeryAggressive
	}
	return []segmenter.Opt{
		segmenter.WithSegments(o.window),
		segmenter.WithMode(mode, o.pause, o.threshold),
	}
}
