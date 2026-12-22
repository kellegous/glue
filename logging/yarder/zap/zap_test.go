package zap_test

import (
	"testing"
	"time"

	yarder_zap "github.com/kellegous/glue/logging/yarder/zap"
	"github.com/kellegous/glue/logging/zap/yarder"
)

func TestForwardingCompatibility(t *testing.T) {
	// Type aliases are interchangeable across both packages.
	opts := []yarder.RegisterOption{
		yarder_zap.WithApp("test"),
		yarder_zap.WithQueueSize(10),
		yarder_zap.WithDrainTimeout(time.Second),
		yarder_zap.WithRetryLimit(3),
		yarder_zap.WithBaseRetryDelay(time.Millisecond),
		yarder_zap.WithMaxRetryDelay(time.Second),
		yarder_zap.WithRequestTimeout(time.Second),
	}
	var cfg yarder_zap.RegisterOptions
	for _, opt := range opts {
		opt(&cfg)
	}
}
