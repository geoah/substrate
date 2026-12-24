---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0368. The end of a pull request brings the logs of its failed jobs

## Context and Problem Statement

A watch follows a pull request until it is merged or closed
([0347](0347-a-published-pull-request-is-followed-until-it-is-merged-or-closed.md)).
[0355](0355-an-agent-reads-why-a-check-failed-in-the-jobs-log.md) keeps logs out
of its polls: an agent that hears of a failed check asks `workspace_ci` for them.
After a merge the draft is gone, and often no worker can answer that question any
more. The agent then told its owner that a check had failed and not why, or
looked for the reason by hand.

How does an agent learn why checks failed on a pull request that has ended?

## Considered Options

- The message names the failed checks, and the agent asks for their logs.
- Every poll reads the logs.
- The poll that finds the pull request merged or closed reads them.

## Decision Outcome

Chosen: that last poll reads them, and its message holds them in `failedLogs`.
Asking later is not an option for every draft, and logs in every poll would cost
calls to GitHub and room in the conversation while the agent can still ask.

This amends one point of 0355, "Only when asked": the server's polls read no log
while the pull request is open, and the last one does. The rest of 0355 holds,
also for these logs: what is picked, how many jobs are read, which address is
followed, and that a log is data.

- **Bounds.** All logs in the message share 6 KiB, as the output of one command
  does. The checks and the logs together take at most half of the time that the
  poll has left.
- **The end is told in any case.** A log that cannot be read says why in its
  place. If the checks cannot be read, the message says that and has no counts.

### Consequences

- Good, because the agent can end its task with one message, and say which
  failure has nothing to do with the change.
- Bad, because the logs are read and sent to the model also where nobody wanted
  to know.
- Bad, because the message shows less of a log than `workspace_ci` does, and for
  some drafts nobody can ask for more.

### Confirmation

`TestAnEndedPullRequestIsReadWithItsChecks` in
`internal/agentgithub/joblog_test.go`,
`TestTheEventOfTheEndHasTheLogsOfFailedJobs` in
`internal/engine/agentpullwatch_test.go`, and
`TestTheMergeIsToldWithItsChecks` and `TestAnAgentReadsWhyAJobFailed`, which
holds that a poll of an open pull request reads no log, in
`internal/engine/agentpullwatch_db_test.go`.

## More Information

[The agents guide](../agents.md#following-a-pull-request) names the fields of the
message, and [the sandbox guide](../agent-sandbox.md#when-the-pull-request-is-merged)
says for which drafts `workspace_ci` still answers after a merge.
