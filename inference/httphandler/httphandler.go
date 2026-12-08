// Package httphandler serves the inference manager over HTTP: the models,
// which are pulled into its cache, and transcriptions and translations,
// which run as tasks
package httphandler

import (
	"bufio"
	_ "embed"
	"errors"
	"io"
	"net/http"
	"time"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	httprouter "github.com/mutablelogic/go-server/pkg/httprouter"
	openapi "github.com/mutablelogic/go-server/pkg/openapi"
	types "github.com/mutablelogic/go-server/pkg/types"
	gowhisper "github.com/mutablelogic/go-whisper"
	inference "github.com/mutablelogic/go-whisper/inference"
)

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

//go:embed README.md
var readme []byte

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// RegisterHandlers registers the HTTP handlers for the models and
// transcriptions of the manager with the router
func RegisterHandlers(manager *inference.Manager, router *httprouter.Router) error {
	if manager == nil || router == nil {
		return httpresponse.ErrBadRequest.With("no manager or router")
	}
	var documentation = openapi.ParseMarkdown(readme)
	router.Spec().AddTag("Model", documentation.Section(2, "Model Operations").Body)
	router.Spec().AddTag("Transcription", documentation.Section(2, "Transcription Operations").Body)
	router.Spec().AddTagGroup("Inference", "Model", "Transcription")
	return errors.Join(
		modelHandlers(manager, router, documentation),
		transcriptionHandlers(manager, router, documentation),
	)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// textStream returns a stream of events for the response, when the request
// accepts text/event-stream first, or nil when it doesn't. Returns an error
// when the Accept header can't be parsed, or the response can't be
// streamed.
func textStream(w http.ResponseWriter, r *http.Request) (*httpresponse.TextStream, error) {
	accept, err := types.AcceptContentType(r)
	if err != nil {
		return nil, httpresponse.ErrBadRequest.Withf("%v", err)
	} else if accept != types.ContentTypeTextStream {
		return nil, nil
	}
	stream := httpresponse.NewTextStream(w)
	if stream == nil {
		return nil, httpresponse.ErrInternalError.With("response can't be streamed")
	}
	return stream, nil
}

// httpError writes an error response, as httpresponse.Error does, with the
// status of the error from HTTPErr, or of the error response it is
func httpError(w http.ResponseWriter, err error, detail ...any) {
	response := gowhisper.ErrResponse(err)
	if len(detail) == 1 {
		response.Detail = detail[0]
	} else if len(detail) > 1 {
		response.Detail = detail
	}
	_ = httpresponse.JSON(w, response.Code, 2, response)
}

// startBody reads the start of the request's body before the response is
// written, which a client sends only once it's asked to continue, when it
// sends "Expect: 100-continue", as curl does with a large body: it doesn't
// send it once the response has started
func startBody(r *http.Request) error {
	body := bufio.NewReader(r.Body)
	if _, err := body.Peek(1); err != nil && !errors.Is(err, io.EOF) {
		return httpresponse.ErrBadRequest.Withf("%v", err)
	}
	r.Body = struct {
		io.Reader
		io.Closer
	}{body, r.Body}
	return nil
}

// noDeadlines clears the response's read and write deadlines, for a
// request which takes longer than the server's timeouts, such as an upload
func noDeadlines(w http.ResponseWriter) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})
}

// fullDuplex lets the response be written while the request's body is read,
// as HTTP/1 servers don't, unless they're told to: it's read to its end,
// and closed, when the response is first written
func fullDuplex(w http.ResponseWriter) {
	_ = http.NewResponseController(w).EnableFullDuplex()
}
