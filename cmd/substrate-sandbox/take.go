package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/geoah/substrate/internal/agentgithub"
)

const (
	// maxClashBytes bounds the helper's hunks in a refusal, so that it fits an
	// ordinary answer once it is quoted.
	maxClashBytes = 14 << 10
	// maxTakenNames bounds the names in an answer, in bytes.
	maxTakenNames = 8 << 10
)

// takenDraft is a helper's draft that this one holds. It is saved together with
// the helper's changes, so whoever finds that draft afterwards may remove it.
// A draft at another revision holds work from after the take, and stays.
type takenDraft struct {
	Scope    string `json:"scope"`
	Task     string `json:"task"`
	Revision int    `json:"revision"`
}

func (t takenDraft) is(w *workspace) bool { return w.Task == t.Task && w.Revision == t.Revision }

// tookDraft is the answer to workspace_take.
type tookDraft struct {
	checkpoint
	HelperTask string   `json:"helperTask"`
	Files      []string `json:"files"`
	MoreFiles  int      `json:"moreFiles,omitempty"`
	Merged     []string `json:"merged,omitempty"`
	Note       string   `json:"note"`
}

// takeClash is a file that both drafts changed in ways that do not fit.
type takeClash struct{ name, why string }

// takeLocked moves the changes of a helper's draft into this one, all of them
// or none, and removes that draft. The server names it in From, by its scope.
//
// One rename commits it: the checkpoint that selects the new checkout and says
// whose draft is in it. A stop before that leaves both drafts as they were, a
// stop after it leaves a helper's draft that endTaken removes.
func (s *workspaceStore) takeLocked(ctx context.Context, a workspaceArgs, w *workspace, locked *bool) (any, error) {
	if !scopePattern.MatchString(a.From) {
		return nil, errors.New("nothing was taken: the server does not say whose draft to take. It is older than this sandbox and has to be updated first")
	}
	if a.From == a.Scope {
		return nil, errors.New("this is the draft itself. Name the thread of a helper")
	}
	if len(w.Conflicts) > 0 {
		return nil, errors.New("resolve every conflicting path with workspace_edit before taking a helper's draft")
	}
	if s.inFlight[a.From] || s.running(a.From) {
		return nil, errors.New("nothing was taken: a command of the helper's draft runs or waits in line. Try again when it has ended")
	}
	s.setInFlight(a.From, true)
	defer func() {
		if !*locked {
			s.mu.Lock()
			*locked = true
		}
		s.setInFlight(a.From, false)
	}()
	helper, _, err := s.loadUnlockedCheck(a.From)
	if err != nil {
		return nil, fmt.Errorf("nothing was taken, the helper's draft cannot be read: %w", err)
	}
	if i := slices.IndexFunc(w.Took, func(t takenDraft) bool { return t.Scope == a.From }); i >= 0 && (helper == nil || w.Took[i].is(helper)) {
		task := w.Took[i].Task
		if helper != nil {
			s.endHelper(a.From, helper, locked)
		}
		return tookDraft{checkpoint: w.checkpoint, HelperTask: task, Files: []string{}, Note: "The changes of this helper were taken before and are in the draft. Its own draft has ended."}, nil
	}
	switch {
	case helper == nil:
		return nil, errors.New("this helper has no draft here. It opened none, or the draft was closed or has expired")
	case helper.Phase == cleanupPending:
		return nil, errors.New("nothing was taken: the helper's draft is being discarded")
	case helper.Phase == "edit interrupted":
		return nil, errors.New("nothing was taken: the helper's last edit was cut off halfway. Call the helper again in its thread to look at its draft and repeat that edit")
	case len(helper.Conflicts) > 0:
		return nil, errors.New("nothing was taken: the helper's draft has conflicts with a newer base. Call the helper again in its thread to resolve them")
	case helper.publicationStarted():
		return nil, errors.New("nothing was taken: the helper's draft has a pull request of its own")
	}

	next := *w
	next.Took = append(slices.Clone(w.Took), takenDraft{Scope: a.From, Task: helper.Task, Revision: helper.Revision})
	next.Took = slices.DeleteFunc(next.Took, func(t takenDraft) bool { return t.Scope == a.From && !t.is(helper) })
	next.Took = next.Took[max(0, len(next.Took)-maxTasks):]
	*locked = false
	s.mu.Unlock()
	names, merged, err := s.stageTake(ctx, a, w, helper, &next)
	s.mu.Lock()
	*locked = true
	staged := next.Alternate != w.Alternate
	if err == nil {
		err = ctx.Err()
	}
	if now := s.now(); err == nil && (!now.Before(w.ExpiresAt) || !now.Before(helper.ExpiresAt)) {
		err = errStale
	}
	if err == nil {
		if len(names) > 0 {
			s.renewDraft(&next)
		}
		// As with a refresh, an error here can follow a rename that worked.
		if err = s.save(a.Scope, &next); err != nil {
			return nil, err
		}
	}
	if staged {
		expendable := w.slot(a.Scope)
		if err != nil {
			expendable = next.slot(a.Scope)
		}
		*locked = false
		s.mu.Unlock()
		_ = s.removeSlot(expendable)
		s.mu.Lock()
		*locked = true
	}
	if err != nil {
		return nil, err
	}
	s.endHelper(a.From, helper, locked)
	out := tookDraft{checkpoint: next.checkpoint, HelperTask: helper.Task, Files: []string{}, Merged: fitNames(merged)}
	if len(names) == 0 {
		out.Note = "The helper changed no file that this draft does not have already, so this draft is as it was. The helper's draft has ended."
		return out, nil
	}
	out.Files = fitNames(names)
	out.MoreFiles = len(names) - len(out.Files)
	out.Note = "The helper's changes are in this draft now, and its own draft has ended. No check has covered them together with yours: look at workspace_diff and run workspace_check on the whole."
	return out, nil
}

