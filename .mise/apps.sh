#!/usr/bin/env bash
#
# The apps' release and their site: `mise run apps:release [channel] [app…]`
# and `mise run apps:site` are the two subcommands here
# (docs/plans/app-kit.md §9). Every app is named once by its apps/<app>/
# app.json, and nothing below knows an app by name. The platforms' builds
# are .mise/apple.sh and .mise/apps-android.sh, sourced; this file orders
# them:
#
#   1. one publisher at a time: a lease, taken with a conditional write
#      (lease_take), and the published state read after it, which stops a
#      stable version another commit already published (stable_unpublished);
#   2. every selected app built and checked on every platform it has a UI
#      for, from one commit under one version (build_all); nothing goes up
#      before all of them passed;
#   3. the artifacts staged under each feed's releases/<build>/, immutable
#      (stage_upload);
#   4. the site (site_build, site_publish): new closures only after the
#      server's own check admits them, closures before the authority
#      document and the document last;
#   5. each app activated last and alone (activate): its release.json, then
#      the feeds installed apps read today, at the addresses they read. A
#      run that stops after its build started going up says which apps and
#      feeds it made current and the command that resumes it
#      (release_report).
#
# A rerun of a staged build (SUBSTRATE_APPS_RELEASE_BUILD=<build>) builds
# nothing: it checks the staged files against their digests and carries on
# where the last run stopped, reading what is published before each write.
#
# SUBSTRATE_APPS_RELEASE_DRY_RUN=1 runs every step against build/apps: the
# release folder, the site and the lease are directories under
# build/apps/dry-run, which persist between dry runs so a rerun and a
# conflict can be tried, and nothing is written anywhere else, the closures'
# lock files included. Its stages are kept apart, under
# build/apps/dry-run/staged, and a stage records the mode it was built in, so
# a release never resumes one. The one function that writes to a bucket
# (upload) and the one that signs a request (s3) refuse to run in a dry run.
# SUBSTRATE_APPS_RELEASE_DRY_RUN=strict is a dry run in which nothing stands
# in for a build: an Apple app that does not archive unsigned fails it,
# where a dry run's =1 stands a placeholder in.
#
# Every invocation works in its own directory under build/apps/runs, removed
# when it exits, so two invocations in one checkout share no working file;
# what they do share (a build's stage, the builds' outputs) is held by
# local_lock.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
APPS_DIR="$ROOT/apps"
WORK="$ROOT/build/apps"
DRY="${SUBSTRATE_APPS_RELEASE_DRY_RUN:-}"
if [ -n "$DRY" ]; then
	# A dry run carries no credential, so no path through it can use one:
	# not the bucket's key, not App Store Connect's, and not the Android
	# release key or the certificates it is checked against, which a dry run
	# replaces with a key of its own (android_dry_key).
	unset AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_SESSION_TOKEN \
		SUBSTRATE_APPLE_ASC_KEY_PATH SUBSTRATE_APPLE_ASC_KEY_ID SUBSTRATE_APPLE_ASC_ISSUER_ID \
		SUBSTRATE_ANDROID_KEYSTORE SUBSTRATE_ANDROID_KEYSTORE_PASSWORD SUBSTRATE_ANDROID_KEY_ALIAS \
		SUBSTRATE_ANDROID_KEY_PASSWORD SUBSTRATE_ANDROID_CERT_SHA256 SUBSTRATE_ANDROID_PREVIOUS_CERT_SHA256
fi
# This invocation's own working directory (run_begin).
RUN=""

# shellcheck source=.mise/apple.sh
source "$ROOT/.mise/apple.sh"
# shellcheck source=.mise/apps-android.sh
source "$ROOT/.mise/apps-android.sh"
# shellcheck source=.mise/pushrelay.sh
source "$ROOT/.mise/pushrelay.sh"

say() { echo "apps: $*"; }
die() {
	echo "apps: $*" >&2
	exit 1
}

# --- the apps, from their app.json -----------------------------------------

app_json() { echo "$APPS_DIR/$1/app.json"; }
app_get() { jq -r "$2" "$(app_json "$1")"; }

# Every app folder, by id. apps/template is what apps:new copies: a whole
# app so the checks hold it, and never one that is released or published.
all_apps() {
	local file
	for file in "$APPS_DIR"/*/app.json; do
		[ "$(basename "$(dirname "$file")")" = template ] && continue
		basename "$(dirname "$file")"
	done
}

# The UI folder a platform the release builds is drawn in. `web` has none
# here: a web app is served as a site, never released through a feed.
ui_folder() {
	case "$1" in
	ios | macos) echo apple ;;
	android) echo android ;;
	esac
}

# The platforms an app is released on: the ones its app.json names whose UI
# folder exists. An app's package can come before its UI (Substrate Tasks'
# did), and a platform it names but has not drawn yet is not one it ships.
# `web` is never one, so a web-only app has none.
app_platforms() {
	local app="$1" platform folder
	for platform in $(app_get "$app" '.platforms[]'); do
		folder="$(ui_folder "$platform")"
		[ -n "$folder" ] && [ -d "$APPS_DIR/$app/$folder" ] && echo "$platform"
	done
	return 0
}

# Whether an app's app.json names the web.
app_names_web() { [ "$(app_get "$1" '.platforms | index("web") != null')" = true ]; }

# Why the release ships nothing of a web app's web build, said once per
# app.
web_deployed_apart() {
	say "$1's web build is deployed where it is served (SUBSTRATE_WEB_URL=<its URL> pnpm build in apps/$1/web), not by this release"
}

app_has() {
	case " $(app_platforms "$1" | tr '\n' ' ')" in
	*" $2 "*) return 0 ;;
	esac
	return 1
}
app_has_apple() { app_has "$1" ios || app_has "$1" macos; }

# Whether an app takes pushes from its publisher's relay: `"push": true` in
# its app.json.
app_push() { [ "$(jq -r '.push // false' "$(app_json "$1")")" = true ]; }

# The push relay a release builds into every app that takes pushes, and the
# authority document names for it: SUBSTRATE_APPLE_PUSH_RELAY, a relay the
# wire takes (push_relay_valid, .mise/pushrelay.sh), or `none` for a build
# that registers nowhere. Refused where an app of $@ takes pushes and it is
# unset, so no release leaves its builds without a relay while the document
# still names one; and refused empty wherever it is set, since an empty one
# would read as `none` and drop the relay from the live document.
push_relay_env() {
	local app relay="${SUBSTRATE_APPLE_PUSH_RELAY-}"
	for app in "$@"; do
		app_push "$app" || continue
		[ -n "${SUBSTRATE_APPLE_PUSH_RELAY+x}" ] ||
			die "$app takes pushes (\"push\": true in its app.json); set SUBSTRATE_APPLE_PUSH_RELAY to its push relay's https origin, or to none for a build that registers nowhere"
		break
	done
	[ -n "${SUBSTRATE_APPLE_PUSH_RELAY+x}" ] || return 0
	[ -n "$relay" ] || die "SUBSTRATE_APPLE_PUSH_RELAY is set and empty; set it to the push relay's https origin, or to none"
	[ "$relay" != none ] || return 0
	push_relay_valid "$relay" ||
		die "SUBSTRATE_APPLE_PUSH_RELAY is no relay the app and the server take (an https URL with a host, a port from 1 to 65535 if any, an optional path, and no user info, query or fragment): $relay"
}

# What a push app's build is stamped with (SUBSTRATE_PUSH_RELAY, read from
# its Info.plist as SubstratePushRelay): the relay, or `none`.
push_relay_stamp() { echo "${SUBSTRATE_APPLE_PUSH_RELAY:-none}"; }

# The relay the authority document names for app $1, whose client id is
# $2, against the published document $3: SUBSTRATE_APPLE_PUSH_RELAY where
# it is set, nothing for `none`, and where it is unset what the live
# document says for that app, carried forward as the publisher's name is.
site_push_relay() {
	local app="$1" client="$2" published="$3"
	app_push "$app" || return 0
	if [ -n "${SUBSTRATE_APPLE_PUSH_RELAY+x}" ]; then
		[ "$SUBSTRATE_APPLE_PUSH_RELAY" = none ] || echo "$SUBSTRATE_APPLE_PUSH_RELAY"
		return 0
	fi
	jq -r --arg client "$client" '[.apps // [] | .[] | select(.client_id == $client) | .push.relay // empty | strings] | first // empty' <<<"$published"
}

# The apps with a UI on any platform: the default release, and the apps the
# site speaks for. The one at the release folder's root (the console's, the
# first feed) first, then by id, so the site's documents keep their order.
ui_apps() {
	local app
	for app in $(all_apps); do
		[ -n "$(app_platforms "$app")" ] || continue
		printf '%s %s\n' "$([ -z "$(app_get "$app" .feed)" ] && echo 0 || echo 1)" "$app"
	done | sort | cut -d' ' -f2
}

# The release folder's key prefix of an app's feed: empty at the root.
feed_prefix() {
	local feed
	feed="$(app_get "$1" .feed)"
	[ -z "$feed" ] || echo "$feed/"
}

feed_url() {
	local feed
	feed="$(app_get "$1" .feed)"
	echo "${SUBSTRATE_APPLE_RELEASE_URL%/}${feed:+/$feed}"
}

# The build-setting and environment spelling of an app's id.
app_upper() { printf '%s' "$1" | tr '[:lower:]' '[:upper:]'; }

# --- the version -----------------------------------------------------------
#
# The version is Apple's three integers plus a build number that only rises
# (the UTC time, YYYYMMDD.HHMMSS); a pre-release is the next patch after the
# last released version, so it sorts after that one and before the next:
# 0.113.1-pre.20261021.153012+ac85863e. A stable release is the released
# version itself, built from a clean tree at the commit release-please
# tagged for it (stable_tagged). Every app and platform of one release
# carries the one version.
#
# Sets the caller's `short`, `build`, `commit`, `commit_full` and `version`.
stamp() {
	local channel="$1"
	local dirty=""
	if [ -n "$(git -C "$ROOT" status --porcelain)" ]; then
		if [ "$channel" = stable ]; then
			die "a stable release is built from a clean tree"
		fi
		dirty=".dirty"
	fi
	local released major minor patch
	released="$(jq -r '."."' "$ROOT/.release-please-manifest.json")"
	IFS=. read -r major minor patch <<<"$released"
	build="$(date -u +%Y%m%d.%H%M%S)"
	commit_full="$(git -C "$ROOT" rev-parse HEAD)"
	commit="${commit_full:0:8}$dirty"
	if [ "$channel" = stable ]; then
		stable_tagged "$released" "$commit_full"
		short="$released"
		version="$released"
	else
		short="$major.$minor.$((patch + 1))"
		version="$short-pre.$build+$commit"
	fi
}

# stable_tagged <version> <commit>: a stable version names one commit, the
# one release-please tagged v<version> on main when it released it. So the
# tag must be here, name <commit>, and be on main's history as origin/main
# was last fetched; otherwise the version would go out for a commit after
# the tag, a branch's, or a tag nobody merged.
stable_tagged() {
	local released="$1" head="$2" tag="v$1" tagged main
	tagged="$(git -C "$ROOT" rev-parse -q --verify "refs/tags/$tag^{commit}")" ||
		die "a stable release of $released is built from its release-please tag, $tag, and this checkout has none; fetch the tags (git fetch origin --tags) and check $tag out"
	[ "$tagged" = "$head" ] ||
		die "a stable release of $released is built from $tag, which is $tagged, and this tree is at $head; check $tag out"
	main="$(git -C "$ROOT" rev-parse -q --verify refs/remotes/origin/main)" ||
		die "a stable release is built from a commit on main's history, and this checkout has no origin/main; fetch it (git fetch origin main)"
	git -C "$ROOT" merge-base --is-ancestor "$tagged" "$main" ||
		die "$tag ($tagged) is not on main's history as origin/main was last fetched; a stable release is built from the commit release-please tagged on main"
}

# Under the lease, before anything is built: a stable version already
# listed in any app's feed from another commit is refused, since one
# version for two commits is two releases nobody could tell apart. A rerun
# of the staged build finds its own entries, from its own commit, and
# carries on, as does a release of the tagged commit again.
stable_unpublished() {
	[ "$channel" = stable ] || return 0
	local app others
	for app in $(ui_apps); do
		[ -f "$RUN/published/$app.json" ] || read_published "$app"
		others="$(jq -r --arg version "$version" --arg commit "$commit" \
			'[.releases[]? | select(.version == $version and .commit != $commit) | .commit] | unique | join(", ")' \
			"$RUN/published/$app.json")"
		[ -z "$others" ] ||
			die "$version is already published from commit $others in $app's feed ($(feed_url "$app")/index.json), and this release is commit $commit; a stable version names one commit, so nothing is built or published"
	done
}

# --- where things go -------------------------------------------------------

# The URL of an app's client ID metadata document, for the app named in $1:
# the site's `/apps/<app>/client.json` (see site_build). Its host heads the
# owner's approval page and, for an app no authority document lists, names
# the app's actor (`app:<host>`; a verified app writes as
# `app:<authority>` and a loopback build as `app:local`, decision 0209), so
# it is the site, a host the publisher alone serves, and every app
# published there shares that actor.
client_url() {
	local site
	site="$(site_url)" || return 1
	echo "$site/apps/$1/client.json"
}

# A host anyone may publish under at a path of their own: a path-style
# object store endpoint, or a raw file host.
shared_host() {
	case "$1" in
	s3.amazonaws.com | s3.*.amazonaws.com | s3-*.amazonaws.com | \
		s3.*.backblazeb2.com | s3.wasabisys.com | s3.*.wasabisys.com | \
		storage.googleapis.com | raw.githubusercontent.com | gist.githubusercontent.com)
		return 0
		;;
	esac
	return 1
}

# SUBSTRATE_APPLE_SITE_URL as the origin it must be: https, a host of its
# own and nothing after it, because Apple reads the association file from
# `https://<host>/.well-known/apple-app-site-association` and Android its
# from `https://<host>/.well-known/assetlinks.json`, and from nowhere else.
# A shared endpoint is refused as client_url refuses it.
site_url() {
	local site="${SUBSTRATE_APPLE_SITE_URL:-}"
	site="${site%/}"
	case "$site" in
	https://*) ;;
	*)
		echo "apps: SUBSTRATE_APPLE_SITE_URL is an https origin: $site" >&2
		return 1
		;;
	esac
	local host="${site#https://}"
	case "$host" in
	"" | */* | *:* | *@*)
		echo "apps: SUBSTRATE_APPLE_SITE_URL is an origin served at its root, with no path, port or user, because Apple and Android read the association files from the host's root: $site" >&2
		return 1
		;;
	esac
	host="$(printf '%s' "$host" | tr '[:upper:]' '[:lower:]')"
	host="${host%.}"
	if shared_host "$host"; then
		echo "apps: $host is a shared endpoint, where anyone may publish documents under the same host; set SUBSTRATE_APPLE_SITE_URL to a host of your own" >&2
		return 1
	fi
	echo "https://$host"
}

