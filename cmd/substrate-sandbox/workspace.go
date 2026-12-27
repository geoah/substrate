package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/agentguest"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/strictjson"
)

// Each workspace store serves one configured repository. Only the broker has
// network access, Git metadata and credentials.
type project struct {
	Profile *repositoryProfile `json:"-"`
	binding string
	// identity, where it is set, is all that ties a draft to its project.
	identity           string
	threadIdle         bool
	draftLifetime      time.Duration
	allowCheckoutToken bool
	// checkedWith, where it is set, names what a check stands for. A draft that
	// passed another one is not verified.
	checkedWith string
	// work is the machine.Environment.Work that commands get here.
	work                string
	Actor               *actorConfig    `json:"agentSubstrate,omitempty"`
	Worktree            *worktreeConfig `json:"worktree,omitempty"`
	Directory           string          `json:"directory"`
	SourceDirectory     string          `json:"sourceDirectory,omitempty"`
	Repository          string          `json:"repository"`
	Base                string          `json:"base"`
	TokenFile           string          `json:"tokenFile"`
	Check               string          `json:"check"`
	ArtifactPath        string          `json:"artifactPath,omitempty"`
	AllowPullRequests   bool            `json:"allowPullRequests,omitempty"`
	AllowExec           bool            `json:"allowExec,omitempty"`
	AllowedExecPrefixes []string        `json:"allowedExecPrefixes,omitempty"`
}

type source interface {
	Preflight(context.Context, string) (agentgithub.SourceInfo, error)
	Fetch(context.Context, string, string) (agentgithub.Files, error)
	Checks(context.Context, string, string) (any, error)
	ChecksDetailed(context.Context, string, string, agentgithub.Detail) (any, error)
	Publish(context.Context, string, string, agentgithub.Files, agentgithub.Files, string, string) (agentgithub.PullRequest, error)
	PublishDirectory(context.Context, string, agentgithub.Patch, string, string, string) (agentgithub.PullRequest, error)
	PublishDirectoryDelta(context.Context, string, agentgithub.Delta, string, string, string) (agentgithub.PullRequest, error)
	UpdatePullRequest(context.Context, string, string, string, agentgithub.Files, agentgithub.Files, string) (agentgithub.PullRequest, error)
	UpdateDirectoryDelta(context.Context, string, agentgithub.Delta, string, string, string) (agentgithub.PullRequest, error)
	DescribePullRequest(context.Context, string, agentgithub.PullRequest, string, string) (agentgithub.PullRequest, error)
}

func (p project) editableDirectory() string {
	if p.Actor != nil {
		return agentgithub.NormalizeEditableScope(p.Actor.Directory)
	}
	return agentgithub.NormalizeEditableScope(p.SourceDirectory)
}

type workspaceStore struct {
	mu          sync.Mutex
	sweepMu     sync.Mutex
	gitMu       sync.Mutex
	refused     atomic.Pointer[refusal] // until a fetch works
	config      project
	image       string
	disk        *os.Root
	github      source
	actors      actorDriver
	guests      *preparedGuests          // nil without a prepared image
	jobs        map[string]*pendingCheck // the background runs, by scope
	inFlight    map[string]bool
	placed      map[string]*sharedRoom // the scopes whose command has a place, and where that counts
	line        []*waiter
	unsaid      map[string]string // why a run did not start, by scope, where the record could not be written
	freed       chan struct{}     // closed when a place may be free, nil without anybody who waits
	following   bool              // somebody looks after the line
	held        bool
	capacity    func(context.Context) allowance // nil gives one place
	handed      map[string]map[string]int       // lines of guides, by scope and blob
	run         func(context.Context, string, agentgithub.Files, string, string) (result, []byte, error)
	runWorktree func(context.Context, string, string, bool) (result, error)
	now         func() time.Time
}

func (s *workspaceStore) setInFlight(scope string, busy bool) {
	if busy {
		if s.inFlight == nil {
			s.inFlight = make(map[string]bool)
		}
		s.inFlight[scope] = true
		return
	}
	delete(s.inFlight, scope)
}

const (
	taskLifetime       = 24 * time.Hour
	minDraftHours      = 24
	maxDraftHours      = 720
	maxTasks           = 16
	maxChecks          = 24
	maxPublishAttempts = 5
	maxEdits           = 256

	// cleanupPending is the phase of a draft whose checkout is being removed.
	cleanupPending = "cleanup pending"
)

var (
	scopePattern  = regexp.MustCompile("^[a-f0-9]{64}$")
	commitPattern = regexp.MustCompile("^[a-f0-9]{40}$")
	errStale      = errors.New("task missing, expired or changed. Read workspace_status before continuing")
)

// revisionError refuses a call for a draft that is still there at another
// revision. It is an errStale to errors.Is.
type revisionError struct{ current int }

func (e revisionError) Error() string {
	return fmt.Sprintf("the draft is at revision %d now. Read workspace_status to see what changed, then call again with revision %d", e.current, e.current)
}

func (revisionError) Is(target error) bool { return target == errStale }

// staleError says why w is not the draft of task at revision. Only the
// draft's own task is told its revision.
func staleError(w *workspace, task string, revision int) error {
	if w != nil && w.Task == task && w.Revision != revision {
		return revisionError{w.Revision}
	}
	return errStale
}

func openWorkspaces(path, image string) (*workspaceStore, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: operator-supplied configuration path.
	if err != nil {
		return nil, err
	}
	var cfg project
	if err := strictjson.DecodeBytes(data, &cfg, false); err != nil {
		return nil, err
	}
	return configuredStore(cfg, image)
}

