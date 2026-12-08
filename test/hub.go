package test

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Hub is a fake Hugging Face, which redirects large files to a CDN with
// their size and sha256, and serves small files with a git hash
type Hub struct {
	mu        sync.Mutex
	content   map[string]string
	large     map[string]bool
	corrupted map[string]bool
	get       map[string]int
	served    map[string]int  // Bytes served
	abort     map[string]int  // Aborts the next download after this many bytes
	auth      []string        // The Authorization header of each request
	noRange   bool            // Ignores ranges
	unsized   map[string]bool // Doesn't say how large a file is
	url       string
}

// NewHub returns a hub, which is closed after the test
func NewHub(t testing.TB) *Hub {
	h := &Hub{content: map[string]string{}, large: map[string]bool{}, corrupted: map[string]bool{}, unsized: map[string]bool{}, get: map[string]int{}, served: map[string]int{}, abort: map[string]int{}}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	h.url = server.URL
	return h
}

// Add adds a file to the hub, such as owner/repo/file, which is large when
// it redirects to the CDN with its size and sha256
func (h *Hub) Add(path, content string, large bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.content[path], h.large[path] = content, large
}

// Corrupt makes the hub say a file's sha256 is something else
func (h *Hub) Corrupt(path string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.corrupted[path] = true
}

// Gets returns how many times each file was downloaded
func (h *Hub) Gets() map[string]int {
	h.mu.Lock()
	defer h.mu.Unlock()
	result := make(map[string]int, len(h.get))
	for k, v := range h.get {
		result[k] = v
	}
	return result
}

func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		sha := sha256sum(content)
		if h.corrupted[path] {
			sha = sha256sum("something else")
		}
		if !h.unsized[path] {
			w.Header().Set("X-Linked-Size", strconv.Itoa(len(content)))
		}
		w.Header().Set("X-Linked-Etag", `"`+sha+`"`)
		http.Redirect(w, r, "/cdn/"+path, http.StatusFound)
	default:
		sha := gitsha1(content)
		if h.corrupted[path] {
			sha = gitsha1("something else")
		}
		w.Header().Set("X-Linked-Etag", `"`+sha+`"`)
		h.serve(w, r, path)
	}
}

func (h *Hub) serve(w http.ResponseWriter, r *http.Request, path string) {
	content := h.content[path]
	if r.Method != http.MethodGet {
		if !h.unsized[path] {
			w.Header().Set("Content-Length", strconv.Itoa(len(content)))
		}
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
	} else if !h.unsized[path] {
		w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	} else {
		// Without a length, the response is chunked
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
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

// Ranges sets whether the hub sends ranges
func (h *Hub) Ranges(v bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.noRange = !v
}

// Bytes returns how many bytes of a file were served
func (h *Hub) Bytes(path string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.served[path]
}

// Unsized makes the hub not say how large a file is
func (h *Hub) Unsized(path string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.unsized[path] = true
}

// Abort makes the next download of a file drop after n bytes
func (h *Hub) Abort(path string, n int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.abort[path] = n
}

// Auth returns the Authorization header of each request
func (h *Hub) Auth() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.auth)
}

// URL returns where the hub is
func (h *Hub) URL() string {
	return h.url
}

// gitsha1 returns the git blob hash of content, which is a small file's ETag
func gitsha1(content string) string {
	sum := sha1.Sum([]byte(fmt.Sprintf("blob %d\x00%s", len(content), content)))
	return hex.EncodeToString(sum[:])
}

func sha256sum(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}
