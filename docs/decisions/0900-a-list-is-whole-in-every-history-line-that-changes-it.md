---
status: accepted
date: 2026-12-29
decision-makers: George Antoniadis
---

# 0900. A list is whole in every history line that changes it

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

Chosen: a line keeps the whole value. The time was not in the line. It was in
the locks and reads the engine did for each entry, which are gone, and what is
left grows with the list in places a new line form does not touch.

One more entry on a list of references, on a synthetic repository of 30,000
messages:

| Entries | Lock held before | Lock held now | Line     | Line as stored | WAL    |
| ------- | ---------------- | ------------- | -------- | -------------- | ------ |
| 200     | 140 ms           | 12 ms         | 11 KB    | 1.3 KB         | 9 KB   |
| 2,000   | 880 ms           | 50 ms         | 102 KB   | 9.4 KB         | 59 KB  |
| 20,000  | 8.6 s            | 410 ms        | 1,020 KB | 91 KB          | 523 KB |
| 28,600  | 14.9 s           | 770 ms        | 1,459 KB | 129 KB         | 747 KB |

- **The row costs as much as the line.** `records.props` is one value, written
  whole by every change, so an `append` line would save less than half the
  bytes and about a quarter of the time. The caller sends the whole list too.
- **Every reader takes a line on its own.** The change feed and its watchers,
  a trigger's `before` and `after`, a compaction's state entry, an erasure, a
  conversion, a rollback, `archive verify` and an import each read the value a
  line set. An `append` form means nothing without the value before it, so
  each would have to find that value or fold its way to it, and a new dialect
  keeps the release before it from opening the repository.
- **The bytes go by themselves.** A line past its kind's retention is folded
  into the record's state entry
  ([0296](0296-a-records-history-is-compacted-into-a-state-entry-in-the-line-of-its-newest-write.md)),
  which holds the list once.
- **A long list is a modeling fault, and it is reported.** The reference
  belongs on the records the list names, where the
  [`referencedBy`](../api.md#what-points-at-each-record-referencedby) read finds them. A write that leaves a repeated
  reference with more than 1,000 entries logs its kind and property, once a
  day for each record. It is not refused: the owner's sync would stop at the
  entry that passed the limit.

### Consequences

- Good, because no stored format changes and every release reads what every
  other one of its dialect wrote.
- Good, because a line is read without the lines before it.
- Bad, because history grows with the square of a list that gains its entries
  one at a time: 1,000 entries write 2.7 MB of stored lines before a
  compaction, 10,000 write 230 MB.
- Bad, because the log line reaches whoever reads the logs, who may not be who
  declared the kind.

### Confirmation

`TestAddingToALongListCostsWhatAddingToAShortOneDoes`,
`TestAWriteSendsItsIndexRowsAndItsMarksTogether` and
`TestALongRepeatedReferenceIsReportedOnceADay` in `internal/engine`. The size
of a line is held by nothing but the report.

## More Information

Revisit if a kind needs a long list that cannot be turned around, or if a new
dialect is spent for another reason.
