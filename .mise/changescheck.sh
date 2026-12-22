#!/usr/bin/env bash
#
# The path gate for the database suite: does this change touch anything a Go
# test result can depend on?
#
# Why it exists: the database suite is the slowest thing CI runs (the engine
# package alone is 380 to 500 seconds on the runner, before it was sharded),
# and a PR that edits only docs/, the console or a linter config paid for it
# every time. The workflow asks this script once, in its first job, and the
# `go test` job and the engine shards run only when the answer is `go=true`.
#
# The list below is the INERT set, not the relevant one. A file is relevant
# unless it matches a pattern known to be read by nothing a Go test runs,
# because the two mistakes are not symmetric: a missed inert pattern costs one
# needless test run, a missed relevant pattern is a red test that merged
# green. The folders of Go packages are checked first, because a package can
# embed what lies in its folder, so a README under kinds/ IS an input, and so
# are the files that LOOK inert and are read by a test across package lines:
# six docs pages, the Dockerfile, .goreleaser.yaml, and what the console and
# the server both hold (wire shapes, error codes, units, money). `lint:ci`
# holds the inert list against what Go embeds and against every path that a
# Go test names outside its own package.
#
# Two tests read every file, for words that the tree retired. `lint:words`
# runs them in the lint job, which no path gates.
#
# A push (to main, the only branch the workflow watches) has no base to diff
# against and is where the coverage profile comes from, so every job runs.
#
# Every failure here is a non-zero exit and no `go=` line, never `go=false`:
# a base this cannot resolve or a diff git refuses is a change nobody looked
# at, and the workflow's `go gate` turns the missing answer into a red check.
#
# Output: `go=true` or `go=false` on stdout, and the same line appended to
# $GITHUB_OUTPUT when the runner provides one, which is how the workflow reads
# it. CHANGES_CHECK_BASE overrides the base
# commit, for trying it by hand:
#   CHANGES_CHECK_BASE=HEAD~1 mise run ci:changes
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

# Inert: read by the lint, console and image jobs, which run regardless, and
# by no Go test. Everything else is relevant, including .mise/ (the scripts
# the test tasks call) and .mise.toml (the tasks themselves).
inert() {
  case "$1" in
  cmd/* | internal/* | kinds/* | samples/* | .github/workflows/ci.yml) return 1 ;;
  Dockerfile | .goreleaser.yaml) return 1 ;;
  docs/agents.md | docs/api.md | docs/operations.md) return 1 ;;
  docs/substratectl.md | docs/terms.md | docs/units.md) return 1 ;;
  web/console/src/lib/api/*.golden.json | web/console/src/lib/record-schema.ts) return 1 ;;
  web/console/src/lib/aggregate.rules.json | web/console/src/lib/unit-graph.shipped.json) return 1 ;;
  web/console/src/lib/money.ts) return 1 ;;
  docs/* | web/console/* | web/identity/* | .github/* | *.md) return 0 ;;
  LICENSE | .gitignore | .gitattributes | .editorconfig | .dockerignore) return 0 ;;
  .yamlfmt | .yamllint | .lychee.toml | .ruff.toml | .golangci.yml) return 0 ;;
  compose.yaml) return 0 ;;
  *) return 1 ;;
  esac
}

# --inert prints those of the names on standard input that are.
if [ "${1:-}" = --inert ]; then
  while IFS= read -r path; do
    if inert "$path"; then printf '%s\n' "$path"; fi
  done
  exit 0
fi

emit() {
  echo "ci:changes: go=$1 ($2)"
  if [ -n "${GITHUB_OUTPUT:-}" ]; then
    echo "go=$1" >>"$GITHUB_OUTPUT"
  fi
}

if [ "${GITHUB_EVENT_NAME:-}" = "push" ]; then
  emit true "a push runs every job"
  exit 0
fi

base_commit="${CHANGES_CHECK_BASE:-}"
# A pull request's checkout is its merge commit (refs/pull/N/merge), whose
# first parent is the base branch's tip it was merged onto. The merge base
# with the base branch is that parent even after the branch moves on, so the
# diff is the same, and two commits of history (`fetch-depth: 2`) hold it.
# The unshallow below cost every gated job 2 to 6 s. GitHub sets GITHUB_SHA
# to that merge commit and GITHUB_REF to the merge ref whatever a job checks
# out, so HEAD equal to GITHUB_SHA is the one sign the checkout is the merge
# commit. Any other checkout (a PR head that is itself a merge has the wrong
# first parent), or a merge commit whose parents were not fetched, takes the
# merge base path.
if [ -z "$base_commit" ] && [ "${GITHUB_EVENT_NAME:-}" = "pull_request" ] &&
  [ "$(git rev-parse HEAD)" = "${GITHUB_SHA:-}" ] &&
  git rev-parse --verify --quiet 'HEAD^2' >/dev/null; then
  base_commit="$(git rev-parse 'HEAD^1')"
fi
if [ -z "$base_commit" ]; then
  base_branch="${GITHUB_BASE_REF:-main}"
  # A CI checkout is shallow; the merge base needs history.
  if [ -f "$(git rev-parse --git-dir)/shallow" ]; then
    git fetch --quiet --unshallow origin || git fetch --quiet origin
  fi
  if git rev-parse --verify --quiet "origin/${base_branch}" >/dev/null; then
    base_commit="$(git merge-base HEAD "origin/${base_branch}")"
  elif git rev-parse --verify --quiet "${base_branch}" >/dev/null; then
    base_commit="$(git merge-base HEAD "${base_branch}")"
  elif [ -n "${CI:-}" ]; then
    # In CI this decides whether the suite runs at all. A base it cannot
    # resolve means the fetch above failed, and answering `false` would skip
    # the suite on a change nobody looked at.
    echo "ci:changes: cannot resolve base branch ${base_branch}; refusing to skip the suite" >&2
    exit 1
  else
    emit true "no base branch to diff against"
    exit 0
  fi
fi

# The diff against the working tree, captured so a git failure (a base that
# names no commit) is this script's failure and not a silently empty list.
# --no-renames: a detected rename reports only its destination, so moving a
# Go file onto an inert path would otherwise read as an inert change; both
# sides must be seen. Then the untracked files a laptop has and a CI checkout
# never does, so a hand run sees the file just created.
if ! changed="$(git diff --name-only --no-renames "$base_commit")"; then
  echo "ci:changes: git diff against ${base_commit} failed; refusing to skip the suite" >&2
  exit 1
fi
untracked="$(git ls-files --others --exclude-standard)"

while IFS= read -r path; do
  [ -n "$path" ] || continue
  if ! inert "$path"; then
    emit true "${path} can change a Go result"
    exit 0
  fi
done <<<"${changed}"$'\n'"${untracked}"

emit false "no changed file since ${base_commit} is read by a Go test"
