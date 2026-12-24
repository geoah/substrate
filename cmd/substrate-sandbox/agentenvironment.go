package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/machine"
)

const (
	environmentFile   = "environment.json"
	tasksFolder       = "tasks"
	hostedDraftHours  = 14 * 24
	hostedPIDs        = 2048
	settlePatience    = 30 * time.Second
	maxPreparationLog = 16 << 10
	maxPackages       = 100

	// The check of a repository without one. It fails, as nothing was checked.
	noCheck = "echo 'No check command is set for this repository. Run its tests with workspace_exec, and ask the owner to set the check command in the Console.'; exit 1"
)

var (
	// An environment has no image until its first one was loaded.
	noImage = "sha256:" + strings.Repeat("0", 64)

	imageReference      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/:@-]{0,511}$`)
	packageName         = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+:~=-]{0,127}$`)
	variableNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

	errEnvironmentBusy = errors.New("a command is running in this environment. Try again when it ends")
	errDraftsUnread    = errors.New("the environment's drafts cannot be read now, so nobody knows whether some are open. Look at the agent's folder on the machine")
)

// validateEnvironment says in words for the owner what is wrong.
func validateEnvironment(e machine.Environment) error {
	if e.Runtime != machine.RuntimeDocker && e.Runtime != machine.RuntimeHost && !inCluster(e) {
		return fmt.Errorf("this agent cannot run commands with %q. Update it", e.Runtime)
	}
	if err := agentgithub.ValidateProject(e.Repository, e.Base); err != nil {
		return err
	}
	if !agentgithub.ValidEditableScope(e.Directory) {
		return errors.New("the directory has to be a dot or a folder of the repository")
	}
	if e.Image != "" && !imageID.MatchString(e.Image) && !imageReference.MatchString(e.Image) {
		return fmt.Errorf("%q does not name a container image", e.Image)
	}
	if len(e.Packages) > maxPackages {
		return fmt.Errorf("an environment takes %d packages at most. Install more in the setup command", maxPackages)
	}
	for _, name := range e.Packages {
		// APT takes a name with a dash at its end as a package to remove.
		if !onHost(e) && !packageName.MatchString(name) || strings.HasSuffix(name, "-") {
			return fmt.Errorf("%q is not the name of a package", name)
		}
	}
	if len(e.Setup) > 8<<10 || len(e.Start) > 4<<10 || len(e.Check) > 4<<10 || strings.ContainsRune(e.Setup+e.Start+e.Check, 0) {
		return errors.New("a setup command takes 8 KiB at most, a start command and a check command 4 KiB each")
	}
	if len(e.Guidance) > 16<<10 || len(e.Instructions) > 16<<10 {
		return errors.New("guidance and instructions take 16 KiB each at most")
	}
	if e.SetupMinutes < 0 || e.SetupMinutes > maxPrepareMinutes || len(e.SetupInputs) > 64 {
		return fmt.Errorf("a setup takes %d minutes and 64 files to watch at most", maxPrepareMinutes)
	}
	if !(e.CPUs >= 0) || e.MemoryGiB < 0 {
		return errors.New("processors and memory cannot be negative")
	}
	if s := e.AgentSubstrate; s != nil && inCluster(e) {
		// The agent finds what the owner did not name.
		c := &actorCluster{Context: s.Context, Space: cmp.Or(s.Space, "own"), Registry: cmp.Or(s.Registry, noRegistry), Workers: s.Workers}
		if err := c.validate(); err != nil {
			return err
		}
	}
	return setupOf(e).validate(e.Directory)
}

// setupOf is the preparation of an environment. Every environment has one, as
// its commands run in copies of what it leaves.
func setupOf(e machine.Environment) *preparation {
	p := &preparation{Command: e.Setup, Inputs: e.SetupInputs, Minutes: e.SetupMinutes, Start: e.Start}
	if strings.TrimSpace(p.Command) == "" {
		p.Command = "true"
	}
	if strings.TrimSpace(p.Start) == "" {
		p.Start = ""
	}
	if e.Image == "" {
		p.Watched = toolFiles(e.Directory)
	}
	if onHost(e) {
		// Docker has them in the image already.
		p.Packages = wantedPackages(e)
	}
	return p
}

// toolFiles say which tools mise installs. Without a watch on them commands
// could lack a version that the base branch asks for since today.
func toolFiles(directory string) (files []string) {
	for _, dir := range slices.Compact([]string{".", cmp.Or(agentgithub.NormalizeEditableScope(directory), ".")}) {
		for _, name := range []string{"mise.toml", ".mise.toml", "mise.lock", ".tool-versions"} {
			files = append(files, path.Join(dir, name))
		}
	}
	return files
}

func onHost(e machine.Environment) bool { return e.Runtime == machine.RuntimeHost }

// savedEnvironment is what an environment's file holds.
type savedEnvironment struct {
	ID          string              `json:"id"`
	Environment machine.Environment `json:"environment"`
	// Image is what the settings that ImageOf names came to on this machine.
	Image   string `json:"image,omitempty"`
	ImageOf string `json:"imageOf,omitempty"`
	// Variables are names. The values come with the server's next request.
	Variables []string `json:"variables,omitempty"`
}

