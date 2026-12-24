package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// Docker keeps containers here when it uses containerd's image store.
	containerdRoot = "/var/lib/containerd"

	guestWorkerLabel    = "dev.reamde.substrate.worker"
	guestScopeLabel     = "dev.reamde.substrate.scope"
	guestImageLabel     = "dev.reamde.substrate.image"
	preparedKeyLabel    = "dev.reamde.substrate.key"
	preparedCommitLabel = "dev.reamde.substrate.commit"
	preparedAtLabel     = "dev.reamde.substrate.prepared-at"
)

// dockerCLI runs one docker command, with env on top of the worker's own. The
// error carries the exit code of a command that ran and failed.
type dockerCLI func(ctx context.Context, env []string, stdin io.Reader, stdout, stderr io.Writer, args ...string) error

func runDocker(ctx context.Context, env []string, stdin io.Reader, stdout, stderr io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, "docker", args...) //nolint:gosec // G204: fixed binary, and the worker chooses every option.
	cmd.Env = append(dockerEnv(), env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	cmd.WaitDelay = time.Second
	return cmd.Run()
}

// dockerRooms are containers. Labels say what each container and image is.
type dockerRooms struct {
	docker dockerCLI
	id     string
	config *worktreeConfig

	mu   sync.Mutex
	root string // Docker's own folder, once it was asked
}

// create starts a container that idles until a command runs in it. Its first
// process reaps what a command leaves behind. No process ever holds
// SYS_PTRACE, as none runs as root or gains a privilege. Docker's system call
// filter reads from it that a process may look into others of its own user,
// which debuggers and tests of process sandboxes do.
func (d *dockerRooms) create(ctx context.Context, r roomRequest) error {
	cfg, network := d.config, "none"
	if r.network {
		var err error
		if network, err = cfg.network(ctx); err != nil {
			return err
		}
	}
	args := []string{
		"run", "--detach", "--pull=never", "--name=" + r.name,
		"--label=" + guestWorkerLabel + "=" + d.id, "--label=" + guestScopeLabel + "=" + r.scope, "--label=" + guestImageLabel + "=" + r.image,
		"--network=" + network, "--no-healthcheck", "--init",
		"--cap-drop=ALL", "--cap-add=SYS_PTRACE", "--security-opt=no-new-privileges", "--user=65532:65532",
		"--cpus=" + cfg.cpus(), "--memory=" + cfg.memory(), "--memory-swap=" + cfg.memory(), "--pids-limit=" + strconv.Itoa(cfg.pidsLimit()),
		"--shm-size=" + cfg.memory(), "--log-driver=none", "--workdir=/workspace",
	}
	for _, name := range proxyVariables {
		args = append(args, "--env="+name+"=")
	}
	args = append(args, "--entrypoint=/bin/sleep", r.image, strconv.Itoa(int(r.life.Seconds())))
	var said excerpt
	if err := d.docker(ctx, nil, nil, io.Discard, &said, args...); err != nil {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		slog.Error("cannot start a sandbox container", "error", err, "output", said.last(1<<10))
		return errSandbox
	}
	return nil
}

// proxyVariables are the ones that Docker sets in every container from its
// client configuration, with the password if one is in it.
var proxyVariables = []string{
	"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "FTP_PROXY",
	"http_proxy", "https_proxy", "all_proxy", "no_proxy", "ftp_proxy",
}

func (d *dockerRooms) resume(ctx context.Context, name, image string) (bool, error) {
	var out bytes.Buffer
	if d.docker(ctx, nil, nil, &out, io.Discard, "container", "inspect", `--format={{index .Config.Labels "`+guestImageLabel+`"}}`, name) != nil ||
		strings.TrimSpace(out.String()) != image {
		return false, nil
	}
	d.kill(ctx, name) // What an earlier command started must not go on.
	return d.docker(ctx, nil, nil, io.Discard, io.Discard, "start", name) == nil, nil
}

func (d *dockerRooms) exec(ctx context.Context, name string, c roomCommand) error {
	run := []string{"exec"}
	if c.stdin != nil {
		run = append(run, "--interactive")
	}
	env, named, err := carry(c.env)
	if err != nil {
		return err
	}
	for _, pair := range env {
		variable, _, _ := strings.Cut(pair, "=")
		run = append(run, "--env="+variable)
	}
	run = append(run, name)
	if c.limit > 0 {
		run = append(run, "/usr/bin/timeout", "-s", "KILL", strconv.Itoa(max(int(c.limit.Seconds()), 1)))
	}
	return d.docker(ctx, env, c.stdin, c.stdout, c.stderr, slices.Concat(run, named, c.argv)...)
}

