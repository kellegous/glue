package slog

import (
	"bytes"
	"encoding/json"
	"flag"
	"log/slog"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestSinkSet(t *testing.T) {
	type Expected struct {
		Sink   Sink
		String string
		Error  bool
	}

	for _, tt := range []struct {
		Name     string
		Initial  Sink
		Input    string
		Expected Expected
	}{
		{
			Name: "bare destination", Input: "stdout",
			Expected: Expected{Sink: Sink{Name: "stdout"}, String: "stdout"},
		},
		{
			Name: "replaces previous sink", Initial: Sink{Name: "stdout", Params: url.Values{"level": {"warn"}}},
			Input: "stderr?level=INFO%2B2&format=json",
			Expected: Expected{
				Sink:   Sink{Name: "stderr", Params: url.Values{"format": {"json"}, "level": {"INFO+2"}}},
				String: "stderr?format=json&level=INFO%2B2",
			},
		},
		{
			Name: "preserves repeated sink-specific values", Input: "custom?tag=one&tag=two%26three",
			Expected: Expected{
				Sink:   Sink{Name: "custom", Params: url.Values{"tag": {"one", "two&three"}}},
				String: "custom?tag=one&tag=two%26three",
			},
		},
		{
			Name: "invalid escape preserves current sink", Initial: Sink{Name: "stdout"},
			Input:    "stderr?format=json&level=%zz",
			Expected: Expected{Sink: Sink{Name: "stdout"}, String: "stdout", Error: true},
		},
	} {
		t.Run(tt.Name, func(t *testing.T) {
			sink := tt.Initial
			var value flag.Value = &sink
			err := value.Set(tt.Input)
			if (err != nil) != tt.Expected.Error {
				t.Fatalf("Set(%q) error = %v, want error: %t", tt.Input, err, tt.Expected.Error)
			}
			if !reflect.DeepEqual(sink, tt.Expected.Sink) {
				t.Errorf("Set(%q) = %#v, want %#v", tt.Input, sink, tt.Expected.Sink)
			}
			if got := value.String(); got != tt.Expected.String {
				t.Errorf("String() = %q, want %q", got, tt.Expected.String)
			}
			if got := sink.Type(); got != "sink" {
				t.Errorf("Type() = %q, want sink", got)
			}
		})
	}
}

func TestStdioFactory(t *testing.T) {
	type Expected struct {
		Level slog.Level
		JSON  bool
		ANSI  bool
		Error string
	}

	for _, tt := range []struct {
		Name     string
		Input    string
		Expected Expected
	}{
		{Name: "default text and info", Input: "stdout", Expected: Expected{Level: slog.LevelInfo}},
		{Name: "empty options use defaults", Input: "stderr?format=&level=&color=", Expected: Expected{Level: slog.LevelInfo}},
		{Name: "explicit text and mixed case level", Input: "stderr?format=text&level=wArN", Expected: Expected{Level: slog.LevelWarn}},
		{Name: "JSON and level offset", Input: "stdout?format=json&level=INFO%2B2", Expected: Expected{Level: slog.LevelInfo + 2, JSON: true}},
		{Name: "color always forces ANSI on non-terminal", Input: "stdout?color=always", Expected: Expected{Level: slog.LevelInfo, ANSI: true}},
		{Name: "color never disables ANSI", Input: "stderr?color=never", Expected: Expected{Level: slog.LevelInfo}},
		{Name: "color auto uses non-terminal text", Input: "stderr?color=auto", Expected: Expected{Level: slog.LevelInfo}},
		{Name: "invalid level", Input: "stdout?level=verbose", Expected: Expected{Error: "verbose"}},
		{Name: "invalid format", Input: "stderr?format=JSON", Expected: Expected{Error: "invalid format"}},
		{Name: "invalid color", Input: "stdout?color=yes", Expected: Expected{Error: "invalid color"}},
		{Name: "invalid color with JSON", Input: "stdout?format=json&color=yes", Expected: Expected{Error: "invalid color"}},
	} {
		t.Run(tt.Name, func(t *testing.T) {
			sink, err := ParseSink(tt.Input)
			if err != nil {
				t.Fatalf("ParseSink(%q) error = %v", tt.Input, err)
			}
			var output bytes.Buffer
			handler, err := stdioFactory(&output)(sink)
			if tt.Expected.Error != "" {
				if err == nil || !strings.Contains(err.Error(), tt.Expected.Error) {
					t.Errorf("stdioFactory(%q) error = %v, want %q", tt.Input, err, tt.Expected.Error)
				}
				return
			}
			if err != nil {
				t.Fatalf("stdioFactory(%q) error = %v", tt.Input, err)
			}

			logger := slog.New(handler)
			logger.Log(t.Context(), tt.Expected.Level-1, "filtered")
			if output.Len() != 0 {
				t.Errorf("output below %v = %q, want empty", tt.Expected.Level, output.String())
				output.Reset()
			}

			logger.Log(t.Context(), tt.Expected.Level, "emitted")
			got := output.String()
			if tt.Expected.JSON {
				var record struct {
					Message string `json:"msg"`
				}
				if err := json.Unmarshal(output.Bytes(), &record); err != nil {
					t.Fatalf("invalid JSON output %q: %v", got, err)
				}
				if record.Message != "emitted" {
					t.Errorf("JSON message = %q, want emitted", record.Message)
				}
			} else if tt.Expected.ANSI {
				if !strings.Contains(got, "emitted") {
					t.Errorf("tint output = %q, want emitted", got)
				}
			} else if !strings.Contains(got, "msg=emitted") {
				t.Errorf("text output = %q, want msg=emitted", got)
			}
			if hasANSI := strings.Contains(got, "\x1b["); hasANSI != tt.Expected.ANSI {
				t.Errorf("output = %q, has ANSI = %t, want %t", got, hasANSI, tt.Expected.ANSI)
			}
		})
	}
}

func TestNewTextHandler(t *testing.T) {
	type Expected struct {
		Contains []string
		ANSI     bool
	}

	for _, tt := range []struct {
		Name     string
		Mode     colorMode
		Terminal bool
		NoColor  string
		Term     string
		Expected Expected
	}{
		{
			Name:     "non-terminal uses slog text format without ANSI",
			Mode:     colorAuto,
			Terminal: false,
			Term:     "xterm-256color",
			Expected: Expected{Contains: []string{"level=WARN", "msg=emitted"}, ANSI: false},
		},
		{
			Name:     "terminal enables tint colors by default",
			Mode:     colorAuto,
			Terminal: true,
			Term:     "xterm-256color",
			Expected: Expected{Contains: []string{"WRN", "emitted"}, ANSI: true},
		},
		{
			Name:     "terminal respects NO_COLOR",
			Mode:     colorAuto,
			Terminal: true,
			NoColor:  "1",
			Term:     "xterm-256color",
			Expected: Expected{Contains: []string{"WRN", "emitted"}, ANSI: false},
		},
		{
			Name:     "terminal ignores empty NO_COLOR",
			Mode:     colorAuto,
			Terminal: true,
			NoColor:  "",
			Term:     "xterm-256color",
			Expected: Expected{Contains: []string{"WRN", "emitted"}, ANSI: true},
		},
		{
			Name:     "terminal respects TERM=dumb",
			Mode:     colorAuto,
			Terminal: true,
			Term:     "dumb",
			Expected: Expected{Contains: []string{"WRN", "emitted"}, ANSI: false},
		},
		{
			Name:     "color always forces tint ANSI on non-terminal despite NO_COLOR",
			Mode:     colorAlways,
			Terminal: false,
			NoColor:  "1",
			Term:     "dumb",
			Expected: Expected{Contains: []string{"WRN", "emitted"}, ANSI: true},
		},
		{
			Name:     "color never disables ANSI on terminal",
			Mode:     colorNever,
			Terminal: true,
			Term:     "xterm-256color",
			Expected: Expected{Contains: []string{"WRN", "emitted"}, ANSI: false},
		},
		{
			Name:     "color never keeps slog text format on non-terminal",
			Mode:     colorNever,
			Terminal: false,
			Term:     "xterm-256color",
			Expected: Expected{Contains: []string{"level=WARN", "msg=emitted"}, ANSI: false},
		},
	} {
		t.Run(tt.Name, func(t *testing.T) {
			t.Setenv("NO_COLOR", tt.NoColor)
			t.Setenv("TERM", tt.Term)

			var output bytes.Buffer
			logger := slog.New(newTextHandler(&output, slog.LevelWarn, tt.Mode, tt.Terminal))

			logger.Info("filtered")
			if output.Len() != 0 {
				t.Errorf("output below WARN = %q, want empty", output.String())
				output.Reset()
			}

			logger.Warn("emitted")
			got := output.String()
			for _, want := range tt.Expected.Contains {
				if !strings.Contains(got, want) {
					t.Errorf("output = %q, want substring %q", got, want)
				}
			}
			if hasANSI := strings.Contains(got, "\x1b["); hasANSI != tt.Expected.ANSI {
				t.Errorf("output = %q, has ANSI = %t, want %t", got, hasANSI, tt.Expected.ANSI)
			}
		})
	}
}
