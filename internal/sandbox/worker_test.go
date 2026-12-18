package sandbox

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os/exec"
	"strings"
	"testing"
)

func TestWorkerEgressExclusions(t *testing.T) {
	t.Setenv("SUBSTRATE_WORKER_EGRESS_DENY", "8.8.8.0/24, ::ffff:8.8.4.0/120, 2606:4700:4700::1111")
	deny, err := WorkerEgressDeny()
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{
		"127.0.0.1", "10.0.0.1", "100.64.1.1", "192.168.0.1", "172.20.1.1",
		"::1", "fd00::123", "::ffff:10.0.0.1", "169.254.169.254", "168.63.129.16",
		"8.8.8.8", "8.8.4.4", "::ffff:8.8.8.8", "64:ff9b::808:808", "2002:0808:0808::",
		"2606:4700:4700::1111", "198.18.0.3", "240.0.0.1",
	} {
		if !workerBlocked(netip.MustParseAddr(host), deny) {
			t.Errorf("worker admitted %s", host)
		}
	}
	for _, host := range []string{"1.1.1.1", "2606:4700:4700::1001"} {
		if workerBlocked(netip.MustParseAddr(host), deny) {
			t.Errorf("worker refused public %s", host)
		}
	}
	t.Setenv("SUBSTRATE_WORKER_EGRESS_DENY", "8.8.8.0/24,broken")
	if _, err := WorkerEgressDeny(); err == nil {
		t.Fatal("malformed denial ignored")
	}
}

func TestWorkerProxyChecksDeclaredPort(t *testing.T) {
	hosts := []string{"pypi.org:443", "files.pythonhosted.org:443", "*.foo.example.com", "127.0.0.1"}
	for _, tc := range []struct {
		host, port string
		want       bool
	}{
		{"pypi.org", "443", true},
		{"files.pythonhosted.org.", "443", true},
		{"pypi.org", "80", false},
		{"pypi.org", "5432", false},
		{"foo.example.com", "80", false},
		{"api.foo.example.com", "8080", true},
		{"api.foo.example.com", "ssh", false},
		{"api.foo.example.com", "65536", false},
		{"127.0.0.1", "443", false},
	} {
		if got := workerDestination(tc.host, tc.port, hosts); got != tc.want {
			t.Errorf("%s:%s = %t, want %t", tc.host, tc.port, got, tc.want)
		}
	}
}

func TestWorkerProxyIgnoresPrivateEgressExceptions(t *testing.T) {
	t.Setenv(EgressAllowVar, "127.0.0.0/8,::1")
	t.Setenv("SUBSTRATE_WORKER_EGRESS_DENY", "")
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("worker reached a protected service")
	}))
	defer target.Close()
	p, err := newPolicyProxy(nil, Policy{Worker: true, Hosts: []string{"localhost"}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	u := &url.URL{Scheme: "http", Host: p.listener.Addr().String()}
	transport := &http.Transport{Proxy: http.ProxyURL(u)}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}
	address := strings.Replace(target.URL, "127.0.0.1", "localhost", 1)
	response, err := client.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "protected address") {
		t.Errorf("worker proxy returned %d %q", response.StatusCode, body)
	}
	if response, err := client.Get(strings.Replace(address, "http:", "https:", 1)); err == nil {
		response.Body.Close()
		t.Fatal("worker reached loopback over CONNECT")
	}
}

func TestWorkerPolicyRequiresEnforcementAndProxy(t *testing.T) {
	for _, mode := range []Mode{ModeOff, ModeBestEffort} {
		if err := New(mode).Wrap(exec.Command("true"), Policy{Worker: true}); err == nil {
			t.Errorf("started worker body in %s mode", mode)
		}
	}
	c := New(ModeEnforce)
	for _, p := range []Policy{
		{Worker: true, Network: true, Hosts: []string{"example.com"}},
		{Worker: true, Network: true, NotifyConnect: true},
	} {
		if err := c.Wrap(exec.Command("true"), p); err == nil {
			t.Error("accepted a worker network grant without its gate or destinations")
		}
	}
}
