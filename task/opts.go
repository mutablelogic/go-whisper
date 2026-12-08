package task

import (
	"time"

	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	trace "go.opentelemetry.io/otel/trace"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Opt is an option for the manager
type Opt func(*opts) error

type opts struct {
	tracer      trace.Tracer
	retention   time.Duration
	concurrency uint
}

///////////////////////////////////////////////////////////////////////////////
// LIFECYCLE

func applyOpts(opt ...Opt) (*opts, error) {
	o := new(opts)
	for _, fn := range opt {
		if err := fn(o); err != nil {
			return nil, err
		}
	}
	return o, nil
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// WithTracer sets the tracer of the manager's methods and tasks' runs.
// Without it, or when it's nil, they aren't traced.
func WithTracer(tracer trace.Tracer) Opt {
	return func(o *opts) error {
		o.tracer = tracer
		return nil
	}
}

// WithConcurrency sets how many tasks run at once. The others are queued,
// and run in the order they were added, as tasks finish. Without it, or
// when it's zero, tasks run as soon as they're added.
func WithConcurrency(n uint) Opt {
	return func(o *opts) error {
		o.concurrency = n
		return nil
	}
}

// WithRetention sets how long the records of finished tasks (done, failed
// or cancelled) are kept, from when they finished. Run deletes them after
// that. Without it, or when it's zero, they're kept.
func WithRetention(d time.Duration) Opt {
	return func(o *opts) error {
		if d < 0 {
			return httpresponse.ErrBadRequest.Withf("retention must not be negative, got %v", d)
		}
		o.retention = d
		return nil
	}
}
