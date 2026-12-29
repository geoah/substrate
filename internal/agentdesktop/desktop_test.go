package agentdesktop

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/mcp"
)

const testScope = "abcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcdabcd"

type fakeGuest struct {
	view               snapshot
	action             operation
	blocked            chan struct{}
	removed            chan struct{}
	stepErr, removeErr error
}

func (f *fakeGuest) start(context.Context, string, string) error { return nil }
func (f *fakeGuest) remove(string) error {
	if f.removed != nil {
		close(f.removed)
	}
	return f.removeErr
}

func (f *fakeGuest) step(ctx context.Context, _ string, in operation) (snapshot, error) {
	if f.blocked != nil {
		close(f.blocked)
		select {
		case <-ctx.Done():
			return snapshot{}, ctx.Err()
		case <-f.removed:
		}
	}
	if in.Action == "observe" {
		return f.view, f.stepErr
	}
	f.action = in
	return snapshot{Applied: true, Stale: f.view.Stale}, f.stepErr
}

type desktopClient struct {
	tools     map[string]mcp.Tool
	id, scope string
}

func client(w *worker) *desktopClient {
	c := &desktopClient{tools: map[string]mcp.Tool{}, scope: testScope}
	for _, tool := range w.tools() {
		c.tools[tool.Name] = tool
	}
	return c
}

func (c *desktopClient) call(ctx context.Context, method string, args map[string]any) (map[string]any, error) {
	params := map[string]any{"_scope": c.scope}
	if method != "start" {
		params["session"] = c.id
	}
	for k, v := range args {
		params[k] = v
	}
	data, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	res, err := c.tools["desktop_"+method].Run(ctx, nil, data)
	if err != nil {
		return nil, err
	}
	out := res.(map[string]any)
	if method == "start" {
		c.id = out["session"].(string)
	}
	return out, nil
}

func (c *desktopClient) must(t *testing.T, method string, args map[string]any) map[string]any {
	t.Helper()
	out, err := c.call(t.Context(), method, args)
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	return out
}

func TestDesktopGrantsAndFreshness(t *testing.T) {
	t.Parallel()
	if _, err := New("desktop:latest"); err == nil {
		t.Fatal("accepted a mutable image tag")
	}
	f := &fakeGuest{view: snapshot{Buttons: []string{"7"}, Display: "0", Digest: testScope}}
	w := &worker{guest: f}
	c := client(w)
	for _, tool := range c.tools {
		raw, _ := json.Marshal(tool.Input)
		if strings.Contains(string(raw), "_scope") || tool.Hints.ReadOnly != (tool.Name == "desktop_observe") {
			t.Errorf("unexpected %s schema or effect", tool.Name)
		}
	}
	for _, args := range []map[string]any{{"app": "terminal"}, {"app": "calculator", "_scope": ""}, {"app": "editor", "script": "x"}} {
		if _, err := c.call(t.Context(), "start", args); err == nil {
			t.Fatal("accepted invalid start")
		}
	}
	start := map[string]any{"app": "calculator"}
	duplicate := []byte(`{"_scope":"` + testScope + `","app":"editor","app":"calculator"}`)
	if _, err := c.tools["desktop_start"].Run(t.Context(), nil, duplicate); err == nil {
		t.Fatal("accepted duplicate app names")
	}
	c.must(t, "start", start)
	if _, err := c.call(t.Context(), "start", start); err == nil {
		t.Fatal("second desktop started")
	}
	for _, method := range []string{"observe", "stop"} {
		if _, err := c.call(t.Context(), method, map[string]any{"_scope": strings.Repeat("d", 64)}); !errors.Is(err, errMissing) {
			t.Fatal("wrong scope", method, err)
		}
	}
	click := map[string]any{"observation": c.must(t, "observe", nil)["observation"], "action": "click", "target": 1, "label": "7"}
	fresh := c.must(t, "observe", nil)["observation"]
	if _, err := c.call(t.Context(), "action", click); !errors.Is(err, errStale) {
		t.Fatal("accepted old observation")
	}
	click["observation"] = fresh
	click["label"] = "8"
	if _, err := c.call(t.Context(), "action", click); err == nil {
		t.Fatal("accepted misleading button")
	}
	click["label"] = "7"
	w.active.validUntil = time.Now().Add(-time.Second)
	if _, err := c.call(t.Context(), "action", click); !errors.Is(err, errStale) {
		t.Fatal("accepted expired observation")
	}
	click["observation"] = c.must(t, "observe", nil)["observation"]
	f.view.Stale = true
	if _, err := c.call(t.Context(), "action", click); !errors.Is(err, errStale) {
		t.Fatal("accepted changed frame")
	}
	f.view.Stale = false
	click["observation"] = c.must(t, "observe", nil)["observation"]
	c.must(t, "action", click)
	if f.action.Prior != testScope || f.action.ValidUntil <= time.Now().UnixMilli() || f.action.Label != "7" {
		t.Fatal("action did not bind to the inspected frame")
	}
	if _, err := c.call(t.Context(), "action", click); !errors.Is(err, errStale) {
		t.Fatal("accepted replay")
	}
	c.must(t, "stop", nil)
	for _, method := range []string{"observe", "action"} {
		var args map[string]any
		if method == "action" {
			args = click
		}
		if _, err := c.call(t.Context(), method, args); !errors.Is(err, errMissing) {
			t.Fatal("stopped session remained usable", err)
		}
	}
}

