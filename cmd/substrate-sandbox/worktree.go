package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/agentguest"
)

const (
	defaultWorktreeCPUs              = "2"
	defaultWorktreeMemory            = "2g"
	defaultWorktreePIDs              = 256
	defaultWorktreeTimeoutSeconds    = 90
	defaultWorktreeBackgroundSeconds = 900
	maxWorktreeBackgroundSeconds     = 3600
	maxWorktreeSearchBytes           = 256 << 10
)

var dockerMemoryPattern = regexp.MustCompile(`^[1-9][0-9]*[mMgG]$`)

// worktreeConfig runs repository tasks directly against a bare Git mirror using
// per-conversation detached worktrees. Only the broker accesses its Git
// metadata and credentials. Check containers mount the worktree read-only with
// .git shadowed, or hold a copy with a repository of its own where the profile
// prepares an image. Runtime names what those copies run in, Docker unless set,
// and Cluster where, if that is Agent Substrate. Actor is its older mode, with
// a copy of the sources alone.
type worktreeConfig struct {
	Actor             *actorConfig  `json:"agentSubstrate,omitempty"`
	Prepare           *preparation  `json:"prepare,omitempty"`
	Runtime           string        `json:"runtime,omitempty"`
	Cluster           *actorCluster `json:"cluster,omitempty"`
	Mirror            string        `json:"mirror"`
	RemoteURL         string        `json:"remoteUrl,omitempty"`
	FetchBeforeOpen   bool          `json:"fetchBeforeOpen,omitempty"`
	BrokerPublish     bool          `json:"brokerPublish,omitempty"`
	CPUs              string        `json:"cpus,omitempty"`
	Memory            string        `json:"memory,omitempty"`
	PIDsLimit         int           `json:"pidsLimit,omitempty"`
	TimeoutSeconds    int           `json:"timeoutSeconds,omitempty"`
	BackgroundSeconds int           `json:"backgroundSeconds,omitempty"`
	// CommandNetwork lets the commands of a draft reach the network.
	CommandNetwork bool `json:"-"`
	// Bridge picks the Docker network for containers that have one, Docker's
	// own unless it is set.
	Bridge func(ctx context.Context) (string, error) `json:"-"`
	// endpoint takes the place of GitHub's SSH in tests alone.
	endpoint *sshEndpoint
}

func (c *worktreeConfig) network(ctx context.Context) (string, error) {
	switch {
	case c.Prepare.Network != "":
		return c.Prepare.Network, nil
	case c.Bridge != nil:
		return c.Bridge(ctx)
	}
	return dockerBridge, nil
}

func (c *worktreeConfig) cpus() string {
	if c.CPUs != "" {
		return c.CPUs
	}
	return defaultWorktreeCPUs
}

func (c *worktreeConfig) memory() string {
	if c.Memory != "" {
		return c.Memory
	}
	return defaultWorktreeMemory
}

func (c *worktreeConfig) pidsLimit() int {
	if c.PIDsLimit != 0 {
		return c.PIDsLimit
	}
	return defaultWorktreePIDs
}

func (c *worktreeConfig) foregroundTimeout() int {
	if c.TimeoutSeconds != 0 {
		return c.TimeoutSeconds
	}
	return defaultWorktreeTimeoutSeconds
}

func (c *worktreeConfig) backgroundTimeout() int {
	if c.BackgroundSeconds != 0 {
		return c.BackgroundSeconds
	}
	return defaultWorktreeBackgroundSeconds
}

