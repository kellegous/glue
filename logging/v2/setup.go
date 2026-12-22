package logging

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"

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

// Setup builds a logger and passes a lifecycle context to its sink factories.
// Canceling ctx signals the sinks to shut down. Call the returned shutdown
// function to cancel the sink context, wait for handlers that implement
// io.Closer, and collect their errors. Shutdown is safe to call repeatedly.
func Setup(ctx context.Context, sinks []*Sink, opts ...SetupOption) (*slog.Logger, func() error, error) {
	var o SetupOptions
	for _, opt := range opts {
		opt(&o)
	}

	if o.registry == nil {
		o.registry = NewSinkRegistry()
	}

	handlers := make([]slog.Handler, 0, len(sinks))
	ctx, cancel := context.WithCancel(ctx)
	shutdown := sync.OnceValue(func() error {
		cancel()
		var err error
		for _, h := range handlers {
			if closer, ok := h.(io.Closer); ok {
				err = errors.Join(err, closer.Close())
			}
		}
		return err
	})
	for _, s := range sinks {
		h, err := o.registry.create(ctx, s)
		if err != nil {
			return nil, nil, errors.Join(poop.Chain(err), shutdown())
		}
		handlers = append(handlers, h)
	}

	switch len(handlers) {
	case 0:
		return slog.Default(), shutdown, nil
	case 1:
		return slog.New(handlers[0]), shutdown, nil
	default:
		return slog.New(slog.NewMultiHandler(handlers...)), shutdown, nil
	}
}
