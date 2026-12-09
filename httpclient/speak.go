package httpclient

import (
	"context"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	// Packages
	client "github.com/mutablelogic/go-client"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Audio is the audio a server spoke
type Audio struct {
	ContentType string // Such as audio/wav, audio/pcm or audio/mpeg
	SampleRate  int    // Of PCM, in Hz: WAV has it in its header
	Channels    int    // Of PCM: WAV has it in its header
	Size        int64  // In bytes
}

// audioWriter writes a response's audio to a writer
type audioWriter struct {
	w     io.Writer
	audio Audio
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Speak speaks the request's text with its model, and writes the audio to
// w as it's spoken, in the request's format, WAV by default. It isn't timed
// out, but is cancelled with the context, which cancels its task. An error
// after the audio has started ends it early.
func (c *Client) Speak(ctx context.Context, req schema.SpeakRequest, w io.Writer) (*Audio, error) {
	if w == nil {
		return nil, httpresponse.ErrBadRequest.With("no writer")
	} else if strings.TrimSpace(req.Model) == "" {
		return nil, httpresponse.ErrBadRequest.With("no model")
	}
	body, err := client.NewJSONRequestEx(http.MethodPost, req, types.ContentTypeAny)
	if err != nil {
		return nil, err
	}
	response := &audioWriter{w: w}
	if err := c.DoWithContext(ctx, body, response, client.OptPath("speak"), client.OptNoTimeout()); err != nil {
		return nil, err
	}
	return &response.audio, nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// Unmarshal writes the audio, as it's read
func (a *audioWriter) Unmarshal(header http.Header, r io.Reader) error {
	mediaType, params, err := mime.ParseMediaType(header.Get(types.ContentTypeHeader))
	if err != nil {
		return httpresponse.ErrGatewayError.Withf("audio's content type: %v", err)
	}
	a.audio.ContentType = mediaType
	if v, ok := params["rate"]; ok {
		a.audio.SampleRate, _ = strconv.Atoi(v)
	}
	if v, ok := params["channels"]; ok {
		a.audio.Channels, _ = strconv.Atoi(v)
	}
	a.audio.Size, err = io.Copy(a.w, r)
	return err
}