// endHelper removes a draft that was taken. What fails here is tried again by
// endTaken, and the changes are safe by now.
func (s *workspaceStore) endHelper(scope string, helper *workspace, locked *bool) {
	_ = s.closeDraft(scope, helper, locked)
}

// endTaken removes the drafts that were taken while something stopped the
// worker or the removal.
func (s *workspaceStore) endTaken() {
	if s.config.Worktree == nil {
		return
	}
	s.sweepMu.Lock()
	defer s.sweepMu.Unlock()
	s.mu.Lock()
	locked := true
	defer func() {
		if locked {
			s.mu.Unlock()
		}
	}()
	entries, err := fs.ReadDir(s.disk.FS(), ".")
	if err != nil {
		return
	}
	var taken []takenDraft
	for _, entry := range entries {
		scope, ok := strings.CutSuffix(entry.Name(), ".task")
		if !ok || !scopePattern.MatchString(scope) {
			continue
		}
		var draft struct {
			Took []takenDraft `json:"took"`
		}
		if raw, err := s.disk.ReadFile(entry.Name()); err == nil && json.Unmarshal(raw, &draft) == nil {
			taken = append(taken, draft.Took...)
		}
	}
	for _, t := range taken {
		if !scopePattern.MatchString(t.Scope) || s.inFlight[t.Scope] || s.running(t.Scope) {
			continue
		}
		helper, _, err := s.loadUnlockedCheck(t.Scope)
		if err != nil || helper == nil || !t.is(helper) {
			continue
		}
		s.setInFlight(t.Scope, true)
		s.endHelper(t.Scope, helper, &locked)
		s.setInFlight(t.Scope, false)
	}
}

// stageTake builds the draft with the helper's changes in the other slot, and
// answers which files it took and which of them it had to merge. Without any,
// next stays on its slot and its revision.
func (s *workspaceStore) stageTake(ctx context.Context, a workspaceArgs, w, helper, next *workspace) (names, merged []string, err error) {
	theirs, err := s.worktreeDelta(ctx, a.From, helper)
	if err != nil {
		return nil, nil, fmt.Errorf("nothing was taken, the helper's draft cannot be read: %w", err)
	}
	own, err := s.worktreeDelta(ctx, a.Scope, w)
	if err != nil {
		return nil, nil, err
	}
	taken, merged, clashes, err := s.mergeDrafts(ctx, s.worktreePath(w.slot(a.Scope)), theirs)
	if err != nil {
		return nil, nil, err
	}
	if len(clashes) > 0 {
		return nil, nil, clashError(theirs, clashes)
	}
	if len(taken) == 0 {
		return nil, nil, nil
	}
	if w.Edits >= maxEdits {
		return nil, nil, errors.New("nothing was taken: this draft has no edit left")
	}
	next.Alternate = !w.Alternate
	next.Revision++
	next.Edits++
	next.Phase = "edited"
	next.invalidate()
	files := map[string]*agentgithub.File{}
	for _, name := range own.Deleted {
		files[name] = nil
	}
	for name, f := range own.Changed {
		files[name] = &f
	}
	maps.Copy(files, taken)
	next.EditedPaths = map[string]bool{}
	for name := range files {
		next.EditedPaths[name] = true
	}
	if err := s.writeDraft(ctx, next.slot(a.Scope), next.SHA, files); err != nil {
		return nil, nil, fmt.Errorf("nothing was taken: %w", err)
	}
	// It holds the whole draft to the limits of one, as any edit does.
	if _, err := s.worktreeDelta(ctx, a.Scope, next); err != nil {
		return nil, nil, fmt.Errorf("nothing was taken: %w", err)
	}
	return slices.Sorted(maps.Keys(taken)), merged, nil
}

