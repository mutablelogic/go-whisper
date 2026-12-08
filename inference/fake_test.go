package inference_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	// Packages
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
)

///////////////////////////////////////////////////////////////////////////////
// ENGINE

// engine is a fake engine with models, which it loads slowly, and fails to
// load a model whose path is "fail". A model whose path is "transcriber"
// only transcribes, and "none" does neither, whatever its capabilities.
type engine struct {
	name   string
	models []schema.Model
	loads  atomic.Int32
	closes atomic.Int32
	reqs   *requests
}

func newEngine(name string, ids ...string) *engine {
	e := &engine{name: name, reqs: &requests{}}
	for _, id := range ids {
		e.models = append(e.models, schema.Model{Id: id, Path: id, Capabilities: []schema.Capability{schema.CapabilityTranscribe, schema.CapabilityTranslate, schema.CapabilityDiarize}})
	}
	return e
}

func (e *engine) Name() string { return e.name }

func (e *engine) Catalog(context.Context) ([]schema.Model, error) {
	models := make([]schema.Model, len(e.models))
	for i, model := range e.models {
		model.OwnedBy = e.name
		models[i] = model
	}
	return models, nil
}

func (e *engine) Load(ctx context.Context, model *schema.Model) (gowhisper.Instance, error) {
	e.loads.Add(1)
	time.Sleep(10 * time.Millisecond)
	switch model.Path {
	case "fail":
		return nil, errors.New("can't load")
	case "transcriber":
		return &transcriber{engine: e}, nil
	case "none":
		return &none{engine: e}, nil
	default:
		return &translator{transcriber{engine: e}}, nil
	}
}

///////////////////////////////////////////////////////////////////////////////
// INSTANCES

// requests records the requests instances get
type requests struct {
	sync.Mutex
	reqs []any
}

func (r *requests) add(req any) {
	r.Lock()
	defer r.Unlock()
	r.reqs = append(r.reqs, req)
}

// none is an instance which neither transcribes nor translates
type none struct {
	engine *engine
}

func (n *none) Close() error {
	n.engine.closes.Add(1)
	return nil
}

// transcriber returns a segment for each line read, one second long
type transcriber struct {
	engine *engine
}

func (t *transcriber) Close() error {
	t.engine.closes.Add(1)
	return nil
}

func (t *transcriber) Transcribe(ctx context.Context, r io.Reader, req schema.TranscribeRequest, fn gowhisper.SegmentFn) error {
	t.engine.reqs.add(req)
	return lines(ctx, r, strings.TrimSpace, fn)
}

// translator also translates, into upper case text
type translator struct {
	transcriber
}

func (t *translator) Translate(ctx context.Context, r io.Reader, req schema.TranslateRequest, fn gowhisper.SegmentFn) error {
	t.engine.reqs.add(req)
	return lines(ctx, r, strings.ToUpper, fn)
}

func lines(ctx context.Context, r io.Reader, text func(string) string, fn gowhisper.SegmentFn) error {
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
			Text:  " " + text(strings.TrimSpace(line)),
		}); err != nil {
			return err
		}
	}
	return nil
}

///////////////////////////////////////////////////////////////////////////////
// TASK CONTEXT AND READER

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
