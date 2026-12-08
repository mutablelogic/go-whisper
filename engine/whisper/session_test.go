package whisper_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	// Packages
	wav "github.com/go-audio/wav"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	whisper "github.com/mutablelogic/go-whisper/engine/whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
)

const (
	modelTinyMulti = "ggml-tiny.bin"
	sampleEN       = "../../samples/jfk.wav"
	sampleFR       = "../../samples/OlivierL.wav"
)

func Test_Session_001(t *testing.T) {
	// Transcribe a sample, with segments timed from the offset
	assert := assert.New(t)
	model := load(t, modelTiny)
	session, err := model.(gowhisper.Transcriber).Transcription(schema.TranscribeRequest{})
	if !assert.NoError(err) {
		t.FailNow()
	}
	defer session.Close()

	audio := samples(t, sampleEN)
	var text []string
	for _, offset := range []time.Duration{0, time.Minute} {
		var segments []*schema.Segment
		audio.Offset = offset
		assert.NoError(session.Transcribe(context.Background(), audio, func(s *schema.Segment) error {
			segments = append(segments, s)
			return nil
		}))
		if assert.NotEmpty(segments) {
			assert.GreaterOrEqual(time.Duration(segments[0].Start), offset)
			assert.Greater(time.Duration(segments[len(segments)-1].End), offset+10*time.Second)
			text = append(text, joined(segments))
		}
	}
	if assert.Len(text, 2) {
		assert.Contains(strings.ToLower(text[0]), "ask not what your country can do for you")
		assert.Equal(text[0], text[1])
	}
}

func Test_Session_006(t *testing.T) {
	// The prompt is for the first run only, which isn't one with no audio or
	// a cancelled context
	assert := assert.New(t)
	model := load(t, modelTiny)
	session, err := model.(gowhisper.Transcriber).Transcription(schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Prompt: ptr("President Kennedy")}})
	if !assert.NoError(err) {
		t.FailNow()
	}
	defer session.Close()
	audio := samples(t, sampleEN)

	assert.NoError(session.Transcribe(context.Background(), gowhisper.Audio{SampleRate: audio.SampleRate}, nil))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.Error(session.Transcribe(ctx, audio, nil))
	assert.Equal("President Kennedy", whisper.SessionPrompt(session))

	assert.NoError(session.Transcribe(context.Background(), audio, nil))
	assert.Empty(whisper.SessionPrompt(session))
	assert.NoError(session.Transcribe(context.Background(), audio, nil))
}

func Test_Session_002(t *testing.T) {
	// Sessions on one model run at the same time
	assert := assert.New(t)
	model := load(t, modelTiny)
	audio := samples(t, sampleEN)
	var wg sync.WaitGroup
	text := make([]string, 3)
	for i := range text {
		wg.Go(func() {
			session, err := model.(gowhisper.Transcriber).Transcription(schema.TranscribeRequest{})
			if !assert.NoError(err) {
				return
			}
			defer session.Close()
			var segments []*schema.Segment
			assert.NoError(session.Transcribe(context.Background(), audio, func(s *schema.Segment) error {
				segments = append(segments, s)
				return nil
			}))
			text[i] = joined(segments)
		})
	}
	wg.Wait()
	for _, text := range text {
		assert.Contains(strings.ToLower(text), "ask not what your country can do for you")
	}
}

