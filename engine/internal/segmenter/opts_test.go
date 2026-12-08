package segmenter_test

import (
	"testing"
	"time"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	segmenter "github.com/mutablelogic/go-whisper/engine/internal/segmenter"
	assert "github.com/stretchr/testify/assert"
)

func Test_Opts_001(t *testing.T) {
	// Options out of range are errors
	assert := assert.New(t)
	for _, opt := range []segmenter.Opt{
		segmenter.WithWindow(500 * time.Millisecond),
		segmenter.WithWindow(segmenter.MaxWindow + time.Second),
		segmenter.WithSilence(50*time.Millisecond, 0, 0),
		segmenter.WithSilence(0, -time.Second, 0),
		segmenter.WithSilence(0, 0, 1.5),
		segmenter.WithSilence(2*time.Second, 0, 0), // gap shorter than the pause
		segmenter.WithVAD(segmenter.VADVeryAggressive + 1),
		segmenter.WithVAD(-1),
	} {
		_, err := segmenter.Apply(opt)
		assert.ErrorIs(err, httpresponse.ErrBadRequest)
	}
	o, err := segmenter.Apply(segmenter.WithWindow(10*time.Second), segmenter.WithSilence(time.Second, 2*time.Second, 0.02), segmenter.WithVAD(segmenter.VADQuality))
	if assert.NoError(err) {
		assert.Nil(o.Tracer())
	}
}

func Test_Opts_002(t *testing.T) {
	// A request's window and gap replace the options', and a gap shorter
	// than the pause shortens it
	assert := assert.New(t)
	opts, err := segmenter.Apply(segmenter.WithWindow(time.Minute))
	if !assert.NoError(err) {
		t.FailNow()
	}
	ptr := func(d time.Duration) *time.Duration { return &d }

	same, err := opts.For(nil, nil, nil)
	if assert.NoError(err) {
		window, pause, gap := segmenter.Durations(same)
		assert.Equal([]time.Duration{time.Minute, segmenter.DefaultPause, segmenter.DefaultGap}, []time.Duration{window, pause, gap})
	}
	live, err := opts.For(ptr(10*time.Second), ptr(300*time.Millisecond), nil)
	if assert.NoError(err) {
		window, pause, gap := segmenter.Durations(live)
		assert.Equal([]time.Duration{10 * time.Second, 300 * time.Millisecond, 300 * time.Millisecond}, []time.Duration{window, pause, gap})
	}
	longer, err := opts.For(nil, ptr(2*time.Second), nil)
	if assert.NoError(err) {
		_, pause, gap := segmenter.Durations(longer)
		assert.Equal([]time.Duration{segmenter.DefaultPause, 2 * time.Second}, []time.Duration{pause, gap})
	}

	// The options themselves are unchanged
	window, _, gap := segmenter.Durations(opts)
	assert.Equal([]time.Duration{time.Minute, segmenter.DefaultGap}, []time.Duration{window, gap})

	// Out of range
	for _, d := range [][3]*time.Duration{
		{ptr(500 * time.Millisecond), nil, nil},
		{nil, ptr(50 * time.Millisecond), nil},
		{nil, nil, ptr(100 * time.Millisecond)},
		{ptr(5 * time.Second), nil, ptr(10 * time.Second)},
	} {
		_, err := opts.For(d[0], d[1], d[2])
		assert.ErrorIs(err, httpresponse.ErrBadRequest)
	}
	_, err = opts.For(nil, nil, ptr(0))
	assert.NoError(err)
}
