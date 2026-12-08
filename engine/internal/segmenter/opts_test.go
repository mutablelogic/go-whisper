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
