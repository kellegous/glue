package logging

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
		Error string
	}

	for _, tt := range []struct {
		Name     string
		Input    string
		Expected Expected
	}{
		{Name: "default text and info", Input: "stdout", Expected: Expected{Level: slog.LevelInfo}},
		{Name: "empty options use defaults", Input: "stderr?format=&level=", Expected: Expected{Level: slog.LevelInfo}},
		{Name: "explicit text and mixed case level", Input: "stderr?format=text&level=wArN", Expected: Expected{Level: slog.LevelWarn}},
		{Name: "JSON and level offset", Input: "stdout?format=json&level=INFO%2B2", Expected: Expected{Level: slog.LevelInfo + 2, JSON: true}},
		{Name: "invalid level", Input: "stdout?level=verbose", Expected: Expected{Error: "verbose"}},
		{Name: "invalid format", Input: "stderr?format=JSON", Expected: Expected{Error: "invalid format"}},
	} {
		t.Run(tt.Name, func(t *testing.T) {
			sink, err := ParseSink(tt.Input)
			if err != nil {
				t.Fatalf("ParseSink(%q) error = %v", tt.Input, err)
			}
			var output bytes.Buffer
			handler, err := stdioFactory(&output)(t.Context(), sink)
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
			if tt.Expected.JSON {
				var record struct {
					Message string `json:"msg"`
				}
				if err := json.Unmarshal(output.Bytes(), &record); err != nil {
					t.Fatalf("invalid JSON output %q: %v", output.String(), err)
				}
				if record.Message != "emitted" {
					t.Errorf("JSON message = %q, want emitted", record.Message)
				}
			} else if !strings.Contains(output.String(), "msg=emitted") {
				t.Errorf("text output = %q, want msg=emitted", output.String())
			}
		})
	}
}
