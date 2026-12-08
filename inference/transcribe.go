// Package inference has the tasks which run on engines' instances
package inference

import (
	"io"
	"strings"
	"time"

	// Packages
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// transcribeTask transcribes or translates audio from a reader
type transcribeTask struct {
	kind schema.Capability
	r    io.Reader
	fn   gowhisper.SegmentFn
	run  func(gowhisper.TaskContext, gowhisper.SegmentFn) error
}

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// NewTranscribeTask returns a task which transcribes audio from r with the
// instance, calling fn, when it isn't nil, with each segment. Its progress
// is the end of the last segment, in milliseconds, and its result is the
// schema.Transcription so far. Delete closes r when it's an io.Closer.
func NewTranscribeTask(t gowhisper.Transcriber, r io.Reader, req schema.TranscribeRequest, fn gowhisper.SegmentFn) gowhisper.Task {
	return &transcribeTask{kind: schema.CapabilityTranscribe, r: r, fn: fn, run: func(ctx gowhisper.TaskContext, fn gowhisper.SegmentFn) error {
		return t.Transcribe(ctx, r, req, fn)
	}}
}

// NewTranslateTask returns a task like NewTranscribeTask's, which
// translates the audio into English
func NewTranslateTask(t gowhisper.Translator, r io.Reader, req schema.TranslateRequest, fn gowhisper.SegmentFn) gowhisper.Task {
	return &transcribeTask{kind: schema.CapabilityTranslate, r: r, fn: fn, run: func(ctx gowhisper.TaskContext, fn gowhisper.SegmentFn) error {
		return t.Translate(ctx, r, req, fn)
	}}
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Kind returns the capability the task uses
func (t *transcribeTask) Kind() string {
	return string(t.kind)
}

// Run transcribes the audio, until it's done, fn returns an error, or the
// context is cancelled
func (t *transcribeTask) Run(ctx gowhisper.TaskContext) error {
	var text strings.Builder
	result := schema.Transcription{Task: string(t.kind)}
	ctx.Result(result)
	return t.run(ctx, func(segment *schema.Segment) error {
		if t.fn != nil {
			if err := t.fn(segment); err != nil {
				return err
			}
		}

		// The result is a copy, so it isn't changed by the next segment
		text.WriteString(segment.Text)
		result.Segments = append(result.Segments, segment)
		result.Text = strings.TrimSpace(text.String())
		result.Duration = max(result.Duration, segment.End)
		ctx.Result(result)
		ctx.Progress(uint64(time.Duration(result.Duration).Milliseconds()), 0)
		return nil
	})
}

// Delete closes the reader, when it's an io.Closer
func (t *transcribeTask) Delete() error {
	if closer, ok := t.r.(io.Closer); ok {
		return closer.Close()
	}
	return nil
}
