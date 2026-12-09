package httpclient

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"

	// Packages
	client "github.com/mutablelogic/go-client"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// ListVoices returns the stored voices which match the request
func (c *Client) ListVoices(ctx context.Context, req schema.VoiceListRequest) (*schema.VoiceList, error) {
	var response schema.VoiceList
	if err := c.DoWithContext(ctx, client.MethodGet, &response, client.OptPath("voice"), client.OptQuery(req.Query())); err != nil {
		return nil, err
	}
	return &response, nil
}

// GetVoice returns a stored voice
func (c *Client) GetVoice(ctx context.Context, name string) (*schema.Voice, error) {
	return c.voiceDo(ctx, client.MethodGet, name)
}

// CreateVoice stores a voice, from a clip read from r: a WAV, MP3 or FLAC
// file. r is closed when it's an io.Closer, as the request ends.
func (c *Client) CreateVoice(ctx context.Context, name string, meta schema.VoiceMeta, r io.Reader) (*schema.Voice, error) {
	if r == nil {
		return nil, httpresponse.ErrBadRequest.With("no clip")
	} else if name = strings.TrimSpace(name); name == "" {
		return nil, httpresponse.ErrBadRequest.With("no name")
	}
	query := url.Values{"name": {name}}
	for key, value := range map[string]string{"description": meta.Description, "transcript": meta.Transcript, "language": meta.Language} {
		if value != "" {
			query.Set(key, value)
		}
	}
	var response schema.Voice
	if err := c.DoWithContext(ctx, &audio{Reader: r, accept: types.ContentTypeJSON}, &response, client.OptPath("voice"), client.OptQuery(query)); err != nil {
		return nil, err
	}
	return &response, nil
}

// UpdateVoice replaces a stored voice's description, transcript and
// language, and returns it
func (c *Client) UpdateVoice(ctx context.Context, name string, meta schema.VoiceMeta) (*schema.Voice, error) {
	body, err := client.NewJSONRequestEx(http.MethodPatch, meta, types.ContentTypeJSON)
	if err != nil {
		return nil, err
	}
	return c.voiceDo(ctx, body, name)
}

// DeleteVoice deletes a stored voice, and returns it
func (c *Client) DeleteVoice(ctx context.Context, name string) (*schema.Voice, error) {
	return c.voiceDo(ctx, client.MethodDelete, name)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// voiceDo makes a request of a voice, and returns it
func (c *Client) voiceDo(ctx context.Context, payload client.Payload, name string) (*schema.Voice, error) {
	if name = strings.TrimSpace(name); name == "" {
		return nil, httpresponse.ErrBadRequest.With("no voice")
	}
	var response schema.Voice
	if err := c.DoWithContext(ctx, payload, &response, client.OptPath("voice", name)); err != nil {
		return nil, err
	}
	return &response, nil
}
