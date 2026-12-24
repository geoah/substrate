package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/agentguest"
	"github.com/geoah/substrate/internal/mcp"
)

type testActors struct {
	events           []string
	created, removed []string
	calls            []agentguest.Request
	fail             string
}

func (d *testActors) event(name string) error {
	d.events = append(d.events, name)
	if d.fail == name {
		return errors.New("lost acknowledgement")
	}
	return nil
}

func (d *testActors) create(_ context.Context, id string) error {
	d.created = append(d.created, id)
	return d.event("create")
}
func (d *testActors) resume(_ context.Context, _ string) error  { return d.event("resume") }
func (d *testActors) suspend(_ context.Context, _ string) error { return d.event("suspend") }
func (d *testActors) remove(_ context.Context, id string) error {
	d.removed = append(d.removed, id)
	return d.event("remove")
}

func (d *testActors) run(_ context.Context, _ string, in agentguest.Request) (agentguest.Response, error) {
	d.calls = append(d.calls, in)
	reply := agentguest.Response{Binding: in.Binding}
	if in.Check == "" {
		reply.Files = agentgithub.Files{"src/file": {Data: []byte("old line\n")}}
	}
	if d.fail == "binding" {
		reply.Task = "other"
	}
	return reply, d.event("run")
}

func taskFixture(t *testing.T) (*projectFixture, *testActors, workspaceArgs) {
	t.Helper()
	f := workspaceFixture(t)
	p := f.store.config
	p.TokenFile, p.ArtifactPath = "", ""
	p.Actor = &actorConfig{
		CLI: "/bin/unused", TokenFile: "/run/token", Context: "private", Space: "builds",
		Template: "guest", Image: f.store.image, Directory: "src", SHA: strings.Repeat("a", 40), Stateful: true,
	}
	raw, err := json.Marshal(p)
	if err != nil || os.WriteFile(f.path, raw, 0o600) != nil {
		t.Fatal("configure actor")
	}
	f.restart()
	actors := &testActors{}
	f.store.actors = actors
	f.store.github = nil
	return f, actors, workspaceArgs{Scope: strings.Repeat("1", 64), Repository: p.Repository, Base: p.Base, SHA: p.Actor.SHA, Goal: "Change", Criteria: "Check", Command: p.Check, Image: p.Actor.Image}
}

func TestTaskActorRestartAndClose(t *testing.T) {
	f, actors, a := taskFixture(t)
	c := f.call("open", a).(checkpoint)
	if !reflect.DeepEqual(c, f.call("open", a).(checkpoint)) {
		t.Fatal("opened another task")
	}
	f.restart()
	f.store.actors = actors
	if n, err := f.store.sweep(); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	a.Task, a.Revision = c.Task, c.Revision
	newText := "new line\n"
	a.Path, a.Content = "src/file", &newText
	a.Revision = f.call("edit", a).(checkpoint).Revision
	if f.call("check", a).(map[string]any)["verified"] != true {
		t.Fatal("result missing")
	}
	a.Revision++
	f.call("check", a)
	f.refuse("close", a)
	a.Revision++
	f.call("close", a)
	want := "create resume run suspend resume run suspend resume run suspend remove"
	if strings.Join(actors.events, " ") != want || !slices.Equal(actors.created, actors.removed) {
		t.Fatal(actors.events, actors.created, actors.removed)
	}
	if !actors.calls[0].Initialize || actors.calls[1].Initialize || actors.calls[1].Task != c.Task || actors.calls[1].Revision != 3 || string(actors.calls[1].Files["src/file"].Data) != newText {
		t.Fatal(actors.calls)
	}
}

