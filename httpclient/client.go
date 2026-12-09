// Package httpclient is a client of the server's HTTP API, for models,
// transcriptions, speech, voices and tasks, which needs none of the
// engines' libraries
package httpclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	// Packages
	client "github.com/mutablelogic/go-client"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Client is a client of the server's HTTP API, which wraps the base HTTP
// client, with typed methods for its requests
type Client struct {
	*client.Client
}

// ProgressFn is called with the progress of a model's pull. An error stops
// the pull.
type ProgressFn func(schema.Progress) error

// SegmentFn is called with each segment of a transcription or translation,
// as it's made. An error stops it, and cancels its task.
type SegmentFn func(*schema.Segment) error

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// New returns a client of the server's API, at the URL, which is the
// server's API endpoint, such as http://localhost:8081/api, with the
// options
func New(url string, opts ...client.ClientOpt) (*Client, error) {
	c, err := client.New(append(opts, client.OptEndpoint(url))...)
	if err != nil {
		return nil, err
	}
	return &Client{Client: c}, nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// stream makes a request whose response is server-sent events, and calls
// the function of each event's name with the event. An error event returns
// its error response. A function's error is kept, as go-client ends a
// stream without an error when a callback's error is io.EOF.
func (c *Client) stream(ctx context.Context, payload client.Payload, fns map[string]func(client.TextStreamEvent) error, opts ...client.RequestOpt) error {
	var result error
	callback := func(event client.TextStreamEvent) error {
		if event.Event == schema.EventError {
			var response httpresponse.ErrResponse
			if err := event.Json(&response); err != nil {
				return fmt.Errorf("malformed error event: %w", err)
			} else if response.Code == 0 {
				response.Code = http.StatusInternalServerError
			}
			result = response
			return nil
		}
		if fn, ok := fns[event.Event]; ok {
			if err := fn(event); err != nil {
				result = err
				return err
			}
		}
		return nil
	}
	if err := c.DoWithContext(ctx, payload, nil, append(opts, client.OptTextStreamCallback(callback), client.OptNoTimeout())...); err != nil {
		return err
	}
	return result
}

// decode returns an event's data as a T
func decode[T any](event client.TextStreamEvent) (*T, error) {
	var v T
	if err := event.Json(&v); err != nil {
		return nil, fmt.Errorf("malformed %s event: %w", event.Event, err)
	}
	return &v, nil
}

// errNoResult is the error of a stream which ends without its result
var errNoResult = errors.New("the stream ended without a result")
