---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0356. A merge ends the draft of its pull request

## Context and Problem Statement

A conversation has one draft at a repository. It stays after the publication,
for what reviews and checks ask for, and lives for days or weeks on a worker
that keeps idle drafts. The conversation follows the pull request to its merge
([0347](0347-a-published-pull-request-is-followed-until-it-is-merged-or-closed.md)).
After that the draft is good for nothing: the broker never writes to a merged
pull request again.

It was in the way, though. `workspace_open` with a next goal answered that the
open task had to be closed first, and `workspace_close` needs an approval, which
a person then gave for something that they had merged. A conversation with a
draft in one sandbox cannot choose another. Each leftover takes one of the
worker's 16 places, and an operator cannot change a repository's check while
drafts from before it are there.

When does the draft of a merged pull request end?

## Considered Options

- The server has the worker discard it when it sees the merge.
- `workspace_open` replaces it when a next goal comes.
- The worker learns of the merge and shortens the deadline.
- As before: at its deadline, by an approved `workspace_close`, or when the
  worker is full.

## Decision Outcome

Chosen: the server ends it when it sees the merge. It is the one that knows: a
broker's worker holds no token, and hears of a pull request only when the agent
asks for its checks. Replacing the draft on the next `workspace_open` leaves the
other two problems, and a deadline of an hour is the same thing later.

- **The worker says whether the draft has more than its last publication.** The
  server calls `workspace_close` with `idleOnly`. The worker refuses while
  something runs, for a draft that was edited or checked since its publication,
  and for a publication that is not confirmed. A command that runs to its end and
  keeps nothing changes nothing, so a draft stays published through it, whether
  it passed or failed.
- **The merge must have that publication.** A person can merge while an update is
  on its way to the branch. The server asks the worker which commit it published
  last. It goes on if that is the merged head, or if GitHub finds it in the
  head's history, as after the button that updates a branch.
- **No approval.** The person decided when they merged, and everything in the
  draft is on the base branch. The policy of the connection still holds: one that
  denies `workspace_close` or `workspace_status` keeps the draft. The calls are
  held to whoever published, as every read of the watch is.
- **Only a merge.** A pull request that was closed without one may be taken up
  again in other words, so its draft stays and the agent asks.
- **One try.** A worker that is away, or too old to know `idleOnly`, keeps the
  draft until its deadline, as before. The message to the conversation says
  whether the draft ended. If it stays, the agent compares it with the pull
  request and tells the owner of what was not merged.

The draft's `llm/task` then has the phase `merged`, which the console shows as
"Merged". An owner can also end a published draft themselves, by the route that
ends any other idle draft, under the same check by the worker.

### Consequences

- Good, because one conversation can go from one change to the next without an
  approval that decides nothing.
- Good, because a merged pull request leaves nothing behind on the worker.
- Bad, because a draft that was checked once more after its publication, or in
  which a command was cancelled, stays until its deadline, though nothing in it
  is new.

### Confirmation

`TestAMergeEndsTheDraftOfItsPullRequest` and
`TestWorkspaceCloseOwnerCanEndAPublishedDraft` in `internal/engine`,
`TestContainsFollowsTheHistoryOfAHead` in `internal/agentgithub`, and
`TestWorktreeIdleCloseEndsAPublishedDraft` and `TestPreparedKeepAfterAPublication`
in `cmd/substrate-sandbox`.

## More Information

[The sandbox guide](../agent-sandbox.md#when-the-pull-request-is-merged) says what
ends a draft.
