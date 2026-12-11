package encoder_test

import (
	"bytes"
	"context"
	"io"
	"math"
	"testing"
	"time"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	encoder "github.com/mutablelogic/go-whisper/engine/internal/encoder"
	segmenter "github.com/mutablelogic/go-whisper/engine/internal/segmenter"
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

const sampleRate = 24000

// tone returns seconds of a 440 Hz tone, at the sample rate, in pieces of
// a tenth of a second, as speech is written
func tone(seconds int) [][]float32 {
	var pieces [][]float32
	n := 0
	for range seconds * 10 {
		piece := make([]float32, sampleRate/10)
		for i := range piece {
			piece[i] = float32(0.5 * math.Sin(2*math.Pi*440*float64(n)/sampleRate))
			n++
		}
		pieces = append(pieces, piece)
	}
	return pieces
}

func Test_Encoder_001(t *testing.T) {
	// Each format is written, starting as the format does, and is decoded as
	// two seconds of audio, except PCM, which hasn't a header
	for format, magic := range map[string]string{
		"":                "RIFF",
		schema.FormatWAV:  "RIFF",
		schema.FormatPCM:  "",
		schema.FormatMP3:  "",
		schema.FormatOpus: "OggS",
		schema.FormatFLAC: "fLaC",
	} {
		t.Run(format, func(t *testing.T) {
			assert := assert.New(t)
			// Only a writer, as a response is
			var buf bytes.Buffer
			e, err := encoder.New(struct{ io.Writer }{&buf}, format, sampleRate, 1)
			require.NoError(t, err)
			for _, piece := range tone(2) {
				require.NoError(t, e.Write(piece))
			}
			require.NoError(t, e.Close())
			data := buf.Bytes()
			assert.True(bytes.HasPrefix(data, []byte(magic)), "starts %q", data[:min(4, len(data))])
			switch format {
			case schema.FormatPCM:
				assert.Len(data, 2*sampleRate*2)
				return
			case schema.FormatMP3:
				assert.True(bytes.HasPrefix(data, []byte("ID3")) || (data[0] == 0xFF && data[1]&0xE0 == 0xE0), "an ID3 tag or MP3 frame")
			}

			// Decoded, as transcription decodes audio, it's two seconds long
			opts, err := segmenter.Apply(segmenter.WithWindow(30 * time.Second))
			require.NoError(t, err)
			var samples int
			require.NoError(t, opts.Windows(context.Background(), bytes.NewReader(data), 16000, func(_ time.Duration, s []float32) error {
				samples += len(s)
				return nil
			}, nil))
			assert.InDelta(2*16000, samples, 0.1*16000)
		})
	}
}

func Test_Encoder_002(t *testing.T) {
	// A format which isn't one is refused, and each of the formats checks
	assert := assert.New(t)
	_, err := encoder.New(&bytes.Buffer{}, "ogg", sampleRate, 1)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	assert.ErrorIs(encoder.Check("ogg"), httpresponse.ErrBadRequest)
	assert.NoError(encoder.Check(""))
	for _, format := range schema.Formats {
		assert.NoError(encoder.Check(format), format)
	}
}

func Test_Encoder_003(t *testing.T) {
	// FLAC's STREAMINFO, which the muxer seeks back to fill in at the end,
	// isn't written after the audio: a streamed FLAC ends with its last frame
	var buf bytes.Buffer
	e, err := encoder.New(struct{ io.Writer }{&buf}, schema.FormatFLAC, sampleRate, 1)
	require.NoError(t, err)
	for _, piece := range tone(1) {
		require.NoError(t, e.Write(piece))
	}
	require.NoError(t, e.Close())
	assert.Equal(t, 1, bytes.Count(buf.Bytes(), []byte("fLaC")))
	streaminfo := buf.Bytes()[8:12] // Its block sizes
	assert.Equal(t, 1, bytes.Count(buf.Bytes(), streaminfo))
}

func Test_Encoder_004(t *testing.T) {
	// MP3 has no Xing header, whose frame count would be zero, as it can't
	// be filled in at the end, and a player such as QuickTime then plays
	// nothing
	var buf bytes.Buffer
	e, err := encoder.New(struct{ io.Writer }{&buf}, schema.FormatMP3, sampleRate, 1)
	require.NoError(t, err)
	for _, piece := range tone(1) {
		require.NoError(t, e.Write(piece))
	}
	require.NoError(t, e.Close())
	assert.NotContains(t, buf.String(), "Xing")
	assert.NotContains(t, buf.String(), "Info")
	assert.Greater(t, buf.Len(), 4000)
}
