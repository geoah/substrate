# substratectl

`substratectl` is the command-line client: kubectl-shaped, speaking the
[REST surface](api.md). Everything in a repository is a record of a declared
kind, addressed as `{authority}/{package}/{kind}/{id}` (`~/tasks/task/t9` for
the repository's own), and the CLI mirrors that:
kinds, get, apply, add, patch, delete, watch. It lives in the
same repository as the substrate (`cmd/substratectl`) and builds with Go.

```
substratectl register --server https://substrate.example --identity ada.example.com
substratectl login --identity ada.example.com
substratectl kinds                        # every declared kind
substratectl get '~/tasks/task'           # list a collection
substratectl get '~/tasks/task' t9 -o yaml  # one record, apply-able envelope
substratectl apply -f task.yaml           # put: merge, never prune
substratectl validate -f task.yaml        # the server's checks, offline
substratectl patch '~/tasks/task' t9 --state status=done
substratectl watch                        # resumable change stream
substratectl export                       # the recovery export, the repository's archive as one tar
```

## Two hats

`substratectl` addresses a substrate two different ways, and the flags say which.

**The user's hat** speaks HTTP and carries a token: everything above, plus
`register`, `login`, `logout`, `rename`, `token`, `trigger`, `sync`, `function`, `bundle`,
`takeover`, `catalog`, `add` (with its aliases `install` and `import`), `publish --as`,
`release` and `export`. It needs a server and a token, and it can run anywhere.

**The operator's hat** speaks to the box's Postgres directly and holds no token
at all: `user reset`, [`user quarantine --all`](operations.md#quarantine-after-a-restore),
`repository list`, `repository inspect`, `repository
verify`, `repository rebuild`, `repository compact`, `repository history`,
`repository apply-retention`, `database reclaim`, `database check-python`,
`repository rotate-generation`, `repository reembed`, `repository reindex`, and `archive verify`, `archive report`, `archive resolve`,
`archive remove` and `archive import`, which verify and settle an archive that is not
as the database left it
([the archive's contract](operations.md#the-archives-contract)). Except for
`archive verify` — which reads `SUBSTRATE_ARCHIVE` directly without connecting
to Postgres and only needs `SUBSTRATE_DATA_ROOT` when `SUBSTRATE_ARCHIVE` is
unset — every one of them needs `--dsn` (or `DATABASE_URL`, or
`SUBSTRATE_DATABASE_URL` when that is unset) and refuses without it before
touching anything. The ones that open the engine (`verify`, `rebuild`,
`compact`, `history`, `apply-retention`, `reembed`, `reindex`, `rotate-generation`,
`user reset`, `user quarantine` and the other
`archive` ones) also need `SUBSTRATE_DATA_ROOT`, and read the `SUBSTRATE_ARCHIVE`
settings the server runs with, so `verify` holds the same archive to the
table; `repository inspect` reads the database alone, and `repository list`
reads it, and the data root and the archive when `SUBSTRATE_DATA_ROOT` is
set. Commands that name a repository in Postgres take its name or
its id, and `repository list` prints both (`archive verify` does not connect to
Postgres, so it takes the repository id alone); the directory under the data
root and the archive's prefix are named by the id. `repository list` also shows each repository's archive mark
(`ARCHIVED`: the seq the archive holds every line up to and its age, `never`
before the first pass), and `repository inspect` how far that is behind the
head. Its `STATE` is `serving`, `set aside` (the running server's start found
it damaged; see
[a repository set aside at start-up](operations.md#a-repository-set-aside-at-start-up))
or `stopped` (no server is running), read from the writer leases, and a 0.x
directory under the data root or an archive with no row is listed as `set
aside` or `not imported`. An archive that does not answer leaves the
database's rows and the data root's directories listed, and the command
says on stderr that the archive was not read.

Before upgrading, run `substratectl database check-python` in the target
server image. It reads the database without migrations and checks the
[wheel requirements of existing functions](operations.md#upgrading-the-binary)
under Linux confinement. It needs package index access and no data root.
A failed check prints the repository id and function and exits nonzero.
It also lists functions that name a
[package source other than PyPI](operations.md#limiting-where-packages-come-from),
which is not a failure.

To [reclaim disk space](operations.md#reclaiming-disk-space), start with
`substratectl database reclaim` for table and index sizes across all
repositories and `substratectl repository history <repository>` for stored
payload sizes, retention and pass progress. Both run beside a live server.
Use the server's credential key for history and retention.
With the server stopped, `repository apply-retention <repository>` runs one
pass under the repository's policies and permanently removes eligible
history. Skip that step to keep all history. `database reclaim --apply`
rewrites the selected tables to return unused space to the filesystem.
Use `--table refs` to limit either the measurement or rewrite to one table.
The database command needs only the DSN.

[Running a substrate](operations.md) is where that hat lives.

A request for a repository the server set aside answers the reason
`set_aside`, and every command prints `the repository is set aside` with
who brings it back.

`substratectl version` belongs to neither hat: it prints the client version
and the API version it speaks (`substratectl <version> (api v1)`), and needs
no server and no token.

## Registering

`substratectl register` creates a user on a substrate that is open for registration:
it asks for a TOTP enrollment, prints it once for an authenticator, and hands
back one code with the password you choose. `--totp-secret` brings your own
seed and skips the enrollment call, which is what makes an unattended
registration possible. Where permitted, `--skip-totp` registers with just
a password of at least 15 characters. The owner can enable a second
factor later in the console's Settings. `--identity` is the
name you sign in with, and the repository registration creates takes it too
unless `--repository` names another; the repository's name BECOMES its
authority. The packages you declare kinds in live in the repository's local
namespace, `~`, not under the name. A command that
names only `--repository`, as one from before identities does, names you
after it. A name carrying a dot is taken as it is; a bare label is completed
under the substrate's public host (`SUBSTRATE_PUBLIC_URL`), and `register`
prints the result. A name under `localhost` or an IP address is refused
unless the substrate itself runs there, which is development
([the default name](auth.md#the-default-name)).

Against a substrate that verifies no second factor
([the local TOTP-off switch](auth.md#the-second-factor-can-be-switched-off-locally)),
`register` and `login` ask for no code and `register` skips the enrollment
entirely: `substratectl` reads `GET /.well-known/substrate/server.json` first
and stops asking for something nothing checks.

`substratectl login --identity <name>` presents the password and mints a
token record in your repository, which it stores as the current context. A
person who may open several repositories names one with `--repository` (its
name or id), or is shown them and asked; with `--password-stdin` there is
nobody to ask, and `login` says to name one. Without `--identity` it signs in
as `--repository`, else the context's person, else it asks. Where the account has a second factor the substrate
answers `totp_required`, and `login` then asks for the code and sends it;
`--totp-code` sends one up front. `substratectl logout` revokes that token record and then
forgets it, because a session is its [token record](auth.md#tokens).
`substratectl logout --everywhere` asks for the password, and the code where
the account has one, and ends every token the person holds, this one, every
other sign-in, every minted token and every app's and assistant's included
([signing out everywhere](auth.md#signing-out-everywhere)).

`substratectl rename <name>` gives the repository a new name, a bare label
completed as at registration. It asks for the password, and the code where the
account has one, and stores the new name in the context. The old name keeps
resolving to the repository for 90 days, on every address, and `rename`
prints the moment it lapses ([renaming a repository](auth.md#renaming-a-repository)).

`substratectl token create --label backup` mints a token for a script or a device and
prints the secret exactly once; `--expires` takes a duration (`720h`) or an
RFC 3339 instant. On a server that
[limits token lifetime](operations.md#limiting-token-lifetime), the new
token ends no later than the one in your context. Use `token list` to check
the effective expiry and `token revoke <id>` to revoke one token. A password
or second-factor change goes through the console, which sends **no bearer
token at all**: the
[password-factor rule](auth.md#the-credential-and-the-password-factor-rule)
refuses one as evidence.

To limit a script to named kinds, request each scope separately.

```bash
substratectl token create --label importer --scope 'write:~/notes/note' --scope 'read:~/people/person'
```

Run this on the computer with your browser. The CLI opens the
[app approval page](apps.md) and prints its URL in case you need to open
it yourself. The person signed in to the browser chooses the repository,
scopes and lifetime. Check all three even if you have a CLI context.
The CLI listens on a temporary loopback port for five minutes. It prints
the repository, token id, granted scopes, expiry and secret once. It leaves
the current context unchanged. If the scopes differ it still shows the
issued token and exits with an error. Check the grant before using it.
Use `~` for local kinds. The CLI recognizes the current repository name
but cannot verify a former name against the grant.

`token list` and the console show the script label from its local client URL,
and [when the token was last used](auth.md#when-a-token-was-last-used).
Anyone on the device can claim a label. Use the token id to distinguish
two copies and run `token revoke <id>` in the approving repository.
A named kind scope cannot authorize MCP. See [assistant access](mcp.md).
Omit `--expires` for this flow.

Every prompt has a flag or a `--*-stdin` twin so the same command scripts
headlessly, and a password is never an argument.

## Configuration

Config lives at `~/.config/substratectl/config.yaml`, mode 0600 in a 0700 directory
(`SUBSTRATECTL_CONFIG` and `XDG_CONFIG_HOME` are respected). It holds one **context**
per substrate: a name, the server, the repository, the person's name, the
token, and the token's id so `logout` can revoke the very token it forgets. No URL names the
repository: the token implies it, and there is nothing else to configure.

`SUBSTRATE_SERVER` and `SUBSTRATE_TOKEN` override the file, and flags override
both; `SS_SERVER` and `SS_TOKEN` are the one accepted alias, read only when the
canonical variable is unset. `--context` picks a stored context by name.
A write takes no actor flag: the server derives the
[actor](api.md#actors) from the token, so a sign-in's writes are the
person's, with the token beside them.

## Reading

`substratectl get <kind> [id]` lists the records of one kind or reads one record. The kind is
its full reference: `~/tasks/task` for the tasks sample added to the
repository, whatever the repository is called, because the repository's own
kinds live in its local namespace, `~`
([0259](decisions/0259-a-repositorys-own-kinds-live-in-the-local-namespace.md)). Quote it: a shell
expands an unquoted `~/` at the start of a word to your home directory. The
repository's full name is accepted in its place (`ada.example.com/tasks/task`
for the repository registered above), and what comes back says `~`. A bare `task`
is refused, naming every kind the repository declares under that word
([0101](decisions/0101-a-kind-trait-or-callable-is-named-in-full-on-every-surface.md));
`substratectl kinds` lists them all. Lists take `--filter` (the
JSON [filter grammar](api.md#the-filter-grammar)), `-l` label selectors,
`--search` (words against every text the kind indexes, in the
[search grammar](api.md#the-search-grammar): `--search 'rack lay*'` is the
filter's `search` arm, composed with the rest and printed in the list's own
order), `--order-by`, and `--limit`; `--after` resends the opaque keyset
cursor a page printed. The cursor line,
`more results available; next cursor: <cursor>`, goes to stderr, so stdout
holds only the JSON value or the YAML document stream. A cursor the server
can no longer resume (`compacted`: a restore, or an upgrade that changed the
order it was cut in) fails the command with that said: list again from the
first page, without `--after`, and drop the cursor and the rows read with it,
since `get` reads one page and the listing is the script's. The commands
that read every page themselves (`kinds`, the kind names every other command
resolves, and `alerts`) start again from the first page once on that answer,
and fail if the fresh listing is refused too. `--expand prop1,prop2` carries
the referents of those reference
properties back with the page (as further `---` documents in `-o yaml`, under
an `included` key in `-o json`; the table prints the page alone), and
`--referencing <kind>/<id>` is the reverse read: only the records of the kind
that point at that one. Repeat it to list the records pointing at any of
several in one read, each record once
(`--referencing <kind>/<id> --referencing <kind>/<id>` sends
`referencing.refs`). `--orphaned` lists the
[orphaned mapping targets](projection.md#when-the-last-source-goes-the-orphan-mark)
of that kind — rows minted from a source that is now gone, with nothing on
them pinned (`--orphaned=false` is the complement).
`--ambiguous` lists the
[ambiguous mapping sources](projection.md#when-a-probe-finds-several-candidates-onambiguous)
of that kind, rows a probe with several candidates left unlinked
(`--ambiguous=false` is the complement).
`-w` streams that one kind's changes instead of
listing it, resumable with `--from` and `--generation` like `watch`.

`substratectl search <query>` ranks records against a query in the same
[search grammar](api.md#the-search-grammar): `--mode`
picks `hybrid` (the default), `lexical` or `semantic`, `--kinds` narrows to
the kinds named (full references, as `get` takes them), and `--limit` caps
the hits. The table prints each hit's raw per-arm scores; `-o yaml` and
`-o json` print the ranking as the server answers it: the records as
envelopes, their scores keyed by `<kind>/<id>`, and `pending`, how much of
the semantic index is still being built.

`-o yaml` writes each record as an [envelope](data-model.md#the-envelope)
document (`kind`, `metadata`, `data`, and the server-set `status`),
`---`-separated, and `-o json` writes the same shape. REST returns the record
flat; the envelope is the CLI's YAML form. `status` is ignored on input, so the
output applies back unchanged.

`substratectl aggregate [metric...]` is the aggregate read
([0161](decisions/0161-the-aggregate-read-is-a-mode-of-the-records-route-checked-before-it-runs.md)):
it reduces a metric's observed points, or a declared number of the filtered
kinds (`--property`), into time buckets. The argument is the metric record's
full path; several arguments read several metrics over one range and bucket
(`aggregate.metrics`), each row naming its metric. The flags build the
request one field each, and a flag left out sends nothing, so the server's
default applies. `--reducer` is repeatable and takes a name or a name with
its argument: `percentile:0.05`, `durationIn:95,114`,
`timeInState:open,closed`. Heart rate zones per week in Athens, one watch
preferred over the other:

```
substratectl aggregate substrate.reamde.dev/observations/metric/health/heart_rate \
  --gte 2026-04-06T00:00:00+03:00 --lt 2026-10-05T00:00:00+03:00 \
  --calendar week --week-start monday --timezone Europe/Athens \
  --reducer durationIn:95,114 --reducer durationIn:114,133 --reducer durationIn:133,152 \
  --policy priority --order strap/ada/chest,manual \
  --unit min --max-gap PT5M
```

Daily steps for a year, one row per source, from a source's step amounts
where they cover 90 percent of a day and from its daily total where they do
not ([which sources write a total](observations.md#reading)). A `--calendar`
with no `--timezone` is the recorded-local day. Four sources times 365 days
pass the default `maxBuckets` of 1,440, so `--max-buckets` raises it:

```
substratectl aggregate substrate.reamde.dev/observations/metric/health/steps \
  --gte 2025-10-05T00:00:00+03:00 --lt 2026-10-05T00:00:00+03:00 \
  --calendar day --from prefer-raw --reducer sum --unit steps \
  --max-buckets 2000
```

The latest value of each metric from each source needs no range or bucket:

```
substratectl aggregate --latest --group-by metric,source \
  --filter '{"properties":{"metric":{"in":["substrate.reamde.dev/observations/metric/health/body_mass","substrate.reamde.dev/observations/metric/health/body_fat_fraction"]}}}'
```

Time spent asleep per stage in each night, the nights being the
`health/sleep` records that are not naps, WHOOP's night kept where two sources
recorded one and WHOOP's stages kept inside it:

```
substratectl aggregate substrate.reamde.dev/observations/metric/health/sleep_stage \
  --gte 2026-09-01T00:00:00+03:00 --lt 2026-10-01T00:00:00+03:00 \
  --records substrate.reamde.dev/health/sleep --records-filter '{"properties":{"isNap":{"eq":false}}}' \
  --records-utc-offsets utcOffsetStart,utcOffsetEnd \
  --record-policy priority --record-order whoop/e2e --record-source source \
  --policy priority --order whoop/e2e \
  --group-by code --reducer sum --unit min
```

Each field the read takes has a flag:

| Flags | Fields |
| --- | --- |
| `--kinds`, `--filter`, `--statistic` | `filter.kinds`, the whole filter, `filter.properties.statistic` |
| `--property`, `--anchor`, `--utc-offset`, `--property-group-by` | `property.name`, `.anchor`, `.utcOffset`, `.groupBy` |
| `--gte`, `--lt` | `range` |
| `--every`, `--origin` | the fixed time mode |
| `--calendar`, `--timezone`, `--fallback-timezone`, `--week-start` | the calendar time mode |
| `--records`, `--records-filter`, `--records-utc-offsets` | the records time mode, `bucket.records` |
| `--place` | `bucket.place` |
| `--policy`, `--order` | `sources`, among the sources of points |
| `--record-policy`, `--record-order`, `--record-source`, `--record-match` | `bucket.records.sources`, or `property.sources` beside `--property` |
| `--reducer`, `--group-by`, `--unit`, `--from`, `--max-gap`, `--fill` | the fields of those names |
| `--duration-unit` | `durationUnit`, the unit `durationIn` and `timeInState` answer their times in |
| `--latest` | `latest`, each group's newest point instead of buckets |
| `--rolling`, `--rolling-reducer`, `--rolling-through` | `rolling` |
| `--max-buckets`, `--max-samples`, `--max-groups` | `budget` |
| `--downsample N` | `downsample`, N chart columns instead of buckets |

`--body FILE` (`-f`; `-` reads stdin) sends a JSON request instead, either
`{"filter": ..., "aggregate": ..., "downsample": ...}` or the aggregate body
alone, decoded as strictly as the server decodes it, and a flag given beside
it replaces that one field. Each `metrics` entry's own `unit`,
`durationUnit`, `reducers`, `from` and `statistic` have no flags and are
written this way. The command
checks `-o` before it sends the read.

The table prints one line per row: start and end; then, where any row
carries them, the group (`GROUP`, a summary's statistic and a property
read's group properties included), the record a records-mode window came
from (`RECORD`), the sources of a row whose group names none (`SOURCES`, so
the rows the separate policy splits by source tell apart), the form
(`FORM`), whether raw points or summaries served it (`FROM`), the time its
points cover (`COVERAGE`), the values placed by `--fallback-timezone`
(`OFFSETLESS`), the amounts a window cut (`PRORATED`) and `FLAGS`: `filled`
for a row `--fill` made, `overlaps` for a records-mode window whose sums do
not add, and `bounded=N` for values written with a comparator; then each
value as `reducer=value unit`, a value with a comparator printed with it
(`min=<0.01 mIU/L`). A coded first or last prints its code as the value, a
`timeInState` value names its state (`timeInState:closed=3.5 h`), and a
rolling value names its window and `n`, the buckets in it with a value
(`rolling(7,n=6,avg of sum)=8123 steps`). `-o json` and `-o yaml` print the
answer whole.

### How long history is kept

`substratectl retention [kind]` lists how long each kind's history is kept
past each record's latest state, from `GET /api/v1/retention`: `all`,
`none` or an ISO 8601 duration such as `P30D`. `DECLARED` is what the kind's
declaration states (its own `retention`, else its package header's; `-`
reads as all), `OVERRIDE` is this repository's
`substrate.reamde.dev/core/retention` record for the kind, and `EFFECTIVE`
is the one that applies ([retention](vocabulary.md#the-reserved-keys)). An override
is an ordinary record: `apply` one whose `appliesTo` names the kind's
declaration and whose `retention` is the value, `delete` it to go back to
the declared one. The
[compaction pass](operations.md#the-compaction-pass) compacts what is past
each kind's `EFFECTIVE` retention.

## Writing

- `apply -f FILE` applies YAML manifests (`---`-separated; `-` reads stdin). A
  document with `metadata.id` is put at that id; without one it creates. Apply
  is `put`: it **merges and never prunes**; deletion is only ever the explicit
  `delete` verb. Vocabulary documents apply too ([vocabulary](vocabulary.md)): they ride
  the batch vocabulary verb as one transaction, and each one there is a
  whole declaration. A declaration document naming neither `data.authority`
  nor `data.package` is a change to the stored one: `apply` reads it, replaces
  the keys the document writes and sends the result, so `data:
  {hiddenFromChat: true}` on an agent's id changes that one key. On an agent,
  a function or a bundle, keys written under `data.properties` read the same.
  A document naming either key is sent as written, so a key dropped from the
  file is dropped from the declaration. `--as <authority>` rehomes the
  input first: every whole mention of the one authority its declarations
  are written under becomes the one named, as text, over files on disk
  (`add` of a sample, below, moves only where the closure names something). An input declaring under two authorities is
  refused naming both. A document that would create a package anywhere but
  in `~` is `403`, the repository's full name being folded into `~` first
  ([decision 0210](decisions/0210-a-token-declares-new-packages-only-under-its-repositorys-authority.md),
  [decision 0259](decisions/0259-a-repositorys-own-kinds-live-in-the-local-namespace.md)): copy a sample with `--as-mine`, and take
  a provider or a catalogue with `add`. A record in a rehomed input names and
  writes none of your saved secrets ([secrets](secrets.md)), and `apply` sends
  each with `"rehomed": true` so that the server checks it. A server that does
  not know the key refuses the record, and `apply` says that it is older. `--hold-waiting-mappings` holds back each suggested
  mapping whose source kind this repository does not have, applies the rest,
  and prints one line per mapping held; apply the same files again once the
  provider is installed ([vocabulary](vocabulary.md#how-the-vocabulary-reaches-a-repository)).
  The server answers a vocabulary batch only when the whole batch is
  admitted, which on a large repository takes minutes. Until it answers,
  `apply` prints `applying 96 documents in 12 packages, 1m20s elapsed` to
  stderr every 10 s (`previewing …` for the `--allow-data-loss` preview), and
  stdout carries the summary alone. A server of this release adds what it is
  at and whom it waits for: `…, 1m20s elapsed: waiting for the repository's
  other writes to finish, waiting for a write that started 2m ago (substrate)`.
  An `apply` you end leaves nothing declared, unless the server had already
  committed the batch, which it may a moment before it answers: run it again
  and it answers as if for the first time. The server logs each step of the batch
  at info as the step starts, each a `substrate: vocabulary apply` line
  whose `step` names it.
  Every batch logs `holding the registry lock`, one `writing the
  declarations of one package` line per package with its `number` `of` how
  many, and `committed` or `ended with an error` with the time
  it `took`. A step that can run long logs only when it has work: waiting
  for the batch ahead, preparing function bodies, and each walk over stored
  records. No apply waits for an index. Where the server has some to build for
  the kinds afterwards, or could not build one, `apply` says so on stderr. A batch that moves a kind's `fts` flags logs `requesting the
  search index re-derivation behind the commit`, and the search index of
  that kind's stored rows catches up after `committed`
  ([operations](operations.md#what-happens-at-boot)).
- `indexes [--wait]` says how many [indexes](vocabulary.md#when-an-index-exists)
  the server has still to build for this repository's kinds, which one it
  builds and whom that build waits for: `building index 3 of 14 for
  ada.example.com/people/person, 5m elapsed, waiting for a read that started
  2h ago (substrate: resolution sweep)`. It counts when you ask, so a kind that
  has just grown is in it. An index the server could not build has a line of its
  own with the reason and when it is tried again. `--wait` prints this every
  10 s until none is left to build, and exits non-zero where one could not be
  built.
- `validate -f FILE` checks the same files offline, with no server and no
  token. Declarations go through the loader the server runs on a
  vocabulary apply, built as packages the repository owns, so a
  description over its limit (an agent's 200 characters, a kind's 400, a
  function's 1000) is refused with the problem line the server's `422`
  carries. A package that builds is then resolved against the other
  packages among the files and the seeded packages the binary ships
  (`core`, `llm`, `console` and `observations`). Record documents get the envelope checks `apply` makes before it
  sends them. Three cases need the repository, and `validate` lists each
  one it meets: a package whose package document is not among the files
  (its members are checked under a placeholder header), a declaration
  naming neither `data.authority` nor `data.package` (apply completes it
  from the stored declaration), and a reference into a package neither
  among the files nor shipped (that reference is not resolved, and every
  other problem is still refused). Any of them exits non-zero unless
  `--partial` is passed. Files declaring into a seeded package (`core`,
  `llm`) are refused, since apply is refused one too. Declared defaults and
  record properties are checked by the server only.
- `patch <kind> <id>` edits in place: `--state status=done` for
  [transitions](data-model.md#validation-and-state-machines) (apply cannot
  move a state), `--prop` for properties, `--label` for labels, and `-p` for a
  raw JSON patch, where a null value deletes a key.
  It prints a `patched (version N)` line, and the record's states where its kind
  declares any. With `-o yaml` or `-o json` it reads the record back and prints
  it as `get` does instead, `status.properties` included; if that read fails,
  the error says the patch landed.
- `pin <kind> <id> <property>...` keeps the named properties' values against
  sync, and `release <kind> <id> <property>...` hands them back to it, which
  picks each value again among what its source records offer. A write by a
  person, an app, a function or an agent pins what it writes already, so
  `pin` is for a value sync wrote. Both work on a required property, both are
  recorded in the record's history, and `get -o yaml` shows each property's
  mark under `status.properties`
  ([projection](projection.md#where-a-value-came-from-the-marks)).
- `delete <kind> <id>` tombstones; hard deletion waits on finalizers.
  `--purge` collects the record now, so the next `apply` at the id is a fresh
  record rather than a restore of the tombstone, and erases its history and
  that of what asks to change it or was merged into it
  ([api](api.md#the-five-mutations)); what it owns is tombstoned for the
  sweep, its own history kept unless the server forgets old deletions. A record a
  finalizer holds refuses it.

A pointer at another record is a property, so `apply` and `patch` write it like
any other value: `--prop project=infra7` against a pinned declaration, or the
full `<kind>/<id>` path where the declaration names no kind.

## Watching, triggers, and bundles

`substratectl watch` streams [the changelog](changelog.md), one line per committed change,
resumable with `--from` and `--generation` (the opening line prints both) and
filterable by `--kinds`, `--actors` and `--ops`. A line ends with the id of
the change's [actor record](api.md#actors), and ` for ` and the id of the
one it acted for where there is one; `--actors` takes those ids, and
`substratectl get substrate.reamde.dev/core/actor <id>` reads one. A cursor from a history the
server has since replaced, or below what it keeps, is refused with the head to
resume from, at the opening or as the stream's last line: list again, then
resume with the `--from` and `--generation` the hint names, never the
refused cursor. Unlike the console and the app kits, `watch` and `get -w`
do not recover by themselves: they end with that error. A command that
prints changes keeps no copy to read again, and whoever reads its output
must know it missed some, as `kubectl get --watch` ends the same way. To
narrow to one kind instead, `substratectl get <kind> -w` streams that
one kind's changes.

Delivery bookkeeping lives on [triggers](functions.md#triggers), not on
functions, so it is the `trigger` subcommands that drive it: `status` shows
each trigger's kind, callable, enabled flag, cursor and the head it lags,
lag, last fire, parked count, pending count, last error and, for a
webhook trigger, the public path its `WEBHOOK` column prints
(`/webhooks/<repository id>/<trigger-id>`, the URL an external service POSTs to);
`parked` lists the deliveries it gave up on, `retry` re-runs one and clears it
however the delivery settles, and `forget` drops one that can never be
delivered again without running anything; `replay`
resets a record-sourced trigger's cursor; `run` synthesizes a single delivery;
and `wake` scans a trigger immediately. Trigger rows are ordinary records, so
`get` / `apply` / `delete` edit them like anything else. `status` and `parked`
take `-o json` or `-o yaml` and print the rows as one array with the wire's
field names. The `parked` table shows the first line of each error, cut to 80
characters; `-o json` carries the whole error.

`substratectl sync status` is the synchronization read over every
[connection](bundles.md#connections) whose kind binds the core `sync` trait:
one line per account with its state, whether its sign-in works, whether it
is paused, when it last synced, when its newest item is from, whether the
owner's request has been served,
each stream's state and backlog, the parked and lagging deliveries of the
triggers on its kind summed, and the message or, on an erroring account, the
error. To ask for a run, patch `syncRequestedAt` on the account; to stop one,
patch `syncPaused`.

The `NEWEST` column is the age of the [newest item](traits.md#the-newest-item)
the account brought, with `(quiet)` behind it while the source has brought
nothing for much longer than usual. Look at the source then: its syncs may
still end well.

The `TOKEN` column is the account's OAuth sign-in: `connected`, or `erroring`
with the age of the current reason and the reason itself. `erroring` means
the last refresh failed. A refusal (a 4xx such as `invalid_grant`) needs a
reconnect, and another run does not help. A 5xx or a timeout clears on the
next good refresh. The cell is empty on a provider that signs in with a
pasted key, and empty or `pending` on an account that has not finished its
first consent.
`-o json` or `-o yaml` prints the accounts as one array.

`substratectl alerts` lists the open [alerts](functions.md#driving-triggers),
newest first: one line per ongoing problem with its key (such as
`trigger.parked/<trigger id>`, `connection.failing/<record id>` for an
[MCP connection](agents.md) that stopped working, `sync.quiet/<record path>`
for an account whose source went quiet, or
`secret.left-behind/<record path>/<property>`
for a value an import without secrets left behind, which putting a value
back resolves), level, state, count, when it was first and last seen, and
its summary. `--all` adds the resolved ones, and `-o json` or
`-o yaml` prints them as one array of `apply`-able documents. An alert is an
ordinary record, so resolving one by hand is `get`, setting `state` to
`resolved`, and `apply`.

The `HEALTH` column of `trigger status` and `sync status` reads `ok`, or
`failing` and how long it has failed (`failing 3h`) while the trigger's
`trigger.failing/<trigger id>` alert is open: every delivery since its newest
`ok` run has parked for longer than `SUBSTRATE_HEALTH_FAILING_AFTER`, while
a parked delivery of that streak stands. It reads `failing` as well while the
trigger's `trigger.unfinished/<trigger id>` alert is open: a limit ended the
last three runs of its agent, or the last one of a weekly job ([how both open and clear](functions.md#driving-triggers)). An account reads
`failing` when any trigger that runs its sync does. `-o json` carries
`health`, `failingSince` and `lastOkAt`.

`substratectl function call <name> --input <json>` invokes one
[function](functions.md) directly, applies its effects under the function's
actor, and prints the output. There is no build step: a function is inline
source on its manifest, so it installs with the ordinary `apply`.

`substratectl add <package>` takes one of the catalog's packages, and who
keeps it decides where it lands ([0258](decisions/0258-one-catalog-route-adds-a-package-and-keptby-says-who-keeps-it.md));
`install` and `import` are its aliases. One of the shipped
[samples](bundles.md#the-catalog) is copied: the server moves the closure's
authority into this repository's local namespace and admits it there, so
`add samples.substrate.reamde.dev/tasks` lands `~/tasks/task`, the same in
every repository, which is your kind, writable. It prints `~/tasks added`:
a sample's landed id is not the one typed. The copy records where it came from, so `substratectl
catalog` offers the upgrade when a later binary ships the sample at a newer
version, and adding it again is how it lands; over a copy you edited since,
or where the new closure removes values from records, adding it again is
refused until `add <sample> --allow-data-loss` reads the preview, prints
what goes and confirms exactly that plan
([bundles](bundles.md#adding-a-package)). A published package, a provider or
a catalogue, lands under the authority that publishes it.

`substratectl apply --as-mine` copies a shipped sample's files into `~` by
hand, and `--as <authority>` rehomes them onto another name, which the server
folds into `~` when it is the repository's own. When the input carries its package document the
request names the package it was authored as, and the server stamps the
landed copy with it exactly as `add` would; a later `--as` apply over a
copy you edited since is refused the same way, and `--allow-data-loss`
confirms it. One package per run: an input carrying several package documents
is refused, because one request names one origin. So is a record in it that
refers to one of your [saved secrets](secrets.md), or that writes one: the file
is somebody else's, and you choose what uses a secret afterwards.

`substratectl bundle list` / `status` report a [bundle](bundles.md)'s computed
state, including why a quarantined bundle was quarantined, and `disable` / `enable` / `uninstall` / `purge` move it through its
lifecycle; install and upgrade are `substratectl apply` of the closure, and
`connect <authority>/<package>/<kind>/<id>` starts the host
[OAuth flow](bundles.md#the-oauth-facility) for the account record the path
names, printing the consent URL. A bare id is refused, and the refusal lists
every account the repository holds under it. `list` and `status` take
`-o json` or `-o yaml`: `list` prints one array and writes its
`quarantined:` lines to stderr, and `status` prints one object.

A package an app declared under an earlier server's `declare:` scope is
yours like any other
([0214](decisions/0214-an-apps-approval-installs-published-packages-and-declare-and-the-agent-detail-are-retired.md)):
`apply`, `patch`, `delete`, `bundle uninstall` and `bundle purge` of it are
refused by nothing. Its package row still names the app that declared it;
`substratectl takeover '~/<package>' --confirm '~/<package>'`
rewrites that: `declaredBy` links your own actor record, `takenOverFrom`
names the app by its client id or its publisher, and nothing else moves. It
prints the app it took the package from and the actor record that now
declares it (`declared by substrate.reamde.dev/core/actor/<id>`), cannot be
handed back, and without `--confirm` repeating the package
it refuses before it sends anything.

`substratectl catalog` lists every package the binary ships, seeded `core`
first, then the catalog's published packages and samples: who keeps it (KEPT
BY: `binary` for core, written at registration and upgraded at boot,
`publisher` for a published package, `repository` for a sample), whether this repository
holds it, the version the binary ships and, where the server previewed an
[upgrade](bundles.md#install-and-lifecycle), its motion (`16 -> 17`),
`blocked` when a guard refuses it and, for core, `lands at restart` when it
is admitted and waits for the boot upgrade. Each blocked upgrade's guard lines print
under the table; they name the kind, the property and the count of live
records holding the old shape, which is what to migrate before the upgrade
lands. So do the conversion steps an upgrade would run, each with the live
records it rewrites; a step marked lossy removes values from the fold, and an
upgrade with one runs only with `--allow-data-loss` on `add <package>`,
which reads the preview again, prints the steps and
confirms exactly that plan ([bundles](bundles.md#install-and-lifecycle)). A
sample copy edited since it was added reads `edited copy` in the column
and says under the table that adding it again replaces those edits, under
the same flag. The CODE column reads `experimental` for a package whose code
a publisher outside this server published, its own or that of a package
taking it brings first ([stability](stability.md)), and `add` prints the
same before it adds.
`substratectl apply --allow-data-loss` does the same for a vocabulary change
of your own. `-o json` prints the same rows, `keptBy` on each.

An upgrade that keeps some kind's history for less time
([retention](vocabulary.md#the-reserved-keys)) is refused by `add
<package>` before it reaches the route, naming each kind with what it keeps
now and after (`…/calendarsync: all -> P7D`).
`--allow-shorter-history` takes it, and prints the same lines. What the
shorter retention lets go is removed by the [compaction
pass](operations.md#the-compaction-pass), and an override of a kind's
retention (`substratectl retention`) keeps its history whatever the upgrade
says.

## Exporting

`substratectl export` downloads the repository's recovery export
([backups](operations.md#backups)): `GET /api/v1/export` streamed to
`<authority>-<head>.tar`, the repository's archive as one tar, as of one
committed point. It holds one archive of its own,
`repositories/<id>/<archive>/` with `blobs/`, `sealed/`, `spool/` and the
history in pieces under `changelog/<dialect>/`, and, as its last entry, its
manifest under `repositories/<id>/manifests/<archive>/`, whose `head` and
`headSum` are the point
([the stored format](stored-format.md#the-archive)). The token is the whole
credential. The tar is read back on the way to disk, so one the connection
cut short, which has no manifest, is refused and removed rather than kept as
a backup; a complete one prints its point, its piece, sealed-value and blob
counts, and how to restore it. `-o` names the file, `-o -` streams the tar
to stdout with the report on stderr, and an existing file is never
overwritten. Restoring is extracting it into the archive a stopped server
reads (`SUBSTRATE_ARCHIVE`, by default `<SUBSTRATE_DATA_ROOT>/archive`) and
booting with the same `SUBSTRATE_CREDENTIAL_KEY`. A host with another key
refuses it, unless its operator accepts restoring it without its secrets
([restore without the credential key](operations.md#restore-without-the-credential-key)).

## Importing under another name

`substratectl archive import <repository id> <archive id> --name <name>` is
the operator's import of a repository under another name than its archive's
manifest gives: an export extracted into the archive, which a server set
aside at start-up because another repository there holds its name. A
repository's own kinds live under `~`, so no record of its own spells its
name, and every record, reference, declaration and token scope reads the
same under the new name. The id does not change, and the repository's own
record and its first person's actor record take the new name at its first
open. Its people come with it under their own sign-in names; one whose name
another person on this server holds, or whose sign-in this host's key does
not open, is left out until `substratectl user reset <repository id>
--identity <another name>`, and their tokens are refused until then. A
webhook address by the old name reaches whoever holds that name now
([restore under another name](operations.md#restore-under-another-name)).

```
substratectl --dsn "$DATABASE_URL" archive import rnd-0vrkvsgbs6bnz2sjy4196kccck <archive id> --name bo.example.com
```

It opens as the writer, so stop the server first. It refuses what a restore
refuses, under the new name, and also a name another set-aside repository
claims and an archive a release before the local namespace wrote.
[Running a substrate](operations.md#restore-under-another-name) has the
whole procedure.

## Verifying the repository's name

`substratectl domain show` prints the TXT record that proves the repository's
name ([Verify domain](auth.md#verify-domain)): its name,
`_substrate.<repository>`, and its value, carrying this server's origin and a
one-time proof, minted when none is pending. `substratectl domain verify`
runs the check; it prints `verified` and the time, or the reason the check
failed, and exits non-zero until the record passes, so a script can wait on
DNS propagation. Both take `-o json` and `-o yaml`.

## Publishing a package of your own

```sh
substratectl publish '~/recipes' --as ada.example.com        # the plan; changes nothing
substratectl publish '~/recipes' --as ada.example.com --yes  # publish
substratectl publish ada.example.com/recipes --release       # the next release: what it holds, then asks
substratectl publish ada.example.com/recipes --release --yes # the next release, without asking
```

`substratectl publish <~/package> --as <authority>` publishes one of the
repository's own packages under an authority whose DNS you control, so that
another substrate can install it. Without `--yes` it prints the server's plan
and changes nothing: the name the package takes, the kinds that move to it
and how many records move with them, how many records elsewhere have a
reference repointed, your other packages whose declarations follow, what
blocks it, and the TXT record to publish at `_substrate.<authority>`, with
whether DNS shows it yet. It exits 0 either way. With `--yes` the server
publishes, once DNS shows the record and nothing blocks it, and the command
prints the first release; otherwise it prints the server's refusal and exits
non-zero. A publish is permanent: the package leaves `~` for good and keeps
the published name, and it cannot be unpublished. Quote `~/package`, or the
shell expands the `~`; an argument that arrives as `$HOME/<package>` is read
as `~/<package>` again.

`substratectl publish <authority>/<package> --release` writes the next
release of a package the repository publishes: its declarations as they are
now, at its next version, which substrates that installed it can take as an
update. It first prints what the release will hold, as the server answers
it: the version and the one before it, the SHA-256 of the closure, the
declarations in it, and what refuses it now. Then it asks before it writes;
an answer other than `y` writes nothing. `--yes` writes without asking, for
a script, and `-o json` or `-o yaml` without `--yes` prints the plan and
writes nothing. A package with nothing changed since its last release is
refused, and so is one another server's install would refuse, or whose
authority's `_substrate` record no longer names this repository's
document. `substratectl release` is another command, the marks':
it hands a record's pinned values back to sync, and each command's help names
the other. `--as` and `--release` take `-o json`, `-o yaml` and `--yes`. `--as`,
`--release` and `--check` are exclusive: `--check`, below, is for a package whose authority document
you host yourself. [Publishing a package](publishing.md) says what a publish
does and what a person sees.

## Check a package release

```sh
substratectl publish example.com/notes --check \
  --file notes-2.yaml --version 2 \
  --closure https://example.com/packages/notes-2.yaml
```

This reads the authority's live document and prints the version entry to
add, with the `dialect` the closure needs: the one its header states, or
the highest any key of it arrived in where that is more, and none where the
closure uses no key a dialect introduced. A header that states less than its
keys need is refused, naming the key
([the dialect](vocabulary.md#vocabulary-evolution-and-the-dialect-contract)). `--document authority.json` reads a development document instead; its
existing closure paths are relative to that file's directory.
`--allow-narrowing` acknowledges a removed or renamed property from the
newest listed closure. A kind any listed version published and the
candidate drops, and a renamed kind, a kind declaring `movedFrom`, are
refused with the flag or without it: a published kind's name is permanent.
The command uploads nothing. It refuses changed published
versions, downgrades, invalid closures and unexpected digests.

Next: the [web console](console.md), the same repository in a browser.
