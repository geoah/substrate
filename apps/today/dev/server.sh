#!/usr/bin/env bash
#
# The dev server Substrate Today is tried against: this tree's `mise run
# dev:*` substrate, with the packages the app reads added and two
# repositories registered. One holds the invented day (seed.py); the other is
# empty, for rehearsing a migration into it.
#
#   apps/today/dev/server.sh up        start it; on a fresh one, set it up and seed the day
#   apps/today/dev/server.sh restart   rebuild (kinds/ is embedded in the binary) and add its packages again
#   apps/today/dev/server.sh reset     drop the database and start over: new repositories, new tokens
#   apps/today/dev/server.sh stop
#
# What it leaves in .dev/ (ignored by git): today-dev.env with the server,
# both repositories and a token for each, and a substratectl config for each.
#
# Beside the server it runs a stand-in chat workspace (chat.py) on port 8197
# (TODAY_DEV_CHAT_PORT), and points the Slack provider of day.localhost at
# it, so a chat ask can be answered from the app with no real workspace.
#
# It keeps a Postgres container of its own and port 8098, so it never shares
# a database server's connections with the other trees' dev servers. Both are
# overridable as `mise run dev:up`'s are (SUBSTRATE_DEV_PORT,
# SUBSTRATE_DEV_DB_CONTAINER, SUBSTRATE_DEV_DB_PORT).
set -euo pipefail

cd "$(dirname "$0")/../../.."

export SUBSTRATE_DEV_PORT="${SUBSTRATE_DEV_PORT:-8098}"
export SUBSTRATE_DEV_DB_CONTAINER="${SUBSTRATE_DEV_DB_CONTAINER:-substrate-dev-db-today}"
export SUBSTRATE_DEV_DB_PORT="${SUBSTRATE_DEV_DB_PORT:-5443}"
# The tasks package is published by an app, not the binary: a local server
# reads its authority document from a file (apps/tasks/README.md).
export SUBSTRATE_INSECURE_AUTHORITY_DOCS="substrate.reamde.dev=$PWD/.dev/authority/authority.json"

# A function body reaches this machine only where the sandbox is told it
# may, and the stand-in chat workspace is on the loopback. macOS confines
# nothing, so this is for a Linux box.
#
# IT OPENS EVERY PORT ON 127.0.0.1, NOT THE STAND-IN'S ALONE, to every
# function body on this server that declares a network permission: the
# setting is a list of addresses and CIDRs and takes no port
# (internal/egress ParseAllow drops `127.0.0.1:8197` as no address at all,
# and the boot warns). So a body here can also reach whatever else listens
# on this machine's loopback: other trees' dev servers, a database published
# there. That is why this is a dev box's setting and never a deployment's.
# Set SUBSTRATE_SANDBOX_EGRESS_ALLOW to something else to keep it shut, and
# the chat stand-in then goes unmirrored on Linux.
export SUBSTRATE_SANDBOX_EGRESS_ALLOW="${SUBSTRATE_SANDBOX_EGRESS_ALLOW:-127.0.0.1}"
export TODAY_DEV_CHAT_PORT="${TODAY_DEV_CHAT_PORT:-8197}"

readonly SERVER="http://localhost:${SUBSTRATE_DEV_PORT}"
readonly ENV_FILE=".dev/today-dev.env"
readonly PASSWORD="devpassword1"
readonly PACKAGES=(routines health tasks today)
readonly CHAT="http://127.0.0.1:${TODAY_DEV_CHAT_PORT}"
readonly CHAT_PROVIDER="providers.substrate.reamde.dev/slack"
readonly CHAT_PID=".dev/today-chat.pid"
readonly CHAT_LOG=".dev/today-chat.log"
# By its full path, so the running stand-in's command line says whose it is.
readonly CHAT_SCRIPT="$PWD/apps/today/dev/chat.py"

