// Package whisper has the interfaces of go-whisper's engines and tasks.
package whisper

import (
	"context"
	"io"
	"time"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Engine provides models which can used for running tasks
type Engine interface {
	// Name returns the engine's name
	Name() string

	// Catalog returns the models which the engine can run, and what each
	// can do. A local engine's have the URL each is downloaded from.
	Catalog(ctx context.Context) ([]schema.Model, error)

	// Load a model into memory. It returns an
	// error when the engine can't run the model.
	Load(ctx context.Context, model *schema.Model) (Instance, error)
}

// Instance is a loaded model. Close may unload it from memory, when
// it's no longer being used.
type Instance interface {
	io.Closer
}

// Transcriber is an instance which turns speech into text
type Transcriber interface {
	Instance

	// Transcription returns a session which transcribes with the request's
	// options
	Transcription(req schema.TranscribeRequest) (Session, error)
}

// Translator is an instance which turns speech into English text
type Translator interface {
	Instance

	// Translation returns a session which translates with the request's
	// options
	Translation(req schema.TranslateRequest) (Session, error)
}

// Session is one task's use of an instance which also contains context for
// a complete transcription or translation.
type Session interface {
	io.Closer

	// Transcribe turns a piece of audio into segments, calling fn with each
	// one. An error from fn stops the transcription and returns that error.
	Transcribe(ctx context.Context, audio Audio, fn SegmentFn) error
}

// Audio is a piece of mono audio, and where it starts in the stream
type Audio struct {
	SampleRate int           // Samples a second, in Hz
	Offset     time.Duration // From the start of the stream
	Samples    []float32
}

// SegmentFn is called with each segment
type SegmentFn func(*schema.Segment) error
