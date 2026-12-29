---
status: proposed
date: 2026-12-29
decision-makers: George Antoniadis
---

# 0382. A list is whole in every history line that changes it

## Context and Problem Statement

A history line says what a write changed as values, one whole value for each
property ([the stored format](../stored-format.md)). A function that adds one entry to
a repeated property therefore writes the whole list again, in the record's row
and in the line. A repeated reference that grew to tens of thousands of
entries, one for each chat message citing a link, made every save of the
repository wait for seconds.

Should a line be able to say "these entries were added" instead?

## Considered Options

- A line keeps the whole value, and the engine's own work for each entry goes
- A new `append` form of the `record` effect's `delta`, in a new dialect
- Lists over a limit are refused

## Decision Outcome

Proposed: a line keeps the whole value. The time was not in the line. It was
in the locks and reads the engine did for each entry, which are gone, and what
is left grows with the list in places a new line form does not touch. The
bytes are not gone, and a kind that lets a list grow has to stop it itself.

One more entry on a list of references, on a synthetic repository of 30,000
messages whose ids are what a provider's sync writes, the mean of five on a
busy machine:

| Entries | Transaction before | Transaction now | Line     | Line as stored | WAL      |
| ------- | ------------------ | --------------- | -------- | -------------- | -------- |
| 200     | 128 ms             | 27 ms           | 16 KB    | 7.9 KB         | 24 KB    |
| 2,000   | 1.0 s              | 174 ms          | 155 KB   | 73 KB          | 201 KB   |
| 20,000  | 14.6 s             | 0.9 s           | 1,541 KB | 728 KB         | 2,060 KB |
| 28,600  | 15.6 s             | 1.0 s           | 2,203 KB | 1,041 KB       | 3,779 KB |

- **The row costs as much as the line.** `records.props` is one value, written
  whole by every change, so an `append` line would save half the bytes at
  most. The caller sends the whole list too.
- **Every reader takes a line on its own.** The change feed and its watchers,
  a trigger's `before` and `after`, a compaction's state entry, an erasure, a
  conversion, a rollback, `archive verify` and an import each read the value a
  line set. An `append` form means nothing without the value before it, so
  each would have to find that value or fold its way to it, and a new dialect
  keeps the release before it from opening the repository.
- **A long list is a modeling fault, and it is reported.** A write that leaves
  more than 1,000 references in one property logs its kind and property, once
  a day for each record. It is not refused: a sync would stop at the entry
  that passed the limit. [Operations](../operations.md#a-list-that-keeps-growing)
  has the ways out: the reference on the records the list names where their
  kind is the author's own, one small record for each pair where another
  package declares it, or a cap in the function that writes the list.

### Consequences

- Good, because no stored format changes and every release reads what every
  other one of its dialect wrote.
- Good, because a line is read without the lines before it.
- Good, because the entries a write has to look behind, those of a `mustExist`
  reference and those that go through a mapping, are read together, so one
  more entry takes as many statements on a long list as on a short one.
- Bad, because history grows with the square of a list that gains its entries
  one at a time. 1,000 entries write 18 MB of stored lines, 10,000 write
  1.8 GB and 28,600 write 15 GB, and a cap ends the growth but not the cost: a
  list held at 500 entries writes 18 KB for each new one.
- Bad, because those bytes stay. A kind that states no `retention` keeps every
  line, and the compaction pass folds none of them away. 200 entries added one
  at a time are 201 lines and 720 KB, before and after a pass. With
  `retention: P7D` a later pass leaves one line of 7 KB
  ([0296](0296-a-records-history-is-compacted-into-a-state-entry-in-the-line-of-its-newest-write.md)).
  Someone has to give the kind that retention, in its declaration or with a
  `core/retention` record.
- Bad, because the log line reaches whoever reads the logs, who may not be who
  declared the kind.

### Confirmation

`TestAddingToALongListCostsWhatAddingToAShortOneDoes`,
`TestAWriteSendsItsIndexRowsAndItsMarksTogether`,
`TestALongRepeatedReferenceIsReportedOnceADay` and
`TestALongRepeatedReferenceInsideAnObjectIsReported` in `internal/engine`. The
size of a line is held by nothing but the report.

## More Information

Revisit if a kind needs a long list that can be neither turned around nor
capped, or if a new dialect is spent for another reason.