func Test_Session_003(t *testing.T) {
	// Errors: the sample rate, a cancelled context, fn's error, a closed
	// session, an unloaded model
	assert := assert.New(t)
	model := load(t, modelTiny)
	session, err := model.(gowhisper.Transcriber).Transcription(schema.TranscribeRequest{})
	if !assert.NoError(err) {
		t.FailNow()
	}
	audio := samples(t, sampleEN)

	wrong := audio
	wrong.SampleRate = 44100
	assert.ErrorIs(session.Transcribe(context.Background(), wrong, nil), httpresponse.ErrBadRequest)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.ErrorIs(session.Transcribe(ctx, audio, nil), context.Canceled)

	// Cancelled while running: the model stops early, in less than half the
	// time of a whole run
	long := audio
	for range 10 {
		long.Samples = append(long.Samples, audio.Samples...)
	}
	start := time.Now()
	assert.NoError(session.Transcribe(context.Background(), long, nil))
	whole := time.Since(start)
	ctx, cancel = context.WithTimeout(context.Background(), whole/10)
	defer cancel()
	start = time.Now()
	assert.ErrorIs(session.Transcribe(ctx, long, nil), context.DeadlineExceeded)
	t.Log("whole run", whole, "cancelled after", time.Since(start))
	assert.Less(time.Since(start), whole/2)

	errStop := errors.New("stop")
	calls := 0
	assert.ErrorIs(session.Transcribe(context.Background(), audio, func(*schema.Segment) error {
		calls++
		return errStop
	}), errStop)
	assert.Equal(1, calls)

	// Empty audio is nothing to do
	assert.NoError(session.Transcribe(context.Background(), gowhisper.Audio{SampleRate: audio.SampleRate}, nil))

	assert.NoError(session.Close())
	assert.NoError(session.Close())
	assert.ErrorIs(session.Transcribe(context.Background(), audio, nil), httpresponse.ErrConflict)

	session, err = model.(gowhisper.Transcriber).Transcription(schema.TranscribeRequest{})
	if assert.NoError(err) {
		assert.NoError(model.Close())
		assert.ErrorIs(session.Transcribe(context.Background(), audio, nil), httpresponse.ErrConflict)
		assert.NoError(session.Close())
	}
	_, err = model.(gowhisper.Transcriber).Transcription(schema.TranscribeRequest{})
	assert.ErrorIs(err, httpresponse.ErrConflict)
}

func Test_Session_004(t *testing.T) {
	// An English model doesn't translate, or transcribe another language
	assert := assert.New(t)
	model := load(t, modelTiny)
	_, err := model.(gowhisper.Translator).Translation(schema.TranslateRequest{})
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	_, err = model.(gowhisper.Transcriber).Transcription(schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Language: ptr("fr")}})
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	_, err = model.(gowhisper.Transcriber).Transcription(schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Language: ptr("klingon")}})
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	session, err := model.(gowhisper.Transcriber).Transcription(schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Language: ptr("en")}})
	if assert.NoError(err) {
		assert.NoError(session.Close())
	}
}

func Test_Session_005(t *testing.T) {
	// A multilingual model transcribes French, and translates it into English
	assert := assert.New(t)
	model := load(t, modelTinyMulti)
	audio := samples(t, sampleFR)
	audio.Samples = audio.Samples[:min(len(audio.Samples), 20*audio.SampleRate)]

	run := func(session gowhisper.Session, err error) string {
		if !assert.NoError(err) {
			return ""
		}
		defer session.Close()
		var segments []*schema.Segment
		assert.NoError(session.Transcribe(context.Background(), audio, func(s *schema.Segment) error {
			segments = append(segments, s)
			return nil
		}))
		return strings.ToLower(joined(segments))
	}
	french := run(model.(gowhisper.Transcriber).Transcription(schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Language: ptr("fr")}}))
	english := run(model.(gowhisper.Translator).Translation(schema.TranslateRequest{Language: ptr("fr")}))
	t.Log("fr:", french)
	t.Log("en:", english)
	assert.NotEmpty(french)
	assert.NotEmpty(english)
	assert.NotEqual(french, english)
	assert.Regexp(`\b(je|le|la|les|et|est|de|des)\b`, french)
	assert.Regexp(`\b(the|and|is|of|to)\b`, english)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// load returns a model, downloaded when it isn't there, unloaded after the test
func load(t *testing.T, name string) gowhisper.Instance {
	t.Helper()
	engine, err := whisper.New(modelDir(t, name))
	if err != nil {
		t.Fatal(err)
	}
	model, err := engine.Load(context.Background(), &schema.Model{Path: name})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { model.Close() })
	return model
}

// samples returns the samples of a mono 16 kHz WAV file
func samples(t *testing.T, path string) gowhisper.Audio {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	decoder := wav.NewDecoder(f)
	buf, err := decoder.FullPCMBuffer()
	if err != nil {
		t.Fatal(err)
	}
	if buf.Format.NumChannels != 1 {
		t.Fatal("not mono:", path)
	}
	return gowhisper.Audio{SampleRate: buf.Format.SampleRate, Samples: buf.AsFloat32Buffer().Data}
}

func joined(segments []*schema.Segment) string {
	var text []string
	for _, s := range segments {
		text = append(text, strings.TrimSpace(s.Text))
	}
	return strings.Join(text, " ")
}

func ptr[T any](v T) *T {
	return &v
}
