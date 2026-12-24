---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0372. A sub-agent goes on after the owner's decision, and its caller hears once

## Context and Problem Statement

A call that waits for the owner does not hold the run that made it
([0254](0254-an-agents-call-of-a-function-that-declares-approval-waits-for-the-owner-in-chat.md)).
In a conversation that is enough: the outcome starts its next run. A sub-agent
has no next run. It ended with "waiting for approval", its caller took that for
its answer, and the outcome went to the conversation above. The approved call
ran, and nobody went on with the work. A helper that opens a sandbox stopped
this way at its first step.

Who goes on when the owner has decided, and what does the caller hear?

## Considered Options

- The call of the sub-agent stays a background job until the sub-agent is done.
- The outcome wakes the caller, which calls the sub-agent again by its thread.
- The sub-agent's run waits for the owner.
- A record for each job, which a runner takes up.

## Decision Outcome

Chosen: the call stays a job. One mechanism that exists
([0200](0200-a-background-tool-returns-a-handle-and-its-result-resumes-the-thread.md))
already gives a call its spend, its stop and its one report. To wake the caller
costs a run for every decision and leaves the next step to a model, which
repeated the work itself. A run that waits would hold its lease and its deadline
for days.

- **The job follows the sub-agent's thread.** The thread is open while a call of
  it waits for a decision or runs after one, while a check that it started runs
  in its sandbox, while a job of its own works, or while a run goes that a person
  started in it. The outcome goes into that
  thread. Once nothing is open and a row there is unread, the job runs the
  sub-agent again, with new budgets. It ends when nothing is left, with one
  `toolCompleted` row for the call that started it.
- **A run that goes on is held** to the people whose decision it starts from, as
  a conversation's is. The conversation's daily cap is asked before each run and
  charged for it. At the cap the thread and its conversation say that they wait.
- **The caller is told that it waits.** The result has the status `waiting`, the
  number of calls that wait for the owner, and a note: it goes on by itself,
  neither call it again nor do its part. A second call into the thread is refused
  until then.
- **A call in the foreground becomes a job** at that point. Before it, nothing
  changes for it.
- **A stop of the conversation ends the job**, and the sub-agent's thread is
  stopped with it. A later decision starts nothing.
- **A restart takes the job up again** from the tool row, which names the
  sub-agent's thread from the start. A run that the restart cut off still ends
  the job as interrupted. An operator's command that opens the repository runs
  nothing and leaves the job to the server.
- **At most four background sub-agents** of a conversation work or wait at a
  time. Nothing limited them before.
- **A sub-agent with `resume: never`** is not followed. Its outcome goes to the
  conversation, as it did.

Moss's helpers now start in the background, with the time for a change and its
checks. The reviewer
([0359](0359-the-reviewer-reads-the-draft-of-the-agent-that-calls-it.md)) stays
in the foreground. When a read of its waits, its caller leaves the draft alone
until the job ends.

### Consequences

- Good, because one decision of the owner is enough for the work to go on.
- Good, because every sub-agent, at every depth, goes the same way.
- Bad, because a card that nobody answers keeps its call working, and one of the
  four places taken, until it is decided or the conversation is stopped.
- Bad, because the outcome is no longer a row of the conversation. A client reads
  the approval's record to show it there.
- Bad, because each run after a decision has the sub-agent's whole budgets. Only
  the daily cap holds a chain of them.
- Bad, because a question or a proposed change of a sub-agent does not keep its
  call open. Its answer still goes on in the sub-agent's thread alone.

### Confirmation

`internal/engine/agentsubagentwait_db_test.go` holds the whole way with two
helpers, a decline, the restarts, the stops, the cap, the limit, depth 2, a
deleted thread and who a run is held to.

## More Information

[Background jobs](../agents.md#background-jobs) documents the behavior. Revisit
the last consequence when a sub-agent may ask the owner itself.
