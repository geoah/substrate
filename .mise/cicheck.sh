#!/usr/bin/env bash
#
# The CI scripts' own tests.
#
# .mise/changed.sh is the thirteenth: it says that a change is ready for a
# pull request, so a step it leaves out is a check that fails there. Each
# scenario is a change to a throwaway repository and the steps it must call
# for, with a fake go that says what each package is built from. The runs
# after them use a fake mise.
#
# .mise/reposettings.sh is the twelfth: an admin runs it against the live
# repository, so a wrong call is a setting nobody sees change. It runs
# against a fake gh at the end, and the `release` environment must end with
# main's deployment policy alone, whatever policies it had.
#
# .github/zizmor.yml is the eleventh, and the one that is not a script: each
# entry in it is a finding the lint job stops failing on, so an entry wider
# than its reason turns the workflow check off without a red build. Its
# entries are held to a list written here, and a scratch copy of .github
# with one checkout keeping its token, and one with a guarded `workflow_run`
# workflow the file does not name, must each still fail zizmor, at the end.
#
# .mise/toolchaincheck.sh is the tenth: it holds every copy of a toolchain pin
# to its source, so a wrong pass is an image, a CI job or a laptop on a
# version nobody reviewed. Each of its rules runs against a scratch copy of
# the files it reads with one thing broken (one copy of one pin moved, or uv
# added to an `apk add`), and must name it.
#
# .mise/cipostgres.sh is the ninth: it starts the database jobs' Postgres and
# says when it is ready, so a wrong answer is a suite run against a server
# still in its init scripts, or a job that hangs to its timeout on a pull
# that failed. Its scenarios run against a fake docker. Beside them, every
# pg_isready the tree runs is held to TCP (#869), the ruleset's required
# checks to one job each, every `ci:*` task a workflow runs to `mise run
# ci`, and every database suite a task runs to .mise/dblock.sh.
#
# .mise/releasegate.sh is the eighth: it decides whether a release-please run
# may tag, so a wrong pass is a public release whose commit ci never passed.
# Its scenarios run against a fake gh, at the end.
#
# .mise/imagemain.sh is the seventh: it pushes one image tag per main commit
# and points `latest` at main's tip, so a wrong answer is a tag that names two
# different builds, or a `latest` moved back to an older commit. Its scenarios
# run against a fake docker and a fake mise, at the end.
#
# .mise/gocache.sh is the sixth: it decides what a saved Go build cache entry
# keeps, so a wrong cut is an entry that grows on every main commit until it
# evicts the others, or one that drops what the next run needs.
#
# .mise/llmliveissue.sh is the fifth: it keeps the weekly `llm live` job's
# one tracking issue, so a wrong answer is a second issue every week or a
# failure nobody is told about. Its scenarios run against a fake gh.
#
# .mise/decisionscheck.sh is the fourth: it decides whether a decision
# record's number is already taken on another branch, so a wrong pass is the
# collision issue #587 describes, found only after the merge.
#
# .mise/commitscheck.sh is the third: it decides whether a pull request's
# titles can be read into the changelog, so a wrong pass is a change the
# release never lists or a break that ships without its steps. Its scenarios
# are at the end.
#
# Two scripts decide what the database suite runs: .mise/changescheck.sh
# decides whether it runs at all, and .mise/shardselect.sh decides which tests
# each engine shard runs. A wrong answer from either is a green build that
# tested nothing, which no other check would see. So each scenario below is
# a throwaway git repository the gate is run against, with the verdict it must
# give, and the partition is run over a fixed list that every shard together
# must reproduce exactly once.
#
# No `-e` around the assertions: every scenario is reported, not just the
# first to break. The scripts under test run with their own `set -e`.
set -uo pipefail

cd "$(git rev-parse --show-toplevel)" || exit 2
changescheck="$PWD/.mise/changescheck.sh"
changedsteps="$PWD/.mise/changed.sh"
shardselect="$PWD/.mise/shardselect.sh"
commitscheck="$PWD/.mise/commitscheck.sh"
decisionscheck="$PWD/.mise/decisionscheck.sh"
llmliveissue="$PWD/.mise/llmliveissue.sh"
gocache="$PWD/.mise/gocache.sh"
imagemain="$PWD/.mise/imagemain.sh"
releasegate="$PWD/.mise/releasegate.sh"
cipostgres="$PWD/.mise/cipostgres.sh"
toolchaincheck="$PWD/.mise/toolchaincheck.sh"
# The checks below read .mise.toml with tomllib, which is Python 3.11's, and
# a Mac's own python3 is older: they run in the tree's environment instead.
python="$PWD/.mise/python.sh"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

fail=0
flag() {
  fail=1
  printf 'lint:ci: %s\n' "$*" >&2
}

# --- the path gate -------------------------------------------------------

# A repository with one commit on main holding a file of every class the
# gate distinguishes, so a scenario is one branch and one commit off it.
repo="$tmp/repo"
git init --quiet --initial-branch=main "$repo"
g() { git -C "$repo" -c user.name=ci -c user.email=ci@example.com -c commit.gpgsign=false "$@"; }
seed() {
  mkdir -p "$repo/$(dirname "$1")"
  printf '%s\n' "${2:-seed}" >"$repo/$1"
}
seed internal/engine/x.go 'package engine'
seed docs/a.md
seed kinds/core/k.yaml 'kind: x'
seed web/console/p.json '{}'
seed .github/workflows/ci.yml 'name: ci'
seed .github/workflows/release.yml 'name: release'
seed README.md
seed Dockerfile 'FROM scratch'
seed .goreleaser.yaml 'version: 2'
seed compose.yaml 'services: {}'
seed web/console/src/lib/api/wire.golden.json '{}'
seed web/console/src/lib/record-schema.ts 'export {}'
g add -A && g commit --quiet -m base

# gate <env...>: run the gate in the repository's working tree with a
# CONTROLLED environment; capture stdout, the exit status and the
# GITHUB_OUTPUT lines. Every variable changescheck.sh reads is unset first and
# a scenario sets exactly what it means to: this test runs inside the lint job
# on a push to main, where the runner's own GITHUB_EVENT_NAME=push would make
# every scenario answer "a push runs every job" and its CI=true would turn the
# laptop fallback into a refusal. The PR runs never saw that, main did.
scrub=(env -u GITHUB_EVENT_NAME -u GITHUB_BASE_REF -u GITHUB_REF -u GITHUB_SHA -u CI -u GITHUB_OUTPUT -u CHANGES_CHECK_BASE)
gate_out=""
gate_status=0
gate_output_lines=0
gate() {
  local output="$tmp/output"
  : >"$output"
  gate_out="$(cd "$repo" && "${scrub[@]}" GITHUB_OUTPUT="$output" "$@" "$changescheck" 2>"$tmp/stderr")"
  gate_status=$?
  gate_output_lines="$(grep -c . "$output")"
}

# scenario <name> <expected go=> <setup...>: a branch off main, the setup
# applied and committed, the gate run against `main`, the tree reset.
scenario() {
  local name="$1" expected="$2"
  shift 2
  g checkout --quiet -b "$name" main
  "$@"
  g add -A && g commit --quiet --allow-empty -m "$name"
  gate CHANGES_CHECK_BASE=main
  case "$gate_out" in
  *"go=${expected}"*) ;;
  *) flag "${name}: expected go=${expected}, got '${gate_out}' (exit ${gate_status})" ;;
  esac
  [ "$gate_status" -eq 0 ] || flag "${name}: exit ${gate_status}, expected 0"
  [ "$gate_output_lines" -eq 1 ] || flag "${name}: GITHUB_OUTPUT has ${gate_output_lines} lines, expected exactly one go= line"
  g checkout --quiet main
}

touch_file() { printf 'changed\n' >>"$repo/$1"; }
# Invoked through `scenario`'s arguments, which shellcheck cannot follow.
# shellcheck disable=SC2329
touch_two() {
  touch_file "$1"
  touch_file "$2"
}

scenario docs-only false touch_file docs/a.md
scenario console-and-other-workflow false touch_two web/console/p.json .github/workflows/release.yml
scenario root-markdown false touch_file README.md
scenario go-file true touch_file internal/engine/x.go
scenario kinds-readme true seed kinds/core/README.md
scenario the-workflow-itself true touch_file .github/workflows/ci.yml
scenario new-unlisted-class true seed .mise/new.sh
scenario compose false touch_file compose.yaml
# Files a test reads across package lines: internal/build reads the
# Dockerfile and .goreleaser.yaml, internal/substrate and internal/vocabulary
# read two files under the console tree that is otherwise inert.
scenario dockerfile true touch_file Dockerfile
scenario goreleaser true touch_file .goreleaser.yaml
scenario wire-golden true touch_file web/console/src/lib/api/wire.golden.json
scenario record-schema true touch_file web/console/src/lib/record-schema.ts
# What Go embeds, and what a Go test names by a path out of its own package.
# One of them that read as inert would turn main red after a green pull request.
"$python" - >"$tmp/read-by-go" <<'PY' || flag "cannot tell which files Go reads"
import re, subprocess
from posixpath import dirname, join, normpath

files = set(subprocess.run(["git", "ls-files", "-z"], capture_output=True, text=True, check=True).stdout.split("\0"))
paths = set()
for source in files:
    if not source.endswith(".go"):
        continue
    folder, text = dirname(source), open(source, encoding="utf-8").read()
    for patterns in re.findall(r"^//go:embed (.+)$", text, re.M):
        paths.update(join(folder, p.removeprefix("all:")) for p in patterns.split())
    if not source.endswith("_test.go"):
        continue
    paths.update(join(folder, p) for p in re.findall(r'"((?:\.\./)+[^"\n]+)"', text))
    for args in re.findall(r"\bJoin\(([^()]+)\)", text):
        # What is no literal can be any one name.
        parts = [a.strip()[1:-1] if a.strip()[:1] == '"' == a.strip()[-1:] else "*" for a in args.split(",")]
        if parts[0].startswith(".."):
            paths.add(join(folder, *parts))
        elif parts[0] == "*" and len(parts) > 2 and join(*parts[1:]) in files:
            paths.add(join(*parts[1:]))
# A path to the root alone says nothing. A folder stands for all it holds.
paths = {p for p in map(normpath, paths) if p != "." and p[0] != "*"}
read = re.compile("(%s)(/.*)?" % "|".join(re.escape(p).replace(r"\*", "[^/]*") for p in paths))
for f in sorted(files):
    if read.fullmatch(f) and not f.endswith(".go"):
        print(f)
PY
# One of each kind: joined, embedded, and a path in one piece.
for file in docs/terms.md internal/mcp/guide/agents.md web/console/src/lib/money.ts; do
  grep -qxF "$file" "$tmp/read-by-go" || flag "the files that Go reads lack ${file}"
done
inert_reads="$("$changescheck" --inert <"$tmp/read-by-go")"
[ -z "$inert_reads" ] || flag "Go reads these, and ${changescheck##*/} calls them inert: ${inert_reads//$'\n'/ }"
# A rename onto an inert path: git's rename detection would report only the
# destination, docs/x.md, and the gate would wave a deleted Go file through.
scenario rename-go-onto-docs true g mv internal/engine/x.go docs/x.md


# The base resolved from the branch rather than CHANGES_CHECK_BASE: `main`
# exists and origin/main does not, which is the laptop case.
g checkout --quiet -b resolved-base main
touch_file docs/a.md
g add -A && g commit --quiet -m resolved-base
gate
case "$gate_out" in *"go=false"*) ;; *) flag "resolved-base: expected go=false via the merge base with main, got '${gate_out}'" ;; esac
g checkout --quiet main

# An untracked file counts too: a hand run sees the file just created.
seed samples/new/thing.yaml 'kind: y'
gate CHANGES_CHECK_BASE=main
case "$gate_out" in *"go=true"*) ;; *) flag "untracked samples file: expected go=true, got '${gate_out}'" ;; esac
rm -rf "$repo/samples/new"

# A push answers true without a diff, whatever the tree holds.
gate GITHUB_EVENT_NAME=push
case "$gate_out" in *"go=true"*) ;; *) flag "push: expected go=true, got '${gate_out}'" ;; esac

# A base that names no commit is a FAILURE, never a verdict: exit non-zero
# and no go= line written, so the workflow's gate goes red.
gate CHANGES_CHECK_BASE=definitely-not-a-commit
[ "$gate_status" -ne 0 ] || flag "unresolvable base: exit 0, expected a failure"
[ "$gate_output_lines" -eq 0 ] || flag "unresolvable base: GITHUB_OUTPUT got a go= line, expected none"
case "$gate_out" in *"go="*) flag "unresolvable base: printed a verdict '${gate_out}'" ;; esac

# In CI with no base branch at all (no origin/main, no main): refuse.
lone="$tmp/lone"
git init --quiet --initial-branch=work "$lone"
printf 'x\n' >"$lone/f"
git -C "$lone" -c user.name=ci -c user.email=ci@example.com -c commit.gpgsign=false add -A
git -C "$lone" -c user.name=ci -c user.email=ci@example.com -c commit.gpgsign=false commit --quiet -m lone
if (cd "$lone" && "${scrub[@]}" CI=1 GITHUB_OUTPUT="$tmp/lone-output" "$changescheck" >/dev/null 2>&1); then
  flag "CI without a base branch: exit 0, expected a refusal"
fi

