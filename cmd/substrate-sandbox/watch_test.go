package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentguest"
)

func TestValidWatchCallback(t *testing.T) {
	if u, tok, err := validWatchCallback(false, "", ""); err != nil || u != "" || tok != "" {
		t.Fatalf("empty callback: %q %q %v", u, tok, err)
	}
	for _, tc := range []struct {
		name string
		bg   bool
		url  string
		tok  string
		ok   bool
	}{
		{"https ok", true, "https://substrate.example/webhooks/sandbox/r1/w1", strings.Repeat("a", 32), true},
		{"loopback ipv4 ok", true, "http://127.0.0.1:8080/webhooks/sandbox/r1/w1", strings.Repeat("b", 32), true},
		{"loopback ipv6 ok", true, "http://[::1]:8080/webhooks/sandbox/r1/w1", strings.Repeat("c", 32), true},
		{"non-background rejected", false, "https://substrate.example/hook", strings.Repeat("a", 32), false},
		{"missing token rejected", true, "https://substrate.example/hook", "", false},
		{"missing url rejected", true, "", strings.Repeat("a", 32), false},
		{"plain http non-loopback rejected", true, "http://10.0.0.1/hook", strings.Repeat("a", 32), false},
		{"userinfo rejected", true, "https://user:pass@substrate.example/hook", strings.Repeat("a", 32), false},
		{"short token rejected", true, "https://substrate.example/hook", "short", false},
		{"oversized url rejected", true, "https://substrate.example/" + strings.Repeat("x", 1024), strings.Repeat("a", 32), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := validWatchCallback(tc.bg, tc.url, tc.tok)
			if (err == nil) != tc.ok {
				t.Fatalf("validWatchCallback(%v, %q) err=%v, want ok=%v", tc.bg, tc.url, err, tc.ok)
			}
		})
	}
}

func TestPostWatchCallbackHMACHeadersAndBody(t *testing.T) {
	f := workspaceFixture(t)
	var (
		gotTS, gotSig string
		gotBody       []byte
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTS = r.Header.Get("X-Substrate-Watch-Timestamp")
		gotSig = r.Header.Get("X-Substrate-Watch-Signature")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	secret := strings.Repeat("9", 32)
	f.store.postWatchCallback(srv.URL+"/webhooks/sandbox/r1/w1", secret, "scope-1", "task-1", 4, "checked")

	if gotTS == "" || !strings.HasPrefix(gotSig, "sha256=") {
		t.Fatalf("missing HMAC headers ts=%q sig=%q", gotTS, gotSig)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(gotTS + "\n"))
	_, _ = mac.Write(gotBody)
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if gotSig != wantSig {
		t.Fatalf("HMAC mismatch: got %s want %s", gotSig, wantSig)
	}
	var payload map[string]any
	if err := json.Unmarshal(gotBody, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["task"] != "task-1" || payload["phase"] != "checked" || payload["scope"] != "scope-1" {
		t.Fatalf("unexpected callback payload: %+v", payload)
	}
}

func TestWorkspaceCancelPreservesDraftAndExecResetsLastExec(t *testing.T) {
	f, actors, a := taskFixture(t)
	f.store.config.AllowExec = true
	c := f.call("open", a).(checkpoint)
	a.Task, a.Revision = c.Task, c.Revision
	content := "hello"
	a.Path, a.Content = "src/new.txt", &content
	c = f.call("edit", a).(checkpoint)
	a.Revision = c.Revision

	// Run a foreground exec first so LastExec becomes populated.
	f.store.actors = actors
	res, err := f.store.call(t.Context(), "workspace_exec", workspaceArgs{
		Scope: a.Scope, Task: a.Task, Revision: a.Revision, Command: "echo one",
	})
	if err != nil {
		t.Fatal(err)
	}
	a.Revision = res.(map[string]any)["revision"].(int)
	if snap := f.call("status", a).(map[string]any); snap["lastExec"] == nil {
		t.Fatal("expected lastExec populated after first exec")
	}

	// Start a blocked background exec and cancel it via workspace_cancel.
	blocked := &blockedCheck{actors, make(chan time.Duration, 1), make(chan struct{})}
	f.store.actors = blocked
	startRes, err := f.store.call(context.Background(), "workspace_exec", workspaceArgs{
		Scope: a.Scope, Task: a.Task, Revision: a.Revision, Command: "sleep 30", Background: true,
	})
	if err != nil || startRes.(map[string]any)["running"] != true {
		t.Fatalf("start background exec = %v, %v", startRes, err)
	}
	a.Revision = startRes.(map[string]any)["revision"].(int)
	select {
	case <-blocked.started:
	case <-time.After(3 * time.Second):
		t.Fatal("background exec never started")
	}

	cancelRes, err := f.store.call(t.Context(), "workspace_cancel", workspaceArgs{
		Scope: a.Scope, Task: a.Task, Revision: a.Revision,
	})
	if err != nil {
		t.Fatalf("workspace_cancel: %v", err)
	}
	cm := cancelRes.(map[string]any)
	if cm["canceled"] != true || cm["running"] != false {
		t.Fatalf("unexpected workspace_cancel result: %+v", cm)
	}

	// Draft file and task remain intact, while lastExec is cleared instead of replaying first exec.
	snap := f.call("status", a).(map[string]any)
	if snap["lastExec"] != nil {
		t.Fatalf("expected stale lastExec cleared after starting second exec, got %+v", snap["lastExec"])
	}
	cp := snap["checkpoint"].(checkpoint)
	if cp.Task != a.Task || cp.Phase != "interrupted" {
		t.Fatalf("unexpected checkpoint after cancel: %+v", cp)
	}
	a.Path = "src/new.txt"
	readRes := f.call("read", a).(map[string]any)
	if readRes["chunk"] != "hello" {
		t.Fatalf("draft edit lost after cancel: %+v", readRes)
	}
	if _, ok := f.store.actors.(*blockedCheck); !ok {
		t.Fatal("actor changed")
	}
	_ = agentguest.BackgroundTimeout
}
