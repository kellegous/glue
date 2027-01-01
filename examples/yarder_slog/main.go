package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/kellegous/poop"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/kellegous/glue/fn"
	slog_logging "github.com/kellegous/glue/logging/slog"
	yarder_slog "github.com/kellegous/glue/logging/slog/yarder"
	"github.com/kellegous/glue/logging/yarder"
	"github.com/kellegous/glue/logging/yarder/yarder_connect"
)

func main() {
	if err := run(context.Background()); err != nil {
		poop.HitFan(err)
	}
}

func run(ctx context.Context) (err error) {
	ctx, done := signal.NotifyContext(ctx, os.Interrupt)
	defer done()

	addr, err := runServer(ctx)
	if err != nil {
		return poop.Chain(err)
	}

	registry := slog_logging.NewSinkRegistry()
	if err := yarder_slog.Register(registry, yarder_slog.WithApp("example")); err != nil {
		return poop.Chain(err)
	}

	sinks := []*slog_logging.Sink{
		{Name: "stderr"},
		{
			Name: "yarder",
			Params: url.Values{
				"url":           {"http://" + addr},
				"drain-timeout": {"3s"},
			},
		},
	}

	lg, shutdown, err := slog_logging.Setup(
		sinks,
		slog_logging.WithSinkRegistry(registry),
	)
	if err != nil {
		return poop.Chain(err)
	}
	defer fn.WithAbandon(shutdown)

	fmt.Println("Server is running on", addr)

	go func() {
		for i := 0; ; i++ {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}

			lg.Info("sending log", slog.Int("seq", i))
		}
	}()

	<-ctx.Done()

	return nil
}

type service struct {
	lck sync.RWMutex
	up  bool
}

func (s *service) isUp() bool {
	s.lck.RLock()
	defer s.lck.RUnlock()
	return s.up
}

func newService(ctx context.Context) *service {
	s := &service{
		up: true,
	}

	// every 10 seconds, the service becomes unavailable for 10 seconds
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Second):
			}

			s.lck.Lock()
			s.up = !s.up
			s.lck.Unlock()
		}
	}()

	return s
}

var _ yarder_connect.YarderHandler = (*service)(nil)

func (s *service) Log(
	ctx context.Context,
	req *connect.Request[yarder.LogReq],
) (*connect.Response[emptypb.Empty], error) {
	msg := req.Msg

	if !s.isUp() {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("service is unavailable"))
	}

	data := struct {
		App string          `json:"app"`
		Log json.RawMessage `json:"log"`
	}{
		App: msg.App,
		Log: json.RawMessage(msg.Data),
	}

	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return nil, poop.Chain(err)
	}

	fmt.Printf("%s\n", b)

	return connect.NewResponse(&emptypb.Empty{}), nil
}

func runServer(ctx context.Context) (string, error) {
	l, err := net.Listen("tcp", "localhost:0")
	if err != nil {
		return "", poop.Chain(err)
	}

	svc := newService(ctx)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	path, handler := yarder_connect.NewYarderHandler(svc)
	mux.Handle(path, handler)

	s := &http.Server{
		Handler: mux,
	}

	go func() {
		<-ctx.Done()
		_ = s.Shutdown(context.Background())
	}()

	ch := make(chan error)
	go func() {
		if err := s.Serve(l); err != nil && err != http.ErrServerClosed {
			ch <- err
		}
	}()

	url := "http://" + l.Addr().String() + "/healthz"
	for {
		ready, err := isReady(ctx, url)
		if err != nil {
			return "", poop.Chain(err)
		}
		if ready {
			break
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}

	return l.Addr().String(), nil
}

func isReady(
	ctx context.Context,
	url string,
) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false, poop.Chain(err)
	}

	res, err := http.DefaultClient.Do(req) //nolint:bodyclose // The deferred fn.WithAbandon calls res.Body.Close.
	if err != nil {
		return false, poop.Chain(err)
	}
	defer fn.WithAbandon(res.Body.Close)

	return res.StatusCode == http.StatusOK, nil
}
