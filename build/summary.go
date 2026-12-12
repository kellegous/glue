package build

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/blang/semver/v4"
	"github.com/kellegous/buildname"

	"github.com/kellegous/glue/fn"
)

type Summary struct {
	Version    semver.Version `json:"version"`
	SHA        string         `json:"sha"`
	CommitTime time.Time      `json:"commit_time"`
	Name       string         `json:"name"`
}

func (s *Summary) EncodeToString() (string, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return "", err
	}

	return base64.StdEncoding.EncodeToString(b), nil
}

func ReadSummary() *Summary {
	s, err := read(debug.ReadBuildInfo)
	if err == nil {
		return s
	}

	return &Summary{}
}

func read(readBuildInfo func() (*debug.BuildInfo, bool)) (*Summary, error) {
	var sha string
	var t time.Time

	bi, ok := readBuildInfo()
	if !ok {
		return nil, fmt.Errorf("unable to read build info")
	}

	ver, _ := semver.ParseTolerant(bi.Main.Version)

	for _, setting := range bi.Settings {
		switch setting.Key {
		case "vcs.revision":
			sha = setting.Value
		case "vcs.time":
			var err error
			t, err = time.Parse(time.RFC3339, setting.Value)
			if err != nil {
				return nil, err
			}
		}
	}

	return &Summary{
		Version:    ver,
		SHA:        sha,
		CommitTime: t,
		Name:       buildname.FromVersion(sha),
	}, nil
}

func ReadSummaryFromGit(ctx context.Context) (_ *Summary, err error) {
	c := exec.CommandContext(
		ctx,
		"git",
		"-c",
		"log.showsignature=false",
		"log",
		"-1",
		"--format=%H:%ct")
	c.Stderr = os.Stderr
	r, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	defer fn.WithCare(r.Close, &err)

	if err := c.Start(); err != nil {
		return nil, err
	}

	b, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}

	sha, ts, ok := strings.Cut(string(bytes.TrimSpace(b)), ":")
	if !ok {
		return nil, fmt.Errorf("unable to parse git log output")
	}

	t, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return nil, err
	}

	return &Summary{
		// TODO(kellegous): Version is not populated but I would like to get rid of this function anyway.
		SHA:        sha,
		CommitTime: time.Unix(t, 0),
		Name:       buildname.FromVersion(sha),
	}, nil
}
