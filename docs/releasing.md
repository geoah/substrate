# Releasing

A merge to `main` releases nothing. The `latest` image tracks `main`
([the published image](operations.md#the-published-image)), and a version
exists only when somebody merges the **release pull request**. This page is
how that pull request is kept, how a change reaches `CHANGELOG.md`, and the
checklist a person runs before merging.

## The release pull request

[release-please](https://github.com/googleapis/release-please) keeps one
pull request open against `main`, titled `chore(release): vX.Y.Z`, and
labeled `autorelease: pending`. The workflow writes the technical section in
`CHANGELOG.md`, drafts [notes for people using the console](#console-release-notes)
in `release-notes.json`, and updates `.release-please-manifest.json` and the
client package versions. The conventional commits merged since the last tag
determine the section and version.

| Title                        | Section            | Bump while below 1.0.0 |
| ---------------------------- | ------------------ | ---------------------- |
| `feat(scope): …`             | Added              | minor                  |
| `fix(scope): …`              | Fixed              | patch                  |
| `…!: …` or a footer          | ⚠ BREAKING CHANGES | minor                  |
| `docs`, `refactor`, `test`, `chore`, `ci` | none  | none                   |

The workflow `.github/workflows/release-please.yml` regenerates the pull
request on every push to `main`, without waiting for `ci`, so it always
lists what merging it would release. A push run never tags. The workflow
runs again after every green `ci` run on `main`, and only that run (or a
dispatch) can cut a release. Nothing to release (only `docs:` and `chore:`
since the tag) means no pull request. `release-please-config.json` holds the
rules above.

Merging the pull request is the release. Once the merge commit's own `ci`
run on `main` is green, the workflow run that completion starts tags the
merge commit `vX.Y.Z`, creates the GitHub release with the section as its
body, swaps the label to `autorelease: tagged`, and calls
`.github/workflows/release.yml`,
which builds the console, checks that the tagged commit's own `ci` run was
green, and runs `mise run release`. GoReleaser attaches the CLI archives and
publishes the server and [Voice PE bridge](voice-pe.md) images with the
same release tags. The workflow checks the bridge's reported version and
boots the server (`mise run image:smoke`). Both checks must pass before
the two images' major tags move to the newest release of their line
([the published image](operations.md#the-published-image)). The workflow
also records build provenance for the archives and both images
([verifying a release](#verifying-a-release)). Each of those steps is a job
of its own, so the code pnpm installs never shares a runner with the token
that publishes.

## Cutting a release

Run this against the open `chore(release): vX.Y.Z` pull request. Nothing here
is automated on purpose: it is the QA step.

1. **Read the section.** Every `feat:` and `fix:` merged since the last tag
   is a line. Every break has its steps, exact enough to follow. A wrong or
   missing line is fixed on the merged pull request it came from (below),
   never in the release branch, which the next run regenerates.
   Read the new section of `release-notes.json` too. Check that every sentence
   describes a real change, the heading fits and the omitted changes really
   are internal. Use a [source override](#console-release-notes) for corrections.
2. **Check the version.** A break bumps the minor while below 1.0.0. To ship
   a different version, merge a commit whose body carries
   `Release-As: X.Y.Z`; release-please reopens the pull request at that
   version.
3. **Confirm `latest` is this tree.** The pull request's base is the tip of
   `main`, and `latest` is that build:
   `GET /.well-known/substrate/server.json` on
   `ghcr.io/geoah/substrate:latest` reports `vP.Q.R-N-g<sha>` where `<sha>`
   is the base commit.
4. **Smoke the image.** `mise run image:smoke ghcr.io/geoah/substrate:latest`
   boots it against a throwaway Postgres, checks it serves, and renders its
   console in headless Chrome. Without Chrome installed, the first run
   downloads Playwright's headless shell (about 126 MB,
   [the render check](testing.md#the-console)).
5. **Run the upgrade drill.** Restore the newest backup of a real
   deployment into a throwaway Postgres and data root
   ([backups](operations.md#backups)), start `latest` against the copy, read
   what the boot upgrade logged, and run `substratectl repository verify`
   for each repository. A refusal or a long migration here is a break the
   section has to name.
6. **Check that it says whether it closes the way back.** A release that
   adds a database migration (`internal/engine/migrations/`), a repository
   migration (`internal/engine/repomigration_*.go`) or a dialect number
   (`maxVocabularyDialect`, `maxChangelogDialect`), or whose seeded packages
   use a declaration key or a value an older server refuses, closes it: an
   older server refuses the database or the repository afterwards, and the
   way back is the copy taken before the upgrade
   ([stability](stability.md#going-back)).
   `git diff --stat vP.Q.R -- internal/engine/migrations 'internal/engine/repomigration_*.go'`
   lists the first two since the last tag. The section has to say so under
   BREAKING CHANGES, in the steps of the change that added it; where it does
   not, fix the line on that change's pull request (below). Each break in
   the section says what a rollback takes either way.
7. **Merge.** Squash, as any pull request. The release exists a few minutes
   later; `gh release view vX.Y.Z` shows the artifacts once `release.yml`
   finishes. Then upgrade the deployment through the runbook
   ([Upgrading](../README.md#upgrading)).
8. **Send the apps to TestFlight.** No workflow does. From a Mac with the
   App Store Connect key and the site's settings in its environment
   ([TestFlight](../apps/README.md#testflight)), once the tag exists:

   ```bash
   git fetch --tags
   git worktree add ../substrate-vX.Y.Z vX.Y.Z
   cd ../substrate-vX.Y.Z && mise run apps:testflight stable
   ```

   A clean checkout of the tag, because `apps:testflight` refuses a changed
   tree and stamps the build with the commit it runs from. An app it
   refuses (no App Store Connect record yet) is named before anything
   builds.
9. **Keep its directory.** Once the tag exists, from a tree with Docker:

   ```bash
   git fetch --tags
   mise run release:keep vX.Y.Z
   ```

   It builds the tag, runs it against a throwaway Postgres, drives it
   through every sort of change the stored format holds, and writes
   `internal/testenv/testdata/kept/vX.Y.Z` (about six minutes, most of it
   the release's GC sweep). Add the tag to `keptSecrets` in
   `internal/engine/kept_internal_db_test.go`. Use the record path from
   `records.json` and the SHA-256 digests of the synthetic values that
   `cmd/keptdir` writes. Run both restore checks with Postgres available.

   ```bash
   go test -count=1 -run '^TestKeptDirectories$' ./internal/testenv
   go test -count=1 -run '^TestTheKeptDirectoriesSecretsOpenToWhatTheirReleasesSealed$' ./internal/engine
   ```

   Land the fixture and its checks in a pull request titled
   `test(testenv): keep the vX.Y.Z directory`. From then on every change is
   tested importing it ([kept directories](stored-format.md#kept-directories)).

A pull request merged to `main` while the release pull request is open is
fine: the next run regenerates the release pull request with the new line.
Merge it whenever the section reads right.

## Writing for the changelog

The title is the line. `feat(api): add the window read` lands as
`* **api:** add the window read (#123)`, so a title says what the thing does
now, with every route, flag, env var and kind reference in backticks.

A break carries its upgrade steps in a `BREAKING CHANGE:` footer, in a
commit body on the branch. The footer's text is the entry under
⚠ BREAKING CHANGES, and a person or an agent will follow it literally. It
says what a rollback takes where that is more than starting the older
binary: a change that adds a migration or a dialect number closes the way
back, and its footer says that the way back is the copy taken before the
upgrade ([stability](stability.md#going-back)). An example:

```
feat(server)!: bind 127.0.0.1 and refuse a non-loopback bind

The server spoke plain HTTP on every interface.

BREAKING CHANGE: the server listens on 127.0.0.1 unless SUBSTRATE_BIND_ADDRESS
names another address, and refuses a non-loopback address unless
SUBSTRATE_INSECURE_ALLOW_CLEARTEXT=true. With ghcr.io/geoah/substrate and this
repository's compose.yaml, nothing to do: the image sets both. An image of
your own adds both variables to the service's environment. A bare binary
behind a proxy on another host sets SUBSTRATE_BIND_ADDRESS to the interface
the proxy reaches, and keeps every other peer off the port.
```

`mise run commits:check` (the `conventional commits` check) refuses a `!`
with no such footer on any commit of the branch, and a footer with no text.
The phrase mid-sentence in prose is prose; only a line starting with
`BREAKING CHANGE:` is the footer. A feature or a fix whose title is not
enough to use it (a new env var, a new CLI verb, a behavior an agent should
start relying on) says the rest in the commit body; most do not need to.

**Fixing a line after the merge.** Edit the body of the merged pull request
the line came from and add:

```
BEGIN_COMMIT_OVERRIDE
fix(cli): print apply progress to stderr during a vocabulary batch

BREAKING CHANGE: a script that treats any stderr output as a failure now
sees a progress line every 10 s on a slow apply that succeeds.
END_COMMIT_OVERRIDE
```

The next run reads the override in place of the squash commit's message and
regenerates the release pull request. This works for a squash merge, which
is how `main` takes every pull request.

## The file

`CHANGELOG.md` at the repository root, newest release first, one
`## [X.Y.Z](compare link) (date)` heading per release. release-please writes
it and inserts each new section above the previous one; nobody edits it by
hand. The file was folded on 2026-09-29 from the tags, the `feat:` and
`fix:` subjects between them, and the breaking notes that used to live as
one file per change under `docs/changes/`: each is a `**Breaking:**` entry
with its steps as sub-bullets. Releases before v0.70.0 are not listed, since
no database from before it can be upgraded in place. One line per change is
the rule; the file stays short because a release is a section, not a page.

## Console release notes

The [update dialog](auth.md#server-release-notes) draws from a separate
`release-notes.json`. The technical changelog and the GitHub release keep
their original wording and upgrade instructions. The build ships the user
notes with the console. Signing in needs no model or provider key.

After release-please refreshes its branch, the draft job reads only **Added**
and **Fixed** entries from the proposed release. It sends the title, excerpts
of the commit message and, when linked, the source pull request description
to GPT-4.1 mini through OpenRouter. The main-only `llm-live` environment
supplies `OPENROUTER_API_KEY`. The job has read access. A separate job uses
the release app to commit the validated notes to the exact release branch
revision that was read.

Commit scopes stay unrestricted within the conventional commit syntax. The
generator chooses a heading from Account, Agents, Apps, Chat, Collections,
Console, General, Health, Providers, Tasks, Today, Voice and Workouts.
Use General when no specific heading fits. Closely related changes in one
category can share a sentence. The source references identify which changes
it covers. An internal change belongs in `omitted`. Even an empty release
keeps its version and date.

To set the exact wording, put one line in the description of the original
pull request, outside a `BEGIN_COMMIT_OVERRIDE` block. For example,

```text
Release-note: Apps | Search your dashboards and keep your filters when you switch views.
```

That line speaks for the one change the changelog links to the pull request.
For another change of the same squash, name it as the changelog does, without
the `**`. Changes given the same sentence become one note.

```text
Release-note (apps: remember the last filter): Apps | Search your dashboards and keep your filters.
Release-note (engine: read a list in one query): omit
```

Use `Release-note: omit` to leave an operator-only change out. Keep the
sentence to 220 characters of plain text. The next refresh reads the override
and reuses unchanged drafts. A combined sentence is redrafted if one of its
sources changes. Published sections stay intact. To refresh immediately,
dispatch `release-please` from `main`.

`mise run lint:ci` checks the release history offline. Each Added or Fixed
source must appear once, in its original category or among the omissions.
If generation fails, the release pull request cannot pass with missing notes.
Retry the workflow or supply source overrides. No technical text is substituted
in the dialog.

## Verifying a release

Each release carries build provenance for its CLI archives and images. A
signed statement in GitHub's attestation store names the repository,
the workflow run that built the artifact and the commit that workflow ran
from. Use `gh attestation verify` on a downloaded archive or an image tag.
Voice PE image attestations start with v0.141.0.

```
gh release download vX.Y.Z -R geoah/substrate -p 'substrate_*_linux_amd64.tar.gz'
gh attestation verify substrate_X.Y.Z_linux_amd64.tar.gz -R geoah/substrate
gh attestation verify oci://ghcr.io/geoah/substrate:vX.Y.Z -R geoah/substrate
gh attestation verify oci://ghcr.io/geoah/substrate/voice-pe:vX.Y.Z -R geoah/substrate
```

The checks print the signing workflow, `.github/workflows/release.yml`, and fail
on an artifact no workflow of this repository attested. The image
check reads the tag's digest from the registry; the attestation is not
pushed beside the image, so `docker buildx imagetools inspect` still lists
one manifest per platform. A release cut before the `attest` job existed
has no attestations, and the check fails on it.

The commit the provenance names is the one the release workflow itself ran
from: `main` when the release-please run that cut the release started. The
artifacts are built from the tag's commit, which the image's
`org.opencontainers.image.revision` label and a running server's
`server.build` in `GET /.well-known/substrate/server.json` report. The two
are the same commit unless a pull request merged between the release pull
request and its release. When they differ, the `attest` job attests nothing,
because the statement would name a commit the artifacts were not built from;
the run summary says so, and `gh attestation verify` fails on that release.

## The web kit on npm

A release also carries the web kit's packages (`apps/kit/web`, [its
README](../apps/kit/web/README.md#publishing)) at the release's version,
which release-please writes into each `package.json`. `release.yml`'s
`web-kit` job packs them and its `npm` job publishes them through npm's
trusted publishing: no npm token is stored, and each package's page on
npmjs.com names this repository and `release-please.yml` as its trusted
publisher. A package marked `private` is neither packed nor published, so
until the kit is opened a release publishes nothing to npm. A re-run skips
each version npm already holds.

## Setup and recovery

The workflow authenticates as a GitHub App, through a token
`actions/create-github-app-token` mints for each run from the app's private
key, narrowed to read and write on contents and pull requests: contents to
push the release branch, create the tag and create the release, pull
requests to open, edit and label the release pull request. Not the
workflow's own token: a pull request opened or pushed with `GITHUB_TOKEN`
starts no workflow run, so the release pull request would never get the
checks the ruleset requires. An app's does. Not a personal access token
either, which is what it was until v0.121.0: a person's token expires, and
it keeps whatever permissions it was last edited to, so on 2026-11-08 one
that still read pull requests was refused the release. The app has no bypass
on the ruleset; `main` still moves only through a pull request that passed
them. The two `autorelease:` labels are in `.github/labels.yml`, which the
labels sync holds the repository to.

`mise run repo:settings`, run by an admin and never by CI, applies what the
tree holds about the repository itself: the ruleset, the merge buttons,
Dependabot alerts and security updates, a read-only default workflow token
that cannot approve a pull request, actions pinned by commit SHA, and the
`release` and `llm-live` environments, each deploying from `main` alone.
`mise run repo:settings -- --dry-run` prints each call.

The `release-please` job runs in the `release` environment and reads the
app from it. Setting the app up, once, as the repository's owner:

1. **Make the app.** Settings → Developer settings → GitHub Apps → New
   GitHub App. Any name; the homepage is the repository's URL. Under
   Webhook, clear Active. Under Repository permissions, Contents: Read and
   write, and Pull requests: Read and write (Metadata: Read-only comes with
   them); nothing else. Installable only on this account. Create it.
2. **Take its client id and a key.** On the app's page, copy the Client ID,
   and under Private keys, Generate a private key, which downloads a `.pem`.
3. **Install it on this repository alone.** Install App → this account →
   Only select repositories → this one.
4. **Hand both to the `release` environment**, then delete the `.pem`:

   ```bash
   gh variable set RELEASE_PLEASE_APP_CLIENT_ID --env release --body '<client id>'
   gh secret set RELEASE_PLEASE_APP_PRIVATE_KEY --env release <path/to/key.pem
   rm path/to/key.pem
   ```

5. **Retire the personal access token.** `gh secret delete
   RELEASE_PLEASE_TOKEN` (a repository secret, which a workflow on any
   branch could read), then delete the token itself under Settings →
   Developer settings → Personal access tokens.
6. **Check it.** `gh workflow run release-please.yml --ref main` refreshes
   the open release pull request, or opens it, with the app's token; the run
   fails at its first step while either half is missing. A release pull
   request already tagged is left alone.

Rotating the key is steps 2 and 4 with a new key, then deleting the old one
on the app's page. A run GitHub refuses as "Resource not accessible" asks
for a permission the app lacks: edit the app's permissions (step 1), then
accept the change under the installation's settings, which GitHub asks for
before it applies.

A run that never happened (a dropped `push` or `workflow_run` event) or died
is replayed with a `workflow_dispatch` of `release-please`; it refreshes an
open pull request, tags a merged one whose commit passed `ci` and was not
tagged, and leaves a tagged one alone. A release whose artifacts failed to
upload is replayed with "Re-run failed jobs" on the `release-please` run that called
`release.yml`: goreleaser replaces the artifacts it had uploaded and keeps
the body. A re-run of a release before v0.114.0 runs that release's own
`.goreleaser.yaml`, which pushed the bare `0` tag with every build, so it
moves `0` back to that release; `mise run image:major <newest v0.x tag>` from
a checkout of `main` (any commit from v0.114.0 on has the task) puts `0` and
`v0` back on the newest v0.x. `v0` itself is never
moved by a re-run. "Re-run all jobs" does nothing useful there, because release-please
finds its pull request already tagged and skips the build.

The workflow tags nothing until the merged release pull request's own commit
has a green `ci` run on `main`, so a release never goes public without its
artifacts. A run that finds that commit's suite still running, or red, holds
the release and says so in its log. The commit's run going green, by itself
or by a re-run of a flaky job, starts the run that cuts the release.