# A pull request's checkout, made the way actions/checkout makes it: a fresh
# repository fetching refs/pull/1/merge from an origin at a depth. At depth 2
# the merge commit's parents are there, so the gate diffs against HEAD^1 and
# fetches nothing: the clone must still be shallow after it. At depth 1 they
# are not, and the gate falls back to unshallowing for the merge base. These
# run last against $repo because they move its main.
#
# pr_merge <name> <main-side setup> <branch-side setup>: a branch off main
# with the branch-side change, main moved on by the main-side change, and
# the branch merged onto main's tip by `git merge --no-ff` and published as
# refs/pull/1/merge, as GitHub builds it.
pr_merge() {
  local name="$1" main_side="$2" branch_side="$3"
  g checkout --quiet -b "$name" main
  "$branch_side"
  g add -A && g commit --quiet -m "$name"
  g checkout --quiet main
  "$main_side"
  g add -A && g commit --quiet -m "${name}: main moves"
  g checkout --quiet --detach main
  g merge --quiet --no-ff --no-edit "$name" >/dev/null
  g update-ref refs/pull/1/merge HEAD
  g checkout --quiet main
}
# pr_gate <name> <depth> <GITHUB_SHA: head|other> <expected go=> <shallow after: yes|no>
# GITHUB_REF is the merge ref in every scenario, as it is on every
# pull_request run whatever the job checked out; `other` is a GITHUB_SHA
# that is not the checkout's HEAD, as for a job that checked out another
# commit than the merge commit GitHub built.
pr_gate() {
  local name="$1" depth="$2" sha="$3" expected="$4" shallow="$5" clone="$tmp/pr-$1"
  git init --quiet "$clone"
  git -C "$clone" remote add origin "file://$repo"
  git -C "$clone" fetch --quiet --depth "$depth" origin +refs/pull/1/merge:refs/remotes/pull/1/merge
  git -C "$clone" checkout --quiet --detach refs/remotes/pull/1/merge
  case "$sha" in
  head) sha="$(git -C "$clone" rev-parse HEAD)" ;;
  other) sha="$(g rev-parse main)" ;;
  esac
  : >"$tmp/output"
  gate_out="$(cd "$clone" && "${scrub[@]}" CI=true GITHUB_EVENT_NAME=pull_request GITHUB_REF=refs/pull/1/merge GITHUB_SHA="$sha" GITHUB_BASE_REF=main GITHUB_OUTPUT="$tmp/output" "$changescheck" 2>"$tmp/stderr")"
  gate_status=$?
  case "$gate_out" in
  *"go=${expected}"*) ;;
  *) flag "${name}: expected go=${expected}, got '${gate_out}' (exit ${gate_status}): $(cat "$tmp/stderr")" ;;
  esac
  [ "$gate_status" -eq 0 ] || flag "${name}: exit ${gate_status}, expected 0"
  [ "$(cat "$tmp/output")" = "go=${expected}" ] ||
    flag "${name}: GITHUB_OUTPUT holds '$(cat "$tmp/output")', expected exactly go=${expected}"
  if [ -f "$clone/.git/shallow" ]; then
    [ "$shallow" = yes ] || flag "${name}: the clone is still shallow, expected the fallback to fetch the history"
  else
    [ "$shallow" = no ] || flag "${name}: the gate fetched the history, expected it to answer from HEAD^1"
  fi
}
# Invoked through pr_merge's arguments, which shellcheck cannot follow.
# shellcheck disable=SC2329
change_go() { touch_file internal/engine/x.go; }
# shellcheck disable=SC2329
change_docs() { touch_file docs/a.md; }
# shellcheck disable=SC2329
change_readme() { touch_file README.md; }

pr_merge pr-go change_readme change_go
pr_gate pr-merge-go 2 head true yes
# main's own Go change is not the pull request's: HEAD^1 already holds it.
pr_merge pr-docs change_go change_docs
pr_gate pr-merge-docs 2 head false yes
pr_gate pr-merge-depth-one 1 head false no
# The pull request's own head after merging main into it, checked out in
# place of GitHub's merge commit: its HEAD^1 is the branch's previous commit,
# not the base, so only the merge base sees the branch's Go change.
pr_merge pr-head change_docs change_go
g checkout --quiet --detach 'refs/pull/1/merge^2'
g merge --quiet --no-ff --no-edit main >/dev/null
g update-ref refs/pull/1/merge HEAD
g checkout --quiet main
pr_gate pr-head-is-a-merge 2 other true no

# --- the checks that a change needs ----------------------------------------

# Its own repository: the script calls the path gate and the suites by their
# paths in the tree.
steps="$tmp/steps"
git init --quiet --initial-branch=main "$steps"
sg() { git -C "$steps" -c user.name=ci -c user.email=ci@example.com -c commit.gpgsign=false "$@"; }
sseed() {
  mkdir -p "$steps/$(dirname "$1")"
  printf '%s\n' "${2:-seed}" >"$steps/$1"
}
for file in internal/engine/x.go internal/engine/migrations/1.up.sql internal/api/x.go internal/catalog/x.go \
  internal/testenv/x.go internal/lone/x.go cmd/substrated/x.go kinds/core/k.yaml samples/s.yaml docs/a.md \
  web/console/p.json apps/kit/web/client/x.ts apps/kit/x.swift .golangci.yml go.mod AGENTS.md; do
  sseed "$file"
done
sseed internal/engine/x_db_test.go "$(printf 'func %s\n' 'TestMain(m *testing.M) {' 'TestX2(t *testing.T) {' 'TestX1(t *testing.T) {' 'helper(t *testing.T) {')"
sseed internal/engine/xy_db_test.go 'func ExampleXY() {'
sseed internal/engine/other_db_test.go 'func TestOther(t *testing.T) {'
sseed cmd/substratectl/commands/a_test.go 'func TestA(t *testing.T) {'
mkdir -p "$steps/.mise" "$tmp/stepbin"
cp "$changescheck" "$steps/.mise/changescheck.sh"
# A suite says its name, its shard and what it runs under, and fails if asked to.
for script in dblock dbshard; do
  cat >"$steps/.mise/$script.sh" <<'FAKE'
