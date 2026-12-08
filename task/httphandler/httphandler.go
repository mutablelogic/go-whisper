// Package httphandler serves the task manager over HTTP: tasks' records,
// which are listed, got, cancelled and deleted
package httphandler

import (
	_ "embed"
	"errors"
	"net/http"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	httprouter "github.com/mutablelogic/go-server/pkg/httprouter"
	openapi "github.com/mutablelogic/go-server/pkg/openapi"
	gowhisper "github.com/mutablelogic/go-whisper"
	task "github.com/mutablelogic/go-whisper/task"
)

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

//go:embed README.md
var readme []byte

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// RegisterHandlers registers the HTTP handlers for the manager's tasks with
// the router
func RegisterHandlers(manager *task.Manager, router *httprouter.Router) error {
	if manager == nil || router == nil {
		return httpresponse.ErrBadRequest.With("no manager or router")
	}
	var documentation = openapi.ParseMarkdown(readme)
	router.Spec().AddTag("Task", documentation.Section(2, "Task Operations").Body)
	router.Spec().AddTagGroup("Tasks", "Task")
	return errors.Join(
		taskListHandler(manager, router, documentation),
		taskGetHandler(manager, router, documentation),
		taskCancelHandler(manager, router, documentation),
	)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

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