func (c *worktreeConfig) validate(p project, image string) error {
	if p.Actor != nil {
		return errors.New("worktree cannot be combined with agentSubstrate")
	}
	if a := c.Actor; a != nil {
		if !a.validTarget() || a.Stateful || a.SHA != "" || a.Directory != "" || len(a.Retired) != 0 ||
			!c.FetchBeforeOpen || c.RemoteURL == "" || !c.BrokerPublish || a.Image != image {
			return errors.New("configure a disposable Agent Substrate template with live fetch, broker publishing and no baked checkout")
		}
	}
	if err := c.validateRuntime(); err != nil {
		return err
	}
	if c.Prepare != nil {
		if c.Actor != nil {
			return errors.New("prepare requires Docker")
		}
		if err := c.Prepare.validate(p.SourceDirectory); err != nil {
			return err
		}
	}
	if p.ArtifactPath != "" {
		return errors.New("artifactPath is not supported in worktree mode")
	}
	if !c.validImage(image) {
		return errors.New("worktree mode requires a pinned local image ID")
	}
	if err := agentgithub.ValidateProject(p.Repository, p.Base); err != nil {
		return err
	}
	if !agentgithub.ValidEditableScope(p.SourceDirectory) {
		return errors.New("sourceDirectory must be \".\" or a valid GitHub path")
	}
	if !c.BrokerPublish && p.TokenFile == "" {
		return errors.New("tokenFile is required unless brokerPublish is true")
	}
	if !filepath.IsAbs(c.Mirror) || pathsOverlap(p.Directory, c.Mirror) {
		return errors.New("worktree mirror must be an absolute path outside the workspace directory")
	}
	if c.RemoteURL != "" && !validWorktreeRemote(c.RemoteURL) {
		return errors.New("invalid worktree remoteUrl")
	}
	if c.CPUs != "" {
		v, err := strconv.ParseFloat(c.CPUs, 64)
		if err != nil || !(v > 0 && v <= 256) {
			return errors.New("worktree cpus must be between 0 and 256")
		}
	}
	if c.Memory != "" && !dockerMemoryPattern.MatchString(c.Memory) {
		return errors.New("worktree memory must match <positive-int>[m|g]")
	}
	if c.PIDsLimit != 0 && (c.PIDsLimit < 1 || c.PIDsLimit > 2048) {
		return errors.New("worktree pidsLimit must be between 1 and 2048")
	}
	if c.TimeoutSeconds != 0 && (c.TimeoutSeconds < 5 || c.TimeoutSeconds > 600) {
		return errors.New("worktree timeoutSeconds must be between 5 and 600")
	}
	longest := maxWorktreeBackgroundSeconds
	if c.Actor != nil {
		longest = defaultWorktreeBackgroundSeconds
	}
	if c.BackgroundSeconds != 0 && (c.BackgroundSeconds < 30 || c.BackgroundSeconds > longest) {
		return fmt.Errorf("worktree backgroundSeconds must be between 30 and %d", longest)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.initMirror(ctx); err != nil {
		return err
	}
	out, err := gitCmd(ctx, nil, "--git-dir="+c.Mirror, "rev-parse", "--is-bare-repository").Output()
	if err != nil || strings.TrimSpace(string(out)) != "true" {
		return errors.New("worktree mirror must be a bare Git repository")
	}
	return nil
}

// A mirror is an optional cache. Only provision a missing directory when
// the operator gave us an explicit origin and required fetching before open.
// Never reinitialize, replace, or repair an existing directory.
func (c *worktreeConfig) initMirror(ctx context.Context) error {
	if !c.FetchBeforeOpen || c.RemoteURL == "" {
		return nil
	}
	if _, err := os.Lstat(c.Mirror); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Mkdir(c.Mirror, 0o700); err != nil {
		return errors.New("cannot create private mirror directory")
	}
	if err := gitCmd(ctx, nil, "init", "--bare", "--template=", "--", c.Mirror).Run(); err != nil {
		// Half a repository would be in the way of the next try.
		_ = os.RemoveAll(c.Mirror)
		return errors.New("cannot initialize worktree mirror")
	}
	return nil
}

func validWorktreeRemote(raw string) bool {
	if !bounded(raw, 1024) || strings.HasPrefix(raw, "-") || strings.ContainsFunc(raw, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return false
	}
	if filepath.IsAbs(raw) {
		return true
	}
	if strings.HasPrefix(raw, "git@") {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "ssh"
}

func pathsOverlap(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	relAB, err1 := filepath.Rel(ca, cb)
	relBA, err2 := filepath.Rel(cb, ca)
	inside := func(rel string, err error) bool {
		if err != nil {
			return false
		}
		return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
	}
	return inside(relAB, err1) || inside(relBA, err2)
}

// fetchProxy is the way out that this process was given, for the Git calls
// that need one. A proxy for HTTPS sees where a fetch goes and no token.
func fetchProxy() []string {
	var out []string
	for _, key := range []string{"https_proxy", "http_proxy", "all_proxy", "no_proxy"} {
		for _, key := range []string{key, strings.ToUpper(key)} {
			if v := os.Getenv(key); v != "" {
				out = append(out, key+"="+v)
			}
		}
	}
	return out
}

func gitCmd(ctx context.Context, extraEnv []string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // G204: fixed git binary, no shell.
	cmd.Env = []string{
		"LANG=C",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
	}
	for _, key := range []string{"HOME", "PATH", "TMPDIR"} {
		if v := os.Getenv(key); v != "" {
			cmd.Env = append(cmd.Env, key+"="+v)
		}
	}
	cmd.Env = append(cmd.Env, extraEnv...)
	cmd.WaitDelay = time.Second
	return cmd
}

func (s *workspaceStore) worktreePath(scope string) string {
	return filepath.Join(s.config.Directory, "wt-"+scope)
}

func fetchAuthorization(token string) string {
	return "AUTHORIZATION: basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
}

func (s *workspaceStore) worktreeFetchEnv(ctx context.Context) ([]string, error) {
	if token, supplied := ctx.Value(checkoutTokenKey{}).(string); supplied {
		if !s.config.acceptsCheckoutToken() {
			return nil, errors.New("checkout credential refused")
		}
		// Scope authorization to this exact GitHub URL. A mirror's URL
		// rewrites must never redirect a credentialed fetch.
		cfg := s.config.Worktree
		target, err := gitCmd(ctx, nil, "--git-dir="+cfg.Mirror, "ls-remote", "--get-url", "--", cfg.RemoteURL).Output()
		if err != nil || strings.TrimSpace(string(target)) != cfg.RemoteURL {
			return nil, errors.New("checkout destination changed")
		}
		return []string{
			"GIT_ALLOW_PROTOCOL=https",
			"GIT_CONFIG_COUNT=5",
			"GIT_CONFIG_KEY_0=http." + cfg.RemoteURL + ".extraHeader",
			"GIT_CONFIG_VALUE_0=" + fetchAuthorization(token),
			"GIT_CONFIG_KEY_1=http." + cfg.RemoteURL + ".followRedirects",
			"GIT_CONFIG_VALUE_1=false",
			"GIT_CONFIG_KEY_2=credential.helper",
			"GIT_CONFIG_VALUE_2=",
			"GIT_CONFIG_KEY_3=core.hooksPath",
			"GIT_CONFIG_VALUE_3=/dev/null",
			"GIT_CONFIG_KEY_4=fetch.recurseSubmodules",
			"GIT_CONFIG_VALUE_4=false",
		}, nil
	}
	if s.config.TokenFile == "" {
		return nil, nil
	}
	remote := s.config.Worktree.RemoteURL
	if remote != "" && !strings.HasPrefix(remote, "https://") {
		return nil, nil
	}
	raw, err := os.ReadFile(s.config.TokenFile) //nolint:gosec // G304: operator-configured token path.
	if err != nil {
		return nil, errors.New("cannot read worktree fetch token")
	}
	tok := strings.TrimSpace(string(raw))
	if tok == "" || strings.ContainsAny(tok, "\r\n\x00") {
		return nil, errors.New("invalid worktree fetch token")
	}
	return []string{
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=http.extraHeader",
		"GIT_CONFIG_VALUE_0=" + fetchAuthorization(tok),
	}, nil
}

// fetchError is a fetch that failed, with what Git said about it.
type fetchError struct {
	said  string
	keyed bool // it was made with an SSH key
}

func (e fetchError) Error() string {
	const what = "cannot fetch base branch from remote"
	switch {
	case e.foreign():
		return what + ": a server that is not GitHub answered in its place, so nothing was sent. The owner has to look at the machine's network"
	case e.keyed && e.denied() && !e.noBranch():
		return what + ": GitHub does not take the SSH key for this repository. The owner has to add the key's public half to the deploy keys of the repository"
	case e.denied():
		return what + ": GitHub does not show it. The owner has to look at the repository, its branch and the SSH key or token that reads it"
	}
	return what
}

func (e fetchError) has(words ...string) bool {
	said := strings.ToLower(e.said)
	return slices.ContainsFunc(words, func(word string) bool { return strings.Contains(said, strings.ToLower(word)) })
}

func (e fetchError) noBranch() bool { return e.has("couldn't find remote ref") }

// foreign tells whether the host was somebody else than GitHub.
func (e fetchError) foreign() bool { return e.keyed && e.has(errNotGitHub.Error()) }

// away tells whether nobody answered a fetch with a key.
func (e fetchError) away() bool { return e.keyed && e.has(errGitHubNotAtHome.Error()) }

// denied tells whether GitHub answered, and the answer was no.
func (e fetchError) denied() bool {
	if e.foreign() || e.away() {
		return false
	}
	return e.noBranch() || e.keyed && e.has(errKeyUnknown.Error()) || e.has("not found", "authentication failed", "could not read username", "error: 401", "error: 403")
}

// refusal is a fetch that will not work before the owner does something.
type refusal struct{ err error }

// refuses tells whether err is one, rather than a passing trouble.
func refuses(err error) bool {
	var failed fetchError
	return !errors.As(err, &failed) || failed.denied()
}

// short is the line of what Git said that has the reason.
func (e fetchError) short() string {
	line := ""
	for l := range strings.Lines(e.said) {
		l = strings.TrimSpace(l)
		if reason, ok := strings.CutPrefix(l, "ERROR: "); ok && e.keyed {
			// GitHub's own words over SSH. Git says only that it hung up.
			line = reason
			break
		}
		if _, reason, ok := strings.Cut(l, "fatal: "); ok {
			line = reason
			break
		}
		line = cmp.Or(l, line)
	}
	line = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, line)
	return strings.TrimRight(strings.ToValidUTF8(line[:min(len(line), 300)], ""), ".: ")
}

func (s *workspaceStore) fetchMirrorLocked(ctx context.Context) error {
	cfg := s.config.Worktree
	remote := cfg.RemoteURL
	if remote == "" {
		remote = "origin"
	}
	var env []string
	var pipe *os.File
	var err error
	key, keyed := fetchKey(ctx)
	if keyed {
		remote, env, pipe, err = s.keyedFetch(ctx, key)
	} else {
		env, err = s.worktreeFetchEnv(ctx)
	}
	if err != nil {
		return err
	}
	limit := time.Minute
	if _, err := s.resolveMirrorBaseSHA(ctx); err != nil && s.config.identity != "" {
		limit = 30 * time.Minute // Nobody filled this mirror before.
	}
	fctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	refspec := "+refs/heads/" + s.config.Base + ":refs/remotes/origin/" + s.config.Base
	cmd := gitCmd(fctx, append(fetchProxy(), env...), "--git-dir="+cfg.Mirror, "fetch", "--prune", "--no-tags", "--no-auto-maintenance", "--", remote, refspec)
	// Git loads in processes of its own, which outlive the one that is stopped.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	if pipe != nil {
		defer pipe.Close()
		cmd.ExtraFiles = []*os.File{pipe}
	}
	var stderr capture
	stderr.limit = 4 << 10
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		slog.Warn("cannot fetch the base branch", "repository", s.config.Repository, "error", err, "stderr", strings.ToValidUTF8(string(stderr.bytes), "?"))
		cfg.dropPartialPacks()
		failed := fetchError{said: strings.ToValidUTF8(string(stderr.bytes), "?"), keyed: keyed}
		// Without a token this can be a private repository, which is fetched
		// with the token of a conversation.
		if ctx.Value(checkoutTokenKey{}) != nil && failed.denied() {
			s.refused.Store(&refusal{failed})
		}
		return failed
	}
	s.refused.Store(nil)
	s.guests.wake()
	// Apart from the fetch, whose end would stop it: the lock that Git's own
	// maintenance then leaves keeps every later one from tidying the mirror.
	tctx, tidied := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer tidied()
	if err := gitCmd(tctx, nil, "--git-dir="+cfg.Mirror, "gc", "--auto", "--quiet").Run(); err != nil {
		slog.Warn("cannot tidy the mirror", "repository", s.config.Repository, "error", err)
	}
	return nil
}

