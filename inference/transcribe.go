package inference

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"time"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	attribute "go.opentelemetry.io/otel/attribute"
	trace "go.opentelemetry.io/otel/trace"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// transcribeTask transcribes or translates audio from a reader
type transcribeTask struct {
	kind   schema.Capability
	fn     gowhisper.SegmentFn
	run    func(context.Context, gowhisper.SegmentFn) error
	tracer trace.Tracer
	span   string // The span's name
	req    any    // The request
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// TranscribeTask returns a task which transcribes audio from r with the
// request's model, calling fn, when it isn't nil, with each segment. Its
// progress is the end of the last segment, in milliseconds, and its result
// is the schema.Transcription so far. The task doesn't close r. Returns
// ErrNotFound when no engine has the model, and ErrBadRequest when the model
// doesn't transcribe, or diarize when the request asks it to.
func (m *Manager) TranscribeTask(r io.Reader, req schema.TranscribeRequest, fn gowhisper.SegmentFn) (gowhisper.Task, error) {
	capabilities := []schema.Capability{schema.CapabilityTranscribe}
	if req.Diarize != nil && *req.Diarize {
		capabilities = append(capabilities, schema.CapabilityDiarize)
	}
	if err := m.can(req.Model, capabilities...); err != nil {
		return nil, err
	}
	return &transcribeTask{kind: schema.CapabilityTranscribe, fn: fn, tracer: m.tracer, span: "inference.Transcribe", req: req, run: func(ctx context.Context, fn gowhisper.SegmentFn) error {
		return m.WithModel(ctx, req.Model, func(instance gowhisper.Instance) error {
			transcriber, ok := instance.(gowhisper.Transcriber)
			if !ok {
				return httpresponse.ErrBadRequest.Withf("model %q doesn't transcribe", req.Model)
			}
			return transcriber.Transcribe(ctx, r, req, fn)
		})
	}}, nil
}

// TranslateTask returns a task like TranscribeTask's, which translates the
// audio into English
func (m *Manager) TranslateTask(r io.Reader, req schema.TranslateRequest, fn gowhisper.SegmentFn) (gowhisper.Task, error) {
	if err := m.can(req.Model, schema.CapabilityTranslate); err != nil {
		return nil, err
	}
	return &transcribeTask{kind: schema.CapabilityTranslate, fn: fn, tracer: m.tracer, span: "inference.Translate", req: req, run: func(ctx context.Context, fn gowhisper.SegmentFn) error {
		return m.WithModel(ctx, req.Model, func(instance gowhisper.Instance) error {
			translator, ok := instance.(gowhisper.Translator)
			if !ok {
				return httpresponse.ErrBadRequest.Withf("model %q doesn't translate", req.Model)
			}
			return translator.Translate(ctx, r, req, fn)
		})
	}}, nil
}

// MarshalJSON returns the task's request
func (t *transcribeTask) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.req)
}

// Kind returns the capability the task uses
func (t *transcribeTask) Kind() string {
	return string(t.kind)
}

// Run transcribes the audio, until it's done, fn returns an error, or the
// context is cancelled
func (t *transcribeTask) Run(ctx gowhisper.TaskContext) (err error) {
	spanCtx, endSpan := otel.StartSpan(t.tracer, ctx, t.span,
		attribute.String("arg.req", types.Stringify(t.req)),
	)
	defer func() { endSpan(err) }()

	var text strings.Builder
	result := schema.Transcription{Task: string(t.kind)}
	ctx.Result(result)
	return t.run(spanCtx, func(segment *schema.Segment) error {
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

// Delete does nothing: the caller owns the reader
func (t *transcribeTask) Delete() error {
	return nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// can returns an error unless an engine has the model, and it has the
// capabilities
func (m *Manager) can(id string, capabilities ...schema.Capability) error {
	model, _, err := m.Model(context.Background(), id)
	if err != nil {
		return err
	}
	for _, c := range capabilities {
		if !model.Can(c) {
			return httpresponse.ErrBadRequest.Withf("model %q can't %s", id, c)
		}
	}
	return nil
}
