---
status: accepted
date: 2026-12-29
decision-makers: George Antoniadis
---

# 0912. A check reads what was said after a suggestion, wherever it was said

## Context and Problem Statement

The `today` package checks each suggested task against a packet of records,
the answer of `evidence`. For a task made in a thread the packet held that
thread. An answer given anywhere else was not in it: the next message of a
chat with no threads, the transcript of the calendar event the task was made
from, the next meeting with the same people, the receipt that follows a
failed payment. The check then said that the suggestion still stood. A long
message was cut at its start, so the ask itself was often what was missing.
And `incomplete` named every cut, so a check called a suggestion unsure over
a part that had nothing to do with it.

## Considered Options

- Give the checker a query tool, and let it look.
- Extend the packet by fixed rules, in code, inside the read budget.
- Search every record for the task's words and pass on the best matches.

## Decision Outcome

Chosen: extend the packet by fixed rules, because the checker reads messages
written by strangers, and a model with a query tool could be told by one of
them what to read.

- A chat message of any provider whose row names its conversation is read
  with what was said there from two hours before it up to now. Of a long
  conversation the messages right after the ask, the owner's own next ones
  and the newest are kept.
- A task made from a calendar event is read as one made from that meeting's
  transcript, where there is one.
- `later` holds up to three passages of later meetings and up to three later
  mails. A meeting counts when one of the task's people, or half of those
  who were there, was in it, or when it is the next of its series. A mail
  counts when it is from the same sender and has the same subject, or a
  telling word of that subject or of the task's name in its own. A mail
  whose subject names another number does not: "node 5" is not "node 3",
  and "#467" is not "#453".
- A long message is cut around the words the task quotes, the owner's name
  and the task's own words.
- `incomplete` names only what the verdict could rest on: the message the
  task was made from, or something said after it.
- A quote is compared with the record after spacing, case, commas, repeated
  words and the sounds of speech ("um") are set aside on both sides.

An entry of `later` may settle a suggestion, with the line quoted, unless
that line or its mail names only changes the task is not about. It never
settles a task the owner took on.

### Consequences

- Good, because a suggestion answered in another place is found over.
- Good, because the checker still reads only what code chose for one task.
- Bad, because a packet costs more reads and is about a third longer.
- Bad, because in a busy conversation of some weeks the middle is left out,
  and the packet says so.
- Bad, because a transcript often misspells a name or a term, and a passage
  is found by words. Such an answer is still missed.

### Confirmation

`TestTodayBodiesHoldTheirRules` runs `evidence` and `advise` over a chat, a
meeting, a later meeting, a later mail, a long message and an incomplete
thread, and holds the packet to its limits.

## More Information

The limits are in the header of
[`evidence.yaml`](../../kinds/substrate.reamde.dev/today/evidence.yaml).
Revisit if a provider mirrors chats without naming the conversation.