# The https callback each platform of an app claims on the site: Apple's
# through the association file, Android's through assetlinks.json and the
# app's verified link. Apart, so the approval page's redirect says which
# build is signing in, and Apple's keeps the address installed apps use.
apple_callback() { echo "$(site_url)/apps/$1/callback"; }
android_callback() { echo "$(site_url)/apps/$1/android/callback"; }

# An app's install page, which the site's index links to: its feed's, else
# the site's root.
release_page() {
	if [ -z "${SUBSTRATE_APPLE_RELEASE_URL:-}" ]; then
		site_url | sed 's|$|/|'
	else
		echo "$(feed_url "$1")/index.html"
	fi
}

# The client ID metadata document of the app named in $1, on stdout: its
# redirects are the https callbacks each platform it ships claims on the
# site, and it names the authority that speaks for it
# (`substrate_authority`). Never a loopback redirect (RFC 8252), which any
# program on the device may also listen on, so the approval page could not
# tell the app from another. Its `client_uri` is the site's index, on the
# client id's own host: a page elsewhere is one the client id does not
# prove the app runs, and the approval page says so.
client_document() {
	local app="$1" client name site redirects="[]"
	client="$(client_url "$app")" || return 1
	name="$(app_get "$app" .name)"
	site="$(site_url)" || return 1
	if app_has_apple "$app"; then
		redirects="$(jq -c --arg uri "$(apple_callback "$app")" '. + [$uri]' <<<"$redirects")"
	fi
	if app_has "$app" android; then
		redirects="$(jq -c --arg uri "$(android_callback "$app")" '. + [$uri]' <<<"$redirects")"
	fi
	jq -n --arg id "$client" --arg name "$name" --arg uri "$site/" --argjson redirects "$redirects" \
		--arg authority "${SUBSTRATE_APPLE_SITE_AUTHORITY:-${site#https://}}" '{
		client_id: $id, client_name: $name, client_uri: $uri, redirect_uris: $redirects,
		token_endpoint_auth_method: "none", substrate_authority: $authority
	}'
}

# --- the stores ------------------------------------------------------------
#
# Two places are written: the release folder (SUBSTRATE_APPLE_RELEASE_URL,
# every feed and the lease) and the site (SUBSTRATE_APPLE_SITE_UPLOAD_URL,
# else the site itself). Each is a store, read and written by key; in a dry run each is a directory under
# build/apps/dry-run that keeps an S3 bucket's conditional semantics, so the
# lease and the immutable keys behave there as they do on the bucket.
# Every function sets STATUS (the HTTP status, or the simulated one) and
# ETAG, globals rather than output, so a refusal is never lost in a
# subshell.
STATUS=""
ETAG=""
# The time by which the next write must have landed, in seconds since the
# epoch: lease_check sets it for the release's writes, the lease's own
# writes set theirs.
WRITE_DEADLINE=0

store_base() {
	case "$1" in
	release) echo "${SUBSTRATE_APPLE_RELEASE_URL%/}" ;;
	site)
		local target="${SUBSTRATE_APPLE_SITE_UPLOAD_URL:-$(site_url)}"
		echo "${target%/}"
		;;
	esac
}

dry_path() { echo "$WORK/dry-run/$1/$2"; }

dry_etag() { printf '"%s"' "$(shasum -a 256 "$1" | cut -c1-32)"; }

# The simulated bucket's one writer at a time, so a conditional write and
# the renewer's are each atomic, as the bucket's are: an flock(2) on a file
# beside the simulated stores, taken through a descriptor this shell holds
# open for the write alone. The kernel drops it when the holder closes the
# descriptor or dies, so a dry run killed inside a write leaves no lock
# behind, and no run ever removes another's.
dry_lock() {
	mkdir -p "$WORK/dry-run"
	exec 7>>"$WORK/dry-run/.mutex.lock"
	perl -MFcntl=:flock -e 'open(my $f, ">&=", 7) or die "apps: the dry run'"'"'s lock: $!\n"; flock($f, LOCK_EX) or die "apps: the dry run'"'"'s lock: $!\n"'
}
dry_unlock() { exec 7>&-; }

# store_get <store> <key> <out>: the body to <out>; STATUS 200, 404 or what
# the bucket answered. Every read is signed: a bucket that forbids listing
# answers a missing key with 403 to an anonymous read, never to a signed
# one, so a signed 403 is a refusal.
store_get() {
	local store="$1" key="$2" out="$3"
	ETAG=""
	if [ -n "$DRY" ]; then
		local path
		path="$(dry_path "$store" "$key")"
		if [ -f "$path" ]; then
			cp "$path" "$out"
			ETAG="$(dry_etag "$path")"
			STATUS=200
		else
			: >"$out"
			STATUS=404
		fi
		return 0
	fi
	local headers
	headers="$(mktemp)"
	STATUS="$(s3 -D "$headers" -o "$out" -w '%{http_code}' --max-time 120 "$(store_base "$store")/$key")" || STATUS=000
	ETAG="$(header_value ETag <"$headers")"
	rm -f "$headers"
	[ "$STATUS" != 404 ] || : >"$out"
	return 0
}

# store_head <store> <key>: STATUS and ETAG of what the key holds, no body.
store_head() {
	local store="$1" key="$2"
	ETAG=""
	if [ -n "$DRY" ]; then
		local path
		path="$(dry_path "$store" "$key")"
		if [ -f "$path" ]; then
			ETAG="$(dry_etag "$path")"
			STATUS=200
		else
			STATUS=404
		fi
		return 0
	fi
	local headers
	headers="$(mktemp)"
	STATUS="$(s3 -I -o /dev/null -D "$headers" -w '%{http_code}' --max-time 60 "$(store_base "$store")/$key")" || STATUS=000
	ETAG="$(header_value ETag <"$headers")"
	rm -f "$headers"
	return 0
}

header_value() {
	tr -d '\r' | sed -n "s/^$1: *//Ip" | tail -1
}

# store_sha <store> <key>: the sha256 of what the key holds, in SHA: the
# digest this tool stores beside each file it writes, else the body's.
store_sha() {
	local store="$1" key="$2"
	SHA=""
	if [ -n "$DRY" ]; then
		SHA="$(shasum -a 256 "$(dry_path "$store" "$key")" | cut -d' ' -f1)"
		return 0
	fi
	local headers
	headers="$(mktemp)"
	s3 -I -o /dev/null -D "$headers" --max-time 60 "$(store_base "$store")/$key" || true
	SHA="$(header_value x-amz-meta-sha256 <"$headers")"
	rm -f "$headers"
	if [ -z "$SHA" ]; then
		local body
		body="$(mktemp)"
		s3 -f -o "$body" --max-time 600 "$(store_base "$store")/$key" || {
			rm -f "$body"
			die "reading $(store_base "$store")/$key failed"
		}
		SHA="$(shasum -a 256 "$body" | cut -d' ' -f1)"
		rm -f "$body"
	fi
}

# store_write <store> <key> <file> <cache> <create | match:<etag>> [sha]:
# one conditional write: `create` only where the key is absent
# (If-None-Match: *), `match:` only where it still holds that ETag
# (If-Match), and given up at WRITE_DEADLINE. STATUS 200, 412 where the
# condition failed, 000 where the deadline came first, and `late` where too
# little of it was left once the file was hashed for the write to start.
# The lease's own writes come straight here; everything else goes through
# store_put.
store_write() {
	local store="$1" key="$2" file="$3" cache="$4" condition="${5:-}" sha="${6:-}"
	case "$condition" in
	create | match:?*) ;;
	*) die "an unconditional write of $store/$key: every write names the version it replaces" ;;
	esac
	# The digest the bucket stores beside the file. Hashing an artifact
	# takes as long as reading it, so the time the write may take is read
	# after it, never before.
	[ -n "$sha" ] || sha="$(file_sha "$file")"
	write_time "$store" "$key" || return 0
	if [ -n "$DRY" ]; then
		local path held
		path="$(dry_path "$store" "$key")"
		mkdir -p "$(dirname "$path")"
		dry_suspend "$store" "$key"
		dry_lock
		held=""
		[ -f "$path" ] && held="$(dry_etag "$path")"
		case "$condition" in
		create) [ -z "$held" ] && STATUS=200 || STATUS=412 ;;
		match:*) [ -n "$held" ] && [ "$held" = "${condition#match:}" ] && STATUS=200 || STATUS=412 ;;
		esac
		if [ "$STATUS" = 200 ]; then
			cp "$file" "$path.tmp"
			mv "$path.tmp" "$path"
			ETAG="$(dry_etag "$path")"
		fi
		dry_unlock
		case "$key" in
		.apps-release-lease.json | .apps-release-probe-*) ;;
		*) [ "$STATUS" != 200 ] || say "dry run: wrote $key to build/apps/dry-run/$store ($cache)" ;;
		esac
		return 0
	fi
	upload "$file" "$(store_base "$store")/$key" "$cache" "$condition" "$sha" "$WRITE_LEFT"
}

# A file's sha256. SUBSTRATE_APPS_RELEASE_SLOW_HASH=<seconds>:<key suffix>
# makes a dry run's hash of a file whose name ends so take that much longer,
# as a large artifact's does, to try the deadline it must leave time for.
file_sha() {
	local slow="${SUBSTRATE_APPS_RELEASE_SLOW_HASH:-}"
	if [ -n "$DRY" ] && [ -n "$slow" ] && [ "${1%"${slow#*:}"}" != "$1" ]; then
		echo "apps: dry run: hashing ${1##*/} takes ${slow%%:*}s longer, as SUBSTRATE_APPS_RELEASE_SLOW_HASH asks" >&2
		sleep "${slow%%:*}"
	fi
	shasum -a 256 "$1" | cut -d' ' -f1
}

# The seconds a write about to start may take, in WRITE_LEFT: what is left
# of WRITE_DEADLINE now, read at the last moment before the request. Below
# LEASE_WRITE_MIN the write is not started at all (STATUS `late`), since
# whatever lease_check found was spent on the way here.
WRITE_LEFT=0
write_time() {
	WRITE_LEFT=$((WRITE_DEADLINE - $(date +%s)))
	if [ "$WRITE_LEFT" -lt "$LEASE_WRITE_MIN" ]; then
		echo "apps: $1/$2 is not written: ${WRITE_LEFT}s are left before its deadline, and a write is given at least ${LEASE_WRITE_MIN}s" >&2
		STATUS=late
		ETAG=""
		return 1
	fi
}

# SUBSTRATE_APPS_RELEASE_SUSPEND_AT=<store>/<key> stops a dry run as a
# machine stops when it sleeps, renewer and all, after its write of that key
# has passed every check this side makes and before the simulated bucket
# sees it; `kill -CONT <pid>` wakes it. This is the write fencing has to
# refuse at the store: one that lands after the lease it was made under
# expired and another publisher took the lease over.
dry_suspend() {
	[ -n "${SUBSTRATE_APPS_RELEASE_SUSPEND_AT:-}" ] && [ "$SUBSTRATE_APPS_RELEASE_SUSPEND_AT" = "$1/$2" ] || return 0
	echo "apps: dry run: suspended before $1/$2 reaches the store; kill -CONT $BASHPID_MAIN wakes it" >&2
	: >"$RUN/suspended"
	kill -STOP "$LEASE_PID" 2>/dev/null || true
	kill -STOP "$BASHPID_MAIN"
	kill -CONT "$LEASE_PID" 2>/dev/null || true
	echo "apps: dry run: woken, writing $1/$2" >&2
}

store_delete() {
	local store="$1" key="$2"
	if [ -n "$DRY" ]; then
		rm -f "$(dry_path "$store" "$key")"
		return 0
	fi
	s3 -o /dev/null --max-time 60 -X DELETE "$(store_base "$store")/$key" || true
}

# store_put: a write of the release's own, made only while this publisher
# still holds the lease with time left for it (lease_check), only over the
# version of the key it names, and refused when the bucket refuses.
store_put() {
	lease_check
	store_write "$@"
	case "$STATUS" in
	200) ;;
	412) die "$1/$2 changed under this release (a conditional write answered 412); nothing more is written, and a rerun reads it again" ;;
	000) die "writing $1/$2 did not finish in the time the release lease had left; nothing more is written, and a rerun reads it again" ;;
	late) die "the release lease had too little time left for $1/$2 once it was hashed; nothing was sent, nothing more is written, and a rerun reads it again" ;;
	*) die "writing $1/$2 answered $STATUS" ;;
	esac
}

