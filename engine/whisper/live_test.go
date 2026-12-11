package whisper_test

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	// Packages
	websocket "github.com/coder/websocket"
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

func Test_Live_001(t *testing.T) {
	// Live audio, sent over a WebSocket as it plays, as 16 kHz samples, is
	// transcribed as it arrives: a window's segments arrive when a pause
	// ends it, before the rest of the audio is sent
	assert := assert.New(t)
	data, err := io.ReadAll(audioOf(t, sampleEN, 2*time.Second, sampleEN))
	require.NoError(t, err)
	require.Equal(t, uint16(1), binary.LittleEndian.Uint16(data[22:24]), "mono")
	require.Equal(t, uint32(16000), binary.LittleEndian.Uint32(data[24:28]), "16 kHz")
	require.Equal(t, uint16(16), binary.LittleEndian.Uint16(data[34:36]), "16-bit")
	samples := data[44:]
	url := newPipeServer(t, 2*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	model := strings.TrimSuffix(modelTiny, ".bin")
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(url, "http")+"/api/transcribe?model="+model, nil)
	require.NoError(t, err)
	defer conn.CloseNow()

	// Send the audio at the pace it plays, a tenth of a second at a time,
	// then an empty message. last is when the last of it is sent.
	var last time.Time
	var wg sync.WaitGroup
	wg.Go(func() {
		chunk := 16000 * 2 / 10
		for len(samples) > 0 {
			n := min(chunk, len(samples))
			if n == len(samples) {
				last = time.Now()
			}
			if err := conn.Write(ctx, websocket.MessageBinary, samples[:n]); err != nil {
				return
			}
			if samples = samples[n:]; len(samples) > 0 {
				time.Sleep(100 * time.Millisecond)
			}
		}
		_ = conn.Write(ctx, websocket.MessageBinary, nil)
	})

	// Read the events until the connection is closed
	start := time.Now()
	var first time.Time
	var segments []*schema.Segment
	var names []string
	var partials []string
	var code websocket.StatusCode
	for {
		_, message, err := conn.Read(ctx)
		if err != nil {
			var closeErr websocket.CloseError
			require.True(t, errors.As(err, &closeErr), err)
			code = closeErr.Code
			break
		}
		var event struct {
			Event string          `json:"event"`
			Data  json.RawMessage `json:"data"`
		}
		require.NoError(t, json.Unmarshal(message, &event))
		names = append(names, event.Event)
		if event.Event == schema.EventPartial {
			var segment schema.Segment
			require.NoError(t, json.Unmarshal(event.Data, &segment))
			assert.True(segment.Partial)
			partials = append(partials, segment.Text)
		}
		if event.Event == schema.EventSegment {
			if first.IsZero() {
				first = time.Now()
			}
			var segment schema.Segment
			require.NoError(t, json.Unmarshal(event.Data, &segment))
			segments = append(segments, &segment)
		}
	}
	wg.Wait()

	t.Log("first segment after", first.Sub(start), "last of the audio sent after", last.Sub(start))
	t.Log(len(partials), "partials:", partials)
	assert.NotEmpty(partials, "partial text while a window is spoken")
	assert.Equal(websocket.StatusNormalClosure, code)
	if assert.NotEmpty(names) {
		assert.Equal(schema.EventTask, names[0])
		assert.Equal(schema.EventDone, names[len(names)-1])
	}
	assert.True(!first.IsZero() && first.Before(last), "a segment arrived before the last of the audio was sent")
	assert.Equal(2, strings.Count(words(segments), jfk))
	assert.Regexp(`^and so .*fellow americans ask not`, words(segments), "the start of the audio is transcribed")
}
