package seq

import (
	"iter"
	"reflect"
	"strconv"
	"testing"
)

// sequence records how many items the consumer requests.
func sequence[T any](items []T, consumed *int) iter.Seq[T] {
	return func(yield func(T) bool) {
		for _, item := range items {
			*consumed++
			if !yield(item) {
				return
			}
		}
	}
}

func TestChunked(t *testing.T) {
	t.Parallel()

	type Expected struct {
		Values    [][]int
		ToConsume int
	}

	tests := []struct {
		Name      string
		Items     []int
		Size      int
		StopAfter int
		Expected  Expected
	}{
		{Name: "empty", Size: 2},
		{
			Name:     "size one",
			Items:    []int{0, 1, 2},
			Size:     1,
			Expected: Expected{Values: [][]int{{0}, {1}, {2}}, ToConsume: 3},
		},
		{
			Name:     "exact batches",
			Items:    []int{1, 2, 3, 4},
			Size:     2,
			Expected: Expected{Values: [][]int{{1, 2}, {3, 4}}, ToConsume: 4},
		},
		{
			Name:     "partial final batch",
			Items:    []int{1, 2, 3, 4, 5},
			Size:     2,
			Expected: Expected{Values: [][]int{{1, 2}, {3, 4}, {5}}, ToConsume: 5},
		},
		{
			Name:     "size exceeds input",
			Items:    []int{1, 2},
			Size:     3,
			Expected: Expected{Values: [][]int{{1, 2}}, ToConsume: 2},
		},
		{
			Name:      "consumer stops after full batch",
			Items:     []int{1, 2, 3, 4, 5},
			Size:      2,
			StopAfter: 1,
			Expected:  Expected{Values: [][]int{{1, 2}}, ToConsume: 2},
		},
		{
			Name:      "consumer stops after partial batch",
			Items:     []int{1, 2, 3},
			Size:      2,
			StopAfter: 2,
			Expected:  Expected{Values: [][]int{{1, 2}, {3}}, ToConsume: 3},
		},
	}
	for _, tt := range tests {
		t.Run(tt.Name, func(t *testing.T) {
			t.Parallel()

			consumed := 0
			var result [][]int
			for batch := range Chunked(sequence(tt.Items, &consumed), tt.Size) {
				result = append(result, batch)
				if tt.StopAfter > 0 && len(result) == tt.StopAfter {
					break
				}
			}
			if !reflect.DeepEqual(result, tt.Expected.Values) {
				t.Errorf("Chunked() values = %v, expected %v", result, tt.Expected.Values)
			}
			if consumed != tt.Expected.ToConsume {
				t.Errorf("consumed = %d, expected %d", consumed, tt.Expected.ToConsume)
			}
		})
	}
}

func TestMap(t *testing.T) {
	t.Parallel()

	type Expected struct {
		Values    []string
		ToConsume int
	}

	tests := []struct {
		Name      string
		Items     []int
		Func      func(int) string
		StopAfter int
		Expected  Expected
	}{
		{Name: "empty"},
		{
			Name:     "maps values to another type",
			Items:    []int{-1, 0, 2, 2},
			Func:     strconv.Itoa,
			Expected: Expected{Values: []string{"-1", "0", "2", "2"}, ToConsume: 4},
		},
		{
			Name:     "transforms values",
			Items:    []int{1, 2, 3},
			Func:     func(value int) string { return strconv.Itoa(value * value) },
			Expected: Expected{Values: []string{"1", "4", "9"}, ToConsume: 3},
		},
		{
			Name:      "consumer stops",
			Items:     []int{1, 2, 3},
			Func:      strconv.Itoa,
			StopAfter: 1,
			Expected:  Expected{Values: []string{"1"}, ToConsume: 1},
		},
	}
	for _, tt := range tests {
		t.Run(tt.Name, func(t *testing.T) {
			t.Parallel()

			consumed := 0
			var result []string
			for value := range Map(sequence(tt.Items, &consumed), tt.Func) {
				result = append(result, value)
				if tt.StopAfter > 0 && len(result) == tt.StopAfter {
					break
				}
			}
			if !reflect.DeepEqual(result, tt.Expected.Values) {
				t.Errorf("Map() values = %v, expected %v", result, tt.Expected.Values)
			}
			if consumed != tt.Expected.ToConsume {
				t.Errorf("consumed = %d, expected %d", consumed, tt.Expected.ToConsume)
			}
		})
	}
}

func TestFilter(t *testing.T) {
	t.Parallel()

	type Expected struct {
		Values    []int
		ToConsume int
	}

	tests := []struct {
		Name      string
		Items     []int
		Func      func(int) bool
		StopAfter int
		Expected  Expected
	}{
		{Name: "empty"},
		{
			Name:     "all match",
			Items:    []int{2, 4},
			Func:     func(value int) bool { return true },
			Expected: Expected{Values: []int{2, 4}, ToConsume: 2},
		},
		{
			Name:     "none match",
			Items:    []int{1, 3},
			Func:     func(value int) bool { return false },
			Expected: Expected{ToConsume: 2},
		},
		{
			Name:     "mixed matches preserve order and duplicates",
			Items:    []int{3, 0, 2, 1, 2, 4, 5},
			Func:     func(value int) bool { return value%2 == 0 },
			Expected: Expected{Values: []int{0, 2, 2, 4}, ToConsume: 7},
		},
		{
			Name:      "consumer stops after first match",
			Items:     []int{2, 4, 6},
			Func:      func(value int) bool { return true },
			StopAfter: 1,
			Expected:  Expected{Values: []int{2}, ToConsume: 1},
		},
		{
			Name:      "consumer stops after skipped values",
			Items:     []int{1, 3, 2, 4},
			Func:      func(value int) bool { return value%2 == 0 },
			StopAfter: 1,
			Expected:  Expected{Values: []int{2}, ToConsume: 3},
		},
	}
	for _, tt := range tests {
		t.Run(tt.Name, func(t *testing.T) {
			t.Parallel()

			consumed := 0
			var result []int
			for value := range Filter(sequence(tt.Items, &consumed), tt.Func) {
				result = append(result, value)
				if tt.StopAfter > 0 && len(result) == tt.StopAfter {
					break
				}
			}
			if !reflect.DeepEqual(result, tt.Expected.Values) {
				t.Errorf("Filter() values = %v, expected %v", result, tt.Expected.Values)
			}
			if consumed != tt.Expected.ToConsume {
				t.Errorf("consumed = %d, expected %d", consumed, tt.Expected.ToConsume)
			}
		})
	}
}
