---
status: accepted
date: 2026-12-22
decision-makers: George Antoniadis
---

# 0349. A spend cap counts each hour's cost, and a run it refuses waits on its thread

## Context and Problem Statement

A daily spend cap added up the whole cost of every thread that finished within
the last 24 hours
([0149](0149-a-spend-cap-holds-an-agent-trigger-a-third-state-beside-running-and-parked.md)
names this as a cost of its choice). A chat of two weeks counted two weeks of
spend each time somebody wrote in it, so one short message could reach the cap
with money spent long ago.

The cap was also silent where nobody was asking. A chat's work goes on in a
next run by itself
([0346](0346-long-work-in-a-chat-goes-on-in-a-next-run-while-its-plan-has-open-steps.md)),
and so it does after an approval or a finished job. A cap refused such a run
and wrote nothing. The chat stopped without a reason, and raising the cap
started nothing.

How does a cap count only what was spent in its day, and what becomes of a run
that starts by itself and meets it?

## Considered Options

To count:

- What each clock hour cost, on the thread.
- A table of charges, one row for each model call.
- The cost a thread had when the day began, on the thread.

To wait:

- The limit, on the thread, and the sweep starts the run later.
- A system message in the transcript.
- A longer wait in the client, as before for a run that is late.

## Decision Outcome

Chosen: `llm/thread` keeps `hourlyCost`, what each clock hour added to its
`costUSD`, and `paused`, the limit that its next run waits at.

**Counting.** The write that raises a root thread's `costUSD` adds the
difference to the hour it is made in, and drops the hours that have left the
day. A cap adds these hours up over the threads. An hour counts until the
whole of it is a day old, so a cent counts for 24 to 25 hours and never for
less. A thread that has no hours yet counts all of its cost when it last
finished, and takes that hour with its next write.

A table of charges would be exact to the second, and a second place for what
the threads record: a rebuild, an import and an export would each have to
carry it. One number at the start of the day is wrong for a rolling day, which
starts anew each hour.

**A refusal names the cap.** It carries `limitKind`, which is `agent_cap`,
`repository_cap`, or `cap_unreadable` where the repository's cap is not a
number. It also carries `retryAt`, when enough hours have left the day for a
run to start. A cap of 0 has no such time. The fields are those of the
operator's allowance
([0235](0235-an-empty-key-on-an-operator-listed-provider-row-runs-on-the-operators-transport-under-a-daily-allowance.md)).

**A run that starts by itself waits.** Where any spend limit refuses it, the
cap or the allowance, the thread takes `paused` with the refusal's fields and
words. The sweep, every two minutes, starts the run once the limit lets it,
however long that takes. So a raised cap needs no message from anybody. The
thread's next `status` drops `paused`, whoever writes it: a run, a person's
message or a stop. So does a refusal for a reason that waiting does not end,
such as an agent that is gone.

One run then reads everything that came meanwhile, and is held to each sender
([0318](0318-a-message-sent-while-a-chat-turn-runs-joins-it-and-one-the-run-never-read-starts-the-next-turn.md)).
The sweep finds a report by its being newer than the thread's last run. One
that landed while that run worked is not, so a settle that leaves a report
unread writes `unreadSince`, and the sweep looks from there.

A message in the transcript would tell the model what is only true for now,
and each refusal would add one. A client cannot tell a late run from one that
a cap holds until tomorrow.

A message a person sends is refused at once, as before. They read the answer
and decide.

### Consequences

- Good, because an old chat costs a cap what its new turns cost.
- Good, because a chat says why it waits and until when, in every client, and
  goes on without its person.
- Bad, because `retryAt` holds only while nothing else is spent. A client says
  "around".
- Bad, because an hour is the finest a cap sees. Spend leaves the day up to an
  hour late.
- Bad, because work that waited overnight goes on in the morning on the files
  and records of the evening. A person who does not want it presses Stop.
- Bad, because several chats that wait at one cap start in one sweep, and can
  pass the cap together by what their runs spend, as runs that start together
  always could.
- Bad, because a sub-agent's thread that goes on as a run of its own keeps no
  hours: a cap counts it while it runs and not after. That was so before.

### Confirmation

`internal/engine/spend_db_test.go`: `TestAThreadKeepsWhatEachHourCost`,
`TestASpendCapCountsOnlyTheNewTurnOfAnOldChat`,
`TestAnOldChatCountsItsCostWhenItSpentIt`,
`TestSpendSumsRootThreadsByTheHour` and
`TestASpendCapForgetsSpendThatLeftTheWindow`.
`internal/engine/agentpause_db_test.go`: `TestWorkPausesAtASpendCapAndGoesOn`,
`TestAReportAndAQueuedMessagePauseAtASpendCap`,
`TestAReportFromBeforeTheSettleIsNotLostAtASpendCap`,
`TestARunThatStartsByItselfIsHeldToEverySenderItReads`,
`TestAPersonEndsAPause`, `TestAPauseEndsWithARunThatIsRefused`,
`TestAPauseSaysWhenItEnds` and `TestAThreadPausesAtTheOperatorsAllowance`.
`TestSpendCapRefusalAcrossTransports` (`internal/api`) holds the refusal's
fields.

## More Information

This amends 0149: what a cap counts, and what becomes of a refused run that
nobody waits for. A held trigger is unchanged. Revisit the hour if a cap gets
a shorter window than a day.
