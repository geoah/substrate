package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"regexp"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/agentguest"
)

// One suspended actor per live task. Keep its allocation separate from the
// draft so cleanup can outlive a failed create, a crash or a discarded task.
// Only the single worker holding the workspace lock changes these files.
type actorLease struct {
	ID        string
	Target    string
	Project   string
	Task      string
	Suspended bool
}

type actorDriver interface {
	create(context.Context, string) error
	resume(context.Context, string) error
	run(context.Context, string, agentguest.Request) (agentguest.Response, error)
	suspend(context.Context, string) error
	remove(context.Context, string) error
}

func (c *actorConfig) target() string {
	return digest([]byte(c.Context + "\x00" + c.Space))
}

func (c *actorConfig) create(ctx context.Context, id string) error {
	return c.execLogged(ctx, "create", id, "create", "actor", id, "-a", c.Space, "--template", c.Template)
}

func (c *actorConfig) resume(ctx context.Context, id string) error {
	return c.execLogged(ctx, "resume", id, "resume", "actor", id, "-a", c.Space)
}

func (c *actorConfig) suspend(ctx context.Context, id string) error {
	return c.execLogged(ctx, "suspend", id, "suspend", "actor", id, "-a", c.Space, "--mode=sync")
}

func (c *actorConfig) remove(ctx context.Context, id string) error {
	err := c.execLogged(ctx, "delete", id, "delete", "actor", id, "-a", c.Space)
	if err == nil {
		return nil
	}
	// A lost delete acknowledgement or a failed create can leave only
	// the local lease. The CLI lists every page and omits an empty array.
	out, listErr := c.command(ctx, "get", "actors", "-a", c.Space, "-o", "json").Output()
	var list struct {
		Actors []struct {
			Metadata struct{ Name string }
		}
	}
	if listErr != nil || json.Unmarshal(out, &list) != nil || list.Actors == nil && !bytes.Equal(bytes.TrimSpace(out), []byte("{}")) {
		return err
	}
	for _, a := range list.Actors {
		if a.Metadata.Name == "" || a.Metadata.Name == id {
			return err
		}
	}
	return nil
}

var actorID = regexp.MustCompile("^workspace-[a-f0-9]{32}$")

func (s *workspaceStore) lease(scope string) (*actorLease, error) {
	b, err := s.disk.ReadFile(scope + ".actor")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	cfg := s.config.Actor
	if s.config.Worktree != nil {
		cfg = s.config.Worktree.Actor
	}
	var lease actorLease
	if err != nil || json.Unmarshal(b, &lease) != nil || !actorID.MatchString(lease.ID) ||
		cfg == nil || lease.Target != cfg.target() {
		return nil, errors.New("cannot resolve actor lease in this cluster and atespace")
	}
	return &lease, nil
}

