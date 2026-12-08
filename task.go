package whisper

import (
	"context"
	"encoding/json"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Task is a unit of work
type Task interface {
	// MarshalJSON returns what the task was asked to do, such as its
	// request, which is kept in its record
	json.Marshaler

	// Kind returns what the task does, such as transcribe
	Kind() string

	// Run runs the task, until it's done or its context is cancelled
	Run(ctx TaskContext) error

	// Delete releases the task's resources once it's finished
	Delete() error
}

// TaskContext can return any progress or results as a task progresses
type TaskContext interface {
	context.Context

	// Progress says how far the task has got.
	// The total is zero when it isn't known, as for a live source.
	Progress(current, total uint64)

	// Result sets what the task returned. It can be called more than once,
	// such as after each segment of a transcription, and the last is kept.
	Result(any)
}
