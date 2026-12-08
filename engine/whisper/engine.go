// Package whisper is the engine which runs whisper.cpp's models
package whisper

import (
	"context"
	"os"
	"path/filepath"
	"sync"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	sys "github.com/mutablelogic/go-whisper/sys/whisper"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Engine loads whisper.cpp's models, from the files in its directory
type Engine struct {
	dir string
}

// Model is a whisper.cpp model, loaded into memory. Its sessions run at the
// same time, each with its own state.
type Model struct {
	mu  sync.RWMutex // Held for writing to free the model, for reading to use it
	ctx *sys.Context
}

var _ gowhisper.Engine = (*Engine)(nil)
var _ gowhisper.Transcriber = (*Model)(nil)
var _ gowhisper.Translator = (*Model)(nil)

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// New returns the engine, which loads models from the files in dir
func New(dir string) (*Engine, error) {
	if info, err := os.Stat(dir); err != nil {
		return nil, err
	} else if !info.IsDir() {
		return nil, httpresponse.ErrBadRequest.Withf("not a directory: %q", dir)
	}
	return &Engine{dir: dir}, nil
}

// Close unloads the model, after any transcription in progress. Its sessions
// can then only be closed. It can be called more than once.
func (m *Model) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx != nil {
		sys.Whisper_free(m.ctx)
		m.ctx = nil
	}
	return nil
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Name returns the engine's name
func (*Engine) Name() string {
	return schema.EngineWhisper
}

// Load loads the model, whose path is its file in the engine's directory.
// It returns ErrNotFound when the file isn't there, and ErrInternalError when
// whisper.cpp can't load it.
func (e *Engine) Load(ctx context.Context, model *schema.Model) (gowhisper.Instance, error) {
	if model == nil || !filepath.IsLocal(model.Path) {
		return nil, httpresponse.ErrBadRequest.With("model has no path in the models directory")
	}
	path := filepath.Join(e.dir, model.Path)
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return nil, httpresponse.ErrNotFound.Withf("model %q", model.Path)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	handle := sys.Whisper_init_from_file_with_params(path, sys.DefaultContextParams())
	if handle == nil {
		return nil, httpresponse.ErrInternalError.Withf("whisper.cpp can't load %q", model.Path)
	}
	return &Model{ctx: handle}, nil
}
