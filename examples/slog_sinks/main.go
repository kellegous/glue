package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"time"

	"github.com/kellegous/poop"

	"github.com/kellegous/glue/fn"
	slog_logging "github.com/kellegous/glue/logging/slog"
	yarder_slog "github.com/kellegous/glue/logging/slog/yarder"
)

func main() {
	if err := run(context.Background()); err != nil {
		poop.HitFan(err)
	}
}

func run(ctx context.Context) (err error) {
	sinks := slog_logging.NewSinks()
	flag.Var(
		sinks,
		"log.to",
		"add a log sink (may be specified multiple times, e.g. stderr?level=debug or stdout?format=json)",
	)
	flag.Parse()

	ctx, done := signal.NotifyContext(ctx, os.Interrupt)
	defer done()

	registry := slog_logging.NewSinkRegistry()
	if err := yarder_slog.Register(registry, yarder_slog.WithApp("example")); err != nil {
		return poop.Chain(err)
	}

	lg, shutdown, err := slog_logging.Setup(
		sinks.Get(),
		slog_logging.WithSinkRegistry(registry),
		slog_logging.WithDefaultSinks(slog_logging.DefaultSinks),
	)
	if err != nil {
		return poop.Chain(err)
	}
	defer fn.WithCare(shutdown, &err)

	entries := []struct {
		level slog.Level
		msg   string
		attrs []slog.Attr
	}{
		{
			level: slog.LevelDebug,
			msg:   "debug message",
			attrs: []slog.Attr{
				slog.Int("seq", 1),
				slog.Duration("delay", time.Second),
			},
		},
		{
			level: slog.LevelInfo,
			msg:   "info message",
			attrs: []slog.Attr{
				slog.Int("seq", 2),
				slog.String("user", "alice"),
			},
		},
		{
			level: slog.LevelWarn,
			msg:   "warn message",
			attrs: []slog.Attr{
				slog.Int("seq", 3),
				slog.Int("retries", 2),
			},
		},
		{
			level: slog.LevelError,
			msg:   "error message",
			attrs: []slog.Attr{
				slog.Int("seq", 4),
				slog.Any("err", errors.New("something went wrong")),
			},
		},
	}

	for i, entry := range entries {
		if i > 0 {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(time.Second):
			}
		}

		lg.LogAttrs(ctx, entry.level, entry.msg, entry.attrs...)
	}

	return nil
}
