// Package task runs tasks, and keeps their records in a store
package task

import (
	"context"
	"encoding/json"
	"uuid"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Store keeps tasks' records. Each record has a serial, which is
// incremented each time it's updated, so an update of a record which was
// updated elsewhere is a conflict.
type Store interface {
	// CreateTask creates a queued task of the kind, with what it was asked
	// to do, a new id, and serial 1
	CreateTask(ctx context.Context, kind string, request json.RawMessage) (*schema.Task, error)

	// GetTask returns a task. Returns ErrNotFound when there's no task.
	GetTask(ctx context.Context, id uuid.UUID) (*schema.Task, error)

	// ListTasks returns the tasks which match the request, in the order they
	// were created
	ListTasks(ctx context.Context, req schema.TaskListRequest) (*schema.TaskList, error)

	// UpdateTask replaces a task when its serial is the stored one, and
	// returns it with the next serial. Its id, kind, request and when it
	// was queued don't change. Returns ErrNotFound when there's no task, and
	// ErrConflict when it was updated elsewhere.
	UpdateTask(ctx context.Context, task *schema.Task) (*schema.Task, error)

	// DeleteTask deletes a task when its serial is the stored one, and
	// returns it. Returns ErrNotFound when there's no task, and ErrConflict
	// when it was updated elsewhere.
	DeleteTask(ctx context.Context, id uuid.UUID, serial uint64) (*schema.Task, error)
}