#!/usr/bin/env bash
if [ "$#" -gt 0 ]; then exec "$@"; fi
echo "suite ${PKG} ${SHARD:-1}/${SHARDS:-1} ${SUBSTRATE_REQUIRE_PROVIDER_SUITES}" >>"$FAKE_LOG"
[ "${FAKE_FAIL:-}" != "$PKG" ]
FAKE
done
chmod +x "$steps"/.mise/*.sh
sg add -A && sg commit --quiet -m base
sg update-ref refs/remotes/origin/main main
# internal/api and internal/testenv are built from internal/engine.
cat >"$tmp/stepbin/go" <<'FAKE'
#!/usr/bin/env bash
if [ "$1" = test ]; then
  args="$*"
  case "$args" in
  *' -run '*) echo "own ${args#test } ${SUBSTRATE_REQUIRE_PROVIDER_SUITES:-}" >>"$FAKE_LOG" ;;
  *) echo "go test" >>"$FAKE_LOG" ;;
  esac
  [ "${FAKE_FAIL:-}" != "${*: -1}" ]
  exit
fi
[ -z "${FAKE_LIST_FAILS:-}" ] || exit 1
for arg in "$@"; do
  case "$arg" in
  ./internal/engine/) echo "$PWD/internal/engine" ;;
  ./internal/api/) printf '%s\n' "$PWD/internal/api" "$PWD/internal/engine" ;;
  ./internal/testenv/...) printf '%s\n' "$PWD/internal/testenv" "$PWD/internal/engine" ;;
  ./internal/*/ | ./cmd/*/...) dir="${arg%/...}" && dir="${dir%/}" && echo "$PWD/${dir#./}" ;;
  esac
done
FAKE
cat >"$tmp/stepbin/mise" <<'FAKE'
#!/usr/bin/env bash
echo "$* ${SUBSTRATE_LINT_OFFLINE:-}${GOOS:+ $GOOS/$GOARCH}" >>"$FAKE_LOG"
if [ "${FAKE_FAIL:-}" = "$2" ]; then
  echo "    x_test.go:7: the reason"
  printf '\033[31m FAIL \033[39m a.test.ts > says why\n\033[31mTypeError: \033[39mthe cause\n'
  seq 100
  exit 1
fi
FAKE
chmod +x "$tmp/stepbin/go" "$tmp/stepbin/mise"
steps_out=""
steps_status=0
changed_steps() { # <env...> -- <args...>
  local vars=()
  while [ "$1" != -- ]; do
    vars+=("$1")
    shift
  done
  shift
  : >"$tmp/steps.log"
  steps_out="$(cd "$steps" && "${scrub[@]}" -u CHANGED_BASE PATH="$tmp/stepbin:$PATH" TMPDIR="$tmp" FAKE_LOG="$tmp/steps.log" \
    ${vars[@]+"${vars[@]}"} "$changedsteps" "$@" 2>&1)"
  steps_status=$?
}
# calls_for <file> <steps...>: a change to that file, first in the working
# tree and then committed.
branches=0
calls_for() {
  local file="$1" how
  shift
  for how in uncommitted committed; do
    if [ "$how" = uncommitted ]; then
      # On main itself the change would count for every case after this one.
      branches=$((branches + 1))
      sg checkout --quiet -b "changed-$branches" main || {
        flag "no branch for a change to ${file}"
        return
      }
      sseed "$file" changed
    else
      sg add -A && sg commit --quiet -m changed
    fi
    changed_steps -- --list
    [ "$steps_out" = "ci:changed: $*" ] && [ "$steps_status" -eq 0 ] ||
      flag "a change to ${file}, ${how}, calls for '${steps_out}' (exit ${steps_status}), expected $*"
  done
  sg checkout --quiet main
}
calls_for docs/a.md lint
calls_for AGENTS.md lint
calls_for docs/new.md lint
calls_for DESIGN.md lint console
calls_for .editorconfig lint console apps-web
calls_for apps/tasks/contract/case.json lint apps-web go
calls_for web/console/p.json lint console console-test
calls_for web/console/é.ts lint console console-test
calls_for apps/kit/web/client/x.ts lint console console-test apps-web go
calls_for apps/kit/x.swift lint go
calls_for apps/pnpm-lock.yaml lint apps-web go
calls_for .golangci.yml lint lint-go
calls_for internal/lone/x.go lint lint-go go
calls_for internal/engine/x.go lint lint-go go db-engine db-api db-rest
calls_for internal/engine/migrations/1.up.sql lint go db-engine db-api db-rest
calls_for internal/catalog/x.go lint lint-go go db-catalog
calls_for internal/catalog/testdata/new.yaml lint go db-catalog
calls_for cmd/substrated/x.go lint lint-go go db-rest
calls_for internal/testenv/testdata/kept/new.json lint go db-engine db-api db-catalog db-providertest db-rest
calls_for samples/s.yaml lint console console-test go db-engine db-api db-catalog db-providertest db-rest
calls_for kinds/core/k.yaml lint console console-test go db-engine db-api db-catalog db-providertest db-rest
calls_for go.mod lint lint-go go db-engine db-api db-catalog db-providertest db-rest

changed_steps -- --list
[[ "$steps_out" == "ci:changed: nothing changed since "* ]] && [ "$steps_status" -eq 0 ] || flag "no change: '${steps_out}' (exit ${steps_status})"
changed_steps -- lint nonsense
[[ "$steps_out" == *"no step nonsense"* ]] && [ "$steps_status" -eq 2 ] && [ ! -s "$tmp/steps.log" ] ||
  flag "an unknown step: '${steps_out}' (exit ${steps_status}), expected a refusal before any step"
changed_steps CHANGED_BASE=definitely-not-a-commit --
[ "$steps_status" -eq 2 ] || flag "an unresolvable base: exit ${steps_status}, expected 2"
# Without origin/main, main itself has no base, and a branch off it has.
sg update-ref -d refs/remotes/origin/main
changed_steps -- --list
[ "$steps_status" -eq 2 ] || flag "main with nothing to compare with: '${steps_out}' (exit ${steps_status}), expected 2"
sg checkout --quiet -b no-remote
sseed docs/a.md changed
changed_steps -- --list
[ "$steps_out" = "ci:changed: lint" ] || flag "a branch without a remote: '${steps_out}' (exit ${steps_status})"
sg update-ref refs/remotes/origin/main main
# What is staged counts, whatever the working tree says since.
sseed internal/lone/x.go changed
sg add -A
sseed internal/lone/x.go
changed_steps -- --list
[ "$steps_out" = "ci:changed: lint lint-go go" ] || flag "a staged change, taken back since: '${steps_out}'"
sg checkout --quiet --force main

sg checkout --quiet -b steps-run main
sseed internal/engine/x.go changed
# A list that cannot be read must not pass for a suite that nothing touched.
changed_steps FAKE_LIST_FAILS=1 -- --list
[ "$steps_out" = "ci:changed: lint lint-go go db-engine db-api db-catalog db-providertest db-rest" ] ||
  flag "go list failed: '${steps_out}', expected every database suite"
changed_steps --
[ "$steps_status" -eq 0 ] && [[ "$steps_out" == *"ci:changed: all that this change needs passed" ]] ||
  flag "steps that pass: exit ${steps_status}: ${steps_out}"
want="$(printf '%s\n' 'run ci:lint ' 'run ci:lint:go 1 linux/amd64' 'run test:short ' 'suite internal/engine '{1,2,3,4,5,6,7,8}'/8 1' 'suite internal/api 1/1 1' 'go test')"
[ "$(cat "$tmp/steps.log")" = "$want" ] || flag "steps that pass ran '$(cat "$tmp/steps.log")', expected '${want}'"
changed_steps FAKE_FAIL=ci:lint --
[ "$steps_status" -eq 1 ] || flag "a step that fails: exit ${steps_status}, expected 1"
[[ "$steps_out" == *"FAILED   lint after"*"x_test.go:7: the reason"*" FAIL  a.test.ts > says why"*"TypeError: the cause"*"passed   go in"*"skipped  db-engine"*"failed: lint. "* ]] ||
  flag "a step that fails printed '${steps_out}'"
[ -s "$steps/.git/ci-changed/lint.log" ] || flag "a step that fails left no log"
[ "$(cat "$tmp/steps.log")" = "$(printf '%s\n' "$want" | head -3)" ] || flag "after a failure ran '$(cat "$tmp/steps.log")'"
changed_steps FAKE_FAIL=internal/engine --
[[ "$steps_out" == *"FAILED   db-engine"*"skipped  db-api"* ]] && [ "$steps_status" -eq 1 ] ||
  flag "a suite that fails: exit ${steps_status}: ${steps_out}"
changed_steps -- db-api
[ "$(cat "$tmp/steps.log")" = "suite internal/api 1/1 1" ] || flag "one step by name ran '$(cat "$tmp/steps.log")'"
# A step run again after a failure is not the whole check.
for how in '' --quick; do
  changed_steps -- ${how:+"$how"} db-api
  [[ "$steps_out" == *"ci:changed: db-api passed. No other step ran" ]] || flag "one step by name, '${how}', ended with '${steps_out}'"
done
# The short run: of the suites only the tests that belong to the change.
changed_steps -- --quick --list
[ "$steps_out" = "ci:changed: lint lint-go go db-own" ] || flag "--quick calls for '${steps_out}'"
changed_steps -- --quick
own='own -count=1 -timeout 12m -run'
want="$(printf '%s\n' "$(head -3 <<<"$want")" "$own"' ^(ExampleXY|TestX1|TestX2)$ ./internal/engine/ 1')"
[ "$steps_status" -eq 0 ] && [ "$(cat "$tmp/steps.log")" = "$want" ] ||
  flag "--quick ran '$(cat "$tmp/steps.log")' (exit ${steps_status}), expected '${want}'"
[[ "$steps_out" == *"ci:changed: all but the database suites passed. CI runs those" ]] || flag "--quick ended with '${steps_out}'"
changed_steps FAKE_FAIL=./internal/engine/ -- --quick
[ "$steps_status" -eq 1 ] && [[ "$steps_out" == *"FAILED   db-own"* ]] || flag "a test of the change that fails: exit ${steps_status}: ${steps_out}"
changed_steps FAKE_FAIL=ci:lint -- --quick
[ "$steps_status" -eq 1 ] && [[ "$steps_out" == *"skipped  db-own"* ]] || flag "--quick after a failure: exit ${steps_status}: ${steps_out}"
# A changed test file brings its own tests alone, and each package runs apart.
sg checkout --quiet --force main
sg clean -fdq
sg checkout --quiet -b steps-own
sseed internal/engine/x_db_test.go 'func TestX3(t *testing.T) {'
sseed cmd/substratectl/commands/a.go changed
sseed internal/lone/x_test.go 'func TestLone(t *testing.T) {'
want="$(printf '%s\n' "$own"' ^(TestA)$ ./cmd/substratectl/commands/ 1' "$own"' ^(TestX3)$ ./internal/engine/ 1')"
changed_steps -- db-own
[ "$steps_status" -eq 0 ] && [ "$(cat "$tmp/steps.log")" = "$want" ] || flag "db-own ran '$(cat "$tmp/steps.log")' (exit ${steps_status})"
# What fails in the first package fails the step, and the second runs all the same.
changed_steps FAKE_FAIL=./cmd/substratectl/commands/ -- db-own
[ "$steps_status" -eq 1 ] && [ "$(cat "$tmp/steps.log")" = "$want" ] ||
  flag "db-own with a failure in its first package: exit ${steps_status}, ran '$(cat "$tmp/steps.log")'"
# 401 tests are a run of 400 and one more.
sseed internal/engine/x_db_test.go "$(seq -f 'func Test%.0f(t *testing.T) {' 1000 1400)"
changed_steps -- db-own
{ [ "$(grep -oE 'Test1[0-9]{3}' "$tmp/steps.log" | sort -u | grep -c .)" -eq 401 ] && grep -qF -- "${own} ^(Test1400)\$ ./internal/engine/" "$tmp/steps.log"; } ||
  flag "401 tests ran as '$(cut -c1-60 "$tmp/steps.log")'"
sg checkout --quiet --force main
sg clean -fdq
sg checkout --quiet -b steps-ownless
sseed internal/api/x.go changed
# The suites skip a live test too.
sseed internal/engine/live_test.go 'func TestLiveX(t *testing.T) {'
changed_steps -- --quick --list
[ "$steps_out" = "ci:changed: lint lint-go go" ] || flag "--quick for files without tests to run calls for '${steps_out}'"
changed_steps -- db-own
[ "$steps_status" -eq 1 ] && [[ "$steps_out" == *"no test of the database suites belongs to this change"* ]] ||
  flag "db-own without a test: exit ${steps_status}: ${steps_out}"
sg checkout --quiet --force steps-run
sseed internal/engine/x.go changed
# A new linter config is checked against its schema.
sseed .golangci.yml changed
changed_steps -- lint-go
[ "$(cat "$tmp/steps.log")" = "run ci:lint:go  linux/amd64" ] || flag "a changed linter config ran '$(cat "$tmp/steps.log")'"
sg checkout --quiet --force main

# --- the shard partition ------------------------------------------------

# 23 names, handed over in reverse: the partition sorts, and 23 does not
# divide by 8, so the shards are uneven by one and the last ones are short.
# A Fuzz target and an Example are in the list, because dbshard.sh keeps
# them and they must land in a shard like any Test.
names="$(printf 'FuzzParse\nExampleOpen\n'; for i in $(seq 21 -1 1); do printf 'Test%02d\n' "$i"; done)"
sorted="$(printf '%s\n' "$names" | LC_ALL=C sort)"
union=""
for k in 1 2 3 4 5 6 7 8; do
  if ! part="$(printf '%s\n' "$names" | SHARD=$k SHARDS=8 "$shardselect" 2>"$tmp/stderr")"; then
    flag "shard ${k}/8 failed: $(cat "$tmp/stderr")"
    continue
  fi
  count="$(printf '%s\n' "$part" | grep -c .)"
  [ "$count" -eq 3 ] || [ "$count" -eq 2 ] || flag "shard ${k}/8 has ${count} names, expected 2 or 3"
  union="${union}${part}"$'\n'
done
union_sorted="$(printf '%s' "$union" | grep . | LC_ALL=C sort)"
[ "$union_sorted" = "$sorted" ] || flag "the eight shards together are not the list: $(diff <(printf '%s\n' "$sorted") <(printf '%s\n' "$union_sorted") | head -5)"
dupes="$(printf '%s\n' "$union_sorted" | uniq -d)"
[ -z "$dupes" ] || flag "a name is in two shards: ${dupes}"

# The same list cuts the same way whatever order it arrives in.
a="$(printf '%s\n' "$names" | SHARD=3 SHARDS=8 "$shardselect")"
b="$(printf '%s\n' "$sorted" | SHARD=3 SHARDS=8 "$shardselect")"
[ "$a" = "$b" ] || flag "shard 3/8 depends on the input order"

# Refusals: out of range and not a number exit 2, an empty shard exits 1.
printf '%s\n' "$names" | SHARD=9 SHARDS=8 "$shardselect" >/dev/null 2>&1
[ $? -eq 2 ] || flag "SHARD=9 SHARDS=8 was not refused with exit 2"
printf '%s\n' "$names" | SHARD=x SHARDS=8 "$shardselect" >/dev/null 2>&1
[ $? -eq 2 ] || flag "SHARD=x was not refused with exit 2"
printf '%s\n' "$names" | SHARD=0 SHARDS=8 "$shardselect" >/dev/null 2>&1
[ $? -eq 2 ] || flag "SHARD=0 was not refused with exit 2"
printf '%s\n' "$names" | SHARD=30 SHARDS=30 "$shardselect" >/dev/null 2>&1
[ $? -eq 1 ] || flag "an empty shard (30/30 of 23 names) did not exit 1"


# --- the llm live tracking issue ---------------------------------------------

# .mise/llmliveissue.sh keeps ONE tracking issue for the weekly `llm live` job.
# A fake gh first on PATH answers the lookup with FAKE_GH_FOUND (what the real
# lookup's --jq prints: "<number> <state>" or nothing) and logs every call as
# "<command> <subcommand>" and the first all-digit argument. The repository
# name is one GitHub cannot hold, so a real gh reached by mistake fails
# instead of writing.
fakebin="$tmp/fakebin"
mkdir -p "$fakebin"
cat >"$fakebin/gh" <<'FAKE'
#!/usr/bin/env bash
n=""
for a in "$@"; do
  case "$a" in
  "" | *[!0-9]*) ;;
  *)
    n=" $a"
    break
    ;;
  esac
done
printf '%s %s%s\n' "$1" "$2" "$n" >>"$FAKE_GH_LOG"
if [ "$1 $2" = "issue list" ]; then
  printf '%s\n' "${FAKE_GH_FOUND:-}"
fi
FAKE
chmod +x "$fakebin/gh"

# issue <name> <verdict> <found> <expected writes, one per line>: the writes
# are the logged calls other than the lookup.
issue() {
  local name="$1" verdict="$2" found="$3" want="$4" got
  : >"$tmp/gh.log"
  if ! PATH="$fakebin:$PATH" FAKE_GH_LOG="$tmp/gh.log" FAKE_GH_FOUND="$found" \
    GITHUB_SERVER_URL=https://example.com GITHUB_REPOSITORY="-/-" GITHUB_RUN_ID=1 \
    "$llmliveissue" "$verdict" >/dev/null 2>"$tmp/stderr"; then
    flag "llm live issue ${name}: exit non-zero: $(cat "$tmp/stderr")"
    return
  fi
  got="$(grep -v '^issue list' "$tmp/gh.log")"
  [ "$got" = "$want" ] || flag "llm live issue ${name}: wrote '${got}', expected '${want}'"
  grep -q '^issue list' "$tmp/gh.log" || flag "llm live issue ${name}: no lookup before the write"
}

issue first-failure failure "" "issue create"
issue open-failure failure "7 OPEN" "issue comment 7"
issue closed-failure failure "7 CLOSED" "$(printf 'issue reopen 7\nissue comment 7')"
issue open-success success "7 OPEN" "issue close 7"
issue closed-success success "7 CLOSED" ""
issue none-success success "" ""
PATH="$fakebin:$PATH" FAKE_GH_LOG="$tmp/gh.log" GITHUB_SERVER_URL=https://example.com GITHUB_REPOSITORY="-/-" GITHUB_RUN_ID=1 "$llmliveissue" maybe >/dev/null 2>&1
[ $? -eq 2 ] || flag "llm live issue: an unknown verdict was not refused with exit 2"

# --- the lint jobs cover every linter --------------------------------------

# CI splits `lint` and `fmt:check` across `ci:lint` and `ci:lint:go`. A
# linter added to the aggregate and to neither would run on a laptop and
# never on a pull request. The apps' Swift and Kotlin format checks are the
# exceptions, named here: no CI job builds the apps or installs their
# toolchains. A run that fails says so, rather than reading as nothing
# missing.
if missing="$("$python" - 2>"$tmp/lint-jobs.err" <<'PY'
import re, tomllib
t = tomllib.load(open(".mise.toml", "rb"))["tasks"]
want = set(t["lint"]["depends"]) | set(t["fmt:check"]["depends"])
have = set(t["ci:lint"]["depends"]) | set(t["ci:lint:go"]["depends"])
print(" ".join(sorted(want - have - {"fmt:swift:check", "fmt:kotlin:check"})))
PY
)"; then
  [ -z "$missing" ] || flag "in lint or fmt:check but in neither ci:lint nor ci:lint:go: ${missing}"
else
  flag "the lint jobs' coverage was not checked: $(cat "$tmp/lint-jobs.err")"
fi

# --- the pipeline the ruleset and `mise run ci` describe --------------------

# Three promises no workflow run checks. A required context in
# .github/rulesets/main.json that names no job, or two, is a check that stays
# pending forever or passes on the wrong job, and renaming a job is all it
# takes. A required job that needs others is a gate, and GitHub passes a
# required check whose job was skipped, which a job is when one it needs
# failed: so a gate runs `if: always()`, and a gate that reads an answer
# (`needs.<job>.outputs.<name>`) needs every job that answer gates and
# reads its result, or a job gated on it later runs with nothing holding
# it. And `mise run ci` is the whole pipeline only while every `ci:*` task
# a workflow runs is one of its dependencies, or is run inside one of them.
#
# Jobs are read by indentation, which yamlfmt holds: a job is a two-space
# key under `jobs:`, its name the four-space `name:` under it, else its key,
# as GitHub names it, and its `needs:` and `if:` four-space keys beside it.
cat >"$tmp/pipeline.py" <<'PY'
import json, pathlib, re, sys, tomllib

mise, workflows, ruleset = sys.argv[1:4]
tasks = tomllib.load(open(mise, "rb"))["tasks"]
ci = set(tasks["ci"]["depends"])
# The tasks `ci` runs inside another: ci:coverage's two runs are the short
# suite and every database package unsharded, the drill included, and it
# merges their profiles as the `coverage` job merges the test jobs'.
covered = {
    "ci:go": "ci:coverage",
    "ci:engine": "ci:coverage",
    "ci:db:api": "ci:coverage",
    "ci:db:catalog": "ci:coverage",
    "ci:db:providertest": "ci:coverage",
    "ci:db:rest": "ci:coverage",
    "ci:drill": "ci:coverage",
    "ci:coverage:merge": "ci:coverage",
}
# Never in `ci`: it buys completions.
excluded = {"ci:llm"}

findings = []
jobs = {}
runs = {}
# By "<workflow>:<job>": what the job needs, its `if:` (with the lines it
# wraps onto) and its text.
needs, conditions, bodies = {}, {}, {}
for wf in sorted(pathlib.Path(workflows).glob("*.yml")):
    text = wf.read_text()
    names, job, in_jobs, key = {}, None, False, None
    for line in text.splitlines():
        if re.match(r"\S", line):
            in_jobs, job = line.rstrip() == "jobs:", None
            continue
        if not in_jobs:
            continue
        m = re.match(r"  ([A-Za-z0-9_-]+):\s*$", line)
        if m:
            job, key = m.group(1), None
            names[job] = job
            ref = f"{wf.name}:{job}"
            needs[ref], conditions[ref], bodies[ref] = [], "", ""
            continue
        if not job:
            continue
        bodies[ref] += line + "\n"
        m = re.match(r"    ([a-z-]+):\s*(.*?)\s*$", line)
        if m:
            key, value = m.groups()
            if key == "name" and value:
                names[job] = value.strip("'\"")
            elif key == "needs":
                needs[ref] = re.findall(r"[A-Za-z0-9_-]+", value)
            elif key == "if":
                conditions[ref] = value
        elif key == "if" and re.match(r"     ", line):
            conditions[ref] += " " + line.strip()
        elif key == "needs" and re.match(r"      - ", line):
            needs[ref] += re.findall(r"[A-Za-z0-9_-]+", line)
    for job, name in names.items():
        jobs.setdefault(name, []).append(f"{wf.name}:{job}")
    for m in re.finditer(r'(?:mise run|task:)\s*"?(ci:[a-z0-9:]+)', text):
        runs.setdefault(m.group(1), wf.name)

rules = json.load(open(ruleset))["rules"]
required = []
for rule in rules:
    if rule["type"] != "required_status_checks":
        continue
    for check in rule["parameters"]["required_status_checks"]:
        found = jobs.get(check["context"], [])
        if len(found) != 1:
            findings.append(f"required check '{check['context']}' names {len(found)} jobs ({', '.join(found) or 'none'}), expected exactly one")
        else:
            required.append(found[0])

for gate in required:
    if not needs[gate]:
        continue
    if "always()" not in conditions[gate]:
        findings.append(f"{gate} is a required check that needs {', '.join(needs[gate])} and does not run `if: always()`, so a skip of one passes it")
    wf = gate.split(":", 1)[0]
    for answer in sorted(set(re.findall(r"needs\.[A-Za-z0-9_-]+\.outputs\.[A-Za-z0-9_-]+", bodies[gate]))):
        for ref, condition in sorted(conditions.items()):
            if ref == gate or not ref.startswith(wf + ":") or not re.search(re.escape(answer) + r"\b", condition):
                continue
            other = ref.split(":", 1)[1]
            if other not in needs[gate] or f"needs.{other}.result" not in bodies[gate]:
                findings.append(f"{ref} runs on {answer}, and {gate}, the required check that reads it, does not both need it and read its result")

for task, wf in sorted(runs.items()):
    if task not in tasks:
        findings.append(f"{wf} runs {task}, which .mise.toml does not define")
    elif task not in ci and task not in covered and task not in excluded:
        findings.append(f"{wf} runs {task}, which `mise run ci` neither depends on nor runs inside another task")
for task, by in sorted(covered.items()):
    if task not in tasks:
        findings.append(f"{task} is listed as run inside {by}, and .mise.toml does not define it")
    if by not in ci:
        findings.append(f"{task} is listed as run inside {by}, which `ci` does not depend on")
print("\n".join(findings))
PY
# stderr joins the findings only when the run failed: a version manager's
# shim writes its own warnings there (mise's soft min_version), and a run
# that succeeded reports its findings on stdout.
pipeline() {
  local out
  if out="$("$python" "$tmp/pipeline.py" "$1" "$2" "$3" 2>"$tmp/pipeline.err")"; then
    printf '%s' "$out"
  else
    printf '%s\n%s' "$out" "$(cat "$tmp/pipeline.err")"
  fi
}
found="$(pipeline .mise.toml .github/workflows .github/rulesets/main.json)"
[ -z "$found" ] || flag "the pipeline: ${found}"
# The rules themselves, on scratch copies: a renamed required job, a second
# job under a required name, and `ci:providers` dropped from `ci`.
# scratch <dir> <sed expression>: the workflows, ci.yml edited.
scratch() {
  cp -R .github/workflows "$1"
  sed "$2" .github/workflows/ci.yml >"$1/ci.yml"
}
scratch "$tmp/wf-renamed" 's/^    name: console test$/    name: console tests/'
case "$(pipeline .mise.toml "$tmp/wf-renamed" .github/rulesets/main.json)" in
*"'console test' names 0 jobs"*) ;;
*) flag "the pipeline: a renamed \`console test\` job was not reported" ;;
esac
scratch "$tmp/wf-twice" 's/^    name: race$/    name: lint/'
case "$(pipeline .mise.toml "$tmp/wf-twice" .github/rulesets/main.json)" in
*"'lint' names 2 jobs"*) ;;
*) flag "the pipeline: two jobs named \`lint\` were not reported" ;;
esac
sed '/^  "ci:providers",$/d' .mise.toml >"$tmp/mise-no-providers.toml"
case "$(pipeline "$tmp/mise-no-providers.toml" .github/workflows .github/rulesets/main.json)" in
*"runs ci:providers, which \`mise run ci\` neither"*) ;;
*) flag "the pipeline: ci:providers missing from \`ci\` was not reported" ;;
esac
# And the gates: `go gate` without `if: always()`, and a gate that reads
# the `go` answer without holding a job gated on it.
scratch "$tmp/wf-gate-skipped" '/^  gate:$/,/^    if: always()$/{/^    if: always()$/d;}'
case "$(pipeline .mise.toml "$tmp/wf-gate-skipped" .github/rulesets/main.json)" in
*"ci.yml:gate is a required check that needs go, engine, db and does not run"*) ;;
*) flag "the pipeline: a \`go gate\` a skip passes was not reported" ;;
esac
# The ${{ … }} is the workflow's, written literally into the scratch copy.
# shellcheck disable=SC2016
scratch "$tmp/wf-gate-unheld" 's/^\(      DB: \${{ needs\.db\.result }}\)$/\1 ${{ needs.changes.outputs.go }}/'
case "$(pipeline .mise.toml "$tmp/wf-gate-unheld" .github/rulesets/main.json)" in
*"ci.yml:drill runs on needs.changes.outputs.go, and ci.yml:gate"*) ;;
*) flag "the pipeline: a job gated on an answer its gate reads and does not hold was not reported" ;;
esac

# --- the database slot --------------------------------------------------------

# A database suite started outside .mise/dblock.sh runs beside whatever holds
# the machine's slot, which is the load the slot exists to stop. So every
# command in a .mise.toml run line that runs `go test` without -short over a
# database package, or runs .mise/dbshard.sh, runs it through
# .mise/dblock.sh. The database packages are the ones `test:db` runs, which
# is by its description every suite that wants a database. A line is split
# into commands at `&&`, `||`, `;` and `|` outside quotes, because the slot
# wraps one command and a -short on one `go test` says nothing of the next,
# and an `sh -c` payload is read as the commands it runs.
cat >"$tmp/dbslot.py" <<'PY'
import re, shlex, sys, tomllib

tasks = tomllib.load(open(sys.argv[1], "rb"))["tasks"]
module = "github.com/geoah/substrate/"


def split(line):
    """A shell line's simple commands, as their words."""
    lex = shlex.shlex(line, posix=True, punctuation_chars=True)
    lex.whitespace_split, lex.commenters = True, ""
    try:
        words = list(lex)
    except ValueError:
        words = line.split()
    found, command = [], []
    for word in words:
        if word.startswith("#"):
            break
        if word and set(word) <= set("&|;(){}"):
            if command:
                found.append(command)
            command = []
        else:
            command.append(word)
    if command:
        found.append(command)
    return found


def expand(command, prefix=()):
    """A command, or the commands an `sh -c` in it runs, each behind the
    words that run that shell, so a dblock.sh in front of it still counts."""
    for i, word in enumerate(command[:-2]):
        if word.rsplit("/", 1)[-1] in ("sh", "bash") and re.fullmatch(r"-[a-z]*c", command[i + 1]):
            for inner in split(command[i + 2]):
                yield from expand(inner, (*prefix, *command[: i + 2]))
            return
    yield [*prefix, *command]


def commands(task):
    """Every simple command of a task's run lines, as its words."""
    run = task.get("run", [])
    for entry in [run] if isinstance(run, str) else run:
        for line in re.sub(r"\\\n", " ", entry).splitlines():
            for command in split(line):
                yield from expand(command)


def packages(words):
    found = []
    for word in words:
        if word.startswith(module):
            word = "./" + word[len(module) :]
        if word == "./...":
            found.append("")
        elif word.startswith("./"):
            found.append(word[2:].removesuffix("/...").rstrip("/"))
    return found


def go_test(words):
    """The index of the `go test` in a command, or None."""
    return next((i for i in range(len(words) - 1) if words[i : i + 2] == ["go", "test"]), None)


roots = {p for words in commands(tasks.get("test:db", {})) if go_test(words) is not None for p in packages(words)}
findings = [] if roots else ["test:db runs no `go test` over packages, so the database packages are unknown"]


def database(pkg):
    return any(pkg in ("", r) or pkg.startswith(r + "/") or r.startswith(pkg + "/") for r in roots)


for name, task in sorted(tasks.items()):
    for words in commands(task):
        at = next((i for i, w in enumerate(words) if w.endswith(".mise/dbshard.sh")), None)
        if at is None:
            at = go_test(words)
            rest = words[at:] if at is not None else []
            if at is None or "-short" in rest or "-short=true" in rest or not any(map(database, packages(rest))):
                continue
        if not any(w.endswith(".mise/dblock.sh") for w in words[:at]):
            findings.append(f"{name} runs a database suite outside .mise/dblock.sh: {shlex.join(words)}")
print("\n".join(findings))
PY
# stderr only when the run fails: a mise shim's version warning is not a finding.
dbslot() {
  local out
  if out="$("$python" "$tmp/dbslot.py" "$1" 2>"$tmp/dbslot.err")"; then
    printf '%s' "$out"
  else
    printf '%s\n%s' "$out" "$(cat "$tmp/dbslot.err")"
  fi
}
found="$(dbslot .mise.toml)"
[ -z "$found" ] || flag "the database slot: ${found}"
# The rule itself, on scratch copies: each line below with its prefix taken
# off must be reported under its task.
while IFS='|' read -r task line; do
  sed "/${line}/s|\.mise/dblock\.sh ||" .mise.toml >"$tmp/mise-unlocked.toml"
  case "$(dbslot "$tmp/mise-unlocked.toml")" in
  *"${task} runs a database suite outside"*) ;;
  *) flag "the database slot: ${task} without .mise/dblock.sh was not reported" ;;
  esac
done <<'EOF'
test:db|-timeout 45m
test:coverage|coverage\.db\.out
ci:db:rest|-timeout 12m -skip
ci:drill|-timeout 12m -run
test:llm|TestLive' -v
test:db:engine|dbshard\.sh
EOF
# And on spellings the tree does not use today: a task named `bad-*` must be
# reported, a task named `ok-*` must not.
cat >"$tmp/mise-spellings.toml" <<'TOML'
[tasks."test:db"]
run = ".mise/dblock.sh go test ./internal/engine/... ./internal/testenv/..."
[tasks.bad-quoted]
run = "go test './internal/engine/...'"
[tasks.bad-import-path]
run = "go test github.com/geoah/substrate/internal/engine/..."
[tasks.bad-tree]
run = ["go  test -run '^TestX$' ./..."]
[tasks.bad-after-short]
run = "go test -short ./... && go test ./internal/testenv/"
[tasks.bad-second-unlocked]
run = ".mise/dblock.sh go test ./internal/engine/... && go test ./internal/testenv/..."
[tasks.bad-continued]
run = '''
  X=1 \
    go test -run '^TestX$' \
    ./internal/engine/
  '''
[tasks.bad-shard]
run = ".mise/dbshard.sh"
[tasks.bad-sh-c]
run = "sh -c 'cd . && go test ./internal/engine/...'"
[tasks.ok-locked-chain]
run = ".mise/dblock.sh go test ./internal/engine/... && .mise/dblock.sh go test ./internal/testenv/"
[tasks.ok-short]
run = "go test -count=1 -short ./... # every package, no database"
[tasks.ok-other]
run = "go test ./internal/api/... ./internal/e2e/"
[tasks.ok-comment]
run = "go vet ./... # then go test ./internal/engine/..."
[tasks.ok-locked-sh-c]
run = ".mise/dblock.sh bash -ec 'go test ./internal/engine/...'"
TOML
found="$(dbslot "$tmp/mise-spellings.toml")"
for task in bad-quoted bad-import-path bad-tree bad-after-short bad-second-unlocked bad-continued bad-shard bad-sh-c; do
  grep -q "^${task} runs " <<<"$found" || flag "the database slot: ${task} was not reported: ${found}"
done
if grep -q '^ok-' <<<"$found"; then
  flag "the database slot: a locked, -short or non-database command was reported: ${found}"
fi

# --- Postgres readiness over TCP -------------------------------------------

# The pgvector image runs its init scripts against a temporary server that
# listens on the unix socket only, then stops it and starts the real one. A
# socket probe reads the temporary server as ready, and the first connection
# meets the restart (#869). Every pg_isready the tree runs probes TCP.
#
# socket_probes: the `path:line:text` lines on stdin that run pg_isready, in
# any spelling (a shell line, compose's exec form, a bare call), without a
# whole `-h 127.0.0.1` option on the same line. A comment is no probe and no
# option: a comment line is dropped, and a trailing ` #` comment is cut
# before either is looked for.
socket_probes() {
  grep -v -E '^[^:]+:[0-9]+:[[:space:]]*(#|//)' |
    sed -E 's/[[:space:]]#.*$//' |
    grep -w -e pg_isready |
    grep -v -E -e "(^|[[:space:]\"'])(-h ?|--host[= ])127\.0\.0\.1([^[:alnum:]._-]|\$)" -e '"-h", *"127\.0\.0\.1"'
}
found="$(git grep --untracked -n -w pg_isready -- ':!*.md' ':!.mise/cicheck.sh' | socket_probes)"
[ -z "$found" ] || flag "pg_isready without -h 127.0.0.1 probes the unix socket (#869): ${found}"
# The rule itself: every spelling of a socket probe is reported, and no TCP
# probe or comment is.
while IFS= read -r line; do
  [ -n "$(socket_probes <<<"$line")" ] || flag "a socket probe was not reported: ${line}"
done <<'EOF'
compose.yaml:1:      test: ["CMD", "pg_isready", "-U", "postgres"]
compose.yaml:1:      test: ["CMD-SHELL", "pg_isready"]
compose.yaml:1:      test: ["CMD-SHELL", "pg_isready -U postgres -d substrate"]
x.sh:1:  docker exec db pg_isready --username=postgres
x.sh:1:  docker exec db pg_isready -q -h /var/run/postgresql
x.sh:1:  docker exec db pg_isready -h 127.0.0.10
x.sh:1:  docker exec db pg_isready --host=127.0.0.1.example.com
x.sh:1:  docker exec db pg_isready --host=/var/run/postgresql/-h127.0.0.1
x.sh:1:  docker exec db pg_isready # add -h 127.0.0.1
EOF
while IFS= read -r line; do
  [ -z "$(socket_probes <<<"$line")" ] || flag "a TCP probe or a comment was reported as a socket probe: ${line}"
done <<'EOF'
compose.yaml:1:      test: ["CMD", "pg_isready", "-h", "127.0.0.1", "-U", "postgres"]
compose.yaml:1:      test: ["CMD-SHELL", "pg_isready -h 127.0.0.1 -U postgres"]
compose.yaml:1:      test: ["CMD-SHELL", "pg_isready -h 127.0.0.1"]
x.sh:1:  docker exec db pg_isready -q -h 127.0.0.1 -U postgres
x.sh:1:  docker exec db pg_isready -h127.0.0.1
x.sh:1:  docker exec db pg_isready --host=127.0.0.1
x.sh:1:  sh -c 'pg_isready -h 127.0.0.1'
x.sh:1:  until pg_isready -h 127.0.0.1; do sleep 1; done
x.sh:1:# restarting after pg_isready answers
x.sh:1:  wait_for_db # until pg_isready answers
EOF

# --- the CI Postgres ---------------------------------------------------------

# .mise/cipostgres.sh against a fake docker that logs every call: `run`
# exits FAKE_RUN_STATUS (default 0), `exec` succeeds from its
# FAKE_READY_AFTER-th call on (never when unset), and `logs` prints the
# server's log. The container name is the script's, so
# a real docker reached by mistake meets no container of that name on a
# laptop, and the script refuses to start outside CI anyway.
pgbin="$tmp/pgbin"
mkdir -p "$pgbin"
cat >"$pgbin/docker" <<'FAKE'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"$FAKE_LOG"
case "$1" in
run)
  if [ "${FAKE_RUN_STATUS:-0}" != 0 ]; then
    echo "fake: pull access denied" >&2
    exit "$FAKE_RUN_STATUS"
  fi
  echo fakecontainerid
  ;;
exec)
  [ -n "${FAKE_READY_AFTER:-}" ] || exit 1
  calls="$(grep -c '^exec ' "$FAKE_LOG")"
  [ "$calls" -ge "$FAKE_READY_AFTER" ]
  ;;
logs) echo "fake: server log" ;;
esac
FAKE
chmod +x "$pgbin/docker"

# pg <name> <expected exit of wait> <VAR=value...>: `start`, then, once the
# background `docker run` has written its status, `wait`, in a directory of
# the scenario's own.
pg_elapsed=0
pg() {
  local name="$1" expected="$2" dir="$tmp/pg-$1" status began
  shift 2
  : >"$tmp/pg.log"
  local run=(env -u FAKE_READY_AFTER -u FAKE_RUN_STATUS -u CI_POSTGRES_TIMEOUT PATH="$pgbin:$PATH"
    FAKE_LOG="$tmp/pg.log" CI=true CI_POSTGRES_DIR="$dir" "$@" "$cipostgres")
  "${run[@]}" start >/dev/null 2>"$tmp/stderr" || flag "cipostgres ${name}: start exit $?: $(cat "$tmp/stderr")"
  for _ in $(seq 1 50); do
    [ -f "$dir/status" ] && break
    sleep 0.1
  done
  [ -f "$dir/status" ] || flag "cipostgres ${name}: the background docker run wrote no status"
  began=$SECONDS
  "${run[@]}" wait >/dev/null 2>"$tmp/stderr"
  status=$?
  pg_elapsed=$((SECONDS - began))
  [ "$status" -eq "$expected" ] || flag "cipostgres ${name}: wait exit ${status}, expected ${expected}: $(cat "$tmp/stderr")"
}

# Ready: the container is what the jobs' DSN names, on a tmpfs, and the
# probe is over TCP.
pg ready 0 FAKE_READY_AFTER=1
grep -qxF 'run -d --name substrate-ci-postgres -p 5432:5432 -e POSTGRES_PASSWORD=postgres -e POSTGRES_DB=substrate --tmpfs /var/lib/postgresql/data:rw,size=3g pgvector/pgvector:pg16 -c max_connections=500' "$tmp/pg.log" ||
  flag "cipostgres ready: docker run was not the container the jobs' DSN names: $(cat "$tmp/pg.log")"
grep -qxF 'exec substrate-ci-postgres pg_isready -q -h 127.0.0.1 -U postgres -d substrate' "$tmp/pg.log" ||
  flag "cipostgres ready: the probe was not pg_isready over TCP: $(cat "$tmp/pg.log")"
# Ready on the third probe: wait keeps probing, a second apart.
pg slow 0 FAKE_READY_AFTER=3 CI_POSTGRES_TIMEOUT=30
[ "$(grep -c '^exec ' "$tmp/pg.log")" -eq 3 ] ||
  flag "cipostgres slow: expected three probes, got: $(grep '^exec ' "$tmp/pg.log")"
[ "$pg_elapsed" -ge 2 ] || flag "cipostgres slow: wait returned after ${pg_elapsed}s, before the third probe could"
# Never ready: a failure at the timeout, not before it, with the server's
# log printed.
pg timeout 1 CI_POSTGRES_TIMEOUT=2
[ "$pg_elapsed" -ge 2 ] || flag "cipostgres timeout: wait gave up after ${pg_elapsed}s, before its 2s"
grep -qF 'did not accept a TCP connection within 2s' "$tmp/stderr" ||
  flag "cipostgres timeout: no timeout message: $(cat "$tmp/stderr")"
grep -qF 'fake: server log' "$tmp/stderr" || flag "cipostgres timeout: the server's log was not printed"
# A failed pull fails at once with its output, not at the timeout.
pg pull-fails 1 FAKE_RUN_STATUS=1 CI_POSTGRES_TIMEOUT=60
grep -qF 'fake: pull access denied' "$tmp/stderr" ||
  flag "cipostgres pull-fails: the pull's output was not printed: $(cat "$tmp/stderr")"
[ "$pg_elapsed" -lt 10 ] || flag "cipostgres pull-fails: wait took ${pg_elapsed}s, expected it to fail at once"
# A wait with no start, and a start outside CI, are refusals.
if env PATH="$pgbin:$PATH" FAKE_LOG="$tmp/pg.log" CI=true CI_POSTGRES_DIR="$tmp/pg-never-started" \
  "$cipostgres" wait >/dev/null 2>&1; then
  flag "cipostgres: wait with no start exited 0"
fi
: >"$tmp/pg.log"
env -u CI PATH="$pgbin:$PATH" FAKE_LOG="$tmp/pg.log" CI_POSTGRES_DIR="$tmp/pg-laptop" "$cipostgres" start >/dev/null 2>&1
[ $? -eq 2 ] || flag "cipostgres: a start outside CI was not refused with exit 2"
[ ! -s "$tmp/pg.log" ] || flag "cipostgres: a start outside CI called docker: $(cat "$tmp/pg.log")"

# --- the commit and title check -----------------------------------------

# One repository, main with one commit; each scenario is a branch off it with
# its commits, the check run with an optional PR title, and the exit status
# it must give.
crepo="$tmp/commits"
git init --quiet --initial-branch=main "$crepo"
cg() { git -C "$crepo" -c user.name=ci -c user.email=ci@example.com -c commit.gpgsign=false "$@"; }
printf '# Changelog\n' >"$crepo/CHANGELOG.md"
printf 'seed\n' >"$crepo/README.md"
cg add -A && cg commit --quiet -m 'chore: seed'

# commits <name> <expected exit> <title or -> <item...>: `footer:<text>` is a
# `feat: change it` commit whose body is `BREAKING CHANGE: <text>`,
# `file:<path>` is a `chore: touch it` commit that writes <path>, and every
# other word is an empty commit with that subject.
commits() {
  local name="$1" expected="$2" title="$3" item status
  shift 3
  cg checkout --quiet -b "$name" main
  for item in "$@"; do
    case "$item" in
    footer:*)
      cg commit --quiet --allow-empty -m 'feat: change it' -m "BREAKING CHANGE: ${item#footer:}"
      ;;
    file:*)
      mkdir -p "$(dirname "$crepo/${item#file:}")"
      printf 'x\n' >>"$crepo/${item#file:}"
      cg add -A && cg commit --quiet -m 'chore: touch it'
      ;;
    *)
      cg commit --quiet --allow-empty -m "$item"
      ;;
    esac
  done
  if [ "$title" = "-" ]; then
    (cd "$crepo" && env -u PR_TITLE -u GITHUB_BASE_REF -u CI COMMITS_CHECK_BASE=main "$commitscheck" 2>"$tmp/stderr")
  else
    (cd "$crepo" && env -u GITHUB_BASE_REF -u CI PR_TITLE="$title" COMMITS_CHECK_BASE=main "$commitscheck" 2>"$tmp/stderr")
  fi
  status=$?
  [ "$status" -eq "$expected" ] ||
    flag "commits ${name}: exit ${status}, expected ${expected}: $(cat "$tmp/stderr")"
  cg checkout --quiet main
}

commits title-and-commits-ok 0 'feat(api): add a thing' 'feat(api): add a thing' 'test: cover it'
commits scope-list-ok 0 'refactor(cli,api): move it' 'refactor(cli,api): move it'
commits bad-title 1 'Add a thing' 'feat: add a thing'
commits unknown-type 1 'perf: faster' 'perf: faster'
commits bad-commit 1 'fix: it' 'fix: it' 'address review'
commits laptop-no-title 0 - 'fix: it'
commits break-in-title-no-steps 1 'feat!: drop it' 'feat: drop it'
commits break-in-commit-no-steps 1 'feat: drop it' 'feat(api)!: drop it'
commits break-with-steps 0 'feat!: drop it' 'feat!: drop it' 'footer:delete every trigger without a source, then restart'
# The footer alone is a break, and its text is the steps.
commits footer-is-a-break-with-steps 0 'feat: drop it' 'footer:it is gone; read the new field instead'
# A footer with no text is a break with no steps.
commits footer-without-steps 1 'feat: drop it' 'footer:'
# release-please reads the token at the START of a line. The phrase quoted
# mid-line in prose is prose, and lowercase is not the token.
cg checkout --quiet -b quoted main
cg commit --quiet --allow-empty -m 'ci: explain it' -m 'The check refuses a BREAKING CHANGE: footer with no steps.'
(cd "$crepo" && env -u GITHUB_BASE_REF -u CI PR_TITLE='ci: explain it' COMMITS_CHECK_BASE=main "$commitscheck" >/dev/null 2>&1) ||
  flag "commits quoted: a body quoting 'BREAKING CHANGE:' mid-line was read as a break"
cg checkout --quiet -b lowercase main
cg commit --quiet --allow-empty -m 'ci: say it softly' -m 'breaking change: lowercase is prose'
(cd "$crepo" && env -u GITHUB_BASE_REF -u CI PR_TITLE='ci: say it softly' COMMITS_CHECK_BASE=main "$commitscheck" >/dev/null 2>&1) ||
  flag "commits lowercase: a lowercase 'breaking change:' was read as a break"
cg checkout --quiet main
# The release pull request can carry both sets of notes and the manifest.
commits release-pr-ok 0 'chore(release): v0.112.0' 'file:CHANGELOG.md' 'file:release-notes.json' 'file:.release-please-manifest.json'
commits release-pr-touches-code 1 'chore(release): v0.112.0' 'file:CHANGELOG.md' 'file:internal/x.go'


# --- the decision number check -------------------------------------------

# One repository whose local branches stand in for origin's: the check reads
# refs/heads, main is the base. Each record is committed with a fixed author
# date, so "added first" is decided by the scenario, not by the clock.
drepo="$tmp/decisions"
git init --quiet --initial-branch=main "$drepo"
dg() { git -C "$drepo" -c user.name=ci -c user.email=ci@example.com -c commit.gpgsign=false "$@"; }
mkdir -p "$drepo/docs/decisions"
# record <branch> <from> <file> <author-epoch>: a branch off <from> adding one
# record, committed at that author date.
record() {
  dg checkout --quiet -b "$1" "$2"
  printf -- '---\nstatus: proposed\n---\n' >"$drepo/docs/decisions/$3"
  dg add -A
  GIT_AUTHOR_DATE="@$4 +0000" GIT_COMMITTER_DATE="@$(date +%s) +0000" dg commit --quiet -m "$1"
  dg checkout --quiet main
}
printf -- '---\nstatus: accepted\n---\n' >"$drepo/docs/decisions/0001-one.md"
printf -- '---\nstatus: accepted\n---\n' >"$drepo/docs/decisions/0002-two.md"
dg add -A && dg commit --quiet -m base

day=86400
t0=$(($(date +%s) - 5 * day))
record first main 0003-first.md "$t0"
record second main 0003-second.md $((t0 + day))
record stacked first 0004-stacked.md $((t0 + 2 * day))
record taken-on-main main 0002-late.md "$t0"
# A branch that merged: its 0005 landed on main renumbered to 0006.
record merged main 0005-merged.md "$t0"
dg checkout --quiet main
printf -- '---\nstatus: accepted\n---\n' >"$drepo/docs/decisions/0006-merged.md"
dg add -A && dg commit --quiet -m 'land merged as 0006'
record after-merge main 0005-fresh.md $((t0 + day))
# An abandoned branch: its tip is sixty days old, so its 0007 is no claim.
dg checkout --quiet -b abandoned main
printf -- '---\nstatus: proposed\n---\n' >"$drepo/docs/decisions/0007-abandoned.md"
dg add -A
GIT_AUTHOR_DATE="@$((t0 - 60 * day)) +0000" GIT_COMMITTER_DATE="@$((t0 - 60 * day)) +0000" dg commit --quiet -m abandoned
dg checkout --quiet main
record fresh-seven main 0007-fresh.md $((t0 + day))
# A branch adding two records main already numbers, in one commit.
dg checkout --quiet -b double main
printf -- '---\nstatus: proposed\n---\n' >"$drepo/docs/decisions/0001-also-one.md"
printf -- '---\nstatus: proposed\n---\n' >"$drepo/docs/decisions/0002-also-two.md"
dg add -A
GIT_AUTHOR_DATE="@$t0 +0000" dg commit --quiet -m double
dg checkout --quiet main
# A branch that adds nothing, forked before main renamed 0001: its tree still
# has 0001-one.md, which it did not add.
dg branch before-rename main
dg mv docs/decisions/0001-one.md docs/decisions/0001-uno.md
dg commit --quiet -m 'rename 0001'

# decisions <branch> <expected exit> [expected text]: the check on <branch>
# of the repository in $check_repo.
check_repo="$drepo"
decisions() {
  local name="$1" expected="$2" want="${3:-}" status
  git -C "$check_repo" checkout --quiet "$name"
  (cd "$check_repo" && env -u CI -u GITHUB_BASE_REF -u GITHUB_HEAD_REF -u GITHUB_REF_NAME \
    DECISIONS_CHECK_BASE=main DECISIONS_CHECK_REFS=refs/heads "$decisionscheck" 2>"$tmp/stderr")
  status=$?
  [ "$status" -eq "$expected" ] ||
    flag "decisions ${name}: exit ${status}, expected ${expected}: $(cat "$tmp/stderr")"
  if [ -n "$want" ] && ! grep -qF "$want" "$tmp/stderr"; then
    flag "decisions ${name}: expected '${want}' in: $(cat "$tmp/stderr")"
  fi
  git -C "$check_repo" checkout --quiet main
}

decisions main 0
decisions first 0
decisions second 1 '0003 is already 0003-first.md on first, added first; renumber to 0008'
decisions stacked 0
decisions taken-on-main 1 "0002 is 0002-two.md on main, and main's number is final"
decisions after-merge 0
decisions fresh-seven 0
decisions double 1 'renumber to 0009'
decisions before-rename 0

# A record not yet committed is added now, so it loses to every branch.
dg checkout --quiet -b uncommitted main
printf -- '---\nstatus: proposed\n---\n' >"$drepo/docs/decisions/0004-mine.md"
(cd "$drepo" && env -u CI -u GITHUB_BASE_REF -u GITHUB_HEAD_REF -u GITHUB_REF_NAME \
  DECISIONS_CHECK_BASE=main DECISIONS_CHECK_REFS=refs/heads "$decisionscheck" 2>"$tmp/stderr") &&
  flag "decisions uncommitted: an untracked 0004 passed beside stacked's 0004"
grep -qF '0004 is already 0004-stacked.md on stacked' "$tmp/stderr" ||
  flag "decisions uncommitted: expected the stacked collision in: $(cat "$tmp/stderr")"
rm -f "$drepo/docs/decisions/0004-mine.md"
dg checkout --quiet main

# A base that names no commit is a failure, never a pass.
(cd "$drepo" && env -u CI DECISIONS_CHECK_BASE=definitely-not-a-commit "$decisionscheck" >/dev/null 2>&1)
[ $? -eq 2 ] || flag "decisions: an unresolvable base was not refused with exit 2"

# In CI, a namespace with no branch but the base is a checkout that fetched
# none, never a pass for a branch that adds a record. A branch that adds none
# has nothing to check and passes.
dg checkout --quiet first
(cd "$drepo" && env -u GITHUB_BASE_REF -u GITHUB_HEAD_REF -u GITHUB_REF_NAME CI=true \
  DECISIONS_CHECK_BASE=main DECISIONS_CHECK_REFS=refs/nothing "$decisionscheck" >/dev/null 2>&1)
[ $? -eq 2 ] || flag "decisions: an empty namespace in CI was not refused with exit 2"
dg checkout --quiet main
(cd "$drepo" && env -u GITHUB_BASE_REF -u GITHUB_HEAD_REF -u GITHUB_REF_NAME CI=true \
  DECISIONS_CHECK_BASE=main DECISIONS_CHECK_REFS=refs/nothing "$decisionscheck" >/dev/null 2>&1) ||
  flag "decisions: an empty namespace in CI refused a branch that adds no record"

# A base whose record names are over 64 KiB, more than a pipe holds: a record
# on main must still read as on main. `printf | grep -q` under pipefail
# failed this every time, refusing main's own records against themselves.
brepo="$tmp/decisions-big"
git init --quiet --initial-branch=main "$brepo"
bg() { git -C "$brepo" -c user.name=ci -c user.email=ci@example.com -c commit.gpgsign=false "$@"; }
mkdir -p "$brepo/docs/decisions"
long="$(printf 'a%.0s' {1..230})"
for i in $(seq 1 300); do
  : >"$brepo/docs/decisions/$(printf '%04d' "$i")-r${i}-${long}.md"
done
bg add -A && bg commit --quiet -m base
bg checkout --quiet -b adds-one main
: >"$brepo/docs/decisions/0301-new.md"
bg add -A && bg commit --quiet -m adds-one
(cd "$brepo" && env -u CI -u GITHUB_BASE_REF -u GITHUB_HEAD_REF -u GITHUB_REF_NAME \
  DECISIONS_CHECK_BASE=main DECISIONS_CHECK_REFS=refs/heads "$decisionscheck" 2>"$tmp/stderr") ||
  flag "decisions big base: a non-colliding record was refused: $(head -c 400 "$tmp/stderr")"

# A record created in a merge commit, as renumbering while resolving a merge
# of main does: git log skips merges unless told otherwise, and the record
# then had no date here and no claim elsewhere, so a later branch kept its
# number. Its own repository, so the scenarios above keep their numbers.
mrepo="$tmp/decisions-merge"
git init --quiet --initial-branch=main "$mrepo"
mg() { git -C "$mrepo" -c user.name=ci -c user.email=ci@example.com -c commit.gpgsign=false "$@"; }
mkdir -p "$mrepo/docs/decisions"
printf -- '---\nstatus: accepted\n---\n' >"$mrepo/docs/decisions/0001-one.md"
printf -- '---\nstatus: accepted\n---\n' >"$mrepo/docs/decisions/0002-two.md"
mg add -A && mg commit --quiet -m base
mt0=$(($(date +%s) - 5 * day))
mg checkout --quiet -b merge-made main
: >"$mrepo/work.txt"
mg add -A
GIT_AUTHOR_DATE="@$mt0 +0000" mg commit --quiet -m work
mg checkout --quiet main
: >"$mrepo/main.txt"
mg add -A && mg commit --quiet -m 'main moves'
mg checkout --quiet merge-made
mg merge --quiet --no-commit --no-ff main >/dev/null 2>&1
printf -- '---\nstatus: proposed\n---\n' >"$mrepo/docs/decisions/0003-merged-in.md"
mg add -A
GIT_AUTHOR_DATE="@$((mt0 + day)) +0000" mg commit --quiet --no-edit
mg checkout --quiet -b later main
printf -- '---\nstatus: proposed\n---\n' >"$mrepo/docs/decisions/0003-later.md"
mg add -A
GIT_AUTHOR_DATE="@$((mt0 + 2 * day)) +0000" mg commit --quiet -m later
# Two branches adding 0004 at one author date: the file name decides, so both
# agree that 0004-aaa keeps it.
for name in aaa bbb; do
  mg checkout --quiet -b "tie-${name}" main
  printf -- '---\nstatus: proposed\n---\n' >"$mrepo/docs/decisions/0004-${name}.md"
  mg add -A
  GIT_AUTHOR_DATE="@$mt0 +0000" mg commit --quiet -m "tie ${name}"
done
mg checkout --quiet main
check_repo="$mrepo"
decisions merge-made 0
decisions later 1 '0003 is already 0003-merged-in.md on merge-made, added first'
decisions tie-aaa 0
decisions tie-bbb 1 '0004 is already 0004-aaa.md on tie-aaa, added first'

# --- the Go cache cut ------------------------------------------------------

# A cache laid out the way the go command lays it out: two-hex directories of
# entries, one entry a `go run` executable's directory, two files and a fuzz
# corpus at the top. `age`, then a stand-in for the run (touch what the go
# command would read or write), then `prune`: only the untouched entries go.
#
# aged <minutes> <path…>: each path's mtime that many minutes back. `touch -d
# '3 hours ago'` is GNU's alone and this runs on a Mac too, so the time goes
# through -t, which both read, from the epoch either date prints, in UTC so
# no clock change falls inside the span.
aged() {
  local at stamp
  at=$(($(date +%s) - $1 * 60))
  shift
  stamp="$(TZ=UTC0 date -d "@$at" +%Y%m%d%H%M.%S 2>/dev/null || TZ=UTC0 date -r "$at" +%Y%m%d%H%M.%S)"
  TZ=UTC0 touch -m -t "$stamp" "$@"
}
gc="$tmp/go-build"
mkdir -p "$gc/aa" "$gc/bb/exe-d" "$gc/cc/used-exe-d" "$gc/fuzz/corpus"
for f in aa/unused-a aa/read-a aa/read-d bb/exe-d/tool cc/used-exe-d/tool README trim.txt fuzz/corpus/seed; do
  : >"$gc/$f"
done
# Old before the run: what is not an entry must survive the cut by its place,
# not by its age.
aged 180 "$gc/cc/used-exe-d/tool" "$gc/README" "$gc/trim.txt" "$gc/fuzz/corpus" "$gc/fuzz/corpus/seed"
"$gocache" age "$gc" >/dev/null || flag "gocache age: exit $?"
[ -n "$(find "$gc/aa/unused-a" -mmin +100)" ] || flag "gocache age: aa/unused-a is not older than 100 minutes"
# The run reads two entries and an executable's directory, and writes one.
touch "$gc/aa/read-a" "$gc/aa/read-d" "$gc/cc/used-exe-d"
: >"$gc/cc/written-a"
# And writes an `-a` whose output was already cached, so the go command left
# that `-d` aged. An aged `-a` naming another aged `-d` goes with it.
shared="dd$(printf '%062d' 0)"
stale="de$(printf '%062d' 0)"
mkdir -p "$gc/dd" "$gc/de" "$gc/ee" "$gc/ef"
: >"$gc/dd/${shared}-d"
: >"$gc/de/${stale}-d"
aged 180 "$gc/dd/${shared}-d" "$gc/de/${stale}-d"
printf 'v1 ee%062d %s %20d %20d\n' 0 "$shared" 0 0 >"$gc/ee/fresh-a"
printf 'v1 ef%062d %s %20d %20d\n' 0 "$stale" 0 0 >"$gc/ef/stale-a"
aged 180 "$gc/ef/stale-a"
"$gocache" prune "$gc" >/dev/null || flag "gocache prune: exit $?"
for gone in aa/unused-a bb/exe-d ef/stale-a "de/${stale}-d"; do
  [ ! -e "$gc/$gone" ] || flag "gocache prune kept ${gone}, which the run never touched"
done
# cc/used-exe-d/tool is still three hours old, as the file inside a directory
# the go command bumps is; the directory decides.
for kept in aa/read-a aa/read-d cc/used-exe-d/tool cc/written-a ee/fresh-a "dd/${shared}-d" README trim.txt fuzz/corpus/seed; do
  [ -e "$gc/$kept" ] || flag "gocache prune removed ${kept}"
done
"$gocache" prune "$tmp/no-such-cache" >/dev/null || flag "gocache prune on a missing directory: exit $?, expected 0"
for bad in / relative/path; do
  if "$gocache" prune "$bad" >/dev/null 2>&1; then
    flag "gocache prune ${bad}: exit 0, expected a refusal"
  fi
done

# --- the main images ---------------------------------------------------------

# .mise/imagemain.sh runs in a checkout whose origin is a local bare
# repository, so the tip it reads and the ancestry it checks are real git. A
# fake docker answers `imagetools inspect` from FAKE_PUBLISHED (the refs the
# registry holds, one per line), with ghcr.io's `ERROR: <ref>: not found` for
# any other ref, or fails with FAKE_INSPECT_ERROR when that is set; a fake
# mise stands in for the build. Both log every call, in order. The image
# repository is under `.invalid`, so a real docker reached by mistake fails
# instead of pushing.
imgbin="$tmp/imgbin"
mkdir -p "$imgbin"
cat >"$imgbin/docker" <<'FAKE'
#!/usr/bin/env bash
printf 'docker %s\n' "$*" >>"$FAKE_LOG"
if [ "$1 $2 $3" = "buildx imagetools inspect" ]; then
  if [ -n "${FAKE_INSPECT_ERROR:-}" ]; then
    printf '%s\n' "$FAKE_INSPECT_ERROR" >&2
    exit 1
  fi
  if grep -qxF -- "$4" <<<"${FAKE_PUBLISHED:-}"; then
    printf 'Name: %s\n' "$4"
    exit 0
  fi
  printf 'ERROR: %s: not found\n' "$4" >&2
  exit 1
fi
FAKE
cat >"$imgbin/mise" <<'FAKE'
#!/usr/bin/env bash
printf 'TAG=%s mise %s\n' "${TAG:-}" "$*" >>"$FAKE_LOG"
FAKE
chmod +x "$imgbin/docker" "$imgbin/mise"

img=registry.invalid/substrate
iorigin="$tmp/image-origin.git"
iwork="$tmp/image-work"
git init --quiet --bare --initial-branch=main "$iorigin"
git init --quiet --initial-branch=main "$iwork"
ig() { git -C "$iwork" -c user.name=ci -c user.email=ci@example.com -c commit.gpgsign=false "$@"; }
printf 'seed\n' >"$iwork/README.md"
printf 'ignored/\n' >"$iwork/.gitignore"
ig add -A && ig commit --quiet -m 'chore: seed'
ig remote add origin "$iorigin"
ig push --quiet origin main
first="$(ig rev-parse HEAD)"

# images <name> <expected exit> <subcommand> <expected calls> [VAR=value...]:
# the script run in the checkout with the fakes first on PATH and exactly the
# fake registry the scenario names.
images() {
  local name="$1" expected="$2" sub="$3" want="$4" status got
  shift 4
  : >"$tmp/image.log"
  (cd "$iwork" && env -u FAKE_PUBLISHED -u FAKE_INSPECT_ERROR -u TAG \
    PATH="$imgbin:$PATH" FAKE_LOG="$tmp/image.log" IMAGE="$img" "$@" \
    "$imagemain" "$sub" >/dev/null 2>"$tmp/stderr")
  status=$?
  [ "$status" -eq "$expected" ] ||
    flag "image ${name}: exit ${status}, expected ${expected}: $(cat "$tmp/stderr")"
  got="$(cat "$tmp/image.log")"
  [ "$got" = "$want" ] || flag "image ${name}: called '${got}', expected '${want}'"
}
inspected() { printf 'docker buildx imagetools inspect %s:main-%s' "$img" "${1:0:12}"; }
down='ERROR: failed to do request: dial tcp: connection refused'
# What docker prints when the configured credential helper is missing: it
# says "not found" without being the registry's answer about the tag. The
# `$PATH` is docker's own text, not an expansion.
# shellcheck disable=SC2016
nocreds='ERROR: error getting credentials - err: exec: "docker-credential-pass": executable file not found in $PATH, out: ``'

# A commit with no tag is built once, under its own name.
images push-new 0 push "$(inspected "$first")
TAG=main-${first:0:12} mise run image:push"
# A tag the registry has is never built again.
images push-published 0 push "$(inspected "$first")" FAKE_PUBLISHED="$img:main-${first:0:12}"
# An outage or a credential failure is a failure, never "not published".
images push-registry-down 2 push "$(inspected "$first")" FAKE_INSPECT_ERROR="$down"
images push-no-credentials 2 push "$(inspected "$first")" FAKE_INSPECT_ERROR="$nocreds"
# An uncommitted change would ship in an image named for the commit.
printf 'edit\n' >>"$iwork/README.md"
images push-dirty 1 push ""
ig checkout --quiet -- README.md
# So would an untracked source file, which is in the build context.
printf 'package main\n' >"$iwork/extra.go"
images push-untracked 1 push ""
rm "$iwork/extra.go"
# A file .gitignore names does not refuse the run.
mkdir -p "$iwork/ignored"
printf 'cache\n' >"$iwork/ignored/cache"
images push-ignored 0 push "$(inspected "$first")
TAG=main-${first:0:12} mise run image:push"
rm -r "$iwork/ignored"
# A commit origin's main does not hold gets no main- tag.
ig commit --quiet --allow-empty -m 'chore: not pushed'
images push-off-main 1 push ""
ig reset --quiet --hard "$first"

# main moves past the checkout, as when an older commit's ci run finishes
# after the tip's, or an old run is re-run.
ig commit --quiet --allow-empty -m 'chore: next'
second="$(ig rev-parse HEAD)"
ig push --quiet origin main
ig reset --quiet --hard "$first"

# An older commit on main still gets its own tag.
images push-older 0 push "$(inspected "$first")
TAG=main-${first:0:12} mise run image:push"
# latest names the tip's image, read from origin, not the checkout's commit.
images latest-tip 0 latest "$(inspected "$second")
docker buildx imagetools create --tag $img:latest $img:main-${second:0:12}" \
  FAKE_PUBLISHED="$(printf '%s\n%s' "$img:main-${first:0:12}" "$img:main-${second:0:12}")"
# A tip with no image yet leaves latest alone, though the checkout's image is
# published.
images latest-unpublished 0 latest "$(inspected "$second")" FAKE_PUBLISHED="$img:main-${first:0:12}"
images latest-registry-down 2 latest "$(inspected "$second")" FAKE_INSPECT_ERROR="$down"
images latest-no-credentials 2 latest "$(inspected "$second")" FAKE_INSPECT_ERROR="$nocreds"
images unknown-subcommand 2 promote ""

# --- the release gate --------------------------------------------------------

# .mise/releasegate.sh decides whether a release-please run may tag. A fake gh
# answers the merged release pull request lookup with FAKE_GH_MERGED (merge
# commits, one per line) and each ci-runs lookup with 1 when its head_sha is
# in FAKE_GH_GREEN, else 0; FAKE_GH_FAIL makes every call fail. It logs
# "<command> <subcommand>" and, for an api call, the sha it asked about.
gatebin="$tmp/gatebin"
mkdir -p "$gatebin"
cat >"$gatebin/gh" <<'FAKE'
#!/usr/bin/env bash
if [ "$1" = api ]; then
  sha="${2#*head_sha=}"
  sha="${sha%%&*}"
  printf 'api %s\n' "$sha" >>"$FAKE_LOG"
else
  printf '%s %s\n' "$1" "$2" >>"$FAKE_LOG"
fi
[ -z "${FAKE_GH_FAIL:-}" ] || exit 1
if [ "$1 $2" = "pr list" ]; then
  printf '%s\n' "${FAKE_GH_MERGED:-}" | sed '/^$/d'
elif [ "$1" = api ]; then
  if grep -qxF -- "$sha" <<<"${FAKE_GH_GREEN:-}"; then echo 1; else echo 0; fi
fi
FAKE
chmod +x "$gatebin/gh"

# gate <name> <expected exit> <event> <expected output line> <expected calls>
# [VAR=value...]: the output line is what lands in GITHUB_OUTPUT, empty for
# none.
gate() {
  local name="$1" expected="$2" event="$3" want="$4" calls="$5" status got
  shift 5
  : >"$tmp/gate.log"
  : >"$tmp/gate.out"
  env -u FAKE_GH_MERGED -u FAKE_GH_GREEN -u FAKE_GH_FAIL \
    PATH="$gatebin:$PATH" FAKE_LOG="$tmp/gate.log" GITHUB_OUTPUT="$tmp/gate.out" \
    GITHUB_REPOSITORY="-/-" EVENT_NAME="$event" "$@" \
    "$releasegate" >/dev/null 2>"$tmp/stderr"
  status=$?
  [ "$status" -eq "$expected" ] ||
    flag "release gate ${name}: exit ${status}, expected ${expected}: $(cat "$tmp/stderr")"
  got="$(cat "$tmp/gate.out")"
  [ "$got" = "$want" ] || flag "release gate ${name}: wrote '${got}', expected '${want}'"
  got="$(cat "$tmp/gate.log")"
  [ "$got" = "$calls" ] || flag "release gate ${name}: called '${got}', expected '${calls}'"
}

# A push run never tags, even with a merged release whose commit is green:
# the release pull request could merge between this read and
# release-please's own.
gate push-nothing-pending 0 push hold=true ""
gate push-release-green 0 push hold=true "" FAKE_GH_MERGED=aaa FAKE_GH_GREEN=aaa
# A ci completion with no release waiting holds, for the same gap.
gate run-nothing-pending 0 workflow_run hold=true "pr list"
gate run-release-green 0 workflow_run hold=false "$(printf 'pr list\napi aaa')" \
  FAKE_GH_MERGED=aaa FAKE_GH_GREEN=aaa
gate run-release-red 0 workflow_run hold=true "$(printf 'pr list\napi aaa')" FAKE_GH_MERGED=aaa
gate run-one-of-two-green 0 workflow_run hold=true "$(printf 'pr list\napi aaa\napi bbb')" \
  FAKE_GH_MERGED="$(printf 'aaa\nbbb')" FAKE_GH_GREEN=aaa
gate dispatch-release-green 0 workflow_dispatch hold=false "$(printf 'pr list\napi aaa')" \
  FAKE_GH_MERGED=aaa FAKE_GH_GREEN=aaa
# A failed lookup fails the step and writes no answer, so the action never
# reads an empty `skip-github-release`.
gate run-gh-fails 1 workflow_run "" "pr list" FAKE_GH_FAIL=1
gate unknown-event 2 pull_request "" ""

# --- the toolchain pins -----------------------------------------------------

# A scratch repository holding every file the guard reads: the pins, the
# workflows, and each file that names the pgvector image. A scenario copies
# it, edits files in the copy and runs the guard there. The edits are
# patterns rather than versions, so a pin bump does not break them, and an
# edit that changes nothing is itself a failure: a scenario whose edit no
# longer matches would pass while testing nothing. No pattern below spells
# the pgvector image whole, because the guard reads this file as one more
# copy of it.
tcseed="$tmp/toolchain-seed"
mkdir -p "$tcseed"
shopt -s nullglob
{
  printf '%s\n' Dockerfile .mise.toml go.mod compose.yaml web/console/package.json \
    .github/workflows/*.yml .github/workflows/*.yaml \
    .mise/android.sh apps/gradle/gradle/libs.versions.toml apps/gradle/gradle/wrapper/gradle-wrapper.properties \
    apps/gradle/gradle/verification-metadata.xml
  git ls-files '*gradle.lockfile'
  git grep --untracked -I -l -F 'pgvector/pgvector:' -- ':!.mise/toolchaincheck.sh'
} | sort -u | while IFS= read -r f; do
  mkdir -p "$tcseed/$(dirname "$f")"
  cp "$f" "$tcseed/$f"
done
shopt -u nullglob
git init --quiet "$tcseed"

# toolchain <name> <expected exit> <expected stderr, or -> <files> <sed
# expression>: the seed copied, every file <files> names (a glob, read in the
# seed) edited, the guard run in the copy. An empty expression edits nothing.
toolchain() {
  local name="$1" expected="$2" want="$3" files="$4" expr="$5" dir="$tmp/toolchain-$1" status f edited=""
  cp -R "$tcseed" "$dir"
  if [ -n "$expr" ]; then
    # shellcheck disable=SC2086 # the glob is expanded in the seed, on purpose
    for f in $(cd "$tcseed" && printf '%s\n' $files); do
      sed "$expr" "$tcseed/$f" >"$dir/$f"
      cmp -s "$tcseed/$f" "$dir/$f" || edited=1
    done
    if [ -z "$edited" ]; then
      flag "toolchain ${name}: the edit to ${files} changed nothing, so the scenario tests nothing"
      return
    fi
  fi
  (cd "$dir" && "$toolchaincheck" >/dev/null 2>"$tmp/stderr")
  status=$?
  [ "$status" -eq "$expected" ] ||
    flag "toolchain ${name}: exit ${status}, expected ${expected}: $(cat "$tmp/stderr")"
  if [ "$want" != "-" ] && ! grep -qF "$want" "$tmp/stderr"; then
    flag "toolchain ${name}: expected '${want}' in: $(cat "$tmp/stderr")"
  fi
}

# The tree as it is passes, so each scenario below fails for its own edit.
toolchain baseline 0 - Dockerfile ''
# A digest on a tag with no variant suffix is not read as part of the
# version: golang:1.27.2@sha256:... is go 1.27.2.
toolchain digest-cut 0 - Dockerfile 's/\(golang:[0-9.]*\)-[^@[:space:]]*@/\1@/'
# A tag that spells less than the pin is refused. These two passed when a
# tag was compared as a prefix of the pin.
toolchain node-major 1 'but .mise.toml pins node' Dockerfile 's/\(node:[0-9]*\)\.[0-9.]*-/\1-/'
toolchain go-minor 1 'but .mise.toml pins go' Dockerfile 's/\(golang:[0-9]*\.[0-9]*\)\.[0-9]*-/\1-/'
# Two alpine stages on one tag and two digests are two bases.
toolchain alpine-digest 1 'pulls more than one alpine base' Dockerfile \
  's/\(alpine:[0-9.]*@sha256:\)[0-9a-f]*\( AS uv\)/\1deadbeef\2/'
# go.mod's go line past the pin, and a toolchain line past it that carries
# a comment, which go.mod allows.
toolchain gomod-go 1 'go.mod says go 0.0.1' go.mod 's/^go .*/go 0.0.1/'
toolchain gomod-no-go 1 'go.mod has no go line' go.mod '/^go /d'
toolchain gomod-toolchain 1 'go.mod says toolchain go0.0.1' go.mod 's|^go .*|&\
toolchain go0.0.1 // upgrade|'
toolchain gomod-toolchain-indented 1 'go.mod says toolchain go0.0.1' go.mod 's|^go .*|&\
  toolchain go0.0.1|'
