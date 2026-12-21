package logging

import "strings"

// Sinks collects one sink per occurrence of a command-line flag.
// Its zero value collects sinks without a default.
type Sinks struct {
	sinks []*Sink
}

func JustStderr() *Sinks {
	return &Sinks{sinks: []*Sink{{Name: "stderr"}}}
}

func JustStdout() *Sinks {
	return &Sinks{sinks: []*Sink{{Name: "stdout"}}}
}

func NoSinks() *Sinks {
	return &Sinks{}
}

// Get returns the configured sinks in command-line order.
func (s *Sinks) Get() []*Sink {
	return s.sinks
}

// Set parses one sink and appends it.
func (s *Sinks) Set(value string) error {
	sink, err := ParseSink(value)
	if err != nil {
		return err
	}
	s.sinks = append(s.sinks, sink)
	return nil
}

// String returns a comma-separated display of the configured sinks.
func (s *Sinks) String() string {
	values := make([]string, 0, len(s.sinks))
	for _, sink := range s.sinks {
		values = append(values, sink.String())
	}
	return strings.Join(values, ",")
}

// Type returns the flag's value type name.
func (s *Sinks) Type() string {
	return "sinks"
}
