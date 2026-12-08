package internal_test

import (
	"testing"
	"time"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	engine "github.com/mutablelogic/go-whisper/engine/internal"
	assert "github.com/stretchr/testify/assert"
)

func Test_Opts_001(t *testing.T) {
	// Options out of range are errors
	assert := assert.New(t)
	for _, opt := range []engine.Opt{
		engine.WithWindow(500 * time.Millisecond),
		engine.WithWindow(engine.MaxWindow + time.Second),
		engine.WithSilence(50*time.Millisecond, 0, 0),
		engine.WithSilence(0, -time.Second, 0),
		engine.WithSilence(0, 0, 1.5),
		engine.WithSilence(2*time.Second, 0, 0), // gap shorter than the pause
		engine.WithVAD(engine.VADVeryAggressive + 1),
		engine.WithVAD(-1),
	} {
		_, err := engine.Apply(opt)
		assert.ErrorIs(err, httpresponse.ErrBadRequest)
	}
	o, err := engine.Apply(engine.WithWindow(10*time.Second), engine.WithSilence(time.Second, 2*time.Second, 0.02), engine.WithVAD(engine.VADQuality))
	if assert.NoError(err) {
		assert.Nil(o.Tracer())
	}
}
