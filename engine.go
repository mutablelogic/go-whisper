// Package whisper has the interfaces of go-whisper's engines and tasks.
package whisper

import (
	"context"
	"io"

	// Packages
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Engine provides models which can used for running tasks
type Engine interface {
	// Name returns the engine's name (needs to be unique across all engines)
	Name() string

	// Catalog returns the models which the engine can run, and what
	// capabilities each has
	Catalog(ctx context.Context) ([]schema.Model, error)

	// Load a model into memory. It returns an error when the engine can't run the model.
	Load(ctx context.Context, model *schema.Model) (Instance, error)
}

// Instance is a loaded model: safe to use until Close() is called, when it may be
// unloaded from memory.
type Instance interface {
	io.Closer
}

// Transcriber is an instance which turns speech into text in the same language as the audio
type Transcriber interface {
	Instance

	// Transcribe reads audio from r, in any format FFmpeg can decode, and
	// calls fn with each segment of text, timed from the start of the audio.
	// An error from fn stops the transcription and returns that error.
	Transcribe(ctx context.Context, r io.Reader, req schema.TranscribeRequest, fn SegmentFn) error
}

// Translator is an instance which turns speech into English text
type Translator interface {
	Instance

	// Translate reads audio from r, in any format FFmpeg can decode, and
	// calls fn with each segment of English text, timed from the start of
	// the audio. An error from fn stops the translation and returns that
	// error.
	Translate(ctx context.Context, r io.Reader, req schema.TranslateRequest, fn SegmentFn) error
}

// Speaker is an instance which turns text into speech
type Speaker interface {
	Instance

	// Voices returns the model's own voices, the first its default, or
	// none when it has only one
	Voices() []string

	// Clones reports whether the model clones a voice from a clip
	Clones() bool

	// Speak speaks the request's text, in a voice of the model's, or a
	// clone of the request's clip, calling fn, when it isn't nil, with the
	// audio as it's made. An error from fn stops it and returns that error.
	Speak(ctx context.Context, req schema.SpeakRequest, fn AudioFn) (schema.SpeakResult, error)
}

// SegmentFn is called with each segment
type SegmentFn func(*schema.Segment) error

// AudioFn is called with audio as it's made: float32 PCM, its channels
// interleaved
type AudioFn func(samples []float32, sampleRate, channels int) error