# The console's pnpm and the image's uv, each moved alone, and uv taken
# from apk instead of the pinned release.
toolchain pnpm 1 'activates pnpm 0.0.1, but .mise.toml pins' web/console/package.json \
  's/"packageManager": "pnpm@[^"]*"/"packageManager": "pnpm@0.0.1"/'
toolchain uv-pin 1 'the Dockerfile downloads uv 0.0.1' Dockerfile 's/^ARG UV_VERSION=.*/ARG UV_VERSION=0.0.1/'
toolchain apk-uv 1 'installs uv from apk' Dockerfile 's/\(apk add --no-cache\)/\1 uv/'
# One copy of the pgvector image moved alone, and compose.yaml without one.
toolchain pgvector 1 'these differ: .mise/dev.sh:' .mise/dev.sh 's/\(pgvector\/pgvector:\)[^"]*/\1drift/'
toolchain pgvector-none 1 'compose.yaml runs no' compose.yaml 's/image: pgvector\/pgvector:.*/image: postgres:16/'
# A quoted compose image is the same image.
toolchain pgvector-quoted 0 - compose.yaml 's/image: \(pgvector\/pgvector:.*\)/image: "\1"/'
# One workflow's mise moved alone, the same with its `uses:` quoted, one
# whose version sits under `env:` instead of `with:`, and no step at all.
toolchain mise-version 1 'the workflows install more than one mise' .github/workflows/audit.yml \
  's/^\([[:space:]]*version:\).*/\1 2000.1.1/'
