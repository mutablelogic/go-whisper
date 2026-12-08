package parakeet_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	// Packages
	audio "github.com/go-audio/audio"
	wav "github.com/go-audio/wav"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	parakeet "github.com/mutablelogic/go-whisper/engine/parakeet"
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

const (
	modelsDir = "../../build/models"
	modelURL  = "https://huggingface.co/ggml-org/parakeet-GGUF/resolve/main/"
	modelId   = "ggml-parakeet-tdt-0.6b-v3-q4_0"
	sampleEN  = "../../samples/jfk.wav"
	sampleFR  = "../../samples/OlivierL.wav"
	jfk       = "ask not what your country can do for you"
)

func Test_Engine_001(t *testing.T) {
	// The engine needs a directory, and valid options
	assert := assert.New(t)
	e, err := parakeet.New(t.TempDir())
	if assert.NoError(err) {
		assert.Equal(schema.EngineParakeet, e.Name())
	}
	_, err = parakeet.New(filepath.Join(t.TempDir(), "missing"))
	assert.Error(err)
	_, err = parakeet.New(t.TempDir(), parakeet.WithWindow(time.Millisecond))
	assert.ErrorIs(err, httpresponse.ErrBadRequest)

	// A model which isn't there isn't loaded
	_, err = e.Load(context.Background(), &schema.Model{Id: "missing", Files: []schema.ModelFile{{Path: "missing.bin"}}})
	assert.ErrorIs(err, httpresponse.ErrNotFound)
	_, err = e.Load(context.Background(), &schema.Model{})
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
}

func Test_Catalog_001(t *testing.T) {
	// Each model has a unique id, an hf:// file named by it, is owned by the
	// engine, and only transcribes
	assert := assert.New(t)
	e, err := parakeet.New(t.TempDir())
	require.NoError(t, err)
	models, err := e.Catalog(context.Background())
	if !assert.NoError(err) || !assert.NotEmpty(models) {
		t.FailNow()
	}
	ids := make(map[string]bool)
	for _, model := range models {
		assert.False(ids[model.Id], model.Id)
		ids[model.Id] = true
		assert.Equal(schema.EngineParakeet, model.OwnedBy)
		if assert.Len(model.Files, 1) {
			assert.Equal("hf://ggml-org/parakeet-GGUF/"+model.Id+".bin", model.Files[0].URL)
		}
		assert.Equal([]schema.Capability{schema.CapabilityTranscribe}, model.Capabilities)
	}
	assert.True(ids[modelId])

	// A returned model can be changed
	models[0].Capabilities[0] = schema.CapabilityDiarize
	again, err := e.Catalog(context.Background())
	if assert.NoError(err) {
		assert.Equal(schema.CapabilityTranscribe, again[0].Capabilities[0])
	}
}

func Test_Transcribe_001(t *testing.T) {
	// English is transcribed, in a window, with segments in its time
	assert := assert.New(t)
	model := load(t)
	runs := 0
	parakeet.OnRun(t, func(time.Duration) { runs++ })
	segments, err := transcribe(model, open(t, sampleEN), schema.TranscribeRequest{})
	if !assert.NoError(err) || !assert.NotEmpty(segments) {
		t.FailNow()
	}
	t.Log(segments)
	assert.Equal(1, runs)
	assert.Contains(words(segments), jfk)
	for i, segment := range segments {
		assert.Equal(int32(i), segment.Id)
		assert.True(strings.HasPrefix(segment.Text, " "), segment.Text)
		assert.LessOrEqual(segment.Start, segment.End)
		assert.Less(time.Duration(segment.End), 12*time.Second)
	}
	for _, language := range []string{"auto", "AUTO", ""} {
		segments, err = transcribe(model, open(t, sampleEN), request(language))
		if assert.NoError(err, language) {
			assert.Contains(words(segments), jfk, language)
		}
	}
}

func Test_Transcribe_002(t *testing.T) {
	// Setting the language, and diarizing, are errors
	assert := assert.New(t)
	model := load(t)
	for _, language := range []string{"en", "ja"} {
		_, err := transcribe(model, open(t, sampleEN), request(language))
		assert.ErrorIs(err, httpresponse.ErrBadRequest, language)
	}
	diarize := true
	_, err := transcribe(model, open(t, sampleEN), schema.TranscribeRequest{Diarize: &diarize})
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	_, err = transcribe(model, strings.NewReader("not audio"), schema.TranscribeRequest{})
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
}

func Test_Transcribe_003(t *testing.T) {
	// French is transcribed, as Parakeet detects it
	assert := assert.New(t)
	model := load(t)
	segments, err := transcribe(model, open(t, sampleFR), schema.TranscribeRequest{})
	if assert.NoError(err) && assert.NotEmpty(segments) {
		t.Log(joined(segments))
		assert.Regexp(`\b(je|le|la|les|et|est|de|des)\b`, strings.ToLower(joined(segments)))
	}
}

func Test_Transcribe_004(t *testing.T) {
	// Speech after a gap of silence is a window of its own, timed from the
	// start of the audio
	assert := assert.New(t)
	model := load(t)
	var runs []time.Duration
	parakeet.OnRun(t, func(d time.Duration) { runs = append(runs, d) })
	segments, err := transcribe(model, speech(t, sampleEN, 3*time.Second, sampleEN), schema.TranscribeRequest{})
	if !assert.NoError(err) || !assert.NotEmpty(segments) {
		t.FailNow()
	}
	t.Log(runs)
	assert.Len(runs, 2)
	assert.Equal(2, strings.Count(words(segments), jfk))
	last := segments[len(segments)-1]
	assert.Greater(time.Duration(last.Start), 14*time.Second)
	assert.Less(time.Duration(last.End), 26*time.Second)
}

