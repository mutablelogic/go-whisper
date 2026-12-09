package inference_test

import (
	"context"
	"os"
	"testing"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	inference "github.com/mutablelogic/go-whisper/inference"
	schema "github.com/mutablelogic/go-whisper/schema"
	test "github.com/mutablelogic/go-whisper/test"
	voice "github.com/mutablelogic/go-whisper/voice"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

func Test_ListVoices_001(t *testing.T) {
	// The models' own voices and the stored voices are listed together, in
	// the order of their names, each with the models which speak in it
	assert := assert.New(t)
	ctx := context.Background()
	engine := test.NewEngine("a", "one", "kokoro", "voca", "qwen", "qwen-zh")
	engine.SetCapabilities("one", schema.CapabilityTranscribe)
	engine.SetCapabilities("kokoro", schema.CapabilitySpeak)
	engine.SetVoices("kokoro", "af_heart", "bm_george")
	engine.SetLanguages("kokoro", "en")
	engine.SetCapabilities("voca", schema.CapabilitySpeak)
	engine.SetVoices("voca", "M2", "F2")
	engine.SetCapabilities("qwen", schema.CapabilitySpeak, schema.CapabilityClone)
	engine.SetLanguages("qwen", "en", "de")
	engine.SetCapabilities("qwen-zh", schema.CapabilitySpeak, schema.CapabilityClone)
	engine.SetLanguages("qwen-zh", "zh")
	voices, err := voice.New(t.TempDir())
	require.NoError(t, err)
	for name, language := range map[string]string{"jfk": "en", "anna": "de", "m2": "en", "nolang": ""} {
		f, err := os.Open("../samples/jfk.wav")
		require.NoError(t, err)
		_, err = voices.CreateVoice(ctx, name, schema.VoiceMeta{Language: language}, f)
		f.Close()
		require.NoError(t, err)
	}
	manager := newManagerWith(t, inference.WithEngine(engine), inference.WithVoices(voices))

	// list returns the voices' names and models, or the error
	type entry struct {
		name   string
		models []string
		stored bool
	}
	list := func(req schema.VoiceListRequest) ([]entry, uint64, error) {
		list, err := manager.ListVoices(ctx, req)
		if err != nil {
			return nil, 0, err
		}
		result := make([]entry, 0, len(list.Body))
		for _, v := range list.Body {
			result = append(result, entry{v.Name, v.Models, v.File != ""})
		}
		return result, list.Count, nil
	}

	// All, with a model's own before a stored voice with its name
	all, count, err := list(schema.VoiceListRequest{})
	if assert.NoError(err) {
		assert.EqualValues(8, count)
		assert.Equal([]entry{
			{"af_heart", []string{"kokoro"}, false},
			{"anna", []string{"qwen"}, true},
			{"bm_george", []string{"kokoro"}, false},
			{"F2", []string{"voca"}, false},
			{"jfk", []string{"qwen"}, true},
			{"M2", []string{"voca"}, false},
			{"m2", []string{"qwen"}, true},
			{"nolang", []string{"qwen", "qwen-zh"}, true},
		}, all)
	}

	// A model's own voices are in its language, when it has one
	languages, err := manager.ListVoices(ctx, schema.VoiceListRequest{})
	if assert.NoError(err) {
		for _, v := range languages.Body {
			switch v.Name {
			case "af_heart", "bm_george":
				assert.Equal("en", v.Language, v.Name)
			case "F2", "M2":
				assert.Empty(v.Language, v.Name)
			}
		}
	}

	// By model
	voca, _, err := list(schema.VoiceListRequest{Model: "voca"})
	if assert.NoError(err) {
		assert.Equal([]entry{{"F2", []string{"voca"}, false}, {"M2", []string{"voca"}, false}}, voca)
	}
	zh, _, err := list(schema.VoiceListRequest{Model: "qwen-zh"})
	if assert.NoError(err) {
		assert.Equal([]entry{{"nolang", []string{"qwen-zh"}, true}}, zh)
	}
	_, _, err = list(schema.VoiceListRequest{Model: "missing"})
	assert.ErrorIs(err, httpresponse.ErrNotFound)

	// By language: a model's own voices are in its languages, or any when
	// they aren't known
	de, _, err := list(schema.VoiceListRequest{Language: "de"})
	if assert.NoError(err) {
		assert.Equal([]entry{
			{"anna", []string{"qwen"}, true},
			{"F2", []string{"voca"}, false},
			{"M2", []string{"voca"}, false},
		}, de)
	}

	// A page
	page, count, err := list(schema.VoiceListRequest{Offset: 1, Limit: types.Ptr(uint64(2))})
	if assert.NoError(err) {
		assert.EqualValues(8, count)
		assert.Equal(all[1:3], page)
	}

	// Without stored voices, the models' own
	own, _, err := func() ([]entry, uint64, error) {
		manager = newManagerWith(t, inference.WithEngine(engine))
		return list(schema.VoiceListRequest{})
	}()
	if assert.NoError(err) {
		assert.Len(own, 4)
	}
}
