package task_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"
	"uuid"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	task "github.com/mutablelogic/go-whisper/task"
	file "github.com/mutablelogic/go-whisper/task/store/file"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
)

// block is a task function which waits for its context to be cancelled,
// writing its progress until it is
func block(ctx gowhisper.TaskContext) error {
	for n := uint64(1); ; n++ {
		ctx.Progress(n, 0)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// running waits for a task to be running
func running(t *testing.T, manager *task.Manager, id uuid.UUID) {
	t.Helper()
	for range 200 {
		if record, err := manager.Get(context.Background(), id); err == nil && record.State == schema.StateRunning && record.Progress != nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("task isn't running")
}

func Test_Manager_001(t *testing.T) {
	// A task runs, and its record has its request, progress and times but
	// not its result, and it's deleted once it's finished
	assert := assert.New(t)
	manager := test.NewTaskManager(t)
	_, err := task.New(nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)

	fake := test.NewTask("transcribe", map[string]string{"model": "tiny"}, func(ctx gowhisper.TaskContext) error {
		ctx.Progress(1, 2)
		ctx.Progress(2, 2)
		return nil
	})
	// The task isn't cancelled with the context it's added with
	ctx, cancel := context.WithCancel(context.Background())
	record, err := manager.Add(ctx, fake)
	cancel()
	if !assert.NoError(err) {
		t.FailNow()
	}
	assert.Equal("transcribe", record.Kind)
	assert.Equal(schema.StateQueued, record.State)

	record, err = manager.Wait(context.Background(), record.Id)
	if assert.NoError(err) {
		assert.Equal(schema.StateDone, record.State)
		assert.JSONEq(`{"model":"tiny"}`, string(record.Request))
		assert.Equal(&schema.Progress{Current: 2, Total: 2}, record.Progress)
		assert.Empty(record.Error)
		assert.False(record.StartedAt.IsZero())
		assert.False(record.FinishedAt.Before(record.StartedAt))
		assert.Equal(uint64(5), record.Serial) // created, running, 2 progress, done
	}
	assert.Equal(1, fake.Deletes())

	list, err := manager.List(context.Background(), schema.TaskListRequest{Kind: "transcribe"})
	if assert.NoError(err) {
		assert.Equal(uint64(1), list.Count)
	}
}

func Test_Manager_002(t *testing.T) {
	// A task which fails, and one which can't be marshalled
	assert := assert.New(t)
	manager := test.NewTaskManager(t)
	record, err := manager.Add(context.Background(), test.NewTask("transcribe", nil, func(gowhisper.TaskContext) error {
		return errors.New("failed")
	}))
	if assert.NoError(err) {
		record, err = manager.Wait(context.Background(), record.Id)
		if assert.NoError(err) {
			assert.Equal(schema.StateError, record.State)
			if assert.NotNil(record.Error) {
				assert.Equal("error", record.Error.Type)
				assert.Equal(http.StatusInternalServerError, record.Error.Code)
				assert.Contains(record.Error.Reason, "failed")
			}
		}
	}
	_, err = manager.Add(context.Background(), test.NewTask("transcribe", func() {}, nil))
	assert.Error(err)
	_, err = manager.Add(context.Background(), nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
}

func Test_Manager_003(t *testing.T) {
	// A running task is cancelled; a finished one, or one which isn't
	// there, can't be
	assert := assert.New(t)
	manager := test.NewTaskManager(t)
	fake := test.NewTask("transcribe", nil, block)
	record, err := manager.Add(context.Background(), fake)
	if !assert.NoError(err) {
		t.FailNow()
	}
	running(t, manager, record.Id)
	record, err = manager.Cancel(context.Background(), record.Id)
	if assert.NoError(err) {
		assert.Equal(schema.StateCancelled, record.State)
		assert.Empty(record.Error)
		assert.False(record.FinishedAt.IsZero())
	}
	assert.Equal(1, fake.Deletes())
	_, err = manager.Cancel(context.Background(), record.Id)
	assert.ErrorIs(err, httpresponse.ErrConflict)
	_, err = manager.Cancel(context.Background(), uuid.New())
	assert.ErrorIs(err, httpresponse.ErrNotFound)
}

func Test_Manager_004(t *testing.T) {
	// A task cancelled by another manager, which shares the store, is
	// cancelled when its progress is next written
	assert := assert.New(t)
	store, err := file.New(t.TempDir())
	if !assert.NoError(err) {
		t.FailNow()
	}
	one, err := task.New(store)
	if !assert.NoError(err) {
		t.FailNow()
	}
	defer test.RunTaskManager(t, one)()
	two, err := task.New(store)
	if !assert.NoError(err) {
		t.FailNow()
	}
	defer test.RunTaskManager(t, two)()

	fake := test.NewTask("transcribe", nil, block)
	record, err := one.Add(context.Background(), fake)
	if !assert.NoError(err) {
		t.FailNow()
	}
	running(t, one, record.Id)
	_, err = two.Cancel(context.Background(), record.Id)
	assert.NoError(err)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	record, err = one.Wait(ctx, record.Id)
	if assert.NoError(err) {
		assert.Equal(schema.StateCancelled, record.State)
	}
	assert.Equal(1, fake.Deletes())
}

func Test_Manager_005(t *testing.T) {
	// A running task isn't deleted until it's cancelled, and is cancelled
	// when the manager stops running, and then no more are added, and it
	// doesn't run again. A queued task is deleted.
	assert := assert.New(t)
	store, err := file.New(t.TempDir())
	if !assert.NoError(err) {
		t.FailNow()
	}
	manager, err := task.New(store)
	if !assert.NoError(err) {
		t.FailNow()
	}
	stop := test.RunTaskManager(t, manager)
	first := test.NewTask("transcribe", nil, block)
	record, err := manager.Add(context.Background(), first)
	if !assert.NoError(err) {
		t.FailNow()
	}
	running(t, manager, record.Id)
	_, err = manager.Delete(context.Background(), record.Id)
	assert.ErrorIs(err, httpresponse.ErrConflict)
	_, err = manager.Cancel(context.Background(), record.Id)
	assert.NoError(err)
	_, err = manager.Delete(context.Background(), record.Id)
	assert.NoError(err)
	assert.Equal(1, first.Deletes())
	_, err = manager.Get(context.Background(), record.Id)
	assert.ErrorIs(err, httpresponse.ErrNotFound)

	// A task queued elsewhere
	queued, err := store.CreateTask(context.Background(), "transcribe", nil)
	if assert.NoError(err) {
		deleted, err := manager.Delete(context.Background(), queued.Id)
		if assert.NoError(err) {
			assert.Equal(schema.StateQueued, deleted.State)
		}
		_, err = manager.Get(context.Background(), queued.Id)
		assert.ErrorIs(err, httpresponse.ErrNotFound)
	}

	second := test.NewTask("transcribe", nil, block)
	record, err = manager.Add(context.Background(), second)
	if !assert.NoError(err) {
		t.FailNow()
	}
	running(t, manager, record.Id)
	stop()
	assert.False(manager.Running())
	assert.Equal(1, second.Deletes())
	record, err = manager.Get(context.Background(), record.Id)
	if assert.NoError(err) {
		assert.Equal(schema.StateCancelled, record.State)
	}
	_, err = manager.Add(context.Background(), test.NewTask("transcribe", nil, block))
	assert.ErrorIs(err, httpresponse.ErrConflict)
	assert.ErrorIs(manager.Run(context.Background(), nil), httpresponse.ErrConflict)
}

func Test_Manager_006(t *testing.T) {
	// Tasks which were queued or running when a manager stopped are errors
	assert := assert.New(t)
	store, err := file.New(t.TempDir())
	if !assert.NoError(err) {
		t.FailNow()
	}
	ctx := context.Background()
	queued, _ := store.CreateTask(ctx, "transcribe", nil)
	running, _ := store.CreateTask(ctx, "transcribe", nil)
	running.State = schema.StateRunning
	_, err = store.UpdateTask(ctx, running)
	assert.NoError(err)
	done, _ := store.CreateTask(ctx, "transcribe", json.RawMessage(`{}`))
	done.State = schema.StateDone
	_, err = store.UpdateTask(ctx, done)
	assert.NoError(err)

	manager, err := task.New(store)
	if !assert.NoError(err) {
		t.FailNow()
	}
	defer test.RunTaskManager(t, manager)()
	for _, id := range []uuid.UUID{queued.Id, running.Id} {
		record, err := manager.Get(ctx, id)
		if assert.NoError(err) {
			assert.Equal(schema.StateError, record.State)
			if assert.NotNil(record.Error) {
				assert.Equal(http.StatusServiceUnavailable, record.Error.Code)
				assert.Contains(record.Error.Reason, "interrupted")
			}
		}
	}
	record, err := manager.Get(ctx, done.Id)
	if assert.NoError(err) {
		assert.Equal(schema.StateDone, record.State)
	}
}

func Test_Manager_007(t *testing.T) {
	// A task which finished before it saw it was cancelled, while it was
	// still releasing its resources, isn't cancelled: it's a conflict
	assert := assert.New(t)
	manager := test.NewTaskManager(t)
	fake := &cleanup{Task: test.NewTask("transcribe", nil, nil), started: make(chan context.Context, 1)}
	record, err := manager.Add(context.Background(), fake)
	if !assert.NoError(err) {
		t.FailNow()
	}
	<-fake.started
	assert.Eventually(func() bool {
		record, err := manager.Get(context.Background(), record.Id)
		return err == nil && record.State == schema.StateDone
	}, 5*time.Second, time.Millisecond)

	_, err = manager.Cancel(context.Background(), record.Id)
	assert.ErrorIs(err, httpresponse.ErrConflict)
	record, err = manager.Get(context.Background(), record.Id)
	if assert.NoError(err) {
		assert.Equal(schema.StateDone, record.State)
	}
}

// cleanup is a task which finishes at once, and releases its resources
// once its context is cancelled
type cleanup struct {
	*test.Task
	started chan context.Context
	ctx     context.Context
}

func (c *cleanup) Run(ctx gowhisper.TaskContext) error {
	c.ctx = ctx
	c.started <- ctx
	return nil
}

func (c *cleanup) Delete() error {
	<-c.ctx.Done()
	return nil
}

