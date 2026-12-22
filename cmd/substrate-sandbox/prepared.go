package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
)

// preparation makes an environment's image ready for one repository. Command
// runs once, with network, over a clean checkout of the base branch and never
// over a draft. What it installs and caches is kept as an image, and every
// command of a draft runs in a copy of that image without network.
type preparation struct {
	Command string `json:"command"`
	// Inputs are the files and folders whose change on the base branch calls
	// for a new image, such as lock files.
	Inputs []string `json:"inputs,omitempty"`
	// Exclude names folders that no command sees.
	Exclude []string `json:"exclude,omitempty"`
	// Start runs before every command, for example to start a database.
	Start string `json:"start,omitempty"`
	// Network is the Docker network that Command runs in.
	Network string `json:"network,omitempty"`
	// Minutes bounds Command.
	Minutes int `json:"minutes,omitempty"`
}

const (
	defaultPrepareMinutes = 30
	maxPrepareMinutes     = 180
	// While the base branch moves, an image is made anew once a day. A command
	// then compiles a day of changes at most.
	prepareEvery = 24 * time.Hour
	// The free disk space that a preparation needs, and below which a command
	// is stopped. A resting container has to go for the former already.
	prepareFloor = 12 << 30
	guestFloor   = 1 << 30
	// Docker keeps containers here when it uses containerd's image store.
	containerdRoot = "/var/lib/containerd"

	guestIdle   = 24 * time.Hour
	maxGuests   = 4
	maxPrepared = 2
	runPrefix   = "run-"

	guestWorkerLabel    = "dev.reamde.substrate.worker"
	guestScopeLabel     = "dev.reamde.substrate.scope"
	guestImageLabel     = "dev.reamde.substrate.image"
	preparedKeyLabel    = "dev.reamde.substrate.key"
	preparedCommitLabel = "dev.reamde.substrate.commit"
	preparedAtLabel     = "dev.reamde.substrate.prepared-at"

	// The scopes of containers that belong to no draft.
	prepareScope = "prepare"
	checkScope   = "check"
)

var (
	errSandbox = errors.New("sandbox unavailable, check the worker runtime and local image")
	errDisk    = errors.New("the worker's disk is nearly full")

	// Docker's own networks "host" and "container:name" are not among these.
	networkPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

	// preparationTurn admits one preparation at a time over all repositories.
	preparationTurn sync.Mutex
)

func (p *preparation) validate(scope string) error {
	if !bounded(p.Command, 8<<10) || p.Start != "" && !bounded(p.Start, 4<<10) || p.Minutes < 0 || p.Minutes > maxPrepareMinutes ||
		len(p.Inputs) > 64 || len(p.Exclude) > 16 {
		return errors.New("prepare takes a command up to 8 KiB, a start command up to 4 KiB, up to 180 minutes, 64 inputs and 16 excluded folders")
	}
	if p.Network != "" && !networkPattern.MatchString(p.Network) || p.Network == "host" {
		return errors.New("prepare's network must name a Docker network other than the host's")
	}
	for _, name := range slices.Concat(p.Inputs, p.Exclude) {
		if !agentgithub.ValidPath(name) {
			return errors.New("prepare inputs and excluded folders must be paths in the repository")
		}
	}
	for _, name := range p.Exclude {
		// The names become patterns of a sparse checkout.
		if strings.ContainsAny(name, "*?[]!#") {
			return errors.New("an excluded folder's name cannot hold a pattern")
		}
	}
	if p.excludes(agentgithub.NormalizeEditableScope(scope)) {
		return errors.New("prepare excludes the folder that drafts edit")
	}
	return nil
}

func (p *preparation) limit() time.Duration {
	if p.Minutes != 0 {
		return time.Duration(p.Minutes) * time.Minute
	}
	return defaultPrepareMinutes * time.Minute
}

func (p *preparation) network() string {
	if p.Network != "" {
		return p.Network
	}
	return "bridge"
}

func (p *preparation) excludes(name string) bool {
	return slices.ContainsFunc(p.Exclude, func(dir string) bool { return name == dir || strings.HasPrefix(name, dir+"/") })
}

// dockerCLI runs one docker command. The error carries the exit code of a
// command that ran and failed.
type dockerCLI func(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, args ...string) error

