package yarder_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	slog_logging "github.com/kellegous/glue/logging/slog"
	"github.com/kellegous/glue/logging/slog/yarder"
	wire "github.com/kellegous/glue/logging/yarder"
	"github.com/kellegous/glue/logging/yarder/yarder_connect"
)

func TestSetupRejectsNonpositiveRequestTimeout(t *testing.T) {
	registry := slog_logging.NewSinkRegistry().With("yarder", yarder.HandlerFactory)
	for _, timeout := range []string{"0s", "-1s"} {
		t.Run(timeout, func(t *testing.T) {
			sink, err := slog_logging.ParseSink("yarder?url=http://localhost&request-timeout=" + timeout)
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
			if err == nil || !strings.Contains(err.Error(), "request-timeout must be positive") {
				t.Fatalf("Setup() error = %v, want a nonpositive request-timeout error", err)
			}
		})
	}
}

func TestHandlerFactory(t *testing.T) {
	attempts := make(chan *wire.LogReq, 4)
	rpc := connect.NewUnaryHandler(
		yarder_connect.YarderLogProcedure,
		func(_ context.Context, req *connect.Request[wire.LogReq]) (*connect.Response[emptypb.Empty], error) {
			attempts <- req.Msg
			if len(attempts) == 1 {
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("try again"))
			}
			return connect.NewResponse(&emptypb.Empty{}), nil
		},
	)
	server := httptest.NewServer(http.StripPrefix("/logs", rpc))
	defer server.Close()

	sink, err := slog_logging.ParseSink("yarder?url=" + server.URL +
		"/logs/&app=test&queue-size=2&drain-timeout=3s&retry-limit=2&base-retry-delay=1ms&max-retry-delay=2ms&request-timeout=1s&level=warn")
	if err != nil {
		t.Fatal(err)
	}
	registry := slog_logging.NewSinkRegistry().With("yarder", yarder.HandlerFactory)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	logger, shutdown, err := slog_logging.Setup(ctx, []*slog_logging.Sink{sink, {Name: "stderr"}}, slog_logging.WithSinkRegistry(registry))
	if err != nil {
		t.Fatal(err)
	}

	logger = logger.With("service", "test").WithGroup("request")
	logger.Info("filtered")
	logger.Warn("handled", "elapsed", time.Second)
	logger.Error("second")
	cancel()
	if err := shutdown(); err != nil {
		t.Fatal(err)
	}

	if got := len(attempts); got != 3 {
		t.Fatalf("got %d RPC attempts, want 3", got)
	}
	first, retried, second := <-attempts, <-attempts, <-attempts
	if !proto.Equal(first, retried) {
		t.Fatalf("retry changed the request: first %v, retry %v", first, retried)
	}
	if first.App != "test" || first.WriterSeq != 1 || second.WriterSeq != 2 ||
		len(first.WriterKey) != 16 || !bytes.Equal(first.WriterKey, second.WriterKey) {
		t.Fatalf("unexpected request metadata: first %v, second %v", first, second)
	}
	var record struct {
		Time    time.Time `json:"ts"`
		Level   string    `json:"level"`
		Message string    `json:"msg"`
		Caller  string    `json:"caller"`
		Service string    `json:"service"`
		Request struct {
			Elapsed string `json:"elapsed"`
		} `json:"request"`
	}
	if err := json.Unmarshal(first.Data, &record); err != nil {
		t.Fatal(err)
	}
	if record.Time.IsZero() || record.Level != "warn" || record.Message != "handled" ||
		!strings.HasPrefix(record.Caller, "yarder/sink_test.go:") ||
		record.Service != "test" || record.Request.Elapsed != "1s" {
		t.Fatalf("unexpected Yarder JSON: %s", first.Data)
	}
}
