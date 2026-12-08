//go:build !client

package cmd_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"uuid"

	// Packages
	kong "github.com/alecthomas/kong"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	httprouter "github.com/mutablelogic/go-server/pkg/httprouter"
	servertest "github.com/mutablelogic/go-server/test"
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	task "github.com/mutablelogic/go-whisper/task"
	cmd "github.com/mutablelogic/go-whisper/task/cmd"
	httphandler "github.com/mutablelogic/go-whisper/task/httphandler"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

func Test_Client_001(t *testing.T) {
	// Tasks are listed, filtered, got, cancelled and deleted
	assert := assert.New(t)
	ctx, manager := newClientCommand(t)
	out := cmd.Stdout(t)
	done := addTask(t, manager, "transcribe", func(gowhisper.TaskContext) error { return nil }, true)
	failed := addTask(t, manager, "translate", func(gowhisper.TaskContext) error { return errors.New("it failed") }, true)
	running := addTask(t, manager, "transcribe", func(tc gowhisper.TaskContext) error {
		<-tc.Done()
		return tc.Err()
	}, false)

	require.NoError(t, (&cmd.TaskListCmd{}).Run(ctx))
	for _, id := range []uuid.UUID{done, failed, running} {
		assert.Contains(out.String(), id.String())
	}
	assert.Contains(out.String(), "it failed")
	out.Reset()

	require.NoError(t, (&cmd.TaskListCmd{TaskListRequest: schema.TaskListRequest{State: schema.StateRunning}}).Run(ctx))
	assert.Contains(out.String(), running.String())
	assert.NotContains(out.String(), done.String())
	out.Reset()
	require.NoError(t, (&cmd.TaskListCmd{TaskListRequest: schema.TaskListRequest{Kind: "translate"}}).Run(ctx))
	assert.Contains(out.String(), failed.String())
	assert.NotContains(out.String(), done.String())
	out.Reset()

	require.NoError(t, (&cmd.TaskGetCmd{Id: failed}).Run(ctx))
	assert.Contains(out.String(), `"state": "error"`)
	out.Reset()

	assert.Equal(http.StatusConflict, status((&cmd.TaskDeleteCmd{Id: running}).Run(ctx)), "running")
	require.NoError(t, (&cmd.TaskCancelCmd{Id: running}).Run(ctx))
	assert.Equal("Cancelled task "+running.String()+"\n", out.String())
	out.Reset()
	assert.Equal(http.StatusConflict, status((&cmd.TaskCancelCmd{Id: done}).Run(ctx)), "finished")

	require.NoError(t, (&cmd.TaskDeleteCmd{Id: done}).Run(ctx))
	assert.Equal("Deleted task "+done.String()+"\n", out.String())
	out.Reset()
	assert.Equal(http.StatusNotFound, status((&cmd.TaskDeleteCmd{Id: done}).Run(ctx)))
	assert.Equal(http.StatusNotFound, status((&cmd.TaskGetCmd{Id: done}).Run(ctx)))

	// With --debug, the record
	ctx.debug = true
	require.NoError(t, (&cmd.TaskDeleteCmd{Id: running}).Run(ctx))
	assert.Contains(out.String(), `"state": "cancelled"`)
}

///////////////////////////////////////////////////////////////////////////////
// HELPERS

// newClientCommand returns a command whose client calls a server of the
// task handlers, whose exchanges are checked against its OpenAPI
// specification, and the manager of its tasks
func newClientCommand(t *testing.T) (command, *task.Manager) {
	t.Helper()
	manager := test.NewTaskManager(t)
	server := servertest.NewServer(t, func(router *httprouter.Router) error {
		return httphandler.RegisterHandlers(manager, router)
	})
	return command{ctx: context.Background(), endpoint: server.URL + servertest.Prefix}, manager
}

// addTask adds a task, and waits for it to finish, or to start
func addTask(t *testing.T, manager *task.Manager, kind string, fn func(gowhisper.TaskContext) error, wait bool) uuid.UUID {
	t.Helper()
	started := make(chan struct{})
	record, err := manager.Add(context.Background(), test.NewTask(kind, nil, func(tc gowhisper.TaskContext) error {
		close(started)
		return fn(tc)
	}))
	require.NoError(t, err)
	<-started
	if wait {
		_, err := manager.Wait(context.Background(), record.Id)
		require.NoError(t, err)
	}
	return record.Id
}

// status returns the HTTP status of an error, or zero
func status(err error) int {
	if response, ok := errors.AsType[httpresponse.ErrResponse](err); ok {
		return response.Code
	}
	return 0
}

func Test_Client_002(t *testing.T) {
	// The tasks command's flags are the request's, and a state is one of
	// the states
	var cli struct {
		Tasks cmd.TaskListCmd `cmd:""`
	}
	parser, err := kong.New(&cli)
	require.NoError(t, err)
	_, err = parser.Parse([]string{"tasks", "--offset", "1", "--limit", "2", "--state", "running", "--kind", "transcribe"})
	require.NoError(t, err)
	limit := uint64(2)
	assert.Equal(t, schema.TaskListRequest{Offset: 1, Limit: &limit, State: schema.StateRunning, Kind: "transcribe"}, cli.Tasks.TaskListRequest)
	_, err = parser.Parse([]string{"tasks", "--state", "finished"})
	assert.Error(t, err)
}
