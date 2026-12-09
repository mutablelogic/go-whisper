package httpclient_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	// Packages
	client "github.com/mutablelogic/go-client"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	httprouter "github.com/mutablelogic/go-server/pkg/httprouter"
	servertest "github.com/mutablelogic/go-server/test"
	httpclient "github.com/mutablelogic/go-whisper/httpclient"
	inference "github.com/mutablelogic/go-whisper/inference"
	inferencehandler "github.com/mutablelogic/go-whisper/inference/httphandler"
	schema "github.com/mutablelogic/go-whisper/schema"
	taskhandler "github.com/mutablelogic/go-whisper/task/httphandler"
	test "github.com/mutablelogic/go-whisper/test"
	voice "github.com/mutablelogic/go-whisper/voice"
	require "github.com/stretchr/testify/require"
)

///////////////////////////////////////////////////////////////////////////////
// HELPERS

// newClient returns a client of a server of the inference and task
// handlers, whose exchanges are checked against its OpenAPI specification,
// with a fake engine, whose models are one and two, on a fake hub, and
// "fail", which fails to load
func newClient(t *testing.T) *httpclient.Client {
	t.Helper()
	server := servertest.NewServer(t, handlers(t))
	c, err := httpclient.New(server.URL + servertest.Prefix)
	require.NoError(t, err)
	return c
}

// newStreamingClient returns a client like newClient's, of a server which
// passes the request's body to the handlers as it arrives, which the
// checked server doesn't, as it records it first, so exchanges aren't
// checked
func newStreamingClient(t *testing.T) *httpclient.Client {
	t.Helper()
	router, err := httprouter.NewRouter(context.Background(), http.NewServeMux(), servertest.Prefix, "*", "test", "test")
	require.NoError(t, err)
	require.NoError(t, handlers(t)(router))
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	c, err := httpclient.New(server.URL + servertest.Prefix)
	require.NoError(t, err)
	return c
}

// handlers returns a function which registers the inference and task
// handlers, of managers which run until the test ends, with an engine "a",
// whose models transcribe, and "b", whose model speaks
func handlers(t *testing.T) func(*httprouter.Router) error {
	t.Helper()
	hub := test.NewHub(t)
	engine := test.NewEngine("a", "one", "two", test.ModelFail)
	for _, id := range []string{"one", "two"} {
		hub.Add("owner/repo/"+id+".bin", id, true)
		engine.SetFiles(id, schema.ModelFile{URL: "hf://owner/repo/" + id + ".bin"})
	}
	speaker := test.NewEngine("b", test.ModelSpeaker)
	speaker.SetCapabilities(test.ModelSpeaker, schema.CapabilitySpeak)
	voices, err := voice.New(t.TempDir())
	require.NoError(t, err)
	tasks := test.NewTaskManager(t)
	manager, err := inference.New(t.TempDir(), tasks, inference.WithEngine(engine, speaker), inference.WithVoices(voices), inference.WithClientOpts(client.OptEndpoint(hub.URL())))
	require.NoError(t, err)
	t.Cleanup(func() { manager.Close() })
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	return func(router *httprouter.Router) error {
		return errors.Join(
			inferencehandler.RegisterHandlers(ctx, manager, router),
			taskhandler.RegisterHandlers(tasks, router),
		)
	}
}

// status returns the HTTP status of an error, or zero
func status(err error) int {
	if response, ok := errors.AsType[httpresponse.ErrResponse](err); ok {
		return response.Code
	} else if code, ok := errors.AsType[httpresponse.Err](err); ok {
		return int(code)
	}
	return 0
}
