package devmode

import (
	"errors"
	"testing"
)

func TestOptionGetOr(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name   string
		option Option[int]
		want   int
	}{
		{name: "present", option: someOf(42), want: 42},
		{name: "present zero", option: someOf(0), want: 0},
		{name: "absent", option: noneOf[int](), want: 99},
		{name: "zero option", option: Option[int]{}, want: 99},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.option.GetOr(99); got != tt.want {
				t.Fatalf("GetOr(99) = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestOptionGetOrElse(t *testing.T) {
	t.Parallel()

	fallbackErr := errors.New("fallback failed")
	for _, tt := range []struct {
		name        string
		option      Option[int]
		fallbackErr error
		want        int
		wantCalls   int
		wantErr     error
	}{
		{name: "present skips fallback", option: someOf(42), fallbackErr: fallbackErr, want: 42},
		{name: "present zero skips fallback", option: someOf(0), fallbackErr: fallbackErr, want: 0},
		{name: "absent calls fallback", option: noneOf[int](), want: 99, wantCalls: 1},
		{name: "zero option calls fallback", option: Option[int]{}, want: 99, wantCalls: 1},
		{name: "fallback error", option: noneOf[int](), fallbackErr: fallbackErr, want: 99, wantCalls: 1, wantErr: fallbackErr},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			got, err := tt.option.GetOrElse(func() (int, error) {
				calls++
				return 99, tt.fallbackErr
			})
			if got != tt.want || !errors.Is(err, tt.wantErr) {
				t.Fatalf("GetOrElse() = (%d, %v), want (%d, %v)", got, err, tt.want, tt.wantErr)
			}
			if calls != tt.wantCalls {
				t.Fatalf("fallback called %d times, want %d", calls, tt.wantCalls)
			}
		})
	}
}