// dropPartialPacks removes what a failed fetch had loaded. Git never goes on
// from it and keeps it for weeks, up to the size of the repository each time.
func (c *worktreeConfig) dropPartialPacks() {
	dir := filepath.Join(c.Mirror, "objects", "pack")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "tmp_") {
			_ = os.Remove(filepath.Join(dir, entry.Name())) //nolint:gosec // G703: a name from the mirror's own listing.
		}
	}
}

func (s *workspaceStore) resolveMirrorBaseSHA(ctx context.Context) (string, error) {
	cfg := s.config.Worktree
	for _, ref := range []string{"refs/remotes/origin/" + s.config.Base + "^{commit}", "refs/heads/" + s.config.Base + "^{commit}"} {
		out, err := gitCmd(ctx, nil, "--git-dir="+cfg.Mirror, "rev-parse", "--verify", "--quiet", ref).Output()
		if err == nil {
			sha := strings.TrimSpace(string(out))
			if commitPattern.MatchString(sha) {
				return sha, nil
			}
		}
	}
	return "", errors.New("cannot resolve base commit in worktree mirror")
}

func (s *workspaceStore) liveBase(ctx context.Context) (string, error) {
	s.gitMu.Lock()
	defer s.gitMu.Unlock()
	if err := s.fetchMirrorLocked(ctx); err != nil {
		return "", err
	}
	return s.resolveMirrorBaseSHA(ctx)
}

// baseMove is what the base branch did since the commit a draft stands on.
// A branch that only moved on did neither.
type baseMove struct {
	rewritten bool // it no longer has that commit
	workflows bool // its GitHub workflow files are others now
}

// baseSince fetches the base branch and compares it with a draft's commit.
func (s *workspaceStore) baseSince(ctx context.Context, sha string) (baseMove, error) {
	var move baseMove
	head, err := s.liveBase(ctx)
	if err != nil || head == sha {
		return move, err
	}
	// Exit code 1 is Git's no to a question, any other one a failure.
	refused := func(args ...string) (bool, error) {
		err := gitCmd(ctx, nil, append([]string{"--git-dir=" + s.config.Worktree.Mirror}, args...)...).Run()
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return true, nil
		}
		if err != nil {
			return false, errors.New("cannot compare the draft's base with the base branch")
		}
		return false, nil
	}
	if move.rewritten, err = refused("merge-base", "--is-ancestor", sha, head); err != nil || move.rewritten {
		return move, err
	}
	move.workflows, err = refused("diff-tree", "--quiet", "-r", sha, head, "--", ".github/workflows")
	return move, err
}

func (s *workspaceStore) worktreePreflight(ctx context.Context) (map[string]any, error) {
	s.gitMu.Lock()
	defer s.gitMu.Unlock()
	cfg := s.config.Worktree
	if cfg.FetchBeforeOpen {
		if err := s.fetchMirrorLocked(ctx); err != nil {
			return nil, err
		}
	}
	sha, err := s.resolveMirrorBaseSHA(ctx)
	if err != nil {
		return nil, err
	}
	target := sha
	if dir := s.config.editableDirectory(); dir != "" {
		target = sha + ":" + dir
	}
	out, err := gitCmd(ctx, nil, "--git-dir="+cfg.Mirror, "ls-tree", "-r", "--name-only", "-z", target).Output()
	if err != nil {
		return nil, errors.New("cannot list files in base commit")
	}
	count := 0
	for item := range bytes.SplitSeq(out, []byte{0}) {
		if len(item) > 0 {
			count++
		}
	}
	return map[string]any{
		"repository":      s.config.Repository,
		"base":            s.config.Base,
		"sourceDirectory": s.config.SourceDirectory,
		"sha":             sha,
		"files":           count,
		"mode":            "worktree",
	}, nil
}

