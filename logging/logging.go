// Package logging provides deprecated forwarding shims to
// [github.com/kellegous/glue/logging/zap].
//
// Deprecated: Use [github.com/kellegous/glue/logging/zap] or
// [github.com/kellegous/glue/logging/slog] instead.
package logging

import (
	"context"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	zap_logging "github.com/kellegous/glue/logging/zap"
)

// LevelFlag is a cli flag that allows the user to specify
// the zap logger level.
//
// Deprecated: Use [zap_logging.LevelFlag] instead.
//
//go:fix inline
type LevelFlag = zap_logging.LevelFlag

// OutputPathsFlag is a cli flag that allows the user to specify
// the zap logger output paths.
//
// Deprecated: Use [zap_logging.OutputPathsFlag] instead.
//
//go:fix inline
type OutputPathsFlag = zap_logging.OutputPathsFlag

// NewOutputPathsFlag creates a new OutputPathsFlag with the given
// default paths.
//
// Deprecated: Use [zap_logging.NewOutputPathsFlag] instead.
//
//go:fix inline
func NewOutputPathsFlag(paths ...string) zap_logging.OutputPathsFlag {
	return zap_logging.NewOutputPathsFlag(paths...)
}

// L returns the logger stored in ctx, or the global zap logger if none is set.
//
// Deprecated: Use [zap_logging.L] instead.
//
//go:fix inline
func L(ctx context.Context) *zap.Logger {
	return zap_logging.L(ctx)
}

// With returns a copy of ctx with l associated with it.
//
// Deprecated: Use [zap_logging.With] instead.
//
//go:fix inline
func With(ctx context.Context, l *zap.Logger) context.Context {
	return zap_logging.With(ctx, l)
}

// Option configures a zap logger during setup.
//
// Deprecated: Use [zap_logging.Option] instead.
//
//go:fix inline
type Option = zap_logging.Option

// WithLevel sets the logging level on the zap configuration.
//
// Deprecated: Use [zap_logging.WithLevel] instead.
//
//go:fix inline
func WithLevel(level zapcore.Level) zap_logging.Option {
	return zap_logging.WithLevel(level)
}

// WithOutputPaths sets the output paths on the zap configuration.
//
// Deprecated: Use [zap_logging.WithOutputPaths] instead.
//
//go:fix inline
func WithOutputPaths(paths ...string) zap_logging.Option {
	return zap_logging.WithOutputPaths(paths...)
}

// Setup builds and installs a zap logger as the global logger.
//
// Deprecated: Use [zap_logging.Setup] instead.
//
//go:fix inline
func Setup(opts ...zap_logging.Option) (*zap.Logger, error) {
	return zap_logging.Setup(opts...)
}

// MustSetup builds and installs a zap logger as the global logger, panicking on error.
//
// Deprecated: Use [zap_logging.MustSetup] instead.
//
//go:fix inline
func MustSetup(opts ...zap_logging.Option) *zap.Logger {
	return zap_logging.MustSetup(opts...)
}
