package slog

import (
	"errors"
	"log/slog"
	"net/url"
	"sync"

	"github.com/kellegous/poop"
)

// Options configures logger construction in [NewLogger] and [Setup].
type Options struct {
	registry     *SinkRegistry
	defaultSinks func() []*Sink
}

// Option configures [Options] for [NewLogger] and [Setup].
type Option func(*Options)

// WithSinkRegistry configures the [SinkRegistry] used to construct sink
// handlers.
func WithSinkRegistry(r *SinkRegistry) Option {
	return func(o *Options) {
		o.registry = r
	}
}

// WithDefaultSinks configures the fallback sink provider used when no sinks are
// supplied to [NewLogger] or [Setup].
func WithDefaultSinks(f func() []*Sink) Option {
	return func(o *Options) {
		o.defaultSinks = f
	}
}

// NewLogger builds a logger from sinks without modifying the global default
// logger. When sinks is empty, it falls back to the configured default sinks
// (by default, JSON output to stderr). Call the returned shutdown function to
// close all handlers and collect their errors; shutdown is safe to call
// repeatedly.
func NewLogger(sinks []*Sink, opts ...Option) (*slog.Logger, func() error, error) {
	o := Options{
		defaultSinks: func() []*Sink {
			return []*Sink{
				{
					Name:   "stderr",
					Params: url.Values{"format": []string{"text"}},
				},
			}
		},
		registry: NewSinkRegistry(),
	}

	for _, opt := range opts {
		opt(&o)
	}

	if len(sinks) == 0 {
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

// Setup builds a logger with [NewLogger] and installs it as the global default
// via [slog.SetDefault]. Call the returned shutdown function to close all
// handlers and collect their errors; shutdown is safe to call repeatedly.
func Setup(sinks []*Sink, opts ...Option) (*slog.Logger, func() error, error) {
	lg, shutdown, err := NewLogger(sinks, opts...)
	if err != nil {
		return nil, nil, poop.Chain(err)
	}
	slog.SetDefault(lg)
	return lg, shutdown, nil
}

// MustSetup is like [Setup] but panics if logger setup fails.
func MustSetup(sinks []*Sink, opts ...Option) (*slog.Logger, func() error) {
	l, shutdown, err := Setup(sinks, opts...)
	if err != nil {
		panic(err)
	}
	return l, shutdown
}