// worktreeOpen checks out the base and returns its commit and tree. An empty
// sha takes the head this call fetched, a given one must still be the head.
func (s *workspaceStore) worktreeOpen(ctx context.Context, scope, sha string) (string, string, error) {
	s.gitMu.Lock()
	defer s.gitMu.Unlock()
	cfg := s.config.Worktree
	if cfg.FetchBeforeOpen {
		if err := s.fetchMirrorLocked(ctx); err != nil {
			return "", "", err
		}
	}
	base, err := s.resolveMirrorBaseSHA(ctx)
	if err != nil {
		return "", "", err
	}
	sha = cmp.Or(sha, base)
	if base != sha {
		return "", "", errors.New("base commit changed. Run workspace_preflight again")
	}
	var treeRef string
	if dir := s.config.editableDirectory(); dir != "" {
		treeRef = sha + ":" + dir
		kindOut, kerr := gitCmd(ctx, nil, "--git-dir="+cfg.Mirror, "cat-file", "-t", treeRef).Output()
		if kerr != nil || strings.TrimSpace(string(kindOut)) != "tree" {
			return "", "", errors.New("configured sourceDirectory is not a directory in base commit")
		}
	} else {
		treeRef = sha + "^{tree}"
	}
	treeOut, err := gitCmd(ctx, nil, "--git-dir="+cfg.Mirror, "rev-parse", "--verify", "--quiet", treeRef).Output()
	if err != nil {
		return "", "", errors.New("cannot resolve tree for base commit")
	}
	treeSHA := strings.TrimSpace(string(treeOut))
	if !commitPattern.MatchString(treeSHA) {
		return "", "", errors.New("invalid base tree SHA")
	}
	if err := s.checkoutLocked(ctx, scope, sha); err != nil {
		return "", "", err
	}
	return sha, treeSHA, nil
}

// checkoutLocked makes a slot a fresh checkout of a commit in the mirror.
func (s *workspaceStore) checkoutLocked(ctx context.Context, slot, sha string) error {
	wtDir := s.worktreePath(slot)
	if err := s.removeWorktreeLocked(slot, wtDir); err != nil {
		return err
	}
	cmd := gitCmd(ctx, nil, "--git-dir="+s.config.Worktree.Mirror, "worktree", "add", "--detach", "--force", wtDir, sha)
	if err := cmd.Run(); err != nil {
		return errors.New("cannot create git worktree")
	}
	// Make the worktree root readable by uid 65532 inside the read-only bind
	// mount while keeping the parent workspace storage directory mode 0700.
	if err := os.Chmod(wtDir, 0o755); err != nil { //nolint:gosec // G302: container guest uid 65532 needs traverse/read access inside the 0700 parent.
		_ = s.removeWorktreeLocked(slot, wtDir)
		return errors.New("cannot prepare worktree permissions")
	}
	return nil
}

func (s *workspaceStore) worktreeRemove(scope string) error {
	if s.config.Worktree == nil || !scopePattern.MatchString(scope) {
		return errors.New("invalid workspace for cleanup")
	}
	s.gitMu.Lock()
	defer s.gitMu.Unlock()
	return errors.Join(s.removeWorktreeLocked(scope, s.worktreePath(scope)), s.removeWorktreeLocked(scope+alternateSuffix, s.worktreePath(scope+alternateSuffix)))
}

func (s *workspaceStore) removeWorktreeLocked(scope, wtDir string) error {
	mirror := s.config.Worktree.Mirror
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dir := "wt-" + scope
	if _, err := s.disk.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	// Never force a filesystem fallback on a registered checkout that
	// Git refused to remove (for example, a locked worktree).
	if _, err := s.disk.Lstat(dir + "/.git"); errors.Is(err, fs.ErrNotExist) {
		// An interrupted checkout may leave only an unregistered directory.
		if s.disk.RemoveAll(dir) != nil || gitCmd(ctx, nil, "--git-dir="+mirror, "worktree", "prune").Run() != nil {
			return errors.New("cannot clean up incomplete checkout")
		}
	} else if err != nil || gitCmd(ctx, nil, "--git-dir="+mirror, "worktree", "remove", "--force", wtDir).Run() != nil {
		return errors.New("cannot remove workspace checkout")
	}
	if _, err := s.disk.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		return errors.New("workspace checkout removal was not confirmed")
	}
	return nil
}

func checkRegularNoSymlink(root *os.Root, relPath string) (fs.FileInfo, error) {
	for dir := path.Dir(relPath); dir != "."; dir = path.Dir(dir) {
		info, err := root.Lstat(dir)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errors.New("path traverses a non-directory entry")
		}
	}
	info, err := root.Lstat(relPath)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("path is not a regular file")
	}
	return info, nil
}

func readRegularNoSymlink(wtDir, relPath string) ([]byte, fs.FileInfo, error) {
	root, err := os.OpenRoot(wtDir)
	if err != nil {
		return nil, nil, errors.New("worktree unavailable")
	}
	defer root.Close()
	info, err := checkRegularNoSymlink(root, relPath)
	if err != nil {
		return nil, nil, err
	}
	if info.Size() > agentgithub.MaxFileBytes {
		return nil, nil, errors.New("file exceeds maximum readable size")
	}
	data, err := root.ReadFile(relPath)
	if err != nil {
		return nil, nil, err
	}
	return data, info, nil
}

