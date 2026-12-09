package llamacpp_test

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	// Packages
	llamacpp "github.com/mutablelogic/go-whisper/sys/llamacpp"
	parakeet "github.com/mutablelogic/go-whisper/sys/parakeet"
	assert "github.com/stretchr/testify/assert"
)

// Text to speech models, downloaded once to build/models
var (
	soprano = speechModel{
		repo:   "https://huggingface.co/ggml-org/Soprano-1.1-80M-GGUF/resolve/main/",
		model:  "Soprano-1.1-80M-Q8_0.gguf",       // 85MB
		mmproj: "mmproj-Soprano-1.1-80M-F16.gguf", // 61MB
	}
	tinyVoca = speechModel{
		repo:   "https://huggingface.co/ggml-org/tiny-voca-GGUF/resolve/main/",
		model:  "tiny-voca-F32.gguf",        // 12MB
		mmproj: "mmproj-tiny-voca-F32.gguf", // 14MB
	}
	kokoro = speechModel{
		repo:   "https://huggingface.co/ggml-org/Kokoro-82M-GGUF/resolve/main/",
		model:  "Kokoro-82M-F32.gguf",        // 62MB
		mmproj: "mmproj-Kokoro-82M-F16.gguf", // 208MB
	}
	qwen3 = speechModel{
		repo:   "https://huggingface.co/ggml-org/Qwen3-TTS-12Hz-1.7B-Base-GGUF/resolve/main/",
		model:  "Qwen3-TTS-12Hz-1.7B-Base-Q4_K_M.gguf",      // 1036MB
		mmproj: "mmproj-Qwen3-TTS-12Hz-1.7B-Base-Q8_0.gguf", // 446MB
	}
)

const (
	speechText = "The quick brown fox jumps over the lazy dog."

	// A few sentences
	speechLongText = "The quick brown fox jumps over the lazy dog. " +
		"A journey of a thousand miles begins with a single step. " +
		"All that glitters is not gold, and not all those who wander are lost."

	// Downloaded by the parakeet tests, used to check what was said
	parakeetModel = "ggml-parakeet-tdt-0.6b-v3-q4_0.bin"

	// The speaker reference for cloning, and what is said in it
	jfkSample = "../../samples/jfk.wav"
	jfkText   = "And so, my fellow Americans, ask not what your country can do for you, ask what you can do for your country."
)

type speechModel struct {
	repo, model, mmproj string
}

///////////////////////////////////////////////////////////////////////////////
// SOPRANO: plain text, one voice, no streaming

func TestSpeechSoprano(t *testing.T) {
	speech, model := loadSpeech(t, soprano)

	t.Run("Info", func(t *testing.T) {
		info := speech.Info()
		t.Logf("%+v", info)
		assert.Equal(t, "soprano", info.Type)
		assert.Equal(t, 32000, info.SampleRate)
		assert.Equal(t, 1, info.Channels)
		assert.Empty(t, info.Voices)
		assert.False(t, info.Template)
	})

	t.Run("Prompt", func(t *testing.T) {
		prompt, err := speech.Prompt(speechText, "", "")
		assert.NoError(t, err)
		assert.Equal(t, speechText, prompt)
	})

	t.Run("Speak", func(t *testing.T) {
		samples, rate, calls := speak(t, speech, model, speechText, llamacpp.DefaultSpeakParams())
		assert.Equal(t, 1, calls)
		checkSpeech(t, speechText, samples, rate)
	})

	t.Run("Stream", func(t *testing.T) {
		// Soprano's decoder needs the whole utterance, so it streams in one chunk
		params := llamacpp.DefaultSpeakParams()
		params.Stream = true
		samples, rate, calls := speak(t, speech, model, speechLongText, params)
		assert.GreaterOrEqual(t, calls, 1)
		checkSpeech(t, speechLongText, samples, rate)
	})

	t.Run("Stop", func(t *testing.T) {
		lctx, sampler := speechContext(t, model)
		errStop := errors.New("stop")
		_, err := speech.Speak(context.Background(), lctx, sampler, speechText, llamacpp.DefaultSpeakParams(), func([]float32, int) error {
			return errStop
		})
		assert.ErrorIs(t, err, errStop)
	})

	t.Run("Cancel", func(t *testing.T) {
		lctx, sampler := speechContext(t, model)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := speech.Speak(ctx, lctx, sampler, speechText, llamacpp.DefaultSpeakParams(), func([]float32, int) error {
			return nil
		})
		assert.ErrorIs(t, err, context.Canceled)
	})

	t.Run("CancelStream", func(t *testing.T) {
		// Cancelled before the prompt: nothing is generated, though Soprano
		// gives no audio until the end of a stream
		lctx, sampler := speechContext(t, model)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		params := llamacpp.DefaultSpeakParams()
		params.Stream = true
		frames, err := speech.Speak(ctx, lctx, sampler, speechLongText, params, func([]float32, int) error {
			return nil
		})
		assert.ErrorIs(t, err, context.Canceled)
		assert.Zero(t, frames)
	})

	t.Run("Unsupported", func(t *testing.T) {
		lctx, sampler := speechContext(t, model)
		params := llamacpp.DefaultSpeakParams()
		params.Speed = 1.5 // Soprano has no speed control
		_, err := speech.Speak(context.Background(), lctx, sampler, speechText, params, func([]float32, int) error { return nil })
		assert.Error(t, err)
	})

	t.Run("NoVoice", func(t *testing.T) {
		_, err := speech.Voice("nobody")
		assert.Error(t, err)
	})
}

