package httphandler

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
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
	ws httpresponse.WebSocketConn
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
// samples, after a WAV header which describes them. The messages are read
// as they arrive, whether or not the audio is, so a client which goes away
// is seen while its task is queued, into a buffer of at most liveBacklog
// bytes.
type socketAudio struct {
	mu   sync.Mutex
	cond *sync.Cond
	buf  bytes.Buffer // Received, and not yet read
	err  error        // Why the audio ended: io.EOF, after what's buffered, or else straight away
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	// liveSampleRate is the sample rate of live audio, as mono signed
	// 16-bit little-endian samples
	liveSampleRate = 16000

	// liveWindow, liveGap and liveStep are the window, gap and step of
	// live audio, unless the request sets them, so its text is returned
	// soon after it's spoken: at most a window later, and a gap after a
	// pause, with partial text each step while it's spoken
	liveWindow = "10s"
	liveGap    = "500ms"
	liveStep   = "1s"
)

var (
	// liveBacklog is the most audio which waits to be transcribed, in
	// bytes: a minute. More, as the task is queued, or slower than the
	// audio, ends it.
	liveBacklog = 60 * liveSampleRate * 2

	// liveWriteTimeout is how long an event waits to be sent, before the
	// connection is closed, as the client isn't reading them
	liveWriteTimeout = 30 * time.Second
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
		conn := ws.(httpresponse.WebSocketConn)

		// The audio's error, such as too much of it waiting, ends the task,
		// even when it's queued
		ctx, cancel := context.WithCancelCause(conn.Context())
		defer cancel(nil)
		audio := newSocketAudio()
		go audio.receive(ctx, conn, cancel)

		// Run the task until the audio ends
		query := r.URL.Query()
		if !query.Has("window") {
			query.Set("window", liveWindow)
		}
		if !query.Has("gap") {
			query.Set("gap", liveGap)
		}
		if !query.Has("step") {
			query.Set("step", liveStep)
		}
		events := &socketEvents{ws: conn}
		t := &transcription{manager: manager, kind: kind, events: events}
		if err := t.run(ctx, query, audio); err != nil {
			if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
				err = cause
			}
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

// Write sends an event, with one data object, or closes the connection
// when it can't be sent in time, as the client isn't reading. An error is
// ignored: the connection closes, so the task does.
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
	timeout := time.AfterFunc(liveWriteTimeout, func() { _ = e.ws.Close() })
	defer timeout.Stop()
	_ = e.ws.Send(httpresponse.WebSocketMessage{Data: message})
}

// newSocketAudio returns audio, which starts with a WAV header
func newSocketAudio() *socketAudio {
	a := new(socketAudio)
	a.cond = sync.NewCond(&a.mu)
	a.buf.Write(wavHeader(liveSampleRate))
	return a
}

// receive adds the messages to the audio, until an empty one ends it, or
// there's an error, which also cancels the context
func (a *socketAudio) receive(ctx context.Context, ws httpresponse.WebSocket, cancel context.CancelCauseFunc) {
	fail := func(err error) {
		a.end(err)
		cancel(err)
	}
	for {
		select {
		case <-ctx.Done():
			a.end(context.Cause(ctx))
			return
		case message, ok := <-ws.Recv():
			switch {
			case !ok:
				fail(httpresponse.ErrBadRequest.With("connection closed before the audio ended"))
				return
			case !message.Binary:
				fail(httpresponse.ErrBadRequest.With("audio must be binary messages"))
				return
			case len(message.Data) == 0:
				a.end(io.EOF)
				return
			}
			if err := a.add(message.Data); err != nil {
				fail(err)
				return
			}
		}
	}
}

// add appends samples to the audio, or returns an error when too many are
// waiting to be read
func (a *socketAudio) add(data []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err != nil {
		return a.err
	}
	if a.buf.Len()+len(data) > liveBacklog {
		return httpresponse.ErrServiceUnavailable.Withf("more than %v of audio is waiting to be transcribed", time.Duration(liveBacklog/2)*time.Second/liveSampleRate)
	}
	a.buf.Write(data)
	a.cond.Broadcast()
	return nil
}

// end ends the audio, with io.EOF after what's buffered, or else an error
// straight away, unless it's ended
func (a *socketAudio) end(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err == nil {
		a.err = err
		a.cond.Broadcast()
	}
}

// Read reads the audio, waiting for it to arrive
func (a *socketAudio) Read(p []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for a.buf.Len() == 0 && a.err == nil {
		a.cond.Wait()
	}
	if a.err != nil && !errors.Is(a.err, io.EOF) {
		return 0, a.err
	}
	if a.buf.Len() > 0 {
		return a.buf.Read(p)
	}
	return 0, a.err
}

// SetReadDeadline interrupts a read, and ends the audio, as the task is
// cancelled
func (a *socketAudio) SetReadDeadline(time.Time) error {
	a.end(os.ErrDeadlineExceeded)
	return nil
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
