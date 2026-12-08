package test

import (
	"context"
	"io"
	"sync"

	// Packages
	gowhisper "github.com/mutablelogic/go-whisper"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// TaskContext is a task's context, which records its progress and results
type TaskContext struct {
	context.Context
	mu       sync.Mutex
	progress []uint64
	results  []any
}

// Reader is a reader which counts how many times it's closed
type Reader struct {
	io.Reader
	mu     sync.Mutex
	closed int
}

var _ gowhisper.TaskContext = (*TaskContext)(nil)

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// NewTaskContext returns a task context for the context
func NewTaskContext(ctx context.Context) *TaskContext {
	return &TaskContext{Context: ctx}
}

// NewReader returns a reader of r, which can be closed
func NewReader(r io.Reader) *Reader {
	return &Reader{Reader: r}
}

///////////////////////////////////////////////////////////////////////////////
// TASK CONTEXT

// Progress records the task's progress
func (c *TaskContext) Progress(current, _ uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.progress = append(c.progress, current)
}

// Result records a result of the task
func (c *TaskContext) Result(v any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.results = append(c.results, v)
}

// Progresses returns the progress the task has recorded, in order
func (c *TaskContext) Progresses() []uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]uint64(nil), c.progress...)
}

// Results returns a task's results, which are all of type T, in order
func Results[T any](c *TaskContext) []T {
	c.mu.Lock()
	defer c.mu.Unlock()
	results := make([]T, 0, len(c.results))
	for _, v := range c.results {
		results = append(results, v.(T))
	}
	return results
}

///////////////////////////////////////////////////////////////////////////////
// READER

// Close counts the close
func (r *Reader) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed++
	return nil
}

// Closed returns how many times the reader is closed
func (r *Reader) Closed() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closed
}
