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
	// Live audio is cut each live step, and uploads aren't
	assert := assert.New(t)
	opts, err := segmenter.Apply(segmenter.WithWindow(time.Minute))
	if !assert.NoError(err) {
		t.FailNow()
	}
	assert.Equal(time.Duration(0), segmenter.Step(opts.For(false)))
	assert.Equal(segmenter.DefaultLive, segmenter.Step(opts.For(true)))
	window, pause, gap := segmenter.Durations(opts.For(true))
	assert.Equal([]time.Duration{time.Minute, segmenter.DefaultPause, segmenter.DefaultGap}, []time.Duration{window, pause, gap})

	// Without a live step, live audio has no partial text
	none, err := segmenter.Apply(segmenter.WithLive(0))
	if assert.NoError(err) {
		assert.Equal(time.Duration(0), segmenter.Step(none.For(true)))
	}

	// Out of range
	for _, opt := range []segmenter.Opt{
		segmenter.WithLive(100 * time.Millisecond),
		segmenter.WithLive(-time.Second),
	} {
		_, err := segmenter.Apply(opt)
		assert.ErrorIs(err, httpresponse.ErrBadRequest)
	}
	_, err = segmenter.Apply(segmenter.WithWindow(time.Second), segmenter.WithLive(2*time.Second))
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
}
