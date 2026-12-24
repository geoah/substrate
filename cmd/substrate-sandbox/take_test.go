package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
)

var (
	takingScope = strings.Repeat("a", 64)
	helperScope = strings.Repeat("b", 64)
)

func (f *worktreeFixture) take(cp checkpoint) (tookDraft, error) {
	f.t.Helper()
	raw, err := f.call(takingScope, "workspace_take", workspaceArgs{Task: cp.Task, Revision: cp.Revision, From: helperScope})
	if err != nil {
		return tookDraft{}, err
	}
	return raw.(tookDraft), nil
}

func (f *worktreeFixture) mustTake(cp checkpoint) tookDraft {
	f.t.Helper()
	took, err := f.take(cp)
	if err != nil {
		f.t.Fatal(err)
	}
	return took
}

func (f *worktreeFixture) remove(scope string, cp checkpoint, name string) checkpoint {
	f.t.Helper()
	raw, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: name, Delete: true})
	if err != nil {
		f.t.Fatal(err)
	}
	return raw.(checkpoint)
}

// draft is what is saved of a draft, nil without one.
func (f *worktreeFixture) draft(scope string) *workspace {
	f.t.Helper()
	w, err := f.store.load(scope)
	if err != nil {
		f.t.Fatal(err)
	}
	return w
}

// text is a file of a draft's checkout, "" without one.
func (f *worktreeFixture) text(scope, name string) string {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.store.worktreePath(f.draft(scope).slot(scope)), name))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		f.t.Fatal(err)
	}
	return string(data)
}

// gone tells whether nothing is left of a draft.
func (f *worktreeFixture) gone(scope string) bool {
	f.t.Helper()
	left, err := filepath.Glob(filepath.Join(f.stateDir, "*"+scope+"*"))
	if err != nil {
		f.t.Fatal(err)
	}
	return len(left) == 0
}

// numbered is a file with room for two changes that do not touch.
func numbered(change map[int]string) string {
	var b strings.Builder
	for i := range 30 {
		if line, ok := change[i]; ok {
			b.WriteString(line)
			continue
		}
		fmt.Fprintf(&b, "step %d\n", i)
	}
	return b.String()
}

func TestTakeBringsTheWholeDraftOfAHelper(t *testing.T) {
	t.Parallel()
	f := newWorktreeFixture(t, true, ".")
	cp := f.edit(takingScope, f.open(takingScope), "own.txt", "mine\n")
	cp = f.check(takingScope, cp)
	helper := f.edit(helperScope, f.open(helperScope), "README.md", "# Kitchen\n")
	helper = f.edit(helperScope, helper, "docs/salt/how.md", "A pinch.\n")
	helper = f.remove(helperScope, helper, "src/app.go")
	raw, err := f.call(helperScope, "workspace_edit", workspaceArgs{Task: helper.Task, Revision: helper.Revision, Path: "tool.sh", Content: strPtr("#!/bin/sh\n"), Executable: boolPtr(true)})
	if err != nil {
		t.Fatal(err)
	}
	helper = raw.(checkpoint)
	raw, err = f.call(helperScope, "workspace_edit", workspaceArgs{Task: helper.Task, Revision: helper.Revision, Path: "src/run.sh", Content: strPtr("#!/bin/sh\necho ok\n"), Executable: boolPtr(false)})
	if err != nil {
		t.Fatal(err)
	}
	helper = raw.(checkpoint)

	took := f.mustTake(cp)
	want := []string{"README.md", "docs/salt/how.md", "src/app.go", "src/run.sh", "tool.sh"}
	if !slices.Equal(took.Files, want) || len(took.Merged) != 0 || took.HelperTask != helper.Task || !strings.Contains(took.Note, "workspace_check on the whole") {
		t.Errorf("the answer is %+v", took)
	}
	if took.Task != cp.Task || took.Revision != cp.Revision+1 || took.Edits != cp.Edits+1 || took.Phase != "edited" || took.Verified || took.OutputDigest != "" {
		t.Errorf("the draft is at %+v after %+v", took.checkpoint, cp)
	}
	if _, err := json.Marshal(took); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"own.txt": "mine\n", "README.md": "# Kitchen\n", "docs/salt/how.md": "A pinch.\n", "src/app.go": "", "tool.sh": "#!/bin/sh\n"} {
		if got := f.text(takingScope, name); got != text {
			t.Errorf("%s holds %q, want %q", name, got, text)
		}
	}
	delta, err := f.store.worktreeDelta(t.Context(), takingScope, f.draft(takingScope))
	if err != nil {
		t.Fatal(err)
	}
	if !delta.Changed["tool.sh"].Executable || delta.Changed["src/run.sh"].Executable || !delta.OriginalChanged["src/run.sh"].Executable || !slices.Equal(delta.Deleted, []string{"src/app.go"}) {
		t.Errorf("modes or deletions were lost: %+v", delta)
	}
	if !f.gone(helperScope) {
		t.Error("the helper's draft is still there")
	}
	if _, err := f.call(helperScope, "workspace_edit", workspaceArgs{Task: helper.Task, Revision: helper.Revision, Path: "late.txt", Content: strPtr("late")}); !errors.Is(err, errStale) {
		t.Errorf("the helper works on in a draft that ended: %v", err)
	}
	f.check(takingScope, took.checkpoint)

	// An answer can get lost, and the call come again.
	again := f.mustTake(f.draft(takingScope).checkpoint)
	if len(again.Files) != 0 || again.HelperTask != helper.Task || !again.Verified || !strings.Contains(again.Note, "taken before") {
		t.Errorf("a second take answers %+v", again)
	}
}

