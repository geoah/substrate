package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/geoah/substrate/internal/machine"
)

const (
	imageLimit = 45 * time.Minute
	// dockerPatience is how long Docker has for a short answer. One that hangs
	// takes calls and never answers them.
	dockerPatience  = 10 * time.Second
	baseImagePrefix = "substrate-base:"
	baseAgentLabel  = "dev.reamde.substrate.agent"
)

// machineImages gets the images that environments are prepared from: the one
// that the owner names, with the packages of the environment and with what
// every sandbox needs.
type machineImages struct {
	owner  string // names this agent's containers and tags
	recipe string // names the default image
	docker func() dockerCLI
	bridge func(ctx context.Context) (string, error) // names the network to build in
	turn   chan struct{}                             // held by one at a time, as two environments can want the same
	untidy atomic.Bool                               // an image may be there that no environment uses
}

// imageNeeds names what an image lacks for a sandbox. It runs as the sandbox's
// user.
const imageNeeds = `set -u
lacks=
version=$(git --version 2>/dev/null) || version=
version=${version#git version }
major=${version%%.*} rest=${version#*.}
minor=${rest%%[!0-9]*}
if [ -z "$version" ]; then lacks="$lacks git"
elif [ "$major" -lt 2 ] || { [ "$major" -eq 2 ] && [ "$minor" -lt 34 ]; }; then lacks="$lacks git-2.34"; fi
[ -x /usr/bin/timeout ] && [ -x /bin/sleep ] || lacks="$lacks coreutils"
grep -q '^[^:]*:[^:]*:65532:' /etc/passwd 2>/dev/null && [ -w "${HOME:-/}" ] || lacks="$lacks user"
if [ -d /workspace ] && [ -w /workspace ]; then
  [ -z "$(ls -A /workspace)" ] || lacks="$lacks empty-workspace"
else lacks="$lacks workspace"; fi
echo "needs:$lacks"`

// imageBuild adds the packages in $@ and what else a sandbox needs, as root.
// When they cannot be installed together it tries each alone and names those
// that fail.
const imageBuild = `set -u
if command -v apt-get >/dev/null; then
  export DEBIAN_FRONTEND=noninteractive
  apt-get -q update || exit 90
  add() { apt-get -q install -y --no-install-recommends "$@"; }
elif command -v apk >/dev/null; then
  add() { apk add --no-cache "$@"; }
elif command -v dnf >/dev/null; then
  add() { dnf install -y "$@"; }
elif command -v microdnf >/dev/null; then
  add() { microdnf install -y "$@"; }
elif command -v yum >/dev/null; then
  add() { yum install -y "$@"; }
elif command -v zypper >/dev/null; then
  add() { zypper --non-interactive install --no-recommends "$@"; }
elif command -v pacman >/dev/null; then
  pacman -Sy --noconfirm || exit 90
  add() { pacman -S --noconfirm --needed "$@"; }
else
  add() { return 1; }
  if [ $# -gt 0 ] || ! command -v git >/dev/null; then exit 91; fi
fi
if ! command -v git >/dev/null; then add git ca-certificates || exit 93; fi
if [ $# -gt 0 ] && ! add "$@"; then
  for name; do add "$name" >/dev/null 2>&1 || echo "package-failed: $name"; done
  exit 92
fi
rm -rf /var/lib/apt/lists/* /var/cache/apt/archives/*.deb /var/cache/dnf /var/cache/yum
if ! grep -q '^[^:]*:[^:]*:65532:' /etc/passwd; then
  echo 'sandbox:x:65532:65532:Sandbox:/home/sandbox:/bin/sh' >> /etc/passwd
  grep -q '^[^:]*:[^:]*:65532:' /etc/group || echo 'sandbox:x:65532:' >> /etc/group
fi
home=$(sed -n 's/^[^:]*:[^:]*:65532:[^:]*:[^:]*:\([^:]*\):.*/\1/p' /etc/passwd | head -n 1)
case $home in
  /?*) mkdir -p "$home" && chown 65532:65532 "$home" ;;
  *) exit 94 ;;
esac
mkdir -p /workspace && chown 65532:65532 /workspace || exit 94
exit 0`

func wantedPackages(e machine.Environment) []string {
	return slices.Compact(slices.Sorted(slices.Values(e.Packages)))
}

// key names the settings that an image is made from.
func (m *machineImages) key(e machine.Environment) string {
	if onHost(e) {
		return hostImage
	}
	from := e.Image
	if from == "" {
		from = m.recipe
	}
	raw, _ := json.Marshal([]any{from, wantedPackages(e), imageBuild})
	return digest(raw)
}

