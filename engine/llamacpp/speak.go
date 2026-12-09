package llamacpp

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	sys "github.com/mutablelogic/go-whisper/sys/llamacpp"
	attribute "go.opentelemetry.io/otel/attribute"
)

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// maxContext is the most positions of a request's context, which keeps its
// memory bounded: a model trained with more, such as Qwen3-TTS, with
// 32768, would need gigabytes for each request. It's minutes of speech.
const maxContext = 4096

// maxListed is the most voices an error lists
const maxListed = 5

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Voices returns the model's own voices, the first its default, or none
// when it has only one. They're known from when it loads, so it answers
// while the model speaks.
func (m *Model) Voices() []string {
	return slices.Clone(m.voices)
}

// Clones reports whether the model clones a voice from a clip
func (m *Model) Clones() bool {
	return m.clones
}

// Speak speaks the request's text, in a voice of the model's, or a clone of
// the request's clip, calling fn, when it isn't nil, with the audio as it's
// made. A voice which isn't one of the model's goes to its template, when
// it has one. It waits for the model to finish speaking another request,
// unless the context is done first. Returns ErrBadRequest when there's no
// text, the model hasn't the voice, or doesn't clone voices, or speaks only
// in cloned voices and there's no clip, and ErrServiceUnavailable once the
// model is closed.
func (m *Model) Speak(ctx context.Context, req schema.SpeakRequest, fn gowhisper.AudioFn) (result schema.SpeakResult, err error) {
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "llamacpp.Speak",
		attribute.String("arg.req", types.Stringify(req)),
	)
	defer func() { endSpan(err) }()
	if strings.TrimSpace(req.Text) == "" {
		return result, httpresponse.ErrBadRequest.With("no text to speak")
	} else if req.Speed < 0 {
		return result, httpresponse.ErrBadRequest.Withf("speed %v is negative", req.Speed)
	}

	// One request at a time
	select {
	case m.sem <- struct{}{}:
		defer func() { <-m.sem }()
	case <-ctx.Done():
		return result, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return result, err
	} else if m.speech == nil {
		return result, httpresponse.ErrServiceUnavailable.Withf("model %q is closed", m.id)
	}
	info := m.speech.Info()

	// The voice
	params := sys.DefaultSpeakParams()
	params.Stream = true
	params.Lang = req.Language
	if req.Speed > 0 {
		params.Speed = req.Speed
	}
	// The audio generator and the backbone's sampler get the seed, where
	// math.MaxUint32 (and, for the sampler, zero) is random, so a seed of
	// either is another
	seed := uint32(math.MaxUint32)
	if req.Seed != nil {
		switch seed = *req.Seed; seed {
		case 0, math.MaxUint32:
			seed = math.MaxUint32 - 1
		}
		params.Seed = seed
	}
	var voice *sys.Voice
	switch {
	case req.Clip != nil:
		if !info.SpeakerRef {
			return result, httpresponse.ErrBadRequest.Withf("model %q doesn't clone voices", m.id)
		}
		if voice, err = m.speech.SpeakerFromFile(req.Clip.Path); err != nil {
			return result, err
		}
		params.Speaker = voice
		defer func() { err = errors.Join(err, voice.Close()) }()
		params.SpeakerText = req.Clip.Transcript
		if params.Lang == "" {
			params.Lang = req.Clip.Language
		}
	case slices.Contains(info.Voices, req.Voice):
		if voice, err = m.speech.Voice(req.Voice); err != nil {
			return result, err
		}
		params.Speaker = voice
		defer func() { err = errors.Join(err, voice.Close()) }()
	case req.Voice != "" && info.Template:
		// A voice which isn't predefined goes to the model's template
		params.Voice = req.Voice
	case req.Voice != "" && len(info.Voices) == 0:
		return result, httpresponse.ErrBadRequest.Withf("model %q has one voice, so takes no voice name", m.id)
	case req.Voice != "":
		return result, httpresponse.ErrBadRequest.Withf("model %q has no voice %q: its voices are %s", m.id, req.Voice, voiceList(info.Voices))
	case info.SpeakerRef && len(info.Voices) == 0:
		return result, httpresponse.ErrBadRequest.Withf("model %q speaks only in cloned voices", m.id)
	}

	// A context and sampler for this request, whose context is the model's,
	// rather than llama.cpp's default, which is too short for long speech
	contextParams := sys.DefaultContextParams()
	contextParams.NCtx = contextSize(m.model.ContextSize())
	contextParams.Embeddings = true
	lctx, err := sys.NewContext(m.model, contextParams)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, lctx.Close()) }()

	samplerParams := sys.SpeechSamplerParams()
	if req.Seed != nil {
		samplerParams.Seed = seed
	}
	sampler, err := sys.NewSampler(m.model, samplerParams)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, sampler.Close()) }()

	// Speak, with the duration of what was spoken, when it fails too
	result.Channels = max(info.Channels, 1)
	defer func() {
		if result.SampleRate > 0 {
			result.Duration = float64(result.Samples) / float64(result.SampleRate)
		}
	}()
	if _, err := m.speech.Speak(ctx, lctx, sampler, req.Text, params, func(samples []float32, sampleRate int) error {
		result.SampleRate = sampleRate
		result.Samples += uint64(len(samples) / result.Channels)
		if fn != nil {
			return fn(samples, sampleRate, result.Channels)
		}
		return nil
	}); err != nil {
		return result, err
	}
	return result, nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// contextSize returns the positions of a request's context: the model's
// trained context, at most maxContext, or maxContext when it isn't known
func contextSize(train int32) uint32 {
	if train <= 0 {
		return maxContext
	}
	return uint32(min(train, maxContext))
}

// voiceList returns the voices as English, "a, b and c", the first
// maxListed of them, and how many more there are
func voiceList(voices []string) string {
	switch n := len(voices); {
	case n == 1:
		return voices[0]
	case n <= maxListed:
		return strings.Join(voices[:n-1], ", ") + " and " + voices[n-1]
	default:
		return strings.Join(voices[:maxListed], ", ") + fmt.Sprintf(" and %d more", n-maxListed)
	}
}
