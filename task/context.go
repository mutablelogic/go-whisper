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

// Result does nothing: a result could be anything, such as audio, so it
// isn't kept in the record. The task's caller gets it from the task, such
// as through a transcription's segment callback.
func (c *taskContext) Result(any) {}