# The Slack provider's sync declares Python 3.11 in its body, and the server
# builds a body's environment on the python3 its PATH finds. Where that one
# is older (macOS ships 3.9) uv is asked for a newer one it already holds,
# and its directory goes first on the PATH the server starts with.
newer_python() {
	python3 -c 'import sys; sys.exit(sys.version_info < (3, 11))' 2>/dev/null && return 0
	local uv found
	uv="$(mise which uv 2>/dev/null)" || return 0
	found="$("$uv" python find '>=3.11' 2>/dev/null)" || return 0
	[ -x "$found" ] || return 0
	PATH="$(dirname "$found"):${PATH}"
	export PATH
}
newer_python
# Adding them again brings each up to the tree: the ones the binary ships
# (routines, health, today) to what it embeds, and the tasks package to a
# NEW version of its authority document. A version's bytes never change:
# after an edit to apps/tasks/package under a version this server already
# holds, only `reset` takes it.

authority() {
	.mise/python.sh .mise/closures.py --out .dev/authority --authority substrate.reamde.dev tasks >/dev/null
}

ctl() {
	local config="$1"
	shift
	SUBSTRATECTL_CONFIG="$PWD/.dev/$config" bin/substratectl "$@"
}

token() {
	awk '$1 == "token:" { print $2; exit }' ".dev/$1"
}

add_packages() {
	local config="$1" package
	shift
	for package in "$@"; do
		ctl "$config" add "substrate.reamde.dev/$package" >/dev/null
	done
}

# The dev server holds no model key, so a run of the preparer would only
# fail. An install writes the shipped trigger whole, enabled, so it is turned
# off again after every add. TODAY_DEV_ASSISTANT=1 leaves it on.
assistant_off() {
	[ "${TODAY_DEV_ASSISTANT:-}" = 1 ] && return 0
	local config
	for config in ctl.yaml ctl-rehearsal.yaml; do
		curl -fsS -o /dev/null -X PATCH \
			-H "Authorization: Bearer $(token "$config")" -H "Content-Type: application/json" \
			-d '{"properties": {"enabled": false}}' \
			"${SERVER}/api/v1/substrate.reamde.dev/core/trigger/today-preparer-on-preparation"
	done
}

# The stand-in is a process of this script's own, beside the server: started
# before it, so the provider's scheduled sync finds it, and stopped with it.
#
# chat_pid prints the pid of THIS TREE'S running stand-in and fails if there
# is none. A pid is not an identity: the file outlives a reboot or a crash,
# and the kernel hands the number to whatever starts next, which a bare
# `kill` of it would then stop. The process is the stand-in only where its
# command line is this tree's chat.py serving, which is how chat_start
# starts it (dev.sh holds the server's own pid file the same way).
chat_pid() {
	[ -f "$CHAT_PID" ] || return 1
	local pid args
	pid="$(cat "$CHAT_PID" 2>/dev/null || true)"
	case "$pid" in '' | *[!0-9]*) return 1 ;; esac
	args="$(ps -ww -p "$pid" -o args= 2>/dev/null || true)"
	case "$args" in *"${CHAT_SCRIPT} serve"*) ;; *) return 1 ;; esac
	echo "$pid"
}

chat_ours() {
	chat_pid >/dev/null
}

chat_start() {
	chat_ours && return 0
	if curl -fsS "${CHAT}/__chat/healthz" >/dev/null 2>&1; then
		echo "today dev: something else answers on ${CHAT} and it is not this tree's stand-in; set TODAY_DEV_CHAT_PORT" >&2
		return 1
	fi
	mkdir -p .dev
	nohup python3 "$CHAT_SCRIPT" serve >>"$CHAT_LOG" 2>&1 &
	echo $! >"$CHAT_PID"
	local _
	for _ in $(seq 1 50); do
		curl -fsS "${CHAT}/__chat/healthz" >/dev/null 2>&1 && return 0
		sleep 0.1
	done
	echo "today dev: the chat stand-in did not come up; tail ${CHAT_LOG}" >&2
	return 1
}

chat_stop() {
	local pid
	if pid="$(chat_pid)"; then
		kill "$pid" 2>/dev/null || true
	elif [ -f "$CHAT_PID" ]; then
		echo "today dev: ${CHAT_PID} names no running stand-in of this tree's (pid $(cat "$CHAT_PID" 2>/dev/null)); nothing was stopped" >&2
	fi
	rm -f "$CHAT_PID"
}

