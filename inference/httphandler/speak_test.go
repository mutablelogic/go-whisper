package httphandler_test

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

func Test_Speak_001(t *testing.T) {
	// Speech is streamed as WAV, by default, or PCM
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
}

func Test_Speak_002(t *testing.T) {
	// Errors before the audio are error responses
	assert := assert.New(t)
	server := newServer(t)
	url := server.URL + "/api/speak"
	for body, status := range map[string]int{
		`{`:                   http.StatusBadRequest,
		`{"model":"speaker"}`: http.StatusBadRequest,
		`{"model":"speaker","text":"hi","format":"mp3"}`: http.StatusBadRequest,
		`{"model":"one","text":"hi"}`:                    http.StatusBadRequest,
		`{"model":"missing","text":"hi"}`:                http.StatusNotFound,
	} {
		resp := post(t, url, body)
		assert.Equal(status, resp.StatusCode, body)
		assert.Equal("application/json", resp.Header.Get("Content-Type"), body)
		resp.Body.Close()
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
		assert.EqualValues(1, decode[schema.VoiceList](t, data).Count)
	}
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
