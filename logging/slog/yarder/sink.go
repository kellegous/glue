package yarder

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/avast/retry-go/v4"

	"github.com/kellegous/poop"

	slog_logging "github.com/kellegous/glue/logging/slog"
	"github.com/kellegous/glue/logging/yarder"
	"github.com/kellegous/glue/logging/yarder/yarder_connect"
)

type options struct {
	app            string
	queueSize      int
	drainTimeout   time.Duration
	retryLimit     uint
	baseRetryDelay time.Duration
	maxRetryDelay  time.Duration
	requestTimeout time.Duration
	level          slog.Level
}

func parseOptions(q url.Values) (options, error) {
	o := options{
		app:            q.Get("app"),
		queueSize:      100,
		drainTimeout:   time.Minute,
		retryLimit:     5,
		baseRetryDelay: 100 * time.Millisecond,
		maxRetryDelay:  10 * time.Second,
		requestTimeout: 30 * time.Second,
		level:          slog.LevelInfo,
	}

	if v := q.Get("queue-size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return options{}, poop.Newf("queue-size must be a positive integer: %q", v)
		}
		o.queueSize = n
	}

	if v := q.Get("retry-limit"); v != "" {
		n, err := strconv.ParseUint(v, 10, strconv.IntSize)
		if err != nil {
			return options{}, poop.Chain(err)
		}
		o.retryLimit = uint(n)
	}

	for _, setting := range []struct {
		name  string
		value *time.Duration
	}{
		{"drain-timeout", &o.drainTimeout},
		{"base-retry-delay", &o.baseRetryDelay},
		{"max-retry-delay", &o.maxRetryDelay},
		{"request-timeout", &o.requestTimeout},
	} {
		if v := q.Get(setting.name); v != "" {
			d, err := time.ParseDuration(v)
			if err != nil {
				return options{}, poop.ChainWith(err, setting.name)
			}
			*setting.value = d
		}
	}

	if o.requestTimeout <= 0 {
		return options{}, poop.New("request-timeout must be positive")
	}

	if v := q.Get("level"); v != "" {
		if err := o.level.UnmarshalText([]byte(v)); err != nil {
			return options{}, poop.Chain(err)
		}
	}
	return o, nil
}

// HandlerFactory builds a handler for a Yarder HTTP or HTTPS endpoint.
// Register it as "yarder" in a slog.SinkRegistry and supply the endpoint
// in the required url parameter. Optional parameters include app, queue-size,
// drain-timeout, retry-limit, base-retry-delay, max-retry-delay,
// request-timeout, and level.
//
// The returned handler and all handlers derived from it share a queue and
// support Sync and Close. Canceling ctx triggers Close. Delivery is best
// effort, including during a drain.
func HandlerFactory(ctx context.Context, s *slog_logging.Sink) (slog.Handler, error) {
	endpoint := s.Params.Get("url")
	if endpoint == "" {
		return nil, poop.New("yarder sink requires a url parameter")
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, poop.Chain(err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, poop.Newf("invalid Yarder scheme: %q", u.Scheme)
	}
	if u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
		return nil, poop.New("invalid Yarder endpoint URL")
	}
	u.ForceQuery = false

	o, err := parseOptions(s.Params)
	if err != nil {
		return nil, poop.Chain(err)
	}
	w := &writer{
		options: o,
		pending: make(chan *yarder.LogReq, o.queueSize),
		changed: make(chan struct{}, 1),
	}
	if _, err := rand.Read(w.key[:]); err != nil {
		return nil, poop.Chain(err)
	}
	// Keep deliveries alive until Close finishes draining the queue.
	w.ctx, w.cancel = context.WithCancel(context.WithoutCancel(ctx))
	client := yarder_connect.NewYarderClient(http.DefaultClient, u.String())
	stop := context.AfterFunc(ctx, func() { _ = w.close() })
	go func() {
		defer stop()
		w.run(client)
	}()
	return &handler{
		Handler: slog.NewJSONHandler(w, &slog.HandlerOptions{
			Level:       o.level,
			AddSource:   true,
			ReplaceAttr: replaceAttr,
		}),
		writer: w,
	}, nil
}

