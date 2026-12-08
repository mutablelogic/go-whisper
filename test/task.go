package test

import (
	"io"
	"sync"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Reader is a reader which counts how many times it's closed
type Reader struct {
	io.Reader
	mu     sync.Mutex
	closed int
}

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

// NewReader returns a reader of r, which can be closed
func NewReader(r io.Reader) *Reader {
	return &Reader{Reader: r}
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// Close counts the close
func (r *Reader) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed++
	return nil
}

// Closed returns how many times the reader is closed
func (r *Reader) Closed() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closed
}