func runDocker(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, "docker", args...) //nolint:gosec // G204: fixed binary, and the worker chooses every option.
	cmd.Env = dockerEnv()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	cmd.WaitDelay = time.Second
	return cmd.Run()
}

type preparedImage struct {
	id     string
	key    string
	commit string
	at     time.Time
}

type preparationFailure struct {
	key    string
	reason string
	at     time.Time
	count  int
}

// retryAt doubles the wait after each failure in a row, from a quarter of an
// hour to six hours.
func (f preparationFailure) retryAt() time.Time {
	return f.at.Add(min(15*time.Minute<<min(max(f.count-1, 0), 5), 6*time.Hour))
}

// preparedGuests keeps a repository's prepared image and runs the commands of
// its drafts in copies of it. A draft keeps its copy between commands, so that
// build output is used again. Docker holds the images and the copies, and
// nothing here needs saving.
type preparedGuests struct {
	store  *workspaceStore
	docker dockerCLI
	free   func(dir string) (uint64, error)
	look   time.Duration // between two looks at the free disk space
	id     string        // names this worker's images and containers
	soon   chan struct{}

	// run holds one token while a command uses a container, and while
	// containers or images are removed.
	run chan struct{}

	mu     sync.Mutex      // guards the rest
	root   string          // Docker's own folder, once it was asked
	images []preparedImage // newest first
	making time.Time
	failed preparationFailure
	used   map[string]time.Time // when each draft last ran a command
}

func newPreparedGuests(s *workspaceStore) *preparedGuests {
	return &preparedGuests{
		store: s, docker: runDocker, free: freeBytes, look: 5 * time.Second,
		id:   digest([]byte(filepath.Clean(s.config.Directory)))[:12],
		soon: make(chan struct{}, 1),
		run:  make(chan struct{}, 1),
		used: map[string]time.Time{},
	}
}

func freeBytes(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil //nolint:unconvert // Each platform has its own types for the two.
}

// short tells whether less than floor is free, on the disk with the drafts or
// on the one with Docker's containers. A worker that runs in a container, or
// whose Docker runs in a virtual machine, sees the first alone.
func (g *preparedGuests) short(floor uint64) bool {
	g.mu.Lock()
	root := g.root
	g.mu.Unlock()
	if free, err := g.free(g.store.config.Directory); err != nil || free < floor {
		return true
	}
	for _, dir := range []string{root, containerdRoot} {
		if free, err := g.free(dir); err == nil && free < floor {
			return true
		}
	}
	return false
}

func (g *preparedGuests) profile() *preparation { return g.store.config.Worktree.Prepare }

// leavesOut tells whether no command sees this file.
func (g *preparedGuests) leavesOut(name string) bool { return g != nil && g.profile().excludes(name) }

func (g *preparedGuests) name(scope string) string {
	return "substrate-" + g.id + "-" + scope[:min(len(scope), 32)]
}

// wake asks for a look at the base branch, after a fetch.
func (g *preparedGuests) wake() {
	if g == nil {
		return
	}
	select {
	case g.soon <- struct{}{}:
	default:
	}
}

// key names what an image is prepared from. Two commits with the same key can
// share one.
func (g *preparedGuests) key(ctx context.Context, commit string) (string, error) {
	p := g.profile()
	var inputs []byte
	if len(p.Inputs) > 0 {
		args := append([]string{"--git-dir=" + g.store.config.Worktree.Mirror, "--literal-pathspecs", "ls-tree", "-z", commit, "--"}, p.Inputs...)
		var err error
		if inputs, err = gitCmd(ctx, nil, args...).Output(); err != nil {
			return "", errors.New("cannot read the preparation's inputs from the base commit")
		}
	}
	raw, err := json.Marshal([]any{guestInit, g.store.image, p.Command, p.Exclude, string(inputs)})
	if err != nil {
		return "", err
	}
	return digest(raw), nil
}

// loop keeps an image ready until ctx ends. It looks at the base branch after
// a fetch and every minute, and fetches every hour itself, for a base that
// moved while nobody worked.
func (g *preparedGuests) loop(ctx context.Context) {
	g.adopt(ctx)
	var fetched time.Time
	var said string
	for ctx.Err() == nil {
		fetch := time.Since(fetched) >= time.Hour
		if fetch {
			fetched = time.Now()
		}
		err := g.update(ctx, fetch)
		switch {
		case err == nil:
			said = ""
		case ctx.Err() == nil && err.Error() != said:
			said = err.Error()
			slog.Error("sandbox preparation failed", "repository", g.store.config.Repository, "error", err)
		}
		select {
		case <-ctx.Done():
		case <-g.soon:
		case <-time.After(time.Minute):
		}
	}
}

