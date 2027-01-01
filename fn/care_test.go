package fn

import (
	"errors"
	"strings"
	"testing"

	"github.com/kellegous/poop"
)

type closerFunc func() error

func (close closerFunc) Close() error {
	return close()
}

func runWithDeferredCare(cleanup func() error, original error) (err error) {
	defer WithCare(cleanup, &err)
	return original
}

func runWithDeferredCloseWithCare(cleanup func() error, original error) (err error) {
	defer CloseWithCare(closerFunc(cleanup), &err)
	return original
}

func TestWithCare(t *testing.T) {
	t.Parallel()
	testCare(t, runWithDeferredCare, ".runWithDeferredCare")
}

func TestCloseWithCare(t *testing.T) {
	t.Parallel()
	testCare(t, runWithDeferredCloseWithCare, ".runWithDeferredCloseWithCare")
}

func testCare(t *testing.T, run func(func() error, error) error, frameSuffix string) {
	t.Helper()

	originalErr := errors.New("operation failed")
	cleanupErr := errors.New("cleanup failed")

	for _, tt := range []struct {
		name     string
		original error
		cleanup  error
	}{
		{name: "no errors"},
		{name: "cleanup error only", cleanup: cleanupErr},
		{name: "operation error only", original: originalErr},
		{name: "both errors", original: originalErr, cleanup: cleanupErr},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			calls := 0
			err := run(func() error {
				calls++
				return tt.cleanup
			}, tt.original)
			if calls != 1 {
				t.Fatalf("expected one cleanup call, got %d", calls)
			}

			if tt.cleanup == nil {
				if err != tt.original {
					t.Fatalf("expected the original result %v, got %T (%v)", tt.original, err, err)
				}
				return
			}

			if tt.original != nil && !errors.Is(err, tt.original) {
				t.Errorf("expected the result to contain the operation error, got %v", err)
			}
			if !errors.Is(err, tt.cleanup) {
				t.Errorf("expected the result to contain the cleanup error, got %v", err)
			}
			var chained *poop.ChainedError
			if !errors.As(err, &chained) || chained.Unwrap() != tt.cleanup {
				t.Fatalf("expected a chain around the cleanup error, got %v", err)
			}
			if frame := chained.Frame(); !strings.HasSuffix(frame.Function, frameSuffix) || frame.Line == 0 {
				t.Fatalf("expected the deferring function's frame, got %+v", frame)
			}
		})
	}
}

func TestWithAbandon(t *testing.T) {
	t.Parallel()
	testCleanup(t, WithAbandon, false)
}

func TestCloseWithAbandon(t *testing.T) {
	t.Parallel()
	testCleanup(t, func(cleanup func() error) {
		CloseWithAbandon(closerFunc(cleanup))
	}, false)
}

func TestWithPrejudice(t *testing.T) {
	t.Parallel()
	testCleanup(t, WithPrejudice, true)
}

func TestCloseWithPrejudice(t *testing.T) {
	t.Parallel()
	testCleanup(t, func(cleanup func() error) {
		CloseWithPrejudice(closerFunc(cleanup))
	}, true)
}

func testCleanup(t *testing.T, run func(func() error), panicOnError bool) {
	t.Helper()

	for _, tt := range []struct {
		name    string
		cleanup error
	}{
		{name: "success"},
		{name: "failure", cleanup: errors.New("cleanup failed")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var wantPanic error
			if panicOnError {
				wantPanic = tt.cleanup
			}
			calls := 0
			defer func() {
				if got := recover(); got != wantPanic {
					t.Errorf("expected panic value %v, got %v", wantPanic, got)
				}
				if calls != 1 {
					t.Errorf("expected one cleanup call, got %d", calls)
				}
			}()

			run(func() error {
				calls++
				return tt.cleanup
			})
		})
	}
}