func (s *workspaceStore) worktreeListFiles(ctx context.Context, wtDir string) ([]string, error) {
	trackedOut, err := gitCmd(ctx, nil, "-C", wtDir, "ls-files", "-z").Output()
	if err != nil {
		return nil, errors.New("cannot list worktree files")
	}
	deletedOut, err := gitCmd(ctx, nil, "-C", wtDir, "ls-files", "-z", "--deleted").Output()
	if err != nil {
		return nil, errors.New("cannot list deleted worktree files")
	}
	otherOut, err := gitCmd(ctx, nil, "-C", wtDir, "ls-files", "-z", "--others").Output()
	if err != nil {
		return nil, errors.New("cannot list untracked worktree files")
	}
	deleted := make(map[string]bool)
	for item := range bytes.SplitSeq(deletedOut, []byte{0}) {
		if len(item) > 0 {
			deleted[string(item)] = true
		}
	}
	seen := make(map[string]bool)
	dir := s.config.editableDirectory()
	add := func(raw []byte) {
		if len(raw) == 0 {
			return
		}
		name := string(raw)
		if deleted[name] || seen[name] || !agentgithub.ValidPath(name) {
			return
		}
		if dir != "" && !strings.HasPrefix(name, dir+"/") {
			return
		}
		seen[name] = true
	}
	for item := range bytes.SplitSeq(trackedOut, []byte{0}) {
		add(item)
	}
	for item := range bytes.SplitSeq(otherOut, []byte{0}) {
		if len(item) > 0 {
			delete(deleted, string(item))
		}
		add(item)
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	slices.Sort(names)
	return names, nil
}

func (s *workspaceStore) worktreeRead(ctx context.Context, scope string, a workspaceArgs) (any, error) {
	wtDir := s.worktreePath(scope)
	if a.Path == "" {
		if a.StartLine != 0 || a.EndLine != 0 {
			return nil, errors.New("startLine and endLine require a file path")
		}
		names, err := s.worktreeListFiles(ctx, wtDir)
		if err != nil {
			return nil, err
		}
		if a.Glob != "" {
			filtered := names[:0]
			for _, n := range names {
				ok, err := matchWorkspaceGlob(n, a.Glob)
				if err != nil {
					return nil, err
				}
				if ok {
					filtered = append(filtered, n)
				}
			}
			names = filtered
		}
		return page(strings.Join(names, "\n"), a.Offset)
	}
	if a.Glob != "" {
		return nil, errors.New("glob applies only when path is omitted")
	}
	if !agentgithub.ValidPath(a.Path) {
		return nil, errors.New("unsafe workspace path")
	}
	if dir := s.config.editableDirectory(); dir != "" && !strings.HasPrefix(a.Path, dir+"/") && !s.guideOutsideScope(a.Path) {
		return nil, errors.New("path outside configured directory")
	}
	data, _, err := readRegularNoSymlink(wtDir, a.Path)
	if err != nil || !agentgithub.TextFile(data) {
		return nil, errors.New("file missing, oversized, symlink or not UTF-8 text")
	}
	if a.StartLine != 0 || a.EndLine != 0 {
		if a.Offset != 0 {
			return nil, errors.New("cannot combine offset with line numbers")
		}
		return pageLineRange(string(data), a.StartLine, a.EndLine)
	}
	return page(string(data), a.Offset)
}

func (s *workspaceStore) worktreeSearch(ctx context.Context, scope string, a workspaceArgs) (any, error) {
	if !bounded(a.Query, 512) || strings.ContainsAny(a.Query, "\r\n") || (a.Path != "" && !agentgithub.ValidPath(a.Path)) {
		return nil, errors.New("supply a single-line literal query up to 512 bytes")
	}
	dir := s.config.editableDirectory()
	if dir != "" && a.Path != "" && a.Path != dir && !strings.HasPrefix(a.Path, dir+"/") {
		return nil, errors.New("path outside configured directory")
	}
	wtDir := s.worktreePath(scope)
	args := []string{"-C", wtDir, "grep", "-n", "-I", "-F", "--no-color", "-z", "-e", a.Query}
	pathspec := ""
	switch {
	case a.Path != "":
		pathspec = a.Path
	case dir != "":
		pathspec = dir
	}
	if pathspec != "" {
		args = append(args, "--", pathspec)
	}
	cmd := gitCmd(ctx, nil, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &limitedBuffer{buf: &stdout, limit: maxWorktreeSearchBytes}
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 || stderr.Len() != 0 {
			return nil, errors.New("workspace search failed")
		}
	}

	matches := make([]string, 0)
	totalBytes := 0
	addMatch := func(line string) bool {
		if totalBytes+len(line)+1 > maxWorktreeSearchBytes {
			return false
		}
		matches = append(matches, line)
		totalBytes += len(line) + 1
		return true
	}
	keepPath := func(name string) (bool, error) {
		if !agentgithub.ValidPath(name) {
			return false, nil
		}
		if dir != "" && !strings.HasPrefix(name, dir+"/") {
			return false, nil
		}
		if a.Path != "" && name != a.Path && !strings.HasPrefix(name, a.Path+"/") {
			return false, nil
		}
		if a.Glob != "" {
			return matchWorkspaceGlob(name, a.Glob)
		}
		return true, nil
	}

	for rawLine := range bytes.SplitSeq(stdout.Bytes(), []byte{'\n'}) {
		if len(rawLine) == 0 {
			continue
		}
		nameRaw, rest, ok := bytes.Cut(rawLine, []byte{0})
		if !ok {
			continue
		}
		numRaw, textRaw, ok := bytes.Cut(rest, []byte{0})
		if !ok {
			continue
		}
		name := string(nameRaw)
		keep, err := keepPath(name)
		if err != nil {
			return nil, err
		}
		if !keep {
			continue
		}
		if !addMatch(fmt.Sprintf("%s:%s:%s", name, string(numRaw), string(textRaw))) {
			break
		}
	}

	// Include newly created untracked files that `git grep` does not scan.
	otherOut, oerr := gitCmd(ctx, nil, "-C", wtDir, "ls-files", "-z", "--others").Output()
	if oerr == nil && totalBytes < maxWorktreeSearchBytes {
		for item := range bytes.SplitSeq(otherOut, []byte{0}) {
			if len(item) == 0 {
				continue
			}
			name := string(item)
			keep, err := keepPath(name)
			if err != nil {
				return nil, err
			}
			if !keep {
				continue
			}
			data, _, err := readRegularNoSymlink(wtDir, name)
			if err != nil || !agentgithub.TextFile(data) || len(data) == 0 {
				continue
			}
			lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
			full := false
			for i, line := range lines {
				if strings.Contains(line, a.Query) {
					if !addMatch(fmt.Sprintf("%s:%d:%s", name, i+1, line)) {
						full = true
						break
					}
				}
			}
			if full {
				break
			}
		}
	}
	slices.Sort(matches)
	return page(strings.Join(matches, "\n"), a.Offset)
}

func (s *workspaceStore) worktreeEdit(ctx context.Context, scope string, w *workspace, a workspaceArgs) error {
	if w.Edits >= maxEdits || !agentgithub.ValidEditablePath(a.Path) {
		return errors.New("edit limit reached or invalid relative file path")
	}
	if dir := s.config.editableDirectory(); dir != "" && !strings.HasPrefix(a.Path, dir+"/") {
		return errors.New("edit outside configured directory")
	}
	if s.guests.leavesOut(a.Path) {
		return errors.New("the sandbox leaves this folder out, so no check would cover the edit")
	}
	root, err := os.OpenRoot(s.worktreePath(w.slot(scope)))
	if err != nil {
		return errors.New("worktree unavailable")
	}
	defer root.Close()
	existing, err := editTarget(root, a.Path)
	if err != nil {
		return err
	}
	exists := existing != nil
	if a.Screenshot != "" && exists {
		return errors.New("use a new screenshot path")
	}
	var prevData []byte
	var mode fs.FileMode = 0o644
	if exists {
		if existing.Size() > agentgithub.MaxFileBytes {
			return errors.New("file exceeds maximum editable size")
		}
		var rerr error
		prevData, rerr = root.ReadFile(a.Path)
		// Permit undoing a newly attached image but never removing a base binary.
		if rerr != nil || !agentgithub.TextFile(prevData) && !(a.Delete && w.EditedPaths[a.Path] && agentgithub.ValidScreenshot(a.Path, prevData)) {
			return errors.New("only UTF-8 text can be changed")
		}
		if existing.Mode()&0o111 != 0 {
			mode = 0o755
		}
	}
	beginEdit := func() error {
		w.Revision++
		return s.beginEdit(scope, w, a.Path)
	}
	changed := true
	if a.Delete {
		if !exists || a.Content != nil || a.Replace != nil || a.Executable != nil {
			return errors.New("delete requires an existing path alone")
		}
		if err := beginEdit(); err != nil {
			return err
		}
		if err := root.Remove(a.Path); err != nil {
			return errors.New("cannot remove file")
		}
	} else {
		var next []byte
		if a.Screenshot != "" {
			next = w.Screenshot
		} else {
			if a.Content == nil || len(*a.Content) > maxScript || !agentgithub.TextFile([]byte(*a.Content)) {
				return errors.New("supply up to 64 KiB of text")
			}
			next = []byte(*a.Content)
		}
		if a.Replace != nil {
			old := []byte(*a.Replace)
			if !exists || len(old) == 0 || !bytes.Contains(prevData, old) || bytes.Index(prevData, old) != bytes.LastIndex(prevData, old) {
				return errors.New("replace must occur exactly once")
			}
			next = bytes.Replace(prevData, old, next, 1)
		}
		if len(next) > agentgithub.MaxFileBytes {
			return errors.New("edited file exceeds maximum size")
		}
		if a.Executable != nil {
			if *a.Executable {
				mode = 0o755
			} else {
				mode = 0o644
			}
		}
		changed = !exists || !bytes.Equal(prevData, next) || (existing.Mode()&0o111 != 0) != (mode&0o111 != 0)
		if !exists {
			if err := checkNewWorktreePaths(ctx, s.worktreePath(w.slot(scope)), a.Path); err != nil {
				return err
			}
		}
		if err := beginEdit(); err != nil {
			return err
		}
		if err := writeWorktreeFile(root, a.Path, next, mode); err != nil {
			return err
		}
	}
	w.Phase = "edited"
	if changed {
		s.renewDraft(w)
	}
	return nil
}

// editTarget looks at the file that an edit replaces, nil when there is none.
func editTarget(root *os.Root, name string) (fs.FileInfo, error) {
	for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
		info, err := root.Lstat(parent)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !info.IsDir() {
			return nil, errors.New("edit path traverses a non-directory entry")
		}
	}
	info, err := root.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, errors.New("cannot inspect target file")
	case !info.Mode().IsRegular():
		return nil, errors.New("cannot edit symlink or non-regular file")
	}
	return info, nil
}

