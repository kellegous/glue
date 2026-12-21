package logging

import (
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/kellegous/poop"
)

// Vars groups the log level, format, and output flags.
type Vars struct {
	// Level sets the minimum log level.
	Level LevelVar
	// As selects the log output format.
	As FormatVar
	// To collects the log output destinations.
	To OutputsVar
}

// LevelVar is a CLI flag for an slog log level.
type LevelVar struct {
	lvl slog.Level
}

// Set parses s as an slog level and returns an error if s is invalid.
func (v *LevelVar) Set(s string) error {
	return poop.Chain(v.lvl.UnmarshalText([]byte(s)))
}

// Type returns "level", the flag type name.
func (v *LevelVar) Type() string {
	return "level"
}

// Level returns the current log level.
func (v *LevelVar) Level() slog.Level {
	return v.lvl
}

// String returns the current level as an slog level string.
func (v *LevelVar) String() string {
	return v.lvl.String()
}

// FormatVar is a CLI flag that selects text or JSON log output.
type FormatVar string

const (
	asText FormatVar = "text"
	asJSON FormatVar = "json"
)

func (v FormatVar) isValid() bool {
	return v == asText || v == asJSON
}

// Set selects "text" or "json" and returns an error for any other value.
func (v *FormatVar) Set(s string) error {
	as := FormatVar(s)
	if !as.isValid() {
		return poop.Newf("invalid format: %s", s)
	}
	*v = as
	return nil
}

// Type returns "format", the flag type name.
func (v *FormatVar) Type() string {
	return "format"
}

// String returns the current format.
func (v *FormatVar) String() string {
	return string(*v)
}

const (
	// OutputToStdout is the destination name for standard output.
	OutputToStdout = "stdout"
	// OutputToStderr is the destination name for standard error.
	OutputToStderr = "stderr"
)

// OutputsVar is a repeatable CLI flag that collects distinct log output paths.
type OutputsVar struct {
	paths map[string]bool
}

// NewOutputs returns an OutputsVar initialized with the given paths, with duplicates removed.
func NewOutputs(paths ...string) OutputsVar {
	ps := make(map[string]bool)
	for _, path := range paths {
		ps[path] = true
	}
	return OutputsVar{
		paths: ps,
	}
}

// Get returns the distinct output paths in unspecified order.
func (o *OutputsVar) Get() []string {
	return slices.Collect(maps.Keys(o.paths))
}

// Set adds s as an output path. Adding the same path again has no effect.
func (o *OutputsVar) Set(s string) error {
	if o.paths == nil {
		o.paths = make(map[string]bool)
	}
	o.paths[s] = true
	return nil
}

// Type returns "paths", the flag type name.
func (o *OutputsVar) Type() string {
	return "paths"
}

// String returns the output paths as a sorted, comma-separated list.
func (o *OutputsVar) String() string {
	return strings.Join(slices.Sorted(maps.Keys(o.paths)), ",")
}

// ToVar is a CLI flag that selects stdout or stderr for log output.
type ToVar string

const (
	toStdout ToVar = "stdout"
	toStderr ToVar = "stderr"
)

func (v ToVar) isValid() bool {
	return v == toStdout || v == toStderr
}

// Set selects "stdout" or "stderr" and returns an error for any other value.
func (v *ToVar) Set(s string) error {
	to := ToVar(s)
	if !to.isValid() {
		return poop.Newf("invalid destination: %s", s)
	}
	*v = to
	return nil
}

// Type returns "output", the flag type name.
func (v *ToVar) Type() string {
	return "output"
}

// String returns the current destination.
func (v *ToVar) String() string {
	return string(*v)
}