// adopt takes over what an earlier run of the worker left: its images stay,
// its containers and half-made packs go. No command runs before its end, so it
// does not wait long for Docker.
func (g *preparedGuests) adopt(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	g.run <- struct{}{}
	defer func() { <-g.run }()
	leftover, _ := filepath.Glob(filepath.Join(g.store.config.Directory, runPrefix+"*"))
	for _, dir := range leftover {
		_ = os.RemoveAll(dir)
	}
	guests, err := g.list(ctx)
	for _, c := range guests {
		g.remove(ctx, c.name)
	}
	if err == nil {
		err = g.load(ctx)
	}
	if err != nil {
		slog.Error("cannot list the sandbox's containers and images", "error", err)
	}
}

// load reads the prepared images from Docker, and where it keeps its files.
func (g *preparedGuests) load(ctx context.Context) error {
	var out, dir bytes.Buffer
	if err := g.docker(ctx, nil, &out, io.Discard, "image", "ls", "--quiet", "--no-trunc", "--filter=label="+guestWorkerLabel+"="+g.id); err != nil {
		return errSandbox
	}
	g.mu.Lock()
	root := g.root
	g.mu.Unlock()
	if root == "" && g.docker(ctx, nil, &dir, io.Discard, "info", "--format={{.DockerRootDir}}") == nil {
		root = strings.TrimSpace(dir.String())
	}
	var images []preparedImage
	for _, id := range slices.Compact(slices.Sorted(strings.FieldsSeq(out.String()))) {
		var raw bytes.Buffer
		var labels map[string]string
		if g.docker(ctx, nil, &raw, io.Discard, "image", "inspect", "--format={{json .Config.Labels}}", id) != nil || json.Unmarshal(raw.Bytes(), &labels) != nil {
			continue
		}
		at, err := time.Parse(time.RFC3339, labels[preparedAtLabel])
		if err != nil || !imageID.MatchString(id) || !commitPattern.MatchString(labels[preparedCommitLabel]) {
			continue
		}
		images = append(images, preparedImage{id: id, key: labels[preparedKeyLabel], commit: labels[preparedCommitLabel], at: at})
	}
	slices.SortStableFunc(images, func(a, b preparedImage) int { return b.at.Compare(a.at) })
	g.mu.Lock()
	defer g.mu.Unlock()
	g.images, g.root = images, root
	return nil
}

// update prepares an image if the base branch needs one.
func (g *preparedGuests) update(ctx context.Context, fetch bool) error {
	s := g.store
	if fetch && s.config.Worktree.FetchBeforeOpen {
		// A repository that needs a checkout credential is fetched when a
		// conversation opens a draft. Until then the mirror's last head serves.
		_, _ = s.liveBase(ctx)
	}
	base, err := s.resolveMirrorBaseSHA(ctx)
	if err != nil {
		return nil //nolint:nilerr // Nothing was fetched yet.
	}
	key, err := g.key(ctx, base)
	if err != nil {
		return err
	}
	if err := g.load(ctx); err != nil {
		return err
	}
	now := s.now()
	g.mu.Lock()
	ready := slices.ContainsFunc(g.images, func(i preparedImage) bool {
		return i.key == key && (i.commit == base || now.Sub(i.at) < prepareEvery)
	})
	waits := g.failed.key == key && now.Before(g.failed.retryAt())
	if !ready && !waits {
		g.making = now
	}
	g.mu.Unlock()
	if ready || waits {
		return nil
	}
	err = g.prepare(ctx, base, key)
	g.mu.Lock()
	g.making = time.Time{}
	switch {
	case err == nil:
		g.failed = preparationFailure{}
	case ctx.Err() == nil:
		if g.failed.key != key {
			g.failed = preparationFailure{key: key}
		}
		g.failed.at, g.failed.reason = s.now(), err.Error()
		g.failed.count++
	}
	g.mu.Unlock()
	if err != nil {
		return err
	}
	if err := g.load(ctx); err != nil {
		return err
	}
	g.tidy(ctx)
	return nil
}

