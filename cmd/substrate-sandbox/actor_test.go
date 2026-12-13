package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/agentguest"
)

func TestActorReadinessAndAmbiguousRun(t *testing.T) {
	t.Parallel()
	var probes, checks atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("actor received credentials")
		}
		switch r.URL.Path {
		case "/ready":
			if probes.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case "/run":
			checks.Add(1)
			var input agentguest.Request
			if json.NewDecoder(r.Body).Decode(&input) != nil || input.Check != "make test" {
				t.Error("bad payload")
			}
			_, _ = w.Write([]byte("{}"))
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer server.Close()
	_, err := exchange(t.Context(), server.URL, agentguest.Request{Check: "make test"})
	if err == nil || checks.Load() != 1 || probes.Load() != 2 {
		t.Fatal("missing exit code must fail, without replaying the command")
	}
}

func TestActorConfigurationAndEnvironment(t *testing.T) {
	t.Setenv("SUBSTRATE_SANDBOX_WORKER_TOKEN", "must-not-leak")
	c := actorConfig{CLI: "/usr/bin/kubectl-ate", TokenFile: "/run/token", Context: "target", Space: "builds", Template: "guest", Image: "sha256:" + strings.Repeat("1", 64), Directory: "src", SHA: strings.Repeat("1", 40)}
	p := project{Repository: "test/workspace", Base: "main"}
	if err := c.validate(p); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(c.command(t.Context(), "get", "actor").Env, " "), "must-not-leak") {
		t.Fatal("CLI received worker bearer")
	}
	p.TokenFile = "/secret"
	if c.validate(p) == nil {
		t.Fatal("accepted a GitHub credential on the worker")
	}
	p.TokenFile = ""
	c.Space = "--context"
	if c.validate(p) == nil {
		t.Fatal("accepted a CLI option as an atespace")
	}
}
