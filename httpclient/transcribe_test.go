package httpclient_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
)

func Test_Transcribe_001(t *testing.T) {
	// Audio is transcribed with the request's values, and translated, with
	// and without the segments as they're made
	assert := assert.New(t)
	c := newClient(t)
	ctx := context.Background()
	language := "fr"
	req := schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "one", Language: &language}}

	result, err := c.Transcribe(ctx, strings.NewReader("hello\nworld\n"), req, nil)
	if assert.NoError(err) {
		assert.Equal("transcribe", result.Task)
		assert.Equal("fr", result.Language)
		assert.Equal("hello world", result.Text)
		assert.Len(result.Segments, 2)
	}

	var segments []*schema.Segment
	result, err = c.Transcribe(ctx, strings.NewReader("hello\nworld\n"), req, func(s *schema.Segment) error {
		segments = append(segments, s)
		return nil
	})
	if assert.NoError(err) {
		assert.Equal("hello world", result.Text)
		assert.Equal(segments, result.Segments)
		assert.Len(segments, 2)
	}

	result, err = c.Translate(ctx, strings.NewReader("hello\nworld\n"), schema.TranslateRequest{Model: "one"}, nil)
	if assert.NoError(err) {
		assert.Equal("translate", result.Task)
		assert.Equal("HELLO WORLD", result.Text)
	}
}

func Test_Transcribe_002(t *testing.T) {
	// Errors are the server's error responses, whether before the stream
	// starts or in it, and fn's error stops the transcription
	assert := assert.New(t)
	c := newClient(t)
	ctx := context.Background()
	segment := func(*schema.Segment) error { return nil }

	_, err := c.Transcribe(ctx, strings.NewReader("hello\n"), schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "three"}}, nil)
	assert.Equal(http.StatusNotFound, status(err))
	_, err = c.Transcribe(ctx, strings.NewReader("hello\n"), schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "three"}}, segment)
	assert.Equal(http.StatusNotFound, status(err))
	_, err = c.Transcribe(ctx, strings.NewReader("hello\n"), schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "fail"}}, segment)
	assert.NotZero(status(err), err)
	_, err = c.Transcribe(ctx, nil, schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "one"}}, nil)
	assert.Equal(http.StatusBadRequest, status(err))
	_, err = c.Translate(ctx, strings.NewReader("hello\n"), schema.TranslateRequest{}, nil)
	assert.Equal(http.StatusBadRequest, status(err))

	stop := errors.New("stop")
	_, err = c.Transcribe(ctx, strings.NewReader("hello\nworld\n"), schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "one"}}, func(*schema.Segment) error {
		return stop
	})
	assert.ErrorIs(err, stop)

	// io.EOF is fn's error too, not the end of the stream
	_, err = c.Transcribe(ctx, strings.NewReader("hello\nworld\n"), schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "one"}}, func(*schema.Segment) error {
		return io.EOF
	})
	assert.ErrorIs(err, io.EOF)
}

func Test_Transcribe_003(t *testing.T) {
	// A cancelled transcription closes its reader, so its upload doesn't
	// wait for more audio
	assert := assert.New(t)
	c := newStreamingClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	r, w := io.Pipe()
	defer w.Close()
	go w.Write([]byte("hello\n")) // The start of the audio, then nothing more
	done := make(chan error, 1)
	go func() {
		_, err := c.Transcribe(ctx, r, schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "one"}}, func(*schema.Segment) error { return nil })
		done <- err
	}()
	assert.Eventually(func() bool {
		list, err := c.ListTasks(context.Background(), schema.TaskListRequest{State: schema.StateRunning})
		return err == nil && len(list.Body) > 0
	}, 5*time.Second, 5*time.Millisecond)

	cancel()
	select {
	case err := <-done:
		assert.ErrorIs(err, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("the transcription didn't end")
	}
	_, err := w.Write([]byte("world\n"))
	assert.ErrorIs(err, io.ErrClosedPipe, "the reader is closed")
}
