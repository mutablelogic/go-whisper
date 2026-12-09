package llamacpp

/*
#include "context.h"
#include <stdlib.h>
*/
import "C"
import (
	"runtime"
	"unsafe"
)

///////////////////////////////////////////////////////////////////////////////
// GGML TYPES FOR KV CACHE QUANTIZATION

// GGMLType represents the data type for KV cache quantization
type GGMLType int32

const (
	GGMLTypeF32  GGMLType = 0  // 32-bit float (highest precision, most memory)
	GGMLTypeF16  GGMLType = 1  // 16-bit float (default, good balance)
	GGMLTypeQ4_0 GGMLType = 2  // 4-bit quantization
	GGMLTypeQ4_1 GGMLType = 3  // 4-bit quantization with offset
	GGMLTypeQ5_0 GGMLType = 6  // 5-bit quantization
	GGMLTypeQ5_1 GGMLType = 7  // 5-bit quantization with offset
	GGMLTypeQ8_0 GGMLType = 8  // 8-bit quantization (good quality, saves memory)
	GGMLTypeQ8_1 GGMLType = 9  // 8-bit quantization with offset
	GGMLTypeBF16 GGMLType = 30 // Brain float 16
)

// String returns the name of the GGML type
func (t GGMLType) String() string {
	name := C.llama_go_ggml_type_name(C.int32_t(t))
	if name == nil {
		return "unknown"
	}
	return C.GoString(name)
}

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Token represents a single token ID
type Token = int32

// Context represents an inference context for a model
type Context struct {
	handle unsafe.Pointer
	model  *Model   // Keep reference to prevent GC
	typeK  GGMLType // KV cache K type (for reference)
	typeV  GGMLType // KV cache V type (for reference)

	// The tokens CompleteNative left in sequence 0, for prefix caching.
	// Anything else which changes the memory forgets them
	cached []Token
}

// forget the cached tokens, when the memory changes other than by a completion
func (ctx *Context) forget() {
	if ctx != nil {
		ctx.cached = nil
	}
}

// AttentionType specifies the attention pattern for embeddings
type AttentionType int32

const (
	AttentionUnspecified AttentionType = -1 // Auto-detect from model
	AttentionCausal      AttentionType = 0  // Causal/autoregressive (GPT-style)
	AttentionNonCausal   AttentionType = 1  // Non-causal/bidirectional (BERT-style)
)

// FlashAttnType specifies flash attention mode
type FlashAttnType int32

const (
	FlashAttnAuto     FlashAttnType = -1 // Auto-detect (recommended for embedding models)
	FlashAttnDisabled FlashAttnType = 0  // Disable flash attention
	FlashAttnEnabled  FlashAttnType = 1  // Enable flash attention
)

// ContextParams contains configuration for creating a context
type ContextParams struct {
	NCtx          uint32        // Context size (0 = from model)
	NBatch        uint32        // Logical maximum batch size
	NUBatch       uint32        // Physical maximum batch size
	NSeqMax       uint32        // Max number of sequences
	NThreads      int32         // Threads for generation
	NThreadsBatch int32         // Threads for batch processing
	RopeFreqBase  float32       // RoPE base frequency (0 = from model)
	RopeFreqScale float32       // RoPE frequency scaling (0 = from model)
	TypeK         GGMLType      // KV cache K type (-1 = default F16)
	TypeV         GGMLType      // KV cache V type (-1 = default F16)
	AttentionType AttentionType // Attention type for embeddings (-1 = auto)
	FlashAttn     FlashAttnType // Flash attention mode (-1 = auto, 0 = disabled, 1 = enabled)
	Embeddings    bool          // Extract embeddings
	OffloadKQV    bool          // Offload KQV ops to GPU
	KVUnified     bool          // Use unified KV cache (required for encoder/BERT models)
	NoPerf        bool          // Disable performance timings
}

///////////////////////////////////////////////////////////////////////////////
// DEFAULT PARAMS

// DefaultContextParams returns default context parameters
func DefaultContextParams() ContextParams {
	cParams := C.llama_go_context_default_params()
	return ContextParams{
		NCtx:          uint32(cParams.n_ctx),
		NBatch:        uint32(cParams.n_batch),
		NUBatch:       uint32(cParams.n_ubatch),
		NSeqMax:       uint32(cParams.n_seq_max),
		NThreads:      int32(cParams.n_threads),
		NThreadsBatch: int32(cParams.n_threads_batch),
		RopeFreqBase:  float32(cParams.rope_freq_base),
		RopeFreqScale: float32(cParams.rope_freq_scale),
		TypeK:         GGMLType(cParams.type_k),
		TypeV:         GGMLType(cParams.type_v),
		AttentionType: AttentionType(cParams.attention_type),
		FlashAttn:     FlashAttnType(cParams.flash_attn),
		Embeddings:    bool(cParams.embeddings),
		OffloadKQV:    bool(cParams.offload_kqv),
		KVUnified:     bool(cParams.kv_unified),
		NoPerf:        bool(cParams.no_perf),
	}
}

