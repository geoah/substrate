---
status: accepted
date: 2026-12-29
decision-makers: George Antoniadis
---

# 0911. A suggestion that was closed can wait again

## Context and Problem Statement

A suggested task waits as `proposed`. Once it was dismissed, ended by age or
closed as done, its only way back was `open`, which says that the owner took
it on. An app that wants to undo a wrong closing could therefore only turn a
suggestion into a task. And a suggestion put back is at once a candidate for
whatever closed it: its last word is as old as before, and the message a
check took for proof is still there.

## Considered Options

- Undo by writing a new suggestion with the old one's words.
- Allow `abandoned` and `done` to move back to `proposed`, and stamp when.
- Allow the two moves and leave each rule to work out that it happened.

## Decision Outcome

Chosen: the two moves with a stamp, because the task keeps its id, its
advice, its corrections and its steps, and because a state property carries
no mark of when it was set, so without the stamp no reader could tell a
suggestion that was put back from one that never left.

- `substrate.reamde.dev/tasks/task` version 9 declares `abandoned` to
  `proposed` and `done` to `proposed`. Both stamp the new optional
  `putBackAt`, and so does `abandoned` to `open`, which was allowed before.
- The patch names `completedAt: null` beside `status: proposed`, as the one
  that reopens a task does: a transition stamps a time and clears none.
- What closes suggestions takes nothing from before `putBackAt` as a reason
  to close one again. In the `today` package `fade` counts its quiet days
  from it, and `advise` refuses `settled` on a record that is not newer.

### Consequences

- Good, because an app undoes a closing with one patch.
- Bad, because a writer that forgets `completedAt: null` leaves a waiting
  suggestion with a completion time. Readers take the time only of a task
  that is `done`.
- Bad, because a rule outside this repository that closes suggestions has to
  read `putBackAt` itself.

### Confirmation

`TestTodayBodiesHoldTheirRules` puts suggestions back and runs `fade` and
`advise` over them. `TestAClosedSuggestionWaitsAgain` holds the two moves and
the three stamps in the package's declaration.

## More Information

The [`tasks` package](../../apps/tasks/package/README.md) and
[0247](0247-a-status-names-the-open-states-a-record-waits-in-until-its-owner-accepts-it.md),
which gave a status the states a suggestion waits in.
