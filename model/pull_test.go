package model_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	// Packages
	client "github.com/mutablelogic/go-client"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	model "github.com/mutablelogic/go-whisper/model"
	schema "github.com/mutablelogic/go-whisper/schema"
	test "github.com/mutablelogic/go-whisper/test"
	assert "github.com/stretchr/testify/assert"
)

func Test_Pull_001(t *testing.T) {
	// A model's files are pulled into owner/repo/id, with a manifest, and
	// aren't pulled again
	assert := assert.New(t)
	hub := test.NewHub(t)
	hub.Add("owner/repo/large.bin", strings.Repeat("x", 1000), true)
	hub.Add("owner/repo/voices/small.json", `{"a":1}`, false)
	manager, dir := newManager(t, hub)

	var progress [][2]uint64
	m := &schema.Model{Id: "one", OwnedBy: "tts", Capabilities: []schema.Capability{"speak"}, Files: urls("hf://owner/repo/large.bin", "hf://owner/repo/voices/small.json")}
	manifest, err := manager.PullModel(context.Background(), m, func(current, total uint64) {
		progress = append(progress, [2]uint64{current, total})
	})
	if !assert.NoError(err) {
		t.FailNow()
	}
	assert.Equal("one", manifest.Id)
	assert.Equal("tts", manifest.OwnedBy)
	assert.Equal("owner/repo/one", manifest.Path)
	assert.Equal([]schema.Capability{"speak"}, manifest.Capabilities)
	assert.Equal(urls("hf://owner/repo/large.bin", "hf://owner/repo/voices/small.json"), m.Files, "the model isn't changed")
	assert.False(manifest.PulledAt.IsZero())
	assert.Equal([]schema.ModelFile{
		{Path: "large.bin", URL: "hf://owner/repo/large.bin", Size: 1000, SHA256: sum(strings.Repeat("x", 1000))},
		{Path: "voices/small.json", URL: "hf://owner/repo/voices/small.json", Size: 7, SHA256: sum(`{"a":1}`)},
	}, manifest.Files)
	if assert.NotEmpty(progress) {
		assert.Equal([2]uint64{1007, 1007}, progress[len(progress)-1])
	}

	// The files and the manifest are in the model's folder, and nothing else
	folder := filepath.Join(dir, "owner", "repo", "one")
	assert.Equal([]string{"large.bin", "manifest.json", "voices/small.json"}, files(t, folder))
	data, err := os.ReadFile(filepath.Join(folder, "voices", "small.json"))
	if assert.NoError(err) {
		assert.Equal(`{"a":1}`, string(data))
	}
	var written schema.Model
	if data, err := os.ReadFile(filepath.Join(folder, "manifest.json")); assert.NoError(err) {
		assert.NoError(json.Unmarshal(data, &written))
		assert.Equal(manifest.Files, written.Files)
		assert.Equal(manifest.Capabilities, written.Capabilities)
	}

	// Pulled again, it's there already
	gets := hub.Gets()
	again, err := manager.PullModel(context.Background(), m, nil)
	if assert.NoError(err) {
		assert.Equal(manifest.Files, again.Files)
		assert.Equal(gets, hub.Gets())
	}
}

