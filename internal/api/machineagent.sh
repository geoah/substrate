#!/bin/sh
# Installs the agent of a Substrate server on this machine, updates it, or
# removes it. The server fills in the three values below when it hands this
# out. docs/machines.md says what it changes on the machine.
set -eu
umask 077

server='@SERVER@'
version='@VERSION@'
programs='@PROGRAMS@'

say() { printf '%s\n' "$*"; }

die() {
  say "$@" >&2
  exit 1
}

has() { command -v "$1" >/dev/null 2>&1; }

usage() {
  cat <<END
Installs the agent of $server on this machine. Run again, it updates it.

  curl -fsSL $server/agent/install.sh | sh -s -- --token TOKEN

  --token TOKEN  The token for this machine, from the Console. It can come in
                 SUBSTRATE_AGENT_TOKEN instead. Without either, this asks for
                 it. An update needs none.
  --name NAME    A name of your choice for a second agent on this machine.
  --uninstall    Stop the agent and remove it.
  --help         Show this.

As root it installs a system service with a user of its own. As any other user
it installs a service of that user.
END
}

options() {
  token=${SUBSTRATE_AGENT_TOKEN:-}
  # Nothing that this starts gets to see it.
  unset SUBSTRATE_AGENT_TOKEN
  name=
  action=install
  while [ $# -gt 0 ]; do
    case $1 in
      --token | --name) [ $# -gt 1 ] || die "$1 needs a value." ;;
    esac
    case $1 in
      --token) token=$2 && shift ;;
      --token=*) token=${1#*=} ;;
      --name) name=$2 && shift ;;
      --name=*) name=${1#*=} ;;
      --uninstall) action=uninstall ;;
      -h | --help) usage && exit 0 ;;
      *) die "There is no option $1. Look at --help." ;;
    esac
    shift
  done
  case $name in
    *[!a-z0-9-]* | -*) die "A name has only small letters, digits and hyphens." ;;
  esac
  [ "${#name}" -le 32 ] || die "A name has 32 characters at most."
}

# places sets where everything is. As root the program and the folder belong to
# root, so that agents cannot change what root reads or starts. Only state,
# token and home belong to the user of the service.
places() {
  agent=substrate-agent${name:+@$name}
  unit=$agent.service
  if [ "$(id -u)" = 0 ]; then
    root=yes
    owner=substrate-agent
    folder=/var/lib/$agent
    folder_in_unit=$folder
    home=/var/lib/substrate-agent/home
    # Where SELinux is on, a service may start a program from here.
    program=/usr/local/bin/$agent
    program_in_unit=$program
    units=/etc/systemd/system
    systemctl_words=systemctl
  else
    root=
    [ -d "${HOME:-}" ] || die "This user has no home folder."
    folder=$HOME/.local/share/$agent
    folder_in_unit=%h/.local/share/$agent
    program=$folder/bin/substrate-sandbox
    program_in_unit=$folder_in_unit/bin/substrate-sandbox
    units=$HOME/.config/systemd/user
    systemctl_words="systemctl --user"
    export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}"
  fi
}

ctl() {
  if [ "$root" ]; then systemctl "$@"; else systemctl --user "$@"; fi
}

# find_program sets arch and the hash of the server's program for it.
find_program() {
  [ "$(uname -s)" = Linux ] || die "The agent needs Linux. This machine runs $(uname -s)."
  arch=$(uname -m)
  case $arch in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
  esac
  hash=
  for p in $programs; do
    case $p in "linux-$arch="*) hash=${p#*=} ;; esac
  done
  [ "$hash" ] || die "This server has no agent program for linux/$arch."
}

need() {
  lacks="$lacks, $1"
  packages="$packages $2"
}

