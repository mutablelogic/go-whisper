package whisper_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"
	"unicode"

	// Packages
	audio "github.com/go-audio/audio"
	wav "github.com/go-audio/wav"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	whisper "github.com/mutablelogic/go-whisper/engine/whisper"
	inference "github.com/mutablelogic/go-whisper/inference"
	schema "github.com/mutablelogic/go-whisper/schema"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
)

const (
	modelTinyMulti = "ggml-tiny.bin"
	sampleEN       = "../../samples/jfk.wav"
	sampleFR       = "../../samples/OlivierL.wav"
	jfk            = "ask not what your country can do for you"
)

func Test_Transcribe_001(t *testing.T) {
	// Transcribe a file, with segments in order from the start
	assert := assert.New(t)
	model := load(t, modelTiny).(gowhisper.Transcriber)
	segments, err := transcribe(model, open(t, sampleEN), schema.TranscribeRequest{})
	if assert.NoError(err) && assert.NotEmpty(segments) {
		assert.Contains(words(segments), jfk)
		for i, s := range segments {
			assert.Equal(int32(i), s.Id)
			assert.LessOrEqual(s.Start, s.End)
			assert.Less(time.Duration(s.End), 12*time.Second)
		}
	}
}

func Test_Transcribe_002(t *testing.T) {
	// Silence isn't transcribed, and segments are timed from the start of
	// the audio
	assert := assert.New(t)
	model := load(t, modelTiny).(gowhisper.Transcriber)
	var runs []time.Duration
	whisper.OnRun(t, func(_ string, audio time.Duration) { runs = append(runs, audio) })
	r := audioOf(t, 3*time.Second, sampleEN)
	segments, err := transcribe(model, r, schema.TranscribeRequest{})
	if assert.NoError(err) && assert.NotEmpty(segments) {
		// One run, on the 11 seconds of speech
		if assert.Len(runs, 1) {
			assert.Less(runs[0], 12*time.Second)
		}
		assert.GreaterOrEqual(time.Duration(segments[0].Start), 3*time.Second)
		assert.Contains(words(segments), jfk)
	}
}

func Test_Transcribe_003(t *testing.T) {
	// Transcriptions on one model run at the same time
	assert := assert.New(t)
	model := load(t, modelTiny).(gowhisper.Transcriber)
	var wg sync.WaitGroup
	text := make([]string, 3)
	for i := range text {
		wg.Go(func() {
			segments, err := transcribe(model, open(t, sampleEN), schema.TranscribeRequest{})
			assert.NoError(err)
			text[i] = words(segments)
		})
	}
	wg.Wait()
	for _, text := range text {
		assert.Contains(text, jfk)
	}
}

