package httpclient

import (
	"context"
	"strings"

	// Packages
	client "github.com/mutablelogic/go-client"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// ListModels returns the models which match the request: those in the
// engines' catalogs, then those which are only pulled
func (c *Client) ListModels(ctx context.Context, req schema.ModelListRequest) (*schema.ModelWithStatusList, error) {
	var response schema.ModelWithStatusList
	if err := c.DoWithContext(ctx, client.MethodGet, &response, client.OptPath("model"), client.OptQuery(req.Query())); err != nil {
		return nil, err
	}
	return &response, nil
}

// GetModel returns a model, whether it's pulled, and whether it's loaded
func (c *Client) GetModel(ctx context.Context, id string) (*schema.ModelWithStatus, error) {
	return c.modelDo(ctx, client.MethodGet, id)
}

// PullModel pulls the request's model into the server's cache, unless
// it's there, and loads it when the request keeps it alive, and returns
// it. It isn't timed out, as models can be large, but is cancelled with
// the context. When fn isn't nil, it's called with the pull's progress.
func (c *Client) PullModel(ctx context.Context, req schema.ModelPullRequest, fn ProgressFn) (*schema.ModelWithStatus, error) {
	req.Model = strings.TrimSpace(req.Model)
	if req.Model == "" {
		return nil, httpresponse.ErrBadRequest.With("no model")
	}
	body, err := client.NewJSONRequest(req)
	if err != nil {
		return nil, err
	}

	// Without progress, the response is the model
	if fn == nil {
		var response schema.ModelWithStatus
		if err := c.DoWithContext(ctx, body, &response, client.OptPath("model"), client.OptNoTimeout()); err != nil {
			return nil, err
		}
		return &response, nil
	}

	// With it, progress events, then the model
	var model *schema.ModelWithStatus
	if err := c.stream(ctx, body, map[string]func(client.TextStreamEvent) error{
		schema.EventProgress: func(event client.TextStreamEvent) error {
			progress, err := decode[schema.Progress](event)
			if err != nil {
				return err
			}
			return fn(*progress)
		},
		schema.EventDone: func(event client.TextStreamEvent) (err error) {
			model, err = decode[schema.ModelWithStatus](event)
			return err
		},
	}, client.OptPath("model"), client.OptReqHeader(types.ContentAcceptHeader, types.ContentTypeTextStream)); err != nil {
		return nil, err
	} else if model == nil {
		return nil, errNoResult
	}
	return model, nil
}

// DeleteModel unloads a model, deletes it from the server's cache, and
// returns it
func (c *Client) DeleteModel(ctx context.Context, id string) (*schema.ModelWithStatus, error) {
	return c.modelDo(ctx, client.MethodDelete, id)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// modelDo makes a request of a model, and returns it
func (c *Client) modelDo(ctx context.Context, payload client.Payload, id string) (*schema.ModelWithStatus, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, httpresponse.ErrBadRequest.With("no model")
	}
	var response schema.ModelWithStatus
	if err := c.DoWithContext(ctx, payload, &response, client.OptPath("model", id)); err != nil {
		return nil, err
	}
	return &response, nil
}
