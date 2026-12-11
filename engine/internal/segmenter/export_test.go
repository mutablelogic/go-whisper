package segmenter

import "time"

// Durations returns the options' window, pause and gap
func Durations(o *Opts) (window, pause, gap time.Duration) {
	return o.window, o.pause, o.gap
}

// Step returns the options' step
func Step(o *Opts) time.Duration {
	return o.step
}
