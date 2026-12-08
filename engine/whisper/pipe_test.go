package whisper_test

import (
	"context"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	// Packages
	httprouter "github.com/mutablelogic/go-server/pkg/httprouter"
	whisper "github.com/mutablelogic/go-whisper/engine/whisper"
	httpclient "github.com/mutablelogic/go-whisper/httpclient"
	inference "github.com/mutablelogic/go-whisper/inference"
	inferencehandler "github.com/mutablelogic/go-whisper/inference/httphandler"
	schema "github.com/mutablelogic/go-whisper/schema"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

func Test_Pipe_001(t *testing.T) {
	// Audio piped to the server as it plays, for longer than the server's
	// timeouts, is transcribed as it arrives: a window's segments arrive
	// when a pause ends it, before the rest of the audio is sent
	assert := assert.New(t)
	data, err := io.ReadAll(audioOf(t, sampleEN, 2*time.Second, sampleEN))
	require.NoError(t, err)
	byteRate := int(binary.LittleEndian.Uint32(data[28:32]))
	const timeout = 2 * time.Second
	c := newPipeClient(t, timeout)

	// Write the audio to a pipe at the pace it plays, a tenth of a second
	// at a time. last is when the last of it is written, so a segment which
	// arrives before then wasn't waiting for all the audio.
	r, w := io.Pipe()
	var last time.Time
	var wg sync.WaitGroup
	wg.Go(func() {
		defer w.Close()
		chunk := byteRate / 10
		for len(data) > 0 {
			n := min(chunk, len(data))
			if n == len(data) {
				last = time.Now()
			}
			if _, err := w.Write(data[:n]); err != nil {
				return
			}
			if data = data[n:]; len(data) > 0 {
				time.Sleep(100 * time.Millisecond)
			}
		}
	})

	// The first segment arrives before the last of the audio is written
	var first time.Time
	var segments []*schema.Segment
	start := time.Now()
	req := schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: strings.TrimSuffix(modelTiny, ".bin")}}
	result, err := c.Transcribe(context.Background(), r, req, func(s *schema.Segment) error {
		if first.IsZero() {
			first = time.Now()
		}
		segments = append(segments, s)
		return nil
	})
	r.Close()
	wg.Wait()
	if !assert.NoError(err) || !assert.NotEmpty(segments) {
		t.FailNow()
	}
	t.Log("first segment after", first.Sub(start), "last of the audio written after", last.Sub(start))
	assert.Greater(last.Sub(start), 10*timeout, "the upload is longer than the server's timeouts")
	assert.True(first.Before(last), "a segment arrived before the last of the audio was written")
	assert.Equal(2, strings.Count(words(segments), jfk))
	assert.Regexp(`^and so .*fellow americans ask not`, words(segments), "the start of the audio is transcribed")
	assert.Greater(time.Duration(result.Duration), 20*time.Second)
}

// newPipeClient returns a client of a server of the inference handlers,
// with the tiny English model, which passes the request's body to them as
// it arrives, and whose read and write timeouts are the timeout
func newPipeClient(t *testing.T, timeout time.Duration) *httpclient.Client {
	t.Helper()
	c, err := httpclient.New(newPipeServer(t, timeout) + "/api")
	require.NoError(t, err)
	return c
}

// newPipeServer returns the URL of a server with the tiny model, and the
// read and write timeouts
func newPipeServer(t *testing.T, timeout time.Duration) string {
	t.Helper()
	engine, err := whisper.New(modelDir(t, modelTiny))
	require.NoError(t, err)
	manager, err := inference.New(t.TempDir(), test.NewTaskManager(t), inference.WithEngine(engine))
	require.NoError(t, err)
	t.Cleanup(func() { manager.Close() })
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	router, err := httprouter.NewRouter(ctx, http.NewServeMux(), "/api", "*", "test", "test")
	require.NoError(t, err)
	require.NoError(t, inferencehandler.RegisterHandlers(ctx, manager, router))
	server := httptest.NewUnstartedServer(router)
	server.Config.ReadTimeout, server.Config.WriteTimeout = timeout, timeout
	server.Start()
	t.Cleanup(server.Close)
	return server.URL
}
