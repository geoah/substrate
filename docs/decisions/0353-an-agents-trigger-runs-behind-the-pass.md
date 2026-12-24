---
status: accepted
date: 2026-12-23
decision-makers: George Antoniadis
---

# 0353. An agent's trigger runs behind the pass

## Context and Problem Statement

A repository has one dispatcher pass at a time, and its record lane runs one
trigger after another
([0147](0147-a-pass-runs-its-schedule-triggers-in-a-lane-beside-its-record-triggers.md)).
A trigger's 30 seconds bound its turn but not the delivery in hand, and one run
of an agent takes minutes. With a handful of busy agents a pass took many
minutes, and everything that has its turn once in a pass waited for it: the
functions of other triggers, the polls of followed pull requests and the
scheduled actions. A trigger whose backlog needed several passes ran hours late.

How can agents work for minutes without holding up the rest?

## Considered Options

- The triggers of agents take their turns behind the pass, in lanes of their own
- The record lane runs several triggers at once, as the schedule lane does
- One pass that runs the functions first and the agents after them

## Decision Outcome

Chosen: lanes behind the pass, the only option in which no other trigger waits
for the agent of one. A record lane with more workers still ends with its
slowest delivery, and a pass that runs its functions first makes the next one
wait for its agents.

- **The pass still finds the work.** It queues each trigger of an agent that has
  something to do and goes on. One that waits or works already is left alone.
- **Two queues for a repository**, record triggers and schedule triggers, since
  a schedule does not wait for records (0147). Each has up to
  `SUBSTRATE_TRIGGER_LANE_WORKERS` turns at work, the longest wait first.
- **A turn has the budget and the rules of one in a pass.** What it leaves over
  waits again behind the others. It reads its trigger when it begins: one that
  was turned off meanwhile, or whose package was disabled, does not run and
  keeps its cursor, and an edited one runs as it stands. One that names another
  agent or a function by then gets its turn from a later pass. When the server
  stops, the turns end with its passes.
- **One turn per trigger, and one per agent among the record triggers.** Two
  triggers of an agent often tell of one thing, and the second run is to see
  what the first one wrote. Schedule triggers of an agent could run side by side
  before and still can.
- **Slots of their own.** The agents of the process hold up to 16, which the
  scheduled follow-ups share. In the 16 of the passes
  ([0150](0150-a-schedule-lane-fires-its-due-triggers-in-parallel-one-fire-per-trigger.md))
  they would keep functions waiting again.

This amends 0147, where a pass returns once both lanes end, and 0150, where
every delivery holds one of 16 slots. Only the server's pass works like this.
`ProcessTriggers` keeps the agents in it for callers that wait for their work.

### Consequences

- Good, because a pass takes as long as its functions, however long an agent
  works, and a repository's agents work side by side instead of in turn.
- Bad, because a trigger that coalesces has its turns sooner and finds fewer
  changes of one record together, so its agent runs more often.
- Bad, because a function that calls an agent still holds the pass for as long
  as that agent works.
- Bad, because more runs are under way when a spend cap is reached, and the cap
  does not stop those.
- Bad, because the process may have twice as many deliveries at work.
- Bad, because what an agent writes reaches the triggers that listen to it with
  a later pass and no longer in the same one.

### Confirmation

`internal/engine/agentlanes_db_test.go`: a pass returns and delivers to
functions while agents hold their model calls; two record triggers of one agent
never work at once, and no more agents do than the lane has workers; a trigger
turned off or whose package is disabled while it waits does not run and parks
nothing; no turn begins once the server stops, and the one it cuts short is made
again after the start; agents at work leave the passes their slots.

## More Information

Revisit if the agents of one repository keep those of others waiting for a slot,
which would call for a share per repository.
