package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/machine"
)

const (
	actorCLI = "kubectl-ate"

	goldenLimit = 15 * time.Minute // for the cluster to load an image and start it once
	roomLimit   = 2 * time.Minute  // for an actor to start or to rest
	roomLost    = time.Minute      // without an answer, after which a command counts as lost
	actorSpace  = 63               // the longest name of an actor
)

var (
	registryPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,252}[a-z0-9])?(:[0-9]{1,5})?(/[a-z0-9]+([._-][a-z0-9]+)*){0,8}$`)
	versionPattern  = regexp.MustCompile(`\bv[0-9]+\.[0-9][0-9A-Za-z.+-]*`)
	labelPattern    = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9_./-]{0,251}[A-Za-z0-9])?$`)
)

// actorCluster is the Agent Substrate installation whose actors run commands.
type actorCluster struct {
	// CLI is Agent Substrate's command line tool, the one in PATH unless set,
	// and TokenFile who it is in the cluster.
	CLI       string `json:"cli,omitempty"`
	TokenFile string `json:"apiTokenFile,omitempty"`
	Context   string `json:"context,omitempty"`
	Space     string `json:"atespace"`
	// Registry is where this machine puts images and the cluster gets them
	// from, under the same name.
	Registry string `json:"registry"`
	// Workers picks the worker pools by their labels, as name=value pairs with
	// commas between them. Every pool can be used unless it is set.
	Workers string `json:"workers,omitempty"`
}

func (c *actorCluster) validate() error {
	switch {
	case c == nil || !dnsLabel.MatchString(c.Space):
		return errors.New("Agent Substrate needs the atespace that actors are created in") //nolint:staticcheck // ST1005: a name.
	case !registryPattern.MatchString(c.Registry) || !namesRegistry(c.Registry):
		return errors.New("Agent Substrate needs a registry for images, such as registry.example.com/sandboxes") //nolint:staticcheck // ST1005: a name.
	case c.CLI != "" && !filepath.IsAbs(c.CLI) || c.TokenFile != "" && !filepath.IsAbs(c.TokenFile) || len(c.Context) > 256 || strings.HasPrefix(c.Context, "-"):
		return errors.New("the tool and the token file of Agent Substrate need absolute paths, and its context a name")
	}
	_, err := c.selector()
	return err
}

// namesRegistry tells whether Docker takes the name for one of a registry. It
// puts docker.io before any other, and that has no names of this form.
func namesRegistry(name string) bool {
	host, _, _ := strings.Cut(name, "/")
	return (host == "localhost" || strings.ContainsAny(host, ".:")) && host != "docker.io" && !strings.HasSuffix(host, ".docker.io")
}

func (c *actorCluster) selector() (map[string]string, error) {
	if strings.TrimSpace(c.Workers) == "" {
		return nil, nil
	}
	labels := map[string]string{}
	for pair := range strings.SplitSeq(c.Workers, ",") {
		name, value, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if !ok || !labelPattern.MatchString(name) || !labelPattern.MatchString(value) {
			return nil, errors.New("workers takes labels of worker pools, such as workload=sandbox")
		}
		labels[name] = value
	}
	return labels, nil
}