// beginEdit records an edit before it touches the files. The files and the
// checkpoint live separately, so a crash or a partial write must find the
// saved task unverified.
func (s *workspaceStore) beginEdit(scope string, w *workspace, names ...string) error {
	w.invalidate()
	w.SameUntil = 0 // A command that keeps changes brings them with no new revision.
	if w.EditedPaths == nil {
		w.EditedPaths = make(map[string]bool)
	}
	for _, name := range names {
		w.EditedPaths[name] = true
	}
	w.Edits++
	w.Phase = "edit interrupted"
	return s.save(scope, w)
}

// keepChanges takes what a command changed into the draft, all of it or none,
// by the rules of workspace_edit. The changes come from the sandbox, where a
// command can make up any of them.
func (s *workspaceStore) keepChanges(ctx context.Context, scope string, w *workspace, changes []draftChange) error {
	dir, wtDir := s.config.editableDirectory(), s.worktreePath(w.slot(scope))
	root, err := os.OpenRoot(wtDir)
	if err != nil {
		return errors.New("worktree unavailable")
	}
	defer root.Close()
	if len(changes) > agentgithub.MaxFiles {
		return fmt.Errorf("a draft takes %d files at most", agentgithub.MaxFiles)
	}
	draft, err := s.worktreeDelta(ctx, scope, w)
	if err != nil {
		return err
	}
	// The whole draft has to stay one that can be read back and published.
	before, after := agentgithub.Files{}, agentgithub.Files{}
	maps.Copy(before, draft.OriginalChanged)
	maps.Copy(after, draft.Changed)
	files := agentgithub.Files{}
	var names, added []string
	for _, c := range changes {
		name := plainName(c.name)
		names = append(names, c.name)
		switch {
		case !agentgithub.ValidEditablePath(c.name) || dir != "" && !strings.HasPrefix(c.name, dir+"/"):
			return fmt.Errorf("%s is outside of what this draft may edit", name)
		case s.guests.leavesOut(c.name):
			return fmt.Errorf("%s is in a folder that the sandbox leaves out, so no check would cover it", name)
		case !c.deleted() && c.mode != "100644" && c.mode != "100755":
			return fmt.Errorf("%s is not a regular file", name)
		case len(c.data) > agentgithub.MaxFileBytes || !agentgithub.TextFile(c.data):
			return fmt.Errorf("%s is larger than 1 MiB or not UTF-8 text", name)
		}
		existing, err := editTarget(root, c.name)
		if err != nil {
			return fmt.Errorf("%s cannot be written: %w", name, err)
		}
		_, edited := draft.Changed[c.name]
		if existing == nil {
			added = append(added, c.name)
		} else if !edited { // The file is still the base's.
			data, _, err := readRegularNoSymlink(wtDir, c.name)
			if err != nil || !agentgithub.TextFile(data) {
				return fmt.Errorf("%s was larger than 1 MiB or not UTF-8 text before, and a draft cannot change such a file", name)
			}
			before[c.name] = agentgithub.File{Data: data, Executable: existing.Mode()&0o111 != 0}
		}
		delete(after, c.name)
		if !c.deleted() {
			files[c.name] = agentgithub.File{Data: c.data, Executable: c.mode == "100755"}
			after[c.name] = files[c.name]
		}
	}
	if err := variablesFrom(ctx).keepOut(files, before); err != nil {
		return err
	}
	if err := checkNewWorktreePaths(ctx, wtDir, added...); err != nil {
		return err
	}
	for _, all := range []agentgithub.Files{before, after} {
		if err := agentgithub.Validate(all); err != nil {
			return err
		}
	}
	if err := s.beginEdit(scope, w, names...); err != nil {
		return err
	}
	for _, name := range names {
		f, stays := files[name]
		if !stays {
			if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return errors.New("cannot remove file")
			}
			continue
		}
		mode := fs.FileMode(0o644)
		if f.Executable {
			mode = 0o755
		}
		if err := writeWorktreeFile(root, name, f.Data, mode); err != nil {
			return err
		}
	}
	w.Phase = "edited"
	return nil
}

func writeWorktreeFile(root *os.Root, name string, next []byte, mode fs.FileMode) error {
	if parent := path.Dir(name); parent != "." {
		if err := root.MkdirAll(parent, 0o755); err != nil {
			return unsaved(err, "cannot create parent directory")
		}
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return unsaved(err, "cannot write file")
	}
	_, werr := f.Write(next)
	cerr := f.Chmod(mode)
	ferr := f.Close()
	if err := errors.Join(werr, cerr, ferr); err != nil {
		return unsaved(err, "cannot commit edited file")
	}
	return nil
}

// An uninitialized submodule is an empty directory. Git will silently
// omit new files below its gitlink, even when listing ignored files.
func checkNewWorktreePaths(ctx context.Context, wtDir string, names ...string) error {
	args := []string{"-C", wtDir, "--literal-pathspecs", "ls-files", "-z", "--stage"}
	if !slices.ContainsFunc(names, func(name string) bool { return strings.Contains(name, "/") }) {
		return nil
	}
	if len(names) == 1 {
		top, _, _ := strings.Cut(names[0], "/")
		args = append(args, "--", top)
	}
	out, err := gitCmd(ctx, nil, args...).Output()
	if err != nil {
		return errors.New("cannot inspect worktree parents")
	}
	submodules := map[string]bool{}
	for entry := range bytes.SplitSeq(out, []byte{0}) {
		if meta, folder, ok := bytes.Cut(entry, []byte{'\t'}); ok && bytes.HasPrefix(meta, []byte("160000 ")) {
			submodules[string(folder)] = true
		}
	}
	for _, name := range names {
		for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
			if submodules[parent] {
				return errors.New("cannot edit inside a submodule")
			}
		}
	}
	return nil
}

