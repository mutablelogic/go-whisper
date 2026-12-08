//go:build !client

// Package cmd has the task manager's flags, which create the manager over
// a store of its tasks' records, for a server
package cmd

import (
	"context"
	"path/filepath"
	"time"

	// Packages
	server "github.com/mutablelogic/go-server"
	cmd "github.com/mutablelogic/go-server/pkg/cmd"
	httprouter "github.com/mutablelogic/go-server/pkg/httprouter"
	task "github.com/mutablelogic/go-whisper/task"
	httphandler "github.com/mutablelogic/go-whisper/task/httphandler"
	file "github.com/mutablelogic/go-whisper/task/store/file"
	errgroup "golang.org/x/sync/errgroup"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Flags are how tasks are run
type Flags struct {
	Retention time.Duration `name:"task-retention" default:"24h" help:"How long a finished task's record is kept, or 0 to keep them all"`
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// tasksDir is the folder in the command's data folder which the tasks'
// records are in
const tasksDir = "tasks"

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// WithTaskManager creates the task manager, whose tasks' records are in the
// command's data folder, with the command's tracer and the flags' retention,
// and calls the function
// with the manager, and the command, whose context is cancelled when the
// manager stops running with an error. Tasks which were queued or running
// when the server last stopped are set to an error. The manager runs until
// the function returns, or the command's context is cancelled, when the
// running tasks are cancelled, and waited for, so requests waiting for them
// finish, rather than holding up the server's shutdown. The tasks' HTTP API
// is registered with the server, when there is one.
func (flags *Flags) WithTaskManager(ctx server.Cmd, runner *cmd.RunServer, fn func(server.Cmd, *task.Manager) error) error {
	data, err := ctx.DataDir()
	if err != nil {
		return err
	}
	store, err := file.New(filepath.Join(data, tasksDir))
	if err != nil {
		return err
	}
	manager, err := task.New(store, task.WithTracer(ctx.Tracer()), task.WithRetention(flags.Retention))
	if err != nil {
		return err
	}

	// The manager's HTTP API
	if runner != nil {
		runner.Register(func(router *httprouter.Router) error {
			ctx.Logger().DebugContext(ctx.Context(), "registering task handlers")
			return httphandler.RegisterHandlers(manager, router)
		})
	}

	// Run the manager, and the function, until the function returns, or the
	// manager stops with an error, which cancels the function's context. The
	// manager stops when the command's context is cancelled too, which
	// cancels the running tasks.
	group, errctx := errgroup.WithContext(ctx.Context())
	runCtx, cancel := context.WithCancel(errctx)
	group.Go(func() error {
		return manager.Run(runCtx, ctx.Logger())
	})
	group.Go(func() error {
		defer cancel()
		return fn(ctx.WithContext(errctx), manager)
	})
	return group.Wait()
}
