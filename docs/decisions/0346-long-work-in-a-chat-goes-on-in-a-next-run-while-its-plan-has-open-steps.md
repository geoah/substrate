---
status: accepted
date: 2026-12-22
decision-makers: George Antoniadis
---

# 0346. Long work in a chat goes on in a next run while its plan has open steps

## Context and Problem Statement

A chat's run ends at its turns, its tool calls or its deadline, ten minutes
at most. Work larger than that ended in a last reply and waited for its
person to press Continue. A repository change of ordinary size needed two or
three presses, and a restart or a provider's outage ended it the same way.
The person asked once, and had to stay to see the work through.

What lets work go on with nobody watching, and what ends it?

## Considered Options

- The engine starts a next run while the agent's plan has a step it can do.
- A longer run: raise the ten minute ceiling and the turn limits.
- The agent asks for another run, with a tool or a scheduled follow-up.
- A job beside the chat, with a loop and a record of its own.

## Decision Outcome

Chosen: a next run, because the lease, the stop, the stream, the grants and
the spend check are all held to one run and are taken anew by the next, and
because a thread already resumes from a `system` row after a decision, an
answer or a finished job. A longer run would hold all of these for as long as
the work takes, and a crash would lose more. An agent that has to ask for its
next run does not ask when it runs out, and a job would be a second loop.

- **The condition.** The agent saved a plan since the person's last message,
  and one of its steps is `pending` or `working`. The person sees that plan
  above the composer, so what keeps the work going is what they can read.
  Without one, the run ends with its last reply as before. An agent near its
  limits is told to save one, and its run ends once it has.
- **The row.** The settle writes `workContinued` in its own transaction and
  the thread resumes from it. Status and cause are what they always were, so
  a client that does not know the row shows an unfinished run and a
  Continue, and both still hold.
- **What bounds it.** 12 runs after one message of the person, three in a row
  that leave the plan as it was, a second crash in a row, and what bounds
  every resume: a stop, `resume: never`, the resume budget and the spend cap.
  `low` and `medium` effort and a chat that only plans are the person's own
  limits, and end where they did.
- **What ended the run.** A limit starts the next run at once. After the
  server's stop or a provider's outage the sweep starts it, once the wait the
  provider asked for is over. No run starts more than an hour after it was
  due: a repository opened days later does not wake old work. This amends
  [0317](0317-streamed-text-says-where-it-belongs-and-a-resumed-chat-run-streams.md),
  where nothing resumed a thread that a shutdown had settled `stopped`.
- **Where the plan is read.** It left the system prompt, which it changed in
  every run, so a provider's cached prefix ended there. The history holds the
  plan's last save, and a resumed run reads the plan once more at the end of
  its first request. That and the notices near a run's limits stay in the
  run's requests: a provider that signs an earlier turn's thinking checks it
  against what came before.
- **What a summary keeps.** Such work has no message of the person between its
  runs, so a compaction found no place to cut. It may now cut before one of
  the agent's own turns. Every summary, in any chat, ends with the last of
  what the person wrote in its range, word for word: summaries of summaries
  lose the request, and a message after the range may only steer it.
- **Whom the next run is held to.** The persons and apps the last run was held
  to. A decision or a job's end can start the next run in place of the row, and
  the run is held to its holders and to the row's.
- **When nothing starts.** A run refused before it opens, at the spend cap for
  one, writes nothing. So a client counts on a next run until five minutes
  after it was due, and then offers Continue.

### Consequences

- Good, because one request can carry a change from the first read to the
  last test, with the person free to leave.
- Good, because each run still settles, so a crash costs the call in flight
  and not the work.
- Bad, because an unattended chat can cost more: 12 runs, each with the
  agent's `high` limits. The daily spend cap is what bounds the money.
- Bad, because the plan now decides something. An agent that forgets to
  update it is stopped after three runs, and one that closes a step early
  ends early.
- Bad, because a call that the server's stop interrupted may have taken
  effect, and the next run is only told to check.
- Bad, because an outage longer than about six minutes, three tries of the
  sweep, still ends the work for the person to continue.

### Confirmation

`internal/engine/agentnextrun_db_test.go`, among them
`TestWorkGoesOnPastARunsTurnLimit`,
`TestWorkGoesOnPastARunsToolCallsAndDeadline`,
`TestAnEarlierRequestsPlanDoesNotKeepWorkGoing`,
`TestWorkWhosePlanStandsStillStops`, `TestWorkGoesOnABoundedNumberOfTimes`,
`TestAStopEndsWorkThatGoesOn`, `TestWorkGoesOnAfterARestart`,
`TestWorkGoesOnAfterAProvidersOutage`, `TestTheSweepStartsOnlyWhatIsDue`,
`TestARunToldToSaveItsPlanEndsOnceItHas`,
`TestAPlanThatEndsOnTheLastTurnGetsItsReply`,
`TestTheNextRunIsHeldToTheSamePersons`,
`TestWorkAfterACrashIsHeldToWhoJoinedItsRun` and
`TestAReportThatStartsTheNextRunKeepsWhoTheLastOneWasHeldTo`;
`TestCompactionCutsInsideWorkThatWentOnByItself`
(internal/engine/agentcompaction_test.go).

## More Information

The resume itself is
[0003](0003-notifies-is-the-one-resolution-primitive.md) and
[0200](0200-a-background-tool-returns-a-handle-and-its-result-resumes-the-thread.md);
the summary is
[0138](0138-a-compacted-thread-keeps-its-rows-and-replays-a-summary-message-over-the-range-it-covers.md).
Revisit when a run may outlive the process that serves it: a run that moves
between servers would not need to end at a restart.
