package whisper

import (
	"sync"
	"unsafe"

	// Packages
	ggml "github.com/mutablelogic/go-whisper/sys/ggml"
)

///////////////////////////////////////////////////////////////////////////////
// CGO

/*
#cgo pkg-config: whisper
#include <whisper.h>
#include <stdlib.h>
#include <stdbool.h>

extern void callLog(enum ggml_log_level level,char* text, void* user_data);

// Logging callback
static void whisper_log_cb(enum ggml_log_level level, const char* text, void* user_data) {
	callLog(level, (char*)text, user_data);
}

// Set or unset logging callback
static void whisper_log_set_ex(bool enabled) {
	if (enabled) {
		whisper_log_set(whisper_log_cb, NULL);
	} else {
		whisper_log_set(NULL, NULL);
	}
}
*/
import "C"

///////////////////////////////////////////////////////////////////////////////
// TYPES

type (
	LogLevel C.enum_ggml_log_level
)

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

var (
	logMu sync.RWMutex
	cbLog func(level LogLevel, text string)
)

const (
	LogLevelDebug LogLevel = C.GGML_LOG_LEVEL_DEBUG
	LogLevelInfo  LogLevel = C.GGML_LOG_LEVEL_INFO
	LogLevelWarn  LogLevel = C.GGML_LOG_LEVEL_WARN
	LogLevelError LogLevel = C.GGML_LOG_LEVEL_ERROR
)

///////////////////////////////////////////////////////////////////////////////
// STRINGIFY

func (v LogLevel) String() string {
	switch v {
	case LogLevelDebug:
		return "DEBUG"
	case LogLevelInfo:
		return "INFO"
	case LogLevelWarn:
		return "WARN"
	case LogLevelError:
		return "ERROR"
	default:
		return "LOG"
	}
}

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// ggml.SetLog sets whisper's logger, with the others
func init() {
	ggml.RegisterLog("whisper", func(cb, userData unsafe.Pointer) {
		C.whisper_log_set(C.ggml_log_callback(cb), userData)
	})
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Set logging output
func Whisper_log_set(fn func(level LogLevel, text string)) {
	logMu.Lock()
	cbLog = fn
	logMu.Unlock()
	C.whisper_log_set_ex(C.bool(fn != nil))
}

// Call logging output
func Whisper_log(level LogLevel, text string, user_data unsafe.Pointer) {
	cStr := C.CString(text)
	defer C.free(unsafe.Pointer(cStr))
	C.whisper_log_cb((C.enum_ggml_log_level)(level), cStr, user_data)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

//export callLog
func callLog(level C.enum_ggml_log_level, text *C.char, user_data unsafe.Pointer) {
	logMu.RLock()
	fn := cbLog
	logMu.RUnlock()
	if fn != nil {
		fn(LogLevel(level), C.GoString(text))
	}
}
