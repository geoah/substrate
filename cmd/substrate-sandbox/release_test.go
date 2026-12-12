package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/agentlambda"
)

// Remote state survives restarting the worker. A lost acknowledgement fails
// after committing the mutation, so a retry must reconcile with this state.
type releaseFixture struct {
	*projectFixture
	task           workspaceArgs
	alias          agentlambda.Alias
	versions       map[string]agentlambda.Version
	artifact       string
	writes, probes []string
	loseReply      string
	driftOnProbe   bool
	unhealthy      map[string]bool
}

func newReleaseFixture(t *testing.T) *releaseFixture {
	t.Helper()
	f := &releaseFixture{
		projectFixture: workspaceFixture(t),
		alias:          agentlambda.Alias{Version: "4", Revision: "alias-1"},
		versions: map[string]agentlambda.Version{
			"4": {Number: "4", Revision: "old", Digest: digest([]byte("previous")), Ready: true},
			"":  {Number: "$LATEST", Revision: "latest", Digest: digest([]byte("staging")), Ready: true},
		},
		unhealthy: make(map[string]bool),
	}
	cfg := f.store.config
	cfg.Release = &releaseConfig{
		Environment: "production", FunctionARN: "arn:aws:lambda:eu-west-1:123456789012:function:demo",
		Alias: "live", CredentialsFile: filepath.Join(t.TempDir(), "session.json"),
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	f.restart()
	f.task = f.open()
	if plan := f.status()["deploy"]; plan != nil {
		t.Fatalf("offered deployment before checking a build: %+v", plan)
	}
	f.build()
	return f
}

func (f *releaseFixture) restart() {
	f.t.Helper()
	f.projectFixture.restart()
	f.store.lambda = f
}

func (f *releaseFixture) build() {
	f.t.Helper()
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	file, err := archive.Create("bootstrap")
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err = file.Write([]byte("build")); err != nil {
		f.t.Fatal(err)
	}
	if err = archive.Close(); err != nil {
		f.t.Fatal(err)
	}
	f.artifact = digest(buf.Bytes())
	f.store.run = func(context.Context, string, agentgithub.Files, string, string) (result, []byte, error) {
		return result{Output: "checks passed"}, buf.Bytes(), nil
	}
	f.call("check", f.task)
	f.task.Revision++
}

func (f *releaseFixture) workspace() *workspace {
	f.t.Helper()
	w, err := f.store.load(f.task.Scope)
	if err != nil || w == nil {
		f.t.Fatalf("load workspace: %v", err)
	}
	return w
}

func (f *releaseFixture) phase(want string) {
	f.t.Helper()
	if r := f.workspace().Release; r == nil || r.Phase != want {
		f.t.Fatalf("want durable phase %q, got %+v", want, r)
	}
}

func (f *releaseFixture) Alias(context.Context) (agentlambda.Alias, error) {
	return f.alias, nil
}

func (f *releaseFixture) Version(_ context.Context, number string) (agentlambda.Version, error) {
	if number == "5" && f.loseReply == "candidate" {
		f.loseReply = ""
		return agentlambda.Version{}, context.DeadlineExceeded
	}
	v, ok := f.versions[number]
	if !ok {
		return v, errors.New("unknown version")
	}
	return v, nil
}

func (f *releaseFixture) Publish(_ context.Context, revision string, artifact []byte) (agentlambda.Version, error) {
	f.phase("publishing")
	f.writes = append(f.writes, "publish")
	if revision != f.versions[""].Revision || digest(artifact) != f.artifact {
		f.t.Fatal("publication changed the approved revision or artifact")
	}
	f.versions[""] = agentlambda.Version{Number: "$LATEST", Revision: "updated", Digest: f.artifact, Ready: true}
	f.versions["5"] = agentlambda.Version{Number: "5", Revision: "new", Digest: f.artifact, Ready: true}
	if f.loseReply == "publish" {
		f.loseReply = ""
		return agentlambda.Version{}, context.DeadlineExceeded
	}
	return f.versions["5"], nil
}

func (f *releaseFixture) Switch(_ context.Context, revision, number string) (agentlambda.Alias, error) {
	if number == "5" {
		f.phase("switching")
	} else {
		f.phase("rollingBack")
	}
	f.writes = append(f.writes, number)
	if revision != f.alias.Revision || f.versions[number].Number != number || number == f.alias.Version {
		f.t.Fatalf("unexpected switch from %+v to %q with revision %q", f.alias, number, revision)
	}
	f.alias = agentlambda.Alias{Version: number, Revision: "switched-to-" + number}
	if f.loseReply == number {
		f.loseReply = ""
		return agentlambda.Alias{}, context.DeadlineExceeded
	}
	return f.alias, nil
}

func (f *releaseFixture) Healthy(_ context.Context, qualifier, expected string) error {
	key := qualifier + "/" + expected
	f.probes = append(f.probes, key)
	if qualifier == "live" && expected != f.alias.Version || qualifier != "live" && qualifier != expected {
		f.t.Fatalf("wrong health target %s at %+v", key, f.alias)
	}
	if key == "live/4" && len(f.writes) == 0 {
		key = "baseline"
	}
	if key == "live/5" && f.driftOnProbe {
		f.alias.Revision = "operator"
	}
	if f.unhealthy[key] {
		return errors.New("failed health probe")
	}
	return nil
}

func (f *releaseFixture) runTool(action string, args map[string]any) (any, error) {
	f.t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, tool := range f.store.tools() {
		if tool.Name == "release_"+action {
			if tool.Hints.ReadOnly != (action == "status") {
				f.t.Fatalf("wrong read-only hint on %s", tool.Name)
			}
			return tool.Run(f.t.Context(), nil, raw)
		}
	}
	f.t.Fatalf("missing release_%s", action)
	return nil, nil
}

func (f *releaseFixture) status() map[string]any {
	f.t.Helper()
	out, err := f.runTool("status", map[string]any{"_scope": f.task.Scope, "task": f.task.Task, "revision": f.task.Revision})
	if err != nil {
		f.t.Fatal(err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		f.t.Fatal(err)
	}
	if bytes.Contains(raw, []byte(f.store.config.Release.CredentialsFile)) {
		f.t.Fatal("status exposed broker credential path")
	}
	var status map[string]any
	if err = json.Unmarshal(raw, &status); err != nil {
		f.t.Fatal(err)
	}
	return status
}

func (f *releaseFixture) approval(action string) map[string]any {
	f.t.Helper()
	status := f.status()
	a, ok := status[action].(map[string]any)
	if !ok {
		f.t.Fatalf("missing %s approval in %+v", action, status)
	}
	a["_scope"] = f.task.Scope
	a["expiresAt"] = f.now.Add(5 * time.Minute).Format(time.RFC3339)
	return a
}

func (f *releaseFixture) verify(phase string, writes ...string) {
	f.t.Helper()
	f.restart()
	f.phase(phase)
	r, ok := f.status()["receipt"].(map[string]any)
	if !ok || r["phase"] != phase || !slices.Equal(f.writes, writes) {
		f.t.Fatalf("want %s after writes %v, got receipt %+v and writes %v", phase, writes, r, f.writes)
	}
}

func TestReleaseDeployAndManualRollback(t *testing.T) {
	f := newReleaseFixture(t)
	if _, err := f.runTool("deploy", f.approval("deploy")); err != nil {
		t.Fatal(err)
	}
	f.verify("deployed", "publish", "5")
	f.refuse("check", f.task)
	f.refuse("close", f.task)
	closeDeployed := f.task
	closeDeployed.ReleasePhase = "deployed"
	rollback := f.approval("rollback")
	f.restart()
	if _, err := f.runTool("rollback", rollback); err != nil {
		t.Fatal(err)
	}
	f.verify("rolledBack", "publish", "5", "4")
	if f.alias.Version != "4" || !slices.Equal(f.probes, []string{"live/4", "5/5", "live/5", "live/4"}) {
		t.Fatalf("alias %+v, probes %v", f.alias, f.probes)
	}
	f.refuse("close", closeDeployed)
	f.task.ReleasePhase = "rolledBack"
	f.call("close", f.task)
}

func TestReleaseRequiresOptIn(t *testing.T) {
	f := workspaceFixture(t)
	for _, tool := range f.store.tools() {
		if strings.HasPrefix(tool.Name, "release_") {
			t.Fatalf("offered %s without operator configuration", tool.Name)
		}
	}
}

func TestReleaseRejectsStaleOrAlteredDeploy(t *testing.T) {
	f := newReleaseFixture(t)
	a := f.approval("deploy")
	for field, replacement := range map[string]any{
		"_scope": strings.Repeat("2", 64), "task": strings.Repeat("b", 32), "revision": 1,
		"environment": "staging", "functionArn": "arn:aws:lambda:eu-west-1:123456789012:function:other",
		"artifact": digest([]byte("other")), "alias": "preview", "aliasRevision": "alias-2",
		"previousVersion": "3", "previousDigest": digest([]byte("old")), "latestRevision": "changed",
		"expiresAt": f.now.Add(11 * time.Minute).Format(time.RFC3339),
	} {
		bad := maps.Clone(a)
		bad[field] = replacement
		if _, err := f.runTool("deploy", bad); err == nil {
			t.Fatalf("accepted changed %s", field)
		}
	}
	f.now = f.now.Add(6 * time.Minute)
	if _, err := f.runTool("deploy", a); err == nil {
		t.Fatal("accepted expired approval")
	}
	a = f.approval("deploy")
	w := f.workspace()
	w.Build[0] ^= 1
	if err := f.store.save(f.task.Scope, w); err != nil {
		t.Fatal(err)
	}
	if _, err := f.runTool("deploy", a); err == nil || len(f.writes) != 0 {
		t.Fatalf("altered artifact, err %v, writes %v", err, f.writes)
	}
}

func TestReleaseRejectsRemoteDrift(t *testing.T) {
	for _, changed := range []string{"alias", "latest", "previous"} {
		t.Run(changed, func(t *testing.T) {
			f := newReleaseFixture(t)
			a := f.approval("deploy")
			switch changed {
			case "alias":
				f.alias.Revision = "other"
			case "latest":
				v := f.versions[""]
				v.Revision = "other"
				f.versions[""] = v
			case "previous":
				v := f.versions["4"]
				v.Digest = digest([]byte("other"))
				f.versions["4"] = v
			}
			_, _ = f.runTool("deploy", a)
			if len(f.writes) != 0 {
				t.Fatalf("remote drift allowed writes %v", f.writes)
			}
		})
	}
}

func TestReleaseHealthFailures(t *testing.T) {
	t.Run("baseline", func(t *testing.T) {
		f := newReleaseFixture(t)
		f.unhealthy["baseline"] = true
		_, _ = f.runTool("deploy", f.approval("deploy"))
		if len(f.writes) != 0 || !slices.Equal(f.probes, []string{"live/4"}) {
			t.Fatalf("unhealthy baseline, probes %v, writes %v", f.probes, f.writes)
		}
	})
	for _, tc := range []struct {
		phase  string
		fail   []string
		writes []string
	}{
		{"unhealthy", []string{"5/5"}, []string{"publish"}},
		{"rolledBack", []string{"live/5"}, []string{"publish", "5", "4"}},
		{"rollbackUnverified", []string{"live/5", "live/4"}, []string{"publish", "5", "4"}},
	} {
		t.Run(tc.phase, func(t *testing.T) {
			f := newReleaseFixture(t)
			for _, key := range tc.fail {
				f.unhealthy[key] = true
			}
			_, _ = f.runTool("deploy", f.approval("deploy"))
			f.verify(tc.phase, tc.writes...)
			probes := []string{"live/4", "5/5"}
			if len(tc.writes) > 1 {
				probes = append(probes, "live/5", "live/4")
			}
			if f.alias.Version != "4" || !slices.Equal(f.probes, probes) {
				t.Fatalf("alias %+v, probes %v", f.alias, f.probes)
			}
		})
	}
}

func TestReleaseLostAcknowledgement(t *testing.T) {
	for _, lost := range []string{"publish", "5", "4"} {
		t.Run(lost, func(t *testing.T) {
			f := newReleaseFixture(t)
			f.loseReply = lost
			action := "deploy"
			if lost == "4" {
				if _, err := f.runTool("deploy", f.approval("deploy")); err != nil {
					t.Fatal(err)
				}
				action = "rollback"
			}
			a := f.approval(action)
			_, _ = f.runTool(action, a)
			f.restart()
			_, _ = f.runTool(action, a)
			switch lost {
			case "publish":
				f.verify("publishing", "publish")
			case "5":
				f.verify("deployed", "publish", "5")
				if !slices.Contains(f.probes, "live/5") {
					t.Fatal("reconciled an unverified alias")
				}
			case "4":
				f.verify("rolledBack", "publish", "5", "4")
			}
		})
	}
}

func TestReleaseResumeCandidate(t *testing.T) {
	f := newReleaseFixture(t)
	f.loseReply = "candidate"
	a := f.approval("deploy")
	_, _ = f.runTool("deploy", a)
	f.verify("candidate", "publish")
	f.now = f.now.Add(6 * time.Minute)
	if _, err := f.runTool("deploy", a); err == nil {
		t.Fatal("resumed with expired approval")
	}
	if _, err := f.runTool("deploy", f.approval("deploy")); err != nil {
		t.Fatal(err)
	}
	f.verify("deployed", "publish", "5")
}

func TestReleaseAutomaticRollbackRefusesAliasDrift(t *testing.T) {
	f := newReleaseFixture(t)
	f.driftOnProbe = true
	_, _ = f.runTool("deploy", f.approval("deploy"))
	f.verify("rollbackUnverified", "publish", "5")
	if f.alias.Revision != "operator" || f.status()["rollback"] != nil {
		t.Fatal("offered or performed rollback after an operator changed the live alias")
	}
}

func TestReleaseRollbackRefusesAliasDrift(t *testing.T) {
	f := newReleaseFixture(t)
	if _, err := f.runTool("deploy", f.approval("deploy")); err != nil {
		t.Fatal(err)
	}
	a := f.approval("rollback")
	for field, replacement := range map[string]string{
		"candidateVersion": "3", "previousVersion": "1", "previousDigest": digest([]byte("old")),
		"aliasRevision": "alias-1", "artifact": digest([]byte("other")),
	} {
		bad := maps.Clone(a)
		bad[field] = replacement
		if _, err := f.runTool("rollback", bad); err == nil {
			t.Fatalf("accepted changed %s", field)
		}
	}
	f.alias.Revision = "other"
	_, _ = f.runTool("rollback", a)
	if !slices.Equal(f.writes, []string{"publish", "5"}) || f.alias.Revision != "other" {
		t.Fatalf("overwrote an operator change: alias %+v, writes %v", f.alias, f.writes)
	}
}
