package cmd

import (
	"strings"
	"testing"
	"time"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

// print returns the segments printed in the format
func print(t *testing.T, format string, segments ...*schema.Segment) string {
	t.Helper()
	var b strings.Builder
	p, err := newPrinter(&b, format)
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

func Test_Format_002(t *testing.T) {
	// Without segments, or with a turn first, and a format which isn't one
	assert := assert.New(t)
	assert.Equal("", print(t, "text"))
	assert.Equal("", print(t, "srt"))
	assert.Equal("WEBVTT\n\n", print(t, "vtt"))
	assert.Equal("WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nHi\n\n", print(t, "vtt", seg(0, 0, "", true), seg(0, 1, "Hi", false)))
	_, err := newPrinter(&strings.Builder{}, "ass")
	assert.Error(err)
}
