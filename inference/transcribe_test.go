package inference_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	inference "github.com/mutablelogic/go-whisper/inference"
	schema "github.com/mutablelogic/go-whisper/schema"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
)

func Test_Transcribe_001(t *testing.T) {
	// A transcription runs on the task manager with the engine which has
	// the model, and its record has its request and progress
	assert := assert.New(t)
	a, b := test.NewEngine("a", "one"), test.NewEngine("b", "two")
	manager := newManager(t, a, b)

	var segments []*schema.Segment
	req := schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "two"}, Diarize: new(bool)}
	record, err := manager.Transcribe(context.Background(), strings.NewReader("one\ntwo\nthree"), req, func(s *schema.Segment) error {
		segments = append(segments, s)
		return nil
	})
	if !assert.NoError(err) {
		t.FailNow()
	}
	assert.Equal(string(schema.CapabilityTranscribe), record.Kind)
	assert.Equal(schema.StateQueued, record.State)

	record = wait(t, manager, record)
	assert.Equal(schema.StateDone, record.State)
	assert.JSONEq(`{"model":"two","diarize":false}`, string(record.Request))
	assert.Equal(&schema.Progress{Current: 3000}, record.Progress)
	assert.Equal(0, a.Loads())
	assert.Equal([]any{req}, b.Requests())
	if assert.Len(segments, 3) {
		assert.Equal(" three", segments[2].Text)
	}
}

func Test_Transcribe_002(t *testing.T) {
	// A translation, without a function
	assert := assert.New(t)
	a := test.NewEngine("a", "one")
	manager := newManager(t, a)
	req := schema.TranslateRequest{Model: "one", Language: new(string)}
	record, err := manager.Translate(context.Background(), strings.NewReader("un\ndeux"), req, nil)
	if !assert.NoError(err) {
		t.FailNow()
	}
	assert.Equal(string(schema.CapabilityTranslate), record.Kind)
	record = wait(t, manager, record)
	assert.Equal(schema.StateDone, record.State)
	assert.Equal(&schema.Progress{Current: 2000}, record.Progress)
	assert.Equal([]any{req}, a.Requests())
}

func Test_Transcribe_003(t *testing.T) {
	// A task isn't added without a model which can do it, and fails when
	// the model's instance can't
	assert := assert.New(t)
	a := test.NewEngine("a", "one", test.ModelTranscriber, test.ModelFail, test.ModelNone)
	a.SetCapabilities("one", schema.CapabilityTranscribe)
	manager := newManager(t, a)
	ctx := context.Background()
	r := strings.NewReader("")

	_, err := manager.Transcribe(ctx, r, schema.TranscribeRequest{}, nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	_, err = manager.Transcribe(ctx, r, schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "two"}}, nil)
	assert.ErrorIs(err, httpresponse.ErrNotFound)
	_, err = manager.Translate(ctx, r, schema.TranslateRequest{Model: "two"}, nil)
	assert.ErrorIs(err, httpresponse.ErrNotFound)
	_, err = manager.Translate(ctx, r, schema.TranslateRequest{Model: "one"}, nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)

	// A language the model doesn't support, by code or name
	a.SetLanguages("one", "en", "de")
	in := func(language string) schema.TranscribeRequest {
		return schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "one", Language: &language}}
	}
	for _, language := range []string{"fr", "French"} {
		_, err = manager.Transcribe(ctx, r, in(language), nil)
		assert.ErrorIs(err, httpresponse.ErrBadRequest, language)
	}
	for _, language := range []string{"de", "German", "en-gb", "auto"} {
		record, err := manager.Transcribe(ctx, strings.NewReader("one"), in(language), nil)
		if assert.NoError(err, language) {
			assert.Equal(schema.StateDone, wait(t, manager, record).State)
		}
	}
	a.SetCapabilities("one", schema.CapabilityTranscribe, schema.CapabilityTranslate)
	language := "fr"
	_, err = manager.Translate(ctx, r, schema.TranslateRequest{Model: "one", Language: &language}, nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	a.SetCapabilities("one", schema.CapabilityTranscribe)

	// Diarizing needs a model which diarizes, unless it's false
	diarize := func(model string, v bool) schema.TranscribeRequest {
		return schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: model}, Diarize: &v}
	}
	_, err = manager.Transcribe(ctx, r, diarize("one", true), nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	for _, req := range []schema.TranscribeRequest{diarize("one", false), diarize(test.ModelTranscriber, true)} {
		record, err := manager.Transcribe(ctx, strings.NewReader("one"), req, nil)
		if assert.NoError(err) {
			assert.Equal(schema.StateDone, wait(t, manager, record).State)
		}
	}

	// The instance can't do it, or the model doesn't load
	failed := func(record *schema.Task, err error) *httpresponse.ErrResponse {
		if !assert.NoError(err) {
			return &httpresponse.ErrResponse{}
		}
		record = wait(t, manager, record)
		assert.Equal(schema.StateError, record.State)
		if !assert.NotNil(record.Error) {
			return &httpresponse.ErrResponse{}
		}
		return record.Error
	}
	if e := failed(manager.Translate(ctx, r, schema.TranslateRequest{Model: test.ModelTranscriber}, nil)); assert.Equal(http.StatusBadRequest, e.Code) {
		assert.Contains(e.Reason, "doesn't translate")
	}
	if e := failed(manager.Transcribe(ctx, r, schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: test.ModelNone}}, nil)); assert.Equal(http.StatusBadRequest, e.Code) {
		assert.Contains(e.Reason, "doesn't transcribe")
	}
	if e := failed(manager.Transcribe(ctx, r, schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: test.ModelFail}}, nil)); assert.Equal(http.StatusInternalServerError, e.Code) {
		assert.Contains(e.Reason, "can't load")
	}
}