func TestTaskActorAmbiguousOperation(t *testing.T) {
	for _, failure := range []string{"create", "resume", "run", "binding", "suspend"} {
		t.Run(failure, func(t *testing.T) {
			f, actors, a := taskFixture(t)
			actors.fail = failure
			f.refuse("open", a)
			if len(actors.created) != 1 || len(actors.calls) > 1 || !slices.Equal(actors.created, actors.removed) {
				t.Fatal(actors.events)
			}
			actors.fail = ""
			c := f.call("open", a).(checkpoint)
			a.Task, a.Revision = c.Task, c.Revision
			actors.fail = "run"
			before := len(actors.calls)
			f.refuse("check", a)
			f.refuse("check", a)
			if len(actors.calls) != before+1 || len(actors.removed) != 2 {
				t.Fatal(actors.events)
			}
			w, err := f.store.load(a.Scope)
			if err != nil || w.Verified || w.Checks != 1 || w.Revision != 2 {
				t.Fatal(w, err)
			}
			actors.fail = ""
			a.Revision = w.Revision
			f.call("check", a)
			if !actors.calls[before+1].Initialize || actors.calls[before+1].Revision != 3 || actors.created[1] == actors.created[2] {
				t.Fatal(actors.events)
			}
		})
	}
}

func TestTaskActorRecoveryAndExpiry(t *testing.T) {
	f, actors, a := taskFixture(t)
	f.call("open", a)
	other := a
	other.Scope = strings.Repeat("2", 64)
	f.call("open", other)
	lease, err := f.store.lease(a.Scope)
	if err != nil || lease == nil || lease.ID != actors.created[0] || actors.created[0] == actors.created[1] {
		t.Fatal(lease, err)
	}
	lease.Suspended = false
	if err := f.store.persist(a.Scope, ".actor", lease); err != nil {
		t.Fatal(err)
	}
	f.restart()
	f.store.actors = actors
	actors.fail = "remove"
	if n, err := f.store.sweep(); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if l, err := f.store.lease(a.Scope); err != nil || l == nil {
		t.Fatal("lost cleanup intent")
	}
	actors.fail = ""
	if _, err := f.store.sweep(); err != nil {
		t.Fatal(err)
	}
	if len(actors.removed) != 2 || actors.removed[1] != lease.ID || len(actors.calls) != 2 {
		t.Fatal(actors.events)
	}
	f.now = f.now.Add(25 * time.Hour)
	if n, err := f.store.sweep(); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if len(actors.removed) != 3 || actors.removed[2] != actors.created[1] {
		t.Fatal(actors.removed)
	}
}

func TestTaskActorRotationAndTargets(t *testing.T) {
	f, actors, a := taskFixture(t)
	c := f.call("open", a).(checkpoint)
	cfg := f.store.config.Actor
	cfg.Space = "other"
	if _, err := f.store.sweep(); err != nil || len(actors.removed) != 0 {
		t.Fatal("touched foreign atespace")
	}
	cfg.Space = "builds"
	cfg.Retired = []retiredTemplate{{Template: cfg.Template, Image: cfg.Image, SHA: cfg.SHA, Stateful: true}}
	cfg.Template = "new"
	if _, err := f.store.sweep(); err != nil || len(actors.removed) != 1 {
		t.Fatal(err, actors.events)
	}
	a.Task, a.Revision = c.Task, c.Revision
	f.refuse("check", a)
	f.call("read", a)
	f.call("close", a)
}

func TestActorIdleCloseRetriesUnconfirmedCleanup(t *testing.T) {
	f, actors, a := taskFixture(t)
	c := f.call("open", a).(checkpoint)
	a.Task, a.Revision, a.IdleOnly = c.Task, c.Revision, true
	actors.fail = "remove"
	f.refuse("close", a)
	f.restart()
	f.store.actors = actors
	status := f.call("status", a).(map[string]any)
	saved := status["checkpoint"].(checkpoint)
	if saved.Task != c.Task || saved.Revision != c.Revision || saved.Phase != "cleanup pending" || status["actorState"] != "cleanup pending" {
		t.Fatal("lost the pending cleanup")
	}
	f.refuse("check", a)
	actors.fail = ""
	if out := f.call("close", a).(map[string]bool); !out["discarded"] || out["actorCleanupPending"] {
		t.Fatal(out)
	}
	if status := f.call("status", a).(map[string]any); status["checkpoint"] != nil || status["actorState"] != "unassigned" {
		t.Fatal("actor or receipt survived cleanup")
	}
}

