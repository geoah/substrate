package sandbox

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestOutsideHostPatterns(t *testing.T) {
	patterns := []string{"api.example.com", "*.cdn.example.com", "localhost", "unmapped.invalid."}
	for _, tc := range []struct {
		host string
		want bool
	}{
		{"api.example.com", true},
		{"a.cdn.example.com", true},
		{"a.b.cdn.example.com", true},
		{"cdn.example.com", false},
		{"notexample.com", false},
		{"other.example.com", false},
		{"127.0.0.1", false},
		{"API.EXAMPLE.COM.", true},
		{"localhost", true},
		{"unmapped.invalid.", true},
		// Zoned IPv6 literals and non-DNS host forms must never match wildcards.
		{"2001:db8::1%.cdn.example.com", false},
		{"2606:4700:4700::1111%.cdn.example.com", false},
		{"fe80::1%eth0.cdn.example.com", false},
		{"::1%.cdn.example.com", false},
		{".cdn.example.com", false},
		{"a..cdn.example.com", false},
		{"api.example.com..", false},
		{"-a.cdn.example.com", false},
		{"a-.cdn.example.com", false},
		{"a%20b.cdn.example.com", false},
		{"[2001:db8::1]", false},
		{"::1", false},
		{"0177.0.0.1", false},
		{"127.1", false},
		{"2130706433", false},
		{"", false},
	} {
		if got := declaredHost(tc.host, patterns); got != tc.want {
			t.Errorf("%q: got %v, want %v", tc.host, got, tc.want)
		}
	}
	for _, badPattern := range []struct {
		host    string
		pattern string
	}{
		{"a.b", "*."},
		{"a", "*"},
		{"a.1", "*.1"},
	} {
		if declaredHost(badPattern.host, []string{badPattern.pattern}) {
			t.Errorf("invalid wildcard pattern %q matched %q", badPattern.pattern, badPattern.host)
		}
	}
}

func TestHostProxyRejectsZonedIPv6LiteralsAgainstWildcards(t *testing.T) {
	var asked atomic.Int32
	system := &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		asked.Add(1)
		return nil, errors.New("resolver should not be queried")
	}}
	p, err := newHostProxyAsking(system, []string{"*.cdn.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	for _, tc := range []struct {
		rawReq  string
		want403 bool
	}{
		// RFC 6874 percent-encoded zone identifiers reach our handler and must draw 403 Forbidden.
		{
			rawReq:  "CONNECT [2001:db8::1%25.cdn.example.com]:443 HTTP/1.1\r\nHost: [2001:db8::1%25.cdn.example.com]:443\r\n\r\n",
			want403: true,
		},
		{
			rawReq:  "CONNECT [2606:4700:4700::1111%25.cdn.example.com]:443 HTTP/1.1\r\nHost: [2606:4700:4700::1111%25.cdn.example.com]:443\r\n\r\n",
			want403: true,
		},
		{
			rawReq:  "CONNECT [::1%25.cdn.example.com]:443 HTTP/1.1\r\nHost: [::1%25.cdn.example.com]:443\r\n\r\n",
			want403: true,
		},
		{
			rawReq:  "GET http://[2001:db8::1%25.cdn.example.com]/ HTTP/1.1\r\nHost: [2001:db8::1%25.cdn.example.com]\r\nConnection: close\r\n\r\n",
			want403: true,
		},
		// Raw unescaped '%' in authority-form is rejected even earlier (400 or 403).
		{
			rawReq: "CONNECT [2001:db8::1%.cdn.example.com]:443 HTTP/1.1\r\nHost: [2001:db8::1%.cdn.example.com]:443\r\n\r\n",
		},
	} {
		conn, err := net.Dial("tcp", p.listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(conn, tc.rawReq); err != nil {
			_ = conn.Close()
			t.Fatal(err)
		}
		resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
		_ = conn.Close()
		if err != nil {
			t.Fatalf("read response for %q: %v", tc.rawReq, err)
		}
		_ = resp.Body.Close()
		if tc.want403 {
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("request %q answered %d, want 403 Forbidden", tc.rawReq, resp.StatusCode)
			}
		} else if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("request %q answered %d, want 400 or 403", tc.rawReq, resp.StatusCode)
		}
	}
	if n := asked.Load(); n != 0 {
		t.Fatalf("resolver was queried %d times for rejected zoned IPv6 hosts", n)
	}
}

