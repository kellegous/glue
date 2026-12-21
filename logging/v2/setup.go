package logging

import (
	"log/slog"

	"github.com/kellegous/poop"
)

type SetupOptions struct {
	registry *SinkRegistry
}

type SetupOption func(*SetupOptions)

func WithSinkRegistry(r *SinkRegistry) SetupOption {
	return func(o *SetupOptions) {
		o.registry = r
	}
}

func Setup(sinks []*Sink, opts ...SetupOption) (*slog.Logger, error) {
	var o SetupOptions
	for _, opt := range opts {
		opt(&o)
	}

	if o.registry == nil {
		o.registry = NewSinkRegistry()
	}

	handlers := make([]slog.Handler, 0, len(sinks))
	for _, s := range sinks {
		h, err := o.registry.create(s)
		if err != nil {
			return nil, poop.Chain(err)
		}
		handlers = append(handlers, h)
	}

	switch len(handlers) {
	case 0:
		return slog.Default(), nil
	case 1:
		return slog.New(handlers[0]), nil
	default:
		return slog.New(slog.NewMultiHandler(handlers...)), nil
	}
}
