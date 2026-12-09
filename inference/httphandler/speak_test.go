package httphandler_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

func Test_Speak_001(t *testing.T) {
	// Speech is streamed as WAV, by default, PCM, or encoded
	assert := assert.New(t)
	server := newServer(t)
	url := server.URL + "/api/speak"
	sample := uint16(16384) // SpeakerSample, 0.5, as signed 16-bit

	// WAV, with a header whose sizes are the most they can be
	resp := post(t, url, `{"model":"speaker","text":"one two three"}`)
	assert.Equal(http.StatusOK, resp.StatusCode)
	assert.Equal("audio/wav", resp.Header.Get("Content-Type"))
	data := body(t, resp)
	if assert.Len(data, 44+3*test.SpeakerSamples*2) {
		assert.Equal("RIFF", string(data[:4]))
		assert.Equal(uint32(0xFFFFFFFF), binary.LittleEndian.Uint32(data[4:]))
		assert.Equal(uint16(1), binary.LittleEndian.Uint16(data[22:]), "channels")
		assert.Equal(uint32(test.SpeakerSampleRate), binary.LittleEndian.Uint32(data[24:]))
		assert.Equal(sample, binary.LittleEndian.Uint16(data[44:]))
	}

	// PCM, with the rate and channels in the content type
	resp = post(t, url, `{"model":"speaker","text":"one two","format":"pcm"}`)
	assert.Equal(http.StatusOK, resp.StatusCode)
	assert.Equal("audio/pcm;rate=24000;channels=1", resp.Header.Get("Content-Type"))
	data = body(t, resp)
	if assert.Len(data, 2*test.SpeakerSamples*2) {
		assert.Equal(sample, binary.LittleEndian.Uint16(data))
	}
	if reqs := server.speaker.Requests(); assert.Len(reqs, 2) {
		assert.Equal("one two", reqs[1].(schema.SpeakRequest).Text)
	}

	// The other formats have their content types
	for format, contentType := range map[string]string{
		schema.FormatMP3:  "audio/mpeg",
		schema.FormatOpus: "audio/ogg;codecs=opus",
		schema.FormatFLAC: "audio/flac",
	} {
		resp = post(t, url, `{"model":"speaker","text":"one","format":"`+format+`"}`)
		assert.Equal(http.StatusOK, resp.StatusCode)
		assert.Equal(contentType, resp.Header.Get("Content-Type"))
		resp.Body.Close()
	}
}

func Test_Speak_002(t *testing.T) {
	// Errors before the audio are error responses
	assert := assert.New(t)
	server := newServer(t)
	url := server.URL + "/api/speak"
	for body, status := range map[string]int{
		`{`:                   http.StatusBadRequest,
		`{"model":"speaker"}`: http.StatusBadRequest,
		`{"model":"speaker","text":"hi","format":"ogg"}`: http.StatusBadRequest,
		`{"model":"one","text":"hi"}`:                    http.StatusBadRequest,
		`{"model":"missing","text":"hi"}`:                http.StatusNotFound,
	} {
		resp := post(t, url, body)
		assert.Equal(status, resp.StatusCode, body)
		assert.Equal("application/json", resp.Header.Get("Content-Type"), body)
		resp.Body.Close()
	}
}

func Test_Speak_003(t *testing.T) {
	// An error once the audio has started aborts the response, so it's
	// seen to be short
	assert := assert.New(t)
	server := newServer(t)
	resp := post(t, server.URL+"/api/speak", `{"model":"speaker","text":"one two `+test.SpeakerFail+`","format":"pcm"}`)
	assert.Equal(http.StatusOK, resp.StatusCode)
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	assert.Error(err)
	assert.Len(data, 2*test.SpeakerSamples*2)
}

func Test_Speak_004(t *testing.T) {
	// Cancelling the task ends a write to a client which doesn't read
	assert := assert.New(t)
	server := newServer(t)
	resp := post(t, server.URL+"/api/speak", `{"model":"speaker","text":"`+strings.Repeat("word ", 100000)+`","format":"pcm"}`)
	defer resp.Body.Close()

	// Wait until the speech stalls, as the response isn't read
	tasks := server.manager.Tasks()
	var task *schema.Task
	var progress uint64
	for stalled := 0; stalled < 5; {
		time.Sleep(50 * time.Millisecond)
		list, err := tasks.List(context.Background(), schema.TaskListRequest{State: schema.StateRunning})
		require.NoError(t, err)
		require.Len(t, list.Body, 1, "speaking")
		task = list.Body[0]
		if task.Progress != nil && task.Progress.Current == progress {
			stalled++
		} else if task.Progress != nil {
			stalled, progress = 0, task.Progress.Current
		}
	}
	require.Less(t, progress, uint64(100000*test.SpeakerSamples), "it stalled")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	record, err := tasks.Cancel(ctx, task.Id)
	if assert.NoError(err) {
		assert.Equal(schema.StateCancelled, record.State)
	}
}

