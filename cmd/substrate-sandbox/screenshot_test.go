package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
)

func TestScreenshotCaptureAndRead(t *testing.T) {
	s := &workspaceStore{config: project{AllowExec: true, Worktree: &worktreeConfig{Runtime: runtimeDocker, Prepare: &preparation{}}}}
	s.guests = &preparedGuests{store: s}
	ctx := t.Context()
	const name = "preview.png"
	if err := s.allowCapture(ctx, workspaceArgs{Screenshot: name}); err != nil {
		t.Fatal(err)
	}
	for _, a := range []workspaceArgs{{Screenshot: "../preview.png"}, {Screenshot: "preview.txt"}, {Screenshot: name, Keep: true}} {
		if s.allowCapture(ctx, a) == nil {
			t.Fatal("accepted unsafe capture")
		}
	}
	secret := withVariables(ctx, newVariables([]machine.Variable{{Name: "KEY", Value: "secret", Secret: true}}))
	if s.allowCapture(secret, workspaceArgs{Screenshot: name}) == nil {
		t.Fatal("captured with a secret")
	}
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	w := &workspace{}
	out := result{changes: []draftChange{{name: name, mode: "100644", data: b.Bytes()}}}
	w.capture(&out, name)
	id := digest(w.Screenshot)
	if !strings.Contains(out.Output, id) || len(w.EditedPaths) != 0 || len(w.Screenshot) == 0 {
		t.Fatal("capture did not stay separate from edits")
	}
	reply, err := s.readScreenshot(w, workspaceArgs{Screenshot: id})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(reply.(mcp.LargeResult).Value.(map[string]any)["screenshotPNG"].([]byte), w.Screenshot) {
		t.Fatal("read different pixels")
	}
	for _, a := range []workspaceArgs{{Screenshot: "stale"}, {Screenshot: id, Path: name}, {Screenshot: id, Offset: 1}} {
		if _, err := s.readScreenshot(w, a); err == nil {
			t.Fatal("invalid image read")
		}
	}
	for _, bad := range []result{{ExitCode: 1, changes: out.changes}, {changes: []draftChange{{name: name, mode: "120000", data: b.Bytes()}}}, {changes: []draftChange{{name: name, mode: "100644", data: []byte("invalid")}}}} {
		w.Screenshot = b.Bytes()
		w.capture(&bad, name)
		if len(w.Screenshot) > 0 {
			t.Fatal("failed capture returned stale image")
		}
	}
}

func TestScreenshotFromPreparedCommand(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	scope := strings.Repeat("a", 64)
	cp := f.ready(scope)
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 12, 9))); err != nil {
		t.Fatal(err)
	}
	var command strings.Builder
	command.WriteString("printf '")
	for _, v := range b.Bytes() {
		fmt.Fprintf(&command, "\\%03o", v)
	}
	command.WriteString("' > shot.png")
	raw, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: command.String(), Screenshot: "shot.png"})
	if err != nil {
		t.Fatal(err)
	}
	result := plainAnswer(raw)
	cp.Revision = result["revision"].(int)
	if !strings.Contains(result["output"].(string), digest(b.Bytes())) {
		t.Fatal(result)
	}
	if d := f.delta(scope); len(d.Changed)+len(d.Deleted) > 0 {
		t.Fatal("capture changed the draft")
	}
	raw, err = f.call(scope, "workspace_read", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Screenshot: digest(b.Bytes())})
	if err != nil || !bytes.Equal(plainAnswer(raw)["screenshotPNG"].([]byte), b.Bytes()) {
		t.Fatalf("read: %v", err)
	}
}

func TestScreenshotAttachmentNeedsANewReview(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	scope := strings.Repeat("b", 64)
	cp := f.check(scope, f.ready(scope))
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 20, 40))); err != nil {
		t.Fatal(err)
	}
	w, err := f.store.load(scope)
	if err != nil {
		t.Fatal(err)
	}
	w.Screenshot = b.Bytes()
	if err := f.store.save(scope, w); err != nil {
		t.Fatal(err)
	}
	id := digest(b.Bytes())
	const name = "screenshots/portrait.png"
	attach := workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: name, Screenshot: id}
	for _, bad := range []workspaceArgs{
		{Path: "preview.png", Screenshot: id},
		{Path: "screenshots/../escape.png", Screenshot: id},
		{Path: name, Screenshot: "stale"},
		{Path: name, Screenshot: id, Executable: boolPtr(true)},
		{Path: name, Screenshot: id, Content: strPtr("other")},
		{Path: name, Screenshot: id, Delete: true},
	} {
		bad.Task, bad.Revision = cp.Task, cp.Revision
		if _, err := f.call(scope, "workspace_edit", bad); err == nil {
			t.Fatal("invalid attachment accepted")
		}
	}
	raw, err := f.call(scope, "workspace_edit", attach)
	if err != nil {
		t.Fatal(err)
	}
	edited := raw.(editedDraft)
	if edited.Verified || edited.Revision <= cp.Revision || edited.ScreenshotMarkdown != "![portrait](https://github.com/team/project/blob/substrate/"+cp.Task+"/"+name+"?raw=true)" {
		t.Fatalf("edit: %+v", edited)
	}
	cp = edited.checkpoint
	attach.Revision = cp.Revision
	if _, err := f.call(scope, "workspace_edit", attach); err == nil {
		t.Fatal("overwrote an existing screenshot")
	}
	if !bytes.Equal(f.delta(scope).Changed[name].Data, b.Bytes()) {
		t.Fatal("wrong screenshot in the draft")
	}
	raw, err = f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: name, Delete: true})
	if err != nil || len(f.delta(scope).Changed) > 0 {
		t.Fatalf("cannot undo attachment: %v", err)
	}
	attach.Revision = raw.(checkpoint).Revision
	raw, err = f.call(scope, "workspace_edit", attach)
	if err != nil {
		t.Fatal(err)
	}
	cp = f.check(scope, raw.(editedDraft).checkpoint)
	review, _ := f.diff(scope, cp)
	if !strings.Contains(review, "Screenshot PNG 20x40") || !strings.Contains(review, id) {
		t.Fatal(review)
	}
	pub := workspaceArgs{Task: cp.Task, Revision: cp.Revision, Review: strings.Replace(review, id, "changed", 1), Title: "Preview", Body: edited.ScreenshotMarkdown}
	if _, err := f.call(scope, "workspace_publish", pub); err == nil {
		t.Fatal("published with different screenshot evidence")
	}
	pub.Review = review
	if _, err := f.call(scope, "workspace_publish", pub); err != nil {
		t.Fatal(err)
	}
}
