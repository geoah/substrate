package machinelink

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/machine"
)

// Program is a build of the agent for one system.
type Program struct {
	SHA256 string // lowercase hex
	Size   int64
	Open   func() (io.ReadCloser, error)
}

// Programs finds the agent's build for a system, by Go's names for them.
type Programs func(goos, goarch string) (Program, error)

// installed is an agent that runs on a machine.
type installed struct {
	program string
	socket  string
	// waiting says that an earlier program still runs because commands do.
	waiting bool
}

// Times of an installation. Tests shorten them.
var (
	startLimit  = 30 * time.Second
	replaceLook = 5 * time.Minute
)

// names keeps an agent's folder and service apart from those of other servers
// and providers on the same machine. It is short because a socket's path is.
var names = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

var hexDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Open signs in, brings the agent there up to date, starts it if it does not
// run and returns the Link to it. ctx bounds all that, an upload included.
//
// name is the agent's own on that machine: two providers must not share one,
// since a server removes the environments that it does not know. The agent
// outlives the Link. When a newer program could not start because commands were
// running, the Link ends by itself once none are, and the next Open starts it.
func Open(ctx context.Context, c SSHConfig, name string, programs Programs) (machine.Link, error) {
	if !names.MatchString(name) {
		return nil, fmt.Errorf("machinelink: %q cannot name an agent", name)
	}
	s, err := DialSSH(ctx, c)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = s.Close() })
	defer stop()
	at, err := s.install(ctx, name, programs)
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	l, err := s.open(ctx, at.program, at.socket, s.Close)
	if err == nil && !stop() {
		_ = l.Close()
		err = ctx.Err()
	}
	if err != nil {
		_ = s.Close()
		return nil, failed(err, "the agent on the machine does not answer: %s", err)
	}
	if at.waiting {
		go l.endWhenIdle() //nolint:gosec // G118: it lasts as long as the link, not as ctx.
	}
	return l, nil
}

// endWhenIdle closes the link once nothing runs on the machine.
func (l *link) endWhenIdle() {
	tick := time.NewTicker(replaceLook)
	defer tick.Stop()
	for {
		select {
		case <-l.Done():
			return
		case <-tick.C:
		}
		ctx, cancel := context.WithTimeout(context.Background(), pingWait)
		info, err := l.info(ctx)
		cancel()
		if err == nil && info.Commands == 0 && l.http.InFlight() == 0 {
			_ = l.Close()
		}
	}
}

// Every script begins with these lines. $1 is the agent's name. Nothing needs
// more than a POSIX shell and the usual programs.
const common = `
set -eu
umask 077
PATH="$PATH:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
d="$HOME/.substrate-agent/$1"
u="substrate-agent-$1.service"
export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}"
sum() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum
  elif command -v shasum >/dev/null 2>&1; then shasum -a 256
  else openssl dgst -sha256 -r
  fi | cut -c1-64
}
`

const probeScript = common + `
echo "system=$(uname -s)"
echo "machine=$(uname -m)"
echo "uid=$(id -u)"
echo "home=$HOME"
mkdir -p "$d/bin"
echo "free=$(df -Pk "$d" | awk 'NR == 2 { print $(NF - 2) }')"
`

// $2 names the program's file and $3 is its hash.
const lookScript = common + `
if [ -x "$d/bin/$2" ] && [ "$(sum <"$d/bin/$2")" = "$3" ]; then echo "there=yes"; fi
echo "running=$(cat "$d/running" 2>/dev/null || :)"
`

const uploadScript = common + `
# What an upload left that was cut off. Another one may be under way.
find "$d/bin" -name '.new-*' -mmin +60 -exec rm -f {} + 2>/dev/null || :
t=$(mktemp "$d/bin/.new-XXXXXX")
trap 'rm -f "$t"' EXIT
cat >"$t"
if [ "$(sum <"$t")" != "$3" ]; then echo "result=damaged"; exit 0; fi
chmod 700 "$t"
mv -f "$t" "$d/bin/$2"
echo "result=there"
`