// A helper that opened its draft later stands on a newer base. What the base
// did meanwhile is no change of the helper's.
func TestTakeMergesOverDifferentBases(t *testing.T) {
	t.Parallel()
	for _, later := range []string{"the helper's", "the caller's"} {
		t.Run(later+" base is newer", func(t *testing.T) {
			t.Parallel()
			f := newWorktreeFixture(t, true, ".")
			first := f.commit(map[string]string{"steps.txt": numbered(nil), "other.txt": "old\n"})
			f.baseSHA = first
			open := func(scope string) checkpoint { f.t.Helper(); return f.open(scope) }
			move := func() {
				f.baseSHA = f.commit(map[string]string{"steps.txt": numbered(map[int]string{14: "wait\n"}), "other.txt": "new\n"})
			}
			var cp, helper checkpoint
			if later == "the helper's" {
				cp = open(takingScope)
				move()
				helper = open(helperScope)
			} else {
				helper = open(helperScope)
				move()
				cp = open(takingScope)
			}
			own, theirs := map[int]string{2: "boil\n"}, map[int]string{27: "serve\n"}
			if later == "the helper's" {
				theirs[14] = "wait\n"
			} else {
				own[14] = "wait\n"
			}
			cp = f.edit(takingScope, cp, "steps.txt", numbered(own))
			if _, err := f.call(helperScope, "workspace_edit", workspaceArgs{Task: helper.Task, Revision: helper.Revision, Path: "steps.txt", Content: strPtr(numbered(theirs)), Executable: boolPtr(true)}); err != nil {
				t.Fatal(err)
			}
			took := f.mustTake(cp)
			if !slices.Equal(took.Files, []string{"steps.txt"}) || !slices.Equal(took.Merged, took.Files) || took.SHA != cp.SHA {
				t.Errorf("the answer is %+v", took)
			}
			if delta, err := f.store.worktreeDelta(t.Context(), takingScope, f.draft(takingScope)); err != nil || !delta.Changed["steps.txt"].Executable {
				t.Errorf("the merge lost the executable bit, %v", err)
			}
			delete(theirs, 14)
			theirs[2] = "boil\n"
			if own[14] != "" {
				theirs[14] = own[14]
			}
			if got := f.text(takingScope, "steps.txt"); got != numbered(theirs) {
				t.Errorf("the merged file is\n%s", got)
			}
			if got, want := f.text(takingScope, "other.txt"), map[bool]string{true: "old\n", false: "new\n"}[cp.SHA == first]; got != want {
				t.Errorf("a file that only the base changed holds %q, want %q", got, want)
			}
		})
	}
}

