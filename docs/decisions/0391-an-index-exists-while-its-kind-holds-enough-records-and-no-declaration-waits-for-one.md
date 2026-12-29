---
status: accepted
date: 2026-12-29
decision-makers: George Antoniadis
---

# 0391. An index exists while its kind holds enough records, and no declaration waits for one

## Context and Problem Statement

Every declared index, and the one of every scalar reference, was built by the
apply that declared it, on `records`, the one table of all repositories. On a
server with 3.6 million records and 771 such indexes an apply of seven empty
kinds took 13 minutes, five of them waiting for a background read that had run
two hours, and the client could say neither. 211 of the 239 kinds held under
2,000 records, and no read had ever used 450 of the indexes.

They also slow every write. Measured on 480,000 records (CPU of a whole
transaction, one writer; eight writers in parentheses):

| indexes | insert | update | list 50 of a kind of 200 |
| ------- | ------ | ------ | ------------------------ |
| 0       | 0.4 ms (0.6) | 0.5 ms (0.7) | 0.7 ms (0.8) |
| 100     | 0.8 ms (1.2) | 0.8 ms (1.4) | 1.3 ms (1.4) |
| 300     | 1.0 ms (1.7) | 1.3 ms (2.0) | 2.3 ms (2.7) |
| 770     | 3.0 ms (5.7) | 2.7 ms (5.3) | 5.5 ms (6.7) |

It makes no difference whether the kind written is the index's own. Of an
insert at 770, 39% is opening and locking the indexes, 36% mostly preparing
and testing their predicates, and 9% closing them; next to none is keeping one
up. A list spends 84% on planning over them. This cost depends on the number
of indexes and not on the size of the table, and it is what the large server
shows (3.3 ms an insert). A build does grow with the table: it reads it twice.

## Considered Options

- Keep building in the apply, and only say what it waits for
- Build after the apply, every declared index
- Build after the apply, an index once its kind is large enough
- The same, and drop the indexes of small kinds

## Decision Outcome

Chosen: build after the apply once the kind is large enough, and drop the
indexes of small kinds, because an index of a small kind helps no read and
slows every write.

- A background pass (`KeepIndexes`, `internal/engine/indexkeep.go`) builds an
  index once one repository holds 2,000 records of the kind, and drops it when
  none holds 1,000. A repository and not the table is counted, since a read
  sees one repository, and only one that declares the index, since a kind of
  one name may be declared differently in each. The count stops at the limit
  and reads the primary key alone.
- The pass runs at the start, every 5 minutes and after each apply. It keeps
  no state: it compares the catalog, the declarations and the counts. It
  builds before it drops, one index at a time, concurrently. A drop waits at
  most 30 seconds for older transactions.
- An index is named by what it indexes and no longer by its place in the
  declaration. One of an earlier release is known by its definition and kept.
- An index that cannot be built keeps back nothing else. It is tried again
  after 5 minutes, then at pauses that double up to 6 hours. Without the
  index nothing refuses a value too long for one, so such a value can keep a
  kind that grew from having it. The apply still refuses what no index can be
  built for.
- The shipped kinds follow the same rule. Keeping their 110 indexes would cost
  half of what an insert still takes: 0.34 ms with them and 0.19 ms without.
- The server says what an apply is at, which index it builds, whom either
  waits for and which index it could not build
  (`GET /api/v1/vocabulary/progress`, `substratectl apply` and `substratectl
  indexes`). It counts what is missing when asked.
- A read of a background sweep is stopped after 10 minutes and made again at
  the next pass (`internal/engine/sweepread.go`), since a build waits for every
  older read. The health of the triggers and of the synced accounts is read
  beside the dispatcher's passes, and left out for an hour after a read of it was
  stopped: of 100,000 reads of 0.2 seconds one took 25 minutes, and no trigger
  was delivered meanwhile. A read repeated under the lock every write waits for
  is stopped after 10 seconds.

2,000 comes from reads without an index: a filter over 2,000 records took
1.2 ms and an order by a property 2.2 ms, 10,000 records 6.6 and 14.3 ms.
Where each record holds 8 KB of text, 2,000 took 13 and 17 ms, and 950 of
128 KB took 61 ms to order. An index brings the order to 0.4 ms, 2.3 ms and
14 ms. It leaves the filter as it was: under row level
security no expression index on `props` serves one.

### Consequences

- Good, because a declaration costs the same whatever the table holds.
- Good, because dropping 670 of 770 indexes brought an insert from 3.2 to
  0.7 ms, took 7 ms a drop and slowed no write meanwhile.
- Bad, because a kind that grows by an import has no index until the next
  pass and its build: up to 5 minutes and the build, about a minute each at 37
  GB.
- Bad, because a kind of large records pays tens of milliseconds for an order
  an index would answer in a few.
- Bad, because an older release that opens the database again builds the
  shipped kinds' indexes at its start, before it listens.

### Confirmation

`TestWhichDeclaredIndexesExist`, `TestADeclarationBuildsNoIndexAndWaitsForNoReader`,
`TestAnIndexFollowsTheRecordsOfItsKind`, `TestTheIndexesOfAnOlderReleaseAreKept`,
`TestADropGivesUpOnAnOlderReader`, `TestAnIndexThatCannotBeBuiltKeepsNoOtherBack`,
`TestAnIndexIsForTheRecordsOfTheRepositoriesThatDeclareIt`,
`TestTheSweepsReadsAreLimited`, `TestAReadUnderTheChangelogLockIsStoppedAtItsLimit`
and `TestNoTriggerWaitsForTheReadOfTheHealth`.

## More Information

[0377](0377-the-indexes-of-a-kinds-lists-are-built-behind-the-listener-and-not-by-a-migration.md)
built the three indexes every list reads this way. The same pass builds them
now, before the declared ones, and no apply queues behind them any more. Look
again if one repository's kinds past 2,000 records come to hundreds: their
indexes then cost what the small ones did.
