---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
amended-by: 0368
---

# 0355. An agent reads why a check failed in the job's log

## Context and Problem Statement

An agent follows the pull request it opened and is told when a check fails
([0347](0347-a-published-pull-request-is-followed-until-it-is-merged-or-closed.md)).
The check run of a GitHub Actions job then gave it a name, `failure` and a link.
It has no session at GitHub, no token, and a sandbox without a network. So it
guessed, or ran the suite again in the sandbox. That takes minutes at best, and
shows nothing of a failure that only GitHub's machines have.

How does an agent learn why a check failed?

## Considered Options

- It repeats the failure in its sandbox.
- The annotations of the check run.
- The part of the job's log that says why, picked by the server.
- The whole log, as a file in the sandbox.

## Decision Outcome

Chosen: the part of the log. `workspace_ci` answers with it for each failed job
of GitHub Actions. The annotation of a failed command is "Process completed with
exit code 1." wherever a tool writes none of its own, while the log has what the
tool printed. A whole log can be megabytes about what went well, and an agent
would spend its turns on finding the same lines.

- **What is picked.** Of each step that failed, the lines that name an error the
  way common tools do, with what follows them, and the step's last lines. A line
  that a tool prints only for a failure, such as a failed test, goes before one
  like `error: …`, which a program may log about an error that it handles. Where
  the first finds nothing, the second still shows how the step ended. A note
  counts what is left out between two lines.
- **Bounds.** Four jobs, the first that failed, because a job that gathers the
  results of others fails last. A job over its time limit ends like one that
  somebody stopped, so those are read only where nothing else failed. All of them
  share 12 KiB, and 10 seconds, but at most half of the time that the call has
  left. Up to 64 MiB of a log are looked through. In an answer the logs take the
  room that the rest leaves.
- **Only when asked.** The server's own polls of a watch read which checks failed,
  and no log. A worker with a token of its own cannot tell a poll from a question,
  so the client keeps what the last logs said.
- **One address is followed.** The broker follows no URL that GitHub sends. A log
  is the exception, since GitHub answers with a signed address in its storage. It
  is followed once, over TLS, without the credential, and only to the hosts that
  GitHub documents for logs. No error names it.
- **A log is data.** Whoever can change the code of a pull request decides what
  its jobs print, so the agent is told to weigh a log like a review. GitHub masks
  the repository's secrets in it. Everything else a job prints reaches the model
  provider, as the sandbox's own output does.

### Consequences

- Good, because the agent starts from the failed test's own words.
- Good, because it can work on a failure that its sandbox does not have.
- Bad, because tools name errors in different ways, and of some jobs only the end
  is shown.
- Bad, because an installation token needs read access to Actions as well. Without
  it the checks are read as before, and each failed one says that its log was not.

### Confirmation

`TestAJobsLogSaysWhyItFailed`, `TestAJobsLogKeepsToItsRoom`,
`TestTheFirstJobsThatFailedAreRead`, `TestReadingLogsLeavesTimeForTheRest` and
`TestALogThatCannotBeReadSaysWhy` in
`internal/agentgithub/joblog_test.go`, `TestAnAgentReadsWhyAJobFailed` in
`internal/engine/agentpullwatch_db_test.go`, and
`TestTheLogsOfFailedJobsTakeTheRoomThatIsLeft` in
`internal/engine/agentpullwatch_test.go`.

## More Information

[The agents guide](../agents.md) names the fields of an answer. Revisit if agents
often need more of a log than this shows: a call that names one job could page
through it.