# The ETag each mutable key held when this run read it under the lease,
# `absent` for a key that was not there: what its write is conditional on,
# so a write lands only over the version this publisher read. Kept in the
# run's directory, one file per key, and moved on by the run's own writes.
etag_file() { echo "$RUN/etags/$1/$2"; }
etag_known() { cat "$(etag_file "$1" "$2")" 2>/dev/null || true; }
etag_note() {
	local file
	file="$(etag_file "$1" "$2")"
	if [ -z "$3" ]; then
		rm -f "$file"
		return 0
	fi
	mkdir -p "$(dirname "$file")"
	printf '%s\n' "$3" >"$file"
}

# etag_seen <store> <key> <etag | absent>: a read of the key under the
# lease. The first is what the key's write is conditional on; a later one
# that finds another version means something wrote it under this lease, and
# the release stops.
etag_seen() {
	local known
	known="$(etag_known "$1" "$2")"
	if [ -n "$known" ] && [ "$known" != "$3" ]; then
		die "$1/$2 changed under this release (it held $known when this run read it, and holds $3 now); nothing more is written, and a rerun reads it again"
	fi
	etag_note "$1" "$2" "$3"
}

# etag_read <store> <key>: the key's version, read now under the lease, unless
# this run has read it already.
etag_read() {
	[ -z "$(etag_known "$1" "$2")" ] || return 0
	store_head "$1" "$2"
	case "$STATUS" in
	200)
		[ -n "$ETAG" ] || die "$1/$2 was read with no ETag, which a write conditional on it needs"
		etag_note "$1" "$2" "$ETAG"
		;;
	404) etag_note "$1" "$2" absent ;;
	*) die "reading $1/$2 answered $STATUS" ;;
	esac
}

# put_mutable <store> <key> <file> <cache>: a key a release replaces (a feed,
# a site document), written only over the version this run read under the
# lease (etag_read, etag_seen), or created where it read none.
put_mutable() {
	local store="$1" key="$2" file="$3" cache="$4" held
	etag_read "$store" "$key"
	held="$(etag_known "$store" "$key")"
	if [ "$held" = absent ]; then
		store_put "$store" "$key" "$file" "$cache" create
	else
		store_put "$store" "$key" "$file" "$cache" "match:$held"
	fi
	etag_note "$store" "$key" "$ETAG"
}

# put_immutable <store> <key> <file> <cache>: a key that never changes once
# written (a release's files, a closure). Created where absent; where
# present it must already hold these bytes, which is how a rerun passes
# over what the last run wrote, and anything else is refused.
put_immutable() {
	local store="$1" key="$2" file="$3" cache="$4" sha
	sha="$(file_sha "$file")"
	lease_check
	store_write "$store" "$key" "$file" "$cache" create "$sha"
	case "$STATUS" in
	200) ;;
	412)
		store_sha "$store" "$key"
		if [ "$SHA" != "$sha" ]; then
			die "$store/$key is already published with digest $SHA, and this release holds $sha; a published file never changes"
		fi
		say "already published: $key"
		;;
	000) die "writing $store/$key did not finish in the time the release lease had left; a rerun passes over it if it landed" ;;
	late) die "the release lease had too little time left for $store/$key once it was hashed; nothing was sent, and a rerun writes it" ;;
	*) die "writing $store/$key answered $STATUS" ;;
	esac
}

# curl, signed for S3 with the key in the environment, which reaches curl on
# stdin rather than on a command line every process may read.
s3() {
	if [ -n "$DRY" ]; then
		echo "apps: a dry run reaches no bucket" >&2
		return 70
	fi
	printf 'user = "%s:%s"\n' "$AWS_ACCESS_KEY_ID" "$AWS_SECRET_ACCESS_KEY" |
		curl -sS -K - --aws-sigv4 "aws:amz:${SUBSTRATE_APPLE_RELEASE_REGION:-us-east-1}:s3" "$@"
}

# The one function that writes to a bucket, called by store_write with the
# file's sha256 and the seconds the write may take, read after the hash. It
# refuses a dry run outright, whatever called it, and stores the sha256
# beside the file, which is how an immutable key is compared without
# reading it back. Every write is conditional and given up when those
# seconds are spent (curl's --max-time).
upload() {
	local file="$1" url="$2" cache="$3" condition="${4:-}" sha="${5:-}" left="${6:-}" type headers
	if [ -n "$DRY" ]; then
		echo "apps: a dry run uploads nothing, and something asked to upload $url" >&2
		exit 70
	fi
	[ -n "$sha" ] && [ -n "$left" ] || die "an upload of $url with no digest or no time bound"
	case "$file" in
	*.html | */callback) type="text/html; charset=utf-8" ;;
	*.json | */apple-app-site-association) type="application/json" ;;
	*.xml | *.plist) type="application/xml" ;;
	*.png) type="image/png" ;;
	*.zip) type="application/zip" ;;
	*.apk) type="application/vnd.android.package-archive" ;;
	*.yaml) type="application/yaml" ;;
	*) type="application/octet-stream" ;;
	esac
	local args=(-o /dev/null -w '%{http_code}' --max-time "$left" -H "Content-Type: $type" -H "Cache-Control: $cache"
		-H "x-amz-meta-sha256: $sha" -T "$file")
	case "$condition" in
	create) args+=(-H 'If-None-Match: *') ;;
	match:*) args+=(-H "If-Match: ${condition#match:}") ;;
	*) die "an unconditional write of $url" ;;
	esac
	headers="$(mktemp)"
	STATUS="$(s3 -D "$headers" "${args[@]}" "$url")" || STATUS=000
	ETAG="$(header_value ETag <"$headers")"
	rm -f "$headers"
	# A conflicting concurrent write is 409 on some buckets.
	[ "$STATUS" != 409 ] || STATUS=412
}

# --- this invocation --------------------------------------------------------

# The shell's own pid, which $$ is in every subshell too: what the renewer
# and the lock holders watch.
BASHPID_MAIN="$$"
LOCK_HOLDERS=()

# This invocation's working directory, build/apps/runs/<id>: the lease's
# files, the feeds and the site as this run read and built them. Removed on
# exit, with the lease given up and every local lock let go.
run_begin() {
	mkdir -p "$WORK/runs"
	RUN="$(mktemp -d "$WORK/runs/run.XXXXXX")"
	trap run_end EXIT
	trap 'exit 130' INT TERM
}

run_end() {
	local code=$?
	trap - EXIT
	# A report that fails must not keep the lease from being given up.
	[ "$code" = 0 ] || release_report || true
	lease_end
	local holder
	for holder in ${LOCK_HOLDERS[@]+"${LOCK_HOLDERS[@]}"}; do kill "$holder" 2>/dev/null || true; done
	[ -z "$RUN" ] || rm -rf "$RUN"
	exit "$code"
}

# local_lock <name> <wait | try> <what>: one of this checkout's local locks,
# build/apps/locks/<name>.lock, held for the rest of this invocation by a
# helper process with an flock(2) on it. The helper exits when this shell
# does, and the kernel drops the lock with it, so a killed run leaves
# nothing to clean up and no run removes another's lock. `try` refuses a
# lock another invocation holds, `wait` waits for it.
local_lock() {
	local name="$1" mode="$2" what="$3" ready="$RUN/locks/$1" holder
	mkdir -p "$WORK/locks" "$RUN/locks"
	local try=1
	while :; do
		rm -f "$ready"
		perl -MFcntl=:flock -e '
			my ($file, $nb, $ready, $parent) = @ARGV;
			open(my $f, ">>", $file) or die "apps: $file: $!\n";
			flock($f, LOCK_EX | ($nb ? LOCK_NB : 0)) or exit 75;
			open(my $r, ">", $ready) or die "apps: $ready: $!\n";
			print $r "$$\n";
			close $r;
			while (kill(0, $parent)) { select(undef, undef, undef, 0.2) }
		' "$WORK/locks/$name.lock" "$try" "$ready" "$BASHPID_MAIN" &
		holder=$!
		until [ -s "$ready" ] || ! kill -0 "$holder" 2>/dev/null; do sleep 0.05; done
		if [ -s "$ready" ]; then
			LOCK_HOLDERS+=("$holder")
			return 0
		fi
		wait "$holder" || true
		[ "$mode" = wait ] && [ "$try" = 1 ] || die "$what is held by another apps.sh in this checkout"
		say "waiting for another apps.sh in this checkout, which holds $what"
		try=0
	done
}

# Lets a local lock go before the invocation ends.
local_unlock() {
	local pid
	pid="$(cat "$RUN/locks/$1" 2>/dev/null || true)"
	[ -z "$pid" ] || kill "$pid" 2>/dev/null || true
	rm -f "$RUN/locks/$1"
}

# --- one publisher at a time ------------------------------------------------
#
# The lease is one object at the root of the release folder, created only
# where absent (If-None-Match: *) and changed only where it still holds what
# was read (If-Match), holding an expiry and a fencing token that every
# taking raises by one. A lease past its expiry may be taken over, and its
# taker reads everything again, since it starts from nothing; an expired
# lease is never renewed, and its holder stops at its next write. A bucket
# that answers conditional writes as if they were plain ones is refused,
# never raced.
#
# An S3-compatible bucket compares no token, so nothing at the store fences
# a publisher that stalls (a sleeping laptop, a stopped process) after its
# last check and writes once it wakes. The fence is this side's, on three
# legs:
#
#   - every write is conditional: an immutable key is created only where it
#     is absent, and a mutable one is replaced only where it still holds the
#     version this run read under its lease (put_mutable), so a late write
#     over anything the next holder wrote answers 412, and the next holder's
#     write over a late one does too, and it stops rather than lose either;
#   - every write is bounded in time: lease_check lets a write start only
#     with at least LEASE_MARGIN + LEASE_WRITE_MIN seconds of the lease left,
#     and the time the write may take is read again after its file is hashed,
#     at the last moment before the request (write_time): it is refused below
#     LEASE_WRITE_MIN, and otherwise curl gives it up (--max-time)
#     LEASE_MARGIN seconds before the lease expires;
#   - the renewer renews only a lease that has not expired, under its own
#     token, conditionally, and once it cannot, every later write stops.
#
# What that guarantees: no write of this run replaces a version of a key
# it did not read, or a file it did not write, whenever it lands; and a
# write whose request this process starts and whose clock agrees with the
# next holder's to within LEASE_MARGIN ends, by curl's clock, before anyone
# may take the lease over. What it does not: --max-time stops this side,
# and a request the bucket has already received may still be applied after
# the lease expired (a process stopped mid-upload, a bucket that applies a
# request late); so may one from a machine whose clock is more than
# LEASE_MARGIN behind. Such a late write is still conditional, so it lands
# only over the version this run read: where the next holder wrote that key
# since, it answers 412 and nothing is lost; where the next holder has not
# reached it yet, it lands, and the next holder's own write of the key then
# answers 412 and stops that run, which a rerun reads again. The one late
# write that lands unseen is over a key whose version repeats (the next
# holder wrote back the very bytes this run read, so the ETag is the same),
# and it puts there what this run would have written under its lease.
readonly LEASE_KEY=".apps-release-lease.json"
readonly LEASE_TTL="${SUBSTRATE_APPS_RELEASE_LEASE_TTL:-900}"
readonly LEASE_RENEW="${SUBSTRATE_APPS_RELEASE_LEASE_RENEW:-120}"
# The lease time a write must leave unused when it ends (shorter in a dry
# run alone, to try an expiry), and the least time a write may be given.
LEASE_MARGIN=60
if [ -n "$DRY" ] && [ -n "${SUBSTRATE_APPS_RELEASE_LEASE_MARGIN:-}" ]; then
	LEASE_MARGIN="$SUBSTRATE_APPS_RELEASE_LEASE_MARGIN"
fi
readonly LEASE_MARGIN
readonly LEASE_WRITE_MIN=10
LEASE_TOKEN=""
LEASE_HOLDER=""
LEASE_PID=""

lease_body() {
	jq -n --arg holder "$LEASE_HOLDER" --argjson token "$1" --argjson expires "$2" --arg what "$3" \
		'{holder: $holder, token: $token, expires: $expires, release: $what}'
}

