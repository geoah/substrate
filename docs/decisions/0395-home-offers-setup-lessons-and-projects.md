---
status: accepted
date: 2027-01-01
decision-makers: George Antoniadis
---

# 0395. Home offers setup, lessons and projects

## Context and Problem Statement

A new repository has no recent conversations or collections of its own.
The four summary cards tell the owner what is there, but give little
help choosing a first project. Someone who starts by keeping a list can
learn what a kind and a record are before choosing a chat model.

## Considered Options

- Keep recent conversations and collections on Home and put the guide
  on a separate welcome page.
- Start the guide on Home and open each step, lesson or project from there.

## Decision Outcome

Home keeps the four summary cards and open alerts. An optional checklist
invites the owner to set up Moss, build a collection and save a record.
The checklist reads progress from the repository so work done elsewhere
counts. The owner can hide it. **Learn by doing** and **Build with Moss**
stay available after setup because the next project may call for a new
skill. The owner reviews a proposed change before applying it.

This amends [0130](0130-the-console-serves-four-things-and-its-navigation-follows-them.md)
and [0148](0148-an-ongoing-problem-is-one-alert-record-written-under-the-callable-it-is-about.md)
on what Home offers even when no alert is open. Each alert still leads to
the page that explains it. The existing management pages remain available.

### Consequences

- Good, because the owner can start with an example without a model key
  and come back later to build with Moss.
- Bad, because Home loses the shortcuts to recent chats and collections.
  The owner resumes a chat in Agents and opens a collection from the
  sidebar or All data.

### Confirmation

`web/console/src/pages/home.test.tsx` checks progress, hiding the
checklist and reaching lessons and projects after setup.
`web/console/src/pages/getting-started/build.test.tsx` checks that a
proposal waits for Apply.