// settings names what a store is made from.
func (s savedEnvironment) settings() string { return work(s.Environment) + " " + s.Image }

// work names the settings that a preparation or a command depends on. The rest
// are words for the agent that writes the code.
func work(e machine.Environment) string {
	e.Guidance, e.Instructions = "", ""
	return e.Revision()
}

// checkedWith names what a passed check says something about: the command, and
// the tools that it ran with.
func checkedWith(e machine.Environment, image string) string {
	raw, _ := json.Marshal([]any{e.Runtime, e.Check, image, wantedPackages(e), e.Setup, e.Start})
	return digest(raw)
}

// hosted is an environment that a server asked for. One goroutine brings it to
// what was asked last, another tends its drafts.
type hosted struct {
	agent *agent
	id    string
	dir   string
	ctx   context.Context
	stop  context.CancelFunc
	work  sync.WaitGroup
	kick  chan struct{}
	// resumed tells that an earlier run of the agent had it.
	resumed bool

	// gate is read-locked by every call of a tool and by every other look at
	// the store. The store is exchanged and removed under its write lock.
	gate  sync.RWMutex
	store *workspaceStore // nil if it cannot be opened
	tools http.Handler
	// changing keeps the work of each minute from holding the gate.
	changing atomic.Bool

	fetched time.Time // by run alone, as is the next
	size    string    // sizeOf, as the store has it

	mu          sync.Mutex // guards the rest
	saved       savedEnvironment
	unsaved     bool   // its file does not hold saved
	served      string // the settings that the store has
	inUse       string // the image that the store has
	asked, done int    // preparations that the server asked for by hand
	attempt     context.CancelFunc
	step        string
	failed      preparationFailure // before the setup command, whose own the store knows
	outage      bool               // failed because the runtime does not answer
	log         string
	given       given
	fresh       bool // other variables came, so a setup that failed may work now
	gone        bool
	drafts      int // as last seen
}

func newHosted(a *agent, saved savedEnvironment, g given) *hosted {
	h := &hosted{
		agent: a, id: saved.ID, dir: filepath.Join(a.dir, environmentFolder(saved.ID)),
		kick: make(chan struct{}, 1), saved: saved, given: g, step: "Starting.",
	}
	h.ctx, h.stop = context.WithCancel(a.ctx)
	return h
}

// begin offers the environment's tools at once, as reading and editing need no
// preparation.
func (h *hosted) begin() {
	err := os.MkdirAll(h.dir, 0o700) //nolint:gosec // G703: environmentFolder makes a safe name of the id.
	if err == nil {
		err = h.save()
	}
	h.mu.Lock()
	saved := h.saved
	h.mu.Unlock()
	if err == nil {
		err = h.exchange(h.ctx, saved)
	}
	if err != nil && h.ctx.Err() == nil {
		h.fail(h.reason(err), "")
	}
	h.work.Go(h.run)
	h.work.Go(h.tend)
}

func (h *hosted) save() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.saveLocked()
}

// saveAgain saves what could not be saved before. Drafts must not begin in an
// environment without its file, as the next start could not serve them.
func (h *hosted) saveAgain() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.unsaved {
		return nil
	}
	return h.saveLocked()
}

func (h *hosted) saveLocked() error {
	h.unsaved = true
	raw, err := json.MarshalIndent(h.saved, "", "  ")
	if err != nil {
		return err
	}
	name := filepath.Join(h.dir, environmentFile)
	f, err := os.OpenFile(name+".new", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) //nolint:gosec // G703: environmentFolder makes a safe name of the id.
	if err == nil {
		_, err = f.Write(raw)
		err = errors.Join(err, f.Sync(), f.Close())
	}
	if err == nil {
		err = os.Rename(name+".new", name) //nolint:gosec // G703: environmentFolder makes a safe name of the id.
	}
	if err != nil {
		slog.Error("cannot save an environment", "environment", h.id, "error", err)
		return errors.New("The agent cannot write to its folder on this machine.") //nolint:staticcheck,revive // ST1005: words for the owner.
	}
	h.unsaved = false
	return nil
}

func (h *hosted) want() machine.Environment {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.saved.Environment
}

// uses tells whether the environment needs an image. A new one waits for the
// running command, which has the one before.
func (h *hosted) uses(image string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return image == h.saved.Image || image == h.inUse
}

// outOfReach says why the environment's runtime does not answer, if so.
func (h *hosted) outOfReach(ctx context.Context) string {
	if onHost(h.want()) {
		return ""
	}
	if state := dockerState(ctx, h.agent.docker); !state.Available {
		return state.Detail
	}
	if e := h.want(); inCluster(e) {
		return h.agent.clusterFault(ctx, e)
	}
	return ""
}

func (h *hosted) removing() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.gone
}

