---
status: accepted
date: 2026-12-23
decision-makers: George Antoniadis
---

# 0354. A person may publish a draft whose check has not passed

## Context and Problem Statement

An agent's draft of a repository went to GitHub only once the sandbox's check
had passed on that revision. The worker refused any other draft, and so did the
server. In a large repository the check took 45 minutes for a change of a few
lines. Its person wanted the pull request, had CI to test it, and could not have
it.

What must be true of a draft before it goes out?

## Considered Options

- Its check passed on this revision.
- Its person approved this revision, and the approval says what the check came
  to.
- The same, with an argument by which the agent asks for an unchecked one.
- The first rule, with a faster check.

## Decision Outcome

Chosen: the approval, which says what the check came to. Every publication waits
for the person who asked for the work, no standing consent covers it, and the
worker compares the approved text with the draft byte for byte. That keeps an
unwanted change away from GitHub. The check says how good a change is, which its
person may judge, and a pull request merges nothing.

- **What the approval says.** The review names the check's outcome in its header
  and tells three cases apart: it passed, it failed, or it has not run to its
  end. The first two name the SHA-256 of the output. A check that its limit of
  time or memory killed did not reach its end. A proposal whose outcome and
  digest do not fit is refused before GitHub is asked. A client puts the case in
  words beside the decision.
- **No argument for it.** The worker computes the header. An argument would be
  the agent's own word for the same thing.
- **Not while something runs in the background.** The end of a check changes the
  review, and the worker leaves a busy draft alone. So the server asks for no
  approval then, and tells the agent to wait or to cancel.
- **What the agent is told.** To check first, to ask for an unchecked pull
  request only if its person wants one, and to say in the description what was
  not tested.

A faster check is worth having and answers another question. Any check can take
longer than its person wants to wait, or fail over something that the change did
not touch.

### Consequences

- Good, because a person gets the pull request when they ask for it, and CI
  tests it.
- Good, because a change that fails can be shown to others.
- Bad, because CI may be the first to find what the sandbox would have found,
  and each finding costs the agent another round.
- Bad, because words beside the decision now carry what a refusal did. Somebody
  who reads past them publishes an untested change.

### Confirmation

`TestADraftWhoseCheckHasNotPassedIsPublished` and
`TestADraftIsNotPublishedWhileItsCheckRuns` in
`cmd/substrate-sandbox/unchecked_test.go`,
`TestAProposalSaysWhatItsCheckCameTo` in
`internal/agentgithub/directory_test.go`, and
`TestNoPublicationIsAskedForWhileItsDraftIsBusy` in
`internal/engine/agentworkspace_db_test.go`.

## More Information

[The sandbox guide](../agent-sandbox.md) describes a publication and its review.
Revisit if a publication is ever to run under standing consent.
