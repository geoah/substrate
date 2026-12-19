package sandbox

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestWorkerTLSRelay(t *testing.T) {
	t.Setenv("SUBSTRATE_WORKER_EGRESS_DENY", "0.0.0.0/0,::/0")
	dir, err := os.MkdirTemp("/tmp", "relay-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "service.sock")
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.TLS.ServerName != "example.com" || r.Host != "example.com" {
			t.Errorf("wrong TLS peer or host")
		}
		_, _ = io.WriteString(w, "ready")
	}))
	_ = server.Listener.Close()
	server.Listener, err = net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server.StartTLS()
	defer server.Close()
	var dials atomic.Int32
	policy := Policy{Worker: true, Network: true, NotifyConnect: true, Hosts: []string{"example.com", "other.example.com"}, Route: WorkerRoute{TLSHost: "example.com", Socket: socket}}
	proxy, err := newProxyWithRelay(nil, policy, func(ctx context.Context, network, address string) (net.Conn, error) {
		if network != "unix" || address != socket {
			t.Error("relay attempted a network dial")
			return nil, net.ErrClosed
		}
		dials.Add(1)
		return (&net.Dialer{}).DialContext(ctx, network, address)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	tr := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: proxy.listener.Addr().String()}), TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, DisableKeepAlives: true}
	client := &http.Client{Transport: tr, Timeout: 3 * time.Second}
	for _, target := range []string{"https://other.example.com", "https://example.com:8443", "http://example.com:443", "https://example.com"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			if target == "https://example.com" {
				t.Fatal(err)
			}
			continue
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if target == "https://example.com" {
			if err != nil || resp.StatusCode != http.StatusOK || string(body) != "ready" {
				t.Fatal(target, resp.StatusCode, err)
			}
		} else if resp.StatusCode != http.StatusForbidden {
			t.Fatal(target, resp.StatusCode, err)
		}
	}
	if dials.Load() != 1 {
		t.Fatalf("expected one TLS relay dial, got %d", dials.Load())
	}
}