// sameCheckout tells whether open drafts fit what is asked for now.
func (h *hosted) sameCheckout(e machine.Environment) bool {
	return checkoutOf(h.id, h.want()) == checkoutOf(h.id, e)
}

// checkoutOf names what a draft stands on. Everything else of an environment
// can change under it.
func checkoutOf(id string, e machine.Environment) string {
	raw, _ := json.Marshal([]string{id, e.Repository, e.Base, agentgithub.NormalizeEditableScope(e.Directory)})
	return digest(raw)
}

// change takes what the server sent. The same environment changes nothing but
// what the agent holds in memory alone.
func (h *hosted) change(e machine.Environment, g given) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !slices.Equal(h.given.variables, g.variables) {
		h.given.variables, h.fresh = g.variables, true
	}
	if g.token != "" {
		h.given.token = g.token
		if strings.HasPrefix(h.failed.reason, unreadRepository) {
			h.failed = preparationFailure{}
		}
	}
	names := g.names()
	same := work(h.saved.Environment) == work(e)
	if unsaved := h.unsaved; unsaved || h.saved.Environment.Revision() != e.Revision() || !slices.Equal(names, h.saved.Variables) {
		h.saved.Environment, h.saved.Variables = e, names
		if err := h.saveLocked(); err != nil {
			h.failed, h.log = h.failure(err.Error()), ""
			return
		}
		if unsaved {
			h.failed = preparationFailure{}
		}
	}
	if !same {
		h.failed, h.log = preparationFailure{}, ""
		h.step = "The new settings are being applied."
		h.interruptLocked()
	}
	h.wakeLocked()
}

// again prepares the environment anew. One that is running ends.
func (h *hosted) again(g given) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if g.variables != nil {
		h.given.variables, h.saved.Variables = g.variables, g.names()
		_ = h.saveLocked() // The server sends the names again.
	}
	h.given.token = cmp.Or(g.token, h.given.token)
	h.asked++
	h.failed, h.log = preparationFailure{}, ""
	h.step = "The preparation is about to start."
	h.interruptLocked()
	h.wakeLocked()
}

func (h *hosted) interruptLocked() {
	if h.attempt != nil {
		h.attempt()
	}
}

func (h *hosted) wakeLocked() {
	select {
	case h.kick <- struct{}{}:
	default:
	}
}

func (h *hosted) say(step string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.step = step
}

// failure counts failures in a row, which space out the next tries.
func (h *hosted) failure(reason string) preparationFailure {
	return preparationFailure{key: h.saved.Environment.Revision(), reason: reason, at: h.now(), count: h.failed.count + 1}
}

func (h *hosted) fail(reason, log string) {
	h.mu.Lock()
	known := h.failed.reason == reason
	h.failed, h.log = h.failure(reason), log
	failed := h.failed
	h.mu.Unlock()
	if !known {
		slog.Error("an environment is not ready", "environment", h.id, "error", reason)
	}
	// The tools give the reason for a refused command.
	if h.store != nil && h.store.image == noImage {
		g := h.store.guests
		g.mu.Lock()
		g.making, g.failed = time.Time{}, failed
		g.mu.Unlock()
	}
}

func (h *hosted) now() time.Time { return time.Now().UTC() }

// run brings the environment to what was asked for, until it ends. It looks
// after each change and each fetch, and once a minute.
func (h *hosted) run() {
	if h.store != nil {
		h.reach()
		h.store.guests.adopt(h.ctx)
	}
	if h.resumed && onHost(h.want()) {
		// Docker may not have answered when the environment turned to the machine.
		h.clearDocker(h.ctx)
	}
	for h.ctx.Err() == nil {
		h.attend()
		var fetched <-chan struct{}
		if h.store != nil {
			fetched = h.store.guests.soon
		}
		select {
		case <-h.ctx.Done():
		case <-h.kick:
		case <-fetched:
		case <-time.After(h.agent.every):
		}
	}
}

// reach waits until the environment's runtime answers, and says what it waits
// for.
func (h *hosted) reach() {
	for {
		why := h.outOfReach(h.ctx)
		if why == "" || h.ctx.Err() != nil {
			return
		}
		h.mu.Lock()
		h.outage = true
		h.mu.Unlock()
		h.fail(why, "")
		select {
		case <-h.ctx.Done():
		case <-h.kick:
		case <-time.After(h.agent.every):
		}
	}
}