// writeDraft checks out sha in a slot and writes files over it. A nil one is
// deleted.
func (s *workspaceStore) writeDraft(ctx context.Context, slot, sha string, files map[string]*agentgithub.File) error {
	s.gitMu.Lock()
	err := s.checkoutLocked(ctx, slot, sha)
	s.gitMu.Unlock()
	if err != nil {
		return err
	}
	dir := s.worktreePath(slot)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return errors.New("cannot open the new checkout")
	}
	defer root.Close()
	names := slices.Sorted(maps.Keys(files))
	for _, name := range names {
		if files[name] != nil {
			continue
		}
		if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%s cannot be removed", plainName(name))
		}
	}
	names = slices.DeleteFunc(names, func(name string) bool { return files[name] == nil })
	if err := checkNewWorktreePaths(ctx, dir, names...); err != nil {
		return err
	}
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := editTarget(root, name); err != nil {
			return fmt.Errorf("%s cannot be written: %w", plainName(name), err)
		}
		mode := fs.FileMode(0o644)
		if files[name].Executable {
			mode = 0o755
		}
		if err := writeWorktreeFile(root, name, files[name].Data, mode); err != nil {
			return err
		}
	}
	return nil
}

// mergeDrafts answers what the helper's changes make of the checkout in dir. Both
// can stand on different commits, so a change is what differs from the version
// that the helper started from. A nil file is one that the helper deleted.
func (s *workspaceStore) mergeDrafts(ctx context.Context, dir string, theirs agentgithub.Delta) (taken map[string]*agentgithub.File, merged []string, clashes []takeClash, err error) {
	taken = map[string]*agentgithub.File{}
	for _, name := range slices.Sorted(maps.Keys(changedPaths(theirs))) {
		if err := ctx.Err(); err != nil {
			return nil, nil, nil, err
		}
		if s.guests.leavesOut(name) {
			return nil, nil, nil, fmt.Errorf("nothing was taken: %s is in a folder that the sandbox leaves out, so no check would cover it", plainName(name))
		}
		clash := func(why string) { clashes = append(clashes, takeClash{name, why}) }
		before, had := theirs.OriginalChanged[name]
		after, has := theirs.Changed[name]
		ours, exists, err := draftFile(dir, name)
		if err != nil {
			clash(err.Error())
			continue
		}
		same := func(f agentgithub.File, present bool) bool {
			return exists == present && (!exists || ours.Executable == f.Executable && bytes.Equal(ours.Data, f.Data))
		}
		switch {
		case same(after, has):
		case same(before, had) && has:
			taken[name] = &after
		case same(before, had):
			taken[name] = nil
		case !had:
			clash("both drafts have a new file of this name, with other content")
		case !has:
			clash("the helper deleted it, and it changed here")
		case !exists:
			clash("the helper changed it, and it is not here any more")
		default:
			out := agentgithub.File{Executable: ours.Executable}
			if after.Executable != before.Executable {
				out.Executable = after.Executable
			}
			var fits bool
			if out.Data, fits, err = mergeText(ctx, ours.Data, before.Data, after.Data); err != nil {
				return nil, nil, nil, err
			}
			if !fits {
				clash("both changed the same lines, or lines next to each other")
				continue
			}
			if !same(out, true) {
				merged = append(merged, name)
				taken[name] = &out
			}
		}
	}
	return taken, merged, clashes, nil
}