# The Slack provider added (again brings it up to the tree, as for the other
# packages), pointed at the stand-in, and mirrored. A server that cannot take
# the provider is still a dev server: this says why and goes on without chat.
chat_connect() {
	local said
	if ! chat_ours; then
		echo "today dev: the chat stand-in is not running, so there is no chat to try" >&2
		return 0
	fi
	if ! said="$(ctl ctl.yaml add "$CHAT_PROVIDER" 2>&1)"; then
		echo "today dev: the Slack provider was not added, so there is no chat to try: ${said}" >&2
		return 0
	fi
	python3 apps/today/dev/chat.py connect || echo "today dev: the chat stand-in is not connected" >&2
}

setup() {
	mise run build:cli >/dev/null
	local name config
	for name in day rehearsal; do
		config="ctl-$name.yaml"
		[ "$name" = day ] && config="ctl.yaml"
		printf '%s\n' "$PASSWORD" | ctl "$config" register --server "$SERVER" --repository "$name" --skip-totp --password-stdin >/dev/null
		add_packages "$config" "${PACKAGES[@]}"
	done
	# The day's meetings need a calendar; the rehearsal repository takes
	# whatever a migration brings.
	ctl ctl.yaml apply -f apps/today/dev/calendar.yaml >/dev/null
	cat >"$ENV_FILE" <<ENV
# The Today dev server (apps/today/dev/README.md). Disposable: \`apps/today/dev/server.sh reset\` makes new tokens.
TODAY_DEV_SERVER=${SERVER}
# The invented day (apps/today/dev/seed.py).
TODAY_DEV_REPOSITORY=day.localhost
TODAY_DEV_TOKEN=$(token ctl.yaml)
TODAY_DEV_CTL=$PWD/.dev/ctl.yaml
# An empty repository with the same packages, for rehearsing a migration.
TODAY_REHEARSAL_REPOSITORY=rehearsal.localhost
TODAY_REHEARSAL_TOKEN=$(token ctl-rehearsal.yaml)
TODAY_REHEARSAL_CTL=$PWD/.dev/ctl-rehearsal.yaml
# Both passwords are ${PASSWORD}; the second factor is off.
# The stand-in chat workspace the day repository's Slack provider mirrors (apps/today/dev/chat.py).
TODAY_DEV_CHAT=${CHAT}
ENV
	assistant_off
	python3 apps/today/dev/seed.py
	# After the day is written, never before: with the Slack provider held,
	# core's mapping from a Slack member onto a contact is in force, and the
	# server then refuses a contact created under an id its writer chose,
	# which is how the seed writes its people. Connected afterwards, each
	# member is linked to the seed's contact of the same address.
	chat_connect
	echo "today dev: ${SERVER}, repositories day.localhost (seeded) and rehearsal.localhost (empty); tokens in ${ENV_FILE}"
}

case "${1:-}" in
up)
	mkdir -p .dev
	authority
	chat_start || true
	mise run dev:up
	if [ -f "$ENV_FILE" ]; then
		chat_connect
	else
		setup
	fi
	;;
restart)
	authority
	chat_start || true
	mise run dev:restart
	mise run build:cli >/dev/null
	add_packages ctl.yaml "${PACKAGES[@]}"
	add_packages ctl-rehearsal.yaml "${PACKAGES[@]}"
	ctl ctl.yaml apply -f apps/today/dev/calendar.yaml >/dev/null
	assistant_off
	chat_connect
	echo "today dev: restarted, and the packages added again"
	;;
reset)
	# Before the wipe, which removes .dev/ and with it the stand-in's pid.
	chat_stop
	mise run dev:wipe
	mkdir -p .dev
	authority
	chat_start || true
	mise run dev:up
	setup
	;;
stop)
	mise run dev:stop
	chat_stop
	;;
*)
	echo "usage: $0 up|restart|reset|stop" >&2
	exit 2
	;;
esac