// attend makes one attempt. Only run calls it, so nothing else exchanges the
// store meanwhile and it can look at it without the gate.
func (h *hosted) attend() {
	ctx, cancel := context.WithCancel(h.ctx)
	defer cancel()
	h.mu.Lock()
	saved, asked, renew := h.saved, h.asked, h.asked != h.done
	if !slices.Equal(h.given.names(), saved.Variables) {
		// They come with the server's next request, and the setup needs them.
		asked, renew = h.done, false
	}
	waits := !renew && h.failed.reason != "" && !h.outage && h.now().Before(h.failed.retryAt())
	if !waits {
		h.attempt = cancel
	}
	h.mu.Unlock()
	h.reword(saved.Environment)
	if waits && !h.readable(ctx) {
		return
	}
	reason, log, why := "", "", ""
	if err := h.saveAgain(); err != nil {
		reason = err.Error()
	} else {
		reason, log = h.bring(ctx, saved, renew)
	}
	if reason != "" && ctx.Err() == nil {
		why = h.outOfReach(ctx)
	}
	h.mu.Lock()
	h.attempt = nil
	stopped := ctx.Err() != nil
	// Docker may work again at any moment. What was asked for by hand waits
	// for that.
	h.outage = why != "" && !stopped
	if !stopped && !h.outage {
		h.done = asked
	}
	if reason == "" && !stopped {
		h.failed, h.log = preparationFailure{}, ""
	}
	h.mu.Unlock()
	if reason == "" || stopped {
		return
	}
	h.fail(cmp.Or(why, reason), log)
}

// readable tells whether a repository that could not be read is there now, as
// a conversation fetched it with a credential of its own.
func (h *hosted) readable(ctx context.Context) bool {
	h.mu.Lock()
	unread := strings.HasPrefix(h.failed.reason, unreadRepository)
	h.mu.Unlock()
	return unread && h.store != nil && h.sourceFault(ctx) == ""
}

// sourceFault says what is wrong with the base branch as it was fetched last.
func (h *hosted) sourceFault(ctx context.Context) string {
	s := h.store
	base, err := s.resolveMirrorBaseSHA(ctx)
	if err != nil {
		return unreadRepository + "."
	}
	dir := s.config.editableDirectory()
	if dir == "" {
		return ""
	}
	kind, _ := gitCmd(ctx, nil, "--git-dir="+s.config.Worktree.Mirror, "cat-file", "-t", base+":"+dir).Output()
	if strings.TrimSpace(string(kind)) != "tree" && ctx.Err() == nil {
		return fmt.Sprintf("%s as asked: the branch %s of %s has no folder %s. Correct the directory or the branch.", unreadRepository, s.config.Base, s.config.Repository, dir)
	}
	return ""
}

// unread puts the reason why Git could not fetch into a sentence.
func (h *hosted) unread(err error) string {
	c := h.store.config
	what := fmt.Sprintf("%s: %s, branch %s. ", unreadRepository, c.Repository, c.Base)
	var failed fetchError
	if !errors.As(err, &failed) {
		return what + h.reason(err)
	}
	said := strings.ToLower(failed.said)
	has := func(words ...string) bool {
		return slices.ContainsFunc(words, func(word string) bool { return strings.Contains(said, word) })
	}
	switch {
	case has("no space left on device"):
		return h.reason(errDisk)
	case has("couldn't find remote ref"):
		return what + "It has no such branch."
	case has("not found", "authentication failed", "could not read username", "error: 401", "error: 403"):
		return what + "GitHub does not show it to the agent. If it is private, choose the GitHub account or the token that may read it. Otherwise check its name."
	case has("could not resolve", "failed to connect", "couldn't connect", "timed out", "network is unreachable", "connection re", "ssl", "gnutls"):
		return what + "This machine cannot reach GitHub: " + failed.short() + "."
	case failed.said == "":
		return what + "It took too long, or Git could not run."
	}
	return what + "Git said: " + failed.short() + "."
}

const unreadRepository = "The repository cannot be read"

// bring makes the environment what saved says, as far as it is not yet. It
// answers with the reason if it cannot, and with the output that shows it. The
// setup command's own failures stay with the store.
func (h *hosted) bring(ctx context.Context, saved savedEnvironment, renew bool) (reason, log string) {
	if h.store != nil && h.store.image == noImage {
		g := h.store.guests
		g.mu.Lock()
		g.making, g.failed = h.now(), preparationFailure{}
		g.mu.Unlock()
	}
	if inCluster(saved.Environment) {
		if why := h.agent.clusterFault(ctx, saved.Environment); why != "" {
			return why, ""
		}
	}
	of, there := h.agent.images.key(saved.Environment), saved.Image == hostImage
	if !onHost(saved.Environment) {
		there = !renew && h.agent.images.has(ctx, saved.Image)
	}
	if saved.ImageOf != of || !there {
		var err error
		stale := false
		take := func(image string) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if work(h.saved.Environment) != work(saved.Environment) {
				stale = true // Another change came meanwhile, and stopped this attempt.
				return
			}
			h.saved.Image, h.saved.ImageOf = image, of
			saved.Image, saved.ImageOf = image, of
			err = h.saveLocked()
		}
		if onHost(saved.Environment) {
			take(hostImage)
		} else {
			if h.store != nil && h.store.guests.short(floorOf(string(saved.Environment.Runtime))) {
				return h.reason(errDisk), ""
			}
			if state := dockerState(ctx, h.agent.docker); !state.Available {
				return state.Detail, ""
			}
			if inCluster(saved.Environment) {
				if why := registryFault(ctx, h.agent.clusterFor(ctx, saved.Environment).Registry); why != "" {
					return why, ""
				}
			}
			said, lerr := h.agent.images.load(ctx, saved.Environment, h.say, take)
			if h.agent.images.untidy.Load() {
				h.agent.tidyImages(h.agent.ctx)
			}
			if lerr != nil {
				return h.reason(lerr), said
			}
		}
		if stale {
			return "", ""
		}
		if err != nil {
			return err.Error(), ""
		}
	}
	h.mu.Lock()
	served, before := h.store != nil && h.served == saved.settings(), h.inUse
	h.mu.Unlock()
	if !served || h.size != h.sizeOf(ctx, saved.Environment) {
		if err := h.exchange(ctx, saved); err != nil {
			return h.reason(err), ""
		}
		if imageID.MatchString(before) && before != saved.Image {
			h.agent.tidyImages(h.agent.ctx)
		}
	}
	if inCluster(saved.Environment) {
		if err := h.agent.enterSpace(ctx, saved.Environment); err != nil {
			return h.reason(err), ""
		}
	}
	return h.prepare(ctx, renew), ""
}

