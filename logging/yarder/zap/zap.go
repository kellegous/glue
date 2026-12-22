// Package zap provides deprecated forwarding shims to
// [github.com/kellegous/glue/logging/zap/yarder].
//
// Deprecated: Use [github.com/kellegous/glue/logging/zap/yarder] instead.
package zap

import (
	"time"

	"github.com/kellegous/glue/logging/zap/yarder"
)

// RegisterOptions configures the Yarder sink for zap.
//
// Deprecated: Use [yarder.RegisterOptions] instead.
//
//go:fix inline
type RegisterOptions = yarder.RegisterOptions

// RegisterOption modifies RegisterOptions during sink registration.
//
// Deprecated: Use [yarder.RegisterOption] instead.
//
//go:fix inline
type RegisterOption = yarder.RegisterOption

// WithApp sets the default application name for Yarder log requests.
//
// Deprecated: Use [yarder.WithApp] instead.
//
//go:fix inline
func WithApp(app string) yarder.RegisterOption {
	return yarder.WithApp(app)
}

// WithQueueSize sets the default queue size for Yarder log requests.
//
// Deprecated: Use [yarder.WithQueueSize] instead.
//
//go:fix inline
func WithQueueSize(queueSize int) yarder.RegisterOption {
	return yarder.WithQueueSize(queueSize)
}

// WithDrainTimeout sets the default drain timeout for Sync calls.
//
// Deprecated: Use [yarder.WithDrainTimeout] instead.
//
//go:fix inline
func WithDrainTimeout(drainTimeout time.Duration) yarder.RegisterOption {
	return yarder.WithDrainTimeout(drainTimeout)
}

// WithRetryLimit sets the default retry limit for delivery attempts.
//
// Deprecated: Use [yarder.WithRetryLimit] instead.
//
//go:fix inline
func WithRetryLimit(retryLimit uint) yarder.RegisterOption {
	return yarder.WithRetryLimit(retryLimit)
}

// WithBaseRetryDelay sets the default initial retry backoff delay.
//
// Deprecated: Use [yarder.WithBaseRetryDelay] instead.
//
//go:fix inline
func WithBaseRetryDelay(baseRetryDelay time.Duration) yarder.RegisterOption {
	return yarder.WithBaseRetryDelay(baseRetryDelay)
}

// WithMaxRetryDelay sets the default maximum retry backoff delay.
//
// Deprecated: Use [yarder.WithMaxRetryDelay] instead.
//
//go:fix inline
func WithMaxRetryDelay(maxRetryDelay time.Duration) yarder.RegisterOption {
	return yarder.WithMaxRetryDelay(maxRetryDelay)
}

// WithRequestTimeout sets the default per-request timeout for delivery attempts.
//
// Deprecated: Use [yarder.WithRequestTimeout] instead.
//
//go:fix inline
func WithRequestTimeout(requestTimeout time.Duration) yarder.RegisterOption {
	return yarder.WithRequestTimeout(requestTimeout)
}

// Register registers the Yarder HTTP and HTTPS sinks with zap.
//
// Deprecated: Use [yarder.Register] instead.
//
//go:fix inline
func Register(opts ...yarder.RegisterOption) error {
	return yarder.Register(opts...)
}
