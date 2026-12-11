package httphandler_test

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	httphandler "github.com/mutablelogic/go-whisper/inference/httphandler"
	schema "github.com/mutablelogic/go-whisper/schema"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

func Test_Transcribe_001(t *testing.T) {
	// Audio in the body is transcribed with the values in the query
	assert := assert.New(t)
	server := newServer(t)
	status, body := do(t, http.MethodPost, server.URL+"/api/transcribe?model=one&language=fr&diarize=true", "audio/wav", strings.NewReader("hello\nworld\n"))
	if assert.Equal(http.StatusOK, status, string(body)) {
		result := decode[schema.Transcription](t, body)
		assert.Equal("transcribe", result.Task)
		assert.Equal("fr", result.Language)
		assert.Equal("hello world", result.Text)
		assert.Equal(schema.Timestamp(2*time.Second), result.Duration)
		assert.Len(result.Segments, 2)
	}
	if requests := server.engine.Requests(); assert.Len(requests, 1) {
		req := requests[0].(schema.TranscribeRequest)
		assert.Equal("one", req.Model)
		if assert.NotNil(req.Diarize) {
			assert.True(*req.Diarize)
		}
	}
}

func Test_Transcribe_002(t *testing.T) {
	// Audio in a form is translated with the values before it
	assert := assert.New(t)
	server := newServer(t)
	contentType, form := newForm(t, map[string]string{"model": "one"}, "hello\nworld\n")
	status, body := do(t, http.MethodPost, server.URL+"/api/translate", contentType, form)
	if assert.Equal(http.StatusOK, status, string(body)) {
		result := decode[schema.Transcription](t, body)
		assert.Equal("translate", result.Task)
		assert.Equal("en", result.Language)
		assert.Equal("HELLO WORLD", result.Text)
	}
}

func Test_Transcribe_003(t *testing.T) {
	// A stream has the task, each segment, then the result without them
	assert := assert.New(t)
	server := newServer(t)
	status, body := do(t, http.MethodPost, server.URL+"/api/transcribe?model=two", "audio/wav", strings.NewReader("hello\nworld\n"), "Accept", "text/event-stream")
	assert.Equal(http.StatusOK, status)
	got := events(t, body)
	if assert.Equal([]string{schema.EventTask, schema.EventSegment, schema.EventSegment, schema.EventDone}, names(got)) {
		assert.Equal("transcribe", decode[schema.Task](t, []byte(got[0].data)).Kind)
		assert.Equal(" world", decode[schema.Segment](t, []byte(got[2].data)).Text)
		assert.Equal("en", decode[schema.Segment](t, []byte(got[2].data)).Language)
		result := decode[schema.Transcription](t, []byte(got[3].data))
		assert.Equal("hello world", result.Text)
		assert.Equal("en", result.Language)
		assert.Empty(result.Segments)
	}

	// An error is the last event, which is an error response
	status, body = do(t, http.MethodPost, server.URL+"/api/translate?model=two", "audio/wav", strings.NewReader("hello"), "Accept", "text/event-stream")
	assert.Equal(http.StatusOK, status)
	got = events(t, body)
	if assert.Equal([]string{schema.EventError}, names(got)) {
		assert.Equal(http.StatusBadRequest, decode[httpresponse.ErrResponse](t, []byte(got[0].data)).Code)
	}
}

func Test_Transcribe_004(t *testing.T) {
	// Errors
	assert := assert.New(t)
	server := newServer(t)
	url := server.URL + "/api/"
	for _, test := range []struct {
		path        string
		contentType string
		body        io.Reader
		status      int
	}{
		{"transcribe", "audio/wav", strings.NewReader("hello"), http.StatusBadRequest},                         // No model
		{"transcribe?model=three", "audio/wav", strings.NewReader("hello"), http.StatusNotFound},               // No engine has it
		{"translate?model=two", "audio/wav", strings.NewReader("hello"), http.StatusBadRequest},                // It doesn't translate
		{"transcribe?model=one&temperature=x", "audio/wav", strings.NewReader("hello"), http.StatusBadRequest}, // Invalid value
		{"transcribe?model=fail", "audio/wav", strings.NewReader("hello"), http.StatusInternalServerError},     // The task fails
	} {
		status, body := do(t, http.MethodPost, url+test.path, test.contentType, test.body)
		assert.Equal(test.status, status, "%s: %s", test.path, body)
	}

	// A failed task's error is its error response
	status, body := do(t, http.MethodPost, url+"transcribe?model=fail", "audio/wav", strings.NewReader("hello"))
	if assert.Equal(http.StatusInternalServerError, status) {
		response := decode[httpresponse.ErrResponse](t, body)
		assert.Equal(http.StatusInternalServerError, response.Code)
		assert.Contains(response.Reason, "can't load")
	}

	// A form without audio, and with two files
	contentType, form := newForm(t, map[string]string{"model": "one"}, "")
	status, _ = do(t, http.MethodPost, url+"transcribe", contentType, form)
	assert.Equal(http.StatusBadRequest, status)
	contentType, form = newForm(t, map[string]string{"model": "one"}, "hello", "world")
	status, _ = do(t, http.MethodPost, url+"transcribe", contentType, form)
	assert.Equal(http.StatusBadRequest, status)
}

