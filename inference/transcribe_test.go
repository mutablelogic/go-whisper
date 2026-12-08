package inference_test

import (
	"context"
	"errors"
	"strings"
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
	// A transcription's segments, progress and results, with the engine
	// which has the model
	assert := assert.New(t)
	a, b := test.NewEngine("a", "one"), test.NewEngine("b", "two")
	manager, err := inference.New(test.NewTaskManager(t), inference.WithEngine(a, b))
	if !assert.NoError(err) {
		t.FailNow()
	}
	defer manager.Close()

	var segments []*schema.Segment
	req := schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "two"}, Diarize: new(bool)}
	task, err := manager.TranscribeTask(strings.NewReader("one\ntwo\nthree"), req, func(s *schema.Segment) error {
		segments = append(segments, s)
		return nil
	})
	if !assert.NoError(err) {
		t.FailNow()
	}
	assert.Equal(string(schema.CapabilityTranscribe), task.Kind())

	ctx := test.NewTaskContext(context.Background())
	if assert.NoError(task.Run(ctx)) {
		results := test.Results[schema.Transcription](ctx)
		assert.Equal(0, a.Loads())
		assert.Equal([]any{req}, b.Requests())
		assert.Len(segments, 3)
		assert.Equal([]uint64{1000, 2000, 3000}, ctx.Progresses())
		if assert.Len(results, 4) {
			// The first result is empty, and each is a copy
			assert.Equal(schema.Transcription{Task: "transcribe"}, results[0])
			assert.Equal("one", results[1].Text)
			assert.Len(results[1].Segments, 1)
			assert.Equal("one two", results[2].Text)
			last := results[3]
			assert.Equal("one two three", last.Text)
			assert.Equal(segments, last.Segments)
			assert.Equal(schema.Timestamp(3*time.Second), last.Duration)
		}
	}
	assert.NoError(task.Delete())
}

func Test_Transcribe_002(t *testing.T) {
	// A translation, without a function
	assert := assert.New(t)
	a := test.NewEngine("a", "one")
	manager, err := inference.New(test.NewTaskManager(t), inference.WithEngine(a))
	if !assert.NoError(err) {
		t.FailNow()
	}
	defer manager.Close()
	req := schema.TranslateRequest{Model: "one", Language: new(string)}
	task, err := manager.TranslateTask(strings.NewReader("un\ndeux"), req, nil)
	if !assert.NoError(err) {
		t.FailNow()
	}
	assert.Equal(string(schema.CapabilityTranslate), task.Kind())
	ctx := test.NewTaskContext(context.Background())
	assert.NoError(task.Run(ctx))
	if results := test.Results[schema.Transcription](ctx); assert.NotEmpty(results) {
		assert.Equal([]any{req}, a.Requests())
		last := results[len(results)-1]
		assert.Equal("translate", last.Task)
		assert.Equal("UN DEUX", last.Text)
		assert.Len(last.Segments, 2)
	}
}

func Test_Transcribe_003(t *testing.T) {
	// A task isn't made without a model which can do it, and doesn't run
	// when the model's instance can't
	assert := assert.New(t)
	a := test.NewEngine("a", "one", test.ModelTranscriber, test.ModelFail, test.ModelNone)
	a.SetCapabilities("one", schema.CapabilityTranscribe)
	manager, err := inference.New(test.NewTaskManager(t), inference.WithEngine(a))
	if !assert.NoError(err) {
		t.FailNow()
	}
	defer manager.Close()
	r := strings.NewReader("one")

	_, err = manager.TranscribeTask(r, schema.TranscribeRequest{}, nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	_, err = manager.TranscribeTask(r, schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "two"}}, nil)
	assert.ErrorIs(err, httpresponse.ErrNotFound)
	_, err = manager.TranslateTask(r, schema.TranslateRequest{Model: "two"}, nil)
	assert.ErrorIs(err, httpresponse.ErrNotFound)
	_, err = manager.TranslateTask(r, schema.TranslateRequest{Model: "one"}, nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)

	// Diarizing needs a model which diarizes, unless it's false
	diarize := func(model string, v bool) schema.TranscribeRequest {
		return schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: model}, Diarize: &v}
	}
	_, err = manager.TranscribeTask(r, diarize("one", true), nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	_, err = manager.TranscribeTask(r, diarize("one", false), nil)
	assert.NoError(err)
	_, err = manager.TranscribeTask(r, diarize(test.ModelTranscriber, true), nil)
	assert.NoError(err)

	task, err := manager.TranslateTask(r, schema.TranslateRequest{Model: test.ModelTranscriber}, nil)
	if assert.NoError(err) {
		assert.ErrorIs(task.Run(test.NewTaskContext(context.Background())), httpresponse.ErrBadRequest)
	}
	task, err = manager.TranscribeTask(r, schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: test.ModelNone}}, nil)
	if assert.NoError(err) {
		assert.ErrorIs(task.Run(test.NewTaskContext(context.Background())), httpresponse.ErrBadRequest)
	}
	task, err = manager.TranscribeTask(r, schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: test.ModelFail}}, nil)
	if assert.NoError(err) {
		assert.Error(task.Run(test.NewTaskContext(context.Background())))
	}
}

func Test_Transcribe_004(t *testing.T) {
	// fn's error stops the task, and the segment isn't in the result; a
	// cancelled context stops it; the reader isn't closed
	assert := assert.New(t)
	manager, err := inference.New(test.NewTaskManager(t), inference.WithEngine(test.NewEngine("a", "one")))
	if !assert.NoError(err) {
		t.FailNow()
	}
	defer manager.Close()
	req := schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "one"}}
	errStop := errors.New("stop")
	task, err := manager.TranscribeTask(strings.NewReader("one\ntwo"), req, func(s *schema.Segment) error {
		if s.Id == 1 {
			return errStop
		}
		return nil
	})
	if !assert.NoError(err) {
		t.FailNow()
	}
	ctx := test.NewTaskContext(context.Background())
	assert.ErrorIs(task.Run(ctx), errStop)
	if results := test.Results[schema.Transcription](ctx); assert.NotEmpty(results) {
		assert.Equal("one", results[len(results)-1].Text)
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	r := test.NewReader(strings.NewReader("one"))
	task, err = manager.TranscribeTask(r, req, nil)
	if assert.NoError(err) {
		assert.ErrorIs(task.Run(test.NewTaskContext(cancelled)), context.Canceled)
		assert.NoError(task.Delete())
		assert.Zero(r.Closed())
	}
}
