package devmode

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/fatih/color"

	"github.com/kellegous/poop"

	"github.com/kellegous/glue/fn"
)

// Flag provides a flag to configure the devmode where the application
// assets are proxied to a vite server.
type Flag struct {
	Root string
	Port int
}

func (f *Flag) viteURL() *url.URL {
	return &url.URL{
		Scheme: "http",
		Host:   fmt.Sprintf("localhost:%d", f.Port),
		Path:   "/",
	}
}

func toAppURL(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", err
	}

	if host == "" {
		host = "localhost"
	}

	return fmt.Sprintf("http://%s:%s/", host, port), nil
}

type Option[T any] struct {
	v     T
	valid bool
}

func (o *Option[T]) GetOr(defaultValue T) T {
	if o.valid {
		return o.v
	}
	return defaultValue
}

func (o *Option[T]) GetOrElse(fn func() (T, error)) (T, error) {
	if o.valid {
		return o.v, nil
	}
	return fn()
}

func someOf[T any](v T) Option[T] {
	return Option[T]{v: v, valid: true}
}

func noneOf[T any]() Option[T] {
	return Option[T]{valid: false}
}

type StartOptions struct {
	viteOpts []ViteOption
	to       io.Writer
}

type StartOption func(*StartOptions)

func NoBanner() StartOption {
	return func(o *StartOptions) {
		o.to = io.Discard
	}
}

func WithBannerWriter(w io.Writer) StartOption {
	return func(o *StartOptions) {
		o.to = w
	}
}

func WithViteOptions(opts ...ViteOption) StartOption {
	return func(o *StartOptions) {
		o.viteOpts = append(o.viteOpts, opts...)
	}
}

func (f *Flag) MaybeStart(
	ctx context.Context,
	addr string,
	opts ...StartOption,
) (Option[http.Handler], error) {
	if !f.IsEnabled() {
		return noneOf[http.Handler](), nil
	}

	o := StartOptions{to: os.Stdout}
	for _, opt := range opts {
		opt(&o)
	}

	handler, err := AssetsFromVite(ctx, f, o.viteOpts...)
	if err != nil {
		return noneOf[http.Handler](), poop.Chain(err)
	}

	if err := f.ShowBannerWhenReady(ctx, o.to, addr); err != nil {
		return noneOf[http.Handler](), poop.Chain(err)
	}

	return someOf(handler), nil
}

// PrintBanner prints the devmode banner to the writer.
func (f *Flag) PrintBanner(
	w io.Writer,
	appAddr string,
	opts ...BannerOption,
) error {
	options := defaultOptions()
	for _, opt := range opts {
		opt(&options)
	}

	cyan := color.New(color.FgCyan).SprintFunc()

	appURL, err := toAppURL(appAddr)
	if err != nil {
		return err
	}

	fonts, err := BannerFonts()
	if err != nil {
		return err
	}

	if err := renderBanner(w, options.chooser(fonts), "devmode"); err != nil {
		return err
	}

	if _, err := fmt.Fprintf(w, "App:    %s\n", cyan(appURL)); err != nil {
		return err
	}

	if _, err := fmt.Fprintf(w, "Vite:   %s\n", cyan(f.viteURL().String())); err != nil {
		return err
	}

	return nil
}

func isAlive(ctx context.Context, url string) (_ bool, err error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodHead,
		url,
		nil,
	)
	if err != nil {
		return false, err
	}

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, nil
	}
	defer fn.WithCare(res.Body.Close, &err)

	return res.StatusCode == http.StatusOK, nil
}

// WaitForReady waits for the vite server to be ready.
func (f *Flag) WaitForReady(ctx context.Context) error {
	url := f.viteURL().String()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}

		if alive, err := isAlive(ctx, url); err != nil {
			return err
		} else if alive {
			return nil
		}
	}
}

// ShowBannerWhenReady waits for the vite server to be ready and then prints the banner.
// If devmode is not enabled, this is a no-op.
func (f *Flag) ShowBannerWhenReady(
	ctx context.Context,
	w io.Writer,
	appAddr string,
	opts ...BannerOption,
) error {
	if !f.IsEnabled() {
		return nil
	}

	if err := f.WaitForReady(ctx); err != nil {
		return err
	}

	return f.PrintBanner(w, appAddr, opts...)
}

// IsEnabled returns true if the flag is enabled.
func (f *Flag) IsEnabled() bool {
	return f.Port > 0 && f.Root != ""
}

func (f *Flag) Set(v string) error {
	root, ps, ok := strings.Cut(v, ":")
	if !ok {
		root = "."
		ps = v
	}
	port, err := strconv.Atoi(ps)
	if err != nil {
		return err
	}
	f.Port = port
	f.Root = root
	return nil
}

func (f *Flag) String() string {
	return fmt.Sprintf("%s:%d", f.Root, f.Port)
}

func (f *Flag) Type() string {
	return "root:port"
}
