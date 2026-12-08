package httphandler_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	// Packages
	websocket "github.com/coder/websocket"
	httphandler "github.com/mutablelogic/go-whisper/inference/httphandler"
	schema "github.com/mutablelogic/go-whisper/schema"
	task "github.com/mutablelogic/go-whisper/task"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

const liveTimeout = 5 * time.Second

// liveEvent is an event from a WebSocket
type liveEvent struct {
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
}

func Test_Live_001(t *testing.T) {
	// Live audio is transcribed with the values in the query, and the
	// connection is closed after the result
	assert := assert.New(t)
	server := newServer(t)
	conn := dialLive(t, server.URL+"/api/transcribe?model=one&language=fr")
	sendAudio(t, conn, "hello\n", "world\n", "")
	events, code := readLive(t, conn)
	assert.Equal(websocket.StatusNormalClosure, code)
	if assert.Equal([]string{schema.EventTask, schema.EventPartial, schema.EventSegment, schema.EventPartial, schema.EventSegment, schema.EventDone}, liveNames(events)) {
		var partial, segment schema.Segment
		require.NoError(t, json.Unmarshal(events[1].Data, &partial))
		assert.True(partial.Partial)
		require.NoError(t, json.Unmarshal(events[2].Data, &segment))
		assert.Equal(" hello", segment.Text)
		assert.False(segment.Partial)
		var result schema.Transcription
		require.NoError(t, json.Unmarshal(events[5].Data, &result))
		assert.Equal("transcribe", result.Task)
		assert.Equal("fr", result.Language)
		assert.Equal("hello world", result.Text)
		assert.Empty(result.Segments)
	}
}

func Test_Live_002(t *testing.T) {
	// Live audio is translated
	assert := assert.New(t)
	server := newServer(t)
	conn := dialLive(t, server.URL+"/api/translate?model=one")
	sendAudio(t, conn, "hello\nwor", "ld\n", "")
	events, code := readLive(t, conn)
	assert.Equal(websocket.StatusNormalClosure, code)
	if assert.Len(events, 6) {
		var result schema.Transcription
		require.NoError(t, json.Unmarshal(events[5].Data, &result))
		assert.Equal("translate", result.Task)
		assert.Equal("HELLO WORLD", result.Text)
	}
}

func Test_Live_003(t *testing.T) {
	// An error is an error event, and the connection is closed with 4000
	// plus its status
	assert := assert.New(t)
	server := newServer(t)
	for path, status := range map[string]int{
		"/api/transcribe?model=none":   http.StatusNotFound,
		"/api/translate?model=two":     http.StatusBadRequest,
		"/api/transcribe?diarize=what": http.StatusBadRequest,
	} {
		conn := dialLive(t, server.URL+path)
		events, code := readLive(t, conn)
		assert.Equal(websocket.StatusCode(4000+status), code, path)
		if assert.Equal([]string{schema.EventError}, liveNames(events), path) {
			assert.Contains(string(events[0].Data), `"code":`, path)
		}
	}
}

func Test_Live_004(t *testing.T) {
	// A text message isn't audio
	assert := assert.New(t)
	server := newServer(t)
	conn := dialLive(t, server.URL+"/api/transcribe?model=one")
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	require.NoError(t, conn.Write(ctx, websocket.MessageText, []byte("hello")))
	events, code := readLive(t, conn)
	assert.Equal(websocket.StatusCode(4000+http.StatusBadRequest), code)
	if names := liveNames(events); assert.NotEmpty(names) {
		assert.Equal(schema.EventError, names[len(names)-1])
	}
}

func Test_Live_005(t *testing.T) {
	// Closing the connection before the audio ends cancels the task, which
	// finishes
	assert := assert.New(t)
	server := newServer(t)
	conn := dialLive(t, server.URL+"/api/transcribe?model=one")
	sendAudio(t, conn, "hello\n")

	// Read the task's event, then close the connection
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	_, data, err := conn.Read(ctx)
	require.NoError(t, err)
	var event liveEvent
	require.NoError(t, json.Unmarshal(data, &event))
	require.Equal(t, schema.EventTask, event.Event)
	var task schema.Task
	require.NoError(t, json.Unmarshal(event.Data, &task))
	require.NoError(t, conn.CloseNow())

	record, err := server.manager.Tasks().Wait(ctx, task.Id)
	if assert.NoError(err) {
		assert.True(record.State.Finished())
		assert.NotEqual(schema.StateDone, record.State)
	}
}

