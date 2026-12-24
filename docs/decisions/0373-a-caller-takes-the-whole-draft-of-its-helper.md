---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0373. A caller takes the whole draft of its helper

## Context and Problem Statement

Moss gives independent parts of a task to `assistant/helper`. Each helper works
in a private draft of its own, whose key is made from its thread and agent. When
it has answered, its caller has words. No tool brings the changes over, so the
caller has to write them again from what the helper says. No agent can end the
helper's draft either, which keeps one of the worker's places until it expires.

How do a helper's changes reach the draft that is checked and published?

## Considered Options

- A tool takes the whole draft of a helper into its caller's.
- All helpers work in their caller's draft.
- The helper puts a patch into its reply, and the caller applies it.
- The caller picks files or hunks of the helper's draft.

## Decision Outcome

Chosen: `workspace_take`, which moves the whole draft or nothing. The worker has
both drafts on its disk, so it can move them without a model reading or writing
a line of them.

One draft for all would let two helpers edit under each other. Every edit
advances the revision and refuses the next one of the other, a check would run
on what somebody else is in the middle of, and no change could be told from
another's. A patch in the reply is as long as the change. It goes through two
models' contexts, is cut where it is too long, and arrives as well as it was
copied. Picking parts gives a state that nobody has looked at or checked, and
leaves a draft that somebody has to end. A caller that wants less takes all of
it and edits after that.

**What a change is.** The helper's changes are what differs from the commit that
its own draft stands on. Each file is merged three ways with the caller's, with
that commit's version between them. So the two drafts may stand on different
commits. Where a file does not fit, the caller gets the names and the helper's
hunks and nothing is taken: a model that finds conflict marks in its files
reads them as text.

**Whose draft.** The model names the helper's thread. The engine accepts one
that this run's own thread opened, of the shipped helper, for the same person,
in the same sandbox, and not running. It sends the worker the draft's scope in
`_from`, a field that a model may not set, and never the thread. The worker can
tell none of this and refuses a call without the field.

**No approval.** It is an edit of a private draft with content that was made in
the same sandbox under the same grant. It needs a card exactly where
`workspace_edit` does.

**The end of the helper's draft.** One rename commits a take: the caller's
checkpoint then selects a new checkout with the changes, and names the draft
that is in it by scope, task and revision. Until that rename both drafts are as
they were. From then on the helper's is a copy, and the worker removes it at
once or at its next round, unless it has another revision by then and so holds
later work.

### Consequences

- Good, because a change arrives as it was made, however long it is.
- Good, because a helper's draft frees its place on the worker when it is taken.
- Good, because a call whose answer was lost can be repeated.
- Bad, because a helper that is called again after the take starts a new draft on
  the newest base, without what it did before.
- Bad, because a draft with one file that does not fit brings none of the others
  until that file is settled.
- Bad, because an existing grant does not have the tool until its owner adds it.

### Confirmation

`TestTakeSurvivesAStop`, `TestTakeRefusesWhatDoesNotFit` and
`TestTakeRefusals` in the worker, and `TestOnlyTheDraftOfItsOwnHelperIsTaken`,
`TestATakeIsReviewedAsAnEditIs` and `TestTheHistoryOfATake` in the engine.

## More Information

[0359](0359-the-reviewer-reads-the-draft-of-the-agent-that-calls-it.md) has the
reviewer read its caller's draft instead of one of its own. How to use the tool
is in [agent-sandbox.md](../agent-sandbox.md#plan-delegate-and-review).
