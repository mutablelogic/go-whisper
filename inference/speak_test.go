package inference_test

import (
	"bytes"
	"context"
	"os"
	"testing"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	inference "github.com/mutablelogic/go-whisper/inference"
	schema "github.com/mutablelogic/go-whisper/schema"
	test "github.com/mutablelogic/go-whisper/test"
	voice "github.com/mutablelogic/go-whisper/voice"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

func Test_Speak_001(t *testing.T) {
	// Speech runs on the task manager, writing the audio as it's made, once
	// it's started, and its record has its request and progress
	assert := assert.New(t)
	manager := newSpeaker(t)
	audio := &audioWriter{}
	record, err := manager.Speak(context.Background(), schema.SpeakRequest{Model: test.ModelSpeaker, Text: "one two three", Format: schema.FormatPCM}, audio)
	require.NoError(t, err)
	assert.Equal(string(schema.CapabilitySpeak), record.Kind)
	record = wait(t, manager, record)
	assert.Equal(schema.StateDone, record.State)
	assert.JSONEq(`{"model":"speaker","text":"one two three","format":"pcm"}`, string(record.Request))
	assert.Equal(&schema.Progress{Current: 3 * test.SpeakerSamples}, record.Progress)
	assert.Equal(1, audio.starts)
	assert.Equal(test.SpeakerSampleRate, audio.sampleRate)
	assert.Equal(1, audio.channels)
	assert.Equal(3*test.SpeakerSamples*2, audio.Len())
}

// audioWriter records the audio, and its start
type audioWriter struct {
	bytes.Buffer
	starts, sampleRate, channels int
}

func (a *audioWriter) Start(_ context.Context, sampleRate, channels int) error {
	a.starts++
	a.sampleRate, a.channels = sampleRate, channels
	return nil
}

func Test_Speak_002(t *testing.T) {
	// A request needs text, a speed which isn't negative, a format, and a
	// model which speaks its language
	assert := assert.New(t)
	manager := newSpeaker(t)
	speak := func(req schema.SpeakRequest) error {
		if req.Model == "" {
			req.Model = test.ModelSpeaker
		}
		_, err := manager.Speak(context.Background(), req, nil)
		return err
	}
	assert.ErrorIs(speak(schema.SpeakRequest{}), httpresponse.ErrBadRequest)
	assert.ErrorIs(speak(schema.SpeakRequest{Text: "hi", Speed: -1}), httpresponse.ErrBadRequest)
	assert.ErrorIs(speak(schema.SpeakRequest{Text: "hi", Format: "ogg"}), httpresponse.ErrBadRequest)
	assert.ErrorIs(speak(schema.SpeakRequest{Text: "hi", Model: "one"}), httpresponse.ErrBadRequest, "doesn't speak")
	assert.ErrorIs(speak(schema.SpeakRequest{Text: "hi", Model: "missing"}), httpresponse.ErrNotFound)
	assert.ErrorIs(speak(schema.SpeakRequest{Text: "hallo", Language: "de"}), httpresponse.ErrBadRequest, "doesn't support de")
}

func Test_Speak_003(t *testing.T) {
	// A voice is the model's own, or a stored one, which it clones, or else
	// it goes to the model
	assert := assert.New(t)
	voices, err := voice.New(t.TempDir())
	require.NoError(t, err)
	jfk, err := os.Open("../samples/jfk.wav")
	require.NoError(t, err)
	defer jfk.Close()
	_, err = voices.CreateVoice(context.Background(), "jfk", schema.VoiceMeta{Transcript: "ask not", Language: "en"}, jfk)
	require.NoError(t, err)
	_, err = voices.CreateVoice(context.Background(), "alice", schema.VoiceMeta{}, func() *os.File {
		f, _ := os.Open("../samples/jfk.wav")
		t.Cleanup(func() { f.Close() })
		return f
	}())
	require.NoError(t, err)

	engine := test.NewEngine("a", test.ModelSpeaker)
	engine.SetCapabilities(test.ModelSpeaker, schema.CapabilitySpeak, schema.CapabilityClone)
	manager := newManagerWith(t, inference.WithEngine(engine), inference.WithVoices(voices))
	speak := func(v string) *schema.SpeakRequest {
		record, err := manager.Speak(context.Background(), schema.SpeakRequest{Model: test.ModelSpeaker, Text: "hi", Voice: v}, nil)
		require.NoError(t, err)
		record = wait(t, manager, record)
		require.Equal(t, schema.StateDone, record.State, record.Error)
		reqs := engine.Requests()
		req := reqs[len(reqs)-1].(schema.SpeakRequest)
		return &req
	}
	assert.Nil(speak("").Clip)
	assert.Nil(speak("alice").Clip, "its own, rather than the stored one")
	assert.Nil(speak("nobody").Clip, "to the model")
	if req := speak("JFK"); assert.NotNil(req.Clip) {
		assert.Equal("jfk", req.Clip.Name)
		assert.Equal("ask not", req.Clip.Transcript)
		assert.EqualValues(req.Clip.Size, len(req.Audio), "with its clip's audio")
	}

	// The model's record has its voices, once it's loaded
	model, err := manager.GetModel(context.Background(), test.ModelSpeaker)
	if assert.NoError(err) {
		assert.Equal([]string{"alice", "bob"}, model.Voices)
		assert.Contains(model.Capabilities, schema.CapabilityClone)
	}
}

// newSpeaker returns a manager with an engine whose speaker speaks
func newSpeaker(t *testing.T) *inference.Manager {
	t.Helper()
	engine := test.NewEngine("a", "one", test.ModelSpeaker)
	engine.SetCapabilities(test.ModelSpeaker, schema.CapabilitySpeak, schema.CapabilityClone)
	engine.SetLanguages(test.ModelSpeaker, "en")
	return newManagerWith(t, inference.WithEngine(engine))
}

// newManagerWith returns a manager with the options
func newManagerWith(t *testing.T, opt ...inference.Opt) *inference.Manager {
	t.Helper()
	manager, err := inference.New(t.TempDir(), test.NewTaskManager(t), opt...)
	require.NoError(t, err)
	t.Cleanup(func() { manager.Close() })
	return manager
}