func (d *dockerRooms) kill(ctx context.Context, name string) {
	_ = d.docker(ctx, nil, nil, io.Discard, io.Discard, "kill", name)
}

func (d *dockerRooms) remove(ctx context.Context, name string) {
	_ = d.docker(ctx, nil, nil, io.Discard, io.Discard, "rm", "--force", "--volumes", name)
}

func (d *dockerRooms) list(ctx context.Context) ([]room, error) {
	var out bytes.Buffer
	if d.docker(ctx, nil, nil, &out, io.Discard, "ps", "--all", "--no-trunc", "--filter=label="+guestWorkerLabel+"="+d.id,
		`--format={{.Names}} {{.Label "`+guestScopeLabel+`"}} {{.Label "`+guestImageLabel+`"}}`) != nil {
		return nil, errSandbox
	}
	var all []room
	for line := range strings.Lines(out.String()) {
		if f := strings.Fields(line); len(f) == 3 {
			all = append(all, room{name: f[0], scope: f[1], image: f[2]})
		}
	}
	return all, nil
}

func (d *dockerRooms) commit(ctx context.Context, name string, of preparedImage) (string, error) {
	var out bytes.Buffer
	err := d.docker(ctx, nil, nil, &out, io.Discard, "commit",
		"--change=LABEL "+preparedKeyLabel+"="+of.key,
		"--change=LABEL "+preparedCommitLabel+"="+of.commit,
		"--change=LABEL "+preparedAtLabel+"="+of.at.Format(time.RFC3339),
		name, "substrate-prepared:"+d.id+"-"+of.at.Format("20060102150405"))
	if ctx.Err() != nil {
		return "", context.Cause(ctx)
	}
	id := strings.TrimSpace(out.String())
	if err != nil || !imageID.MatchString(id) {
		return "", errSandbox
	}
	return id, nil
}

// images also learns where Docker keeps its files, the first time it answers.
func (d *dockerRooms) images(ctx context.Context) ([]preparedImage, error) {
	var out, dir bytes.Buffer
	if d.docker(ctx, nil, nil, &out, io.Discard, "image", "ls", "--quiet", "--no-trunc", "--filter=label="+guestWorkerLabel+"="+d.id) != nil {
		return nil, errSandbox
	}
	d.mu.Lock()
	root := d.root
	d.mu.Unlock()
	if root == "" && d.docker(ctx, nil, nil, &dir, io.Discard, "info", "--format={{.DockerRootDir}}") == nil {
		d.mu.Lock()
		d.root = strings.TrimSpace(dir.String())
		d.mu.Unlock()
	}
	var images []preparedImage
	for _, id := range slices.Compact(slices.Sorted(strings.FieldsSeq(out.String()))) {
		var raw bytes.Buffer
		var labels map[string]string
		if d.docker(ctx, nil, nil, &raw, io.Discard, "image", "inspect", "--format={{json .Config.Labels}}", id) != nil || json.Unmarshal(raw.Bytes(), &labels) != nil {
			continue
		}
		at, err := time.Parse(time.RFC3339, labels[preparedAtLabel])
		if err != nil || !imageID.MatchString(id) || !commitPattern.MatchString(labels[preparedCommitLabel]) {
			continue
		}
		images = append(images, preparedImage{id: id, key: labels[preparedKeyLabel], commit: labels[preparedCommitLabel], at: at})
	}
	return images, nil
}

func (d *dockerRooms) removeImage(ctx context.Context, id string) {
	_ = d.docker(ctx, nil, nil, io.Discard, io.Discard, "image", "rm", id)
}

// folders cannot be read by a worker that runs in a container, or whose Docker
// runs in a virtual machine.
func (d *dockerRooms) folders() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.root == "" {
		return []string{containerdRoot}
	}
	return []string{d.root, containerdRoot}
}

func (d *dockerRooms) exclusive() bool { return false }

func (d *dockerRooms) away(ctx context.Context) string { return dockerState(ctx, d.docker).Detail }
