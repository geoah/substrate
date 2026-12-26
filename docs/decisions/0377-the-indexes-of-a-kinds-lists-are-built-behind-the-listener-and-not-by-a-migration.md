---
status: accepted
date: 2026-12-26
decision-makers: George Antoniadis
---

# 0377. The indexes of a kind's lists are built behind the listener and not by a migration

## Context and Problem Statement

A list of one kind walked an index on `(repository, created_at)` and dropped
every row of another kind, so its cost grew with the account: 105,184 buffers
for the first 50 people of an account of 118,000 records. It needs indexes on
`records` that lead with the kind. `records` is the one large table every
repository shares, 1.57 million rows on the largest known server
([#1496](https://github.com/geoah/substrate/issues/1496)), and the server
listens only once its migrations have finished. Migration 0015 built an index
that way and holds a start for as long as the build takes
([#1120](https://github.com/geoah/substrate/issues/1120)).

## Considered Options

- A migration that builds the indexes in its transaction
- The same migration, with a `CREATE INDEX CONCURRENTLY` an operator runs first
- `ensureIndices` at the start, beside the declared indexes, before the
  listener
- A concurrent build the running server starts once it is up

## Decision Outcome

Chosen: a concurrent build the running server starts once it is up
(`BuildListIndexes`, `internal/engine/listindexes.go`), because the indexes
change how fast a list answers and never what it answers, so nothing has to
wait for them.

- The three definitions are in Go. Each build is the declared indexes' own:
  under the build lock, under a scratch name, renamed into place, its
  statement kept as the index's comment. A changed definition is rebuilt the
  same way.
- The lock is let go between two builds, so a vocabulary apply that needs an
  index waits for one build and not for three.
- A failed build is tried again after a pause that doubles from a minute to
  an hour.
- The boot's sweep of scratch indexes leaves these alone. Postgres goes on
  with a build whose client died, and the sweep would hold the start until
  that build ended. The next server's own build drops what is left.
- An index a read's correctness needs, a unique one above all, stays a
  migration.

A migration was refused on two counts. Its build is downtime: 19 s for the
three over 1.66 million rows already in memory on a 16-core machine, and more
where 2 GB of table has to come from a slow disk. And any migration closes the
rollback to the previous release, which an index does not need: an older
binary maintains these and works. The command run by hand first helps only an
operator who reads the note. `ensureIndices` before the listener keeps the
rollback and still holds the start.

### Consequences

- Good, because a start takes as long as it did, and the previous release
  still opens the database.
- Good, because the next index of this sort is one line in one list.
- Bad, because `schema_migrations` no longer says everything about the
  schema: a database that no server has run on since a restore from an older
  copy lacks the indexes until one does.
- Bad, because the build waits for every older snapshot, as a declared
  index's does, and a vocabulary apply that needs an index queues behind it.
- Bad, because an index taken out of the list stays in every database until a
  migration drops it.

### Confirmation

`TestAListOfOneKindReadsItsOwnRows` holds the plans to the page's own rows
under the application's role, and
`TestAListIndexBuildThatDiedIsFinishedByTheNextServer` holds the boot to not
waiting and the next build to finishing. That a new index goes here and not
into a migration is held by review only.

## More Information

[Faster upgrades](../plans/fast-upgrades.md) proposed the rule for every large
table. This record takes it for `records` alone.
