package inference_test

import (
	"context"
	"strings"
	"testing"
	"time"

	// Packages
	client "github.com/mutablelogic/go-client"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	inference "github.com/mutablelogic/go-whisper/inference"
	schema "github.com/mutablelogic/go-whisper/schema"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
)

func Test_Models_001(t *testing.T) {
	// A model is pulled into the cache, and isn't loaded without a keep
	// alive, and is with one, until when it's kept alive
	assert := assert.New(t)
	engine, manager, _ := newModels(t, t.TempDir(), "one", "two")
	ctx := context.Background()

	_, err := manager.PullModel(ctx, "", 0, nil)
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
	_, err = manager.PullModel(ctx, "missing", 0, nil)
	assert.ErrorIs(err, httpresponse.ErrNotFound)

	var progress []uint64
	model, err := manager.PullModel(ctx, "one", 0, func(current, _ uint64) { progress = append(progress, current) })
	if assert.NoError(err) {
		assert.Equal("owner/repo/one", model.Path)
		assert.False(model.PulledAt.IsZero())
		assert.Equal([]schema.Capability{schema.CapabilityTranscribe, schema.CapabilityTranslate, schema.CapabilityDiarize}, model.Capabilities)
		assert.False(model.Loaded)
		assert.Equal(0, engine.Loads())
		assert.NotEmpty(progress)
	}

	before := time.Now()
	model, err = manager.PullModel(ctx, "one", time.Hour, nil)
	if assert.NoError(err) {
		assert.True(model.Loaded)
		assert.Equal(1, engine.Loads())
		assert.False(model.LoadedAt.Before(before))
		assert.WithinDuration(before.Add(time.Hour), model.ExpiresAt, time.Minute)
	}

	// A task uses the model which is loaded
	record, err := manager.Transcribe(ctx, strings.NewReader("one"), schema.TranscribeRequest{TranslateRequest: schema.TranslateRequest{Model: "one"}}, nil)
	if assert.NoError(err) {
		record, err = manager.Tasks().Wait(ctx, record.Id)
		assert.NoError(err)
		assert.Equal(schema.StateDone, record.State)
		assert.Equal(1, engine.Loads())
	}
}

func Test_Models_002(t *testing.T) {
	// The catalog's models are merged with those in the cache, then those
	// only in the cache are listed, and filtered and paged
	assert := assert.New(t)
	dir := t.TempDir()
	engine, manager, hub := newModels(t, dir, "one", "two")
	ctx := context.Background()
	_, err := manager.PullModel(ctx, "two", time.Hour, nil)
	assert.NoError(err)

	// A model which is in the cache, but no catalog, such as an engine's
	// which isn't there any more
	other := test.NewEngine("other", "three")
	other.SetFiles("three", schema.ModelFile{URL: "hf://owner/repo/three.bin"})
	previous, err := inference.New(dir, test.NewTaskManager(t), inference.WithEngine(other), inference.WithClientOpts(client.OptEndpoint(hub.URL())))
	if assert.NoError(err) {
		_, err = previous.PullModel(ctx, "three", 0, nil)
		assert.NoError(err)
		assert.NoError(previous.Close())
	}

	list, err := manager.ListModels(ctx, schema.ModelListRequest{})
	if assert.NoError(err) && assert.Len(list.Body, 3) {
		assert.Equal(uint64(3), list.Count)
		one, two, three := list.Body[0], list.Body[1], list.Body[2]
		assert.Equal("one", one.Id)
		assert.Empty(one.Path)
		assert.False(one.Loaded)
		assert.Equal("two", two.Id)
		assert.Equal("owner/repo/two", two.Path)
		assert.True(two.Loaded)
		assert.Equal("three", three.Id)
		assert.Equal("other", three.OwnedBy)
		assert.Equal("owner/repo/three", three.Path)
		assert.False(three.Loaded)
	}
	list, err = manager.ListModels(ctx, schema.ModelListRequest{OwnedBy: engine.Name(), Offset: 1})
	if assert.NoError(err) && assert.Len(list.Body, 1) {
		assert.Equal(uint64(2), list.Count)
		assert.Equal("two", list.Body[0].Id)
	}

	// Get merges in the same way
	model, err := manager.GetModel(ctx, "one")
	if assert.NoError(err) {
		assert.Empty(model.Path)
	}
	model, err = manager.GetModel(ctx, "two")
	if assert.NoError(err) {
		assert.Equal("owner/repo/two", model.Path)
		assert.True(model.Loaded)
	}
	model, err = manager.GetModel(ctx, "three")
	if assert.NoError(err) {
		assert.Equal("owner/repo/three", model.Path)
	}
	_, err = manager.GetModel(ctx, "missing")
	assert.ErrorIs(err, httpresponse.ErrNotFound)
}

func Test_Models_003(t *testing.T) {
	// A model is unloaded and deleted, and loads again from its catalog
	assert := assert.New(t)
	engine, manager, _ := newModels(t, t.TempDir(), "one")
	ctx := context.Background()

	_, err := manager.DeleteModel(ctx, "one")
	assert.ErrorIs(err, httpresponse.ErrNotFound)
	_, err = manager.PullModel(ctx, "one", time.Hour, nil)
	assert.NoError(err)

	deleted, err := manager.DeleteModel(ctx, "one")
	if assert.NoError(err) {
		assert.Equal("owner/repo/one", deleted.Path)
		assert.False(deleted.Loaded)
		assert.Equal(1, engine.Closes())
	}
	model, err := manager.GetModel(ctx, "one")
	if assert.NoError(err) {
		assert.Empty(model.Path)
		assert.False(model.Loaded)
	}
	_, err = manager.DeleteModel(ctx, "one")
	assert.ErrorIs(err, httpresponse.ErrNotFound)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// newModels returns an engine whose models are pulled from a hub, a manager
// of it, whose cache is in the directory, closed after the test, and the hub
func newModels(t *testing.T, dir string, ids ...string) (*test.Engine, *inference.Manager, *test.Hub) {
	t.Helper()
	hub := test.NewHub(t)
	engine := test.NewEngine("a", ids...)
	for _, id := range ids {
		hub.Add("owner/repo/"+id+".bin", id, true)
		engine.SetFiles(id, schema.ModelFile{URL: "hf://owner/repo/" + id + ".bin"})
	}
	hub.Add("owner/repo/three.bin", "three", true)
	manager, err := inference.New(dir, test.NewTaskManager(t), inference.WithEngine(engine), inference.WithClientOpts(client.OptEndpoint(hub.URL())))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { manager.Close() })
	return engine, manager, hub
}

func Test_Models_004(t *testing.T) {
	// A model which a task is using isn't deleted
	assert := assert.New(t)
	engine, manager, _ := newModels(t, t.TempDir(), "one")
	ctx := context.Background()
	_, err := manager.PullModel(ctx, "one", time.Hour, nil)
	assert.NoError(err)

	using, release, done := make(chan struct{}), make(chan struct{}), make(chan error)
	go func() {
		done <- manager.WithModel(ctx, "one", func(gowhisper.Instance) error {
			close(using)
			<-release
			return nil
		})
	}()
	<-using
	_, err = manager.DeleteModel(ctx, "one")
	assert.ErrorIs(err, httpresponse.ErrConflict)
	if model, err := manager.GetModel(ctx, "one"); assert.NoError(err) {
		assert.Equal("owner/repo/one", model.Path)
		assert.True(model.Loaded)
	}
	assert.Zero(engine.Closes())

	close(release)
	assert.NoError(<-done)
	_, err = manager.DeleteModel(ctx, "one")
	assert.NoError(err)
	assert.Equal(1, engine.Closes())
}
