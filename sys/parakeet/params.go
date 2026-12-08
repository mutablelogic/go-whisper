package parakeet

import (
	"encoding/json"
	"unsafe"
)

///////////////////////////////////////////////////////////////////////////////
// CGO

/*
#cgo pkg-config: parakeet
#include <parakeet.h>
#include <stdbool.h>

extern void parakeetSegmentCb(struct parakeet_context * ctx, struct parakeet_state * state, int n_new, void * user_data);
extern void parakeetTokenCb(struct parakeet_context * ctx, struct parakeet_state * state, parakeet_token_data * token_data, void * user_data);
extern void parakeetProgressCb(struct parakeet_context * ctx, struct parakeet_state * state, int progress, void * user_data);
extern bool parakeetAbortCb(void * user_data);

static void parakeet_set_segment_cb(struct parakeet_full_params * p, void * user_data) {
	p->new_segment_callback = user_data ? parakeetSegmentCb : NULL;
	p->new_segment_callback_user_data = user_data;
}

static void parakeet_set_token_cb(struct parakeet_full_params * p, void * user_data) {
	p->new_token_callback = user_data ? (parakeet_new_token_callback)parakeetTokenCb : NULL;
	p->new_token_callback_user_data = user_data;
}

static void parakeet_set_progress_cb(struct parakeet_full_params * p, void * user_data) {
	p->progress_callback = user_data ? parakeetProgressCb : NULL;
	p->progress_callback_user_data = user_data;
}

static void parakeet_set_abort_cb(struct parakeet_full_params * p, void * user_data) {
	p->abort_callback = user_data ? parakeetAbortCb : NULL;
	p->abort_callback_user_data = user_data;
}
*/
import "C"

///////////////////////////////////////////////////////////////////////////////
// TYPES

type (
	ContextParams C.struct_parakeet_context_params
	FullParams    C.struct_parakeet_full_params
)

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// Default context parameters: GPU on, device 0
func DefaultContextParams() ContextParams {
	return ContextParams(C.parakeet_context_default_params())
}

// Default parameters for Parakeet_full, with greedy decoding, which is the
// only strategy parakeet has
func DefaultFullParams() FullParams {
	return FullParams(C.parakeet_full_default_params(C.PARAKEET_SAMPLING_GREEDY))
}

///////////////////////////////////////////////////////////////////////////////
// CONTEXT PARAMS

func (p *ContextParams) UseGpu() bool       { return bool(p.use_gpu) }
func (p *ContextParams) SetUseGpu(v bool)   { p.use_gpu = C.bool(v) }
func (p *ContextParams) GpuDevice() int     { return int(p.gpu_device) }
func (p *ContextParams) SetGpuDevice(v int) { p.gpu_device = C.int(v) }

func (p ContextParams) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		UseGpu    bool `json:"use_gpu"`
		GpuDevice int  `json:"gpu_device"`
	}{bool(p.use_gpu), int(p.gpu_device)})
}

func (p ContextParams) String() string {
	return stringify(p)
}

///////////////////////////////////////////////////////////////////////////////
// FULL PARAMS

func (p *FullParams) NumThreads() int     { return int(p.n_threads) }
func (p *FullParams) SetNumThreads(v int) { p.n_threads = C.int(v) }
func (p *FullParams) OffsetMS() int       { return int(p.offset_ms) }
func (p *FullParams) SetOffsetMS(v int)   { p.offset_ms = C.int(v) }
func (p *FullParams) DurationMS() int     { return int(p.duration_ms) }
func (p *FullParams) SetDurationMS(v int) { p.duration_ms = C.int(v) }
func (p *FullParams) NoContext() bool     { return bool(p.no_context) }
func (p *FullParams) SetNoContext(v bool) { p.no_context = C.bool(v) }
func (p *FullParams) AudioCtx() int       { return int(p.audio_ctx) }
func (p *FullParams) SetAudioCtx(v int)   { p.audio_ctx = C.int(v) }

// Call fn with the number of new segments, as each is decoded. Set nil to remove.
func (p *FullParams) SetSegmentCallback(ctx *Context, fn func(n int)) {
	p.setSegmentCallback(unsafe.Pointer(ctx), fn)
}

// Call fn with each token as it is decoded. Set nil to remove.
func (p *FullParams) SetTokenCallback(ctx *Context, fn func(TokenData)) {
	p.setTokenCallback(unsafe.Pointer(ctx), fn)
}

// Call fn with progress, 0 to 100. Set nil to remove.
func (p *FullParams) SetProgressCallback(ctx *Context, fn func(progress int)) {
	p.setProgressCallback(unsafe.Pointer(ctx), fn)
}

// Call fn during computation; return true to abort. Set nil to remove.
func (p *FullParams) SetAbortCallback(ctx *Context, fn func() bool) {
	p.setAbortCallback(unsafe.Pointer(ctx), fn)
}

// The same, for a run with a state, so runs with other states have their
// own callbacks. They're removed when the state is freed.
func (p *FullParams) SetStateSegmentCallback(state *State, fn func(n int)) {
	p.setSegmentCallback(unsafe.Pointer(state), fn)
}

func (p *FullParams) SetStateTokenCallback(state *State, fn func(TokenData)) {
	p.setTokenCallback(unsafe.Pointer(state), fn)
}

func (p *FullParams) SetStateProgressCallback(state *State, fn func(progress int)) {
	p.setProgressCallback(unsafe.Pointer(state), fn)
}

func (p *FullParams) SetStateAbortCallback(state *State, fn func() bool) {
	p.setAbortCallback(unsafe.Pointer(state), fn)
}

func (p *FullParams) setSegmentCallback(key unsafe.Pointer, fn func(n int)) {
	C.parakeet_set_segment_cb((*C.struct_parakeet_full_params)(p), register(key, func(c *callbacks) { c.segment = fn }, fn == nil))
}

func (p *FullParams) setTokenCallback(key unsafe.Pointer, fn func(TokenData)) {
	C.parakeet_set_token_cb((*C.struct_parakeet_full_params)(p), register(key, func(c *callbacks) { c.token = fn }, fn == nil))
}

func (p *FullParams) setProgressCallback(key unsafe.Pointer, fn func(progress int)) {
	C.parakeet_set_progress_cb((*C.struct_parakeet_full_params)(p), register(key, func(c *callbacks) { c.progress = fn }, fn == nil))
}

func (p *FullParams) setAbortCallback(key unsafe.Pointer, fn func() bool) {
	C.parakeet_set_abort_cb((*C.struct_parakeet_full_params)(p), register(key, func(c *callbacks) { c.abort = fn }, fn == nil))
}

func (p FullParams) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		NumThreads int  `json:"n_threads"`
		OffsetMS   int  `json:"offset_ms,omitempty"`
		DurationMS int  `json:"duration_ms,omitempty"`
		NoContext  bool `json:"no_context,omitempty"`
		AudioCtx   int  `json:"audio_ctx,omitempty"`
	}{int(p.n_threads), int(p.offset_ms), int(p.duration_ms), bool(p.no_context), int(p.audio_ctx)})
}

func (p FullParams) String() string {
	return stringify(p)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

func stringify(v any) string {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err.Error()
	}
	return string(data)
}
