package httphandler

import (
	"errors"
	"net/http"

	// Packages
	httprequest "github.com/mutablelogic/go-server/pkg/httprequest"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	httprouter "github.com/mutablelogic/go-server/pkg/httprouter"
	jsonschema "github.com/mutablelogic/go-server/pkg/jsonschema"
	openapi "github.com/mutablelogic/go-server/pkg/openapi"
	gowhisper "github.com/mutablelogic/go-whisper"
	inference "github.com/mutablelogic/go-whisper/inference"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// modelId is the id of a model in the path
type modelId struct {
	Id string `json:"id" help:"Model id"`
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

func modelHandlers(manager *inference.Manager, router *httprouter.Router, documentation *openapi.MarkdownDoc) error {
	return errors.Join(
		modelListHandler(manager, router, documentation),
		modelGetHandler(manager, router, documentation),
	)
}

func modelListHandler(manager *inference.Manager, router *httprouter.Router, documentation *openapi.MarkdownDoc) error {
	return router.Register("model", nil, func(path httprequest.PathItem) {
		path.Tag("Model")

		// GET
		path.Get(func(w http.ResponseWriter, r *http.Request) {
			var req schema.ModelListRequest
			if err := httprequest.Query(r.URL.Query(), &req); err != nil {
				httpError(w, httpresponse.ErrBadRequest.With(err.Error()))
			} else if list, err := manager.ListModels(r.Context(), req); err != nil {
				httpError(w, err)
			} else {
				httpresponse.JSON(w, http.StatusOK, httprequest.Indent(r), list)
			}
		}, func(op httprequest.PathOperation) {
			op.Summary("List Models")
			op.Description(documentation.Section(3, "GET /model").Body)
			op.Query(jsonschema.MustFor[schema.ModelListRequest]())
			op.JSONResponse(http.StatusOK, jsonschema.MustFor[schema.ModelWithStatusList](), "List of models")
			op.ErrorResponse(http.StatusBadRequest, "Invalid request")
		})

		// POST
		path.Post(func(w http.ResponseWriter, r *http.Request) {
			var req schema.ModelPullRequest
			if err := httprequest.Read(r, &req); err != nil {
				httpError(w, httpresponse.ErrBadRequest.With(err.Error()))
				return
			}
			stream, err := textStream(w, r)
			if err != nil {
				httpError(w, err)
				return
			}
			noDeadlines(w)

			// Pull the model, with its progress in the stream
			var progress func(current, total uint64)
			if stream != nil {
				defer stream.Close()
				progress = func(current, total uint64) {
					stream.Write(schema.EventProgress, schema.Progress{Current: current, Total: total})
				}
			}
			model, err := manager.PullModel(r.Context(), req.Model, req.KeepAlive, progress)
			switch {
			case stream != nil && err != nil:
				stream.Write(schema.EventError, gowhisper.ErrResponse(err))
			case stream != nil:
				stream.Write(schema.EventDone, model)
			case err != nil:
				httpError(w, err, req.Model)
			default:
				httpresponse.JSON(w, http.StatusOK, httprequest.Indent(r), model)
			}
		}, func(op httprequest.PathOperation) {
			op.Summary("Pull Model")
			op.Description(documentation.Section(3, "POST /model").Body)
			op.RequestBody(jsonschema.MustFor[schema.ModelPullRequest]())
			op.JSONResponse(http.StatusOK, jsonschema.MustFor[schema.ModelWithStatus](), "Model")
			op.TextStreamResponse(http.StatusOK, "Progress, then the model")
			op.ErrorResponse(http.StatusBadRequest, "Invalid request")
			op.ErrorResponse(http.StatusNotFound, "No engine has the model")
		})
	})
}

func modelGetHandler(manager *inference.Manager, router *httprouter.Router, documentation *openapi.MarkdownDoc) error {
	return router.Register("model/{id}", jsonschema.MustFor[modelId](), func(path httprequest.PathItem) {
		path.Tag("Model")

		// GET
		path.Get(func(w http.ResponseWriter, r *http.Request) {
			if model, err := manager.GetModel(r.Context(), r.PathValue("id")); err != nil {
				httpError(w, err, r.PathValue("id"))
			} else {
				httpresponse.JSON(w, http.StatusOK, httprequest.Indent(r), model)
			}
		}, func(op httprequest.PathOperation) {
			op.Summary("Get Model")
			op.Description(documentation.Section(3, "GET /model/{id}").Body)
			op.JSONResponse(http.StatusOK, jsonschema.MustFor[schema.ModelWithStatus](), "Model")
			op.ErrorResponse(http.StatusNotFound, "Model not found")
		})

		// DELETE
		path.Delete(func(w http.ResponseWriter, r *http.Request) {
			if model, err := manager.DeleteModel(r.Context(), r.PathValue("id")); err != nil {
				httpError(w, err, r.PathValue("id"))
			} else {
				httpresponse.JSON(w, http.StatusOK, httprequest.Indent(r), model)
			}
		}, func(op httprequest.PathOperation) {
			op.Summary("Delete Model")
			op.Description(documentation.Section(3, "DELETE /model/{id}").Body)
			op.JSONResponse(http.StatusOK, jsonschema.MustFor[schema.ModelWithStatus](), "Model")
			op.ErrorResponse(http.StatusNotFound, "Model isn't pulled")
			op.ErrorResponse(http.StatusConflict, "Model is in use")
		})
	})
}
