package cmd

import (
	"bytes"
	"testing"
)

// Stdout returns what the commands write, until the test ends
func Stdout(t *testing.T) *bytes.Buffer {
	var buf bytes.Buffer
	previous := stdout
	stdout = &buf
	t.Cleanup(func() { stdout = previous })
	return &buf
}
