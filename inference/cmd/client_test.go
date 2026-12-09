//go:build !client

package cmd_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	// Packages
	client "github.com/mutablelogic/go-client"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	httprouter "github.com/mutablelogic/go-server/pkg/httprouter"
	servertest "github.com/mutablelogic/go-server/test"
	inference "github.com/mutablelogic/go-whisper/inference"
	cmd "github.com/mutablelogic/go-whisper/inference/cmd"
	httphandler "github.com/mutablelogic/go-whisper/inference/httphandler"
	schema "github.com/mutablelogic/go-whisper/schema"
	test "github.com/mutablelogic/go-whisper/test"
	voice "github.com/mutablelogic/go-whisper/voice"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

func Test_Client_001(t *testing.T) {
	// Models are listed, got, pulled and deleted
	assert := assert.New(t)
	ctx := newClientCommand(t)
	out := cmd.Stdout(t)

	require.NoError(t, (&cmd.ModelListCmd{}).Run(ctx))
	assert.Contains(out.String(), "one")
	assert.Contains(out.String(), "two")
	out.Reset()

	require.NoError(t, (&cmd.ModelPullCmd{Id: "one", KeepAlive: time.Hour}).Run(ctx))
	assert.Equal("Loaded model one\n", out.String())
	out.Reset()
	require.NoError(t, (&cmd.ModelPullCmd{Id: "two", Progress: true}).Run(ctx))
	assert.Equal("Pulled model two\n", out.String(), "no progress without a terminal")
	out.Reset()

	require.NoError(t, (&cmd.ModelGetCmd{Id: "two"}).Run(ctx))
	assert.Contains(out.String(), `"id": "two"`)
	out.Reset()

	require.NoError(t, (&cmd.ModelDeleteCmd{Id: "two"}).Run(ctx))
	assert.Equal("Deleted model two\n", out.String())
	assert.Equal(http.StatusNotFound, status((&cmd.ModelDeleteCmd{Id: "two"}).Run(ctx)))
	assert.Equal(http.StatusNotFound, status((&cmd.ModelGetCmd{Id: "three"}).Run(ctx)))
}

func Test_Client_002(t *testing.T) {
	// Audio in a file is transcribed and translated, a segment a line, and
	// with --debug, the transcription is printed
	assert := assert.New(t)
	ctx := newClientCommand(t)
	out, report := cmd.Stdout(t), cmd.Stderr(t)
	file := filepath.Join(t.TempDir(), "audio.wav")
	require.NoError(t, os.WriteFile(file, []byte("hello\nworld\n"), 0o644))

	transcribe := cmd.TranscribeCmd{TranslateCmd: cmd.TranslateCmd{Model: "one", Path: file, Language: "fr"}}
	require.NoError(t, transcribe.Run(ctx))
	assert.Equal("[00:00.000 --> 00:01.000] hello\n[00:01.000 --> 00:02.000] world\n", out.String())
	assert.Equal("Pulling model one\n", report.String(), "pulled, as it wasn't")
	out.Reset()

	translate := cmd.TranslateCmd{Model: "one", Path: file}
	require.NoError(t, translate.Run(ctx))
	assert.Equal("[00:00.000 --> 00:01.000] HELLO\n[00:01.000 --> 00:02.000] WORLD\n", out.String())
	assert.Equal("Pulling model one\n", report.String(), "once")
	out.Reset()

	// And as text and subtitles, whose cue is the segments joined
	for format, want := range map[string]string{
		"text": "hello world\n",
		"srt":  "1\n00:00:00,000 --> 00:00:02,000\nhello world\n\n",
		"vtt":  "WEBVTT\n\nNOTE\nmodel: one\nlanguage: fr\n\n00:00:00.000 --> 00:00:02.000\nhello world\n\n",
	} {
		formatted := transcribe
		formatted.Format = format
		require.NoError(t, formatted.Run(ctx))
		assert.Equal(want, out.String(), format)
		out.Reset()
	}

	ctx.debug = true
	require.NoError(t, transcribe.Run(ctx))
	assert.Contains(out.String(), `"text": "hello world"`)
	assert.Contains(out.String(), `"language": "fr"`)
}

