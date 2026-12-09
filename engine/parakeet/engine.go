// Package parakeet is the engine which runs whisper.cpp's port of NVIDIA's
// Parakeet TDT models, which transcribe 25 European languages
package parakeet

import (
	"context"
	"os"
	"path/filepath"
	"sync"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	gowhisper "github.com/mutablelogic/go-whisper"
	internal "github.com/mutablelogic/go-whisper/engine/internal"
	segmenter "github.com/mutablelogic/go-whisper/engine/internal/segmenter"
	schema "github.com/mutablelogic/go-whisper/schema"
	sys "github.com/mutablelogic/go-whisper/sys/parakeet"
	attribute "go.opentelemetry.io/otel/attribute"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Engine loads Parakeet's models, from the files in its directory
type Engine struct {
	dir  string
	opts *segmenter.Opts
}

// Model is a Parakeet model, loaded into memory. Its transcriptions run at
// the same time, each with its own state.
type Model struct {
	mu        sync.RWMutex // Held for writing to free the model, for reading to use it
	ctx       *sys.Context
	opts      *segmenter.Opts
	languages []string // The languages it supports, or empty when they aren't known
}

var _ gowhisper.Engine = (*Engine)(nil)
var _ gowhisper.Transcriber = (*Model)(nil)

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// New returns the engine, which loads models from the files in dir, with
// options for how audio is cut into windows, and tracing
func New(dir string, opt ...Opt) (*Engine, error) {
	o, err := segmenter.Apply(opt...)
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
		sys.Parakeet_free(m.ctx)
		m.ctx = nil
	}
	return nil
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Name returns the engine's name
func (*Engine) Name() string {
	return schema.EngineParakeet
}

// Load loads the model, whose path is its file in the engine's directory.
// It returns ErrNotFound when the file isn't there, and ErrInternalError when
// Parakeet can't load it.
func (e *Engine) Load(ctx context.Context, model *schema.Model) (_ gowhisper.Instance, err error) {
	ctx, endSpan := otel.StartSpan(e.opts.Tracer(), ctx, "parakeet.Load",
		attribute.String("arg.model", types.Stringify(model)),
	)
	defer func() { endSpan(err) }()
	rel, err := internal.File(model)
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
	handle := sys.Parakeet_init_from_file_with_params(path, sys.DefaultContextParams())
	if handle == nil {
		return nil, httpresponse.ErrInternalError.Withf("parakeet can't load %q", rel)
	}
	return &Model{ctx: handle, opts: e.opts, languages: languages(model)}, nil
}