// Where the two do not fit, the caller learns what the helper did there, can
// settle it, and has lost nothing.
func TestTakeRefusesWhatDoesNotFit(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		own, theirs func(f *worktreeFixture, scope string, cp checkpoint) checkpoint
		settle      func(f *worktreeFixture, scope string, cp checkpoint) checkpoint
		file        string
		says        []string
	}{
		"the same line": {
			own: func(f *worktreeFixture, s string, cp checkpoint) checkpoint {
				return f.edit(s, cp, "steps.txt", numbered(map[int]string{4: "fry\n"}))
			},
			theirs: func(f *worktreeFixture, s string, cp checkpoint) checkpoint {
				return f.edit(s, cp, "steps.txt", numbered(map[int]string{4: "steam\n"}))
			},
			settle: func(f *worktreeFixture, s string, cp checkpoint) checkpoint {
				return f.edit(s, cp, "steps.txt", numbered(nil))
			},
			file: "steps.txt", says: []string{"both changed the same lines", `- "step 4"`, `+ "steam"`},
		},
		"a new file of one name": {
			own: func(f *worktreeFixture, s string, cp checkpoint) checkpoint {
				return f.edit(s, cp, "notes.txt", "salt\n")
			},
			theirs: func(f *worktreeFixture, s string, cp checkpoint) checkpoint {
				return f.edit(s, cp, "notes.txt", "pepper\n")
			},
			settle: func(f *worktreeFixture, s string, cp checkpoint) checkpoint { return f.remove(s, cp, "notes.txt") },
			file:   "notes.txt", says: []string{"both drafts have a new file", `+ "pepper"`},
		},
		"changed and deleted": {
			own: func(f *worktreeFixture, s string, cp checkpoint) checkpoint {
				return f.edit(s, cp, "steps.txt", numbered(map[int]string{4: "fry\n"}))
			},
			theirs: func(f *worktreeFixture, s string, cp checkpoint) checkpoint { return f.remove(s, cp, "steps.txt") },
			settle: func(f *worktreeFixture, s string, cp checkpoint) checkpoint { return f.remove(s, cp, "steps.txt") },
			file:   "steps.txt", says: []string{"the helper deleted it, and it changed here", `"steps.txt": deleted`},
		},
		"deleted and changed": {
			own: func(f *worktreeFixture, s string, cp checkpoint) checkpoint { return f.remove(s, cp, "steps.txt") },
			theirs: func(f *worktreeFixture, s string, cp checkpoint) checkpoint {
				return f.edit(s, cp, "steps.txt", numbered(map[int]string{4: "steam\n"}))
			},
			settle: func(f *worktreeFixture, s string, cp checkpoint) checkpoint {
				return f.edit(s, cp, "steps.txt", numbered(nil))
			},
			file: "steps.txt", says: []string{"it is not here any more", `+ "steam"`},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newWorktreeFixture(t, true, ".")
			f.baseSHA = f.commit(map[string]string{"steps.txt": numbered(nil)})
			cp := tc.own(f, takingScope, f.open(takingScope))
			cp = f.check(takingScope, cp)
			// This one fits, and must not come alone.
			helper := f.edit(helperScope, f.open(helperScope), "fits.txt", "fits\n")
			helper = tc.theirs(f, helperScope, helper)
			ours, theirs := f.text(takingScope, tc.file), f.text(helperScope, tc.file)

			_, err := f.take(cp)
			if err == nil {
				t.Fatal("a change was overwritten")
			}
			for _, say := range append(tc.says, "nothing was taken", tc.file) {
				if !strings.Contains(err.Error(), say) {
					t.Errorf("the refusal does not say %q:\n%v", say, err)
				}
			}
			if strings.Contains(err.Error(), "fits.txt") {
				t.Errorf("the refusal names a file that fits:\n%v", err)
			}
			if w := f.draft(takingScope); w.Revision != cp.Revision || !w.Verified || f.text(takingScope, tc.file) != ours || f.text(takingScope, "fits.txt") != "" {
				t.Errorf("the draft changed: %+v", w.checkpoint)
			}
			if w := f.draft(helperScope); w.Revision != helper.Revision || f.text(helperScope, tc.file) != theirs {
				t.Errorf("the helper's draft changed: %+v", w.checkpoint)
			}
			took := f.mustTake(tc.settle(f, takingScope, cp))
			if f.text(takingScope, tc.file) != theirs || f.text(takingScope, "fits.txt") != "fits\n" || !f.gone(helperScope) {
				t.Errorf("after it was settled: %+v", took)
			}
		})
	}
}