func (g *preparedGuests) prepare(ctx context.Context, base, key string) (err error) {
	preparationTurn.Lock()
	defer preparationTurn.Unlock()
	if g.short(prepareFloor) {
		return errDisk
	}
	s, p, began := g.store, g.profile(), time.Now()
	life := p.limit() + 10*time.Minute
	ctx, cancel := context.WithTimeout(ctx, life)
	defer cancel()
	ctx, stop := g.watchDisk(ctx)
	defer stop()
	defer stopReason(ctx, &err)
	dir, err := os.MkdirTemp(s.config.Directory, runPrefix+"*")
	if err != nil {
		return errSandbox
	}
	defer func() { _ = os.RemoveAll(dir) }()
	pack := filepath.Join(dir, "pack")
	if err := g.writePack(ctx, s.config.Worktree.Mirror, base, "", pack); err != nil {
		return err
	}
	name := g.name(prepareScope)
	g.remove(ctx, name)
	defer g.cleanup(ctx, name, g.remove)
	if err := g.create(ctx, name, prepareScope, s.image, p.network(), life); err != nil {
		return err
	}
	if err := g.script(ctx, name, nil, nil, guestInit, append([]string{checkoutURL(s.config.Repository)}, p.Exclude...)...); err != nil {
		return err
	}
	if err := g.sync(ctx, name, pack, base, base); err != nil {
		return err
	}
	var said excerpt
	code, err := g.shell(ctx, name, p.limit(), p.Command, &said)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("the prepare command ended with exit code %d: %s", code, said.last(4<<10))
	}
	// Leave a clean checkout behind.
	if err := g.sync(ctx, name, "", base, base); err != nil {
		return err
	}
	at := s.now()
	var id bytes.Buffer
	err = g.docker(ctx, nil, &id, io.Discard, "commit",
		"--change=LABEL "+preparedKeyLabel+"="+key,
		"--change=LABEL "+preparedCommitLabel+"="+base,
		"--change=LABEL "+preparedAtLabel+"="+at.Format(time.RFC3339),
		name, "substrate-prepared:"+g.id+"-"+at.Format("20060102150405"))
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if err != nil || !imageID.MatchString(strings.TrimSpace(id.String())) {
		return errSandbox
	}
	slog.Info("sandbox prepared", "repository", s.config.Repository, "commit", base, "took", time.Since(began).Round(time.Second), "said", said.last(1<<10))
	return nil
}

// imageFor picks the image for a draft on this base: one prepared from the
// same inputs, else the newest, with a word that says so.
func (g *preparedGuests) imageFor(ctx context.Context, base string) (preparedImage, string, error) {
	key, err := g.key(ctx, base)
	if err != nil {
		return preparedImage{}, "", err
	}
	g.mu.Lock()
	images, unready := g.images, g.unreadyLocked()
	g.mu.Unlock()
	if len(images) == 0 {
		return preparedImage{}, "", errors.New(unready + " Read and edit the draft in the meantime")
	}
	if i := slices.IndexFunc(images, func(i preparedImage) bool { return i.key == key }); i >= 0 {
		return images[i], "", nil
	}
	note := "The tools and dependencies here were prepared for commit " + images[0].commit[:12] + ", and this draft's base asks for others. "
	if head, err := g.store.resolveMirrorBaseSHA(ctx); err == nil && head != base {
		// Images are made for the newest base alone.
		return images[0], note + "If a command lacks something, refresh the draft to the current base.", nil
	}
	return images[0], note + unready, nil
}

// usable refuses a command that has no image to run in, before it is counted.
func (g *preparedGuests) usable(ctx context.Context, base string) error {
	if g == nil {
		return nil
	}
	_, _, err := g.imageFor(ctx, base)
	return err
}

// unreadyLocked says why no image fits, in sentences for the agent.
func (g *preparedGuests) unreadyLocked() string {
	switch {
	case !g.making.IsZero():
		return fmt.Sprintf("The sandbox has been in preparation since %s. Allow it %d minutes.", g.making.Format("15:04 MST"), int(g.profile().limit().Minutes()))
	case g.failed.reason != "":
		return fmt.Sprintf("The sandbox could not be prepared at %s, and the worker tries again after %s. Tell the owner. The error was: %s.",
			g.failed.at.Format("15:04 MST"), g.failed.retryAt().Format("15:04 MST"), strings.TrimRight(g.failed.reason, ".\n"))
	}
	return "The worker has yet to look at the base branch. Allow it a minute."
}

