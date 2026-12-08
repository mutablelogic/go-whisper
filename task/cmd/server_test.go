//go:build !client

package cmd_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	// Packages
	kong "github.com/alecthomas/kong"
	client "github.com/mutablelogic/go-client"
	server "github.com/mutablelogic/go-server"
	servercmd "github.com/mutablelogic/go-server/pkg/cmd"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	task "github.com/mutablelogic/go-whisper/task"
	cmd "github.com/mutablelogic/go-whisper/task/cmd"
	file "github.com/mutablelogic/go-whisper/task/store/file"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
	trace "go.opentelemetry.io/otel/trace"
)

func Test_Flags_001(t *testing.T) {
	// Finished tasks are kept for a day, unless it's set
	var cli struct {
		Task cmd.Flags `embed:""`
	}
	parser, err := kong.New(&cli)
	require.NoError(t, err)
	_, err = parser.Parse(nil)
	if assert.NoError(t, err) {
		assert.Equal(t, cmd.Flags{Retention: 24 * time.Hour, Concurrency: 1}, cli.Task)
	}
	_, err = parser.Parse([]string{"--task-retention", "0", "--task-concurrency", "0"})
	if assert.NoError(t, err) {
		assert.Equal(t, cmd.Flags{}, cli.Task)
	}
}

func Test_WithTaskManager_006(t *testing.T) {
	// A finished task's record is deleted after the retention, and a
	// negative retention is invalid
	assert := assert.New(t)
	var runner servercmd.RunServer
	flags := cmd.Flags{Retention: -time.Second}
	assert.ErrorIs(flags.WithTaskManager(inDir(context.Background(), t.TempDir()), &runner, func(server.Cmd, *task.Manager) error {
		return nil
	}), httpresponse.ErrBadRequest)

	data := t.TempDir()
	flags = cmd.Flags{Retention: time.Millisecond}
	assert.NoError(flags.WithTaskManager(inDir(context.Background(), data), &runner, func(ctx server.Cmd, m *task.Manager) error {
		record, err := m.Add(ctx.Context(), test.NewTask("transcribe", nil, func(gowhisper.TaskContext) error { return nil }))
		if assert.NoError(err) {
			assert.Eventually(func() bool {
				_, err := m.Get(ctx.Context(), record.Id)
				return errors.Is(err, httpresponse.ErrNotFound)
			}, 5*time.Second, time.Millisecond)
			assert.NoFileExists(filepath.Join(data, "tasks", record.Id.String()+".json"))
		}
		return nil
	}))
}

func Test_WithTaskManager_001(t *testing.T) {
	// The tasks' records are in the data folder, the tasks run while the
	// function does, and no more are added once it returns, with its error
	assert := assert.New(t)
	data := t.TempDir()
	var flags cmd.Flags
	var runner servercmd.RunServer
	var manager *task.Manager
	errFn := errors.New("done")
	err := flags.WithTaskManager(inDir(context.Background(), data), &runner, func(ctx server.Cmd, m *task.Manager) error {
		manager = m
		assert.Eventually(m.Running, time.Second, time.Millisecond)
		record, err := m.Add(ctx.Context(), test.NewTask("transcribe", nil, func(gowhisper.TaskContext) error { return nil }))
		if assert.NoError(err) {
			record, err = m.Wait(ctx.Context(), record.Id)
			if assert.NoError(err) {
				assert.Equal(schema.StateDone, record.State)
			}
			assert.FileExists(filepath.Join(data, "tasks", record.Id.String()+".json"))
		}
		return errFn
	})
	assert.ErrorIs(err, errFn)
	if assert.NotNil(manager) {
		_, err := manager.Add(context.Background(), test.NewTask("transcribe", nil, func(gowhisper.TaskContext) error { return nil }))
		assert.ErrorIs(err, httpresponse.ErrConflict, "closed")
		assert.False(manager.Running())
	}
}