// command makes one call of the tool, with nothing of the worker's own
// environment but what it needs to find the cluster.
func (c *actorCluster) command(ctx context.Context, args ...string) *exec.Cmd {
	var global []string
	if c.Context != "" {
		global = append(global, "--context="+c.Context)
	}
	if c.TokenFile != "" {
		global = append(global, "--token-file="+c.TokenFile)
	}
	cmd := exec.CommandContext(ctx, cmp.Or(c.CLI, actorCLI), append(global, args...)...) //nolint:gosec // G204: the configured tool, and arguments without a shell.
	cmd.Env = []string{"LANG=C"}
	for _, key := range []string{"HOME", "PATH", "KUBECONFIG", "TMPDIR"} {
		if value := os.Getenv(key); value != "" {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.WaitDelay = time.Second
	return cmd
}

// ateCLI runs the tool and answers with what it printed. Its error is the last
// line of what it complained about.
type ateCLI func(ctx context.Context, stdin io.Reader, args ...string) ([]byte, error)

func (c *actorCluster) call(ctx context.Context, stdin io.Reader, args ...string) ([]byte, error) {
	var out bytes.Buffer
	var said excerpt
	cmd := c.command(ctx, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, &out, &said
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, context.Cause(ctx)
		}
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		return nil, errors.New(cmp.Or(lastSaid(said.last(2<<10)), err.Error()))
	}
	return out.Bytes(), nil
}

func lastSaid(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimPrefix(strings.TrimSpace(lines[len(lines)-1]), "Error: ")
}

// actorRooms are actors of Agent Substrate, which rest between commands. An
// image is an actor template made from what a preparation left in a Docker
// container on this machine, so a preparation runs as with Docker. Agent
// Substrate keeps an actor's files when it rests, and none of its processes.
type actorRooms struct {
	made    *dockerRooms // for preparations
	id      string
	config  *worktreeConfig
	ate     ateCLI
	tunnel  func(ctx context.Context, name string) (*actorTunnel, error)
	program func() (string, error) // this program, for Linux
	dial    func(ctx context.Context, address string) (net.Conn, error)
	lost    time.Duration
	limit   time.Duration // for an actor to start or to rest

	behind sync.WaitGroup // actors that are brought to rest

	mu    sync.Mutex // guards the rest
	rooms map[string]*actorRoom
}

type actorRoom struct {
	scope, image string
	network      bool
	awake        bool
	late         bool          // it was to come to rest, and may still be awake
	broken       bool          // its actor ended, and cannot start again with its files
	resting      chan struct{} // closed when it rests, while it is brought to rest
	tunnel       *actorTunnel
}

func newActorRooms(id string, cfg *worktreeConfig) *actorRooms {
	return &actorRooms{
		made: &dockerRooms{docker: runDocker, id: id, config: cfg}, id: id, config: cfg, ate: cfg.Cluster.call, tunnel: cfg.Cluster.open,
		program: guestBinary, dial: dialPublic, lost: roomLost, limit: roomLimit, rooms: map[string]*actorRoom{},
	}
}

// guestBinary is this program, which is also the guest.
func guestBinary() (string, error) {
	if runtime.GOOS != "linux" {
		return "", errors.New("sandboxes for Agent Substrate can be prepared only on Linux")
	}
	return os.Executable()
}

func (a *actorRooms) prefix() string { return "substrate-" + a.id + "-" }

// repository is where the registry has this environment's images.
func (a *actorRooms) repository() string { return a.config.Cluster.Registry + "/substrate-" + a.id }

func (a *actorRooms) prepares(name string) bool { return name == a.prefix()+prepareScope }

func (a *actorRooms) space() string { return "--atespace=" + a.config.Cluster.Space }

// know answers with a room once nothing brings it to rest any more, or with
// nil if this worker did not make it.
func (a *actorRooms) know(ctx context.Context, name string) *actorRoom {
	for {
		a.mu.Lock()
		r := a.rooms[name]
		var resting chan struct{}
		if r != nil {
			resting = r.resting
		}
		a.mu.Unlock()
		if resting == nil {
			return r
		}
		select {
		case <-resting:
		case <-ctx.Done():
			return nil
		}
	}
}

func (a *actorRooms) create(ctx context.Context, r roomRequest) error {
	if r.scope == prepareScope {
		return a.made.create(ctx, r)
	}
	if len(r.name) > actorSpace {
		return errSandbox
	}
	failed := func(step string, err error) error {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		slog.Error("a sandbox actor failed", "actor", r.name, "step", step, "error", err)
		return errSandbox
	}
	if _, err := a.ate(ctx, nil, "create", "actor", r.name, "--template="+r.image, a.space()); err != nil {
		return failed("create", err)
	}
	a.mu.Lock()
	a.rooms[r.name] = &actorRoom{scope: r.scope, image: r.image, network: r.network}
	a.mu.Unlock()
	return a.wake(ctx, r.name)
}

var (
	errNoRoom = errors.New("no worker of the cluster has room for one more actor. Try again when another command has ended")
	errAsleep = errors.New("Agent Substrate did not start the sandbox. Its files are kept, so try again in a minute") //nolint:staticcheck // ST1005: a name.
)

// The states of an actor that matter here.
const (
	stateRest  = "ACTOR_STATE_SUSPENDED"
	stateCrash = "ACTOR_STATE_CRASHED"
)

// wake starts an actor that rests. Other work can hold the workers for a
// moment.
func (a *actorRooms) wake(ctx context.Context, name string) error {
	limited, cancel := context.WithTimeout(ctx, a.limit)
	defer cancel()
	a.mu.Lock()
	if r := a.rooms[name]; r != nil {
		// A call that fails or is cut off may have started it.
		r.awake = true
	}
	a.mu.Unlock()
	for {
		_, err := a.ate(limited, nil, "resume", "actor", name, a.space())
		full := err != nil && strings.Contains(err.Error(), "no worker has room")
		switch {
		case err == nil:
			return nil
		case ctx.Err() != nil:
			return context.Cause(ctx)
		case !full:
			slog.Error("a sandbox actor does not start", "actor", name, "error", err)
			return errAsleep
		}
		select {
		case <-limited.Done():
			return cmp.Or(context.Cause(ctx), errNoRoom)
		case <-time.After(2 * time.Second):
		}
	}
}

// state is what the cluster calls an actor's state, and whether it has the
// actor. Both are empty if the cluster does not answer.
func (a *actorRooms) state(ctx context.Context, name string) (state string, gone bool) {
	var found actorRecord
	if err := a.read(ctx, &found, "get", "actor", name, a.space()); err != nil {
		return "", notFound(err)
	}
	return found.Status.State, false
}

// resume keeps an actor that does not start now, as it holds what the draft
// built.
func (a *actorRooms) resume(ctx context.Context, name, image string) (bool, error) {
	if a.prepares(name) {
		return a.made.resume(ctx, name, image)
	}
	look := func() (usable, rests bool) {
		r := a.know(ctx, name)
		if r == nil {
			return false, false
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		return r.image == image && !r.broken, !r.awake && r.resting == nil
	}
	// A call that ends here says nothing about the actor.
	if usable, _ := look(); !usable {
		return false, context.Cause(ctx)
	}
	a.kill(ctx, name) // What an earlier command started must not go on.
	switch usable, rests := look(); {
	case !usable:
		return false, context.Cause(ctx)
	case !rests:
		return false, cmp.Or(context.Cause(ctx), errAsleep)
	}
	err := a.wake(ctx, name)
	if err == nil {
		return true, nil
	}
	if state, gone := a.state(ctx, name); gone || state == stateCrash {
		a.mu.Lock()
		if r := a.rooms[name]; r != nil {
			r.broken, r.awake = true, false
		}
		a.mu.Unlock()
		return false, nil
	}
	return false, err
}

// kill brings an actor to rest, which saves its files and ends its processes.
// Nobody waits for it but who needs the room next.
func (a *actorRooms) kill(ctx context.Context, name string) {
	if a.prepares(name) {
		a.made.kill(ctx, name)
		return
	}
	a.know(ctx, name)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.restLocked(ctx, name)
}

func (a *actorRooms) restLocked(ctx context.Context, name string) {
	r := a.rooms[name]
	if r == nil || !r.awake || r.resting != nil {
		return
	}
	done, tunnel := make(chan struct{}), r.tunnel
	r.awake, r.late, r.resting, r.tunnel = false, false, done, nil
	a.behind.Go(func() {
		tunnel.close()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), a.limit)
		defer cancel()
		rests, lost := a.rest(ctx, name)
		a.mu.Lock()
		defer a.mu.Unlock()
		if lost {
			r.broken = true
		} else if !rests {
			r.awake, r.late = true, true
		}
		r.resting = nil
		close(done)
	})
}

