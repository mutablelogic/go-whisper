package test_test

import (
	"context"
	"strings"
	"testing"
	"time"

	// Packages
	gowhisper "github.com/mutablelogic/go-whisper"
	schema "github.com/mutablelogic/go-whisper/schema"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
)

func Test_Engine_001(t *testing.T) {
	// The catalog is a copy of the models, with their capabilities
	assert := assert.New(t)
	engine := test.NewEngine("fake", "one", "two")
	engine.SetCapabilities("two", schema.CapabilityTranscribe)
	models, err := engine.Catalog(context.Background())
	if assert.NoError(err) && assert.Len(models, 2) {
		assert.Equal("fake", models[0].OwnedBy)
		assert.True(models[0].Can(schema.CapabilityDiarize))
		assert.Equal([]schema.Capability{schema.CapabilityTranscribe}, models[1].Capabilities)
		models[0].Capabilities[0] = "changed"
	}
	models, _ = engine.Catalog(context.Background())
	assert.True(models[0].Can(schema.CapabilityTranscribe))
}

func Test_Engine_002(t *testing.T) {
	// The models which load differently
	assert := assert.New(t)
	engine := test.NewEngine("fake")
	ctx := context.Background()
	_, err := engine.Load(ctx, &schema.Model{Path: test.ModelFail})
	assert.Error(err)
	for path, can := range map[string][2]bool{"one": {true, true}, test.ModelTranscriber: {true, false}, test.ModelNone: {false, false}} {
		instance, err := engine.Load(ctx, &schema.Model{Path: path})
		if assert.NoError(err) {
			_, transcribes := instance.(gowhisper.Transcriber)
			_, translates := instance.(gowhisper.Translator)
			assert.Equal(can, [2]bool{transcribes, translates}, path)
			assert.NoError(instance.Close())
		}
	}
	assert.Equal(4, engine.Loads())
	assert.Equal(3, engine.Closes())
}

func Test_Engine_003(t *testing.T) {
	// A model transcribes each line as a segment a second long, and
	// translates it into upper case
	assert := assert.New(t)
	engine := test.NewEngine("fake")
	instance, err := engine.Load(context.Background(), &schema.Model{Path: "one"})
	if !assert.NoError(err) {
		t.FailNow()
	}
	var segments []*schema.Segment
	fn := func(s *schema.Segment) error { segments = append(segments, s); return nil }
	req := schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "one"}}
	assert.NoError(instance.(gowhisper.Transcriber).Transcribe(context.Background(), strings.NewReader("one\ntwo"), req, fn))
	assert.NoError(instance.(gowhisper.Translator).Translate(context.Background(), strings.NewReader("three"), req.TranslateRequest, fn))
	if assert.Len(segments, 3) {
		assert.Equal(" one", segments[0].Text)
		assert.Equal(schema.Timestamp(time.Second), segments[1].Start)
		assert.Equal(schema.Timestamp(2*time.Second), segments[1].End)
		assert.Equal(" THREE", segments[2].Text)
	}
	assert.Equal([]any{req, req.TranslateRequest}, engine.Requests())
}

func Test_TaskContext_001(t *testing.T) {
	// A task context records progress and results, and a reader its closes
	assert := assert.New(t)
	ctx := test.NewTaskContext(context.Background())
	ctx.Progress(1, 0)
	ctx.Progress(2, 0)
	ctx.Result("a")
	ctx.Result("b")
	assert.Equal([]uint64{1, 2}, ctx.Progresses())
	assert.Equal([]string{"a", "b"}, test.Results[string](ctx))

	r := test.NewReader(strings.NewReader(""))
	assert.NoError(r.Close())
	assert.Equal(1, r.Closed())
}
