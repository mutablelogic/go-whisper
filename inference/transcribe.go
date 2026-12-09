package inference

import (
	"context"
	"encoding/json"
	"io"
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
	span   string    // The span's name
	req    any       // The request
	r      io.Reader // The audio
}

// deadlineReader is a reader whose reads can be interrupted, such as a
// request's body through its ResponseController
type deadlineReader interface {
	SetReadDeadline(time.Time) error
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Transcribe adds a task to the task manager which transcribes audio from
// r with the request's model, calling fn, when it isn't nil, with each
// segment, and returns the task. Its progress is the end of the last
// segment, in milliseconds. The task doesn't close r, so keep it open until
// the task finishes. When r has a SetReadDeadline method, as a file does,
// its read deadline is set to now when the task is cancelled, as a read
// waiting for audio doesn't see the task's context. Returns ErrNotFound when no engine has the model, and
// ErrBadRequest when the model doesn't transcribe, or diarize when the
// request asks it to.
func (m *Manager) Transcribe(ctx context.Context, r io.Reader, req schema.TranscribeRequest, fn gowhisper.SegmentFn) (*schema.Task, error) {
	capabilities := []schema.Capability{schema.CapabilityTranscribe}
	if req.Diarize != nil && *req.Diarize {
		capabilities = append(capabilities, schema.CapabilityDiarize)
	}
	if err := m.can(req.Model, language(req.Language), capabilities...); err != nil {
		return nil, err
	}
	return m.tasks.Add(ctx, &transcribeTask{kind: schema.CapabilityTranscribe, fn: fn, tracer: m.tracer, span: "inference.Transcribe", req: req, r: r, run: func(ctx context.Context, fn gowhisper.SegmentFn) error {
		return m.WithModel(ctx, req.Model, func(instance gowhisper.Instance) error {
			transcriber, ok := instance.(gowhisper.Transcriber)
			if !ok {
				return httpresponse.ErrBadRequest.Withf("model %q doesn't transcribe", req.Model)
			}
			return transcriber.Transcribe(ctx, r, req, fn)
		})
	}})
}

// Translate adds a task like Transcribe's, which translates the audio into
// English
func (m *Manager) Translate(ctx context.Context, r io.Reader, req schema.TranslateRequest, fn gowhisper.SegmentFn) (*schema.Task, error) {
	if err := m.can(req.Model, language(req.Language), schema.CapabilityTranslate); err != nil {
		return nil, err
	}
	return m.tasks.Add(ctx, &transcribeTask{kind: schema.CapabilityTranslate, fn: fn, tracer: m.tracer, span: "inference.Translate", req: req, r: r, run: func(ctx context.Context, fn gowhisper.SegmentFn) error {
		return m.WithModel(ctx, req.Model, func(instance gowhisper.Instance) error {
			translator, ok := instance.(gowhisper.Translator)
			if !ok {
				return httpresponse.ErrBadRequest.Withf("model %q doesn't translate", req.Model)
			}
			return translator.Translate(ctx, r, req, fn)
		})
	}})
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
// context is cancelled, which interrupts a read of the audio when it can be
func (t *transcribeTask) Run(ctx gowhisper.TaskContext) (err error) {
	spanCtx, endSpan := otel.StartSpan(t.tracer, ctx, t.span,
		attribute.String("arg.req", types.Stringify(t.req)),
	)
	defer func() { endSpan(err) }()
	if r, ok := t.r.(deadlineReader); ok {
		defer context.AfterFunc(ctx, func() { _ = r.SetReadDeadline(time.Now()) })()
	}

	var end schema.Timestamp
	return t.run(spanCtx, func(segment *schema.Segment) error {
		if t.fn != nil {
			if err := t.fn(segment); err != nil {
				return err
			}
		}
		if !segment.Partial {
			end = max(end, segment.End)
			ctx.Progress(uint64(time.Duration(end).Milliseconds()), 0)
		}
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
// capabilities, and supports the language, when it isn't empty
func (m *Manager) can(id, language string, capabilities ...schema.Capability) error {
	model, _, err := m.Model(context.Background(), id)
	if err != nil {
		return err
	}
	for _, c := range capabilities {
		if !model.Can(c) {
			return httpresponse.ErrBadRequest.Withf("model %q can't %s", id, c)
		}
	}
	if !model.HasLanguage(language) {
		return httpresponse.ErrBadRequest.Withf("model %q doesn't support %q", id, language)
	}
	return nil
}

// language returns a request's language, or empty when it hasn't one
func language(language *string) string {
	if language == nil {
		return ""
	}
	return *language
}
