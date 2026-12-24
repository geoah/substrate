package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// hostImage is what an environment has in place of an image when the machine
	// is itself the sandbox.
	hostImage = "host"

	hostWorkspace = "workspace"
	hostRoomFile  = "room.json"
	hostImageFile = "image.json"
	hostSpare     = "spare"
	hostPartial   = "partial-"

	// What a command left behind can hold on to its output for this long.
	hostWaitDelay = time.Second
)

// hostRooms are folders on the machine, and their commands run as the worker's
// own user. An image is a folder with the prepared checkout and a room a copy
// of it. Nothing keeps a command inside: the machine is the boundary.
//
// A checkout is moved to one path while its commands run, the path that it was
// prepared at. Python environments and build caches hold that path.
type hostRooms struct {
	dir    string
	config *worktreeConfig
	// login gives the environment of the user's login shell.
	login func(ctx context.Context) []string
	// systemdRun is the program that starts a command in a scope.
	systemdRun string

	mu       sync.Mutex // guards the rest
	env      []string   // what login gave last
	active   string     // the room whose checkout is at the shared path
	scope    []string   // starts a command in a scope with limits, if systemd can
	sessions map[string][]int
	copies   map[string]*hostCopy // by image, while they are made
	behind   sync.WaitGroup       // the work in the background
}

// hostCopy is a copy of an image that is being made.
type hostCopy struct {
	stop context.CancelFunc
	done chan struct{}
	err  error // once done is closed
}

type hostImageRecord struct {
	Key    string    `json:"key"`
	Commit string    `json:"commit"`
	At     time.Time `json:"at"`
}

type hostRoomRecord struct {
	Scope string `json:"scope"`
	Image string `json:"image"`
}

func newHostRooms(dir string, cfg *worktreeConfig) *hostRooms {
	return &hostRooms{dir: filepath.Join(dir, "host"), config: cfg, login: loginEnvironment, systemdRun: "systemd-run", sessions: map[string][]int{}, copies: map[string]*hostCopy{}}
}

func (h *hostRooms) workspace() string           { return filepath.Join(h.dir, hostWorkspace) }
func (h *hostRooms) roomDir(name string) string  { return filepath.Join(h.dir, "rooms", name) }
func (h *hostRooms) imageDir(id string) string   { return filepath.Join(h.dir, "images", id) }
func (h *hostRooms) trashDir() string            { return filepath.Join(h.dir, "trash") }
func (h *hostRooms) exclusive() bool             { return true }
func (h *hostRooms) away(context.Context) string { return "" }
func (h *hostRooms) environment() []string       { h.mu.Lock(); defer h.mu.Unlock(); return h.env }
func (h *hostRooms) refresh(ctx context.Context) { h.setEnvironment(withMiseTools(h.login(ctx))) }
func (h *hostRooms) setEnvironment(env []string) { h.mu.Lock(); defer h.mu.Unlock(); h.env = env }

// withMiseTools lets commands find what "mise install" installs, as they do in
// Substrate's image. It is last, so what the user has set up goes first.
func withMiseTools(env []string) []string {
	home := slices.IndexFunc(env, func(pair string) bool { return strings.HasPrefix(pair, "HOME=/") })
	path := slices.IndexFunc(env, func(pair string) bool { return strings.HasPrefix(pair, "PATH=/") })
	if home < 0 || path < 0 {
		return env
	}
	shims := filepath.Join(strings.TrimPrefix(env[home], "HOME="), ".local", "share", "mise", "shims")
	if slices.Contains(filepath.SplitList(strings.TrimPrefix(env[path], "PATH=")), shims) {
		return env
	}
	env = slices.Clone(env)
	env[path] += string(os.PathListSeparator) + shims
	return env
}

