---
status: accepted
date: 2026-12-24
decision-makers: George Antoniadis
---

# 0358. A person's word starts the hour's resumes anew

## Context and Problem Statement

A resume is a paid turn that nobody asked for at that moment, so a thread takes
at most 20 in an hour
([0003](0003-notifies-is-the-one-resolution-primitive.md)). The count is of the
thread's `system` rows, one for each resolution.

An approved call reports in such a row, and what it started in the background
reports in another when it ends
([0200](0200-a-background-tool-returns-a-handle-and-its-result-resumes-the-thread.md),
[0254](0254-an-agents-call-of-a-function-that-declares-approval-waits-for-the-owner-in-chat.md)).
A chat that works in a sandbox asks for an approval at nearly every step. With
its person there and approving, it spent the 20 in half an hour. Then it stood
still, the outcome of the last command in it and nothing said, until rows left
the hour or the person thought of writing.

What should the bound count?

## Considered Options

- The resolutions since a person's last word on the thread.
- All of them, but for the reports of approved calls.
- As before, with a higher number.
- As before, and the chat says that it is held.

## Decision Outcome

Chosen: since a person's last word. The bound is there for what turns with
nobody present, a resume whose turn brings on the next resolution. That needs no
person. Where one has acted in between, the thread has not turned by itself.

A person's word is a message into a chat, which starts a turn anyway, or an
`llm/approval` they approved or declined. The `user` rows of any other thread
are its caller's, often an agent's, and count for nothing. Neither does an
answered question or a decided change request, which an agent may decide. The
hour stays the longest the count looks back, and the word is looked up only
when the hour holds more than 20.

Who may speak for the person starts the count anew too: an app they let write
into the chat or decide its approvals, and an agent whose `permissions.writes`
names `llm/message`, which no shipped package grants. The spending limits hold
what those keep going.

Leaving the reports of approved calls out would need every report to name the
approval behind it, also that of a command which ended minutes later. No higher
number fits either: at a step a minute an hour has 60, and a cycle would cost
three times as much. A chat that says it is held still stands still.

### Consequences

- Good, because a chat goes on for as long as its person approves its steps.
- Good, because a cycle still ends after 20 resumes.
- Bad, because an hour can hold more than 20 resumes of one thread, up to 20
  after each word.
- Bad, because a thread that is held says so only in the server's log.

### Confirmation

`TestAPersonsWordStartsTheHoursWakesAnew`,
`TestBackgroundJobResumeIsBounded` and
`TestReadPlanThreadReadsSeekTheRefsIndex` in `internal/engine`.

## More Information

[The agents guide](../agents.md#the-decision-loop) lists the bounds of a resume.
