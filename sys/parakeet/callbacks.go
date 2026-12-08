package parakeet

import (
	"sync"
	"unsafe"
)

///////////////////////////////////////////////////////////////////////////////
// CGO

/*
#include <parakeet.h>
*/
import "C"

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Callbacks for one context. The context pointer is the callbacks' user data,
// so C never holds a Go pointer.
type callbacks struct {
	segment  func(n int)
	token    func(TokenData)
	progress func(int)
	abort    func() bool
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

var (
	cbMu sync.RWMutex
	cbs  = map[unsafe.Pointer]*callbacks{}
)

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// register updates the callbacks for ctx and returns the user data to set
// on the parameters: ctx, or nil when the callback is removed
func register(ctx *Context, set func(*callbacks), remove bool) unsafe.Pointer {
	if ctx == nil {
		return nil
	}
	key := unsafe.Pointer(ctx)
	cbMu.Lock()
	defer cbMu.Unlock()
	c, exists := cbs[key]
	if !exists {
		c = new(callbacks)
		cbs[key] = c
	}
	set(c)
	if remove {
		return nil
	}
	return key
}

// unregister removes all callbacks for ctx
func unregister(ctx *Context) {
	cbMu.Lock()
	defer cbMu.Unlock()
	delete(cbs, unsafe.Pointer(ctx))
}

// lookup returns a copy of the callbacks for user_data, taken under the
// lock, so register can change them while a callback runs
func lookup(user_data unsafe.Pointer) callbacks {
	cbMu.RLock()
	defer cbMu.RUnlock()
	if c := cbs[user_data]; c != nil {
		return *c
	}
	return callbacks{}
}

//export parakeetSegmentCb
func parakeetSegmentCb(ctx *C.struct_parakeet_context, state *C.struct_parakeet_state, n C.int, user_data unsafe.Pointer) {
	if c := lookup(user_data); c.segment != nil {
		c.segment(int(n))
	}
}

//export parakeetTokenCb
func parakeetTokenCb(ctx *C.struct_parakeet_context, state *C.struct_parakeet_state, data *C.parakeet_token_data, user_data unsafe.Pointer) {
	if c := lookup(user_data); c.token != nil && data != nil {
		c.token(TokenData(*data))
	}
}

//export parakeetProgressCb
func parakeetProgressCb(ctx *C.struct_parakeet_context, state *C.struct_parakeet_state, progress C.int, user_data unsafe.Pointer) {
	if c := lookup(user_data); c.progress != nil {
		c.progress(int(progress))
	}
}

//export parakeetAbortCb
func parakeetAbortCb(user_data unsafe.Pointer) C.bool {
	if c := lookup(user_data); c.abort != nil {
		return C.bool(c.abort())
	}
	return C.bool(false)
}

//export parakeetLogCb
func parakeetLogCb(level C.enum_ggml_log_level, text *C.char, user_data unsafe.Pointer) {
	if fn := logFn(); fn != nil {
		fn(LogLevel(level), C.GoString(text))
	}
}
