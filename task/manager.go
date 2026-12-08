package task

import (
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"uuid"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	attribute "go.opentelemetry.io/otel/attribute"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Manager runs tasks, each in its own goroutine, as soon as they're added,
// or, with a limit of how many run at once, in the order they were added,
// as others finish, and keeps their records in a store
type Manager struct {
	*opts
	store Store

	mu      sync.Mutex
	running map[uuid.UUID]*entry // The tasks which are queued or running here
	queue   []*entry             // The tasks waiting to run, in the order they were added
	active  uint                 // The tasks which are running, with a limit
	closed  bool
	wg      sync.WaitGroup
	loop    atomic.Bool // While Run runs
}

// entry is a task which is queued or running
type entry struct {
	task   gowhisper.Task
	cancel context.CancelFunc
	ready  chan struct{} // Closed when the task can run
	done   chan struct{} // Closed when the task has finished, and its record is written

	mu     sync.Mutex
	record *schema.Task // The record as it was last read or written
}

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// New returns a manager of tasks, whose records are in the store. A task
// which was queued or running when a manager last stopped can't run again,
// so its record is set to an error.
func New(store Store, opt ...Opt) (*Manager, error) {
	if store == nil {
		return nil, httpresponse.ErrBadRequest.With("no store")
	}
	o, err := applyOpts(opt...)
	if err != nil {
		return nil, err
	}
	m := &Manager{opts: o, store: store, running: make(map[uuid.UUID]*entry)}
	if err := m.interrupted(context.Background()); err != nil {
		return nil, err
	}
	return m, nil
}

// close cancels the running tasks, and waits for them to finish. Then no
// more tasks are added.
func (m *Manager) close() {
	m.mu.Lock()
	m.closed = true
	for _, e := range m.running {
		e.cancel()
	}
	m.mu.Unlock()
	m.wg.Wait()
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Add creates a task's record, and runs the task, which isn't cancelled when
// the context is. Returns the record, as it was queued.
func (m *Manager) Add(ctx context.Context, t gowhisper.Task) (_ *schema.Task, err error) {
	if t == nil {
		return nil, httpresponse.ErrBadRequest.With("no task")
	}
	runCtx := context.WithoutCancel(ctx)
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "task.Add",
		attribute.String("arg.kind", t.Kind()),
	)
	defer func() { endSpan(err) }()

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, httpresponse.ErrConflict.With("task manager is closed")
	}
	request, err := t.MarshalJSON()
	if err != nil {
		return nil, err
	}
	record, err := m.store.CreateTask(ctx, t.Kind(), request)
	if err != nil {
		return nil, err
	}
	runCtx, cancel := context.WithCancel(runCtx)
	e := &entry{task: t, cancel: cancel, ready: make(chan struct{}), done: make(chan struct{}), record: record}
	m.running[record.Id] = e
	if m.concurrency == 0 || (m.active < m.concurrency && len(m.queue) == 0) {
		// It can run now
		m.active++
		close(e.ready)
	} else {
		m.queue = append(m.queue, e)
	}
	m.wg.Go(func() { m.run(runCtx, e, record.Id, record.Kind) })
	return record, nil
}

// Get returns a task's record
func (m *Manager) Get(ctx context.Context, id uuid.UUID) (*schema.Task, error) {
	return m.store.GetTask(ctx, id)
}

// List returns the records of the tasks which match the request
func (m *Manager) List(ctx context.Context, req schema.TaskListRequest) (*schema.TaskList, error) {
	return m.store.ListTasks(ctx, req)
}

