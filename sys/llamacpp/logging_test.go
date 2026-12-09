package llamacpp_test

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	// Packages
	ggml "github.com/mutablelogic/go-whisper/sys/ggml"
	"github.com/mutablelogic/go-whisper/sys/llamacpp"
	"github.com/stretchr/testify/assert"
)

// freshModelPath returns a new path to the test model, so loading it
// misses the model cache and logs
func freshModelPath(t *testing.T) string {
	t.Helper()
	target, err := filepath.Abs(testModelPath(t))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	return path
}

// captureLog collects the native log by source until the test ends
func captureLog(t *testing.T) func() map[string][]string {
	t.Helper()
	var mu sync.Mutex
	lines := map[string][]string{}
	ggml.SetLog(func(_ ggml.LogLevel, source, text string) {
		mu.Lock()
		defer mu.Unlock()
		lines[source] = append(lines[source], text)
	})
	t.Cleanup(func() { ggml.SetLog(nil) })
	return func() map[string][]string {
		mu.Lock()
		defer mu.Unlock()
		return lines
	}
}

func TestLogLlama(t *testing.T) {
	lines := captureLog(t)
	model, err := llamacpp.LoadModel(freshModelPath(t), llamacpp.DefaultModelParams())
	if err != nil {
		t.Fatal(err)
	}
	model.Close()
	if assert.NotEmpty(t, lines()["llama"]) {
		assert.Contains(t, lines()["llama"][0], "llama_model_loader")
	}
}

func TestLogMtmd(t *testing.T) {
	lines := captureLog(t)
	speech, _ := loadSpeech(t, tinyVoca)
	defer speech.Close()
	assert.NotEmpty(t, lines()["mtmd"])
}
