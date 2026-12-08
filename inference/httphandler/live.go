package httphandler

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	inference "github.com/mutablelogic/go-whisper/inference"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// socketEvents writes events to a WebSocket, as JSON text messages
type socketEvents struct {
	sync.Mutex
	ws httpresponse.WebSocket
}

// socketEvent is an event, as a WebSocket's message
type socketEvent struct {
	Event string `json:"event"`
	Data  any    `json:"data,omitempty"`
}

// statusError is an error response, as an error with its status, which
// the connection is closed with
type statusError struct {
	status httpresponse.Err
	reason string
}

// socketAudio is the audio from a WebSocket's binary messages, which are
// samples, after a WAV header which describes them. Reads are interrupted
// when its read deadline is set, as the task is cancelled.
type socketAudio struct {
	*io.PipeReader
	w *io.PipeWriter
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	// liveSampleRate is the sample rate of live audio, as mono signed
	// 16-bit little-endian samples
	liveSampleRate = 16000

	// liveWindow and liveGap are the window and gap of live audio, unless
	// the request sets them, so its text is returned soon after it's
	// spoken: at most a window later, and a gap after a pause
	liveWindow = "10s"
	liveGap    = "500ms"
)

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// liveHandler transcribes or translates live audio from a WebSocket, with
// the request in the query, as the POST's is. The client sends the audio
// as binary messages of mono signed 16-bit little-endian samples at 16 kHz,
// and an empty one when it ends. The server sends the events of a stream,
// as JSON text messages, and closes the connection after done, or with the
// error's status.
func liveHandler(manager *inference.Manager, kind schema.Capability) httpresponse.WebSocketHandlerFunc {
	return func(r *http.Request, ws httpresponse.WebSocket) error {
		ctx := ws.(httpresponse.WebSocketConn).Context()
		audio := newSocketAudio(ctx, ws)
		defer audio.Close()

		// Run the task until the audio ends
		query := r.URL.Query()
		if !query.Has("window") {
			query.Set("window", liveWindow)
		}
		if !query.Has("gap") {
			query.Set("gap", liveGap)
		}
		events := &socketEvents{ws: ws}
		t := &transcription{manager: manager, kind: kind, events: events}
		if err := t.run(ctx, query, audio); err != nil {
			response := gowhisper.ErrResponse(err)
			events.Write(schema.EventError, response)
			return statusError{status: httpresponse.Err(response.Code), reason: response.Reason}
		}
		done := *t.result
		done.Segments = nil
		events.Write(schema.EventDone, done)
		return nil
	}
}

// Write sends an event, with one data object. An error is ignored: the
// connection closes, so the task does.
func (e *socketEvents) Write(name string, data ...any) {
	event := socketEvent{Event: name}
	if len(data) > 0 {
		event.Data = data[0]
	}
	message, err := json.Marshal(event)
	if err != nil {
		return
	}
	e.Lock()
	defer e.Unlock()
	_ = e.ws.Send(httpresponse.WebSocketMessage{Data: message})
}

// newSocketAudio returns the audio of a WebSocket's binary messages, which
// are read until an empty one, or the context is done
func newSocketAudio(ctx context.Context, ws httpresponse.WebSocket) *socketAudio {
	r, w := io.Pipe()
	audio := &socketAudio{PipeReader: r, w: w}
	go audio.copy(ctx, ws)
	return audio
}

// copy writes the messages to the pipe, after a WAV header, until the
// audio ends, or there's an error
func (a *socketAudio) copy(ctx context.Context, ws httpresponse.WebSocket) {
	if _, err := a.w.Write(wavHeader(liveSampleRate)); err != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			a.w.CloseWithError(ctx.Err())
			return
		case message, ok := <-ws.Recv():
			switch {
			case !ok:
				a.w.CloseWithError(httpresponse.ErrBadRequest.With("connection closed before the audio ended"))
				return
			case !message.Binary:
				a.w.CloseWithError(httpresponse.ErrBadRequest.With("audio must be binary messages"))
				return
			case len(message.Data) == 0:
				// The audio has ended
				a.w.Close()
				return
			}
			if _, err := a.w.Write(message.Data); err != nil {
				return
			}
		}
	}
}

// SetReadDeadline interrupts a read, and closes the audio, as the task is
// cancelled
func (a *socketAudio) SetReadDeadline(time.Time) error {
	return a.PipeReader.CloseWithError(os.ErrDeadlineExceeded)
}

// Error returns the reason
func (e statusError) Error() string { return e.reason }

// Unwrap returns the status
func (e statusError) Unwrap() error { return e.status }

///////////////////////////////////////////////////////////////////////////////
// PRIVATE FUNCTIONS

// wavHeader returns the header of a WAV file of mono signed 16-bit
// little-endian samples at the sample rate, whose length isn't known, so
// it's the most a header can say
func wavHeader(sampleRate uint32) []byte {
	const (
		channels      = 1
		bitsPerSample = 16
		unknown       = 0xFFFFFFFF
	)
	blockAlign := uint16(channels * bitsPerSample / 8)
	header := make([]byte, 0, 44)
	header = append(header, "RIFF"...)
	header = binary.LittleEndian.AppendUint32(header, unknown)
	header = append(header, "WAVEfmt "...)
	header = binary.LittleEndian.AppendUint32(header, 16) // The size of the format
	header = binary.LittleEndian.AppendUint16(header, 1)  // PCM
	header = binary.LittleEndian.AppendUint16(header, channels)
	header = binary.LittleEndian.AppendUint32(header, sampleRate)
	header = binary.LittleEndian.AppendUint32(header, sampleRate*uint32(blockAlign))
	header = binary.LittleEndian.AppendUint16(header, blockAlign)
	header = binary.LittleEndian.AppendUint16(header, bitsPerSample)
	header = append(header, "data"...)
	header = binary.LittleEndian.AppendUint32(header, unknown)
	return header
}
