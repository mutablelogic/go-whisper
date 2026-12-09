package model

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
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
	url     string // As the model has it, such as hf://owner/repo/file
	owner   string
	repo    string
	path    string // Within the repository, and the model's folder
	size    uint64 // Zero when it isn't known
	sha256  string // Empty when it isn't known
	gitSHA1 string // A small file's git blob hash, or empty when it isn't known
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

var (
	reSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)
	reSHA1   = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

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
		if manifest.Id != model.Id {
			return nil, httpresponse.ErrInternalError.Withf("the manifest in %q is of model %q", manifest.Path, manifest.Id)
		}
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
	manifest.Voices = slices.Clone(model.Voices)
	manifest.Languages = slices.Clone(model.Languages)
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
		if !validName(u.Host) || !validName(repo) {
			return nil, httpresponse.ErrBadRequest.Withf("%q isn't in a repository", file)
		}
		if rest == "" || !filepath.IsLocal(rest) || path.Clean(rest) != rest || hidden(rest) {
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

// hidden returns true when a path has a name starting with a dot, which
// could be a partial file's
func hidden(path string) bool {
	for name := range strings.SplitSeq(path, "/") {
		if strings.HasPrefix(name, ".") {
			return true
		}
	}
	return false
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

// pull pulls a file into a model's folder, unless it's there already, and
// returns its entry in the manifest
func (m *Manager) pull(ctx context.Context, dir string, src *source, progress *progress) (*schema.ModelFile, error) {
	dest := filepath.Join(dir, filepath.FromSlash(src.path))
	file := &schema.ModelFile{Path: src.path, URL: src.url}

	// A file pulled before isn't pulled again
	if info, err := os.Stat(dest); err == nil && info.Mode().IsRegular() && src.size > 0 && uint64(info.Size()) == src.size {
		if sum, err := hashFile(dest); err != nil {
			return nil, err
		} else if (src.sha256 == "" || sum == src.sha256) && gitBlobMatches(dest, src) {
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
	if !gitBlobMatches(part, src) {
		return nil, errors.Join(httpresponse.ErrGatewayError.Withf("%q isn't git blob %s", src.url, src.gitSHA1), os.Remove(part))
	}
	if err := os.Rename(part, dest); err != nil {
		return nil, err
	}
	return file, nil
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

// gitBlobMatches returns true when a file is the git blob the repository
// says it is, or it doesn't say
func gitBlobMatches(path string, src *source) bool {
	if src.gitSHA1 == "" {
		return true
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return false
	}
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", info.Size())
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return hex.EncodeToString(h.Sum(nil)) == src.gitSHA1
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
