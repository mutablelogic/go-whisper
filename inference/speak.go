package inference

import (
	"context"
	"encoding/json"
	"errors"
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

// AudioFn is called with audio as it's spoken, and the task's context,
// which is cancelled when the task is: a write which the function waits on
// should end then, as cancelling the task waits for the function to return
type AudioFn func(ctx context.Context, samples []float32, sampleRate, channels int) error

// speakTask speaks a request's text
type speakTask struct {
	manager *Manager
	req     schema.SpeakRequest
	fn      AudioFn
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Speak adds a task to the task manager which speaks the request's text
// with its model, calling fn, when it isn't nil, with the audio as it's
// made, and returns the task. Its progress is the samples made, in each
// channel. The request's voice is one of the model's own, or else a stored
// voice, when the model clones voices, or else it goes to the model.
// Returns ErrNotFound when no engine has the model, and ErrBadRequest when
// there's no text, the speed is negative, the format isn't one of the
// formats, or the model doesn't speak.
func (m *Manager) Speak(ctx context.Context, req schema.SpeakRequest, fn AudioFn) (*schema.Task, error) {
	switch {
	case strings.TrimSpace(req.Text) == "":
		return nil, httpresponse.ErrBadRequest.With("no text to speak")
	case req.Speed < 0:
		return nil, httpresponse.ErrBadRequest.Withf("speed %v is negative", req.Speed)
	case req.Format != "" && req.Format != schema.FormatWAV && req.Format != schema.FormatPCM:
		return nil, httpresponse.ErrBadRequest.Withf("format %q isn't %s or %s", req.Format, schema.FormatWAV, schema.FormatPCM)
	}
	if err := m.can(req.Model, req.Language, schema.CapabilitySpeak); err != nil {
		return nil, err
	}
	req.Clip, req.Audio = nil, nil
	return m.tasks.Add(ctx, &speakTask{manager: m, req: req, fn: fn})
}

// MarshalJSON returns the task's request
func (t *speakTask) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.req)
}

// Kind returns the capability the task uses
func (t *speakTask) Kind() string {
	return string(schema.CapabilitySpeak)
}

// Run speaks the text, until it's done, fn returns an error, or the context
// is cancelled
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
		var samples uint64
		_, err = speaker.Speak(spanCtx, req, func(pcm []float32, sampleRate, channels int) error {
			if t.fn != nil {
				if err := t.fn(spanCtx, pcm, sampleRate, channels); err != nil {
					return err
				}
			}
			samples += uint64(len(pcm) / max(channels, 1))
			ctx.Progress(samples, 0)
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
