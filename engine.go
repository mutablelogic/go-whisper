// Package whisper has the interfaces of go-whisper's engines and tasks.
// An engine, such as whisper.cpp or a remote service, loads a model as an
// instance. What an instance can do is the capability interfaces it
// implements, such as Transcriber, and tasks are written against those, so
// they run on any engine.
package whisper

import (
	"context"
	"io"
	"time"

	// Packages
	schema "github.com/mutablelogic/go-whisper/pkg/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Engine loads the models which it runs, such as whisper.cpp's, or makes a
// client for a remote service's
type Engine interface {
	// Name returns the engine's name
	Name() string

	// Load loads the model, into memory for a local engine. It returns an
	// error when the engine can't run the model.
	Load(ctx context.Context, model *schema.Model) (Instance, error)
}

// Instance is a loaded model, which Close unloads
type Instance interface {
	io.Closer
}

// Transcriber is an instance which turns speech into text, in the language
// it was spoken in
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

// Session is one task's use of an instance, such as a whisper.cpp state,
// which carries what's been said from one piece of audio to the next
type Session interface {
	io.Closer

	// Transcribe turns a piece of audio into segments, calling fn with each
	// one, whose times are from the start of the stream. An error from fn
	// stops it, and is returned.
	Transcribe(ctx context.Context, audio Audio, fn SegmentFn) error
}

// Audio is a piece of speech: mono samples, at SampleRate, and where they
// start in the stream
type Audio struct {
	Offset  time.Duration
	Samples []float32
}

// SegmentFn is called with each segment, as it's transcribed
type SegmentFn func(*schema.Segment) error

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// SampleRate is the rate of the samples of Audio, in Hz
const SampleRate = 16000
