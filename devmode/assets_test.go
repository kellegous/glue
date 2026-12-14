package devmode

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"
)

func TestAssetsBuilderBuild(t *testing.T) {
	t.Parallel()

	handler := http.NewServeMux()
	failure := errors.New("assets failed")
	for _, tt := range []struct {
		name      string
		handlers  []http.Handler
		errors    []error
		want      http.Handler
		wantErr   error
		wantCalls []int
	}{
		{name: "first handler", handlers: []http.Handler{handler, nil}, errors: []error{nil, failure}, want: handler, wantCalls: []int{0}},
		{name: "fallback handler", handlers: []http.Handler{nil, handler, nil}, errors: []error{nil, nil, failure}, want: handler, wantCalls: []int{0, 1}},
		{name: "error stops fallback", handlers: []http.Handler{nil, handler}, errors: []error{failure, nil}, wantErr: failure, wantCalls: []int{0}},
		{name: "error with handler", handlers: []http.Handler{handler}, errors: []error{failure}, wantErr: failure, wantCalls: []int{0}},
		{name: "no handler", handlers: []http.Handler{nil, nil}, errors: []error{nil, nil}, wantCalls: []int{0, 1}},
		{name: "empty builder"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var builder AssetsBuilder
			var calls []int
			for i := range tt.handlers {
				builder.OrElse(func() (http.Handler, error) {
					calls = append(calls, i)
					return tt.handlers[i], tt.errors[i]
				})
			}
			got, err := builder.Build()
			if got != tt.want {
				t.Fatalf("Build() handler = %v, want %v", got, tt.want)
			}
			if tt.want == nil && tt.wantErr == nil {
				if err == nil || err.Error() != "no handler found" {
					t.Fatalf("Build() error = %v, want no handler found", err)
				}
			} else if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Build() error = %v, want %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(calls, tt.wantCalls) {
				t.Fatalf("factory calls = %v, want %v", calls, tt.wantCalls)
			}
		})
	}
}

func TestGetAssetsDisabledUsesFallback(t *testing.T) {
	t.Parallel()

	var flag Flag
	handler := http.NewServeMux()
	calls := 0
	got, err := flag.GetAssets(context.Background(), "").OrElse(func() (http.Handler, error) {
		calls++
		return handler, nil
	}).Build()
	if got != handler || err != nil {
		t.Fatalf("Build() = (%v, %v), want (%v, nil)", got, err, handler)
	}
	if calls != 1 {
		t.Fatalf("fallback called %d times, want 1", calls)
	}
}
