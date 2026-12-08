package task_test

import (
	"context"
	"testing"
	"time"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
)

func Test_Run_001(t *testing.T) {
	// Run runs once at a time, until the context is cancelled
	assert := assert.New(t)
	manager := test.NewTaskManager(t)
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
