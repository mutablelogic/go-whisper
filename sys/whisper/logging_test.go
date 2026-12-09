package whisper_test

import (
	"os"
	"sync"
	"testing"

	// Packages
	ggml "github.com/mutablelogic/go-whisper/sys/ggml"
	"github.com/mutablelogic/go-whisper/sys/whisper"
	"github.com/stretchr/testify/assert"
)

func Test_logging_ggml(t *testing.T) {
	// ggml.SetLog gets whisper's log, a line at a time
	path := "../../build/models/ggml-tiny.en.bin"
	if _, err := os.Stat(path); err != nil {
		t.Skip("no model at", path)
	}
	var mu sync.Mutex
	lines := map[string][]string{}
	ggml.SetLog(func(level ggml.LogLevel, source, text string) {
		mu.Lock()
		defer mu.Unlock()
		lines[source] = append(lines[source], text)
	})
	defer ggml.SetLog(nil)

	params := whisper.DefaultContextParams()
	params.SetUseGpu(false)
	ctx := whisper.Whisper_init_from_file_with_params(path, params)
	if !assert.NotNil(t, ctx) {
		t.FailNow()
	}
	whisper.Whisper_free(ctx)

	mu.Lock()
	defer mu.Unlock()
	if assert.NotEmpty(t, lines["whisper"]) {
		assert.Contains(t, lines["whisper"][0], "whisper_")
		for _, line := range lines["whisper"] {
			assert.NotContains(t, line, "\n")
		}
	}
}
