package slog

import (
	"context"
	"log/slog"
)

type contextKey string

const loggerKey = contextKey("logger")

// Get returns the logger stored in ctx, or [slog.Default] if none is set.
func Get(ctx context.Context) *slog.Logger {
	if ctx != nil {
		if l, ok := ctx.Value(loggerKey).(*slog.Logger); ok {
			return l
		}
	}
	return slog.Default()
}

// With returns a copy of ctx with l associated with it.
func With(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey, l)
}
