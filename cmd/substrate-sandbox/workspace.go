package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/strictjson"
)

// A worker serves one configured repository. Files are data in a snapshot,
// never a host checkout. Only the broker has a network and credentials.
type project struct {
	Actor             *actorConfig `json:"agentSubstrate,omitempty"`
	Directory         string       `json:"directory"`
	Repository        string       `json:"repository"`
	Base              string       `json:"base"`
	TokenFile         string       `json:"tokenFile"`
	Check             string       `json:"check"`
	ArtifactPath      string       `json:"artifactPath,omitempty"`
	AllowPullRequests bool         `json:"allowPullRequests,omitempty"`
}

type source interface {
	Fetch(context.Context, string) (agentgithub.Files, error)
	Publish(context.Context, string, string, agentgithub.Files, agentgithub.Files, string, string) (agentgithub.PullRequest, error)
}

type workspaceStore struct {
	mu     sync.Mutex
	config project
	image  string
	disk   *os.Root
	github source
	run    func(context.Context, string, agentgithub.Files, string, string) (result, []byte, error)
	now    func() time.Time
}

const (
	taskLifetime       = 24 * time.Hour
	maxTasks           = 16
	maxChecks          = 24
	maxPublishAttempts = 5
	maxEdits           = 256
)

var (
	scopePattern  = regexp.MustCompile("^[a-f0-9]{64}$")
	commitPattern = regexp.MustCompile("^[a-f0-9]{40}$")
	errStale      = errors.New("task missing, expired or changed. Read workspace_status before continuing")
)

