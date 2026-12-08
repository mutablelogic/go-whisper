//go:build client

package main

import (
	// Packages
	inferencecmd "github.com/mutablelogic/go-whisper/inference/cmd"
	taskcmd "github.com/mutablelogic/go-whisper/task/cmd"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// CLI is the client, which has the commands which call a server, but not
// the commands which run a server. It's built with the "client" tag.
type CLI struct {
	Inference inferencecmd.ClientCommands `embed:""`
	Task      taskcmd.ClientCommands      `embed:""`
}