func configuredStore(cfg project, image string) (*workspaceStore, error) {
	if cfg.Worktree != nil && cfg.Worktree.Actor != nil {
		image = cfg.Worktree.Actor.Image
		if cfg.Profile == nil {
			cfg.threadIdle = true
		}
	}
	if cfg.SourceDirectory != "" && (cfg.Actor != nil || !agentgithub.ValidEditableScope(cfg.SourceDirectory)) {
		return nil, errors.New("sourceDirectory must be a valid GitHub directory and cannot be combined with agentSubstrate")
	}
	for _, prefix := range cfg.AllowedExecPrefixes {
		if !bounded(prefix, 256) {
			return nil, errors.New("allowedExecPrefixes entries must be nonempty strings up to 256 bytes")
		}
	}
	if !filepath.IsAbs(cfg.Directory) || (cfg.Actor == nil && !cfg.Worktree.validImage(image)) || !bounded(cfg.Check, 4096) ||
		(cfg.ArtifactPath != "" && !agentgithub.ValidPath(cfg.ArtifactPath)) {
		return nil, errors.New("configure an absolute workspace directory, check command, pinned image and valid optional artifact path")
	}
	var github source
	var err error
	switch {
	case cfg.Worktree != nil:
		if err := cfg.Worktree.validate(cfg, image); err != nil {
			return nil, err
		}
		if !cfg.Worktree.BrokerPublish {
			github, err = agentgithub.New(cfg.Repository, cfg.Base, cfg.TokenFile)
			if err != nil {
				return nil, err
			}
		}
	case cfg.Actor != nil:
		if err := cfg.Actor.validate(cfg); err != nil {
			return nil, err
		}
		image = cfg.Actor.Image
	default:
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
	s := &workspaceStore{
		config: cfg, image: image, disk: disk, github: github,
		inFlight: make(map[string]bool),
		run:      runSnapshot,
		now:      func() time.Time { return time.Now().UTC() },
	}
	if cfg.Worktree != nil {
		s.runWorktree = s.execWorktreeDocker
		if cfg.Worktree.Prepare != nil {
			s.guests = newPreparedGuests(s)
		}
		if cfg.Worktree.Actor != nil {
			s.runWorktree = s.execWorktreeActor
			s.actors = cfg.Worktree.Actor
		}
	}
	if cfg.Actor != nil {
		s.actors = cfg.Actor
	}
	return s, nil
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
	Executions      int                      `json:"executions,omitempty"`
	Checks          int                      `json:"checks"`
	Edits           int                      `json:"edits"`
	Phase           string                   `json:"phase"`
	Verified        bool                     `json:"verified"`
	Artifact        string                   `json:"artifact,omitempty"`
	OutputDigest    string                   `json:"outputDigest,omitempty"`
	PublishAttempts int                      `json:"publishAttempts,omitempty"`
	Conflicts       []string                 `json:"conflicts,omitempty"`
	PR              *agentgithub.PullRequest `json:"pullRequest,omitempty"`
}

type workspace struct {
	checkpoint
	Project           string
	ThreadIdle        bool                    `json:"threadIdle,omitempty"`
	CheckedDelta      string                  `json:"checkedDelta,omitempty"`
	CheckedWith       string                  `json:"checkedWith,omitempty"`
	EditedPaths       map[string]bool         `json:"editedPaths,omitempty"`
	Alternate         bool                    `json:"alternate,omitempty"`
	PreviousReview    string                  `json:"previousReview,omitempty"`
	BaseUpdate        *agentgithub.BaseUpdate `json:"baseUpdate,omitempty"`
	RootTreeSHA       string                  `json:"rootTreeSHA,omitempty"`
	Original          agentgithub.Files
	Files             agentgithub.Files
	Build             []byte
	LastCheck         *result
	Screenshot        []byte     `json:"screenshot,omitempty"`
	LastExec          *result    `json:"lastExec,omitempty"`
	Queued            *queuedRun `json:"queued,omitempty"`
	NotRun            *unstarted `json:"notRun,omitempty"`
	PublishIntent     string
	PendingDigest     string       `json:"pendingDigest,omitempty"`
	PublishRevision   int          `json:"publishRevision,omitempty"`
	ConfirmedIntent   string       `json:"confirmedIntent,omitempty"`
	PublishedRevision int          `json:"publishedRevision,omitempty"`
	PublishedHead     string       `json:"publishedHead,omitempty"`
	Took              []takenDraft `json:"took,omitempty"` // the helpers' drafts whose changes are in this one

	// The files are the same from the revision SameSince to SameUntil. That is
	// an earlier one than the draft's after anything that is not a step.
	SameSince int `json:"sameSince,omitempty"`
	SameUntil int `json:"sameUntil,omitempty"`

	retired *retiredTemplate
}

// step gives a draft its next revision without a change to its files.
func (w *workspace) step() {
	if w.SameUntil != w.Revision {
		w.SameSince = w.Revision
	}
	w.Revision++
	w.SameUntil = w.Revision
}

// sameSince tells whether the files are the same as at an earlier revision.
func (w *workspace) sameSince(revision int) bool {
	return w.SameUntil == w.Revision && w.SameSince <= revision && revision < w.Revision
}

// A catalog opt-in may be revoked. It cannot prolong pre-existing drafts
// or a publication attempt whose outcome is unknown.
func (s *workspaceStore) threadIdle(w *workspace) bool {
	return s.config.threadIdle && (w == nil || w.ThreadIdle && w.retired == nil && (!w.publicationStarted() || w.publicationConfirmed()))
}

func (s *workspaceStore) lifetime() time.Duration {
	if s.config.draftLifetime > 0 {
		return s.config.draftLifetime
	}
	return taskLifetime
}

// publicationConfirmed is a recorded pull request with nothing in flight.
func (w *workspace) publicationConfirmed() bool {
	return w.PR != nil && w.PublishIntent == "" && w.PublishRevision == 0 && w.PendingDigest == ""
}

// allPublished is a draft with nothing that its pull request lacks: it was
// not edited or checked since the publication was confirmed.
func (w *workspace) allPublished() bool {
	return w.retired == nil && w.Phase == "published" && w.publicationConfirmed()
}

func (w *workspace) publicationStarted() bool {
	return w.PR != nil || w.PublishedHead != "" || w.PublishedRevision != 0 ||
		w.PublishIntent != "" || w.PublishRevision != 0 || w.PendingDigest != "" || w.PublishAttempts != 0 ||
		w.Phase == "published" || w.Phase == "publication uncertain" || w.Phase == "submitted to server, use workspace_ci to confirm publication"
}

// Only successful work renews a draft. Saving a dispatch receipt, polling or
// reconciling after a crash must leave the original deadline intact.
func (s *workspaceStore) renewDraft(w *workspace) {
	if !s.threadIdle(w) {
		return
	}
	now := s.now()
	if next := now.Add(s.lifetime()); now.Before(w.ExpiresAt) && next.After(w.ExpiresAt) {
		w.ExpiresAt = next
	}
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (s *workspaceStore) projectID() string {
	return projectDigest(s.config, s.image)
}

func projectDigest(p project, image string) string {
	if p.identity != "" {
		return digest([]byte(p.identity))
	}
	if p.Actor != nil {
		cfg := *p.Actor
		cfg.Retired = nil
		p.Actor = &cfg
	}
	if p.Worktree != nil && p.Worktree.Prepare != nil {
		// A draft outlives the images that its commands run in.
		cfg := *p.Worktree
		cfg.Prepare = nil
		p.Worktree = &cfg
	}
	// Preserve the existing digest for standalone projects.
	if p.binding != "" {
		image += ":" + p.binding
	}
	b, _ := json.Marshal([]any{p, image})
	return digest(b)
}

func (s *workspaceStore) load(scope string) (*workspace, error) {
	w, expired, err := s.loadUnlockedCheck(scope)
	if expired {
		_ = s.reconcileScope(scope)
	}
	return w, err
}

func (s *workspaceStore) reconcileScope(scope string) error {
	if s.actors != nil {
		s.reconcileActor(scope, "")
		if s.actorState(scope, nil) != "unassigned" {
			return errors.New("workspace actor cleanup pending")
		}
	}
	if s.config.Worktree != nil {
		return s.worktreeRemove(scope)
	}
	return nil
}

func (s *workspaceStore) brokerPublish() bool {
	return s.config.Actor != nil || (s.config.Worktree != nil && s.config.Worktree.BrokerPublish)
}

func (s *workspaceStore) supportsBackground() bool {
	return (s.config.Actor != nil && s.config.Actor.Stateful) || s.config.Worktree != nil
}

func (s *workspaceStore) backgroundTimeout() time.Duration {
	if s.config.Worktree != nil {
		return time.Duration(s.config.Worktree.backgroundTimeout()) * time.Second
	}
	return agentguest.BackgroundTimeout
}

func (s *workspaceStore) loadUnlockedCheck(scope string) (*workspace, bool, error) {
	raw, err := s.disk.ReadFile(scope + ".task")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	var w workspace
	if err != nil || json.Unmarshal(raw, &w) != nil || w.Task == "" {
		return nil, false, errors.New("workspace snapshot is unavailable")
	}
	if !s.now().Before(w.ExpiresAt) {
		expiredActor, derr := s.discardLocked(scope)
		return nil, expiredActor, derr
	}
	if w.Project != s.projectID() {
		// Permit explicit historical pins for inspection only. Recompute
		// the entire original binding, including cluster and grant settings.
		if cfg := s.config.Actor; cfg != nil {
			for _, pin := range cfg.Retired {
				old, p := *cfg, s.config
				old.Template, old.Image, old.SHA, old.Stateful = pin.Template, pin.Image, pin.SHA, pin.Stateful
				p.Actor = &old
				if w.SHA == pin.SHA && w.Project == projectDigest(p, pin.Image) {
					w.retired = &pin
					return &w, false, nil
				}
			}
		}
		return nil, false, errors.New("workspace settings changed. Restore the original project configuration or expire its snapshot")
	}
	// A publication on its way is confirmed against the draft as it was
	// approved, and the old check counts until then.
	if w.Verified && w.PublishIntent == "" && w.CheckedWith != s.config.checkedWith {
		w.invalidate()
		if w.Phase == "verified" {
			w.Phase = "edited"
		}
	}
	return &w, false, nil
}

// Save the intent before contacting a publisher or launching a command.
// The complete checkpoint, source and proof advance together on rename.
func (s *workspaceStore) save(scope string, w *workspace) error {
	return s.persist(scope, ".task", w)
}

func (s *workspaceStore) persist(scope, suffix string, value any) error {
	tmp := scope + ".pending"
	f, err := s.disk.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return unsaved(err, "cannot create workspace checkpoint")
	}
	defer func() { _ = s.disk.Remove(tmp) }()
	err = json.NewEncoder(f).Encode(value)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = s.disk.Rename(tmp, scope+suffix)
	}
	if err != nil {
		return unsaved(err, "cannot commit workspace checkpoint")
	}
	dir, err := s.disk.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// unsaved says why a file of a draft was not written: the disk is full, or what
// else says.
func unsaved(err error, what string) error {
	if errors.Is(err, syscall.ENOSPC) {
		return errUnsaved
	}
	return errors.New(what)
}

type actorCandidate struct {
	worktree bool
	scope    string
	liveTask string
}

func (s *workspaceStore) scanDiskLocked() (int, []actorCandidate, error) {
	entries, err := fs.ReadDir(s.disk.FS(), ".")
	if err != nil {
		return 0, nil, err
	}
	count := 0
	live := make(map[string]string)
	for _, entry := range entries {
		name := entry.Name()
		if prefix, ok := strings.CutSuffix(name, ".pending"); ok && scopePattern.MatchString(prefix) {
			if s.running(prefix) || s.inFlight[prefix] {
				continue
			}
			if err := s.disk.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return 0, nil, err
			}
			continue
		}
		prefix, ok := strings.CutSuffix(name, ".task")
		if !ok || !scopePattern.MatchString(prefix) {
			continue
		}
		if s.running(prefix) || s.inFlight[prefix] {
			count++
			live[prefix] = "in-flight"
			continue
		}
		file, err := s.disk.Open(name)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return 0, nil, err
		}
		// Check only the prefix. The large file maps and artifacts follow it.
		var c checkpoint
		dec := json.NewDecoder(file)
		_, err = dec.Token()
		for err == nil && dec.More() && (c.Task == "" || c.ExpiresAt.IsZero()) {
			key, e := dec.Token()
			if e != nil {
				err = e
				break
			}
			if key == "task" {
				err = dec.Decode(&c.Task)
			} else if key == "expiresAt" {
				err = dec.Decode(&c.ExpiresAt)
			} else {
				var discard json.RawMessage
				err = dec.Decode(&discard)
			}
		}
		_ = file.Close()
		if err != nil || c.ExpiresAt.IsZero() || c.Task == "" {
			slog.Error("ignoring corrupt workspace snapshot", "file", name, "error", err)
			continue
		}
		if !s.now().Before(c.ExpiresAt) {
			if err := s.disk.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return 0, nil, err
			}
		} else {
			live[prefix] = c.Task
			count++
		}
	}
	var orphans []actorCandidate
	for _, entry := range entries {
		if scope, ok := strings.CutSuffix(entry.Name(), ".actor"); ok && scopePattern.MatchString(scope) && !s.running(scope) && !s.inFlight[scope] {
			orphans = append(orphans, actorCandidate{scope: scope, liveTask: live[scope]})
		}
		scope, checkout := strings.CutPrefix(entry.Name(), "wt-")
		alternate := strings.HasSuffix(scope, alternateSuffix)
		scope = strings.TrimSuffix(scope, alternateSuffix)
		// One cleanup removes both slots. Do not reserve a scope twice.
		if alternate {
			if _, err := s.disk.Lstat("wt-" + scope); err == nil {
				continue
			}
		}
		if checkout && entry.IsDir() && scopePattern.MatchString(scope) && live[scope] == "" && !s.running(scope) && !s.inFlight[scope] {
			orphans = append(orphans, actorCandidate{scope: scope, worktree: true})
		}
	}
	return count, orphans, nil
}

