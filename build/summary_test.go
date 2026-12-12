package build

import (
	"reflect"
	"runtime/debug"
	"testing"
	"time"

	"github.com/blang/semver/v4"
	"github.com/kellegous/buildname"
)

func TestReadSummary(t *testing.T) {
	t.Parallel()

	if got := ReadSummary(); got == nil {
		t.Fatal("ReadSummary() returned nil")
	}
}

func TestRead(t *testing.T) {
	t.Parallel()

	const sha = "0123456789abcdef0123456789abcdef01234567"

	type Expected struct {
		Summary   *Summary
		ShouldErr bool
	}
	for _, tt := range []struct {
		Name     string
		ReadFn   func() (*debug.BuildInfo, bool)
		Expected Expected
	}{
		{
			Name: "version and vcs settings",
			ReadFn: func() (*debug.BuildInfo, bool) {
				return &debug.BuildInfo{
					Main: debug.Module{Version: "v1.2.3"},
					Settings: []debug.BuildSetting{
						{Key: "vcs.revision", Value: sha},
						{Key: "vcs.time", Value: "2026-10-24T12:34:56Z"},
						{Key: "vcs.modified", Value: "true"},
					},
				}, true
			},
			Expected: Expected{Summary: &Summary{
				Version:    semver.MustParse("1.2.3"),
				SHA:        sha,
				CommitTime: time.Date(2026, time.October, 24, 12, 34, 56, 0, time.UTC),
				Name:       buildname.FromVersion(sha),
			}},
		},
		{
			Name: "development build without vcs settings",
			ReadFn: func() (*debug.BuildInfo, bool) {
				return &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, true
			},
			Expected: Expected{Summary: &Summary{Name: buildname.FromVersion("")}},
		},
		{
			Name: "invalid commit time",
			ReadFn: func() (*debug.BuildInfo, bool) {
				return &debug.BuildInfo{Settings: []debug.BuildSetting{
					{Key: "vcs.time", Value: "invalid"},
				}}, true
			},
			Expected: Expected{ShouldErr: true},
		},
		{
			Name: "build info unavailable",
			ReadFn: func() (*debug.BuildInfo, bool) {
				return nil, false
			},
			Expected: Expected{ShouldErr: true},
		},
	} {
		t.Run(tt.Name, func(t *testing.T) {
			t.Parallel()

			got, err := read(tt.ReadFn)
			if (err != nil) != tt.Expected.ShouldErr {
				t.Fatalf("read() error = %v, want error %v", err, tt.Expected.ShouldErr)
			}
			if !reflect.DeepEqual(got, tt.Expected.Summary) {
				t.Errorf("read() = %+v, want %+v", got, tt.Expected.Summary)
			}
		})
	}
}