// prepare fetches the base branch and prepares an image from it if that is due.
func (h *hosted) prepare(ctx context.Context, renew bool) string {
	s, g := h.store, h.store.guests
	h.mu.Lock()
	token := h.given.token
	h.given.token = ""
	h.mu.Unlock()
	_, err := s.resolveMirrorBaseSHA(ctx)
	if renew || err != nil || token != "" || h.now().Sub(h.fetched) >= time.Hour {
		h.say("Reading " + s.config.Repository + " from GitHub.")
		fetch := ctx
		if token != "" {
			fetch = context.WithValue(ctx, checkoutTokenKey{}, token)
		}
		h.fetched = h.now()
		_, ferr := s.liveBase(fetch)
		if ctx.Err() != nil {
			h.mu.Lock()
			h.given.token = cmp.Or(h.given.token, token)
			h.mu.Unlock()
			return ""
		}
		// What an earlier fetch brought serves as well.
		if ferr != nil {
			if _, err := s.resolveMirrorBaseSHA(ctx); err != nil {
				slog.Warn("a repository cannot be read", "environment", h.id, "error", ferr)
				return h.unread(ferr)
			}
		}
	}
	if fault := h.sourceFault(ctx); fault != "" {
		return fault
	}
	h.mu.Lock()
	variables, fresh := h.given.variables, h.fresh
	missing := !slices.Equal(h.given.names(), h.saved.Variables)
	h.fresh = fresh && missing
	h.mu.Unlock()
	if missing {
		h.say("Waiting for the server to send the environment's variables again.")
		_ = g.load(ctx)
		return ""
	}
	h.say("Preparing the environment.")
	g.mu.Lock()
	g.renew = renew
	if fresh {
		g.failed = preparationFailure{}
	}
	g.mu.Unlock()
	err = g.update(withVariables(ctx, newVariables(variables)), false)
	g.mu.Lock()
	g.renew = false
	recorded := err != nil && g.failed.reason == err.Error()
	if recorded && errors.Is(err, errSandbox) {
		// Not the setup's fault, so nothing speaks for a long wait.
		g.failed, recorded = preparationFailure{}, false
	}
	g.mu.Unlock()
	if err != nil && !recorded && ctx.Err() == nil {
		return h.reason(err)
	}
	return ""
}

// reason puts an error into words for the owner.
func (h *hosted) reason(err error) string {
	text := err.Error()
	switch text {
	case errDisk.Error():
		return fmt.Sprintf("The machine's disk is nearly full. A preparation needs %d GiB of free space.", floorOf(string(h.want().Runtime))>>30)
	case errSandbox.Error():
		switch h.want().Runtime {
		case machine.RuntimeHost:
			return "The agent could not prepare the checkout. Its messages are in its log on the machine."
		case machine.RuntimeAgentSubstrate:
			return "Docker or Agent Substrate could not do its part. Its messages are in the agent's log on the machine."
		}
		return "Docker could not do its part. Its messages are in the agent's log on the machine."
	case context.DeadlineExceeded.Error():
		return "The preparation took too long and was stopped."
	}
	if rest, ok := strings.CutPrefix(text, "the prepare command"); ok {
		// Its output is the log.
		text, _, _ = strings.Cut("The setup command"+rest, ": ")
	}
	return strings.ToUpper(text[:1]) + strings.TrimRight(text[1:], ".") + "."
}

// setupFailure is why the store could not prepare an image, with the output
// that shows it.
func (h *hosted) setupFailure(reason, said string) (detail, log string) {
	if strings.HasPrefix(reason, "the packages could not be installed") {
		reason, said, _ = strings.Cut(reason, ": ")
	}
	return h.reason(errors.New(reason)), said
}

