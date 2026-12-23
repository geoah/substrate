---
status: accepted
date: 2026-12-23
decision-makers: George Antoniadis
---

# 0351. A new chat carries what most of its requests use

## Context and Problem Statement

A new chat with the shipped assistant sent 46,000 tokens in one large
repository before its first word. The cards that
[0350](0350-an-agents-largest-tool-sources-wait-until-the-model-loads-them.md)
lets wait brought that to 40,644. They were a little under half of the 46,000,
not more than half as 0350 says. The rest is spread over a kinds list with 181
lines, the assistant's own prompt and rules for work that most chats never do.

What does every chat have to carry, and where does the rest go?

## Considered Options

- Shorten each part, and keep one place where the model reads the rest.
- Drop the kinds list, or describe only the `primary` kinds.
- Rank tools and kinds by recent use, and send those at the top.
- Let the assistant's built-in tools wait as well.

## Decision Outcome

Chosen: shorten each part, and keep one place to read the rest.

| Part | Before | After | The rest is in |
| --- | --- | --- | --- |
| Kinds list | 9,400 | 4,200 | each kind's declaration |
| Cards of packages and servers | 12,000 | 3,100 | `load_tools` |
| List of waiting tools | 3,700 | 1,300 | a query of `load_tools` |
| The assistant's own prompt | 6,500 | 4,900 | the engine's `<sandbox>` block |

Tokens, in that repository. About 9,000 more are the built-in tools, the
owner's instructions and the engine's guidance, which stay.

**The kinds list.** One over 16 KiB gives each kind's name and the start of its
description, at most 60 characters and cut after a clause. A kind's purpose and
references are in its declaration, so an agent that cannot read declarations
keeps the full form. A model that saw only a list picked the kinds for 74
invented requests. The full list got all 74 right, this form 73, and names
alone 65. Describing only the `primary` kinds got 65 too, for three quarters of
the tokens.

**Cards.** 4 KiB of what a pattern takes is sent, instead of 32. Of 117 chats
in a month, 26 used a tool that waits now. An average card costs a new chat
about a quarter of the turn that loads it, so sending pays only for a tool that
every fourth chat calls. Speed is the other reason to send one, and the owner's
instructions say which tools they expect first. So a tool that a chat's
instructions name is sent, after what the agent itself names. A source with
more than eight waiting tools is listed by their names.

**Work in a sandbox.** How to open, check, publish and refresh a draft moved
from the assistant's prompt to a block of the engine's, and so did the rules for
a source image and for a desktop. A run reads the parts for the tools it holds.
A draft's rules are the long part, and most chats never need them. So a draft's
tools that would wait have one way in, `choose_sandbox`, which brings the rules
with them. `load_tools` neither lists nor loads them. The owner's other agents
get the same rules without repeating them.

Recent use differs between runs, so ranking by it would move the cached prompt,
and a tool nobody has used yet would stay hidden. The built-in tools stay
because the agent's declaration names them, and what it names is sent.

### Consequences

- Good, because a new chat costs about half, and so does each turn that reads
  the prompt back from the cache.
- Good, because an owner keeps a tool at hand by naming it in an instruction.
- Bad, because the first use of more tools costs a turn.
- Bad, because a chat that can choose a sandbox cannot call a draft's waiting
  tools without choosing, and it keeps the one it chose.
- Bad, because a model has to read a declaration before it follows a reference
  between kinds, where the long list showed them all.
- Bad, because a repository's list changes its form when it passes 16 KiB, and
  an agent's prompt that refers to the references in it is then wrong.

### Confirmation

`internal/engine/agentcatalogue_test.go`:
`TestALongKindsCatalogueIsShortWhereDeclarationsAreReadable` and
`TestKindsCatalogueBoundsItsSize`. `internal/engine/agenttoolcards_test.go`:
`TestWhichToolCardsWait`, `TestAToolTheOwnersInstructionsNameIsSent`,
`TestTheSandboxChoiceBringsTheToolsForADraft`,
`TestTheSandboxRulesFollowTheTools` and `TestTheListOfWaitingTools`.
`TestAgentOpensTheSandboxARequestNeeds` holds that the draft rules arrive with
the choice.

## More Information

This amends 0350 in what waits and how it is listed,
[0172](0172-an-agent-names-the-kinds-it-searches-and-its-prompt-lists-them.md)
in what a line of a long kinds list says, and
[0345](0345-an-agent-opens-the-sandbox-a-request-needs.md) in what reaches the
model with a chosen sandbox. The kinds were picked by one model, in nine runs
that each saw one form of the list. The references are
[Tools](../agents.md#tools) and
[Tools that wait](../agents.md#tools-that-wait). Revisit the 4 KiB if chats
load the same source again and again without an instruction that names it.
