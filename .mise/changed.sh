#!/usr/bin/env bash
#
# The required checks of a pull request that this tree's changes can fail, on
# one machine, and without a network once each has run there.
#
# Why it exists: `ci:quick` leaves the database suites out and `ci` runs an
# hour of what most changes cannot touch, so neither tells an author, or an
# agent in an offline sandbox, that a change is ready. The steps are CI's own
# tasks and scripts, less the coverage profile. Left out are the check on the
# pull request's title and commits (`commits:check`), which no diff decides,
# and the suites that no ruleset requires, but for `apps web`, which is quick.
#
# The change is the working tree with its untracked files against the merge
# base with the base branch, so it reads the same before a commit and after.
#
#   mise run ci:changed                     every step that this change needs
#   mise run ci:changed --list              name them and run nothing
#   mise run ci:changed lint-go db-engine   these steps, needed or not
#
# A step's output goes to a file, and only a failure prints some of it. The
# database suites run last, one at a time, and only if all else passed: they
# take many times as long. Where SUBSTRATE_TEST_DATABASE_URL names no server,
# each starts a container.
#
# CHANGED_BASE overrides the base commit.
set -uo pipefail

cd "$(git rev-parse --show-toplevel)" || exit 2

steps=(lint lint-go console console-test apps-web go db-engine db-api db-catalog db-providertest db-rest)
logs="${TMPDIR:-/tmp}/ci-changed"

list=''
wanted=()
for arg in "$@"; do
  case " --list ${steps[*]} " in
  *" $arg "*) ;;
  *)
    echo "ci:changed: no step ${arg}. The steps are ${steps[*]}" >&2
    exit 2
    ;;
  esac
  if [ "$arg" = --list ]; then list=1; else wanted+=("$arg"); fi
done

base="${CHANGED_BASE:-}"
if [ -z "$base" ] &&
  ! base="$(git merge-base HEAD origin/main 2>/dev/null || git merge-base HEAD main 2>/dev/null)"; then
  echo "ci:changed: no base branch to compare with. Set CHANGED_BASE" >&2
  exit 2
fi
# --no-renames: both sides of a move are changes.
if ! changed="$(git diff --name-only --no-renames "$base" -- && git ls-files --others --exclude-standard)"; then
  echo "ci:changed: cannot compare with ${base}" >&2
  exit 2
fi
# The folders that hold a changed file, at any depth.
folders="$(while IFS= read -r file; do
  while [[ "$file" == */* ]]; do
    file="${file%/*}"
    echo "$PWD/$file"
  done
done <<<"$changed" | sort -u)"

touched() { # <pattern>: did a path that starts like this change?
  grep -qE "^($1)" <<<"$changed"
}

# reads <package>...: do these packages' tests read a changed file? A package
# reads what its folder holds (sources, migrations, testdata), and so do the
# packages it is built from. What the suites read past that counts for all.
reads() {
  touched 'go\.(mod|sum)$|\.mise\.toml$|\.mise/(dbshard|dblock)\.sh$|kinds/|samples/' && return 0
  [ -n "$folders" ] || return 1
  local dirs
  dirs="$(go list -deps -test -f '{{.Dir}}' "$@")" || return 0
  grep -qxFf <(printf '%s\n' "$folders") <<<"$dirs"
}

needed() {
  case "$1" in
  lint) [ -n "$changed" ] ;;
  lint-go) touched '.*\.go$|go\.(mod|sum)$|\.golangci\.yml$|\.mise\.toml$' ;;
  console | console-test) touched 'web/|apps/kit/web/|kinds/|\.mise\.toml$|\.claude/skills/impeccable/' ;;
  apps-web) touched 'apps/([^/]*$|kit/web/|[^/]+/web/)|web/console/src/lib/api/|\.mise\.toml$' ;;
  # A gate that fails has looked at nothing, so the suite runs.
  go) [[ "$(CHANGES_CHECK_BASE="$base" GITHUB_OUTPUT='' .mise/changescheck.sh)" != *go=false* ]] ;;
  db-engine) reads ./internal/engine/ ;;
  db-api) reads ./internal/api/ ;;
  db-catalog) reads ./internal/catalog/ ;;
  db-providertest) reads ./internal/providertest/ ;;
  db-rest) reads ./internal/testenv/... ./cmd/substratectl/... ./cmd/substrated/... ;;
  esac
}

suite() { # <package>: one database suite, whole
  PKG="$1" SUBSTRATE_REQUIRE_PROVIDER_SUITES=1 .mise/dblock.sh .mise/dbshard.sh
}

run() {
  case "$1" in
  lint) mise run ci:lint ;;
  lint-go)
    # A changed config is still checked against its schema, from the network.
    touched '\.golangci\.yml$' || export SUBSTRATE_LINT_OFFLINE=1
    mise run ci:lint:go
    ;;
  console) mise run ci:console ;;
  console-test) mise run ci:console:test ;;
  apps-web) mise run ci:apps:web ;;
  go)
    # As `ci:go`. No other system has what the confinement cases test.
    if [ "$(uname -s)" = Linux ]; then export SUBSTRATE_TEST_REQUIRE_SANDBOX=1; fi
    mise run test:short
    ;;
  db-engine)
    # A quarter at a time: one process for the whole package takes over 8 GB.
    local shard failures=0
    for shard in 1 2 3 4; do SHARD=$shard SHARDS=4 suite internal/engine || failures=1; done
    return "$failures"
    ;;
  db-api) suite internal/api ;;
  db-catalog) suite internal/catalog ;;
  db-providertest) suite internal/providertest ;;
  db-rest)
    .mise/dblock.sh go test -count=1 -p 1 -timeout 12m -skip '^TestLive|^TestReleaseAcceptanceDrill$' \
      ./internal/testenv/... ./cmd/substratectl/... ./cmd/substrated/...
    ;;
  esac
}

# The lines that name a failure, then the end.
excerpt() {
  grep -E '^ *(--- )?FAIL|^panic:|^ +[A-Za-z0-9_]+_test\.go:[0-9]+:' "$1" | head -n 40
  echo "  the end of the log:"
  tail -n 60 "$1"
}

if [ "${#wanted[@]}" -eq 0 ]; then
  for step in "${steps[@]}"; do
    if needed "$step"; then wanted+=("$step"); fi
  done
fi
if [ "${#wanted[@]}" -eq 0 ]; then
  echo "ci:changed: nothing changed since ${base}"
  exit 0
fi
echo "ci:changed: ${wanted[*]}"
[ -z "$list" ] || exit 0

mkdir -p "$logs" || exit 2
failed=()
for step in "${wanted[@]}"; do
  if [[ "$step" == db-* ]] && [ "${#failed[@]}" -gt 0 ]; then
    echo "skipped  ${step}, after a failure"
    continue
  fi
  began=$SECONDS
  if (run "$step") >"$logs/$step.log" 2>&1; then
    echo "passed   ${step} in $((SECONDS - began)) s"
  else
    failed+=("$step")
    echo "FAILED   ${step} after $((SECONDS - began)) s, whole log in ${logs}/${step}.log"
    excerpt "$logs/$step.log"
  fi
done
if [ "${#failed[@]}" -gt 0 ]; then
  echo "ci:changed: failed: ${failed[*]}. To run one again: mise run ci:changed ${failed[0]}"
  exit 1
fi
echo "ci:changed: all that this change needs passed"
