package slog

import (
	"errors"
	"log/slog"
	"sync"

	"github.com/kellegous/poop"
)

type SetupOptions struct {
	registry     *SinkRegistry
	defaultSinks func() []*Sink
}

type SetupOption func(*SetupOptions)

func WithSinkRegistry(r *SinkRegistry) SetupOption {
	return func(o *SetupOptions) {
		o.registry = r
	}
}

func WithDefaultSinks(f func() []*Sink) SetupOption {
	return func(o *SetupOptions) {
		o.defaultSinks = f
	}
}

func MustSetup(sinks []*Sink, opts ...SetupOption) (*slog.Logger, func() error) {
	l, shutdown, err := Setup(sinks, opts...)
	if err != nil {
		panic(err)
	}
	return l, shutdown
}

// Setup builds a logger from the configured sinks. Call the returned shutdown
// function to close all handlers and collect their errors. Shutdown is safe to
// call repeatedly.
func Setup(sinks []*Sink, opts ...SetupOption) (*slog.Logger, func() error, error) {
	var o SetupOptions
	for _, opt := range opts {
		opt(&o)
	}

	if o.registry == nil {
		o.registry = NewSinkRegistry()
	}

	if len(sinks) == 0 && o.defaultSinks != nil {
		sinks = o.defaultSinks()
	}

	handlers := make([]Handler, 0, len(sinks))
	shutdown := sync.OnceValue(func() error {
		var err error
		for _, h := range handlers {
			err = errors.Join(err, h.Close())
		}
		return err
	})
	for _, s := range sinks {
		h, err := o.registry.create(s)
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
		hs := make([]slog.Handler, len(handlers))
		for i, h := range handlers {
			hs[i] = h
		}
		return slog.New(slog.NewMultiHandler(hs...)), shutdown, nil
	}
}