func Test_Client_003(t *testing.T) {
	// A file which isn't there, a model which isn't, and a server which
	// isn't
	assert := assert.New(t)
	ctx := newClientCommand(t)
	cmd.Stdout(t)
	file := filepath.Join(t.TempDir(), "audio.wav")
	require.NoError(t, os.WriteFile(file, []byte("hello\n"), 0o644))

	assert.ErrorIs((&cmd.TranscribeCmd{TranslateCmd: cmd.TranslateCmd{Model: "one", Path: file + ".missing"}}).Run(ctx), os.ErrNotExist)
	assert.Equal(http.StatusNotFound, status((&cmd.TranscribeCmd{TranslateCmd: cmd.TranslateCmd{Model: "three", Path: file}}).Run(ctx)))
	ctx.endpoint = ""
	assert.Error((&cmd.ModelListCmd{}).Run(ctx))
}

///////////////////////////////////////////////////////////////////////////////
// HELPERS

func Test_Client_004(t *testing.T) {
	// Voices are stored, listed, updated and deleted, and text is spoken to
	// a file
	assert := assert.New(t)
	ctx := newClientCommand(t)
	out, report := cmd.Stdout(t), cmd.Stderr(t)

	create := cmd.VoiceCreateCmd{Name: "jfk", Path: "../../samples/jfk.wav", VoiceMeta: schema.VoiceMeta{Transcript: "ask not", Language: "en"}}
	require.NoError(t, create.Run(ctx))
	assert.Equal("Stored voice jfk (11.0s)\n", out.String())
	out.Reset()
	require.NoError(t, (&cmd.VoiceListCmd{}).Run(ctx))
	assert.Contains(out.String(), "jfk")
	out.Reset()
	require.NoError(t, (&cmd.VoiceUpdateCmd{Name: "jfk", VoiceMeta: schema.VoiceMeta{Description: "A president"}}).Run(ctx))
	assert.Contains(out.String(), "A president")
	out.Reset()

	file := filepath.Join(t.TempDir(), "speech.wav")
	require.NoError(t, (&cmd.SpeakCmd{Name: "JFK", Text: []string{"one", "two"}, Out: file}).Run(ctx), "a voice, in the model which clones it")
	if data, err := os.ReadFile(file); assert.NoError(err) {
		assert.Len(data, 44+2*test.SpeakerSamples*2)
	}
	if reqs := ctx.speaker.Requests(); assert.NotEmpty(reqs) {
		req := reqs[len(reqs)-1].(schema.SpeakRequest)
		assert.Equal(test.ModelSpeaker, req.Model)
		assert.Equal("jfk", req.Voice, "as it's listed")
	}
	assert.Equal("Pulling model speaker\n", report.String(), "pulled, as it wasn't")
	require.NoError(t, (&cmd.SpeakCmd{Name: "jfk", Model: test.ModelSpeaker, Text: []string{"one"}}).Run(ctx), "a voice, in the model given")
	assert.Equal(44+test.SpeakerSamples*2, out.Len(), "to standard output, as WAV")
	assert.Equal("Pulling model speaker\n", report.String(), "once")
	out.Reset()
	for name, format := range map[string]string{"speech.MP3": schema.FormatMP3, "speech.ogg": schema.FormatOpus, "speech.flac": schema.FormatFLAC, "speech.pcm": schema.FormatPCM, "speech": schema.FormatWAV} {
		require.NoError(t, (&cmd.SpeakCmd{Name: test.ModelSpeaker, Text: []string{"one"}, Out: filepath.Join(t.TempDir(), name)}).Run(ctx), "the format from the file's extension")
		reqs := ctx.speaker.Requests()
		assert.Equal(format, reqs[len(reqs)-1].(schema.SpeakRequest).Format, name)
	}
	assert.ErrorIs((&cmd.SpeakCmd{Name: test.ModelSpeaker, Text: []string{"one"}, Out: filepath.Join(t.TempDir(), "speech.m4a")}).Run(ctx), httpresponse.ErrBadRequest, "an extension which isn't a format's")
	text := filepath.Join(t.TempDir(), "text.txt")
	require.NoError(t, os.WriteFile(text, []byte("one two\nthree\n"), 0o644))
	require.NoError(t, (&cmd.SpeakCmd{Name: test.ModelSpeaker, Text: []string{"@" + text}, Out: "-"}).Run(ctx), "a file's text, to standard output")
	assert.Equal(44+3*test.SpeakerSamples*2, out.Len())
	out.Reset()
	assert.ErrorIs((&cmd.SpeakCmd{Name: test.ModelSpeaker, Text: []string{"@" + text + ".missing"}}).Run(ctx), os.ErrNotExist)
	require.NoError(t, (&cmd.SpeakCmd{Name: test.ModelSpeaker, Text: []string{"@one", "two"}}).Run(ctx), "words, which aren't a file")
	assert.Equal(44+2*test.SpeakerSamples*2, out.Len())
	out.Reset()
	require.NoError(t, (&cmd.SpeakCmd{Name: test.ModelSpeaker, Text: []string{"one"}}).Run(ctx), "a model, in its default voice")
	if reqs := ctx.speaker.Requests(); assert.NotEmpty(reqs) {
		assert.Empty(reqs[len(reqs)-1].(schema.SpeakRequest).Voice)
	}
	out.Reset()
	assert.ErrorIs((&cmd.SpeakCmd{Name: "nobody", Text: []string{"one"}}).Run(ctx), httpresponse.ErrNotFound, "neither")
	assert.ErrorIs((&cmd.SpeakCmd{Name: "jfk", Model: "one", Text: []string{"one"}}).Run(ctx), httpresponse.ErrNotFound, "a model which doesn't speak in it")

	require.NoError(t, (&cmd.VoiceDeleteCmd{Name: "jfk"}).Run(ctx))
	assert.Equal("Deleted voice jfk\n", out.String())
	assert.Equal(http.StatusNotFound, status((&cmd.VoiceGetCmd{Name: "jfk"}).Run(ctx)))
}

