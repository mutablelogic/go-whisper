package parakeet

import (
	"fmt"
	"unsafe"
)

///////////////////////////////////////////////////////////////////////////////
// CGO

/*
#cgo pkg-config: parakeet
#include <parakeet.h>
*/
import "C"

///////////////////////////////////////////////////////////////////////////////
// TYPES

// State is the state of a run of the model, so runs with their own states
// use the same context at the same time
type State C.struct_parakeet_state

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// Create a state for the context. Returns nil on error.
func Parakeet_init_state(ctx *Context) *State {
	if ctx == nil {
		return nil
	}
	return (*State)(C.parakeet_init_state((*C.struct_parakeet_context)(ctx)))
}

// Free the state, and any callbacks set for it
func Parakeet_free_state(state *State) {
	if state == nil {
		return
	}
	unregister(unsafe.Pointer(state))
	C.parakeet_free_state((*C.struct_parakeet_state)(state))
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC FUNCTIONS

// Run the entire model with the state, whose results replace those of its
// last run. Runs with other states can use the context at the same time.
func Parakeet_full_with_state(ctx *Context, state *State, params FullParams, samples []float32) error {
	if ctx == nil || state == nil || len(samples) == 0 {
		return ErrBadParameter
	}
	if ret := C.parakeet_full_with_state((*C.struct_parakeet_context)(ctx), (*C.struct_parakeet_state)(state), (C.struct_parakeet_full_params)(params), (*C.float)(&samples[0]), C.int(len(samples))); ret != 0 {
		return fmt.Errorf("%w: %d", ErrTranscriptionFailed, int(ret))
	}
	return nil
}

///////////////////////////////////////////////////////////////////////////////
// RESULTS

// Number of segments from the state's last run
func (state *State) NumSegments() int {
	return int(C.parakeet_full_n_segments_from_state((*C.struct_parakeet_state)(state)))
}

// Segment start time
func (state *State) SegmentT0(n int) int64 {
	return int64(C.parakeet_full_get_segment_t0_from_state((*C.struct_parakeet_state)(state), C.int(n)))
}

// Segment end time
func (state *State) SegmentT1(n int) int64 {
	return int64(C.parakeet_full_get_segment_t1_from_state((*C.struct_parakeet_state)(state), C.int(n)))
}

// Segment text
func (state *State) SegmentText(n int) string {
	return C.GoString(C.parakeet_full_get_segment_text_from_state((*C.struct_parakeet_state)(state), C.int(n)))
}

// Number of tokens in a segment
func (state *State) SegmentNumTokens(n int) int {
	return int(C.parakeet_full_n_tokens_from_state((*C.struct_parakeet_state)(state), C.int(n)))
}

// Token data for token i of segment n
func (state *State) SegmentTokenData(n, i int) TokenData {
	return TokenData(C.parakeet_full_get_token_data_from_state((*C.struct_parakeet_state)(state), C.int(n), C.int(i)))
}

// Tokens of segment n, with their text, from the context's vocabulary, and
// timing
func (state *State) SegmentTokens(ctx *Context, n int) []Token {
	s := (*C.struct_parakeet_state)(state)
	count := state.SegmentNumTokens(n)
	result := make([]Token, 0, count)
	for i := 0; i < count; i++ {
		data := state.SegmentTokenData(n, i)
		result = append(result, Token{
			Id:        int32(data.id),
			Text:      C.GoString(C.parakeet_full_get_token_text_from_state((*C.struct_parakeet_context)(ctx), s, C.int(n), C.int(i))),
			P:         float32(data.p),
			T0:        int64(data.t0),
			T1:        int64(data.t1),
			WordStart: bool(data.is_word_start),
		})
	}
	return result
}
