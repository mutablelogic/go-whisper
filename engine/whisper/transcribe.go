package whisper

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
	sys "github.com/mutablelogic/go-whisper/sys/whisper"
	attribute "go.opentelemetry.io/otel/attribute"
)

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// onRun is called before each run of the model, for tests
var onRun func(params *sys.FullParams, samples []float32)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Transcribe reads audio from r, and calls fn with each segment of text in
// the audio's language
func (m *Model) Transcribe(ctx context.Context, r io.Reader, req schema.TranscribeRequest, fn gowhisper.SegmentFn) (err error) {
	ctx, endSpan := otel.StartSpan(m.opts.Tracer(), ctx, "whisper.Transcribe",
		attribute.String("arg.req", types.Stringify(req)),
	)
	defer func() { endSpan(err) }()
	return m.transcribe(ctx, r, req.TranslateRequest, false, req.Diarize != nil && *req.Diarize, fn)
}

// Translate reads audio from r, and calls fn with each segment of English
// text. The model must be multilingual.
func (m *Model) Translate(ctx context.Context, r io.Reader, req schema.TranslateRequest, fn gowhisper.SegmentFn) (err error) {
	ctx, endSpan := otel.StartSpan(m.opts.Tracer(), ctx, "whisper.Translate",
		attribute.String("arg.req", types.Stringify(req)),
	)
	defer func() { endSpan(err) }()
	return m.transcribe(ctx, r, req, true, false, fn)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// transcribe segments the audio at pauses, and runs the model on windows of
// those segments, skipping silence. Each call has its own state, so calls run at
// the same time, and the text so far is the context for the next segment.
func (m *Model) transcribe(ctx context.Context, r io.Reader, req schema.TranslateRequest, translate, diarize bool, fn gowhisper.SegmentFn) error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.ctx == nil {
		return httpresponse.ErrConflict.With("model is unloaded")
	}

	// Parameters, windows and state
	opts, err := m.opts.For(req.Window, req.Gap, req.Step)
	if err != nil {
		return err
	}
	params, err := m.params(req, translate, diarize)
	if err != nil {
		return err
	}
	defer params.Close()
	state := sys.Whisper_init_state(m.ctx)
	if state == nil {
		return httpresponse.ErrInternalError.With("whisper.cpp can't create a state")
	}
	defer sys.Whisper_free_state(state)

	// whisper.cpp returns segments as it decodes them, every 30 seconds of a
	// window, so they're passed on then. An error from fn stops the run.
	var id int32
	var stop error
	var window struct {
		start time.Duration // The start of the window the model runs on
	}
	params.SetStateAbortCallback(state, func() bool {
		return stop != nil || ctx.Err() != nil
	})
	params.SetStateSegmentCallback(state, func(n int) {
		// The language of the text: English, for a translation, or the
		// language of the window, given or detected as it's run
		language := "en"
		if !translate {
			language = sys.Whisper_lang_str(state.LangId())
		}
		total := state.NumSegments()
		for i := max(total-n, 0); i < total && stop == nil; i++ {
			segment := &schema.Segment{
				Id:          id,
				Start:       schema.Timestamp(window.start + state.SegmentT0(i)),
				End:         schema.Timestamp(window.start + state.SegmentT1(i)),
				Text:        state.SegmentText(i),
				SpeakerTurn: state.SegmentSpeakerTurnNext(i),
				Language:    language,
			}
			id++
			if fn != nil {
				if err := fn(segment); err != nil {
					stop = stopError{err}
				}
			}
		}
	})

	// Partial text is run on a state of its own, without context, so it
	// isn't the context of the next window, or of the next partial run
	var partial struct {
		state  *sys.State
		params sys.FullParams
	}
	defer func() {
		if partial.state != nil {
			sys.Whisper_free_state(partial.state)
			partial.params.Close()
		}
	}()
	partialFn := func(start time.Duration, samples []float32) error {
		if fn == nil {
			return nil
		}
		if partial.state == nil {
			params, err := m.params(req, translate, false)
			if err != nil {
				return err
			}
			state := sys.Whisper_init_state(m.ctx)
			if state == nil {
				params.Close()
				return httpresponse.ErrInternalError.With("whisper.cpp can't create a state")
			}
			params.SetNoContext(true)
			params.SetStateAbortCallback(state, func() bool {
				return stop != nil || ctx.Err() != nil
			})
			partial.state, partial.params = state, params
		}
		if err := sys.Whisper_full_with_state(m.ctx, partial.state, partial.params, samples); err != nil {
			if stop != nil {
				return stop
			} else if ctx.Err() != nil {
				return ctx.Err()
			}
			return httpresponse.ErrInternalError.With(err.Error())
		}
		var text strings.Builder
		for i := range partial.state.NumSegments() {
			text.WriteString(partial.state.SegmentText(i))
		}
		language := "en"
		if !translate {
			language = sys.Whisper_lang_str(partial.state.LangId())
		}
		if err := fn(&schema.Segment{
			Id:       id,
			Start:    schema.Timestamp(start),
			End:      schema.Timestamp(start + time.Duration(len(samples))*time.Second/sys.SampleRate),
			Text:     text.String(),
			Language: language,
			Partial:  true,
		}); err != nil {
			return stopError{err}
		}
		return nil
	}

	// Run the model on each window of the audio, as it's read, and on the
	// window so far for partial text
	err = opts.Windows(ctx, r, sys.SampleRate, func(start time.Duration, samples []float32) (err error) {
		duration := time.Duration(len(samples)) * time.Second / sys.SampleRate
		_, endSpan := otel.StartSpan(m.opts.Tracer(), ctx, "whisper.Window",
			attribute.String("start", start.String()),
			attribute.String("duration", duration.String()),
		)
		defer func() { endSpan(err) }()
		window.start = start
		if onRun != nil {
			onRun(&params, samples)
		}
		if err := sys.Whisper_full_with_state(m.ctx, state, params, samples); err != nil {
			if stop != nil {
				return stop
			} else if ctx.Err() != nil {
				return ctx.Err()
			}
			return httpresponse.ErrInternalError.With(err.Error())
		} else if stop != nil {
			return stop
		} else if ctx.Err() != nil {
			return ctx.Err()
		}

		// The state keeps the text so far as the context for the next run,
		// so the prompt is for the first one: whisper.cpp would add it again
		params.SetPrompt("")
		return nil
	}, partialFn)

	// Return fn's error as it is, even io.EOF
	if fnErr, ok := errors.AsType[stopError](err); ok {
		return fnErr.err
	}
	return err
}

