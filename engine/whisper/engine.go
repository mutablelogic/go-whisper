// Package whisper is the engine which runs whisper.cpp's models
package whisper

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"sync"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	sys "github.com/mutablelogic/go-whisper/sys/whisper"
	attribute "go.opentelemetry.io/otel/attribute"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Engine loads whisper.cpp's models, from the files in its directory
type Engine struct {
	dir  string
	opts *opts
}

// Model is a whisper.cpp model, loaded into memory. Its transcriptions and
// translations run at the same time, each with its own state.
type Model struct {
	mu   sync.RWMutex // Held for writing to free the model, for reading to use it
	ctx  *sys.Context
	opts *opts
}

var _ gowhisper.Engine = (*Engine)(nil)
var _ gowhisper.Transcriber = (*Model)(nil)
var _ gowhisper.Translator = (*Model)(nil)

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// New returns the engine, which loads models from the files in dir, with
// options for how audio is segmented
func New(dir string, opt ...Opt) (*Engine, error) {
	o, err := applyOpts(opt...)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(dir); err != nil {
		return nil, err
	} else if !info.IsDir() {
		return nil, httpresponse.ErrBadRequest.Withf("not a directory: %q", dir)
	}
	return &Engine{dir: dir, opts: o}, nil
}

// Close unloads the model, after any transcription in progress. It can be
// called more than once.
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
func (e *Engine) Load(ctx context.Context, model *schema.Model) (_ gowhisper.Instance, err error) {
	ctx, endSpan := otel.StartSpan(e.opts.tracer, ctx, "whisper.Load",
		attribute.String("arg.model", types.Stringify(model)),
	)
	defer func() { endSpan(err) }()
	rel, err := file(model)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(e.dir, rel)
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return nil, httpresponse.ErrNotFound.Withf("model %q", rel)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	handle := sys.Whisper_init_from_file_with_params(path, sys.DefaultContextParams())
	if handle == nil {
		return nil, httpresponse.ErrInternalError.Withf("whisper.cpp can't load %q", rel)
	}
	return &Model{ctx: handle, opts: e.opts}, nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// file returns the path of a model's file in the directory: its first file,
// in its folder when it's pulled into the cache, named by its path, or else
// the end of its URL
func file(model *schema.Model) (string, error) {
	if model == nil || len(model.Files) == 0 {
		return "", httpresponse.ErrBadRequest.With("model has no files")
	}
	name := model.Files[0].Path
	if name == "" {
		name = path.Base(model.Files[0].URL)
	}
	rel := path.Join(model.Path, name)
	if name == "" || name == "." || name == "/" || !filepath.IsLocal(rel) {
		return "", httpresponse.ErrBadRequest.Withf("model %q has no file in the models directory", model.Id)
	}
	return filepath.FromSlash(rel), nil
}
