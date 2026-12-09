// Package test has fakes for go-whisper's tests: an engine, whose models
// transcribe lines of text, a task context, and a reader
package test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	// Packages
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Engine is a fake engine. Its models transcribe each line of text they
// read as a segment one second long, and translate it into upper case.
type Engine struct {
	name   string
	mu     sync.Mutex
	models []schema.Model
	loads  int
	closes int
	reqs   []any
}

// transcriber is a model which transcribes
type transcriber struct {
	engine *Engine
	silent bool // Reports no language
}

// translator is a model which transcribes and translates
type translator struct {
	transcriber
}

// none is a model which neither transcribes nor translates
type none struct {
	engine *Engine
}

// speaker is a model which speaks
type speaker struct {
	engine *Engine
}

var _ gowhisper.Engine = (*Engine)(nil)
var _ gowhisper.Translator = (*translator)(nil)
var _ gowhisper.Speaker = (*speaker)(nil)

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

// The ids of models which load differently, whatever their capabilities
const (
	ModelFail        = "fail"        // Fails to load
	ModelTranscriber = "transcriber" // Only transcribes
	ModelNone        = "none"        // Neither transcribes nor translates
	ModelSilent      = "silent"      // Only transcribes, and reports no language, as Parakeet doesn't
	ModelSpeaker     = "speaker"     // Speaks, and clones voices, with the capabilities set
)

// The speaker's own voices, its sample rate, and the samples of each word
// it speaks, which are SpeakerSample
const (
	SpeakerVoices     = "alice,bob"
	SpeakerSampleRate = 24000
	SpeakerSamples    = 100
	SpeakerSample     = 0.5
	SpeakerFail       = "fail" // A word which fails, once the words before it are spoken
)

// LoadTime is how long a model takes to load
const LoadTime = 10 * time.Millisecond

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// NewEngine returns an engine with the models, which can transcribe,
// translate and diarize
func NewEngine(name string, ids ...string) *Engine {
	e := &Engine{name: name}
	for _, id := range ids {
		e.models = append(e.models, schema.Model{
			Id:           id,
			Capabilities: []schema.Capability{schema.CapabilityTranscribe, schema.CapabilityTranslate, schema.CapabilityDiarize},
		})
	}
	return e
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// SetCapabilities sets what a model can do
func (e *Engine) SetCapabilities(id string, capabilities ...schema.Capability) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range e.models {
		if e.models[i].Id == id {
			e.models[i].Capabilities = capabilities
		}
	}
}

// SetLanguages sets the languages a model supports
func (e *Engine) SetLanguages(id string, languages ...string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range e.models {
		if e.models[i].Id == id {
			e.models[i].Languages = languages
		}
	}
}

// SetVoices sets a model's own voices, in its catalog
func (e *Engine) SetVoices(id string, voices ...string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range e.models {
		if e.models[i].Id == id {
			e.models[i].Voices = voices
		}
	}
}

// SetFiles sets where a model's files are pulled from
func (e *Engine) SetFiles(id string, files ...schema.ModelFile) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range e.models {
		if e.models[i].Id == id {
			e.models[i].Files = files
		}
	}
}

// Loads returns how many times a model has been loaded
func (e *Engine) Loads() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.loads
}

// Closes returns how many times a model has been closed
func (e *Engine) Closes() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.closes
}

// Requests returns the requests the models have transcribed or translated
func (e *Engine) Requests() []any {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.reqs)
}

// Name returns the engine's name
func (e *Engine) Name() string {
	return e.name
}

// Catalog returns the engine's models
func (e *Engine) Catalog(ctx context.Context) ([]schema.Model, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	models := make([]schema.Model, len(e.models))
	for i, model := range e.models {
		model.OwnedBy = e.name
		model.Capabilities = slices.Clone(model.Capabilities)
		model.Files = slices.Clone(model.Files)
		model.Voices = slices.Clone(model.Voices)
		models[i] = model
	}
	return models, nil
}

// Load returns a model, after LoadTime
func (e *Engine) Load(ctx context.Context, model *schema.Model) (gowhisper.Instance, error) {
	e.mu.Lock()
	e.loads++
	e.mu.Unlock()
	time.Sleep(LoadTime)
	switch model.Id {
	case ModelFail:
		return nil, errors.New("can't load")
	case ModelTranscriber:
		return &transcriber{engine: e}, nil
	case ModelSilent:
		return &transcriber{engine: e, silent: true}, nil
	case ModelNone:
		return &none{engine: e}, nil
	case ModelSpeaker:
		return &speaker{engine: e}, nil
	default:
		return &translator{transcriber{engine: e}}, nil
	}
}

func (n *none) Close() error {
	return n.engine.close()
}

func (t *transcriber) Close() error {
	return t.engine.close()
}

