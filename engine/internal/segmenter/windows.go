package segmenter

import (
	"context"
	"errors"
	"io"
	"time"

	// Packages
	media "github.com/mutablelogic/go-media/segmenter"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// WindowFn is called with each window of audio, as mono samples at the
// sample rate, which start at a time from the start of the audio. The
// samples are only valid during the call. An error stops the audio.
type WindowFn func(start time.Duration, samples []float32) error

// runError is a WindowFn's error, which stops the segmenter
type runError struct{ err error }

// readErr reads the audio, and keeps the first error reading it, as the
// decoder ends the audio at any error, until go-media returns it
// (https://github.com/mutablelogic/go-media/issues/147)
type readErr struct {
	r   io.Reader
	err error
}

// readSeekErr is a readErr which seeks, as the decoder seeks a file
type readSeekErr struct {
	*readErr
	io.Seeker
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Windows decodes the audio read from r, in any format FFmpeg can decode,
// into mono samples at the sample rate, cuts it at pauses, and calls fn
// with each window of the pieces between them, as the audio is read. A
// window is at most the window option's length, and a gap of silence ends
// it, and isn't passed to fn. When the gap is no longer than the pause, a
// window ends once the pause has lasted it, rather than when the silence
// ends, so live audio's text doesn't wait for the speaker to start again.
//
// With a step, and partial isn't nil, partial is called with the window so
// far, each step while it's spoken, for text which its window's replaces.
// It's called at most half the time, so a slow model falls behind by
// skipping some. The audio is cut into steps, so a window which reaches its
// length is cut at a step, rather than a pause.
//
// Returns fn's or partial's error as it is, or the context's error, or
// ErrBadRequest when the audio can't be read or decoded.
func (o *Opts) Windows(ctx context.Context, r io.Reader, sampleRate int, fn, partial WindowFn) error {
	reader := &readErr{r: r}
	var source io.Reader = reader
	if seeker, ok := r.(io.Seeker); ok {
		source = &readSeekErr{reader, seeker}
	}
	seg, err := media.NewReader(source, sampleRate, o.segmenterOpts()...)
	if err != nil {
		return httpresponse.ErrBadRequest.Withf("can't decode the audio: %v", err)
	}
	defer seg.Close()

	// Join the pieces between pauses into windows
	var window struct {
		start   time.Duration
		samples []float32
		silence time.Duration // The silence at the window's end so far
		speech  int           // The samples before it
	}
	run := func() error {
		if len(window.samples) == 0 {
			return nil
		}
		defer func() { window.samples, window.silence = window.samples[:0], 0 }()
		if err := fn(window.start, window.samples); err != nil {
			return runError{err}
		}
		return nil
	}
	// A partial run waits as long after the last as it took, so it takes
	// at most half the time
	var partials struct {
		ended time.Time
		took  time.Duration
	}
	runPartial := func() error {
		if partial == nil || o.step == 0 || len(window.samples) == 0 || time.Since(partials.ended) < partials.took {
			return nil
		}
		started := time.Now()
		if err := partial(window.start, window.samples); err != nil {
			return runError{err}
		}
		partials.ended = time.Now()
		partials.took = partials.ended.Sub(started)
		return nil
	}
	var failed bool // A window failed, so an error isn't from decoding
	err = seg.Decode(ctx, func(s *media.Segment) (err error) {
		defer func() { failed = err != nil }()
		// Silence is cut into pieces of a step, or the window's length, so
		// a gap is the silence at the window's end, across its pieces. It
		// isn't passed to fn.
		silence := s.Class == media.ClassSilence
		switch {
		case silence && len(window.samples) == 0:
			return nil
		case silence && window.silence+s.Duration >= o.gap:
			window.samples = window.samples[:window.speech]
			return run()
		case !silence && s.Start+s.Duration-window.start > o.window:
			if err := run(); err != nil {
				return err
			}
		}
		if len(window.samples) == 0 {
			window.start = s.Start
		}
		// The samples are only valid during the callback
		window.samples = append(window.samples, s.Samples...)
		if silence {
			window.silence += s.Duration
		} else {
			window.silence, window.speech = 0, len(window.samples)
		}

		// Speech shorter than a piece ended at a pause, which has lasted
		// the pause so far. The silence comes when it ends, which for live
		// audio is when the speaker starts again, so when the pause is a
		// gap already, the window runs now. Speech as long as a piece is
		// still being spoken, so a step's partial text is returned.
		switch {
		case silence:
			return nil
		case s.Duration < o.piece() && o.gap <= o.pause:
			return run()
		case s.Duration >= o.piece():
			return runPartial()
		}
		return nil
	})
	switch {
	case reader.err != nil && !failed && ctx.Err() == nil:
		// The decoder ends the audio when it can't be read
		return httpresponse.ErrBadRequest.Withf("can't read the audio: %w", reader.err)
	case err == nil || errors.Is(err, io.EOF):
		err = run()
	case !failed && ctx.Err() == nil:
		return httpresponse.ErrBadRequest.Withf("can't decode the audio: %w", err)
	}

	// Return fn's error as it is, even io.EOF
	var fnErr runError
	switch {
	case errors.As(err, &fnErr):
		return fnErr.err
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, io.EOF):
		return nil
	default:
		return err
	}
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

func (e runError) Error() string { return e.err.Error() }

// Read reads the audio, and keeps the first error other than io.EOF
func (r *readErr) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) && r.err == nil {
		r.err = err
	}
	return n, err
}
