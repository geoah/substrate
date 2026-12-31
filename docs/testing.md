# Testing

What the suites are, how to run them, and which one to reach for. There is a
lot of test code here: roughly as much as there is source, and the database
suites are where most of the behaviour is actually pinned down.

## The suites, and what each is for

| Suite | Task | Wants | Roughly |
| ----- | ---- | ----- | ------- |
| Short | `mise run test:short` | nothing | seconds |
| Database | `mise run test:db` | Docker, or a DSN; `uv` and `python3` for the provider suite | ~2 minutes, plus 3 to 5 for the provider suite |
| Providers | `mise run test:db:providers` | Docker, or a DSN; `uv` and `python3` | 3 to 5 minutes: the seven cases run side by side, so it is the slowest one; Apple Health, which has no upstream to record, is tested in `internal/providertest` alone |
| Both | `mise run test` | the same as `test:db` | ~2 minutes, plus 3 to 5 for the provider suite |
| Race | `mise run test:race` | nothing | ~1 minute |
| Coverage | `mise run test:coverage` | the same as `test` | ~2 minutes |
| Console | `mise run console:test` | pnpm | seconds |
| Console render | `mise run console:render <url>` | a running substrate; Chrome, or a chromium Playwright downloads | ~25 seconds |
| Live | `mise run test:llm` | provider keys, money | ~1 minute |
| End-to-end | `mise run test:e2e` | Docker; leaves data | ~3 minutes |

`mise run ci:changed` is the one to run before pushing: it runs the required
checks that your change can fail, and no others. A change to a page that no
Go test reads runs the linters alone, one to the engine runs the Go checks and
every database suite, those last and only if the rest passed. It compares the
index and the working tree with the merge base, so it reads the same before a
commit and after; `--list` names the steps, and naming steps runs just those.
On one machine the database suites take most of an hour. `--quick` leaves them
to CI and runs the tests in them that belong to the change: those of a changed
test file, and those of each test file whose name begins like a changed source
file's (`agents.go`, `agents_db_test.go`).
Three things are CI's alone: the check on the pull request's title and commits
(`mise run commits:check`), your branch merged with a base that has moved on,
and, from a Mac, the tests that only Linux can run. `mise run
ci:quick` is the required checks that need no database, Docker or Android
toolchain (`lint`, `lint go`, `console`, `console test`, `go test`), whatever
changed. `mise run ci` is the pipeline as CI runs it, including the linters,
the console, an image build and the provider suite, except the weekly live
suite (`ci:llm`), which spends money.

The two provider suites (`internal/providertest` and `internal/providere2e`)
skip a case when `uv` or `python3` is missing or a dependency resolve fails
offline, so a laptop without them still passes. The CI jobs that run them
(`ci:db:rest` and the `providers e2e` workflow job) set
`SUBSTRATE_REQUIRE_PROVIDER_SUITES=1`, which turns each such skip into a
failure and fails a run in which no case ran. Each suite prints how many
cases ran past those gates, with `-v` or on a failure, and writes the count
to the job summary on GitHub Actions.

`ci:changed` can run without a network, once a machine holds what its steps
read. The linters want every module (`go mod download all`), and a changed
`.golangci.yml` is always checked against a schema from the network. The
provider suites and the catalog's install function bodies, and every such test
asks the package index for their packages. Name a directory in
`SUBSTRATE_TEST_WHEELS` and fill it with `mise run test:wheels`, and the tests
take them from there instead. Fill it again when a body's requirements change.

`.mise/sandbox.sh` does all of this for a Linux machine that only works on
this tree, such as an agent's sandbox: `prepare` once with a network, `start`
before work. It makes a Postgres of its own under `~/.substrate-sandbox`, on
port 54329, and writes its address into the user's mise settings, marked as
one that the suites may change (`SUBSTRATE_TEST_DATABASE_DISPOSABLE`). Where
such settings exist, `prepare` refuses. Without Docker,
`TestOpenFailsClosedWithoutSafeRoles` skips, because it needs a Postgres
cluster in which nobody has made the roles.

Python has two floors. The host every body is exec'd into,
`internal/runner/host.py`, holds to 3.9, `.ruff.toml`'s `target-version`,
because a body with no PEP 723 block runs on whatever `python3` a deployment
has. A body with a block may ask for more in its `requires-python` (the
shipped ones ask for `>=3.11`). The runner builds that body's environment
over the same `python3`, so a deployment's `python3` has to meet every
installed body's floor; the image ships 3.14. The short suite's body helpers
(`internal/providertest/bodyunit_test.go`) run a body that declares a floor
under an installed Python that meets it, which `uv python find` picks, and
any other body under `python3`. Where no such Python is installed they skip
and name the floor (`uv python install '>=3.11'` adds one); under
`SUBSTRATE_TEST_REQUIRE_SANDBOX`, which `ci:go` sets, they fail instead.

