package whisper

import (
	"time"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Opt is an option for the engine
type Opt func(*opts) error

// opts are how audio is segmented before the model runs on it
type opts struct {
	window    time.Duration // The longest audio the model runs on at once
	pause     time.Duration // The shortest pause audio is cut at
	gap       time.Duration // The shortest silence which isn't transcribed
	threshold float64       // RMS energy below which audio is silence
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	// whisper.cpp runs on 30 seconds of audio at a time
	DefaultWindow = 30 * time.Second

	DefaultPause     = 500 * time.Millisecond
	DefaultGap       = time.Second
	DefaultThreshold = 0.01

	// The shortest pause the segmenter detects
	minPause = 100 * time.Millisecond
)

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

func applyOpts(opt ...Opt) (*opts, error) {
	o := &opts{
		window:    DefaultWindow,
		pause:     DefaultPause,
		gap:       DefaultGap,
		threshold: DefaultThreshold,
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
// at a pause. It's at most DefaultWindow, which is the default.
func WithWindow(d time.Duration) Opt {
	return func(o *opts) error {
		if d < time.Second || d > DefaultWindow {
			return httpresponse.ErrBadRequest.Withf("window must be between 1s and %v, got %v", DefaultWindow, d)
		}
		o.window = d
		return nil
	}
}

// WithSilence sets how silence is detected: audio is cut at pauses of at
// least pause, silence of at least gap isn't transcribed, and audio is
// silence where its RMS energy is below threshold (0.0-1.0). Zero for any
// of them is its default.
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
