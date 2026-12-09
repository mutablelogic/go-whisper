package httpclient_test

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"testing"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

func Test_Speak_001(t *testing.T) {
	// Speech is written as it's spoken, as WAV or PCM, and errors are the
	// server's error responses
	assert := assert.New(t)
	c := newStreamingClient(t)
	ctx := context.Background()

	var buf bytes.Buffer
	audio, err := c.Speak(ctx, schema.SpeakRequest{Model: test.ModelSpeaker, Text: "one two"}, &buf)
	if assert.NoError(err) {
		assert.Equal("audio/wav", audio.ContentType)
		assert.EqualValues(44+2*test.SpeakerSamples*2, audio.Size)
		assert.Equal(int(audio.Size), buf.Len())
	}

	buf.Reset()
	audio, err = c.Speak(ctx, schema.SpeakRequest{Model: test.ModelSpeaker, Text: "one", Format: schema.FormatPCM}, &buf)
	if assert.NoError(err) {
		assert.Equal("audio/pcm", audio.ContentType)
		assert.Equal(test.SpeakerSampleRate, audio.SampleRate)
		assert.Equal(1, audio.Channels)
		assert.EqualValues(test.SpeakerSamples*2, audio.Size)
	}

	_, err = c.Speak(ctx, schema.SpeakRequest{Model: "missing", Text: "one"}, &buf)
	assert.Equal(http.StatusNotFound, status(err))
	_, err = c.Speak(ctx, schema.SpeakRequest{Model: test.ModelSpeaker}, &buf)
	assert.Equal(http.StatusBadRequest, status(err))
}

func Test_Voice_001(t *testing.T) {
	// Voices are stored, listed, got, updated and deleted
	assert := assert.New(t)
	c := newClient(t)
	ctx := context.Background()
	jfk, err := os.Open("../samples/jfk.wav")
	require.NoError(t, err)

	v, err := c.CreateVoice(ctx, "jfk", schema.VoiceMeta{Transcript: "ask not", Language: "en"}, jfk)
	if assert.NoError(err) {
		assert.Equal("jfk", v.Name)
		assert.Equal("ask not", v.Transcript)
	}
	list, err := c.ListVoices(ctx, schema.VoiceListRequest{Language: "en"})
	if assert.NoError(err) {
		assert.EqualValues(1, list.Count)
	}
	v, err = c.UpdateVoice(ctx, "jfk", schema.VoiceMeta{Description: "A president"})
	if assert.NoError(err) {
		assert.Equal("A president", v.Description)
	}
	v, err = c.GetVoice(ctx, "JFK")
	if assert.NoError(err) {
		assert.Equal("A president", v.Description)
	}
	_, err = c.DeleteVoice(ctx, "jfk")
	assert.NoError(err)
	_, err = c.GetVoice(ctx, "jfk")
	assert.Equal(http.StatusNotFound, status(err))
}
