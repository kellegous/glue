package slog

import (
	"flag"
	"io"
	"slices"
	"testing"
)

func TestNewSinksIndependentAppends(t *testing.T) {
	defaults := make([]*Sink, 1, 2)
	defaults[0] = &Sink{Name: "stderr"}
	first := NewSinks(defaults...)
	second := NewSinks(defaults...)

	if err := first.Set("stdout?format=json"); err != nil {
		t.Fatal(err)
	}
	if err := second.Set("stdout?level=debug"); err != nil {
		t.Fatal(err)
	}
	if got, want := first.String(), "stderr,stdout?format=json"; got != want {
		t.Errorf("first collector = %q, want %q", got, want)
	}
	if got, want := second.String(), "stderr,stdout?level=debug"; got != want {
		t.Errorf("second collector = %q, want %q", got, want)
	}
}

func TestSinksFlag(t *testing.T) {
	type Expected struct {
		Sinks  []string
		String string
		Error  bool
	}

	for _, tt := range []struct {
		Name     string
		Initial  *Sinks
		Args     []string
		Expected Expected
	}{
		{Name: "zero value", Initial: &Sinks{}},
		{Name: "no sinks", Initial: NewSinks()},
		{
			Name: "stderr only", Initial: NewSinks(&Sink{Name: "stderr"}),
			Expected: Expected{Sinks: []string{"stderr"}, String: "stderr"},
		},
		{
			Name: "stdout only", Initial: NewSinks(&Sink{Name: "stdout"}),
			Expected: Expected{Sinks: []string{"stdout"}, String: "stdout"},
		},
		{
			Name:    "explicit sinks append after stderr in order",
			Initial: NewSinks(&Sink{Name: "stderr"}),
			Args:    []string{"--log-sink", "stdout?format=json", "--log-sink=stdout?level=debug"},
			Expected: Expected{
				Sinks:  []string{"stderr", "stdout?format=json", "stdout?level=debug"},
				String: "stderr,stdout?format=json,stdout?level=debug",
			},
		},
		{
			Name:     "invalid first sink preserves initial stderr",
			Initial:  NewSinks(&Sink{Name: "stderr"}),
			Args:     []string{"--log-sink=stdout?level=%zz"},
			Expected: Expected{Sinks: []string{"stderr"}, String: "stderr", Error: true},
		},
		{
			Name:     "invalid later sink preserves earlier values",
			Initial:  NewSinks(),
			Args:     []string{"--log-sink=stdout", "--log-sink=stderr?level=%zz"},
			Expected: Expected{Sinks: []string{"stdout"}, String: "stdout", Error: true},
		},
	} {
		t.Run(tt.Name, func(t *testing.T) {
			sinks := tt.Initial
			flags := flag.NewFlagSet(t.Name(), flag.ContinueOnError)
			flags.SetOutput(io.Discard)
			flags.Var(sinks, "log-sink", "add a log sink")
			if err := flags.Parse(tt.Args); (err != nil) != tt.Expected.Error {
				t.Fatalf("Parse(%q) error = %v, want error: %t", tt.Args, err, tt.Expected.Error)
			}
			var got []string
			for _, sink := range sinks.Get() {
				got = append(got, sink.String())
			}
			if !slices.Equal(got, tt.Expected.Sinks) {
				t.Errorf("Get() = %q, want %q", got, tt.Expected.Sinks)
			}
			if got := sinks.String(); got != tt.Expected.String {
				t.Errorf("String() = %q, want %q", got, tt.Expected.String)
			}
			if got := sinks.Type(); got != "sinks" {
				t.Errorf("Type() = %q, want sinks", got)
			}
		})
	}
}
