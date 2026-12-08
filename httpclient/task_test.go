package httpclient_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
	"uuid"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

func Test_Task_001(t *testing.T) {
	// A transcription's task is listed and got, isn't cancelled once it's
	// finished, and is deleted
	assert := assert.New(t)
	c := newClient(t)
	ctx := context.Background()
	_, err := c.Transcribe(ctx, strings.NewReader("hello\n"), schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "one"}}, nil)
	require.NoError(t, err)

	list, err := c.ListTasks(ctx, schema.TaskListRequest{Kind: "transcribe", State: schema.StateDone})
	require.NoError(t, err)
	require.Len(t, list.Body, 1)
	id := list.Body[0].Id
	record, err := c.GetTask(ctx, id)
	if assert.NoError(err) {
		assert.Equal(schema.StateDone, record.State)
	}
	_, err = c.CancelTask(ctx, id)
	assert.Equal(http.StatusConflict, status(err))
	record, err = c.DeleteTask(ctx, id)
	if assert.NoError(err) {
		assert.Equal(id, record.Id)
	}
	_, err = c.GetTask(ctx, id)
	assert.Equal(http.StatusNotFound, status(err))
	_, err = c.DeleteTask(ctx, uuid.New())
	assert.Equal(http.StatusNotFound, status(err))
}

func Test_Task_002(t *testing.T) {
	// A running transcription's task is cancelled, which isn't deleted
	// while it's running, and the transcription ends with a conflict
	assert := assert.New(t)
	c := newStreamingClient(t)
	ctx := context.Background()
	r, w := io.Pipe()
	defer w.Close()
	go w.Write([]byte("hello\n")) // The start of the audio, then nothing more
	done := make(chan error, 1)
	go func() {
		_, err := c.Transcribe(ctx, r, schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "one"}}, func(*schema.Segment) error { return nil })
		done <- err
	}()

	var id uuid.UUID
	require.Eventually(t, func() bool {
		list, err := c.ListTasks(ctx, schema.TaskListRequest{State: schema.StateRunning})
		if err != nil || len(list.Body) == 0 {
			return false
		}
		id = list.Body[0].Id
		return true
	}, 5*time.Second, 5*time.Millisecond)
	_, err := c.DeleteTask(ctx, id)
	assert.Equal(http.StatusConflict, status(err))
	record, err := c.CancelTask(ctx, id)
	if assert.NoError(err) {
		assert.Equal(schema.StateCancelled, record.State)
	}
	select {
	case err := <-done:
		assert.Equal(http.StatusConflict, status(err), err)
	case <-time.After(5 * time.Second):
		t.Fatal("the transcription didn't end")
	}
}
