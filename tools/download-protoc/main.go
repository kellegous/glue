package main

import (
	"archive/zip"
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/kellegous/poop"

	"github.com/kellegous/glue/fn"
)

func main() {
	if err := run(context.Background()); err != nil {
		poop.HitFan(err)
	}
}

func run(ctx context.Context) (err error) {
	var dest, version, baseURL string
	flag.StringVar(&dest, "dest", "./bin", "directory for the protoc zip, extracted tree, and protoc symlink")
	flag.StringVar(&version, "version", "33.0", "protobuf / protoc release version to download")
	flag.StringVar(
		&baseURL,
		"base-url",
		"https://github.com/protocolbuffers/protobuf/releases/download",
		"base URL for protoc release assets (path /vVERSION/zip is appended)",
	)
	flag.Parse()

	if err := os.MkdirAll(dest, 0o755); err != nil {
		return poop.Chain(err)
	}

	system, arch, err := protocPlatform()
	if err != nil {
		return poop.Chain(err)
	}

	zipName := fmt.Sprintf("protoc-%s-%s-%s.zip", version, system, arch)
	base := strings.TrimSuffix(baseURL, "/")
	url := fmt.Sprintf("%s/v%s/%s", base, version, zipName)

	dlCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()

	req, err := http.NewRequestWithContext(dlCtx, http.MethodGet, url, nil)
	if err != nil {
		return poop.Chain(err)
	}
	res, err := http.DefaultClient.Do(req) //nolint:bodyclose // The deferred fn.WithCare calls res.Body.Close.
	if err != nil {
		return poop.Chain(err)
	}
	defer fn.WithCare(res.Body.Close, &err)

	if res.StatusCode != http.StatusOK {
		return poop.Newf("download %s: %s", url, res.Status)
	}

	zipPath := filepath.Join(dest, zipName)
	if err := writeFileFromReader(zipPath, res.Body); err != nil {
		return poop.Chain(err)
	}

	extractDir := filepath.Join(dest, fmt.Sprintf("protoc-%s", version))
	if err := os.RemoveAll(extractDir); err != nil {
		return poop.Chain(err)
	}
	if err := extractZip(zipPath, extractDir); err != nil {
		return poop.Chain(err)
	}

	protocBin := filepath.Join(extractDir, "bin", "protoc")
	if _, err := os.Stat(protocBin); err != nil {
		return poop.Chain(err)
	}
	if err := os.Chmod(protocBin, 0o755); err != nil {
		return poop.Chain(err)
	}

	linkPath := filepath.Join(dest, "protoc")
	if fi, err := os.Lstat(linkPath); err == nil {
		if fi.Mode()&os.ModeSymlink == 0 {
			return poop.Newf("refuse to replace non-symlink %s", linkPath)
		}
		if err := os.Remove(linkPath); err != nil {
			return poop.Chain(err)
		}
	} else if !os.IsNotExist(err) {
		return poop.Chain(err)
	}

	relTarget := filepath.Join(fmt.Sprintf("protoc-%s", version), "bin", "protoc")
	if err := os.Symlink(relTarget, linkPath); err != nil {
		return poop.Chain(err)
	}
	return nil
}

func protocPlatform() (system, arch string, err error) {
	goos, goarch := runtime.GOOS, runtime.GOARCH
	switch goos {
	case "linux":
		system = "linux"
	case "darwin":
		system = "osx"
	default:
		return "", "", poop.Newf("unsupported platform %s/%s for protoc download", goos, goarch)
	}
	switch goarch {
	case "amd64":
		arch = "x86_64"
	case "arm64":
		arch = "aarch_64"
	default:
		return "", "", poop.Newf("unsupported platform %s/%s for protoc download", goos, goarch)
	}
	return system, arch, nil
}

func writeFileFromReader(path string, r io.Reader) error {
	tmp := path + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return poop.Chain(err)
	}
	if _, err := io.Copy(out, r); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return poop.Chain(err)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return poop.Chain(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return poop.Chain(err)
	}
	return nil
}

func extractZip(zipPath, destDir string) (err error) {
	r, err := os.Open(zipPath)
	if err != nil {
		return poop.Chain(err)
	}
	defer fn.WithCare(r.Close, &err)

	st, err := r.Stat()
	if err != nil {
		return poop.Chain(err)
	}
	zr, err := zip.NewReader(r, st.Size())
	if err != nil {
		return poop.Chain(err)
	}

	for _, f := range zr.File {
		name := filepath.FromSlash(f.Name)
		if name == "" || name == "." {
			continue
		}
		if filepath.IsAbs(name) {
			return poop.Newf("absolute path in archive: %s", f.Name)
		}
		path, err := safeJoin(destDir, name)
		if err != nil {
			return poop.Chain(err)
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(path, f.Mode().Perm()); err != nil {
				return poop.Chain(err)
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return poop.Chain(err)
		}
		rc, err := f.Open()
		if err != nil {
			return poop.Chain(err)
		}
		mode := f.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			_ = rc.Close()
			return poop.Chain(err)
		}
		if _, err := io.Copy(out, rc); err != nil {
			_ = out.Close()
			_ = rc.Close()
			return poop.Chain(err)
		}
		if err := out.Close(); err != nil {
			_ = rc.Close()
			return poop.Chain(err)
		}
		if err := rc.Close(); err != nil {
			return poop.Chain(err)
		}
	}
	return nil
}

func safeJoin(dest, name string) (string, error) {
	if strings.Contains(name, "..") {
		return "", poop.Newf("illegal path in archive: %s", name)
	}
	full := filepath.Join(dest, name)
	fullAbs, err := filepath.Abs(full)
	if err != nil {
		return "", poop.Chain(err)
	}
	destAbs, err := filepath.Abs(dest)
	if err != nil {
		return "", poop.Chain(err)
	}
	sep := string(filepath.Separator)
	if fullAbs != destAbs && !strings.HasPrefix(fullAbs, destAbs+sep) {
		return "", poop.Newf("path escapes dest: %s", name)
	}
	return fullAbs, nil
}
