package voice_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	types "github.com/mutablelogic/go-server/pkg/types"
	schema "github.com/mutablelogic/go-whisper/schema"
	voice "github.com/mutablelogic/go-whisper/voice"
	assert "github.com/stretchr/testify/assert"
	require "github.com/stretchr/testify/require"
)

const jfkText = "And so, my fellow Americans, ask not what your country can do for you, ask what you can do for your country."

func Test_Voice_001(t *testing.T) {
	// A voice is stored from a clip, in each format, and is got, listed,
	// updated and deleted, by its name in any case
	assert := assert.New(t)
	ctx := context.Background()
	m, err := voice.New(t.TempDir())
	require.NoError(t, err)
	for name, file := range map[string]string{"jfk_wav": "jfk.wav", "jfk_mp3": "jfk.mp3", "jfk_flac": "jfk.flac"} {
		v, err := m.CreateVoice(ctx, name, schema.VoiceMeta{Transcript: jfkText, Language: "en"}, open(t, file))
		if assert.NoError(err, file) {
			assert.Equal(name, v.Name)
			assert.Equal(filepath.Ext(file), "."+v.Format)
			assert.Equal(16000, v.SampleRate)
			assert.InDelta(11, v.Duration, 1)
			assert.False(v.CreatedAt.IsZero())
		}
	}

	// Got, in any case, with its clip
	v, err := m.GetVoice(ctx, "JFK_WAV")
	if assert.NoError(err) {
		assert.Equal("jfk_wav", v.Name)
		assert.Equal(jfkText, v.Transcript)
		assert.Equal("en", v.Language)
		assert.FileExists(v.Path)
		json, err := json.Marshal(v)
		assert.NoError(err)
		assert.NotContains(string(json), v.Path, "the path isn't in its JSON")
	}

	// Read, with its clip's audio
	v, data, err := m.ReadVoice(ctx, "jfk_wav")
	if assert.NoError(err) {
		assert.Equal("jfk_wav", v.Name)
		assert.EqualValues(v.Size, len(data))
	}

	// Listed, in order, filtered and paged
	list, err := m.ListVoices(ctx, schema.VoiceListRequest{})
	if assert.NoError(err) && assert.Len(list.Body, 3) {
		assert.Equal(uint64(3), list.Count)
		assert.Equal("jfk_flac", list.Body[0].Name)
	}
	list, err = m.ListVoices(ctx, schema.VoiceListRequest{Offset: 1, Limit: types.Ptr(uint64(1))})
	if assert.NoError(err) && assert.Len(list.Body, 1) {
		assert.Equal(uint64(3), list.Count)
		assert.Equal("jfk_mp3", list.Body[0].Name)
	}
	list, err = m.ListVoices(ctx, schema.VoiceListRequest{Language: "de"})
	if assert.NoError(err) {
		assert.Zero(list.Count)
	}

	// Updated
	v, err = m.UpdateVoice(ctx, "jfk_wav", schema.VoiceMeta{Description: "A president", Language: "EN"})
	if assert.NoError(err) {
		assert.Equal("A president", v.Description)
		assert.Empty(v.Transcript)
		assert.Equal(16000, v.SampleRate)
	}
	list, err = m.ListVoices(ctx, schema.VoiceListRequest{Language: "en"})
	if assert.NoError(err) {
		assert.Equal(uint64(3), list.Count)
	}

	// Deleted, with its clip
	path := v.Path
	assert.FileExists(path)
	v, err = m.DeleteVoice(ctx, "Jfk_Wav")
	if assert.NoError(err) {
		assert.Equal("jfk_wav", v.Name)
	}
	_, err = m.GetVoice(ctx, "jfk_wav")
	assert.ErrorIs(err, httpresponse.ErrNotFound)
	_, err = m.DeleteVoice(ctx, "jfk_wav")
	assert.ErrorIs(err, httpresponse.ErrNotFound)
	assert.NoFileExists(path)
}

func Test_Voice_002(t *testing.T) {
	// A voice needs an identifier, which isn't stored, and a clip of the
	// right length, in a format which is read
	assert := assert.New(t)
	ctx := context.Background()
	m, err := voice.New(t.TempDir())
	require.NoError(t, err)
	create := func(name string, data []byte) error {
		_, err := m.CreateVoice(ctx, name, schema.VoiceMeta{}, bytes.NewReader(data))
		return err
	}
	jfk, err := os.ReadFile("../samples/jfk.wav")
	require.NoError(t, err)
	long, err := os.ReadFile("../samples/de-podcast.wav")
	require.NoError(t, err)

	assert.ErrorIs(create("", jfk), httpresponse.ErrBadRequest)
	assert.ErrorIs(create("../jfk", jfk), httpresponse.ErrBadRequest)
	assert.ErrorIs(create("1jfk", jfk), httpresponse.ErrBadRequest)
	assert.ErrorIs(create("jfk", []byte("not audio")), httpresponse.ErrBadRequest)
	assert.ErrorIs(create("jfk", jfk[:44+16000*2]), httpresponse.ErrBadRequest, "one second")
	assert.ErrorIs(create("jfk", long), httpresponse.ErrBadRequest, "over 30 seconds")
	assert.NoError(create("jfk", jfk))
	assert.ErrorIs(create("JFK", jfk), httpresponse.ErrConflict)
	_, err = m.GetVoice(ctx, "../jfk")
	assert.ErrorIs(err, httpresponse.ErrBadRequest)
}

func open(t *testing.T, file string) *os.File {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "samples", file))
	require.NoError(t, err)
	t.Cleanup(func() { f.Close() })
	return f
}
