package model_test

import (
	"os"
	"path/filepath"
	"testing"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	model "github.com/mutablelogic/go-whisper/model"
	assert "github.com/stretchr/testify/assert"
)

func Test_Manager_001(t *testing.T) {
	// A manager needs a directory, which it makes when it isn't there
	assert := assert.New(t)
	_, err := model.New("")
	assert.ErrorIs(err, httpresponse.ErrBadRequest)

	dir := filepath.Join(t.TempDir(), "models")
	manager, err := model.New(dir, model.WithTracer(nil))
	if assert.NoError(err) {
		info, err := os.Stat(dir)
		if assert.NoError(err) {
			assert.True(info.IsDir())
		}
		assert.NoError(manager.Close())
	}

	// A file isn't a directory
	file := filepath.Join(t.TempDir(), "file")
	assert.NoError(os.WriteFile(file, nil, 0o644))
	_, err = model.New(file)
	assert.Error(err)
}
