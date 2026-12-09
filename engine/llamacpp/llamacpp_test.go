package llamacpp_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	llamacpp "github.com/mutablelogic/go-whisper/engine/llamacpp"
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

const (
	modelsDir = "../../build/models"
	hfURL     = "https://huggingface.co/"
)

// testModel is a text to speech model: its repository, and its two files
type testModel struct {
	id, repo, model, mmproj string
}

var (
	tinyVoca = testModel{"tiny-voca-F32", "ggml-org/tiny-voca-GGUF", "tiny-voca-F32.gguf", "mmproj-tiny-voca-F32.gguf"}
	soprano  = testModel{"Soprano-1.1-80M-Q8_0", "ggml-org/Soprano-1.1-80M-GGUF", "Soprano-1.1-80M-Q8_0.gguf", "mmproj-Soprano-1.1-80M-F16.gguf"}
	kokoro   = testModel{"Kokoro-82M-F32", "ggml-org/Kokoro-82M-GGUF", "Kokoro-82M-F32.gguf", "mmproj-Kokoro-82M-F16.gguf"}
)

func Test_Engine_001(t *testing.T) {
	// The engine needs a directory
	assert := assert.New(t)
	e, err := llamacpp.New(t.TempDir())
	if assert.NoError(err) {
		assert.Equal(schema.EngineLlamaCpp, e.Name())
	}
	_, err = llamacpp.New(filepath.Join(t.TempDir(), "missing"))
	assert.Error(err)

	// A model needs a model file and an mmproj, which are there
	load := func(files ...string) error {
		model := &schema.Model{Id: "test"}
		for _, file := range files {
			model.Files = append(model.Files, schema.ModelFile{Path: file})
		}
		_, err := e.Load(context.Background(), model)
		return err
	}
	assert.ErrorIs(load(), httpresponse.ErrBadRequest)
	assert.ErrorIs(load("model.gguf"), httpresponse.ErrBadRequest)
	assert.ErrorIs(load("mmproj-model.gguf"), httpresponse.ErrBadRequest)
	assert.ErrorIs(load("model.gguf", "mmproj-model.gguf"), httpresponse.ErrNotFound)
	assert.ErrorIs(load("../model.gguf", "mmproj-model.gguf"), httpresponse.ErrBadRequest)
}

func Test_Catalog_001(t *testing.T) {
	// Each model has a unique id, a model file named by it and an mmproj in
	// the same repository, is owned by the engine, and speaks, and may clone
	assert := assert.New(t)
	e, err := llamacpp.New(t.TempDir())
	require.NoError(t, err)
	models, err := e.Catalog(context.Background())
	if !assert.NoError(err) || !assert.NotEmpty(models) {
		t.FailNow()
	}
	ids := make(map[string]bool)
	for _, model := range models {
		assert.False(ids[model.Id], model.Id)
		ids[model.Id] = true
		assert.Equal(schema.EngineLlamaCpp, model.OwnedBy)
		assert.Equal(schema.CapabilitySpeak, model.Capabilities[0])
		assert.Subset([]schema.Capability{schema.CapabilitySpeak, schema.CapabilityClone}, model.Capabilities)
		assert.NotEmpty(model.Languages, model.Id)
		if assert.Len(model.Files, 2, model.Id) {
			assert.True(strings.HasSuffix(model.Files[0].URL, "/"+model.Id+".gguf"), model.Files[0].URL)
			assert.Equal(filepath.Dir(model.Files[0].URL), filepath.Dir(model.Files[1].URL))
			assert.True(strings.HasPrefix(filepath.Base(model.Files[1].URL), "mmproj-"), model.Files[1].URL)
		}
	}
	assert.True(ids[tinyVoca.id])
	assert.True(ids[soprano.id])
	assert.True(ids["Qwen3-TTS-12Hz-1.7B-Base-Q4_K_M"])
}

func Test_Catalog_002(t *testing.T) {
	// The catalog's voices, the first the default, are the model's own,
	// once it's loaded. Kokoro's only when it's downloaded already, as it's
	// large.
	e, err := llamacpp.New(t.TempDir())
	require.NoError(t, err)
	models, err := e.Catalog(context.Background())
	require.NoError(t, err)
	for _, m := range []testModel{tinyVoca, soprano, kokoro} {
		t.Run(m.id, func(t *testing.T) {
			if m == kokoro {
				if _, err := os.Stat(filepath.Join(modelsDir, m.mmproj)); err != nil {
					t.Skip("Kokoro isn't downloaded")
				}
			}
			i := slices.IndexFunc(models, func(model schema.Model) bool { return model.Id == m.id })
			require.GreaterOrEqual(t, i, 0)
			speaker := load(t, m)
			assert.ElementsMatch(t, models[i].Voices, speaker.Voices())
			assert.Equal(t, slices.Contains(models[i].Capabilities, schema.CapabilityClone), speaker.(*llamacpp.Model).Clones(), "clone")
			if len(models[i].Voices) > 0 {
				assert.Equal(t, models[i].Voices[0], speaker.Voices()[0], "default")
			}
		})
	}
}

