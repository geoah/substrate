---
status: accepted
date: 2026-12-29
decision-makers: George Antoniadis
---

# 0386. A suggestion does not stand on an ask of somebody else

## Context and Problem Statement

A check may say that a suggestion stands (`show`) when it quotes the sentence
that makes it the owner's. `advise` compared that sentence with the record
and did not ask whom it speaks to, so "Ben, can you send the draft?" held up
a suggestion for the owner. An open tracker item was taken as proof that a
step still matters, even when nobody had changed it for months. In the other
direction the check dropped a mail from a monitoring program because the
mail asks for nothing, and dropped an open pull request.

Since [0383](0383-age-ends-no-suggestion-that-still-matters-and-says-what-it-ended.md)
age never ends a suggestion that a check calls standing, so a wrong `show`
now stays.

## Considered Options

- State the rules in the checker's prompt only.
- Hold them in `advise`, in code, and refuse the verdict.
- Hold them in `advise`, in code, and write `unsure` with the reason.

## Decision Outcome

Chosen: hold them in code and write `unsure` for the two that concern
`show`, because a refusal leaves the earlier advice in place, and because
the record does show something: whom it asks, or since when nothing changed.

- A `show` whose quoted sentence speaks to another person by tag or name, or
  whose message opens so, and which names the owner nowhere, is written as
  `unsure`. The name may open the sentence, end it after a comma, or stand
  right before the ask. A name the sentence only speaks of ("can you send
  Ben the draft") changes nothing, and neither does the sender's own. So is
  one that rests on a step a meeting's notes give to others. A direct
  message, a line of the owner's own and an ask that names nobody are left
  to the checker. In a mail to the owner alone only a tag counts.
- A `show` that rests on an open tracker item that nobody has changed for 30
  days is written as `unsure`, with the date of the last change. A comment
  counts as changed when its issue is. The rule holds for a task the owner
  took on too, from the last thing they said of it.
- A `drop` that quotes an alert, or whose origin is an open pull request, is
  refused. An alert is judged by its latest state, which may be a later mail.

### Consequences

- Good, because a suggestion for somebody else is open to age again.
- Bad, because a sentence that names one person and means everybody is
  called unsure. The owner still sees it, with whom it asks.
- Bad, because 30 days is one number for every tracker.

### Confirmation

`TestTodayBodiesHoldTheirRules` holds each rule, and beside it the case next
to it that must still stand.

## More Information

What the check reads is
[0385](0385-a-check-reads-what-was-said-after-a-suggestion-wherever-it-was-said.md).
