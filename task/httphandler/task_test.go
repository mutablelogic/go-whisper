package httphandler_test

import (
	"context"
	"net/http"
	"testing"
	"uuid"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
)

func Test_Task_001(t *testing.T) {
	// Tasks are listed in the order they were queued, filtered by state and
	// kind, a page at a time
	assert := assert.New(t)
	server := newServer(t)
	url := server.URL + "/api/task"
	first := server.add(t, "transcribe", done)
	_, err := server.manager.Wait(context.Background(), first.Id)
	assert.NoError(err)
	second := server.add(t, "translate", done)
	_, err = server.manager.Wait(context.Background(), second.Id)
	assert.NoError(err)
	busy := server.add(t, "transcribe", block)
	server.running(t, busy.Id.String())

	ids := func(query string) (uint64, []uuid.UUID) {
		t.Helper()
		status, body := do(t, http.MethodGet, url+query)
		if !assert.Equal(http.StatusOK, status, string(body)) {
			return 0, nil
		}
		list := decode[schema.TaskList](t, body)
		var result []uuid.UUID
		for _, record := range list.Body {
			result = append(result, record.Id)
		}
		return list.Count, result
	}
	count, got := ids("")
	assert.EqualValues(3, count)
	assert.Equal([]uuid.UUID{first.Id, second.Id, busy.Id}, got)
	count, got = ids("?state=done")
	assert.EqualValues(2, count)
	assert.Equal([]uuid.UUID{first.Id, second.Id}, got)
	count, got = ids("?state=running")
	assert.EqualValues(1, count)
	assert.Equal([]uuid.UUID{busy.Id}, got)
	count, got = ids("?kind=transcribe")
	assert.EqualValues(2, count)
	assert.Equal([]uuid.UUID{first.Id, busy.Id}, got)
	count, got = ids("?kind=transcribe&state=done")
	assert.EqualValues(1, count)
	assert.Equal([]uuid.UUID{first.Id}, got)
	count, got = ids("?offset=1&limit=1")
	assert.EqualValues(3, count)
	assert.Equal([]uuid.UUID{second.Id}, got)

	// An unknown state is invalid
	status, _ := do(t, http.MethodGet, url+"?state=lost")
	assert.Equal(http.StatusBadRequest, status)
}

func Test_Task_002(t *testing.T) {
	// A task is got by its id
	assert := assert.New(t)
	server := newServer(t)
	record := server.add(t, "transcribe", done)
	_, err := server.manager.Wait(context.Background(), record.Id)
	assert.NoError(err)

	status, body := do(t, http.MethodGet, server.URL+"/api/task/"+record.Id.String())
	if assert.Equal(http.StatusOK, status, string(body)) {
		got := decode[schema.Task](t, body)
		assert.Equal(record.Id, got.Id)
		assert.Equal("transcribe", got.Kind)
		assert.Equal(schema.StateDone, got.State)
		assert.JSONEq(`{"model":"one"}`, string(got.Request))
	}
	status, _ = do(t, http.MethodGet, server.URL+"/api/task/"+uuid.New().String())
	assert.Equal(http.StatusNotFound, status)
	status, _ = do(t, http.MethodGet, server.URL+"/api/task/not-a-uuid")
	assert.Equal(http.StatusBadRequest, status)
}

func Test_Task_003(t *testing.T) {
	// A running task is cancelled, and can't be cancelled once it's finished
	assert := assert.New(t)
	server := newServer(t)
	record := server.add(t, "transcribe", block)
	server.running(t, record.Id.String())
	url := server.URL + "/api/task/" + record.Id.String() + "/cancel"

	status, body := do(t, http.MethodPost, url)
	if assert.Equal(http.StatusOK, status, string(body)) {
		got := decode[schema.Task](t, body)
		assert.Equal(schema.StateCancelled, got.State)
		assert.False(got.FinishedAt.IsZero())
	}
	status, _ = do(t, http.MethodPost, url)
	assert.Equal(http.StatusConflict, status)
	status, _ = do(t, http.MethodPost, server.URL+"/api/task/"+uuid.New().String()+"/cancel")
	assert.Equal(http.StatusNotFound, status)
	status, _ = do(t, http.MethodPost, server.URL+"/api/task/not-a-uuid/cancel")
	assert.Equal(http.StatusBadRequest, status)
}

func Test_Task_004(t *testing.T) {
	// A task is deleted once it's finished, and not while it's running
	assert := assert.New(t)
	server := newServer(t)
	record := server.add(t, "transcribe", block)
	server.running(t, record.Id.String())
	url := server.URL + "/api/task/" + record.Id.String()

	status, _ := do(t, http.MethodDelete, url)
	assert.Equal(http.StatusConflict, status)
	status, _ = do(t, http.MethodPost, url+"/cancel")
	assert.Equal(http.StatusOK, status)
	status, body := do(t, http.MethodDelete, url)
	if assert.Equal(http.StatusOK, status, string(body)) {
		got := decode[schema.Task](t, body)
		assert.Equal(record.Id, got.Id)
		assert.Equal(schema.StateCancelled, got.State)
	}
	status, _ = do(t, http.MethodGet, url)
	assert.Equal(http.StatusNotFound, status)
	status, _ = do(t, http.MethodDelete, url)
	assert.Equal(http.StatusNotFound, status)
	status, _ = do(t, http.MethodDelete, server.URL+"/api/task/not-a-uuid")
	assert.Equal(http.StatusBadRequest, status)
}
