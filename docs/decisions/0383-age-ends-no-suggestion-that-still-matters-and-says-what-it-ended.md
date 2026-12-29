---
status: accepted
date: 2026-12-29
decision-makers: George Antoniadis
---

# 0383. Age ends no suggestion that still matters, and says what it ended

## Context and Problem Statement

`fade`, the `today` package's daily function, abandoned every suggested task
about which nothing new was said for seven days. It looked at neither the
task's priority nor what the check of the suggestion had found, so an urgent
suggestion that a check had called the owner's and still open that morning
went at night. Nothing recorded that age had ended it, so an app could
neither list those suggestions nor offer them back.

## Considered Options

- Raise the seven days to a longer number for everybody.
- Leave pressing suggestions and those a check says still stand, let the
  owner set the number, and record what age ended.
- Remove the rule, and leave every suggestion until it is answered.

## Decision Outcome

Chosen: leave what still matters, let the owner set the number, and record
what age ended, because the two facts that say a suggestion matters, its
priority and its `today/advice`, are already kept.

- A suggestion of priority `high` or `urgent` is not ended by age, and
  neither is one whose advice has the verdict `show`.
- Neither is one whose check could not tell for a reason that says nothing
  against it. `advise` writes why as `unsureWhy`: what it was made from is
  a pull request that is still open (`openpull`), not all of what was
  said about it could be read (`incomplete`), or what was read does not tell
  (`undecided`). Age ends the last alone. A check written before this
  decision says none of the three, and leaves its suggestion to the next
  check, about a day later.
- `quietDays` on `today/preference` is the number of days: 7 where nothing
  is set, 0 for never.
- What age ends says so on the suggestion's own advice, which is created
  where there is none: `fadedAt`, and `fadedAfterDays`, how many whole days
  nothing had been said. Both are written in the effects that abandon it.
- `fadedAt` stays when the suggestion is put back
  ([0384](0384-a-suggestion-that-was-closed-can-wait-again.md)), and age does
  not end that one again. Age is why a task is closed while it is abandoned
  and `fadedAt` is later than its `putBackAt`. Reopening it as a task stamps
  `putBackAt` as well, so one the owner drops after that is not listed.

### Consequences

- Good, because a suggestion the check stands behind stays until it is
  answered or its check says otherwise.
- Good, because an app can list what age ended and undo each with one write.
- Bad, because a check that says `show` by mistake now keeps a suggestion
  for as long as it repeats it. Each check is a new read.
- Bad, because each suggestion that stands is checked again about once a
  day, before any open task, under the checker's one daily limit of spend.
- Bad, because the version cannot be stepped back without losing what it
  recorded: a package without the properties is refused as a lossy change.
  The rule is switched off by its trigger, or by `quietDays` 0.
- Bad, because a reader of `today/advice` meets advice with neither a
  verdict nor a reason, where no check had read the suggestion.

### Confirmation

`TestTodayBodiesHoldTheirRules` runs `fade` over suggestions of each sort,
the owner's own number of days and a repository with no advice.
`TestTodayVersionEightIsAdditive` holds the properties.

## More Information

The rule and its history are in the header of
[`fade.yaml`](../../kinds/substrate.reamde.dev/today/fade.yaml). Revisit if
suggestions a check calls standing pile up unanswered.
