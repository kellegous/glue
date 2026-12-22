package yarder

import (
	"log/slog"
	"time"

	"github.com/kellegous/poop"

	slog_logging "github.com/kellegous/glue/logging/slog"
)

const (
	defaultQueueSize      = 100
	defaultDrainTimeout   = time.Minute
	defaultRetryLimit     = 5
	defaultBaseRetryDelay = 100 * time.Millisecond
	defaultMaxRetryDelay  = 10 * time.Second
	defaultRequestTimeout = 30 * time.Second
	defaultLevel          = slog.LevelInfo
)

type RegisterOptions struct {
	app            string
	queueSize      int
	drainTimeout   time.Duration
	retryLimit     uint
	baseRetryDelay time.Duration
	maxRetryDelay  time.Duration
	requestTimeout time.Duration
	level          slog.Level
}

func defaultRegisterOptions(opts []RegisterOption) RegisterOptions {
	o := RegisterOptions{
		queueSize:      defaultQueueSize,
		drainTimeout:   defaultDrainTimeout,
		retryLimit:     defaultRetryLimit,
		baseRetryDelay: defaultBaseRetryDelay,
		maxRetryDelay:  defaultMaxRetryDelay,
		requestTimeout: defaultRequestTimeout,
		level:          defaultLevel,
	}
	for _, opt := range opts {
		opt(&o)
	}
	return o
}

func (o RegisterOptions) validate() error {
	if o.queueSize <= 0 {
		return poop.New("queue-size must be positive")
	}
	if o.requestTimeout <= 0 {
		return poop.New("request-timeout must be positive")
	}
	return nil
}

type RegisterOption func(*RegisterOptions)

func WithApp(app string) RegisterOption {
	return func(o *RegisterOptions) {
		o.app = app
	}
}

func WithQueueSize(queueSize int) RegisterOption {
	return func(o *RegisterOptions) {
		o.queueSize = queueSize
	}
}

func WithDrainTimeout(drainTimeout time.Duration) RegisterOption {
	return func(o *RegisterOptions) {
		o.drainTimeout = drainTimeout
	}
}

func WithRetryLimit(retryLimit uint) RegisterOption {
	return func(o *RegisterOptions) {
		o.retryLimit = retryLimit
	}
}

func WithBaseRetryDelay(baseRetryDelay time.Duration) RegisterOption {
	return func(o *RegisterOptions) {
		o.baseRetryDelay = baseRetryDelay
	}
}

func WithMaxRetryDelay(maxRetryDelay time.Duration) RegisterOption {
	return func(o *RegisterOptions) {
		o.maxRetryDelay = maxRetryDelay
	}
}

func WithRequestTimeout(requestTimeout time.Duration) RegisterOption {
	return func(o *RegisterOptions) {
		o.requestTimeout = requestTimeout
	}
}

func WithLevel(level slog.Level) RegisterOption {
	return func(o *RegisterOptions) {
		o.level = level
	}
}

// Register adds the "yarder" sink factory to r using opts as defaults.
func Register(r *slog_logging.SinkRegistry, opts ...RegisterOption) error {
	if r == nil {
		return poop.New("sink registry is nil")
	}
	o := defaultRegisterOptions(opts)
	if err := o.validate(); err != nil {
		return poop.Chain(err)
	}
	r.With("yarder", factoryWith(o))
	return nil
}

// FactoryFor returns a HandlerFactory for a Yarder HTTP or HTTPS endpoint,
// using opts as defaults that sink parameters may override. Supply the
// endpoint in the required url parameter. Optional parameters include app,
// queue-size, drain-timeout, retry-limit, base-retry-delay, max-retry-delay,
// request-timeout, and level.
//
// Each returned handler and all handlers derived from it share a queue and
// support Sync and Close. Canceling ctx triggers Close. Delivery is best
// effort, including during a drain.
func FactoryFor(opts ...RegisterOption) slog_logging.HandlerFactory {
	return factoryWith(defaultRegisterOptions(opts))
}
