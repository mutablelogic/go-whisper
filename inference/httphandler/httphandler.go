// Package httphandler serves the inference manager over HTTP: the models,
// which are pulled into its cache, transcriptions, translations and speech,
// which run as tasks, and the stored voices
package httphandler

import (
	"bufio"
	"context"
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
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

//go:embed README.md
var readme []byte

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// RegisterHandlers registers the HTTP handlers for the models and
// transcriptions of the manager with the router. When the context is
// cancelled, as the server stops, uploads which are still being read are
// interrupted, so their tasks finish: the server doesn't close their
// connections.
func RegisterHandlers(ctx context.Context, manager *inference.Manager, router *httprouter.Router) error {
	if ctx == nil || manager == nil || router == nil {
		return httpresponse.ErrBadRequest.With("no manager or router")
	}
	var documentation = openapi.ParseMarkdown(readme)
	router.Spec().AddTag("Model", documentation.Section(2, "Model Operations").Body)
	router.Spec().AddTag("Transcription", documentation.Section(2, "Transcription Operations").Body)
	router.Spec().AddTag("Speech", documentation.Section(2, "Speech Operations").Body)
	router.Spec().AddTagGroup("Inference", "Model", "Transcription", "Speech")
	return errors.Join(
		modelHandlers(manager, router, documentation),
		transcriptionHandlers(ctx, manager, router, documentation),
		speakHandler(manager, router, documentation),
		voiceHandlers(manager, router, documentation),
	)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// finish waits for the task to finish, and returns nil when it's done, or
// else the error it failed with, or ErrConflict when it was cancelled. When
// the request is cancelled first, the task is cancelled, and finish waits
// for that, so the task doesn't run on once the request has returned.
func finish(ctx context.Context, manager *inference.Manager, task *schema.Task) error {
	tasks := manager.Tasks()
	record, err := tasks.Wait(ctx, task.Id)
	if err != nil {
		if record, err = tasks.Cancel(context.WithoutCancel(ctx), task.Id); errors.Is(err, httpresponse.ErrConflict) {
			record, err = tasks.Wait(context.WithoutCancel(ctx), task.Id)
		}
		if err != nil {
			return err
		}
	}
	switch record.State {
	case schema.StateDone:
		return nil
	case schema.StateCancelled:
		return httpresponse.ErrConflict.Withf("task %v was cancelled", task.Id)
	case schema.StateError:
		if record.Error != nil {
			return record.Error
		}
		fallthrough
	default:
		return httpresponse.ErrInternalError.Withf("task %v is %s", task.Id, record.State)
	}
}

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

// uploadDeadlines clears the response's read and write deadlines, for an
// upload which takes longer than the server's timeouts, and expires the
// read deadline when the context is cancelled, so a read of a stalled
// upload returns. Call the function it returns when the request is done.
func uploadDeadlines(ctx context.Context, w http.ResponseWriter) func() bool {
	noDeadlines(w)
	rc := http.NewResponseController(w)
	return context.AfterFunc(ctx, func() {
		_ = rc.SetReadDeadline(time.Now())
	})
}

// fullDuplex lets the response be written while the request's body is read,
// as HTTP/1 servers don't, unless they're told to: it's read to its end,
// and closed, when the response is first written
func fullDuplex(w http.ResponseWriter) {
	_ = http.NewResponseController(w).EnableFullDuplex()
}
