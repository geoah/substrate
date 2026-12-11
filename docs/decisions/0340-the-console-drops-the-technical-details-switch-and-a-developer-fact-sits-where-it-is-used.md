---
status: accepted
date: 2026-12-11
decision-makers: George Antoniadis
---

# 0340. The console drops the Technical details switch, and a developer fact sits where it is used

## Context and Problem Statement

[0131](0131-the-console-writes-for-two-readers-behind-one-switch.md) gave
the console one per-person switch, **Technical details**, that every surface
read to add references, ids, tiers and YAML. The owner's review of the
console in PR #1636 found that turning it on made the pages unusable: every
surface grew its technical facts at once, layouts overflowed on a phone, and
the chat pages became walls of internals. Meanwhile the facts a developer
needs most (a record's YAML, a kind's definition, tokens) were only reachable
with the switch on.

## Considered Options

- Keep the switch, and fix each page so its technical rendering fits
- Drop the switch: the console always writes everyday copy, and each
  developer fact is placed once, behind a quiet control on the page it
  belongs to
- A separate developer area holding the technical pages

## Decision Outcome

Chosen: drop the switch. The console always renders the everyday voice
(`ConsolePreferencesProvider everyday` holds `useTechnicalDetails()` false
whatever a stored preference says), and the developer facts move to fixed
places: a record's `⋯` menu (View YAML, Copy reference) and its **Advanced**
tab (Connected to, Where it comes from, Merged, History, Record details); a
collection's `⋯` menu (View definition, Copy kind reference, Open package);
a "Show N supporting" toggle where supporting kinds were hidden; and
**Settings → Developer** for system kinds, API tokens and this server. The
hover card on every identity mark still carries the full reference
([0101](0101-a-kind-trait-or-callable-is-named-in-full-on-every-surface.md)).

Fixing every page for two renderings is the cost 0131 already named as its
Bad bullet, and the review showed it was not being paid. A separate area
would split one record's facts across two pages. Placing each fact once, on
the page that owns it, keeps one rendering per page and still leaves every
fact one click away.

### Consequences

- Good, because each surface has one rendering to write, test and fit on a
  phone.
- Good, because the facts a developer reaches for most are always one click
  away, with no setting to discover first.
- Bad, because a fact that only the switch showed and that no fixed place now
  carries (a changelog sequence number, a holding tier inline) is gone from
  the page until someone gives it a place.
- Bad, because `useTechnicalDetails()` and its technical branches stay in the
  code, always false, until they are removed surface by surface.

### Confirmation

`components/app-sidebar.test.tsx` asserts the repository menu carries no
Technical details control. The rest is held by review.

## More Information

Supersedes [0131](0131-the-console-writes-for-two-readers-behind-one-switch.md).
[The web console](../console.md) describes where each developer fact now
sits. Reopen trigger: a reader the everyday voice does not serve at all, such
as an operator's view of many repositories.
