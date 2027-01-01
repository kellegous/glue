package slog

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
)

func TestSetup(t *testing.T) {
	type Expected struct {
		Default bool
		Debug   []string
		Warn    []string
		Error   string
	}

	for _, tt := range []struct {
		Name     string
		Inputs   []string
		Expected Expected
	}{
		{Name: "no sinks use default logger", Expected: Expected{Default: true}},
		{
			Name: "one sink", Inputs: []string{"buffer?level=warn&stream=warn"},
			Expected: Expected{Warn: []string{"msg=warn"}},
		},
		{
			Name:     "same sink type fans out with independent levels and formats",
			Inputs:   []string{"buffer?level=debug&stream=debug", "buffer?level=warn&format=json&stream=warn"},
			Expected: Expected{Debug: []string{"msg=debug", "msg=info", "msg=warn"}, Warn: []string{`"msg":"warn"`}},
		},
		{
			Name: "unknown sink", Inputs: []string{"missing"},
			Expected: Expected{Error: "unknown sink: missing"},
		},
		{
			Name: "factory error in later sink", Inputs: []string{"buffer?stream=debug", "broken"},
			Expected: Expected{Error: "factory failed"},
		},
	} {
		t.Run(tt.Name, func(t *testing.T) {
			var debug, warn bytes.Buffer
			outputs := map[string]io.Writer{"debug": &debug, "warn": &warn}
			var registry SinkRegistry
			registry.With("buffer", func(s *Sink) (Handler, error) {
				return stdioFactory(outputs[s.Params.Get("stream")])(s)
			}).With("broken", func(*Sink) (Handler, error) {
				return nil, errors.New("factory failed")
			})

			var sinks []*Sink
			for _, input := range tt.Inputs {
				sink, err := ParseSink(input)
				if err != nil {
					t.Fatalf("ParseSink(%q) error = %v", input, err)
				}
				sinks = append(sinks, sink)
			}

			logger, shutdown, err := Setup(sinks, WithSinkRegistry(&registry))
			if tt.Expected.Error != "" {
				if err == nil || !strings.Contains(err.Error(), tt.Expected.Error) || logger != nil {
					t.Errorf("Setup() = (%v, %v), want nil logger and error containing %q", logger, err, tt.Expected.Error)
				}
				return
			}
			if err != nil || logger == nil {
				t.Fatalf("Setup() = (%v, %v), want a logger", logger, err)
			}
			defer func() {
				_ = shutdown()
			}()

			if tt.Expected.Default {
				if logger != slog.Default() {
					t.Error("Setup() did not return the default logger")
				}
				return
			}

			logger.Debug("debug")
			logger.Info("info")
			logger.Warn("warn")

			for _, output := range []struct {
				Name string
				Got  string
				Want []string
			}{
				{Name: "debug", Got: debug.String(), Want: tt.Expected.Debug},
				{Name: "warn", Got: warn.String(), Want: tt.Expected.Warn},
			} {
				i := 0
				for line := range strings.Lines(output.Got) {
					if i < len(output.Want) && !strings.Contains(line, output.Want[i]) {
						t.Errorf("%s record %d = %q, want %q", output.Name, i, line, output.Want[i])
					}
					i++
				}
				if i != len(output.Want) {
					t.Errorf("%s output = %q, want %d records", output.Name, output.Got, len(output.Want))
				}
			}
		})
	}
}

func TestSetupBuiltInSinks(t *testing.T) {
	for _, name := range []string{"stdout", "stderr"} {
		t.Run(name, func(t *testing.T) {
			logger, shutdown, err := Setup([]*Sink{{Name: name}})
			if err != nil || logger == nil {
				t.Fatalf("Setup(%q) = (%v, %v), want a logger", name, logger, err)
			}
			defer func() {
				_ = shutdown()
			}()

			if !logger.Enabled(t.Context(), slog.LevelInfo) {
				t.Errorf("Setup(%q) logger did not enable INFO", name)
			}
		})
	}
}

type closeSpyHandler struct {
	slog.Handler
	closes int
	err    error
}

func (h *closeSpyHandler) Close() error {
	h.closes++
	return h.err
}

func TestSetupShutdown(t *testing.T) {
	t.Run("closes handlers once and joins errors", func(t *testing.T) {
		errFirst := errors.New("first close failed")
		errSecond := errors.New("second close failed")
		first := &closeSpyHandler{Handler: slog.DiscardHandler, err: errFirst}
		second := &closeSpyHandler{Handler: slog.DiscardHandler, err: errSecond}

		var registry SinkRegistry
		registry.With("first", func(*Sink) (Handler, error) {
			return first, nil
		}).With("second", func(*Sink) (Handler, error) {
			return second, nil
		})

		_, shutdown, err := Setup([]*Sink{{Name: "first"}, {Name: "second"}}, WithSinkRegistry(&registry))
		if err != nil {
			t.Fatalf("Setup() error = %v", err)
		}

		err1 := shutdown()
		err2 := shutdown()
		if !errors.Is(err1, errFirst) || !errors.Is(err1, errSecond) {
			t.Fatalf("shutdown() error = %v, want joined %v and %v", err1, errFirst, errSecond)
		}
		if err1 != err2 { //nolint:errorlint // Repeated shutdown calls must return the cached error.
			t.Fatalf("repeated shutdown() returned %v, want %v", err2, err1)
		}
		if first.closes != 1 || second.closes != 1 {
			t.Fatalf("close counts = (%d, %d), want (1, 1)", first.closes, second.closes)
		}
	})

	t.Run("closes earlier handlers when later factory fails", func(t *testing.T) {
		errClose := errors.New("close failed")
		errFactory := errors.New("factory failed")
		first := &closeSpyHandler{Handler: slog.DiscardHandler, err: errClose}

		var registry SinkRegistry
		registry.With("first", func(*Sink) (Handler, error) {
			return first, nil
		}).With("broken", func(*Sink) (Handler, error) {
			return nil, errFactory
		})

		logger, shutdown, err := Setup([]*Sink{{Name: "first"}, {Name: "broken"}}, WithSinkRegistry(&registry))
		if logger != nil || shutdown != nil {
			t.Fatalf("Setup() returned non-nil logger (%v) or shutdown (%t), want nil", logger, shutdown != nil)
		}
		if !errors.Is(err, errFactory) || !errors.Is(err, errClose) {
			t.Fatalf("Setup() error = %v, want joined %v and %v", err, errFactory, errClose)
		}
		if first.closes != 1 {
			t.Fatalf("first.closes = %d, want 1", first.closes)
		}
	})
}
