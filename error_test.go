package whisper_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"testing"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	assert "github.com/stretchr/testify/assert"
)

func Test_Error_001(t *testing.T) {
	// Errors have the status for them, and still match the original error
	assert := assert.New(t)
	assert.NoError(gowhisper.HTTPErr(nil))
	other := errors.New("other")
	for _, test := range []struct {
		err    error
		status int
	}{
		{httpresponse.ErrNotFound.With("model"), http.StatusNotFound},
		{fmt.Errorf("pull: %w", httpresponse.ErrConflict), http.StatusConflict},
		{httpresponse.ErrResponse{Code: http.StatusTooManyRequests, Reason: "slow down"}, http.StatusTooManyRequests},
		{&httpresponse.ErrResponse{Code: http.StatusUnauthorized, Reason: "no key"}, http.StatusUnauthorized},
		{fmt.Errorf("read: %w", io.ErrUnexpectedEOF), http.StatusBadRequest},
		{context.DeadlineExceeded, http.StatusGatewayTimeout},
		{fs.ErrNotExist, http.StatusNotFound},
		{fs.ErrPermission, http.StatusForbidden},
		{other, http.StatusInternalServerError},
	} {
		err := gowhisper.HTTPErr(test.err)
		code, ok := errors.AsType[httpresponse.Err](err)
		if assert.True(ok, test.err) {
			assert.Equal(test.status, int(code), test.err)
		}
		assert.ErrorIs(err, test.err)
	}
}

func Test_Error_003(t *testing.T) {
	// A server's error response keeps its reason, and is still matched
	assert := assert.New(t)
	remote := httpresponse.ErrResponse{Code: http.StatusTooManyRequests, Reason: "slow down"}
	err := gowhisper.HTTPErr(fmt.Errorf("remote: %w", remote))
	assert.Equal("Too Many Requests: slow down", err.Error())
	assert.ErrorIs(err, httpresponse.Err(http.StatusTooManyRequests))
	response, ok := errors.AsType[httpresponse.ErrResponse](err)
	assert.True(ok)
	assert.Equal(remote, response)
}

func Test_Error_002(t *testing.T) {
	// An error is the body of an error response, with its status
	assert := assert.New(t)
	assert.Nil(gowhisper.ErrResponse(nil))
	response := gowhisper.ErrResponse(httpresponse.ErrBadRequest.With("no audio"))
	assert.Equal(&httpresponse.ErrResponse{Type: "error", Code: http.StatusBadRequest, Reason: "Bad Request: no audio"}, response)
	response = gowhisper.ErrResponse(errors.New("failed"))
	assert.Equal(http.StatusInternalServerError, response.Code)
	assert.Equal("Internal Server Error: failed", response.Reason)

	// A server's response is kept, as a copy
	remote := httpresponse.ErrResponse{Type: "error", Code: http.StatusTooManyRequests, Reason: "slow down"}
	response = gowhisper.ErrResponse(fmt.Errorf("remote: %w", remote))
	assert.Equal(&remote, response)
}