// preparedStatus is the part of workspace_status and workspace_open that says
// what a command would run in.
type preparedStatus struct {
	Ready    bool       `json:"ready"`
	Commit   string     `json:"commit,omitempty"`
	At       *time.Time `json:"preparedAt,omitempty"`
	Note     string     `json:"note,omitempty"`
	Excluded []string   `json:"excluded,omitempty"`
}

// status describes the image for a draft on this base.
func (g *preparedGuests) status(ctx context.Context, base string) *preparedStatus {
	if g == nil {
		return nil
	}
	s := &preparedStatus{Excluded: g.profile().Exclude}
	image, note, err := g.imageFor(ctx, base)
	if err != nil {
		s.Note = err.Error()
		return s
	}
	s.Ready, s.Commit, s.At, s.Note = true, image.commit, &image.at, note
	return s
}

// tidy removes what no draft needs: the containers of drafts that ended or
// have rested for a day, all but the newest few, and the images that a newer
// one replaced. When the disk gets full, every container goes, as its draft can
// have another one. A running command keeps tidy out until the next minute.
func (g *preparedGuests) tidy(ctx context.Context) {
	if g == nil {
		return
	}
	select {
	case g.run <- struct{}{}:
		defer func() { <-g.run }()
	default:
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	drafts := g.store.draftBases()
	guests, err := g.list(ctx)
	if err != nil {
		return
	}
	g.mu.Lock()
	images := slices.Clone(g.images)
	for scope := range g.used {
		if drafts[scope] == "" {
			delete(g.used, scope)
		}
	}
	g.mu.Unlock()

	// The newest image serves the drafts to come. One older image stays while
	// a draft is on a base with its inputs.
	wanted := map[string]bool{}
	if len(images) > 1 {
		for _, base := range drafts {
			if key, err := g.key(ctx, base); err == nil {
				wanted[key] = true
			}
		}
	}
	staying := map[string]bool{}
	for i, image := range images {
		if i == 0 || len(staying) < maxPrepared && image.key != images[0].key && wanted[image.key] {
			staying[image.id] = true
		}
	}
	slices.SortStableFunc(guests, func(a, b guestContainer) int { return b.used.Compare(a.used) })
	kept, now, full := 0, g.store.now(), g.short(prepareFloor)
	for _, c := range guests {
		if c.scope == prepareScope {
			continue
		}
		if drafts[c.scope] != "" && !full && now.Sub(c.used) < guestIdle && kept < maxGuests && staying[c.image] {
			kept++
			continue
		}
		g.remove(ctx, c.name)
	}
	if len(staying) == len(images) {
		return
	}
	for _, image := range images {
		if !staying[image.id] {
			_ = g.docker(ctx, nil, io.Discard, io.Discard, "image", "rm", image.id)
		}
	}
	_ = g.load(ctx)
}

// draftBases maps each live draft to its base commit.
func (s *workspaceStore) draftBases() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	names, _ := filepath.Glob(filepath.Join(s.config.Directory, "*.task"))
	out := map[string]string{}
	for _, name := range names {
		scope := strings.TrimSuffix(filepath.Base(name), ".task")
		raw, err := s.disk.ReadFile(scope + ".task")
		var c checkpoint
		if err == nil && json.Unmarshal(raw, &c) == nil && commitPattern.MatchString(c.SHA) && s.now().Before(c.ExpiresAt) {
			out[scope] = c.SHA
		}
	}
	return out
}

// watchDisk ends the context when the disk is nearly full, so that a command
// cannot take the worker down with it.
func (g *preparedGuests) watchDisk(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(ctx)
	go func() {
		tick := time.NewTicker(g.look)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if g.short(guestFloor) {
					cancel(errDisk)
					return
				}
			}
		}
	}()
	return ctx, func() { cancel(context.Canceled) }
}

// stopReason replaces the error of a step that was stopped with the reason for
// it. The step itself only knows that it did not finish.
func stopReason(ctx context.Context, err *error) {
	if *err != nil && ctx.Err() != nil {
		*err = context.Cause(ctx)
	}
}
