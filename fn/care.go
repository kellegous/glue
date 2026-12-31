package fn

import (
	"errors"

	"github.com/kellegous/poop"
)

func WithCare(fn func() error, err *error) {
	if cErr := fn(); cErr != nil {
		*err = poop.Chain(errors.Join(*err, cErr))
	}
}

func WithAbandon(fn func() error) {
	_ = fn()
}

func WithPrejudice(fn func() error) {
	if err := fn(); err != nil {
		panic(err)
	}
}
