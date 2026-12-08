package model

import (
	"context"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"

	// Packages
	client "github.com/mutablelogic/go-client"
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// headers is the headers of a response
type headers http.Header

// linked records what the repository says of a file, in the response which
// redirects to it, when it's large, or else its own
type linked struct {
	mu     sync.Mutex
	size   string
	sha256 string
}

// download appends a response to a partial file, which has offset bytes
// already, unless the response is the whole file, when it starts again
type download struct {
	src      *source
	f        *os.File
	h        hash.Hash
	progress *progress
	offset   int64
}

// roundTripper is a function which is a http.RoundTripper
type roundTripper func(*http.Request) (*http.Response, error)

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// head sets a file's size and sha256 when the repository says what they are
func (m *Manager) head(ctx context.Context, src *source) error {
	var resp headers
	linked := new(linked)
	if err := m.client.DoWithContext(ctx, client.NewRequestEx(http.MethodHead, ""), &resp, m.path(src), client.OptReqTransport(linked.transport)); err != nil {
		return httpError(err, src)
	}
	if size, err := strconv.ParseUint(linked.size, 10, 64); err == nil {
		src.size = size
	} else if size, err := strconv.ParseUint(http.Header(resp).Get("Content-Length"), 10, 64); err == nil {
		src.size = size
	}
	// Large files' ETag is their sha256, and small files' their git blob
	// hash. The ETag is the redirect's, or the file's when there's none.
	etag := linked.sha256
	if etag == "" {
		etag = http.Header(resp).Get("ETag")
	}
	switch etag := strings.Trim(etag, `"`); {
	case reSHA256.MatchString(etag):
		src.sha256 = etag
	case reSHA1.MatchString(etag):
		src.gitSHA1 = etag
	}
	return nil
}

// get appends a file to the partial file, which has offset bytes already,
// and returns its size. It starts again when the server doesn't resume.
func (m *Manager) get(ctx context.Context, src *source, f *os.File, h hash.Hash, offset int64, progress *progress) (int64, error) {
	opts := []client.RequestOpt{m.path(src), client.OptNoTimeout()}
	if offset > 0 {
		opts = append(opts, client.OptReqHeader("Range", fmt.Sprintf("bytes=%d-", offset)))
	}
	d := &download{src: src, f: f, h: h, progress: progress, offset: offset}
	if err := m.client.DoWithContext(ctx, client.NewRequest(), d, opts...); err != nil {
		// The partial file isn't part of the file, such as when it's longer,
		// so start again
		if offset > 0 && statusOf(err) == http.StatusRequestedRangeNotSatisfiable {
			progress.sub(uint64(offset))
			if _, err := restart(f, h); err != nil {
				return 0, err
			}
			return m.get(ctx, src, f, h, 0, progress)
		}
		return 0, httpError(err, src)
	}
	return d.offset, nil
}

// path returns the request's path of a file in its repository
func (m *Manager) path(src *source) client.RequestOpt {
	segments := []any{src.owner, src.repo, "resolve", "main"}
	for segment := range strings.SplitSeq(src.path, "/") {
		segments = append(segments, segment)
	}
	return client.OptPath(segments...)
}

// Unmarshal keeps the headers
func (h *headers) Unmarshal(header http.Header, _ io.Reader) error {
	*h = headers(header.Clone())
	return nil
}

// transport records the size and hash which any response says
func (l *linked) transport(next http.RoundTripper) http.RoundTripper {
	return roundTripper(func(req *http.Request) (*http.Response, error) {
		resp, err := next.RoundTrip(req)
		if err == nil {
			l.mu.Lock()
			defer l.mu.Unlock()
			if v := resp.Header.Get("X-Linked-Size"); v != "" && l.size == "" {
				l.size = v
			}
			if v := resp.Header.Get("X-Linked-Etag"); v != "" && l.sha256 == "" {
				l.sha256 = v
			}
		}
		return resp, err
	})
}

func (fn roundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

// Unmarshal appends the response to the partial file, or starts again when
// it's the whole file, not the rest of it
func (d *download) Unmarshal(header http.Header, r io.Reader) error {
	if d.offset > 0 {
		if cr := header.Get("Content-Range"); cr == "" {
			d.progress.sub(uint64(d.offset))
			offset, err := restart(d.f, d.h)
			if err != nil {
				return err
			}
			d.offset = offset
		} else if !strings.HasPrefix(cr, fmt.Sprintf("bytes %d-", d.offset)) {
			return httpresponse.ErrGatewayError.Withf("%q resumed from the wrong place: %q", d.src.url, cr)
		}
	}
	n, err := io.Copy(io.MultiWriter(d.f, d.h, d.progress), r)
	d.offset += n
	return err
}

// statusOf returns the status code of a response's error, or zero when the
// error isn't a response's
func statusOf(err error) int {
	var code httpresponse.Err
	if errors.As(err, &code) {
		return int(code)
	}
	var resp httpresponse.ErrResponse
	if errors.As(err, &resp) {
		return resp.Code
	}
	return 0
}

// httpError returns the error of pulling a file
func httpError(err error, src *source) error {
	switch statusOf(err) {
	case 0:
		return err
	case http.StatusNotFound:
		return httpresponse.ErrNotFound.Withf("%q", src.url)
	case http.StatusUnauthorized, http.StatusForbidden:
		return httpresponse.ErrForbidden.Withf("%q: %w", src.url, err)
	default:
		return httpresponse.ErrGatewayError.Withf("%q: %w", src.url, err)
	}
}