func Test_Pull_002(t *testing.T) {
	// A model isn't pulled without files in its folder
	assert := assert.New(t)
	manager, _ := newManager(t, test.NewHub(t))
	for _, m := range []*schema.Model{
		nil,
		{Files: urls("hf://owner/repo/a.bin")},
		{Id: "a/b", Files: urls("hf://owner/repo/a.bin")},
		{Id: "..", Files: urls("hf://owner/repo/a.bin")},
		{Id: ".", Files: urls("hf://owner/repo/a.bin")},
		{Id: "one"},
		{Id: "one", Files: urls("https://example.com/a.bin")},
		{Id: "one", Files: urls("hf://owner/a.bin")},
		{Id: "one", Files: urls("hf:///repo/a.bin")},
		{Id: "one", Files: urls("hf://owner/repo/../a.bin")},
		{Id: "one", Files: urls("hf://owner/repo/a//b.bin")},
		{Id: "one", Files: urls("hf://owner/repo/manifest.json")},
		{Id: "one", Files: urls("hf://owner/repo/.a.bin.part", "hf://owner/repo/a.bin")},
		{Id: "one", Files: urls("hf://owner/repo/.dir/a.bin")},
		{Id: ".one", Files: urls("hf://owner/repo/a.bin")},
		{Id: "one", Files: urls("hf://../repo/a.bin")},
		{Id: "one", Files: urls("hf://owner/../a.bin")},
		{Id: "one", Files: urls("hf://.owner/repo/a.bin")},
		{Id: "one", Files: urls("hf://owner/.repo/a.bin")},
		{Id: "one", Files: urls("hf://owner/repo/a.bin", "hf://other/repo/a.bin")},
	} {
		_, err := manager.PullModel(context.Background(), m, nil)
		assert.ErrorIs(err, httpresponse.ErrBadRequest, "%v", m)
	}
}

func Test_Pull_003(t *testing.T) {
	// A missing file, or one which isn't what the hub says, isn't pulled,
	// and leaves no manifest or temporary files
	assert := assert.New(t)
	hub := test.NewHub(t)
	hub.Add("owner/repo/good.bin", "good", true)
	hub.Add("owner/repo/bad.bin", "bad", true)
	hub.Corrupt("owner/repo/bad.bin")
	manager, dir := newManager(t, hub)
	folder := filepath.Join(dir, "owner", "repo", "one")

	_, err := manager.PullModel(context.Background(), &schema.Model{Id: "one", Files: urls("hf://owner/repo/good.bin", "hf://owner/repo/missing.bin")}, nil)
	assert.ErrorIs(err, httpresponse.ErrNotFound)
	assert.Empty(files(t, folder))

	_, err = manager.PullModel(context.Background(), &schema.Model{Id: "one", Files: urls("hf://owner/repo/good.bin", "hf://owner/repo/bad.bin")}, nil)
	assert.ErrorIs(err, httpresponse.ErrGatewayError)
	assert.Equal([]string{"good.bin"}, files(t, folder))
}

func Test_Pull_004(t *testing.T) {
	// A file pulled before an interrupted pull isn't pulled again, unless
	// it isn't what the hub says
	assert := assert.New(t)
	hub := test.NewHub(t)
	hub.Add("owner/repo/a.bin", "aaaa", true)
	hub.Add("owner/repo/b.bin", "bbbb", true)
	manager, dir := newManager(t, hub)
	folder := filepath.Join(dir, "owner", "repo", "one")
	assert.NoError(os.MkdirAll(folder, 0o755))
	assert.NoError(os.WriteFile(filepath.Join(folder, "a.bin"), []byte("aaaa"), 0o644))
	assert.NoError(os.WriteFile(filepath.Join(folder, "b.bin"), []byte("BBBB"), 0o644))

	manifest, err := manager.PullModel(context.Background(), &schema.Model{Id: "one", Files: urls("hf://owner/repo/a.bin", "hf://owner/repo/b.bin")}, nil)
	if assert.NoError(err) && assert.Len(manifest.Files, 2) {
		assert.Equal(sum("aaaa"), manifest.Files[0].SHA256)
		assert.Equal(sum("bbbb"), manifest.Files[1].SHA256)
	}
	assert.Equal(map[string]int{"owner/repo/b.bin": 1}, hub.Gets())
}

func Test_Pull_005(t *testing.T) {
	// A cancelled pull returns the context's error
	assert := assert.New(t)
	hub := test.NewHub(t)
	hub.Add("owner/repo/a.bin", "aaaa", true)
	manager, _ := newManager(t, hub)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := manager.PullModel(ctx, &schema.Model{Id: "one", Files: urls("hf://owner/repo/a.bin")}, nil)
	assert.ErrorIs(err, context.Canceled)
}

