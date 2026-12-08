//go:build !client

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
	Retention   time.Duration `name:"task-retention" default:"24h" help:"How long a finished task's record is kept, or 0 to keep them all"`
	Concurrency uint          `name:"task-concurrency" default:"1" help:"How many tasks run at once, such as transcriptions, which share the GPU; others are queued, in turn. 0 runs them all at once"`
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// tasksDir is the folder in the command's data folder which the tasks'
// records are in
const tasksDir = "tasks"

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// WithTaskManager creates the task manager which stores the persistent
// tasks on the filesystem.
func (flags *Flags) WithTaskManager(ctx server.Cmd, runner *cmd.RunServer, fn func(server.Cmd, *task.Manager) error) error {
	data, err := ctx.DataDir()
	if err != nil {
		return err
	}
	store, err := file.New(filepath.Join(data, tasksDir))
	if err != nil {
		return err
	}
	manager, err := task.New(store, task.WithTracer(ctx.Tracer()), task.WithRetention(flags.Retention), task.WithConcurrency(flags.Concurrency))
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

	// Run the manager, and any function which uses it, until one of them stops.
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