func Test_Transcribe_004(t *testing.T) {
	// Errors: a cancelled context, fn's error, audio which isn't, an
	// unloaded model
	assert := assert.New(t)
	model := load(t, modelTiny).(gowhisper.Transcriber)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.ErrorIs(model.Transcribe(ctx, open(t, sampleEN), schema.TranscribeRequest{}, nil), context.Canceled)

	// Cancelled while running: whisper.cpp stops between its 30 second
	// chunks, so time one chunk (the 20s clip), then cancel the whole
	// sample early: it stops within two chunks
	start := time.Now()
	assert.NoError(model.Transcribe(context.Background(), frenchClip(t), schema.TranscribeRequest{}, nil))
	window := time.Since(start)
	ctx, cancel = context.WithTimeout(context.Background(), window/10)
	defer cancel()
	start = time.Now()
	assert.ErrorIs(model.Transcribe(ctx, open(t, sampleFR), schema.TranscribeRequest{}, nil), context.DeadlineExceeded)
	t.Log("one window", window, "cancelled after", time.Since(start))
	assert.Less(time.Since(start), 2*window)

	// fn's error is returned as it is, and stops the transcription
	for _, stop := range []error{errors.New("stop"), io.EOF} {
		calls := 0
		assert.ErrorIs(model.Transcribe(context.Background(), frenchClip(t), schema.TranscribeRequest{}, func(*schema.Segment) error {
			calls++
			return stop
		}), stop)
		assert.Equal(1, calls)
	}

	assert.ErrorIs(model.Transcribe(context.Background(), strings.NewReader("not audio"), schema.TranscribeRequest{}, nil), httpresponse.ErrBadRequest)
	broken := errors.New("broken")
	err := model.Transcribe(context.Background(), io.MultiReader(io.LimitReader(open(t, sampleEN), 64<<10), iotest.ErrReader(broken)), schema.TranscribeRequest{}, nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	assert.ErrorIs(err, broken)

	assert.NoError(model.Close())
	assert.ErrorIs(model.Transcribe(context.Background(), open(t, sampleEN), schema.TranscribeRequest{}, nil), httpresponse.ErrConflict)
}

func Test_Transcribe_010(t *testing.T) {
	// Segments arrive as whisper.cpp decodes each 30 seconds of a window,
	// not when the window ends
	assert := assert.New(t)
	model := load(t, modelTiny).(gowhisper.Transcriber)
	runs := 0
	whisper.OnRun(t, func(string, time.Duration) { runs++ })
	all, err := transcribe(model, open(t, sampleFR), schema.TranscribeRequest{})
	assert.NoError(err)
	assert.Equal(1, runs, "the sample is one window")

	// Stop at the first segments: the rest of the window isn't decoded
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var first []*schema.Segment
	assert.ErrorIs(model.Transcribe(ctx, open(t, sampleFR), schema.TranscribeRequest{}, func(s *schema.Segment) error {
		first = append(first, s)
		cancel()
		return nil
	}), context.Canceled)
	t.Log("segments", len(all), "before cancelling", len(first))
	assert.NotEmpty(first)
	assert.Less(len(first), len(all))
	assert.Less(time.Duration(first[len(first)-1].End), 31*time.Second)
}

func Test_Transcribe_005(t *testing.T) {
	// An English model doesn't translate, or transcribe another language
	assert := assert.New(t)
	model := load(t, modelTiny)
	ctx := context.Background()
	assert.ErrorIs(model.(gowhisper.Translator).Translate(ctx, open(t, sampleEN), schema.TranslateRequest{}, nil), httpresponse.ErrBadRequest)
	for _, language := range []string{"fr", "klingon"} {
		req := schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Language: ptr(language)}}
		assert.ErrorIs(model.(gowhisper.Transcriber).Transcribe(ctx, open(t, sampleEN), req, nil), httpresponse.ErrBadRequest, language)
	}
	req := schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Language: ptr("en")}}
	assert.NoError(model.(gowhisper.Transcriber).Transcribe(ctx, open(t, sampleEN), req, nil))
}

func Test_Transcribe_006(t *testing.T) {
	// A multilingual model transcribes French, and translates it into English
	assert := assert.New(t)
	model := load(t, modelTinyMulti)
	french, err := transcribe(model.(gowhisper.Transcriber), frenchClip(t), schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Language: ptr("fr")}})
	assert.NoError(err)
	var english []*schema.Segment
	assert.NoError(model.(gowhisper.Translator).Translate(context.Background(), frenchClip(t), schema.TranslateRequest{Language: ptr("fr")}, func(s *schema.Segment) error {
		english = append(english, s)
		return nil
	}))
	t.Log("fr:", joined(french))
	t.Log("en:", joined(english))
	assert.Regexp(`\b(je|le|la|les|et|est|de|des)\b`, strings.ToLower(joined(french)))
	assert.Regexp(`\b(the|and|is|of|to)\b`, strings.ToLower(joined(english)))
	assert.NotEqual(joined(french), joined(english))
	for _, segment := range english {
		assert.Equal("en", segment.Language)
	}
}

