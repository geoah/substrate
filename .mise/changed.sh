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
#   mise run ci:changed --quick             the same without the database suites
#   mise run ci:changed --list              name them and run nothing
#   mise run ci:changed lint-go db-engine   these steps, needed or not
#
# --quick takes minutes where the suites take most of an hour, and leaves those
# to CI. In their place it runs the tests that belong to the change, `db-own`:
# those of a changed test file, and those of the test files whose name begins
# like a changed source file's.
#
# A step's output goes to a file, and only a failure prints some of it. The
# database suites run last, one at a time, and only if all else passed: they
# take many times as long. Where SUBSTRATE_TEST_DATABASE_URL names no server,
# each starts a container.
#
# CHANGED_BASE overrides the base commit.
set -uo pipefail

cd "$(git rev-parse --show-toplevel)" || exit 2

steps=(lint lint-go console console-test apps-web go db-own db-engine db-api db-catalog db-providertest db-rest)
# Each worktree has its own.
logs="$(git rev-parse --git-path ci-changed)"

list=''
quick=''
wanted=()
for arg in "$@"; do
  case " --list --quick ${steps[*]} " in
  *" $arg "*) ;;
  *)
    echo "ci:changed: no step ${arg}. The steps are ${steps[*]}" >&2
    exit 2
    ;;
  esac
  case "$arg" in
  --list) list=1 ;;
  --quick) quick=1 ;;
  *) wanted+=("$arg") ;;
  esac
done

base="${CHANGED_BASE:-}"
if [ -z "$base" ] && ! base="$(git merge-base HEAD origin/main 2>/dev/null)"; then
  # The branch main says nothing of what was committed on it.
  if [ "$(git branch --show-current)" = main ] || ! base="$(git merge-base HEAD main 2>/dev/null)"; then
    echo "ci:changed: no base branch to compare with. Set CHANGED_BASE" >&2
    exit 2
  fi
fi
# The index too, as a commit would take it. --no-renames: both sides of a move
# are changes. -z: no name is quoted.
listed() {
  git diff -z --name-only --no-renames "$base" -- &&
    git diff -z --name-only --no-renames --cached "$base" -- &&
    git ls-files -z --others --exclude-standard
}
if ! changed="$(listed | tr '\0' '\n' | sort -u)"; then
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
  touched 'go\.(mod|sum)$|\.mise\.toml$|\.mise/(dbshard|dblock)\.sh$|kinds/|samples/|internal/testenv/' && return 0
  [ -n "$folders" ] || return 1
  local dirs
  dirs="$(go list -deps -test -f '{{.Dir}}' "$@")" || return 0
  grep -qxFf <(printf '%s\n' "$folders") <<<"$dirs"
}

# The tests of the database suites that belong to this change: a line for each
# package, or for each 400 tests of one, with their names joined by `|`.
own() {
  local file test
  while IFS= read -r file; do
    [[ "$file" =~ ^(internal/(engine|api|catalog|providertest|testenv)|cmd/substrate(ctl|d))/.*\.go$ ]] || continue
    for test in "$file" "${file%.go}"*_test.go; do
      [[ "$test" == *_test.go && -f "$test" ]] || continue
      sed -nE "s#^func ((Test|Example|Fuzz)[A-Za-z0-9_]*)\\(.*#${test%/*} \\1#p" "$test"
    done
  done <<<"$changed" | grep -vE ' (TestMain|TestLive.*|TestReleaseAcceptanceDrill)$' | sort -u |
    awk '$1 != package || ++count > 400 { if (names) print package, names; package = $1; names = ""; count = 1 }
      { names = names (names ? "|" : "") $2 }
      END { if (names) print package, names }'
}

needed() {
  # Without --quick the suites hold what db-own would run.
  case "${quick:-0} $1" in
  '1 db-own')
    [ -n "$(own)" ]
    return
    ;;
  '1 db-'* | '0 db-own') return 1 ;;
  esac
  case "$1" in
  lint) [ -n "$changed" ] ;;
  lint-go) touched '.*\.go$|go\.(mod|sum)$|\.golangci\.yml$|\.mise\.toml$' ;;
  # What a run of these three opened, by the files' access times.
  console)
    touched 'web/|apps/(kit/web/|tsconfig\.base\.json$)|kinds/|samples/|release-notes\.json$|\.editorconfig$|\.mise\.toml$' ||
      touched '(DESIGN|PRODUCT)\.md$|\.impeccable/|\.claude/skills/impeccable/'
    ;;
  console-test) touched 'web/|apps/kit/web/|kinds/|samples/|\.mise\.toml$' ;;
  apps-web) touched 'apps/([^/]*$|[^/]+/web/|.*\.(json|mjs)$)|web/console/(package\.json$|src/lib/api/)|\.editorconfig$|\.mise\.toml$' ;;
  # As CI's gate has it: one file that is not inert is enough.
  go) [ "$(.mise/changescheck.sh --inert <<<"$changed" | grep -c .)" -lt "$(grep -c . <<<"$changed")" ] ;;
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
    # The runner's platform, whatever this machine is.
    GOOS=linux GOARCH=amd64 mise run ci:lint:go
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
    # In parts: one process for the whole package takes over 8 GB, and a part
    # has 12 minutes.
    local shard failures=0
    for shard in 1 2 3 4 5 6 7 8; do SHARD=$shard SHARDS=8 suite internal/engine || failures=1; done
    return "$failures"
    ;;
  db-own)
    local package names failures=0
    # Called by name with nothing to run, it must not say that it passed.
    [ -n "$(own)" ] || { echo "no test of the database suites belongs to this change" && return 1; }
    while read -r package names <&3; do
      SUBSTRATE_REQUIRE_PROVIDER_SUITES=1 .mise/dblock.sh go test -count=1 -timeout 12m \
        -run "^(${names})\$" "./${package}/" || failures=1
    done 3< <(own)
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

# The lines that name a failure, then the end, without colors.
excerpt() {
  LC_ALL=C sed $'s/\033\\[[0-9;]*m//g' "$1" >"$1.plain"
  LC_ALL=C grep -aE '^ *(--- )?FAIL|^panic:|^ +[A-Za-z0-9_]+_test\.go:[0-9]+:|^[A-Za-z]*Error: ' "$1.plain" | head -n 40
  echo "  the end of the log:"
  tail -n 60 "$1.plain"
  rm -f "$1.plain"
}

end="${wanted[*]:-} passed. No other step ran"
if [ "${#wanted[@]}" -eq 0 ]; then
  end='all that this change needs passed'
  [ -z "$quick" ] || end='all but the database suites passed. CI runs those'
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
echo "ci:changed: ${end}"