// Bind verification to the pinned tree, contents, modes and deletions.
// Checkpoints and diagnostic commands may advance the revision independently.
func worktreeDigest(d agentgithub.Delta) string {
	// A receipt clears publication metadata without changing the checked files.
	d.Revision, d.Verified, d.OutputDigest, d.BaseUpdate = 0, false, "", nil
	raw, _ := json.Marshal(d)
	return digest(raw)
}

func (s *workspaceStore) checkWorktree(ctx context.Context, scope string, w *workspace, background bool) (result, error) {
	before, err := s.worktreeDelta(ctx, scope, w)
	if err != nil {
		return result{}, err
	}
	// An edit can be older than the setting that leaves its folder out.
	for _, name := range slices.Concat(slices.Sorted(maps.Keys(before.Changed)), before.Deleted) {
		if s.guests.leavesOut(name) {
			return result{}, fmt.Errorf("the sandbox leaves out %s, so no check covers its edit. Save the patch with workspace_diff, close the task and leave that file out of a new one", name)
		}
	}
	proof := worktreeDigest(before)
	out, err := s.runDraft(ctx, w.slot(scope), guestCall{scope: scope, draft: before, command: s.config.Check, background: background, check: true})
	if err != nil {
		return out, err
	}
	if len(out.changes) > 0 {
		// What passed is not what would be published.
		out.note("The check changed files of the draft: " + variablesFrom(ctx).redact(changedNames(out.changes)) + ". Run what changes them with workspace_exec and keep=true, then check again.")
		out.ExitCode = max(out.ExitCode, 1)
	}
	if out.ExitCode != 0 {
		return out, nil
	}
	after, err := s.worktreeDelta(ctx, scope, w)
	if err != nil {
		return result{}, err
	}
	if proof != worktreeDigest(after) {
		return result{}, errors.New("worktree changed during the check. Run workspace_check again")
	}
	w.CheckedDelta = proof
	return out, nil
}

// runDraft runs a command over a draft: in a copy of the prepared image if the
// profile has one, else on the checkout itself, which it cannot change.
func (s *workspaceStore) runDraft(ctx context.Context, slot string, c guestCall) (result, error) {
	if s.guests == nil {
		return s.runWorktree(ctx, s.worktreePath(slot), c.command, c.background)
	}
	out, err := s.guests.command(ctx, c)
	if errors.Is(err, errDisk) {
		err = fmt.Errorf("%w, so the command was stopped or did not begin. The draft is as it was, and what commands left in the sandboxes was removed%s. Try once more, with a command that writes less if this one writes much. If that says the same, something else fills the disk: tell the owner", err, s.guests.beyond())
	}
	return out, err
}

// execWorktree runs a command of the agent over a draft.
func (s *workspaceStore) execWorktree(ctx context.Context, scope string, w *workspace, command string, background, keep bool, screenshot string) (result, error) {
	c := guestCall{scope: scope, command: command, background: background, keep: keep, screenshot: screenshot}
	if s.guests != nil {
		var err error
		if c.draft, err = s.worktreeDelta(ctx, scope, w); err != nil {
			return result{}, err
		}
	}
	return s.runDraft(ctx, w.slot(scope), c)
}

// changedNames lists files for a sentence.
func changedNames(changes []draftChange) string {
	const shown = 20
	var names []string
	for _, c := range changes[:min(len(changes), shown)] {
		names = append(names, plainName(c.name))
	}
	if more := len(changes) - shown; more > 0 {
		names = append(names, fmt.Sprintf("and %d more", more))
	}
	return strings.Join(names, ", ")
}

// plainName is a file's name for a sentence. One that no draft could take is
// quoted, as it can hold anything, a line break among them.
func plainName(name string) string {
	if agentgithub.ValidPath(name) {
		return name
	}
	return strconv.QuoteToASCII(name[:min(len(name), 200)])
}

// Only the worker's own edits reach this private checkout. Reject unexpected
// inputs, including ignored ones, instead of publishing files supplied by
// some other process. Git's idea of a clean file is not the converse: text
// normalization and core.filemode can hide edits visible to the guest.
func worktreeBaseModes(ctx context.Context, wtDir string, w *workspace) (map[string]string, error) {
	for _, args := range [][]string{
		{"-C", wtDir, "diff", "--name-only", "-z", "--no-renames", w.SHA},
		{"-C", wtDir, "ls-files", "-z", "--others"},
	} {
		out, err := gitCmd(ctx, nil, args...).Output()
		if err != nil {
			return nil, errors.New("cannot inspect worktree changes")
		}
		for name := range bytes.SplitSeq(out, []byte{0}) {
			if len(name) != 0 && !w.EditedPaths[string(name)] {
				return nil, errors.New("unrecorded worktree change. Close and reopen the workspace")
			}
		}
	}
	if len(w.EditedPaths) == 0 {
		return nil, nil
	}
	args := []string{"-C", wtDir, "--literal-pathspecs", "ls-tree", "-z", w.SHA, "--"}
	args = slices.AppendSeq(args, maps.Keys(w.EditedPaths))
	out, err := gitCmd(ctx, nil, args...).Output()
	if err != nil {
		return nil, errors.New("cannot inspect original worktree entries")
	}
	modes := make(map[string]string)
	for row := range bytes.SplitSeq(out, []byte{0}) {
		if len(row) == 0 {
			continue
		}
		meta, name, ok := bytes.Cut(row, []byte{'\t'})
		mode, _, _ := strings.Cut(string(meta), " ")
		if !ok || !w.EditedPaths[string(name)] || (mode != "100644" && mode != "100755") {
			return nil, errors.New("workspaces accept regular files only")
		}
		modes[string(name)] = mode
	}
	return modes, nil
}

