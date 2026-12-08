package task_test

import (
	"context"
	"errors"
	"testing"
	"time"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	task "github.com/mutablelogic/go-whisper/task"
	file "github.com/mutablelogic/go-whisper/task/store/file"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
)

func Test_Run_001(t *testing.T) {
	// Run runs once at a time, until the context is cancelled
	assert := assert.New(t)
	store, err := file.New(t.TempDir())
	if !assert.NoError(err) {
		t.FailNow()
	}
	manager, err := task.New(store)
	if !assert.NoError(err) {
		t.FailNow()
	}
	assert.False(manager.Running())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- manager.Run(ctx, nil) }()
	assert.Eventually(manager.Running, time.Second, time.Millisecond)
	assert.ErrorIs(manager.Run(context.Background(), nil), httpresponse.ErrConflict)
	cancel()
	assert.NoError(<-done)
	assert.False(manager.Running())
}

func Test_Run_002(t *testing.T) {
	// The records of tasks which finished longer ago than the retention are
	// deleted, whether done, failed or cancelled, but not a running task's
	assert := assert.New(t)
	_, err := task.New(nil, task.WithRetention(-time.Second))
	assert.ErrorIs(err, httpresponse.ErrBadRequest)

	manager := test.NewTaskManager(t, task.WithRetention(500*time.Millisecond))
	ctx := context.Background()
	add := func(fn func(gowhisper.TaskContext) error) *schema.Task {
		t.Helper()
		record, err := manager.Add(ctx, test.NewTask("transcribe", nil, fn))
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	done := add(func(gowhisper.TaskContext) error { return nil })
	failed := add(func(gowhisper.TaskContext) error { return errors.New("failed") })
	cancelled := add(block)
	busy := add(block)
	running(t, manager, cancelled.Id)
	_, err = manager.Cancel(ctx, cancelled.Id)
	assert.NoError(err)
	for _, record := range []*schema.Task{done, failed, cancelled} {
		record, err := manager.Wait(ctx, record.Id)
		if assert.NoError(err) {
			assert.NotEqual(schema.StateRunning, record.State)
		}
	}

	// Kept until the retention has passed, then deleted
	list, err := manager.List(ctx, schema.TaskListRequest{})
	if assert.NoError(err) {
		assert.Equal(uint64(4), list.Count)
	}
	assert.Eventually(func() bool {
		list, err := manager.List(ctx, schema.TaskListRequest{})
		return err == nil && list.Count == 1
	}, 5*time.Second, 10*time.Millisecond)
	record, err := manager.Get(ctx, busy.Id)
	if assert.NoError(err) {
		assert.Equal(schema.StateRunning, record.State)
	}
}

func Test_Run_003(t *testing.T) {
	// Records which finished longer ago than the retention, before the
	// manager started, are deleted when it starts running, and newer ones
	// are kept
	assert := assert.New(t)
	ctx := context.Background()
	store, err := file.New(t.TempDir())
	if !assert.NoError(err) {
		t.FailNow()
	}
	finished := func(ago time.Duration) *schema.Task {
		t.Helper()
		record, err := store.CreateTask(ctx, "transcribe", nil)
		if err != nil {
			t.Fatal(err)
		}
		record.State, record.FinishedAt = schema.StateDone, time.Now().Add(-ago)
		if record, err = store.UpdateTask(ctx, record); err != nil {
			t.Fatal(err)
		}
		return record
	}
	old, recent := finished(2*time.Hour), finished(time.Minute)

	manager, err := task.New(store, task.WithRetention(time.Hour))
	if !assert.NoError(err) {
		t.FailNow()
	}
	_, err = manager.Get(ctx, old.Id)
	assert.NoError(err, "not deleted until it runs")
	t.Cleanup(test.RunTaskManager(t, manager))
	assert.Eventually(func() bool {
		_, err := manager.Get(ctx, old.Id)
		return errors.Is(err, httpresponse.ErrNotFound)
	}, 5*time.Second, 10*time.Millisecond)
	_, err = manager.Get(ctx, recent.Id)
	assert.NoError(err)
}
