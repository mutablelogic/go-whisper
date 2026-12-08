package whisper

import (
	"context"
	"encoding/json"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Task is a unit of work. It's abstract, so that the task manager can
// schedule different kinds of tasks.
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

// TaskContext says how a task is getting on. A task's output, which could be
// anything, such as audio, goes to its caller some other way, such as a
// callback.
type TaskContext interface {
	context.Context

	// Progress says how far the task has got.
	// The total is zero when it isn't known, as for a live source.
	Progress(current, total uint64)
}
