package model_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	model "github.com/mutablelogic/go-whisper/model"
	schema "github.com/mutablelogic/go-whisper/schema"
	assert "github.com/stretchr/testify/assert"
)

func Test_Pull_001(t *testing.T) {
	// A model's files are pulled into owner/repo/id, with a manifest, and
	// aren't pulled again
	assert := assert.New(t)
	hub := newHub(t)
	hub.add("owner/repo/large.bin", strings.Repeat("x", 1000), true)
	hub.add("owner/repo/voices/small.json", `{"a":1}`, false)
	manager, dir := newManager(t, hub)

	var progress [][2]uint64
	m := &schema.Model{Id: "one", OwnedBy: "tts", Files: []string{"hf://owner/repo/large.bin", "hf://owner/repo/voices/small.json"}}
	manifest, err := manager.PullModel(context.Background(), m, func(current, total uint64) {
		progress = append(progress, [2]uint64{current, total})
	})
	if !assert.NoError(err) {
		t.FailNow()
	}
	assert.Equal("one", manifest.Id)
	assert.Equal("tts", manifest.OwnedBy)
	assert.False(manifest.PulledAt.IsZero())
	assert.Equal([]schema.ManifestFile{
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
	var written schema.Manifest
	if data, err := os.ReadFile(filepath.Join(folder, "manifest.json")); assert.NoError(err) {
		assert.NoError(json.Unmarshal(data, &written))
		assert.Equal(manifest.Files, written.Files)
	}

	// Pulled again, it's there already
	gets := hub.gets()
	again, err := manager.PullModel(context.Background(), m, nil)
	if assert.NoError(err) {
		assert.Equal(manifest.Files, again.Files)
		assert.Equal(gets, hub.gets())
	}
}

func Test_Pull_002(t *testing.T) {
	// A model isn't pulled without files in its folder
	assert := assert.New(t)
	manager, _ := newManager(t, newHub(t))
	for _, m := range []*schema.Model{
		nil,
		{Files: []string{"hf://owner/repo/a.bin"}},
		{Id: "a/b", Files: []string{"hf://owner/repo/a.bin"}},
		{Id: "..", Files: []string{"hf://owner/repo/a.bin"}},
		{Id: "one"},
		{Id: "one", Files: []string{"https://example.com/a.bin"}},
		{Id: "one", Files: []string{"hf://owner/a.bin"}},
		{Id: "one", Files: []string{"hf:///repo/a.bin"}},
		{Id: "one", Files: []string{"hf://owner/repo/../a.bin"}},
		{Id: "one", Files: []string{"hf://owner/repo/a//b.bin"}},
		{Id: "one", Files: []string{"hf://owner/repo/manifest.json"}},
		{Id: "one", Files: []string{"hf://owner/repo/a.bin", "hf://other/repo/a.bin"}},
	} {
		_, err := manager.PullModel(context.Background(), m, nil)
		assert.ErrorIs(err, httpresponse.ErrBadRequest, "%v", m)
	}
}

func Test_Pull_003(t *testing.T) {
	// A missing file, or one which isn't what the hub says, isn't pulled,
	// and leaves no manifest or temporary files
	assert := assert.New(t)
	hub := newHub(t)
	hub.add("owner/repo/good.bin", "good", true)
	hub.add("owner/repo/bad.bin", "bad", true)
	hub.corrupt("owner/repo/bad.bin")
	manager, dir := newManager(t, hub)
	folder := filepath.Join(dir, "owner", "repo", "one")

	_, err := manager.PullModel(context.Background(), &schema.Model{Id: "one", Files: []string{"hf://owner/repo/good.bin", "hf://owner/repo/missing.bin"}}, nil)
	assert.ErrorIs(err, httpresponse.ErrNotFound)
	assert.Empty(files(t, folder))

	_, err = manager.PullModel(context.Background(), &schema.Model{Id: "one", Files: []string{"hf://owner/repo/good.bin", "hf://owner/repo/bad.bin"}}, nil)
	assert.ErrorIs(err, httpresponse.ErrGatewayError)
	assert.Equal([]string{"good.bin"}, files(t, folder))
}

func Test_Pull_004(t *testing.T) {
	// A file pulled before an interrupted pull isn't pulled again, unless
	// it isn't what the hub says
	assert := assert.New(t)
	hub := newHub(t)
	hub.add("owner/repo/a.bin", "aaaa", true)
	hub.add("owner/repo/b.bin", "bbbb", true)
	manager, dir := newManager(t, hub)
	folder := filepath.Join(dir, "owner", "repo", "one")
	assert.NoError(os.MkdirAll(folder, 0o755))
	assert.NoError(os.WriteFile(filepath.Join(folder, "a.bin"), []byte("aaaa"), 0o644))
	assert.NoError(os.WriteFile(filepath.Join(folder, "b.bin"), []byte("BBBB"), 0o644))

	manifest, err := manager.PullModel(context.Background(), &schema.Model{Id: "one", Files: []string{"hf://owner/repo/a.bin", "hf://owner/repo/b.bin"}}, nil)
	if assert.NoError(err) && assert.Len(manifest.Files, 2) {
		assert.Equal(sum("aaaa"), manifest.Files[0].SHA256)
		assert.Equal(sum("bbbb"), manifest.Files[1].SHA256)
	}
	assert.Equal(map[string]int{"owner/repo/b.bin": 1}, hub.gets())
}

func Test_Pull_005(t *testing.T) {
	// A cancelled pull returns the context's error
	assert := assert.New(t)
	hub := newHub(t)
	hub.add("owner/repo/a.bin", "aaaa", true)
	manager, _ := newManager(t, hub)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := manager.PullModel(ctx, &schema.Model{Id: "one", Files: []string{"hf://owner/repo/a.bin"}}, nil)
	assert.ErrorIs(err, context.Canceled)
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// hub is a fake Hugging Face, which redirects large files to a CDN with
// their size and sha256, and serves small files with a git hash
type hub struct {
	mu        sync.Mutex
	content   map[string]string
	large     map[string]bool
	corrupted map[string]bool
	get       map[string]int
	url       string
}

func newHub(t *testing.T) *hub {
	h := &hub{content: map[string]string{}, large: map[string]bool{}, corrupted: map[string]bool{}, get: map[string]int{}}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	h.url = server.URL
	return h
}

func (h *hub) add(path, content string, large bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.content[path], h.large[path] = content, large
}

// corrupt makes the hub say a file's sha256 is something else
func (h *hub) corrupt(path string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.corrupted[path] = true
}

func (h *hub) gets() map[string]int {
	h.mu.Lock()
	defer h.mu.Unlock()
	result := make(map[string]int, len(h.get))
	for k, v := range h.get {
		result[k] = v
	}
	return result
}

func (h *hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if path, ok := strings.CutPrefix(r.URL.Path, "/cdn/"); ok {
		h.serve(w, r, path)
		return
	}
	owner, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	repo, file, _ := strings.Cut(rest, "/resolve/main/")
	path := owner + "/" + repo + "/" + file
	content, exists := h.content[path]
	switch {
	case !exists:
		http.NotFound(w, r)
	case h.large[path]:
		sha := sum(content)
		if h.corrupted[path] {
			sha = sum("something else")
		}
		w.Header().Set("X-Linked-Size", strconv.Itoa(len(content)))
		w.Header().Set("X-Linked-Etag", `"`+sha+`"`)
		http.Redirect(w, r, "/cdn/"+path, http.StatusFound)
	default:
		w.Header().Set("X-Linked-Etag", `"0123456789012345678901234567890123456789"`)
		h.serve(w, r, path)
	}
}

func (h *hub) serve(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method == http.MethodGet {
		h.get[path]++
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(h.content[path])))
	if r.Method == http.MethodGet {
		w.Write([]byte(h.content[path]))
	}
}

// newManager returns a manager which pulls from the hub, and its directory
func newManager(t *testing.T, h *hub) (*model.Manager, string) {
	t.Helper()
	dir := t.TempDir()
	manager, err := model.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	model.SetEndpoint(manager, h.url)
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
