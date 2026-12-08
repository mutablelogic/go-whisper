package parakeet_test

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	// Packages
	wav "github.com/go-audio/wav"
	parakeet "github.com/mutablelogic/go-whisper/sys/parakeet"
	assert "github.com/stretchr/testify/assert"
)

const (
	MODEL_URL = "https://huggingface.co/ggml-org/parakeet-GGUF/resolve/main/"
	MODEL     = "ggml-parakeet-tdt-0.6b-v3-q4_0.bin" // approx 356MB
	SAMPLE_EN = "../../samples/jfk.wav"
)

func Test_parakeet_001(t *testing.T) {
	assert.NotEmpty(t, parakeet.Version())
	t.Log(parakeet.Version())
}

func Test_parakeet_002(t *testing.T) {
	path := model(t)
	samples := loadSamples(t, SAMPLE_EN)

	var logs int
	parakeet.Parakeet_log_set(func(level parakeet.LogLevel, text string) {
		logs++
		if strings.Contains(text, "backend") {
			t.Log(level, strings.TrimSpace(text))
		}
	})
	defer parakeet.Parakeet_log_set(nil)

	for _, gpu := range []bool{false, true} {
		t.Run(fmt.Sprint("gpu=", gpu), func(t *testing.T) {
			assert := assert.New(t)

			params := parakeet.DefaultContextParams()
			params.SetUseGpu(gpu)
			ctx := parakeet.Parakeet_init_from_file_with_params(path, params)
			if !assert.NotNil(ctx) {
				t.FailNow()
			}
			defer parakeet.Parakeet_free(ctx)
			assert.Greater(ctx.NumVocab(), 0)

			// Callbacks
			var segments, tokens int
			var progress []int
			full := parakeet.DefaultFullParams()
			full.SetSegmentCallback(ctx, func(n int) { segments += n })
			full.SetTokenCallback(ctx, func(parakeet.TokenData) { tokens++ })
			full.SetProgressCallback(ctx, func(p int) { progress = append(progress, p) })
			full.SetAbortCallback(ctx, func() bool { return false })
			t.Log(full)

			// Transcribe
			if !assert.NoError(parakeet.Parakeet_full(ctx, full, samples)) {
				t.FailNow()
			}
			if !assert.Equal(1, ctx.NumSegments()) {
				t.FailNow()
			}
			text := ctx.SegmentText(0)
			t.Log(text)
			assert.Contains(strings.ToLower(text), "ask not what your country can do for you")
			assert.Equal(1, segments)
			assert.Equal(ctx.SegmentNumTokens(0), tokens)
			assert.Contains(progress, 0)

			// Token timings are in centiseconds and within the sample
			duration := int64(len(samples) * 100 / parakeet.SampleRate)
			words := 0
			for _, token := range ctx.SegmentTokens(0) {
				assert.LessOrEqual(token.T0, token.T1)
				assert.LessOrEqual(token.T1, duration)
				if token.WordStart {
					words++
				}
			}
			assert.Greater(words, 15)
		})
	}
	assert.Greater(t, logs, 0)
}

func Test_parakeet_003(t *testing.T) {
	assert := assert.New(t)
	path := model(t)
	samples := loadSamples(t, SAMPLE_EN)

	ctx := parakeet.Parakeet_init_from_file_with_params(path, parakeet.DefaultContextParams())
	if !assert.NotNil(ctx) {
		t.FailNow()
	}
	defer parakeet.Parakeet_free(ctx)

	// Abort straight away
	full := parakeet.DefaultFullParams()
	full.SetAbortCallback(ctx, func() bool { return true })
	assert.ErrorIs(parakeet.Parakeet_full(ctx, full, samples), parakeet.ErrTranscriptionFailed)

	// Removing the callback transcribes again
	full.SetAbortCallback(ctx, nil)
	assert.NoError(parakeet.Parakeet_full(ctx, full, samples))
}

