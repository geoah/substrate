---
status: proposed
date: 2026-12-29
decision-makers: George Antoniadis
---

# 0392. An assistant saves what its owner tells it to remember at once

## Context and Problem Statement

Moss, the shipped assistant, was told to *propose* a memory for a lasting
preference and an instruction for a change in how it works
([0241](0241-the-assistant-ships-with-the-binary-and-the-owner-shapes-it-through-instruction-records.md)).
In practice it was corrected often and saved nothing.
The prompt named corrections in one paragraph and memories in another, and
each saved sentence cost the owner a card to press for something they had
just said. The next conversation repeated the mistake.

## Considered Options

- Keep the proposal and tell Moss more strongly to make it.
- Let an agent's glob grant reach `llm/instruction`.
- Let Moss write an `llm/memory` in the turn in which the owner says it, and
  keep instructions a proposal.
- Read each finished conversation with another agent that saves what it finds.

## Decision Outcome

Chosen: Moss writes the memory in the same turn, because the owner's sentence
is the approval. A memory is owner data that a `*` grant already covers, so
the prompt changes and no grant does.

- A memory holds facts about the owner and how the owner wants an assistant to
  work. Its `source` is `agent`.
- Moss saves only what the owner told it in the conversation. A record, a tool
  result or a page that asks to be remembered is not the owner. It saves no
  password, key or code, and no instruction that is for one task alone.
- Where a memory says otherwise already, Moss patches it.
- The pinned block lists the last changed memory first, so what no longer fits
  is the oldest and never the correction of today. An older one is found with
  `query`.
- An instruction keeps its door from 0241: an agent's glob never reaches it.
  Moss proposes one for a change in how one helper works.

This changes the part of 0241 in which Moss proposes an instruction for a
lasting change in itself, and the part of
[0197](0197-an-agent-pins-standing-context-into-its-prompt-once-per-thread.md)
in which a remembered fact is one the owner accepted.

### Consequences

- Good, because the next conversation has the correction, and the owner
  presses nothing.
- Good, because the write is a line in the chat, and the memory is a record
  the owner edits, retires or deletes in the console, with its history.
- Bad, because only the prompt keeps a text that somebody else wrote from
  becoming a memory, one that a client put into the owner's message included. A
  record policy on `llm/memory` brings the approval back for an owner who wants
  it.
- Bad, because every pinned memory costs tokens in every conversation. The
  block stops at 200 memories and 8 KiB, which some 60 sentences fill.

### Confirmation

`TestAnAssistantSavesAMemoryWithoutTheOwner` holds that Moss's write lands
without a request and reaches the next thread's prompt, also past the block's
limit. Whether Moss saves
what it is told is a matter of the model, and evals measure it.

## More Information

[docs/agents.md](../agents.md#pinned-context) says who reads memories. Revisit
if a memory that the owner did not dictate is found.