func TestActorCloseReportsUnconfirmedCleanup(t *testing.T) {
	f, actors, a := taskFixture(t)
	c := f.call("open", a).(checkpoint)
	a.Task, a.Revision = c.Task, c.Revision
	if status := f.call("status", a).(map[string]any); status["stateful"] != true || status["actorState"] != "suspended" {
		t.Fatal(status)
	}
	actors.fail = "remove"
	if out := f.call("close", a).(map[string]bool); !out["discarded"] || !out["actorCleanupPending"] {
		t.Fatal(out)
	}
	if status := f.call("status", a).(map[string]any); status["checkpoint"] != nil || status["actorState"] != "cleanup pending" {
		t.Fatal(status)
	}
	actors.fail = ""
	if n, err := f.store.sweep(); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if status := f.call("status", a).(map[string]any); status["actorState"] != "unassigned" {
		t.Fatal(status)
	}
}

func TestTaskActorCLIThroughProxy(t *testing.T) {
	// Exercise the process boundary, CLI flags and wire binding without
	// requiring a cluster or an operator credential.
	f, _, a := taskFixture(t)
	cfg := f.store.config.Actor
	dir := t.TempDir()
	cfg.CLI = filepath.Join(dir, "kubectl-ate")
	f.store.actors = cfg
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ready" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var in agentguest.Request
		if r.URL.Path != "/run" || json.NewDecoder(r.Body).Decode(&in) != nil || in.SHA != cfg.SHA || in.Directory != "src" || in.Task == "" || (in.Revision == 1) != in.Initialize {
			t.Error("unexpected request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		out := agentguest.Response{Binding: in.Binding}
		if in.Initialize {
			out.Files = agentgithub.Files{"src/file": {Data: []byte("ok")}}
		}
		if err := json.NewEncoder(w).Encode(out); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	script := `#!/bin/sh
set -eu
test "$1 $2 $3 $4" = "--context private --token-file /run/token"
shift 4
echo "$*" >> "$0.calls"
case "$1" in
  proxy) echo "Proxying ` + strings.TrimPrefix(server.URL, "http://") + ` -> 80" >&2; exec sleep 10 ;;
  delete) exit 1 ;;
  get) echo '{}' ;;
esac
`
	if err := os.WriteFile(cfg.CLI, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	c := f.call("open", a).(checkpoint)
	lease, err := f.store.lease(a.Scope)
	if err != nil || lease == nil {
		t.Fatal(lease, err)
	}
	a.Task, a.Revision = c.Task, c.Revision
	f.call("check", a)
	a.Revision++
	if out := f.call("close", a).(map[string]bool); out["actorCleanupPending"] {
		t.Fatal(out)
	}
	raw, err := os.ReadFile(cfg.CLI + ".calls")
	if err != nil {
		t.Fatal(err)
	}
	common := " actor " + lease.ID + " -a builds"
	step := "resume" + common + "\nproxy actor " + lease.ID + " 0:80 -a builds --address 127.0.0.1\nsuspend" + common + " --mode=sync\n"
	want := "create" + common + " --template guest\n" + step + step + "delete" + common + "\nget actors -a builds -o json\n"
	if string(raw) != want {
		t.Fatalf("calls %q, expected %q", raw, want)
	}
}

type blockedCheck struct {
	*testActors
	started chan time.Duration
	release chan struct{}
}

func (d *blockedCheck) run(ctx context.Context, id string, in agentguest.Request) (agentguest.Response, error) {
	if in.Background {
		deadline, _ := ctx.Deadline()
		d.started <- time.Until(deadline)
		select {
		case <-ctx.Done():
			return agentguest.Response{}, ctx.Err()
		case <-d.release:
		}
	}
	return d.testActors.run(ctx, id, in)
}

func TestBackgroundCheck(t *testing.T) {
	for _, action := range []string{"finish", "cancel", "expire", "interrupt"} {
		t.Run(action, func(t *testing.T) {
			f, actors, a := taskFixture(t)
			c := f.call("open", a).(checkpoint)
			a.Task, a.Revision, a.Background = c.Task, c.Revision, true
			d := &blockedCheck{actors, make(chan time.Duration, 1), make(chan struct{})}
			f.store.actors = d
			ctx, cancel := context.WithCancel(t.Context())
			ack, err := f.store.call(ctx, "workspace_check", a)
			cancel()
			if err != nil || ack.(map[string]any)["running"] != true {
				t.Fatal(ack, err)
			}
			a.Revision++
			job := f.store.jobs[a.Scope]
			select {
			case remaining := <-d.started:
				if remaining < agentguest.BackgroundTimeout {
					t.Fatalf("short deadline: %s", remaining)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("never started")
			}
			snap := f.call("status", a).(map[string]any)
			if snap["checkRunning"] != true || snap["checkpoint"].(checkpoint).Verified {
				t.Fatal(snap)
			}
			f.call("read", a)
			for _, op := range []string{"edit", "publish", "checkpoint", "check", "open"} {
				f.refuse(op, a)
			}
			f.store.mu.Lock()
			n, err := f.store.sweep()
			f.store.mu.Unlock()
			if n != 1 || err != nil {
				t.Fatal(n, err)
			}
			switch action {
			case "cancel":
				f.call("close", a)
			case "expire":
				f.now = f.now.Add(taskLifetime)
			case "interrupt":
				job.cancel()
			}
			if action == "expire" || action == "finish" {
				close(d.release)
			}
			select {
			case <-job.done:
			case <-time.After(3 * time.Second):
				t.Fatal("never finished")
			}
			snap = f.call("status", a).(map[string]any)
			if snap["checkRunning"] != false {
				t.Fatal(snap)
			}
			switch action {
			case "finish":
				cp := snap["checkpoint"].(checkpoint)
				if !cp.Verified || cp.Revision != a.Revision || snap["actorState"] != "suspended" {
					t.Fatal(snap)
				}
			case "interrupt":
				if snap["checkpoint"].(checkpoint).Verified || snap["actorState"] != "unassigned" {
					t.Fatal(snap)
				}
			default:
				if snap["checkpoint"] != nil || !slices.Equal(actors.created, actors.removed) {
					t.Fatal(snap)
				}
			}
		})
	}
}

func TestBackgroundCheckCrossScopeBusyMessage(t *testing.T) {
	f, actors, a := taskFixture(t)
	c := f.call("open", a).(checkpoint)
	a.Task, a.Revision, a.Background = c.Task, c.Revision, true
	d := &blockedCheck{actors, make(chan time.Duration, 1), make(chan struct{})}
	f.store.actors = d
	if _, err := f.store.call(t.Context(), "workspace_check", a); err != nil {
		t.Fatal(err)
	}
	job := f.store.jobs[a.Scope]
	<-d.started
	other := a
	other.Scope = strings.Repeat("2", 64)
	if _, err := f.store.call(t.Context(), "workspace_open", other); err == nil || !strings.Contains(err.Error(), "only one runs at a time") {
		t.Fatalf("cross-scope message = %v", err)
	}
	close(d.release)
	<-job.done
}

type largeActorDriver struct {
	*testActors
	files agentgithub.Files
}

func (d *largeActorDriver) run(_ context.Context, _ string, in agentguest.Request) (agentguest.Response, error) {
	d.calls = append(d.calls, in)
	reply := agentguest.Response{Binding: in.Binding}
	if in.Check == "" {
		reply.Files = d.files
	}
	return reply, nil
}

func TestTaskActorPublishReturnsLargeDelta(t *testing.T) {
	f, actors, a := taskFixture(t)
	big := []byte(strings.Repeat("x", 64<<10))
	f.store.actors = &largeActorDriver{
		testActors: actors,
		files: agentgithub.Files{
			"src/big":  {Data: big},
			"src/file": {Data: []byte("old line\n")},
		},
	}
	c := f.call("open", a).(checkpoint)
	a.Task, a.Revision = c.Task, c.Revision
	a.Path = "src/file"
	a.Replace = new("old line")
	a.Content = new("new line")
	a.Revision = f.call("edit", a).(checkpoint).Revision
	f.call("check", a)
	a.Revision++
	review := f.call("diff", a).(map[string]any)["chunk"].(string)
	a.Review, a.Title, a.Body = review, "Update file", "Checked"
	out := f.call("publish", a)
	large, ok := out.(mcp.LargeResult)
	if !ok {
		t.Fatalf("expected mcp.LargeResult, got %T", out)
	}
	m := large.Value.(map[string]any)
	delta := m["githubDelta"].(agentgithub.Delta)
	if _, hasBig := delta.Changed["src/big"]; hasBig {
		t.Fatal("delta unexpectedly included unchanged 64 KiB file")
	}
	gotRev, err := delta.Review()
	if err != nil || gotRev != review {
		t.Fatalf("Delta.Review() mismatch: err=%v", err)
	}
}

func TestTaskActorExecAndPRIteration(t *testing.T) {
	f, actors, a := taskFixture(t)
	cfg := f.store.config
	cfg.AllowExec = true
	cfg.AllowedExecPrefixes = []string{"go test"}
	cfg.Actor.Directory = "."
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(f.path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	f.restart()
	actors.calls = nil
	rootTree := strings.Repeat("7", 40)
	baseFiles := agentgithub.Files{
		"README.md":  {Data: []byte("base\n")},
		"remove.txt": {Data: []byte("drop me\n")},
	}
	bgStarted := make(chan struct{})
	bgRelease := make(chan struct{})
	drv := &rootActorDriver{
		testActors: actors,
		files:      baseFiles,
		treeSHA:    rootTree,
		release:    bgRelease,
		started:    bgStarted,
	}
	f.store.actors = drv

	c := f.call("open", a).(checkpoint)
	a.Task, a.Revision = c.Task, c.Revision

	// Foreground workspace_exec sends DeltaOnly against "." without setting Verified.
	a.Path, a.Content = "README.md", new("step1\n")
	a.Revision = f.call("edit", a).(checkpoint).Revision
	a.Path, a.Content, a.Delete = "remove.txt", nil, true
	a.Revision = f.call("edit", a).(checkpoint).Revision

	ex := f.call("exec", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Command: "go test ./pkg"}).(map[string]any)
	a.Revision = ex["revision"].(int)
	if ex["exitCode"] != 0 || ex["output"] != "ran:go test ./pkg" {
		t.Fatalf("foreground exec = %+v", ex)
	}
	lastCall := actors.calls[len(actors.calls)-1]
	if !lastCall.DeltaOnly || len(lastCall.Deleted) != 1 || lastCall.Deleted[0] != "remove.txt" || lastCall.Files["README.md"].Data == nil {
		t.Fatalf("expected root delta + delete in actor request: %+v", lastCall)
	}
	st := f.call("status", workspaceArgs{Scope: a.Scope}).(map[string]any)
	if st["checkpoint"].(checkpoint).Verified || st["lastExec"].(*result).Output != "ran:go test ./pkg" {
		t.Fatalf("unexpected verified/lastExec after foreground exec: %+v", st)
	}

	// Background workspace_exec holds actor while checkRunning=true, then updates lastExec.
	drv.blockCommand = "go test ./..."
	bg := f.call("exec", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Command: "go test ./...", Background: true}).(map[string]any)
	a.Revision = bg["revision"].(int)
	if bg["running"] != true {
		t.Fatalf("background exec start = %+v", bg)
	}
	<-bgStarted
	job := f.store.jobs[a.Scope]
	stRun := f.call("status", workspaceArgs{Scope: a.Scope}).(map[string]any)
	if stRun["checkRunning"] != true || stRun["actorState"] != "running" {
		t.Fatalf("expected running status, got %+v", stRun)
	}
	close(bgRelease)
	<-job.done
	stDone := f.call("status", workspaceArgs{Scope: a.Scope}).(map[string]any)
	if stDone["checkRunning"] != false || stDone["checkpoint"].(checkpoint).Verified || stDone["lastExec"].(*result).Output != "ran:go test ./..." {
		t.Fatalf("background exec completion mismatch: %+v", stDone)
	}

	// Check -> Publish 1 -> workspace_confirm -> Edit 2 -> Check 2 -> Publish 2 -> Closed confirm.
	a.Revision = f.call("check", a).(map[string]any)["revision"].(int)
	review1 := f.call("diff", a).(map[string]any)["chunk"].(string)
	pub1 := a
	pub1.Review, pub1.Title, pub1.Body = review1, "Root fix", "Part 1"
	out1 := f.call("publish", pub1).(mcp.LargeResult).Value.(map[string]any)
	if _, hasHead := out1["expectedHead"]; hasHead {
		t.Fatalf("commit 1 unexpectedly sent expectedHead: %+v", out1)
	}
	// Draft is frozen while PublishIntent is pending.
	f.refuse("edit", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Path: "README.md", Content: new("blocked")})

	sha1 := strings.Repeat("b", 40)
	sha2 := strings.Repeat("c", 40)
	pr1 := agentgithub.PullRequest{Number: 42, Branch: "substrate/" + a.Task, Commit: sha1, State: "open"}
	f.refuse("confirm", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision + 1, PullRequest: &pr1})
	f.call("confirm", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, PullRequest: &pr1})

	// Check that workspace_ci with includeReviews forwards includeReviews on Agent Substrate worker.
	ci := f.call("ci", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, IncludeReviews: true}).(map[string]any)
	if ci["task"] != a.Task || ci["includeReviews"] != true {
		t.Fatalf("actor workspace_ci = %+v", ci)
	}

	// Edit 2 -> Check 2 -> Publish 2 carries expectedHead == sha1.
	a.Path, a.Content, a.Delete = "README.md", new("step2\n"), false
	a.Revision = f.call("edit", a).(checkpoint).Revision
	a.Revision = f.call("check", a).(map[string]any)["revision"].(int)
	review2 := f.call("diff", a).(map[string]any)["chunk"].(string)
	pub2 := a
	pub2.Review, pub2.Title, pub2.Body = review2, "Root fix v2", "Part 2"
	out2 := f.call("publish", pub2).(mcp.LargeResult).Value.(map[string]any)
	if out2["expectedHead"] != sha1 {
		t.Fatalf("commit 2 expectedHead = %v, want %s", out2["expectedHead"], sha1)
	}

	// Stale confirm carrying commit1 while commit2 is pending must NOT unfreeze PublishIntent.
	f.call("confirm", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, PullRequest: &pr1})
	f.refuse("edit", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Path: "README.md", Content: new("still frozen")})

	// Confirm commit 2 -> advances PublishedHead and unfreezes.
	pr2 := agentgithub.PullRequest{Number: 42, Branch: "substrate/" + a.Task, Commit: sha2, State: "open"}
	f.call("confirm", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, PullRequest: &pr2})
	stAfter2 := f.call("status", workspaceArgs{Scope: a.Scope}).(map[string]any)
	if stAfter2["publishedHead"] != sha2 {
		t.Fatalf("publishedHead = %v, want %s", stAfter2["publishedHead"], sha2)
	}

	// Confirming closed PR updates PR state so subsequent edits + checks cannot reopen a closed PR.
	prClosed := pr2
	prClosed.State = "closed"
	f.call("confirm", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, PullRequest: &prClosed})
	a.Path, a.Content = "README.md", new("step3\n")
	a.Revision = f.call("edit", a).(checkpoint).Revision
	a.Revision = f.call("check", a).(map[string]any)["revision"].(int)
	pub3 := a
	pub3.Review = f.call("diff", a).(map[string]any)["chunk"].(string)
	pub3.Title, pub3.Body = "Closed", "Should fail"
	f.refuse("publish", pub3)
}

type rootActorDriver struct {
	*testActors
	files        agentgithub.Files
	treeSHA      string
	blockCommand string
	started      chan struct{}
	release      chan struct{}
}

func (d *rootActorDriver) run(_ context.Context, _ string, in agentguest.Request) (agentguest.Response, error) {
	d.calls = append(d.calls, in)
	reply := agentguest.Response{Binding: in.Binding}
	if in.Initialize {
		reply.Files = d.files
		reply.TreeSHA = d.treeSHA
		return reply, nil
	}
	if in.Command != "" {
		if d.blockCommand != "" && in.Command == d.blockCommand {
			close(d.started)
			<-d.release
		}
		reply.Output = "ran:" + in.Command
		return reply, nil
	}
	reply.Output = "check ok"
	return reply, nil
}
