package whisper

import (
	"context"
	"strings"
	"sync"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	sys "github.com/mutablelogic/go-whisper/sys/whisper"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// session transcribes or translates audio with a model, using its own state
type session struct {
	mu     sync.Mutex // One transcription at a time
	model  *Model
	state  *sys.State
	params sys.FullParams
	id     int32 // The next segment's id
}

var _ gowhisper.Session = (*session)(nil)

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// Transcription returns a session which transcribes audio, in its language
func (m *Model) Transcription(req schema.TranscribeRequest) (gowhisper.Session, error) {
	return m.newSession(req.TranslateRequest, false, req.Diarize != nil && *req.Diarize)
}

// Translation returns a session which translates audio into English. The
// model must be multilingual.
func (m *Model) Translation(req schema.TranslateRequest) (gowhisper.Session, error) {
	return m.newSession(req, true, false)
}

func (m *Model) newSession(req schema.TranslateRequest, translate, diarize bool) (*session, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.ctx == nil {
		return nil, httpresponse.ErrConflict.With("model is unloaded")
	}

	// The language is detected unless set
	multilingual := sys.Whisper_is_multilingual(m.ctx)
	language := "auto"
	if req.Language != nil && *req.Language != "" {
		language = strings.ToLower(*req.Language)
	}
	if language != "auto" && sys.Whisper_lang_id(language) < 0 {
		return nil, httpresponse.ErrBadRequest.Withf("unknown language %q", language)
	}
	if !multilingual {
		if translate {
			return nil, httpresponse.ErrBadRequest.With("model can't translate")
		}
		if language != "auto" && language != "en" && language != "english" {
			return nil, httpresponse.ErrBadRequest.Withf("model can't transcribe %q", language)
		}
		language = "en"
	}

	// Parameters
	params := sys.DefaultFullParams(sys.SAMPLING_GREEDY)
	params.SetLanguage(language)
	params.SetTranslate(translate)
	params.SetDiarize(diarize)
	if req.Temperature != nil {
		params.SetTemperature(float32(*req.Temperature))
	}
	if req.Prompt != nil && *req.Prompt != "" {
		params.SetPrompt(*req.Prompt)
	}

	// State
	state := sys.Whisper_init_state(m.ctx)
	if state == nil {
		params.Close()
		return nil, httpresponse.ErrInternalError.With("whisper.cpp can't create a state")
	}
	return &session{model: m, state: state, params: params}, nil
}

// Close frees the session. It can be called more than once.
func (s *session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != nil {
		sys.Whisper_free_state(s.state)
		s.state = nil
		s.params.Close()
	}
	return nil
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Transcribe runs the model on the audio, and calls fn with each segment,
// timed from the start of the stream. It returns the context's error when
// cancelled, and fn's error when fn returns one.
func (s *session) Transcribe(ctx context.Context, audio gowhisper.Audio, fn gowhisper.SegmentFn) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == nil {
		return httpresponse.ErrConflict.With("session is closed")
	}
	if audio.SampleRate != sys.SampleRate {
		return httpresponse.ErrBadRequest.Withf("sample rate is %d Hz, not %d Hz", audio.SampleRate, sys.SampleRate)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(audio.Samples) == 0 {
		return nil
	}

	// Run the model, unless it's unloaded, stopping when ctx is cancelled
	if err := s.run(ctx, audio.Samples); err != nil {
		return err
	}

	// Emit the segments
	for i := range s.state.NumSegments() {
		segment := &schema.Segment{
			Id:          s.id,
			Start:       schema.Timestamp(audio.Offset + s.state.SegmentT0(i)),
			End:         schema.Timestamp(audio.Offset + s.state.SegmentT1(i)),
			Text:        s.state.SegmentText(i),
			SpeakerTurn: s.state.SegmentSpeakerTurnNext(i),
		}
		s.id++
		if fn != nil {
			if err := fn(segment); err != nil {
				return err
			}
		}
	}
	return nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

func (s *session) run(ctx context.Context, samples []float32) error {
	s.model.mu.RLock()
	defer s.model.mu.RUnlock()
	if s.model.ctx == nil {
		return httpresponse.ErrConflict.With("model is unloaded")
	}
	s.params.SetStateAbortCallback(s.state, func() bool {
		return ctx.Err() != nil
	})
	err := sys.Whisper_full_with_state(s.model.ctx, s.state, s.params, samples)
	s.params.SetStateAbortCallback(s.state, nil)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return httpresponse.ErrInternalError.With(err.Error())
	}

	// The state keeps the text so far as the context for the next run, so the
	// prompt is only for the first one: whisper.cpp adds it again on every run
	s.params.SetPrompt("")
	return nil
}
