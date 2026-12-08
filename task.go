package whisper

import (
	"context"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Task is a unit of work, made from a request, such as transcribing some
// audio, which a task manager runs
type Task interface {
	// Kind returns what the task does, such as transcribe
	Kind() string

	// Run runs the task, until it's done, or its context is cancelled
	Run(ctx TaskContext) error

	// Delete releases the task's resources, such as its reader, just before
	// the task is removed
	Delete() error
}

// TaskContext is a task's context, which is cancelled when the task is,
// with which a task says how far it's got, and what it returned
type TaskContext interface {
	context.Context

	// Progress says how far the task has got, in units of the task's own,
	// such as samples of audio. The total is zero when it isn't known, as
	// for a live source.
	Progress(current, total uint64)

	// Result sets what the task returned. It can be called more than once,
	// such as after each segment of a transcription, and the last is kept.
	Result(any)
}