func replaceAttr(groups []string, attr slog.Attr) slog.Attr {
	// The collector reads the top-level timestamp and level as Zap fields.
	if len(groups) == 0 {
		switch attr.Key {
		case slog.TimeKey:
			if attr.Value.Kind() == slog.KindTime {
				return slog.String("ts", attr.Value.Time().Format(time.RFC3339))
			}
		case slog.LevelKey:
			if level, ok := attr.Value.Any().(slog.Level); ok {
				switch {
				case level >= slog.LevelError:
					return slog.String(slog.LevelKey, "error")
				case level >= slog.LevelWarn:
					return slog.String(slog.LevelKey, "warn")
				case level >= slog.LevelInfo:
					return slog.String(slog.LevelKey, "info")
				default:
					return slog.String(slog.LevelKey, "debug")
				}
			}
		case slog.SourceKey:
			if source, ok := attr.Value.Any().(*slog.Source); ok {
				if source.File == "" {
					return slog.Attr{}
				}
				file := source.File
				last := strings.LastIndexByte(file, '/')
				if last >= 0 {
					file = file[strings.LastIndexByte(file[:last], '/')+1:]
				}
				return slog.String("caller", file+":"+strconv.Itoa(source.Line))
			}
		}
	}
	if attr.Value.Kind() == slog.KindDuration {
		return slog.String(attr.Key, attr.Value.Duration().String())
	}
	return attr
}

type handler struct {
	slog.Handler
	writer *writer
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &handler{Handler: h.Handler.WithAttrs(attrs), writer: h.writer}
}

func (h *handler) WithGroup(name string) slog.Handler {
	return &handler{Handler: h.Handler.WithGroup(name), writer: h.writer}
}

// Sync waits for pending delivery attempts, up to the configured drain timeout.
func (h *handler) Sync() error {
	return poop.Chain(h.writer.sync())
}

// Close stops accepting records and waits for pending delivery attempts.
func (h *handler) Close() error {
	return poop.Chain(h.writer.close())
}

func (w *writer) close() error {
	w.closeOnce.Do(func() {
		w.mu.Lock()
		w.closed = true
		w.mu.Unlock()
		w.closeErr = poop.Chain(w.sync())
		w.cancel()
	})
	return w.closeErr
}

type writer struct {
	options options
	ctx     context.Context
	cancel  context.CancelFunc
	key     [16]byte
	changed chan struct{}

	mu      sync.Mutex
	pending chan *yarder.LogReq
	drained chan struct{}
	active  bool
	closed  bool
	seq     uint64

	closeOnce sync.Once
	closeErr  error
}

func (w *writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0, poop.Chain(io.ErrClosedPipe)
	}

	if len(w.pending) == cap(w.pending) {
		<-w.pending
	}
	w.seq++
	w.pending <- &yarder.LogReq{
		App:       w.options.app,
		WriterKey: w.key[:],
		WriterSeq: w.seq,
		Data:      bytes.Clone(p),
	}
	select {
	case w.changed <- struct{}{}:
	default:
	}
	return len(p), nil
}

func (w *writer) sync() error {
	w.mu.Lock()
	if len(w.pending) == 0 && !w.active {
		w.mu.Unlock()
		return nil
	}
	if w.drained == nil {
		w.drained = make(chan struct{})
	}
	drained := w.drained
	w.mu.Unlock()

	timer := time.NewTimer(w.options.drainTimeout)
	defer timer.Stop()
	select {
	case <-drained:
		return nil
	case <-timer.C:
		return poop.New("yarder drain timeout")
	case <-w.ctx.Done():
		return poop.Chain(w.ctx.Err())
	}
}

func (w *writer) run(client yarder_connect.YarderClient) {
	defer func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		// A close that timed out can leave queued records behind.
		for len(w.pending) > 0 {
			<-w.pending
		}
		w.drained = nil
		w.active = false
	}()
	for {
		select {
		case <-w.ctx.Done():
			return
		case <-w.changed:
		}
		for w.ctx.Err() == nil {
			req := w.next()
			if req == nil {
				break
			}
			w.deliver(client, req)
		}
	}
}

func (w *writer) next() *yarder.LogReq {
	w.mu.Lock()
	defer w.mu.Unlock()

	select {
	case req := <-w.pending:
		w.active = true
		return req
	default:
		w.active = false
		if w.drained != nil {
			close(w.drained)
			w.drained = nil
		}
		return nil
	}
}

func (w *writer) deliver(client yarder_connect.YarderClient, req *yarder.LogReq) {
	_ = retry.Do(
		func() error {
			ctx, cancel := context.WithTimeout(w.ctx, w.options.requestTimeout)
			defer cancel()
			_, err := client.Log(ctx, connect.NewRequest(req))
			return poop.Chain(err)
		},
		retry.Context(w.ctx),
		retry.Attempts(w.options.retryLimit),
		retry.Delay(w.options.baseRetryDelay),
		retry.MaxDelay(w.options.maxRetryDelay),
		retry.DelayType(retry.BackOffDelay),
		retry.LastErrorOnly(true),
		retry.RetryIf(func(err error) bool {
			return !errors.Is(err, context.Canceled)
		}),
	)
}
