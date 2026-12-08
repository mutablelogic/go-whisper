package httpclient_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
)

func Test_Model_001(t *testing.T) {
	// Models are listed, got, pulled, with and without progress, and
	// deleted
	assert := assert.New(t)
	c := newClient(t)
	ctx := context.Background()

	limit := uint64(1)
	list, err := c.ListModels(ctx, schema.ModelListRequest{Limit: &limit})
	if assert.NoError(err) {
		assert.EqualValues(3, list.Count)
		if assert.Len(list.Body, 1) {
			assert.Equal("one", list.Body[0].Id)
		}
	}
	model, err := c.GetModel(ctx, "one")
	if assert.NoError(err) {
		assert.Empty(model.Path)
	}

	// Pulled, and loaded
	model, err = c.PullModel(ctx, schema.ModelPullRequest{Model: "one", KeepAlive: time.Hour}, nil)
	if assert.NoError(err) {
		assert.NotEmpty(model.Path)
		assert.True(model.Loaded)
	}

	// Pulled, with progress
	var progress []schema.Progress
	model, err = c.PullModel(ctx, schema.ModelPullRequest{Model: "two"}, func(p schema.Progress) error {
		progress = append(progress, p)
		return nil
	})
	if assert.NoError(err) {
		assert.Equal("two", model.Id)
		assert.NotEmpty(model.Path)
		assert.False(model.Loaded)
	}
	if assert.NotEmpty(progress) {
		last := progress[len(progress)-1]
		assert.Equal(last.Total, last.Current)
	}

	// Deleted, then it isn't pulled
	model, err = c.DeleteModel(ctx, "two")
	if assert.NoError(err) {
		assert.Equal("two", model.Id)
	}
	_, err = c.DeleteModel(ctx, "two")
	assert.Equal(http.StatusNotFound, status(err))
}

func Test_Model_002(t *testing.T) {
	// Errors are the server's error responses, and a request without a
	// model isn't sent
	assert := assert.New(t)
	c := newClient(t)
	ctx := context.Background()
	_, err := c.GetModel(ctx, "three")
	assert.Equal(http.StatusNotFound, status(err))
	_, err = c.PullModel(ctx, schema.ModelPullRequest{Model: "three"}, nil)
	assert.Equal(http.StatusNotFound, status(err))
	_, err = c.PullModel(ctx, schema.ModelPullRequest{Model: "three"}, func(schema.Progress) error { return nil })
	assert.Equal(http.StatusNotFound, status(err))
	_, err = c.PullModel(ctx, schema.ModelPullRequest{Model: " "}, nil)
	assert.Equal(http.StatusBadRequest, status(err))
	_, err = c.GetModel(ctx, "")
	assert.Equal(http.StatusBadRequest, status(err))
}