check_tools() {
  lacks=
  packages=
  has git || need git git
  has curl || has wget || need curl curl
  has sha256sum || has shasum || has openssl || need sha256sum coreutils
  if [ "$root" ]; then has useradd || has adduser || need useradd shadow; fi
  if [ "$lacks" ]; then
    say "This machine lacks: ${lacks#, }." >&2
    sudo=
    [ "$root" ] || sudo='sudo '
    if has apt-get; then how="${sudo}apt-get update && ${sudo}apt-get install -y$packages"
    elif has apk; then how="${sudo}apk add$packages"
    elif has dnf; then how="${sudo}dnf install -y$packages"
    elif has zypper; then how="${sudo}zypper install -y$packages"
    elif has pacman; then how="${sudo}pacman -S --needed$packages"
    else die "Install that, then run this command again."
    fi
    die "Install that, then run this command again:
  $how"
  fi
  git=$(git version)
  git=${git#git version }
  major=${git%%.*}
  minor=${git#*.}
  minor=${minor%%[!0-9]*}
  case $major$minor in
    '' | *[!0-9]*) ;;
    *)
      if [ "$major" -lt 2 ] || { [ "$major" = 2 ] && [ "${minor:-0}" -lt 34 ]; }; then
        die "The agent needs Git 2.34 or newer. This machine has $git."
      fi
      ;;
  esac
}

terminal() { (: </dev/tty) 2>/dev/null; }

ask_token() {
  printf 'The token for this machine, from the Console: ' >/dev/tty
  trap 'stty echo </dev/tty; exit 1' INT TERM
  stty -echo </dev/tty
  read -r token </dev/tty || :
  stty echo </dev/tty
  trap - INT TERM
  echo >/dev/tty
}

# check_token looks at whose agent is here. A server removes the environments
# that it does not know, with their drafts, so an agent never changes hands.
# The first two parts of a token say which machine of the Console it is for.
check_token() {
  if [ -z "$token" ] && [ -s "$folder/token" ]; then token=$(cat "$folder/token"); fi
  if [ -z "$token" ] && terminal; then ask_token; fi
  [ "$token" ] || die "This needs the token that the Console shows for this machine:
  curl -fsSL $server/agent/install.sh | sh -s -- --token TOKEN"
  case $token in
    *[!A-Za-z0-9._~+/=-]*) die "The token has characters that no token has. Copy it again." ;;
  esac
  of="$server "
  case $token in *.*.*) of="$server ${token%.*}" ;; esac
  [ -s "$folder/server" ] || return 0
  was=$(cat "$folder/server")
  [ "$was" != "$of" ] || return 0
  if [ "${was%% *}" != "$server" ]; then
    say "The agent on this machine belongs to ${was%% *}." >&2
  else
    say "The agent on this machine belongs to another machine in the Console." >&2
  fi
  die "Install a second one with --name NAME, or remove the first one with --uninstall."
}

make_user() {
  if ! id "$owner" >/dev/null 2>&1; then
    shell=$(command -v nologin || echo /bin/false)
    if has useradd; then
      useradd --system --user-group --no-create-home --home-dir "$home" --shell "$shell" "$owner"
    else
      addgroup -S "$owner"
      adduser -S -D -H -h "$home" -s "$shell" -G "$owner" "$owner"
    fi
  fi
  if grep -q '^docker:' /etc/group; then
    if has usermod; then usermod -aG docker "$owner"; else addgroup "$owner" docker; fi
  fi
}

# put has a file say what comes in, and notes whether it said something else.
put() {
  cat >"$1.new"
  if [ ! -f "$1" ] || [ "$(cat "$1")" != "$(cat "$1.new")" ]; then changed=yes; fi
  mv -f "$1.new" "$1"
}

fetch() {
  if has curl; then curl -fsSL --retry 2 "$1"; else wget -q -O - "$1"; fi
}

sum() {
  if has sha256sum; then sha256sum
  elif has shasum; then shasum -a 256
  else openssl dgst -sha256 -r
  fi | cut -c1-64
}

put_program() {
  if [ -x "$program" ] && [ "$(sum <"$program")" = "$hash" ]; then return; fi
  new=$(mktemp "${program%/*}/.substrate-agent-XXXXXX")
  trap 'rm -f "${new:?}"' EXIT
  fetch "$server/agent/linux-$arch/substrate-sandbox" >"$new" || die "The program could not be downloaded from $server."
  [ "$(sum <"$new")" = "$hash" ] || die "The program is not what the server announced, so it was not installed.
If the server was updated a moment ago, run this command again."
  if [ "$root" ]; then chmod 755 "$new"; else chmod 700 "$new"; fi
  mv -f "$new" "$program"
  trap - EXIT
  changed=yes
}

