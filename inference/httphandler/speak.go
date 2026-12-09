package httphandler

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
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
// response starts with the first samples, which have the sample rate and
// channels, so an error before then is an error response.
type audioWriter struct {
	w       http.ResponseWriter
	rc      *http.ResponseController
	format  string
	started bool
	buf     []byte
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	contentTypeWAV = "audio/wav"
	contentTypePCM = "audio/pcm"
)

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
			task, err := manager.Speak(r.Context(), req, audio.write)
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
			op.Response(http.StatusOK, contentTypeWAV, "WAV audio, as it's spoken")
			op.Response(http.StatusOK, contentTypePCM, "Signed 16-bit little-endian samples, as they're spoken")
			op.ErrorResponse(http.StatusBadRequest, "Invalid request, or the model can't speak")
			op.ErrorResponse(http.StatusNotFound, "No engine has the model, or there's no stored voice")
		})
	})
}

// write writes the samples, starting the response with the first of them.
// When the task's context is cancelled, the write deadline expires, so a
// write to a client which doesn't read returns.
func (a *audioWriter) write(ctx context.Context, samples []float32, sampleRate, channels int) error {
	stop := context.AfterFunc(ctx, func() {
		_ = a.rc.SetWriteDeadline(time.Now())
	})
	defer stop()
	if !a.started {
		a.started = true
		if a.format == schema.FormatPCM {
			a.w.Header().Set(types.ContentTypeHeader, fmt.Sprintf("%s;rate=%d;channels=%d", contentTypePCM, sampleRate, channels))
		} else {
			a.w.Header().Set(types.ContentTypeHeader, contentTypeWAV)
		}
		a.w.WriteHeader(http.StatusOK)
		if a.format != schema.FormatPCM {
			if _, err := a.w.Write(wavHeader(uint32(sampleRate), uint16(channels))); err != nil {
				return err
			}
		}
	}

	// The samples, as signed 16-bit little-endian
	a.buf = a.buf[:0]
	for _, sample := range samples {
		a.buf = binary.LittleEndian.AppendUint16(a.buf, uint16(int16(math.Round(float64(max(-1, min(1, sample)))*math.MaxInt16))))
	}
	if _, err := a.w.Write(a.buf); err != nil {
		return err
	}
	return a.rc.Flush()
}
