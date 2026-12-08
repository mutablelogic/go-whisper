// Package parakeet binds whisper.cpp's port of NVIDIA's Parakeet TDT speech
// recognition models. Times are in centiseconds (10 ms mel frames), as in
// the whisper package.
package parakeet

import (
	"errors"
	"fmt"
	"unsafe"

	// Packages
	ggml "github.com/mutablelogic/go-whisper/sys/ggml"
)

///////////////////////////////////////////////////////////////////////////////
// CGO

/*
#cgo pkg-config: parakeet
#include <parakeet.h>
#include <stdlib.h>
*/
import "C"

///////////////////////////////////////////////////////////////////////////////
// TYPES

type (
	Context   C.struct_parakeet_context
	TokenData C.struct_parakeet_token_data
)

// Token is a decoded subword, with its timing
type Token struct {
	Id        int32   `json:"id"`
	Text      string  `json:"text"`
	P         float32 `json:"p"`
	T0        int64   `json:"t0"`
	T1        int64   `json:"t1"`
	WordStart bool    `json:"word_start,omitempty"`
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	SampleRate = C.PARAKEET_SAMPLE_RATE
)

var (
	ErrBadParameter        = errors.New("invalid parameter")
	ErrTranscriptionFailed = errors.New("parakeet_full failed")
)

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// Version returns the parakeet library version
func Version() string {
	return C.GoString(C.parakeet_version())
}

// Create a new context with path to model and context parameters. Returns nil on error.
func Parakeet_init_from_file_with_params(path string, params ContextParams) *Context {
	ggml.LoadBackends()
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	return (*Context)(C.parakeet_init_from_file_with_params(cPath, (C.struct_parakeet_context_params)(params)))
}

// Create a new context with model data and context parameters. Returns nil on error.
func Parakeet_init_from_buffer_with_params(data []byte, params ContextParams) *Context {
	if len(data) == 0 {
		return nil
	}
	ggml.LoadBackends()
	return (*Context)(C.parakeet_init_from_buffer_with_params(unsafe.Pointer(&data[0]), C.size_t(len(data)), (C.struct_parakeet_context_params)(params)))
}

// Free the context, and any callbacks set for it
func Parakeet_free(ctx *Context) {
	if ctx == nil {
		return
	}
	unregister(unsafe.Pointer(ctx))
	C.parakeet_free((*C.struct_parakeet_context)(ctx))
}

// Run the entire model: PCM -> log mel spectrogram -> encoder -> decoder -> text.
// Samples are mono at SampleRate. Not thread safe for the same context. The
// results replace those of the last call.
func Parakeet_full(ctx *Context, params FullParams, samples []float32) error {
	if ctx == nil || len(samples) == 0 {
		return ErrBadParameter
	}
	if ret := C.parakeet_full((*C.struct_parakeet_context)(ctx), (C.struct_parakeet_full_params)(params), (*C.float)(&samples[0]), C.int(len(samples))); ret != 0 {
		return fmt.Errorf("%w: %d", ErrTranscriptionFailed, int(ret))
	}
	return nil
}

///////////////////////////////////////////////////////////////////////////////
// MODEL

// Size of the vocabulary, without the blank token
func (ctx *Context) NumVocab() int {
	return int(C.parakeet_n_vocab((*C.struct_parakeet_context)(ctx)))
}

// Audio context size, in encoder frames
func (ctx *Context) NumAudioCtx() int {
	return int(C.parakeet_n_audio_ctx((*C.struct_parakeet_context)(ctx)))
}

// Number of mel bins the model expects
func (ctx *Context) NumMels() int {
	return int(C.parakeet_model_n_mels((*C.struct_parakeet_context)(ctx)))
}

// Token id to its subword piece
func (ctx *Context) TokenStr(id int32) string {
	return C.GoString(C.parakeet_token_to_str((*C.struct_parakeet_context)(ctx), C.parakeet_token(id)))
}

// The blank token, which the model emits when there's no new subword
func (ctx *Context) TokenBlank() int32 {
	return int32(C.parakeet_token_blank((*C.struct_parakeet_context)(ctx)))
}

///////////////////////////////////////////////////////////////////////////////
// RESULTS

// Number of segments from the last call to Parakeet_full
func (ctx *Context) NumSegments() int {
	return int(C.parakeet_full_n_segments((*C.struct_parakeet_context)(ctx)))
}

// Segment start time
func (ctx *Context) SegmentT0(n int) int64 {
	return int64(C.parakeet_full_get_segment_t0((*C.struct_parakeet_context)(ctx), C.int(n)))
}

// Segment end time
func (ctx *Context) SegmentT1(n int) int64 {
	return int64(C.parakeet_full_get_segment_t1((*C.struct_parakeet_context)(ctx), C.int(n)))
}

// Segment text
func (ctx *Context) SegmentText(n int) string {
	return C.GoString(C.parakeet_full_get_segment_text((*C.struct_parakeet_context)(ctx), C.int(n)))
}

// Number of tokens in a segment
func (ctx *Context) SegmentNumTokens(n int) int {
	return int(C.parakeet_full_n_tokens((*C.struct_parakeet_context)(ctx), C.int(n)))
}

// Token data for token i of segment n
func (ctx *Context) SegmentTokenData(n, i int) TokenData {
	return TokenData(C.parakeet_full_get_token_data((*C.struct_parakeet_context)(ctx), C.int(n), C.int(i)))
}

// Tokens of segment n, with their text and timing
func (ctx *Context) SegmentTokens(n int) []Token {
	c := (*C.struct_parakeet_context)(ctx)
	count := ctx.SegmentNumTokens(n)
	result := make([]Token, 0, count)
	for i := 0; i < count; i++ {
		data := ctx.SegmentTokenData(n, i)
		result = append(result, Token{
			Id:        int32(data.id),
			Text:      C.GoString(C.parakeet_full_get_token_text(c, C.int(n), C.int(i))),
			P:         float32(data.p),
			T0:        int64(data.t0),
			T1:        int64(data.t1),
			WordStart: bool(data.is_word_start),
		})
	}
	return result
}

///////////////////////////////////////////////////////////////////////////////
// TOKEN DATA

func (t TokenData) Id() int32         { return int32(t.id) }
func (t TokenData) P() float32        { return float32(t.p) }
func (t TokenData) PLog() float32     { return float32(t.plog) }
func (t TokenData) T0() int64         { return int64(t.t0) }
func (t TokenData) T1() int64         { return int64(t.t1) }
func (t TokenData) Frame() int        { return int(t.frame_index) }
func (t TokenData) Duration() int     { return int(t.duration_value) }
func (t TokenData) IsWordStart() bool { return bool(t.is_word_start) }
