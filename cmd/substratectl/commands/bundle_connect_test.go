package commands

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBundleConnectOnlyPrintsAPairingLink(t *testing.T) {
	const account = "example.com/mail/account/owner"
	for _, legacy := range []bool{false, true} {
		h := newHarness(t)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Record string `json:"record"`
			}
			if r.Method != http.MethodPost || r.URL.Path != "/api/v1/oauth/start" || r.URL.Query().Get("pair") != "1" || json.NewDecoder(r.Body).Decode(&body) != nil || body.Record != account {
				t.Error("expected a pairing request for the account")
			}
			link := "http://" + r.Host + "/connect/pair-abc"
			if legacy {
				link = "https://provider.example.com/authorize"
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"url": link})
		}))
		t.Cleanup(srv.Close)
		h.server = srv.URL
		h.writeConfig()
		out, _, err := h.run("bundle", "connect", account)
		if (err != nil) != legacy || legacy && out != "" || !legacy && strings.TrimSpace(out) != srv.URL+"/connect/pair-abc" {
			t.Fatalf("legacy=%t output %q, error %v", legacy, out, err)
		}
	}
}