// params returns the parameters for a request
func (m *Model) params(req schema.TranslateRequest, translate, diarize bool) (sys.FullParams, error) {
	// The language is detected unless set
	language := "auto"
	if req.Language != nil && *req.Language != "" {
		language = strings.ToLower(*req.Language)
	}
	if language != "auto" && sys.Whisper_lang_id(language) < 0 {
		return sys.FullParams{}, httpresponse.ErrBadRequest.Withf("unknown language %q", language)
	}
	if !sys.Whisper_is_multilingual(m.ctx) {
		if translate {
			return sys.FullParams{}, httpresponse.ErrBadRequest.With("model can't translate")
		}
		if language != "auto" && language != "en" && language != "english" {
			return sys.FullParams{}, httpresponse.ErrBadRequest.Withf("model can't transcribe %q", language)
		}
		language = "en"
	}

	params := sys.DefaultFullParams(sys.SAMPLING_GREEDY)
	params.SetLanguage(language)
	params.SetTranslate(translate)
	params.SetDiarize(diarize)
	if req.Temperature != nil {
		params.SetTemperature(float32(*req.Temperature))
	}
	if req.Prompt != nil {
		params.SetPrompt(*req.Prompt)
	}
	return params, nil
}

///////////////////////////////////////////////////////////////////////////////
// TYPES

// stopError is fn's error, which stops the segmenter
type stopError struct{ err error }

func (e stopError) Error() string { return e.err.Error() }
