---
status: accepted
date: 2026-12-29
decision-makers: George Antoniadis
---

# 0390. An account says when its newest item is from

## Context and Problem Statement

An account's `lastSyncedAt` says that a sync ran, not that it brought anything.
A phone that stopped exporting, a chat bridge that lost its session and a
workspace that was no longer shared each answered every sync with nothing new,
and the account read `ok` for weeks. Nothing in `substratectl sync status` or
the console told such an account from a healthy one.

## Considered Options

- A thirteenth property in the core `sync` trait's contract.
- A second core trait for it.
- Each provider's function writes the time of the newest item it read.
- `sync status` looks up the newest item on every read.
- An optional property the substrate recognizes and keeps as items are written.

## Decision Outcome

Chosen: the last, `newestItemAt`. A trait's contract cannot grow, since the
engine would refuse every installed kind that lacks the property
([0154](0154-an-observed-value-binds-the-core-observed-trait-which-never-gains-a-property.md)). A
second trait would have to be bound beside `sync` for one property. Nine
providers would each write the value their own way, and a webhook or a push that
files items outside the sync function would miss it. The lookup reads every item
of an account, too much for a page that polls.

An item is a record with `at` of a kind of the account's package that references
the account, whichever installed function or agent writes it: Slack's live messages
arrive through another package. A kind whose purpose is `internal`
([0133](0133-a-kind-declares-its-purpose.md)) holds no items, so the receipt of
an empty delivery is none. An item is from `at`, or from its arrival where that is
earlier. The engine writes the account in the item's own transaction, once the
value is at least five minutes newer, as its own write: a function that reads one
link needs no permission on the account. Two functions write the property
themselves: Synci's, whose transactions carry a date and no `at`, and Notion's,
which may find that every page it can see is older than the window.

The health pass raises the warning `sync.quiet/<account's record path>` when
nothing came for three times the longest pause of the 90 days before the newest
item, at least 3 and at most 30 days, and 30 with items on fewer than five days.
It looks up an account that has no value yet, a paused one too, once per process,
and every account once more before its warning opens. A look-up on a large account
reads the whole records table, so the pass runs beside the dispatcher's, and one
that is stopped at its limit holds back no other account.

### Consequences

- Good, because one rule covers every provider, a pushed one included, and an
  installed account has its value at the first pass after the upgrade.
- Bad, because an account with several streams has one value: mail that still
  comes hides a calendar that stopped.
- Bad, because a source that is naturally silent, such as an account nobody
  uses, has one warning per silence until its owner resolves it.

### Confirmation

`internal/engine/newestitem_test.go`, `internal/engine/newestitem_db_test.go`
and `TestEverySyncedAccountSaysWhenItsNewestItemIsFrom` in
`internal/providertest`.