# A service gets nothing from this shell, so it reads the proxies from a file.
put_proxies() {
  lines=
  for v in HTTPS_PROXY https_proxy HTTP_PROXY http_proxy NO_PROXY no_proxy; do
    eval "x=\${$v:-}"
    [ "$x" ] || continue
    case $x in *[\"\\]*) die "$v has characters that this cannot pass on." ;; esac
    lines="$lines$v=\"$x\"
"
  done
  [ "$lines" ] || return 0
  put "$folder/environment" <<END
$lines
END
}

put_files() {
  if [ "$root" ]; then
    make_user
    (umask 022 && mkdir -p "$folder" "${home%/*}" "${program%/*}")
    mkdir -p "$folder/state" "$home"
    chown "$owner" "$folder/state" "$home"
  else
    mkdir -p "$folder/state" "${program%/*}"
  fi
  put_program
  put "$folder/server" <<END
$of
END
  put "$folder/token" <<END
$token
END
  if [ "$root" ]; then chown "$owner" "$folder/token"; fi
  put_proxies
}

put_unit() {
  (umask 022 && mkdir -p "$units")
  after=
  user=
  target=default.target
  if [ "$root" ]; then
    after="Wants=network-online.target
After=network-online.target"
    user="User=$owner"
    target=multi-user.target
  fi
  put "$units/$unit" <<END
[Unit]
Description=Substrate agent for $server
$after

[Service]
$user
EnvironmentFile=-$folder_in_unit/environment
ExecStart=$program_in_unit agent --state $folder_in_unit/state --connect $server --token-file $folder_in_unit/token
Restart=always
RestartSec=5
# The server refused the token. Only another one helps.
RestartPreventExitStatus=78
KillMode=mixed
TimeoutStopSec=20

[Install]
WantedBy=$target
END
  chmod 644 "$units/$unit"
}

# reach_systemd says whether systemd runs services for this user.
reach_systemd() {
  if ! has systemctl || [ ! -d /run/systemd/system ]; then return 1; fi
  if [ "$root" ]; then
    # Commands that run directly on the machine have their limits from the
    # user's own systemd, and a user without sessions has that with this alone.
    loginctl enable-linger "$owner" >/dev/null 2>&1 || :
    return 0
  fi
  # The services of a user end with their last session, unless this is on.
  loginctl enable-linger </dev/null >/dev/null 2>&1 || :
  i=0
  until ctl show-environment >/dev/null 2>&1; do
    [ "$i" -lt 5 ] || return 1
    sleep 1
    i=$((i + 1))
  done
}

start_service() {
  put_unit
  if [ -z "$changed" ] && ctl is-active --quiet "$unit"; then
    say "The agent runs and is up to date."
    return
  fi
  ctl daemon-reload
  ctl enable --quiet "$unit"
  ctl restart "$unit"
  # A refused token shows within a moment.
  i=0
  while [ "$i" -lt 3 ] && ctl is-active --quiet "$unit"; do
    sleep 1
    i=$((i + 1))
  done
  if ctl is-active --quiet "$unit"; then
    say "The agent runs. The Console shows this machine in a moment."
  elif [ "$(ctl show -p ExecMainStatus "$unit")" = ExecMainStatus=78 ]; then
    die "The server refused the token. Make a new command in the Console and run that."
  else
    say "The agent does not stay up. Its last words:" >&2
    if [ "$root" ]; then journalctl -u "$unit" -n 5 --no-pager -o cat >&2 || :
    else journalctl --user -u "$unit" -n 5 --no-pager -o cat >&2 || :
    fi
    exit 1
  fi
}

show_start() {
  if has systemctl && [ -d /run/systemd/system ]; then
    say "systemd does not run services for this user yet. Allow it once, then run this
command again:
  sudo loginctl enable-linger $(id -un)
Until then you can run the agent yourself:"
  else
    say "This machine has no systemd, so nothing starts the agent. Start it yourself, now
and after each restart and update:"
  fi
  start="'$program' agent --state '$folder/state' --connect $server --token-file '$folder/token'"
  if [ "$root" ]; then say "  su -s /bin/sh $owner -c \"$start\""; else say "  $start"; fi
}

look_at_docker() {
  if ! has docker; then
    say "Docker is not installed. Environments that run in containers need it:
  https://docs.docker.com/engine/install/"
  elif [ -z "$root" ] && ! docker ps >/dev/null 2>&1; then
    say "This user cannot use Docker, or it is not running. If it is running, allow it and
restart the machine:
  sudo usermod -aG docker $(id -un)"
  fi
}

install_agent() {
  find_program
  check_tools
  check_token
  changed=
  say "Substrate agent${version:+ $version} for $server"
  put_files
  say "  program  $program"
  say "  data     $folder"
  if reach_systemd; then
    say "  service  $unit, starts with the machine"
    start_service
    if [ -z "$root" ] && [ ! -e "/var/lib/systemd/linger/$(id -un)" ]; then
      say "It ends when you sign out. Allow it to go on with:
  sudo loginctl enable-linger $(id -un)"
    fi
    say "Look at it with: $systemctl_words status $agent"
  else
    show_start
  fi
  look_at_docker
}

# running says whether the program runs, whoever started it.
running() {
  for p in /proc/[0-9]*; do
    case $(readlink "$p/exe" 2>/dev/null || :) in
      "$program" | "$program (deleted)") return 0 ;;
    esac
  done
  return 1
}