func Test_Pull_006(t *testing.T) {
	// A pull which is interrupted keeps the partial file, and the next pull
	// resumes it
	assert := assert.New(t)
	hub := test.NewHub(t)
	content := strings.Repeat("0123456789", 100)
	hub.Add("owner/repo/a.bin", content, true)
	hub.Abort("owner/repo/a.bin", 300) // Before the hub serves anything
	manager, dir := newManager(t, hub)
	folder := filepath.Join(dir, "owner", "repo", "one")
	m := &schema.Model{Id: "one", Files: urls("hf://owner/repo/a.bin")}

	_, err := manager.PullModel(context.Background(), m, nil)
	assert.Error(err)
	if info, err := os.Stat(filepath.Join(folder, ".a.bin.part")); assert.NoError(err) {
		assert.Equal(int64(300), info.Size())
	}

	var progress [][2]uint64
	manifest, err := manager.PullModel(context.Background(), m, func(current, total uint64) {
		progress = append(progress, [2]uint64{current, total})
	})
	if assert.NoError(err) {
		assert.Equal(sum(content), manifest.Files[0].SHA256)
		assert.Equal(1000, hub.Bytes("owner/repo/a.bin"))
		assert.Equal([2]uint64{1000, 1000}, progress[len(progress)-1])
	}
	assert.Equal([]string{"a.bin", "manifest.json"}, files(t, folder))
}

func Test_Pull_007(t *testing.T) {
	// A partial file starts again when the server doesn't resume it, isn't
	// pulled again when it's complete, and is removed when it isn't what
	// the repository says
	assert := assert.New(t)
	hub := test.NewHub(t)
	content := strings.Repeat("0123456789", 100)
	hub.Add("owner/repo/a.bin", content, true)
	manager, dir := newManager(t, hub)
	folder := filepath.Join(dir, "owner", "repo", "one")
	part := filepath.Join(folder, ".a.bin.part")
	m := &schema.Model{Id: "one", Files: urls("hf://owner/repo/a.bin")}
	pull := func(partial string) error {
		assert.NoError(os.RemoveAll(folder))
		assert.NoError(os.MkdirAll(folder, 0o755))
		assert.NoError(os.WriteFile(part, []byte(partial), 0o644))
		_, err := manager.PullModel(context.Background(), m, nil)
		return err
	}

	// The server sends the whole file
	hub.Ranges(false)
	assert.NoError(pull(content[:500]))
	assert.Equal(1000, hub.Bytes("owner/repo/a.bin"))
	hub.Ranges(true)

	// The partial file is complete, or too long
	gets := hub.Gets()
	assert.NoError(pull(content))
	assert.Equal(gets, hub.Gets())
	assert.NoError(pull(content + "more"))
	assert.Equal([]string{"a.bin", "manifest.json"}, files(t, folder))

	// The partial file is wrong, so it's removed and the next pull works
	assert.ErrorIs(pull("xxxxx"), httpresponse.ErrGatewayError)
	assert.Empty(files(t, folder))
	_, err := manager.PullModel(context.Background(), m, nil)
	assert.NoError(err)
}

func Test_Pull_008(t *testing.T) {
	// The client's options are the manager's, such as a token
	assert := assert.New(t)
	_, err := model.New(t.TempDir(), model.WithClientOpts(client.OptEndpoint("not a url")))
	assert.Error(err)

	hub := test.NewHub(t)
	hub.Add("owner/repo/a.bin", "aaaa", true)
	manager, err := model.New(t.TempDir(), model.WithClientOpts(client.OptEndpoint(hub.URL()), client.OptReqToken(client.Token{Scheme: "Bearer", Value: "secret"})))
	if !assert.NoError(err) {
		t.FailNow()
	}
	_, err = manager.PullModel(context.Background(), &schema.Model{Id: "one", Files: urls("hf://owner/repo/a.bin")}, nil)
	assert.NoError(err)
	if auth := hub.Auth(); assert.NotEmpty(auth) {
		for _, auth := range auth {
			assert.Equal("Bearer secret", auth)
		}
	}
}