toolchain mise-quoted 1 'the workflows install more than one mise' .github/workflows/audit.yml \
  's/uses: \(jdx\/mise-action@[0-9a-f]*\)/uses: "\1"/;s/^\([[:space:]]*version:\).*/\1 2000.1.1/'
toolchain mise-unpinned 1 'with no version: input' .github/workflows/audit.yml '/^[[:space:]]*version:/d'
toolchain mise-env 1 'with no version: input' .github/workflows/audit.yml 's/^\([[:space:]]*\)with:$/\1env:/'
# A comment after `with:` is still the step's inputs.
toolchain mise-with-comment 0 - .github/workflows/audit.yml 's/^\([[:space:]]*with:\)$/\1 # inputs/'
# A .yaml workflow is a workflow: GitHub runs either extension. audit.yml
# renamed, with its mise moved.
tcdir="$tmp/toolchain-mise-yaml"
cp -R "$tcseed" "$tcdir"
sed 's/^\([[:space:]]*version:\).*/\1 2000.1.1/' "$tcseed/.github/workflows/audit.yml" >"$tcdir/.github/workflows/audit.yaml"
rm "$tcdir/.github/workflows/audit.yml"
if (cd "$tcdir" && "$toolchaincheck" >/dev/null 2>"$tmp/stderr"); then
  flag "toolchain mise-yaml: a .yaml workflow's mise version was not read"
