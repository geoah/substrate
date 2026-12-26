---
status: accepted
date: 2026-12-26
decision-makers: Substrate maintainers
---

# 0376. A window counts rows only when no kind can repeat

## Context and Problem Statement

[Decision 0134](0134-the-records-list-counts-its-filtered-set-on-request.md)
refuses every window count because computed occurrences have no stored
row. A client listing ordinary dated records must fetch every page just
to show a total ([#1921](https://github.com/geoah/substrate/issues/1921)).

## Considered Options

- Refuse every window count.
- Count stored rows only when none of the selected kinds can repeat.
- Expand every series across the window to count occurrences.

## Decision Outcome

Count stored rows in the page snapshot before the cursor when no selected
kind binds `core/recurring`. This amends only the window refusal in 0134.
A recurring kind can add computed rows, and expansion limits can prevent
an exact total. Refuse the count even when the kind currently has no series.

### Consequences

- A client can get an exact total for ordinary dated records in one read.
- Installing a recurring kind can make an unrestricted window refuse
  `count=1`. A client can name its kinds or retry without the count.

### Confirmation

`TestWindowCountBeforeTheCursorForNonRecurringKinds` and
`TestWindowRefusals` in `internal/api` cover both outcomes.