func TestOutsideProxyRefusesUndeclaredHostsAndIPs(t *testing.T) {
	p, err := newHostProxy([]string{"api.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	u, err := url.Parse("http://" + p.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(u)
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	for _, address := range []string{"http://other.example.com/", "http://127.0.0.1/", "https://other.example.com/", "https://127.0.0.1/"} {
		response, err := client.Get(address)
		if err != nil {
			if response != nil {
				response.Body.Close()
			}
			continue
		}
		_, _ = io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if response.StatusCode != http.StatusForbidden {
			t.Fatalf("%s: got %d", address, response.StatusCode)
		}
	}
}

func TestOutsideProxyKeepsHostChecksWhenPrivateAddressesAreAllowed(t *testing.T) {
	t.Setenv(EgressAllowVar, "127.0.0.1,::1")
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "http://other.example.com/", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("permitted"))
	}))
	defer target.Close()
	p, err := newHostProxy([]string{"localhost"})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	proxyURL, err := url.Parse("http://" + p.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxyURL)
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	address := strings.Replace(target.URL, "127.0.0.1", "localhost", 1)
	for _, tc := range []struct {
		url    string
		status int
	}{{address, http.StatusOK}, {target.URL, http.StatusForbidden}, {address + "/redirect", http.StatusForbidden}} {
		response, err := client.Get(tc.url)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != tc.status {
			t.Errorf("%s: %d", tc.url, response.StatusCode)
		}
	}
}

// A confined egress holds an outside body's proxy too: it dials a declared
// host only at an address inside the prefixes, whatever the allowlist says.
func TestOutsideProxyDialsOnlyInsideAConfinedEgress(t *testing.T) {
	t.Setenv(EgressAllowVar, "127.0.0.1,::1")
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("permitted"))
	}))
	defer target.Close()
	address := strings.Replace(target.URL, "127.0.0.1", "localhost", 1)
	for _, tc := range []struct {
		only   string
		status int
	}{{"127.0.0.0/8", http.StatusOK}, {"192.0.2.0/24", http.StatusForbidden}} {
		p, err := newHostProxy([]string{"localhost"}, netip.MustParsePrefix(tc.only))
		if err != nil {
			t.Fatal(err)
		}
		proxyURL, err := url.Parse("http://" + p.listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.Proxy = http.ProxyURL(proxyURL)
		response, err := (&http.Client{Transport: transport}).Get(address)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		transport.CloseIdleConnections()
		p.Close()
		if response.StatusCode != tc.status {
			t.Errorf("confined to %s: %d %s, want %d", tc.only, response.StatusCode, body, tc.status)
		}
		if tc.status == http.StatusForbidden && !strings.Contains(string(body), "egress is confined") {
			t.Errorf("confined to %s: the refusal %q does not say the egress is confined", tc.only, body)
		}
	}
}

// A confined proxy asks no name server for a declared name the hosts file
// does not map: the request fails with the confinement's refusal, and the
// system resolver, stood in for here by one that counts and refuses, is never
// asked, over plain HTTP or through CONNECT. The stand-in also keeps a run
// against a proxy that would ask it from sending a query anywhere. It is the
// proxy's own (newHostProxyAsking): the process's resolver is shared with
// every other test's dials.
func TestAConfinedProxyAsksNoNameServer(t *testing.T) {
	var asked atomic.Int32
	system := &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		asked.Add(1)
		return nil, errors.New("the system resolver was asked")
	}}

	const unmapped = "unmapped.invalid."
	p, err := newHostProxyAsking(system, []string{unmapped}, netip.MustParsePrefix("127.0.0.0/8"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	proxyURL, err := url.Parse("http://" + p.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxyURL)
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}

	response, err := client.Get("http://" + unmapped + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden || !strings.Contains(string(body), errConfinedLookup.Error()) {
		t.Errorf("a declared, unmapped name over HTTP = %d %q, want 403 naming the confined lookup", response.StatusCode, body)
	}
	if response, err := client.Get("https://" + unmapped + "/"); err == nil {
		response.Body.Close()
		t.Errorf("a declared, unmapped name through CONNECT = %d, want the tunnel refused", response.StatusCode)
	}
	if n := asked.Load(); n != 0 {
		t.Fatalf("the system resolver was asked %d times for a confined proxy's name", n)
	}
}