fi
grep -qF 'the workflows install more than one mise' "$tmp/stderr" ||
  flag "toolchain mise-yaml: expected 'the workflows install more than one mise' in: $(cat "$tmp/stderr")"
# An anchored mise-action with its own version, and an alias of it with no
# `with:` at all.
tcdir="$tmp/toolchain-mise-anchor"
cp -R "$tcseed" "$tcdir"
cat >"$tcdir/.github/workflows/anchor.yml" <<'YAML'
jobs:
  anchored:
    steps:
      - uses: &mise "jdx/mise-action@0000000000000000000000000000000000000000" # v0
        with:
          version: 2000.1.1
      - uses: *mise
YAML
if (cd "$tcdir" && "$toolchaincheck" >/dev/null 2>"$tmp/stderr"); then
  flag "toolchain mise-anchor: an anchored and an aliased mise-action were not read"
fi
for want in 'the workflows install more than one mise' 'installs whatever mise is newest: .github/workflows/anchor.yml:7'; do
  grep -qF "$want" "$tmp/stderr" || flag "toolchain mise-anchor: expected '${want}' in: $(cat "$tmp/stderr")"
done
toolchain mise-none 1 'no jdx/mise-action step' '.github/workflows/*.yml' '/jdx\/mise-action@/d'
# min_version moved alone, and missing.
toolchain mise-min 1 "min_version is 2000.1.1" .mise.toml 's/soft = "[^"]*"/soft = "2000.1.1"/'
toolchain mise-min-none 1 'sets no min_version' .mise.toml '/^min_version/d'