func TestDesktopStopReceipt(t *testing.T) {
	t.Parallel()
	w := &worker{guest: &fakeGuest{}}
	c := client(w)
	start := map[string]any{"app": "editor"}
	c.must(t, "start", start)
	old := map[string]any{"session": c.id}
	c.must(t, "stop", nil)
	c.must(t, "start", start)
	liveID := c.id
	if c.must(t, "stop", old)["stopped"] != true || w.active == nil || w.active.id != liveID {
		t.Fatal("retrying a lost reply affected the next session")
	}
	if _, err := c.call(t.Context(), "stop", map[string]any{"session": old["session"], "_scope": strings.Repeat("d", 64)}); !errors.Is(err, errMissing) {
		t.Fatal("another task could read the receipt")
	}
	c.must(t, "stop", nil)
	w.stopped[1].expires = time.Now().Add(-time.Second)
	if _, err := c.call(t.Context(), "stop", nil); !errors.Is(err, errMissing) {
		t.Fatal("expired stop receipt still available")
	}
	for range len(w.stopped) - 1 {
		c.must(t, "start", start)
		c.must(t, "stop", nil)
	}
	if _, err := c.call(t.Context(), "stop", old); !errors.Is(err, errMissing) {
		t.Fatal("old receipt not evicted")
	}
}

func TestEditorRedactionAndLimits(t *testing.T) {
	t.Parallel()
	f := &fakeGuest{view: snapshot{Digest: testScope, Display: "private document", Characters: 16, Buttons: []string{"private"}}}
	w := &worker{guest: f}
	c := client(w)
	c.must(t, "start", map[string]any{"app": "editor"})
	view := c.must(t, "observe", nil)
	raw, _ := json.Marshal(view)
	if strings.Contains(string(raw), "private") || strings.Contains(string(raw), testScope) || view["characters"] != 16 {
		t.Fatalf("unsafe observation: %s", raw)
	}
	for _, op := range []map[string]any{
		{"action": "key", "key": "ctrl+o"},
		{"action": "type", "text": "x\ny"},
		{"action": "type", "text": strings.Repeat("a", 257)},
		{"action": "click", "target": 1, "label": "7"},
		{"action": "type", "text": "foo", "key": "Home"},
		{"action": "type", "text": "foo", "prior": "digest"},
	} {
		op["observation"] = view["observation"]
		if _, err := c.call(t.Context(), "action", op); err == nil {
			t.Fatal("invalid editor input accepted")
		}
	}
	f.stepErr = errors.New("private detail")
	if _, err := c.call(t.Context(), "action", map[string]any{"observation": view["observation"], "action": "key", "key": "Return"}); err == nil || strings.Contains(err.Error(), "private") || w.active != nil {
		t.Fatal("uncertain action did not invalidate the session or leaked a guest error")
	}
}

func TestDesktopStopInterruptsObservation(t *testing.T) {
	t.Parallel()
	f := &fakeGuest{view: snapshot{Digest: testScope}, blocked: make(chan struct{}), removed: make(chan struct{})}
	w := &worker{guest: f}
	c := client(w)
	c.must(t, "start", map[string]any{"app": "editor"})
	done := make(chan error, 1)
	go func() { _, err := c.call(t.Context(), "observe", nil); done <- err }()
	<-f.blocked
	c.must(t, "stop", nil)
	if err := <-done; !errors.Is(err, errMissing) {
		t.Fatal("observation outlived stop", err)
	}
}

