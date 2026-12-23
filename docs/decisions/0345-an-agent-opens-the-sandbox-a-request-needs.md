---
status: accepted
date: 2026-12-22
decision-makers: George Antoniadis
amended-by: 0351
---

# 0345. An agent opens the sandbox a request needs

## Context and Problem Statement

A conversation works in at most one `llm/environment`, and only a person
could name it, before the first message. An environment that restricts its
models or checks out a private repository is offered to no other
conversation, so a chat opened without a choice had no workspace tools for
it. Asked to fix a bug in a repository it was granted, the agent answered
that this chat could not. The person had to know which sandbox a request
would need before asking, and start again when they had not chosen.

How does a conversation get the sandbox its request turns out to need?

## Considered Options

- The agent opens it with a tool, under every check a person's choice has.
- The agent asks, and the person picks from a card.
- The server matches the message to a repository before the run starts.
- Every granted sandbox's tools are offered in every chat.

## Decision Outcome

Chosen: the agent opens it with a tool, because the agent is what learns
which repository a request is about, often after reading a record or a pull
request, and because the choice grants nothing a check does not already
hold.

- **The tool.** `choose_sandbox` lists the environments this agent could be
  bound to now: enabled, connected, granted to it, with a worker that
  matches, and permitting the model the run is on. Each is named by its
  repository, base, editable directory and whether the agent can publish
  from it. It is offered while the thread has none and there is one to open.
- **The binding.** One call writes the thread's `environment` and
  `environmentBinding`, as a person's choice does, for the thread's
  lifetime. The checks run again at the call and at every model call and
  tool call after it. So the reason a restricted environment needed a
  selection still holds: nothing of it reaches a model it does not permit.
- **Work in progress.** Some environments need no choice, and a chat can
  open a draft in one before it chooses. Bound to another environment it
  could reach neither that draft nor a call there that waits for approval.
  So while it has either, no other environment can be chosen.
- **Whose turn.** Only one a person started. An app acting for them, a
  trigger, a sub-agent and a chat that only plans have no such tool. A
  person who chose an environment, or **No sandbox**, has decided, and the
  agent cannot change it.
- **Review.** Choosing runs nothing, contacts no worker and is not reviewed.
  Opening a draft, a command, a check and a publication each keep the review
  the person set for them.
- **What the model sees.** The sandbox's tools replace the tool, and the
  owner's instructions for the environment join the prompt, between the
  response that chose and the next model call.

An agent that works this way stops at the first review unless the person
picks **Auto** in every chat. So the owner may set the review an agent's new
chats start with (`autonomy` on its `llm/agentoverride`). Only a person
writes it, moves it to another agent, deletes or restores it. A message that
names a review wins, and a chat an app opens never starts with `auto`.

### Consequences

- Good, because a request names the work and not the machine it runs on.
- Good, because every run checks its environment in one place, whoever
  chose it, so a rule added there holds for both.
- Bad, because an agent can bind a conversation to the wrong repository, and
  the binding lasts. The person then starts a new chat.
- Bad, because the change of tools between two calls costs the prompt cache
  of that conversation once.
- Bad, because a chat that never needs a sandbox carries the list of them.
  It ends at 16, and says when there are more.

### Confirmation

`TestAgentOpensTheSandboxARequestNeeds`, `TestSandboxChoiceIsThePersonsOwn`,
`TestSandboxChoiceThatCannotBeStored`, `TestSandboxChoiceKeepsSearchedTools`
and `TestSandboxChoiceHoldsForAQueuedMessage`;
`TestNewChatStartsWithTheReviewItsOwnerChose` and
`TestOnlyTheOwnerChoosesTheStartingReview` (internal/engine).

## More Information

Whose work a thread is, and so whether a turn is the person's own, follows
[0276](0276-one-check-holds-every-hand-that-writes-and-one-list-names-the-control-kinds.md).
An approval card is
[0254](0254-an-agents-call-of-a-function-that-declares-approval-waits-for-the-owner-in-chat.md).
The setting lives on the record of
[0314](0314-an-owner-overrides-an-agents-budgets-and-the-operator-sets-each-repositorys-allowance.md).
