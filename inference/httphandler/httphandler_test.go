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
	gowhisper "github.com/mutablelogic/go-whisper"
	inference "github.com/mutablelogic/go-whisper/inference"
	httphandler "github.com/mutablelogic/go-whisper/inference/httphandler"
	schema "github.com/mutablelogic/go-whisper/schema"
	task "github.com/mutablelogic/go-whisper/task"
	test "github.com/mutablelogic/go-whisper/test"
	voice "github.com/mutablelogic/go-whisper/voice"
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
	assert.ElementsMatch([]string{"Model", "Transcription", "Speech"}, names)
	require.Len(t, spec.TagGroups, 1)
	assert.Equal("Inference", spec.TagGroups[0].Name)
	assert.Equal([]string{"Model", "Transcription", "Speech"}, spec.TagGroups[0].Tags)
}

///////////////////////////////////////////////////////////////////////////////
// HELPERS

// server is a server of the handlers, and what it serves
type server struct {
	*httptest.Server
	router  *httprouter.Router
	engine  *test.Engine
	speaker *test.Engine // Engine "b", whose model speaks
	manager *inference.Manager
	stop    context.CancelFunc // Stops the handlers, as the server stops
}

// event is a server-sent event
type event struct {
	name, data string
}

// newServer returns a server of the handlers, at /api, with a fake engine,
// "a", whose models are one and two, whose files are on a fake hub, and
// "fail", which fails to load, an engine "b" whose model speaks, stored
// voices, and a task manager with the options
func newServer(t *testing.T, opt ...task.Opt) *server {
	t.Helper()
	hub := test.NewHub(t)
	engine := test.NewEngine("a", "one", "two", test.ModelFail)
	for _, id := range []string{"one", "two"} {
		hub.Add("owner/repo/"+id+".bin", id, true)
		engine.SetFiles(id, schema.ModelFile{URL: "hf://owner/repo/" + id + ".bin"})
	}
	engine.SetCapabilities("two", schema.CapabilityTranscribe)
	speaker := test.NewEngine("b", test.ModelSpeaker)
	speaker.SetCapabilities(test.ModelSpeaker, schema.CapabilitySpeak, schema.CapabilityClone)
	return newServerOf(t, hub, engine, speaker, opt...)
}

// newServerOf returns a server of the handlers, at /api, with the engine and
// the speaker, if not nil, whose files are on the hub, an empty voice store,
// and a task manager with the options
func newServerOf(t *testing.T, hub *test.Hub, engine, speaker *test.Engine, opt ...task.Opt) *server {
	t.Helper()
	engines := []gowhisper.Engine{engine}
	if speaker != nil {
		engines = append(engines, speaker)
	}
	voices, err := voice.New(t.TempDir())
	require.NoError(t, err)
	manager, err := inference.New(t.TempDir(), test.NewTaskManager(t, opt...), inference.WithEngine(engines...), inference.WithVoices(voices), inference.WithClientOpts(client.OptEndpoint(hub.URL())))
	require.NoError(t, err)
	t.Cleanup(func() { manager.Close() })

	router, err := httprouter.NewRouter(context.Background(), http.NewServeMux(), "/api", "*", "go-whisper", "test")
	require.NoError(t, err)
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	require.NoError(t, httphandler.RegisterHandlers(ctx, manager, router))
	s := &server{Server: httptest.NewServer(router), router: router, engine: engine, speaker: speaker, manager: manager, stop: stop}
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
