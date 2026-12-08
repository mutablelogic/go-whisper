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

func Test_Delete_001(t *testing.T) {
	// A model's folder is deleted, and its repository's and owner's when
	// they're empty
	assert := assert.New(t)
	hub := test.NewHub(t)
	hub.Add("owner/repo/voices/a.bin", "aaaa", true)
	hub.Add("owner/other/b.bin", "bbbb", true)
	manager, dir := newManager(t, hub)
	ctx := context.Background()

	_, err := manager.DeleteModel(ctx, "one")
	assert.ErrorIs(err, httpresponse.ErrNotFound)
	_, err = manager.DeleteModel(ctx, "..")
	assert.ErrorIs(err, httpresponse.ErrBadRequest)

	pulled, err := manager.PullModel(ctx, &schema.Model{Id: "one", Files: urls("hf://owner/repo/voices/a.bin")}, nil)
	assert.NoError(err)
	_, err = manager.PullModel(ctx, &schema.Model{Id: "two", Files: urls("hf://owner/other/b.bin")}, nil)
	assert.NoError(err)

	deleted, err := manager.DeleteModel(ctx, "one")
	if assert.NoError(err) {
		assert.Equal(pulled.Files, deleted.Files)
		assert.Equal("owner/repo/one", deleted.Path)
	}
	_, err = manager.GetModel(ctx, "one")
	assert.ErrorIs(err, httpresponse.ErrNotFound)
	_, err = manager.DeleteModel(ctx, "one")
	assert.ErrorIs(err, httpresponse.ErrNotFound)
	assert.NoDirExists(filepath.Join(dir, "owner", "repo"))
	assert.Equal([]string{"other/two/b.bin", "other/two/manifest.json"}, files(t, filepath.Join(dir, "owner")))

	// The last model takes its owner's folder, but not the cache's
	_, err = manager.DeleteModel(ctx, "two")
	assert.NoError(err)
	assert.NoDirExists(filepath.Join(dir, "owner"))
	assert.DirExists(dir)
}

func Test_Delete_002(t *testing.T) {
	// A model which is in two repositories isn't deleted, and a folder with
	// other things in it is kept
	assert := assert.New(t)
	hub := test.NewHub(t)
	hub.Add("owner/repo/a.bin", "aaaa", true)
	hub.Add("other/repo/b.bin", "bbbb", true)
	manager, dir := newManager(t, hub)
	ctx := context.Background()
	for _, m := range []*schema.Model{
		{Id: "one", Files: urls("hf://owner/repo/a.bin")},
		{Id: "one", Files: urls("hf://other/repo/b.bin")},
	} {
		_, err := manager.PullModel(ctx, m, nil)
		assert.NoError(err)
	}
	_, err := manager.DeleteModel(ctx, "one")
	assert.ErrorIs(err, httpresponse.ErrConflict)

	// An unfinished pull in the same repository keeps its folder
	assert.NoError(os.RemoveAll(filepath.Join(dir, "other")))
	assert.NoError(os.MkdirAll(filepath.Join(dir, "owner", "repo", "partial"), 0o755))
	_, err = manager.DeleteModel(ctx, "one")
	assert.NoError(err)
	assert.DirExists(filepath.Join(dir, "owner", "repo", "partial"))
}
