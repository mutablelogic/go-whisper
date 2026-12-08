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

func Test_List_001(t *testing.T) {
	// Pulled models are listed in the order of their folders, filtered by
	// engine and paged, without those whose pull didn't finish
	assert := assert.New(t)
	hub := test.NewHub(t)
	hub.Add("b/repo/x.bin", "x", true)
	hub.Add("a/repo/y.bin", "y", true)
	manager, dir := newManager(t, hub)
	ctx := context.Background()

	list, err := manager.ListModels(ctx, schema.ModelListRequest{})
	if assert.NoError(err) {
		assert.Zero(list.Count)
		assert.Empty(list.Body)
	}

	for _, m := range []*schema.Model{
		{Id: "three", OwnedBy: "whisper", Files: urls("hf://b/repo/x.bin")},
		{Id: "two", OwnedBy: "tts", Files: urls("hf://a/repo/y.bin")},
		{Id: "one", OwnedBy: "whisper", Files: urls("hf://a/repo/y.bin")},
	} {
		_, err := manager.PullModel(ctx, m, nil)
		assert.NoError(err)
	}
	assert.NoError(os.MkdirAll(filepath.Join(dir, "a", "repo", "partial"), 0o755))

	paths := func(req schema.ModelListRequest) (uint64, []string) {
		list, err := manager.ListModels(ctx, req)
		if !assert.NoError(err) {
			return 0, nil
		}
		result := []string{}
		for _, manifest := range list.Body {
			result = append(result, manifest.Path)
		}
		return list.Count, result
	}
	limit := func(n uint64) *uint64 { return &n }

	count, list2 := paths(schema.ModelListRequest{})
	assert.Equal(uint64(3), count)
	assert.Equal([]string{"a/repo/one", "a/repo/two", "b/repo/three"}, list2)
	count, list2 = paths(schema.ModelListRequest{OwnedBy: "whisper"})
	assert.Equal(uint64(2), count)
	assert.Equal([]string{"a/repo/one", "b/repo/three"}, list2)
	count, list2 = paths(schema.ModelListRequest{Offset: 1, Limit: limit(1)})
	assert.Equal(uint64(3), count)
	assert.Equal([]string{"a/repo/two"}, list2)
	count, list2 = paths(schema.ModelListRequest{Offset: 5})
	assert.Equal(uint64(3), count)
	assert.Empty(list2)

	// A manifest which isn't of the model in its folder is an error
	assert.NoError(os.Rename(filepath.Join(dir, "a", "repo", "two"), filepath.Join(dir, "a", "repo", "four")))
	_, err = manager.ListModels(ctx, schema.ModelListRequest{})
	assert.ErrorIs(err, httpresponse.ErrInternalError)
}