# Refuses a store whose bucket does not write conditionally: a create where
# the key exists must answer 412, as must a write on an ETag the key does
# not hold, and a write on the ETag it does hold must land.
conditional_probe() {
	local store="$1" key=".apps-release-probe-$LEASE_HOLDER" file="$RUN/lease/probe" first second third fourth
	printf 'probe\n' >"$file"
	WRITE_DEADLINE=$(($(date +%s) + 30))
	store_write "$store" "$key" "$file" no-cache create
	first="$STATUS"
	store_write "$store" "$key" "$file" no-cache create
	second="$STATUS"
	store_write "$store" "$key" "$file" no-cache 'match:"0000"'
	third="$STATUS"
	store_head "$store" "$key"
	fourth=""
	if [ "$STATUS" = 200 ] && [ -n "$ETAG" ]; then
		store_write "$store" "$key" "$file" no-cache "match:$ETAG"
		fourth="$STATUS"
	fi
	store_delete "$store" "$key"
	if [ "$first" != 200 ] || [ "$second" != 412 ] || [ "$third" != 412 ] || [ "$fourth" != 200 ]; then
		die "the $store store's bucket does not write conditionally: a create answered $first, a second create $second, a write on a stale ETag $third and one on the ETag it holds ${fourth:-nothing (no ETag was read)}, where 200, 412, 412 and 200 are what conditional writes answer. One publisher at a time needs them, so nothing is published"
	fi
}

# lease_take <what> <store…>: the lease, after every store the run writes
# was probed for conditional writes.
lease_take() {
	local what="$1" now token expires held_what store
	shift
	if [ "$LEASE_TTL" -le $((LEASE_MARGIN + LEASE_WRITE_MIN + LEASE_RENEW)) ]; then
		die "a lease of ${LEASE_TTL}s renewed every ${LEASE_RENEW}s leaves no time for a write that must end ${LEASE_MARGIN}s before it expires"
	fi
	mkdir -p "$RUN/lease"
	LEASE_HOLDER="$(openssl rand -hex 12)"
	for store in release "$@"; do conditional_probe "$store"; done
	now="$(date +%s)"
	WRITE_DEADLINE=$((now + 30))
	store_get release "$LEASE_KEY" "$RUN/lease/held.json"
	case "$STATUS" in
	404)
		token=1
		lease_body "$token" $((now + LEASE_TTL)) "$what" >"$RUN/lease/mine.json"
		store_write release "$LEASE_KEY" "$RUN/lease/mine.json" no-cache create
		;;
	200)
		token="$(jq -r '.token // 0' "$RUN/lease/held.json")"
		expires="$(jq -r '.expires // 0' "$RUN/lease/held.json")"
		held_what="$(jq -r '.release // ""' "$RUN/lease/held.json")"
		if [ "$expires" -gt "$now" ]; then
			die "another publisher holds the release lease (token $token, $held_what) until $(date -u -r "$expires" +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || date -u -d "@$expires" +%Y-%m-%dT%H:%M:%SZ); wait for it, or for it to expire if that publisher died"
		fi
		token=$((token + 1))
		# A lease given up at the end of a run is written expired at 0.
		[ "$expires" = 0 ] || say "taking over the lease past its expiry (token $((token - 1)), $held_what)"
		lease_body "$token" $((now + LEASE_TTL)) "$what" >"$RUN/lease/mine.json"
		store_write release "$LEASE_KEY" "$RUN/lease/mine.json" no-cache "match:$ETAG"
		;;
	*) die "reading the release lease answered $STATUS" ;;
	esac
	[ "$STATUS" = 200 ] || die "another publisher took the release lease first (answered $STATUS)"
	LEASE_TOKEN="$token"
	say "holding the release lease, token $LEASE_TOKEN"
	lease_renewer &
	LEASE_PID=$!
}

lease_renewer() {
	local pause=""
	trap - EXIT
	trap '[ -z "$pause" ] || kill "$pause" 2>/dev/null; exit 0' TERM
	while :; do
		sleep "$LEASE_RENEW" &
		pause=$!
		wait "$pause"
		pause=""
		lease_renew || {
			: >"$RUN/lease/lost"
			echo "apps: the release lease could not be renewed; the next write stops" >&2
			exit 1
		}
	done
}

# Renews the lease while it is still this publisher's and has not expired:
# an expired lease may have been taken over, or be about to be, by a
# publisher that read the published state after this one did.
lease_renew() {
	local file="$RUN/lease/renew.json" expires
	store_get release "$LEASE_KEY" "$file"
	[ "$STATUS" = 200 ] || return 1
	[ "$(jq -r '.holder' "$file")" = "$LEASE_HOLDER" ] || return 1
	[ "$(jq -r '.token' "$file")" = "$LEASE_TOKEN" ] || return 1
	expires="$(jq -r '.expires' "$file")"
	[ "$expires" -gt "$(date +%s)" ] || return 1
	lease_body "$LEASE_TOKEN" $(($(date +%s) + LEASE_TTL)) "$(jq -r '.release' "$file")" >"$file.next"
	WRITE_DEADLINE="$expires"
	store_write release "$LEASE_KEY" "$file.next" no-cache "match:$ETAG"
	[ "$STATUS" = 200 ]
}

# The check before every write: the lease is still this publisher's, under
# its token, renewed, with time left for the write; sets WRITE_DEADLINE, by
# which the write must be done.
lease_check() {
	[ -n "$LEASE_TOKEN" ] || die "writing without the release lease"
	[ ! -e "$RUN/lease/lost" ] || die "the release lease could not be renewed; stopping before the next write, and a rerun reads everything again"
	local file="$RUN/lease/check.json" expires left
	store_get release "$LEASE_KEY" "$file"
	if [ "$STATUS" != 200 ] || [ "$(jq -r '.holder' "$file")" != "$LEASE_HOLDER" ] ||
		[ "$(jq -r '.token' "$file")" != "$LEASE_TOKEN" ]; then
		die "the release lease is no longer this publisher's (token $LEASE_TOKEN); stopping before the next write, and a rerun reads everything again"
	fi
	expires="$(jq -r '.expires' "$file")"
	left=$((expires - $(date +%s)))
	if [ "$left" -lt $((LEASE_MARGIN + LEASE_WRITE_MIN)) ]; then
		die "the release lease has ${left}s left, too little for a write to end ${LEASE_MARGIN}s before it expires; stopping before the next write"
	fi
	WRITE_DEADLINE=$((expires - LEASE_MARGIN))
}

# Gives the lease up, by writing it expired under the token it was taken
# with, so the next publisher takes it over at once and raises the token. A
# lease another publisher holds by now is left alone.
lease_end() {
	if [ -n "$LEASE_PID" ]; then
		kill -CONT "$LEASE_PID" 2>/dev/null || true
		kill "$LEASE_PID" 2>/dev/null || true
		wait "$LEASE_PID" 2>/dev/null || true
		LEASE_PID=""
	fi
	if [ -n "$LEASE_TOKEN" ]; then
		local file="$RUN/lease/end.json"
		store_get release "$LEASE_KEY" "$file"
		if [ "$STATUS" = 200 ] && [ "$(jq -r '.holder' "$file")" = "$LEASE_HOLDER" ] &&
			[ "$(jq -r '.token' "$file")" = "$LEASE_TOKEN" ]; then
			lease_body "$LEASE_TOKEN" 0 "$(jq -r '.release' "$file")" >"$file.next"
			WRITE_DEADLINE=$(($(date +%s) + 30))
			store_write release "$LEASE_KEY" "$file.next" no-cache "match:$ETAG"
		fi
		LEASE_TOKEN=""
	fi
}

# --- the site --------------------------------------------------------------

# The authority document the site holds now, to $2: read after the lease
# was taken, signed, from the store it is written to (store_get), never
# through the site's own address, where a cache in front of it may serve an
# older one; `{}` for a key that is not there (a first publish), and a
# refusal for anything else, since a document that cannot be read could
# list versions this publish would then drop. Its ETag is what site_publish
# replaces it over. SUBSTRATE_APPLE_SITE_PUBLISHED names a file to read
# instead (empty: a first publish), for trying the merge by hand in a dry
# run.
published_document() {
	local authority="$1" out="$2" key=.well-known/substrate/authority.json
	if [ -n "${SUBSTRATE_APPLE_SITE_PUBLISHED+x}" ]; then
		if [ -z "$SUBSTRATE_APPLE_SITE_PUBLISHED" ]; then
			echo '{}' >"$out"
		else
			cp "$SUBSTRATE_APPLE_SITE_PUBLISHED" "$out" || return 1
		fi
	else
		store_get site "$key" "$out"
		case "$STATUS" in
		200)
			if [ -z "$ETAG" ]; then
				echo "apps: $key was read with no ETag, which the write that replaces it needs" >&2
				return 1
			fi
			etag_seen site "$key" "$ETAG"
			;;
		404)
			echo '{}' >"$out"
			etag_seen site "$key" absent
			;;
		*)
			echo "apps: reading $(store_base site)/$key answered $STATUS" >&2
			return 1
			;;
		esac
	fi
	if ! jq -e 'type == "object"' "$out" >/dev/null 2>&1; then
		echo "apps: the published authority document is not a JSON object" >&2
		return 1
	fi
	local named
	named="$(jq -r '.authority // empty' "$out")"
	if [ -n "$named" ] && [ "$named" != "$authority" ]; then
		echo "apps: the published authority document is $named's, not $authority's" >&2
		return 1
	fi
}

# A published closure, by its URL, to a file: one on the site from the store
# it was written to, as the document is read, and any other by its URL.
fetch_closure() {
	local url="$1" out="$2" site
	site="$(site_url)"
	if [ "${url#"$site"/}" != "$url" ]; then
		store_get site "${url#"$site"/}" "$out"
		[ "$STATUS" = 200 ]
		return
	fi
	[ -z "$DRY" ] || return 1
	curl -fsS --max-time 60 -o "$out" "$url"
}

