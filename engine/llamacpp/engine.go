// Package llamacpp is the engine which runs llama.cpp's text to speech
// models, each of which has a model file and an mmproj, its audio pipeline
package llamacpp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	gowhisper "github.com/mutablelogic/go-whisper"
	internal "github.com/mutablelogic/go-whisper/engine/internal"
	schema "github.com/mutablelogic/go-whisper/schema"
	sys "github.com/mutablelogic/go-whisper/sys/llamacpp"
	attribute "go.opentelemetry.io/otel/attribute"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Engine loads llama.cpp's text to speech models, from the files in its
// directory
type Engine struct {
	dir string
	opts
}

// Model is a text to speech model, and its audio pipeline, loaded into
// memory. It speaks one request at a time.
type Model struct {
	sem       chan struct{} // Held to speak, or to close
	id        string
	model     *sys.Model
	speech    *sys.Speech
	voices    []string // The model's own voices, the first its default
	languages []string // The languages it speaks, from the catalog
	opts
}

var _ gowhisper.Engine = (*Engine)(nil)
var _ gowhisper.Speaker = (*Model)(nil)

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// New returns the engine, which loads models from the files in dir
func New(dir string, opt ...Opt) (*Engine, error) {
	e := &Engine{dir: dir}
	for _, fn := range opt {
		if err := fn(&e.opts); err != nil {
			return nil, err
		}
	}
	if info, err := os.Stat(dir); err != nil {
		return nil, err
	} else if !info.IsDir() {
		return nil, httpresponse.ErrBadRequest.Withf("not a directory: %q", dir)
	}
	return e, nil
}

// Close unloads the audio pipeline, then the model, once it isn't
// speaking. It can be called more than once.
func (m *Model) Close() error {
	m.sem <- struct{}{}
	defer func() { <-m.sem }()
	var result error
	if m.speech != nil {
		result = errors.Join(result, m.speech.Close())
		m.speech = nil
	}
	if m.model != nil {
		result = errors.Join(result, m.model.Close())
		m.model = nil
	}
	return result
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Name returns the engine's name
func (*Engine) Name() string {
	return schema.EngineLlamaCpp
}

// Load loads the model's two files in the engine's directory: its model,
// and its mmproj, whose name starts with "mmproj". It returns ErrBadRequest
// when it hasn't both, ErrNotFound when one isn't there, and
// ErrInternalError when llama.cpp can't load them, or the mmproj doesn't
// speak.
func (e *Engine) Load(ctx context.Context, model *schema.Model) (_ gowhisper.Instance, err error) {
	ctx, endSpan := otel.StartSpan(e.tracer, ctx, "llamacpp.Load",
		attribute.String("arg.model", types.Stringify(model)),
	)
	defer func() { endSpan(err) }()
	files, err := internal.Files(model)
	if err != nil {
		return nil, err
	}

	// The model file, and the mmproj
	var file, mmproj string
	for _, rel := range files {
		if strings.HasPrefix(strings.ToLower(filepath.Base(rel)), "mmproj") {
			mmproj = rel
		} else {
			file = rel
		}
	}
	if file == "" || mmproj == "" {
		return nil, httpresponse.ErrBadRequest.Withf("model %q needs a model file and an mmproj", model.Id)
	}
	for _, rel := range []string{file, mmproj} {
		if info, err := os.Stat(filepath.Join(e.dir, rel)); err != nil || info.IsDir() {
			return nil, httpresponse.ErrNotFound.Withf("model %q", rel)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Load them
	m, err := sys.LoadModel(filepath.Join(e.dir, file), sys.DefaultModelParams())
	if err != nil {
		return nil, httpresponse.ErrInternalError.Withf("llama.cpp can't load %q: %v", file, err)
	}
	speech, err := sys.NewSpeech(m, filepath.Join(e.dir, mmproj), sys.DefaultSpeechParams())
	if err != nil {
		return nil, errors.Join(httpresponse.ErrInternalError.Withf("llama.cpp can't speak with %q: %v", mmproj, err), m.Close())
	}
	info := speech.Info()
	return &Model{sem: make(chan struct{}, 1), id: model.Id, model: m, speech: speech, voices: info.Voices, languages: slices.Clone(model.Languages), opts: e.opts}, nil
}