// A busy lease on disk means the worker may have stopped mid-command.
// Never rerun that command or attach to a guest in an unknown state.
func (s *workspaceStore) reconcileActor(scope, liveTask string) {
	lease, err := s.lease(scope)
	if err != nil {
		slog.Error("cannot reconcile workspace actor", "error", err)
		return
	}
	if lease == nil || liveTask != "" && lease.Task == liveTask && lease.Project == s.projectID() && lease.Suspended {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if s.actors.remove(ctx, lease.ID) != nil || s.disk.Remove(scope+".actor") != nil {
		slog.Warn("workspace actor cleanup pending", "actor", lease.ID)
	}
}

// Only report the broker's last observation. Inspecting a draft must not
// wake its actor, especially after access or a template changes.
func (s *workspaceStore) actorState(scope string, w *workspace) string {
	lease, err := s.lease(scope)
	switch {
	case err != nil:
		return "unknown"
	case lease == nil:
		return "unassigned"
	case w != nil && w.retired == nil && lease.Task == w.Task && lease.Project == w.Project && lease.Suspended:
		return "suspended"
	default:
		return "cleanup pending"
	}
}

func (s *workspaceStore) discardLocked(scope string) (bool, error) {
	if err := s.disk.Remove(scope + ".task"); err != nil {
		return false, err
	}
	delete(s.handed, scope)
	delete(s.unsaid, scope)
	if job := s.jobs[scope]; job != nil && job.waiting {
		s.forgetLocked(job)
	} else if job != nil {
		job.cancel()
		return false, nil
	}
	return s.config.Actor != nil, nil
}

func (s *workspaceStore) rootDeltaFiles(w *workspace) (agentgithub.Files, []string) {
	changed := agentgithub.Files{}
	var deleted []string
	for name, before := range w.Original {
		after, ok := w.Files[name]
		if !ok {
			deleted = append(deleted, name)
		} else if before.Executable != after.Executable || !bytes.Equal(before.Data, after.Data) {
			changed[name] = after
		}
	}
	for name, after := range w.Files {
		if _, had := w.Original[name]; !had {
			changed[name] = after
		}
	}
	return changed, deleted
}

func (s *workspaceStore) runActor(ctx context.Context, scope string, w *workspace, check, command string, background bool) (agentguest.Response, error) {
	var empty agentguest.Response
	cfg := s.config.Actor
	if !cfg.Stateful {
		if command != "" {
			return empty, errors.New("arbitrary commands require a stateful task actor")
		}
		return cfg.call(ctx, w.Files, check)
	}
	lease, err := s.lease(scope)
	if err != nil {
		return empty, err
	}
	fresh := lease == nil
	if fresh {
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return empty, err
		}
		lease = &actorLease{ID: "workspace-" + hex.EncodeToString(nonce[:]), Task: w.Task, Target: cfg.target(), Project: w.Project}
	} else if lease.Task != w.Task || lease.Project != w.Project || !lease.Suspended {
		s.reconcileActor(scope, w.Task)
		return empty, errors.New("previous actor cleanup pending. Check workspace_status")
	}
	lease.Suspended = false
	if err := s.persist(scope, ".actor", lease); err != nil {
		return empty, err
	}
	committed := false
	defer func() {
		if !committed {
			s.reconcileActor(scope, "")
		}
	}()
	start := time.Now()
	if fresh {
		if err := s.actors.create(ctx, lease.ID); err != nil {
			return empty, errors.New("cannot create workspace actor")
		}
	}
	if err := s.actors.resume(ctx, lease.ID); err != nil {
		return empty, errors.New("cannot resume workspace actor. The command was not dispatched")
	}
	input := agentguest.Request{
		Binding: agentguest.Binding{Task: w.Task, Revision: w.Revision}, Initialize: fresh, Background: background,
		SHA: cfg.SHA, Directory: cfg.Directory, Check: check, Command: command,
	}
	if check != "" || command != "" {
		if agentgithub.NormalizeEditableScope(cfg.Directory) == "" {
			changed, deleted := s.rootDeltaFiles(w)
			input.DeltaOnly = true
			input.Files = changed
			input.Deleted = deleted
		} else {
			input.Files = w.Files
		}
	} else {
		input.Files = w.Files
	}
	ready := time.Now()
	out, err := s.actors.run(ctx, lease.ID, input)
	if err != nil {
		return empty, err
	}
	if out.Binding != input.Binding {
		return empty, errors.New("guest returned a different task or revision")
	}
	// The pilot fits one running build. Release capacity before the next
	// turn, including while the owner is reviewing a diff.
	ran := time.Now()
	if err := s.actors.suspend(ctx, lease.ID); err != nil {
		return empty, errors.New("could not suspend workspace actor after dispatch. Result unverified")
	}
	lease.Suspended = true
	if err := s.persist(scope, ".actor", lease); err != nil {
		return empty, err
	}
	committed = true
	slog.Info("workspace actor suspended", "fresh", fresh, "check", check != "" || command != "", "activation", ready.Sub(start), "exchange", ran.Sub(ready), "suspension", time.Since(ran))
	return out, nil
}
