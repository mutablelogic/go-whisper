package httphandler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	// Packages
	httprequest "github.com/mutablelogic/go-server/pkg/httprequest"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	httprouter "github.com/mutablelogic/go-server/pkg/httprouter"
	jsonschema "github.com/mutablelogic/go-server/pkg/jsonschema"
	openapi "github.com/mutablelogic/go-server/pkg/openapi"
	types "github.com/mutablelogic/go-server/pkg/types"
	gowhisper "github.com/mutablelogic/go-whisper"
	inference "github.com/mutablelogic/go-whisper/inference"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// transcription is a transcription or translation, which a request asks for
type transcription struct {
	manager *inference.Manager
	kind    schema.Capability
	events  events // Nil unless the response is a stream of events
	live    bool   // The audio is live, so partial text is returned as it's spoken
	result  *schema.Transcription
}

// events is where a transcription's events are written: a text/event-stream
// response, or a WebSocket
type events interface {
	Write(name string, data ...any)
}

// body is the audio, whose reads are interrupted when its task is
// cancelled, by setting the request's read deadline
type body struct {
	io.Reader
	rc *http.ResponseController
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

func transcriptionHandlers(ctx context.Context, manager *inference.Manager, router *httprouter.Router, documentation *openapi.MarkdownDoc) error {
	return errors.Join(
		transcriptionHandler(ctx, manager, router, documentation, schema.CapabilityTranscribe, "Transcribe", jsonschema.MustFor[schema.TranscribeRequest]()),
		transcriptionHandler(ctx, manager, router, documentation, schema.CapabilityTranslate, "Translate", jsonschema.MustFor[schema.TranslateRequest]()),
	)
}

func transcriptionHandler(ctx context.Context, manager *inference.Manager, router *httprouter.Router, documentation *openapi.MarkdownDoc, kind schema.Capability, summary string, request *jsonschema.Schema) error {
	path := string(kind)
	return router.Register(path, nil, func(item httprequest.PathItem) {
		item.Tag("Transcription")

		// POST
		item.Post(func(w http.ResponseWriter, r *http.Request) {
			// The audio is uploaded for as long as it takes, unless the
			// server stops
			defer uploadDeadlines(ctx, w)()
			fullDuplex(w)
			if err := startBody(r); err != nil {
				httpError(w, err)
				return
			}
			stream, err := textStream(w, r)
			if err != nil {
				httpError(w, err)
				return
			}
			if stream != nil {
				defer stream.Close()
			}

			// The audio is the request's body, or the file in its form, with
			// the request's values in the query, or the form before the file
			t := &transcription{manager: manager, kind: kind}
			if stream != nil {
				t.events = stream
			}
			rc := http.NewResponseController(w)
			files := 0
			_, err = httprequest.Binary(r, func(_ string, values url.Values, file types.File) error {
				if files++; files > 1 {
					return httpresponse.ErrBadRequest.With("more than one audio file")
				}
				query := r.URL.Query()
				for key, value := range values {
					query[key] = value
				}
				return t.run(r.Context(), query, &body{file.Body, rc})
			})
			if err == nil && files == 0 {
				err = httpresponse.ErrBadRequest.With("no audio")
			}

			// Respond with the result, or the error
			switch {
			case stream != nil && err != nil:
				stream.Write(schema.EventError, gowhisper.ErrResponse(err))
			case stream != nil:
				done := *t.result
				done.Segments = nil
				stream.Write(schema.EventDone, done)
			case err != nil:
				httpError(w, err)
			default:
				httpresponse.JSON(w, http.StatusOK, httprequest.Indent(r), t.result)
			}
		}, func(op httprequest.PathOperation) {
			op.Summary(summary)
			op.Description(documentation.Section(3, "POST /"+path).Body)
			op.Query(request)
			op.RequestBody(nil, types.ContentTypeBinary)
			op.RequestBody(nil, types.ContentTypeFormData)
			op.JSONResponse(http.StatusOK, jsonschema.MustFor[schema.Transcription](), "Transcription")
			op.TextStreamResponse(http.StatusOK, "The task, each segment, then the transcription")
			op.ErrorResponse(http.StatusBadRequest, "Invalid request, or the model can't "+path)
			op.ErrorResponse(http.StatusNotFound, "No engine has the model")
		})

		// GET, which upgrades to a WebSocket for live audio
		item.Get(httpresponse.NewWebSocketHandler(liveHandler(manager, kind)).ServeHTTP, func(op httprequest.PathOperation) {
			op.Summary(summary + " live audio")
			op.Description(documentation.Section(3, "GET /"+path).Body)
			op.Query(request)
			op.WebSocketResponse("Audio in, and the task, each segment, then the transcription out")
			op.ErrorResponse(http.StatusBadRequest, "Not a WebSocket request")
		})
	})
}

// run runs the task with the audio, until it finishes, and sets the result.
// When the request is cancelled, so is the task, which has finished with
// the audio when run returns.
func (t *transcription) run(ctx context.Context, query url.Values, audio io.Reader) error {
	// Segments wait for the task's event, as the task can start before
	// Transcribe or Translate returns
	started := make(chan struct{})
	start := sync.OnceFunc(func() { close(started) })
	defer start()
	var segments []*schema.Segment
	fn := func(segment *schema.Segment) error {
		<-started
		if segment.Partial {
			// Partial text is an event, and isn't in the result
			if t.events != nil {
				t.events.Write(schema.EventPartial, segment)
			}
			return nil
		}
		segments = append(segments, segment)
		if t.events != nil {
			t.events.Write(schema.EventSegment, segment)
		}
		return nil
	}

	// Add the task
	var language string
	var task *schema.Task
	switch t.kind {
	case schema.CapabilityTranscribe:
		var req schema.TranscribeRequest
		if err := httprequest.Query(query, &req); err != nil {
			return httpresponse.ErrBadRequest.With(err.Error())
		}
		req.Live = t.live
		if req.Language != nil {
			language = *req.Language
		}
		var err error
		if task, err = t.manager.Transcribe(ctx, audio, req, fn); err != nil {
			return err
		}
	default:
		var req schema.TranslateRequest
		if err := httprequest.Query(query, &req); err != nil {
			return httpresponse.ErrBadRequest.With(err.Error())
		}
		req.Live = t.live
		language = "en"
		var err error
		if task, err = t.manager.Translate(ctx, audio, req, fn); err != nil {
			return err
		}
	}
	if t.events != nil {
		t.events.Write(schema.EventTask, task)
	}
	start()

	// Wait for it to finish. When the request is cancelled first, cancel
	// the task, and wait for that. The request is also cancelled when an
	// upload's read fails, such as when the task is cancelled elsewhere,
	// so the response says how the task finished.
	tasks := t.manager.Tasks()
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

	// The result's language is the segments', which is the code of the one
	// given, such as fr for FR or french, or the one detected, such as for
	// auto, or else the one given, when no segment has a language
	var text strings.Builder
	if detected := spoken(segments); detected != "" || strings.EqualFold(language, "auto") {
		language = detected
	}
	t.result = &schema.Transcription{Task: string(t.kind), Language: language, Segments: segments}
	for _, segment := range segments {
		text.WriteString(segment.Text)
		t.result.Duration = max(t.result.Duration, segment.End)
	}
	t.result.Text = strings.TrimSpace(text.String())
	return nil
}

// spoken returns the language of most of the segments' text, by their
// duration, as a long recording's windows can be detected as different
// languages, or the first of those with as much, or an empty string when
// no segment has a language
func spoken(segments []*schema.Segment) string {
	var languages []string
	durations := make(map[string]schema.Timestamp)
	for _, segment := range segments {
		if segment.Language == "" {
			continue
		}
		if _, exists := durations[segment.Language]; !exists {
			languages = append(languages, segment.Language)
		}
		durations[segment.Language] += max(segment.End-segment.Start, 0)
	}
	var result string
	for _, language := range languages {
		if result == "" || durations[language] > durations[result] {
			result = language
		}
	}
	return result
}

// SetReadDeadline sets the request's read deadline
func (b *body) SetReadDeadline(t time.Time) error {
	return b.rc.SetReadDeadline(t)
}