///////////////////////////////////////////////////////////////////////////////
// TINY-VOCA: phonemes from the tts template, two voices

func TestSpeechTinyVoca(t *testing.T) {
	speech, model := loadSpeech(t, tinyVoca)

	t.Run("Info", func(t *testing.T) {
		info := speech.Info()
		t.Logf("%+v", info)
		assert.Equal(t, "tiny-voca", info.Type)
		assert.True(t, info.Template)
		assert.ElementsMatch(t, []string{"M2", "F2"}, info.Voices)
	})

	t.Run("Prompt", func(t *testing.T) {
		prompt, err := speech.Prompt("The meeting moved to 3:30 pm.", "", "")
		assert.NoError(t, err)
		t.Log(prompt)
		assert.NotContains(t, prompt, "3:30")
		assert.NotContains(t, prompt, "meeting")
	})

	for _, name := range speech.Info().Voices {
		t.Run("Speak_"+name, func(t *testing.T) {
			voice, err := speech.Voice(name)
			if !assert.NoError(t, err) {
				t.FailNow()
			}
			defer voice.Close()
			assert.Equal(t, name, voice.Name())
			params := llamacpp.DefaultSpeakParams()
			params.Speaker = voice
			samples, rate, _ := speak(t, speech, model, speechText, params)
			checkSpeech(t, speechText, samples, rate)
		})
	}

	t.Run("SpeakDefault", func(t *testing.T) {
		samples, rate, _ := speak(t, speech, model, speechText, llamacpp.DefaultSpeakParams())
		checkSpeech(t, speechText, samples, rate)
	})

	t.Run("Speed", func(t *testing.T) {
		params := llamacpp.DefaultSpeakParams()
		normal, _, _ := speak(t, speech, model, speechText, params)
		params.Speed = 2.0
		fast, _, _ := speak(t, speech, model, speechText, params)
		t.Log(len(normal), "samples at 1x,", len(fast), "at 2x")
		assert.Less(t, len(fast), len(normal)*3/4)
	})
}

///////////////////////////////////////////////////////////////////////////////
// KOKORO: English phonemes from the tts template, many voices

