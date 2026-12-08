package parakeet

import (
	"time"

	// Packages
	sys "github.com/mutablelogic/go-whisper/sys/parakeet"
)

// OnRun calls fn with the duration of audio before each run of the model,
// until the test ends
func OnRun(t interface{ Cleanup(func()) }, fn func(audio time.Duration)) {
	onRun = func(samples []float32) {
		fn(time.Duration(len(samples)) * time.Second / sys.SampleRate)
	}
	t.Cleanup(func() { onRun = nil })
}
