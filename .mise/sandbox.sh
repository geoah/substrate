#!/usr/bin/env bash
#
# Sets a Linux sandbox up to work on this tree without a network.
#
# Why it exists: an agent's sandbox has a network while it is prepared and
# none afterwards (docs/agent-sandbox.md). What the checks read comes from
# mise, the Go proxy, two pnpm workspaces, uv and a GitHub release, and a list
# of it all would fall behind. So `prepare` runs the checks themselves, once
# each, which fetches what they need and fills their build caches.
#
#   .mise/sandbox.sh prepare   once, with a network
#   .mise/sandbox.sh start     before work, in every sandbox made from it
#
# The machine brings mise, git, a C compiler, Python 3.11, Postgres 16 with
# pgvector, the locale en_US.UTF-8 and a /dev/shm with room for the suites'
# databases.
#
# `prepare` ends with the user's own mise settings: the address of a Postgres
# in ~/.substrate-sandbox, which the suites may change as they like, and the
# folder with the packages of provider bodies. So it refuses a machine that has
# such settings, and any that is not Linux. One that failed can run again.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

settings="${MISE_GLOBAL_CONFIG_FILE:-${MISE_CONFIG_DIR:-${XDG_CONFIG_HOME:-${HOME}/.config}/mise}/config.toml}"
home="${HOME}/.substrate-sandbox"
database="${home}/postgres"
# Not Postgres's own: whatever serves there is somebody's.
port=54329

serve() { # <data directory>
  pg_ctl -D "$1" -l /tmp/postgres.log -w start >/dev/null \
    -o "-c port=${port} -c listen_addresses=127.0.0.1 -c unix_socket_directories=/tmp -c max_connections=500"
}

prepare() {
  if [ "$(uname -s)" != Linux ] || [ -e "$settings" ]; then
    echo "sandbox: this is for a Linux machine that only works on this tree, without a ${settings}" >&2
    exit 2
  fi
  mise install
  if [ ! -d "$database" ]; then
    pg_ctl -D "${database}.new" stop >/dev/null 2>&1 || true
    rm -rf "${database}.new"
    # In the order that the container of a laptop's run sorts in.
    initdb -D "${database}.new" -U postgres --auth=trust --encoding=UTF8 --locale=en_US.UTF-8 >/dev/null
    serve "${database}.new"
    createdb -h 127.0.0.1 -p "$port" -U postgres substrate
    pg_ctl -D "${database}.new" stop >/dev/null
    mv "${database}.new" "$database"
  fi
  export SUBSTRATE_TEST_WHEELS="${home}/wheels"
  mise run test:wheels
  # Into a go.sum of its own: this adds the sums of modules that nothing here
  # builds, which `lint:go` then finds too many.
  cp go.mod go.sum /tmp
  mise x -- go mod download -modfile=/tmp/go.mod all
  # The database suites are built here and run by nobody yet.
  mise x -- go test -count=1 -run '^$' ./... >/dev/null
  # A check may fail on the base branch, and its sandbox is of use all the same.
  mise run ci:changed lint lint-go console console-test apps-web go ||
    echo "sandbox: the checks above fail here. One that only missed its network now fails in every sandbox"
  # A later check's reader would take these logs for its own.
  rm -rf "$(git rev-parse --git-path ci-changed)"
  # `mise run` and mise's shims read these settings.
  mise set --global SUBSTRATE_TEST_DATABASE_URL="postgres://postgres:postgres@127.0.0.1:${port}/substrate?sslmode=disable" \
    SUBSTRATE_TEST_DATABASE_DISPOSABLE=true SUBSTRATE_TEST_WHEELS="$SUBSTRATE_TEST_WHEELS"
}

# A container's memory is empty after each stop, and a copy takes no second.
start() {
  local data=/dev/shm/postgres
  if [ ! -d "$data" ]; then
    rm -rf "${data}.new"
    cp -a "$database" "${data}.new"
    mv "${data}.new" "$data"
  fi
  pg_ctl -D "$data" status >/dev/null || serve "$data"
}

case "${1:-}" in
prepare | start) "$1" ;;
*)
  echo "usage: $0 prepare|start" >&2
  exit 2
  ;;
esac
