package slog

import (
	"io"
	"log/slog"
	"net/url"
	"os"
	"strings"

	"github.com/kellegous/poop"
	"github.com/lmittmann/tint"
	"github.com/mattn/go-isatty"
)

var (
	formatKeys = []string{"format", "fmt"}
	levelKeys  = []string{"level", "lvl"}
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

// Handler is a slog.Handler with a terminal Close method for flushing buffered
// records and releasing sink resources.
type Handler interface {
	slog.Handler
	Close() error
}

type nopCloser struct {
	slog.Handler
}

func (nopCloser) Close() error {
	return nil
}

// NopCloser returns a Handler with a no-op Close method wrapping h.
func NopCloser(h slog.Handler) Handler {
	return nopCloser{Handler: h}
}

type HandlerFactory func(*Sink) (Handler, error)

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

func (r *SinkRegistry) create(s *Sink) (Handler, error) {
	f, ok := r.factories[s.Name]
	if !ok {
		return nil, poop.Newf("unknown sink: %s", s.Name)
	}
	return f(s)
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
	return func(s *Sink) (Handler, error) {
		l, err := levelFrom(s.Params)
		if err != nil {
			return nil, poop.Chain(err)
		}

		c, err := colorFrom(s.Params)
		if err != nil {
			return nil, poop.Chain(err)
		}

		f := formatFrom(s.Params)
		switch f {
		case formatText:
			return NopCloser(newTextHandler(w, l, c, isTerminalWriter(w))), nil
		case formatJSON:
			return NopCloser(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: l})), nil
		}
		return nil, poop.Newf("invalid format: %s", f)
	}
}

func isTerminalWriter(w io.Writer) bool {
	file, ok := w.(*os.File)
	return ok && isatty.IsTerminal(file.Fd())
}

func isColorDisabled() bool {
	return os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb"
}

func newTextHandler(w io.Writer, level slog.Level, mode colorMode, terminal bool) slog.Handler {
	if mode == colorAlways {
		return tint.NewTextHandler(w, &tint.Options{Level: level})
	}
	// Keep the existing text format when redirected.
	if terminal {
		return tint.NewTextHandler(w, &tint.Options{
			Level:   level,
			NoColor: mode == colorNever || isColorDisabled(),
		})
	}
	return slog.NewTextHandler(w, &slog.HandlerOptions{Level: level})
}

type colorMode string

const (
	colorAuto   colorMode = "auto"
	colorAlways colorMode = "always"
	colorNever  colorMode = "never"
)

func colorFrom(q url.Values) (colorMode, error) {
	c := q.Get("color")
	switch colorMode(c) {
	case "", colorAuto:
		return colorAuto, nil
	case colorAlways:
		return colorAlways, nil
	case colorNever:
		return colorNever, nil
	default:
		return "", poop.Newf("invalid color: %s", c)
	}
}

type format string

const (
	formatText format = "text"
	formatJSON format = "json"
)

func formatFrom(q url.Values) format {
	for _, k := range formatKeys {
		if f := q.Get(k); f != "" {
			return format(f)
		}
	}
	return formatText
}

func levelFrom(q url.Values) (slog.Level, error) {
	for _, k := range levelKeys {
		if v := q.Get(k); v != "" {
			var l slog.Level
			if err := l.UnmarshalText([]byte(v)); err != nil {
				return slog.LevelInfo, poop.Chain(err)
			}
			return l, nil
		}
	}

	return slog.LevelInfo, nil
}
