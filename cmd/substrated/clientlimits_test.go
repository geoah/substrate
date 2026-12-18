package main

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/api"
	"github.com/geoah/substrate/internal/config"
	"github.com/geoah/substrate/internal/peer"
)

func TestClientLimitsAreIndependentOptIns(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/substrate")
	t.Setenv("SUBSTRATE_DATA_ROOT", t.TempDir())
	const (
		trust = "SUBSTRATE_TRUST_FORWARDED_FOR"
		limit = "SUBSTRATE_AUTH_PEER_LIMITS"
	)
	for _, key := range []string{trust, limit} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, proxies string
		forward, pace bool
	}{
		{"defaults", "", false, false},
		{"legacy list", "0.0.0.0/0,::/0", false, false},
		{"transport limits", "192.0.2.7", false, true},
		{"proxy only", "192.0.2.7", true, false},
		{"both", "192.0.2.7", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("SUBSTRATE_TRUSTED_PROXIES", tc.proxies)
			if tc.forward {
				t.Setenv(trust, "true")
			}
			if tc.pace {
				t.Setenv(limit, "true")
			}
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			var logs bytes.Buffer
			var dst api.Config
			if err := configureClientLimits(slog.New(logHandler(&logs, "info", "text")), cfg, &dst); err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = "192.0.2.7:1234"
			r.Header.Set("X-Forwarded-For", "203.0.113.1, 198.51.100.2")
			want := r.RemoteAddr
			if tc.forward {
				want = "198.51.100.2"
			}
			if got := peer.Address(r, dst.TrustedProxies); got != want || dst.AuthPeerLimits != tc.pace {
				t.Errorf("address = %q, limits = %t, want %q and %t", got, dst.AuthPeerLimits, want, tc.pace)
			}
			if strings.Contains(logs.String(), "ignoring X-Forwarded-For") != (tc.proxies != "" && !tc.forward) ||
				strings.Contains(logs.String(), trust+" enabled") != tc.forward ||
				strings.Contains(logs.String(), limit+" enabled") != tc.pace {
				t.Errorf("boot log disagrees with effective settings: %s", logs.String())
			}
		})
	}
}
