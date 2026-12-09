package llamacpp

/*
#include "error.h"
*/
import "C"
import (
	"fmt"
	"runtime"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Err is an error of the bindings, which each returns, or wraps with more
// detail, so errors.Is matches it
type Err int

///////////////////////////////////////////////////////////////////////////////
// ERRORS

const (
	ErrInvalidModel Err = iota + 1
	ErrInvalidContext
	ErrInvalidArgument
	ErrInternal
)

///////////////////////////////////////////////////////////////////////////////
// STRINGIFY

func (e Err) Error() string {
	switch e {
	case ErrInvalidModel:
		return "invalid model"
	case ErrInvalidContext:
		return "invalid context"
	case ErrInvalidArgument:
		return "invalid argument"
	case ErrInternal:
		return "internal error"
	default:
		return fmt.Sprintf("error(%d)", int(e))
	}
}

// With returns an error wrapping the error code, with a message
func (e Err) With(args ...any) error {
	return fmt.Errorf("%w: %s", e, fmt.Sprint(args...))
}

// Withf returns an error wrapping the error code, with a formatted message
func (e Err) Withf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", e, fmt.Sprintf(format, args...))
}

///////////////////////////////////////////////////////////////////////////////
// HELPERS

// pin locks the goroutine to its thread until the returned function is
// called. The C code's error is thread-local, so a function which may read
// it is pinned from its native call until then: defer pin()()
func pin() func() {
	runtime.LockOSThread()
	return runtime.UnlockOSThread
}

// getLastError returns the C code's last error, which is an internal error
func getLastError() error {
	return lastError(ErrInternal)
}

// lastError returns the C code's last error, with the error code, and
// clears it
func lastError(code Err) error {
	cErr := C.llama_go_last_error()
	if cErr == nil {
		return code
	}
	err := code.With(C.GoString(cErr))
	C.llama_go_clear_error()
	return err
}
