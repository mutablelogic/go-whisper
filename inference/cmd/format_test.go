package cmd

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	// Packages
	client "github.com/mutablelogic/go-client"
	server "github.com/mutablelogic/go-server"
	httpclient "github.com/mutablelogic/go-whisper/httpclient"
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
	trace "go.opentelemetry.io/otel/trace"
)

// print returns the segments printed in the format
func print(t *testing.T, format string, segments ...*schema.Segment) string {
	t.Helper()
	var b strings.Builder
	p, err := newPrinter(&b, format, "")
	require.NoError(t, err)
	for _, s := range segments {
		require.NoError(t, p.Segment(s))
	}
	require.NoError(t, p.Close())
	return b.String()
}

// seg returns a segment, from when to when, in seconds, with its text, and
// whether the speaker changes after it
func seg(start, end float64, text string, turn bool) *schema.Segment {
	return &schema.Segment{Start: schema.Timestamp(start * float64(time.Second)), End: schema.Timestamp(end * float64(time.Second)), Text: text, SpeakerTurn: turn}
}

func Test_Format_001(t *testing.T) {
	// Each format, where the speaker changes after the second segment, and
	// a segment without text
	assert := assert.New(t)
	segments := []*schema.Segment{seg(0, 1, " Hello", false), seg(1, 2, " there.", true), seg(2, 2.5, " ", false), seg(2.5, 3, " Hi!", false)}

	assert.Equal("[00:00.000 --> 00:01.000] Hello\n[00:01.000 --> 00:02.000] there. [speaker turn]\n[00:02.000 --> 00:02.500] \n[00:02.500 --> 00:03.000] Hi!\n", print(t, "segments", segments...))
	assert.Equal("Hello there.\n\nHi!\n", print(t, "text", segments...))
	assert.Equal("1\n00:00:00,000 --> 00:00:02,000\nHello there.\n\n2\n00:00:02,500 --> 00:00:03,000\n>> Hi!\n\n", print(t, "srt", segments...))
	assert.Equal("WEBVTT\n\n00:00:00.000 --> 00:00:02.000\nHello there.\n\n00:00:02.500 --> 00:00:03.000\n>> Hi!\n\n", print(t, "vtt", segments...))
}

func Test_Format_003(t *testing.T) {
	// Text is printed as it is, with the segments' own spaces, or none,
	// trimmed at a paragraph's edges, and WebVTT's text is escaped
	assert := assert.New(t)
	assert.Equal("你好世界\n", print(t, "text", seg(0, 1, "你好", false), seg(1, 2, "世界", false)))
	assert.Equal("Hello!  Bye.\n\nHi\n", print(t, "text", seg(0, 1, " Hello", false), seg(1, 2, "!  ", false), seg(2, 3, "Bye. ", true), seg(3, 4, " Hi ", false)))
	assert.Equal("WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nstd::vector&lt;int&gt; &amp; more\n\n", print(t, "vtt", seg(0, 1, " std::vector<int> & more", false)))
	assert.Equal("1\n00:00:00,000 --> 00:00:01,000\nstd::vector<int> & more\n\n", print(t, "srt", seg(0, 1, " std::vector<int> & more", false)))

	// And subtitles' cues are the segments' text as it is
	assert.Equal("1\n00:00:00,000 --> 00:00:03,000\n你好世界 Hello!\n\n", print(t, "srt", seg(0, 1, "你好", false), seg(1, 2, "世界", false), seg(2, 2.5, " Hello", false), seg(2.5, 3, "!", false)))
}

func Test_Format_002(t *testing.T) {
	// Without segments, or with a turn first, and a format which isn't one
	assert := assert.New(t)
	assert.Equal("", print(t, "text"))
	assert.Equal("", print(t, "srt"))
	assert.Equal("WEBVTT\n\n", print(t, "vtt"))
	assert.Equal("WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nHi\n\n", print(t, "vtt", seg(0, 0, "", true), seg(0, 1, "Hi", false)))
	_, err := newPrinter(&strings.Builder{}, "ass", "")
	assert.Error(err)
}

func Test_Format_004(t *testing.T) {
	// When the transcription fails, the segments which arrived are printed,
	// and the error is returned
	assert := assert.New(t)
	var b strings.Builder
	previous := stdout
	stdout = &b
	t.Cleanup(func() { stdout = previous })
	cmd := TranslateCmd{Path: filepath.Join(t.TempDir(), "audio"), Format: "srt"}
	require.NoError(t, os.WriteFile(cmd.Path, nil, 0o644))
	failed := errors.New("failed")
	err := cmd.run(fakeCmd{}, "test", func(_ context.Context, _ *httpclient.Client, _ io.Reader, fn httpclient.SegmentFn) (*schema.Transcription, error) {
		require.NoError(t, fn(seg(0, 1, " Hello", false)))
		return nil, failed
	})
	assert.ErrorIs(err, failed)
	assert.Equal("1\n00:00:00,000 --> 00:00:01,000\nHello\n\n", b.String())
}

// fakeCmd is a command with a client endpoint, which isn't called
type fakeCmd struct{ server.Cmd }

func (fakeCmd) ClientEndpoint() (string, []client.ClientOpt, error) {
	return "http://localhost/api", nil, nil
}
func (fakeCmd) Context() context.Context { return context.Background() }
func (fakeCmd) Tracer() trace.Tracer     { return nil }
func (fakeCmd) IsDebug() bool            { return false }

func Test_Format_005(t *testing.T) {
	// WebVTT has a note with the model and the first segment's language,
	// and a cue in another language is marked; SubRip has neither, so its
	// cues don't end where the language changes
	assert := assert.New(t)
	lang := func(s *schema.Segment, language string) *schema.Segment {
		s.Language = language
		return s
	}
	segments := func() []*schema.Segment {
		return []*schema.Segment{lang(seg(0, 0, " ", false), ""), lang(seg(0, 1, " Hello", false), "en"), lang(seg(1, 2, " Bonjour", false), "fr")}
	}
	print := func(format string) string {
		var b strings.Builder
		p, err := newPrinter(&b, format, "ggml-tiny")
		require.NoError(t, err)
		for _, s := range segments() {
			require.NoError(t, p.Segment(s))
		}
		require.NoError(t, p.Close())
		return b.String()
	}
	assert.Equal("WEBVTT\n\nNOTE\nmodel: ggml-tiny\nlanguage: en\n\n00:00:00.000 --> 00:00:01.000\nHello\n\n00:00:01.000 --> 00:00:02.000\n<lang fr>Bonjour</lang>\n\n", print("vtt"))
	assert.Equal("1\n00:00:00,000 --> 00:00:02,000\nHello Bonjour\n\n", print("srt"))
}
