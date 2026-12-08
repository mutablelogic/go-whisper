package task

import (
	"context"

	// Packages
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// taskContext is the context a task runs with, which writes its progress
// to its record
type taskContext struct {
	context.Context
	manager *Manager
	entry   *entry
}

var _ gowhisper.TaskContext = (*taskContext)(nil)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Progress writes how far the task has got
func (c *taskContext) Progress(current, total uint64) {
	c.manager.update(c.entry, func(t *schema.Task) {
		t.Progress = &schema.Progress{Current: current, Total: total}
	})
}
