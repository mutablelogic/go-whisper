package httphandler

import (
	"errors"
	"net/http"
	"uuid"

	// Packages
	httprequest "github.com/mutablelogic/go-server/pkg/httprequest"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	httprouter "github.com/mutablelogic/go-server/pkg/httprouter"
	jsonschema "github.com/mutablelogic/go-server/pkg/jsonschema"
	openapi "github.com/mutablelogic/go-server/pkg/openapi"
	schema "github.com/mutablelogic/go-whisper/schema"
	task "github.com/mutablelogic/go-whisper/task"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// taskId is the id of a task in the path
type taskId struct {
	Id string `json:"id" format:"uuid" help:"Task id"`
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

func taskListHandler(manager *task.Manager, router *httprouter.Router, documentation *openapi.MarkdownDoc) error {
	return router.Register("task", nil, func(path httprequest.PathItem) {
		path.Tag("Task")

		// GET
		path.Get(func(w http.ResponseWriter, r *http.Request) {
			var req schema.TaskListRequest
			if err := httprequest.Query(r.URL.Query(), &req); err != nil {
				httpError(w, httpresponse.ErrBadRequest.With(err.Error()))
			} else if req.State != "" && !req.State.Valid() {
				httpError(w, httpresponse.ErrBadRequest.Withf("invalid state %q", req.State))
			} else if list, err := manager.List(r.Context(), req); err != nil {
				httpError(w, err)
			} else {
				httpresponse.JSON(w, http.StatusOK, httprequest.Indent(r), list)
			}
		}, func(op httprequest.PathOperation) {
			op.Summary("List Tasks")
			op.Description(documentation.Section(3, "GET /task").Body)
			op.Query(jsonschema.MustFor[schema.TaskListRequest]())
			op.JSONResponse(http.StatusOK, jsonschema.MustFor[schema.TaskList](), "List of tasks")
			op.ErrorResponse(http.StatusBadRequest, "Invalid request")
		})
	})
}

func taskGetHandler(manager *task.Manager, router *httprouter.Router, documentation *openapi.MarkdownDoc) error {
	return router.Register("task/{id}", jsonschema.MustFor[taskId](), func(path httprequest.PathItem) {
		path.Tag("Task")

		// GET
		path.Get(func(w http.ResponseWriter, r *http.Request) {
			if id, err := pathId(r); err != nil {
				httpError(w, err, r.PathValue("id"))
			} else if record, err := manager.Get(r.Context(), id); err != nil {
				httpError(w, err, id.String())
			} else {
				httpresponse.JSON(w, http.StatusOK, httprequest.Indent(r), record)
			}
		}, func(op httprequest.PathOperation) {
			op.Summary("Get Task")
			op.Description(documentation.Section(3, "GET /task/{id}").Body)
			op.JSONResponse(http.StatusOK, jsonschema.MustFor[schema.Task](), "Task")
			op.ErrorResponse(http.StatusBadRequest, "Invalid id")
			op.ErrorResponse(http.StatusNotFound, "Task not found")
		})

		// DELETE
		path.Delete(func(w http.ResponseWriter, r *http.Request) {
			if id, err := pathId(r); err != nil {
				httpError(w, err, r.PathValue("id"))
			} else if record, err := manager.Delete(r.Context(), id); err != nil {
				httpError(w, err, id.String())
			} else {
				httpresponse.JSON(w, http.StatusOK, httprequest.Indent(r), record)
			}
		}, func(op httprequest.PathOperation) {
			op.Summary("Delete Task")
			op.Description(documentation.Section(3, "DELETE /task/{id}").Body)
			op.JSONResponse(http.StatusOK, jsonschema.MustFor[schema.Task](), "Task")
			op.ErrorResponse(http.StatusBadRequest, "Invalid id")
			op.ErrorResponse(http.StatusNotFound, "Task not found")
			op.ErrorResponse(http.StatusConflict, "Task is running")
		})
	})
}

func taskCancelHandler(manager *task.Manager, router *httprouter.Router, documentation *openapi.MarkdownDoc) error {
	return router.Register("task/{id}/cancel", jsonschema.MustFor[taskId](), func(path httprequest.PathItem) {
		path.Tag("Task")

		// POST
		path.Post(func(w http.ResponseWriter, r *http.Request) {
			if id, err := pathId(r); err != nil {
				httpError(w, err, r.PathValue("id"))
			} else if record, err := manager.Cancel(r.Context(), id); err != nil {
				httpError(w, err, id.String())
			} else {
				httpresponse.JSON(w, http.StatusOK, httprequest.Indent(r), record)
			}
		}, func(op httprequest.PathOperation) {
			op.Summary("Cancel Task")
			op.Description(documentation.Section(3, "POST /task/{id}/cancel").Body)
			op.JSONResponse(http.StatusOK, jsonschema.MustFor[schema.Task](), "Task")
			op.ErrorResponse(http.StatusBadRequest, "Invalid id")
			op.ErrorResponse(http.StatusNotFound, "Task not found")
			op.ErrorResponse(http.StatusConflict, "Task has finished")
		})
	})
}

// pathId returns the task's id in the path. Returns ErrBadRequest when it
// isn't a UUID.
func pathId(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.UUID{}, httpresponse.ErrBadRequest.Withf("invalid task id: %w", errors.Unwrap(err))
	}
	return id, nil
}
