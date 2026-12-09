package cmd

import (
	"context"
	"io"
	"os"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	server "github.com/mutablelogic/go-server"
	httpclient "github.com/mutablelogic/go-whisper/httpclient"
	term "golang.org/x/term"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// ClientCommands are the commands which call the models, transcription and
// speech APIs
type ClientCommands struct {
	ModelCommands
	TranscribeCommands
	SpeakCommands
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// stdout is where the commands write, and stderr where they report what
// they do besides, such as pulling a model, which the tests replace
var (
	stdout io.Writer = os.Stdout
	stderr io.Writer = os.Stderr
)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// WithClient creates a client of the server's API, from the command's
// endpoint and options, and calls the function with it, in a span with the
// name
func WithClient(ctx server.Cmd, span string, fn func(context.Context, *httpclient.Client) error) (err error) {
	endpoint, opts, err := ctx.ClientEndpoint()
	if err != nil {
		return err
	}
	client, err := httpclient.New(endpoint, opts...)
	if err != nil {
		return err
	}
	parent, endSpan := otel.StartSpan(ctx.Tracer(), ctx.Context(), span)
	defer func() { endSpan(err) }()
	return fn(parent, client)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE FUNCTIONS

// isTerminal returns true when the writer is a terminal
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}
