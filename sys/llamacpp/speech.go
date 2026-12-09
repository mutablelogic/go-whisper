package llamacpp

/*
#include "speech.h"
#include <stdlib.h>
#include <stdint.h>
*/
import "C"

import (
	"context"
	"math"
	"os"
	"runtime"
	"runtime/cgo"
	"unsafe"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Speech generates audio from text with a text model (the backbone) and its
// mmproj, which holds the audio pipeline, vocoder and any predefined voices.
// llama.cpp's audio generation API is experimental, and may change between
// llama.cpp versions.
type Speech struct {
	handle unsafe.Pointer
	model  *Model // Keep reference to prevent GC
}

// SpeechParams configures the audio pipeline
type SpeechParams struct {
	UseGPU   bool  // Run the audio pipeline on the GPU
	NThreads int32 // Threads for the audio pipeline (0 = default)
}

// SpeechInfo describes the model's audio output
type SpeechInfo struct {
	Type       string   `json:"type"`                  // Pipeline, such as "soprano" or "qwen3-tts"
	SampleRate int      `json:"sample_rate"`           // Output sample rate in Hz
	Channels   int      `json:"channels"`              // Output channels, interleaved
	Variant    string   `json:"variant,omitempty"`     // Weight variant
	Voices     []string `json:"voices,omitempty"`      // Predefined voices; the first is the default
	SpeakerRef bool     `json:"speaker_ref,omitempty"` // Clones a voice from a speaker reference
	Template   bool     `json:"template,omitempty"`    // Renders text with the model's tts template (see Prompt)
}

// Voice is a predefined voice, or a speaker reference to clone
type Voice struct {
	handle unsafe.Pointer
	name   string // predefined voice name, empty for a speaker reference
}

// SpeakParams configures one generation. Options a model doesn't support
// must be left at their defaults, or Speak returns an error.
type SpeakParams struct {
	Lang        string  // Language, such as "en" (empty = model default)
	Speaker     *Voice  // Voice or speaker reference (nil = the model's first voice, if it has any)
	Voice       string  // Voice for the tts template, such as LFM3-Audio's "male" (empty = Speaker's name, or the model's default)
	SpeakerText string  // Transcript of the speaker reference, for models which use it
	TopK        int32   // Audio frame sampling
	TopP        float32 // Audio frame sampling
	Temp        float32 // Audio frame temperature (< 0 = model default, 0 = greedy)
	Seed        uint32  // math.MaxUint32 = random
	Speed       float32 // Speaking speed (1.0 = the model's pace)
	Loudness    float32 // Target loudness in LUFS, < 0 (0 = the model's)
	CFGScale    float32 // Classifier-free guidance (0 = the model's)
	FlowSteps   int32   // Flow-matching solver steps (0 = the model's)
	MaxFrames   int32   // Frame limit (0 = the model's)
	Stream      bool    // Deliver audio as it is generated, for models which can (Soprano can't)
}

// SpeakFn receives float32 PCM, channels interleaved. Return an error to stop.
type SpeakFn func(samples []float32, sampleRate int) error

// speakCallback is the state of one Speak call, for the C++ callback
type speakCallback struct {
	ctx context.Context
	fn  SpeakFn
	err error
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

var (
	ErrNoSpeech = ErrInvalidArgument.With(noSpeech)
)

// noSpeech is the C code's error when the mmproj has no audio generation
const noSpeech = "the model does not generate audio"

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// DefaultSpeechParams runs the audio pipeline on the GPU
func DefaultSpeechParams() SpeechParams {
	return SpeechParams{UseGPU: true}
}

// DefaultSpeakParams leaves every option to the model
func DefaultSpeakParams() SpeakParams {
	return SpeakParams{
		TopK:  50,
		TopP:  1.0,
		Temp:  -1,
		Seed:  math.MaxUint32,
		Speed: 1.0,
	}
}

// SpeechSamplerParams are llama-tts's defaults for sampling the backbone's tokens
func SpeechSamplerParams() SamplerParams {
	return SamplerParams{
		Temperature:   0.8,
		TopK:          40,
		TopP:          0.95,
		MinP:          0.05,
		RepeatPenalty: 1.05,
		RepeatLastN:   -1, // the model's training context
	}
}

// NewSpeech loads the mmproj for the model. Returns ErrNoSpeech if the
// mmproj has no audio generation.
func NewSpeech(model *Model, mmprojPath string, params SpeechParams) (*Speech, error) {
	defer pin()()
	defer runtime.KeepAlive(model)
	if model == nil || model.handle == nil {
		return nil, ErrInvalidModel
	}
	cPath := C.CString(mmprojPath)
	defer C.free(unsafe.Pointer(cPath))
	handle := C.llama_go_speech_init(model.handle, cPath, C.llama_go_speech_params{
		use_gpu:   C.bool(params.UseGPU),
		n_threads: C.int32_t(params.NThreads),
	})
	if handle == nil {
		err := getLastError()
		if err.Error() == ErrInternal.With(noSpeech).Error() {
			return nil, ErrNoSpeech
		}
		return nil, err
	}
	return &Speech{handle: handle, model: model}, nil
}

// Close releases the audio pipeline. Voices from it must be closed first.
func (s *Speech) Close() error {
	if s.handle != nil {
		C.llama_go_speech_free(s.handle)
		s.handle = nil
	}
	return nil
}

///////////////////////////////////////////////////////////////////////////////
// INFO

// Info describes the model's audio output and voices
func (s *Speech) Info() SpeechInfo {
	defer runtime.KeepAlive(s)
	if s.handle == nil {
		return SpeechInfo{}
	}
	cInfo := C.llama_go_speech_get_info(s.handle, s.model.handle)
	info := SpeechInfo{
		Type:       C.GoString(C.llama_go_speech_type_name(cInfo._type)),
		SampleRate: int(cInfo.sample_rate),
		Channels:   int(cInfo.n_channels),
		SpeakerRef: bool(cInfo.speaker_ref),
		Template:   bool(cInfo.tts_template),
	}
	if cInfo.variant != nil {
		info.Variant = C.GoString(cInfo.variant)
	}
	for i := 0; i < int(cInfo.n_voices); i++ {
		name := C.llama_go_speech_voice_name(s.handle, C.int32_t(i))
		if name == nil {
			break
		}
		info.Voices = append(info.Voices, C.GoString(name))
	}
	return info
}

///////////////////////////////////////////////////////////////////////////////
// VOICES

// Voice returns a predefined voice by name (see SpeechInfo.Voices)
func (s *Speech) Voice(name string) (*Voice, error) {
	defer pin()()
	defer runtime.KeepAlive(s)
	if s.handle == nil {
		return nil, ErrInvalidContext
	}
	cName := C.CString(name)
	defer C.free(unsafe.Pointer(cName))
	handle := C.llama_go_speech_voice(s.handle, cName)
	if handle == nil {
		return nil, getLastError()
	}
	return &Voice{handle: handle, name: name}, nil
}

// Name of a predefined voice, empty for a speaker reference
func (v *Voice) Name() string {
	if v == nil {
		return ""
	}
	return v.name
}

// SpeakerFromAudio returns a speaker reference to clone, from the contents
// of an audio file (WAV, MP3 or FLAC). Models which clone voices work best
// with a clip of a few seconds to 30 seconds.
func (s *Speech) SpeakerFromAudio(data []byte) (*Voice, error) {
	defer pin()()
	defer runtime.KeepAlive(s)
	if s.handle == nil {
		return nil, ErrInvalidContext
	}
	if len(data) == 0 {
		return nil, ErrInvalidArgument
	}
	handle := C.llama_go_speech_voice_from_buf(s.handle, (*C.uchar)(unsafe.Pointer(&data[0])), C.size_t(len(data)))
	if handle == nil {
		// The audio can't be decoded, or isn't audio
		return nil, lastError(ErrInvalidArgument)
	}
	return &Voice{handle: handle}, nil
}

// SpeakerFromFile reads a speaker reference from an audio file
func (s *Speech) SpeakerFromFile(path string) (*Voice, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return s.SpeakerFromAudio(data)
}

// Prompt returns what the model is given for text: its tts template
// rendered when it has one (for Kokoro and tiny-voca, phonemes; numbers are
// spelled out), or the text. lang and voice may be empty for the defaults.
func (s *Speech) Prompt(text, lang, voice string) (string, error) {
	defer pin()()
	defer runtime.KeepAlive(s)
	if s.handle == nil {
		return "", ErrInvalidContext
	}
	cText := C.CString(text)
	defer C.free(unsafe.Pointer(cText))
	cLang := C.CString(lang)
	defer C.free(unsafe.Pointer(cLang))
	cVoice := C.CString(voice)
	defer C.free(unsafe.Pointer(cVoice))
	cPrompt := C.llama_go_speech_prompt(s.handle, cText, cLang, cVoice)
	if cPrompt == nil {
		return "", getLastError()
	}
	defer C.free(unsafe.Pointer(cPrompt))
	return C.GoString(cPrompt), nil
}

// Close releases the voice
func (v *Voice) Close() error {
	if v != nil && v.handle != nil {
		C.llama_go_speech_voice_free(v.handle)
		v.handle = nil
	}
	return nil
}

///////////////////////////////////////////////////////////////////////////////
// GENERATE

// Speak generates speech for text, calling fn with the audio: once at the
// end, or as it is generated when params.Stream is set. lctx must be a
// context for the speech's model; its memory is cleared, and embeddings are
// turned on. sampler samples the backbone's tokens (see SpeechSamplerParams).
// Returns the number of frames generated, which is 0 for models which aren't
// autoregressive (Kokoro, tiny-voca). Not safe for concurrent use of the same
// context.
func (s *Speech) Speak(ctx context.Context, lctx *Context, sampler *Sampler, text string, params SpeakParams, fn SpeakFn) (int, error) {
	defer pin()()
	if s.handle == nil || lctx == nil || lctx.handle == nil || sampler == nil || sampler.handle == nil {
		return 0, ErrInvalidContext
	}
	if text == "" || fn == nil {
		return 0, ErrInvalidArgument
	}
	if params.Speaker != nil && params.Speaker.handle == nil {
		return 0, ErrInvalidArgument
	}

	cText := C.CString(text)
	defer C.free(unsafe.Pointer(cText))
	cLang := C.CString(params.Lang)
	defer C.free(unsafe.Pointer(cLang))
	cSpeakerText := C.CString(params.SpeakerText)
	defer C.free(unsafe.Pointer(cSpeakerText))

	cb := &speakCallback{ctx: ctx, fn: fn}
	h := cgo.NewHandle(cb)
	defer h.Delete()

	// The template voice is Voice, else the predefined Speaker's name
	var speaker unsafe.Pointer
	voice := params.Voice
	if params.Speaker != nil {
		speaker = params.Speaker.handle
		if voice == "" {
			voice = params.Speaker.name
		}
	}
	cVoice := C.CString(voice)
	defer C.free(unsafe.Pointer(cVoice))
	var frames C.int32_t
	lctx.forget() // generation clears the memory
	ret := C.llama_go_speech_generate(s.handle, lctx.handle, sampler.handle, C.llama_go_speech_gen_params{
		text:         cText,
		lang:         cLang,
		voice:        cVoice,
		speaker:      speaker,
		speaker_text: cSpeakerText,
		top_k:        C.int32_t(params.TopK),
		top_p:        C.float(params.TopP),
		temp:         C.float(params.Temp),
		seed:         C.uint32_t(params.Seed),
		speed:        C.float(params.Speed),
		loudness:     C.float(params.Loudness),
		cfg_scale:    C.float(params.CFGScale),
		flow_steps:   C.int32_t(params.FlowSteps),
		max_frames:   C.int32_t(params.MaxFrames),
		stream:       C.bool(params.Stream),
		callback:     C.uintptr_t(h),
	}, &frames)

	// The native call used these handles; keep their finalizers from running until now
	runtime.KeepAlive(s)
	runtime.KeepAlive(lctx)
	runtime.KeepAlive(sampler)
	runtime.KeepAlive(params.Speaker)

	switch {
	case ret == 0:
		return int(frames), nil
	case ret == 1 && cb.err != nil:
		return int(frames), cb.err
	default:
		return int(frames), getLastError()
	}
}

///////////////////////////////////////////////////////////////////////////////
// C++ CALLBACK BRIDGE

//export goSpeechAudio
func goSpeechAudio(handle C.uintptr_t, data *C.float, n C.size_t, sampleRate C.int32_t) C.bool {
	cb, ok := cgo.Handle(handle).Value().(*speakCallback)
	if !ok {
		return C.bool(false)
	}
	if cb.ctx != nil {
		if err := cb.ctx.Err(); err != nil {
			cb.err = err
			return C.bool(false)
		}
	}
	if n == 0 || data == nil {
		return C.bool(true)
	}
	// Copy out of the pipeline's buffer, which is reused on the next call
	samples := make([]float32, int(n))
	copy(samples, unsafe.Slice((*float32)(unsafe.Pointer(data)), int(n)))
	if err := cb.fn(samples, int(sampleRate)); err != nil {
		cb.err = err
		return C.bool(false)
	}
	return C.bool(true)
}
