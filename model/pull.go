package model

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	// Packages
	otel "github.com/mutablelogic/go-client/pkg/otel"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	schema "github.com/mutablelogic/go-whisper/schema"
	attribute "go.opentelemetry.io/otel/attribute"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// ProgressFn is called with how many bytes of a model's files are pulled,
// and their total, which is zero when it isn't known
type ProgressFn func(current, total uint64)

// source is a file to pull, from a repository
type source struct {
	url    string // As the model has it, such as hf://owner/repo/file
	owner  string
	repo   string
	path   string // Within the repository, and the model's folder
	size   uint64 // Zero when it isn't known
	sha256 string // Empty when it isn't known
}

///////////////////////////////////////////////////////////////////////////////
// GLOBALS

const (
	// The name of a model's manifest, in its folder
	manifestName = "manifest.json"

	// Where hf:// files are pulled from
	defaultEndpoint = "https://huggingface.co"

	// How often progress is reported, at most
	progressInterval = 250 * time.Millisecond
)

var reSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// PullModel pulls a model's files into its folder, owner/repo/id, named by
// its first file, unless it's there already, and returns the model as it's
// pulled, which is its manifest, with each file's path, size and sha256. fn,
// when it isn't nil, is called with the progress. Files pulled before an
// interrupted pull aren't pulled again. The manifest is written last, so a
// folder without one isn't a complete model. Files are hf://owner/repo/path
// URLs. Returns ErrNotFound when a file isn't there, and ErrBadRequest when
// the model can't be pulled.
func (m *Manager) PullModel(ctx context.Context, model *schema.Model, fn ProgressFn) (_ *schema.Model, err error) {
	if model == nil {
		return nil, httpresponse.ErrBadRequest.With("no model")
	}
	ctx, endSpan := otel.StartSpan(m.tracer, ctx, "model.PullModel",
		attribute.String("arg.model", model.Id),
	)
	defer func() { endSpan(err) }()

	sources, err := sources(model)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(m.dir, sources[0].owner, sources[0].repo, model.Id)

	// One pull of a model at a time
	unlock, err := m.lock(ctx, dir)
	if err != nil {
		return nil, err
	}
	defer unlock()

	// The model is there already
	if manifest, err := m.readManifest(dir); err == nil {
		return manifest, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	// The size and hash of each file, and their total
	var total uint64
	known := true
	for _, src := range sources {
		if err := m.head(ctx, src); err != nil {
			return nil, err
		}
		total += src.size
		known = known && src.size > 0
	}
	if !known {
		total = 0
	}

	// Pull the files
	progress := newProgress(fn, total)
	manifest := *model
	manifest.Capabilities = slices.Clone(model.Capabilities)
	manifest.Path = path.Join(sources[0].owner, sources[0].repo, model.Id)
	manifest.Files = make([]schema.ModelFile, 0, len(sources))
	for _, src := range sources {
		file, err := m.pull(ctx, dir, src, progress)
		if err != nil {
			return nil, err
		}
		manifest.Files = append(manifest.Files, *file)
	}
	progress.done()

	// Write the manifest
	manifest.PulledAt = time.Now()
	if err := writeManifest(dir, &manifest); err != nil {
		return nil, err
	}
	return &manifest, nil
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// sources returns the files of a model, or ErrBadRequest when it has none, or
// they aren't hf:// URLs to files in its folder
func sources(model *schema.Model) ([]*source, error) {
	if !validId(model.Id) {
		return nil, httpresponse.ErrBadRequest.Withf("model id %q isn't a folder name", model.Id)
	}
	if len(model.Files) == 0 {
		return nil, httpresponse.ErrBadRequest.Withf("model %q has no files", model.Id)
	}
	result := make([]*source, 0, len(model.Files))
	seen := make(map[string]bool, len(model.Files))
	for _, f := range model.Files {
		file := f.URL
		u, err := url.Parse(file)
		if err != nil || u.Scheme != "hf" || u.Host == "" {
			return nil, httpresponse.ErrBadRequest.Withf("%q isn't an hf:// URL", file)
		}
		repo, rest, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
		if repo == "" || rest == "" || !filepath.IsLocal(rest) || path.Clean(rest) != rest {
			return nil, httpresponse.ErrBadRequest.Withf("%q isn't a file in a repository", file)
		}
		if rest == manifestName || seen[rest] {
			return nil, httpresponse.ErrBadRequest.Withf("model %q has more than one %q", model.Id, rest)
		}
		seen[rest] = true
		result = append(result, &source{url: file, owner: u.Host, repo: repo, path: rest})
	}
	return result, nil
}

// lock locks a model's folder, unless the context is cancelled first, and
// returns the function which unlocks it
func (m *Manager) lock(ctx context.Context, dir string) (func(), error) {
	m.mu.Lock()
	l, exists := m.pulling[dir]
	if !exists {
		l = make(chan struct{}, 1)
		m.pulling[dir] = l
	}
	m.mu.Unlock()
	select {
	case l <- struct{}{}:
		return func() { <-l }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// resolve returns where a file is pulled from
func (m *Manager) resolve(src *source) string {
	segments := strings.Split(src.path, "/")
	for i, segment := range segments {
		segments[i] = url.PathEscape(segment)
	}
	return m.endpoint + "/" + url.PathEscape(src.owner) + "/" + url.PathEscape(src.repo) + "/resolve/main/" + strings.Join(segments, "/")
}

// head sets a file's size and sha256 when the repository says what they are
func (m *Manager) head(ctx context.Context, src *source) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, m.resolve(src), nil)
	if err != nil {
		return err
	}
	// Large files redirect, and the redirect has their size and hash
	client := *m.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if err := status(resp, src); err != nil {
		return err
	}
	if size, err := strconv.ParseUint(resp.Header.Get("X-Linked-Size"), 10, 64); err == nil {
		src.size = size
	} else if resp.StatusCode == http.StatusOK && resp.ContentLength > 0 {
		src.size = uint64(resp.ContentLength)
	}
	// Small files' ETag is a git hash, not their sha256
	if etag := strings.Trim(resp.Header.Get("X-Linked-Etag"), `"`); reSHA256.MatchString(etag) {
		src.sha256 = etag
	}
	return nil
}

// pull pulls a file into a model's folder, unless it's there already, and
// returns its entry in the manifest
func (m *Manager) pull(ctx context.Context, dir string, src *source, progress *progress) (*schema.ModelFile, error) {
	dest := filepath.Join(dir, filepath.FromSlash(src.path))
	file := &schema.ModelFile{Path: src.path, URL: src.url}

	// A file pulled before isn't pulled again
	if info, err := os.Stat(dest); err == nil && info.Mode().IsRegular() && src.size > 0 && uint64(info.Size()) == src.size {
		if sum, err := hashFile(dest); err != nil {
			return nil, err
		} else if src.sha256 == "" || sum == src.sha256 {
			file.Size, file.SHA256 = src.size, sum
			progress.add(src.size)
			return file, nil
		}
	}

	// Pull into a partial file, which is renamed when it's complete. A
	// partial file left by an interrupted pull is resumed.
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return nil, err
	}
	part := filepath.Join(filepath.Dir(dest), "."+filepath.Base(dest)+".part")
	f, err := os.OpenFile(part, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	offset, err := io.Copy(h, f)
	if err != nil {
		return nil, err
	}
	if src.size > 0 && uint64(offset) > src.size {
		if offset, err = restart(f, h); err != nil {
			return nil, err
		}
	}
	progress.add(uint64(offset))
	if src.size == 0 || uint64(offset) < src.size {
		n, err := m.get(ctx, src, f, h, offset, progress)
		if err != nil {
			return nil, err
		}
		offset = n
	}
	if err := f.Close(); err != nil {
		return nil, err
	}

	// Check the file is what the repository says, or start again next time
	file.Size, file.SHA256 = uint64(offset), hex.EncodeToString(h.Sum(nil))
	if src.size > 0 && file.Size != src.size {
		return nil, errors.Join(httpresponse.ErrGatewayError.Withf("%q is %d bytes, not %d", src.url, file.Size, src.size), os.Remove(part))
	}
	if src.sha256 != "" && file.SHA256 != src.sha256 {
		return nil, errors.Join(httpresponse.ErrGatewayError.Withf("%q has sha256 %s, not %s", src.url, file.SHA256, src.sha256), os.Remove(part))
	}
	if err := os.Rename(part, dest); err != nil {
		return nil, err
	}
	return file, nil
}

// get appends a file to the partial file, which has offset bytes already,
// and returns its size. It starts again when the server doesn't resume.
func (m *Manager) get(ctx context.Context, src *source, f *os.File, h hash.Hash, offset int64, progress *progress) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.resolve(src), nil)
	if err != nil {
		return 0, err
	}
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	switch {
	case offset > 0 && resp.StatusCode == http.StatusRequestedRangeNotSatisfiable:
		// The partial file is the whole file
		return offset, nil
	case offset > 0 && resp.StatusCode == http.StatusPartialContent:
		if !strings.HasPrefix(resp.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", offset)) {
			return 0, httpresponse.ErrGatewayError.Withf("%q resumed from the wrong place: %q", src.url, resp.Header.Get("Content-Range"))
		}
	case resp.StatusCode == http.StatusOK:
		progress.sub(uint64(offset))
		if offset, err = restart(f, h); err != nil {
			return 0, err
		}
	default:
		if err := status(resp, src); err != nil {
			return 0, err
		}
		return 0, httpresponse.ErrGatewayError.Withf("%q: %s", src.url, resp.Status)
	}
	n, err := io.Copy(io.MultiWriter(f, h, progress), resp.Body)
	return offset + n, err
}