func Test_Transcribe_004(t *testing.T) {
	// fn's error fails the task, and the reader isn't closed
	assert := assert.New(t)
	manager := newManager(t, test.NewEngine("a", "one"))
	req := schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "one"}}
	r := test.NewReader(strings.NewReader("one\ntwo"))
	var mu sync.Mutex
	var segments int
	record, err := manager.Transcribe(context.Background(), r, req, func(s *schema.Segment) error {
		mu.Lock()
		defer mu.Unlock()
		segments++
		if s.Id == 1 {
			return errors.New("stop")
		}
		return nil
	})
	if !assert.NoError(err) {
		t.FailNow()
	}
	record = wait(t, manager, record)
	assert.Equal(schema.StateError, record.State)
	if assert.NotNil(record.Error) {
		assert.Equal(http.StatusInternalServerError, record.Error.Code)
		assert.Contains(record.Error.Reason, "stop")
	}
	assert.Equal(&schema.Progress{Current: 1000}, record.Progress)
	assert.Equal(2, segments)
	assert.Zero(r.Closed())
}

func Test_Transcribe_005(t *testing.T) {
	// Cancelling a task interrupts a read of its audio which waits, when
	// the reader has a read deadline
	assert := assert.New(t)
	manager := newManager(t, test.NewEngine("a", "one"))
	r := &stalled{data: "one\n", waiting: make(chan struct{}), deadline: make(chan struct{})}
	t.Cleanup(func() { r.SetReadDeadline(time.Now()) }) // Before the manager stops, when the task wasn't cancelled
	record, err := manager.Transcribe(context.Background(), r, schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "one"}}, nil)
	if !assert.NoError(err) {
		t.FailNow()
	}
	<-r.waiting
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	record, err = manager.Tasks().Cancel(ctx, record.Id)
	if assert.NoError(err) {
		assert.Equal(schema.StateCancelled, record.State)
	}
}

// stalled is audio which stops after its data, until its read deadline is
// set
type stalled struct {
	data     string
	waiting  chan struct{} // Closed when a read waits
	deadline chan struct{} // Closed when the read deadline is set
	once     sync.Once
}

func (s *stalled) Read(p []byte) (int, error) {
	if s.data != "" {
		n := copy(p, s.data)
		s.data = s.data[n:]
		return n, nil
	}
	close(s.waiting)
	<-s.deadline
	return 0, os.ErrDeadlineExceeded
}

func (s *stalled) SetReadDeadline(time.Time) error {
	s.once.Do(func() { close(s.deadline) })
	return nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// newManager returns a manager of the engines, closed after the test
func newManager(t *testing.T, engines ...*test.Engine) *inference.Manager {
	t.Helper()
	opts := make([]inference.Opt, 0, len(engines))
	for _, engine := range engines {
		opts = append(opts, inference.WithEngine(engine))
	}
	manager, err := inference.New(t.TempDir(), test.NewTaskManager(t), opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { manager.Close() })
	return manager
}

// wait returns a task's record once it's finished
func wait(t *testing.T, manager *inference.Manager, record *schema.Task) *schema.Task {
	t.Helper()
	record, err := manager.Tasks().Wait(context.Background(), record.Id)
	if err != nil {
		t.Fatal(err)
	}
	return record
}
