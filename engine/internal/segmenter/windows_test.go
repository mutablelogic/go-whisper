package segmenter_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"testing"
	"time"

	// Packages
	segmenter "github.com/mutablelogic/go-whisper/engine/internal/segmenter"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

const sampleRate = 16000

func Test_Windows_001(t *testing.T) {
	// When the gap is the pause, a window runs once the pause has lasted
	// it, before the silence ends; with a longer gap, it waits for the
	// silence to end, here at the end of the audio, unless the audio is
	// live, which is cut each step, so the silence is seen as a gap, even
	// when the gap is several steps
	for _, test := range []struct {
		name string
		gap  time.Duration
		live bool
		soon bool
	}{
		{"pause", 500 * time.Millisecond, false, true},
		{"gap", time.Second, false, false},
		{"live", time.Second, true, true},
		{"live gap", 2 * time.Second, true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			assert := assert.New(t)
			opts, err := segmenter.Apply(segmenter.WithSilence(500*time.Millisecond, test.gap, 0), segmenter.WithLive(time.Second))
			require.NoError(t, err)
			opts = opts.For(test.live)

			// A second of tone, between silences, and the audio stays open.
			// The silence before it is longer than the 64 KB which go-media
			// v1.11.5 loses from a reader which can't seek.
			r, w := io.Pipe()
			go func() {
				w.Write(wavHeader())
				w.Write(tone(3*time.Second, 0))
				w.Write(tone(time.Second, 440))
				w.Write(tone(3*time.Second, 0))
			}()
			windows := make(chan time.Duration, 4)
			done := make(chan error, 1)
			go func() {
				done <- opts.Windows(context.Background(), r, sampleRate, func(start time.Duration, samples []float32) error {
					windows <- time.Duration(len(samples)) * time.Second / sampleRate
					return nil
				}, func(time.Duration, []float32) error { return nil })
			}()

			select {
			case d := <-windows:
				assert.True(test.soon, "a window ran before the silence ended")
				assert.InDelta(time.Second, d, float64(600*time.Millisecond))
			case <-time.After(2 * time.Second):
				assert.False(test.soon, "no window ran during the silence")
			}

			// The window runs when the audio ends, unless it has
			w.Close()
			require.NoError(t, <-done)
			if !test.soon {
				assert.Len(windows, 1)
			} else {
				assert.Empty(windows)
			}
		})
	}
}

// wavHeader returns the header of a WAV file of mono 16-bit samples, whose
// length isn't known
func wavHeader() []byte {
	h := append([]byte("RIFF"), 0xff, 0xff, 0xff, 0xff)
	h = append(h, "WAVEfmt "...)
	h = binary.LittleEndian.AppendUint32(h, 16)
	h = binary.LittleEndian.AppendUint16(h, 1)
	h = binary.LittleEndian.AppendUint16(h, 1)
	h = binary.LittleEndian.AppendUint32(h, sampleRate)
	h = binary.LittleEndian.AppendUint32(h, sampleRate*2)
	h = binary.LittleEndian.AppendUint16(h, 2)
	h = binary.LittleEndian.AppendUint16(h, 16)
	h = append(h, "data"...)
	return append(h, 0xff, 0xff, 0xff, 0xff)
}

// tone returns samples of a sine wave, or silence at zero hertz
func tone(d time.Duration, hz float64) []byte {
	n := int(d.Seconds() * sampleRate)
	data := make([]byte, 0, n*2)
	for i := range n {
		v := 0.3 * math.Sin(2*math.Pi*hz*float64(i)/sampleRate)
		data = binary.LittleEndian.AppendUint16(data, uint16(int16(v*math.MaxInt16)))
	}
	return data
}

func Test_Windows_002(t *testing.T) {
	// With a live step, partial is called with the window so far, each step
	// while it's spoken, at most half the time, and the window runs at the
	// pause; without one, it isn't called
	for _, test := range []struct {
		name  string
		step  time.Duration
		sleep time.Duration // How long a partial run takes
		min   int           // The fewest partial runs
		max   int           // The most partial runs
	}{
		{"no step", 0, 0, 0, 0},
		{"step", 500 * time.Millisecond, 0, 3, 8},
		{"slow", 500 * time.Millisecond, 600 * time.Millisecond, 1, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			assert := assert.New(t)
			opts, err := segmenter.Apply(segmenter.WithSilence(500*time.Millisecond, 500*time.Millisecond, 0), segmenter.WithLive(test.step))
			require.NoError(t, err)
			opts = opts.For(true)

			// Four seconds of tone, then silence
			data := append(wavHeader(), tone(4*time.Second, 440)...)
			data = append(data, tone(2*time.Second, 0)...)
			var windows, partials []time.Duration
			err = opts.Windows(context.Background(), bytes.NewReader(data), sampleRate, func(start time.Duration, samples []float32) error {
				windows = append(windows, time.Duration(len(samples))*time.Second/sampleRate)
				return nil
			}, func(start time.Duration, samples []float32) error {
				partials = append(partials, time.Duration(len(samples))*time.Second/sampleRate)
				time.Sleep(test.sleep)
				return nil
			})
			require.NoError(t, err)
			if assert.Len(windows, 1) {
				assert.InDelta(4*time.Second, windows[0], float64(600*time.Millisecond))
			}
			assert.GreaterOrEqual(len(partials), test.min)
			assert.LessOrEqual(len(partials), test.max)
			for i := 1; i < len(partials); i++ {
				assert.Greater(partials[i], partials[i-1], "the window so far grows")
			}
		})
	}
}