func (s *workspaceStore) worktreeDelta(ctx context.Context, scope string, w *workspace) (agentgithub.Delta, error) {
	wtDir := s.worktreePath(w.slot(scope))
	mirror := s.config.Worktree.Mirror
	dir := s.config.editableDirectory()
	d := agentgithub.Delta{
		Repository:      s.config.Repository,
		Base:            s.config.Base,
		SHA:             w.SHA,
		Task:            w.Task,
		Revision:        w.Revision,
		Verified:        w.Verified,
		OutputDigest:    w.OutputDigest,
		OriginalTreeSHA: w.RootTreeSHA,
		BaseUpdate:      w.BaseUpdate,
	}

	modes, err := worktreeBaseModes(ctx, wtDir, w)
	if err != nil {
		return agentgithub.Delta{}, err
	}
	for name := range w.EditedPaths {
		if !agentgithub.ValidEditablePath(name) || (dir != "" && !strings.HasPrefix(name, dir+"/")) {
			return agentgithub.Delta{}, errors.New("change outside editable scope")
		}
		var orig agentgithub.File
		mode, had := modes[name]
		if had {
			data, err := gitCmd(ctx, nil, "--git-dir="+mirror, "cat-file", "blob", w.SHA+":"+name).Output()
			if err != nil || len(data) > agentgithub.MaxFileBytes || !agentgithub.TextFile(data) {
				return agentgithub.Delta{}, errors.New("cannot read original text file from mirror")
			}
			orig = agentgithub.File{Data: data, Executable: mode == "100755"}
		}
		data, info, err := readRegularNoSymlink(wtDir, name)
		deleted := errors.Is(err, fs.ErrNotExist)
		if !deleted && (err != nil || !agentgithub.TextFile(data) && (had || info.Mode()&0o111 != 0 || !agentgithub.ValidScreenshot(name, data))) {
			return agentgithub.Delta{}, errors.New("changed entry must be regular text or a new screenshot within size limits")
		}
		if deleted && !had {
			continue // Added and then deleted in the same draft.
		}
		after := agentgithub.File{Data: data, Executable: !deleted && info.Mode()&0o111 != 0}
		if !deleted && had && orig.Executable == after.Executable && bytes.Equal(orig.Data, after.Data) {
			continue
		}
		if had {
			if d.OriginalChanged == nil {
				d.OriginalChanged = agentgithub.Files{}
			}
			d.OriginalChanged[name] = orig
		}
		if deleted {
			d.Deleted = append(d.Deleted, name)
			continue
		}
		if d.Changed == nil {
			d.Changed = agentgithub.Files{}
		}
		d.Changed[name] = after
	}
	if err := agentgithub.Validate(d.OriginalChanged); err != nil {
		return agentgithub.Delta{}, err
	}
	if err := agentgithub.Validate(d.Changed); err != nil {
		return agentgithub.Delta{}, err
	}
	slices.Sort(d.Deleted)
	if w.Verified && w.CheckedDelta != worktreeDigest(d) {
		return agentgithub.Delta{}, errors.New("worktree changed since verification. Run workspace_check again")
	}
	return d, nil
}

func worktreeDockerArgs(image, name, wtDir string, cfg *worktreeConfig, timeoutSec int, command string) []string {
	return []string{
		"run", "--rm", "--pull=never", "--name", name,
		"--network=none", "--read-only", "--no-healthcheck",
		"--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--user=65532:65532",
		"--cpus=" + cfg.cpus(),
		"--memory=" + cfg.memory(),
		"--memory-swap=" + cfg.memory(),
		"--pids-limit=" + strconv.Itoa(cfg.pidsLimit()),
		"--log-driver=none",
		"--mount", "type=bind,src=" + wtDir + ",dst=/workspace,readonly",
		"--mount", "type=bind,src=/dev/null,dst=/workspace/.git,readonly",
		"--tmpfs=/tmp:rw,exec,nosuid,nodev,size=512m",
		"--mount", "type=tmpfs,dst=/var/cache/substrate,tmpfs-size=512m",
		"--workdir=/workspace",
		"--env=HOME=/var/cache/substrate",
		"--env=GOCACHE=/var/cache/substrate/go-build",
		"--env=TMPDIR=/tmp",
		"--env=GOPROXY=off",
		"--env=GOTOOLCHAIN=local",
		"--env=HTTP_PROXY=", "--env=HTTPS_PROXY=", "--env=ALL_PROXY=", "--env=NO_PROXY=", "--env=FTP_PROXY=",
		"--env=http_proxy=", "--env=https_proxy=", "--env=all_proxy=", "--env=no_proxy=", "--env=ftp_proxy=",
		"--entrypoint=/usr/bin/timeout", image, "-s", "KILL", strconv.Itoa(timeoutSec), "/bin/sh", "-ec", command,
	}
}

func (s *workspaceStore) execWorktreeDocker(ctx context.Context, wtDir, command string, background bool) (result, error) {
	if !imageID.MatchString(s.image) {
		return result{}, errors.New("sandbox requires a local image ID")
	}
	cfg := s.config.Worktree
	timeoutSec := cfg.foregroundTimeout()
	if background {
		timeoutSec = cfg.backgroundTimeout()
	}
	rctx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second+5*time.Second)
	defer cancel()
	name := "substrate-wt-" + strings.ToLower(rand.Text())
	cidDir, err := os.MkdirTemp("", "substrate-cid-*")
	if err != nil {
		return result{}, errors.New("sandbox unavailable, check the worker runtime and local image")
	}
	defer func() { _ = os.RemoveAll(cidDir) }()
	cidFile := filepath.Join(cidDir, "cid")
	args := worktreeDockerArgs(s.image, name, wtDir, cfg, timeoutSec, command)
	dockerArgs := make([]string, 0, len(args)+4)
	dockerArgs = append(dockerArgs, args[0], "--cidfile="+cidFile)
	vars := variablesFrom(ctx)
	if vars != nil {
		dockerArgs = append(dockerArgs, "--interactive")
		args = append(args[:len(args)-1], variablesShell, "sandbox", command)
	}
	dockerArgs = append(dockerArgs, args[1:]...)
	cmd := exec.CommandContext(rctx, "docker", dockerArgs...)
	cmd.Env = dockerEnv()
	if vars != nil {
		cmd.Stdin = strings.NewReader(vars.assignments())
	}
	output := capture{limit: agentguest.MaxOutput}
	redacted := vars.writer(&output)
	cmd.Stdout, cmd.Stderr = redacted, redacted
	cmd.WaitDelay = time.Second
	err = cmd.Run()
	redacted.flush()
	if rctx.Err() != nil {
		cleanup, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		remove := exec.CommandContext(cleanup, "docker", "rm", "--force", "--volumes", name)
		remove.Env = dockerEnv()
		_ = remove.Run()
		return result{}, rctx.Err()
	}
	var exit *exec.ExitError
	if err != nil {
		if !errors.As(err, &exit) || exit.ExitCode() < 0 {
			return result{}, errors.New("sandbox unavailable, check the worker runtime and local image")
		}
		if exit.ExitCode() == 125 {
			cid, cidErr := os.ReadFile(cidFile)
			if cidErr != nil || isDockerDaemonFailure(cid, output.bytes) {
				return result{}, errors.New("sandbox unavailable, check the worker runtime and local image")
			}
		}
	}
	return result{
		ExitCode: cmd.ProcessState.ExitCode(), Output: strings.ToValidUTF8(string(output.bytes), "?"), Truncated: output.truncated,
	}, nil
}

type limitedBuffer struct {
	buf   *bytes.Buffer
	limit int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	rem := l.limit - l.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			_, _ = l.buf.Write(p[:rem])
		} else {
			_, _ = l.buf.Write(p)
		}
	}
	return len(p), nil
}

var _ io.Writer = (*limitedBuffer)(nil)
