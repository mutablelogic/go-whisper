package httphandler_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
)

func Test_Model_001(t *testing.T) {
	// Models are listed, got, pulled and deleted
	assert := assert.New(t)
	server := newServer(t)
	url := server.URL + "/api/model"

	// Listed, and not pulled
	status, body := do(t, http.MethodGet, url+"?limit=1", "", nil)
	if assert.Equal(http.StatusOK, status, string(body)) {
		list := decode[schema.ModelWithStatusList](t, body)
		assert.EqualValues(3, list.Count)
		if assert.Len(list.Body, 1) {
			assert.Equal("one", list.Body[0].Id)
			assert.Empty(list.Body[0].Path)
		}
	}

	// Pulled, and loaded with a keep-alive
	status, body = do(t, http.MethodPost, url, "application/json", strings.NewReader(`{"model":"one","keep_alive":3600000000000}`))
	if assert.Equal(http.StatusOK, status, string(body)) {
		model := decode[schema.ModelWithStatus](t, body)
		assert.Equal("one", model.Id)
		assert.NotEmpty(model.Path)
		assert.True(model.Loaded)
		assert.WithinDuration(time.Now().Add(time.Hour), model.ExpiresAt, time.Minute)
	}

	// Got
	status, body = do(t, http.MethodGet, url+"/one", "", nil)
	if assert.Equal(http.StatusOK, status, string(body)) {
		model := decode[schema.ModelWithStatus](t, body)
		assert.NotEmpty(model.Path)
		assert.True(model.Loaded)
	}

	// Deleted, then it isn't pulled
	status, body = do(t, http.MethodDelete, url+"/one", "", nil)
	if assert.Equal(http.StatusOK, status, string(body)) {
		assert.Equal("one", decode[schema.ModelWithStatus](t, body).Id)
	}
	status, _ = do(t, http.MethodDelete, url+"/one", "", nil)
	assert.Equal(http.StatusNotFound, status)
	status, body = do(t, http.MethodGet, url+"/one", "", nil)
	if assert.Equal(http.StatusOK, status, string(body)) {
		assert.Empty(decode[schema.ModelWithStatus](t, body).Path)
	}
}

func Test_Model_002(t *testing.T) {
	// A pull streams its progress, then the model
	assert := assert.New(t)
	server := newServer(t)
	status, body := do(t, http.MethodPost, server.URL+"/api/model", "application/json", strings.NewReader(`{"model":"two"}`), "Accept", "text/event-stream")
	assert.Equal(http.StatusOK, status)
	got := events(t, body)
	if assert.NotEmpty(got) {
		assert.Equal(schema.EventProgress, got[0].name)
		last := got[len(got)-1]
		if assert.Equal(schema.EventDone, last.name) {
			model := decode[schema.ModelWithStatus](t, []byte(last.data))
			assert.Equal("two", model.Id)
			assert.False(model.Loaded)
		}
	}

	// A model which no engine has is an error event
	status, body = do(t, http.MethodPost, server.URL+"/api/model", "application/json", strings.NewReader(`{"model":"three"}`), "Accept", "text/event-stream")
	assert.Equal(http.StatusOK, status)
	assert.Equal([]string{schema.EventError}, names(events(t, body)))
}

func Test_Model_003(t *testing.T) {
	// Errors: a model no engine has, and an invalid request
	assert := assert.New(t)
	server := newServer(t)
	url := server.URL + "/api/model"
	status, _ := do(t, http.MethodGet, url+"/three", "", nil)
	assert.Equal(http.StatusNotFound, status)
	status, _ = do(t, http.MethodPost, url, "application/json", strings.NewReader(`{"model":"three"}`))
	assert.Equal(http.StatusNotFound, status)
	status, _ = do(t, http.MethodPost, url, "application/json", strings.NewReader(`{"model":""}`))
	assert.Equal(http.StatusBadRequest, status)
	status, _ = do(t, http.MethodPost, url, "application/json", strings.NewReader(`{`))
	assert.Equal(http.StatusBadRequest, status)
	status, _ = do(t, http.MethodGet, url+"?limit=x", "", nil)
	assert.Equal(http.StatusBadRequest, status)
}
