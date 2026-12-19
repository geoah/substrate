package sandbox

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"strings"
	"time"
)

// WorkerRoute is selected by the supervisor for one installation. A
// private alias names a dedicated Unix gateway and never becomes a dial
// address. PublicWeb is a separate grant for public DNS names.
type WorkerRoute struct {
	Alias, Socket, TLSHost string
	PublicWeb              bool
}

func newWorkerRelay(p Policy, dial func(context.Context, string, string) (net.Conn, error)) (*hostProxy, error) {
	alias := p.Route.Alias
	if p.Route.Socket == "" || p.Route.PublicWeb || (p.Beeper && !strings.HasSuffix(alias, ":23373")) {
		return nil, errors.New("invalid worker relay")
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dial(ctx, "unix", p.Route.Socket)
		},
		ResponseHeaderTimeout: 30 * time.Second,
	}
	proxy := &httputil.ReverseProxy{
		Transport: tr,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host, r.Out.Host = "http", alias, alias
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "worker relay unavailable", http.StatusBadGateway)
		},
	}
	srv := &http.Server{
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// urllib uses absolute form. Direct HTTP and WebSocket clients
			// use origin form. Neither may choose an upstream or tunnel.
			upgrade := r.Header.Get("Upgrade")
			if r.Host != alias || (r.URL.Host != "" && r.URL.Host != alias) ||
				(r.URL.Scheme != "" && r.URL.Scheme != "http") || r.URL.User != nil || r.URL.Opaque != "" ||
				!strings.HasPrefix(r.URL.Path, "/") || strings.HasPrefix(r.URL.Path, "//") ||
				(r.Method != http.MethodGet && r.Method != http.MethodPost) ||
				(upgrade != "" && (r.Method != http.MethodGet || !strings.EqualFold(upgrade, "websocket"))) ||
				(p.Beeper && !p.beeperRequest(r)) {
				http.Error(w, "worker relay refused request", http.StatusForbidden)
				return
			}
			proxy.ServeHTTP(w, r)
		}),
	}
	go func() { _ = srv.Serve(ln) }()
	return &hostProxy{listener: ln, server: srv, transport: tr, cancel: cancel}, nil
}