func Test_Speak_001(t *testing.T) {
	// The text is spoken, as a WAV, with its progress before each write,
	// and the result
	assert := assert.New(t)
	model := load(t, tinyVoca)
	var buf bytes.Buffer
	var progress schema.SpeakResult
	result, err := model.Speak(context.Background(), &buf, schema.SpeakRequest{Model: tinyVoca.id, Text: "Hello, world"}, func(r schema.SpeakResult) error {
		assert.Greater(r.Samples, progress.Samples)
		progress = r
		return nil
	})
	require.NoError(t, err)
	assert.Equal(24000, result.SampleRate)
	assert.Equal(1, result.Channels)
	assert.Equal(progress.SampleRate, result.SampleRate)
	assert.Equal(progress.Samples, result.Samples)
	assert.Greater(result.Duration, 0.2)
	assert.True(bytes.HasPrefix(buf.Bytes(), []byte("RIFF")))
	assert.Equal(44+2*int(result.Samples), buf.Len())
	t.Log(result)

	// Or as MP3, and a format which isn't one is refused
	buf.Reset()
	_, err = model.Speak(context.Background(), &buf, schema.SpeakRequest{Model: tinyVoca.id, Text: "Hello, world", Format: schema.FormatMP3}, nil)
	require.NoError(t, err)
	assert.Greater(buf.Len(), 1000)
	_, err = model.Speak(context.Background(), &buf, schema.SpeakRequest{Model: tinyVoca.id, Text: "Hello, world", Format: "ogg"}, nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
}

func Test_VoiceList(t *testing.T) {
	assert := assert.New(t)
	assert.Equal("M2", llamacpp.VoiceList([]string{"M2"}))
	assert.Equal("M2 and F2", llamacpp.VoiceList([]string{"M2", "F2"}))
	assert.Equal("a, b and c", llamacpp.VoiceList([]string{"a", "b", "c"}))
	assert.Equal("a, b, c, d, e and 2 more", llamacpp.VoiceList([]string{"a", "b", "c", "d", "e", "f", "g"}))
}

func Test_Speak_002(t *testing.T) {
	// A voice of the model's is spoken, one which isn't goes to its
	// template, when it has one, or is refused, and so is a request without
	// text or with a negative speed
	assert := assert.New(t)
	speak := func(model gowhisper.Speaker, req schema.SpeakRequest) error {
		if req.Text == "" {
			req.Text = "Hello"
		}
		_, err := model.Speak(context.Background(), nil, req, nil)
		return err
	}
	model := load(t, tinyVoca)
	assert.Len(model.Voices(), 2)
	assert.Contains(model.Voices(), "F2")
	assert.Empty(load(t, soprano).Voices(), "one voice")
	assert.NoError(speak(model, schema.SpeakRequest{Voice: "F2"}), "predefined")
	assert.NoError(speak(model, schema.SpeakRequest{Voice: "nobody"}), "to the template")
	assert.NoError(speak(model, schema.SpeakRequest{Speed: 1.5}))
	assert.ErrorIs(speak(model, schema.SpeakRequest{Speed: -1}), httpresponse.ErrBadRequest)
	assert.ErrorIs(speak(model, schema.SpeakRequest{Text: " "}), httpresponse.ErrBadRequest)
	err := speak(load(t, soprano), schema.SpeakRequest{Voice: "nobody"})
	assert.ErrorIs(err, httpresponse.ErrBadRequest, "no template")
	assert.ErrorContains(err, "has one voice")
}

func Test_Speak_005(t *testing.T) {
	// A model has its own voices, and a model which doesn't clone voices
	// refuses a clip
	assert := assert.New(t)
	model := load(t, tinyVoca)
	assert.Equal([]string{"M2", "F2"}, model.Voices())
	assert.False(model.(*llamacpp.Model).Clones())
	_, err := model.Speak(context.Background(), nil, schema.SpeakRequest{Text: "Hello", Clip: &schema.Voice{Path: "../../samples/jfk.wav"}}, nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	assert.False(load(t, soprano).(*llamacpp.Model).Clones())
}

func Test_Speak_003(t *testing.T) {
	// The progress function's error stops it, and a cancelled context stops it,
	// or its wait while it speaks another request
	assert := assert.New(t)
	model := load(t, tinyVoca)
	errStop := errors.New("stop")
	req := schema.SpeakRequest{Model: tinyVoca.id, Text: "Hello, world"}
	spoken, err := model.Speak(context.Background(), nil, req, func(schema.SpeakResult) error {
		return errStop
	})
	assert.ErrorIs(err, errStop)
	assert.Positive(spoken.Duration, "the duration of what was spoken")

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = model.Speak(cancelled, nil, req, nil)
	assert.ErrorIs(err, context.Canceled)

	// While it speaks another request, the wait is cancelled with the
	// context
	release := model.(*llamacpp.Model).Hold()
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error)
	go func() {
		_, err := model.Speak(ctx, nil, req, nil)
		result <- err
	}()
	cancel()
	select {
	case err := <-result:
		assert.ErrorIs(err, context.Canceled)
	case <-time.After(5 * time.Second):
		release()
		t.Fatal("the wait wasn't cancelled")
	}
	release()

	// Once it's closed, it doesn't speak
	require.NoError(t, model.Close())
	assert.NoError(model.Close())
	_, err = model.Speak(context.Background(), nil, req, nil)
	assert.ErrorIs(err, httpresponse.ErrServiceUnavailable)
}

func Test_Speak_004(t *testing.T) {
	// The same seed speaks the same audio, of a model which samples its
	// backbone, whose sampler is seeded from the time, in seconds, when it
	// isn't seeded
	assert := assert.New(t)
	model := load(t, soprano)
	speak := func(seed uint32) []byte {
		var buf bytes.Buffer
		_, err := model.Speak(context.Background(), &buf, schema.SpeakRequest{Model: soprano.id, Text: "Hello, world", Seed: &seed, Format: schema.FormatPCM}, nil)
		require.NoError(t, err)
		return buf.Bytes()
	}
	for _, seed := range []uint32{0, 42, math.MaxUint32} {
		first := speak(seed)
		time.Sleep(1100 * time.Millisecond)
		assert.Equal(first, speak(seed), "seed %d", seed)
	}
}

func Test_Sentences_001(t *testing.T) {
	// Text is split into sentences, at their ends and paragraphs' ends,
	// with short ones joined to the next, and lines joined in a paragraph
	assert := assert.New(t)
	for text, want := range map[string][]string{
		"":              {},
		"  ":            {},
		"Hello":         {"Hello"},
		"Hello. World.": {"Hello. World."},
		"The quick brown fox jumps. Over the lazy dog, it said.":    {"The quick brown fox jumps.", "Over the lazy dog, it said."},
		"Is this the first sentence? \"Yes, it is!\" Then a third.": {"Is this the first sentence?", "\"Yes, it is!\" Then a third."},
		"Dr. Smith went to Washington today. He stayed.":            {"Dr. Smith went to Washington today.", "He stayed."},
		"A list of things\nAnother line of text here":               {"A list of things Another line of text here"},
		"The first paragraph of text\n\nThe second paragraph":       {"The first paragraph of text.", "The second paragraph"},
		"A heading\n  \t\nThe body of the text, which follows it.":  {"A heading.", "The body of the text, which follows it."},
		"Then, \"Sonnet 18\"\n\nShall I compare thee?":              {"Then, \"Sonnet 18\".", "Shall I compare thee?"},
		"It comes from Hamlet:\n\nTo be, or not to be.":             {"It comes from Hamlet:", "To be, or not to be."},
		"Is it a question?\n\nIt is.":                               {"Is it a question?", "It is."},
		"見出し\n\n本文です。":                                              {"見出し。", "本文です。"},
		"Text which is wrapped\n      mid-sentence, and indented.":  {"Text which is wrapped mid-sentence, and indented."},
		"To be, or not to be,\nthat is the question:\r\nWhether.":   {"To be, or not to be, that is the question: Whether."},
		"Version 1.5 is out now, with fixes. Update it.":            {"Version 1.5 is out now, with fixes.", "Update it."},
		"これは日本語の文章です。これは二つ目の文章です。":                                  {"これは日本語の文章です。これは二つ目の文章です。"},
	} {
		got := llamacpp.Sentences(text)
		if len(want) == 0 {
			assert.Empty(got, text)
		} else {
			assert.Equal(want, got, text)
		}
	}
}

func Test_Sentences_002(t *testing.T) {
	// Blank lines aren't sentences, and a long run of them is quick to skip
	assert := assert.New(t)
	assert.Equal([]string{"Hello. World."}, llamacpp.Sentences("\n\n\nHello. World.\n\n"))
	start := time.Now()
	assert.Equal([]string{"Hello. World."}, llamacpp.Sentences(strings.Repeat("\n", 1<<20)+"Hello. World."))
	assert.Less(time.Since(start), time.Second)
}

func Test_Sentences_003(t *testing.T) {
	// A paragraph without stops is split at a line's end, once it's a
	// chunk long
	assert := assert.New(t)
	line := strings.Repeat("la ", 33) + "la" // 101 characters
	got := llamacpp.Sentences(strings.Repeat(line+"\n", 7))
	if assert.Len(got, 3) {
		assert.Len(got[0], 3*len(line)+2, "three lines, joined")
		assert.Len(got[2], len(line), "the last line")
	}
}

func Test_Chunks_001(t *testing.T) {
	// The first sentence is spoken on its own, then chunks of at least
	// twice the one before, of at most 300 characters, unless a sentence is
	// longer
	assert := assert.New(t)
	sentence := strings.Repeat("x", 29) + "." // 30 characters
	long := strings.Repeat("y", 349) + "."
	join := func(n int) string { return strings.TrimSpace(strings.Repeat(sentence+" ", n)) }
	assert.Empty(llamacpp.Chunks(nil))
	assert.Equal([]string{sentence}, llamacpp.Chunks([]string{sentence}))
	assert.Equal([]string{join(1), join(2), join(4), join(8), join(9), join(1)}, llamacpp.Chunks(strings.Fields(join(25))))
	assert.Equal([]string{sentence, long, sentence}, llamacpp.Chunks([]string{sentence, long, sentence}))
}

func Test_ContextSize_001(t *testing.T) {
	// A request's context is the model's, at most 4096 positions
	assert := assert.New(t)
	assert.Equal(uint32(512), llamacpp.ContextSize(512))
	assert.Equal(uint32(1024), llamacpp.ContextSize(1024))
	assert.Equal(uint32(4096), llamacpp.ContextSize(32768))
	assert.Equal(uint32(4096), llamacpp.ContextSize(0), "not known")
}

///////////////////////////////////////////////////////////////////////////////
// HELPERS

// load returns the model, downloaded to the models directory when it isn't
// there, and unloaded after the test. Skipped with -short.
func load(t *testing.T, m testModel) gowhisper.Speaker {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping model download in short mode")
	}
	for _, name := range []string{m.model, m.mmproj} {
		if _, err := os.Stat(filepath.Join(modelsDir, name)); err == nil {
			continue
		}
		require.NoError(t, os.MkdirAll(modelsDir, 0o755))
		if err := download(hfURL+m.repo+"/resolve/main/"+name, filepath.Join(modelsDir, name)); err != nil {
			t.Skip("can't download the model:", err)
		}
	}
	e, err := llamacpp.New(modelsDir)
	require.NoError(t, err)
	model, err := e.Load(context.Background(), &schema.Model{Id: m.id, Files: []schema.ModelFile{{Path: m.model}, {Path: m.mmproj}}})
	require.NoError(t, err)
	t.Cleanup(func() { model.Close() })
	return model.(gowhisper.Speaker)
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

func Test_Speakable_001(t *testing.T) {
	// Addresses are said in the language: a web address without its
	// scheme, www, query, fragment or trailing slash, and the text's
	// punctuation after it is kept
	assert := assert.New(t)
	for _, c := range []struct{ language, text, want string }{
		{"en", "See http://www.apache.org/licenses/ for more.", "See apache dot org slash licenses for more."},
		{"EN", "Go to https://github.com/mutablelogic/go-whisper.", "Go to github dot com slash mutablelogic slash go whisper."},
		{"en", "(www.example.com/a/file.html?x=1#top)", "(example dot com slash a slash file dot html)"},
		{"en", "Mail jo.bloggs@example.co.uk, today", "Mail jo dot bloggs at example dot co dot uk, today"},
		{"de", "Siehe https://www.apache.org/licenses/.", "Siehe apache Punkt org Schrägstrich licenses."},
		{"fr", "Écrivez à info@exemple.fr", "Écrivez à info arobase exemple point fr"},
		{"", "See http://www.apache.org/licenses/ for more.", "See apache.org for more."},
		{"xx", "Mail jo@example.com", "Mail jo@example.com"},
		{"en", "Version 2.0, and e.g. this, aren't addresses.", "Version 2.0, and e.g. this, aren't addresses."},
	} {
		assert.Equal(c.want, llamacpp.Speakable(c.text, c.language), c.text)
	}
}
