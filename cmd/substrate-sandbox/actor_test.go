package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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
	_, err := exchange(t.Context(), server.URL, agentguest.Request{Check: "make test"}, nil)
	if err == nil || checks.Load() != 1 || probes.Load() != 2 {
		t.Fatal("missing exit code must fail, without replaying the command")
	}

	notReady := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer notReady.Close()
	done := make(chan struct{})
	close(done)
	start := time.Now()
	if _, err := exchange(t.Context(), notReady.URL, agentguest.Request{Check: "make test"}, done); err == nil {
		t.Fatal("expected immediate failure when proxy exits")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("exchange did not abort on closed proxy channel (%s)", time.Since(start))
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

func TestRetiredActorKeepsInspectionOnly(t *testing.T) {
	t.Parallel()
	f := workspaceFixture(t)
	a := f.open()
	store := f.store
	w, err := store.load(a.Scope)
	if err != nil {
		t.Fatal(err)
	}
	old := retiredTemplate{Template: "old", SHA: w.SHA, Image: store.image}
	cfg := &actorConfig{Template: old.Template, SHA: old.SHA, Image: old.Image, Directory: "src"}
	store.config.Actor = cfg
	w.Project = store.projectID()
	w.PublishIntent = "published"
	if err := store.save(a.Scope, w); err != nil {
		t.Fatal(err)
	}
	cfg.Image = "sha256:" + strings.Repeat("2", 64)
	store.image = cfg.Image
	cfg.Template = "new"
	cfg.SHA = strings.Repeat("f", 40)
	f.refuse("status", a)
	cfg.Retired = []retiredTemplate{old}
	status := f.call("status", a).(map[string]any)
	if status["image"] != old.Image || status["sha"] != old.SHA || status["readOnly"] != true || status["publishing"] != false {
		t.Fatal(status)
	}
	f.call("ci", a)
	for _, action := range []string{"publish", "check", "open", "edit", "checkpoint"} {
		f.refuse(action, a)
	}
	store.config.Repository = "other/project"
	f.refuse("status", a)
}
