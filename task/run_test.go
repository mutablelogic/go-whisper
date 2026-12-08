package task_test

import (
	"context"
	"testing"
	"time"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	task "github.com/mutablelogic/go-whisper/task"
	file "github.com/mutablelogic/go-whisper/task/store/file"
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
