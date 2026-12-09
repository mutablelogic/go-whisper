package llamacpp

import (
	// Packages
	trace "go.opentelemetry.io/otel/trace"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Opt is an option for the engine
type Opt func(*opts) error

type opts struct {
	tracer trace.Tracer
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// WithTracer sets the tracer of the engine's and its models' methods.
// Without it, or when it's nil, they aren't traced.
func WithTracer(tracer trace.Tracer) Opt {
	return func(o *opts) error {
		o.tracer = tracer
		return nil
	}
}
