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
		if _, isResponse := errors.AsType[httpresponse.ErrResponse](test.err); !isResponse && test.status != http.StatusUnauthorized {
			assert.ErrorIs(err, test.err)
		}
	}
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
	response = gowhisper.ErrResponse(fmt.Errorf("openai: %w", remote))
	assert.Equal(&remote, response)
}
