package logging

import (
	"flag"
	"log/slog"
	"slices"
	"testing"
)

func TestLevelVarSet(t *testing.T) {
	type Expected struct {
		Level slog.Level
		Error bool
	}

	for _, tt := range []struct {
		Name     string
		Initial  slog.Level
		Input    string
		Expected Expected
	}{
		{Name: "debug", Input: "debug", Expected: Expected{Level: slog.LevelDebug}},
		{Name: "case insensitive", Input: "wArN", Expected: Expected{Level: slog.LevelWarn}},
		{Name: "offset", Input: "INFO+2", Expected: Expected{Level: slog.LevelInfo + 2}},
		{Name: "invalid preserves current level", Initial: slog.LevelError, Input: "verbose", Expected: Expected{Level: slog.LevelError, Error: true}},
	} {
		t.Run(tt.Name, func(t *testing.T) {
			v := LevelVar{lvl: tt.Initial}
			err := v.Set(tt.Input)
			if (err != nil) != tt.Expected.Error {
				t.Fatalf("Set(%q) error = %v, want error: %t", tt.Input, err, tt.Expected.Error)
			}
			if got := v.Level(); got != tt.Expected.Level {
				t.Errorf("Level() = %s, want %s", got, tt.Expected.Level)
			}
			if got, want := v.String(), tt.Expected.Level.String(); got != want {
				t.Errorf("String() = %q, want %q", got, want)
			}
		})
	}
}

func TestFormatVarSet(t *testing.T) {
	type Expected struct {
		String string
		Error  bool
	}

	for _, tt := range []struct {
		Name     string
		Initial  FormatVar
		Input    string
		Expected Expected
	}{
		{Name: "text", Input: "text", Expected: Expected{String: "text"}},
		{Name: "json", Initial: asText, Input: "json", Expected: Expected{String: "json"}},
		{Name: "invalid preserves current format", Initial: asJSON, Input: "xml", Expected: Expected{String: "json", Error: true}},
		{Name: "case sensitive", Initial: asText, Input: "JSON", Expected: Expected{String: "text", Error: true}},
		{Name: "empty", Initial: asJSON, Expected: Expected{String: "json", Error: true}},
	} {
		t.Run(tt.Name, func(t *testing.T) {
			v := tt.Initial
			err := v.Set(tt.Input)
			if (err != nil) != tt.Expected.Error {
				t.Fatalf("Set(%q) error = %v, want error: %t", tt.Input, err, tt.Expected.Error)
			}
			if got := v.String(); got != tt.Expected.String {
				t.Errorf("String() = %q, want %q", got, tt.Expected.String)
			}
		})
	}
}

func TestOutputsVar(t *testing.T) {
	type Expected struct {
		Paths  []string
		String string
	}

	for _, tt := range []struct {
		Name     string
		Outputs  OutputsVar
		Inputs   []string
		Expected Expected
	}{
		{Name: "zero value"},
		{
			Name:     "constructor removes duplicates",
			Outputs:  NewOutputs(OutputToStdout, OutputToStderr, OutputToStdout),
			Expected: Expected{Paths: []string{"stderr", "stdout"}, String: "stderr,stdout"},
		},
		{
			Name:     "set adds distinct paths",
			Outputs:  NewOutputs(OutputToStdout),
			Inputs:   []string{"file.log", "file.log", OutputToStdout},
			Expected: Expected{Paths: []string{"file.log", "stdout"}, String: "file.log,stdout"},
		},
		{
			Name:     "set initializes a zero value",
			Inputs:   []string{"file.log"},
			Expected: Expected{Paths: []string{"file.log"}, String: "file.log"},
		},
	} {
		t.Run(tt.Name, func(t *testing.T) {
			for _, input := range tt.Inputs {
				if err := tt.Outputs.Set(input); err != nil {
					t.Fatalf("Set(%q) error = %v, want nil", input, err)
				}
			}
			got := tt.Outputs.Get()
			slices.Sort(got)
			if !slices.Equal(got, tt.Expected.Paths) {
				t.Errorf("Get() = %v, want %v", got, tt.Expected.Paths)
			}
			if got := tt.Outputs.String(); got != tt.Expected.String {
				t.Errorf("String() = %q, want %q", got, tt.Expected.String)
			}
		})
	}
}

func TestToVarSet(t *testing.T) {
	type Expected struct {
		String string
		Error  bool
	}

	for _, tt := range []struct {
		Name     string
		Initial  ToVar
		Input    string
		Expected Expected
	}{
		{Name: "stdout", Input: "stdout", Expected: Expected{String: "stdout"}},
		{Name: "stderr", Initial: toStdout, Input: "stderr", Expected: Expected{String: "stderr"}},
		{Name: "invalid preserves current destination", Initial: toStderr, Input: "file.log", Expected: Expected{String: "stderr", Error: true}},
		{Name: "case sensitive", Initial: toStdout, Input: "STDERR", Expected: Expected{String: "stdout", Error: true}},
		{Name: "empty", Initial: toStdout, Expected: Expected{String: "stdout", Error: true}},
	} {
		t.Run(tt.Name, func(t *testing.T) {
			v := tt.Initial
			err := v.Set(tt.Input)
			if (err != nil) != tt.Expected.Error {
				t.Fatalf("Set(%q) error = %v, want error: %t", tt.Input, err, tt.Expected.Error)
			}
			if got := v.String(); got != tt.Expected.String {
				t.Errorf("String() = %q, want %q", got, tt.Expected.String)
			}
		})
	}
}

func TestFlagVarType(t *testing.T) {
	for _, tt := range []struct {
		Name string
		Flag interface {
			flag.Value
			Type() string
		}
		Expected string
	}{
		{Name: "level", Flag: &LevelVar{}, Expected: "level"},
		{Name: "format", Flag: new(FormatVar), Expected: "format"},
		{Name: "paths", Flag: &OutputsVar{}, Expected: "paths"},
		{Name: "output", Flag: new(ToVar), Expected: "output"},
	} {
		t.Run(tt.Name, func(t *testing.T) {
			if got := tt.Flag.Type(); got != tt.Expected {
				t.Errorf("Type() = %q, want %q", got, tt.Expected)
			}
		})
	}
}