# Every closure this tree publishes for the first time (a package and
# version the live document does not list under this digest), checked as the
# server admits it before anything is uploaded, since a published version
# never changes: substratectl, built from this tree, parses the closure the
# way the server's catalog does (`publish --check`), refuses a version the
# document lists under another digest, one below the newest listed, and a
# narrowing of the newest published closure unless
# SUBSTRATE_APPLE_SITE_ALLOW_NARROWING=1 passes `--allow-narrowing`. The
# document goes to it as a file, with every published closure of the
# package fetched beside it under the name the file lists, because a
# file-backed document's closures are read from the document's directory
# and never fetched, and the check reads each published version for the
# kinds it declared, which no later version may remove (decision 0269).
# Runs in a dry run too: it uploads nothing.
check_publications() {
	local out="$1" published="$2" built="$3" authority="$4" site="$5"
	local new
	new="$(jq -r --argjson published "$published" '.[] as $b |
		select([($published.packages // [])[] | select(.package == $b.package) | (.versions // [])[] |
			select(.version == $b.version and (.sha256 | ascii_downcase) == ($b.sha256 | ascii_downcase))] | length == 0) |
		"\($b.package) \($b.version)"' <<<"$built")"
	[ -n "$new" ] || return 0
	local tmp
	tmp="$(mktemp -d)"
	say "building substratectl from this tree to check the closures it publishes"
	(cd "$ROOT" && go build -o "$tmp/substratectl" ./cmd/substratectl) || {
		rm -rf "$tmp"
		return 1
	}
	local doc="$tmp/authority.json"
	jq --arg authority "$authority" '{authority: $authority, name: (.name // "Substrate"),
		packages: [(.packages // [])[] | . as $p | . + {versions: [($p.versions // [])[] | . + {closure: "\($p.package)-\(.version).yaml"}]}]}' \
		<<<"$published" >"$doc"
	local pkg version nv nurl args
	while read -r pkg version; do
		while read -r nv nurl; do
			[ -n "$nv" ] || continue
			fetch_closure "$nurl" "$tmp/$pkg-$nv.yaml" || {
				echo "apps: fetching the published $authority/$pkg version $nv closure from $nurl failed; the candidate cannot be compared with it" >&2
				rm -rf "$tmp"
				return 1
			}
		done < <(jq -r --arg pkg "$pkg" '(.packages // [])[] | select(.package == $pkg) | (.versions // [])[] |
			"\(.version) \(.closure)"' <<<"$published")
		args=(publish "$authority/$pkg" --check --file "$out/packages/$pkg-$version.yaml" --version "$version"
			--closure "$site/packages/$pkg-$version.yaml" --document "$doc")
		if [ "${SUBSTRATE_APPLE_SITE_ALLOW_NARROWING:-}" = 1 ]; then args+=(--allow-narrowing); fi
		if ! "$tmp/substratectl" "${args[@]}" >/dev/null; then
			echo "apps: $authority/$pkg version $version is not a closure the server would admit, so nothing is published; fix it, or ship it as the next version" >&2
			rm -rf "$tmp"
			return 1
		fi
		say "checked $authority/$pkg version $version as the server admits it"
	done <<<"$new"
	rm -rf "$tmp"
}

# The SHA-256 fingerprints an app's assetlinks.json entry names, as a JSON
# array: the certificate of the APK this release staged, read from the
# signed APK itself (android_check), else that of the newest Android build
# its feed lists, read under this run's lease (site_build), and any
# SUBSTRATE_ANDROID_PREVIOUS_CERT_SHA256 (a rotation's old key, while
# installs signed with it remain). Empty for an app with no Android build
# yet, whose links nothing can verify.
android_fingerprints() {
	local app="$1" staged="" published="" file
	if [ -n "${build:-}" ]; then
		file="$STAGE/$(feed_prefix "$app")releases/$build/release.json"
		[ -f "$file" ] && staged="$(jq -r '.android.certificateSHA256 // empty' "$file")"
	fi
	file="$RUN/published/$app.json"
	[ -f "$file" ] || die "$app's feed was not read under this run's lease, so its certificate is not known"
	[ -f "$file" ] && published="$(jq -r '[.releases[]? | select(.android) | .android.certificateSHA256] | first // empty' "$file")"
	# shellcheck disable=SC2086
	printf '%s\n' $staged $published ${SUBSTRATE_ANDROID_PREVIOUS_CERT_SHA256:-} | jq -Rnc '[inputs | select(length > 0)] | unique'
}

# The site under SUBSTRATE_APPLE_SITE_URL, an https origin on a host of its
# own, served at its root, built under build/apps/site from the closures in
# $1 (closures.py --out): Apple's association file naming every Apple app
# id for `webcredentials` and for `applinks` on its own callback path;
# Android's assetlinks.json naming every Android app's package and the
# certificate it is signed with, for its links and its credentials; the
# authority document listing every app by client id with the packages it
# asks for, and every published package version with its closure and
# digest; each app's client document and callback pages; and the closures
# themselves under packages/<package>-<version>.yaml (decision record
# 0212). Every version the live document already lists is carried forward
# as it is, and a listed version whose closure this tree builds with
# another digest is refused, because a published version never changes. A
# closure published for the first time is checked as the server admits it
# before anything goes up (check_publications). The authority is
# SUBSTRATE_APPLE_SITE_AUTHORITY, else the site's host; the team id that
# signs the Apple apps is SUBSTRATE_APPLE_TEAM_ID. Every Android app's feed
# is read again first, the selected apps' and the rest, so assetlinks.json
# keeps each app with the certificate it is published under now. Sets
# SITE_PUBLISHED, what the site holds now, for site_publish, and reads the
# version of every key site_publish replaces.
site_build() {
	local closures="$1"
	: "${SUBSTRATE_APPLE_TEAM_ID:?set SUBSTRATE_APPLE_TEAM_ID to the team id that signs the apps}"
	local site host authority out app id
	site="$(site_url)" || exit 1
	host="${site#https://}"
	authority="${SUBSTRATE_APPLE_SITE_AUTHORITY:-$host}"
	for app in $(ui_apps); do
		if app_has "$app" android; then read_published "$app"; fi
	done
	out="$RUN/site"
	rm -rf "$out"
	mkdir -p "$out/.well-known/substrate" "$out/packages"
	cp "$closures"/*.yaml "$out/packages/" 2>/dev/null || true

	local built
	built="$(for file in "$out"/packages/*.yaml; do [ -f "$file" ] && echo "$file $(shasum -a 256 "$file" | cut -d' ' -f1)"; done |
		jq -Rn --arg site "$site" '[inputs | select(length > 0) | split(" ") |
		(.[0] | split("/") | last) as $file |
		($file | sub("\\.yaml$"; "") | capture("^(?<name>.+)-(?<version>[0-9]+)$")) as $m |
		{package: $m.name, version: ($m.version | tonumber), closure: "\($site)/packages/\($file)", sha256: .[1]}]')"

	# What the site serves today: every version it lists stays listed.
	local published
	published_document "$authority" "$RUN/authority.json" || exit 1
	published="$(cat "$RUN/authority.json")"
	SITE_PUBLISHED="$published"
	local conflicts pkg version live mine newest
	conflicts="$(jq -r --argjson built "$built" '[.packages // [] | .[] as $lp | ($lp.versions // [])[] as $lv |
		$built[] | select(.package == $lp.package and .version == $lv.version and .sha256 != $lv.sha256) |
		"\(.package) \(.version) \($lv.sha256) \(.sha256)"] | .[]' <<<"$published")"
	if [ -n "$conflicts" ]; then
		while read -r pkg version live mine; do
			echo "apps: $authority/$pkg version $version is published with digest $live and this tree builds $mine; a published version never changes, so ship the change as the next version" >&2
		done <<<"$conflicts"
		exit 1
	fi
	local stale
	stale="$(jq -r --argjson built "$built" '[.packages // [] | .[] as $lp | ([$lp.versions[]?.version] | max) as $newest |
		$built[] | .version as $v | select(.package == $lp.package and $v < $newest and (any($lp.versions[]?; .version == $v) | not)) |
		"\(.package) \($v) \($newest)"] | .[]' <<<"$published")"
	if [ -n "$stale" ]; then
		while read -r pkg version newest; do
			echo "apps: $authority/$pkg version $version is below the published $newest and was never published; publish from a tree at or past it" >&2
		done <<<"$stale"
		exit 1
	fi
	check_publications "$out" "$published" "$built" "$authority" "$site" || exit 1
	# Every published entry carried forward whole (its `addonFor` and
	# whatever else the document says of it), its versions joined with this
	# tree's, newest first; a package the document does not list yet is
	# added.
	local packages
	packages="$(jq -c --argjson built "$built" '
		($built | group_by(.package) | map({key: .[0].package, value: map({version, closure, sha256})}) | from_entries) as $new
		| (.packages // []) as $old
		| ($old | map(.package)) as $names
		| ([$old[] | . + {versions: (((.versions // []) + ($new[.package] // [])) | group_by(.version) | map(first) | sort_by(-.version))}]
			+ [$new | to_entries[] | select(.key as $name | $names | index($name) | not) | {package: .key, versions: (.value | sort_by(-.version))}])
		| sort_by(.package)' <<<"$published")"

	local details="[]" ids="[]" apps="[]" links="[]" listed="" entry fingerprints relay
	for app in $(ui_apps); do
		mkdir -p "$out/apps/$app"
		client_document "$app" >"$out/apps/$app/client.json"
		listed="$listed<li><a href=\"$(release_page "$app")\">$(app_get "$app" .name)</a></li>"
		entry="$(jq -n --arg client "$site/apps/$app/client.json" --arg name "$(app_get "$app" .name)" \
			--argjson packages "$(jq -c '[.publishes[] | split("/") | last]' "$(app_json "$app")")" \
			'{client_id: $client, name: $name, packages: $packages}')"
		if app_has_apple "$app"; then
			id="$SUBSTRATE_APPLE_TEAM_ID.$(app_get "$app" .apple.bundleID)"
			callback_page "$app" >"$out/apps/$app/callback"
			details="$(jq -c --arg id "$id" --arg path "/apps/$app/callback" \
				'. + [{appIDs: [$id], components: [{"/": $path}]}]' <<<"$details")"
			ids="$(jq -c --arg id "$id" '. + [$id]' <<<"$ids")"
			entry="$(jq -c --arg id "$id" '. + {apple: {appIDs: [$id]}}' <<<"$entry")"
		fi
		if app_has "$app" android; then
			mkdir -p "$out/apps/$app/android"
			callback_page "$app" >"$out/apps/$app/android/callback"
			fingerprints="$(android_fingerprints "$app")"
			if [ "$fingerprints" = "[]" ]; then
				say "$app has no signed Android build yet, so assetlinks.json names none of its links"
			else
				links="$(jq -c --arg package "$(app_get "$app" .android.applicationID)" --argjson fingerprints "$fingerprints" \
					'. + [{relation: ["delegate_permission/common.handle_all_urls", "delegate_permission/common.get_login_creds"],
						target: {namespace: "android_app", package_name: $package, sha256_cert_fingerprints: $fingerprints}}]' <<<"$links")"
			fi
		fi
		relay="$(site_push_relay "$app" "$site/apps/$app/client.json" "$published")"
		if [ -n "$relay" ]; then
			entry="$(jq -c --arg relay "$relay" '. + {push: {relay: $relay}}' <<<"$entry")"
		fi
		apps="$(jq -c --argjson entry "$entry" '. + [$entry]' <<<"$apps")"
	done
	# The publisher's name: SUBSTRATE_APPLE_SITE_NAME, else what the live
	# document says, so a release that does not set it keeps the name, else
	# the authority itself, never a name the publisher did not choose.
	local name="${SUBSTRATE_APPLE_SITE_NAME:-}"
	[ -n "$name" ] || name="$(jq -r --arg authority "$authority" '.name // $authority' <<<"$published")"
	site_index "$authority" "$name" "$listed" >"$out/index.html"
	jq -n --argjson details "$details" --argjson ids "$ids" \
		'{applinks: {details: $details}, webcredentials: {apps: $ids}}' >"$out/.well-known/apple-app-site-association"
	jq -n --argjson links "$links" '$links' >"$out/.well-known/assetlinks.json"
	jq -n --arg authority "$authority" --arg name "$name" --argjson apps "$apps" --argjson packages "$packages" \
		'{authority: $authority, name: $name, packages: $packages, apps: $apps}' >"$out/.well-known/substrate/authority.json"
	local key
	while read -r key; do
		case "$key" in packages/*) ;; *) etag_read site "$key" ;; esac
	done < <(cd "$out" && find . -type f | sed 's|^\./||' | sort)
	say "the site is built"
}

# The site built by site_build, published: the closures first, immutable;
# the documents the apps and the platforms read next; the authority
# document last, so it never names a closure that is not there yet. Then
# each app's closures.lock.json beside its package sources, with what is
# published, for the offline check (committed after a publish; a dry run
# prints it and writes none).
site_publish() {
	local site authority out file app
	site="$(site_url)"
	authority="${SUBSTRATE_APPLE_SITE_AUTHORITY:-${site#https://}}"
	out="$RUN/site"
	for file in "$out"/packages/*.yaml; do
		[ -f "$file" ] || continue
		if [ -n "$(jq -r --arg file "${file##*/}" '.packages // [] | .[].versions[]? | select(.closure | endswith("/packages/" + $file)) | .sha256' <<<"$SITE_PUBLISHED")" ]; then
			continue
		fi
		put_immutable site "packages/${file##*/}" "$file" "public, max-age=31536000, immutable"
	done
	put_mutable site .well-known/apple-app-site-association "$out/.well-known/apple-app-site-association" no-cache
	put_mutable site .well-known/assetlinks.json "$out/.well-known/assetlinks.json" no-cache
	for app in $(ui_apps); do
		put_mutable site "apps/$app/client.json" "$out/apps/$app/client.json" no-cache
		[ ! -f "$out/apps/$app/callback" ] || put_mutable site "apps/$app/callback" "$out/apps/$app/callback" no-cache
		[ ! -f "$out/apps/$app/android/callback" ] || put_mutable site "apps/$app/android/callback" "$out/apps/$app/android/callback" no-cache
	done
	put_mutable site index.html "$out/index.html" no-cache
	put_mutable site .well-known/substrate/authority.json "$out/.well-known/substrate/authority.json" no-cache
	say "published $site/.well-known/substrate/authority.json"

	local lock locked line
	for app in $(all_apps); do
		[ "$(app_get "$app" '.publishes | length')" -gt 0 ] || continue
		lock="$APPS_DIR/$app/package/closures.lock.json"
		locked="$(jq --arg authority "$authority" --argjson mine "$(jq -c .publishes "$(app_json "$app")")" \
			'[.packages[] | select("\($authority)/\(.package)" as $id | $mine | index($id)) |
			{key: "\($authority)/\(.package)", value: (.versions[0] | {version, sha256})}] | from_entries' \
			"$out/.well-known/substrate/authority.json")"
		if [ -n "$DRY" ]; then
			say "dry run: would write apps/$app/package/closures.lock.json:"
			while IFS= read -r line; do say "  $line"; done <<<"$locked"
		elif [ "$(cat "$lock" 2>/dev/null)" != "$locked" ]; then
			printf '%s\n' "$locked" >"$lock"
			say "wrote apps/$app/package/closures.lock.json; commit it"
		fi
	done
	jq -r '.packages[] | "apps: \(.package): versions \([.versions[].version] | map(tostring) | join(", "))"' "$out/.well-known/substrate/authority.json"
	say "the authority's DNS needs this record, once:"
	say "  _substrate.$authority. TXT \"v=substrate1 doc=$site/.well-known/substrate/authority.json\""
}

# The page at an app's claimed callback, for the browser that opens it
# without handing it to the app: macOS's fallback when the default browser
# does not match the callback, or a device the association has not reached
# yet. It reads nothing from the address and keeps nothing.
callback_page() {
	local name
	name="$(app_get "$1" .name)"
	cat <<HTML
<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="referrer" content="no-referrer">
<title>Return to $name</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:36rem;margin:4rem auto;padding:0 1rem;color:#222}</style>
<h1>Return to $name</h1>
<p>Your server approved $name. If $name did not open by itself, close this page,
open $name and sign in again: it asks for a fresh approval, and this one expires
unused.</p>
</html>
HTML
}

# The site's front page, and every app's client_uri: the publisher's name
# ($2), its apps' install pages ($3, list items) and the authority ($1).
site_index() {
	cat <<HTML
<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>$2</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:40rem;margin:4rem auto;padding:0 1rem;color:#222}code{font-size:.9em}</style>
<h1>$2</h1>
<p>The Substrate apps $2 publishes:</p>
<ul>$3</ul>
<p>$1 is the authority they and their packages publish under. Servers read
<a href="/.well-known/substrate/authority.json"><code>/.well-known/substrate/authority.json</code></a>,
which the <code>_substrate.$1</code> TXT record names.</p>
<p>Source: <a href="https://github.com/geoah/substrate">github.com/geoah/substrate</a>.</p>
</html>
HTML
}

# Every app's closures, built and held to its lock (.mise/closures.py), to $1.
build_closures() {
	rm -rf "$1"
	mkdir -p "$1"
	(cd "$ROOT" && .mise/python.sh .mise/closures.py --out "$1" >/dev/null) || die "the closures did not build; nothing is published"
}

# --- the release -----------------------------------------------------------

# What an app's feed lists now, to the run's published/<app>.json, read
# under the lease: the history a new index extends, the highest Android
# versionCode published and the certificate it is signed with. A missing
# index is an app's first release; anything else that is not a 200 stops
# here rather than publish an index that forgot every release before. The
# versions of the index and of the feeds made from it are kept for the
# writes that replace them (etag_seen, etag_read).
read_published() {
	local app="$1" file="$RUN/published/$1.json" prefix key
	prefix="$(feed_prefix "$app")"
	mkdir -p "$RUN/published"
	store_get release "${prefix}index.json" "$file"
	case "$STATUS" in
	200)
		[ -n "$ETAG" ] || die "$(feed_url "$app")/index.json was read with no ETag, which the write that replaces it needs"
		etag_seen release "${prefix}index.json" "$ETAG"
		;;
	404)
		: >"$file"
		etag_seen release "${prefix}index.json" absent
		;;
	*) die "reading $(feed_url "$app")/index.json answered $STATUS" ;;
	esac
	for key in appcast.xml index.html; do etag_read release "$prefix$key"; done
}