// restart empties a partial file, and resets its hash
func restart(f *os.File, h hash.Hash) (int64, error) {
	h.Reset()
	if err := f.Truncate(0); err != nil {
		return 0, err
	}
	_, err := f.Seek(0, io.SeekStart)
	return 0, err
}

// status returns an error unless a response is a success or a redirect
func status(resp *http.Response, src *source) error {
	switch {
	case resp.StatusCode < 400:
		return nil
	case resp.StatusCode == http.StatusNotFound:
		return httpresponse.ErrNotFound.Withf("%q", src.url)
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return httpresponse.ErrForbidden.Withf("%q: %s", src.url, resp.Status)
	default:
		return httpresponse.ErrGatewayError.Withf("%q: %s", src.url, resp.Status)
	}
}

// hashFile returns the sha256 of a file
func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// readManifest returns the manifest in a model's folder, with the folder's
// path in the cache, or ErrNotExist
func (m *Manager) readManifest(dir string) (*schema.Model, error) {
	data, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		return nil, err
	}
	manifest := new(schema.Model)
	if err := json.Unmarshal(data, manifest); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, manifestName), err)
	}
	rel, err := filepath.Rel(m.dir, dir)
	if err != nil {
		return nil, err
	}
	manifest.Path = filepath.ToSlash(rel)
	return manifest, nil
}

// writeManifest writes a model's manifest, which replaces any which is there
func writeManifest(dir string, manifest *schema.Model) error {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".manifest-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, manifestName))
}
