---
status: accepted
date: 2026-12-23
decision-makers: George Antoniadis
---

# 0352. A run that ends with a reply is asked for its plan once more

## Context and Problem Statement

A person follows an agent's work in the plan it keeps in their conversation.
The engine's prompt tells the agent to save that plan before it replies or says
that the work is done. In two long conversations the agent reported finished
work all the same and left its steps `waiting` or `pending`, so the plan above
the composer said that more was to come.

How does the plan end where the work did?

## Considered Options

- The engine asks for the plan in a call of its own, after the reply.
- The engine asks before the reply.
- The engine closes the plan itself.
- More words in the prompt or on the tool's card.

## Decision Outcome

Chosen: a call after the reply. Only the reply shows that the agent is done, and
by then its words have reached the person, so nothing can ask before it without
holding them back. The engine cannot close a plan itself: it knows that a run
ended, and not whether a step still waits for a merge or a delivery. The words
are there already and were not followed.

- **When.** A chat's run that ended with a whole reply, where the agent did or
  was told anything since it saved a plan, and the plan it saved last is not
  finished. What started a run by itself, such as an approval or a job's end,
  counts as told.
- **When not.** Where another run is about to start and can save it: for a
  queued message, an open approval or question, a job or what a sandbox runs. A
  followed pull request does not count, since it can take days. Also not in a
  chat that only plans, or where the person reviews every write and would have
  to approve this one.
- **What is sent.** The run's last request, the reply and the question, so the
  provider reads all but the end from its cache. The first plan the answer saves
  is saved under the checks every call has. Nothing else in it is carried out.
- **What is kept.** The plan alone. The reply stays the conversation's last
  word, no later run reads the question, and no event tells of it. Its tokens
  and cost count in the thread's totals and the spend caps, and it is no turn.
- **What bounds it.** One call of at most a minute, before the run settles. A
  provider's failure, a refused save or an answer without one leaves the plan as
  it was, with a line in the server's log. A stop ends it and keeps the reply.

### Consequences

- Good, because a finished plan reads as finished, and an open one says what it
  waits for.
- Good, because work that a limit cut is asked for too, once a next run replies.
- Bad, because the run stays `running` for the seconds the call takes after the
  reply could be read, and a message sent meanwhile waits for it.
- Bad, because a conversation with an open plan pays for the call after every
  run that used a tool, also where that run was about something else.
- Bad, because the transcript does not show the call. What it cost is only in
  the totals.

### Confirmation

`internal/engine/agentplansettle_db_test.go`:
`TestAPlanLeftBehindIsSavedAfterTheReply`,
`TestAPlanThatNeedsNoSaveIsNotAskedFor`,
`TestOnlyASaveAfterTheWorkKeepsUpWithIt`,
`TestAResumedRunIsAskedForThePlan`, `TestAQueuedMessageGoesBeforeThePlan`,
`TestOnlyThePlanIsSavedAfterTheReply`,
`TestAStopWhileThePlanIsAskedForKeepsTheReply` and
`TestThePlanIsNotAskedForPastTheSandboxsModels`.

## More Information

What an open plan does for work that outlasts a run is
[0346](0346-long-work-in-a-chat-goes-on-in-a-next-run-while-its-plan-has-open-steps.md).
Revisit when a client can show that a run saves its plan after the reply, or
when models keep their plans without being asked.