// has tells whether Docker holds the image.
func (m *machineImages) has(ctx context.Context, id string) bool {
	if id == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, dockerPatience)
	defer cancel()
	found, err := m.inspect(ctx, id)
	return err == nil && found == id
}

func (m *machineImages) inspect(ctx context.Context, name string) (string, error) {
	var out bytes.Buffer
	if err := m.docker()(ctx, nil, nil, &out, io.Discard, "image", "inspect", "--format={{.Id}}", name); err != nil {
		return "", err
	}
	id := strings.TrimSpace(out.String())
	if !imageID.MatchString(id) {
		return "", errSandbox
	}
	return id, nil
}

// find looks for an image that an agent of this machine made. Each agent has a
// tag of its own on it, so that it stays until none of them uses it.
func (m *machineImages) find(ctx context.Context, tag string) string {
	if id, err := m.inspect(ctx, tag+"-"+m.owner); err == nil {
		return id
	}
	var out bytes.Buffer
	if m.docker()(ctx, nil, nil, &out, io.Discard, "image", "ls", "--no-trunc", "--quiet", "--filter=reference="+tag+"-*") != nil {
		return ""
	}
	id, _, _ := strings.Cut(out.String(), "\n")
	if !imageID.MatchString(id) || m.docker()(ctx, nil, nil, io.Discard, io.Discard, "tag", id, tag+"-"+m.owner) != nil {
		return ""
	}
	return id
}

// pull gets an image from its registry, or takes the one on the machine.
func (m *machineImages) pull(ctx context.Context, name string) (id, log string, err error) {
	var pulled error
	var said excerpt
	if !imageID.MatchString(name) {
		// An image that was built on the machine is in no registry.
		pulled = m.docker()(ctx, nil, nil, &said, &said, "pull", "--quiet", name)
	}
	if id, err = m.inspect(ctx, name); err == nil {
		return id, "", nil
	}
	if ctx.Err() != nil {
		return "", "", context.Cause(ctx)
	}
	if state := dockerState(ctx, m.docker()); !state.Available {
		return "", "", errors.New(state.Detail)
	}
	if diskFull(&said) {
		return "", "", errDisk
	}
	name, _, _ = strings.Cut(name, "@")
	if pulled != nil {
		return "", said.last(maxPreparationLog), fmt.Errorf("the container image %s cannot be downloaded: %s", name, lastLine(said.last(1<<10)))
	}
	return "", "", fmt.Errorf("the container image %s is not on this machine", name)
}

// diskFull knows the words of the system and those of APT.
func diskFull(said *excerpt) bool {
	text := strings.ToLower(said.last(excerptTail))
	return strings.Contains(text, "no space left on device") || strings.Contains(text, "enough free space in")
}

