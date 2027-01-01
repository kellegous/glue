package fn

import (
	"errors"

	"github.com/kellegous/poop"
)

// WithCare calls fn. If fn returns an error, WithCare records its caller's
// frame on that error and stores it in *err, joining it with any existing
// error. If fn succeeds, *err is unchanged.
// To report a cleanup error from a defer, pass the address of a named error result.
func WithCare(fn func() error, err *error) {
	if cErr := fn(); cErr != nil {
		// Record the caller that deferred WithCare on the cleanup error.
		cErr = poop.Chain(cErr, poop.WithSkippedFrames(1))
		if *err != nil {
			cErr = errors.Join(*err, cErr)
		}
		*err = cErr
	}
}

// WithAbandon calls fn and discards its returned error.
func WithAbandon(fn func() error) {
	_ = fn()
}

// WithPrejudice calls fn and panics with any error it returns.
func WithPrejudice(fn func() error) {
	if err := fn(); err != nil {
		panic(err)
	}
}
