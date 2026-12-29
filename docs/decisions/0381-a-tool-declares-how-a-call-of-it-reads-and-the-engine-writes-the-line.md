---
status: accepted
date: 2026-12-29
decision-makers: George Antoniadis
---

# 0381. A tool declares how a call of it reads, and the engine writes the line

## Context and Problem Statement

A chat shows each tool call as one line, such as "Searched tasks for
“milk”". Every client made that line itself. The console held the words of
the host functions and of the sandbox tools in two tables
(`web/console/src/lib/agent-chat.ts`, `sandbox.ts`), the Swift kit mirrors
the first, and an app with a server of its own needs a third. No table
knows a tool written after it: a function that searches the web read as
"Used web search", although its author knows that it searches the web for
`query`. Each client also decided for itself which arguments are safe to
show. Who says how a call reads, once, for every client and for tools that
do not exist yet?

## Considered Options

- One table in the shared chat package, which every client calls.
- The model says what a call is for, in an extra argument of every tool.
- The engine words a call when a client reads it.
- The tool declares how a call of it reads, and the engine writes the line
  when the call is made.

## Decision Outcome

Chosen: the tool declares it, and the engine writes it once. A function
declares `line`: an `icon` from a closed list, and one sentence in three
forms, `action`, `doing` and `done`, in which `{argument}` places a
top-level argument and `[brackets]` hold a phrase that goes when its
argument is missing. An agent that others call declares the same, over its one
argument, `{input}`. A remote MCP tool declares the same object under
`_meta["substrate.reamde.dev/line"]`. The engine renders the three forms
from the call's arguments before the call runs, stores them on the call's
`toolCalls` entry, and sends the same object on `toolStarted`, on
`toolFinished`, on the approval that holds the call and on the voice
progress frame. A client picks the form by the call's state, and by the state
of its approval for a call that was held. It may add what the result says,
such as how many were found, after the line.

**Three forms, because the row is written before the call ends.** A stored
call is never rewritten, so it carries what the call would do, is doing and
did, and the client chooses.

**A declared line shows only what its author placed.** The loader checks
it at apply
([0268](0268-a-new-declaration-key-raises-the-dialect-and-a-package-states-the-dialect-it-needs.md)):
each placeholder names a declared argument of a text or number type, one
outside brackets names a required argument, and each form is one line of at
most 100 characters. The engine shows text and numbers only: the first
line, without control characters, 60 characters of a value and 100 of a
line, and an address as its host. Nothing of a result is ever shown.

**A secret argument is never shown.** One is an argument whose schema says
`format: password` or `writeOnly`, itself or in a choice, or refers to another
schema. Discovery removes some of these marks from the schema that a model
gets, so the connection keeps the names of the marked arguments. Where the
marks are unknown, a tool that declares nothing shows its name alone.

**A tool that declares nothing still reads.** Its line is its title, or its
name in words, and its first text argument from a fixed list of names:
`Search meetings: “budget review”`.

**The engine words its own tools.** Every host function declares a line,
and the engine says `query`, `write`, `edit`, `propose`, `vocabulary`,
`schedule` and `threadtask` more closely from their arguments, with a
kind's declared label
([0117](0117-a-kind-may-declare-its-display-label.md)): a flat template
cannot read `input.properties` or let `op` choose the verb. A kind without a
label reads by its name split into known words, "calendar events" for
`calendarevent`. A sub-agent that declares nothing reads "Ask Helper" and the
first line of what it is asked.

**The line is for people.** It is not replayed to a model with the call. It is
stored, so an agent that may read messages or approvals reads it there. It
says nothing that the arguments beside it do not.

The shared table was rejected because each client in each language repeats
it, and none can know the tools of an installed package or of a remote
server. The model's own words were rejected because they cost tokens on
every call, are missing on every stored row, and are the model's claim and
not the author's. Wording at read was rejected because the records API
returns what is stored, and a line computed later changes when a
declaration does, so the live and the stored view of one call could differ.

### Consequences

- Good, because every client shows the same words, and a client needs no
  table for a tool it has never heard of.
- Good, because the author of a tool decides which arguments a line shows,
  and the loader checks the choice.
- Good, because a `toolFinished` event reads without the arguments of its
  `toolStarted`.
- Bad, because the key is vocabulary dialect 10: a repository this release
  opened is not opened by an older one.
- Bad, because a stored call grows by 100 to 350 bytes.
- Bad, because a call stored before has no line, so a client keeps a
  fallback: the same rules for the engine's tools and the name for the
  rest, and the console keeps its words for the sandbox tools of such calls.
- Neutral, because the app builder says "the program" for a call on an app's
  draft, whose record its owner never sees.
- Bad, because a remote server chooses its own words, as it chooses its
  tools' names and descriptions. They never lead an approval card, except
  those of the sandbox worker that ships with the substrate.

### Confirmation

`apps/kit/web/chat/cases/tool-lines.json` holds what each rule gives, and Go
and TypeScript both run it: `TestLineCasesRender` and `TestLineCasesPlain`
(`internal/vocabulary`), `TestToolLineCasesOfTheEngine` (`internal/engine`)
and `tool-line.test.ts` (the chat package).
`TestFunctionLineIsCheckedAtApply` holds the checks,
`TestEveryShippedToolOfAnAgentDeclaresALine` the shipped tree,
`TestEveryWorkToolDeclaresATitleAndALine` the sandbox worker,
`TestToolCallsCarryTheirLine` and `TestToolEventsCarryTheLine` the wire,
`TestDiscoveryKeepsATitleAndALine` the secret arguments of a remote tool, and
`TestALineIsNotReplayedToTheModel` the last rule.

## More Information

An approval keeps the line its owner read
([0254](0254-an-agents-call-of-a-function-that-declares-approval-waits-for-the-owner-in-chat.md)),
and the line is no part of what binds an approval to its function. Revisit
when lines are shown in a second language: a declaration then needs its
forms for each language, and the engine the reader's.
