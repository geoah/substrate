package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/agentguest"
)

// Git operations and the durable draft stay on the worker. A disposable
// guest sees only this invocation's source tree and command. Journal the
// allocation before create so a restart can collect an interrupted check.
func (s *workspaceStore) execWorktreeActor(ctx context.Context, wtDir, command string, background bool) (result, error) {
	cfg := s.config.Worktree
	slot := strings.TrimPrefix(filepath.Base(wtDir), "wt-")
	scope := strings.TrimSuffix(slot, alternateSuffix)
	if !scopePattern.MatchString(scope) || wtDir != s.worktreePath(slot) {
		return result{}, errors.New("invalid worktree actor scope")
	}
	if s.actorState(scope, nil) != "unassigned" {
		s.reconcileActor(scope, "")
		if s.actorState(scope, nil) != "unassigned" {
			return result{}, errors.New("previous actor cleanup pending")
		}
	}
	// Use the saved edit ledger for diagnostic commands too. Never send
	// unrelated, untracked or ignored local files (including credentials).
	raw, err := s.disk.ReadFile(scope + ".task")
	var w workspace
	if err != nil || json.Unmarshal(raw, &w) != nil || w.Project != s.projectID() || w.slot(scope) != slot || !commitPattern.MatchString(w.SHA) {
		return result{}, errStale
	}
	if _, err := worktreeBaseModes(ctx, wtDir, &w); err != nil {
		return result{}, err
	}
	req := agentguest.Request{Directory: s.config.SourceDirectory, Background: background}
	if req.Directory == "" {
		req.Directory = "."
	}
	switch {
	case command == s.config.Check:
		req.Check = command
	case s.config.AllowExec && command != "":
		req.Command = command
	default:
		return result{}, errors.New("workspace command disabled")
	}
	timeout := cfg.foregroundTimeout()
	if background {
		timeout = cfg.backgroundTimeout()
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second+45*time.Second)
	defer cancel()

	// Finish validation before dispatch. Unlink immediately so a process
	// crash cannot leave an archive of private code behind.
	body, err := os.CreateTemp(s.config.Directory, "substrate-source-*")
	if err != nil {
		return result{}, errors.New("cannot stage worktree snapshot")
	}
	defer body.Close()
	if err := os.Remove(body.Name()); err != nil {
		return result{}, errors.New("cannot isolate worktree snapshot")
	}
	if err := writeSnapshot(ctx, body, wtDir, req); err != nil {
		return result{}, errors.New("cannot prepare safe, bounded worktree snapshot")
	}
	if _, err := body.Seek(0, io.SeekStart); err != nil {
		return result{}, err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return result{}, err
	}
	id := "workspace-" + hex.EncodeToString(nonce[:])
	if err := s.persist(scope, ".actor", actorLease{ID: id, Target: cfg.Actor.target(), Project: s.projectID()}); err != nil {
		return result{}, err
	}
	defer s.reconcileActor(scope, "")
	if err := s.actors.create(ctx, id); err != nil {
		return result{}, errors.New("cannot create worktree actor")
	}
	if err := s.actors.resume(ctx, id); err != nil {
		return result{}, errors.New("cannot resume worktree actor")
	}
	out, err := cfg.Actor.withProxy(ctx, id, func(base string, done <-chan struct{}) (agentguest.Response, error) {
		return postToGuest(ctx, base, done, "/worktree", "application/gzip", body, agentguest.Binding{})
	})
	if err != nil {
		return result{}, err
	}
	return result{ExitCode: out.ExitCode, Output: out.Output, Truncated: out.Truncated}, nil
}

type snapshotWriter struct {
	dest io.Writer
	left int64
}

func (w *snapshotWriter) Write(data []byte) (int, error) {
	if int64(len(data)) > w.left {
		return 0, errors.New("snapshot size limit exceeded")
	}
	n, err := w.dest.Write(data)
	w.left -= int64(n)
	return n, err
}

func writeSnapshot(ctx context.Context, dest io.Writer, wtDir string, req agentguest.Request) error {
	root, err := os.OpenRoot(wtDir)
	if err != nil {
		return err
	}
	defer root.Close()
	control, err := json.Marshal(req)
	if err != nil || len(control) > agentguest.MaxSnapshotControlFile {
		return errors.New("invalid snapshot request")
	}
	gz, err := gzip.NewWriterLevel(&snapshotWriter{dest, agentguest.MaxSnapshotWireBytes}, gzip.BestSpeed)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(&snapshotWriter{gz, agentguest.MaxSnapshotUncompressed})
	if err := tw.WriteHeader(&tar.Header{Name: agentguest.SnapshotControlFile, Size: int64(len(control)), Mode: 0o600, Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	if _, err := tw.Write(control); err != nil {
		return err
	}
	count := 1
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if name == "." {
			return nil
		}
		if strings.EqualFold(path.Base(name), ".git") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !agentgithub.ValidPath(name) || name == agentguest.SnapshotControlFile {
			return errors.New("unsupported snapshot path")
		}
		if d.IsDir() {
			return nil
		}
		count++
		if count > agentguest.MaxSnapshotEntries {
			return errors.New("too many snapshot entries")
		}
		switch strings.ToLower(path.Base(name)) {
		case ".env", ".netrc", ".git-credentials", ".gitconfig", "id_rsa", "id_ed25519":
			return errors.New("credential path in worktree")
		}
		h := &tar.Header{Name: name, Mode: 0o644, Typeflag: tar.TypeReg}
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := root.Readlink(name)
			if err != nil || path.IsAbs(target) || strings.Contains(target, "\\") || !agentgithub.ValidPath(path.Join(path.Dir(name), target)) {
				return errors.New("unsafe snapshot symlink")
			}
			// Also reject links that escape through another symlink.
			if _, err := root.Stat(name); err != nil {
				return errors.New("unresolved snapshot symlink")
			}
			h.Typeflag, h.Linkname = tar.TypeSymlink, target
			return tw.WriteHeader(h)
		}
		if !info.Mode().IsRegular() || info.Size() > agentguest.MaxSnapshotFileBytes {
			return errors.New("unsupported snapshot entry")
		}
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		if fi, err := f.Stat(); err != nil || !os.SameFile(info, fi) {
			return errors.New("snapshot file changed")
		}
		h.Size = info.Size()
		if info.Mode()&0o111 != 0 {
			h.Mode = 0o755
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		_, err = io.CopyN(tw, f, h.Size)
		return err
	})
	if err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}
