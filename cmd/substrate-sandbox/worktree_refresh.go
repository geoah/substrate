package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"slices"

	"github.com/geoah/substrate/internal/agentgithub"
)

// Two bounded slots let the checkpoint's atomic rename select a complete
// checkout. A crash on either side of that rename leaves a usable draft.
// Neither path comes from the agent. Close and expiry collect both slots.
const alternateSuffix = "-next"

func (w *workspace) slot(scope string) string {
	if w.Alternate {
		return scope + alternateSuffix
	}
	return scope
}

func (w *workspace) publishedBase() string {
	if w.BaseUpdate != nil && w.PublishIntent == "" {
		return w.BaseUpdate.PreviousBase
	}
	return w.SHA
}

func hasEdit(a workspaceArgs) bool {
	return a.Delete || a.Content != nil || a.Replace != nil || a.Executable != nil
}

func (s *workspaceStore) removeSlot(slot string) error {
	s.gitMu.Lock()
	defer s.gitMu.Unlock()
	return s.removeWorktreeLocked(slot, s.worktreePath(slot))
}

// call already owns this scope, has checked the revision, and has refused
// pending publications and running checks. Never import a caller's commit
// from an arbitrary ref or assume a rewritten base is a fast-forward.
func (s *workspaceStore) refreshLocked(ctx context.Context, a workspaceArgs, w *workspace, locked *bool) (any, error) {
	if !s.config.Worktree.FetchBeforeOpen || !commitPattern.MatchString(a.RefreshBase) || a.RefreshBase == w.SHA || a.Path != "" || a.KeepBase || hasEdit(a) {
		return nil, errors.New("supply only task, revision and the new refreshBase SHA from workspace_preflight")
	}
	if len(w.Conflicts) > 0 || w.Edits >= maxEdits || w.Checks >= maxChecks {
		return nil, errors.New("refresh requires resolved conflicts and remaining edits and checks")
	}
	if w.PR != nil && (w.PR.State != "open" || w.PR.Commit != w.PublishedHead || !commitPattern.MatchString(w.PublishedHead)) {
		return nil, errors.New("cannot refresh without the confirmed open pull request head")
	}
	next := *w
	next.Alternate = !w.Alternate
	next.SHA = a.RefreshBase
	next.EditedPaths = map[string]bool{}
	next.LastExec = nil
	next.invalidate()
	next.Phase = "refreshed"
	next.Revision++
	next.Edits++
	if w.PR != nil && w.BaseUpdate == nil {
		next.BaseUpdate = &agentgithub.BaseUpdate{Number: w.PR.Number, Head: w.PublishedHead, PreviousBase: w.SHA}
	}
	*locked = false
	s.mu.Unlock()
	err := s.stageRefresh(ctx, a.Scope, w, &next)
	s.mu.Lock()
	*locked = true
	if err == nil {
		err = ctx.Err()
	}
	if err == nil && !s.now().Before(w.ExpiresAt) {
		err = errStale
	}
	if err == nil {
		// A directory sync error can follow a successful rename. In that
		// case leave both slots alone until the next load resolves the outcome.
		if err = s.save(a.Scope, &next); err != nil {
			return nil, err
		}
	}
	*locked = false
	s.mu.Unlock()
	if err != nil {
		_ = s.removeSlot(next.slot(a.Scope))
		return nil, err
	}
	// The old checkout is now expendable. A locked old slot is retried by
	// the next refresh, close or expiry. Do not repeat a committed refresh.
	_ = s.removeSlot(w.slot(a.Scope))
	return next.checkpoint, nil
}

func (s *workspaceStore) stageRefresh(ctx context.Context, scope string, w, next *workspace) error {
	old, err := s.worktreeDelta(ctx, scope, w)
	if err != nil {
		return err
	}
	slot := next.slot(scope)
	_, next.RootTreeSHA, err = s.worktreeOpen(ctx, slot, next.SHA)
	if err != nil {
		return err
	}
	cfg := s.config.Worktree
	if gitCmd(ctx, nil, "--git-dir="+cfg.Mirror, "merge-base", "--is-ancestor", w.SHA, next.SHA).Run() != nil {
		return errors.New("base history diverged. The previous draft is intact")
	}
	dir := s.worktreePath(slot)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return errors.New("cannot open staged checkout")
	}
	defer root.Close()
	// A path changed on both sides requires a choice, even if Git could
	// guess one. Leave the upstream version on disk and retain the old diff.
	paths := slices.Sorted(maps.Keys(old.Changed))
	paths = append(paths, old.Deleted...)
	for _, name := range paths {
		if err := ctx.Err(); err != nil {
			return err
		}
		before, had := old.OriginalChanged[name]
		after, has := old.Changed[name]
		data, info, readErr := readRegularNoSymlink(dir, name)
		exists := readErr == nil
		if !exists && !errors.Is(readErr, fs.ErrNotExist) || exists && !agentgithub.TextFile(data) {
			return errors.New("a changed path is no longer safe to edit. The previous draft is intact")
		}
		matches := func(f agentgithub.File, present bool) bool {
			return exists == present && (!exists || (info.Mode()&0o111 != 0) == f.Executable && bytes.Equal(data, f.Data))
		}
		if matches(after, has) {
			continue
		}
		if !matches(before, had) {
			next.Conflicts = append(next.Conflicts, name)
			continue
		}
		if !has {
			if root.Remove(name) != nil {
				return errors.New("cannot replay deletion")
			}
		} else {
			if !exists {
				if err := checkNewWorktreePaths(ctx, dir, name); err != nil {
					return err
				}
			}
			mode := fs.FileMode(0o644)
			if after.Executable {
				mode = 0o755
			}
			if err := writeWorktreeFile(root, name, after.Data, mode); err != nil {
				return err
			}
		}
		next.EditedPaths[name] = true
	}
	if len(next.Conflicts) > 0 {
		if len(next.Conflicts) > maxEdits-next.Edits {
			return errors.New("insufficient edits to resolve conflicts. The previous draft is intact")
		}
		next.Phase = "conflicts"
		next.PreviousReview, err = old.Review()
		if err != nil {
			return err
		}
	}
	_, err = s.worktreeDelta(ctx, scope, next)
	return err
}
