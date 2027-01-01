package seq

import (
	"errors"
	"iter"
	"reflect"
	"strconv"
	"testing"
)

type errorItem[T any] struct {
	Value T
	Err   error
}

func withValue[T any](value T) errorItem[T] {
	return errorItem[T]{Value: value}
}

func withError[T any](val T, err error) errorItem[T] {
	return errorItem[T]{Value: val, Err: err}
}

// errorSequence records how many items the consumer requests.
func errorSequence[T any](items []errorItem[T], consumed *int) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		for _, item := range items {
			*consumed++
			if !yield(item.Value, item.Err) {
				return
			}
		}
	}
}

func TestCollectErr(t *testing.T) {
	t.Parallel()
	failure := errors.New("source failure")

	type Expected struct {
		Values    []int
		Err       error
		ToConsume int
	}

	tests := []struct {
		Name     string
		Items    []errorItem[int]
		Expected Expected
	}{
		{Name: "empty"},
		{
			Name:     "values",
			Items:    []errorItem[int]{withValue(0), withValue(2), withValue(3)},
			Expected: Expected{Values: []int{0, 2, 3}, ToConsume: 3},
		},
		{
			Name:     "first error",
			Items:    []errorItem[int]{withError(1, failure), withValue(2)},
			Expected: Expected{Err: failure, ToConsume: 1},
		},
		{
			Name:     "error preserves values",
			Items:    []errorItem[int]{withValue(1), withError(2, failure), withValue(3)},
			Expected: Expected{Values: []int{1}, Err: failure, ToConsume: 2},
		},
	}
	for _, tt := range tests {
		t.Run(tt.Name, func(t *testing.T) {
			t.Parallel()
			consumed := 0
			got, err := CollectErr(errorSequence(tt.Items, &consumed))
			if !reflect.DeepEqual(got, tt.Expected.Values) {
				t.Errorf("CollectErr() values = %v, expected %v", got, tt.Expected.Values)
			}

			if !errors.Is(err, tt.Expected.Err) {
				t.Errorf("CollectErr() error = %v, expected %v", err, tt.Expected.Err)
			}

			if consumed != tt.Expected.ToConsume {
				t.Errorf("consumed = %d, expected %d", consumed, tt.Expected.ToConsume)
			}
		})
	}
}

func TestMapErr(t *testing.T) {
	t.Parallel()
	sourceErr := errors.New("source failure")

	type Expected struct {
		Values    []string
		Err       error
		ToConsume int
	}

	tests := []struct {
		Name     string
		Items    []errorItem[int]
		Func     func(int) string
		Expected Expected
	}{
		{Name: "empty"},
		{
			Name:     "maps values to another type",
			Items:    []errorItem[int]{withValue(1), withValue(2)},
			Func:     func(value int) string { return strconv.Itoa(value) },
			Expected: Expected{Values: []string{"1", "2"}, ToConsume: 2},
		},
		{
			Name:     "first source error",
			Items:    []errorItem[int]{{Value: 9, Err: sourceErr}, {Value: 2}},
			Func:     func(value int) string { return strconv.Itoa(value) },
			Expected: Expected{Err: sourceErr, ToConsume: 1},
		},
		{
			Name:     "source error after value",
			Items:    []errorItem[int]{{Value: 1}, {Value: 9, Err: sourceErr}, {Value: 3}},
			Func:     func(value int) string { return strconv.Itoa(value) },
			Expected: Expected{Values: []string{"1"}, Err: sourceErr, ToConsume: 2},
		},
	}
	for _, tt := range tests {
		t.Run(tt.Name, func(t *testing.T) {
			t.Parallel()

			consumed := 0
			result, err := CollectErr(MapErr(errorSequence(tt.Items, &consumed), tt.Func))
			if !errors.Is(err, tt.Expected.Err) {
				t.Errorf("MapErr() error = %v, expected %v", err, tt.Expected.Err)
			}
			if !reflect.DeepEqual(result, tt.Expected.Values) {
				t.Errorf("MapErr() values = %v, expected %v", result, tt.Expected.Values)
			}
			if consumed != tt.Expected.ToConsume {
				t.Errorf("consumed = %d, expected %d", consumed, tt.Expected.ToConsume)
			}
		})
	}

	t.Run("consumer stops", func(t *testing.T) {
		t.Parallel()
		consumed := 0
		for _, err := range MapErr(errorSequence(
			[]errorItem[int]{withValue(1), withValue(2), withValue(3)},
			&consumed),
			func(value int) string { return strconv.Itoa(value) }) {
			if err != nil {
				t.Fatal(err)
			}
			break
		}
		if consumed != 1 {
			t.Errorf("consumed = %d, expected %d", consumed, 1)
		}
	})
}