func TestSpeechKokoro(t *testing.T) {
	speech, model := loadSpeech(t, kokoro)

	t.Run("Info", func(t *testing.T) {
		info := speech.Info()
		t.Logf("%s, %d Hz, %d voices, template %v", info.Type, info.SampleRate, len(info.Voices), info.Template)
		assert.Equal(t, "kokoro", info.Type)
		assert.Equal(t, 24000, info.SampleRate)
		assert.True(t, info.Template)
		assert.Contains(t, info.Voices, "af_heart")
		assert.Contains(t, info.Voices, "bm_george")
	})

	t.Run("Prompt", func(t *testing.T) {
		prompt, err := speech.Prompt("It costs $12.50 in 1990.", "", "af_heart")
		assert.NoError(t, err)
		t.Log(prompt)
		assert.NotContains(t, prompt, "12")
		assert.NotContains(t, prompt, "costs")
	})

	for _, name := range []string{"af_heart", "bm_george"} {
		t.Run("Speak_"+name, func(t *testing.T) {
			voice, err := speech.Voice(name)
			if !assert.NoError(t, err) {
				t.FailNow()
			}
			defer voice.Close()
			params := llamacpp.DefaultSpeakParams()
			params.Speaker = voice
			samples, rate, _ := speak(t, speech, model, speechLongText, params)
			checkSpeech(t, speechLongText, samples, rate)
		})
	}

	t.Run("SpeakDefault", func(t *testing.T) {
		samples, rate, _ := speak(t, speech, model, speechText, llamacpp.DefaultSpeakParams())
		checkSpeech(t, speechText, samples, rate)
	})

	t.Run("SpeakVoiceName", func(t *testing.T) {
		// A predefined voice by name, without loading it
		params := llamacpp.DefaultSpeakParams()
		params.Voice = "bm_george"
		samples, rate, _ := speak(t, speech, model, speechText, params)
		checkSpeech(t, speechText, samples, rate)
	})

	t.Run("SpeakTemplateVoice", func(t *testing.T) {
		// A voice name which isn't predefined goes only to the template, and
		// the default voice speaks. Kokoro's template reads the accent from
		// the name, so the words aren't checked
		params := llamacpp.DefaultSpeakParams()
		params.Voice = "not-predefined"
		samples, _, _ := speak(t, speech, model, speechText, params)
		assert.NotEmpty(t, samples)
	})
}

///////////////////////////////////////////////////////////////////////////////
// QWEN3-TTS: languages, streaming, voice cloning

func TestSpeechQwen3(t *testing.T) {
	speech, model := loadSpeech(t, qwen3)

	t.Run("Info", func(t *testing.T) {
		info := speech.Info()
		t.Logf("%+v", info)
		assert.Equal(t, "qwen3-tts", info.Type)
		assert.Equal(t, 24000, info.SampleRate)
		assert.True(t, info.SpeakerRef)
	})

	t.Run("Speak", func(t *testing.T) {
		params := llamacpp.DefaultSpeakParams()
		params.Lang = "en"
		samples, rate, _ := speak(t, speech, model, speechText, params)
		checkSpeech(t, speechText, samples, rate)
	})

	t.Run("German", func(t *testing.T) {
		const text = "Guten Morgen, heute scheint die Sonne über Berlin."
		params := llamacpp.DefaultSpeakParams()
		params.Lang = "de"
		samples, rate, _ := speak(t, speech, model, text, params)
		checkSpeech(t, text, samples, rate)
	})

	t.Run("Stream", func(t *testing.T) {
		params := llamacpp.DefaultSpeakParams()
		params.Lang = "en"
		params.Stream = true
		samples, rate, calls := speak(t, speech, model, speechLongText, params)
		t.Log(calls, "chunks")
		assert.Greater(t, calls, 1)
		checkSpeech(t, speechLongText, samples, rate)
	})

	t.Run("Clone", func(t *testing.T) {
		voice, err := speech.SpeakerFromFile(jfkSample)
		if !assert.NoError(t, err) {
			t.FailNow()
		}
		defer voice.Close()
		assert.Empty(t, voice.Name())
		params := llamacpp.DefaultSpeakParams()
		params.Lang = "en"
		params.Speaker = voice
		params.SpeakerText = jfkText
		samples, rate, _ := speak(t, speech, model, speechText, params)
		checkSpeech(t, speechText, samples, rate)
	})
}

func TestSpeechNotAudio(t *testing.T) {
	model, err := llamacpp.LoadModel(testModelPath(t), llamacpp.DefaultModelParams())
	if err != nil {
		t.Fatal(err)
	}
	defer model.Close()
	_, err = llamacpp.NewSpeech(model, "/nonexistent.gguf", llamacpp.DefaultSpeechParams())
	assert.Error(t, err)
}

///////////////////////////////////////////////////////////////////////////////
// HELPERS

func loadSpeech(t *testing.T, m speechModel) (*llamacpp.Speech, *llamacpp.Model) {
	t.Helper()
	modelPath := cachedModel(t, m.repo, m.model)
	mmprojPath := cachedModel(t, m.repo, m.mmproj)

	model, err := llamacpp.LoadModel(modelPath, llamacpp.DefaultModelParams())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { model.Close() })

	speech, err := llamacpp.NewSpeech(model, mmprojPath, llamacpp.DefaultSpeechParams())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { speech.Close() })
	return speech, model
}

