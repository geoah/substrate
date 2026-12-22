---
status: accepted
date: 2026-12-22
decision-makers: George Antoniadis
---

# 0347. A published pull request is followed until it is merged or closed

## Context and Problem Statement

An agent that opened a pull request had to ask for its news with
`workspace_ci(watch: true)`, for four hours at most. Each poll went through
the sandbox worker and its draft, so the watch also ended when the draft
expired, when the worker was away and when GitHub failed to answer three
times. A pull request merged the next day was news to nobody: the plan stayed
open, and the person had to come back and say so.

What tells a conversation how its pull request goes, and until when?

## Considered Options

- The server follows every pull request an agent publishes, and reads GitHub
  itself.
- The agent asks for a watch each time, with longer limits.
- GitHub's webhooks tell the server.
- The worker follows the pull request and calls back.

## Decision Outcome

Chosen: the server follows every one, because the agent that needs the news
most is the one that did not think of asking for it. Webhooks need a public
address and a GitHub App that sends them, which a home server may have
neither of, and a lost delivery needs a poll to find it anyway. The worker
keeps a draft for a day and holds no GitHub credential.

- **What starts it.** Each publication starts the watch or renews it for
  another 14 days. A conversation has one watch for one pull request. It acts
  for whoever published last, so an app that publishes after a person does not
  go on under the person's rights. When the app may not read the checks, the
  watch ends and the answer says so.
- **What it reads.** GitHub, with the account and the grant that publishing
  used, checked again at each poll. The worker is asked only until it has
  confirmed the publication. The draft may then change, expire or close.
- **What it tells.** A failing check while others run, how the checks ended,
  a review or comment written since it began, a merge conflict, the merge, the
  closing. News that comes together is one message. The watch remembers what
  the conversation was told or has read itself, and tells nothing twice. It
  also tells of what an answer of `workspace_ci` had no room for. A base that
  moved on is no news until GitHub reports a conflict: a busy repository moves
  its base all day, and nothing is asked of the agent.
- **Whose words wake it.** Those of the repository's owners, members and
  collaborators, and of apps. Anybody writes on a public repository, and a run
  that a stranger starts spends the person's money on what the stranger asks
  for. An edit or a deletion is no news: some apps edit one comment on every
  push.
- **When it gives up.** After six hours in which GitHub answered nothing. An
  outage lasts hours, and a watch that ended in one was never started again.
  After its 14 days it reads once more, so that a merge on the last day is
  told.
- **What ends it early.** The person cancels it or deletes the conversation.
  Stopping a conversation ends its sandbox work and no longer the watch: the
  pull request still stands, and its news is there with the person's next
  message. A watch held to an app whose token is gone ends too, and says so in
  a message that starts no run.
- **What bounds it.** 6 pull requests in a conversation, 24 in a repository,
  4 read at once, every 30 seconds to 2 minutes while checks run and every 5
  to 15 minutes after. Each wake is a resume, so a stop, `resume: never`, the
  resume budget and the spend cap hold.

### Consequences

- Good, because an agent can finish its plan on the merge, days later, with
  nobody telling it.
- Good, because the agent neither polls nor remembers to ask.
- Bad, because each change starts a run over the whole conversation, whose
  cached prefix has long expired. A lively pull request costs money while the
  person is away, up to the daily spend cap.
- Bad, because a poll is 7 to 13 requests against the account's limit at
  GitHub, which publishing shares. A repository that follows all 24 while
  their checks run would reach it, and then waits as for an outage.
- Bad, because a stranger's useful remark waits until the agent or the person
  looks. Counting it in every message is all that is done about it. A member
  of an organization who keeps that private may count as a stranger, when the
  account that reads is not allowed to see the members.
- Bad, because a reading holds the newest 30 reviews, 30 comments and 50 line
  comments. When more than that arrive between two readings, the others are
  only counted.
- Bad, because an agent held to a token or a role keeps a use of the GitHub
  account for 14 days after its last publication.

### Confirmation

`internal/engine/agentpullwatch_test.go`, among them
`TestPullWatchTellsOnlyWhatIsNew`, and
`internal/engine/agentpullwatch_db_test.go`, among them
`TestPublishedPullRequestIsFollowedToItsMergeWithoutTheWorker`,
`TestPullWatchAsksTheWorkerUntilItHasConfirmed`,
`TestPublishingAnUpdateRenewsTheWatch`,
`TestPullWatchTellsOfAConflictThatOthersCaused`,
`TestPullWatchTellsOfWhatInsidersWriteFromNowOn`,
`TestPullWatchReadsOnceMoreWhenItsTimeIsOver`,
`TestPullWatchTellsWhatItsAnswerHadNoRoomFor`,
`TestPullWatchTellsWhatCameWhileGitHubWasAway`,
`TestAPullReviewStartsARun`,
`TestPullWatchIsHeldToWhoeverPublishedLast`,
`TestAPublicationThatMayNotReadItsChecksIsNotFollowed`,
`TestPullWatchThatLostItsAccessWaitsForThePerson` and
`TestPullWatchesAreBounded`. What a reading holds is confirmed by the
`TestChecks…` tests of `internal/agentgithub/directory_test.go`.

## More Information

Whose rules hold a watch is
[0276](0276-one-check-holds-every-hand-that-writes-and-one-list-names-the-control-kinds.md),
and how a job's end resumes a conversation is
[0200](0200-a-background-tool-returns-a-handle-and-its-result-resumes-the-thread.md).
Revisit the polling when a server knows an address GitHub can reach: a
webhook could then start the poll at once and leave the clock for what was
lost.