// load gets the environment's image and hands over its ID, or answers with the
// output that shows why it cannot. Nothing removes the image before take has
// noted it.
func (m *machineImages) load(ctx context.Context, e machine.Environment, say func(string), take func(id string)) (log string, err error) {
	select {
	case m.turn <- struct{}{}:
	default:
		say("Waiting for the image of another environment.")
		select {
		case m.turn <- struct{}{}:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	defer func() { <-m.turn }()
	ctx, cancel := context.WithTimeout(ctx, imageLimit)
	defer cancel()
	defer stopReason(ctx, &err)
	id, log, err := m.get(ctx, e, say)
	if err == nil {
		take(id)
	}
	return log, err
}

func (m *machineImages) get(ctx context.Context, e machine.Environment, say func(string)) (id, log string, err error) {
	name, packages := cmp.Or(e.Image, defaultName), wantedPackages(e)
	var base string
	if e.Image == "" {
		base, log, err = m.loadDefault(ctx, say)
	} else {
		say("Downloading the container image " + name + ".")
		base, log, err = m.pull(ctx, name)
	}
	if err != nil {
		return "", log, err
	}
	lacks, err := m.lacks(ctx, base)
	if err != nil {
		return "", "", err
	}
	if lacks == "" && len(packages) == 0 {
		return base, "", nil
	}
	if strings.Contains(lacks, "empty-workspace") {
		return "", "", fmt.Errorf("the container image %s has files in /workspace, where the repository goes", name)
	}
	raw, err := json.Marshal([]any{base, packages, imageBuild})
	if err != nil {
		return "", "", err
	}
	tag := baseImagePrefix + digest(raw)[:32]
	if id := m.find(ctx, tag); id != "" {
		return id, "", nil
	}
	if len(packages) > 0 {
		say("Installing system packages: " + strings.Join(packages, ", ") + ".")
	} else {
		say("Adding to the container image what a sandbox needs.")
	}
	return m.build(ctx, name, base, tag, packages)
}

// lacks asks an image what a sandbox needs that it has not.
func (m *machineImages) lacks(ctx context.Context, id string) (string, error) {
	var out, said excerpt
	err := m.docker()(ctx, nil, nil, &out, &said, "run", "--rm", "--pull=never", "--network=none", "--no-healthcheck", "--cap-drop=ALL",
		"--security-opt=no-new-privileges", "--label="+baseAgentLabel+"="+m.owner, "--user=65532:65532", "--entrypoint=/bin/sh", id, "-c", imageNeeds)
	answer, ok := strings.CutPrefix(lastLine(out.last(1<<10)), "needs:")
	if err != nil || !ok {
		return "", fmt.Errorf("the container image cannot run a shell on this machine: %s", lastLine(said.last(1<<10)))
	}
	return strings.TrimSpace(answer), nil
}

// make runs a script as root in a container of an image and keeps its files as
// another one, with the settings that the first has for its environment. The
// script needs Docker's usual capabilities for a package manager, and sees
// nothing of a repository. If it fails the error is its exitCode.
func (m *machineImages) make(ctx context.Context, from, tag, script string, args, changes []string) (id string, said *excerpt, err error) {
	container := "substrate-base-" + m.owner
	network, err := m.bridge(ctx)
	if err != nil {
		return "", &excerpt{}, err
	}
	remove := func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		_ = m.docker()(ctx, nil, nil, io.Discard, io.Discard, "rm", "--force", "--volumes", container)
	}
	remove()
	defer remove()
	said = &excerpt{}
	failed := func(err error) error {
		var exit interface{ ExitCode() int }
		switch {
		case ctx.Err() != nil:
			return context.Cause(ctx)
		case diskFull(said):
			return errDisk
		case errors.As(err, &exit):
			return exitCode(exit.ExitCode())
		}
		return errSandbox
	}
	run := []string{
		"run", "--pull=never", "--name=" + container, "--label=" + baseAgentLabel + "=" + m.owner, "--network=" + network, "--no-healthcheck",
		"--security-opt=no-new-privileges", "--user=0:0", "--workdir=/", "--log-driver=none", "--entrypoint=/bin/sh", from, "-c", script, "sandbox",
	}
	if err := m.docker()(ctx, nil, nil, said, said, append(run, args...)...); err != nil {
		return "", said, failed(err)
	}
	commit := []string{"commit"}
	for _, name := range proxyVariables {
		// The script may use the proxy. The image must not hold its password.
		commit = append(commit, "--change=ENV "+name+"=")
	}
	for _, change := range slices.Concat(changes, []string{"USER 65532:65532", "WORKDIR /workspace", "ENTRYPOINT []", `CMD ["/bin/sh"]`}) {
		commit = append(commit, "--change="+change)
	}
	var out bytes.Buffer
	if err := m.docker()(ctx, nil, nil, &out, said, append(commit, container, tag+"-"+m.owner)...); err != nil {
		if err = failed(err); !errors.Is(err, errDisk) && ctx.Err() == nil {
			err = errSandbox
		}
		return "", said, err
	}
	if id = strings.TrimSpace(out.String()); !imageID.MatchString(id) {
		return "", said, errSandbox
	}
	return id, said, nil
}

// build adds system packages, and what a sandbox needs, to an image.
func (m *machineImages) build(ctx context.Context, name, base, tag string, packages []string) (id, log string, err error) {
	id, said, err := m.make(ctx, base, tag, imageBuild, packages, nil)
	log = said.last(maxPreparationLog)
	var exit exitCode
	if errors.As(err, &exit) {
		switch exit {
		case 90:
			return "", log, errors.New("the list of system packages cannot be downloaded")
		case 91:
			return "", log, fmt.Errorf("the container image %s has no package manager that Substrate knows. Choose an image that has Git and the packages", name)
		case 92:
			var failed []string
			for line := range strings.Lines(said.last(excerptTail)) {
				if p, ok := strings.CutPrefix(strings.TrimSpace(line), "package-failed: "); ok {
					failed = append(failed, p)
				}
			}
			switch len(failed) {
			case 0:
				return "", log, fmt.Errorf("the system packages %s cannot be installed together", strings.Join(packages, ", "))
			case 1:
				return "", log, fmt.Errorf("the system package %s cannot be installed. Check its name for %s", failed[0], name)
			}
			return "", log, fmt.Errorf("the system packages %s cannot be installed. Check their names for %s", strings.Join(failed, ", "), name)
		case 93:
			return "", log, fmt.Errorf("Git cannot be installed in the container image %s", name) //nolint:staticcheck,revive // ST1005: a name.
		case 94:
			return "", log, fmt.Errorf("the container image %s has no place for the sandbox's user", name)
		}
		return "", log, fmt.Errorf("the container image %s cannot be changed", name)
	}
	if err != nil {
		return "", log, err
	}
	lacks, err := m.lacks(ctx, id)
	if err == nil && lacks != "" {
		err = fmt.Errorf("the container image %s cannot be used, it still needs: %s", name, lacks)
	}
	if err != nil {
		_ = m.docker()(ctx, nil, nil, io.Discard, io.Discard, "image", "rm", tag+"-"+m.owner)
		return "", log, err
	}
	return id, log, nil
}

// tidy removes the images that this agent made and that nothing uses. What was
// downloaded stays, as it may serve others on this machine. While an image is
// being made it does nothing, and whoever made that calls it again.
func (m *machineImages) tidy(ctx context.Context, uses func(tag, id string) bool) {
	m.untidy.Store(true)
	for m.untidy.Load() {
		select {
		case m.turn <- struct{}{}:
		default:
			return
		}
		if m.untidy.Swap(false) {
			m.removeUnused(ctx, uses)
		}
		<-m.turn
	}
}

func (m *machineImages) removeUnused(ctx context.Context, uses func(tag, id string) bool) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var out bytes.Buffer
	if m.docker()(ctx, nil, nil, &out, io.Discard, "image", "ls", "--no-trunc", "--format={{.ID}} {{.Repository}}:{{.Tag}}",
		"--filter=reference="+defaultImagePrefix+"*-"+m.owner, "--filter=reference="+baseImagePrefix+"*-"+m.owner) != nil {
		return
	}
	for line := range strings.Lines(out.String()) {
		id, tag, ok := strings.Cut(strings.TrimSpace(line), " ")
		if ok && !uses(strings.TrimSuffix(tag, "-"+m.owner), id) {
			_ = m.docker()(ctx, nil, nil, io.Discard, io.Discard, "image", "rm", tag)
		}
	}
}

