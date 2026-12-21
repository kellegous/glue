package logging

import (
	"context"
	"io"
	"log/slog"
	"testing"
)

func TestGet(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()
	for _, tt := range []struct {
		Name     string
		Context  context.Context
		Expected *slog.Logger
	}{
		{Name: "nil context", Expected: slog.Default()},
		{Name: "no logger in context", Context: ctx, Expected: slog.Default()},
		{Name: "logger in context", Context: With(ctx, logger), Expected: logger},
	} {
		t.Run(tt.Name, func(t *testing.T) {
			if got := Get(tt.Context); got != tt.Expected {
				t.Errorf("Get() = %p, want %p", got, tt.Expected)
			}
		})
	}
}
