package parakeet

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	sys "github.com/mutablelogic/go-whisper/sys/parakeet"
	attribute "go.opentelemetry.io/otel/attribute"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// stopError is fn's error, which stops the transcription
type stopError struct{ err error }

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// centisecond is the unit of Parakeet's times
const centisecond = 10 * time.Millisecond

// onRun is called before each run of the model, for tests
var onRun func(samples []float32)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Transcribe reads audio from r, and calls fn with each segment of text in
// the audio's language. Parakeet detects the language, and can't be told
// it, or report it, so a language is only checked against those it supports,
// and the segments have none. Parakeet has no prompt or temperature, so they're
// ignored, and it doesn't diarize.
func (m *Model) Transcribe(ctx context.Context, r io.Reader, req schema.TranscribeRequest, fn gowhisper.SegmentFn) (err error) {
	ctx, endSpan := otel.StartSpan(m.opts.Tracer(), ctx, "parakeet.Transcribe",
		attribute.String("arg.req", types.Stringify(req)),
	)
	defer func() { endSpan(err) }()

	// Parakeet detects the language, so one it supports is accepted, and not
	// passed on
	if req.Language != nil && !(schema.Model{Languages: m.languages}).HasLanguage(*req.Language) {
		return httpresponse.ErrBadRequest.Withf("model doesn't support %q", *req.Language)
	}
	if req.Diarize != nil && *req.Diarize {
		return httpresponse.ErrBadRequest.With("model can't diarize")
	}

	opts, err := m.opts.For(req.Window, req.Gap)
	if err != nil {
		return err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.ctx == nil {
		return httpresponse.ErrConflict.With("model is unloaded")
	}
	state := sys.Parakeet_init_state(m.ctx)
	if state == nil {
		return httpresponse.ErrInternalError.With("parakeet can't create a state")
	}
	defer sys.Parakeet_free_state(state)

	// Parakeet returns segments as it decodes them, so they're passed on
	// then. An error from fn stops the run.
	var id int32
	var stop error
	var start time.Duration // The start of the window the model runs on
	params := sys.DefaultFullParams()
	params.SetStateAbortCallback(state, func() bool {
		return stop != nil || ctx.Err() != nil
	})
	params.SetStateSegmentCallback(state, func(n int) {
		total := state.NumSegments()
		for i := max(total-n, 0); i < total && stop == nil; i++ {
			segment := &schema.Segment{
				Id:    id,
				Start: schema.Timestamp(start + time.Duration(state.SegmentT0(i))*centisecond),
				End:   schema.Timestamp(start + time.Duration(state.SegmentT1(i))*centisecond),
				Text:  text(state.SegmentText(i)),
			}
			id++
			if fn != nil {
				if err := fn(segment); err != nil {
					stop = stopError{err}
				}
			}
		}
	})

	// Run the model on each window of the audio, as it's read
	err = opts.Windows(ctx, r, sys.SampleRate, func(at time.Duration, samples []float32) (err error) {
		duration := time.Duration(len(samples)) * time.Second / sys.SampleRate
		_, endSpan := otel.StartSpan(m.opts.Tracer(), ctx, "parakeet.Window",
			attribute.String("start", at.String()),
			attribute.String("duration", duration.String()),
		)
		defer func() { endSpan(err) }()
		start = at
		if onRun != nil {
			onRun(samples)
		}
		if err := sys.Parakeet_full_with_state(m.ctx, state, params, samples); err != nil {
			if stop != nil {
				return stop
			} else if ctx.Err() != nil {
				return ctx.Err()
			}
			return httpresponse.ErrInternalError.With(err.Error())
		} else if stop != nil {
			return stop
		}
		return ctx.Err()
	})

	// Return fn's error as it is, even io.EOF
	if fnErr, ok := errors.AsType[stopError](err); ok {
		return fnErr.err
	}
	return err
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

func (e stopError) Error() string { return e.err.Error() }

///////////////////////////////////////////////////////////////////////////////
// PRIVATE FUNCTIONS

// text returns a segment's text with a leading space, as whisper.cpp's
// segments have, so the texts of segments put together have spaces
// between them
func text(s string) string {
	if s == "" || strings.HasPrefix(s, " ") {
		return s
	}
	return " " + s
}
