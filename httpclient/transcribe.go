package httpclient

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"

	// Packages
	client "github.com/mutablelogic/go-client"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// audio is a request whose body is audio, which is sent as it's read. It
// closes the reader when it's an io.Closer, so a cancelled request's
// upload doesn't wait on a reader which isn't read any more.
type audio struct {
	io.Reader
	accept string
	close  sync.Once
}

var _ client.Payload = (*audio)(nil)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Transcribe transcribes the audio read from r with the request's model,
// and returns the transcription. The audio is sent as it's read, and
// transcribed as it's sent, and isn't timed out, but is cancelled with the
// context, which cancels its task. r is closed when it's an io.Closer, as
// the request ends. When fn isn't nil, it's called with each
// segment as it's made.
func (c *Client) Transcribe(ctx context.Context, r io.Reader, req schema.TranscribeRequest, fn SegmentFn) (*schema.Transcription, error) {
	return c.transcribe(ctx, schema.CapabilityTranscribe, r, req.Model, req.Query(), fn)
}

// Translate translates the audio read from r into English, as Transcribe
// transcribes it
func (c *Client) Translate(ctx context.Context, r io.Reader, req schema.TranslateRequest, fn SegmentFn) (*schema.Transcription, error) {
	return c.transcribe(ctx, schema.CapabilityTranslate, r, req.Model, req.Query(), fn)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

func (c *Client) transcribe(ctx context.Context, kind schema.Capability, r io.Reader, model string, query map[string][]string, fn SegmentFn) (*schema.Transcription, error) {
	if r == nil {
		return nil, httpresponse.ErrBadRequest.With("no audio")
	} else if strings.TrimSpace(model) == "" {
		return nil, httpresponse.ErrBadRequest.With("no model")
	}
	opts := []client.RequestOpt{client.OptPath(string(kind)), client.OptQuery(query), client.OptNoTimeout()}

	// Without a function, the response is the transcription
	if fn == nil {
		var response schema.Transcription
		if err := c.DoWithContext(ctx, &audio{Reader: r, accept: types.ContentTypeJSON}, &response, opts...); err != nil {
			return nil, err
		}
		return &response, nil
	}

	// With it, a segment event for each segment, then the transcription,
	// without them
	var segments []*schema.Segment
	var result *schema.Transcription
	if err := c.stream(ctx, &audio{Reader: r, accept: types.ContentTypeTextStream}, map[string]func(client.TextStreamEvent) error{
		schema.EventSegment: func(event client.TextStreamEvent) error {
			segment, err := decode[schema.Segment](event)
			if err != nil {
				return err
			}
			segments = append(segments, segment)
			return fn(segment)
		},
		schema.EventDone: func(event client.TextStreamEvent) (err error) {
			result, err = decode[schema.Transcription](event)
			return err
		},
	}, opts...); err != nil {
		return nil, err
	} else if result == nil {
		return nil, errNoResult
	}
	result.Segments = segments
	return result, nil
}

///////////////////////////////////////////////////////////////////////////////
// PAYLOAD

func (a *audio) Method() string {
	return http.MethodPost
}

func (a *audio) Accept() string {
	return a.accept
}

func (a *audio) Type() string {
	return types.ContentTypeBinary
}

// Close closes the reader, once, when it's an io.Closer
func (a *audio) Close() (err error) {
	a.close.Do(func() {
		if closer, ok := a.Reader.(io.Closer); ok {
			err = closer.Close()
		}
	})
	return err
}
