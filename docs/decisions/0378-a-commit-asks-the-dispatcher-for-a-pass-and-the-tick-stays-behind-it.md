---
status: accepted
date: 2026-12-26
decision-makers: George Antoniadis
---

# 0378. A commit asks the dispatcher for a pass, and the tick stays behind it

## Context and Problem Statement

A record write that a record trigger matches waited for the dispatcher's next
tick, up to 5 seconds, before its function or agent ran. A function that takes
50 ms was seen after about 2.5 s on average, and each hop of a chain whose
triggers sort against it waited for a tick of its own.
[0182](0182-a-record-trigger-is-walked-by-one-caller-at-a-time.md) turned down
a wake that only asks the dispatcher for a pass, as the answer of the Sync now
verb. It did not ask whether every commit should.

How does a delivery start when its change commits, without a pass per write
and without any loop, retry or schedule running faster than its own limits?

## Considered Options

- A commit asks for a pass of its repository, coalesced, beside the tick
- A shorter tick
- A commit delivers the matching trigger itself

## Decision Outcome

Chosen: a commit asks. A shorter tick costs every idle repository its queries
more often and still waits. A delivery on the writer's goroutine makes the
writer wait, or needs the dispatcher's caps a second time.

- **The ask is a hint.** The cursor and the pass decide what runs. A lost ask
  (a commit in doubt, a process that dies after the commit, a trigger whose
  walk another caller holds) waits for the tick, which stays.
- **The engine asks only where a trigger may deliver.** Each pass publishes the
  record sources it loaded before it reads the changelog's head, and a commit is
  held against them in memory. A commit of a trigger or a declaration always
  asks, since it changes what there is to match.
- **One ask stands per repository**, and the pass it gets starts no sooner than
  250 ms after the repository's last one started. A repository still has one
  pass at a time, in the same queue and under the same caps.
- **The asked pass runs the record triggers alone.** What a tick paces keeps the
  tick's pace: schedules in arrears, retries, webhook resumes, alerts. Its
  schedule lane first looks after 5 seconds
  ([0147](0147-a-pass-runs-its-schedule-triggers-in-a-lane-beside-its-record-triggers.md)),
  and a tick that finds an asked pass running has its own right behind it.
- **An asked pass ends its record lane after 5 seconds**, plus the delivery in
  hand, and leaves a backlog to the tick's pass. Scheduled actions, workspace
  watches and retries run only there, so a backlog must not hold it back.
- **What the engine writes by itself does not ask**: a transaction of the system
  that names no change as its cause. The causal depth cap ends every loop that
  names one. An alert about a failing `*` trigger names none, and the trigger
  matches it.
- **A trigger that coalesces and runs an agent waits for the tick**, whether it
  names the agent or a function that may call one. Its changes are meant to
  collapse, and each run it made sooner would be one more run of a model.

The hold of 0182 stays as it is. An asked pass takes it as any pass does.

### Consequences

- Good, because a delivery starts within milliseconds of the commit in a
  repository that is not busy.
- Good, because an idle repository costs what it did.
- Bad, because a function's trigger that coalesces finds fewer changes of one
  record together and runs more often.
- Bad, because a loop that the depth cap ends reaches the cap in seconds and no
  longer in a minute, and one that leaves the server and comes back through the
  API or a webhook may go round four times a second and no longer once a tick.
- Bad, because a repository whose record lane works through a backlog still
  delivers a new change only when the walk reaches its trigger.

### Confirmation

`cmd/substrated/dispatchask_test.go`: an ask starts a pass with no tick; a
thousand in ten seconds start one per gap; one during a pass runs after it; a
tick beside a stream of commits keeps its own pass; none starts after the stop.
`internal/engine/triggerwork_db_test.go`: which commits ask, that an asked pass
fires no schedule, and that a coalescing agent waits.

## More Information

Revisit if a repository's record triggers wait on each other's backlogs, which
an ask does not change.