// project is the environment as the worker knows a catalog's.
func (h *hosted) project(ctx context.Context, saved savedEnvironment) project {
	e := saved.Environment
	cpus, memory := h.agent.limits(ctx, e)
	checkout := checkoutOf(saved.ID, e)
	directory := agentgithub.NormalizeEditableScope(e.Directory)
	check := e.Check
	if strings.TrimSpace(check) == "" {
		check = noCheck
	}
	worktree := &worktreeConfig{
		Prepare: setupOf(e), Runtime: string(e.Runtime), Mirror: filepath.Join(h.dir, "mirror.git"), FetchBeforeOpen: true,
		RemoteURL: h.agent.remote(e.Repository), BrokerPublish: true, CommandNetwork: e.Network, Bridge: h.agent.network.name,
		CPUs: cpus, Memory: memory, PIDsLimit: hostedPIDs, BackgroundSeconds: maxWorktreeBackgroundSeconds,
	}
	if inCluster(e) {
		worktree.Cluster = h.agent.clusterFor(ctx, e)
	}
	return project{
		Profile:  &repositoryProfile{Base: e.Base, Scope: cmp.Or(directory, "."), Instructions: e.Instructions, Setup: e.Guidance, Check: check},
		identity: checkout, binding: checkout, checkedWith: checkedWith(e, saved.Image), threadIdle: true, draftLifetime: hostedDraftHours * time.Hour, allowCheckoutToken: true,
		Directory: h.tasks(), Repository: e.Repository, Base: e.Base, SourceDirectory: cmp.Or(directory, "."),
		Check: check, AllowExec: true, AllowPullRequests: true,
		Worktree: worktree,
	}
}

func (h *hosted) tasks() string { return filepath.Join(h.dir, tasksFolder) }

// sizeOf names what the machine adds to an environment: the processors and the
// memory of one command, and the registry that the agent found.
func (h *hosted) sizeOf(ctx context.Context, e machine.Environment) string {
	cpus, memory := h.agent.limits(ctx, e)
	if inCluster(e) {
		return cpus + " " + memory + " " + h.agent.clusterFor(ctx, e).Registry
	}
	return cpus + " " + memory
}

// reword gives the store the words for the agent that writes the code. Nothing
// that runs or is prepared depends on them.
func (h *hosted) reword(e machine.Environment) {
	if h.store == nil {
		return
	}
	p := h.store.config.Profile
	if p.Instructions == e.Instructions && p.Setup == e.Guidance {
		return
	}
	h.changing.Store(true)
	defer h.changing.Store(false)
	for !h.gate.TryLock() {
		select {
		case <-h.ctx.Done():
			return
		case <-time.After(10 * time.Millisecond):
		}
	}
	defer h.gate.Unlock()
	p.Instructions, p.Setup = e.Instructions, e.Guidance
}

// exchange puts a store with the saved settings in the place of the one there
// is, once no command uses that.
func (h *hosted) exchange(ctx context.Context, saved savedEnvironment) error {
	image := saved.Image
	if onHost(saved.Environment) {
		image = hostImage
	} else if !imageID.MatchString(image) {
		image = noImage // There is none yet, or it was the machine until now.
	}
	size := h.sizeOf(ctx, saved.Environment)
	next, err := configuredStore(h.project(ctx, saved), image)
	if err != nil {
		return err
	}
	next.guests.turns = h.agent.preparing
	if h.agent.tune != nil {
		h.agent.tune(next)
	}
	h.changing.Store(true)
	defer h.changing.Store(false)
	for !h.quiet() {
		if h.store != nil && !h.store.idle() {
			h.say("The new settings apply when the running command ends.")
		}
		select {
		case <-ctx.Done():
			_ = next.disk.Close()
			return ctx.Err()
		case <-time.After(min(100*time.Millisecond, h.agent.every)):
		}
	}
	defer h.gate.Unlock()
	replaces := h.store != nil
	if replaces {
		h.store.settle()
		if before := h.store.config.Worktree; before.elsewhere(next.config.Worktree) {
			// What the other place kept is of no use any more.
			defer h.agent.leaveSpace(ctx, before.Cluster)
			if err := clearRooms(ctx, h.store.guests.rooms); err != nil {
				slog.Error("cannot remove what an environment had before", "environment", h.id, "error", err)
			}
			h.store.settle()
		}
		_ = h.store.disk.Close()
	}
	h.size = size
	h.store, h.tools = next, toolHandler(h.agent.bearer, next.tools(), next)
	h.mu.Lock()
	h.served, h.inUse = saved.settings(), image
	h.mu.Unlock()
	if _, err := next.sweep(); err != nil {
		slog.Error("cannot read an environment's drafts", "environment", h.id, "error", err)
	}
	if replaces {
		next.guests.adopt(ctx)
	}
	return nil
}

// elsewhere tells whether what one of the two keeps is out of the other's
// sight.
func (c *worktreeConfig) elsewhere(next *worktreeConfig) bool {
	if c.Runtime != next.Runtime {
		return true
	}
	return c.Cluster != nil && (c.Cluster.Context != next.Cluster.Context || c.Cluster.Space != next.Cluster.Space)
}

// quiet takes the gate's write lock if nothing uses the store.
func (h *hosted) quiet() bool {
	if !h.gate.TryLock() {
		return false
	}
	if h.store == nil || h.store.idle() {
		return true
	}
	h.gate.Unlock()
	return false
}

