package file_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	schema "github.com/mutablelogic/go-whisper/schema"
	file "github.com/mutablelogic/go-whisper/task/store/file"
	assert "github.com/stretchr/testify/assert"
)

func Test_File_001(t *testing.T) {
	// A task is created in <id>.json, queued, with serial 1
	assert := assert.New(t)
	dir := filepath.Join(t.TempDir(), "tasks")
	store, err := file.New(dir)
	if !assert.NoError(err) {
		t.FailNow()
	}
	ctx := context.Background()
	task, err := store.CreateTask(ctx, "transcribe", json.RawMessage(`{"model":"tiny"}`))
	if assert.NoError(err) {
		assert.Equal(uint64(1), task.Serial)
		assert.Equal("transcribe", task.Kind)
		assert.Equal(schema.StateQueued, task.State)
		assert.JSONEq(`{"model":"tiny"}`, string(task.Request))
		assert.False(task.QueuedAt.IsZero())
		assert.FileExists(filepath.Join(dir, task.Id.String()+".json"))

		got, err := store.GetTask(ctx, task.Id)
		if assert.NoError(err) {
			assert.Equal(task.Id, got.Id)
			assert.JSONEq(`{"model":"tiny"}`, string(got.Request))
			assert.True(task.QueuedAt.Equal(got.QueuedAt))
		}
	}
	_, err = store.CreateTask(ctx, "", nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	_, err = store.CreateTask(ctx, "transcribe", json.RawMessage(`{`))
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	_, err = store.GetTask(ctx, uuid.New())
	assert.ErrorIs(err, httpresponse.ErrNotFound)
}

func Test_File_002(t *testing.T) {
	// An update increments the serial, and an update with an old serial is
	// a conflict, also when the task was updated by another store
	assert := assert.New(t)
	dir := t.TempDir()
	store, _ := file.New(dir)
	ctx := context.Background()
	task, err := store.CreateTask(ctx, "transcribe", json.RawMessage(`{"a":1}`))
	if !assert.NoError(err) {
		t.FailNow()
	}

	running := *task
	running.State, running.Kind, running.Request = schema.StateRunning, "changed", json.RawMessage(`{"b":2}`)
	updated, err := store.UpdateTask(ctx, &running)
	if assert.NoError(err) {
		assert.Equal(uint64(2), updated.Serial)
		assert.Equal(schema.StateRunning, updated.State)
		assert.Equal("transcribe", updated.Kind)
		assert.JSONEq(`{"a":1}`, string(updated.Request))
	}
	_, err = store.UpdateTask(ctx, &running) // serial 1
	assert.ErrorIs(err, httpresponse.ErrConflict)

	// Another store on the same directory
	other, _ := file.New(dir)
	updated.Progress = &schema.Progress{Current: 1}
	_, err = other.UpdateTask(ctx, updated)
	assert.NoError(err)
	_, err = store.UpdateTask(ctx, updated) // serial 2
	assert.ErrorIs(err, httpresponse.ErrConflict)

	invalid := *task
	invalid.State = "invalid"
	_, err = store.UpdateTask(ctx, &invalid)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	missing := *task
	missing.Id = uuid.New()
	_, err = store.UpdateTask(ctx, &missing)
	assert.ErrorIs(err, httpresponse.ErrNotFound)
	_, err = store.UpdateTask(ctx, nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
}

func Test_File_003(t *testing.T) {
	// Tasks are listed in the order they were queued, filtered and paged,
	// and other files are ignored
	assert := assert.New(t)
	dir := t.TempDir()
	store, _ := file.New(dir)
	ctx := context.Background()
	var ids []uuid.UUID
	for _, kind := range []string{"transcribe", "translate", "transcribe", "transcribe"} {
		task, err := store.CreateTask(ctx, kind, nil)
		if !assert.NoError(err) {
			t.FailNow()
		}
		ids = append(ids, task.Id)
	}
	done, _ := store.GetTask(ctx, ids[2])
	done.State = schema.StateDone
	_, err := store.UpdateTask(ctx, done)
	assert.NoError(err)
	for _, name := range []string{"notes.txt", "not-a-uuid.json", ".task-123"} {
		assert.NoError(os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o644))
	}
	assert.NoError(os.Mkdir(filepath.Join(dir, uuid.New().String()+".json"), 0o755))

	limit := func(n uint64) *uint64 { return &n }
	for _, test := range []struct {
		req   schema.TaskListRequest
		count uint64
		ids   []uuid.UUID
	}{
		{schema.TaskListRequest{}, 4, ids},
		{schema.TaskListRequest{Kind: "transcribe"}, 3, []uuid.UUID{ids[0], ids[2], ids[3]}},
		{schema.TaskListRequest{State: schema.StateQueued}, 3, []uuid.UUID{ids[0], ids[1], ids[3]}},
		{schema.TaskListRequest{Kind: "transcribe", State: schema.StateDone}, 1, []uuid.UUID{ids[2]}},
		{schema.TaskListRequest{Offset: 1, Limit: limit(2)}, 4, ids[1:3]},
		{schema.TaskListRequest{Offset: 10}, 4, nil},
		{schema.TaskListRequest{Limit: limit(0)}, 4, nil},
	} {
		list, err := store.ListTasks(ctx, test.req)
		if assert.NoError(err, test.req) {
			assert.Equal(test.count, list.Count, test.req)
			var got []uuid.UUID
			for _, task := range list.Body {
				got = append(got, task.Id)
			}
			assert.Equal(test.ids, got, test.req)
		}
	}
}

func Test_File_004(t *testing.T) {
	// A task is deleted, with its file, unless it was updated since it was
	// read
	assert := assert.New(t)
	dir := t.TempDir()
	store, _ := file.New(dir)
	ctx := context.Background()
	task, _ := store.CreateTask(ctx, "transcribe", nil)
	_, err := store.DeleteTask(ctx, task.Id, task.Serial+1)
	assert.ErrorIs(err, httpresponse.ErrConflict)
	assert.FileExists(filepath.Join(dir, task.Id.String()+".json"))
	deleted, err := store.DeleteTask(ctx, task.Id, task.Serial)
	if assert.NoError(err) {
		assert.Equal(task.Id, deleted.Id)
	}
	assert.NoFileExists(filepath.Join(dir, task.Id.String()+".json"))
	_, err = store.GetTask(ctx, task.Id)
	assert.ErrorIs(err, httpresponse.ErrNotFound)
	_, err = store.DeleteTask(ctx, task.Id, task.Serial)
	assert.ErrorIs(err, httpresponse.ErrNotFound)

	// A cancelled context
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = store.CreateTask(cancelled, "transcribe", nil)
	assert.ErrorIs(err, context.Canceled)
	_, err = store.ListTasks(cancelled, schema.TaskListRequest{})
	assert.ErrorIs(err, context.Canceled)
}

func Test_File_005(t *testing.T) {
	// A file which isn't a task, or is another's, is an error
	assert := assert.New(t)
	dir := t.TempDir()
	store, _ := file.New(dir)
	ctx := context.Background()
	id := uuid.New()
	assert.NoError(os.WriteFile(filepath.Join(dir, id.String()+".json"), []byte("{"), 0o644))
	_, err := store.GetTask(ctx, id)
	assert.ErrorIs(err, httpresponse.ErrInternalError)
	_, err = store.ListTasks(ctx, schema.TaskListRequest{})
	assert.ErrorIs(err, httpresponse.ErrInternalError)

	task, _ := store.CreateTask(ctx, "transcribe", nil)
	data, _ := os.ReadFile(filepath.Join(dir, task.Id.String()+".json"))
	other := uuid.New()
	assert.NoError(os.WriteFile(filepath.Join(dir, other.String()+".json"), data, 0o644))
	_, err = store.GetTask(ctx, other)
	assert.ErrorIs(err, httpresponse.ErrInternalError)
}
