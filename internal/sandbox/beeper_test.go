package sandbox

import (
	"context"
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

func TestWorkerBeeperRelay(t *testing.T) {
	t.Setenv("SUBSTRATE_WORKER_EGRESS_DENY", "")
	t.Setenv(EgressAllowVar, "127.0.0.0/8,10.0.0.0/8")
	// Keep the socket name within sockaddr_un even on platforms with
	// long default temporary directories.
	dir, err := os.MkdirTemp("/tmp", "beeper-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "desktop.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("missing relay authorization")
		}
		_, _ = io.WriteString(w, r.Method+" "+r.RequestURI)
	})}
	go func() { _ = server.Serve(ln) }()
	defer server.Close()

	var dials atomic.Int32
	relay := func(ctx context.Context, network, address string) (net.Conn, error) {
		dials.Add(1)
		if network != "unix" || address != "/run/beeper/desktop.sock" {
			t.Errorf("unexpected relay dial %s %s", network, address)
		}
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}
	beeper := Policy{Worker: true, Beeper: true, Network: true, NotifyConnect: true, Hosts: []string{"localhost", "127.0.0.1"}}
	ordinary, provisioning, local, nameOnly := beeper, beeper, beeper, beeper
	send := beeper
	send.BeeperSend = true
	ordinary.Beeper = false
	provisioning.Provision = true
	local.Worker = false
	nameOnly.Hosts = []string{"localhost"}
	for _, tc := range []struct {
		policy               Policy
		method, origin, path string
		allowed              bool
	}{
		{beeper, "GET", "localhost:23373", "/v1/accounts/a/contacts/list?limit=100", true},
		{send, "POST", "127.0.0.1:23373", "/v1/chats/%21room%3Aexample.com/messages", true},
		{beeper, "POST", "127.0.0.1:23373", "/v1/chats/id/messages", false},
		{send, "GET", "localhost:23373", "/v1/chats/id/messages", false},
		{ordinary, "GET", "localhost:23373", "/v1/info", false},
		{provisioning, "GET", "localhost:23373", "/v1/info", false},
		{local, "GET", "localhost:23373", "/v1/info", false},
		{nameOnly, "GET", "127.0.0.1:23373", "/v1/info", false},
		{beeper, "GET", "localhost:5432", "/v1/info", false},
		{beeper, "GET", "10.0.0.1:23373", "/v1/info", false},
		{beeper, "GET", "127.0.0.2:23373", "/v1/info", false},
		{beeper, "GET", "localhost:23373", "/v1/chats/%2e%2e/messages", false},
		{beeper, "GET", "localhost:23373", "/v1/assets/private", false},
		{beeper, "POST", "localhost:23373", "/v1/info", false},
	} {
		p, err := newProxyWithRelay(nil, tc.policy, relay)
		if err != nil {
			t.Fatal(err)
		}
		u := &url.URL{Scheme: "http", Host: p.listener.Addr().String()}
		tr := &http.Transport{Proxy: http.ProxyURL(u)}
		client := &http.Client{Transport: tr, Timeout: 3 * time.Second}
		req, err := http.NewRequestWithContext(t.Context(), tc.method, "http://"+tc.origin+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer fixture")
		before := dials.Load()
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		tr.CloseIdleConnections()
		p.Close()
		if tc.allowed {
			if resp.StatusCode != http.StatusOK || string(body) != tc.method+" "+tc.path || dials.Load() != before+1 {
				t.Errorf("relay %s = %d %q", req.URL, resp.StatusCode, body)
			}
		} else if resp.StatusCode != http.StatusForbidden || dials.Load() != before {
			t.Errorf("unexpected access for %+v: %d %q", tc, resp.StatusCode, body)
		}
	}
}

func TestBeeperRelayRejectsTunnelsAndUpgrades(t *testing.T) {
	req := httptest.NewRequest(http.MethodConnect, "localhost:23373", nil)
	if (Policy{Beeper: true}).beeperRequest(req) {
		t.Fatal("accepted tunnel")
	}
	req = httptest.NewRequest(http.MethodGet, "http://localhost:23373/v1/info", nil)
	req.Header.Set("Upgrade", "websocket")
	if (Policy{Beeper: true}).beeperRequest(req) {
		t.Fatal("accepted upgrade")
	}
}