func (s *workspaceStore) sweep() (int, error) {
	count, orphans, err := s.scanDiskLocked()
	if err != nil {
		return 0, err
	}
	for _, orphan := range orphans {
		if s.config.Worktree != nil && orphan.worktree {
			if err := s.worktreeRemove(orphan.scope); err != nil {
				count++
			}
			continue
		}
		s.reconcileActor(orphan.scope, orphan.liveTask)
		// A failed cleanup still occupies a slot. Never allow new
		// conversations to accumulate unbounded orphan allocations.
		if orphan.liveTask == "" && s.actorState(orphan.scope, nil) != "unassigned" {
			count++
		}
	}
	return count, nil
}

func (s *workspaceStore) reapOnce() (int, error) {
	s.sweepMu.Lock()
	defer s.sweepMu.Unlock()
	s.mu.Lock()
	locked := true
	defer func() {
		if locked {
			s.mu.Unlock()
		}
	}()
	return s.reapLocked(&locked)
}

func (s *workspaceStore) reapLocked(locked *bool) (int, error) {
	count, candidates, err := s.scanDiskLocked()
	if err != nil {
		return 0, err
	}
	var dirty []actorCandidate
	for _, c := range candidates {
		if s.config.Worktree != nil && c.worktree {
			s.setInFlight(c.scope, true)
			dirty = append(dirty, c)
			continue
		}
		lease, lerr := s.lease(c.scope)
		if lerr == nil && (lease == nil || c.liveTask != "" && lease.Task == c.liveTask && lease.Project == s.projectID() && lease.Suspended) {
			continue
		}
		s.setInFlight(c.scope, true)
		dirty = append(dirty, c)
	}
	if len(dirty) == 0 {
		return count, nil
	}
	*locked = false
	s.mu.Unlock()
	defer func() {
		if !*locked {
			s.mu.Lock()
			*locked = true
		}
		for _, c := range dirty {
			s.setInFlight(c.scope, false)
		}
	}()
	for _, c := range dirty {
		if s.config.Worktree != nil && c.worktree {
			if err := s.worktreeRemove(c.scope); err != nil {
				count++
			}
			continue
		}
		s.reconcileActor(c.scope, c.liveTask)
	}
	s.mu.Lock()
	*locked = true
	for _, c := range dirty {
		s.setInFlight(c.scope, false)
		if s.config.Worktree != nil && c.worktree {
			continue
		}
		if c.liveTask == "" && s.actorState(c.scope, nil) != "unassigned" {
			count++
		}
	}
	return count, nil
}

func (s *workspaceStore) reap(ctx context.Context) {
	if s.guests != nil {
		go s.guests.loop(ctx)
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.tend(ctx)
		}
	}
}