# The apps' formatters on another Swift or JDK than the android:* tasks: a
# second swift-format is a second formatter.
toolchain fmt-swift 1 'fmt:swift runs swift 0.0.1, and the android:* tasks' .mise.toml \
  's/^tools = { swift = "[^"]*" }$/tools = { swift = "0.0.1" }/'
toolchain fmt-kotlin 1 'fmt:kotlin runs java temurin-0.0.1, and the android:* tasks' .mise.toml \
  's/^tools = { java = "[^"]*" }$/tools = { java = "temurin-0.0.1" }/'

# The Gradle dependency verification against the locks: a locked module the
# metadata does not list, an artifact with no sha256, a trusted one, metadata
# files left unverified, and aapt2 without Linux's (CI's) artifact.
toolchain gradle-unlisted 1 'kit-core/gradle.lockfile, is not listed' apps/kit/android/kit-core/gradle.lockfile \
  's/^\(org\.jetbrains\.kotlinx:kotlinx-serialization-json:\)[^=]*=/\10.0.0=/'
toolchain gradle-no-sha256 1 'has no sha256' apps/gradle/gradle/verification-metadata.xml \
  '/<artifact name="activity-[0-9.]*\.aar">/,/<sha256/s|<sha256 value="[0-9a-f]*"|<sha1 value="0"|'
