package inference_test

import (
	"context"
	"testing"
	"time"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	inference "github.com/mutablelogic/go-whisper/inference"
	assert "github.com/stretchr/testify/assert"
)

func Test_Run_001(t *testing.T) {
	// Run runs once at a time, until the context is cancelled
	assert := assert.New(t)
	_, manager, _ := newModels(t, t.TempDir(), "one")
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
	// A model is unloaded once its keep-alive passes, unless a task is using
	// it, and one without a keep-alive isn't
	assert := assert.New(t)
	engine, manager, _ := newModels(t, t.TempDir(), "one", "two")
	ctx := context.Background()
	_, err := manager.PullModel(ctx, "one", time.Hour, nil)
	assert.NoError(err)
	assert.NoError(manager.WithModel(ctx, "two", func(gowhisper.Instance) error { return nil }))

	keys, err := inference.UnloadExpired(manager, time.Now())
	assert.NoError(err)
	assert.Empty(keys)

	// A task is using it
	using, release := make(chan struct{}), make(chan struct{})
	go manager.WithModel(ctx, "one", func(gowhisper.Instance) error {
		close(using)
		<-release
		return nil
	})
	<-using
	keys, err = inference.UnloadExpired(manager, time.Now().Add(2*time.Hour))
	assert.NoError(err)
	assert.Empty(keys)
	close(release)

	// It isn't
	assert.Eventually(func() bool {
		keys, err := inference.UnloadExpired(manager, time.Now().Add(2*time.Hour))
		return err == nil && len(keys) == 1 && keys[0] == "a/one"
	}, time.Second, time.Millisecond)
	assert.Equal(1, engine.Closes())
	if model, err := manager.GetModel(ctx, "one"); assert.NoError(err) {
		assert.False(model.Loaded)
	}
	if model, err := manager.GetModel(ctx, "two"); assert.NoError(err) {
		assert.True(model.Loaded)
	}

	// It's loaded again when it's used
	assert.NoError(manager.WithModel(ctx, "one", func(gowhisper.Instance) error { return nil }))
	assert.Equal(3, engine.Loads())
}

func Test_Run_003(t *testing.T) {
	// Each use of a model keeps it loaded for its keep-alive from when it's
	// used, and a model without one isn't kept alive
	assert := assert.New(t)
	_, manager, _ := newModels(t, t.TempDir(), "one", "two")
	ctx := context.Background()
	pulled, err := manager.PullModel(ctx, "one", time.Hour, nil)
	if !assert.NoError(err) {
		t.FailNow()
	}
	time.Sleep(10 * time.Millisecond)
	before := time.Now()
	assert.NoError(manager.WithModel(ctx, "one", func(gowhisper.Instance) error { return nil }))
	if model, err := manager.GetModel(ctx, "one"); assert.NoError(err) {
		assert.True(model.ExpiresAt.After(pulled.ExpiresAt))
		assert.False(model.ExpiresAt.Before(before.Add(time.Hour)))
	}
	assert.NoError(manager.WithModel(ctx, "two", func(gowhisper.Instance) error { return nil }))
	if model, err := manager.GetModel(ctx, "two"); assert.NoError(err) {
		assert.True(model.Loaded)
		assert.True(model.ExpiresAt.IsZero())
	}
}
