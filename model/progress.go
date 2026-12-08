package model

import (
	"time"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// progress counts the bytes pulled, and reports them now and then
type progress struct {
	fn      ProgressFn
	current uint64
	total   uint64
	last    time.Time
}

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

func newProgress(fn ProgressFn, total uint64) *progress {
	return &progress{fn: fn, total: total}
}

///////////////////////////////////////////////////////////////////////////////
// PRIVATE METHODS

// Write counts bytes as they're pulled
func (p *progress) Write(data []byte) (int, error) {
	p.add(uint64(len(data)))
	return len(data), nil
}

// add counts bytes, and reports them unless they were reported recently
func (p *progress) add(n uint64) {
	p.current += n
	if p.fn != nil && time.Since(p.last) >= progressInterval {
		p.last = time.Now()
		p.fn(p.current, p.total)
	}
}

// sub uncounts bytes, when a file starts again
func (p *progress) sub(n uint64) {
	p.current -= min(n, p.current)
}

// done reports the bytes pulled
func (p *progress) done() {
	if p.fn != nil {
		p.fn(p.current, p.total)
	}
}