func Test_parakeet_004(t *testing.T) {
	assert := assert.New(t)
	assert.Nil(parakeet.Parakeet_init_from_file_with_params("/nonexistent.bin", parakeet.DefaultContextParams()))
	assert.Nil(parakeet.Parakeet_init_from_buffer_with_params(nil, parakeet.DefaultContextParams()))
	assert.ErrorIs(parakeet.Parakeet_full(nil, parakeet.DefaultFullParams(), []float32{0}), parakeet.ErrBadParameter)
}

func Test_parakeet_005(t *testing.T) {
	// Runs with their own states use one context at the same time, each
	// with its own callbacks and results
	assert := assert.New(t)
	path := model(t)
	samples := loadSamples(t, SAMPLE_EN)
	ctx := parakeet.Parakeet_init_from_file_with_params(path, parakeet.DefaultContextParams())
	if !assert.NotNil(ctx) {
		t.FailNow()
	}
	defer parakeet.Parakeet_free(ctx)

	var wg sync.WaitGroup
	texts := make([]string, 3)
	errs := make([]error, 3)
	segments := make([]int, 3)
	for i := range texts {
		wg.Go(func() {
			state := parakeet.Parakeet_init_state(ctx)
			if state == nil {
				errs[i] = parakeet.ErrBadParameter
				return
			}
			defer parakeet.Parakeet_free_state(state)
			params := parakeet.DefaultFullParams()
			params.SetStateSegmentCallback(state, func(n int) { segments[i] += n })
			if errs[i] = parakeet.Parakeet_full_with_state(ctx, state, params, samples); errs[i] == nil {
				texts[i] = state.SegmentText(0)
				if tokens := state.SegmentTokens(ctx, 0); assert.NotEmpty(tokens) {
					assert.LessOrEqual(tokens[0].T0, state.SegmentT1(0))
				}
			}
		})
	}
	wg.Wait()
	for i := range texts {
		assert.NoError(errs[i])
		assert.Equal(1, segments[i])
		assert.Contains(texts[i], "ask not what your country can do for you")
	}

	// A state which is aborted fails
	state := parakeet.Parakeet_init_state(ctx)
	defer parakeet.Parakeet_free_state(state)
	params := parakeet.DefaultFullParams()
	params.SetStateAbortCallback(state, func() bool { return true })
	assert.ErrorIs(parakeet.Parakeet_full_with_state(ctx, state, params, samples), parakeet.ErrTranscriptionFailed)
	assert.ErrorIs(parakeet.Parakeet_full_with_state(ctx, nil, params, samples), parakeet.ErrBadParameter)
}

///////////////////////////////////////////////////////////////////////////////
// HELPERS

// model returns the path to the model, downloading it once to the build's
// models directory, as the whisper engine's tests do. Skipped with -short.
func model(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping model download in short mode")
	}
	path := filepath.Join("..", "..", "build", "models", MODEL)
	if _, err := os.Stat(path); err == nil {
		return path
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Log("downloading", MODEL)
	resp, err := http.Get(MODEL_URL + MODEL)
	if err != nil {
		t.Skip(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Skip("download: ", resp.Status)
	}
	tmp := path + ".tmp"
	w, err := os.Create(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(w, resp.Body); err != nil {
		w.Close()
		os.Remove(tmp)
		t.Skip(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	return path
}

// loadSamples reads a mono 16 kHz wav file as samples in [-1, 1]
func loadSamples(t *testing.T, path string) []float32 {
	t.Helper()
	fh, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	d := wav.NewDecoder(fh)
	buf, err := d.FullPCMBuffer()
	if err != nil {
		t.Fatal(err)
	}
	if buf.Format.NumChannels != 1 || buf.Format.SampleRate != parakeet.SampleRate {
		t.Fatalf("%s: want mono %d Hz, got %d channels at %d Hz", path, parakeet.SampleRate, buf.Format.NumChannels, buf.Format.SampleRate)
	}
	scale := float32(int64(1) << (buf.SourceBitDepth - 1))
	samples := make([]float32, len(buf.Data))
	for i, v := range buf.Data {
		samples[i] = float32(v) / scale
	}
	return samples
}