// A refusal has to fit what a conversation reads of one.
func TestTakeRefusalIsBounded(t *testing.T) {
	t.Parallel()
	f := newWorktreeFixture(t, true, ".")
	cp, helper := f.open(takingScope), f.open(helperScope)
	long := strings.Repeat("a line of the helper's with some length to it\n", 1200)
	for i := range 6 {
		name := fmt.Sprintf("part%d.txt", i)
		cp = f.edit(takingScope, cp, name, "mine\n")
		text := long
		if i == 3 {
			text = "short\n"
		}
		helper = f.edit(helperScope, helper, name, text)
	}
	_, err := f.take(cp)
	if err == nil || len(err.Error()) > 20<<10 {
		t.Fatalf("%d bytes", len(fmt.Sprint(err)))
	}
	for _, say := range []string{"part0.txt", "part5.txt", `+ "short"`, "Too long to show here: part0.txt, part1.txt, part2.txt, part4.txt, part5.txt"} {
		if !strings.Contains(err.Error(), say) {
			t.Errorf("it does not say %q:\n%.3000v", say, err)
		}
	}
}

func TestTakeRefusals(t *testing.T) {
	t.Parallel()
	type drafts struct {
		*worktreeFixture
		cp, helper checkpoint
	}
	change := func(d *drafts, scope string, edit func(*workspace)) {
		d.t.Helper()
		w := d.draft(scope)
		edit(w)
		if err := d.store.save(scope, w); err != nil {
			d.t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		set  func(d *drafts, a *workspaceArgs)
		says string
	}{
		"an older server":              {func(_ *drafts, a *workspaceArgs) { a.From, a.Thread = "", "thread7" }, "older than this sandbox"},
		"no scope":                     {func(_ *drafts, a *workspaceArgs) { a.From = "../" + helperScope }, "does not say whose draft"},
		"the draft itself":             {func(_ *drafts, a *workspaceArgs) { a.From = takingScope }, "the draft itself"},
		"an older revision":            {func(_ *drafts, a *workspaceArgs) { a.Revision-- }, "Read workspace_status"},
		"another task":                 {func(_ *drafts, a *workspaceArgs) { a.Task = strings.Repeat("9", 32) }, "task missing"},
		"no draft":                     {func(_ *drafts, a *workspaceArgs) { a.From = strings.Repeat("c", 64) }, "has no draft here"},
		"an expired draft":             {func(d *drafts, _ *workspaceArgs) { change(d, helperScope, func(w *workspace) { w.ExpiresAt = d.now }) }, "has no draft here"},
		"a command of the helper runs": {func(d *drafts, _ *workspaceArgs) { d.store.addJobLocked(&pendingCheck{scope: helperScope}) }, "runs or waits in line"},
		"a call of the helper runs":    {func(d *drafts, _ *workspaceArgs) { d.store.setInFlight(helperScope, true) }, "runs or waits in line"},
		"a command of its own runs":    {func(d *drafts, _ *workspaceArgs) { d.store.addJobLocked(&pendingCheck{scope: takingScope}) }, "check in progress"},
		"an edit cut off halfway": {func(d *drafts, _ *workspaceArgs) {
			change(d, helperScope, func(w *workspace) { w.Phase = "edit interrupted" })
		}, "cut off halfway"},
		"a draft that is discarded": {func(d *drafts, _ *workspaceArgs) {
			change(d, helperScope, func(w *workspace) { w.Phase = cleanupPending })
		}, "being discarded"},
		"a helper's conflicts": {func(d *drafts, _ *workspaceArgs) {
			change(d, helperScope, func(w *workspace) { w.Conflicts = []string{"README.md"} })
		}, "conflicts with a newer base"},
		"conflicts of its own": {func(d *drafts, _ *workspaceArgs) {
			change(d, takingScope, func(w *workspace) { w.Conflicts = []string{"README.md"} })
		}, "resolve every conflicting path"},
		"a pull request of the helper": {func(d *drafts, _ *workspaceArgs) { d.publish(helperScope, d.check(helperScope, d.helper)) }, "a pull request of its own"},
		"a publication on its way": {func(d *drafts, a *workspaceArgs) {
			cp := d.check(takingScope, d.cp)
			d.publish(takingScope, cp)
			a.Revision = cp.Revision
		}, "This patch is frozen"},
		"no edit left": {func(d *drafts, _ *workspaceArgs) { change(d, takingScope, func(w *workspace) { w.Edits = maxEdits }) }, "no edit left"},
		"a path that no draft may edit": {func(d *drafts, _ *workspaceArgs) {
			if err := os.WriteFile(filepath.Join(d.store.worktreePath(helperScope), ".github/workflows/ci.yml"), []byte("name: mine\n"), 0o600); err != nil {
				d.t.Fatal(err)
			}
			change(d, helperScope, func(w *workspace) { w.EditedPaths[".github/workflows/ci.yml"] = true })
		}, "outside editable scope"},
		"more than a draft holds": {func(d *drafts, _ *workspaceArgs) {
			for scope, dir := range map[string]string{takingScope: "own", helperScope: "theirs"} {
				change(d, scope, func(w *workspace) {
					for i := range 9 {
						name := fmt.Sprintf("%s%d.txt", dir, i)
						if err := os.WriteFile(filepath.Join(d.store.worktreePath(scope), name), bytes.Repeat([]byte("x"), agentgithub.MaxFileBytes), 0o600); err != nil {
							d.t.Fatal(err)
						}
						w.EditedPaths[name] = true
					}
				})
			}
		}, "total byte limit"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := &drafts{worktreeFixture: newWorktreeFixture(t, true, ".")}
			d.cp = d.edit(takingScope, d.open(takingScope), "own.txt", "mine\n")
			d.helper = d.edit(helperScope, d.open(helperScope), "theirs.txt", "theirs\n")
			a := workspaceArgs{Task: d.cp.Task, Revision: d.cp.Revision, From: helperScope}
			tc.set(d, &a)
			before, err := os.ReadFile(filepath.Join(d.stateDir, takingScope+".task"))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.call(takingScope, "workspace_take", a); err == nil || !strings.Contains(err.Error(), tc.says) {
				t.Fatalf("got %v, want %q", err, tc.says)
			}
			after, err := os.ReadFile(filepath.Join(d.stateDir, takingScope+".task"))
			if err != nil || !bytes.Equal(before, after) {
				t.Errorf("a refused take changed the draft, %v", err)
			}
			if _, err := os.Stat(d.store.worktreePath(takingScope + alternateSuffix)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("a checkout is left: %v", err)
			}
			if name != "an expired draft" {
				if data, err := os.ReadFile(filepath.Join(d.store.worktreePath(helperScope), "theirs.txt")); err != nil || string(data) != "theirs\n" {
					t.Errorf("the helper's work is gone: %q, %v", data, err)
				}
			}
		})
	}
}

