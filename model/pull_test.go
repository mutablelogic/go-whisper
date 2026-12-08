package model_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	// Packages
	client "github.com/mutablelogic/go-client"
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
	hub := newHub(t)
	hub.add("owner/repo/good.bin", "good", true)
	hub.add("owner/repo/bad.bin", "bad", true)
	hub.corrupt("owner/repo/bad.bin")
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
	hub := newHub(t)
	hub.add("owner/repo/a.bin", "aaaa", true)
	hub.add("owner/repo/b.bin", "bbbb", true)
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
	_, err := manager.PullModel(ctx, &schema.Model{Id: "one", Files: urls("hf://owner/repo/a.bin")}, nil)
	assert.ErrorIs(err, context.Canceled)
}

func Test_Pull_006(t *testing.T) {
	// A pull which is interrupted keeps the partial file, and the next pull
	// resumes it
	assert := assert.New(t)
	hub := newHub(t)
	content := strings.Repeat("0123456789", 100)
	hub.add("owner/repo/a.bin", content, true)
	hub.abort["owner/repo/a.bin"] = 300 // Before the hub serves anything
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
		assert.Equal(1000, hub.bytes("owner/repo/a.bin"))
		assert.Equal([2]uint64{1000, 1000}, progress[len(progress)-1])
	}
	assert.Equal([]string{"a.bin", "manifest.json"}, files(t, folder))
}

func Test_Pull_007(t *testing.T) {
	// A partial file starts again when the server doesn't resume it, isn't
	// pulled again when it's complete, and is removed when it isn't what
	// the repository says
	assert := assert.New(t)
	hub := newHub(t)
	content := strings.Repeat("0123456789", 100)
	hub.add("owner/repo/a.bin", content, true)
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
	hub.ranges(false)
	assert.NoError(pull(content[:500]))
	assert.Equal(1000, hub.bytes("owner/repo/a.bin"))
	hub.ranges(true)

	// The partial file is complete, or too long
	gets := hub.gets()
	assert.NoError(pull(content))
	assert.Equal(gets, hub.gets())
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

	hub := newHub(t)
	hub.add("owner/repo/a.bin", "aaaa", true)
	manager, err := model.New(t.TempDir(), model.WithClientOpts(client.OptEndpoint(hub.url), client.OptReqToken(client.Token{Scheme: "Bearer", Value: "secret"})))
	if !assert.NoError(err) {
		t.FailNow()
	}
	_, err = manager.PullModel(context.Background(), &schema.Model{Id: "one", Files: urls("hf://owner/repo/a.bin")}, nil)
	assert.NoError(err)
	hub.mu.Lock()
	defer hub.mu.Unlock()
	if assert.NotEmpty(hub.auth) {
		for _, auth := range hub.auth {
			assert.Equal("Bearer secret", auth)
		}
	}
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
	served    map[string]int // Bytes served
	abort     map[string]int // Aborts the next download after this many bytes
	auth      []string       // The Authorization header of each request
	noRange   bool           // Ignores ranges
	url       string
}

func newHub(t *testing.T) *hub {
	h := &hub{content: map[string]string{}, large: map[string]bool{}, corrupted: map[string]bool{}, get: map[string]int{}, served: map[string]int{}, abort: map[string]int{}}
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
	h.auth = append(h.auth, r.Header.Get("Authorization"))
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
	content := h.content[path]
	if r.Method != http.MethodGet {
		w.Header().Set("Content-Length", strconv.Itoa(len(content)))
		return
	}
	h.get[path]++

	// A range from an offset to the end
	if from, ok := strings.CutPrefix(r.Header.Get("Range"), "bytes="); ok && !h.noRange {
		offset, _ := strconv.Atoi(strings.TrimSuffix(from, "-"))
		if offset >= len(content) {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, len(content)-1, len(content)))
		w.Header().Set("Content-Length", strconv.Itoa(len(content)-offset))
		w.WriteHeader(http.StatusPartialContent)
		content = content[offset:]
	} else {
		w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	}

	// The connection drops part of the way through
	if n, exists := h.abort[path]; exists {
		delete(h.abort, path)
		w.Write([]byte(content[:n]))
		h.served[path] += n
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}
	w.Write([]byte(content))
	h.served[path] += len(content)
}

// ranges sets whether the hub sends ranges
func (h *hub) ranges(v bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.noRange = !v
}

// bytes returns how many bytes of a file were served
func (h *hub) bytes(path string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.served[path]
}

// newManager returns a manager which pulls from the hub, and its directory
func newManager(t *testing.T, h *hub) (*model.Manager, string) {
	t.Helper()
	dir := t.TempDir()
	manager, err := model.New(dir, model.WithClientOpts(client.OptEndpoint(h.url)))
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