func (h *hostRooms) create(ctx context.Context, r roomRequest) error {
	h.remove(ctx, r.name)
	if err := h.fill(ctx, r); err != nil {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		slog.Error("cannot make a sandbox folder", "error", err)
		return errSandbox
	}
	if r.scope != prepareScope {
		h.begin(ctx, r.life)
		return nil
	}
	h.refresh(ctx)
	h.begin(ctx, r.life)
	if len(h.config.Prepare.Packages) == 0 {
		return nil
	}
	if err := h.install(ctx, r.name, h.config.Prepare.Packages); err != nil {
		return err
	}
	h.refresh(ctx)
	return nil
}

// fill puts a new checkout in place, an empty one for a preparation.
func (h *hostRooms) fill(ctx context.Context, r roomRequest) error {
	for _, dir := range []string{h.roomDir(r.name), filepath.Join(h.dir, "images"), h.trashDir()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	checkout := filepath.Join(h.roomDir(r.name), hostWorkspace)
	if r.scope == prepareScope {
		h.dropPartial()
		if err := os.Mkdir(checkout, 0o700); err != nil {
			return err
		}
	} else if err := h.takeCopy(ctx, r.image, checkout); err != nil {
		return err
	}
	if err := writeRecord(filepath.Join(h.roomDir(r.name), hostRoomFile), hostRoomRecord{Scope: r.scope, Image: r.image}); err != nil {
		return err
	}
	return h.activate(r.name)
}

// takeCopy moves a copy of an image to a folder. A large checkout can take
// longer to copy than a call may last, so a copy lies ready, and one that a
// call did not wait for is there for the next.
func (h *hostRooms) takeCopy(ctx context.Context, image, to string) error {
	for {
		c := h.makeCopy(image)
		select {
		case <-c.done:
		case <-ctx.Done():
			return ctx.Err()
		}
		if c.err != nil {
			return c.err
		}
		err := os.Rename(filepath.Join(h.imageDir(image), hostSpare), to)
		if err == nil {
			h.keepSpare(image)
			return nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
}

// keepSpare copies an image ahead of time, if there is room for that.
func (h *hostRooms) keepSpare(image string) {
	if free, err := freeBytes(h.dir); err == nil && free >= hostFloor {
		h.makeCopy(image)
	}
}

// makeCopy starts to copy an image, unless that is under way or done.
func (h *hostRooms) makeCopy(image string) *hostCopy {
	h.mu.Lock()
	defer h.mu.Unlock()
	if c := h.copies[image]; c != nil {
		return c
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &hostCopy{stop: cancel, done: make(chan struct{})}
	spare := filepath.Join(h.imageDir(image), hostSpare)
	if _, err := os.Lstat(spare); err == nil {
		cancel()
		close(c.done)
		return c
	}
	h.copies[image] = c
	h.behind.Go(func() {
		defer cancel()
		partial := filepath.Join(h.imageDir(image), hostPartial+strings.ToLower(rand.Text()))
		if c.err = h.copyTree(ctx, filepath.Join(h.imageDir(image), hostWorkspace), partial); c.err == nil {
			c.err = os.Rename(partial, spare)
		}
		h.mu.Lock()
		delete(h.copies, image)
		h.mu.Unlock()
		close(c.done)
	})
	return c
}

// copyTree lets the two share their data where the file system can.
func (h *hostRooms) copyTree(ctx context.Context, from, to string) error {
	ways := [][]string{{"-a", "--reflink=auto"}, {"-a"}, {"-Rp"}}
	if runtime.GOOS == "darwin" {
		ways = [][]string{{"-Rcp"}, {"-Rp"}}
	}
	var err error
	for _, flags := range ways {
		var said excerpt
		cmd := exec.CommandContext(ctx, "cp", slices.Concat(flags, []string{from, to})...) //nolint:gosec // G204: fixed binary and the worker's own folders.
		cmd.Env = []string{"LANG=C", "PATH=" + os.Getenv("PATH")}
		cmd.Stdout, cmd.Stderr, cmd.WaitDelay = &said, &said, time.Second
		if err = cmd.Run(); err == nil {
			return nil
		}
		err = fmt.Errorf("copy a checkout: %w: %s", err, said.last(1<<10))
		h.discard(to)
		if ctx.Err() != nil {
			break
		}
	}
	return err
}

// activate moves a room's checkout to the shared path, and the one that is
// there back to its room.
func (h *hostRooms) activate(name string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active == name {
		return nil
	}
	if h.active == "" || os.Rename(h.workspace(), filepath.Join(h.roomDir(h.active), hostWorkspace)) != nil {
		h.discard(h.workspace())
	}
	h.active = ""
	if err := os.Rename(filepath.Join(h.roomDir(name), hostWorkspace), h.workspace()); err != nil {
		return err
	}
	h.active = name
	return nil
}

func (h *hostRooms) resume(ctx context.Context, name, image string) (bool, error) {
	var record hostRoomRecord
	if readRecord(filepath.Join(h.roomDir(name), hostRoomFile), &record) != nil || record.Image != image {
		return false, nil
	}
	h.kill(ctx, name)
	if h.activate(name) != nil {
		return false, nil
	}
	h.begin(ctx, time.Duration(h.config.backgroundTimeout())*time.Second+10*time.Minute)
	return true, nil
}

// exec runs a command in a session of its own, and in a scope with the
// environment's limits where systemd keeps one for this user.
func (h *hostRooms) exec(ctx context.Context, name string, c roomCommand) error {
	h.mu.Lock()
	active, scope, env := h.active, h.scope, slices.Clone(h.env)
	h.mu.Unlock()
	if active != name {
		return errors.New("the room is not started")
	}
	if env == nil {
		h.refresh(ctx)
		env = slices.Clone(h.environment())
	}
	carried, named, err := carry(c.env)
	if err != nil {
		return err
	}
	argv := c.argv
	switch {
	case c.own:
		env = ownEnvironment(env)
		env = append(env, c.env...)
	case len(scope) > 0:
		env, argv = append(env, carried...), slices.Concat(scope, []string{"--slice=" + name + ".slice", "--"}, named, argv)
	default:
		env = append(env, c.env...)
	}
	env = append(env, roomVariable+"="+name, "PWD="+h.workspace())

	inner := ctx
	if c.limit > 0 {
		var cancel context.CancelFunc
		inner, cancel = context.WithTimeout(ctx, c.limit)
		defer cancel()
	}
	cmd := exec.CommandContext(inner, argv[0], argv[1:]...) //nolint:gosec // G204: running commands is what a room is for.
	cmd.Dir, cmd.Env = h.workspace(), env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = c.stdin, c.stdout, c.stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = hostWaitDelay
	if err := cmd.Start(); err != nil {
		return err
	}
	h.mu.Lock()
	h.sessions[name] = append(h.sessions[name], cmd.Process.Pid)
	h.mu.Unlock()
	err = cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return exitCode(128 + int(status.Signal()))
	}
	// A command may leave a service that holds on to its output.
	if errors.Is(err, exec.ErrWaitDelay) && !c.own {
		return nil
	}
	return err
}

// ownEnvironment keeps the user's Git settings away from the worker's scripts.
func ownEnvironment(env []string) []string {
	out := []string{"LANG=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0"}
	for _, pair := range env {
		if name, _, _ := strings.Cut(pair, "="); name == "HOME" || name == "PATH" || name == "TMPDIR" {
			out = append(out, pair)
		}
	}
	return out
}

func (h *hostRooms) remove(ctx context.Context, name string) {
	h.kill(ctx, name)
	h.mu.Lock()
	defer h.mu.Unlock()
	// After a restart nobody knows whose checkout is at the shared path.
	if h.active == name || h.active == "" {
		h.discard(h.workspace())
		h.active = ""
	}
	h.discard(h.roomDir(name))
}

func (h *hostRooms) list(context.Context) ([]room, error) {
	entries, err := os.ReadDir(filepath.Join(h.dir, "rooms"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, errSandbox
	}
	var all []room
	for _, entry := range entries {
		// One without its record was never finished, and belongs to no draft.
		var record hostRoomRecord
		_ = readRecord(filepath.Join(h.roomDir(entry.Name()), hostRoomFile), &record)
		all = append(all, room{name: entry.Name(), scope: record.Scope, image: record.Image})
	}
	return all, nil
}

// commit turns the room itself into the image. What the preparation installed
// may have changed what a login shell gives.
func (h *hostRooms) commit(ctx context.Context, name string, of preparedImage) (string, error) {
	h.kill(ctx, name)
	id := of.at.UTC().Format("20060102150405") + "-" + strings.ToLower(rand.Text()[:8])
	dir := h.imageDir(id)
	h.mu.Lock()
	err := errors.New("the room is not started")
	if h.active == name {
		if err = os.MkdirAll(dir, 0o700); err == nil {
			err = os.Rename(h.workspace(), filepath.Join(dir, hostWorkspace))
		}
		if err == nil {
			h.active = ""
		}
	}
	h.mu.Unlock()
	if err == nil {
		err = writeRecord(filepath.Join(dir, hostImageFile), hostImageRecord{Key: of.key, Commit: of.commit, At: of.at.Truncate(time.Second)})
	}
	if err != nil {
		slog.Error("cannot keep a prepared checkout", "error", err)
		return "", errSandbox
	}
	h.refresh(ctx)
	h.keepSpare(id)
	return id, nil
}

func (h *hostRooms) images(context.Context) ([]preparedImage, error) {
	entries, err := os.ReadDir(filepath.Join(h.dir, "images"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, errSandbox
	}
	var all []preparedImage
	for _, entry := range entries {
		var record hostImageRecord
		if readRecord(filepath.Join(h.imageDir(entry.Name()), hostImageFile), &record) == nil && commitPattern.MatchString(record.Commit) {
			all = append(all, preparedImage{id: entry.Name(), key: record.Key, commit: record.Commit, at: record.At})
		}
	}
	return all, nil
}

func (h *hostRooms) removeImage(_ context.Context, id string) {
	h.mu.Lock()
	c := h.copies[id]
	h.mu.Unlock()
	if c != nil {
		c.stop()
		<-c.done
	}
	h.discard(h.imageDir(id))
}

// dropPartial removes what a worker left that ended while it made an image or
// a copy of one.
func (h *hostRooms) dropPartial() {
	entries, _ := os.ReadDir(filepath.Join(h.dir, "images"))
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, entry := range entries {
		dir := h.imageDir(entry.Name())
		if _, err := os.Lstat(filepath.Join(dir, hostImageFile)); errors.Is(err, fs.ErrNotExist) {
			h.discard(dir)
			continue
		}
		if h.copies[entry.Name()] == nil {
			partial, _ := filepath.Glob(filepath.Join(dir, hostPartial+"*"))
			for _, path := range partial {
				h.discard(path)
			}
		}
	}
}

// folders names the home too, where the user's tools keep their caches.
func (h *hostRooms) folders() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{home}
}

// discard frees a path at once and removes what was there in the background: a
// large checkout takes a while. What a worker did not get to goes with the next.
func (h *hostRooms) discard(path string) {
	if _, err := os.Lstat(path); err != nil {
		return
	}
	err := os.MkdirAll(h.trashDir(), 0o700)
	if err == nil {
		err = os.Rename(path, filepath.Join(h.trashDir(), strings.ToLower(rand.Text())))
	}
	if err != nil {
		// A full disk has no room for a folder, but the removal makes some.
		if err := removeTree(path); err != nil {
			slog.Error("cannot remove a sandbox folder", "error", err)
		}
		return
	}
	h.behind.Go(func() {
		entries, _ := os.ReadDir(h.trashDir())
		for _, entry := range entries {
			if err := removeTree(filepath.Join(h.trashDir(), entry.Name())); err != nil {
				slog.Warn("cannot remove a sandbox folder", "error", err)
			}
		}
	})
}

// removeTree also removes folders that a tool made read-only, and files that a
// command made as root where the user may do that without a password.
func removeTree(path string) error {
	if os.RemoveAll(path) == nil {
		return nil
	}
	_ = filepath.WalkDir(path, func(name string, entry fs.DirEntry, err error) error {
		if entry != nil && entry.IsDir() {
			_ = os.Chmod(name, 0o700) //nolint:gosec // G302: a folder needs its execute bit.
		}
		if err != nil {
			return fs.SkipDir
		}
		return nil
	})
	err := os.RemoveAll(path)
	if err == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if exec.CommandContext(ctx, "sudo", "-n", "rm", "-rf", "--", path).Run() == nil {
		return nil
	}
	return err
}

func writeRecord(path string, record any) error {
	raw, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".new", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

func readRecord(path string, record any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, record)
}

// roomVariable marks every process of a room, so that one which left its
// session, or which an earlier worker started, is found by it.
const roomVariable = "SUBSTRATE_ROOM"

// begin finds out how the commands to come are kept within their limits.
func (h *hostRooms) begin(ctx context.Context, life time.Duration) {
	if h.environment() == nil {
		h.refresh(ctx)
	}
	scope := h.scopeCommand(ctx, life)
	h.mu.Lock()
	h.scope = scope
	h.mu.Unlock()
}

// scopeCommand is how to start a command in a systemd scope of this user, or
// nothing where that does not work. When the memory runs out the kernel ends
// one process, as in a container. A systemd without OOMPolicy does so anyway.
func (h *hostRooms) scopeCommand(ctx context.Context, life time.Duration) []string {
	program, err := exec.LookPath(h.systemdRun)
	if err != nil {
		return nil
	}
	literal, err := literalArguments(ctx, program)
	if err != nil {
		slog.Warn("commands have no limits, as systemd-run does not say what it can do", "error", err)
		return nil
	}
	cpus, err := strconv.ParseFloat(h.config.cpus(), 64)
	if err != nil {
		return nil
	}
	command := []string{
		program, "--user", "--scope", "--quiet", "--collect",
		"--property=MemoryMax=" + strings.ToUpper(h.config.memory()), "--property=MemorySwapMax=0",
		"--property=CPUQuota=" + strconv.Itoa(max(int(cpus*100), 1)) + "%",
		"--property=TasksMax=" + strconv.Itoa(h.config.pidsLimit()),
		"--property=KillSignal=SIGKILL",
		"--property=RuntimeMaxSec=" + strconv.Itoa(int(life.Seconds())),
	}
	command = append(command, literal...)
	for _, extra := range [][]string{{"--property=OOMPolicy=continue"}, nil} {
		attempt := slices.Concat(command, extra)
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		cmd := exec.CommandContext(ctx, attempt[0], append(slices.Clone(attempt[1:]), "--", "/bin/true")...) //nolint:gosec // G204: fixed binary and options.
		cmd.Env = h.environment()
		err := cmd.Run()
		cancel()
		if err == nil {
			return attempt
		}
	}
	return nil
}

// literalOptions holds what literalArguments found out, by program.
var literalOptions sync.Map

// literalArguments is the option that has systemd-run leave the variables in a
// command to its shell. From version 258 on it replaces them itself if it is
// not told otherwise. Before version 254 it does not know the option, and never
// replaces them for a scope.
func literalArguments(ctx context.Context, program string) ([]string, error) {
	if known, ok := literalOptions.Load(program); ok {
		return known.([]string), nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "--help")
	cmd.Env = baseEnvironment()
	said, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var option []string
	if bytes.Contains(said, []byte("--expand-environment")) {
		option = []string{"--expand-environment=no"}
	}
	literalOptions.Store(program, option)
	return option, nil
}

// kill ends every process of a room: those in its scopes, in the sessions of
// its commands, and with its mark. A program that a command ran as root in no
// scope is out of reach.
func (h *hostRooms) kill(ctx context.Context, name string) {
	h.mu.Lock()
	sessions, checkout := h.sessions[name], ""
	delete(h.sessions, name)
	if h.active == name || h.active == "" {
		checkout = h.workspace()
	}
	h.mu.Unlock()
	if program, err := exec.LookPath("systemctl"); err == nil && userRuntimeDir() != "" {
		cmd := exec.CommandContext(ctx, program, "--user", "--quiet", "stop", name+".slice")
		cmd.Env = h.environment()
		if cmd.Env == nil {
			cmd.Env = baseEnvironment()
		}
		_ = cmd.Run() // There may be none.
	}
	// A process can start another one between two looks.
	for range 10 {
		found := roomProcesses(ctx, name, checkout, sessions)
		if len(found) == 0 {
			return
		}
		for _, pid := range found {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// userRuntimeDir is where this user's systemd and session bus listen, if the
// user has one.
func userRuntimeDir() string {
	dir := "/run/user/" + strconv.Itoa(os.Getuid())
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return ""
	}
	return dir
}

// loginMark stands around the environment in what a login shell prints, as the
// user's own files may print too.
const loginMark = "substrate-login-environment"

// loginEnvironment asks the user's shell for the environment that the user has
// after signing in. Many installers write to the file that only an interactive
// shell reads. Nothing of the worker's own environment is in it.
func loginEnvironment(ctx context.Context) []string {
	base := baseEnvironment()
	shell := userShell(ctx)
	script := "echo " + loginMark + "; env -0; echo " + loginMark
	for _, argv := range [][]string{{shell, "-l", "-i", "-c", script}, {shell, "-l", "-c", script}, {"/bin/sh", "-l", "-c", script}} {
		if env := askShell(ctx, base, argv); env != nil {
			return env
		}
	}
	slog.Warn("cannot read the environment of the user's login shell", "shell", shell)
	return base
}

func askShell(ctx context.Context, base, argv []string) []string {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // G204: the user's own shell with a fixed script.
	cmd.Env, cmd.Stdout = base, &limitedBuffer{buf: &out, limit: 1 << 20}
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	_, rest, ok := strings.Cut(out.String(), loginMark+"\n")
	if !ok {
		return nil
	}
	all, _, ok := strings.Cut(rest, loginMark)
	if !ok {
		return nil
	}
	var env []string
	path := false
	for pair := range strings.SplitSeq(all, "\x00") {
		name, _, ok := strings.Cut(pair, "=")
		if !ok || !variableName.MatchString(name) {
			continue // A shell exports its functions under names of another kind.
		}
		switch name {
		case "_", "PWD", "OLDPWD", "SHLVL":
			continue
		case "PATH":
			path = true
		}
		env = append(env, pair)
	}
	if !path {
		return nil
	}
	return env
}

// baseEnvironment is what a sign-in sets before the shell starts.
func baseEnvironment() []string {
	home, _ := os.UserHomeDir()
	name := cmp.Or(accountName(), strconv.Itoa(os.Getuid()))
	env := []string{
		"HOME=" + home, "USER=" + name, "LOGNAME=" + name,
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
	}
	if runtime.GOOS == "darwin" {
		env = append(env, "LANG=en_US.UTF-8", "TMPDIR="+os.TempDir())
	} else {
		env = append(env, "LANG=C.UTF-8")
	}
	if dir := userRuntimeDir(); dir != "" {
		env = append(env, "XDG_RUNTIME_DIR="+dir, "DBUS_SESSION_BUS_ADDRESS=unix:path="+dir+"/bus")
	}
	return env
}
