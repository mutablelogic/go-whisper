package inference_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	// Packages
	client "github.com/mutablelogic/go-client"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	inference "github.com/mutablelogic/go-whisper/inference"
	schema "github.com/mutablelogic/go-whisper/schema"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
)

func Test_Manager_001(t *testing.T) {
	// Engines are appended, and are there once each
	assert := assert.New(t)
	_, err := inference.New(t.TempDir(), test.NewTaskManager(t), inference.WithEngine(test.NewEngine("a"), test.NewEngine("a")))
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	_, err = inference.New(t.TempDir(), test.NewTaskManager(t), inference.WithEngine(test.NewEngine("a")), inference.WithEngine(test.NewEngine("a")))
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	_, err = inference.New(t.TempDir(), test.NewTaskManager(t), inference.WithEngine(test.NewEngine("a"), nil))
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	_, err = inference.New(t.TempDir(), nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	_, err = inference.New("", test.NewTaskManager(t))
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	_, err = inference.New(t.TempDir(), test.NewTaskManager(t), inference.WithClientOpts(client.OptEndpoint("not a url")))
	assert.Error(err)

	// The manager has the task manager, and a cache of models in the
	// directory
	tasks := test.NewTaskManager(t)
	dir := filepath.Join(t.TempDir(), "models")
	manager, err := inference.New(dir, tasks)
	if assert.NoError(err) {
		assert.Same(tasks, manager.Tasks())
		assert.NotNil(manager.Cache())
		assert.DirExists(dir)
		list, err := manager.Cache().ListModels(context.Background(), schema.ModelListRequest{})
		if assert.NoError(err) {
			assert.Zero(list.Count)
		}
		assert.NoError(manager.Close())
	}

	manager, err = inference.New(t.TempDir(), test.NewTaskManager(t), inference.WithEngine(test.NewEngine("a", "one")), inference.WithEngine(test.NewEngine("b", "two")), inference.WithTracer(nil))
	if assert.NoError(err) {
		models, err := manager.Models(context.Background())
		if assert.NoError(err) && assert.Len(models, 2) {
			assert.Equal("a", models[0].OwnedBy)
			assert.Equal("b", models[1].OwnedBy)
		}
	}
}

func Test_Manager_002(t *testing.T) {
	// Models are found in the engines, the first which has one
	assert := assert.New(t)
	a, b := test.NewEngine("a", "one", "both"), test.NewEngine("b", "two", "both")
	manager, err := inference.New(t.TempDir(), test.NewTaskManager(t), inference.WithEngine(a, b))
	if !assert.NoError(err) {
		t.FailNow()
	}
	ctx := context.Background()

	models, err := manager.Models(ctx)
	if assert.NoError(err) && assert.Len(models, 4) {
		assert.Equal([]string{"one", "both", "two", "both"}, []string{models[0].Id, models[1].Id, models[2].Id, models[3].Id})
		assert.Equal([]string{"a", "a", "b", "b"}, []string{models[0].OwnedBy, models[1].OwnedBy, models[2].OwnedBy, models[3].OwnedBy})
	}
	for id, name := range map[string]string{"one": "a", "two": "b", "both": "a"} {
		model, engine, err := manager.Model(ctx, id)
		if assert.NoError(err, id) {
			assert.Equal(id, model.Id)
			assert.Equal(name, engine.Name(), id)
		}
	}
	_, _, err = manager.Model(ctx, "")
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	_, _, err = manager.Model(ctx, "three")
	assert.ErrorIs(err, httpresponse.ErrNotFound)
}

func Test_Manager_003(t *testing.T) {
	// A model is loaded once, by its engine, however many want it at once,
	// and unloaded when the manager closes
	assert := assert.New(t)
	a, b := test.NewEngine("a", "one"), test.NewEngine("b", "two")
	manager, err := inference.New(t.TempDir(), test.NewTaskManager(t), inference.WithEngine(a, b))
	if !assert.NoError(err) {
		t.FailNow()
	}
	var wg sync.WaitGroup
	instances := make([]gowhisper.Instance, 5)
	for i := range instances {
		wg.Go(func() {
			assert.NoError(manager.WithModel(context.Background(), "two", func(instance gowhisper.Instance) error {
				instances[i] = instance
				return nil
			}))
		})
	}
	wg.Wait()
	assert.Equal(0, a.Loads())
	assert.Equal(1, b.Loads())
	for _, instance := range instances {
		assert.Same(instances[0], instance)
	}

	assert.NoError(manager.Close())
	assert.Equal(1, b.Closes())
	assert.ErrorIs(manager.WithModel(context.Background(), "two", func(gowhisper.Instance) error { return nil }), httpresponse.ErrConflict)
	assert.NoError(manager.Close())
	assert.Equal(1, b.Closes())
}

func Test_Manager_004(t *testing.T) {
	// A model which fails to load isn't kept, so it's loaded again; a
	// cancelled context; fn's error
	assert := assert.New(t)
	a := test.NewEngine("a", test.ModelFail, "one")
	manager, err := inference.New(t.TempDir(), test.NewTaskManager(t), inference.WithEngine(a))
	if !assert.NoError(err) {
		t.FailNow()
	}
	defer manager.Close()
	called := false
	fn := func(gowhisper.Instance) error { called = true; return nil }
	for range 2 {
		assert.Error(manager.WithModel(context.Background(), test.ModelFail, fn))
	}
	assert.False(called)
	assert.Equal(2, a.Loads())

	// fn is never called, whether or not the model is loaded
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range 20 {
		assert.ErrorIs(manager.WithModel(ctx, "one", fn), context.Canceled)
	}
	assert.False(called)

	errStop := httpresponse.ErrInternalError.With("stop")
	assert.ErrorIs(manager.WithModel(context.Background(), "one", func(gowhisper.Instance) error { return errStop }), errStop)
}