func openWorkspaces(path, image string) (*workspaceStore, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: operator-supplied configuration path.
	if err != nil {
		return nil, err
	}
	var cfg project
	if err := strictjson.DecodeBytes(data, &cfg, false); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(cfg.Directory) || (cfg.Actor == nil && !imageID.MatchString(image)) || !bounded(cfg.Check, 4096) ||
		(cfg.ArtifactPath != "" && !agentgithub.ValidPath(cfg.ArtifactPath)) {
		return nil, errors.New("configure an absolute workspace directory, check command, pinned image and valid optional artifact path")
	}
	var github source
	if cfg.Actor != nil {
		if err := cfg.Actor.validate(cfg); err != nil {
			return nil, err
		}
		image = cfg.Actor.Image
	} else {
		github, err = agentgithub.New(cfg.Repository, cfg.Base, cfg.TokenFile)
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(cfg.Directory, 0o700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(cfg.Directory)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("workspace directory must be private to this worker")
	}
	disk, err := os.OpenRoot(cfg.Directory)
	if err != nil {
		return nil, err
	}
	return &workspaceStore{config: cfg, image: image, disk: disk, github: github, run: runSnapshot, now: func() time.Time { return time.Now().UTC() }}, nil
}

func bounded(s string, n int) bool {
	return len(s) <= n && strings.TrimSpace(s) != "" && !strings.ContainsRune(s, 0)
}

type checkpoint struct {
	Task            string                   `json:"task"`
	Revision        int                      `json:"revision"`
	SHA             string                   `json:"sha"`
	ExpiresAt       time.Time                `json:"expiresAt"`
	Goal            string                   `json:"goal"`
	Criteria        string                   `json:"criteria"`
	Completed       string                   `json:"completed,omitempty"`
	Next            string                   `json:"next,omitempty"`
	Evidence        string                   `json:"evidence,omitempty"`
	Checks          int                      `json:"checks"`
	Edits           int                      `json:"edits"`
	Phase           string                   `json:"phase"`
	Verified        bool                     `json:"verified"`
	Artifact        string                   `json:"artifact,omitempty"`
	OutputDigest    string                   `json:"outputDigest,omitempty"`
	PublishAttempts int                      `json:"publishAttempts,omitempty"`
	PR              *agentgithub.PullRequest `json:"pullRequest,omitempty"`
}

type workspace struct {
	checkpoint
	Project       string
	Original      agentgithub.Files
	Files         agentgithub.Files
	Build         []byte
	LastCheck     *result
	PublishIntent string
	retired       *retiredTemplate
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (s *workspaceStore) projectID() string {
	return projectDigest(s.config, s.image)
}

func projectDigest(p project, image string) string {
	if p.Actor != nil {
		cfg := *p.Actor
		cfg.Retired = nil
		p.Actor = &cfg
	}
	b, _ := json.Marshal([]any{p, image})
	return digest(b)
}

func (s *workspaceStore) load(scope string) (*workspace, error) {
	raw, err := s.disk.ReadFile(scope + ".task")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var w workspace
	if err != nil || json.Unmarshal(raw, &w) != nil || w.Task == "" {
		return nil, errors.New("workspace snapshot is unavailable")
	}
	if !s.now().Before(w.ExpiresAt) {
		return nil, s.disk.Remove(scope + ".task")
	}
	if w.Project != s.projectID() {
		// Permit explicit historical pins for inspection only. Recompute
		// the entire original binding, including cluster and grant settings.
		if cfg := s.config.Actor; cfg != nil {
			for _, pin := range cfg.Retired {
				old, p := *cfg, s.config
				old.Template, old.Image, old.SHA = pin.Template, pin.Image, pin.SHA
				p.Actor = &old
				if w.SHA == pin.SHA && w.Project == projectDigest(p, pin.Image) {
					w.retired = &pin
					return &w, nil
				}
			}
		}
		return nil, errors.New("workspace settings changed. Restore the original project configuration or expire its snapshot")
	}
	return &w, nil
}

// Save the intent before contacting a publisher or launching a command.
// The complete checkpoint, source and proof advance together on rename.
func (s *workspaceStore) save(scope string, w *workspace) error {
	tmp := scope + ".pending"
	f, err := s.disk.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return errors.New("cannot create workspace checkpoint")
	}
	defer func() { _ = s.disk.Remove(tmp) }()
	err = json.NewEncoder(f).Encode(w)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil || s.disk.Rename(tmp, scope+".task") != nil {
		return errors.New("cannot commit workspace checkpoint")
	}
	dir, err := s.disk.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func (s *workspaceStore) sweep() (int, error) {
	entries, err := fs.ReadDir(s.disk.FS(), ".")
	if err != nil {
		return 0, err
	}
	count := 0
	for _, entry := range entries {
		name := entry.Name()
		if prefix, ok := strings.CutSuffix(name, ".pending"); ok && scopePattern.MatchString(prefix) {
			if err := s.disk.Remove(name); err != nil {
				return 0, err
			}
			continue
		}
		if prefix, ok := strings.CutSuffix(name, ".task"); !ok || !scopePattern.MatchString(prefix) {
			continue
		}
		file, err := s.disk.Open(name)
		if err != nil {
			return 0, err
		}
		// Check only the prefix. The large file maps and artifacts follow it.
		var c checkpoint
		dec := json.NewDecoder(file)
		_, err = dec.Token()
		for err == nil && dec.More() && c.ExpiresAt.IsZero() {
			key, e := dec.Token()
			if e != nil {
				err = e
				break
			}
			if key == "expiresAt" {
				err = dec.Decode(&c.ExpiresAt)
			} else {
				var discard json.RawMessage
				err = dec.Decode(&discard)
			}
		}
		_ = file.Close()
		if err != nil || c.ExpiresAt.IsZero() {
			return 0, errors.New("cannot read workspace expiry")
		}
		if !s.now().Before(c.ExpiresAt) {
			if err := s.disk.Remove(name); err != nil {
				return 0, err
			}
		} else {
			count++
		}
	}
	return count, nil
}

func (s *workspaceStore) reap(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.mu.Lock()
			_, _ = s.sweep()
			s.mu.Unlock()
		}
	}
}

