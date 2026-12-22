package logging

import (
	"bytes"
	"context"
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
			registry.With("buffer", func(ctx context.Context, s *Sink) (slog.Handler, error) {
				return stdioFactory(outputs[s.Params.Get("stream")])(ctx, s)
			}).With("broken", func(context.Context, *Sink) (slog.Handler, error) {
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

			logger, shutdown, err := Setup(t.Context(), sinks, WithSinkRegistry(&registry))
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
			logger, shutdown, err := Setup(t.Context(), []*Sink{{Name: name}})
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