func lastLine(text string) string {
	text = strings.TrimSpace(text)
	return strings.TrimSpace(text[strings.LastIndexByte(text, '\n')+1:])
}

// noDocker is the state of a machine without the docker program.
const noDocker = "Docker is not installed on this machine."

// dockerState tells whether Docker works for this user, and what to do if not.
func dockerState(ctx context.Context, docker dockerCLI) machine.RuntimeState {
	ctx, cancel := context.WithTimeout(ctx, dockerPatience)
	defer cancel()
	var out, said excerpt
	err := docker(ctx, nil, nil, &out, &said, "version", "--format={{.Server.Version}}")
	if err == nil {
		return machine.RuntimeState{Available: true, Version: lastLine(out.last(128))}
	}
	text := said.last(2 << 10)
	low := strings.ToLower(text)
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return machine.RuntimeState{Detail: noDocker}
	case strings.Contains(low, "permission denied"):
		return machine.RuntimeState{Detail: "Docker is installed, but this user may not use it. Add it to the docker group."}
	case ctx.Err() != nil:
		return machine.RuntimeState{Detail: "Docker is installed, but it does not answer."}
	case strings.Contains(low, "cannot connect") || strings.Contains(low, "failed to connect") || strings.Contains(low, "is the docker daemon running"):
		return machine.RuntimeState{Detail: "Docker is installed, but it is not running. Start it."}
	}
	return machine.RuntimeState{Detail: "Docker is installed, but it does not work: " + lastLine(text)}
}

// dockerSize is what Docker's machine has, which may be a virtual one.
func dockerSize(ctx context.Context, docker dockerCLI) (cpus int, memory uint64, err error) {
	var out bytes.Buffer
	if err := docker(ctx, nil, nil, &out, io.Discard, "info", "--format={{.NCPU}} {{.MemTotal}}"); err != nil {
		return 0, 0, err
	}
	if n, err := fmt.Sscan(out.String(), &cpus, &memory); err != nil || n != 2 || cpus < 1 || memory == 0 {
		return 0, 0, errSandbox
	}
	return cpus, memory, nil
}