func TestDesktopExpiryAndCleanupFailure(t *testing.T) {
	t.Parallel()
	f := &fakeGuest{removeErr: errors.New("daemon unavailable")}
	w := &worker{guest: f}
	c := client(w)
	c.must(t, "start", map[string]any{"app": "editor"})
	if _, err := c.call(t.Context(), "stop", nil); err == nil {
		t.Fatal("reported unconfirmed removal as complete")
	}
	if _, err := c.call(t.Context(), "observe", nil); !errors.Is(err, errMissing) {
		t.Fatal("access survived removal failure")
	}
	f.removeErr = nil
	f.removed = make(chan struct{})
	w.active.timer.Reset(time.Millisecond)
	select {
	case <-f.removed:
	case <-time.After(time.Second):
		t.Fatal("expiry did not clean up guest")
	}
	if _, err := c.call(t.Context(), "observe", nil); !errors.Is(err, errMissing) {
		t.Fatal("expired session accessible")
	}
}

func TestDesktopDockerIsolation(t *testing.T) {
	t.Parallel()
	args := containerArgs("image", "name", "editor")
	for _, arg := range []string{"--network=none", "--cap-drop=ALL", "--read-only", "--user=65532:65532", "--security-opt=no-new-privileges", "--pull=never", "--log-driver=none", "--entrypoint=/usr/bin/timeout", "600", "--memory=512m", "--env=HTTP_PROXY="} {
		if !slices.Contains(args, arg) {
			t.Errorf("missing %s", arg)
		}
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "--mount") || strings.HasPrefix(arg, "--volume") || arg == "-v" {
			t.Fatal("host mount", arg)
		}
	}
}

// Set this image ID to run the two real applications built by Dockerfile.
func TestDesktopGuest(t *testing.T) {
	image := os.Getenv("SUBSTRATE_TEST_DESKTOP_IMAGE")
	if image == "" {
		t.Skip("set SUBSTRATE_TEST_DESKTOP_IMAGE to a local desktop image ID")
	}
	if !imageID.MatchString(image) {
		t.Fatal("expected local sha256 image ID")
	}
	w := &worker{guest: dockerGuest{image: image}}
	c := client(w)
	t.Cleanup(func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.active != nil {
			_ = w.stop(w.active)
		}
	})
	c.must(t, "start", map[string]any{"app": "calculator"})
	for _, label := range []string{"1", "+", "2", "="} {
		view := c.must(t, "observe", nil)
		var target any
		for _, button := range view["controls"].([]map[string]any) {
			if button["label"] == label {
				target = button["target"]
			}
		}
		c.must(t, "action", map[string]any{"observation": view["observation"], "action": "click", "target": target, "label": label})
	}
	if got := c.must(t, "observe", nil)["display"]; got != "3" {
		t.Fatalf("calculator returned %v", got)
	}
	// Even if the worker has a valid ticket, the guest rejects a stale
	// semantic frame immediately before sending input.
	w.active.digest = testScope
	if _, err := c.call(t.Context(), "action", map[string]any{"observation": w.active.observation, "action": "click", "target": 1, "label": w.active.buttons[0]}); !errors.Is(err, errStale) {
		t.Fatal("guest accepted a stale frame", err)
	}
	c.must(t, "stop", nil)
	c.must(t, "start", map[string]any{"app": "editor"})
	view := c.must(t, "observe", nil)
	c.must(t, "action", map[string]any{"observation": view["observation"], "action": "type", "text": "hello"})
	view = c.must(t, "observe", nil)
	if view["characters"] != 5 {
		t.Fatalf("editor count %v", view["characters"])
	}
	c.must(t, "action", map[string]any{"observation": view["observation"], "action": "key", "key": "BackSpace"})
	if got := c.must(t, "observe", nil)["characters"]; got != 4 {
		t.Fatalf("editor count %v", got)
	}
	c.must(t, "stop", nil)
}

func TestEveryWorkToolDeclaresATitleAndALine(t *testing.T) {
	for _, tool := range (&worker{}).tools() {
		if tool.Title == "" || tool.Line == nil {
			t.Errorf("%s has no title or no line", tool.Name)
			continue
		}
		if err := tool.Line.Check(tool.Input); err != nil {
			t.Errorf("%s: %v", tool.Name, err)
		}
	}
}