func speechContext(t *testing.T, model *llamacpp.Model) (*llamacpp.Context, *llamacpp.Sampler) {
	t.Helper()
	params := llamacpp.DefaultContextParams()
	params.Embeddings = true
	lctx, err := llamacpp.NewContext(model, params)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lctx.Close() })
	sampler, err := llamacpp.NewSampler(model, llamacpp.SpeechSamplerParams())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sampler.Close() })
	return lctx, sampler
}

// speak returns the audio, its sample rate and the number of callbacks
func speak(t *testing.T, speech *llamacpp.Speech, model *llamacpp.Model, text string, params llamacpp.SpeakParams) ([]float32, int, int) {
	t.Helper()
	lctx, sampler := speechContext(t, model)
	var samples []float32
	var rate, calls int
	frames, err := speech.Speak(context.Background(), lctx, sampler, text, params, func(pcm []float32, sampleRate int) error {
		samples = append(samples, pcm...)
		rate = sampleRate
		calls++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d frames, %.2fs of audio", frames, float64(len(samples))/float64(max(rate, 1)))
	return samples, rate, calls
}

// checkSpeech checks the audio is a plausible length and not silent, and if
// the parakeet model is cached, that most of the words are heard
func checkSpeech(t *testing.T, want string, samples []float32, rate int) {
	t.Helper()
	assert := assert.New(t)
	if !assert.Greater(rate, 0) || !assert.NotEmpty(samples) {
		return
	}
	seconds := float64(len(samples)) / float64(rate)
	var sum float64
	for _, s := range samples {
		sum += float64(s) * float64(s)
	}
	rms := math.Sqrt(sum / float64(len(samples)))
	words := float64(len(strings.Fields(want)))
	assert.Greater(seconds, words*0.15)
	assert.Less(seconds, words*0.8)
	assert.Greater(rms, 0.01)

	// Transcribe it back
	path := filepath.Join("..", "..", "build", "models", parakeetModel)
	if _, err := os.Stat(path); err != nil {
		t.Log("not transcribing: run the parakeet tests to download", parakeetModel)
		return
	}
	pctx := parakeet.Parakeet_init_from_file_with_params(path, parakeet.DefaultContextParams())
	if !assert.NotNil(pctx) {
		return
	}
	defer parakeet.Parakeet_free(pctx)
	if !assert.NoError(parakeet.Parakeet_full(pctx, parakeet.DefaultFullParams(), resample(samples, rate, parakeet.SampleRate))) {
		return
	}
	var heard strings.Builder
	for i := 0; i < pctx.NumSegments(); i++ {
		heard.WriteString(pctx.SegmentText(i))
	}
	t.Log("heard:", heard.String())
	assert.GreaterOrEqual(wordsHeard(want, heard.String()), 0.8)
}

// wordsHeard is the fraction of the words of want which are in heard
func wordsHeard(want, heard string) float64 {
	have := map[string]int{}
	for _, w := range strings.Fields(normalise(heard)) {
		have[w]++
	}
	words := strings.Fields(normalise(want))
	found := 0
	for _, w := range words {
		if have[w] > 0 {
			have[w]--
			found++
		}
	}
	return float64(found) / float64(max(len(words), 1))
}

// resample by linear interpolation, which is enough for transcription
func resample(in []float32, from, to int) []float32 {
	if from == to {
		return in
	}
	n := int(int64(len(in)) * int64(to) / int64(from))
	out := make([]float32, n)
	for i := range out {
		pos := float64(i) * float64(from) / float64(to)
		j := int(pos)
		if j+1 >= len(in) {
			out[i] = in[len(in)-1]
			continue
		}
		f := float32(pos - float64(j))
		out[i] = in[j]*(1-f) + in[j+1]*f
	}
	return out
}

func normalise(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r == 'ä' || r == 'ö' || r == 'ü' || r == 'ß')
	}), " ")
}

// cachedModel downloads a model once to build/models, as the parakeet tests do. Skipped
// with -short.
func cachedModel(t *testing.T, repo, name string) string {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping model download in short mode")
	}
	path := filepath.Join("..", "..", "build", "models", name)
	if _, err := os.Stat(path); err == nil {
		return path
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Log("downloading", name)
	resp, err := http.Get(repo + name)
	if err != nil {
		t.Skip(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Skip("download: ", resp.Status)
	}
	// A temporary file of its own, as other packages' tests may download
	// the same model at the same time
	w, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(w, resp.Body); err != nil {
		w.Close()
		os.Remove(w.Name())
		t.Skip(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(w.Name(), path); err != nil {
		t.Fatal(err)
	}
	return path
}
