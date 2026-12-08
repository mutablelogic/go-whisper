package inference

import (
	// Packages
	httpresponse "github.com/mutablelogic/go-server/pkg/httpresponse"
	gowhisper "github.com/mutablelogic/go-whisper"
	trace "go.opentelemetry.io/otel/trace"
)

///////////////////////////////////////////////////////////////////////////////
// TYPES

// Opt is an option for the manager
type Opt func(*opts) error

type opts struct {
	engines []gowhisper.Engine
	tracer  trace.Tracer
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
	names := make(map[string]bool, len(o.engines))
	for _, engine := range o.engines {
		if names[engine.Name()] {
			return nil, httpresponse.ErrBadRequest.Withf("engine %q duplicated", engine.Name())
		}
		names[engine.Name()] = true
	}
	return o, nil
}

///////////////////////////////////////////////////////////////////////////////
// PUBLIC METHODS

// WithEngine appends inference engines
func WithEngine(engines ...gowhisper.Engine) Opt {
	return func(o *opts) error {
		for _, engine := range engines {
			if engine == nil {
				return httpresponse.ErrBadRequest.With("nil engine")
			}
			o.engines = append(o.engines, engine)
		}
		return nil
	}
}

// WithTracer sets the OTEL tracer, or nil
func WithTracer(tracer trace.Tracer) Opt {
	return func(o *opts) error {
		o.tracer = tracer
		return nil
	}
}
