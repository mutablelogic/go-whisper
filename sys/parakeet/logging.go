package parakeet

import (
	"sync"
	"unsafe"

	// Packages
	ggml "github.com/mutablelogic/go-whisper/sys/ggml"
)

///////////////////////////////////////////////////////////////////////////////
// CGO

/*
#cgo pkg-config: parakeet
#include <parakeet.h>
#include <stdbool.h>

extern void parakeetLogCb(enum ggml_log_level level, char * text, void * user_data);

static void parakeet_log_trampoline(enum ggml_log_level level, const char * text, void * user_data) {
	parakeetLogCb(level, (char *)text, user_data);
}

static void parakeet_log_set_go(bool enabled) {
	parakeet_log_set(enabled ? parakeet_log_trampoline : NULL, NULL);
}
*/
import "C"

///////////////////////////////////////////////////////////////////////////////
// TYPES

type LogLevel C.enum_ggml_log_level

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	LogLevelDebug LogLevel = C.GGML_LOG_LEVEL_DEBUG
	LogLevelInfo  LogLevel = C.GGML_LOG_LEVEL_INFO
	LogLevelWarn  LogLevel = C.GGML_LOG_LEVEL_WARN
	LogLevelError LogLevel = C.GGML_LOG_LEVEL_ERROR
	LogLevelCont  LogLevel = C.GGML_LOG_LEVEL_CONT
)

var (
	setMu sync.Mutex   // Held while the callback is set, so C's logger agrees with logCb
	logMu sync.RWMutex // Held while logCb is changed or read
	logCb func(level LogLevel, text string)
)

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// ggml.SetLog sets parakeet's logger, with the others
func init() {
	ggml.RegisterLog("parakeet", func(cb, userData unsafe.Pointer) {
		C.parakeet_log_set(C.ggml_log_callback(cb), userData)
	})
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Send parakeet's log output to fn, or back to stderr when fn is nil
func Parakeet_log_set(fn func(level LogLevel, text string)) {
	setMu.Lock()
	defer setMu.Unlock()
	logMu.Lock()
	logCb = fn
	logMu.Unlock()
	C.parakeet_log_set_go(C.bool(fn != nil))
}

func (l LogLevel) String() string {
	switch l {
	case LogLevelDebug:
		return "DEBUG"
	case LogLevelInfo:
		return "INFO"
	case LogLevelWarn:
		return "WARN"
	case LogLevelError:
		return "ERROR"
	case LogLevelCont:
		return "CONT"
	default:
		return "LOG"
	}
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

func logFn() func(LogLevel, string) {
	logMu.RLock()
	defer logMu.RUnlock()
	return logCb
}
