package llamacpp

/*
#include <llama.h>
#include <mtmd-helper.h>
*/
import "C"

import (
	"unsafe"

	// Packages
	ggml "github.com/mutablelogic/go-whisper/sys/ggml"
)

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// ggml.SetLog sets llama's and mtmd's loggers, with the others
func init() {
	ggml.RegisterLog("llama", func(cb, userData unsafe.Pointer) {
		C.llama_log_set(C.ggml_log_callback(cb), userData)
	})
	ggml.RegisterLog("mtmd", func(cb, userData unsafe.Pointer) {
		C.mtmd_helper_log_set(C.ggml_log_callback(cb), userData)
	})
}
