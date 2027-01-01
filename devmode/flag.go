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

type AssetOptions struct {
	viteOpts []ViteOption
	to       io.Writer
}

type AssetOption func(*AssetOptions)

func NoBanner() AssetOption {
	return func(o *AssetOptions) {
		o.to = io.Discard
	}
}

func WithBannerWriter(w io.Writer) AssetOption {
	return func(o *AssetOptions) {
		o.to = w
	}
}

func WithViteOptions(opts ...ViteOption) AssetOption {
	return func(o *AssetOptions) {
		o.viteOpts = append(o.viteOpts, opts...)
	}
}

type AssetsBuilder struct {
	fns []func() (http.Handler, error)
}

func (b *AssetsBuilder) OrElse(fn func() (http.Handler, error)) *AssetsBuilder {
	b.fns = append(b.fns, fn)
	return b
}

func (b *AssetsBuilder) Build() (http.Handler, error) {
	for _, fn := range b.fns {
		h, err := fn()
		if err != nil {
			return nil, poop.Chain(err)
		} else if h != nil {
			return h, nil
		}
	}
	return nil, poop.New("no handler found")
}

func (f *Flag) GetAssets(
	ctx context.Context,
	addr string,
	opts ...AssetOption,
) *AssetsBuilder {
	if !f.IsEnabled() {
		return &AssetsBuilder{}
	}

	o := AssetOptions{to: os.Stdout}
	for _, opt := range opts {
		opt(&o)
	}

	fn := func() (http.Handler, error) {
		handler, err := AssetsFromVite(ctx, f, o.viteOpts...)
		if err != nil {
			return nil, poop.Chain(err)
		}

		if err := f.ShowBannerWhenReady(ctx, o.to, addr); err != nil {
			return nil, poop.Chain(err)
		}

		return handler, nil
	}

	return &AssetsBuilder{
		fns: []func() (http.Handler, error){fn},
	}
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

	res, err := http.DefaultClient.Do(req) //nolint:bodyclose // The deferred fn.WithCare calls res.Body.Close.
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
