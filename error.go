package whisper

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// HTTPErr translates an error into an error wrapping a HTTP status code,
// which httpresponse.Error uses for the response, and errors.Is and
// errors.As still match the original error.
//
// An error which wraps a HTTP status code is returned as it is, and a
// server's error response, such as a remote engine's, has its status. An
// upload which ends before it should is a bad request, a deadline is a
// gateway timeout, and a filesystem error has the status for it. Any other
// error is an internal error. Returns nil when err is nil.
func HTTPErr(err error) error {
	if err == nil {
		return nil
	}

	// Already a HTTP error, or a server's response, which has its status
	if _, ok := errors.AsType[httpresponse.Err](err); ok {
		return err
	} else if response := asErrResponse(err); response != nil && response.Code != 0 {
		return responseErr{httpresponse.Err(response.Code), response.Reason, err}
	}

	// An upload which is interrupted, or a request which takes too long
	switch {
	case errors.Is(err, io.ErrUnexpectedEOF):
		return httpresponse.ErrBadRequest.Withf("%w", err)
	case errors.Is(err, context.DeadlineExceeded):
		return httpresponse.Err(http.StatusGatewayTimeout).Withf("%w", err)
	}

	// A filesystem error
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return httpresponse.ErrNotFound.Withf("%w", err)
	case errors.Is(err, fs.ErrExist):
		return httpresponse.ErrConflict.Withf("%w", err)
	case errors.Is(err, fs.ErrPermission):
		return httpresponse.ErrForbidden.Withf("%w", err)
	case errors.Is(err, fs.ErrInvalid):
		return httpresponse.ErrBadRequest.Withf("%w", err)
	case errors.Is(err, fs.ErrClosed):
		return httpresponse.ErrServiceUnavailable.Withf("%w", err)
	}

	// Any other error
	return httpresponse.ErrInternalError.Withf("%w", err)
}

// ErrResponse returns an error as the body of an error response, as
// httpresponse.Error writes it, with its status from HTTPErr, which can be
// kept, such as in a task's record. Returns nil when err is nil.
func ErrResponse(err error) *httpresponse.ErrResponse {
	if err == nil {
		return nil
	} else if response := asErrResponse(err); response != nil && response.Code != 0 {
		return response
	}
	err = HTTPErr(err)
	code, _ := errors.AsType[httpresponse.Err](err)
	return &httpresponse.ErrResponse{Type: "error", Code: int(code), Reason: err.Error()}
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// responseErr is a server's error response with its status, which wraps
// both, with the response's reason as its message
type responseErr struct {
	code   httpresponse.Err
	reason string
	err    error
}

func (e responseErr) Error() string   { return e.code.Error() + ": " + e.reason }
func (e responseErr) Unwrap() []error { return []error{e.code, e.err} }

// asErrResponse returns a copy of the server's error response which an
// error is, or wraps, or nil
func asErrResponse(err error) *httpresponse.ErrResponse {
	if response, ok := errors.AsType[httpresponse.ErrResponse](err); ok {
		return &response
	} else if response, ok := errors.AsType[*httpresponse.ErrResponse](err); ok && response != nil {
		copy := *response
		return &copy
	}
	return nil
}
