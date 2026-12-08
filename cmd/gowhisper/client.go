//go:build client

package main

///////////////////////////////////////////////////////////////////////////////
// TYPES

// CLI is the client, which has the commands which call a server, but not
// the commands which run a server. It's built with the "client" tag. It has
// no commands yet: they'll call the inference and task APIs.
type CLI struct{}