toolchain gradle-trust 1 'trusts artifacts unchecked' apps/gradle/gradle/verification-metadata.xml \
  's|<verify-signatures>false</verify-signatures>|&<trusted-artifacts><trust group="com.example"/></trusted-artifacts>|'
toolchain gradle-metadata 1 'does not verify metadata files' apps/gradle/gradle/verification-metadata.xml \
  's|<verify-metadata>true</verify-metadata>|<verify-metadata>false</verify-metadata>|'
toolchain gradle-aapt2-linux 1 'has no linux artifact' apps/gradle/gradle/verification-metadata.xml \
  's|<artifact name="aapt2-\([^"]*\)-linux\.jar">|<artifact name="aapt2-\1-gone.jar">|'

# --- the zizmor config -------------------------------------------------------

# Every key and entry in the config, comments and blank lines aside. The
# planted violations below cannot see an entry that silences a rule or a file
# they do not touch (an `artipacked` ignore for release.yml passed them), so
# a new rule, file or key is added here too, in the same change that writes
# its reason into .github/zizmor.yml.
zizmor_entries='rules:
  dangerous-triggers:
    ignore:
      - latest.yml
      - release-please.yml
  self-repository:
    ignore:
      - release-please.yml'
# zizmor_list <config>: its keys and entries, comments and blank lines cut.
zizmor_list() { sed -e 's/[[:space:]]*#.*$//' -e '/^[[:space:]]*$/d' "$1"; }
[ "$(zizmor_list .github/zizmor.yml)" = "$zizmor_entries" ] ||
  flag "zizmor entries: .github/zizmor.yml is not the list in .mise/cicheck.sh: $(diff <(printf '%s\n' "$zizmor_entries") <(zizmor_list .github/zizmor.yml))"
printf '  artipacked:\n    ignore:\n      - release.yml\n' | cat .github/zizmor.yml - >"$tmp/zizmor-wide.yml"
[ "$(zizmor_list "$tmp/zizmor-wide.yml")" != "$zizmor_entries" ] ||
  flag "zizmor entries: an artipacked ignore for release.yml matched the list"

# zizmor_case <name> <audit> <setup...>: .github copied, the setup run in the
# copy, and zizmor run over it with the tree's config; it must fail and name
# <audit>. The tree itself passing is `lint:ci`'s own zizmor run.
zizmor_case() {
  local name="$1" audit="$2" dir="$tmp/zizmor-$1/.github"
  shift 2
  mkdir -p "$(dirname "$dir")"
  cp -R .github "$dir"
  if ! (cd "$dir" && "$@"); then
    flag "zizmor ${name}: the setup changed nothing, so the scenario tests nothing"
    return
  fi
  if zizmor --offline --config .github/zizmor.yml "$dir" >"$tmp/zizmor.out" 2>&1; then
    flag "zizmor ${name}: passed, expected a ${audit} finding"
  elif ! grep -q "\[${audit}\]" "$tmp/zizmor.out"; then
    flag "zizmor ${name}: expected a ${audit} finding in: $(cat "$tmp/zizmor.out")"
  fi
}
# Invoked through `zizmor_case`'s arguments, which shellcheck cannot follow.
# shellcheck disable=SC2329
persist_token() {
  local key='^[[:space:]]*persist-credentials: false$'
  grep -q "$key" workflows/ci.yml || return 1
  awk -v key="$key" '!cut && $0 ~ key { cut = 1; next } 1' workflows/ci.yml >workflows/ci.yml.new &&
    mv workflows/ci.yml.new workflows/ci.yml
}
# shellcheck disable=SC2329
second_trigger() { cp workflows/latest.yml workflows/latest-copy.yml; }
if ! command -v zizmor >/dev/null; then
  flag "zizmor is not installed, so its config was not held: run through \`mise run lint:ci\`"
else
  zizmor_case persisted-token artipacked persist_token
  zizmor_case unlisted-trigger dangerous-triggers second_trigger
fi

# --- the repository settings -------------------------------------------------

# .mise/reposettings.sh against a fake gh that logs "<method> <path>" for each
# call, keeps each request body under FAKE_BODIES named for its call, and
# answers the two reads: the ruleset lookup with an id, and the `release`
# environment's deployment policies with FAKE_POLICIES, one "<id> <type>
# <name>" a line. GITHUB_REPOSITORY names no real repository, so a call that
# missed the fake reaches nothing.
rsbin="$tmp/rsbin"
mkdir -p "$rsbin"
cat >"$rsbin/gh" <<'FAKE'
#!/usr/bin/env bash
method=GET path="" input=""
while [ "$#" -gt 0 ]; do
  case "$1" in
  --method)
    method="$2"
    shift
    ;;
  --input)
    input="$2"
    shift
    ;;
  repos/*) path="$1" ;;
  esac
  shift
done
printf '%s %s\n' "$method" "$path" >>"$FAKE_LOG"
if [ -n "$input" ]; then
  body="$FAKE_BODIES/$(printf '%s %s' "$method" "$path" | tr -c 'A-Za-z0-9' _)"
  if [ "$input" = - ]; then cat >"$body"; else cp "$input" "$body"; fi
fi
case "$method $path" in
"GET "*/rulesets) echo 42 ;;
"GET "*/deployment-branch-policies) printf '%s' "${FAKE_POLICIES:-}" ;;
esac
FAKE
chmod +x "$rsbin/gh"
rs="repos/example/fake"
rs_writes="PATCH $rs
PUT $rs/rulesets/42
PUT $rs/vulnerability-alerts
PUT $rs/automated-security-fixes
PUT $rs/actions/permissions/workflow
PUT $rs/actions/permissions"

# settings <name> <policies> <writes after an environment's PUT>: the script
# applied, and every call that is not a read held to the list, in order.
# Both environments read the same policies here, so each gets the same
# writes, @env@ standing for its name.
settings() {
  local name="$1" policies="$2" tail="$3" want got env
  : >"$tmp/rs.log"
  rm -rf "$tmp/rs.bodies"
  mkdir -p "$tmp/rs.bodies"
  if ! PATH="$rsbin:$PATH" GITHUB_REPOSITORY=example/fake FAKE_LOG="$tmp/rs.log" \
    FAKE_BODIES="$tmp/rs.bodies" FAKE_POLICIES="$policies" \
    .mise/reposettings.sh >/dev/null 2>"$tmp/stderr"; then
    flag "settings ${name}: failed: $(cat "$tmp/stderr")"
    return
  fi
  want="$rs_writes"
  for env in release llm-live; do
    want="$want
PUT $rs/environments/$env${tail:+
${tail//@env@/$env}}"
  done
  got="$(grep -v '^GET ' "$tmp/rs.log")"
  [ "$got" = "$want" ] || flag "settings ${name}: wrote
${got}
expected
${want}"
}
settings main-only "7 branch main" ""
settings none "" "POST $rs/environments/@env@/deployment-branch-policies"
# What the last run sent, for the settings this script exists to hold.
# body <method and path> <jq test>: the request body of that call passes.
body() {
  local file
  file="$tmp/rs.bodies/$(printf '%s' "$1" | tr -c 'A-Za-z0-9' _)"
  jq -e "$2" "$file" >/dev/null 2>&1 || flag "settings body: $1 sent $(cat "$file" 2>/dev/null || echo nothing), expected $2"
}
body "PUT $rs/actions/permissions/workflow" \
  '. == {"default_workflow_permissions": "read", "can_approve_pull_request_reviews": false}'
body "PUT $rs/actions/permissions" '.enabled == true and .sha_pinning_required == true'
for env in release llm-live; do
  body "PUT $rs/environments/$env" \
    '.deployment_branch_policy == {"protected_branches": false, "custom_branch_policies": true}'
  body "POST $rs/environments/$env/deployment-branch-policies" '. == {"name": "main", "type": "branch"}'
done
settings others "$(printf '7 branch main\n9 branch release/*\n11 tag v*')" "DELETE $rs/environments/@env@/deployment-branch-policies/9
DELETE $rs/environments/@env@/deployment-branch-policies/11"
settings other-only "9 branch feature" "DELETE $rs/environments/@env@/deployment-branch-policies/9
POST $rs/environments/@env@/deployment-branch-policies"
# The dry run writes nothing.
: >"$tmp/rs.log"
if ! PATH="$rsbin:$PATH" GITHUB_REPOSITORY=example/fake FAKE_LOG="$tmp/rs.log" \
  FAKE_BODIES="$tmp/rs.bodies" .mise/reposettings.sh --dry-run >/dev/null 2>"$tmp/stderr"; then
  flag "settings dry-run: failed: $(cat "$tmp/stderr")"
elif grep -qv '^GET ' "$tmp/rs.log"; then
  flag "settings dry-run: wrote $(grep -v '^GET ' "$tmp/rs.log")"
fi

# --- pipes that end early --------------------------------------------------

# Under pipefail a pipeline fails with 141 when its last command stops reading
# before the first has written everything, which depends on how busy the
# machine is. `grep -q` stops at its first match, and tar at the archive's end
# mark. One line from head or tail is written at once.
early="$(grep -nE '^[^#]*(\| *grep -[A-Za-z]*q|git[ ]archive [^|]*\||docker[ ]port [^|]*\| *head)' .mise/*.sh |
  grep -vE '(head|tail) -n 1 [^|]*\| *grep -q')"
[ -z "$early" ] || flag "a pipeline can fail with 141 under pipefail: give grep a here-string or >/dev/null, and tar a file:
$early"

exit "$fail"