///////////////////////////////////////////////////////////////////////////////
// CONTEXT LIFECYCLE

// NewContext creates a new inference context from a model
func NewContext(model *Model, params ContextParams) (*Context, error) {
	defer pin()()
	defer runtime.KeepAlive(model)
	if model == nil {
		return nil, ErrInvalidModel
	}
	if model.handle == nil {
		return nil, ErrInvalidModel
	}

	cParams := C.llama_go_context_params{
		n_ctx:           C.uint32_t(params.NCtx),
		n_batch:         C.uint32_t(params.NBatch),
		n_ubatch:        C.uint32_t(params.NUBatch),
		n_seq_max:       C.uint32_t(params.NSeqMax),
		n_threads:       C.int32_t(params.NThreads),
		n_threads_batch: C.int32_t(params.NThreadsBatch),
		rope_freq_base:  C.float(params.RopeFreqBase),
		rope_freq_scale: C.float(params.RopeFreqScale),
		type_k:          C.int32_t(params.TypeK),
		type_v:          C.int32_t(params.TypeV),
		attention_type:  C.int32_t(params.AttentionType),
		flash_attn:      C.int32_t(params.FlashAttn),
		embeddings:      C.bool(params.Embeddings),
		offload_kqv:     C.bool(params.OffloadKQV),
		kv_unified:      C.bool(params.KVUnified),
		no_perf:         C.bool(params.NoPerf),
	}

	handle := C.llama_go_context_new(model.handle, cParams)
	if handle == nil {
		return nil, getLastError()
	}

	// Determine actual types used (defaults to F16 if -1)
	typeK := params.TypeK
	if typeK < 0 {
		typeK = GGMLTypeF16
	}
	typeV := params.TypeV
	if typeV < 0 {
		typeV = GGMLTypeF16
	}

	ctx := &Context{
		handle: handle,
		model:  model,
		typeK:  typeK,
		typeV:  typeV,
	}

	// Set finalizer to free context when garbage collected
	runtime.SetFinalizer(ctx, func(c *Context) {
		c.Close()
	})

	return ctx, nil
}

// Close frees the context resources
func (c *Context) Close() error {
	if c.handle != nil {
		C.llama_go_context_free(c.handle)
		c.handle = nil
	}
	return nil
}

///////////////////////////////////////////////////////////////////////////////
// CONTEXT INFO

// ContextSize returns the actual context size
func (c *Context) ContextSize() uint32 {
	defer runtime.KeepAlive(c)
	if c.handle == nil {
		return 0
	}
	return uint32(C.llama_go_context_n_ctx(c.handle))
}

// BatchSize returns the logical maximum batch size
func (c *Context) BatchSize() uint32 {
	defer runtime.KeepAlive(c)
	if c.handle == nil {
		return 0
	}
	return uint32(C.llama_go_context_n_batch(c.handle))
}

// UBatchSize returns the physical maximum batch size
func (c *Context) UBatchSize() uint32 {
	defer runtime.KeepAlive(c)
	if c.handle == nil {
		return 0
	}
	return uint32(C.llama_go_context_n_ubatch(c.handle))
}

// SeqMax returns the maximum number of sequences
func (c *Context) SeqMax() uint32 {
	defer runtime.KeepAlive(c)
	if c.handle == nil {
		return 0
	}
	return uint32(C.llama_go_context_n_seq_max(c.handle))
}

// CtxSeq returns the context size per sequence
func (c *Context) CtxSeq() uint32 {
	defer runtime.KeepAlive(c)
	if c.handle == nil {
		return 0
	}
	return uint32(C.llama_go_context_n_ctx_seq(c.handle))
}

// Model returns the model associated with this context
func (c *Context) Model() *Model {
	return c.model
}

// KVCacheTypeK returns the data type used for the K cache
func (c *Context) KVCacheTypeK() GGMLType {
	return c.typeK
}

// KVCacheTypeV returns the data type used for the V cache
func (c *Context) KVCacheTypeV() GGMLType {
	return c.typeV
}

///////////////////////////////////////////////////////////////////////////////
// Note: All memory/KV cache operations (MemoryClear, MemorySeq*) are in decode.go
// Note: Performance monitoring (Perf, PerfReset) is in runtime.go