func Test_Transcribe_006(t *testing.T) {
	// A client which waits to be asked to continue before it sends the
	// audio, as curl does with a large body, is asked before the stream
	// starts
	assert := assert.New(t)
	server := newServer(t)
	client := &http.Client{Transport: &http.Transport{ExpectContinueTimeout: time.Minute}}
	req, err := http.NewRequest(http.MethodPost, server.URL+"/api/transcribe?model=one", strings.NewReader("hello\nworld\n"))
	require.NoError(t, err)
	req.Header.Set("Expect", "100-continue")
	req.Header.Set("Accept", "text/event-stream")
	resp, err := client.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal([]string{schema.EventTask, schema.EventSegment, schema.EventSegment, schema.EventDone}, names(events(t, body)))
}

func Test_Transcribe_005(t *testing.T) {
	// Closing the request cancels the task, which finishes
	assert := assert.New(t)
	server := newServer(t)
	r, w := io.Pipe()
	defer w.Close()
	go w.Write([]byte("hello\n")) // The start of the audio, which is uploaded until the request is closed
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/api/transcribe?model=one", r)
	require.NoError(t, err)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	// Read the task's event, then close the request while the audio is
	// being uploaded
	task := taskEvent(t, resp.Body)
	cancel()

	// The task finishes, without finishing the audio
	record, err := server.manager.Tasks().Wait(context.Background(), task.Id)
	if assert.NoError(err) {
		assert.True(record.State.Finished())
		assert.NotEqual(schema.StateDone, record.State)
	}
}

func Test_Transcribe_007(t *testing.T) {
	// An upload which stalls is interrupted when the server stops, which
	// doesn't close its connection, so its task finishes
	assert := assert.New(t)
	server := newServer(t)
	r, w := io.Pipe()
	defer w.Close()
	go w.Write([]byte("hello\n")) // The start of the audio, then nothing more
	req, err := http.NewRequest(http.MethodPost, server.URL+"/api/transcribe?model=one", r)
	require.NoError(t, err)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	task := taskEvent(t, resp.Body)

	// The task is still reading the audio until the server stops
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err = server.manager.Tasks().Wait(ctx, task.Id)
	assert.ErrorIs(err, context.DeadlineExceeded)
	server.stop()
	ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	record, err := server.manager.Tasks().Wait(ctx, task.Id)
	if assert.NoError(err) {
		assert.True(record.State.Finished())
		assert.NotEqual(schema.StateDone, record.State)
	}
}

func Test_Transcribe_008(t *testing.T) {
	// Cancelling the task of an upload which stalls interrupts it, so the
	// task is cancelled, and the request ends
	assert := assert.New(t)
	server := newServer(t)
	r, w := io.Pipe()
	defer w.Close()
	go w.Write([]byte("hello\n")) // The start of the audio, then nothing more
	req, err := http.NewRequest(http.MethodPost, server.URL+"/api/transcribe?model=one", r)
	require.NoError(t, err)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	task := taskEvent(t, resp.Body)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	record, err := server.manager.Tasks().Cancel(ctx, task.Id)
	if assert.NoError(err) {
		assert.Equal(schema.StateCancelled, record.State)
	}
	rest, err := io.ReadAll(resp.Body)
	assert.NoError(err)
	assert.Contains(string(rest), "event: "+schema.EventError)
}

///////////////////////////////////////////////////////////////////////////////
// HELPERS

