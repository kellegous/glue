package logging

import (
	"context"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strings"

	"github.com/kellegous/poop"
)

type Sink struct {
	Name   string
	Params url.Values
}

func (s *Sink) Set(v string) error {
	p, err := ParseSink(v)
	if err != nil {
		return poop.Chain(err)
	}
	*s = *p
	return err
}

func (s *Sink) String() string {
	if len(s.Params) == 0 {
		return s.Name
	}
	return s.Name + "?" + s.Params.Encode()
}

func (s *Sink) Type() string {
	return "sink"
}

func ParseSink(s string) (*Sink, error) {
	name, rest, ok := strings.Cut(s, "?")
	if !ok {
		return &Sink{Name: s}, nil
	}

	params, err := url.ParseQuery(rest)
	if err != nil {
		return nil, poop.Chain(err)
	}

	return &Sink{Name: name, Params: params}, nil
}

// HandlerFactory receives a context whose cancellation signals sink shutdown.
type HandlerFactory func(context.Context, *Sink) (slog.Handler, error)

type SinkRegistry struct {
	factories map[string]HandlerFactory
}

func (r *SinkRegistry) With(name string, f HandlerFactory) *SinkRegistry {
	if r.factories == nil {
		r.factories = make(map[string]HandlerFactory)
	}
	r.factories[name] = f
	return r
}

func (r *SinkRegistry) create(ctx context.Context, s *Sink) (slog.Handler, error) {
	f, ok := r.factories[s.Name]
	if !ok {
		return nil, poop.Newf("unknown sink: %s", s.Name)
	}
	return f(ctx, s)
}

func NewSinkRegistry() *SinkRegistry {
	return &SinkRegistry{
		factories: map[string]HandlerFactory{
			"stdout": stdioFactory(os.Stdout),
			"stderr": stdioFactory(os.Stderr),
		},
	}
}

func stdioFactory(w io.Writer) HandlerFactory {
	return func(_ context.Context, s *Sink) (slog.Handler, error) {
		l, err := levelFrom(s.Params)
		if err != nil {
			return nil, poop.Chain(err)
		}

		f := formatFrom(s.Params)
		switch f {
		case formatText:
			return slog.NewTextHandler(w, &slog.HandlerOptions{Level: l}), nil
		case formatJSON:
			return slog.NewJSONHandler(w, &slog.HandlerOptions{Level: l}), nil
		}
		return nil, poop.Newf("invalid format: %s", f)
	}
}

type format string

const (
	formatText format = "text"
	formatJSON format = "json"
)

func formatFrom(q url.Values) format {
	f := q.Get("format")
	if f == "" {
		return formatText
	}
	return format(f)
}

func levelFrom(q url.Values) (slog.Level, error) {
	v := q.Get("level")
	if v == "" {
		return slog.LevelInfo, nil
	}
	var l slog.Level
	if err := l.UnmarshalText([]byte(v)); err != nil {
		return slog.LevelInfo, poop.Chain(err)
	}
	return l, nil
}
