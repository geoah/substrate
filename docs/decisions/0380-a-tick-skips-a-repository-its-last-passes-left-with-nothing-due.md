---
status: accepted
date: 2026-12-26
decision-makers: George Antoniadis
---

# 0380. A tick skips a repository its last passes left with nothing due

## Context and Problem Statement

Every 5 seconds the dispatcher ran a whole pass over every repository. On one
where nothing had happened, the pass sent 37 statements to find nothing. A
server with 300 idle repositories sent about 2,000 statements a second.
[0378](0378-a-commit-asks-the-dispatcher-for-a-pass-and-the-tick-stays-behind-it.md)
lets a commit start its delivery and keeps the tick for everything else a pass
finds.

How does a tick over an idle repository cost nothing, with no due work found
later than a pass at every tick finds it?

## Considered Options

- Each part of the pass says what it left, held in memory against the commits
  since
- One statement per repository that reads the changelog's head and the next due
  time
- A longer tick, or a pass every Nth tick

## Decision Outcome

Chosen: each part says what it left. The statement would state a second time, in
SQL, what every part holds to be due, and the two would drift. A longer tick, and
a pass every Nth tick, find due work later.

- **A part of the pass speaks only for what it read whole**: nothing to do until
  a commit, or nothing before a time. One that failed, found work, or left work
  to another walk says nothing, and the next tick runs the pass.
- **A commit of this process takes back what every part said.** What the parts
  read is written in transactions that hold the changelog lock, and no other
  process writes to the repository
  ([0083](0083-a-repository-has-one-writer-and-a-second-is-refused-at-open.md)).
  A compaction, a rebuild and a writer lease taken back do the same.
- **A commit in doubt keeps the ticks running** until a later transaction held
  the changelog lock and committed: only then has the lost one ended.
- **A due time counts one tick early**, on the clock its part reads, and a clock
  that stepped back runs the pass.
- **A pass runs all the same after 60 skipped ticks**, five minutes of the
  default tick. No work is known to need it.

What a pass finds due, and what has the tick run:

| Work | What makes it due | What the gate has |
| --- | --- | --- |
| a record trigger behind the head, a replay | a commit | the commit |
| a trigger held at a spend cap or an allowance, or walked by a wake | its cursor or fire state stands behind | the lanes say nothing |
| a schedule's occurrence | a time | the rule's next occurrence |
| a trigger, package or setting changed | a commit | the commit |
| a webhook request in the spool | a file | the spool, read at each tick |
| a webhook request recorded and not settled | its row | the walk says nothing while a row stands |
| a temporary failure's retry | a time | the first retry's time; nothing said while a due one is held back |
| an agent delivery a restart interrupted | the open | the rerun's own state, read at each tick |
| a paged drain nobody owns | an hour untouched, or a commit | that time |
| a scheduled action, one cut short | a time, or a row that stands as running | the first `runAt`; nothing said while one runs |
| a workspace watch: check, end, cancel | a time, or a commit | the first of its times |
| an alert to raise, repeat or resolve | a commit, then the read at most a minute later, the failing window, the repeat interval | the next of those times |
| a restored or never opened repository | the open | nothing is said before the first passes |

### Consequences

- Good, because an idle repository's tick sends no statement and takes no slot of
  the dispatcher.
- Good, because a repository with work finds fewer passes ahead of it in the
  queue.
- Bad, because a new kind of due work has to say when it is due. A part that
  forgets is up to 60 ticks late.
- Bad, because a row changed by hand in the database is found by the next commit
  or after up to 60 ticks, where the next tick found it.

### Confirmation

`internal/engine/idletick_db_test.go`: each time a part knows has the tick before
it run, work held back has every tick run, and so do a commit, a commit in doubt,
a lease taken back, a rebuild and a clock that moved. A skipped tick sends no
statement. `cmd/substrated/dispatch_test.go`: an idle repository's tick starts no
pass and an ask still does.

## More Information

A part added to the pass takes an `idlePart` of its own
(`internal/engine/idletick.go`).