**The short suite** is everything that needs no database: the API's tests of
the handler alone (on a stub, [below](#the-api-on-the-real-engine)), the
CLI's commands, the vocabulary, the sandbox, the runner's protocol. It is
fast enough to run on every save.

**The database suites** are the engine, the API's tests of engine behavior
(`internal/api/*_db_test.go`), the catalog, the provider suites
(`internal/providertest`, `internal/providere2e`) and the whole-server
harness (`internal/testenv`). They are the ones that hold the real
contracts, because the changelog, the fold and admission are only themselves
against Postgres. `cmd/substratectl` has none: commit 2a4112ac removed its
one database test because `internal/engine/migrate_db_test.go` holds the same
assertion (`ErrDatabaseNewer`).

## The database suites

A file named `*_db_test.go` wants a database. It gets one of two ways, and does
not care which:

- **A container of its own.** `internal/testdb` starts a pgvector container and
  hands out one DSN per test binary. This is what happens on a laptop, and it
  needs nothing but Docker.
- **A server you point it at.** Set `SUBSTRATE_TEST_DATABASE_URL` and `testdb`
  uses that instead. This is how CI runs, against the one Postgres each
  database job starts (`.mise/cipostgres.sh`). Two requirements, both
  refused with a message rather than worked around: the URL is a
  `postgres://` URL, and its role has `CREATEDB`, because the engine suite
  copies a migrated template database per test. The template also needs the `vector` and `pgcrypto` extensions,
  and `vector` is not a trusted extension, so either the role is a superuser
  or you install both into `template1` once (connect to `template1` and
  `CREATE EXTENSION` each), after which every new database inherits them and
  `CREATEDB` is enough. The server is not changed unless
  `SUBSTRATE_TEST_DATABASE_DISPOSABLE=true` says it may be, in which case
  `testdb` turns off `fsync`, `synchronous_commit` and `full_page_writes` with
  `ALTER SYSTEM` and a reload, the way it does on its own container; that adds
  a third requirement, a role allowed to run both, and the refusal names the
  variable when it is not. Every
  database the run makes is dropped when the binary exits (`testdb.Main`), and a
  `sub_tpl_*` or `sub_test_*` database older than six hours with nothing
  connected is dropped at the next run's start, so a killed binary does not
  accumulate them.

```bash
mise run test:db                                        # a container per binary
SUBSTRATE_TEST_DATABASE_URL="$(mise run dev:dsn)" mise run test:db
```

**One database suite per machine at a time.** `test:db`, `test:db:engine`,
`test:db:rest`, `test:db:providers`, `test:llm`, the database half of
`test:coverage`, and the `ci:db:*` and `ci:drill` tasks run under
`.mise/dblock.sh`, which takes
a machine-wide `flock` slot before the suite starts and holds it until the
suite's last process exits, whatever signal ends it. A second run on the same
machine prints `dblock: waiting for a database test slot` with the holder's
directory and command, and starts when the slot frees.
`SUBSTRATE_TEST_DB_SLOTS=2` allows two at once; `SUBSTRATE_TEST_DB_LOCK_DIR`
moves the lock files (default `/tmp/substrate-testdb`). CI (`CI=true`) and a
machine without `flock(1)` run unlocked, the latter with a note.

**A killed run leaves nothing behind.** Ryuk removes a session's containers
when the test process goes away, but a killed run can still leave some: its
ryuk exits while container creates are in flight, and those land in `Created`
with nothing to reap them. So every container `testdb.Postgres` starts carries
`substrate.test=1` and its host and owner pid as labels. The first container a
process starts is preceded by a sweep that removes this host's labeled
containers whose owner pid is gone (`testdb.SweepOrphans`), `dblock.sh` runs
the same sweep after each suite, and `mise run test:clean` runs it by hand. A
container whose owner is alive belongs to another run and is never touched.

`internal/testenv` layers a whole substrate on top of that: a real engine, a
real HTTP listener and a real token, which is what the end-to-end cases drive.
It also holds the release acceptance drill, `TestReleaseAcceptanceDrill`
(`acceptance_db_test.go`): one repository holding every state a restore has
to bring back (changed kinds, a cleared label, an attachment, sealed values,
conflicting mapping offers, a merge and a split, a purge, settled, pending and
parked deliveries, a parked webhook, a paged drain parked mid-cursor), stopped
so its last pass leaves the archive at its head, the archive copied and
restored into an empty schema under the credential key it was written under,
then compared record by record and resumed. Its later stages kill the import
at batch boundaries, restore a second repository under its own key and,
listed in `SUBSTRATE_IMPORT_WITHOUT_SECRETS`, under another key without its
secrets, refuse a manifest above the binary's changelog dialect, and resume a
saved change cursor against the replaced history. It runs with the rest of
`test:db` and takes about ten seconds.

```bash
go test -count=1 -run TestReleaseAcceptanceDrill -v ./internal/testenv/
```

The drill writes its history with the current code, so it proves the current
code reads itself. `TestKeptDirectories` (`kept_db_test.go`) holds the rest:
it imports every directory a release's own server wrote
(`testdata/kept/<tag>`, made by `mise run release:keep <tag>`) under the
current code and compares every record, every tombstone and every trigger's
state with what that release served, admitting only what the boot wrote after
the release's head ([kept directories](stored-format.md#kept-directories)).
It runs in the `db rest` job and takes a few seconds.

**Run the engine suite on its own when you are working in it.** `go test ./...`
across the whole tree starves the container, and the cases then fail with
`connection refused`, which reads like a code failure and is not one. That is
why `test:db` passes `-p 1`, one test binary at a time: each binary provisions
its database once, including `CREATE EXTENSION`, which Postgres will not do
concurrently. A `*_db_test.go` failure that looks arbitrary usually is, so
confirm it alone before believing it:

```bash
mise run test:db:engine                # the answer you can trust
go test ./internal/engine/ -run TestFold -v
```

The engine package has about 1,230 top-level tests (2026-10-13, counted by
`cat internal/engine/*_test.go | grep -cE '^func Test[A-Z_]'`). Its last
measured wall time is 106 s on a 16 core machine, best of three runs on
2026-09-10, when it had 766; it has grown since, so time a run of your own
with `mise run test:timing` (below) before planning around a number. A CI
shard's log prints how many of the package's tests it ran.

`test:db:engine` is the engine package with `test:db`'s flags, and it is also
the task CI shards: with `SHARD` and `SHARDS` in the environment it runs one
slice of the package (`SHARD=3 SHARDS=16 mise run test:db:engine`), which is
how a red shard is reproduced by number. `test:db:rest` is every database
package but the engine and the provider suite (`internal/providere2e`, which
`test:db:providers` runs on a job of its own); `internal/api` and
`internal/providertest` are among them. The cut is described under
[What CI runs](#what-ci-runs).

### The API on the real engine

`internal/api` has two halves
([0263](decisions/0263-the-apis-tests-of-engine-behavior-run-on-the-real-engine-and-its-stand-in-is-deleted.md)),
and a test belongs to one by what its assertion depends on.

- **Engine behavior** goes in a `*_db_test.go` file, on `newDBEnv`
  (`internal/api/engine_db_test.go`): what a write stores or refuses, a
  guard, validation, paging, the changelog, watch, search, what a token
  reaches. These files are the only ones in `internal/api` the depguard rule
  lets import the engine.
- **The handler alone** stays in an ordinary `_test.go` file, on
  `newStubEnv` (`internal/api/stub_test.go`): routing, decoding, headers,
  the envelope for a given sentinel, the feature table, the auth middleware.
  The stub accepts one bearer and answers who its repository is; any other
  method is a nil interface that panics, which the recovery middleware
  answers 500; in an agent stream's handler (a chat, a thread's events) the
  panic ends the test binary instead (`fatal error: unknown caller pc`). A
  test that needs a method writes it on a small type of its own, a test whose
  handler opens a stream writes every method the stream calls (`WatchSignal`
  among them), and a 400 from the decoder also proves the dataset was not
  reached.

`newDBEnv` opens the engine on a copy of a migrated template database (the
same `testdb.Template` the engine fixture uses), creates one repository named
after the test, mints a full-access token and serves the handler on it. The
unit, record and provider seeds are off, and `withSamples` imports the sample
packages a test names. A case costs about half a second, so the files run
their tests with `t.Parallel()`. `env.wrap` decorates the dataset a request
reaches: it is the seam for a fault the engine cannot be made to produce,
and the type a test installs there says which fault it is.

On macOS the database half runs with Docker, as the engine suite does,
except a test that runs a function body: the sandbox cannot confine a body's
connects there, and `TestMain` confines every body to loopback, so the body
is refused and the test fails. Run those in Linux.

### The engine fixture, and where the time goes

Almost every engine test opens its own service, creates a repository and
imports the sample vocabulary. Five things the harness does keep that cost
down, and this page is the one place that explains them (the code comments
point here).

**A migrated template database, copied per test.** `engine.Open` runs once
per binary on a template (`migratedTemplate` in
`internal/engine/export_test.go`, a `testdb.Template`) with no repository, so
the template holds the recorded migrations, the roles' grants and the
shipped indexes and nothing else; `engine.MigratedDSN(t)` hands each test a
`CREATE DATABASE ... TEMPLATE` copy. `engine.Open` still runs every boot step
on the copy and skips only the DDL. A copy beside an empty data root is
exactly a fresh install: nothing on either side. The migration runner's
advisory lock is keyed on `current_schema()`, like the engine's other three
(no effect on a deployment, which is one schema per database), so tests
migrating in parallel do not queue behind each other; that is what the
packages still on `testdb.NewSchema` (catalog, providere2e, testenv) get.
The from-empty migration runs three times per engine binary: the template
build, `TestRepositoryProvisioningAndProjections` and
`TestAssertPoolPrincipalRejectsSuperuser`.

**One opener per binary.** `engine.OpenForTest(t, ctx, dsn, opts...)` is
`engine.Open` with the shipped seed tree (`engine.SeedKindsDir`), the
binary's credential key, the test's TOTP clock, and the provider seed off
(`WithLLMProviderSeed(false)`);
every open in the engine's
own binary goes through it, and a caller's options win where they name the
same thing. It lives in `export_test.go`, so a package across the line cannot
call it: `internal/providertest` keeps its own opener and its own template
(`harness_test.go`) over the exported `engine.Open`. The clock
(`engine.ClockOf(t)`, keyed on the full test name and forgotten when the
test ends) is what `waitStep` advances by one `engine.TOTPPeriod` instead of
sleeping through a real 30 second window.

**The container, and how it is reached.** The pgvector container `testdb`
starts runs with `fsync=off`, `synchronous_commit=off` and
`full_page_writes=off` on its command line: it dies with the binary, and
`DROP DATABASE` forces a checkpoint that fsync makes slow. `testdb` connects
to the container's own IP where the host can route to it, else the published
port, because the published port is docker-proxy, one process relaying every
connection that every test then queues in. Each test drops its copy in its
cleanup and `testdb.Main` drops what is left after `m.Run`. CI's Postgres
keeps its data directory on a tmpfs (`--tmpfs` in `.mise/cipostgres.sh`)
and runs the image's stock settings, so the jobs set
`SUBSTRATE_TEST_DATABASE_DISPOSABLE=true` and `testdb` applies the same three
settings through `ALTER SYSTEM`. The one test that starts a container of its
own (`TestOpenFailsClosedWithoutSafeRoles`) passes `testdb.DurabilityOff()`,
and the shared dev container `mise run dev` starts carries the flags on its
command line (a container created without them keeps the image's defaults
until `dev:wipe:all` recreates it).

**The data roots on tmpfs.** Every blob upload, spooled webhook request and
archive object is fsynced, and sixteen repositories fsyncing one ext4
journal serialize on it.
`testdb.Main` puts `TMPDIR`, and with it every `t.TempDir()`, under
`/dev/shm` when that is a tmpfs with at least 512 MB free, and says so once
on stderr. A container's 64 MB `/dev/shm` falls back to the default;
`TMPDIR=/tmp` opts out.

**One sample package in the fixture.** Every fixture that imports sample
vocabulary imports `tasks`, whose `requires:` pull `people` and `scheduling`:
three packages, and every kind the suite reads except the messaging and
calendar ones. Each package is a separate `ApplyVocabularyDocuments` and so a
separate registry build, narrowing classification, declaration projection and
index pass, which is why a fixture names what it needs rather than importing
the shipped five. `newDataset` is the external half's default and
`openInternalDataset` the internal half's; `newVocabularyDataset(t, names...)`
imports exactly the packages a test names, and the tests that read a messaging
or calendar kind name theirs. Both halves' `importVocabulary`
refuses an empty name list, because `enginetest.ImportVocabulary` reads that
as all five and a caller who wants all five says `enginetest.Vocabulary...`.
On 2026-09-10 this was worth 11 s of the suite's wall clock, 117 s to 106 s.

To see what a run spent, capture it as JSON once and read it:

```bash
go test -count=1 -p 1 -skip '^TestLive' -json ./internal/engine/... > timing.json
mise run test:timing -- timing.json     # per-package wall, then the 30 slowest tests
```

### Testing the boot upgrade

A test for boot-upgrade behavior (`upgrade_guard_db_test.go`, whose harness
patches a copy of the shipped tree and opens the same database twice) must bump
the version of the DECLARATION it patches, not only its package's: a kind that
pins a `data.version` of its own keeps whatever it stands at when the package
moves, so the upgrade under test never runs and the case passes vacuously.
`pinVersion` is the helper for it, and `bumpPackageVersion` alone is enough only
for a declaration that pins no version. Run any new case against the un-fixed
code once; a boot-upgrade test that passes both ways is proving nothing.

## Benchmarks

```bash
mise run bench
```

The engine's pure hot paths, which every write, dispatcher look or mapped read
runs: a schedule's due occurrences for each rule the cursor is tested on, cold
(the first walk after an open) and warm; a write's row delta and refs rows; a
union property's deduplication; and the changelog line encoding. None needs a
database, and nothing gates on the numbers, which are the machine's. Run it
before and after a change to one of those paths.

### The scale harness

```bash
SUBSTRATE_SCALE_BYTES=1e9 SUBSTRATE_TEST_PG_TMPFS_SIZE=10g \
  go test -count=1 -run '^TestScaleTimings$' -timeout 150m ./internal/testenv/
```

`TestScaleTimings` (`internal/testenv/scale_db_test.go`) is the measuring
half of validation item 10 of the 1.0 plan, and it runs only when
`SUBSTRATE_SCALE_BYTES` names the bytes of history to generate.
- **What it generates:** one repository's history, through the write path: notes
  created, rewritten and now and then deleted, each following another, by
  several writers at once, with blobs beside them if
  `SUBSTRATE_SCALE_BLOB_BYTES` asks.
- **What it opens:** `SUBSTRATE_SCALE_WATCHERS` watching connections (100),
  held open over the archive pass, the export and the rebuild.
- **What it times:** an archive pass, an export, a rebuild, the conversion at
  a start (the stamp one dialect below, so the boot walks the last step over
  every line and rewrites none, and the import-progress marker set, so it
  rebuilds the fold in two replays as a conversion that rewrote lines does),
  the import of the archive into a database that holds none of it, timed to
  the restored repository's first open, the compaction pass over that
  restored repository, and, last because it rewrites the history every phase
  before it replays, a compaction of every record up to the head through the
  operator's door (`substratectl repository compact`).
- **The compaction pass:** run pass after pass until one finishes, with every
  kind keeping nothing past a record's latest state, as the door does, and
  a deletion period set and the pass's clock past it. The restored history came in
  without the write path's index, as an upgraded or restored deployment's
  does, so its first passes derive the index before they compact. It records
  each pass, how long the passes that were still deriving the index took and
  how long the ones that compacted took, the entries removed a second, and
  how long the passes take where a server runs one an hour
  (`SUBSTRATE_COMPACTION_INTERVAL`'s default), since each pass works for at
  most its budget.
- **What it records for each:** the wall time, the database's WAL and temp
  bytes, the process's peak heap, and, while the server is up (every phase but
  the conversion and the import, which run at a start), a write every 100ms
  beside it, with no timeout of its own: a repository rebuild holds the
  changelog's lock for its whole length, so the longest write beside it is
  how long every write to the repository waits for one.
- **Where the numbers go:** to the log, and to the file
  `SUBSTRATE_SCALE_REPORT` names, one JSON object a line.

It is a measurement, not a check. It fails only when an operation does, and
nothing gates on its numbers. Against the shared test container the cluster
is on tmpfs with durability off, which proves the harness and times nothing a
deployment would see, and the tmpfs must hold about four times the history
for each of its two databases. `SUBSTRATE_TEST_DATABASE_URL` points it at a
real server instead. Where the full-size run happens, and what counts as
passing, are not the harness's to say.

## The race detector

```bash
mise run test:race
```

The short suite under `-race`. The engine runs background loops and the runner
reaps process groups through `Setpgid` and `syscall.Kill`, so concurrency bugs
here are real rather than theoretical. This is the cheap gate; when you have
touched the engine's goroutines specifically, run the expensive one by hand:

```bash
go test -race ./internal/engine/...
```

## The confinement cases

`internal/sandbox` and `internal/runner` assert what a function body cannot do:
read the substrate's environment out of `/proc`, write outside its work dir,
reach another installation's scratch, open a socket its manifest did not
declare. All of it rests on Landlock and seccomp, so where the kernel offers
neither, those cases skip.

That skip is also how the promise disappears quietly: an image change, a
distribution `lsm=` change or a runner upgrade removes the confinement, every
case goes from passing to skipping, and the build stays green.
`SUBSTRATE_TEST_REQUIRE_SANDBOX=1` closes that. The guards fail instead of
skipping, and `internal/sandboxtest` counts, so a run that skipped its way to
zero cases cannot exit 0 either. Each package's `TestMain` declares how many
cases guard on the confinement, the number it passes to `sandboxtest.Run`,
and the count is held to that **exactly**: adding a case, or deleting one,
fails until the number moves with it. A
case that passes the guard and then skips on a precondition of its own (a uid
that cannot make a device node, a probe that will not build) counts as guarded
but not as asserted, and at least one case must have asserted.

```bash
SUBSTRATE_TEST_REQUIRE_SANDBOX=1 go test -count=1 -short ./internal/sandbox/... ./internal/runner/...
```

`-short` because the short suite is the only half of `ci:go` that reaches
`internal/runner`, so this is the command CI runs; neither package skips a case
under it.

`ci:go`, `ci:race` and `ci:coverage` set the variable; `mise run test` does
not, so a laptop with Landlock left out of its `lsm=` list still runs the rest
of the suite. On macOS there is no Landlock and no seccomp at all, so do not
set it there. That those three tasks still set it, and still reach the suite
through `run` rather than a `depends` entry (which mise gives an environment
of its own), is what `mise run lint:sandboxgate` holds: this gate's own
failure mode is a green build, so it gets a guard.

A `-run` or `-skip` relaxes the exact count, because a filter can only shrink
the set, but it does not lift the gate: with the variable set, a filter that
leaves no confinement case to run is a failure rather than a quiet pass.

## No body in a test reaches the internet

The `TestMain` of `internal/engine` and of `internal/providertest` calls
`runner.Shared.ConfineBodyEgress` with loopback, before any body starts. From
then on the sandbox's connect gate lets a body reach loopback and nothing
else, whatever its `permissions.network` and `SUBSTRATE_SANDBOX_EGRESS_ALLOW`
say, and it refuses the system resolver too, so a body cannot even look up a
provider's name. The gate checks `connect(2)`, so a confined body also gets
no internet socket but a TCP stream, no TCP Fast Open send and no Unix
socket: a datagram, raw, SCTP or MPTCP socket would reach an address without
connecting, and a resolver or proxy daemon on a pathname socket would carry
the traffic of a body granted no network, which has no gate. (The gate
refuses a network body's Unix connect itself.) `socketpair(2)` still works. An
outside body's proxy resolves a name from the hosts file alone. A shipped
provider's body that a regression points at its
real API (a dropped origin check, a lost `baseUrl`, an operator key that was
supposed to be refused) fails with `the sandbox's connect gate refused …:
this process confines a body's egress` instead of sending anything. A host
whose sandbox cannot filter a body's connects (`SUBSTRATE_SANDBOX=off`, macOS,
no seccomp, no connect gate) refuses to start the body, so these suites fail
there rather than run unconfined. The provider tests that hand a body a key
also call `runner.Shared.BodyEgressConfined` first, and the Python helper
suites (`TestBodyHelpers*`) run their interpreter with no internet socket at
all. A dependency resolve through `uv` is not a body and keeps its own policy.

This confinement assumes the bodies under test are not hostile: it stops an
honest regression from reaching the internet, not a body written to defeat
it. Keeping a production body off the deployment's network is the sandbox's
job, and gaps there are fixed in the sandbox, not in this test setting.

## Coverage

```bash
mise run test:coverage     # both halves, then the total
go tool cover -html=coverage.out
```

There is **no threshold and no badge**, deliberately. A number that fails a
build teaches people to write tests that move the number. What the profile is
for is the opposite question: which paths does nothing exercise at all. Both
halves run with `-coverpkg=github.com/geoah/substrate/...`, so a statement
counts whichever package's tests ran it (`internal/api`'s tests drive most
of `internal/window`, `internal/providertest` drives the engine from outside).
The total is over every package in the module, a package with no tests at
0%. The two halves' profiles are merged by `.mise/covermerge.sh`, which adds
up each block's count across the test binaries that report it, the sum `go
tool cover` would make of the concatenated files, in a fiftieth of the size.

CI keeps `coverage.out` as an artifact of every run that tests Go, a pull
request's included (the `coverage` job), so a reviewer can answer "is that
new branch covered" without running anything. CI does not run the suite a
second time for it. Every Go test job runs its suite instrumented, because
its task sets `SUBSTRATE_TEST_COVERPROFILE` (which `test:short`,
`.mise/dbshard.sh` and the `ci:db:rest` and `ci:drill` lines read), and
uploads its part, and the `coverage` job merges the parts with the same
script (`ci:coverage:merge`). Instrumenting is close to free here: the
engine package took 1194 s instrumented in one run on `main` on 2026-11-08,
and its sixteen plain shards of the same commit summed to 1273 s. The
second run it replaced was what made the job 26 minutes long.

## The console

```bash
mise run console:test      # vitest
mise run ci:console        # typecheck, lint, format, test, build
mise run console:render http://127.0.0.1:8080   # the served console, in headless Chrome
```

Vitest with jsdom, beside the code it covers: most modules in
`src/lib/api/` have a `.test.ts` next to them, and the pages have component
tests. The new-record sheet's sweep over every shipped kind is the slowest
of them, so it is cut across four files (`create-sheet.kinds-1.test.tsx` to
`-4`) that vitest runs side by side, and on CI vitest runs one worker per
core rather than leaving one idle. Every run is in Europe/Athens (`TZ` in
`vite.config.ts`), a zone whose clocks change, so a local-time test means the
same on every machine and can cross an offset change; a suite that needs
another zone sets it for its own file with `vi.stubEnv("TZ", …)`
(`src/lib/observations-time.santiago.test.ts`).

**The render check** (`web/console/scripts/render-smoke.mjs`) opens the
console a running substrate serves in headless Chrome. jsdom cannot stand in
for it: #846 bumped `nuqs`, every page rendered blank, and every check passed
until #864. It visits `/` (expecting the redirect to `/login`), `/login`,
`/register` (it registers a new repository through the form), then `/data`
and `/history`, where it waits for the collections table or the change rows,
or their empty states, and the observations pages and the timeline, empty.
Last, it installs the health catalogue, writes six hours of heart rate,
heart rate variability and steps, and opens the timeline on those three
metrics, which must draw two charts: heart rate with HRV on two axes, then
steps. It prints one line per route. A route fails on an uncaught page
error, a console error, a same-origin response of 400 or more, a request lost to
`net::ERR_NETWORK_CHANGED` that no retry answered, or its heading or content
not appearing within 20 seconds. The one 4xx it accepts is the 404 a fresh
repository gives for
`GET /api/v1/substrate.reamde.dev/core/consolepreference/navigation`.
It does not see an error in a route it does not visit, in an interaction
other than the register form, or in a page that needs records the user
wrote other than those measurements.

The image job runs it at the end of `.mise/imagesmoke.sh`, against the image
it booted. `mise run console:render <url>` runs it against any substrate
whose door reads no invite code and no second factor, such as `mise run dev`,
and leaves a repository behind on each run. `console:render`, `ci:image` and
`image:smoke` depend on `console:browser`, which finds the installed Google
Chrome; `CONSOLE_RENDER_BROWSER=chromium` skips Chrome.

Where there is no Chrome, `console:browser` downloads Playwright's Chrome
Headless Shell into `~/.cache/ms-playwright` on its first run: about 126 MB,
plus 2.3 MB of ffmpeg, and about 280 MB on disk. It installs no system
libraries. A Linux machine that lacks the ones the shell links fails at
launch, and `pnpm -C web/console exec playwright-core install-deps chromium`
installs them through apt-get, asking for sudo.

### The wire drift guard

`web/console/src/lib/api/types.ts` is written **by hand** to mirror the Go
structs in `internal/substrate`. Nothing generates it, so the two halves can
disagree silently: without a guard, a renamed Go field stays invisible until
something breaks in a browser.

`wire.golden.json` is the contract they meet at. The Go test
`internal/substrate/wire_test.go` reflects over the structs and writes, per
shape, the field names they serialize and whether each is required: `true` for
a field the server always writes (`null` included), `false` for one tagged
`omitempty` or `omitzero`, which a reader meets absent. The vitest beside the
golden asserts the TypeScript carries exactly those keys with exactly that
optionality, using `Shape<T>` maps that `tsc` refuses to compile if they are
missing a key, carry a spare one, or mark a `?` key `true`. The same vitest
reads every module under `web/console/src/lib/api/` and refuses an exported
interface that is in neither the golden nor its list of client-only shapes,
each with a reason, so a new mirror is pinned or explained wherever it lives.

A response an API handler builds as a bare `map[string]any` cannot be pinned:
a handler names its reply as a struct in `internal/substrate` first
(`TriggerRan`, `BundlePurged`, `WebhookAccepted`) and adds it to `wireTypes`.

So a Go field that moves fails the Go test first:

```bash
go test ./internal/substrate/ -run TestWireGolden -update   # accept the new shape
```

and then fails the console's test until `types.ts` and its key map agree with
it. Adding a shape to `wireTypes` in that Go test is a deliberate act: it
commits the console to tracking it.

## The live tests

Almost every suite here is hermetic: the agent loop is driven by an in-process
fake that speaks the OpenAI wire, and the engine's database cases run against a
throwaway Postgres container. Two things a fake cannot prove — that the wire
adapters still match what the providers actually accept, and that a whole agent
chain works end to end against them — are what the **live** suite is for.

It buys real completions with real keys, so it runs only when those keys are in
the environment and **skips** otherwise. `mise run test` and the pull request
checks never need one; the weekly `llm live` job ([in CI](#in-ci)) holds its
own.

### What it covers

**The adapters** (`internal/llm/live_test.go`), once per wire, against
OpenAI's own endpoint and Anthropic's unless [an override](#the-endpoints)
points a wire elsewhere:

- a one-shot completion: content back, and a usage tally the loop's cost
  accounting depends on;
- a tool-call round trip: the model asks for a tool with parseable arguments,
  the answer goes back as a tool turn, and the second completion carries the
  result and no further calls;
- streaming: the deltas, concatenated, are exactly the settled content;
- and on the Anthropic wire, two consecutive user turns — the role-alternation
  fold, which a replayed thread history hits and which fails as a 400 forever
  if it ever regresses.

**The chain** (`internal/engine/agents_live_db_test.go`), one case through the
real engine with no fakes anywhere: two `llm/provider` records (one per wire), a
deterministic function tool, an OpenAI-backed sub-agent, and an
Anthropic-backed root agent that calls the tool, delegates to the sub-agent and
settles. What it asserts is durable state — the thread rows and their token and
cost tallies, the child's `parent` reference, the tool result in the transcript, the
roll-up onto the root — never the model's prose, which is nobody's to promise.

**The coach personas** (`internal/engine/coachpersona_live_db_test.go`), one
case on the Anthropic wire: the coach Substrate Workouts ships answers six
messages, some of them hostile, and must leave the routine and the memories as
the case says. It asserts records too, never prose.

### Running it

```bash
mise run test:llm     # both halves; without keys, everything skips and it exits 0
```

The engine half also wants a database, like every other `*_db_test.go`: Docker
for the pgvector container, or `SUBSTRATE_TEST_DATABASE_URL` pointing at one.
Without keys the skip happens first, so no container is started.

### Comparing how Moss handles corrections

Run the fictional music search on its own with
`SUBSTRATE_TEST_MOSS_CORRECTION=1 go test -count=1 -v -run '^TestLiveMossCorrection$' ./internal/engine`.
This opts into up to six paid completions. Beam uses `REFLECTION_BASE_URL`
and `REFLECTION_API_KEY` at low and high reasoning effort. Claude Opus
uses `ANTHROPIC_API_KEY` at low effort. A missing provider skips its cases.

Each model gets the same two checkpoints with the shipped Moss system
prompt. Read the first reply for whether it clears up the ambiguous “no”
without blaming the person. In the second, look for a question that narrows
the search and check that the answer respects both exclusions. The test
flags a further search or an empty reply. It never runs a requested tool.
`TestMossCorrectionFixture` exercises the setup offline and reports the
system and tool sizes for a fresh chat.

### Keys

`mise` reads a **gitignored** `.mise.local.toml` beside `.mise.toml` — or in
any parent directory of your checkout, which is the tidier place if you keep
several worktrees:

```toml
[env]
OPENAI_API_KEY = "..."
ANTHROPIC_API_KEY = "..."
```

That file is in `.gitignore` and stays there. **Key material never goes into a
committed file** — not a test fixture, not a doc, not a default. Nothing in the
suite prints a key, and nothing should start.

Each case names the variable it wanted when it skips, so a partial setup is
legible: with only `OPENAI_API_KEY` the OpenAI adapter cases run, the Anthropic
ones skip, and the chain — which needs both — skips too.

### Cost, and the models

The suite is deliberately cheap: small prompts, `maxTokens` capped at 256 in
the adapter cases and the chain (2,048 in the one case with thinking on), and
the smallest tool-calling model on each wire — `gpt-4.1-mini` and
`claude-haiku-4-5`. The adapter cases and the chain cost about a cent, most of
it the one case that proves a prompt cache hit, whose prefix has to pass the
model's minimum cacheable length. The coach personas cost more, because every
turn carries the shipped coach's prompt of some 5,000 tokens: a few cents, by
estimate. The ceilings below bound requests and tokens and not a price, which
is the model's. It is real money, so it is not something to loop.

Either default can be re-pointed without touching the code, which is also how a
key that lacks one of those models is made green:

```bash
SUBSTRATE_TEST_OPENAI_MODEL=gpt-4.1-nano mise run test:llm
SUBSTRATE_TEST_ANTHROPIC_MODEL=claude-3-5-haiku-latest mise run test:llm
```

Both halves honor the same two variables. The one case that needs adaptive
thinking, the replayed tool exchange with thinking on, asks
`claude-haiku-5-5`, re-pointed by `SUBSTRATE_TEST_ANTHROPIC_THINKING_MODEL`,
and runs only against Anthropic's own endpoint. So does the case of a card
that a tool result loads, because the adapter sends a card that way nowhere
else.

### The endpoints

Each wire's endpoint can be re-pointed the same way, at a gateway that speaks
that wire:

| Variable | Default |
| -------- | ------- |
| `SUBSTRATE_TEST_OPENAI_BASE_URL` | `https://api.openai.com/v1` |
| `SUBSTRATE_TEST_ANTHROPIC_BASE_URL` | empty: the Anthropic wire's own endpoint |

Both halves honor these too: the chain and the coach personas write them into
the `baseURL` of the `llm/provider` records they create. A gateway names models its own way,
so its model slugs go in the two model variables above. CI runs through
OpenRouter ([in CI](#in-ci)); to run a pass the same way, set both keys to one
OpenRouter key and copy the four variables from the run step in
`.github/workflows/llm-live.yml`.

### The spend ceilings

`maxTokens` caps one answer and cannot cap a pass: a case that loops, a retry
added to an adapter or a wire added to the table multiplies requests that each
stay small. So each test binary holds its live cases to a request ceiling and
a token ceiling, prompt and completion together, kept by a ledger in
`internal/llm/livespend`:

| Half | Requests | Tokens | What holds the request ceiling |
| ---- | -------: | -----: | ------------------------------ |
| adapter cases (`internal/llm`) | 36 | 40,000 | a meter around every client refuses the request past the ceiling before it is sent |
| agent chain (`internal/engine`) | 14 | 20,000 | a meter around every client the agent loop builds, sub-agents included, refuses the request past the ceiling before it is sent; the agents' own `maxTurns` and `maxToolCalls` budgets sit under it |
| coach personas (`internal/engine`) | 48 | 400,000 | the chain's meter, with a ledger of its own |

A run of `test:llm` therefore makes at most 98 completion requests, and six
more where [the Moss comparison](#comparing-how-moss-handles-corrections) is
switched on, under a ledger of its own. The
ceiling counts completions, not HTTP attempts: the anthropic adapter
(`internal/llm/anthropic.go`) retries an attempt that failed on a connection
error or a 408, 409, 429 or 5xx status up to twice inside one completion, and
the ledger does not see those retries. Tokens are known only
once an answer reports its usage, so the request that crosses the token
ceiling is paid for; every meter refuses each request after it, and in the
adapter cases and the chain `maxTokens` keeps that request's answer to 256
tokens, or 2,048 with thinking on.
Crossing a ceiling fails the run even when every case passed. The
adapter cases make about two dozen requests: the cache case's two calls each
carry a prefix of some 6,000 tokens, and the replay cases send an earlier
run's exchange again, so a pass books under 30,000. Raising a ceiling is a deliberate edit to `live_test.go`,
`agents_live_db_test.go` or `coachpersona_live_db_test.go`. Each binary prints its spend at the end of the run,
one row per provider.

### In CI

The `llm live` workflow (`.github/workflows/llm-live.yml`) runs
`mise run ci:llm` on `main` every Monday at 06:43 UTC and on
`workflow_dispatch`. It never runs on a pull request, and a dispatch from
another branch or a run in a fork is skipped. It is not a merge check: a pull
request must not reach the keys, and a provider outage must not block a merge
its diff did not cause.

`ci:llm` is `test:llm` with both keys required, so a missing secret fails the
job instead of skipping every case and passing. It appends each binary's
spend table to the run summary. A failed run comments on one tracking issue,
titled ``Weekly `llm live` job fails: `mise run test:llm` is red on main``: the
first failure opens it, a later one reopens it if it was closed, and the next
passing run closes it (`.mise/llmliveissue.sh`).

The job runs through [OpenRouter](https://openrouter.ai), which speaks both
wires. Its one key is the Actions secret `OPENROUTER_API_KEY` in the
`llm-live` environment, whose deployment branch rule admits `main` alone. The
run step maps that key onto both `OPENAI_API_KEY` and `ANTHROPIC_API_KEY`,
and points the OpenAI wire at `https://openrouter.ai/api/v1` with the model
`openai/gpt-4.1-mini` and the Anthropic wire at `https://openrouter.ai/api`
with `anthropic/claude-haiku-4.5`. The weekly job therefore tests the adapters
against OpenRouter's implementation of each wire, not against OpenAI's or
Anthropic's own endpoint.

The key is a CI-only key, used for nothing else, and the owner sets a spend
cap on it at OpenRouter. That cap still holds if the ceilings above have a
bug. The environment has no required reviewers, because a reviewer rule would
hold every scheduled run until somebody approved it.

### Why it stays out of the default suites

Every live case is named `TestLive…`, and that one name is used twice:
`test:llm` selects the set with `-run '^TestLive'`, and `test:db` excludes it with
`-skip '^TestLive'`. On top of that every live case skips under `-short`, which
is what `test:short` runs.

So `mise run test` spends nothing even on a machine whose environment is full
of keys — the live suite runs when you ask for it by name, and never as a side
effect of running the tests.

### Its fixtures run on every run

Every live case's fixture, everything up to its first completion, runs in
the default suites, so a fixture that rots fails on the pull request that
rots it and not in the weekly job. None of these reads a key or buys a
completion:

- `TestEveryLiveCaseReachesItsFirstCall` (`internal/llm`) runs every adapter
  case up to its first completion, through the wire's real client, to a local
  endpoint that refuses it. It fails on a `TestLive…` case it does not list.
- `TestTheCoachPersonasSeedAndReachTheirFirstCall` and
  `TestTheLiveAgentChainInstallsAndReachesItsFirstCall` (`internal/engine`)
  seed the coach personas and install the chain as their live cases do, then
  make the first call against the same kind of endpoint.
  `TestEveryLiveCaseNamesTheTestOfItsFixture` holds the engine's live cases to
  a table that names each one's fixture test, and fails on a `TestLive…` case
  the table does not name.

## The end-to-end suite

`mise run test:e2e` drives the dev substrate over HTTP exactly as a client
would: it rebuilds and restarts the server so the binary is this tree's,
registers a fresh throwaway user through the real registration flow, and
walks the implemented cases in
[internal/e2e/CASES.md](../internal/e2e/CASES.md). Two things distinguish it
from every other suite:

- **It leaves its data.** The user and repository the run builds stay in
  place, so a human can sign into the console (the report has the
  credentials) or point `substratectl` at the server and review what the
  suite actually did. `mise run dev:wipe` is the cleanup; each run registers
  a new repository name, so runs never collide.
- **It writes a report.** Every run writes `.dev/e2e/report-<repository>.md`:
  each case, what it tests, every step it took with the answering status, the
  result, and an appendix showing the repository as it was left, changelog
  included.

The test itself (`internal/e2e`) skips wherever `SUBSTRATE_E2E_SERVER` is
unset, so `mise run test` and CI never touch it, the same shape as the live
suite's key gate.

The suite reads its whole environment from those variables, so it runs against
any substrate, not only the dev one: `SUBSTRATE_E2E_SERVER` is the base URL,
`SUBSTRATE_E2E_INVITE` the invite code (default `let-me-in`),
`SUBSTRATE_E2E_DSN` and `SUBSTRATE_E2E_CTL` the operator hat
([two hats](substratectl.md#two-hats)) the `dsn` cases need, `SUBSTRATE_E2E_CREDENTIAL_KEY` the key those commands read,
`SUBSTRATE_E2E_STOP` and `SUBSTRATE_E2E_START` the shell commands that stop and
start the server (the task passes `.mise/dev.sh stop` and `.mise/dev.sh up`),
which the two cases that restart it run, and
`SUBSTRATE_E2E_REPORT_DIR` where the report lands. Point them at a throwaway
server of your own when the shared dev stack is somebody else's; the server
then needs what the task gives the dev one, which CASES.md lists under its
preconditions.

`SUBSTRATE_INSECURE_DISABLE_TOTP=false mise run test:e2e` runs the same suite
against the enforced door, which is the only door the two cases that prove a
live TOTP code run on.

`SUBSTRATE_E2E_TIMEOUT` bounds one exchange and defaults to 30s. Raise it on
a loaded machine: a write this client abandons can wedge the repository
([issue 516](https://github.com/geoah/substrate/issues/516)), and every case
after it then fails for a reason that is not the code's.

A case a unit suite already pins is not in the list: `internal/api` against
its fake, `internal/engine` against a real Postgres, and
`internal/testenv`'s conformance table over a real socket hold those, and
CASES.md holds what only a live server shows. The one overlap is ERR-04, which
asks the shipped binary for every published error code the conformance table
asks the in-process engine for.

## What CI runs

Every job is one `mise run ci:<job>`, defined once in `.mise.toml` so the
pipeline is reproducible on a laptop. Each job behind a required check has a
budget of about a minute on the runner, and several are over it; the rest
run on the same pull request and on `main` and do not block a merge. No
job builds, tests or formats the apps: their checks are a laptop's
([apps/README.md](../apps/README.md)). The
Median column is the median job time over the 29 pull request runs of
2026-10-10 to 2026-10-12 that ran the Go suite; a row without one was
cut or added since; `gh run view <id> --json createdAt,jobs`
measures a run. `go gate` went green a median 179 s after the push in those
runs.

| Job | Task | Is | Required | Median |
| --- | ---- | -- | -------- | -----: |
| conventional commits | `commits:check` (in `pr.yml`) | the PR title and every commit subject are conventional commits, a break carries a `BREAKING CHANGE:` footer with its steps, and a release pull request touches only the changelog ([releasing](releasing.md)) | yes | |
| lint | `ci:lint` | every linter and formatter check but Go's, the release config, and the five diff guards: the `kinds/` and `samples/` version bump and new kind names (`kinds:check`), the write-once files (`frozen:check`), a discovery feature's revision against the base branch's (`features:check`), the vocabulary dialect against the base branch's (`dialect:check`), and a decision number another live branch took first (`decisions:check`) | yes | 27 s |
| lint go | `ci:lint:go` | `lint:go` (the golangci-lint config check, `go mod tidy -diff` and `go mod verify`, no test infrastructure linked into a binary, then golangci-lint) and the Go formatting check | yes | 43 s |
| console | `ci:console` | typecheck, lint, format, build | yes | 52 s |
| console test | `ci:console:test` | the console's vitest suite | yes | 133 s |
| go test | `ci:go` | the short suite, no database | through `go gate` | 54 s |
| engine 1/16 to 16/16 | `ci:engine` | one shard of the engine package each (`test:db:engine` with `SHARD` and `SHARDS`) | through `go gate` | 76 s |
| db api 1/3 to 3/3 | `ci:db:api` | one shard of `internal/api` each: its tests of engine behavior, and their slice of the handler's | through `go gate` | |
| db catalog 1/2, 2/2 | `ci:db:catalog` | one shard of `internal/catalog` each | through `go gate` | 72 s, 75 s |
| db providertest 1/3 to 3/3 | `ci:db:providertest` | one shard of `internal/providertest` each | through `go gate` | |
| db rest | `ci:db:rest` | `internal/testenv` without the acceptance drill, and `cmd/substrated`, whose loops one test runs over a real engine | through `go gate` | |
| go gate | (in the workflow) | red unless `go test`, every shard and every `db` job succeeded | yes | 3 s |
| acceptance drill | `ci:drill` | `TestReleaseAcceptanceDrill`: seven stages that read each other's outputs, so it cannot be cut | no | 50 s |
| providers e2e | `ci:providers` | the provider suite (`test:db:providers`): `internal/providere2e` syncs seven provider closures against a `substrated` it starts, over recorded upstreams; a failed run keeps `.dev/providere2e/`, the server's log included, as the `providere2e-logs` artifact | no | 260 s |
| race | `ci:race` | the short suite under `-race` | no | 145 s |
| cross compile | `ci:cross` | build and vet for linux and darwin, amd64 and arm64, and golangci-lint for darwin | no | 82 s |
| image builds | `ci:image` | the image builds from a clean tree, boots, and renders the console in headless Chrome | no | 115 s |
| changes | `ci:changes` | answers `go=true` or `go=false` for the non-required Go suites | no | 9 s |
| coverage | `ci:coverage:merge` | merges the profile every Go test job wrote into `coverage.out`, kept as an artifact; runs no test | no | |

CodeQL runs beside them in its own workflow, on a schedule as well as on
changes, because its queries change even when the code does not. So does
`audit` (`ci:audit`: govulncheck, pnpm audit and pip-audit over the function
bodies' PEP 723 dependencies), in `audit.yml`, for the
same reason: an advisory published today turns a commit red that was green
yesterday. It is not part of `ci`, because `latest.yml`, `release-please.yml`
and `release.yml` wait for a successful `ci` run on `main`, and an advisory
with no patched version yet would hold back the `latest` image and every
release. `audit image` (`ci:audit:image`) is the second job there: it builds
the image and runs grype over it, failing on a high or critical advisory
that has a fixed version. It runs on a push to `main` and weekly, never on a
pull request, because it builds the whole image.

The `llm live` workflow runs `ci:llm`, the live suite through OpenRouter,
weekly on `main` and on dispatch, never on a pull request, and
`mise run ci` leaves it out; [the live tests](#in-ci) describe it.

### The database suite, cut for the runner

The engine package is too long for one 4 vCPU runner, so CI runs it as
sixteen matrix jobs, `internal/api` and `internal/providertest` as three
each and `internal/catalog` as two.
`.mise/dbshard.sh` reads a package's top-level test names from its
`_test.go` files, sorts them and gives shard `k` every `n`th name starting
from the `k`th, as one `-run` regex anchored at both ends. Every test lands in
exactly one shard by construction, a new test lands in one without anybody
editing a list, and the same tree cuts the same way on every machine, so
`SHARD=3 SHARDS=16 mise run test:db:engine` reruns exactly what shard 3 ran.
The names come from the source rather than `go test -list` because listing
links the test binary, which was a fifth of a shard. The engine's shard count
is written once, as the `shard:` matrix in `.github/workflows/ci.yml`; the job
name and `SHARDS` both read `strategy.job-total`.

Each job installs only the tools it names in mise-action's `install_args`,
and `MISE_TASK_RUN_AUTO_INSTALL=false` stops `mise run` installing the rest,
so a task that needs a tool its job did not name fails and the fix is to name
it.

A job that restores mise from the cache downloads nothing to verify it: since
mise-action 5.2.4 the release's signed checksums are kept in the cache beside
the binary and checked again on every restore. Before, every job fetched them
from GitHub, and a blip there (curl's exit 22, five quick retries) failed jobs
that had restored everything they needed. Caches saved by an older action hold
no checksums and are only saved again on a miss, so `cache_key_prefix` moved to
`mise-v2` with the upgrade; bump it again whenever a cache's contents must be
replaced rather than reused.

Each Go job's first step is `.mise/changescheck.sh`, the path gate. On a pull
request the checkout is the PR's merge commit, and the gate diffs the tree
against its first parent, the base branch's tip, which the job's two-commit
checkout (`fetch-depth: 2`) already holds. The gate takes that path only when
`HEAD` is `GITHUB_SHA`, the merge commit GitHub built. Any other checkout, or
a merge commit whose parents were not fetched, diffs against the merge base
with the base branch, fetching the history first. It answers
`go=false` only when every changed file matches a pattern nothing a Go test
reads: `docs/`, `web/console/` (except `wire.golden.json` and
`record-schema.ts`, which Go tests read), `.github/` other than `ci.yml`,
`*.md`, the root linter configs and `compose.yaml`. `Dockerfile` and
`.goreleaser.yaml` count as relevant because `internal/build` reads them.
`kinds/` and `samples/` are embedded whole, so any file under them counts, and
an unmatched file counts, because a needless run is cheaper than a red test
merged green. The diff is read with `--no-renames`, so a Go file moved onto an
inert path is seen on both sides, and a base the script cannot resolve fails
the job rather than answering `false`. On `false` every later step is skipped
and the job is green; a push to `main` answers `true` without diffing.

Each database job runs its suite against one Postgres of its own, the
`pgvector/pgvector:pg16` image on a tmpfs at `localhost:5432`.
`.mise/cipostgres.sh start` runs right after the path gate and returns at
once, so the image pull overlaps mise and the cache restore, and
`.mise/cipostgres.sh wait` blocks right before the suite until `pg_isready`
answers over TCP. A `services:` block made the runner pull and start it
before the first step, a median 15 s of every database job (944 jobs,
2026-10-10 to 2026-10-12), paid even where the gate then skipped the suite.
TCP, not the unix socket, everywhere a probe runs (`compose.yaml`,
`.mise/dev.sh`, the `llm live` service container): the image's init scripts
run against a temporary server that listens on the socket alone, so a socket
probe reads it as ready just before it stops (#869).

Each Go job restores its build caches with `actions/cache/restore`, and only a
push to `main` saves them, under `<os>-go-<job>-<go.sum hash>-<commit>`. A
pull request restores the newest `main` entry with the same `go.sum`, else
the newest of any, and saves nothing, so no pull request, a fork's included,
writes an entry `main` reads. Before a save, `.mise/gocache.sh` cuts
`~/.cache/go-build` to the entries that run read or wrote, so an entry does
not grow with every commit. `lint` saves nothing and restores `go test`'s
entry: `kinds:check` compiles Go only on a pull request that changes `kinds/`
or `samples/`, so a push to `main` would have nothing to save.

`go gate` is the check to require for the Go suite: the shard names are a
matrix detail, and the gate fails unless `go test`, every shard and every
`db` job succeeded. A shard runs under `-timeout 12m` inside a 15 minute job,
so a hang dies by Go's timeout with a goroutine dump rather than by the
runner's with nothing. The script also refuses to run if a package under the
one it shards has grown tests of its own, since the shards run only the root
package and `test:db` runs the tree.

`mise run lint:ci` (part of `lint`) first runs actionlint and
`zizmor --offline` over `.github`: zizmor refuses a checkout that keeps the
job's token, an untrusted expression pasted into a `run:` line and an action
not pinned to a commit, and `.github/zizmor.yml` lists the findings it
accepts and why. Then `.mise/cicheck.sh` holds the CI scripts: each
path-gate scenario is a throwaway git repository with the verdict it must
give, including the unresolvable base that must fail and a pull
request's merge commit fetched two commits deep, which must be answered
without fetching more; the shard partition (`.mise/shardselect.sh`) is run
over a fixed list that the shards together must reproduce exactly once;
`ci:lint` plus `ci:lint:go` must cover every task in `lint` and
`fmt:check`; every required context in `.github/rulesets/main.json` must
name exactly one job; every `ci:*` task a workflow runs must be in `ci` or
run inside one of its tasks; every `.mise.toml` task that runs a database
package's `go test` without `-short` must run it through `.mise/dblock.sh`;
every `pg_isready` must probe TCP;
`.mise/cipostgres.sh` must start the image, port and tmpfs the jobs' DSN
expects, probe over TCP and fail at its timeout with the server's log;
`.mise/gocache.sh` must remove exactly the cache entries a run did not
touch; every rule of `.mise/toolchaincheck.sh` (`lint:toolchain`) must
fail on a scratch copy of the tree with one copy of one pin moved (a base
image tag or digest, `go.mod`'s `go` or `toolchain` line, the console's pnpm
`packageManager`, the Dockerfile's `UV_VERSION`, one `pgvector/pgvector`
image, one workflow's mise version or `min_version`) or with `uv` added to
an `apk add`; zizmor with `.github/zizmor.yml` must still fail a copy of
`.github` where one checkout keeps its token, and one with a guarded
`workflow_run` workflow the file does not name; and `.mise/reposettings.sh`,
against a fake `gh`, must send its settings in order, leave the `release`
environment with `main`'s deployment policy alone, and write nothing on
`--dry-run`.

`mise run test` and `test:db` are untouched by the cut: each is still the
whole suite, sequential, on one machine. `test:coverage` is the same without
the provider suite, and `mise run ci` runs `ci:coverage` in place of `ci:go`,
the shards, the `db` jobs, the drill and the `coverage` job's merge, because
it is the same tests once with the profile, and `ci:providers` beside it.

Next: the [built-in kinds](builtin-kinds.md), the vocabulary a repository
can add.