func Test_Voice_001(t *testing.T) {
	// Voices are stored, from a clip in the body or a form, listed, got,
	// updated and deleted, and a stored voice is cloned
	assert := assert.New(t)
	server := newServer(t)
	url := server.URL + "/api/voice"
	jfk, err := os.ReadFile("../../samples/jfk.wav")
	require.NoError(t, err)

	// Stored, from the body, with the values in the query
	status, data := do(t, http.MethodPost, url+"?name=jfk&transcript=ask+not&language=en", "application/octet-stream", bytes.NewReader(jfk))
	if assert.Equal(http.StatusCreated, status, string(data)) {
		v := decode[schema.Voice](t, data)
		assert.Equal("jfk", v.Name)
		assert.Equal("ask not", v.Transcript)
		assert.Equal("wav", v.Format)
	}
	status, _ = do(t, http.MethodPost, url+"?name=JFK", "application/octet-stream", bytes.NewReader(jfk))
	assert.Equal(http.StatusConflict, status)
	status, _ = do(t, http.MethodPost, url+"?name=bad", "application/octet-stream", strings.NewReader("not audio"))
	assert.Equal(http.StatusBadRequest, status)

	// Listed, got and updated
	status, data = do(t, http.MethodGet, url, "", nil)
	if assert.Equal(http.StatusOK, status) {
		list := decode[schema.VoiceList](t, data)
		if assert.EqualValues(1, list.Count) && assert.Len(list.Body, 1) {
			assert.Equal([]string{test.ModelSpeaker}, list.Body[0].Models, "the models which clone it")
		}
	}
	status, _ = do(t, http.MethodGet, url+"?model=missing", "", nil)
	assert.Equal(http.StatusNotFound, status)
	status, data = do(t, http.MethodPatch, url+"/jfk", "application/json", strings.NewReader(`{"description":"A president","transcript":"ask not"}`))
	if assert.Equal(http.StatusOK, status, string(data)) {
		assert.Equal("A president", decode[schema.Voice](t, data).Description)
	}
	status, data = do(t, http.MethodGet, url+"/JFK", "", nil)
	if assert.Equal(http.StatusOK, status) {
		assert.Equal("A president", decode[schema.Voice](t, data).Description)
	}

	// Cloned
	resp := post(t, server.URL+"/api/speak", `{"model":"speaker","text":"hi","voice":"jfk"}`)
	assert.Equal(http.StatusOK, resp.StatusCode)
	body(t, resp)
	if reqs := server.speaker.Requests(); assert.Len(reqs, 1) {
		if clip := reqs[0].(schema.SpeakRequest).Clip; assert.NotNil(clip) {
			assert.Equal("ask not", clip.Transcript)
		}
	}

	// Deleted
	status, _ = do(t, http.MethodDelete, url+"/jfk", "", nil)
	assert.Equal(http.StatusOK, status)
	status, _ = do(t, http.MethodGet, url+"/jfk", "", nil)
	assert.Equal(http.StatusNotFound, status)
	resp = post(t, server.URL+"/api/speak", `{"model":"speaker","text":"hi","voice":"jfk"}`)
	assert.Equal(http.StatusOK, resp.StatusCode, "to the model, which has its own voices")
	resp.Body.Close()
}

func Test_Voice_002(t *testing.T) {
	// A form with a second clip is refused, and stores neither, so it can
	// be sent again with one
	assert := assert.New(t)
	server := newServer(t)
	url := server.URL + "/api/voice"
	jfk, err := os.ReadFile("../../samples/jfk.wav")
	require.NoError(t, err)
	form := func(clips int) (string, *bytes.Buffer) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		require.NoError(t, w.WriteField("name", "jfk"))
		for range clips {
			part, err := w.CreateFormFile("clip", "jfk.wav")
			require.NoError(t, err)
			_, err = part.Write(jfk)
			require.NoError(t, err)
		}
		require.NoError(t, w.Close())
		return w.FormDataContentType(), &buf
	}

	contentType, data := form(2)
	status, _ := do(t, http.MethodPost, url, contentType, data)
	assert.Equal(http.StatusBadRequest, status)
	status, _ = do(t, http.MethodGet, url+"/jfk", "", nil)
	assert.Equal(http.StatusNotFound, status)
	contentType, data = form(1)
	status, body := do(t, http.MethodPost, url, contentType, data)
	assert.Equal(http.StatusCreated, status, string(body))
}

// post posts JSON, and returns the response, whose body the caller closes
func post(t *testing.T, url, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	require.NoError(t, err)
	return resp
}

// body reads and closes a response's body
func body(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return data
}