func Test_Transcribe_011(t *testing.T) {
	// Without a language, a multilingual model detects it for each segment
	assert := assert.New(t)
	model := load(t, modelTinyMulti)
	segments, err := transcribe(model.(gowhisper.Transcriber), frenchClip(t), schema.TranscribeRequest{})
	assert.NoError(err)
	if assert.NotEmpty(segments) {
		for _, segment := range segments {
			assert.Equal("fr", segment.Language)
		}
	}
}

func Test_Transcribe_007(t *testing.T) {
	// Runs are on the window of audio at most, and the prompt is for the
	// first run only: the text so far is the context for the next
	assert := assert.New(t)
	model := load(t, modelTiny, whisper.WithWindow(10*time.Second)).(gowhisper.Transcriber)
	var prompts []string
	whisper.OnRun(t, func(prompt string, audio time.Duration) {
		prompts = append(prompts, prompt)
		assert.LessOrEqual(audio, 10*time.Second)
	})
	_, err := transcribe(model, frenchClip(t), schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Prompt: ptr("Olivier")}})
	if assert.NoError(err) && assert.Greater(len(prompts), 1) {
		assert.Equal("Olivier", prompts[0])
		for _, prompt := range prompts[1:] {
			assert.Empty(prompt)
		}
	}
}

func Test_Transcribe_008(t *testing.T) {
	// Options set the longest window, the shortest silence which isn't
	// transcribed, and voice activity detection
	assert := assert.New(t)
	for _, test := range []struct {
		opt     []whisper.Opt
		parts   []any
		runs    int
		atLeast bool // At least runs, rather than exactly
		window  time.Duration
	}{
		{nil, []any{sampleEN, 3 * time.Second, sampleEN}, 2, false, 12 * time.Second},
		{[]whisper.Opt{whisper.WithSilence(0, 5*time.Second, 0)}, []any{sampleEN, 3 * time.Second, sampleEN}, 1, false, 30 * time.Second},
		{[]whisper.Opt{whisper.WithWindow(10 * time.Second)}, []any{clip{sampleFR, 20 * time.Second}}, 2, true, 10 * time.Second},
		// Hum is only silence with voice activity detection
		{nil, []any{sampleEN, hum(3 * time.Second), sampleEN}, 1, false, 30 * time.Second},
		{[]whisper.Opt{whisper.WithVAD(whisper.VADVeryAggressive)}, []any{sampleEN, hum(3 * time.Second), sampleEN}, 2, false, 12 * time.Second},
	} {
		model := load(t, modelTiny, test.opt...).(gowhisper.Transcriber)
		var runs []time.Duration
		whisper.OnRun(t, func(_ string, audio time.Duration) { runs = append(runs, audio) })
		_, err := transcribe(model, audioOf(t, test.parts...), schema.TranscribeRequest{})
		assert.NoError(err)
		t.Log(runs)
		assert.GreaterOrEqual(len(runs), test.runs)
		if !test.atLeast {
			assert.Len(runs, test.runs)
		}
		for _, run := range runs {
			assert.LessOrEqual(run, test.window)
		}
	}
}

