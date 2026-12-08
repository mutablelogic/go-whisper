//go:build !client

package main

import (
	// Packages
	server "github.com/mutablelogic/go-server"
	servercmd "github.com/mutablelogic/go-server/pkg/cmd"
	inference "github.com/mutablelogic/go-whisper/inference"
	inferencecmd "github.com/mutablelogic/go-whisper/inference/cmd"
	task "github.com/mutablelogic/go-whisper/task"
	taskcmd "github.com/mutablelogic/go-whisper/task/cmd"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// CLI is the server, which is left out with the "client" tag, as it needs
// the engines' libraries
type CLI struct {
	Server    ServerCommands              `embed:""`
	Inference inferencecmd.ClientCommands `embed:""`
	Task      taskcmd.ClientCommands      `embed:""`
}

type ServerCommands struct {
	RunServer RunServer `cmd:"" name:"run" help:"Run the server." group:"SERVER"`
	servercmd.OpenAPICommands
}

type RunServer struct {
	Task      taskcmd.Flags      `embed:""`
	Inference inferencecmd.Flags `embed:""`
	servercmd.RunServer
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Run runs the server, with the tasks, the engines and the models they use,
// and their APIs, until it's stopped
func (runner *RunServer) Run(ctx server.Cmd) error {
	ctx.Logger().InfoContext(ctx.Context(), "starting server", "name", ctx.Name(), "version", ctx.Version())
	return runner.Task.WithTaskManager(ctx, &runner.RunServer, func(ctx server.Cmd, tasks *task.Manager) error {
		return runner.Inference.WithInferenceManager(ctx, &runner.RunServer, tasks, func(ctx server.Cmd, _ *inference.Manager) error {
			return runner.RunServer.Run(ctx)
		})
	})
}