# The release folder's record of every Android versionCode a build was
# given, kept beside the lease: {"<app>": {"highest": <code>, "builds":
# {"<build>": <code>}}}. It is how a code given to a build that never
# reached a feed (stopped, killed, never resumed) is given to no other.
readonly CODES_KEY=".apps-release-version-codes.json"

# Every selected Android app's versionCode, allocated and reserved under the
# lease: the minutes from 2026-01-01 UTC to the build's UTC time, the highest
# code the app's feed lists plus one, or the highest code ever reserved for
# it plus one, whichever is largest, written to the record (only over the
# version of it read here) before anything is built. The minutes keep a code
# rising with the build number across machines; the floors keep it above
# anything published or given out even when a clock is behind or a build
# never finished. Only a rerun of the staged build uses its code again
# (version_codes_held).
reserve_version_codes() {
	local file="$RUN/version-codes.json" condition app minutes published reserved code any=""
	for app in "${RELEASE_APPS[@]}"; do app_has "$app" android && any=1; done
	[ -n "$any" ] || return 0
	store_get release "$CODES_KEY" "$file"
	case "$STATUS" in
	200)
		[ -n "$ETAG" ] || die "$CODES_KEY was read with no ETag, which the write that replaces it needs"
		condition="match:$ETAG"
		;;
	404)
		echo '{}' >"$file"
		condition=create
		;;
	*) die "reading the release folder's $CODES_KEY answered $STATUS" ;;
	esac
	for app in "${RELEASE_APPS[@]}"; do
		app_has "$app" android || continue
		if [ "$(jq --arg app "$app" --arg build "$build" '.[$app].builds[$build] != null' "$file")" = true ]; then
			die "build $build already has a versionCode for $app; only a rerun of that staged build (SUBSTRATE_APPS_RELEASE_BUILD=$build) may use it"
		fi
		minutes="$(version_code_minutes "$build")"
		published="$(jq -s '[.[] | .releases[]? | .android.versionCode // empty] | max // 0' "$RUN/published/$app.json")"
		reserved="$(jq --arg app "$app" '.[$app].highest // 0' "$file")"
		code="$minutes"
		[ "$code" -gt "$published" ] || code=$((published + 1))
		[ "$code" -gt "$reserved" ] || code=$((reserved + 1))
		jq --arg app "$app" --arg build "$build" --argjson code "$code" \
			'.[$app] = {highest: $code, builds: ((.[$app].builds // {}) + {($build): $code})}' "$file" >"$file.next"
		mv "$file.next" "$file"
		say "$app's Android versionCode is $code"
		echo "$code" >"$REL_DIR/work/$app.versionCode"
	done
	store_put release "$CODES_KEY" "$file" no-cache "$condition"
}

# A rerun's check that the release folder still gives each staged Android
# build the code it was staged with, so no other build was given it since.
version_codes_held() {
	local file="$RUN/version-codes.json" app staged reserved
	for app in "${RELEASE_APPS[@]}"; do
		app_has "$app" android || continue
		staged="$(jq -r '.android.versionCode // empty' "$STAGE/$(feed_prefix "$app")releases/$build/release.json")"
		[ -n "$staged" ] || continue
		if [ ! -s "$file" ]; then
			store_get release "$CODES_KEY" "$file"
			[ "$STATUS" = 200 ] || die "the release folder's $CODES_KEY is not there (answered $STATUS), so nothing says $app's versionCode $staged is still build $build's"
		fi
		reserved="$(jq -r --arg app "$app" --arg build "$build" '.[$app].builds[$build] // empty' "$file")"
		[ "$reserved" = "$staged" ] || die "$app's versionCode $staged was staged for build $build, and the release folder gives that build ${reserved:-none}"
	done
}

# Every selected app built on every platform it ships and checked, its
# release.json written beside its staged files; the closures built and
# checked as the server admits them; the site built. Nothing is uploaded
# here but the versionCodes' reservation, and nothing else is uploaded at
# all unless every step passed. The builds share this checkout's Xcode
# project, derived data and Gradle outputs, so one invocation builds at a
# time (the `builds` lock).
build_all() {
	local app prefix dir scratch platforms date
	if [ -n "${SUBSTRATE_APPS_RELEASE_PLACEHOLDERS:-}" ]; then
		[ -n "$DRY" ] || die "SUBSTRATE_APPS_RELEASE_PLACEHOLDERS stands placeholders in for the builds, which only a dry run may"
		say "dry run: placeholders stand in for every build"
	fi
	reserve_version_codes
	local_lock builds wait "this checkout's builds"
	if apple_needed; then apple_prepare; fi
	if [ -n "$DRY" ] && android_needed; then android_dry_key; fi
	for app in "${RELEASE_APPS[@]}"; do
		prefix="$(feed_prefix "$app")"
		dir="$STAGE/${prefix}releases/$build"
		scratch="$REL_DIR/work/$app"
		mkdir -p "$dir" "$scratch"
		platforms="$(app_platforms "$app" | paste -sd, - | sed 's/,/, /g')"
		say "building $app ($platforms) $version"
		echo '{}' >"$scratch/apple.json"
		echo '{}' >"$scratch/android.json"
		if app_has_apple "$app"; then apple_release_build "$app" "$scratch" "$dir"; fi
		if app_has "$app" android; then android_release_build "$app" "$scratch" "$dir" "$(cat "$REL_DIR/work/$app.versionCode")"; fi
		# The icons the iOS install manifest names.
		if app_has "$app" ios; then
			local icon
			icon="$APPS_DIR/$app/$(app_get "$app" .icon)"
			sips -z 57 57 "$icon" --out "$dir/icon-57.png" >/dev/null
			sips -z 512 512 "$icon" --out "$dir/icon-512.png" >/dev/null
		fi
	done
	local_unlock builds
	date="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
	for app in "${RELEASE_APPS[@]}"; do
		dir="$STAGE/$(feed_prefix "$app")releases/$build"
		scratch="$REL_DIR/work/$app"
		jq -n --arg name "$(app_get "$app" .name)" --arg version "$version" --arg short "$short" --arg build "$build" \
			--arg channel "$channel" --arg commit "$commit" --arg date "$date" \
			--arg bundle "$(app_get "$app" '.apple.bundleID // .android.applicationID')" \
			--slurpfile apple "$scratch/apple.json" --slurpfile android "$scratch/android.json" '{
				name: $name, version: $version, shortVersion: $short, build: $build, channel: $channel,
				commit: $commit, date: $date, bundleIdentifier: $bundle
			} + $apple[0] + $android[0]' >"$dir/release.json"
	done
	build_closures "$REL_DIR/packages"
	site_build "$REL_DIR/packages"
	stage_freeze
}

# Where this mode keeps its stages: a dry run's apart from a release's, so a
# release never finds one.
stage_root() {
	if [ -n "$DRY" ]; then echo "$WORK/dry-run/staged"; else echo "$WORK/releases"; fi
}

# What a staged build was made for, as JSON: the mode (a dry run's stage
# carries placeholders and unsigned builds, and never reaches a bucket), the
# places it publishes to, which its builds carry stamped in (the feeds'
# address, the client ids, the redirects, the site host and the push
# relay), the authority
# the site speaks for, and the identities its builds are signed with and
# checked against. A rerun resumes a stage only where every one of them is
# what the stage was made for.
stage_identity() {
	local site upload authority android=""
	site="$(site_url)" || exit 1
	upload="$(store_base site)"
	authority="${SUBSTRATE_APPLE_SITE_AUTHORITY:-${site#https://}}"
	if [ -n "$DRY" ]; then
		# A dry run signs with a key of its own, made for each build.
		android=dry-run
	elif [ -n "${SUBSTRATE_ANDROID_CERT_SHA256:-}" ]; then
		android="$(colon_hex "$(printf '%s' "$SUBSTRATE_ANDROID_CERT_SHA256" | tr -d ':')")"
	fi
	jq -n --arg mode "$([ -n "$DRY" ] && echo dry-run || echo release)" \
		--arg release "${SUBSTRATE_APPLE_RELEASE_URL%/}" --arg site "$site" --arg upload "$upload" \
		--arg authority "$authority" --arg team "${SUBSTRATE_APPLE_TEAM_ID:-}" --arg push "${SUBSTRATE_APPLE_PUSH_RELAY-}" \
		--arg apple "$([ -n "$DRY" ] && echo unsigned || echo "ios:${SUBSTRATE_APPLE_EXPORT_IOS:-debugging} macos:${SUBSTRATE_APPLE_EXPORT_MACOS:-debugging}")" \
		--arg android "$android" '{
			mode: $mode,
			destinations: {release: $release, site: $site, siteUpload: $upload, authority: $authority, pushRelay: $push},
			signing: {appleTeam: $team, apple: $apple, androidCertificate: $android}
		}'
}

# The staged release, sealed: staged.json names the version, the apps, what
# the stage was made for (stage_identity) and every file with its sha256,
# and the files are made read-only. A rerun of the build checks every file
# against it before it uploads one.
stage_freeze() {
	local files
	files="$(cd "$STAGE" && find . -type f | sed 's|^\./||' | sort | while read -r key; do
		printf '%s %s\n' "$key" "$(shasum -a 256 "$key" | cut -d' ' -f1)"
	done | jq -Rn '[inputs | split(" ") | {key: .[0], value: .[1]}] | from_entries')"
	local closures
	closures="$(cd "$REL_DIR/packages" && for f in *.yaml; do [ -f "$f" ] && printf '%s %s\n' "$f" "$(shasum -a 256 "$f" | cut -d' ' -f1)"; done |
		jq -Rn '[inputs | select(length > 0) | split(" ") | {key: .[0], value: .[1]}] | from_entries')"
	jq -n --arg version "$version" --arg short "$short" --arg build "$build" --arg channel "$channel" \
		--arg commit "$commit" --arg commitFull "$commit_full" --argjson files "$files" --argjson closures "$closures" \
		--argjson apps "$(printf '%s\n' "${RELEASE_APPS[@]}" | jq -Rn '[inputs]')" \
		--argjson identity "$(stage_identity)" --argjson placeholders "$([ -n "${SUBSTRATE_APPS_RELEASE_PLACEHOLDERS:-}" ] && echo true || echo false)" \
		'{version: $version, shortVersion: $short, build: $build, channel: $channel, commit: $commit,
			commitFull: $commitFull, apps: $apps, placeholders: $placeholders, files: $files, closures: $closures} + $identity' >"$REL_DIR/staged.json"
	chmod -R a-w "$STAGE" "$REL_DIR/packages"
	say "staged $version under ${REL_DIR#"$ROOT"/}"
}