func (s *workspaceStore) idle() bool { return s.commands() == 0 }

// commands counts the runs and the calls that are on their way.
func (s *workspaceStore) commands() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending != nil {
		return len(s.inFlight) + 1
	}
	return len(s.inFlight)
}

// commands is none while the store is exchanged, which waits for them.
func (h *hosted) commands() int {
	if !h.gate.TryRLock() {
		return 0
	}
	defer h.gate.RUnlock()
	if h.store == nil {
		return 0
	}
	return h.store.commands()
}

// tend ends drafts at their time and removes what none needs.
func (h *hosted) tend() {
	tick := time.NewTicker(h.agent.every)
	defer tick.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-tick.C:
			if !h.changing.Load() && h.gate.TryRLock() {
				if h.store != nil {
					h.store.tend(h.ctx)
				}
				h.gate.RUnlock()
			}
		}
	}
}

// end stops everything that runs and keeps the drafts.
func (h *hosted) end() {
	h.stop()
	h.work.Wait()
	h.gate.Lock()
	defer h.gate.Unlock()
	if h.store == nil {
		return
	}
	h.store.interrupt()
	h.store.settle()
	_ = h.store.disk.Close()
	h.store = nil
}

// settle ends the work on files that goes on in the background where the
// machine is the sandbox, and waits for actors that come to rest.
func (s *workspaceStore) settle() {
	if a, ok := s.guests.rooms.(*actorRooms); ok {
		a.settle(settlePatience)
		return
	}
	h, ok := s.guests.rooms.(*hostRooms)
	if !ok {
		return
	}
	h.mu.Lock()
	for _, c := range h.copies {
		c.stop()
	}
	h.mu.Unlock()
	h.behind.Wait()
}

// interrupt ends a background run and waits for its end.
func (s *workspaceStore) interrupt() {
	s.mu.Lock()
	job := s.pending
	s.mu.Unlock()
	if job != nil {
		job.cancel()
		<-job.done
	}
}

// remove ends the drafts and removes everything of the environment. After an
// error it answers no more calls, and a second try goes on. With onlyEmpty it
// does nothing if there are drafts, and says how many.
func (h *hosted) remove(ctx context.Context, onlyEmpty bool) (drafts int, err error) {
	if onlyEmpty {
		h.changing.Store(true)
		defer h.changing.Store(false)
		until := time.Now().Add(10 * time.Second)
		for !h.quiet() {
			if time.Now().After(until) {
				return 0, errEnvironmentBusy
			}
			time.Sleep(50 * time.Millisecond)
		}
		if drafts, err = openDrafts(h.tasks(), h.now()); err != nil || drafts > 0 {
			h.gate.Unlock()
			return drafts, err
		}
	}
	h.mu.Lock()
	h.gone, h.step, h.failed = true, "The environment is being removed.", preparationFailure{}
	h.mu.Unlock()
	h.stop()
	if onlyEmpty {
		// Neither goroutine waits for the gate.
		h.work.Wait()
	} else {
		h.work.Wait()
		h.gate.Lock()
	}
	defer h.gate.Unlock()
	if h.store != nil {
		h.store.interrupt()
	}
	if err := h.clear(ctx); err != nil {
		reason := h.reason(err)
		if why := h.outOfReach(ctx); why != "" {
			reason = why
		}
		h.fail("The environment could not be removed. "+reason, "")
		return 0, errors.New("the environment could not be removed. " + reason)
	}
	if h.store != nil {
		h.store.settle()
		_ = h.store.disk.Close()
		h.store = nil
	}
	// The next start removes a folder without its file, but only one that has
	// no drafts either. So they go first.
	err = os.RemoveAll(h.tasks())
	if err == nil {
		err = os.RemoveAll(filepath.Join(h.dir, environmentFile))
	}
	if err = errors.Join(err, os.RemoveAll(h.dir)); err != nil {
		slog.Error("cannot remove an environment's files", "environment", h.id, "error", err)
		return 0, errors.New("the environment's files could not be removed from the machine")
	}
	return 0, nil
}

// openDrafts counts the drafts in a folder, also when no store could be opened
// for them. One that cannot be read counts, as nobody knows what it holds.
func openDrafts(dir string, now time.Time) (int, error) {
	tasks := os.DirFS(dir)
	entries, err := fs.ReadDir(tasks, ".")
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		slog.Error("cannot read an environment's drafts", "error", err)
		return 0, errDraftsUnread
	}
	n := 0
	for _, entry := range entries {
		scope, ok := strings.CutSuffix(entry.Name(), ".task")
		if !ok || !scopePattern.MatchString(scope) {
			continue
		}
		raw, err := fs.ReadFile(tasks, entry.Name())
		if errors.Is(err, os.ErrNotExist) {
			continue // It was closed a moment ago.
		}
		var c checkpoint
		if err == nil && json.Unmarshal(raw, &c) == nil && !c.ExpiresAt.IsZero() && !now.Before(c.ExpiresAt) {
			continue
		}
		n++
	}
	return n, nil
}

