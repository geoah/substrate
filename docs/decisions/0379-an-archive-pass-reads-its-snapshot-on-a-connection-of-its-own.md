---
status: accepted
date: 2026-12-26
decision-makers: George Antoniadis
---

# 0379. An archive pass reads its snapshot on a connection of its own

## Context and Problem Statement

Every repository of a process shares one pool of Postgres connections, 16 by
default and 4 at least. An archive pass
([0262](0262-postgres-alone-confirms-a-write-and-an-archive-is-copied-after-the-commit.md))
held one of them for its whole snapshot and asked the same pool for a second
to write the row of each object it puts
([0279](0279-the-archive-holds-against-a-written-contract.md)). With as many
passes inside their snapshot as the pool has connections, each waited for one
only another of them could release: every request of every repository hung
until the process was killed, and it could hang again at the next start
([#1458](https://github.com/geoah/substrate/issues/1458)). The rows cannot
move into the snapshot, which is read only, and must commit before the
request they announce is sent.

## Considered Options

- Cap the passes inside a snapshot, on the shared pool.
- Reserve both connections of a pass together, on the shared pool.
- Read the snapshot on a connection outside the shared pool, from a small
  budget of its own.
- End the snapshot before anything is written.

## Decision Outcome

Chosen: a budget of its own. `ArchiveConnections` (4) connections, in a pool
beside the repositories' one, carry the passes' snapshots. The order is one
way: **a pass takes an archive connection first and shared ones after it, one
statement at a time, and nothing that holds a shared connection ever waits
for an archive one.** So no cycle exists, at any size of the shared pool and
however slow the store. Migrations and catch-ups have a budget of this kind
already.

A cap and a reservation were rejected because both leave the archive holding
connections that requests need: of the smallest pool, 4, one pass would take
2, all that one repository may have, and exports holding the rest would stop
the passes. Ending the snapshot first was rejected because a manifest
describes one snapshot (the contract's rule 2), and a history does not fit in
memory.

A pass waits for its turn holding nothing: not the spool's cut, not its
blobs, not the state a lease retake resets. It lists the store before the
wait and publishes after it gives the connection back, so a slow store costs
others only the time a pass copies. Turns are given in the order they were
asked for, and a repository asks for one at a time.

### Consequences

- Good, because a slow or hanging store delays the archive and nothing else.
- Good, because one slow repository holds one of the four turns, and the
  others share the rest.
- Bad, because a process may hold four more connections: the cap plus 16.
- Bad, because four repositories copying long histories at once hold back
  every other archive until one of them is done.

### Confirmation

`TestArchivePassesOfManyRepositoriesLeaveTheSharedPoolToRequests` (more
passes than the smallest pool has connections, against a store that hangs:
requests are answered, a waiting pass holds nothing, and every pass ends),
`TestAPassResetWhileItWaitsForItsConnectionStops`, and the archive, export
and compaction cases of `TestNoPathTakesASecondConnectionWhileHoldingOne`,
which a new path with a long snapshot joins.

## More Information

Revisit when a pass can publish part of a long history: it could then give
its turn back between parts.