# A staged build, read back for a rerun: refused unless it was staged in
# this mode for the places and the identities this run has (stage_identity);
# then the version and the apps from staged.json, and every staged file
# held to its digest.
stage_load() {
	local staged="$REL_DIR/staged.json"
	[ -f "$staged" ] || die "build $build is not staged here (no ${staged#"$ROOT"/}); a rerun resumes a build this machine staged in this mode"
	local mode
	mode="$(jq -r '.mode // empty' "$staged")"
	[ -n "$mode" ] || die "build $build's staged.json records no mode or destinations (it was staged before they were recorded), so it cannot be resumed; release again"
	if [ -z "$DRY" ]; then
		# Categorically: a dry run's stage holds placeholders and unsigned
		# builds stamped for wherever the dry run pointed.
		[ "$mode" = release ] || die "build $build was staged by a dry run, and a release never publishes a dry run's stage; release again"
		[ "$(jq -r '.placeholders' "$staged")" = false ] || die "build $build is staged with placeholders, which a release never publishes"
		if grep -rqs --include=release.json '"edSignature": "dry-run"' "$STAGE"; then
			die "build $build's stage carries a dry run's update signature, which a release never publishes"
		fi
	fi
	local want got diff line
	want="$(stage_identity)"
	got="$(jq -c '{mode, destinations, signing}' "$staged")"
	diff="$(jq -rn --argjson want "$want" --argjson got "$got" '
		[($got | paths(scalars)) as $p | select(($got | getpath($p)) != ($want | getpath($p))) |
			"\($p | join(".")): staged for \"\($got | getpath($p))\", and this run has \"\($want | getpath($p) // "")\""] +
		[($want | paths(scalars)) as $p | select(($got | getpath($p)) == null) | "\($p | join(".")): not recorded"] | .[]')"
	if [ -n "$diff" ]; then
		while IFS= read -r line; do echo "apps: $line" >&2; done <<<"$diff"
		die "build $build was staged for other places or identities than this run's, so its builds carry another's stamp; a rerun runs with what it was staged with"
	fi
	version="$(jq -r .version "$staged")"
	short="$(jq -r .shortVersion "$staged")"
	channel="$(jq -r .channel "$staged")"
	commit="$(jq -r .commit "$staged")"
	commit_full="$(jq -r .commitFull "$staged")"
	RELEASE_APPS=()
	local app key sha
	for app in $(jq -r '.apps[]' "$staged"); do RELEASE_APPS+=("$app"); done
	while read -r key sha; do
		[ -f "$STAGE/$key" ] || die "the staged $key is gone; build $build cannot be resumed"
		[ "$(shasum -a 256 "$STAGE/$key" | cut -d' ' -f1)" = "$sha" ] || die "the staged $key changed since it was staged; build $build cannot be resumed"
	done < <(jq -r '.files | to_entries[] | "\(.key) \(.value)"' "$staged")
	while read -r key sha; do
		[ "$(shasum -a 256 "$REL_DIR/packages/$key" | cut -d' ' -f1)" = "$sha" ] || die "the staged closure $key changed since it was staged; build $build cannot be resumed"
	done < <(jq -r '.closures | to_entries[] | "\(.key) \(.value)"' "$staged")
	say "resuming $version, staged for ${RELEASE_APPS[*]}"
}

# Every staged file but the release.json files, created under its feed's
# releases/<build>/, where no feed names it yet: immutable, so a rerun
# passes over what is there with the same bytes and refuses anything else.
stage_upload() {
	local key
	while read -r key; do
		case "$key" in */release.json | release.json) continue ;; esac
		put_immutable release "$key" "$STAGE/$key" "public, max-age=31536000, immutable"
	done < <(jq -r '.files | keys[]' "$REL_DIR/staged.json")
	say "staged ${RELEASE_APPS[*]} under releases/$build"
}

# One app made current, last: its release.json, written after every file it
# names, then the feeds its installed builds read today, at the addresses
# they read (index.json, Sparkle's appcast.xml, the install page and the
# iOS manifest), rewritten from the index published now and this release.
# Each feed is written only over the version of it this run read under the
# lease, so a writer that ignored the lease is refused, not overwritten, and
# one that changed the index since this run first read it stops the
# release. Per app: a release of three apps can stop with one activated,
# and a rerun activates the rest. The feeds go one at a time, so a run that
# stops among them leaves the app's platforms on two releases until a
# rerun; what it has written is kept for release_report, which says so.
activate() {
	local app="$1" prefix out base staged feed
	prefix="$(feed_prefix "$app")"
	base="$(feed_url "$app")"
	staged="$STAGE/${prefix}releases/$build/release.json"
	out="$REL_DIR/feeds/$app"
	ACTIVATING="$app"
	FEEDS_WRITTEN=()
	rm -rf "$out"
	mkdir -p "$out"
	read_published "$app"
	put_immutable release "${prefix}releases/$build/release.json" "$staged" "public, max-age=31536000, immutable"
	swift "$APPS_DIR/xcode/scripts/feed.swift" "$base/" "$RUN/published/$app.json" "$staged" "$out"
	if [ -f "$out/releases/$build/manifest.plist" ]; then
		put_immutable release "${prefix}releases/$build/manifest.plist" "$out/releases/$build/manifest.plist" "public, max-age=31536000, immutable"
	fi
	for feed in "${FEEDS[@]}"; do
		FEED_WRITING="$prefix$feed"
		put_mutable release "$prefix$feed" "$out/$feed" no-cache
		FEEDS_WRITTEN+=("$prefix$feed")
	done
	FEED_WRITING=""
	ACTIVATING=""
	ACTIVATED+=("$app")
	say "activated $(app_get "$app" .name) $version: $base/index.html"
}

# The feeds an app's installed builds and its install page read, in the
# order activate writes them: index.json (the iOS and Android apps),
# appcast.xml (Sparkle, the Mac app), index.html (the install page).
readonly FEEDS=(index.json appcast.xml index.html)
# How far this run's publishing got, for release_report: PUBLISHING once
# the staged build starts going up, the apps made current, the one being
# made current, its feeds written, and the feed whose write is under way.
PUBLISHING=""
ACTIVATED=()
ACTIVATING=""
FEEDS_WRITTEN=()
FEED_WRITING=""

# Said when a run stops after its staged build started going up: which apps
# it made current, which feeds of the app it was making current it wrote,
# which one's write did not confirm and which it did not write, the apps it
# did not reach, and the command that resumes it. stderr, last, so it is
# what the person who started the run reads first.
release_report() {
	[ -n "$PUBLISHING" ] || return 0
	local app feed key written="${FEEDS_WRITTEN[*]-}" unwritten="" rest=""
	{
		echo "apps: $version (build $build) stopped before every app was current; a rerun resumes it where it stopped"
		echo "apps:   made current: ${ACTIVATED[*]:-none}"
		if [ -n "$ACTIVATING" ]; then
			for feed in "${FEEDS[@]}"; do
				key="$(feed_prefix "$ACTIVATING")$feed"
				case " $written $FEED_WRITING " in
				*" $key "*) ;;
				*) unwritten="$unwritten $key" ;;
				esac
			done
			echo "apps:   stopped while making $ACTIVATING current, whose feeds (keys in the release folder) now list:"
			echo "apps:     this release (written): ${written:-none}"
			if [ -n "$FEED_WRITING" ]; then
				echo "apps:     either release (not confirmed): $FEED_WRITING; its write stopped the run, as said above, and one that timed out may still land"
			fi
			echo "apps:     the release before (not written):${unwritten:- none}"
		fi
		for app in ${RELEASE_APPS[@]+"${RELEASE_APPS[@]}"}; do
			case " ${ACTIVATED[*]-} $ACTIVATING " in
			*" $app "*) ;;
			*) rest="$rest $app" ;;
			esac
		done
		echo "apps:   not reached:${rest:- none}"
		echo "apps:   resume it from this checkout at ${commit_full:-the commit it built}, with this run's release folder, site and keys:"
		echo "apps:     SUBSTRATE_APPS_RELEASE_BUILD=$build${DRY:+ SUBSTRATE_APPS_RELEASE_DRY_RUN=$DRY} mise run apps:release"
	} >&2
}

# SUBSTRATE_APPS_RELEASE_STOP_AFTER=stage|site|<app> stops a dry run there,
# as a failure would, to try the rerun that resumes it, which the report
# then names (release_report).
stop_point() {
	if [ "${SUBSTRATE_APPS_RELEASE_STOP_AFTER:-}" = "$1" ]; then
		[ -n "$DRY" ] || die "SUBSTRATE_APPS_RELEASE_STOP_AFTER is a dry run's"
		echo "apps: stopping after $1, as SUBSTRATE_APPS_RELEASE_STOP_AFTER asks" >&2
		exit 3
	fi
}

# The switches a dry run alone may set, refused in a release before it
# reads or writes anything.
dry_only() {
	[ -z "$DRY" ] || return 0
	[ -z "${SUBSTRATE_APPLE_SITE_PUBLISHED+x}" ] || die "SUBSTRATE_APPLE_SITE_PUBLISHED tries the merge against a saved document, which only a dry run may"
	[ -z "${SUBSTRATE_APPS_RELEASE_ANDROID_BUILD:-}" ] || die "SUBSTRATE_APPS_RELEASE_ANDROID_BUILD stands a test build in for android:release:build, which only a dry run may"
	[ -z "${SUBSTRATE_APPS_RELEASE_PLACEHOLDERS:-}" ] || die "SUBSTRATE_APPS_RELEASE_PLACEHOLDERS stands placeholders in for the builds, which only a dry run may"
	[ -z "${SUBSTRATE_APPS_RELEASE_STOP_AFTER:-}" ] || die "SUBSTRATE_APPS_RELEASE_STOP_AFTER is a dry run's"
	[ -z "${SUBSTRATE_APPS_RELEASE_SUSPEND_AT:-}" ] || die "SUBSTRATE_APPS_RELEASE_SUSPEND_AT is a dry run's"
	[ -z "${SUBSTRATE_APPS_RELEASE_LEASE_MARGIN:-}" ] || die "SUBSTRATE_APPS_RELEASE_LEASE_MARGIN is a dry run's"
	[ -z "${SUBSTRATE_APPS_RELEASE_SLOW_HASH:-}" ] || die "SUBSTRATE_APPS_RELEASE_SLOW_HASH is a dry run's"
}

release_env() {
	: "${SUBSTRATE_APPLE_RELEASE_URL:?set SUBSTRATE_APPLE_RELEASE_URL to the https address of the release folder}"
	case "$SUBSTRATE_APPLE_RELEASE_URL" in
	https://*) ;;
	*) die "SUBSTRATE_APPLE_RELEASE_URL is an https address: $SUBSTRATE_APPLE_RELEASE_URL" ;;
	esac
	dry_only
	# A strict dry run makes every build a release would, so nothing stands
	# in for one: not the Apple placeholder (apple_archive), and not these.
	if [ "$DRY" = strict ]; then
		[ -z "${SUBSTRATE_APPS_RELEASE_PLACEHOLDERS:-}" ] || die "a strict dry run makes every build, and SUBSTRATE_APPS_RELEASE_PLACEHOLDERS stands placeholders in for them"
		[ -z "${SUBSTRATE_APPS_RELEASE_ANDROID_BUILD:-}" ] || die "a strict dry run makes every build, and SUBSTRATE_APPS_RELEASE_ANDROID_BUILD stands another program in for android:release:build"
	fi
	if [ -z "$DRY" ]; then
		: "${AWS_ACCESS_KEY_ID:?set AWS_ACCESS_KEY_ID to a key that may write the bucket}"
		: "${AWS_SECRET_ACCESS_KEY:?set AWS_SECRET_ACCESS_KEY}"
	fi
	# Every app a release publishes signs in through the https callback it
	# claims on the site, which the site's association files give it alone.
	# Without one it would sign in through a loopback port, which any
	# program on the device may listen on.
	: "${SUBSTRATE_APPLE_SITE_URL:?set SUBSTRATE_APPLE_SITE_URL to the https origin of the site: every released app signs in through the callback it claims there, and never through a loopback port}"
	site_url >/dev/null || exit 1
	# Stamped into every build, whose About opens it.
	case "${SUBSTRATE_APPLE_PRIVACY_URL:-https://x}" in https://?*) ;; *) die "SUBSTRATE_APPLE_PRIVACY_URL is an https address: $SUBSTRATE_APPLE_PRIVACY_URL" ;; esac
}