func Test_Transcribe_009(t *testing.T) {
	// A transcribe task runs with the model the request names
	assert := assert.New(t)
	engine, err := whisper.New(modelDir(t, modelTiny))
	if !assert.NoError(err) {
		t.FailNow()
	}
	manager, err := inference.New(t.TempDir(), test.NewTaskManager(t), inference.WithEngine(engine))
	if !assert.NoError(err) {
		t.FailNow()
	}
	defer manager.Close()
	req := schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: strings.TrimSuffix(modelTiny, ".bin")}}
	var segments []*schema.Segment
	record, err := manager.Transcribe(context.Background(), open(t, sampleEN), req, func(s *schema.Segment) error {
		segments = append(segments, s)
		return nil
	})
	if !assert.NoError(err) {
		t.FailNow()
	}
	record, err = manager.Tasks().Wait(context.Background(), record.Id)
	if assert.NoError(err) && assert.NotEmpty(segments) {
		end := segments[len(segments)-1].End
		assert.Equal(schema.StateDone, record.State)
		assert.Contains(words(segments), jfk)
		assert.Greater(time.Duration(end), 10*time.Second)
		assert.Equal(&schema.Progress{Current: uint64(time.Duration(end).Milliseconds())}, record.Progress)
	}

	// An English model doesn't translate
	_, err = manager.Translate(context.Background(), open(t, sampleEN), schema.TranslateRequest{Model: req.Model}, nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// load returns a model, downloaded when it isn't there, unloaded after the test
func load(t *testing.T, name string, opt ...whisper.Opt) gowhisper.Instance {
	t.Helper()
	engine, err := whisper.New(modelDir(t, name), opt...)
	if err != nil {
		t.Fatal(err)
	}
	model, err := engine.Load(context.Background(), fileModel(name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { model.Close() })
	return model
}

// open returns a file, closed after the test
func open(t *testing.T, path string) io.Reader {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

// hum is a part of audio which is mains hum, not speech
type hum time.Duration

// clip is a part of audio which is the start of a file
type clip struct {
	path string
	d    time.Duration
}

// frenchClip returns the first 20 seconds of the French sample, which is
// long enough for the tests which don't need all of it
func frenchClip(t *testing.T) io.Reader {
	t.Helper()
	return audioOf(t, clip{sampleFR, 20 * time.Second})
}

// audioOf returns a WAV file of the parts in order: a file's samples for a
// path, silence for a duration, or hum. The files have the same format,
// and a file is first.
func audioOf(t *testing.T, parts ...any) io.Reader {
	t.Helper()
	var out *audio.IntBuffer
	var silence []time.Duration
	for _, part := range parts {
		switch part := part.(type) {
		case time.Duration:
			silence = append(silence, part)
			if out == nil {
				continue
			}
		case hum:
			rate := float64(out.Format.SampleRate)
			for i := range int(time.Duration(part).Seconds() * rate) {
				v := 1500*math.Sin(2*math.Pi*50*float64(i)/rate) + 600*math.Sin(2*math.Pi*100*float64(i)/rate)
				for range out.Format.NumChannels {
					out.Data = append(out.Data, int(v))
				}
			}
		case clip, string:
			path, d := "", time.Duration(0)
			if c, ok := part.(clip); ok {
				path, d = c.path, c.d
			} else {
				path = part.(string)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			buf, err := wav.NewDecoder(bytes.NewReader(data)).FullPCMBuffer()
			if err != nil {
				t.Fatal(err)
			}
			if out == nil {
				out = &audio.IntBuffer{Format: buf.Format, SourceBitDepth: buf.SourceBitDepth}
			}
			for _, d := range silence {
				out.Data = append(out.Data, make([]int, int(d.Seconds()*float64(out.Format.SampleRate*out.Format.NumChannels)))...)
			}
			silence = silence[:0]
			if n := int(d.Seconds() * float64(buf.Format.SampleRate*buf.Format.NumChannels)); d > 0 && n < len(buf.Data) {
				buf.Data = buf.Data[:n]
			}
			out.Data = append(out.Data, buf.Data...)
		}
	}
	for _, d := range silence {
		out.Data = append(out.Data, make([]int, int(d.Seconds()*float64(out.Format.SampleRate*out.Format.NumChannels)))...)
	}
	f, err := os.Create(filepath.Join(t.TempDir(), "audio.wav"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	enc := wav.NewEncoder(f, out.Format.SampleRate, out.SourceBitDepth, out.Format.NumChannels, 1)
	if err := enc.Write(out); err != nil {
		t.Fatal(err)
	}
	if err := enc.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(data)
}

func transcribe(model gowhisper.Transcriber, r io.Reader, req schema.TranscribeRequest) ([]*schema.Segment, error) {
	var segments []*schema.Segment
	err := model.Transcribe(context.Background(), r, req, func(s *schema.Segment) error {
		segments = append(segments, s)
		return nil
	})
	return segments, err
}

// words returns the text in lower case, without punctuation
func words(segments []*schema.Segment) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(joined(segments)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ")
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