// newClientCommand returns a command whose client calls a server of the
// inference handlers, whose exchanges are checked against its OpenAPI
// specification, with a fake engine, whose models are one and two, on a
// fake hub, an engine whose model speaks, and stored voices
func newClientCommand(t *testing.T) command {
	t.Helper()
	hub := test.NewHub(t)
	engine := test.NewEngine("a", "one", "two")
	for _, id := range []string{"one", "two"} {
		hub.Add("owner/repo/"+id+".bin", id, true)
		engine.SetFiles(id, schema.ModelFile{URL: "hf://owner/repo/" + id + ".bin"})
	}
	speaker := test.NewEngine("b", test.ModelSpeaker)
	speaker.SetCapabilities(test.ModelSpeaker, schema.CapabilitySpeak, schema.CapabilityClone)
	hub.Add("owner/repo/speaker.bin", "speaker", true)
	speaker.SetFiles(test.ModelSpeaker, schema.ModelFile{URL: "hf://owner/repo/speaker.bin"})
	voices, err := voice.New(t.TempDir())
	require.NoError(t, err)
	manager, err := inference.New(t.TempDir(), test.NewTaskManager(t), inference.WithEngine(engine, speaker), inference.WithVoices(voices), inference.WithClientOpts(client.OptEndpoint(hub.URL())))
	require.NoError(t, err)
	t.Cleanup(func() { manager.Close() })
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	server := servertest.NewServer(t, func(router *httprouter.Router) error {
		return httphandler.RegisterHandlers(ctx, manager, router)
	})
	return command{ctx: context.Background(), endpoint: server.URL + servertest.Prefix, speaker: speaker}
}

// status returns the HTTP status of an error, or zero
func status(err error) int {
	if response, ok := errors.AsType[httpresponse.ErrResponse](err); ok {
		return response.Code
	}
	return 0
}
