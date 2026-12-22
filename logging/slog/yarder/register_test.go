package yarder_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/emptypb"

	slog_logging "github.com/kellegous/glue/logging/slog"
	"github.com/kellegous/glue/logging/slog/yarder"
	wire "github.com/kellegous/glue/logging/yarder"
	"github.com/kellegous/glue/logging/yarder/yarder_connect"
)

func TestRegisterValidation(t *testing.T) {
	if err := yarder.Register(nil); err == nil {
		t.Fatal("Register(nil) = nil, want error")
	}
	if err := yarder.Register(slog_logging.NewSinkRegistry(), yarder.WithQueueSize(0)); err == nil {
		t.Fatal("Register(WithQueueSize(0)) = nil, want error")
	}
	if err := yarder.Register(slog_logging.NewSinkRegistry(), yarder.WithRequestTimeout(0)); err == nil {
		t.Fatal("Register(WithRequestTimeout(0)) = nil, want error")
	}
}

func TestFactoryForRejectsInvalidOptions(t *testing.T) {
	for _, tc := range []struct {
		name string
		opt  yarder.RegisterOption
		want string
	}{
		{
			name: "zero queue-size",
			opt:  yarder.WithQueueSize(0),
			want: "queue-size must be positive",
		},
		{
			name: "zero request-timeout",
			opt:  yarder.WithRequestTimeout(0),
			want: "request-timeout must be positive",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			registry := slog_logging.NewSinkRegistry().With("yarder", yarder.FactoryFor(tc.opt))
			sink, err := slog_logging.ParseSink("yarder?url=http://localhost")
			if err != nil {
				t.Fatal(err)
			}
			_, shutdown, err := slog_logging.Setup(t.Context(), []*slog_logging.Sink{sink}, slog_logging.WithSinkRegistry(registry))
			if shutdown != nil {
				t.Cleanup(func() {
					if err := shutdown(); err != nil {
						t.Errorf("shutdown() error = %v", err)
					}
				})
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Setup() error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestRegisterDefaultsAndOverrides(t *testing.T) {
	attempts := make(chan *wire.LogReq, 4)
	var seen atomic.Int32
	rpc := connect.NewUnaryHandler(
		yarder_connect.YarderLogProcedure,
		func(_ context.Context, req *connect.Request[wire.LogReq]) (*connect.Response[emptypb.Empty], error) {
			attempts <- req.Msg
			if seen.Add(1) == 1 {
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("try again"))
			}
			return connect.NewResponse(&emptypb.Empty{}), nil
		},
	)
	server := httptest.NewServer(rpc)
	defer server.Close()

	registry := slog_logging.NewSinkRegistry()
	if err := yarder.Register(
		registry,
		yarder.WithApp("default-app"),
		yarder.WithQueueSize(2),
		yarder.WithDrainTimeout(3*time.Second),
		yarder.WithRetryLimit(2),
		yarder.WithBaseRetryDelay(time.Millisecond),
		yarder.WithMaxRetryDelay(2*time.Millisecond),
		yarder.WithRequestTimeout(time.Second),
		yarder.WithLevel(slog.LevelWarn),
	); err != nil {
		t.Fatal(err)
	}

	sink, err := slog_logging.ParseSink("yarder?url=" + server.URL)
	if err != nil {
		t.Fatal(err)
	}
	logger, shutdown, err := slog_logging.Setup(t.Context(), []*slog_logging.Sink{sink}, slog_logging.WithSinkRegistry(registry))
	if err != nil {
		t.Fatal(err)
	}

	logger.Info("filtered-by-default-level")
	logger.Warn("delivered")
	if err := shutdown(); err != nil {
		t.Fatal(err)
	}

	if got := len(attempts); got != 2 {
		t.Fatalf("got %d RPC attempts, want 2", got)
	}
	first := <-attempts
	<-attempts
	if first.App != "default-app" {
		t.Fatalf("app = %q, want default-app", first.App)
	}

	overrideSink, err := slog_logging.ParseSink("yarder?url=" + server.URL + "&app=override-app&level=info")
	if err != nil {
		t.Fatal(err)
	}
	logger, shutdown, err = slog_logging.Setup(t.Context(), []*slog_logging.Sink{overrideSink}, slog_logging.WithSinkRegistry(registry))
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("override-delivered")
	if err := shutdown(); err != nil {
		t.Fatal(err)
	}

	if got := len(attempts); got != 1 {
		t.Fatalf("got %d RPC attempts after override, want 1", got)
	}
	req := <-attempts
	if req.App != "override-app" {
		t.Fatalf("override app = %q, want override-app", req.App)
	}
}
