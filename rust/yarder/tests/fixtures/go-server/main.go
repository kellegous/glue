// A real Connect Go handler used by the Rust interoperability test.
package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"time"

	"connectrpc.com/connect"
	"go.uber.org/zap/zapcore"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/kellegous/glue/logging/yarder"
	"github.com/kellegous/glue/logging/yarder/yarder_connect"
)

type service struct {
	mu sync.Mutex
}

func newTLSServer(handler http.Handler) (*httptest.Server, []byte, error) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	ca := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Yarder interop test CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	leaf := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               pkix.Name{CommonName: "localhost"},
		NotBefore:             ca.NotBefore,
		NotAfter:              ca.NotAfter,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
		DNSNames:              []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, ca, &key.PublicKey, caKey)
	if err != nil {
		return nil, nil, err
	}
	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{{Certificate: [][]byte{der, caDER}, PrivateKey: key}},
	}
	server.StartTLS()
	return server, caDER, nil
}

func (s *service) Log(ctx context.Context, req *connect.Request[yarder.LogReq]) (*connect.Response[emptypb.Empty], error) {
	s.mu.Lock()
	err := json.NewEncoder(os.Stdout).Encode(map[string]any{
		"app":          req.Msg.App,
		"writer_key":   req.Msg.WriterKey,
		"writer_seq":   req.Msg.WriterSeq,
		"data":         req.Msg.Data,
		"content_type": req.Header().Get("Content-Type"),
	})
	s.mu.Unlock()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	// Match Squelch's Store.Append JSON contract, not just the protobuf wire
	// format. In particular, tracing's unmodified "timestamp" is insufficient.
	var entry struct {
		Time  *time.Time    `json:"ts"`
		Level zapcore.Level `json:"level"`
	}
	if err := json.Unmarshal(req.Msg.Data, &entry); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if entry.Time == nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("log entry is missing time"))
	}
	switch req.Msg.App {
	case "unavailable":
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("try later"))
	case "slow":
		<-ctx.Done()
		return nil, connect.NewError(connect.CodeDeadlineExceeded, ctx.Err())
	}
	return connect.NewResponse(&emptypb.Empty{}), nil
}

func main() {
	useTLS := flag.Bool("tls", false, "serve HTTPS")
	flag.Parse()
	path, handler := yarder_connect.NewYarderHandler(&service{})
	mux := http.NewServeMux()
	// Require a path prefix to catch clients that discard it when joining RPC paths.
	mux.Handle("/logs"+path, http.StripPrefix("/logs", handler))
	var server *httptest.Server
	var caDER []byte
	if *useTLS {
		var err error
		server, caDER, err = newTLSServer(mux)
		if err != nil {
			panic(err)
		}
	} else {
		server = httptest.NewServer(mux)
	}
	defer server.Close()
	info := map[string]any{"url": server.URL + "/logs"}
	if *useTLS {
		info["certificate"] = caDER
	}
	if err := json.NewEncoder(os.Stdout).Encode(info); err != nil {
		panic(err)
	}
	// The Rust test owns the process lifetime; EOF also terminates manual runs.
	_, _ = io.Copy(io.Discard, os.Stdin)
}
