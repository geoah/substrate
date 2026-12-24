package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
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
	// Watched are more of them, which the owner did not have to name.
	Watched []string `json:"-"`
	// Exclude names folders that no command sees.
	Exclude []string `json:"exclude,omitempty"`
	// Start runs before every command, for example to start a database.
	Start string `json:"start,omitempty"`
	// Network is the Docker network that Command runs in.
	Network string `json:"network,omitempty"`
	// Packages are system packages to install first, on a machine that is itself
	// the sandbox.
	Packages []string `json:"packages,omitempty"`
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
	// The same as prepareFloor for a machine that is itself the sandbox. Its
	// images are checkouts, without an operating system.
	hostFloor = 3 << 30
	// The same for a cluster. An image leaves Docker once the registry has it.
	actorFloor = 8 << 30

	guestIdle   = 24 * time.Hour
	maxGuests   = 4
	maxPrepared = 2
	runPrefix   = "run-"

	// The scopes of containers that belong to no draft.
	prepareScope = "prepare"
	checkScope   = "check"
)

var (
	errSandbox = errors.New("sandbox unavailable, check the worker runtime and local image")
	errDisk    = errors.New("the worker's disk is nearly full")
	// errFilled is a disk that had room when the preparation began, so the same
	// one fills it again.
	errFilled = fmt.Errorf("%w since the prepare command ran", errDisk)
	// errUnsaved is a full disk that keeps a draft from being written.
	errUnsaved = errors.New("the worker's disk is full, so the draft could not be saved. The next call first removes what commands left in the sandboxes. Look at the draft, then try again. If that says the same, something else fills the disk: tell the owner")

	// Docker's own networks "host" and "container:name" are not among these.
	networkPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

	packagePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9@/._:+=~-]{0,127}$`)

	// preparationTurn holds one token while a preparation runs, of whichever
	// repository.
	preparationTurn = make(chan struct{}, 1)
)

func (p *preparation) validate(scope string) error {
	if !bounded(p.Command, 8<<10) || p.Start != "" && !bounded(p.Start, 4<<10) || p.Minutes < 0 || p.Minutes > maxPrepareMinutes ||
		len(p.Inputs) > 64 || len(p.Exclude) > 16 {
		return errors.New("prepare takes a command up to 8 KiB, a start command up to 4 KiB, up to 180 minutes, 64 inputs and 16 excluded folders")
	}
	if p.Network != "" && !networkPattern.MatchString(p.Network) || p.Network == "host" {
		return errors.New("prepare's network must name a Docker network other than the host's")
	}
	if len(p.Packages) > 128 || slices.ContainsFunc(p.Packages, func(name string) bool { return !packagePattern.MatchString(name) }) {
		return errors.New("prepare takes up to 128 packages by their names")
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

// minutes is the limit in words.
func (p *preparation) minutes() string {
	if n := int(p.limit().Minutes()); n != 1 {
		return fmt.Sprintf("%d minutes", n)
	}
	return "1 minute"
}

// ended says how the command failed. The time limit and the memory limit both
// kill it, and only the time tells them apart.
func (p *preparation) ended(code int, took time.Duration, memory string) string {
	switch {
	case code != 128+9:
		return fmt.Sprintf("ended with exit code %d", code)
	case took >= p.limit()-time.Second:
		return "did not end within " + p.minutes() + " and was stopped. Give it more time in the repository's settings, or look at what it waits for"
	}
	return "was killed, most likely for using more than " + memory + " of memory. Give it more memory, or let it do less at once"
}

func (p *preparation) excludes(name string) bool {
	return slices.ContainsFunc(p.Exclude, func(dir string) bool { return name == dir || strings.HasPrefix(name, dir+"/") })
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

// wait doubles after each failure in a row, from a quarter of an hour to six
// hours.
func (f preparationFailure) wait() time.Duration {
	return min(15*time.Minute<<min(max(f.count-1, 0), 5), 6*time.Hour)
}

func (f preparationFailure) retryAt() time.Time { return f.at.Add(f.wait()) }

// again says when the next try is, in words that stay true while they are read.
func (f preparationFailure) again() string {
	wait := fmt.Sprintf("%d minutes", int(f.wait().Minutes()))
	if hours := int(f.wait().Hours()); hours == 1 {
		wait = "an hour"
	} else if hours > 1 {
		wait = fmt.Sprintf("%d hours", hours)
	}
	return " The agent tries again " + wait + " after this."
}

// preparedGuests keeps a repository's prepared image and runs the commands of
// its drafts in copies of it. A draft keeps its copy between commands, so that
// build output is used again. The runtime holds the images and the copies, and
// nothing here needs saving.
type preparedGuests struct {
	store *workspaceStore
	rooms rooms
	free  func(dir string) (uint64, error)
	look  time.Duration // between two looks at the free disk space
	floor uint64        // the free disk space that a preparation needs
	id    string        // names this worker's images and rooms
	turns chan struct{} // preparationTurn, or the agent's own
	soon  chan struct{}

	// run holds one token while a command picks its image, and while containers
	// or images are removed. Where all rooms share one place to run in, a
	// command holds it to its end.
	run chan struct{}

	mu     sync.Mutex      // guards the rest
	images []preparedImage // newest first
	making time.Time
	waits  bool // for the preparation of another repository
	failed preparationFailure
	said   string               // the end of what the last preparation printed
	undone string               // what of the last preparation's work is not in its image
	renew  bool                 // the next look makes an image also if there is one that fits
	used   map[string]time.Time // when each draft last ran a command
	freed  bool                 // a full disk took what commands had left, and no command said so yet
	inUse  map[string]string    // the rooms of the commands that run, with their images
}

// guestsID names what Docker keeps for a folder with drafts.
func guestsID(dir string) string { return digest([]byte(filepath.Clean(dir)))[:12] }

func newPreparedGuests(s *workspaceStore) *preparedGuests {
	id := guestsID(s.config.Directory)
	return &preparedGuests{
		store: s, rooms: newRooms(id, s.config.Directory, s.config.Worktree), free: freeBytes, look: time.Second, floor: floorOf(s.config.Worktree.Runtime),
		id: id, turns: preparationTurn,
		soon: make(chan struct{}, 1),
		run:  make(chan struct{}, 1),
		used: map[string]time.Time{}, inUse: map[string]string{},
	}
}

// floorOf is the free disk space that a preparation needs.
func floorOf(runtime string) uint64 {
	switch runtime {
	case runtimeHost:
		return hostFloor
	case runtimeActor:
		return actorFloor
	}
	return prepareFloor
}

func freeBytes(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil //nolint:unconvert // Each platform has its own types for the two.
}

// short tells whether less than floor is free, on the disk with the drafts or
// on those with the runtime's files as far as the worker can see them.
func (g *preparedGuests) short(floor uint64) bool {
	if free, err := g.free(g.store.config.Directory); err != nil || free < floor {
		return true
	}
	for _, dir := range g.rooms.folders() {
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

// checkName names the room of a draft's check.
func (g *preparedGuests) checkName(scope string) string { return g.name(checkScope + "-" + scope) }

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
	if watched := slices.Concat(p.Inputs, p.Watched); len(watched) > 0 {
		args := append([]string{"--git-dir=" + g.store.config.Worktree.Mirror, "--literal-pathspecs", "ls-tree", "-z", commit, "--"}, watched...)
		var err error
		if inputs, err = gitCmd(ctx, nil, args...).Output(); err != nil {
			return "", errors.New("cannot read the preparation's inputs from the base commit")
		}
	}
	from := []any{guestInit, guestKeep, g.store.image, p.Command, p.Exclude, string(inputs)}
	if len(p.Packages) > 0 {
		from = append(from, p.Packages)
	}
	if c := g.store.config.Worktree; c.Runtime == runtimeActor {
		// A template holds an actor's size, and nothing changes a template.
		from = append(from, []string{c.cpus(), c.memory(), c.Cluster.Workers})
	}
	raw, err := json.Marshal(from)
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
	guests, err := g.rooms.list(ctx)
	for _, c := range guests {
		g.rooms.remove(ctx, c.name)
	}
	if err == nil {
		err = g.load(ctx)
	}
	if err != nil {
		slog.Error("cannot list the sandbox's containers and images", "error", err)
	}
}

// load reads the prepared images from the runtime.
func (g *preparedGuests) load(ctx context.Context) error {
	images, err := g.rooms.images(ctx)
	if err != nil {
		return err
	}
	slices.SortStableFunc(images, func(a, b preparedImage) int { return b.at.Compare(a.at) })
	g.mu.Lock()
	defer g.mu.Unlock()
	g.images = images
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
	ready := !g.renew && slices.ContainsFunc(g.images, func(i preparedImage) bool {
		return i.key == key && (i.commit == base || now.Sub(i.at) < prepareEvery)
	})
	waits := !g.renew && g.failed.key == key && now.Before(g.failed.retryAt())
	g.mu.Unlock()
	if ready || waits {
		return nil
	}
	free, err := g.turn(ctx)
	if err != nil {
		return err
	}
	g.mu.Lock()
	g.making = s.now()
	g.mu.Unlock()
	err = g.prepare(ctx, base, key)
	free()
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

// turn waits until a preparation may start and holds what it needs for itself.
// It never waits for one thing while it holds another: a command can take an
// hour, and the preparations of others must not wait for that.
func (g *preparedGuests) turn(ctx context.Context) (free func(), err error) {
	defer g.waiting(false)
	for {
		select {
		case g.turns <- struct{}{}:
		default:
			g.waiting(true)
			select {
			case g.turns <- struct{}{}:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			g.waiting(false)
		}
		if !g.rooms.exclusive() {
			return func() { <-g.turns }, nil
		}
		select {
		case g.run <- struct{}{}:
			return func() { <-g.run; <-g.turns }, nil
		default:
		}
		<-g.turns
		select {
		case g.run <- struct{}{}:
			<-g.run
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (g *preparedGuests) waiting(yes bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.waits = yes
}

func (g *preparedGuests) prepare(ctx context.Context, base, key string) (err error) {
	if g.short(g.floor) {
		return errDisk
	}
	s, p, began := g.store, g.profile(), time.Now()
	life := p.limit() + 10*time.Minute
	ctx, cancel := context.WithTimeout(ctx, life)
	defer cancel()
	ctx, stop := g.watchDisk(ctx)
	defer stop()
	defer func() {
		if errors.Is(err, errDisk) {
			err = errFilled
		}
	}()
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
	g.rooms.remove(ctx, name)
	defer g.cleanup(ctx, name, g.rooms.remove)
	if err := g.rooms.create(ctx, roomRequest{name: name, scope: prepareScope, image: s.image, network: true, life: life}); err != nil {
		return err
	}
	if err := g.script(ctx, name, nil, nil, guestInit, append([]string{checkoutURL(s.config.Repository)}, p.Exclude...)...); err != nil {
		return err
	}
	if err := g.sync(ctx, name, pack, base, base); err != nil {
		return err
	}
	var said excerpt
	from := time.Now()
	code, err := g.shell(ctx, name, p.limit(), p.Command, &said)
	took := time.Since(from)
	g.mu.Lock()
	g.said = said.last(maxPreparationLog)
	g.mu.Unlock()
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("the prepare command %s: %s", p.ended(code, took, s.config.Worktree.memory()), said.last(4<<10))
	}
	undone, err := g.keep(ctx, name)
	if err != nil {
		return err
	}
	// Leave a clean checkout behind.
	if err := g.sync(ctx, name, "", base, base); err != nil {
		return err
	}
	if _, err := g.rooms.commit(ctx, name, preparedImage{key: key, commit: base, at: s.now()}); err != nil {
		return err
	}
	g.mu.Lock()
	g.undone = undone
	g.mu.Unlock()
	slog.Info("sandbox prepared", "repository", s.config.Repository, "commit", base, "took", time.Since(began).Round(time.Second), "said", said.last(1<<10), "undone", undone)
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
	note := "The tools and dependencies here were prepared for commit " + images[0].commit[:12] + ", and this draft's base or the environment's settings ask for others. "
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

// due says why the preparation for the present settings and base is not there
// yet, unless it failed.
func (g *preparedGuests) due(ctx context.Context) error {
	if g == nil {
		return nil
	}
	head, err := g.store.resolveMirrorBaseSHA(ctx)
	if err != nil {
		return nil //nolint:nilerr // Nothing is prepared before the base can be read.
	}
	if _, stale, err := g.imageFor(ctx, head); err == nil && stale == "" {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failed.reason != "" {
		return nil
	}
	return errors.New(g.unreadyLocked())
}

// preparing says so if a preparation keeps commands waiting.
func (g *preparedGuests) preparing() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.making.IsZero() || !g.rooms.exclusive() {
		return ""
	}
	return g.unreadyLocked()
}

// unreadyLocked says why no image fits, in sentences for the agent.
func (g *preparedGuests) unreadyLocked() string {
	switch {
	case !g.making.IsZero():
		return fmt.Sprintf("The sandbox has been in preparation since %s. Allow it %d minutes.", g.making.Format("15:04 MST"), int(g.profile().limit().Minutes()))
	case g.waits:
		return "The sandbox is prepared as soon as the preparation of another repository on this worker ends."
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
	g.mu.Lock()
	undone := g.undone
	g.mu.Unlock()
	s.Ready, s.Commit, s.At, s.Note = true, image.commit, &image.at, cmp.Or(note, undone)
	return s
}

// tidy removes what no draft needs: the containers of drafts that ended or
// have rested for a day, all but the newest few, and the images that a newer
// one replaced. When the disk gets full, every container goes, as its draft can
// have another one. What a running command uses stays.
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
	guests, err := g.rooms.list(ctx)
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
	used, inUse := maps.Clone(g.used), maps.Clone(g.inUse)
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
	slices.SortStableFunc(guests, func(a, b room) int { return used[b.scope].Compare(used[a.scope]) })
	kept, now, full := 0, g.store.now(), g.short(g.floor)
	for _, c := range guests {
		if c.scope == prepareScope {
			continue
		}
		if inUse[c.name] != "" {
			kept++
			continue
		}
		if drafts[c.scope] != "" && !full && now.Sub(used[c.scope]) < guestIdle && kept < maxGuests && staying[c.image] {
			kept++
			continue
		}
		g.rooms.remove(ctx, c.name)
	}
	for _, id := range inUse {
		staying[id] = true
	}
	if !slices.ContainsFunc(images, func(i preparedImage) bool { return !staying[i.id] }) {
		return
	}
	for _, image := range images {
		if !staying[image.id] {
			g.rooms.removeImage(ctx, image.id)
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

// makeSpace removes what commands left in the sandboxes if the disk has no room
// for another command. A draft does without it, and is saved elsewhere. With a
// full disk nobody could run what cleans the draft up, or close it. It waits
// for no command: one that runs is watched.
func (g *preparedGuests) makeSpace(ctx context.Context) {
	if g == nil || !g.short(guestFloor) {
		return
	}
	select {
	case g.run <- struct{}{}:
		defer func() { <-g.run }()
		g.clear(ctx)
	default:
	}
}

// clear is makeSpace for who holds run. What a running command uses stays. It
// tells whether there is room now.
func (g *preparedGuests) clear(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	all, err := g.rooms.list(ctx)
	if err != nil {
		return !g.short(guestFloor)
	}
	g.mu.Lock()
	inUse := maps.Clone(g.inUse)
	g.mu.Unlock()
	for _, c := range all {
		if c.scope == prepareScope || inUse[c.name] != "" {
			continue
		}
		g.rooms.remove(ctx, c.name)
		g.mu.Lock()
		g.freed = true
		g.mu.Unlock()
	}
	// Some runtimes remove large folders in the background.
	for i := 0; len(all) > 0 && i < 50 && g.short(guestFloor); i++ {
		time.Sleep(g.look / 10)
	}
	return !g.short(guestFloor)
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
