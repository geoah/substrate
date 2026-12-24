---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0371. A decline may say what should change

## Context and Problem Statement

[0254](0254-an-agents-call-of-a-function-that-declares-approval-waits-for-the-owner-in-chat.md)
lets the owner approve or decline a call, by the approval's state alone. Often
the owner wants the call, but not as it stands: another recipient, a smaller
pull request. They decline, the agent takes its turn on a bare no and guesses or
stops, and only then can they write what they meant. That is two turns for one
answer.

How does the owner say what should change?

## Considered Options

- The approval takes the owner's words in the write that declines it.
- The Console declines and then sends a chat message by itself.
- A third decision beside yes and no, "ask for changes".
- The owner edits the call's arguments and approves the result.

## Decision Outcome

Chosen: the approval takes the words, in an optional `reason` of up to 2,000
characters. One write is one turn. A decline and a message are two, and the
first may have ended before the second arrives. A third state would do what a no
with words does, and every client would have to learn it. Edited arguments fit a
short field, not a patch, and the agent would not learn why.

- **Only the hand that declines writes them**, in that write: the hands of 0254
  and [0195](0195-an-app-talks-to-agents-decides-their-requests-and-tails-the-feed-it-reads.md).
  Words with a yes, before the decision or after it are refused, and so are those
  of an agent, a function or a trigger. An accepted change request and an applied file of
  somebody else may not carry them either, because the person who accepts did
  not write them.
- **The agent reads them as what the owner says.** The message that reports the
  outcome holds them in `ownerSaid`, with a line that says whose words they are.
  It is held to the person who declined and to their app, as a message of theirs
  would be
  ([0276](0276-one-check-holds-every-hand-that-writes-and-one-list-names-the-control-kinds.md)):
  the words bring no more trust and no less. A summary and a handoff keep them as
  they keep messages.
- **The agent is told what to do with a no.** With words, it follows them and
  asks again. Without, it does not repeat the call.
- **A no without words stays possible**, and changes nothing else. A spoken no
  has none.

### Consequences

- Good, because a correction takes one turn, and the approval keeps it.
- Good, because a client that only knows the state still works.
- Bad, because a plain no in the Console takes two presses.
- Bad, because the words stand in the approval and in the conversation. Deleting
  one leaves the other.

### Confirmation

`TestTheWordsOfADeclineAreWrittenWithItByItsHand`,
`TestADeclineWithWordsReachesTheAgentInOneRun`,
`TestTheWordsOfADeclineOutliveARestart`,
`TestTheWordsOfADeclineAreHeldToWhoSaidThem` and
`TestASummaryKeepsWhatTheOwnerSaidWithANo` in `internal/engine`,
`TestAnAppDeclinesACallWithItsPersonsWords` in `internal/api`, and "declining" in
the Console's `approval-card.test.tsx`.

## More Information

[Approvals](../agents.md#approvals) is the reference.