func Test_Transcribe_005(t *testing.T) {
	// Transcriptions run at the same time, with the model, and an error from
	// fn, or cancelling, stops them
	assert := assert.New(t)
	model := load(t)
	var wg sync.WaitGroup
	texts := make([]string, 3)
	errs := make([]error, 3)
	for i := range texts {
		wg.Go(func() {
			var segments []*schema.Segment
			segments, errs[i] = transcribe(model, open(t, sampleEN), schema.TranscribeRequest{})
			texts[i] = words(segments)
		})
	}
	wg.Wait()
	for i := range texts {
		assert.NoError(errs[i])
		assert.Contains(texts[i], jfk)
	}

	// fn's error is returned as it is
	err := model.Transcribe(context.Background(), open(t, sampleEN), schema.TranscribeRequest{}, func(*schema.Segment) error {
		return io.EOF
	})
	assert.ErrorIs(err, io.EOF)

	// Cancelling stops it
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = model.Transcribe(ctx, open(t, sampleEN), schema.TranscribeRequest{}, nil)
	assert.ErrorIs(err, context.Canceled)

	// A closed model doesn't transcribe
	assert.NoError(model.Close())
	assert.NoError(model.Close())
	_, err = transcribe(model, open(t, sampleEN), schema.TranscribeRequest{})
	assert.ErrorIs(err, httpresponse.ErrConflict)
}

///////////////////////////////////////////////////////////////////////////////
// HELPERS

// load returns the model, downloaded when it isn't there, unloaded after
// the test
func load(t *testing.T) gowhisper.Transcriber {
	t.Helper()
	name := modelId + ".bin"
	if _, err := os.Stat(filepath.Join(modelsDir, name)); err != nil {
		require.NoError(t, os.MkdirAll(modelsDir, 0o755))
		if err := download(modelURL+name, filepath.Join(modelsDir, name)); err != nil {
			t.Skip("can't download the model:", err)
		}
	}
	e, err := parakeet.New(modelsDir)
	require.NoError(t, err)
	model, err := e.Load(context.Background(), &schema.Model{Id: modelId, Files: []schema.ModelFile{{Path: name}}})
	require.NoError(t, err)
	t.Cleanup(func() { model.Close() })
	return model.(gowhisper.Transcriber)
}

func download(url, path string) error {
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func request(language string) schema.TranscribeRequest {
	return schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Language: &language}}
}

func transcribe(model gowhisper.Transcriber, r io.Reader, req schema.TranscribeRequest) ([]*schema.Segment, error) {
	var segments []*schema.Segment
	err := model.Transcribe(context.Background(), r, req, func(s *schema.Segment) error {
		segments = append(segments, s)
		return nil
	})
	return segments, err
}

// open returns a file, closed after the test
func open(t *testing.T, path string) io.Reader {
	t.Helper()
	f, err := os.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { f.Close() })
	return f
}

// speech returns a WAV file of the parts in order: a file's samples for a
// path, or silence for a duration. The files have the same format.
func speech(t *testing.T, parts ...any) io.Reader {
	t.Helper()
	var out *audio.IntBuffer
	for _, part := range parts {
		switch part := part.(type) {
		case string:
			data, err := os.ReadFile(part)
			require.NoError(t, err)
			buf, err := wav.NewDecoder(bytes.NewReader(data)).FullPCMBuffer()
			require.NoError(t, err)
			if out == nil {
				out = &audio.IntBuffer{Format: buf.Format, SourceBitDepth: buf.SourceBitDepth}
			}
			out.Data = append(out.Data, buf.Data...)
		case time.Duration:
			out.Data = append(out.Data, make([]int, int(part.Seconds()*float64(out.Format.SampleRate*out.Format.NumChannels)))...)
		}
	}
	f, err := os.Create(filepath.Join(t.TempDir(), "audio.wav"))
	require.NoError(t, err)
	t.Cleanup(func() { f.Close() })
	enc := wav.NewEncoder(f, out.Format.SampleRate, out.SourceBitDepth, out.Format.NumChannels, 1)
	require.NoError(t, enc.Write(out))
	require.NoError(t, enc.Close())
	_, err = f.Seek(0, io.SeekStart)
	require.NoError(t, err)
	return f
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

func Test_Transcribe_006(t *testing.T) {
	// With a step, there's partial text of a window being spoken, before its
	// segments, which are as they are without one
	assert := assert.New(t)
	model := load(t)
	step := time.Second
	segments, err := transcribe(model, open(t, sampleEN), schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Step: &step}})
	if !assert.NoError(err) {
		t.FailNow()
	}
	var partials, final []*schema.Segment
	for _, segment := range segments {
		if segment.Partial {
			partials = append(partials, segment)
		} else {
			final = append(final, segment)
		}
	}
	t.Log(partials)
	assert.NotEmpty(partials)
	assert.Contains(words(final), jfk)
	for i, segment := range final {
		assert.Equal(int32(i), segment.Id)
	}
}
