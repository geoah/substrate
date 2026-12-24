---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
amended-by: 0372
---

# 0359. The reviewer reads the draft of the agent that calls it

## Context and Problem Statement

Moss asks `assistant/reviewer` for a second opinion on a change before it asks
to publish. The reviewer had no tools and judged the text it was given. A change
of a thousand lines does not fit such a message, so it got excerpts: what its
caller had thought of already.

A sandbox draft belongs to one conversation and one agent, and its key is made
from both. No other agent can open it. A grant of its own would only have given
the reviewer a draft of its own, with nothing in it.

How does a reviewer see the change it judges?

## Considered Options

- The engine lets it read its caller's draft.
- The caller pastes the whole patch into the call.
- The engine adds the patch to the call.
- As before, with better excerpts.

## Decision Outcome

Chosen: it reads its caller's draft. The shipped reviewer declares
`workspace_status`, `workspace_diff`, `workspace_read` and `workspace_search`,
and the engine sends these calls to the draft of the thread and agent that
called it. A patch, whoever adds it, shows neither the code around a change nor
what else calls it, and that is where the faults are that its author missed. A
long one would also stay in the caller's context.

Of a sandbox the reviewer holds what its caller holds there, on the same terms,
cut to these four tools. So whatever it finds, its caller could have told it. A
grant of its own would be one more thing to set up for each sandbox and decide
nothing, and the engine ignores one. A tool that its caller lacks is missing for
the reviewer, and the end of the caller's grant ends both.

The caller is the stored `parent` of the reviewer's thread, which only the
engine sets. An approved read, which runs in a loop of its own, and a thread
that goes on by itself find the same draft through it. A run that no agent
called has no tools.

The engine refuses the reviewer every other sandbox tool, whatever its
declaration says, because the call would act on a draft that is not its own. Its
reads leave no mark in the history of that draft.

All this holds for the shipped reviewer alone, as a draft for each thread does
for the shipped helper.

### Consequences

- Good, because the review is of the change itself, with the code around it.
- Good, because a sandbox needs no new setup.
- Bad, because the caller has to leave its draft alone until the review is in. An
  edit advances the revision, and the next read of the old one is refused.
- Bad, because a worker hands out each folder's guide once for a draft. One that
  a read of the reviewer brings is not sent to its caller again, and one that its
  caller had is not sent to the reviewer, which has to open it.
- Bad, because a review takes up to 16 model calls where it took one or two. They
  count against its caller's daily cap, as every sub-agent's do.

### Confirmation

`TestAReviewReadsTheDraftOfItsCaller`, `TestAReviewHoldsWhatItsCallerHolds`,
`TestAReviewOnlyReads`, `TestAnApprovedReadOfAReviewIsForTheCallersDraft` and
`TestAReviewForAHelperReadsTheHelpersDraft` in `internal/engine`.

## More Information

[The sandbox guide](../agent-sandbox.md#plan-delegate-and-review) describes
helpers and the reviewer.
