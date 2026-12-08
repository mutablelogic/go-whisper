package httphandler_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	// Packages
	httprouter "github.com/mutablelogic/go-server/pkg/httprouter"
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	task "github.com/mutablelogic/go-whisper/task"
	httphandler "github.com/mutablelogic/go-whisper/task/httphandler"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

func Test_Handlers_001(t *testing.T) {
	// The tag is documented, and grouped under tasks
	assert := assert.New(t)
	assert.Error(httphandler.RegisterHandlers(nil, nil))
	spec := newServer(t).router.Spec()
	if assert.Len(spec.Tags, 1) {
		assert.Equal("Task", spec.Tags[0].Name)
		assert.NotEmpty(spec.Tags[0].Description)
	}
	if assert.Len(spec.TagGroups, 1) {
		assert.Equal("Tasks", spec.TagGroups[0].Name)
		assert.Equal([]string{"Task"}, spec.TagGroups[0].Tags)
	}
}

///////////////////////////////////////////////////////////////////////////////
// HELPERS

// server is a server of the handlers, and its task manager
type server struct {
	*httptest.Server
	router  *httprouter.Router
	manager *task.Manager
}

// newServer returns a server of the handlers, at /api
func newServer(t *testing.T) *server {
	t.Helper()
	manager := test.NewTaskManager(t)
	router, err := httprouter.NewRouter(context.Background(), http.NewServeMux(), "/api", "*", "go-whisper", "test")
	require.NoError(t, err)
	require.NoError(t, httphandler.RegisterHandlers(manager, router))
	s := &server{Server: httptest.NewServer(router), router: router, manager: manager}
	t.Cleanup(s.Close)
	return s
}

// add adds a task of the kind, which runs fn, and waits for it to finish
// unless it blocks
func (s *server) add(t *testing.T, kind string, fn func(gowhisper.TaskContext) error) *schema.Task {
	t.Helper()
	record, err := s.manager.Add(context.Background(), test.NewTask(kind, map[string]string{"model": "one"}, fn))
	require.NoError(t, err)
	return record
}

// done is a task function which finishes at once
func done(gowhisper.TaskContext) error {
	return nil
}

// block is a task function which runs until it's cancelled
func block(ctx gowhisper.TaskContext) error {
	<-ctx.Done()
	return ctx.Err()
}

// running waits for a task to be running
func (s *server) running(t *testing.T, id string) {
	t.Helper()
	require.Eventually(t, func() bool {
		status, body := do(t, http.MethodGet, s.URL+"/api/task/"+id)
		return status == http.StatusOK && decode[schema.Task](t, body).State == schema.StateRunning
	}, 5*time.Second, 5*time.Millisecond)
}

// do sends a request without a body, and returns the response's status
// and body
func do(t *testing.T, method, url string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	require.NoError(t, err)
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