func Test_Pull_009(t *testing.T) {
	// A small file is checked against its git blob hash, so one which is
	// there already, the same size but different, is pulled again, and one
	// which isn't what the hub says isn't kept
	assert := assert.New(t)
	hub := test.NewHub(t)
	hub.Add("owner/repo/small.json", `{"a":1}`, false)
	hub.Add("owner/repo/bad.json", `{"b":2}`, false)
	hub.Corrupt("owner/repo/bad.json")
	manager, dir := newManager(t, hub)
	folder := filepath.Join(dir, "owner", "repo", "one")
	assert.NoError(os.MkdirAll(folder, 0o755))
	assert.NoError(os.WriteFile(filepath.Join(folder, "small.json"), []byte(`{"a":2}`), 0o644))

	pulled, err := manager.PullModel(context.Background(), &schema.Model{Id: "one", Files: urls("hf://owner/repo/small.json")}, nil)
	if assert.NoError(err) {
		assert.Equal(sum(`{"a":1}`), pulled.Files[0].SHA256)
		assert.Equal(1, hub.Gets()["owner/repo/small.json"])
	}
	_, err = manager.PullModel(context.Background(), &schema.Model{Id: "two", Files: urls("hf://owner/repo/bad.json")}, nil)
	assert.ErrorIs(err, httpresponse.ErrGatewayError)
	assert.Empty(files(t, filepath.Join(dir, "owner", "repo", "two")))
}

func Test_Pull_010(t *testing.T) {
	// A partial file of a file whose size isn't known starts again when the
	// server can't resume it, such as when it's longer than the file
	assert := assert.New(t)
	hub := test.NewHub(t)
	hub.Add("owner/repo/a.bin", "abc", true)
	hub.Unsized("owner/repo/a.bin")
	manager, dir := newManager(t, hub)
	folder := filepath.Join(dir, "owner", "repo", "one")
	assert.NoError(os.MkdirAll(folder, 0o755))
	assert.NoError(os.WriteFile(filepath.Join(folder, ".a.bin.part"), []byte("stale bytes"), 0o644))

	pulled, err := manager.PullModel(context.Background(), &schema.Model{Id: "one", Files: urls("hf://owner/repo/a.bin")}, nil)
	if assert.NoError(err) {
		assert.Equal(uint64(3), pulled.Files[0].Size)
		assert.Equal(sum("abc"), pulled.Files[0].SHA256)
	}
	assert.Equal([]string{"a.bin", "manifest.json"}, files(t, folder))
}

func Test_Pull_011(t *testing.T) {
	// A manifest which isn't of the model in its folder isn't returned
	assert := assert.New(t)
	hub := test.NewHub(t)
	hub.Add("owner/repo/a.bin", "aaaa", true)
	manager, dir := newManager(t, hub)
	_, err := manager.PullModel(context.Background(), &schema.Model{Id: "one", Files: urls("hf://owner/repo/a.bin")}, nil)
	assert.NoError(err)
	assert.NoError(os.Rename(filepath.Join(dir, "owner", "repo", "one"), filepath.Join(dir, "owner", "repo", "two")))
	_, err = manager.PullModel(context.Background(), &schema.Model{Id: "two", Files: urls("hf://owner/repo/a.bin")}, nil)
	assert.ErrorIs(err, httpresponse.ErrInternalError)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// newManager returns a manager which pulls from the hub, and its directory
func newManager(t *testing.T, h *test.Hub) (*model.Manager, string) {
	t.Helper()
	dir := t.TempDir()
	manager, err := model.New(dir, model.WithClientOpts(client.OptEndpoint(h.URL())))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { manager.Close() })
	return manager, dir
}

// files returns the files in a folder, and its subfolders
func files(t *testing.T, dir string) []string {
	t.Helper()
	var result []string
	filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			result = append(result, filepath.ToSlash(rel))
		}
		return nil
	})
	return result
}

func sum(content string) string {
	h := sha256.Sum256([]byte(content))
	return hex.EncodeToString(h[:])
}

// urls returns a model's files, pulled from the URLs
func urls(u ...string) []schema.ModelFile {
	result := make([]schema.ModelFile, 0, len(u))
	for _, u := range u {
		result = append(result, schema.ModelFile{URL: u})
	}
	return result
}
