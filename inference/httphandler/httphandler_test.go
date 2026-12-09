package httphandler_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	// Packages
	client "github.com/mutablelogic/go-client"
	httprouter "github.com/mutablelogic/go-server/pkg/httprouter"
	inference "github.com/mutablelogic/go-whisper/inference"
	httphandler "github.com/mutablelogic/go-whisper/inference/httphandler"
	schema "github.com/mutablelogic/go-whisper/schema"
	task "github.com/mutablelogic/go-whisper/task"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

func Test_Handlers_001(t *testing.T) {
	// The tags are documented, and grouped under inference
	assert := assert.New(t)
	spec := newServer(t).router.Spec()
	names := make([]string, 0, len(spec.Tags))
	for _, tag := range spec.Tags {
		names = append(names, tag.Name)
		assert.NotEmpty(tag.Description, tag.Name)
	}
	assert.ElementsMatch([]string{"Model", "Transcription"}, names)
	require.Len(t, spec.TagGroups, 1)
	assert.Equal("Inference", spec.TagGroups[0].Name)
	assert.Equal([]string{"Model", "Transcription"}, spec.TagGroups[0].Tags)
}

///////////////////////////////////////////////////////////////////////////////
// HELPERS

// server is a server of the handlers, and what it serves
type server struct {
	*httptest.Server
	router  *httprouter.Router
	engine  *test.Engine
	manager *inference.Manager
	stop    context.CancelFunc // Stops the handlers, as the server stops
}

// event is a server-sent event
type event struct {
	name, data string
}

// newServer returns a server of the handlers, at /api, with a fake engine,
// "a", whose models are one and two, whose files are on a fake hub, and
// "fail", which fails to load, and a task manager with the options
func newServer(t *testing.T, opt ...task.Opt) *server {
	t.Helper()
	hub := test.NewHub(t)
	engine := test.NewEngine("a", "one", "two", test.ModelFail)
	for _, id := range []string{"one", "two"} {
		hub.Add("owner/repo/"+id+".bin", id, true)
		engine.SetFiles(id, schema.ModelFile{URL: "hf://owner/repo/" + id + ".bin"})
	}
	engine.SetCapabilities("two", schema.CapabilityTranscribe)
	return newServerOf(t, hub, engine, opt...)
}

// newServerOf returns a server of the handlers, at /api, with the engine,
// whose files are on the hub, and a task manager with the options
func newServerOf(t *testing.T, hub *test.Hub, engine *test.Engine, opt ...task.Opt) *server {
	t.Helper()
	manager, err := inference.New(t.TempDir(), test.NewTaskManager(t, opt...), inference.WithEngine(engine), inference.WithClientOpts(client.OptEndpoint(hub.URL())))
	require.NoError(t, err)
	t.Cleanup(func() { manager.Close() })

	router, err := httprouter.NewRouter(context.Background(), http.NewServeMux(), "/api", "*", "go-whisper", "test")
	require.NoError(t, err)
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	require.NoError(t, httphandler.RegisterHandlers(ctx, manager, router))
	s := &server{Server: httptest.NewServer(router), router: router, engine: engine, manager: manager, stop: stop}
	t.Cleanup(s.Close)
	return s
}

// do sends a request, and returns the response's status and body
func do(t *testing.T, method, url, contentType string, body io.Reader, header ...string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	require.NoError(t, err)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, data
}

// decode returns the JSON in data as a T
func decode[T any](t *testing.T, data []byte) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(data, &v), string(data))
	return v
}

// events returns the events in a text/event-stream, other than pings
func events(t *testing.T, data []byte) []event {
	t.Helper()
	var result []event
	var e event
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		switch line := scanner.Text(); {
		case strings.HasPrefix(line, "event: "):
			e.name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			e.data = strings.TrimPrefix(line, "data: ")
		case line == "":
			if e.name != "" && e.name != "ping" {
				result = append(result, e)
			}
			e = event{}
		}
	}
	require.NoError(t, scanner.Err())
	return result
}

// names returns the names of the events
func names(events []event) []string {
	result := make([]string, 0, len(events))
	for _, e := range events {
		result = append(result, e.name)
	}
	return result
}
