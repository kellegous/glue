package seq

import "iter"

// Chunked returns a sequence of slices of size n from the input sequence.
// The last slice may be smaller than n if the input sequence does not
// divide evenly.
func Chunked[T any](it iter.Seq[T], n int) iter.Seq[[]T] {
	return func(yield func([]T) bool) {
		batch := make([]T, 0, n)
		for x := range it {
			batch = append(batch, x)
			if len(batch) == n {
				if !yield(batch) {
					return
				}
				batch = make([]T, 0, n)
			}
		}
		if len(batch) > 0 {
			if !yield(batch) {
				return
			}
		}
	}
}

func Map[T, U any](it iter.Seq[T], f func(T) U) iter.Seq[U] {
	return func(yield func(U) bool) {
		for x := range it {
			if !yield(f(x)) {
				return
			}
		}
	}
}

func Filter[T any](it iter.Seq[T], f func(T) bool) iter.Seq[T] {
	return func(yield func(T) bool) {
		for x := range it {
			if !f(x) {
				continue
			}

			if !yield(x) {
				return
			}
		}
	}
}
