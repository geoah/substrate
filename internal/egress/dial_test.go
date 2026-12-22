package egress

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestGuard(t *testing.T) {
	allow := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	cases := []struct {
		name    string
		address string
		allow   []netip.Prefix
		blocked bool
	}{
		{"loopback refused", "127.0.0.1:443", nil, true},
		{"rfc1918 refused", "10.1.2.3:443", nil, true},
		{"metadata refused", "169.254.169.254:80", nil, true},
		{"cgnat refused", "100.64.0.1:443", nil, true},
		{"ipv6 loopback refused", "[::1]:443", nil, true},
		{"ipv4-mapped loopback refused", "[::ffff:127.0.0.1]:443", nil, true},
		{"nat64 metadata refused", "[64:ff9b::a9fe:a9fe]:80", nil, true},
		{"zoned nat64 metadata refused", "[64:ff9b::a9fe:a9fe%eth0]:80", nil, true},
		{"public allowed", "1.1.1.1:443", nil, false},
		{"public ipv6 allowed", "[2606:4700:4700::1111]:443", nil, false},
		{"unparseable refused", "not-an-address", nil, true},
		{"allowlisted loopback permitted", "127.0.0.1:11434", allow, false},
		{"allowlist does not widen to other private", "10.1.2.3:443", allow, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := guard(c.address, c.allow)
			if c.blocked && err == nil {
				t.Fatalf("guard(%q) = nil, want an egress-blocked error", c.address)
			}
			if !c.blocked && err != nil {
				t.Fatalf("guard(%q) = %v, want nil", c.address, err)
			}
			if c.blocked && err != nil && !strings.Contains(err.Error(), "egress blocked") {
				t.Fatalf("guard(%q) error = %q, want it to name egress blocked", c.address, err)
			}
		})
	}
}

// The server's dial gate and a function body's connect gate read two
// variables, so a refusal names its gate and the variable that would admit the
// address, written as the value to set. An IPv4-mapped dial names the IPv4
// address, which is the form the allowlist matches.
func TestGuardNamesTheGateAndItsVariable(t *testing.T) {
	const want = "egress blocked by the server's dial gate: 10.0.0.7:4000; allow it with SUBSTRATE_EGRESS_ALLOW=10.0.0.7"
	for _, address := range []string{"10.0.0.7:4000", "[::ffff:10.0.0.7]:4000"} {
		err := guard(address, nil)
		var blocked *BlockedError
		if !errors.As(err, &blocked) {
			t.Fatalf("guard(%q) = %v, want a *BlockedError", address, err)
		}
		if blocked.Var != "SUBSTRATE_EGRESS_ALLOW" {
			t.Fatalf("guard(%q) names variable %q, want SUBSTRATE_EGRESS_ALLOW", address, blocked.Var)
		}
		if got := err.Error(); got != want {
			t.Fatalf("guard(%q) error = %q, want %q", address, got, want)
		}
	}
}

func TestParseAllow(t *testing.T) {
	got, dropped := ParseAllow(" 127.0.0.0/8 , 10.0.0.5 , , garbage , ::1 , 10.0.0.300 ")
	want := map[string]bool{
		"127.0.0.0/8": true,
		"10.0.0.5/32": true,
		"::1/128":     true,
	}
	if len(got) != len(want) {
		t.Fatalf("ParseAllow returned %d prefixes (%v), want %d", len(got), got, len(want))
	}
	for _, p := range got {
		if !want[p.String()] {
			t.Fatalf("ParseAllow returned unexpected prefix %s", p)
		}
	}
	// What it drops is named, trimmed, in order, and an empty token between
	// two commas is not a typo.
	if strings.Join(dropped, "|") != "garbage|10.0.0.300" {
		t.Fatalf("ParseAllow dropped %q, want [garbage 10.0.0.300]", dropped)
	}
	if prefixes, dropped := ParseAllow(""); prefixes != nil || dropped != nil {
		t.Fatal("ParseAllow(\"\") must be nil: no allowlist means block every private range")
	}
}

// A client built on the default transport (no allowlist) refuses a connection to
// a loopback server at DIAL time, and the same transport with the loopback range
// allowlisted lets it through. httptest binds 127.0.0.1, so this exercises the
// Control hook against the exact range #241's escape opens.
func TestTransportGatesLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	blocked := &http.Client{Transport: newTransport(nil)}
	if resp, err := blocked.Get(srv.URL); err == nil {
		_ = resp.Body.Close()
		t.Fatal("a loopback dial returned no error: the gate did not fire")
	} else if !strings.Contains(err.Error(), "egress blocked") {
		t.Fatalf("loopback dial error = %v, want it to name egress blocked", err)
	} else if !strings.Contains(err.Error(), "SUBSTRATE_EGRESS_ALLOW=127.0.0.1") {
		t.Fatalf("loopback dial error = %v, want it to name SUBSTRATE_EGRESS_ALLOW=127.0.0.1", err)
	} else {
		// The client wraps the refusal in a *url.Error around a *net.OpError;
		// a caller still reaches the typed refusal through both.
		var refusal *BlockedError
		if !errors.As(err, &refusal) || refusal.Gate != dialGate {
			t.Fatalf("loopback dial error = %v (%T), want a *BlockedError from the dial gate", err, err)
		}
	}

	allowed := &http.Client{Transport: newTransport([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")})}
	resp, err := allowed.Get(srv.URL)
	if err != nil {
		t.Fatalf("an allowlisted loopback dial was refused: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusNoContent)
	}
}

// A name resolves again at every dial, so plain HTTP is held to the
// allowlist on the address it lands on, public or private.
func TestGuardPlainReachesOnlyTheAllowlist(t *testing.T) {
	t.Parallel()
	allow, _ := ParseAllow("10.0.0.0/8,2606:4700::/32")
	for address, ok := range map[string]bool{
		"10.0.0.7:8080":             true,
		"[::ffff:10.0.0.7]:8080":    true,
		"[2606:4700::1111]:80":      true,
		"192.168.1.4:8080":          false,
		"127.0.0.1:8080":            false,
		"93.184.216.34:80":          false,
		"[2001:4860:4860::8888]:80": false,
	} {
		if err := guardPlain(address, allow); (err == nil) != ok {
			t.Errorf("guardPlain(%s) = %v, want allowed %v", address, err, ok)
		}
	}
	if guardPlain("93.184.216.34:80", nil) == nil {
		t.Error("plain HTTP reached a public address with no allowlist")
	}
}

func TestDirectTransportHoldsPlainHTTPToTheAllowlist(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer srv.Close()
	for raw, ok := range map[string]bool{"127.0.0.0/8": true, "10.0.0.0/8": false, "": false} {
		allow, _ := ParseAllow(raw)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := newDirectTransport(allow).RoundTrip(req)
		if err == nil {
			_ = res.Body.Close()
		}
		if (err == nil) != ok {
			t.Errorf("allowlist %q: %v, want reached %v", raw, err, ok)
		}
	}
}
