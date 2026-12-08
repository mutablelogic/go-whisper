package main

import (
	"errors"
	"fmt"
	"testing"

	// Packages
	kong "github.com/alecthomas/kong"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

func Test_CLI_001(t *testing.T) {
	// The commands and their flags can be parsed, which kong otherwise
	// panics on as the command starts
	_, err := kong.New(&CLI{}, kong.Name("gowhisper"))
	require.NoError(t, err)
}

func Test_FormatError_001(t *testing.T) {
	// A server's response, as a value or a pointer, wrapped or not, is its
	// reason and code, and any other error is its text
	assert := assert.New(t)
	response := httpresponse.ErrResponse{Code: 404, Reason: " not found "}
	var pointer error = &response
	for _, err := range []error{
		response,
		pointer,
		fmt.Errorf("loading: %w", response),
		fmt.Errorf("loading: %w", pointer),
	} {
		str, code := formatError(err)
		assert.Equal("not found", str, err)
		assert.Equal(404, code, err)
	}
	str, code := formatError(errors.New("failed"))
	assert.Equal("failed", str)
	assert.Equal(-1, code)
}
