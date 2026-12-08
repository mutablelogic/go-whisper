package inference_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	// Packages
	whisper "github.com/mutablelogic/go-whisper"
	inference "github.com/mutablelogic/go-whisper/inference"
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
)

///////////////////////////////////////////////////////////////////////////////
// FAKES

// instance transcribes and translates by returning a segment for each line
// read, one second long, as text, or upper case text when it translates
type instance struct {
	reqs []any
}

func (*instance) Close() error { return nil }

func (i *instance) Transcribe(ctx context.Context, r io.Reader, req schema.TranscribeRequest, fn whisper.SegmentFn) error {
	i.reqs = append(i.reqs, req)
	return i.lines(ctx, r, strings.TrimSpace, fn)
}

func (i *instance) Translate(ctx context.Context, r io.Reader, req schema.TranslateRequest, fn whisper.SegmentFn) error {
	i.reqs = append(i.reqs, req)
	return i.lines(ctx, r, strings.ToUpper, fn)
}

func (*instance) lines(ctx context.Context, r io.Reader, text func(string) string, fn whisper.SegmentFn) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	for n, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := fn(&schema.Segment{
			Id:    int32(n),
			Start: schema.Timestamp(time.Duration(n) * time.Second),
			End:   schema.Timestamp(time.Duration(n+1) * time.Second),
			Text:  " " + text(line),
		}); err != nil {
			return err
		}
	}
	return nil
}

// taskContext records the progress and results
type taskContext struct {
	context.Context
	progress []uint64
	results  []schema.Transcription
}

func (c *taskContext) Progress(current, total uint64) {
	c.progress = append(c.progress, current)
}

func (c *taskContext) Result(v any) {
	c.results = append(c.results, v.(schema.Transcription))
}

// reader is a reader which records whether it's closed
type reader struct {
	io.Reader
	closed int
}

func (r *reader) Close() error {
	r.closed++
	return nil
}

///////////////////////////////////////////////////////////////////////////////
// TESTS

func Test_Transcribe_001(t *testing.T) {
	// A transcription's segments, progress and results
	assert := assert.New(t)
	var instance instance
	var segments []*schema.Segment
	req := schema.TranscribeRequest{Diarize: new(bool)}
	task := inference.NewTranscribeTask(&instance, strings.NewReader("one\ntwo\nthree"), req, func(s *schema.Segment) error {
		segments = append(segments, s)
		return nil
	})
	assert.Equal("transcribe", task.Kind())
	assert.Equal(string(schema.CapabilityTranscribe), task.Kind())

	ctx := &taskContext{Context: context.Background()}
	if assert.NoError(task.Run(ctx)) {
		assert.Equal([]any{req}, instance.reqs)
		assert.Len(segments, 3)
		assert.Equal([]uint64{1000, 2000, 3000}, ctx.progress)
		if assert.Len(ctx.results, 4) {
			// The first result is empty, and each is a copy
			assert.Equal(schema.Transcription{Task: "transcribe"}, ctx.results[0])
			assert.Equal("one", ctx.results[1].Text)
			assert.Len(ctx.results[1].Segments, 1)
			assert.Equal("one two", ctx.results[2].Text)
			last := ctx.results[3]
			assert.Equal("transcribe", last.Task)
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
	var instance instance
	req := schema.TranslateRequest{Language: new(string)}
	task := inference.NewTranslateTask(&instance, strings.NewReader("un\ndeux"), req, nil)
	assert.Equal(string(schema.CapabilityTranslate), task.Kind())
	ctx := &taskContext{Context: context.Background()}
	if assert.NoError(task.Run(ctx)) && assert.NotEmpty(ctx.results) {
		assert.Equal([]any{req}, instance.reqs)
		last := ctx.results[len(ctx.results)-1]
		assert.Equal("translate", last.Task)
		assert.Equal("UN DEUX", last.Text)
		assert.Len(last.Segments, 2)
	}
}

func Test_Transcribe_003(t *testing.T) {
	// fn's error stops the task, and the segment isn't in the result; a
	// cancelled context stops it; Delete closes the reader
	assert := assert.New(t)
	var instance instance
	errStop := errors.New("stop")
	task := inference.NewTranscribeTask(&instance, strings.NewReader("one\ntwo"), schema.TranscribeRequest{}, func(s *schema.Segment) error {
		if s.Id == 1 {
			return errStop
		}
		return nil
	})
	ctx := &taskContext{Context: context.Background()}
	assert.ErrorIs(task.Run(ctx), errStop)
	if assert.NotEmpty(ctx.results) {
		assert.Equal("one", ctx.results[len(ctx.results)-1].Text)
	}

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	r := &reader{Reader: strings.NewReader("one")}
	task = inference.NewTranscribeTask(&instance, r, schema.TranscribeRequest{}, nil)
	assert.ErrorIs(task.Run(&taskContext{Context: cancelled}), context.Canceled)
	assert.NoError(task.Delete())
	assert.Equal(1, r.closed)
}