// restLate tries again with the actors that did not come to rest, as each keeps
// a worker from others.
func (a *actorRooms) restLate(ctx context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for name, r := range a.rooms {
		if r.late {
			a.restLocked(ctx, name)
		}
	}
}

// rest tells whether an actor came to rest, or else whether its files are lost.
// Only the cluster's answer says that. Neither is so if the time ran out.
func (a *actorRooms) rest(ctx context.Context, name string) (rests, lost bool) {
	for until := time.Now().Add(a.limit / 2); ; {
		_, err := a.ate(ctx, nil, "suspend", "actor", name, a.space())
		if err == nil {
			return true, false
		}
		asking, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		state, gone := a.state(asking, name)
		cancel()
		switch {
		case state == stateRest:
			return true, false
		case gone || state == stateCrash:
			return false, true
		case ctx.Err() != nil || time.Now().After(until):
			slog.Warn("a sandbox actor does not come to rest", "actor", name, "error", err)
			return false, false
		}
		// It may still be starting.
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

// settle waits for the actors that come to rest. One that is left awake would
// keep its worker until the next start of this program.
func (a *actorRooms) settle(limit time.Duration) {
	done := make(chan struct{})
	go func() {
		a.behind.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(limit):
	}
}

func (a *actorRooms) remove(ctx context.Context, name string) {
	if a.prepares(name) {
		a.made.remove(ctx, name)
		return
	}
	a.know(ctx, name)
	if ctx.Err() != nil {
		return
	}
	a.mu.Lock()
	r := a.rooms[name]
	delete(a.rooms, name)
	a.mu.Unlock()
	if r != nil {
		r.tunnel.close()
	}
	for tries := 0; ; tries++ {
		_, err := a.ate(ctx, nil, "delete", "actor", name, a.space())
		if err == nil || ctx.Err() != nil || notFound(err) {
			return
		}
		// One that still comes to rest goes a moment later.
		if tries == 20 || !strings.Contains(err.Error(), "another operation is in progress") {
			slog.Warn("cannot remove a sandbox actor", "actor", name, "error", err)
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

// notFound tells whether the cluster itself answered that it has no such thing.
// The tool uses the same words for a cluster that it cannot find.
func notFound(err error) bool { return strings.Contains(err.Error(), "code = NotFound") }

func (a *actorRooms) list(ctx context.Context) ([]room, error) {
	all, err := a.made.list(ctx)
	if err != nil {
		return nil, err
	}
	var found struct {
		Actors []actorRecord `json:"actors"`
	}
	if err := a.read(ctx, &found, "get", "actors", a.space()); err != nil {
		return nil, errSandbox
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, one := range found.Actors {
		if !strings.HasPrefix(one.Metadata.Name, a.prefix()) {
			continue
		}
		of := room{name: one.Metadata.Name, image: one.Template.Name}
		if r := a.rooms[of.name]; r != nil {
			of.scope = r.scope
			if r.broken {
				of.image = "" // So that no draft keeps it.
			}
		}
		all = append(all, of)
	}
	return all, nil
}

func (a *actorRooms) read(ctx context.Context, into any, args ...string) error {
	raw, err := a.ate(ctx, nil, append(args, "--output=json")...)
	if err == nil {
		err = json.Unmarshal(raw, into)
	}
	if err != nil && ctx.Err() == nil && !notFound(err) {
		slog.Error("cannot read from Agent Substrate", "error", err)
	}
	return err
}

func (a *actorRooms) folders() []string { return a.made.folders() }
func (a *actorRooms) exclusive() bool   { return false }

// away knows nothing: a command needs the cluster alone, whose calls have
// limits and words of their own.
func (a *actorRooms) away(context.Context) string { return "" }

// What follows are the parts of Agent Substrate's records that the worker
// reads or writes.
type actorMetadata struct {
	Space string `json:"atespace"`
	Name  string `json:"name"`
}

type actorRecord struct {
	Metadata actorMetadata `json:"metadata"`
	Template actorMetadata `json:"actorTemplate"`
	Status   struct {
		State string `json:"state"`
		Crash struct {
			Message string `json:"message"`
		} `json:"crash"`
	} `json:"status"`
}

type actorVariable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type actorContainer struct {
	Name   string          `json:"name"`
	Image  string          `json:"image"`
	Env    []actorVariable `json:"env"`
	Mounts []actorMount    `json:"volumeMounts"`
	Probe  struct {
		Get struct {
			Path string `json:"path"`
			Port int    `json:"port"`
		} `json:"httpGet"`
		Seconds int `json:"timeoutSeconds"`
	} `json:"wakeupProbe"`
}

type actorMount struct {
	Name string `json:"name"`
	Path string `json:"mountPath"`
}

type actorVolume struct {
	Name    string   `json:"name"`
	Durable struct{} `json:"durableDir"`
}

type actorLimits struct {
	CPU    int64 `json:"cpuMillicores,string"`
	Memory int64 `json:"memoryBytes,string"`
}

type actorTemplate struct {
	Metadata   actorMetadata    `json:"metadata"`
	Containers []actorContainer `json:"containers"`
	Volumes    []actorVolume    `json:"volumes"`
	Snapshot   struct {
		Fidelity string `json:"preferredFidelity"`
	} `json:"snapshotConfig"`
	Resources struct {
		Limits actorLimits `json:"limits"`
	} `json:"resources"`
	Workers *actorLabels         `json:"workerSelector,omitempty"`
	Status  *actorTemplateStatus `json:"status,omitempty"`
}

type actorLabels struct {
	Labels map[string]string `json:"matchLabels"`
}

type actorTemplateStatus struct {
	Golden struct {
		Tag   actorMetadata `json:"goldenTag"`
		Error string        `json:"errorMessage"`
	} `json:"goldenSnapshotStatus"`
}

// ready tells whether the template started once and can be used.
func (t *actorTemplate) ready() bool { return t.Status != nil && t.Status.Golden.Tag.Name != "" }

// image reads back what commit wrote into a template of this version.
func (t *actorTemplate) image() (preparedImage, bool) {
	if len(t.Containers) != 1 {
		return preparedImage{}, false
	}
	set := map[string]string{}
	for _, v := range t.Containers[0].Env {
		set[v.Name] = v.Value
	}
	at, err := time.Parse(time.RFC3339, set[guestAtVariable])
	if err != nil || !commitPattern.MatchString(set[guestCommitVariable]) || set[guestVersionVariable] != guestVersion {
		return preparedImage{}, false
	}
	return preparedImage{id: t.Metadata.Name, key: set[guestKeyVariable], commit: set[guestCommitVariable], at: at}, true
}

// templateFor describes a room. Its processes end when it rests, so nothing
// of a command's variables gets into a snapshot. The folder for temporary
// files would otherwise lie in the actor's memory.
func (a *actorRooms) templateFor(of preparedImage, name, image string) (*actorTemplate, error) {
	labels, err := a.config.Cluster.selector()
	if err != nil {
		return nil, err
	}
	cpus, memory, err := a.config.size()
	if err != nil {
		return nil, err
	}
	c := actorContainer{
		Name: "room", Image: image, Mounts: []actorMount{{Name: "tmp", Path: "/tmp"}},
		Env: []actorVariable{
			{guestVersionVariable, guestVersion},
			{guestKeyVariable, of.key},
			{guestCommitVariable, of.commit},
			{guestAtVariable, of.at.Format(time.RFC3339)},
		},
	}
	c.Probe.Get.Path, c.Probe.Get.Port, c.Probe.Seconds = "/wakeup", 80, 120
	t := &actorTemplate{Metadata: actorMetadata{Space: a.config.Cluster.Space, Name: name}, Containers: []actorContainer{c}, Volumes: []actorVolume{{Name: "tmp"}}}
	t.Snapshot.Fidelity = "SNAPSHOT_FIDELITY_ROOTFS"
	t.Resources.Limits = actorLimits{CPU: cpus, Memory: memory + guestReserve}
	if labels != nil {
		t.Workers = &actorLabels{Labels: labels}
	}
	return t, nil
}

// size is what a command gets, in thousandths of a processor and in bytes.
func (c *worktreeConfig) size() (cpus, memory int64, err error) {
	share, err := strconv.ParseFloat(c.cpus(), 64)
	if err != nil {
		return 0, 0, errors.New("invalid number of processors")
	}
	text := strings.ToLower(c.memory())
	n, err := strconv.ParseInt(strings.TrimRight(text, "mg"), 10, 32)
	if err != nil {
		return 0, 0, errors.New("invalid memory")
	}
	if strings.HasSuffix(text, "g") {
		n <<= 10
	}
	return int64(share * 1000), n << 20, nil
}

// commit makes an image of the preparation's container that starts the guest,
// hands it to the cluster's registry and registers a template of it. The
// template counts once its first actor has started.
func (a *actorRooms) commit(ctx context.Context, name string, of preparedImage) (_ string, err error) {
	defer stopReason(ctx, &err)
	stamp := of.at.UTC().Format("20060102150405")
	id, reference := a.prefix()+stamp, a.repository()+":"+stamp
	a.sweep(ctx)
	program, err := a.program()
	if err != nil {
		return "", err
	}
	docker := func(args ...string) error {
		var said excerpt
		if err := a.made.docker(ctx, nil, nil, &said, &said, args...); err != nil {
			slog.Error("a docker command failed", "command", args[0], "error", err, "output", said.last(1<<10))
			return errors.New(cmp.Or(lastSaid(said.last(1<<10)), err.Error()))
		}
		return nil
	}
	if err := a.copyProgram(ctx, program, name); err != nil {
		slog.Error("cannot copy the guest into the prepared container", "error", err)
		return "", errSandbox
	}
	// The registry has the image from here on, and this machine needs the space.
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		_ = a.made.docker(ctx, nil, nil, io.Discard, io.Discard, "image", "rm", reference)
	}()
	if err := docker(
		"commit", "--change=USER 65532:65532", "--change=WORKDIR /workspace",
		`--change=ENTRYPOINT ["`+guestProgram+`","`+guestArgument+`"]`, "--change=CMD []", name, reference,
	); err != nil {
		return "", errSandbox
	}
	// Processes of the setup hold memory that the first actor may need.
	a.made.remove(ctx, name)
	if err := docker("push", "--quiet", reference); err != nil {
		return "", fmt.Errorf("the prepared image cannot be put into the registry %s: %w", a.config.Cluster.Registry, err)
	}
	image, err := a.pushed(ctx, reference)
	if err != nil {
		return "", err
	}
	template, err := a.templateFor(of, id, image)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(template)
	if err != nil {
		return "", err
	}
	if _, err := a.ate(ctx, bytes.NewReader(raw), "create", "actor-template", "--filename=-"); err != nil {
		// The template may be there, and only the answer got lost.
		a.discard(context.WithoutCancel(ctx), id, image)
		return "", fmt.Errorf("Agent Substrate refuses the prepared sandbox: %w", err) //nolint:staticcheck // ST1005: a name.
	}
	if err := a.golden(ctx, id); err != nil {
		a.discard(context.WithoutCancel(ctx), id, image)
		return "", err
	}
	return id, nil
}

// copyProgram puts the guest into a container, where its user may run it. The
// agent's own program is for the agent's user alone.
func (a *actorRooms) copyProgram(ctx context.Context, program, name string) error {
	f, err := os.Open(program)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	archive, in := io.Pipe()
	defer archive.Close()
	go func() {
		to := tar.NewWriter(in)
		err := to.WriteHeader(&tar.Header{Name: strings.TrimPrefix(guestProgram, "/"), Mode: 0o755, Size: info.Size(), ModTime: info.ModTime()})
		if err == nil {
			_, err = io.Copy(to, f)
		}
		_ = in.CloseWithError(errors.Join(err, to.Close()))
	}()
	return a.made.docker(ctx, nil, archive, io.Discard, io.Discard, "cp", "--quiet", "-", name+":/")
}

// pushed is the image's name with its digest, as a template takes it.
func (a *actorRooms) pushed(ctx context.Context, reference string) (string, error) {
	var out bytes.Buffer
	var digests []string
	if a.made.docker(ctx, nil, nil, &out, io.Discard, "image", "inspect", "--format={{json .RepoDigests}}", reference) != nil || json.Unmarshal(out.Bytes(), &digests) != nil {
		return "", errSandbox
	}
	repository := reference[:strings.LastIndex(reference, ":")]
	for _, one := range digests {
		if rest, ok := strings.CutPrefix(one, repository+"@"); ok && imageID.MatchString(rest) {
			return one, nil
		}
	}
	return "", errSandbox
}

func (a *actorRooms) golden(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeoutCause(ctx, goldenLimit, errors.New("the prepared sandbox does not start in Agent Substrate"))
	defer cancel()
	for {
		var t actorTemplate
		if err := a.read(ctx, &t, "get", "actor-template", id, a.space()); err == nil {
			if t.ready() {
				return nil
			}
			if t.Status != nil && t.Status.Golden.Error != "" {
				return fmt.Errorf("the prepared sandbox does not start in Agent Substrate: %s", t.Status.Golden.Error)
			}
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(time.Second):
		}
	}
}

func (a *actorRooms) templates(ctx context.Context) ([]actorTemplate, error) {
	var found struct {
		Templates []actorTemplate `json:"actorTemplates"`
	}
	if err := a.read(ctx, &found, "get", "actor-templates", a.space()); err != nil {
		return nil, errSandbox
	}
	return slices.DeleteFunc(found.Templates, func(t actorTemplate) bool { return !strings.HasPrefix(t.Metadata.Name, a.prefix()) }), nil
}

// sweep removes what no command can use: what a commit left that was cut off,
// and templates whose guest this worker does not know.
func (a *actorRooms) sweep(ctx context.Context) {
	var left bytes.Buffer
	if a.made.docker(ctx, nil, nil, &left, io.Discard, "image", "ls", "--format={{.Repository}}:{{.Tag}}", "--filter=reference="+a.repository()) == nil {
		for _, reference := range strings.Fields(left.String()) {
			_ = a.made.docker(ctx, nil, nil, io.Discard, io.Discard, "image", "rm", reference)
		}
	}
	all, _ := a.templates(ctx)
	for _, t := range all {
		if _, known := t.image(); !known || !t.ready() {
			a.discard(ctx, t.Metadata.Name, "")
		}
	}
}

// images is asked for once a minute, so what is late to rest gets its next try
// here.
func (a *actorRooms) images(ctx context.Context) ([]preparedImage, error) {
	a.restLate(ctx)
	// Docker says here where it keeps its files.
	if _, err := a.made.images(ctx); err != nil {
		return nil, err
	}
	all, err := a.templates(ctx)
	if err != nil {
		return nil, err
	}
	var images []preparedImage
	for _, t := range all {
		if image, ok := t.image(); ok && t.ready() {
			images = append(images, image)
		}
	}
	return images, nil
}

func (a *actorRooms) removeImage(ctx context.Context, id string) { a.discard(ctx, id, "") }

// discard removes a template and its images. image is the one of a template that
// may not be there.
func (a *actorRooms) discard(ctx context.Context, id, image string) {
	ctx, cancel := context.WithTimeout(ctx, roomLimit)
	defer cancel()
	var t actorTemplate
	if err := a.read(ctx, &t, "get", "actor-template", id, a.space()); err != nil {
		if notFound(err) {
			forgetImage(ctx, image)
		}
		return
	}
	if _, err := a.ate(ctx, nil, "delete", "actor-template", id, a.space()); err != nil {
		slog.Warn("cannot remove an actor template", "template", id, "error", err)
		return
	}
	for _, c := range t.Containers {
		forgetImage(ctx, c.Image)
	}
}

// forgetImage asks the registry to delete an image. One that wants a sign-in
// or does not delete keeps it.
func forgetImage(ctx context.Context, reference string) {
	repository, manifest, ok := strings.Cut(reference, "@")
	host, repository, more := strings.Cut(repository, "/")
	if !ok || !more {
		return
	}
	_, _ = askRegistry(ctx, http.MethodDelete, host, "/v2/"+repository+"/manifests/"+manifest)
}

func askRegistry(ctx context.Context, method, host, path string) (status int, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	target := url.URL{Scheme: "https", Host: host, Path: path}
	// Docker speaks HTTP with a registry on the machine itself alone.
	if name := target.Hostname(); name == "localhost" || strings.HasPrefix(name, "127.") {
		target.Scheme = "http"
	}
	req, err := http.NewRequestWithContext(ctx, method, target.String(), nil)
	if err != nil {
		return 0, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	_ = res.Body.Close()
	return res.StatusCode, nil
}

// actorTunnel is the tool's proxy to one actor.
type actorTunnel struct {
	base   string // where the guest answers
	done   <-chan struct{}
	stop   func()
	client *http.Client
}

// guestClient follows no redirect, which something else in the actor could send
// in the guest's place.
func guestClient(over *http.Transport) *http.Client {
	return &http.Client{Transport: over, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (t *actorTunnel) close() {
	if t != nil {
		t.stop()
		t.client.CloseIdleConnections()
	}
}

func (t *actorTunnel) gone() bool {
	select {
	case <-t.done:
		return true
	default:
		return false
	}
}

// open starts a proxy, which ends with its actor's work and not with ctx.
func (c *actorCluster) open(ctx context.Context, name string) (*actorTunnel, error) {
	run, stop := context.WithCancel(context.WithoutCancel(ctx))
	cmd := c.command(run, "proxy", "actor", name, "0:80", "--atespace="+c.Space, "--address=127.0.0.1")
	said, err := cmd.StderrPipe()
	if err != nil {
		stop()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		stop()
		return nil, err
	}
	found, done := make(chan string, 1), make(chan struct{})
	go func() {
		defer close(done)
		defer close(found)
		lines := bufio.NewScanner(said)
		for bound := false; lines.Scan(); {
			if address, ok := strings.CutPrefix(lines.Text(), "Proxying "); ok && !bound {
				address, _, _ = strings.Cut(address, " -> ")
				found <- address
				bound = true
			}
		}
		_, _ = io.Copy(io.Discard, said)
		_ = cmd.Wait()
	}()
	select {
	case address, ok := <-found:
		if at, err := netip.ParseAddrPort(address); ok && err == nil && at.Addr().IsLoopback() {
			return &actorTunnel{base: "http://" + at.String(), done: done, stop: stop, client: guestClient(&http.Transport{MaxIdleConnsPerHost: 4, IdleConnTimeout: 20 * time.Second})}, nil
		}
		err = errors.New("the proxy to an actor did not start")
	case <-time.After(30 * time.Second):
		err = errors.New("the proxy to an actor did not start in time")
	case <-ctx.Done():
		err = context.Cause(ctx)
	}
	stop()
	return nil, err
}

// reach is the tunnel to an actor that is awake.
func (a *actorRooms) reach(ctx context.Context, name string) (*actorTunnel, error) {
	a.mu.Lock()
	r := a.rooms[name]
	if r == nil || !r.awake || r.broken {
		a.mu.Unlock()
		return nil, errors.New("this actor does not run")
	}
	t := r.tunnel
	a.mu.Unlock()
	if t != nil && !t.gone() {
		return t, nil
	}
	t, err := a.tunnel(ctx, name)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if r != a.rooms[name] || !r.awake {
		t.close()
		return nil, errors.New("this actor does not run any more")
	}
	r.tunnel = t
	return t, nil
}

func (a *actorRooms) exec(ctx context.Context, name string, c roomCommand) error {
	if a.prepares(name) {
		return a.made.exec(ctx, name, c)
	}
	for _, pair := range c.env {
		if variable, _, _ := strings.Cut(pair, "="); !variableName.MatchString(variable) {
			return errors.New("a variable's name takes letters, digits and underscores")
		}
	}
	a.mu.Lock()
	r := a.rooms[name]
	a.mu.Unlock()
	if r == nil {
		return errSandbox
	}
	line, err := json.Marshal(roomRun{Argv: c.argv, Env: c.env, Limit: c.limit, Network: r.network})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	id := rand.Text()
	t, err := a.reach(ctx, name)
	if err != nil {
		return a.failed(ctx, name, err)
	}
	refused := make(chan error, 1)
	var behind sync.WaitGroup
	defer behind.Wait()
	defer cancel()
	behind.Go(func() {
		in := io.Reader(bytes.NewReader(append(line, '\n')))
		if c.stdin != nil {
			in = io.MultiReader(in, c.stdin)
		}
		if err := send(ctx, t, id, in); err != nil {
			refused <- err
		}
	})
	if r.network {
		behind.Go(func() { a.connect(ctx, name) })
	}
	code, err := a.follow(ctx, name, id, refused, c)
	if err != nil {
		a.stop(ctx, name, id)
		return a.failed(ctx, name, err)
	}
	if code != 0 {
		return exitCode(code)
	}
	return nil
}

func (a *actorRooms) failed(ctx context.Context, name string, err error) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	slog.Error("a command in a sandbox actor was lost", "actor", name, "error", err)
	return errSandbox
}

// stop ends a command whose answer nobody waits for.
func (a *actorRooms) stop(ctx context.Context, name, id string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if t, err := a.reach(ctx, name); err == nil {
		if res, err := t.ask(ctx, http.MethodDelete, "/runs/"+id, nil); err == nil {
			_ = res.Body.Close()
		}
	}
}

func (t *actorTunnel) ask(ctx context.Context, method, path string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, t.base+path, body)
	if err != nil {
		return nil, err
	}
	return t.client.Do(req)
}

// send starts the command and hands it its input. It cannot be tried again,
// since the command may have run.
func send(ctx context.Context, t *actorTunnel, id string, in io.Reader) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.base+"/runs/"+id, io.NopCloser(in))
	if err != nil {
		return err
	}
	// A connection that was used before may end at any moment.
	fresh := guestClient(&http.Transport{DisableKeepAlives: true})
	res, err := fresh.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		said, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("the guest answered %s: %s", res.Status, strings.TrimSpace(string(said)))
	}
	return nil
}

// errNoCommand is the answer of a guest that does not know a command.
var errNoCommand = errors.New("the guest does not have this command")

// follow reads a command's output until it ends, over as many connections as
// it takes, and answers with its exit code.
func (a *actorRooms) follow(ctx context.Context, name, id string, refused <-chan error, c roomCommand) (int, error) {
	from, heard := 0, time.Now()
	for {
		out, err := a.poll(ctx, name, id, from)
		if err == nil {
			heard = time.Now()
			for _, chunk := range out.Chunks {
				from++
				to := c.stdout
				if chunk.Error {
					to = c.stderr
				}
				if to != nil {
					if _, err := to.Write(chunk.Data); err != nil {
						return 0, err
					}
				}
			}
			if out.Done && len(out.Chunks) == 0 {
				return out.Code, nil
			}
			continue
		}
		if ctx.Err() != nil {
			return 0, context.Cause(ctx)
		}
		select {
		case why := <-refused:
			err = why
			heard = time.Time{}
		default:
		}
		if code, over := a.crashed(ctx, name); over {
			return code, nil
		}
		if errors.Is(err, errNoCommand) || time.Since(heard) > a.lost {
			return 0, err
		}
		select {
		case <-ctx.Done():
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (a *actorRooms) poll(ctx context.Context, name, id string, from int) (roomOutput, error) {
	var out roomOutput
	t, err := a.reach(ctx, name)
	if err != nil {
		return out, err
	}
	ctx, cancel := context.WithTimeout(ctx, guestPoll+10*time.Second)
	defer cancel()
	res, err := t.ask(ctx, http.MethodGet, "/runs/"+id+"?from="+strconv.Itoa(from), nil)
	if err != nil {
		return out, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
		// What is unread is bounded, and grows in JSON.
		err = json.NewDecoder(io.LimitReader(res.Body, 4*maxUnread)).Decode(&out)
	case http.StatusNotFound, http.StatusGone:
		err = errNoCommand
	default:
		err = errors.New("the guest answered " + res.Status)
	}
	return out, err
}

// crashed tells whether an actor ended by itself, and with which exit code its
// command counts. Agent Substrate ends an actor that uses too much memory.
func (a *actorRooms) crashed(ctx context.Context, name string) (code int, over bool) {
	var found actorRecord
	if a.read(ctx, &found, "get", "actor", name, a.space()) != nil || found.Status.State != stateCrash {
		return 0, false
	}
	slog.Warn("a sandbox actor ended", "actor", name, "reason", found.Status.Crash.Message)
	a.mu.Lock()
	if r := a.rooms[name]; r != nil {
		r.broken, r.awake = true, false
	}
	a.mu.Unlock()
	return 128 + int(syscall.SIGKILL), true
}

// connect makes the connections that a command with network asks for.
func (a *actorRooms) connect(ctx context.Context, name string) {
	var calls sync.WaitGroup
	defer calls.Wait()
	room := make(chan struct{}, 128)
	for ctx.Err() == nil {
		var asked []roomDial
		t, err := a.reach(ctx, name)
		if err == nil {
			var res *http.Response
			if res, err = t.ask(ctx, http.MethodGet, "/dials", nil); err == nil {
				if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&asked) != nil {
					err = errSandbox
				}
				_ = res.Body.Close()
			}
		}
		if err != nil {
			select {
			case <-ctx.Done():
			case <-time.After(500 * time.Millisecond):
			}
			continue
		}
		for _, call := range asked {
			select {
			case room <- struct{}{}:
			case <-ctx.Done():
				return
			}
			calls.Go(func() {
				defer func() { <-room }()
				a.join(ctx, t, call)
			})
		}
	}
}

func (a *actorRooms) join(ctx context.Context, t *actorTunnel, call roomDial) {
	path := "/dials/" + url.PathEscape(call.ID)
	far, err := a.dial(ctx, call.Address)
	if err != nil {
		if res, err := t.ask(ctx, http.MethodDelete, path, nil); err == nil {
			_ = res.Body.Close()
		}
		return
	}
	defer far.Close()
	defer context.AfterFunc(ctx, func() { _ = far.Close() })()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.base+path, nil)
	if err != nil {
		return
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", roomUpgrade)
	res, err := guestClient(&http.Transport{DisableKeepAlives: true}).Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	near, ok := res.Body.(io.ReadWriteCloser)
	if res.StatusCode != http.StatusSwitchingProtocols || !ok {
		return
	}
	join(near, near, far)
}

// dialPublic connects to an address of the public internet that is not this
// machine's own. It looks at the address and not at the name, which can stand
// for any.
func dialPublic(ctx context.Context, address string) (net.Conn, error) {
	d := net.Dialer{Timeout: 20 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		at, err := netip.ParseAddrPort(address)
		if err != nil || egress.Blocked(at.Addr()) {
			return errors.New("not a public address")
		}
		own, err := net.InterfaceAddrs()
		if err != nil || isOwn(own, at.Addr()) {
			return errors.New("this machine's own address")
		}
		return nil
	}}
	return d.DialContext(ctx, "tcp", address)
}

func isOwn(own []net.Addr, address netip.Addr) bool {
	return slices.ContainsFunc(own, func(one net.Addr) bool {
		prefix, err := netip.ParsePrefix(one.String())
		return err == nil && prefix.Addr().Unmap() == address.Unmap().WithZone("")
	})
}

// clusterState is whether commands can run in this Agent Substrate
// installation, in words for the owner, and which workers it has. The
// preparations also need Docker, which is not looked at here.
func clusterState(ctx context.Context, system string, ate ateCLI) (machine.RuntimeState, []actorWorker) {
	not := func(format string, args ...any) (machine.RuntimeState, []actorWorker) {
		return machine.RuntimeState{Detail: fmt.Sprintf(format, args...)}, nil
	}
	if system != "linux" {
		return not("Commands can run in Agent Substrate only from a Linux machine.")
	}
	raw, err := ate(ctx, nil, "--version")
	switch {
	case errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist):
		return not("Agent Substrate's command line tool, %s, is not installed on this machine.", actorCLI)
	case err != nil:
		return not("Agent Substrate's command line tool, %s, does not work: %s.", actorCLI, strings.TrimRight(err.Error(), "."))
	}
	state := machine.RuntimeState{Available: true, Version: versionPattern.FindString(string(raw))}
	var found struct {
		Workers []actorWorker `json:"workers"`
	}
	raw, err = ate(ctx, nil, "get", "workers", "--output=json")
	switch {
	case err != nil && strings.Contains(err.Error(), "PermissionDenied"):
		// This identity may use a space without seeing the workers.
		return state, nil
	case err != nil:
		return not("The Agent Substrate cluster does not answer: %s.", strings.TrimRight(err.Error(), "."))
	case json.Unmarshal(raw, &found) != nil:
		return not("The Agent Substrate cluster gave an answer that this program does not understand. Use version 1.0.")
	}
	if _, why := largestWorker(found.Workers, actorCluster{}); why != "" {
		return not("%s", why)
	}
	return state, found.Workers
}

// registryFault says so if a registry does not answer this machine.
func registryFault(ctx context.Context, registry string) string {
	host, _, _ := strings.Cut(registry, "/")
	status, err := askRegistry(ctx, http.MethodGet, host, "/v2/")
	if err != nil || status == http.StatusNotFound {
		return "The registry " + host + " does not answer this machine."
	}
	return ""
}

type actorWorker struct {
	Labels map[string]string `json:"labels"`
	Status struct {
		State    string     `json:"state"`
		Capacity workerSize `json:"capacity"`
	} `json:"status"`
}

// workerActive is the state of a worker that takes actors.
const workerActive = "WORKER_STATE_ACTIVE"

type workerSize struct {
	CPU    int64 `json:"cpuMillicores,string"`
	Memory int64 `json:"memoryBytes,string"`
}

// largestWorker is the size of the ready worker with the most memory that the
// cluster's settings allow, or why there is none.
func largestWorker(all []actorWorker, c actorCluster) (size workerSize, why string) {
	labels, err := c.selector()
	if err != nil {
		return size, "The labels of the worker pools cannot be read: " + err.Error() + "."
	}
	found := false
	for _, w := range all {
		if s := w.Status; s.State == workerActive && contains(w.Labels, labels) {
			if !found || s.Capacity.Memory > size.Memory {
				size = s.Capacity
			}
			found = true
		}
	}
	switch {
	case !found && c.Workers != "":
		return size, "No worker with the labels " + c.Workers + " is ready in the Agent Substrate cluster."
	case !found:
		return size, "No worker is ready in the Agent Substrate cluster."
	}
	return size, ""
}

func contains(all, some map[string]string) bool {
	for name, value := range maps.All(some) {
		if got, ok := all[name]; !ok || got != value {
			return false
		}
	}
	return true
}
