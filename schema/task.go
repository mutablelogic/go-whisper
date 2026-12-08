package schema

import (
	"encoding/json"
	"time"
	"uuid"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// State is where a task is in its life: queued, running, or finished as
// done, failed with an error, or cancelled
type State string

// Progress is how far a running task has got, in units of the task's own,
// such as milliseconds of audio
type Progress struct {
	Current uint64 `json:"current"`
	Total   uint64 `json:"total,omitempty"` // Zero when it isn't known
}

// Task is a task's record: what it is, and how it's got on. It doesn't
// keep the task's result, which could be anything, such as audio
type Task struct {
	Id         uuid.UUID                 `json:"id"`
	Serial     uint64                    `json:"serial"`            // Incremented on each update
	Kind       string                    `json:"kind"`              // What the task does, such as transcribe
	Request    json.RawMessage           `json:"request,omitempty"` // What the task was asked to do
	State      State                     `json:"state"`
	Progress   *Progress                 `json:"progress,omitempty"`
	Error      *httpresponse.ErrResponse `json:"error,omitempty"` // Why the task failed, as an error response
	QueuedAt   time.Time                 `json:"queued_at"`
	StartedAt  time.Time                 `json:"started_at,omitzero"`
	FinishedAt time.Time                 `json:"finished_at,omitzero"`
}

// TaskListRequest is a request to list tasks, in the order they were
// queued, which returns the tasks which match every filter given
type TaskListRequest struct {
	Offset uint64  `json:"offset,omitempty" help:"Tasks to skip"`
	Limit  *uint64 `json:"limit,omitempty" help:"Most tasks to return"`
	State  State   `json:"state,omitempty" enum:",queued,running,done,error,cancelled" default:"" help:"Only the tasks in this state: queued, running, done, error or cancelled"`
	Kind   string  `json:"kind,omitempty" help:"Only the tasks of this kind, such as transcribe"`
}

// TaskList is a page of tasks, and how many match the request's filters
type TaskList struct {
	TaskListRequest
	Count uint64  `json:"count"`
	Body  []*Task `json:"body,omitempty"`
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	StateQueued    State = "queued"    // Waiting to run
	StateRunning   State = "running"   // Running
	StateDone      State = "done"      // Finished
	StateError     State = "error"     // Finished, with an error
	StateCancelled State = "cancelled" // Cancelled, while it was queued or running
)

///////////////////////////////////////////////////////////////////////////////
// STRINGIFY

func (t Task) String() string {
	return types.Stringify(t)
}

func (r TaskListRequest) String() string {
	return types.Stringify(r)
}

func (l TaskList) String() string {
	return types.Stringify(l)
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Finished returns true when the task is done, failed or cancelled
func (s State) Finished() bool {
	return s == StateDone || s == StateError || s == StateCancelled
}

// Valid returns true when the state is one of the task states
func (s State) Valid() bool {
	return s == StateQueued || s == StateRunning || s.Finished()
}

// Match returns true when the task matches the request's filters
func (r TaskListRequest) Match(t *Task) bool {
	return (r.State == "" || t.State == r.State) && (r.Kind == "" || t.Kind == r.Kind)
}
