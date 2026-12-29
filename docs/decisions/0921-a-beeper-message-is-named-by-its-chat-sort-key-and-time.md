---
status: accepted
date: 2026-12-29
decision-makers: George Antoniadis
---

# 0921. A Beeper message is named by its chat, sort key and time

## Context and Problem Statement

A `beeper/message` record's id was derived from the chat id and the message's
`id`. The Beeper Client API calls that field "Message ID" and says nothing more
about it. Read off the records of a long-running account, it is a row number of
the one Beeper Desktop that answers: it counts up over all chats, and starts
again when Desktop's local data is rebuilt. A new message then took the record of
an old one, which lost the old message and never fired a trigger for the new one,
and messages read again were imported a second time under their new numbers. The
live reconcile asked for old records by their old numbers, got a 404, and marked
messages deleted that were not.

## Considered Options

- Chat and number, with a new prefix each time the numbers start over.
- Chat and `sortKey`.
- Chat, `sortKey` and `timestamp`.
- A hash of the message's sender, time and text.

## Decision Outcome

Chosen: chat, `sortKey` and `timestamp`. On the account's records the same message
had the same two values under every number it was ever given, and no two messages
of a chat shared them. A prefix per restart needs a restart to be seen before the
first message after it, and nothing announces one. `sortKey` alone would repeat
the fault if Beeper ever renumbered it. A hash of the text changes with an edit.

- `messageId` stays a property and follows the Desktop in use.
- A record from before keeps its id. The sync looks a message up by its new id, by
  the id of before, and then by `sortKey` (and, for the owner's own message still
  on its way out, by number) in its chat. No record moves, so a reference and a
  citation still resolve.
- Nothing announces a rebuilt Desktop, so a 404 for a number proves nothing by
  itself. It is believed for a record only when a record written no later still
  answers to its number, in the same answer or in one more read. Of several
  records that hold one number, the last written is meant.
- `linkedMessageID` is a number too, so it is resolved through the message beside
  it in the answer, or with one read of that message.
- The owner's own message that is not confirmed yet keeps its record when the
  network gives it another time and place: same number, same text.
- A merged conversation's preview is stored under the member chat the message was
  sent in, where its history has it.

### Consequences

- Good, because nothing Beeper Desktop does to its local data can make one message
  of two.
- Good, because `rereadMessagesFrom` on the account fetches replaced messages
  again without importing the others twice. It reads a chat no further back than
  its first walk did.
- Bad, because a page of history now costs one to three record reads, and a reply
  to an older message costs one more Beeper call.
- Bad, because a replaced message that something cited cannot be told apart: the
  record holds the newer message, and the older one comes back under a new id.
- Bad, because the newer message keeps the creation time of the record it
  replaced. A reader that goes by creation time has to read it once by its `at`.
- Bad, because the messages an earlier version stored twice stay stored twice.
- Bad, because the deletion of the first message stored from a new or rebuilt
  Desktop is not mirrored: no earlier record vouches for its number.

### Confirmation

`internal/providertest/beeper_ids_test.go`, over a Beeper Desktop that is rebuilt
between two walks.
