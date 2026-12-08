package model_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	schema "github.com/mutablelogic/go-whisper/schema"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
)

func Test_Get_001(t *testing.T) {
	// A pulled model is found by its id, in any repository, but not one
	// whose pull didn't finish
	assert := assert.New(t)
	hub := test.NewHub(t)
	hub.Add("owner/repo/a.bin", "aaaa", true)
	hub.Add("other/repo/b.bin", "bbbb", true)
	manager, dir := newManager(t, hub)
	ctx := context.Background()

	_, err := manager.GetModel(ctx, "one")
	assert.ErrorIs(err, httpresponse.ErrNotFound)
	for _, id := range []string{"", "a/b", "..", "."} {
		_, err := manager.GetModel(ctx, id)
		assert.ErrorIs(err, httpresponse.ErrBadRequest, id)
	}

	pulled, err := manager.PullModel(ctx, &schema.Model{Id: "one", Files: urls("hf://owner/repo/a.bin")}, nil)
	if !assert.NoError(err) {
		t.FailNow()
	}
	manifest, err := manager.GetModel(ctx, "one")
	if assert.NoError(err) {
		assert.Equal("owner/repo/one", manifest.Path)
		assert.Equal(pulled.Files, manifest.Files)
		assert.True(pulled.PulledAt.Equal(manifest.PulledAt))
	}

	// A folder without a manifest isn't a model
	assert.NoError(os.MkdirAll(filepath.Join(dir, "other", "repo", "two"), 0o755))
	_, err = manager.GetModel(ctx, "two")
	assert.ErrorIs(err, httpresponse.ErrNotFound)

	// Two repositories have a model with the id
	_, err = manager.PullModel(ctx, &schema.Model{Id: "one", Files: urls("hf://other/repo/b.bin")}, nil)
	assert.NoError(err)
	_, err = manager.GetModel(ctx, "one")
	assert.ErrorIs(err, httpresponse.ErrConflict)
}

func Test_Get_002(t *testing.T) {
	// A manifest which isn't of the model in its folder is an error
	assert := assert.New(t)
	hub := test.NewHub(t)
	hub.Add("owner/repo/a.bin", "aaaa", true)
	manager, dir := newManager(t, hub)
	_, err := manager.PullModel(context.Background(), &schema.Model{Id: "one", Files: urls("hf://owner/repo/a.bin")}, nil)
	assert.NoError(err)
	assert.NoError(os.Rename(filepath.Join(dir, "owner", "repo", "one"), filepath.Join(dir, "owner", "repo", "two")))
	_, err = manager.GetModel(context.Background(), "two")
	assert.ErrorIs(err, httpresponse.ErrInternalError)
}