// A user service comes back after a restart of the machine and after a crash,
// but only with lingering does it outlive the last session of the user. Where
// that is not to be had, a process of its own at least outlives this session.
//
// A start goes on when its server went away, so the next one can come while it
// runs. They take turns. The lock is on descriptor 9 and ends with the script,
// however that ends, so nothing that stays may inherit it. Without flock, as on
// macOS, it is a file with the script's process. One that a dead script left
// is removed, and two that wait for a dead one could both do that and both go
// on. That needs a script killed at its work and two starts in one moment.
const startScript = common + `
name=$1
i=0
later() {
  if [ "$i" -ge 60 ]; then echo "another start of the agent does not end" >&2; exit 1; fi
  sleep 1
  i=$((i + 1))
}
# The command line of a process. BusyBox's ps cannot be asked for one.
words() {
  if [ -d /proc/self ]; then tr '\000' ' ' <"/proc/$1/cmdline"; else ps -wwo args= -p "$1"; fi 2>/dev/null || :
}
if command -v flock >/dev/null 2>&1; then
  exec 9>"$d/start.lock"
  until flock -n 9; do later; done
else
  echo "$$" >"$d/start.$$"
  trap 'rm -f "$d/start.$$"' EXIT
  until ln "$d/start.$$" "$d/start.pid" 2>/dev/null; do
    p=$(cat "$d/start.pid" 2>/dev/null || echo 0)
    words "$p" | grep -q substrate-agent || rm -f "$d/start.pid"
    later
  done
  trap 'rm -f "$d/start.$$" "$d/start.pid"' EXIT
fi

# Every process whose program is in bin, also one that nothing here knows about.
# To name these paths is not enough: an editor and a container that the agent
# started do that too. grep is there because asking for the program of every
# process takes seconds on a busy machine. The agent's own path comes first on
# its command line, which is all that BusyBox's grep sees of it.
bin=$(cd "$d/bin" && pwd -P)
ours() {
  if [ -d /proc/self ]; then
    echo "/.substrate-agent/$name/bin/" | grep -lF -f - /proc/[0-9]*/cmdline 2>/dev/null | cut -d/ -f3 |
      while read -r p; do
        case $(readlink "/proc/$p/exe" 2>/dev/null || :) in "$bin"/*) echo "$p" ;; esac
      done
  else
    ps -xwwo pid=,comm= | while read -r p program; do
      case $program in "$bin"/* | "$d/bin"/*) echo "$p" ;; esac
    done
  fi
}
# The same program also joins connections to the agent's socket.
serves() {
  for p in $(ours); do
    case $(words "$p") in "$d/bin/$1 agent --state "*) return 0 ;; esac
  done
  return 1
}
if [ "$(cat "$d/running" 2>/dev/null || :)" = "$2" ] && [ -S "$d/agent.sock" ] && serves "$2"; then
  echo "as=before"
  exit 0
fi

systemctl --user stop "$u" >/dev/null 2>&1 9>&- || :
end() { for p in $(ours); do kill "$1" "$p" 2>/dev/null || :; done; }
end -TERM
i=0
while [ -n "$(ours)" ] && [ "$i" -lt 20 ]; do sleep 1; i=$((i + 1)); done
if [ -n "$(ours)" ]; then end -KILL; sleep 1; fi
rm -f "$d/pid" "$d/agent.sock"
echo "$2" >"$d/running"

loginctl enable-linger </dev/null >/dev/null 2>&1 9>&- || :
service() {
  command -v systemctl >/dev/null 2>&1 || return 1
  [ -e "/var/lib/systemd/linger/$(id -un)" ] || return 1
  i=0
  until systemctl --user show-environment >/dev/null 2>&1; do
    [ "$i" -lt 5 ] || return 1
    sleep 1
    i=$((i + 1))
  done
  mkdir -p "$HOME/.config/systemd/user" || return 1
  cat >"$HOME/.config/systemd/user/$u" <<END || return 1
[Unit]
Description=Substrate agent

[Service]
ExecStart=%h/.substrate-agent/$1/bin/$2 agent --state %h/.substrate-agent/$1/state --socket %h/.substrate-agent/$1/agent.sock
Restart=always
RestartSec=5
KillMode=mixed
TimeoutStopSec=20

[Install]
WantedBy=default.target
END
  systemctl --user daemon-reload >/dev/null 2>&1 || return 1
  systemctl --user enable "$u" >/dev/null 2>&1 || return 1
  systemctl --user restart "$u" >/dev/null 2>&1 || return 1
}
if service "$@" 9>&-; then echo "as=service"; exit 0; fi
systemctl --user disable --now "$u" >/dev/null 2>&1 || :

if [ -f "$d/agent.log" ]; then mv -f "$d/agent.log" "$d/agent.log.old"; fi
cd "$HOME"
own=nohup
if command -v setsid >/dev/null 2>&1; then own=setsid; fi
"$own" "$d/bin/$2" agent --state "$d/state" --socket "$d/agent.sock" </dev/null >"$d/agent.log" 2>&1 9>&- &
echo "$!" >"$d/pid"
echo "as=process"
`

const tidyScript = common + `
for f in "$d"/bin/*; do
  case "$f" in "$d/bin/$2") ;; *) rm -f "$f" ;; esac
done
`

const logScript = common + `
if [ -f "$d/pid" ]; then tail -n 20 "$d/agent.log" >&2
else journalctl --user -u "$u" -n 20 --no-pager -o cat >&2
fi
`