// Transcribe returns a segment for each line read
func (t *transcriber) Transcribe(ctx context.Context, r io.Reader, req schema.TranscribeRequest, fn gowhisper.SegmentFn) error {
	t.engine.request(req)
	language := "en" // as detected
	if req.Language != nil && *req.Language != "" && !strings.EqualFold(*req.Language, "auto") {
		language = *req.Language
	}
	if t.silent {
		language = ""
	}
	return lines(ctx, r, language, strings.TrimSpace, partial(req.TranslateRequest), fn)
}

func (s *speaker) Close() error {
	return s.engine.close()
}

// Voices returns the speaker's own voices
func (s *speaker) Voices() []string {
	return strings.Split(SpeakerVoices, ",")
}

// Speak writes SpeakerSamples samples of SpeakerSample for each word of
// the text, until the word SpeakerFail, as signed 16-bit little-endian,
// after a WAV header for WAV, calling fn before each write. It doesn't
// encode, so other formats are written as PCM.
func (s *speaker) Speak(ctx context.Context, w io.Writer, req schema.SpeakRequest, fn gowhisper.ProgressFn) (schema.SpeakResult, error) {
	s.engine.request(req)
	if w == nil {
		w = io.Discard
	}
	result := schema.SpeakResult{SampleRate: SpeakerSampleRate, Channels: 1}
	sample := binary.LittleEndian.AppendUint16(nil, uint16(int16(math.Round(SpeakerSample*math.MaxInt16))))
	for i, word := range strings.Fields(req.Text) {
		if err := ctx.Err(); err != nil {
			return result, err
		} else if word == SpeakerFail {
			return result, errors.New("can't speak")
		}
		result.Samples += SpeakerSamples
		if fn != nil {
			if err := fn(result); err != nil {
				return result, err
			}
		}
		var data []byte
		if i == 0 && (req.Format == "" || req.Format == schema.FormatWAV) {
			data = wavHeader(SpeakerSampleRate)
		}
		data = append(data, bytes.Repeat(sample, SpeakerSamples)...)
		if _, err := w.Write(data); err != nil {
			return result, err
		}
	}
	result.Duration = float64(result.Samples) / SpeakerSampleRate
	return result, nil
}

// Translate returns a segment for each line read, in upper case
func (t *translator) Translate(ctx context.Context, r io.Reader, req schema.TranslateRequest, fn gowhisper.SegmentFn) error {
	t.engine.request(req)
	return lines(ctx, r, "en", strings.ToUpper, partial(req), fn)
}

// partial returns whether a request has partial text, as its audio is live
func partial(req schema.TranslateRequest) bool {
	return req.Live
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

func (e *Engine) close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.closes++
	return nil
}

func (e *Engine) request(req any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.reqs = append(e.reqs, req)
}

// lines calls fn with a segment for each line read, one second long, whose
// text is with a leading space, like whisper.cpp's, in a language, after a
// partial segment of the line's text, when partial is true
func lines(ctx context.Context, r io.Reader, language string, text func(string) string, partial bool, fn gowhisper.SegmentFn) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	// A WAV header, of live audio, is skipped, as a decoder skips it
	if len(data) >= 44 && string(data[:4]) == "RIFF" {
		data = data[44:]
	}
	for n, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if err := ctx.Err(); err != nil {
			return err
		}
		segment := schema.Segment{
			Id:       int32(n),
			Start:    schema.Timestamp(time.Duration(n) * time.Second),
			End:      schema.Timestamp(time.Duration(n+1) * time.Second),
			Text:     " " + text(strings.TrimSpace(line)),
			Language: language,
		}
		if partial {
			p := segment
			p.Partial = true
			if err := fn(&p); err != nil {
				return err
			}
		}
		if err := fn(&segment); err != nil {
			return err
		}
	}
	return nil
}

// wavHeader returns the header of a WAV of mono 16-bit samples, whose sizes
// are the most they can be, as the engines' is
func wavHeader(sampleRate uint32) []byte {
	header := append([]byte("RIFF"), 0xFF, 0xFF, 0xFF, 0xFF)
	header = append(header, "WAVEfmt "...)
	header = binary.LittleEndian.AppendUint32(header, 16)
	header = binary.LittleEndian.AppendUint16(header, 1) // PCM
	header = binary.LittleEndian.AppendUint16(header, 1)
	header = binary.LittleEndian.AppendUint32(header, sampleRate)
	header = binary.LittleEndian.AppendUint32(header, sampleRate*2)
	header = binary.LittleEndian.AppendUint16(header, 2)
	header = binary.LittleEndian.AppendUint16(header, 16)
	header = append(header, "data"...)
	return append(header, 0xFF, 0xFF, 0xFF, 0xFF)
}