func TestFilterErr(t *testing.T) {
	t.Parallel()
	failure := errors.New("source failure")

	type Expected struct {
		Values    []int
		Err       error
		ToConsume int
	}

	tests := []struct {
		Name     string
		Items    []errorItem[int]
		Func     func(int) bool
		Expected Expected
	}{
		{Name: "empty"},
		{
			Name:     "all match",
			Items:    []errorItem[int]{{Value: 2}, {Value: 4}},
			Func:     func(value int) bool { return true },
			Expected: Expected{Values: []int{2, 4}, ToConsume: 2},
		},
		{
			Name:     "none match",
			Items:    []errorItem[int]{{Value: 1}, {Value: 3}},
			Func:     func(value int) bool { return false },
			Expected: Expected{Values: nil, ToConsume: 2},
		},
		{
			Name:     "mixed matches",
			Items:    []errorItem[int]{{Value: 1}, {Value: 2}, {Value: 3}, {Value: 4}},
			Func:     func(value int) bool { return value%2 == 0 },
			Expected: Expected{Values: []int{2, 4}, ToConsume: 4},
		},
		{
			Name:     "first error bypasses predicate",
			Items:    []errorItem[int]{{Value: 1, Err: failure}, {Value: 2}},
			Func:     func(value int) bool { return true },
			Expected: Expected{Values: nil, Err: failure, ToConsume: 1},
		},
		{
			Name:     "error after match",
			Items:    []errorItem[int]{{Value: 2}, {Value: 3, Err: failure}, {Value: 4}},
			Func:     func(value int) bool { return true },
			Expected: Expected{Values: []int{2}, Err: failure, ToConsume: 2},
		},
		{
			Name:     "error after rejected value",
			Items:    []errorItem[int]{{Value: 1}, {Value: 3, Err: failure}, {Value: 4}},
			Func:     func(value int) bool { return value%2 == 0 },
			Expected: Expected{Values: nil, Err: failure, ToConsume: 2},
		},
	}
	for _, tt := range tests {
		t.Run(tt.Name, func(t *testing.T) {
			t.Parallel()
			consumed := 0
			result, err := CollectErr(FilterErr(errorSequence(tt.Items, &consumed), tt.Func))
			if !errors.Is(err, tt.Expected.Err) {
				t.Errorf("FilterErr() error = %v, expected %v", err, tt.Expected.Err)
			}
			if !reflect.DeepEqual(result, tt.Expected.Values) {
				t.Errorf("FilterErr() values = %v, expected %v", result, tt.Expected.Values)
			}
			if consumed != tt.Expected.ToConsume {
				t.Errorf("consumed = %d, expected %d", consumed, tt.Expected.ToConsume)
			}
		})
	}

	t.Run("consumer stops", func(t *testing.T) {
		t.Parallel()
		consumed := 0
		for _, err := range FilterErr(errorSequence(
			[]errorItem[int]{withValue(1), withValue(2), withValue(3)},
			&consumed),
			func(value int) bool { return value%2 == 0 }) {
			if err != nil {
				t.Fatal(err)
			}
			break
		}
		if consumed != 2 {
			t.Errorf("consumed = %d, expected %d", consumed, 2)
		}
	})
}