// install leaves an agent running on the machine, the given program if it can.
func (s *SSH) install(ctx context.Context, name string, programs Programs) (installed, error) {
	about, err := s.script(ctx, nil, probeScript, name)
	if err != nil {
		return installed{}, err
	}
	if about["uid"] == "0" {
		return installed{}, failed(nil, "sign in as an ordinary user, not as %s: what agents run would have every right on the machine", s.user)
	}
	goos, goarch, err := platform(about["system"], about["machine"])
	if err != nil {
		return installed{}, err
	}
	program, err := programs(goos, goarch)
	if err != nil {
		return installed{}, asError(err, "this server has no agent for %s on %s: %s", goos, goarch, err)
	}
	if !hexDigest.MatchString(program.SHA256) {
		return installed{}, errors.New("machinelink: a program without its hash")
	}
	file := "substrate-sandbox-" + program.SHA256[:16]
	look, err := s.script(ctx, nil, lookScript, name, file, program.SHA256)
	if err != nil {
		return installed{}, err
	}
	if look["there"] != "yes" {
		if err := s.upload(ctx, name, file, program, about["free"]); err != nil {
			return installed{}, err
		}
	}
	folder := about["home"] + "/.substrate-agent/" + name
	at := installed{program: folder + "/bin/" + file, socket: folder + "/agent.sock"}

	commands, err := s.commands(ctx, at)
	switch {
	case err == nil && look["running"] == file:
		return at, nil
	case err == nil && commands > 0:
		at.waiting = true
		return at, nil
	case err == nil, errors.Is(err, errNoAgent), look["running"] == "":
		// None runs, or an older one that has nothing to do.
	// Any other may run commands, which a start would end.
	case errors.Is(err, context.DeadlineExceeded), ctx.Err() != nil:
		return installed{}, failed(err, "the agent on the machine does not answer in time")
	default:
		return installed{}, failed(err, "the agent on the machine does not answer as it should: %s", err)
	}
	if _, err := s.script(ctx, nil, startScript, name, file); err != nil {
		return installed{}, err
	}
	if err := s.waitUntilUp(ctx, name, at); err != nil {
		return installed{}, err
	}
	// Leaves the program that was replaced nowhere. A failure costs disk alone.
	_, _ = s.script(ctx, nil, tidyScript, name, file)
	return at, nil
}

// commands asks a running agent how many commands it runs.
func (s *SSH) commands(ctx context.Context, at installed) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, startLimit)
	defer cancel()
	l, err := s.open(ctx, at.program, at.socket, nil)
	if err != nil {
		return 0, err
	}
	defer l.Close()
	info, err := l.info(ctx)
	return info.Commands, err
}

func (s *SSH) waitUntilUp(ctx context.Context, name string, at installed) error {
	limit, cancel := context.WithTimeout(ctx, startLimit)
	defer cancel()
	for {
		_, err := s.commands(limit, at)
		if err == nil {
			return nil
		}
		select {
		case <-time.After(300 * time.Millisecond):
			continue
		case <-limit.Done():
		}
		if ctx.Err() != nil {
			return failed(err, "the machine did not finish in time")
		}
		log := ""
		if out, err := s.run(ctx, nil, logScript, name); err == nil {
			log = out.stderr
		}
		return failed(err, "the agent does not start on the machine: %s", orText(log, err.Error()))
	}
}

func (s *SSH) upload(ctx context.Context, name, file string, program Program, freeKiB string) error {
	if free, err := strconv.ParseInt(freeKiB, 10, 64); err == nil && free*1024 < program.Size+program.Size/10 {
		return noSpace(s.user, nil)
	}
	source, err := program.Open()
	if err != nil {
		return failed(err, "the server cannot read its copy of the agent")
	}
	defer source.Close()
	out, err := s.script(ctx, source, uploadScript, name, file, program.SHA256)
	if err != nil {
		return err
	}
	if out["result"] != "there" {
		return failed(nil, "the agent arrived damaged on the machine")
	}
	return nil
}

// script is run for a script that has to end well.
func (s *SSH) script(ctx context.Context, stdin io.Reader, script string, args ...string) (map[string]string, error) {
	out, err := s.run(ctx, stdin, script, args...)
	switch {
	case err != nil:
		return nil, err
	case out.err == nil:
		return out.values, nil
	case strings.Contains(out.stderr, "No space left"), strings.Contains(out.stderr, "uota exceeded"):
		return nil, noSpace(s.user, errors.New(out.stderr))
	case strings.Contains(out.stderr, "Permission denied"), strings.Contains(out.stderr, "Read-only"):
		return nil, failed(out.err, "the user %s cannot write to its home folder on the machine", s.user)
	}
	return nil, failed(out.err, "a command failed on the machine: %s", orText(out.stderr, out.err.Error()))
}

func noSpace(user string, err error) error {
	return failed(err, "the disk with the home folder of %s is full. The agent needs some space there", user)
}

// platform turns what uname prints into Go's names.
func platform(system, processor string) (goos, goarch string, err error) {
	goos = map[string]string{"Linux": "linux", "Darwin": "darwin"}[system]
	goarch = map[string]string{"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}[processor]
	if goos == "" || goarch == "" {
		return "", "", failed(nil, "Substrate's agent runs on Linux and macOS with an x86-64 or ARM64 processor. This machine is %s on %s", orText(system, "unknown"), orText(processor, "unknown"))
	}
	return goos, goarch, nil
}