// clear removes the environment's containers, actors and images. Without Docker
// there are none.
func (h *hosted) clear(ctx context.Context) error {
	want, had := h.want(), ""
	if h.store != nil {
		had = h.store.config.Worktree.Runtime
	}
	switch {
	case had == runtimeHost || had == runtimeActor:
		if err := clearRooms(ctx, h.store.guests.rooms); err != nil {
			return err
		}
		h.agent.leaveSpace(ctx, h.store.config.Worktree.Cluster)
	case h.store == nil && inCluster(want):
		c := h.agent.clusterFor(ctx, want)
		if err := clearRooms(ctx, newActorRooms(guestsID(h.tasks()), &worktreeConfig{Cluster: c})); err != nil {
			return err
		}
		h.agent.leaveSpace(ctx, c)
	}
	if onHost(want) {
		h.clearDocker(ctx)
		return nil
	}
	if state := dockerState(ctx, h.agent.docker); state.Detail == noDocker {
		return nil
	} else if !state.Available {
		return errors.New(state.Detail)
	}
	return clearRooms(ctx, h.dockerRooms())
}

// dockerRooms are the environment's containers and images, without a store.
func (h *hosted) dockerRooms() rooms {
	return &dockerRooms{docker: h.agent.docker, id: guestsID(h.tasks()), config: &worktreeConfig{}}
}

// clearDocker removes what Docker keeps of an environment that runs on the
// machine itself now.
func (h *hosted) clearDocker(ctx context.Context) {
	if !dockerState(ctx, h.agent.docker).Available {
		return
	}
	if err := clearRooms(ctx, h.dockerRooms()); err != nil {
		slog.Warn("cannot remove what an environment has in Docker", "environment", h.id, "error", err)
	}
}

func clearRooms(ctx context.Context, r rooms) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	all, err := r.list(ctx)
	if err != nil {
		return err
	}
	for _, c := range all {
		r.remove(ctx, c.name)
	}
	images, err := r.images(ctx)
	if err != nil {
		return err
	}
	for _, image := range images {
		r.removeImage(ctx, image.id)
	}
	if images, err = r.images(ctx); err == nil && len(images) != 0 {
		err = errSandbox
	}
	return err
}

// status is what the server reads. An environment is ready when commands have
// a preparation with the present settings to run in, also while a newer one is
// made.
func (h *hosted) status(ctx context.Context) machine.Status {
	h.mu.Lock()
	step, failed, log, gone, outage, environment := h.step, h.failed, h.log, h.gone, h.outage, h.saved.Environment
	if drafts, err := openDrafts(h.tasks(), h.now()); err == nil {
		h.drafts = drafts
	}
	st := machine.Status{ID: h.id, Revision: h.saved.Environment.Revision(), State: machine.StatePreparing, Detail: step, Drafts: h.drafts}
	current := h.served == h.saved.settings() && h.saved.Image != "" && h.asked == h.done
	h.mu.Unlock()
	if failed.reason != "" {
		st.State, st.Detail, st.Log = machine.StateFailed, failed.reason, log
		if !gone && !outage {
			st.Detail += " The agent tries again after " + failed.retryAt().Format("15:04 MST") + "."
		}
	}
	// The gate is closed only while the store is exchanged or removed.
	if gone || !h.gate.TryRLock() {
		return st
	}
	defer h.gate.RUnlock()
	if h.store == nil {
		return st
	}
	s, g := h.store, h.store.guests
	head, err := s.resolveMirrorBaseSHA(ctx)
	if err != nil {
		return st
	}
	image, stale, err := g.imageFor(ctx, head)
	if err == nil {
		st.Commit, st.PreparedAt = image.commit, &image.at
	}
	fits := err == nil && stale == ""
	g.mu.Lock()
	making, waits, setup, said := g.making, g.waits, g.failed, g.said
	g.mu.Unlock()
	if st.State == machine.StateFailed {
		return st
	}
	if !making.IsZero() && s.image != noImage && strings.TrimSpace(environment.Setup) != "" {
		st.Detail = fmt.Sprintf("The setup has been running since %s. It may take %d minutes.", making.Format("15:04 MST"), int(g.profile().limit().Minutes()))
	}
	if waits {
		st.Detail = "Waiting for another environment's preparation."
	}
	switch {
	case !current:
	case fits:
		st.State, st.Log = machine.StateReady, said
		switch {
		case !making.IsZero():
			st.Detail = "A newer preparation is being made."
		case waits:
			st.Detail = "A newer preparation waits for the one of another environment."
		case setup.reason != "":
			st.Detail, st.Log = h.setupFailure(setup.reason, said)
			st.Detail = "The last preparation failed, and the one before it is in use. " + st.Detail
		default:
			st.Detail = ""
		}
	case making.IsZero() && !waits && setup.reason != "":
		st.State = machine.StateFailed
		st.Detail, st.Log = h.setupFailure(setup.reason, said)
		st.Detail += " The agent tries again after " + setup.retryAt().Format("15:04 MST") + "."
	}
	return st
}
