package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	// Packages
	cmd "github.com/mutablelogic/go-server/pkg/cmd"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	version "github.com/mutablelogic/go-server/pkg/version"
)

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

func main() {
	if err := cmd.Main(CLI{}, "gowhisper is a server for speech to text and text to speech models, and its client", version.Version()); err != nil {
		str, code := formatError(err)
		fmt.Fprintln(os.Stderr, "Error:", str)
		os.Exit(code)
	}
}

// formatError returns an error response's reason and code, as a value or a
// pointer, or the error's text and -1 for any other error
func formatError(err error) (string, int) {
	var response *httpresponse.ErrResponse
	if value, ok := errors.AsType[httpresponse.ErrResponse](err); ok {
		response = &value
	} else if pointer, ok := errors.AsType[*httpresponse.ErrResponse](err); ok {
		response = pointer
	}
	if response != nil {
		if reason := strings.TrimSpace(response.Reason); reason != "" {
			return reason, response.Code
		}
	}
	return err.Error(), -1
}
