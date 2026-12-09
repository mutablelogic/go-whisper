package httphandler

import (
	"context"
	"net/http"
	"time"

	// Packages
	httprequest "github.com/mutablelogic/go-server/pkg/httprequest"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	httprouter "github.com/mutablelogic/go-server/pkg/httprouter"
	jsonschema "github.com/mutablelogic/go-server/pkg/jsonschema"
	openapi "github.com/mutablelogic/go-server/pkg/openapi"
	types "github.com/mutablelogic/go-server/pkg/types"
	inference "github.com/mutablelogic/go-whisper/inference"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// audioWriter writes audio to a response as it's made, in a format. The
// response starts with the audio, whose sample rate and channels are known
// then, so an error before then is an error response.
type audioWriter struct {
	w       http.ResponseWriter
	rc      *http.ResponseController
	ctx     context.Context // The task's
	format  string
	started bool
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

func speakHandler(manager *inference.Manager, router *httprouter.Router, documentation *openapi.MarkdownDoc) error {
	return router.Register("speak", nil, func(item httprequest.PathItem) {
		item.Tag("Speech")

		// POST
		item.Post(func(w http.ResponseWriter, r *http.Request) {
			var req schema.SpeakRequest
			if err := httprequest.Read(r, &req); err != nil {
				httpError(w, httpresponse.ErrBadRequest.With(err.Error()))
				return
			}
			noDeadlines(w)

			// Speak, until the task finishes. When the audio has started,
			// an error aborts the response, so the client sees it's short.
			audio := &audioWriter{w: w, rc: http.NewResponseController(w), format: req.Format}
			task, err := manager.Speak(r.Context(), req, audio)
			if err == nil {
				err = finish(r.Context(), manager, task)
			}
			switch {
			case audio.started && err != nil:
				panic(http.ErrAbortHandler)
			case audio.started:
			case err != nil:
				httpError(w, err, req.Model)
			default:
				httpError(w, httpresponse.ErrInternalError.With("no audio was spoken"), req.Model)
			}
		}, func(op httprequest.PathOperation) {
			op.Summary("Speak")
			op.Description(documentation.Section(3, "POST /speak").Body)
			op.RequestBody(jsonschema.MustFor[schema.SpeakRequest]())
			op.Response(http.StatusOK, schema.ContentType(schema.FormatWAV, 0, 0), "WAV audio, as it's spoken")
			op.Response(http.StatusOK, "audio/pcm", "Signed 16-bit little-endian samples, as they're spoken")
			op.Response(http.StatusOK, schema.ContentType(schema.FormatMP3, 0, 0), "MP3 audio, as it's spoken")
			op.Response(http.StatusOK, "audio/ogg", "Opus audio in Ogg, as it's spoken")
			op.Response(http.StatusOK, schema.ContentType(schema.FormatFLAC, 0, 0), "FLAC audio, as it's spoken")
			op.ErrorResponse(http.StatusBadRequest, "Invalid request, or the model can't speak")
			op.ErrorResponse(http.StatusNotFound, "No engine has the model, or there's no stored voice")
		})
	})
}

// Start starts the response, with the audio's content type, and keeps the
// task's context
func (a *audioWriter) Start(ctx context.Context, sampleRate, channels int) error {
	a.ctx, a.started = ctx, true
	a.w.Header().Set(types.ContentTypeHeader, schema.ContentType(a.format, sampleRate, channels))
	a.w.WriteHeader(http.StatusOK)
	return nil
}

// Write writes the audio. When the task's context is cancelled, the write
// deadline expires, so a write to a client which doesn't read returns.
func (a *audioWriter) Write(data []byte) (int, error) {
	if a.ctx != nil {
		stop := context.AfterFunc(a.ctx, func() {
			_ = a.rc.SetWriteDeadline(time.Now())
		})
		defer stop()
	}
	n, err := a.w.Write(data)
	if err != nil {
		return n, err
	}
	return n, a.rc.Flush()
}
