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