count_drafts() {
  drafts=0
  for p in "$folder"/state/environments/*/tasks/wt-*; do
    [ ! -d "$p" ] || drafts=$((drafts + 1))
  done
}

uninstall_agent() {
  [ -e "$folder" ] || [ -e "$program" ] || [ -e "$units/$unit" ] || die "There is no such agent here: $agent."
  if has systemctl && [ -e "$units/$unit" ]; then
    ctl disable --now "$unit" >/dev/null 2>&1 || :
    rm -f "${units:?}/${unit:?}"
    ctl daemon-reload >/dev/null 2>&1 || :
    ctl reset-failed "$unit" >/dev/null 2>&1 || :
  fi
  if running; then die "The agent still runs. End it, then run this command again."; fi
  rm -f "${program:?}" "${folder:?}/token" "${folder:?}/environment"

  count_drafts
  if [ "$drafts" -gt 0 ]; then
    answer=
    if terminal; then
      printf 'Its environments hold drafts, work that may be nowhere else: %s. Remove them? [y/N] ' "$drafts" >/dev/tty
      read -r answer </dev/tty || :
    fi
    case $answer in
      y | Y | yes) ;;
      *)
        say "The agent is removed. Its environments stay, because they hold drafts: $drafts.
They go on when you install the agent again for the same machine. They are in
  $folder/state"
        return
        ;;
    esac
  fi
  # A setup may have taken away the right to change the folders that it made.
  [ "$root" ] || chmod -R u+rwX "$folder" 2>/dev/null || :
  rm -rf "${folder:?}/state" "${folder:?}/server" "${folder:?}/bin"
  if [ "$root" ]; then forget_user; fi
  # The home of the user that all agents of root share is in the first one's.
  rmdir "$folder" 2>/dev/null || :
  say "The agent and its environments are removed. Remove the machine in the Console too."
  if has docker; then
    say "Docker may still hold images of the environments: docker image ls 'substrate-*'"
  fi
}

# forget_user removes the user when no agent is left that could need it.
forget_user() {
  for p in /var/lib/substrate-agent/server /var/lib/substrate-agent@*/server; do
    [ ! -e "$p" ] || return 0
  done
  if has loginctl; then
    # A user whose own systemd still runs cannot be removed.
    run=/run/user/$(id -u "$owner" 2>/dev/null || echo none)
    loginctl disable-linger "$owner" >/dev/null 2>&1 || :
    loginctl terminate-user "$owner" >/dev/null 2>&1 || :
    i=0
    while [ -d "$run" ] && [ "$i" -lt 20 ]; do
      sleep 1
      i=$((i + 1))
    done
  fi
  rm -rf "${home:?}"
  rmdir "${home%/*}" 2>/dev/null || :
  if has userdel; then userdel "$owner" >/dev/null 2>&1 || :; else deluser "$owner" >/dev/null 2>&1 || :; fi
}

main() {
  options "$@"
  places
  "${action}_agent"
}

# On the last line, so that a download that was cut short does nothing.
main "$@"