func changedPaths(d agentgithub.Delta) agentgithub.Files {
	paths := agentgithub.Files{}
	maps.Copy(paths, d.OriginalChanged)
	maps.Copy(paths, d.Changed)
	return paths
}

// draftFile reads a file of a draft that a helper changed too.
func draftFile(dir, name string) (f agentgithub.File, exists bool, err error) {
	data, info, err := readRegularNoSymlink(dir, name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return f, false, nil
	case err != nil:
		return f, false, errors.New("what is here under this name is no file that a draft can change")
	case !agentgithub.TextFile(data):
		return f, false, errors.New("it is not UTF-8 text here")
	}
	return agentgithub.File{Data: data, Executable: info.Mode()&0o111 != 0}, true, nil
}

// mergeText brings what changed from base to theirs into ours. It answers false
// where both changed the same place in different ways.
func mergeText(ctx context.Context, ours, base, theirs []byte) (out []byte, fits bool, err error) {
	switch {
	case bytes.Equal(theirs, base), bytes.Equal(ours, theirs):
		return ours, true, nil
	case bytes.Equal(ours, base):
		return theirs, true, nil
	}
	failed := errors.New("cannot merge the two drafts")
	dir, err := os.MkdirTemp("", "substrate-take-")
	if err != nil {
		return nil, false, failed
	}
	defer os.RemoveAll(dir)
	args := []string{"merge-file", "-p", "-q", "--"}
	for i, data := range [][]byte{ours, base, theirs} {
		name := filepath.Join(dir, []string{"ours", "base", "theirs"}[i])
		if err := os.WriteFile(name, data, 0o600); err != nil {
			return nil, false, unsaved(err, failed.Error())
		}
		args = append(args, name)
	}
	out, err = gitCmd(ctx, nil, args...).Output()
	// Up to 127 the exit code counts the conflicts, above that it is an error.
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() > 0 && exit.ExitCode() < 128 {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, cmp.Or(ctx.Err(), failed)
	}
	return out, true, nil
}

// clashError names the files that do not fit and shows what the helper did to
// them, since the caller cannot read the helper's draft.
func clashError(theirs agentgithub.Delta, clashes []takeClash) error {
	var b strings.Builder
	b.WriteString("nothing was taken, and both drafts are as they were. These files do not fit together:\n")
	const listed = 30
	for _, c := range clashes[:min(len(clashes), listed)] {
		fmt.Fprintf(&b, "- %s: %s\n", plainName(c.name), c.why)
	}
	if more := len(clashes) - listed; more > 0 {
		fmt.Fprintf(&b, "- and %d more\n", more)
	}
	b.WriteString("For each of them, make the place here the same as the helper's or put it back to what the helper started from. Of a new file that both have, move yours to another name. Then call workspace_take again, and make your own change once more on top of the helper's.\n" +
		"What the helper changed there, each line quoted:\n")
	var unshown []string
	left := maxClashBytes
	for _, c := range clashes {
		hunks := helperHunks(theirs, c.name)
		if hunks == "" || len(hunks) > left {
			unshown = append(unshown, plainName(c.name))
			continue
		}
		left -= len(hunks)
		b.WriteString(hunks)
	}
	if len(unshown) > 0 {
		fmt.Fprintf(&b, "\nToo long to show here: %s. ", strings.Join(unshown[:min(len(unshown), listed)], ", "))
		b.WriteString("Settle the others first and call again, or ask the helper for these in its thread.\n")
	}
	return errors.New(b.String())
}

// helperHunks is one file's part of a review, or nothing where it is too long.
func helperHunks(d agentgithub.Delta, name string) string {
	one := agentgithub.Delta{SHA: d.SHA}
	if f, ok := d.OriginalChanged[name]; ok {
		one.OriginalChanged = agentgithub.Files{name: f}
	}
	after, has := d.Changed[name]
	if !has {
		return fmt.Sprintf("\nFile %q: deleted\n", name)
	}
	one.Changed = agentgithub.Files{name: after}
	review, err := one.Review()
	if err != nil {
		return ""
	}
	_, hunks, _ := strings.Cut(review, "\nFile ")
	return "\nFile " + hunks
}

// fitNames is the start of a list of files that an answer has room for.
func fitNames(names []string) []string {
	left := maxTakenNames
	for i, name := range names {
		if left -= len(name) + 3; left < 0 {
			return names[:i]
		}
	}
	return names
}
