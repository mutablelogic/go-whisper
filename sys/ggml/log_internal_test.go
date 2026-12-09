package ggml

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLogWrite(t *testing.T) {
	assert := assert.New(t)
	s := &logSource{name: "test"}

	// Text without a newline waits for the rest
	assert.Empty(s.write(LogLevelInfo, "loading"))
	assert.Empty(s.write(LogLevelCont, "."))
	assert.Equal([]logLine{{LogLevelInfo, "loading.. done"}}, s.write(LogLevelCont, ". done\n"))

	// Lines of one message
	assert.Equal([]logLine{{LogLevelWarn, "a"}, {LogLevelWarn, "b"}}, s.write(LogLevelWarn, "a\nb\nc"))

	// A new message ends the last, at its own level
	assert.Equal([]logLine{{LogLevelWarn, "c"}, {LogLevelError, "d"}}, s.write(LogLevelError, "d\n"))
}

func TestLog(t *testing.T) {
	assert := assert.New(t)
	var got []string
	SetLog(func(level LogLevel, source, text string) {
		got = append(got, level.String()+" "+source+" "+text)
	})
	defer SetLog(nil)

	// Joined into lines, by source
	Log(LogLevelInfo, "ffmpeg", "[mp3] ")
	Log(LogLevelWarn, "other", "x\n")
	Log(LogLevelCont, "ffmpeg", "skipping\n")
	assert.Equal([]string{"warn other x", "info ffmpeg [mp3] skipping"}, got)
}

func TestSetLogFlush(t *testing.T) {
	// A line not yet ended goes to the last function, not the next
	assert := assert.New(t)
	var a, b []string
	SetLog(func(_ LogLevel, source, text string) { a = append(a, source+" "+text) })
	Log(LogLevelInfo, "ffmpeg", "partial")
	SetLog(nil)
	SetLog(func(_ LogLevel, source, text string) { b = append(b, source+" "+text) })
	defer SetLog(nil)
	Log(LogLevelInfo, "ffmpeg", "next\n")
	assert.Equal([]string{"ffmpeg partial"}, a)
	assert.Equal([]string{"ffmpeg next"}, b)
}
