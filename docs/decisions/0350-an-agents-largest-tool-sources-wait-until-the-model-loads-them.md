---
status: accepted
date: 2026-12-22
decision-makers: George Antoniadis
amended-by: 0351
---

# 0350. An agent's largest tool sources wait until the model loads them

## Context and Problem Statement

Every request of a run carries the cards of its tools: names, descriptions and
argument schemas. An agent that takes whatever its repository offers pays for
all of them on every turn, and most chats use a few. In one large repository
they were more than half of the 46,000 tokens that a chat sent before its first
word.
[0198](0198-a-bundle-offers-its-functions-and-an-agent-takes-them-by-pattern.md)
names this as a cost of its choice. Connected servers were bounded by a count,
so nineteen tools with long schemas went out whole, and one tool more than 32
put every server behind a search.

Which cards does a request carry, and how does the model reach the rest?

## Considered Options

- The largest sources wait as names in the system prompt, and a tool loads
  their cards.
- Every tool that a pattern takes waits.
- What the agent used lately is sent, and the rest waits.
- One tool that calls any other by name, with the arguments inside its own.
- The tool search that Anthropic runs on its side.

## Decision Outcome

Chosen: the largest sources wait. Their tools are listed in the system prompt,
and `load_tools` brings the cards that a request needs.

**What waits.** A source is a package or a connected server. What the agent
names is always sent, and so is the sandbox its conversation works in. The
sources that a pattern reaches are sent from the smallest to the largest, up to
32 KiB of cards. Connected servers also stay within 32 tools together. A source
waits as a whole, because half of a server's tools read as all of them.

A load costs a turn, and some agents have six. A small source costs less than
the turn that would load it, so not everything waits. What was used lately
differs between runs, which would move the cached prefix, and a tool nobody has
used yet would stay hidden.

**The list.** The system prompt names the waiting tools, each with the first
sentence of its description. With only a search, a model has to guess that a
tool exists. A very long list gives bare names at its end, then their number,
and a query of `load_tools` finds the rest. The list depends only on what the
agent may use, so loading a tool changes no byte of it.

**Loading.** The answer of `load_tools` says what it loaded, and the next
request takes its cards from the answers in its messages. Nothing else is
stored. So a later run of the conversation has the same tools, and once
compaction folds an answer away its tools wait again.

A waiting tool keeps its name, its grant, its review and its permissions. A
call before the load is refused, since its arguments could only be a guess. One
tool that calls the others would hide each call's name and arguments from the
schema, from review and from the transcript.

**On the wire.** At Anthropic's own endpoint a loaded card is marked
`defer_loading`, and the result refers to it. The model reads the card there,
and the cached prompt before it stays. That is the client's half of Anthropic's
tool search. Its other half, the search on their side, exists on one wire
alone, and the list answers the same need on all of them. An older model
refuses the marked card, in words nothing promises. So a call with loaded cards
that is refused as invalid is made once more with ordinary ones. Every other
endpoint gets a loaded card after the others.

### Consequences

- Good, because a chat pays for the cards it uses, and a large provider no
  longer makes every turn of every agent dearer.
- Good, because a server is no longer hidden for having one tool too many
  beside others.
- Bad, because the first use of a waiting tool costs a turn and a tool call,
  out of the agent's budgets.
- Bad, because installing one source can make another wait. Naming a source in
  `toolsFrom` keeps it.
- Bad, because an endpoint other than Anthropic's writes the prompt to its
  cache again after each load.
- Bad, because the description of a remote tool now stands in the system
  prompt. It stood in the card before. The list says that it is data.

### Confirmation

`internal/engine/agenttoolcards_test.go`: `TestWhichToolCardsWait`,
`TestTheListOfWaitingTools`, `TestTheListOfWaitingToolsIsBounded`,
`TestLoadedCardsFollowTheConversation` and `TestLoadedCardsAreBounded`.
`internal/engine/agenttoolcards_db_test.go`:
`TestAWaitingFunctionIsLoadedCalledAndKeptDB` and
`TestAWaitingFunctionKeepsItsReviewDB`. `internal/llm/toolcards_test.go`:
`TestAnthropicShowsALoadedCardAtTheResultThatLoadsIt`,
`TestALoadedCardGoesOutPlainlyWhereReferencesAreUnknown` and
`TestAnthropicFallsBackWhereReferencesAreRefused`.

## More Information

This amends 0198: an offered function no longer costs every turn's prompt. Its
order, its precedence and its cap stay.
[Tools that wait](../agents.md#tools-that-wait) is the reference. Revisit the
32 KiB if loads become common in chats that always need the same source, and
the wires if another provider takes a card in the middle of a conversation.