// tend is the work of each minute.
func (s *workspaceStore) tend(ctx context.Context) {
	_, _ = s.reapOnce()
	s.endTaken()
	s.guests.tidy(ctx)
}

// makeRoom discards one published draft on a full worker, so long lifetimes
// cannot keep new work out. Everything in it is on its pull request. A closed
// pull request goes first, then the draft that would expire first.
func (s *workspaceStore) makeRoom(locked *bool) (bool, error) {
	if s.config.Worktree == nil {
		return false, nil
	}
	entries, err := fs.ReadDir(s.disk.FS(), ".")
	if err != nil {
		return false, err
	}
	var scope string
	var pick *workspace
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".task")
		if !ok || !scopePattern.MatchString(id) || s.running(id) || s.inFlight[id] {
			continue
		}
		w, _, err := s.loadUnlockedCheck(id)
		if err != nil || w == nil || !w.allPublished() {
			continue
		}
		open, pickOpen := w.PR.State == "open", pick != nil && pick.PR.State == "open"
		if pick == nil || pickOpen && !open || open == pickOpen && w.ExpiresAt.Before(pick.ExpiresAt) {
			scope, pick = id, w
		}
	}
	if pick == nil {
		return false, nil
	}
	return true, s.closeDraft(scope, pick, locked)
}

// closeDraft removes a draft's checkout and then its record. The saved phase
// keeps a cleanup that fails halfway from being used as a draft again: it can
// only be inspected or retried.
func (s *workspaceStore) closeDraft(scope string, w *workspace, locked *bool) error {
	if w.Phase != cleanupPending {
		w.Phase = cleanupPending
		w.invalidate()
		// On a full disk the removal is what makes room.
		if err := s.save(scope, w); err != nil && !errors.Is(err, errUnsaved) {
			return err
		}
	}
	*locked = false
	s.mu.Unlock()
	err := s.reconcileScope(scope)
	s.mu.Lock()
	*locked = true
	if err != nil {
		return err
	}
	_, err = s.discardLocked(scope)
	return err
}

