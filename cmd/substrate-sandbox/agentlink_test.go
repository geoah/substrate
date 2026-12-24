package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/machinelink"
)

func TestTheAgentConnectsWithItsTokenFile(t *testing.T) {
	links := make(chan machine.Link, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer example-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if l, err := machinelink.Accept(w, r); err == nil {
			links <- l
		}
	}))
	defer server.Close()
	file := filepath.Join(t.TempDir(), "token")
	write := func(token string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(token), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "here") })
	write("another-token\n")
	if err := connectAgent(t.Context(), server.URL, file, handler); !errors.Is(err, machinelink.ErrTokenRefused) {
		t.Fatalf("got %v", err)
	}
	write("example-token\n")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ended := make(chan error, 1)
	go func() { ended <- connectAgent(ctx, server.URL, file, handler) }()
	var l machine.Link
	select {
	case l = <-links:
	case <-time.After(10 * time.Second):
		t.Fatal("the agent does not connect")
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, machine.URL("example"), http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := l.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if raw, err := io.ReadAll(resp.Body); err != nil || string(raw) != "here" {
		t.Errorf("%q, %v", raw, err)
	}
	cancel()
	if err := <-ended; err != nil {
		t.Error(err)
	}
	<-l.Done()
}