func Test_Live_006(t *testing.T) {
	// A GET which isn't a WebSocket's is an error
	assert := assert.New(t)
	server := newServer(t)
	status, _ := do(t, http.MethodGet, server.URL+"/api/transcribe?model=one", "", nil)
	assert.GreaterOrEqual(status, 400)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE FUNCTIONS

// dialLive opens a WebSocket
func dialLive(t *testing.T, url string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(url, "http"), nil)
	require.NoError(t, err)
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

// sendAudio sends each piece of audio as a binary message
func sendAudio(t *testing.T, conn *websocket.Conn, audio ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	for _, data := range audio {
		require.NoError(t, conn.Write(ctx, websocket.MessageBinary, []byte(data)))
	}
}

// readLive reads events until the connection is closed, and returns them,
// and the code it's closed with
func readLive(t *testing.T, conn *websocket.Conn) ([]liveEvent, websocket.StatusCode) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	var events []liveEvent
	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			var closeErr websocket.CloseError
			require.True(t, errors.As(err, &closeErr), err)
			return events, closeErr.Code
		}
		require.Equal(t, websocket.MessageText, typ)
		var event liveEvent
		require.NoError(t, json.Unmarshal(data, &event))
		events = append(events, event)
	}
}

// liveNames returns the names of the events
func liveNames(events []liveEvent) []string {
	names := make([]string, 0, len(events))
	for _, event := range events {
		names = append(names, event.Event)
	}
	return names
}

func Test_Live_007(t *testing.T) {
	// Live audio has a short window and gap, unless the query sets them
	assert := assert.New(t)
	server := newServer(t)
	for _, path := range []string{"/api/transcribe?model=one", "/api/transcribe?model=one&window=20s&gap=300ms"} {
		conn := dialLive(t, server.URL+path)
		sendAudio(t, conn, "hello\n", "")
		_, code := readLive(t, conn)
		assert.Equal(websocket.StatusNormalClosure, code, path)
	}
	requests := server.engine.Requests()
	if assert.Len(requests, 2) {
		got := map[time.Duration]time.Duration{}
		for _, r := range requests {
			req := r.(schema.TranscribeRequest)
			if assert.NotNil(req.Window) && assert.NotNil(req.Gap) {
				got[*req.Window] = *req.Gap
			}
			if assert.NotNil(req.Step) {
				assert.Equal(time.Second, *req.Step)
			}
		}
		assert.Equal(map[time.Duration]time.Duration{10 * time.Second: 500 * time.Millisecond, 20 * time.Second: 300 * time.Millisecond}, got)
	}
}

func Test_Live_008(t *testing.T) {
	// A client which goes away while its task is queued, behind another,
	// is seen, so its task is cancelled
	assert := assert.New(t)
	server := newServer(t, task.WithConcurrency(1))

	// The first session holds the only task, until its audio ends
	first := dialLive(t, server.URL+"/api/transcribe?model=one")
	sendAudio(t, first, "hello\n")
	firstTask := readTask(t, first)

	// The second is queued, and goes away after sending audio
	second := dialLive(t, server.URL+"/api/transcribe?model=one")
	sendAudio(t, second, "world\n")
	secondTask := readTask(t, second)
	require.NoError(t, second.CloseNow())
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	record, err := server.manager.Tasks().Wait(ctx, secondTask.Id)
	if assert.NoError(err) {
		assert.Equal(schema.StateCancelled, record.State)
	}

	// The first finishes
	sendAudio(t, first, "")
	_, code := readLive(t, first)
	assert.Equal(websocket.StatusNormalClosure, code)
	record, err = server.manager.Tasks().Wait(ctx, firstTask.Id)
	if assert.NoError(err) {
		assert.Equal(schema.StateDone, record.State)
	}
}

func Test_Live_009(t *testing.T) {
	// Too much audio waiting, as the task is queued, ends the session
	assert := assert.New(t)
	defer httphandler.SetLiveBacklog(100)()
	server := newServer(t, task.WithConcurrency(1))
	first := dialLive(t, server.URL+"/api/transcribe?model=one")
	sendAudio(t, first, "hello\n")
	readTask(t, first)

	second := dialLive(t, server.URL+"/api/transcribe?model=one")
	sendAudio(t, second, strings.Repeat("x", 101))
	events, code := readLive(t, second)
	assert.Equal(websocket.StatusCode(4000+http.StatusServiceUnavailable), code)
	if names := liveNames(events); assert.NotEmpty(names) {
		assert.Equal(schema.EventError, names[len(names)-1])
		assert.Contains(string(events[len(events)-1].Data), "waiting to be transcribed")
	}
	sendAudio(t, first, "")
	readLive(t, first)
}

// readTask reads the task's event
func readTask(t *testing.T, conn *websocket.Conn) schema.Task {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	_, data, err := conn.Read(ctx)
	require.NoError(t, err)
	var event liveEvent
	require.NoError(t, json.Unmarshal(data, &event))
	require.Equal(t, schema.EventTask, event.Event)
	var task schema.Task
	require.NoError(t, json.Unmarshal(event.Data, &task))
	return task
}
