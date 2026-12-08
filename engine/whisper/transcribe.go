package whisper

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	segmenter "github.com/mutablelogic/go-media/segmenter"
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
	ctx, endSpan := otel.StartSpan(m.opts.tracer, ctx, "whisper.Transcribe",
		attribute.String("arg.req", types.Stringify(req)),
	)
	defer func() { endSpan(err) }()
	return m.transcribe(ctx, r, req.TranslateRequest, false, req.Diarize != nil && *req.Diarize, fn)
}

// Translate reads audio from r, and calls fn with each segment of English
// text. The model must be multilingual.
func (m *Model) Translate(ctx context.Context, r io.Reader, req schema.TranslateRequest, fn gowhisper.SegmentFn) (err error) {
	ctx, endSpan := otel.StartSpan(m.opts.tracer, ctx, "whisper.Translate",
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

	// Parameters and state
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
		start   time.Duration
		samples []float32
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

	// Decode and segment the audio
	reader := &readErr{r: r}
	var source io.Reader = reader
	if seeker, ok := r.(io.Seeker); ok {
		source = &readSeekErr{reader, seeker}
	}
	seg, err := segmenter.NewReader(source, sys.SampleRate, m.opts.segmenterOpts()...)
	if err != nil {
		return httpresponse.ErrBadRequest.Withf("can't decode the audio: %v", err)
	}
	defer seg.Close()

	// Join the pieces between pauses into windows, and run the model on each
	// window. A gap of silence ends a window, and isn't transcribed.
	run := func() (err error) {
		if len(window.samples) == 0 {
			return nil
		}
		duration := time.Duration(len(window.samples)) * time.Second / sys.SampleRate
		_, endSpan := otel.StartSpan(m.opts.tracer, ctx, "whisper.Window",
			attribute.String("start", window.start.String()),
			attribute.String("duration", duration.String()),
		)
		defer func() { endSpan(err) }()
		defer func() { window.samples = window.samples[:0] }()
		if onRun != nil {
			onRun(&params, window.samples)
		}
		if err := sys.Whisper_full_with_state(m.ctx, state, params, window.samples); err != nil {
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
	}
	var failed bool // A window failed, so an error isn't from decoding
	err = seg.Decode(ctx, func(s *segmenter.Segment) (err error) {
		defer func() { failed = err != nil }()
		silence := s.Class == segmenter.ClassSilence
		switch {
		case silence && (len(window.samples) == 0 || s.Duration >= m.opts.gap):
			return run()
		case !silence && s.Start+s.Duration-window.start > m.opts.window:
			if err := run(); err != nil {
				return err
			}
		}
		if len(window.samples) == 0 {
			window.start = s.Start
		}
		// The samples are only valid during the callback
		window.samples = append(window.samples, s.Samples...)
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
	var fnErr stopError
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

func (e stopError) Error() string { return e.err.Error() }

// Read reads the audio, and keeps the first error other than io.EOF
func (r *readErr) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) && r.err == nil {
		r.err = err
	}
	return n, err
}
