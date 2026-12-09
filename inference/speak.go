package inference

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	attribute "go.opentelemetry.io/otel/attribute"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// AudioWriter is written the audio as it's spoken, in the request's format.
// Start is called before the first write, with the task's context, which is
// cancelled when the task is: a write which waits should end then, as
// cancelling the task waits for it to return.
type AudioWriter interface {
	io.Writer
	Start(ctx context.Context, sampleRate, channels int) error
}

// speakTask speaks a request's text
type speakTask struct {
	manager *Manager
	req     schema.SpeakRequest
	w       AudioWriter
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Speak adds a task to the task manager which speaks the request's text
// with its model, writing the audio to w, when it isn't nil, as it's made,
// and returns the task. Its progress is the samples made, in each
// channel. The request's voice is one of the model's own, or else a stored
// voice, when the model clones voices, or else it goes to the model.
// Returns ErrNotFound when no engine has the model, and ErrBadRequest when
// there's no text, the speed is negative, the format isn't one of the
// formats, or the model doesn't speak.
func (m *Manager) Speak(ctx context.Context, req schema.SpeakRequest, w AudioWriter) (*schema.Task, error) {
	switch {
	case strings.TrimSpace(req.Text) == "":
		return nil, httpresponse.ErrBadRequest.With("no text to speak")
	case req.Speed < 0:
		return nil, httpresponse.ErrBadRequest.Withf("speed %v is negative", req.Speed)
	case req.Format != "" && !slices.Contains(schema.Formats, req.Format):
		return nil, httpresponse.ErrBadRequest.Withf("format %q isn't one of %s", req.Format, strings.Join(schema.Formats, ", "))
	}
	if err := m.can(req.Model, req.Language, schema.CapabilitySpeak); err != nil {
		return nil, err
	}
	req.Clip, req.Audio = nil, nil
	return m.tasks.Add(ctx, &speakTask{manager: m, req: req, w: w})
}

// MarshalJSON returns the task's request
func (t *speakTask) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.req)
}

// Kind returns the capability the task uses
func (t *speakTask) Kind() string {
	return string(schema.CapabilitySpeak)
}

// Run speaks the text, until it's done, the writer returns an error, or the
// context is cancelled
func (t *speakTask) Run(ctx gowhisper.TaskContext) (err error) {
	spanCtx, endSpan := otel.StartSpan(t.manager.tracer, ctx, "inference.Speak",
		attribute.String("arg.req", types.Stringify(t.req)),
	)
	defer func() { endSpan(err) }()
	return t.manager.WithModel(spanCtx, t.req.Model, func(instance gowhisper.Instance) error {
		speaker, ok := instance.(gowhisper.Speaker)
		if !ok {
			return httpresponse.ErrBadRequest.Withf("model %q doesn't speak", t.req.Model)
		}
		req, err := t.manager.voice(spanCtx, speaker, t.req)
		if err != nil {
			return err
		}
		var w io.Writer = io.Discard
		if t.w != nil {
			w = t.w
		}
		var started bool
		_, err = speaker.Speak(spanCtx, w, req, func(result schema.SpeakResult) error {
			if !started && t.w != nil {
				if err := t.w.Start(spanCtx, result.SampleRate, result.Channels); err != nil {
					return err
				}
			}
			started = true
			ctx.Progress(result.Samples, 0)
			return nil
		})
		return err
	})
}

// Delete does nothing
func (t *speakTask) Delete() error {
	return nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// voice returns the request with its voice and the clip's audio, when it's a stored
// voice which the speaker clones, rather than one of its own. A voice which
// is neither goes to the speaker, which can have a template for it.
func (m *Manager) voice(ctx context.Context, speaker gowhisper.Speaker, req schema.SpeakRequest) (schema.SpeakRequest, error) {
	voices := speaker.Voices()
	if req.Voice == "" || slices.Contains(voices, req.Voice) || m.voices == nil || m.can(req.Model, "", schema.CapabilityClone) != nil {
		return req, nil
	}
	clip, audio, err := m.voices.ReadVoice(ctx, req.Voice)
	if errors.Is(err, httpresponse.ErrNotFound) && len(voices) > 0 {
		return req, nil
	} else if err != nil {
		return req, err
	}
	req.Clip, req.Audio = clip, audio
	return req, nil
}
