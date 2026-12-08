package whisper_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	whisper "github.com/mutablelogic/go-whisper/engine/whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
)

const (
	modelsDir = "../../build/models"
	modelTiny = "ggml-tiny.en.bin"
	modelURL  = "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/" + modelTiny
)

func Test_Engine_001(t *testing.T) {
	// The engine's name, and its directory must be one
	assert := assert.New(t)
	engine, err := whisper.New(t.TempDir())
	if assert.NoError(err) {
		assert.Equal(schema.EngineWhisper, engine.Name())
	}
	_, err = whisper.New(filepath.Join(t.TempDir(), "missing"))
	assert.Error(err)
	file := filepath.Join(t.TempDir(), "file")
	assert.NoError(os.WriteFile(file, nil, 0o644))
	_, err = whisper.New(file)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
}

func Test_Engine_002(t *testing.T) {
	// A model which isn't a file in the directory isn't loaded
	assert := assert.New(t)
	dir := t.TempDir()
	assert.NoError(os.Mkdir(filepath.Join(dir, "subdir"), 0o755))
	engine, err := whisper.New(dir)
	if !assert.NoError(err) {
		t.FailNow()
	}
	for _, path := range []string{"", "../model.bin", "/model.bin"} {
		_, err := engine.Load(context.Background(), &schema.Model{Path: path})
		assert.ErrorIs(err, httpresponse.ErrBadRequest, path)
	}
	_, err = engine.Load(context.Background(), nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	for _, path := range []string{"missing.bin", "subdir"} {
		_, err := engine.Load(context.Background(), &schema.Model{Path: path})
		assert.ErrorIs(err, httpresponse.ErrNotFound, path)
	}
}

func Test_Engine_003(t *testing.T) {
	// A file which isn't a model, or a cancelled context, isn't loaded
	assert := assert.New(t)
	dir := t.TempDir()
	assert.NoError(os.WriteFile(filepath.Join(dir, "junk.bin"), []byte("not a model"), 0o644))
	engine, err := whisper.New(dir)
	if !assert.NoError(err) {
		t.FailNow()
	}
	_, err = engine.Load(context.Background(), &schema.Model{Path: "junk.bin"})
	assert.ErrorIs(err, httpresponse.ErrInternalError)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = engine.Load(ctx, &schema.Model{Path: "junk.bin"})
	assert.ErrorIs(err, context.Canceled)
}

func Test_Engine_004(t *testing.T) {
	// A model is loaded, and unloaded, more than once
	assert := assert.New(t)
	engine, err := whisper.New(tinyModel(t))
	if !assert.NoError(err) {
		t.FailNow()
	}
	for range 2 {
		model, err := engine.Load(context.Background(), &schema.Model{Id: "ggml-tiny.en", Path: modelTiny})
		if assert.NoError(err) {
			assert.NoError(model.Close())
			assert.NoError(model.Close())
		}
	}
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// tinyModel returns the directory of the tiny model, which is downloaded
// when it isn't there, through a temporary file, so another package's test
// never sees part of it
func tinyModel(t *testing.T) string {
	t.Helper()
	if _, err := os.Stat(filepath.Join(modelsDir, modelTiny)); err == nil {
		return modelsDir
	}
	if err := os.MkdirAll(modelsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := download(modelURL, filepath.Join(modelsDir, modelTiny)); err != nil {
		t.Skip("can't download the model:", err)
	}
	return modelsDir
}

func download(url, path string) error {
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0o644); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
