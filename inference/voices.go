package inference

import (
	"context"
	"slices"
	"strings"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	schema "github.com/mutablelogic/go-whisper/schema"
	attribute "go.opentelemetry.io/otel/attribute"
)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// ListVoices returns the voices which models speak in, in the order of their
// names, each with the models which speak in it: the models' own voices,
// from their catalogs, and the stored voices, which models which clone
// voices speak in, when they speak the voice's language. A voice of a
// model's own comes before a stored voice with its name. Filtered by model,
// and by language: a voice of a model's own is in the languages its model
// speaks, which is its language when its models have one, and the same one.
// Returns ErrNotFound when the request's model isn't one.
func (m *Manager) ListVoices(ctx context.Context, req schema.VoiceListRequest) (_ *schema.VoiceList, err error) {
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "inference.ListVoices",
		attribute.String("arg.req", req.String()),
	)
	defer func() { endSpan(err) }()

	// The models which speak, in the request's model and language
	if req.Model != "" {
		if _, _, err := m.Model(ctx, req.Model); err != nil {
			return nil, err
		}
	}
	models, err := m.Models(ctx)
	if err != nil {
		return nil, err
	}
	models = slices.DeleteFunc(models, func(model schema.Model) bool {
		return !model.Can(schema.CapabilitySpeak) || (req.Model != "" && model.Id != req.Model) || !model.HasLanguage(req.Language)
	})

	// The models' own voices, in the order the models have them, in their
	// models' language, when they have one, and the same one
	var voices []*schema.Voice
	own := make(map[string]*schema.Voice)
	for _, model := range models {
		language := ""
		if len(model.Languages) == 1 {
			language = model.Languages[0]
		}
		for _, name := range model.Voices {
			voice, exists := own[name]
			if !exists {
				voice = &schema.Voice{Name: name, VoiceMeta: schema.VoiceMeta{Language: language}}
				own[name] = voice
				voices = append(voices, voice)
			} else if voice.Language != language {
				voice.Language = ""
			}
			voice.Models = append(voice.Models, model.Id)
		}
	}

	// The stored voices, with the models which clone them. With a model,
	// only those it clones.
	if m.voices != nil {
		stored, err := m.voices.ListVoices(ctx, schema.VoiceListRequest{Language: req.Language})
		if err != nil {
			return nil, err
		}
		for _, voice := range stored.Body {
			for _, model := range models {
				if model.Can(schema.CapabilityClone) && model.HasLanguage(voice.Language) {
					voice.Models = append(voice.Models, model.Id)
				}
			}
			if req.Model == "" || len(voice.Models) > 0 {
				voices = append(voices, voice)
			}
		}
	}

	// In the order of their names, a model's own first, from the offset, up
	// to the limit
	slices.SortStableFunc(voices, func(a, b *schema.Voice) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	response := &schema.VoiceList{VoiceListRequest: req, Count: uint64(len(voices))}
	start := min(req.Offset, response.Count)
	end := response.Count
	if req.Limit != nil && *req.Limit < end-start {
		end = start + *req.Limit
	}
	response.Body = voices[start:end]
	return response, nil
}
