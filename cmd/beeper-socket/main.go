// Command beeper-socket turns Beeper Client API notifications into hints for
// the Beeper provider. The provider reads the current state with its own token.
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

type bridge struct {
	base, token, hook, key string
	client                 *http.Client
	connected              atomic.Bool
	lastScan               atomic.Int64
	lastPost               atomic.Int64
	reconcile              chan struct{}
	live                   chan hint
	repair                 chan hint
}

func newBridge(base, token, hook string) (*bridge, error) {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" || !privateHost(u.Hostname()) || strings.TrimSpace(token) == "" {
		return nil, errors.New("set BEEPER_API_BASE to a private HTTP origin and supply BEEPER_ACCESS_TOKEN")
	}
	target, err := url.Parse(hook)
	if err != nil || target.Hostname() == "" || target.User != nil || target.RawQuery != "" || target.Fragment != "" ||
		(target.Scheme != "https" && (target.Scheme != "http" || !(privateHost(target.Hostname()) || strings.HasSuffix(target.Hostname(), ".svc.cluster.local")))) ||
		!regexp.MustCompile(`^/webhooks/[^/]+/[^/]+(/[A-Za-z0-9_-]{16,128})?$`).MatchString(target.Path) {
		return nil, errors.New("set SUBSTRATE_WEBHOOK_URL to a webhook (HTTPS or a private origin)")
	}
	// Never send to an open webhook. Operators can provision an independent
	// random key, or derive a key scoped to this exact destination.
	var key string
	if strings.Count(target.Path, "/") == 3 {
		mac := hmac.New(sha256.New, []byte(token))
		mac.Write([]byte("substrate-beeper-v1:" + hook))
		key = hex.EncodeToString(mac.Sum(nil))
	} else {
		i := strings.LastIndex(hook, "/")
		hook, key = hook[:i], hook[i+1:]
	}
	return &bridge{
		base: strings.TrimRight(base, "/"), token: token, hook: hook, key: key,
		client: &http.Client{
			Timeout: 10 * time.Second, Transport: &http.Transport{DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext, IdleConnTimeout: time.Minute},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		reconcile: make(chan struct{}, 1), live: make(chan hint, 256), repair: make(chan hint, 1),
	}, nil
}

func privateHost(host string) bool {
	ip, _ := netip.ParseAddr(host)
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".ts.net") ||
		ip.IsLoopback() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip)
}

func (b *bridge) health(w http.ResponseWriter, _ *http.Request) {
	if !b.connected.Load() || time.Since(time.Unix(b.lastScan.Load(), 0)) > 2*scanInterval ||
		time.Since(time.Unix(b.lastPost.Load(), 0)) > 2*scanInterval {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	b, err := newBridge(os.Getenv("BEEPER_API_BASE"), os.Getenv("BEEPER_ACCESS_TOKEN"), os.Getenv("SUBSTRATE_WEBHOOK_URL"))
	if err != nil {
		slog.Error("invalid configuration", "reason", err)
		os.Exit(1)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", b.health)
	server := &http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("health listener failed")
			cancel()
		}
	}()
	go b.watch(ctx)
	go b.scan(ctx)
	b.deliver(ctx)
	_ = server.Close()
}
