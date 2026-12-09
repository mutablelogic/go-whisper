package llamacpp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	gowhisper "github.com/mutablelogic/go-whisper"
	encoder "github.com/mutablelogic/go-whisper/engine/internal/encoder"
	schema "github.com/mutablelogic/go-whisper/schema"
	sys "github.com/mutablelogic/go-whisper/sys/llamacpp"
	attribute "go.opentelemetry.io/otel/attribute"
)

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// minSentence is the fewest characters of a sentence which is spoken on
// its own
const minSentence = 20

// maxChunk is the most characters spoken at once, unless a sentence is
// longer
const maxChunk = 300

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

// Speak speaks the request's text, in a voice of the model's, or a clone of
// the request's clip, a sentence at a time, writing the audio to w, in the
// request's format, as it's made, and calling fn, when it isn't nil, before
// each write. A voice which isn't one of the model's goes
// to its template, when it has one, and without a voice or a clip, a model
// which clones voices speaks in its own. It waits for the model to finish
// speaking another request, unless the context is done first. Returns
// ErrBadRequest when there's no text, the format isn't one of the formats,
// the model hasn't the voice, or doesn't clone voices, and
// ErrServiceUnavailable once the model is closed.
func (m *Model) Speak(ctx context.Context, w io.Writer, req schema.SpeakRequest, fn gowhisper.ProgressFn) (result schema.SpeakResult, err error) {
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "llamacpp.Speak",
		attribute.String("arg.req", types.Stringify(req)),
	)
	defer func() { endSpan(err) }()
	if strings.TrimSpace(req.Text) == "" {
		return result, httpresponse.ErrBadRequest.With("no text to speak")
	} else if req.Speed < 0 {
		return result, httpresponse.ErrBadRequest.Withf("speed %v is negative", req.Speed)
	} else if err := encoder.Check(req.Format); err != nil {
		return result, err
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
		if req.Audio != nil {
			voice, err = m.speech.SpeakerFromAudio(req.Audio)
		} else {
			voice, err = m.speech.SpeakerFromFile(req.Clip.Path)
		}
		if err != nil {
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
	}

	// A context and sampler for the request, whose context is the model's,
	// rather than llama.cpp's default, which is too short for long speech.
	// Each sentence clears them.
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

	// Speak the text in chunks, so the first audio comes after the first
	// sentence, rather than the whole text, as most models make an
	// utterance's audio at once. The duration is of what was spoken, when
	// it fails too.
	result.Channels = max(info.Channels, 1)
	defer func() {
		if result.SampleRate > 0 {
			result.Duration = float64(result.Samples) / float64(result.SampleRate)
		}
	}()
	// The text, with its addresses as they're said in its language: the
	// request's, or the voice's, or the model's, when it speaks one
	language := params.Lang
	if language == "" && len(m.languages) == 1 {
		language = m.languages[0]
	}
	// The audio's encoded once its sample rate is known, with its first
	// samples, after fn is called with them
	var enc *encoder.Encoder
	defer func() {
		if enc != nil {
			err = errors.Join(err, enc.Close())
		}
	}()
	if w == nil {
		w = io.Discard
	}
	for _, chunk := range chunks(sentences(speakable(req.Text, language))) {
		if _, err := m.speech.Speak(ctx, lctx, sampler, chunk, params, func(samples []float32, sampleRate int) error {
			result.SampleRate = sampleRate
			result.Samples += uint64(len(samples) / result.Channels)
			if fn != nil {
				if err := fn(result); err != nil {
					return err
				}
			}
			if enc == nil {
				e, err := encoder.New(w, req.Format, sampleRate, result.Channels)
				if err != nil {
					return err
				}
				enc = e
			}
			return enc.Write(samples)
		}); err != nil {
			return result, err
		}
	}
	return result, nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// chunks returns the sentences joined into chunks which are spoken in turn:
// the first sentence, so the first audio comes soon, then chunks of at
// least twice the length of the one before, as each has a cost, of at most
// maxChunk characters, unless a sentence is longer, as some models, such as
// Kokoro, speak only so much at once
func chunks(sentences []string) []string {
	var result []string
	var chunk string
	for _, sentence := range sentences {
		switch {
		case chunk == "":
			chunk = sentence
		case len(result) > 0 && utf8.RuneCountInString(chunk) < 2*utf8.RuneCountInString(result[len(result)-1]) && utf8.RuneCountInString(chunk)+1+utf8.RuneCountInString(sentence) <= maxChunk:
			chunk += " " + sentence
		default:
			result = append(result, chunk)
			chunk = sentence
		}
	}
	if chunk != "" {
		result = append(result, chunk)
	}
	return result
}

// sentences returns the text's sentences, each ending at a full stop,
// question or exclamation mark, with any closing quotes or brackets, or at
// a paragraph's end, a blank line, where one without a stop gets one, so a
// heading is heard to end. A line break within a paragraph is a space, as
// text is often wrapped mid-sentence, unless the sentence is already
// maxChunk long, as in a paragraph without stops, such as a song's, and
// runs of spaces are one. A sentence shorter than minSentence joins the
// next, unless it ends a paragraph, so that an abbreviation, such as "Dr.",
// isn't spoken on its own.
func sentences(text string) []string {
	var result []string
	var sentence strings.Builder
	var length int // Of the sentence, in runes
	write := func(r rune) {
		sentence.WriteRune(r)
		length++
	}
	// add adds the sentence, when it's long enough, or it ends the text, or
	// a paragraph, when it gets a stop if it has none
	add := func(final, paragraph bool) {
		s := strings.Join(strings.Fields(sentence.String()), " ")
		switch {
		case s == "":
			// Blank lines aren't kept, so they aren't read again
			sentence.Reset()
			length = 0
		case final || utf8.RuneCountInString(s) >= minSentence:
			if paragraph {
				s = stopped(s)
			}
			result = append(result, s)
			sentence.Reset()
			length = 0
		}
	}
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '\n':
			// A line which is blank ends the paragraph
			write(' ')
			j := i + 1
			for j < len(runes) && runes[j] != '\n' && unicode.IsSpace(runes[j]) {
				j++
			}
			if j < len(runes) && runes[j] == '\n' {
				add(true, true)
				i = j - 1
			} else if length >= maxChunk {
				add(false, false)
			}
		case strings.ContainsRune(".!?…。！？", r):
			// Closing quotes and brackets end the sentence too
			write(r)
			for i+1 < len(runes) && strings.ContainsRune(`"')]}”’»`, runes[i+1]) {
				i++
				write(runes[i])
			}
			if i+1 == len(runes) || unicode.IsSpace(runes[i+1]) || r > unicode.MaxASCII {
				add(false, false)
			}
		default:
			write(r)
		}
	}
	add(true, false)
	return result
}

// stopped returns a paragraph's last sentence, with a full stop when it
// doesn't end with one, or another mark which ends it, before any closing
// quotes or brackets: 。 after Chinese or Japanese, and . otherwise
func stopped(s string) string {
	last := []rune(strings.TrimRight(s, `"')]}”’»`))
	if len(last) == 0 {
		return s
	}
	r := last[len(last)-1]
	switch {
	case strings.ContainsRune(".!?…:;。！？：；", r):
		return s
	case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana):
		return s + "。"
	default:
		return s + "."
	}
}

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