release() {
	local channel="prerelease"
	case "${1:-}" in
	prerelease | stable)
		channel="$1"
		shift
		;;
	esac
	release_env
	RELEASE_APPS=("$@")
	local app resume="${SUBSTRATE_APPS_RELEASE_BUILD:-}"
	short="" build="" commit="" commit_full="" version=""
	run_begin
	if [ -n "$resume" ]; then
		build="$resume"
		REL_DIR="$(stage_root)/$build"
		STAGE="$REL_DIR/stage"
		local asked=("$@")
		local_lock "stage-${DRY:+dry-run-}$build" try "build $build"
		stage_load
		if [ "${#asked[@]}" -gt 0 ] && [ "${asked[*]}" != "${RELEASE_APPS[*]}" ]; then
			die "build $build was staged for ${RELEASE_APPS[*]}, not ${asked[*]}; a rerun releases what was staged"
		fi
		[ "$(git -C "$ROOT" rev-parse HEAD)" = "$commit_full" ] || die "build $build was built from $commit_full, and this tree is at $(git -C "$ROOT" rev-parse HEAD); a rerun runs from the commit it built"
		[ "$channel" != stable ] || stable_tagged "$short" "$commit_full"
	else
		if [ "${#RELEASE_APPS[@]}" -eq 0 ]; then
			for app in $(ui_apps); do RELEASE_APPS+=("$app"); done
			# A web-only app has nothing here; its packages are published
			# with the site all the same.
			for app in $(all_apps); do
				if [ -z "$(app_platforms "$app")" ] && app_names_web "$app"; then web_deployed_apart "$app"; fi
			done
		fi
		for app in "${RELEASE_APPS[@]}"; do
			[ -f "$(app_json "$app")" ] || die "$app is no app: apps/$app/app.json is not there"
			if [ -z "$(app_platforms "$app")" ] && app_names_web "$app"; then
				die "$app is a web app: its web build is deployed where it is served (SUBSTRATE_WEB_URL=<its URL> pnpm build in apps/$app/web), never by apps:release, which ships Apple and Android builds; the packages it publishes go up with the site (mise run apps:site)"
			fi
			[ -n "$(app_platforms "$app")" ] || die "$app has no UI on any platform its app.json names, so there is nothing of it to release"
			if app_names_web "$app"; then web_deployed_apart "$app"; fi
		done
		push_relay_env "${RELEASE_APPS[@]}"
		stamp "$channel"
		REL_DIR="$(stage_root)/$build"
		STAGE="$REL_DIR/stage"
		local_lock "stage-${DRY:+dry-run-}$build" try "build $build"
		[ ! -e "$REL_DIR" ] || die "build $build is already staged here; SUBSTRATE_APPS_RELEASE_BUILD=$build resumes it"
	fi
	say "releasing ${RELEASE_APPS[*]} as $version ($channel)${DRY:+, a dry run}"

	lease_take "$version" site
	for app in "${RELEASE_APPS[@]}"; do read_published "$app"; done
	stable_unpublished
	[ -n "$resume" ] || mkdir -p "$STAGE" "$REL_DIR/work"
	if [ -z "$resume" ]; then
		build_all
	else
		version_codes_held
		site_build "$REL_DIR/packages"
	fi
	[ "$(git -C "$ROOT" rev-parse HEAD)" = "$commit_full" ] || die "HEAD moved while $version was built; nothing is published"

	PUBLISHING=1
	stage_upload
	stop_point stage
	site_publish
	stop_point site
	for app in "${RELEASE_APPS[@]}"; do
		activate "$app"
		stop_point "$app"
	done
	say "released ${RELEASE_APPS[*]} as $version ($channel)${DRY:+, a dry run: the release folder and the site are under build/apps/dry-run}"
}

# The site alone, with no build: the closures this tree ships, every app's
# client document and both association files, under the lease.
site() {
	: "${SUBSTRATE_APPLE_SITE_URL:?set SUBSTRATE_APPLE_SITE_URL to the https origin of the site}"
	site_url >/dev/null || exit 1
	dry_only
	# Unset carries every push app's relay forward from the live document;
	# set, it is held as a release holds it, and an empty one is refused.
	[ -z "${SUBSTRATE_APPLE_PUSH_RELAY+x}" ] || push_relay_env
	if [ -z "$DRY" ]; then
		: "${AWS_ACCESS_KEY_ID:?set AWS_ACCESS_KEY_ID to a key that may write the site}"
		: "${AWS_SECRET_ACCESS_KEY:?set AWS_SECRET_ACCESS_KEY}"
	fi
	# The lease is in the release folder, and so are the feeds the Android
	# apps' signing certificates are read from.
	: "${SUBSTRATE_APPLE_RELEASE_URL:?set SUBSTRATE_APPLE_RELEASE_URL: the release lease, and the feeds the Android certificates are read from, are there}"
	run_begin
	lease_take site site
	build_closures "$RUN/packages"
	site_build "$RUN/packages"
	site_publish
	[ -z "$DRY" ] || say "dry run: what the site published is under build/apps/dry-run/site"
}

# --- TestFlight ------------------------------------------------------------
#
# `mise run apps:testflight [prerelease|stable] [app…]`: every app with an
# iPhone and iPad UI (or the ones named) built from one commit under one
# version, as a release stamps it, exported for App Store Connect and
# uploaded there, where TestFlight gives each build to the groups that take
# every build. The Mac builds stay with Sparkle and the feeds, since an App
# Store build cannot carry an updater of its own. Nothing is written to the
# release folder or the site, so it takes no lease and needs no bucket key;
# what it needs of the site is already published (testflight_site).

# Every iPhone app the run uploads must have its App Store Connect record,
# which the API reads and cannot create: refused before anything is built,
# naming each missing one with what makes it.
testflight_records() {
	local bundles=() app found missing=""
	for app in "${RELEASE_APPS[@]}"; do bundles+=("$(app_get "$app" .apple.bundleID)"); done
	found="$(xcrun swift "$APPS_DIR/xcode/scripts/appstoreconnect.swift" records "${bundles[@]}")" ||
		die "App Store Connect's records could not be read with the API key"
	for app in "${RELEASE_APPS[@]}"; do
		grep -q "^$(app_get "$app" .apple.bundleID) " <<<"$found" && continue
		missing="$missing
  $(app_get "$app" .name): New App, platform iOS, bundle ID $(app_get "$app" .apple.bundleID), SKU substrate-$app"
	done
	[ -z "$missing" ] || die "App Store Connect has no record for these apps, and its API cannot make one. In App Store Connect → Apps, make each once:$missing
then add it to the internal TestFlight group that takes every build, and run this again"
	say "App Store Connect has a record for ${RELEASE_APPS[*]}"
}

# What a TestFlight build signs in through must already be on the site: the
# association file naming its app id for its callback, and its client
# document naming that callback. Without them the build installs and can
# never sign in, so it is refused here; `mise run apps:site` publishes both.
testflight_site() {
	local site file="$RUN/aasa.json" app id path
	site="$(site_url)" || exit 1
	curl -fsS --max-time 60 -o "$file" "$site/.well-known/apple-app-site-association" ||
		die "$site/.well-known/apple-app-site-association could not be read; publish the site with mise run apps:site"
	for app in "${RELEASE_APPS[@]}"; do
		id="$SUBSTRATE_APPLE_TEAM_ID.$(app_get "$app" .apple.bundleID)"
		path="/apps/$app/callback"
		jq -e --arg id "$id" --arg path "$path" '
			(.webcredentials.apps | index($id)) != null and
			any(.applinks.details[]; (.appIDs | index($id)) != null and any(.components[]; .["/"] == $path))' "$file" >/dev/null ||
			die "the site's association file does not give $id its callback $path; publish the site with mise run apps:site"
		curl -fsS --max-time 60 -o "$RUN/client-$app.json" "$(client_url "$app")" ||
			die "$(client_url "$app") could not be read; publish the site with mise run apps:site"
		jq -e --arg uri "$(apple_callback "$app")" '.redirect_uris | index($uri) != null' "$RUN/client-$app.json" >/dev/null ||
			die "$(client_url "$app") does not name $(apple_callback "$app"); publish the site with mise run apps:site"
	done
	say "the site claims every callback for ${RELEASE_APPS[*]}"
	# Named is not answered: every build's About opens the policy and the
	# App Store listing names it, and App Review refuses an app whose
	# policy does not load (5.1.1(i)).
	curl -fsSL --max-time 60 -o /dev/null "$SUBSTRATE_APPLE_PRIVACY_URL" ||
		die "the privacy policy $SUBSTRATE_APPLE_PRIVACY_URL does not answer; every build's About opens it"
	say "the privacy policy answers"
}

testflight() {
	local channel="prerelease"
	case "${1:-}" in
	prerelease | stable)
		channel="$1"
		shift
		;;
	esac
	[ -z "$DRY" ] || die "TestFlight has no dry run: apps:release's dry run builds and checks the same apps without signing them"
	dry_only
	: "${SUBSTRATE_APPLE_ASC_KEY_PATH:?set SUBSTRATE_APPLE_ASC_KEY_PATH to the App Store Connect API key (AuthKey_….p8) that signs and uploads the builds}"
	: "${SUBSTRATE_APPLE_ASC_KEY_ID:?set SUBSTRATE_APPLE_ASC_KEY_ID beside the key path}"
	: "${SUBSTRATE_APPLE_ASC_ISSUER_ID:?set SUBSTRATE_APPLE_ASC_ISSUER_ID beside the key path}"
	[ -r "$SUBSTRATE_APPLE_ASC_KEY_PATH" ] || die "$SUBSTRATE_APPLE_ASC_KEY_PATH cannot be read"
	: "${SUBSTRATE_APPLE_TEAM_ID:?set SUBSTRATE_APPLE_TEAM_ID to the team id that signs the apps}"
	: "${SUBSTRATE_APPLE_SITE_URL:?set SUBSTRATE_APPLE_SITE_URL to the https origin of the site: a TestFlight build signs in through the callback it claims there, and never through a loopback port}"
	: "${SUBSTRATE_APPLE_PRIVACY_URL:?set SUBSTRATE_APPLE_PRIVACY_URL to the privacy policy of the publisher, which About opens in every build (App Review guideline 5.1.1(i))}"
	case "$SUBSTRATE_APPLE_PRIVACY_URL" in https://?*) ;; *) die "SUBSTRATE_APPLE_PRIVACY_URL is an https address: $SUBSTRATE_APPLE_PRIVACY_URL" ;; esac
	site_url >/dev/null || exit 1
	RELEASE_APPS=("$@")
	local app
	if [ "${#RELEASE_APPS[@]}" -eq 0 ]; then
		for app in $(ui_apps); do
			if app_has "$app" ios; then RELEASE_APPS+=("$app"); fi
		done
	fi
	for app in "${RELEASE_APPS[@]}"; do
		[ -f "$(app_json "$app")" ] || die "$app is no app: apps/$app/app.json is not there"
		app_has "$app" ios || die "$app has no iPhone and iPad UI, so there is nothing of it for TestFlight"
	done
	push_relay_env "${RELEASE_APPS[@]}"
	# Every build reaches every tester the group gives it to, at once: never
	# one of code nobody committed.
	[ -z "$(git -C "$ROOT" status --porcelain)" ] || die "TestFlight builds are made from a clean tree; commit or set aside what is changed"
	short="" build="" commit="" commit_full="" version=""
	stamp "$channel"
	run_begin
	say "sending ${RELEASE_APPS[*]} to TestFlight as $short ($build), $version"
	testflight_records
	testflight_site

	local_lock builds wait "this checkout's builds"
	project
	PROVISION=(-allowProvisioningUpdates ${AUTH[@]+"${AUTH[@]}"})
	local ipas=()
	for app in "${RELEASE_APPS[@]}"; do
		mkdir -p "$RUN/work/$app"
		say "building $app for TestFlight"
		apple_testflight_build "$app" "$RUN/work/$app"
		ipas+=("$APPLE_IPA")
	done
	local_unlock builds
	[ "$(git -C "$ROOT" rev-parse HEAD)" = "$commit_full" ] || die "HEAD moved while $version was built; nothing is uploaded"

	# Every build passed before the first goes up. App Store Connect refuses
	# a build number it already has for the version, so a rerun builds again
	# under a new one rather than resume.
	# Testers are not told of every build by email and a push. App Store
	# Connect turns "notify testers" on for every build, and a group with
	# automatic distribution gets a build the moment processing ends: the
	# switch below starts before the first upload and turns notifying off for
	# each build as soon as it shows, while it is processing, then hands the
	# processed build to every internal group that takes no build of its own.
	# SUBSTRATE_APPLE_TESTFLIGHT_NOTIFY=1 hands it over with notifying on.
	local bundles=() app quiet
	for app in "${RELEASE_APPS[@]}"; do bundles+=("$(app_get "$app" .apple.bundleID)"); done
	xcrun swift "$APPS_DIR/xcode/scripts/appstoreconnect.swift" quiet "$build" "${bundles[@]}" &
	quiet=$!
	local i
	for i in "${!RELEASE_APPS[@]}"; do
		say "uploading $(app_get "${RELEASE_APPS[$i]}" .name) $short ($build)"
		apple_upload "${ipas[$i]}" || {
			kill "$quiet" 2>/dev/null || true
			die "$(app_get "${RELEASE_APPS[$i]}" .name)'s upload was refused; the apps before it went up, and a rerun sends every app again under a new build number"
		}
	done
	say "waiting for App Store Connect to process $short ($build), to hand it to the testers"
	if wait "$quiet"; then
		if [ "${SUBSTRATE_APPLE_TESTFLIGHT_NOTIFY:-}" = 1 ]; then
			say "testers have $short ($build), and TestFlight tells them"
		else
			say "testers have $short ($build), and were not notified"
		fi
	else
		say "the builds went up, and not every one reached its testers quietly; a group with automatic distribution may have told them, and one without has no build until it is added"
	fi
	say "sent ${RELEASE_APPS[*]} to TestFlight as $short ($build)"
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then
	case "${1:-}" in
	release)
		shift
		release "$@"
		;;
	site) site ;;
	testflight)
		shift
		testflight "$@"
		;;
	*)
		echo "usage: $0 release [prerelease|stable] [app…] | site | testflight [prerelease|stable] [app…]" >&2
		exit 2
		;;
	esac
fi
