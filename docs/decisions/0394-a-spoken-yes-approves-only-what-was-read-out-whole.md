---
status: proposed
date: 2026-12-29
decision-makers: George Antoniadis
---

# 0394. A spoken yes approves only what was read out whole

## Context and Problem Statement

In a voice chat the owner can answer a request for approval aloud. The server
took any sentence that held a yes as the answer: "Approve what?" and "never do
it" both approved. The voice model was given the first 160 characters of the
arguments and was asked to read them out briefly, so an owner could approve a
mail whose end they never heard. A request counted as announced from the moment
the model was asked to read it, so a yes to an earlier sentence approved it as
well.

## Considered Options

- No approval by voice, only on the card.
- Let the voice model decide whether a sentence was a yes.
- Read back what the server understood, and ask for a second yes.
- Take a yes only for a request that was read out whole, and only from a
  sentence that says nothing else.

## Decision Outcome

Chosen: the last one. It keeps a hands-free answer for short requests, and an
error costs the owner a repeated yes and not a sent mail.

- **The sentence.** Every word of it has to belong to a known yes ("go ahead",
  "approve it") or to polite words around it ("please", "okay", "thanks").
  Anything else is no answer and goes to the model as conversation. A no may
  stand in a longer sentence, because the agent can ask again.
- **The request.** The model gets the tool and its arguments whole, and has to
  leave nothing out. Arguments over 400 bytes, and every script, are for the
  card alone: the model says so, and a spoken yes is refused.
- **The moment.** A reply must start after the model received the request.
  The provider must finish the reply, and its audio must have had time to play
  before the person starts answering. A cut from either side, even while the
  last audio is buffered, makes the server ask for the whole request again.
  Only a fresh answer after that reading can approve it.
- **A question with options.** The sentence has to be the option, with words
  such as "the", "I'll take" or "please" around it. "Not the blue one" picks
  nothing.

A press on the card is the owner's own look at the request and stays as it was.

### Consequences

- Good, because a question about a request no longer grants it.
- Good, because the owner has heard, or has seen, everything that they approve.
- Bad, because a mail of a few sentences has to be approved on the card.
- Bad, because the words are in English. In another language only the card
  approves.
- Neutral, because the server cannot check that the model read everything. The
  limit keeps the text short enough to be read in one breath.

### Confirmation

`TestClassifySpokenDecision`, `TestSpokenAnswerNamesTheOption` and
`TestLongRequestsGoToTheCard` hold the sentences and the limit.
`TestVoiceApprovalMustFinishPlaying` covers both sources of an interruption,
buffered audio and a delayed request.

## More Information

[docs/api.md](../api.md#answers-by-voice). Which calls ask at all is decision
[0254](0254-an-agents-call-of-a-function-that-declares-approval-waits-for-the-owner-in-chat.md).