// Wait waits for a task to finish, when it's running here, or the context
// to be done, and returns its record
func (m *Manager) Wait(ctx context.Context, id uuid.UUID) (*schema.Task, error) {
	if e := m.entry(id); e != nil {
		select {
		case <-e.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return m.store.GetTask(ctx, id)
}

// Cancel cancels a task, and returns its record once it's cancelled. A
// task which isn't running here is set to cancelled in the store, where the
// manager running it sees it. Returns ErrConflict when it's finished.
func (m *Manager) Cancel(ctx context.Context, id uuid.UUID) (_ *schema.Task, err error) {
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "task.Cancel",
		attribute.String("arg.id", id.String()),
	)
	defer func() { endSpan(err) }()

	if e := m.entry(id); e != nil {
		e.cancel()
		record, err := m.Wait(ctx, id)
		if err != nil {
			return nil, err
		} else if record.State != schema.StateCancelled {
			// It finished before it saw it was cancelled
			return nil, httpresponse.ErrConflict.Withf("task %v is %s", id, record.State)
		}
		return record, nil
	}
	for {
		record, err := m.store.GetTask(ctx, id)
		if err != nil {
			return nil, err
		} else if record.State.Finished() {
			return nil, httpresponse.ErrConflict.Withf("task %v is %s", id, record.State)
		}
		record.State, record.FinishedAt = schema.StateCancelled, time.Now()
		record, err = m.store.UpdateTask(ctx, record)
		if !errors.Is(err, httpresponse.ErrConflict) {
			return record, err
		}
	}
}

// Delete deletes a task's record, when it's finished, or queued elsewhere,
// and returns it. It doesn't cancel the task: returns ErrConflict when it's
// running, or queued here, so cancel it first.
func (m *Manager) Delete(ctx context.Context, id uuid.UUID) (_ *schema.Task, err error) {
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "task.Delete",
		attribute.String("arg.id", id.String()),
	)
	defer func() { endSpan(err) }()

	// The record is deleted as it was checked, so a conflict is a task which
	// started since
	if m.entry(id) != nil {
		return nil, httpresponse.ErrConflict.Withf("task %v is queued or running: cancel it first", id)
	}
	record, err := m.store.GetTask(ctx, id)
	if err != nil {
		return nil, err
	} else if record.State == schema.StateRunning {
		return nil, httpresponse.ErrConflict.Withf("task %v is running: cancel it first", id)
	}
	return m.store.DeleteTask(ctx, id, record.Serial)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// run runs a task, and writes its state as it starts and finishes
func (m *Manager) run(ctx context.Context, e *entry, id uuid.UUID, kind string) {
	var err error
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "task.Run",
		attribute.String("id", id.String()),
		attribute.String("kind", kind),
	)
	defer func() {
		// The task's resources are released, and it's no longer running
		err = errors.Join(err, e.task.Delete())
		m.mu.Lock()
		delete(m.running, id)
		m.mu.Unlock()
		e.cancel()
		close(e.done)
		endSpan(err)
	}()

	// Wait to run, unless it's cancelled first, and then run, unless it was
	// cancelled since
	if m.wait(ctx, e) {
		defer m.release()
		m.update(e, func(t *schema.Task) {
			t.State, t.StartedAt = schema.StateRunning, time.Now()
		})
		if ctx.Err() == nil {
			err = e.task.Run(&taskContext{Context: ctx, manager: m, entry: e})
		}
	}

	// Write how it finished
	state, response := schema.StateDone, (*httpresponse.ErrResponse)(nil)
	switch {
	case err == nil && ctx.Err() == nil:
	case ctx.Err() != nil:
		state = schema.StateCancelled
	default:
		state, response = schema.StateError, gowhisper.ErrResponse(err)
	}
	m.update(e, func(t *schema.Task) {
		t.State, t.Error, t.FinishedAt = state, response, time.Now()
	})
}

// wait waits until the task can run, and returns true, or until it's
// cancelled, and returns false, having left the queue
func (m *Manager) wait(ctx context.Context, e *entry) bool {
	select {
	case <-e.ready:
		return true
	case <-ctx.Done():
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := slices.Index(m.queue, e); i >= 0 {
		m.queue = slices.Delete(m.queue, i, i+1)
		return false
	}
	// It was let run as it was cancelled, so it runs, and sees it's
	// cancelled
	return true
}

// release lets the next task in the queue run, as a task has finished, or
// otherwise frees its place
func (m *Manager) release() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.queue) > 0 {
		// Delete clears the vacated element, so the backing array doesn't
		// keep a finished task's request
		next := m.queue[0]
		m.queue = slices.Delete(m.queue, 0, 1)
		close(next.ready)
	} else if m.active > 0 {
		m.active--
	}
}

// update writes a change to a running task's record. When the record was
// changed elsewhere, the change is made to the changed record, unless it's
// finished, such as when it's cancelled elsewhere: then the task is
// cancelled, and the change isn't written.
func (m *Manager) update(e *entry, fn func(*schema.Task)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ctx := context.Background()
	for {
		record := *e.record
		fn(&record)
		updated, err := m.store.UpdateTask(ctx, &record)
		if err == nil {
			e.record = updated
			return
		} else if !errors.Is(err, httpresponse.ErrConflict) {
			return
		}
		fresh, err := m.store.GetTask(ctx, record.Id)
		if err != nil {
			return
		}
		e.record = fresh
		if fresh.State.Finished() {
			e.cancel()
			return
		}
	}
}

// interrupted sets the records of tasks which were queued or running to an
// error
func (m *Manager) interrupted(ctx context.Context) error {
	for _, state := range []schema.State{schema.StateQueued, schema.StateRunning} {
		list, err := m.store.ListTasks(ctx, schema.TaskListRequest{State: state})
		if err != nil {
			return err
		}
		for _, t := range list.Body {
			t.State, t.Error, t.FinishedAt = schema.StateError, gowhisper.ErrResponse(httpresponse.ErrServiceUnavailable.With("interrupted")), time.Now()
			if _, err := m.store.UpdateTask(ctx, t); err != nil && !errors.Is(err, httpresponse.ErrConflict) {
				return err
			}
		}
	}
	return nil
}

// entry returns a task which is running here, or nil
func (m *Manager) entry(id uuid.UUID) *entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running[id]
}