func Test_Spoken_001(t *testing.T) {
	assert := assert.New(t)
	segment := func(language string, start, end int) *schema.Segment {
		return &schema.Segment{Language: language, Start: schema.Timestamp(time.Duration(start) * time.Second), End: schema.Timestamp(time.Duration(end) * time.Second)}
	}

	// No segments, or none with a language
	assert.Equal("", httphandler.Spoken(nil))
	assert.Equal("", httphandler.Spoken([]*schema.Segment{segment("", 0, 1)}))

	// The language with most speech, not most segments
	assert.Equal("de", httphandler.Spoken([]*schema.Segment{segment("en", 0, 1), segment("en", 1, 2), segment("de", 2, 5)}))

	// The first seen, when tied
	assert.Equal("fr", httphandler.Spoken([]*schema.Segment{segment("fr", 0, 2), segment("en", 2, 4)}))
}

// taskEvent reads a stream until its task's event, and returns the task
func taskEvent(t *testing.T, r io.Reader) schema.Task {
	t.Helper()
	var task schema.Task
	scanner := bufio.NewScanner(r)
	for name := ""; scanner.Scan(); {
		if line := scanner.Text(); strings.HasPrefix(line, "event: ") {
			name = strings.TrimPrefix(line, "event: ")
		} else if name == schema.EventTask && strings.HasPrefix(line, "data: ") {
			task = decode[schema.Task](t, []byte(strings.TrimPrefix(line, "data: ")))
			break
		}
	}
	require.NotEmpty(t, task.Kind)
	return task
}

// newForm returns a form with the values, then a file with each content
func newForm(t *testing.T, values map[string]string, files ...string) (string, io.Reader) {
	t.Helper()
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	for key, value := range values {
		require.NoError(t, form.WriteField(key, value))
	}
	for _, content := range files {
		if content == "" {
			continue
		}
		w, err := form.CreateFormFile("audio", "audio.wav")
		require.NoError(t, err)
		_, err = w.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, form.Close())
	return form.FormDataContentType(), &buf
}

func Test_Transcribe_009(t *testing.T) {
	// Without a language, the result has the one detected, as do its segments
	assert := assert.New(t)
	server := newServer(t)
	status, body := do(t, http.MethodPost, server.URL+"/api/transcribe?model=one", "audio/wav", strings.NewReader("hello\nworld\n"))
	if assert.Equal(http.StatusOK, status, string(body)) {
		result := decode[schema.Transcription](t, body)
		assert.Equal("en", result.Language)
		for _, segment := range result.Segments {
			assert.Equal("en", segment.Language)
		}
	}
}

func Test_Transcribe_010(t *testing.T) {
	// With language=auto, the result has the one detected
	assert := assert.New(t)
	server := newServer(t)
	status, body := do(t, http.MethodPost, server.URL+"/api/transcribe?model=one&language=AUTO", "audio/wav", strings.NewReader("hello\n"))
	if assert.Equal(http.StatusOK, status, string(body)) {
		assert.Equal("en", decode[schema.Transcription](t, body).Language)
	}
}

func Test_Transcribe_011(t *testing.T) {
	// A model which reports no language, as Parakeet doesn't, gives a result
	// without one, rather than the language given
	assert := assert.New(t)
	hub := test.NewHub(t)
	engine := test.NewEngine("a", test.ModelSilent)
	hub.Add("owner/repo/silent.bin", "silent", true)
	engine.SetFiles(test.ModelSilent, schema.ModelFile{URL: "hf://owner/repo/silent.bin"})
	engine.SetCapabilities(test.ModelSilent, schema.CapabilityTranscribe)
	server := newServerOf(t, hub, engine, nil)
	status, body := do(t, http.MethodPost, server.URL+"/api/transcribe?model="+test.ModelSilent+"&language=de", "audio/wav", strings.NewReader("hallo\n"))
	if assert.Equal(http.StatusOK, status, string(body)) {
		assert.Empty(decode[schema.Transcription](t, body).Language)
	}
}

func Test_Transcribe_012(t *testing.T) {
	// An upload isn't live, so its stream has no partial text
	assert := assert.New(t)
	server := newServer(t)
	status, body := do(t, http.MethodPost, server.URL+"/api/transcribe?model=one", "audio/wav", strings.NewReader("hello\nworld\n"), "Accept", "text/event-stream")
	if assert.Equal(http.StatusOK, status, string(body)) {
		assert.Equal([]string{schema.EventTask, schema.EventSegment, schema.EventSegment, schema.EventDone}, names(events(t, body)))
	}
	if requests := server.engine.Requests(); assert.Len(requests, 1) {
		assert.False(requests[0].(schema.TranscribeRequest).Live)
	}
}
