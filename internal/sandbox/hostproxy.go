package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/geoah/substrate/internal/egress"
)

// hostProxy is a per-body HTTP proxy. The kernel gate admits only this
// listener; resolution happens here, after the requested name is checked.
// A raw address, alternate name, redirect or changed DNS answer cannot widen
// the declared hosts. CONNECT carries arbitrary TCP protocols.
type hostProxy struct {
	mu        sync.Mutex
	tunnels   map[net.Conn]bool
	closed    bool
	cancel    context.CancelFunc
	server    *http.Server
	listener  net.Listener
	transport *http.Transport
}

func declaredHost(host string, patterns []string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if !isValidDNSHost(host) {
		return false
	}
	for _, pattern := range patterns {
		pattern = strings.ToLower(strings.TrimSuffix(pattern, "."))
		if suffix, wild := strings.CutPrefix(pattern, "*."); wild {
			if isValidDNSHost(suffix) && strings.HasSuffix(host, "."+suffix) {
				return true
			}
			continue
		}
		if host == pattern {
			return true
		}
	}
	return false
}

func isValidDNSHost(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	if strings.ContainsRune(host, '%') {
		return false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	if net.ParseIP(host) != nil {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if !isDNSLabel(label) {
			return false
		}
	}
	return !isAllDigits(labels[len(labels)-1])
}

func isDNSLabel(s string) bool {
	if len(s) == 0 || len(s) > 63 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlphaNum && (c != '-' || i == 0 || i == len(s)-1) {
			return false
		}
	}
	return true
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// errConfinedLookup is the confined proxy resolver's answer to every name
// server it would ask.
var errConfinedLookup = errors.New("egress is confined: the proxy resolves a name from the hosts file alone and asks no name server")

// newHostProxy starts the proxy for one outside body declaring hosts. only is
// the policy's EgressOnly: when set, the proxy dials no address outside it,
// whatever the host checks and the allowlist say, and resolves a declared name
// from the hosts file alone. The dialer resolves before its Control check
// runs, so without that a declared name would reach the system resolver, and
// through it the network, even though the dial is then refused.
func newHostProxy(hosts []string, only ...netip.Prefix) (*hostProxy, error) {
	return newHostProxyAsking(nil, hosts, only...)
}

// newHostProxyAsking is newHostProxy whose dialer asks system for a name
// where it asks the process's resolver (nil is net.DefaultResolver). A test
// stands its own in through it rather than swap net.DefaultResolver, which a
// dial another test left running may still be reading.
func newHostProxyAsking(system *net.Resolver, hosts []string, only ...netip.Prefix) (*hostProxy, error) {
	return newPolicyProxy(system, Policy{Hosts: hosts, EgressOnly: only})
}

func newPolicyProxy(system *net.Resolver, policy Policy) (*hostProxy, error) {
	return newProxyWithRelay(system, policy, (&net.Dialer{Timeout: 30 * time.Second}).DialContext)
}

func newProxyWithRelay(system *net.Resolver, policy Policy, relay func(context.Context, string, string) (net.Conn, error)) (*hostProxy, error) {
	if policy.Route != (WorkerRoute{}) {
		if !policy.Worker || !policy.Network || !policy.NotifyConnect || policy.Provision || len(policy.EgressOnly) != 0 {
			return nil, errors.New("worker routes require a confined network body")
		}
		if host := policy.Route.TLSHost; host != "" && (policy.Route.Alias != "" || policy.Route.Socket == "" || policy.Route.PublicWeb || policy.Beeper ||
			!workerDestination(host, "443", policy.Hosts)) {
			return nil, errors.New("invalid worker TLS relay")
		}
		if policy.Route.Alias != "" {
			return newWorkerRelay(policy, relay)
		}
	}
	hosts, only := policy.Hosts, policy.EgressOnly
	var allow, deny []netip.Prefix
	if policy.Worker {
		var err error
		if deny, err = WorkerEgressDeny(); err != nil {
			return nil, err
		}
		if system == nil {
			// Use the DNS resolver directly. A libc resolver can accept
			// legacy numeric forms that look like DNS names to net.ParseIP.
			system = &net.Resolver{PreferGo: true}
		}
	} else {
		allow, _ = egress.ParseAllow(os.Getenv(EgressAllowVar))
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Resolver: system, Timeout: 30 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		if policy.Worker && workerBlocked(ap.Addr(), deny) {
			return errors.New("worker cannot reach a protected address")
		}
		if len(only) > 0 {
			if !egressConfinedTo(only, ap.Addr().Unmap()) {
				return fmt.Errorf("outside code cannot reach %s: egress is confined", address)
			}
			return nil
		}
		for _, p := range allow {
			if p.Contains(ap.Addr().Unmap()) {
				return nil
			}
		}
		if egress.Blocked(ap.Addr()) {
			return fmt.Errorf("outside code cannot reach deployment address %s", address)
		}
		return nil
	}}
	if len(only) > 0 {
		// The Go resolver reads the hosts file, then dials a name server for
		// the rest through Dial, which refuses them all.
		dialer.Resolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
			return nil, errConfinedLookup
		}}
	}
	declared := func(host, port string) bool {
		if policy.Route.TLSHost != "" {
			return host == policy.Route.TLSHost && port == "443"
		}
		if policy.Beeper {
			return policy.beeperDestination(host, port)
		}
		if policy.Worker {
			if policy.Route.PublicWeb {
				name := strings.TrimSuffix(host, ".")
				return (port == "80" || port == "443") && strings.Contains(name, ".") && isValidDNSHost(name)
			}
			return workerDestination(host, port, hosts)
		}
		return declaredHost(host, hosts)
	}
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil || !declared(host, port) {
			return nil, fmt.Errorf("outside code has not declared host %q", host)
		}
		if policy.Route.TLSHost != "" {
			// A dedicated gateway terminates TLS for just this service.
			// The client verifies its certificate through the tunnel.
			conn, err := relay(ctx, "unix", policy.Route.Socket)
			if err != nil {
				return nil, errors.New("worker TLS relay unavailable")
			}
			return conn, nil
		}
		if policy.Beeper {
			// The deployment mounts this repository's Desktop relay. A
			// missing relay must never cause a TCP or DNS fallback.
			conn, err := relay(ctx, "unix", "/run/beeper/desktop.sock")
			if err != nil {
				return nil, errors.New("worker cannot reach its Beeper Desktop relay")
			}
			return conn, nil
		}
		if policy.Worker {
			// A search suffix could send a public-looking name to an
			// internal alias before the resolver tries its absolute form.
			host = strings.ToLower(strings.TrimSuffix(host, "."))
			if !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") {
				return nil, errors.New("worker cannot reach a protected address")
			}
			address = net.JoinHostPort(host+".", port)
		}
		return dialer.DialContext(ctx, network, address)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = dial
	ctx, cancel := context.WithCancel(context.Background())
	p := &hostProxy{listener: ln, transport: transport, tunnels: map[net.Conn]bool{}, cancel: cancel}
	p.server = &http.Server{ReadHeaderTimeout: 10 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if policy.Beeper && !policy.beeperRequest(r) {
			http.Error(w, "Beeper relay requires a Desktop API request", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodConnect {
			target, err := dial(r.Context(), "tcp", r.Host)
			if err != nil {
				http.Error(w, err.Error(), http.StatusForbidden)
				return
			}
			defer target.Close()
			client, buffered, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			defer client.Close()
			p.mu.Lock()
			if p.closed {
				p.mu.Unlock()
				return
			}
			p.tunnels[client] = true
			p.tunnels[target] = true
			p.mu.Unlock()
			defer func() { p.mu.Lock(); delete(p.tunnels, client); delete(p.tunnels, target); p.mu.Unlock() }()
			_ = client.SetDeadline(time.Now().Add(5 * time.Minute))
			_ = target.SetDeadline(time.Now().Add(5 * time.Minute))
			if _, err = buffered.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
				return
			}
			if err = buffered.Flush(); err != nil {
				return
			}
			done := make(chan struct{})
			go func() { _, _ = io.Copy(target, buffered); _ = target.Close(); close(done) }()
			_, _ = io.Copy(client, target)
			_ = client.Close()
			_ = target.Close()
			<-done
			return
		}
		port := r.URL.Port()
		if port == "" {
			port = "80"
		}
		if policy.Route.TLSHost != "" || r.URL.Scheme != "http" || !declared(r.URL.Hostname(), port) || r.Host != r.URL.Host {
			http.Error(w, "outside code requested an undeclared host", http.StatusForbidden)
			return
		}
		req := r.Clone(r.Context())
		req.RequestURI = ""
		req.Header.Del("Proxy-Authorization")
		req.Header.Del("Proxy-Connection")
		response, err := transport.RoundTrip(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		defer response.Body.Close()
		for key, values := range response.Header {
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}
		w.WriteHeader(response.StatusCode)
		_, _ = io.Copy(w, response.Body)
	})}
	go func() { _ = p.server.Serve(ln) }()
	return p, nil
}

func (p *hostProxy) Close() error {
	p.cancel()
	p.mu.Lock()
	p.closed = true
	for conn := range p.tunnels {
		_ = conn.Close()
	}
	p.mu.Unlock()
	p.transport.CloseIdleConnections()
	return p.server.Close()
}

// egressConfinedTo reports whether addr lies in one of a confined egress's
// prefixes.
func egressConfinedTo(only []netip.Prefix, addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	for _, p := range only {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}
