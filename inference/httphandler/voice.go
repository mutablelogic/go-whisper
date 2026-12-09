package httphandler

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/url"

	// Packages
	httprequest "github.com/mutablelogic/go-server/pkg/httprequest"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	httprouter "github.com/mutablelogic/go-server/pkg/httprouter"
	jsonschema "github.com/mutablelogic/go-server/pkg/jsonschema"
	openapi "github.com/mutablelogic/go-server/pkg/openapi"
	types "github.com/mutablelogic/go-server/pkg/types"
	inference "github.com/mutablelogic/go-whisper/inference"
	schema "github.com/mutablelogic/go-whisper/schema"
	voice "github.com/mutablelogic/go-whisper/voice"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// voiceName is the name of a voice in the path
type voiceName struct {
	Name string `json:"name" help:"Voice name"`
}

// voiceForm is the form which uploads a voice, before its clip
type voiceForm struct {
	Name string `json:"name" help:"Name of the voice: a letter, then letters, digits, underscores or hyphens"`
	schema.VoiceMeta
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// voiceHandlers lists the models' voices, and the stored voices, which are
// stored, got, updated and deleted when there's a store of them
func voiceHandlers(manager *inference.Manager, router *httprouter.Router, documentation *openapi.MarkdownDoc) error {
	voices := manager.Voices()
	if voices == nil {
		return voiceListHandler(manager, nil, router, documentation)
	}
	return errors.Join(
		voiceListHandler(manager, voices, router, documentation),
		voiceGetHandler(voices, router, documentation),
	)
}

func voiceListHandler(manager *inference.Manager, voices *voice.Manager, router *httprouter.Router, documentation *openapi.MarkdownDoc) error {
	return router.Register("voice", nil, func(item httprequest.PathItem) {
		item.Tag("Speech")

		// GET
		item.Get(func(w http.ResponseWriter, r *http.Request) {
			var req schema.VoiceListRequest
			if err := httprequest.Query(r.URL.Query(), &req); err != nil {
				httpError(w, httpresponse.ErrBadRequest.With(err.Error()))
			} else if list, err := manager.ListVoices(r.Context(), req); err != nil {
				httpError(w, err)
			} else {
				httpresponse.JSON(w, http.StatusOK, httprequest.Indent(r), list)
			}
		}, func(op httprequest.PathOperation) {
			op.Summary("List Voices")
			op.Description(documentation.Section(3, "GET /voice").Body)
			op.Query(jsonschema.MustFor[schema.VoiceListRequest]())
			op.JSONResponse(http.StatusOK, jsonschema.MustFor[schema.VoiceList](), "List of voices")
			op.ErrorResponse(http.StatusBadRequest, "Invalid request")
			op.ErrorResponse(http.StatusNotFound, "No engine has the model")
		})
		if voices == nil {
			return
		}

		// POST, with the clip as the body, and the values in the query, or
		// a file in a form, after the values
		item.Post(func(w http.ResponseWriter, r *http.Request) {
			// The clip is read, and the voice stored once the whole body is,
			// so a body which is refused after the clip stores nothing
			var form voiceForm
			var clip []byte
			files := 0
			_, err := httprequest.Binary(r, func(_ string, values url.Values, file types.File) error {
				if files++; files > 1 {
					return httpresponse.ErrBadRequest.With("more than one clip")
				}
				query := r.URL.Query()
				for key, value := range values {
					query[key] = value
				}
				if err := httprequest.Query(query, &form); err != nil {
					return httpresponse.ErrBadRequest.With(err.Error())
				}
				var err error
				clip, err = io.ReadAll(io.LimitReader(file.Body, voice.MaxSize+1))
				return err
			})
			if err == nil && files == 0 {
				err = httpresponse.ErrBadRequest.With("no clip")
			}
			var created *schema.Voice
			if err == nil {
				created, err = voices.CreateVoice(r.Context(), form.Name, form.VoiceMeta, bytes.NewReader(clip))
			}
			if err != nil {
				httpError(w, err)
			} else {
				httpresponse.JSON(w, http.StatusCreated, httprequest.Indent(r), created)
			}
		}, func(op httprequest.PathOperation) {
			op.Summary("Create Voice")
			op.Description(documentation.Section(3, "POST /voice").Body)
			op.Query(jsonschema.MustFor[voiceForm]())
			op.RequestBody(nil, types.ContentTypeBinary)
			op.RequestBody(nil, types.ContentTypeFormData)
			op.JSONResponse(http.StatusCreated, jsonschema.MustFor[schema.Voice](), "Voice")
			op.ErrorResponse(http.StatusBadRequest, "Invalid name, or clip")
			op.ErrorResponse(http.StatusConflict, "There's a voice with the name")
		})
	})
}

func voiceGetHandler(voices *voice.Manager, router *httprouter.Router, documentation *openapi.MarkdownDoc) error {
	return router.Register("voice/{name}", jsonschema.MustFor[voiceName](), func(item httprequest.PathItem) {
		item.Tag("Speech")

		// GET
		item.Get(func(w http.ResponseWriter, r *http.Request) {
			if v, err := voices.GetVoice(r.Context(), r.PathValue("name")); err != nil {
				httpError(w, err)
			} else {
				httpresponse.JSON(w, http.StatusOK, httprequest.Indent(r), v)
			}
		}, func(op httprequest.PathOperation) {
			op.Summary("Get Voice")
			op.Description(documentation.Section(3, "GET /voice/{name}").Body)
			op.JSONResponse(http.StatusOK, jsonschema.MustFor[schema.Voice](), "Voice")
			op.ErrorResponse(http.StatusNotFound, "Voice not found")
		})

		// PATCH
		item.Patch(func(w http.ResponseWriter, r *http.Request) {
			var meta schema.VoiceMeta
			if err := httprequest.Read(r, &meta); err != nil {
				httpError(w, httpresponse.ErrBadRequest.With(err.Error()))
			} else if v, err := voices.UpdateVoice(r.Context(), r.PathValue("name"), meta); err != nil {
				httpError(w, err)
			} else {
				httpresponse.JSON(w, http.StatusOK, httprequest.Indent(r), v)
			}
		}, func(op httprequest.PathOperation) {
			op.Summary("Update Voice")
			op.Description(documentation.Section(3, "PATCH /voice/{name}").Body)
			op.RequestBody(jsonschema.MustFor[schema.VoiceMeta]())
			op.JSONResponse(http.StatusOK, jsonschema.MustFor[schema.Voice](), "Voice")
			op.ErrorResponse(http.StatusNotFound, "Voice not found")
		})

		// DELETE
		item.Delete(func(w http.ResponseWriter, r *http.Request) {
			if v, err := voices.DeleteVoice(r.Context(), r.PathValue("name")); err != nil {
				httpError(w, err)
			} else {
				httpresponse.JSON(w, http.StatusOK, httprequest.Indent(r), v)
			}
		}, func(op httprequest.PathOperation) {
			op.Summary("Delete Voice")
			op.Description(documentation.Section(3, "DELETE /voice/{name}").Body)
			op.JSONResponse(http.StatusOK, jsonschema.MustFor[schema.Voice](), "Voice")
			op.ErrorResponse(http.StatusNotFound, "Voice not found")
		})
	})
}
