package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestDoRetriesPacedRequests(t *testing.T) {
	t.Parallel()

	var attempts atomic.Int32
	bodies := make([]string, 0, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		bodies = append(bodies, string(raw))
		switch attempts.Add(1) {
		case 1:
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.WriteHeader(http.StatusTooManyRequests)
		case 3:
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer srv.Close()

	var sleeps []time.Duration
	d := &driver{
		base:  srv.URL,
		http:  srv.Client(),
		sleep: func(wait time.Duration) { sleeps = append(sleeps, wait) },
	}
	status, raw, err := d.do(http.MethodPut, "/api/v1/test", map[string]any{"name": "alpha"}, nil)
	if err != nil {
		t.Fatalf("do returned error: %v", err)
	}
	if status != http.StatusOK {
		t.Fatalf("got status %d, want 200", status)
	}
	if string(raw) != `{"ok":true}` {
		t.Fatalf("got body %q, want %q", raw, `{"ok":true}`)
	}
	wantSleeps := []time.Duration{2 * time.Second, time.Second, pacedWait}
	if !slices.Equal(sleeps, wantSleeps) {
		t.Fatalf("got sleeps %v, want %v", sleeps, wantSleeps)
	}
	wantBodies := []string{`{"name":"alpha"}`, `{"name":"alpha"}`, `{"name":"alpha"}`, `{"name":"alpha"}`}
	if !slices.Equal(bodies, wantBodies) {
		t.Fatalf("got bodies %v, want %v", bodies, wantBodies)
	}
}

func TestDoStopsAtPacedAttempts(t *testing.T) {
	t.Parallel()

	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte("slow down"))
	}))
	defer srv.Close()

	var sleeps []time.Duration
	d := &driver{
		base:  srv.URL,
		http:  srv.Client(),
		sleep: func(wait time.Duration) { sleeps = append(sleeps, wait) },
	}
	status, raw, err := d.do(http.MethodGet, "/api/v1/test", nil, nil)
	if err != nil {
		t.Fatalf("do returned error: %v", err)
	}
	if status != http.StatusTooManyRequests {
		t.Fatalf("got status %d, want 429", status)
	}
	if string(raw) != "slow down" {
		t.Fatalf("got body %q, want %q", raw, "slow down")
	}
	if got := int(attempts.Load()); got != pacedAttempts {
		t.Fatalf("got %d attempts, want %d", got, pacedAttempts)
	}
	if len(sleeps) != pacedAttempts-1 {
		t.Fatalf("got %d sleeps, want %d", len(sleeps), pacedAttempts-1)
	}
}

func TestDoDoesNotRetryOtherStatuses(t *testing.T) {
	t.Parallel()

	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer srv.Close()

	var sleeps []time.Duration
	d := &driver{
		base:  srv.URL,
		http:  srv.Client(),
		sleep: func(wait time.Duration) { sleeps = append(sleeps, wait) },
	}
	status, raw, err := d.do(http.MethodGet, "/api/v1/test", nil, nil)
	if err != nil {
		t.Fatalf("do returned error: %v", err)
	}
	if status != http.StatusInternalServerError {
		t.Fatalf("got status %d, want 500", status)
	}
	if string(raw) != "boom" {
		t.Fatalf("got body %q, want %q", raw, "boom")
	}
	if got := int(attempts.Load()); got != 1 {
		t.Fatalf("got %d attempts, want 1", got)
	}
	if len(sleeps) != 0 {
		t.Fatalf("got %d sleeps, want 0", len(sleeps))
	}
}
