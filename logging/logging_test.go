package logging_test

import (
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/kellegous/glue/logging"
	zap_logging "github.com/kellegous/glue/logging/zap"
)

func TestForwardingCompatibility(t *testing.T) {
	logger := zap.NewNop()

	// Context values set via logging.With are visible via logging/zap.L and vice versa.
	ctx := logging.With(t.Context(), logger)
	if got := zap_logging.L(ctx); got != logger {
		t.Fatalf("zap_logging.L(logging.With(...)) = %p, want %p", got, logger)
	}

	ctx = zap_logging.With(t.Context(), logger)
	if got := logging.L(ctx); got != logger {
		t.Fatalf("logging.L(zap_logging.With(...)) = %p, want %p", got, logger)
	}

	// Type aliases are interchangeable across both packages.
	opts := []zap_logging.Option{
		logging.WithLevel(zapcore.WarnLevel),
		logging.WithOutputPaths("stderr"),
	}
	for i, opt := range opts {
		if opt == nil {
			t.Fatalf("opts[%d] is nil", i)
		}
	}

	flags := []zap_logging.OutputPathsFlag{
		logging.NewOutputPathsFlag("stderr"),
	}
	if got := flags[0].String(); got != "stderr" {
		t.Fatalf("NewOutputPathsFlag().String() = %q, want stderr", got)
	}
}
