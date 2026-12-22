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
# databases. `prepare` writes the user's own mise settings, so it refuses a
# home that has some.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

settings="${HOME}/.config/mise/config.toml"
database="${HOME}/postgres"

serve() { # <data directory>
  pg_ctl -D "$1" -l /tmp/postgres.log -w start >/dev/null \
    -o '-c listen_addresses=127.0.0.1 -c unix_socket_directories=/tmp -c max_connections=500'
}

prepare() {
  if [ -e "$settings" ]; then
    echo "sandbox: ${settings} exists. This is for a machine that only works on this tree" >&2
    exit 2
  fi
  mise install
  # Where the database suites find their server and the packages of provider
  # bodies. `mise run` and mise's shims read these settings.
  mise set --global SUBSTRATE_TEST_DATABASE_URL='postgres://postgres:postgres@127.0.0.1:5432/substrate?sslmode=disable' \
    SUBSTRATE_TEST_DATABASE_DISPOSABLE=true SUBSTRATE_TEST_WHEELS="${HOME}/wheels"
  # In the order that the container of a laptop's run sorts in.
  initdb -D "$database" -U postgres --auth=trust --encoding=UTF8 --locale=en_US.UTF-8 >/dev/null
  serve "$database"
  createdb -h 127.0.0.1 -U postgres substrate
  pg_ctl -D "$database" stop >/dev/null
  mise run test:wheels
  mise x -- go mod download all
  # The database suites are built here and run by nobody yet.
  mise x -- go test -count=1 -run '^$' ./... >/dev/null
  # A check may fail on the base branch, and its sandbox is of use all the same.
  mise run ci:changed lint lint-go console console-test apps-web go ||
    echo "sandbox: the checks above fail here. One that only missed its network now fails in every sandbox"
}

# A container's memory is empty after each stop, and a copy takes no second.
start() {
  local data=/dev/shm/postgres
  [ -d "$data" ] || cp -a "$database" "$data"
  pg_ctl -D "$data" status >/dev/null || serve "$data"
}

case "${1:-}" in
prepare | start) "$1" ;;
*)
  echo "usage: $0 prepare|start" >&2
  exit 2
  ;;
esac