func Test_WithTaskManager_002(t *testing.T) {
	// A task which was running when the server stopped is an error, and a
	// running task is cancelled when the function returns
	assert := assert.New(t)
	data := t.TempDir()
	store, err := file.New(filepath.Join(data, "tasks"))
	require.NoError(t, err)
	running, err := store.CreateTask(context.Background(), "transcribe", nil)
	require.NoError(t, err)
	running.State = schema.StateRunning
	_, err = store.UpdateTask(context.Background(), running)
	require.NoError(t, err)

	var flags cmd.Flags
	var started *schema.Task
	err = flags.WithTaskManager(inDir(context.Background(), data), nil, func(ctx server.Cmd, m *task.Manager) error {
		if record, err := m.Get(ctx.Context(), running.Id); assert.NoError(err) {
			assert.Equal(schema.StateError, record.State)
		}
		started, err = m.Add(ctx.Context(), test.NewTask("transcribe", nil, func(ctx gowhisper.TaskContext) error {
			<-ctx.Done()
			return ctx.Err()
		}))
		return err
	})
	assert.NoError(err)
	if assert.NotNil(started) {
		record, err := store.GetTask(context.Background(), started.Id)
		if assert.NoError(err) {
			assert.Equal(schema.StateCancelled, record.State)
		}
	}
}

func Test_WithTaskManager_004(t *testing.T) {
	// The function's context is cancelled with the command's, and the
	// manager stops, without an error, when the function returns
	var flags cmd.Flags
	parent, cancel := context.WithCancel(context.Background())
	err := flags.WithTaskManager(inDir(parent, t.TempDir()), nil, func(ctx server.Cmd, m *task.Manager) error {
		assert.Eventually(t, m.Running, time.Second, time.Millisecond)
		cancel()
		<-ctx.Context().Done()
		return nil
	})
	assert.NoError(t, err)
}

func Test_WithTaskManager_005(t *testing.T) {
	// A running task is cancelled as soon as the command's context is,
	// before the function returns
	assert := assert.New(t)
	var flags cmd.Flags
	parent, cancel := context.WithCancel(context.Background())
	err := flags.WithTaskManager(inDir(parent, t.TempDir()), nil, func(ctx server.Cmd, m *task.Manager) error {
		record, err := m.Add(context.Background(), test.NewTask("transcribe", nil, func(ctx gowhisper.TaskContext) error {
			<-ctx.Done()
			return ctx.Err()
		}))
		if !assert.NoError(err) {
			return err
		}
		cancel()
		record, err = m.Wait(context.Background(), record.Id)
		if assert.NoError(err) {
			assert.Equal(schema.StateCancelled, record.State)
		}
		return nil
	})
	assert.NoError(err)
}

func Test_WithTaskManager_003(t *testing.T) {
	// There's no manager without a data folder
	var flags cmd.Flags
	errDir := errors.New("no folder")
	err := flags.WithTaskManager(command{ctx: context.Background(), dataDir: func() (string, error) {
		return "", errDir
	}}, nil, func(server.Cmd, *task.Manager) error {
		t.Error("the function isn't called")
		return nil
	})
	assert.ErrorIs(t, err, errDir)
}

///////////////////////////////////////////////////////////////////////////////
// HELPERS

// command is a server.Cmd for the tests, with a context and a data folder
type command struct {
	server.Cmd
	ctx      context.Context
	dataDir  func() (string, error)
	endpoint string // The client's endpoint
	debug    bool
}

func (c command) Context() context.Context { return c.ctx }
func (c command) WithContext(ctx context.Context) server.Cmd {
	c.ctx = ctx
	return c
}
func (c command) Logger() *slog.Logger { return slog.New(slog.DiscardHandler) }
func (c command) Tracer() trace.Tracer { return nil }
func (c command) ClientEndpoint() (string, []client.ClientOpt, error) {
	return c.endpoint, []client.ClientOpt{client.OptTimeout(5 * time.Second)}, nil
}
func (c command) IsTerm() int   { return 0 }
func (c command) IsDebug() bool { return c.debug }
func (c command) DataDir() (string, error) {
	if c.dataDir == nil {
		return "", os.ErrNotExist
	}
	return c.dataDir()
}

// inDir returns a command whose data folder is the directory
func inDir(ctx context.Context, dir string) command {
	return command{ctx: ctx, dataDir: func() (string, error) { return dir, nil }}
}
