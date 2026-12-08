package whisper

import (
	"time"

	// Packages
	sys "github.com/mutablelogic/go-whisper/sys/whisper"
)

// OnRun calls fn with the prompt and the duration of audio before each run
// of the model, until the test ends
func OnRun(t interface{ Cleanup(func()) }, fn func(prompt string, audio time.Duration)) {
	onRun = func(params *sys.FullParams, samples []float32) {
		fn(params.Prompt(), time.Duration(len(samples))*time.Second/sys.SampleRate)
	}
	t.Cleanup(func() { onRun = nil })
}