func (s *workspaceStore) openLocked(ctx context.Context, a workspaceArgs, w *workspace, locked *bool) (any, error) {
	// A live worktree can pin the checkout itself, so only the goal is needed.
	// A value that is given is still held to the configured one.
	fromGoal := s.config.Worktree != nil && s.config.Worktree.FetchBeforeOpen
	if fromGoal {
		a.SourceDirectory = cmp.Or(a.SourceDirectory, s.config.SourceDirectory)
		a.Repository = cmp.Or(a.Repository, s.config.Repository)
		a.Base = cmp.Or(a.Base, s.config.Base)
	}
	// A delayed approval for a subtree must fail if the worker has
	// since been pointed at its sibling or at the whole repository.
	if a.SourceDirectory != s.config.SourceDirectory {
		return nil, errors.New("sourceDirectory changed or missing. Check workspace_status")
	}
	if a.Repository != s.config.Repository || a.Base != s.config.Base || !commitPattern.MatchString(a.SHA) && (a.SHA != "" || !fromGoal) || !bounded(a.Goal, 1024) || !bounded(a.Criteria, 1024) {
		return nil, errors.New("supply the configured repository and base, its full lowercase commit SHA, goal and acceptance criteria")
	}
	if w != nil {
		if (a.SHA == "" || w.SHA == a.SHA) && w.Goal == a.Goal && w.Criteria == a.Criteria {
			*locked = false
			s.mu.Unlock()
			return s.opened(ctx, a.Scope, w.checkpoint), nil
		}
		return nil, errors.New("finish or close the existing task before opening another")
	}
	count, err := s.reapLocked(locked)
	if err != nil {
		return nil, err
	}
	if count >= maxTasks {
		freed, err := s.makeRoom(locked)
		if err != nil {
			return nil, err
		}
		if !freed || count > maxTasks {
			return nil, fmt.Errorf("this sandbox has %d drafts, which is its limit, so no other was opened. The owner can end one that is no longer needed with \"End sandbox\" in its chat. Then try again", maxTasks)
		}
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	w = &workspace{
		checkpoint: checkpoint{Task: hex.EncodeToString(id[:]), Revision: 1, SHA: a.SHA, ExpiresAt: s.now().Add(s.lifetime()), Goal: a.Goal, Criteria: a.Criteria, Phase: "opened"},
		Project:    s.projectID(),
		ThreadIdle: s.config.threadIdle,
	}
	var files agentgithub.Files
	switch {
	case s.config.Actor != nil:
		cfg := s.config.Actor
		if a.SHA != cfg.SHA {
			return nil, errors.New("use the pinned SHA from workspace_status")
		}
		*locked = false
		s.mu.Unlock()
		reply, runErr := s.runActor(ctx, a.Scope, w, "", "", false)
		s.mu.Lock()
		*locked = true
		if runErr != nil {
			return nil, runErr
		}
		files = reply.Files
		w.RootTreeSHA = reply.TreeSHA
	case s.config.Worktree != nil:
		*locked = false
		s.mu.Unlock()
		sha, treeSHA, openErr := s.worktreeOpen(ctx, a.Scope, a.SHA)
		s.mu.Lock()
		*locked = true
		if openErr != nil {
			return nil, openErr
		}
		w.SHA, w.RootTreeSHA = sha, treeSHA
		if err := s.save(a.Scope, w); err != nil {
			return nil, err
		}
		*locked = false
		s.mu.Unlock()
		return s.opened(ctx, a.Scope, w.checkpoint), nil
	default:
		*locked = false
		s.mu.Unlock()
		files, err = s.github.Fetch(ctx, a.SHA, s.config.editableDirectory())
		s.mu.Lock()
		*locked = true
		if err != nil {
			return nil, err
		}
	}
	if dir := s.config.editableDirectory(); dir != "" {
		if len(files) == 0 {
			return nil, errors.New("no files in configured directory")
		}
		for name := range files {
			if !strings.HasPrefix(name, dir+"/") {
				return nil, errors.New("unexpected checkout path")
			}
		}
	} else if s.config.Actor != nil {
		if len(files) == 0 {
			return nil, errors.New("no editable files in configured directory")
		}
		for name := range files {
			if !agentgithub.ValidEditablePath(name) {
				return nil, errors.New("unexpected checkout path")
			}
		}
	}
	if err := agentgithub.Validate(files); err != nil {
		return nil, err
	}
	w.Original, w.Files = files, maps.Clone(files)
	return w.checkpoint, s.save(a.Scope, w)
}

func (w *workspace) invalidate() {
	w.Verified = false
	w.LastCheck = nil
	w.Build = nil
	w.Artifact = ""
	w.OutputDigest = ""
	w.CheckedDelta = ""
	w.CheckedWith = ""
}

func (s *workspaceStore) checkLocked(ctx context.Context, a workspaceArgs, w *workspace, locked *bool) (any, error) {
	if len(w.Conflicts) > 0 {
		return nil, errors.New("resolve every conflicting path with workspace_edit before checking")
	}
	if a.Command != s.config.Check || a.Image != s.image {
		return nil, errors.New("command and image must exactly match workspace_status")
	}
	if a.Background && !s.supportsBackground() {
		return nil, errors.New("background checks require a stateful actor or worktree worker")
	}
	cbURL, cbToken, err := s.watchCallback(a)
	if err != nil {
		return nil, err
	}
	if w.Checks >= maxChecks {
		return nil, errors.New("workspace check limit reached")
	}
	if err := s.guests.usable(ctx, w.SHA); err != nil {
		return nil, err
	}
	job := &pendingCheck{scope: a.Scope, done: make(chan struct{}), callbackURL: cbURL, callbackToken: cbToken}
	if a.queue {
		return s.enqueueLocked(ctx, job, w)
	}
	w.begin(job)
	w.step()
	if err := s.save(a.Scope, w); err != nil {
		return nil, err
	}
	if a.Background {
		return s.launchLocked(ctx, job, w), nil
	}
	if s.outlastsCall() {
		return s.attendLocked(ctx, job, w, locked)
	}
	var out result
	var build []byte
	switch {
	case s.config.Actor != nil:
		*locked = false
		s.mu.Unlock()
		reply, runErr := s.runActor(ctx, a.Scope, w, a.Command, "", false)
		s.mu.Lock()
		*locked = true
		if runErr != nil {
			return nil, runErr
		}
		out = result{ExitCode: reply.ExitCode, Output: reply.Output, Truncated: reply.Truncated}
	case s.config.Worktree != nil:
		*locked = false
		s.mu.Unlock()
		out, err = s.checkWorktree(ctx, a.Scope, w, false)
		s.mu.Lock()
		*locked = true
	default:
		*locked = false
		s.mu.Unlock()
		out, build, err = s.run(ctx, s.image, w.Files, a.Command, s.config.ArtifactPath)
		s.mu.Lock()
		*locked = true
	}
	if err != nil {
		return nil, err
	}
	current, expired, loadErr := s.loadUnlockedCheck(a.Scope)
	if expired {
		*locked = false
		s.mu.Unlock()
		_ = s.reconcileScope(a.Scope)
		s.mu.Lock()
		*locked = true
		return nil, errStale
	}
	if loadErr != nil || current == nil || current.Task != w.Task || current.Revision != w.Revision || current.Project != w.Project {
		return nil, staleError(current, w.Task, w.Revision)
	}
	current.CheckedDelta = w.CheckedDelta
	return s.finishCheck(a.Scope, current, out, build)
}

func execAllowed(cmd string, prefixes []string) bool {
	if len(prefixes) == 0 {
		return true
	}
	trimmed := strings.TrimSpace(cmd)
	for _, p := range prefixes {
		if strings.HasSuffix(p, " ") || strings.HasSuffix(p, "\t") || strings.HasSuffix(p, "/") {
			if strings.HasPrefix(trimmed, p) {
				return true
			}
			continue
		}
		if trimmed == p || strings.HasPrefix(trimmed, p+" ") || strings.HasPrefix(trimmed, p+"\t") {
			return true
		}
	}
	return false
}

func (s *workspaceStore) execLocked(ctx context.Context, a workspaceArgs, w *workspace, locked *bool) (any, error) {
	if !s.config.AllowExec || !bounded(a.Command, 16<<10) {
		return nil, errors.New("workspace command execution is disabled or command is invalid")
	}
	if !execAllowed(a.Command, s.config.AllowedExecPrefixes) {
		return nil, errors.New("command does not match allowedExecPrefixes")
	}
	if a.Background && !s.supportsBackground() {
		return nil, errors.New("background execution requires a stateful actor or worktree worker")
	}
	cbURL, cbToken, err := s.watchCallback(a)
	if err != nil {
		return nil, err
	}
	if p := s.config.Profile; p != nil && p.MaxExecutions > 0 && w.Executions >= p.MaxExecutions {
		return nil, errors.New("workspace execution limit reached")
	}
	if a.Screenshot != "" {
		if err := s.allowCapture(ctx, a); err != nil {
			return nil, err
		}
	}
	if a.Keep && (s.guests == nil || len(w.Conflicts) > 0 || w.Edits >= maxEdits) {
		return nil, errors.New("keep requires a prepared sandbox, resolved conflicts and an available edit")
	}
	if err := s.guests.usable(ctx, w.SHA); err != nil {
		return nil, err
	}
	prevPhase := w.Phase
	job := &pendingCheck{scope: a.Scope, done: make(chan struct{}), isExec: true, command: a.Command, keep: a.Keep, screenshot: a.Screenshot, prevPhase: prevPhase, callbackURL: cbURL, callbackToken: cbToken}
	if a.queue {
		return s.enqueueLocked(ctx, job, w)
	}
	w.begin(job)
	w.step()
	if !a.Background && s.config.Worktree == nil {
		w.Phase = prevPhase
	}
	if err := s.save(a.Scope, w); err != nil {
		return nil, err
	}
	if a.Background {
		return s.launchLocked(ctx, job, w), nil
	}
	if s.outlastsCall() {
		return s.attendLocked(ctx, job, w, locked)
	}
	var out result
	switch {
	case s.config.Actor != nil:
		*locked = false
		s.mu.Unlock()
		reply, runErr := s.runActor(ctx, a.Scope, w, "", a.Command, false)
		s.mu.Lock()
		*locked = true
		if runErr != nil {
			return nil, runErr
		}
		out = result{ExitCode: reply.ExitCode, Output: reply.Output, Truncated: reply.Truncated}
	case s.config.Worktree != nil:
		*locked = false
		s.mu.Unlock()
		out, err = s.execWorktree(ctx, a.Scope, w, a.Command, false, a.Keep, a.Screenshot)
		s.mu.Lock()
		*locked = true
	default:
		*locked = false
		s.mu.Unlock()
		out, _, err = s.run(ctx, s.image, w.Files, a.Command, "")
		s.mu.Lock()
		*locked = true
	}
	if err != nil {
		return nil, err
	}
	current, expired, loadErr := s.loadUnlockedCheck(a.Scope)
	if expired {
		*locked = false
		s.mu.Unlock()
		_ = s.reconcileScope(a.Scope)
		s.mu.Lock()
		*locked = true
		return nil, errStale
	}
	if loadErr != nil || current == nil || current.Task != w.Task || current.Revision != w.Revision || current.Project != w.Project {
		return nil, staleError(current, w.Task, w.Revision)
	}
	current.capture(&out, a.Screenshot)
	return s.finishExec(ctx, a.Scope, current, out, prevPhase, a.Keep)
}

// A draft has one background run at most, which runs or waits in line. Only the
// actor lease can change outside mu. Keep the durable draft unverified until the
// actor suspends.
type pendingCheck struct {
	scope         string
	cancel        context.CancelFunc // nil while it waits
	done          chan struct{}
	isExec        bool
	command       string
	keep          bool
	screenshot    string
	prevPhase     string
	callbackURL   string
	callbackToken string
	ends          time.Time

	// attended holds while a call waits for the end, which then learns the
	// answer and keeps the draft's place.
	attended bool
	answer   any
	err      error

	// The rest is for a run that waits in line.
	waiting  bool
	ctx      context.Context // of the call, with the variables that it brought
	task     string
	revision int
	until    time.Time
	blocked  error  // why its sandbox cannot take it yet
	adopted  bool   // the settings changed while it waited
	work     string // what the environment's commands were at the call
}

// phase is a draft's for as long as it is busy with the run.
func (job *pendingCheck) phase() string {
	if job.isExec {
		return "checking"
	}
	return "check interrupted or in progress"
}

// begin counts an attempt as it starts and drops what it replaces.
func (w *workspace) begin(job *pendingCheck) {
	w.NotRun = nil
	if job.isExec {
		w.LastExec = nil
		w.Executions++
	} else {
		w.invalidate()
		w.Checks++
	}
	w.Phase = job.phase()
}

// running tells whether a draft is busy with a run in the background, also with
// one that waits in line.
func (s *workspaceStore) running(scope string) bool {
	return s.jobs[scope] != nil
}

func (s *workspaceStore) addJobLocked(job *pendingCheck) {
	if s.jobs == nil {
		s.jobs = map[string]*pendingCheck{}
	}
	s.jobs[job.scope] = job
}

// launchLocked starts a run in the background and answers what the agent is
// told of it.
func (s *workspaceStore) launchLocked(ctx context.Context, job *pendingCheck, w *workspace) map[string]any {
	limit := min(s.backgroundTimeout()+time.Minute, w.ExpiresAt.Sub(s.now()))
	run, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
	job.cancel, job.ends = cancel, time.Now().Add(limit)
	s.addJobLocked(job)
	go s.runBackground(run, job, w)
	return job.started(w)
}

func (job *pendingCheck) started(w *workspace) map[string]any {
	left := time.Until(job.ends).Round(time.Second)
	return map[string]any{"task": w.Task, "revision": w.Revision, "running": true, "limitSeconds": int(left.Seconds())}
}

// outlastsCall tells whether a command goes on after the time that a call waits
// for it. In a worker for a single project it is stopped then.
func (s *workspaceStore) outlastsCall() bool {
	return s.linesUp() && s.guests != nil && s.backgroundTimeout() > s.callTimeout()
}

// callTimeout is how long a call waits for its command.
func (s *workspaceStore) callTimeout() time.Duration {
	return time.Duration(s.config.Worktree.foregroundTimeout()) * time.Second
}

// attendLocked runs a command for a call that waits for its end. If that takes
// too long, the command goes on as a run in the background. It stops with a
// caller that goes away before.
func (s *workspaceStore) attendLocked(ctx context.Context, job *pendingCheck, w *workspace, locked *bool) (any, error) {
	job.attended = true
	s.launchLocked(ctx, job, w)
	*locked = false
	s.mu.Unlock()
	limit := time.NewTimer(s.callTimeout())
	defer limit.Stop()
	select {
	case <-job.done:
	case <-limit.C:
	case <-ctx.Done():
	}
	s.mu.Lock()
	*locked = true
	if s.jobs[job.scope] == job {
		// Both can be true by now. Nobody would hear of a run whose caller is gone.
		if ctx.Err() == nil {
			job.attended = false
			answer := job.started(w)
			answer["background"] = job.goesOn()
			return answer, nil
		}
		job.cancel()
	}
	*locked = false
	s.mu.Unlock()
	<-job.done
	s.mu.Lock()
	*locked = true
	return job.answer, job.err
}

func (job *pendingCheck) goesOn() string {
	what := "command"
	if !job.isExec {
		what = "check"
	}
	return "This " + what + " takes longer than a call can wait. It goes on in the background, so do not start it again. You are told when it ends. Until then the draft can be read but not changed. workspace_cancel stops it."
}

// watchCallback is where to say that a background run ended. For an environment
// of a machine it is nowhere: the server watches those runs over its connection
// to the machine, which may have no way to the callback's address.
func (s *workspaceStore) watchCallback(a workspaceArgs) (string, string, error) {
	if s.config.identity != "" {
		return "", "", nil
	}
	return validWatchCallback(a.Background, a.CallbackURL, a.CallbackToken)
}

func validWatchCallback(background bool, rawURL, token string) (string, string, error) {
	if rawURL == "" && token == "" {
		return "", "", nil
	}
	if !background {
		return "", "", errors.New("watch callbacks apply only to background runs")
	}
	if rawURL == "" || token == "" {
		return "", "", errors.New("callbackUrl and callbackToken must both be provided")
	}
	if len(rawURL) > 1024 || len(token) < 16 || len(token) > 256 || strings.ContainsAny(token, "\r\n\x00") {
		return "", "", errors.New("invalid watch callback URL or token")
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.User != nil || u.Host == "" {
		return "", "", errors.New("invalid watch callback URL")
	}
	host := u.Hostname()
	if u.Scheme != "https" && !(u.Scheme == "http" && (host == "127.0.0.1" || host == "::1")) {
		return "", "", errors.New("watch callback URL must use https or loopback http")
	}
	return rawURL, token, nil
}

func (s *workspaceStore) cancelLocked(ctx context.Context, scope string, w *workspace, locked *bool) (any, error) {
	job := s.jobs[scope]
	if job == nil {
		return map[string]any{
			"task": w.Task, "revision": w.Revision, "canceled": false, "running": false, "phase": w.Phase,
		}, nil
	}
	if job.waiting {
		s.dropLocked(job, lineCanceled)
	} else {
		job.cancel()
	}
	*locked = false
	s.mu.Unlock()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case <-job.done:
	case <-timer.C:
	case <-ctx.Done():
	}
	s.mu.Lock()
	*locked = true
	current, expired, err := s.loadUnlockedCheck(scope)
	if err == nil && !expired && current != nil && current.Task == w.Task {
		w = current
	}
	return map[string]any{
		"task": w.Task, "revision": w.Revision, "canceled": true, "running": s.running(scope), "phase": w.Phase,
	}, nil
}

func (s *workspaceStore) runBackground(ctx context.Context, job *pendingCheck, w *workspace) {
	defer close(job.done)
	defer job.cancel()
	var out result
	var runErr error
	if s.config.Worktree != nil {
		if job.isExec {
			out, runErr = s.execWorktree(ctx, job.scope, w, job.command, true, job.keep, job.screenshot)
		} else {
			out, runErr = s.checkWorktree(ctx, job.scope, w, true)
		}
	} else {
		var reply agentguest.Response
		if job.isExec {
			reply, runErr = s.runActor(ctx, job.scope, w, "", job.command, true)
		} else {
			reply, runErr = s.runActor(ctx, job.scope, w, s.config.Check, "", true)
		}
		if runErr == nil {
			out = result{ExitCode: reply.ExitCode, Output: reply.Output, Truncated: reply.Truncated}
		}
	}
	s.mu.Lock()
	delete(s.jobs, job.scope)
	done := func() {}
	if !job.attended {
		s.leavePlaceLocked(job.scope)
		s.setInFlight(job.scope, true)
		done = func() { s.setInFlight(job.scope, false) }
	}
	current, expired, err := s.loadUnlockedCheck(job.scope)
	if expired || err != nil || current == nil || current.Task != w.Task || current.Revision != w.Revision || current.Project != w.Project {
		job.err = errStale
		s.mu.Unlock()
		_ = s.reconcileScope(job.scope)
		s.mu.Lock()
		done()
		s.mu.Unlock()
		return
	}
	if runErr != nil || ctx.Err() != nil {
		if job.isExec {
			current.Phase = "interrupted"
		} else {
			current.Phase = "check interrupted"
		}
		err = s.save(job.scope, current)
		job.err = cmp.Or(runErr, ctx.Err())
	} else {
		if job.isExec {
			current.capture(&out, job.screenshot)
			job.answer, err = s.finishExec(ctx, job.scope, current, out, job.prevPhase, job.keep)
		} else {
			current.CheckedDelta = w.CheckedDelta
			job.answer, err = s.finishCheck(job.scope, current, out, nil)
		}
		job.err = err
	}
	finalPhase, attended := current.Phase, job.attended
	done()
	s.mu.Unlock()
	if attended {
		return
	}
	if err != nil {
		slog.Error("background check result unavailable", "error", variablesFrom(ctx).redactError(err))
		return
	}
	if job.callbackURL != "" && job.callbackToken != "" {
		s.postWatchCallback(job.callbackURL, job.callbackToken, job.scope, w.Task, w.Revision, finalPhase)
	}
}

func (s *workspaceStore) postWatchCallback(callbackURL, token, scope, task string, revision int, phase string) {
	body, err := json.Marshal(map[string]any{
		"scope":    scope,
		"task":     task,
		"revision": revision,
		"phase":    phase,
	})
	if err != nil {
		return
	}
	ts := strconv.FormatInt(s.now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(token))
	_, _ = mac.Write([]byte(ts + "\n"))
	_, _ = mac.Write(body)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	reqCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, callbackURL, bytes.NewReader(body)) //nolint:gosec // G704: validWatchCallback allows only the address that the server gave.
	if err != nil {
		slog.Warn("watch callback request invalid", "error", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Substrate-Watch-Timestamp", ts)
	req.Header.Set("X-Substrate-Watch-Signature", sig)
	hc := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := hc.Do(req) //nolint:gosec // G704: validWatchCallback allows only the address that the server gave.
	if err != nil {
		slog.Warn("watch callback delivery failed", "error", err)
		return
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		slog.Warn("watch callback rejected", "status", resp.StatusCode)
	}
}

func (s *workspaceStore) finishExec(ctx context.Context, scope string, w *workspace, out result, prevPhase string, keep bool) (any, error) {
	if !s.now().Before(w.ExpiresAt) {
		return nil, errStale
	}
	kept, err := s.settleChanges(ctx, scope, w, &out, keep)
	if err != nil {
		return nil, err
	}
	w.LastExec = &out
	switch {
	case kept:
		w.Phase = "edited"
	case prevPhase == "published":
		w.Phase = prevPhase
	case w.Verified:
		w.Phase = "verified"
	case out.ExitCode == 0:
		w.Phase = "completed"
	default:
		w.Phase = "failed"
	}
	if out.ExitCode == 0 {
		s.renewDraft(w)
	}
	if err := s.save(scope, w); err != nil {
		return nil, err
	}
	res := map[string]any{"revision": w.Revision, "exitCode": out.ExitCode, "output": out.Output, "truncated": out.Truncated}
	if kept {
		res["phase"] = w.Phase
	}
	if s.threadIdle(w) {
		res["expiresAt"] = w.ExpiresAt
	}
	if len(out.Output) > 16<<10 {
		return mcp.LargeResult{Value: res}, nil
	}
	return res, nil
}

// settleChanges takes what a command changed into the draft if the call asked
// for it, and says in the output what became of it.
func (s *workspaceStore) settleChanges(ctx context.Context, scope string, w *workspace, out *result, keep bool) (kept bool, err error) {
	names := variablesFrom(ctx).redact(changedNames(out.changes))
	switch {
	case len(out.changes) == 0:
		if keep {
			out.note("The command changed no file of the draft.")
		}
		return false, nil
	case !keep:
		out.note("Changed in the sandbox only: " + names + ". To take such changes into the draft, run the command with keep=true.")
		return false, nil
	case out.ExitCode != 0:
		out.note("The command failed, so what it changed is not in the draft: " + names + ".")
		return false, nil
	}
	if err := s.keepChanges(ctx, scope, w, out.changes); err != nil {
		if w.Phase == "edit interrupted" {
			return false, err
		}
		out.note("Nothing was taken into the draft: " + err.Error() + ". The command changed " + names + ".")
		return false, nil
	}
	out.note("Taken into the draft: " + names + ".")
	return true, nil
}

func (s *workspaceStore) finishCheck(scope string, w *workspace, out result, build []byte) (any, error) {
	if !s.now().Before(w.ExpiresAt) {
		return nil, errStale
	}
	w.LastCheck = &out
	w.OutputDigest = digest([]byte(out.Output))
	w.Phase = "check failed"
	if out.killed() {
		// Nothing is known of the change, so its review names no output.
		w.OutputDigest, w.Phase = "", "check interrupted"
	}
	if out.ExitCode == 0 {
		if s.config.ArtifactPath != "" && len(build) == 0 {
			return nil, errors.New("configured build artifact is empty")
		}
		w.Verified, w.CheckedWith = true, s.config.checkedWith
		w.Phase = "verified"
		if len(build) > 0 {
			w.Artifact = digest(build)
			w.Build = build
		}
		s.renewDraft(w)
	}
	if err := s.save(scope, w); err != nil {
		return nil, err
	}
	res := map[string]any{"revision": w.Revision, "verified": w.Verified, "artifact": w.Artifact, "exitCode": out.ExitCode, "output": out.Output, "truncated": out.Truncated}
	if s.threadIdle(w) {
		res["expiresAt"] = w.ExpiresAt
	}
	if len(out.Output) > 16<<10 {
		return mcp.LargeResult{Value: res}, nil
	}
	return res, nil
}

// brokerRoom is what one publication may hold. The rest of MaxBrokerResult is
// for what workspace_ci adds when it repeats one whose answer was lost: the
// task, the base SHA and the review flag.
const brokerRoom = mcp.MaxBrokerResult - 1024

// tooLarge says why a delta that takes size bytes does not fit one publication.
// It carries both versions of every file it changes, so a small diff of large
// files can miss, and nothing in the diff shows it.
func tooLarge(d agentgithub.Delta, size int) error {
	sizes := map[string]int{}
	for _, files := range []agentgithub.Files{d.OriginalChanged, d.Changed} {
		for name, f := range files {
			sizes[name] += base64.StdEncoding.EncodedLen(len(f.Data))
		}
	}
	names := slices.SortedFunc(maps.Keys(sizes), func(a, b string) int {
		return cmp.Or(sizes[b]-sizes[a], strings.Compare(a, b))
	})
	largest := make([]string, 0, 3)
	for _, name := range names[:min(len(names), cap(largest))] {
		largest = append(largest, fmt.Sprintf("%s (%d KiB)", name, sizes[name]>>10))
	}
	return fmt.Errorf("a publication carries both versions of every file it changes, as base64. This one takes %d KiB, and %d KiB fit. The largest: %s. Publish the change in parts that touch fewer of them",
		size>>10+1, brokerRoom>>10, strings.Join(largest, ", "))
}

func (s *workspaceStore) publishLocked(ctx context.Context, a workspaceArgs, w *workspace, locked *bool) (any, error) {
	// Whether the check has passed is no condition: the approved review says
	// so in its header, and it is the person who decides on it.
	if !s.config.AllowPullRequests || len(w.Conflicts) > 0 || !bounded(a.Title, 256) || strings.ContainsAny(a.Title, "\r\n") || !bounded(a.Body, 8192) {
		return nil, errors.New("publication requires a draft without conflicts, a title, a body and enabled GitHub publishing")
	}
	vars := variablesFrom(ctx)
	if secret := vars.in([]byte(a.Title + "\x00" + a.Body)); secret != "" {
		return nil, fmt.Errorf("the title or the body holds the secret value of %s. Take it out: a pull request would show it", secret)
	}
	var delta agentgithub.Delta
	var review string
	var err error
	if s.config.Worktree != nil {
		delta, err = s.worktreeDelta(ctx, a.Scope, w)
		if err == nil {
			if err := vars.keepOut(delta.Changed, delta.OriginalChanged); err != nil {
				return nil, err
			}
			review, err = delta.Review()
		}
	} else {
		review, err = s.review(w)
	}
	intent := digest([]byte(a.Title + "\x00" + a.Body + "\x00" + a.Review))
	// The PR has this revision already. A confirmed merge consumes its
	// base-update metadata, after which only the intent tells a replay of its
	// approved request.
	if err == nil && w.PR != nil && w.PublishIntent == "" && w.PublishedRevision == w.Revision && (a.Review == review || w.ConfirmedIntent == intent) {
		out := publishReceipt{PullRequest: *w.PR, PublishedBase: w.publishedBase()}
		switch {
		case !a.Retitle:
			out.Note = "The pull request has this revision already and keeps its title and body. Pass retitle=true to change them."
		case s.brokerPublish():
			// The server that publishes does it, and then drops this note.
			out.Note = "The pull request has this revision already and keeps its title and body: no GitHub account publishes for this sandbox."
		default:
			if out.PullRequest, err = s.retitle(ctx, a, w.Task, out.PullRequest, locked); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	if err != nil || a.Review != review {
		return nil, errors.New("the draft, its base or the result of its check changed since the owner was shown this pull request, so nothing was published. Look at workspace_status, run the check again if the draft is not verified, then publish again, and the owner gets a new request")
	}
	// A publication that was cut off, by a restart or by GitHub, goes out again
	// until a receipt confirms it. Its patch is frozen and its words are not:
	// whoever asks again was not told to repeat them.
	if w.PR != nil && w.PR.State != "" && w.PR.State != "open" {
		return nil, errors.New("pull request is no longer open. Open a new task to start another pull request")
	}
	// A pending intent may already have reached GitHub. Keep it frozen
	// for reconciliation even when the base has since been rewritten.
	if cfg := s.config.Worktree; cfg != nil && cfg.FetchBeforeOpen {
		*locked = false
		s.mu.Unlock()
		move, err := s.baseSince(ctx, w.SHA)
		s.mu.Lock()
		*locked = true
		if err != nil {
			return nil, err
		}
		if !s.now().Before(w.ExpiresAt) {
			return nil, errStale
		}
		if move.rewritten {
			if w.PublishIntent != "" {
				return nil, errors.New("the base branch was rewritten during publication. Reconcile the pending pull request with workspace_ci. If there is none, save the patch with workspace_diff, close the task and apply the patch in a new one")
			}
			w.invalidate()
			w.Phase = "base changed"
			w.Revision++
			if err := s.save(a.Scope, w); err != nil {
				return nil, err
			}
			return nil, errors.New("the base branch was rewritten and no longer has the draft's commit. Save the patch with workspace_diff, close the task, apply the patch in a new one, run the check and request a new review")
		}
		// GitHub refuses a branch that starts with a workflow file which no
		// other branch has any more, unless the account may change workflows.
		if move.workflows && w.PR == nil && w.PublishIntent == "" {
			return nil, errors.New("workflow files changed on the base branch since the draft's commit, and GitHub can refuse a branch that starts with the older ones. The draft is unchanged. Use workspace_edit with refreshBase from workspace_preflight, run the check and request a new review")
		}
	}
	if w.PublishAttempts >= maxPublishAttempts {
		return nil, errors.New("publication attempts exhausted. Inspect the remote branch")
	}
	if s.brokerPublish() {
		if s.config.Worktree == nil {
			delta, err = s.patch(w).Delta(s.config.editableDirectory())
			if err != nil {
				return nil, err
			}
		}
		payload := map[string]any{"githubDelta": delta}
		if w.PublishedHead != "" && w.PublishedRevision != w.Revision {
			payload["expectedHead"] = w.PublishedHead
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		// The transport quotes the JSON payload as a text field. Check that
		// size before freezing the draft.
		quoted, err := json.Marshal(string(raw))
		if err != nil {
			return nil, err
		}
		if len(quoted) > brokerRoom {
			return nil, tooLarge(delta, len(quoted))
		}
		frozen, err := json.Marshal(delta)
		if err != nil {
			return nil, err
		}
		w.PendingDigest = digest(frozen)
		w.PublishIntent = intent
		w.PublishRevision = w.Revision
		w.PublishAttempts++
		w.Phase = "submitted to server, use workspace_ci to confirm publication"
		if err := s.save(a.Scope, w); err != nil {
			return nil, err
		}
		return mcp.LargeResult{Value: payload}, nil
	}
	w.PublishIntent = intent
	w.PublishRevision = w.Revision
	w.PublishAttempts++
	w.Phase = "publication uncertain"
	if err := s.save(a.Scope, w); err != nil {
		return nil, err
	}
	task, sha, orig, files := w.Task, w.SHA, w.Original, w.Files
	dir := s.config.editableDirectory()
	var patch agentgithub.Patch
	if s.config.Worktree == nil {
		patch = s.patch(w)
	}
	expectedHead := w.PublishedHead
	if w.PublishedRevision == w.Revision {
		expectedHead = ""
	}
	publishRev := w.Revision
	*locked = false
	s.mu.Unlock()
	var pr agentgithub.PullRequest
	switch {
	case s.config.Worktree != nil && expectedHead != "":
		pr, err = s.github.UpdateDirectoryDelta(ctx, dir, delta, expectedHead, review, a.Title)
	case s.config.Worktree != nil:
		pr, err = s.github.PublishDirectoryDelta(ctx, dir, delta, review, a.Title, a.Body)
	case expectedHead != "" && dir != "":
		var patchDelta agentgithub.Delta
		patchDelta, err = patch.Delta(dir)
		if err == nil {
			pr, err = s.github.UpdateDirectoryDelta(ctx, dir, patchDelta, expectedHead, review, a.Title)
		}
	case expectedHead != "":
		pr, err = s.github.UpdatePullRequest(ctx, task, sha, expectedHead, orig, files, a.Title)
	case dir != "":
		pr, err = s.github.PublishDirectory(ctx, dir, patch, review, a.Title, a.Body)
	default:
		pr, err = s.github.Publish(ctx, task, sha, orig, files, a.Title, a.Body)
	}
	s.mu.Lock()
	*locked = true
	if err != nil {
		return nil, err
	}
	current, _, loadErr := s.loadUnlockedCheck(a.Scope)
	if loadErr != nil || current == nil || current.Task != task {
		return pr, nil
	}
	current.ConfirmedIntent = current.PublishIntent
	current.BaseUpdate = nil
	current.PR = &pr
	current.PublishedHead = pr.Commit
	current.PublishedRevision = publishRev
	current.PublishIntent = ""
	current.PublishRevision = 0
	current.Phase = "published"
	s.renewDraft(current)
	if err := s.save(a.Scope, current); err != nil || !a.Retitle || expectedHead == "" {
		return pr, err // One that it opened has the words already.
	}
	described, err := s.retitle(ctx, a, task, pr, locked)
	if err != nil {
		return publishReceipt{PullRequest: pr, Note: "The commit is published. Giving the pull request its title and body failed: " + err.Error() + "."}, nil
	}
	return described, nil
}

// publishReceipt is a PR with what else there is to say about it.
type publishReceipt struct {
	agentgithub.PullRequest
	PublishedBase string `json:"publishedBase,omitempty"`
	Note          string `json:"note,omitempty"`
}

// retitle gives the PR the title and body of a publication for its own.
func (s *workspaceStore) retitle(ctx context.Context, a workspaceArgs, task string, published agentgithub.PullRequest, locked *bool) (agentgithub.PullRequest, error) {
	*locked = false
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		*locked = true
	}()
	return s.github.DescribePullRequest(ctx, task, published, a.Title, a.Body)
}
