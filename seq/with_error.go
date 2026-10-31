package seq

import "iter"

// CollectErr collects all values from a sequence of values and errors into a slice.
// If any error is encountered, it returns the collected values and the error.
func CollectErr[T any](it iter.Seq2[T, error]) ([]T, error) {
	var xs []T
	for x, err := range it {
		if err != nil {
			return xs, err
		}
		xs = append(xs, x)
	}
	return xs, nil
}

// MapErr applies a function to each value in a sequence of values and errors,
// returning a new sequence of transformed values and errors.
func MapErr[T, U any](it iter.Seq2[T, error], f func(T) U) iter.Seq2[U, error] {
	return func(yield func(U, error) bool) {
		var zero U
		for x, err := range it {
			if err != nil {
				yield(zero, err)
				return
			}

			if !yield(f(x), nil) {
				return
			}
		}
	}
}

// FilterErr filters a sequence of values and errors based on a predicate function,
// returning a new sequence of values and errors that satisfy the predicate.
func FilterErr[T any](it iter.Seq2[T, error], f func(T) bool) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		for x, err := range it {
			if err != nil {
				yield(x, err)
				return
			}

			if !f(x) {
				continue
			}

			if !yield(x, nil) {
				return
			}
		}
	}
}
