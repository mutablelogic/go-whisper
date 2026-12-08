package test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	// Packages
	gowhisper "github.com/mutablelogic/go-whisper"
	task "github.com/mutablelogic/go-whisper/task"
	file "github.com/mutablelogic/go-whisper/task/store/file"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Task is a fake task, which runs a function, and counts its deletes
type Task struct {
	kind    string
	request any
	fn      func(gowhisper.TaskContext) error

	mu      sync.Mutex
	deletes int
}

var _ gowhisper.Task = (*Task)(nil)

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// NewTaskManager returns a task manager, whose store is in a temporary
// directory, which runs until the test ends
func NewTaskManager(t testing.TB, opt ...task.Opt) *task.Manager {
	t.Helper()
	store, err := file.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manager, err := task.New(store, opt...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(RunTaskManager(t, manager))
	return manager
}

// RunTaskManager runs a task manager, until the function it returns is
// called, which cancels its running tasks, and waits for them to finish
func RunTaskManager(t testing.TB, manager *task.Manager) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- manager.Run(ctx, nil) }()
	for !manager.Running() {
		time.Sleep(time.Millisecond)
	}
	return func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

// NewTask returns a task of the kind, asked to do request, which runs fn
func NewTask(kind string, request any, fn func(gowhisper.TaskContext) error) *Task {
	return &Task{kind: kind, request: request, fn: fn}
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// MarshalJSON returns the task's request
func (t *Task) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.request)
}

// Kind returns the task's kind
func (t *Task) Kind() string {
	return t.kind
}

// Run runs the task's function
func (t *Task) Run(ctx gowhisper.TaskContext) error {
	return t.fn(ctx)
}

// Delete counts the delete
func (t *Task) Delete() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.deletes++
	return nil
}

// Deletes returns how many times the task was deleted
func (t *Task) Deletes() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.deletes
}