func TestTakeOfAnEmptyDraftEndsIt(t *testing.T) {
	t.Parallel()
	for name, prepare := range map[string]func(f *worktreeFixture, cp checkpoint){
		"without a change": func(*worktreeFixture, checkpoint) {},
		"with a change that is here already": func(f *worktreeFixture, cp checkpoint) {
			f.edit(helperScope, cp, "own.txt", "mine\n")
		},
		"with a change taken back": func(f *worktreeFixture, cp checkpoint) {
			f.remove(helperScope, f.edit(helperScope, cp, "new.txt", "new\n"), "new.txt")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newWorktreeFixture(t, true, ".")
			cp := f.check(takingScope, f.edit(takingScope, f.open(takingScope), "own.txt", "mine\n"))
			prepare(f, f.open(helperScope))
			took := f.mustTake(cp)
			if len(took.Files) != 0 || took.Revision != cp.Revision || !took.Verified || !strings.Contains(took.Note, "changed no file") {
				t.Errorf("the answer is %+v", took)
			}
			if !f.gone(helperScope) {
				t.Error("the helper's draft is still there")
			}
			if f.text(takingScope, "own.txt") != "mine\n" {
				t.Error("the draft lost its own change")
			}
		})
	}
}

// At no moment does a stop of the worker lose what the helper did: until one
// rename it is in the helper's draft, from then on in the caller's.
func TestTakeSurvivesAStop(t *testing.T) {
	t.Parallel()
	start := func(t *testing.T) (f *worktreeFixture, cp, helper checkpoint) {
		f = newWorktreeFixture(t, true, ".")
		cp = f.check(takingScope, f.edit(takingScope, f.open(takingScope), "own.txt", "mine\n"))
		helper = f.edit(helperScope, f.open(helperScope), "theirs.txt", "theirs\n")
		return f, cp, helper
	}
	untouched := func(t *testing.T, f *worktreeFixture, cp, helper checkpoint) {
		t.Helper()
		if w := f.draft(takingScope); w.Revision != cp.Revision || !w.Verified || len(w.Took) != 0 || f.text(takingScope, "own.txt") != "mine\n" || f.text(takingScope, "theirs.txt") != "" {
			t.Errorf("the draft is half taken: %+v", w)
		}
		if w := f.draft(helperScope); w == nil || w.Revision != helper.Revision || f.text(helperScope, "theirs.txt") != "theirs\n" {
			t.Errorf("the helper's work is lost: %+v", w)
		}
	}

	t.Run("before it is saved", func(t *testing.T) {
		t.Parallel()
		f, cp, helper := start(t)
		// The clock is read once more when the new checkout is complete.
		f.store.now = func() time.Time {
			if data, err := os.ReadFile(filepath.Join(f.store.worktreePath(takingScope+alternateSuffix), "theirs.txt")); err == nil && string(data) == "theirs\n" {
				panic("stopped")
			}
			return f.now
		}
		func() {
			defer func() {
				if got := recover(); got != "stopped" {
					t.Fatalf("it went on: %v", got)
				}
			}()
			_, _ = f.take(cp)
		}()
		f.restart()
		f.store.tend(t.Context())
		untouched(t, f, cp, helper)
		if took := f.mustTake(cp); !slices.Equal(took.Files, []string{"theirs.txt"}) || !f.gone(helperScope) {
			t.Errorf("the next try: %+v", took)
		}
	})

	t.Run("a checkpoint that cannot be saved", func(t *testing.T) {
		t.Parallel()
		f, cp, helper := start(t)
		pending := filepath.Join(f.stateDir, takingScope+".pending")
		if err := os.Mkdir(pending, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := f.take(cp); err == nil {
			t.Fatal("it says that it took what it could not save")
		}
		if err := os.Remove(pending); err != nil {
			t.Fatal(err)
		}
		untouched(t, f, cp, helper)
	})

	// The helper's draft cannot be marked as ending, so it stays as a stop right
	// after the rename leaves it.
	saved := func(t *testing.T) (*worktreeFixture, checkpoint) {
		f, cp, _ := start(t)
		pending := filepath.Join(f.stateDir, helperScope+".pending")
		if err := os.Mkdir(pending, 0o700); err != nil {
			t.Fatal(err)
		}
		if took := f.mustTake(cp); !slices.Equal(took.Files, []string{"theirs.txt"}) {
			t.Fatalf("the answer is %+v", took)
		}
		if err := os.Remove(pending); err != nil {
			t.Fatal(err)
		}
		f.restart()
		if f.text(takingScope, "own.txt") != "mine\n" || f.text(takingScope, "theirs.txt") != "theirs\n" || f.gone(helperScope) {
			t.Fatal("this is not how a stop after the rename leaves it")
		}
		return f, f.draft(takingScope).checkpoint
	}
	t.Run("after it is saved", func(t *testing.T) {
		t.Parallel()
		f, cp := saved(t)
		f.store.tend(t.Context())
		if !f.gone(helperScope) {
			t.Error("the helper's draft stays")
		}
		if w := f.draft(takingScope); w.Revision != cp.Revision || f.text(takingScope, "theirs.txt") != "theirs\n" {
			t.Errorf("the draft changed: %+v", w.checkpoint)
		}
	})
	t.Run("after it is saved, and taken again", func(t *testing.T) {
		t.Parallel()
		f, cp := saved(t)
		if took := f.mustTake(cp); took.Revision != cp.Revision || !strings.Contains(took.Note, "taken before") || !f.gone(helperScope) {
			t.Errorf("the answer is %+v", took)
		}
	})
	t.Run("a helper that went on", func(t *testing.T) {
		t.Parallel()
		f, cp := saved(t)
		f.edit(helperScope, f.draft(helperScope).checkpoint, "more.txt", "more\n")
		f.store.tend(t.Context())
		if f.text(helperScope, "more.txt") != "more\n" {
			t.Fatal("the helper's later work is lost")
		}
		if took := f.mustTake(cp); !slices.Equal(took.Files, []string{"more.txt"}) || !f.gone(helperScope) {
			t.Errorf("the answer is %+v", took)
		}
	})
	t.Run("a checkout that cannot be removed", func(t *testing.T) {
		t.Parallel()
		f, cp, _ := start(t)
		checkout := f.store.worktreePath(helperScope)
		runTestGit(t, f.mirror, "worktree", "lock", checkout)
		if took := f.mustTake(cp); !slices.Equal(took.Files, []string{"theirs.txt"}) {
			t.Fatalf("the answer is %+v", took)
		}
		runTestGit(t, f.mirror, "worktree", "unlock", checkout)
		f.store.tend(t.Context())
		if !f.gone(helperScope) {
			t.Error("the helper's draft stays")
		}
	})
}

// Two calls at a time cannot take one draft, nor take from each other.
func TestTakeHoldsBothDrafts(t *testing.T) {
	t.Parallel()
	f := newWorktreeFixture(t, true, ".")
	cp := f.open(takingScope)
	helper := f.edit(helperScope, f.open(helperScope), "theirs.txt", "theirs\n")
	seen := false
	f.store.now = func() time.Time {
		if _, err := os.Stat(filepath.Join(f.store.worktreePath(takingScope+alternateSuffix), "theirs.txt")); err == nil && !seen {
			seen = true
			if !f.store.inFlight[helperScope] || !f.store.inFlight[takingScope] {
				t.Error("a draft is free while it is taken")
			}
		}
		return f.now
	}
	f.mustTake(cp)
	if !seen || f.store.inFlight[helperScope] || f.store.inFlight[takingScope] {
		t.Errorf("seen %v, still held %v", seen, f.store.inFlight)
	}
	if _, err := f.store.call(context.Background(), "workspace_read", workspaceArgs{Scope: helperScope, Task: helper.Task, Revision: helper.Revision}); !errors.Is(err, errStale) {
		t.Errorf("reading a draft that was taken: %v", err)
	}
}

// The model names a thread, never a scope, and a worker without checkouts has
// no draft to take.
func TestTakeIsOfferedForCheckoutsAlone(t *testing.T) {
	t.Parallel()
	f := newWorktreeFixture(t, true, ".")
	var input map[string]any
	for _, tool := range f.store.tools() {
		if tool.Name == "workspace_take" {
			input = tool.Input
			if tool.Hints.ReadOnly {
				t.Error("it says that it only reads")
			}
		}
	}
	properties, _ := input["properties"].(map[string]any)
	if len(properties) != 3 || !slices.Equal(input["required"].([]string), []string{"task", "revision", "thread"}) {
		t.Errorf("the tool takes %v", input)
	}
	f.store.config.Worktree = nil
	for _, tool := range f.store.tools() {
		if tool.Name == "workspace_take" {
			t.Error("a worker without checkouts offers it")
		}
	}
}