func (s *workspaceStore) open(ctx context.Context, a workspaceArgs, w *workspace) (any, error) {
	if a.Repository != s.config.Repository || a.Base != s.config.Base || !commitPattern.MatchString(a.SHA) || !bounded(a.Goal, 1024) || !bounded(a.Criteria, 1024) {
		return nil, errors.New("supply the configured repository and base, its full lowercase commit SHA, goal and acceptance criteria")
	}
	if w != nil {
		if w.SHA == a.SHA && w.Goal == a.Goal && w.Criteria == a.Criteria {
			return w.checkpoint, nil
		}
		return nil, errors.New("finish or close the existing task before opening another")
	}
	count, err := s.sweep()
	if err != nil {
		return nil, err
	}
	if count >= maxTasks {
		return nil, errors.New("worker at task capacity")
	}
	var files agentgithub.Files
	if cfg := s.config.Actor; cfg != nil {
		if a.SHA != cfg.SHA {
			return nil, errors.New("use the pinned SHA from workspace_status")
		}
		reply, runErr := cfg.call(ctx, nil, "")
		if runErr != nil {
			return nil, runErr
		}
		files = reply.Files
		if len(files) == 0 {
			return nil, errors.New("no files in configured directory")
		}
		for name := range files {
			if !strings.HasPrefix(name, cfg.Directory+"/") {
				return nil, errors.New("unexpected checkout path")
			}
		}
	} else {
		files, err = s.github.Fetch(ctx, a.SHA)
	}
	if err != nil {
		return nil, err
	}
	if err := agentgithub.Validate(files); err != nil {
		return nil, err
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	w = &workspace{
		checkpoint: checkpoint{Task: hex.EncodeToString(id[:]), Revision: 1, SHA: a.SHA, ExpiresAt: s.now().Add(taskLifetime), Goal: a.Goal, Criteria: a.Criteria, Phase: "opened"},
		Project:    s.projectID(), Original: files, Files: maps.Clone(files),
	}
	return w.checkpoint, s.save(a.Scope, w)
}

func (w *workspace) invalidate() {
	w.Verified = false
	w.LastCheck = nil
	w.Build = nil
	w.Artifact = ""
	w.OutputDigest = ""
}

func (s *workspaceStore) check(ctx context.Context, a workspaceArgs, w *workspace) (any, error) {
	if a.Command != s.config.Check || a.Image != s.image {
		return nil, errors.New("command and image must exactly match workspace_status")
	}
	if w.Checks >= maxChecks {
		return nil, errors.New("workspace check limit reached")
	}
	w.invalidate()
	w.Checks++
	w.Revision++
	w.Phase = "check interrupted or in progress"
	if err := s.save(a.Scope, w); err != nil {
		return nil, err
	}
	var out result
	var build []byte
	var err error
	if cfg := s.config.Actor; cfg != nil {
		reply, runErr := cfg.call(ctx, w.Files, a.Command)
		if runErr != nil {
			return nil, runErr
		}
		out = result{ExitCode: reply.ExitCode, Output: reply.Output, Truncated: reply.Truncated}
	} else {
		out, build, err = s.run(ctx, s.image, w.Files, a.Command, s.config.ArtifactPath)
	}
	if err != nil {
		return nil, err
	}
	if !s.now().Before(w.ExpiresAt) {
		return nil, errStale
	}
	w.LastCheck = &out
	w.OutputDigest = digest([]byte(out.Output))
	w.Phase = "check failed"
	if out.ExitCode == 0 {
		if s.config.ArtifactPath != "" && len(build) == 0 {
			return nil, errors.New("configured build artifact is empty")
		}
		w.Verified = true
		w.Phase = "verified"
		if len(build) > 0 {
			w.Artifact = digest(build)
			w.Build = build
		}
	}
	if err := s.save(a.Scope, w); err != nil {
		return nil, err
	}
	return map[string]any{"revision": w.Revision, "verified": w.Verified, "artifact": w.Artifact, "exitCode": out.ExitCode, "output": out.Output, "truncated": out.Truncated}, nil
}

func (s *workspaceStore) publish(ctx context.Context, a workspaceArgs, w *workspace) (any, error) {
	if !s.config.AllowPullRequests || !w.Verified || !bounded(a.Title, 256) || strings.ContainsAny(a.Title, "\r\n") || !bounded(a.Body, 8192) {
		return nil, errors.New("publication requires a verified revision, title, body, and enabled GitHub publishing")
	}
	review, err := s.review(w)
	if err != nil || a.Review != review {
		return nil, errors.New("review does not match the current patch and base")
	}
	intent := digest([]byte(a.Title + "\x00" + a.Body + "\x00" + a.Review))
	if w.PublishIntent != "" && w.PublishIntent != intent {
		return nil, errors.New("a different publication is pending. Inspect the existing branch before continuing")
	}
	if w.PR != nil {
		return w.PR, nil
	}
	if w.PublishAttempts >= maxPublishAttempts {
		return nil, errors.New("publication attempts exhausted. Inspect the remote branch")
	}
	w.PublishIntent = intent
	w.PublishAttempts++
	w.Phase = "publication uncertain"
	if s.config.Actor != nil {
		w.Phase = "submitted to server, use workspace_ci to confirm publication"
	}
	if err := s.save(a.Scope, w); err != nil {
		return nil, err
	}
	if s.config.Actor != nil {
		return map[string]any{"githubProposal": s.patch(w)}, nil
	}
	pr, err := s.github.Publish(ctx, w.Task, w.SHA, w.Original, w.Files, a.Title, a.Body)
	if err != nil {
		return nil, err
	}
	w.PR = &pr
	w.Phase = "published"
	return pr, s.save(a.Scope, w)
}
