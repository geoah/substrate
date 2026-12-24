---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0357. OpenAI's own endpoint is spoken to over the Responses API

## Context and Problem Statement

The `openai` wire speaks Chat Completions, which many gateways copy. OpenAI
switched GPT-5 off, and on Chat Completions its newer models take function
tools only without reasoning, or not at all. An agent with tools on an OpenAI
key then either fails or does not think. Tools and reasoning go together on
OpenAI's Responses API, which most gateways do not speak.

How does the server choose which API to call?

## Considered Options

- By the host of the provider row's `baseURL`.
- By the model's name.
- A wire or a setting of its own on the provider row.
- Keep Chat Completions and send `reasoningEffort: none`.

## Decision Outcome

Chosen: by the host. A `baseURL` on `api.openai.com`, or on a host that ends in
`.api.openai.com` (the regional ones), is sent `POST {baseURL}/responses` for
every model. Every other endpoint and the `azure` wire keep Chat Completions as
before. No row, setting or kind changes, so every repository that has an OpenAI
row is served by the upgrade of the binary alone.

A model's name says nothing about the endpoint: a gateway serves the same names
and may not have the Responses API. A setting of its own would be a second fact
that the URL already states, and every existing row would have to be edited.
`none` keeps one request shape, but it takes the reasoning from every agent
with tools, and some models do not take it.

The requests say `store: false`, because Responses otherwise keeps each one for
30 days. So the reasoning travels with the client: a reply's `output` items
come back encrypted and are sent again, unchanged, in the next request of the
same run. Tools are sent with `strict: false`, since no schema here is written
for strict mode.

### Consequences

- Good, because agents on OpenAI's current models have tools and reasoning.
- Good, because gateways see the same bytes as before.
- Bad, because one wire now has two request shapes, and two readers of replies.
- Bad, because a later run is not sent the reasoning of an earlier one, nor
  the `phase` that says which message was a remark and which the answer.
- Bad, because there are no reasoning summaries: OpenAI refuses them to an
  organization that it has not verified, so none are asked for.
- Bad, because a repository keeps the two `llm/model` records of GPT-5 and
  GPT-5 mini. The seed only writes. Their owner can delete them.

### Confirmation

`TestTheHostAloneChoosesTheResponsesAPI`,
`TestARowOnAnotherHostStillCallsChatCompletions`, `TestResponsesRequestBody`
and the other `TestResponses…` tests in
`internal/llm/openairesponses_test.go`.

## More Information

[The agents guide](../agents.md) says what a provider row does. Revisit if the
gateways that rows point at speak the Responses API.
