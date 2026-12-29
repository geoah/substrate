# The tasks package

Substrate Tasks' package: the owner's tasks and the task lists they are kept
in. The manifests are the YAML files beside this one, published under the
authority `substrate.reamde.dev`
([0214](../../../docs/decisions/0214-an-apps-approval-installs-published-packages-and-declare-and-the-agent-detail-are-retired.md),
[0221](../../../docs/decisions/0221-first-party-apps-publish-under-substrate-reamde-dev.md)):
the release builds each version's closure from them and lists it in the
site's authority document, the app's approval asks for the package as a
`package` detail at the version the build was written against, and the
server installs it from the document under this very name, the same in every
repository. The app applies nothing.

| File | Holds |
| --- | --- |
| `tasks.yaml` | the package document (its version) and the bundle document (`installs`, no `requires`) |
| `task.yaml` | `substrate.reamde.dev/tasks/task`: something to do |
| `list.yaml` | `substrate.reamde.dev/tasks/list`, labelled "Task list" |

`closures.lock.json`, each published version and its closure's sha256, is
written by the release when it first publishes the package, never by hand,
as [Workouts'](../../workouts/package/README.md) is.

**It is published.** The kinds are the publisher's: a repository installs
them as a `published` package, and the owner does not edit them; the records
are the owner's. An owner's token cannot apply these documents itself: a
token declares new packages only under its own repository's authority
([0210](../../../docs/decisions/0210-a-token-declares-new-packages-only-under-its-repositorys-authority.md)),
and the install through the catalog is the one door.

**Changing it.** A change ships as the next `version` in `tasks.yaml`, and
only additive changes (a new kind, a new optional property, a new enum
value, a new state): the server refuses a narrowing while live records hold
the old shape, and a published version never changes. A kind declares no
`indices`.

## Not the `tasks` sample

The repository ships a sample of the same name,
[`samples.substrate.reamde.dev/tasks`](../../../samples/tasks/bundle.yaml). The
two are different packages:

| | The sample | This package |
| --- | --- | --- |
| Lands as | `<the repository's authority>/tasks/task`: imported, a copy the owner edits | `substrate.reamde.dev/tasks/task`: installed, the same name everywhere |
| Comes with | `project`, `tasklog`, a Linear mapping; requires `people` and `scheduling` | `list`; requires nothing |
| Brought by | the owner, from the catalog or the console | Substrate Tasks' approval |

A repository that imported the sample and approved the app holds both, side
by side, and their records never mix: every surface names a kind by its full
reference (the console, the CLI, an agent's kinds list, the API's
`filter.kinds`), so `ada.example.com/tasks/task` and
`substrate.reamde.dev/tasks/task` never read as one. Nothing maps one onto
the other; an owner who wants their sample tasks in the app moves them with
ordinary writes.

The words are the sample's wherever the meaning is the same, so a reader
who knows one knows the other: `name` (the title), `description`, `url`,
`status` with its `completedAt` stamp, `priority` on the same ladder with the
same default, and `dueAt` through core's `temporal(point: dueAt)`. An app's
package cannot `require` the sample: a sample is imported under each
repository's own authority, so there is no published name to require.

## The shape

```text
task ──list (mustExist, onDelete: cascade)──► list
task ──parent (mustExist, onDelete: cascade)──► task
list ──parent (mustExist)──► list
task ──people (repeated, mustExist)──► substrate.reamde.dev/core/contact
task ──origin (any kind)──► the record it was made from
```

- **task**: something to do. Ids are lowercase UUIDv7s chosen on the device,
  so every outbox retry of a create is a PUT that lands the same row.
- **list**: a named list of tasks, such as Groceries. Ids are chosen by the
  writer; the app uses UUIDv7s too.
- A task with no `list` is in no list, which the app shows as its inbox. The
  inbox is not a record, so there is nothing to seed and nothing the owner
  can delete by mistake.

## Task

`substrate.reamde.dev/tasks/task`, purpose `primary`, title `{name}`, traits
`substrate.reamde.dev/core/temporal(point: dueAt)` and
`substrate.reamde.dev/core/lifecycle`.

| Property | Type | Why |
| --- | --- | --- |
| `name` | string, required | What to do, in one line. The sample's is optional only because its older tasks have none; requiring it later would be a narrowing. |
| `description` | markdown, `embed` | The details. Version 7 enables semantic embedding. |
| `url` | url | A link that goes with the task, as Reminders has. The sample's name and type. |
| `list` | reference to `list`, `mustExist`, `onDelete: cascade` | The task list it is in; absent for no list. |
| `position` | decimal | Its place among the tasks of its list, lowest first. |
| `dueDay` | date | The day it is due, on every task with a due date. |
| `dueAt` | the trait's datetime | The moment it is due, only when it is due at a time. |
| `priority` | enum, default `none` | none, low, medium, high, urgent: the sample's ladder. |
| `status` | state: `proposed`, `open`, `done`, `abandoned` | Born `open`; an agent's suggestion waits as `proposed`. |
| `completedAt` | datetime | Stamped by the move to `done`. |
| `putBackAt` | datetime | When it was last put back after it had been closed; stamped by the moves to `proposed` and by `abandoned` to `open`. Version 9. |
| `origin` | reference to any kind | The record the task was made from, such as a message or an issue. Version 3. |
| `originAt` | datetime | When what the task was made from was said or happened, where its maker knows it. Version 5. |
| `people` | repeated reference to `substrate.reamde.dev/core/contact`, `mustExist` | The people the task involves. Version 3. |
| `notBefore` | datetime | Hidden until then, for a task put off to tonight or next week. Version 4. |
| `deferrals` | int | How many times it was put off. Version 4. |
| `prioritySetBy` | enum: `owner`, `assistant`, `automation`, `api` | Who set the priority it has now; absent means the owner. Version 4. |
| `priorityReason` | string | Why, in one sentence from whoever set it. Version 4. |
| `priorityWas` | enum: `none`, `low`, `medium`, `high` | The priority it had before it was marked urgent. Version 4. |
| `urgentCheckedAt` | datetime | When the assistant looked at an urgent mark and agreed. Version 4. |
| `urgentHeldAt` | datetime | When the assistant looked at an urgent mark and thought it can wait. Version 4. |
| `urgentHeldReason` | string | Why it can wait, in one sentence. Version 4. |
| `parent` | reference to `task`, `mustExist`, `onDelete: cascade` | The task this one is a step of; absent for a task of its own. Version 6. |
| `artifacts` | repeated reference to any kind | The records this task acts on (such as a pull request, issue or document), separate from `origin`. Version 7. |

Notes:

- **Due: a day, or a moment.** Most tasks are due on a day, and a day has no
  instant (midnight in which zone?). So, as the Apple provider keeps an
  EKReminder (`dueDay` and `dueDate`), `dueDay` is the civil day and `dueAt`
  the moment, written only for a task due at a time. A timed task carries
  both, `dueDay` being the day of `dueAt` on the writer's clock, so "due by
  Friday" is one filter on `dueDay` for every task. The app writes the pair;
  nothing on the server ties them. A timed task sits on the timeline through
  the trait, so a window read finds it; a task due on a day alone does not,
  and is found by `dueDay`. In a hand-written YAML document, quote a date
  (`dueDay: "2026-11-06"`): bare, YAML reads it as a timestamp and the
  server refuses it as not a civil date.
- **Order is a decimal.** Moving a task writes that one task, with a number
  between its new neighbours (`"1.5"` between `"1"` and `"2"`). An int would
  renumber every task below the move, from every device's outbox at once.
  A `decimal` is exact (written as a string) and sorts as a number, so
  halving never runs out of precision, where a `float` would after about
  fifty moves into the same gap. Moving a task to another list rewrites
  `list` and `position` in one patch. It is the task's own property, not a
  link property on `list`: a task in no list has no link to carry it, and a
  read orders by a property only.
- **The list owns its tasks.** Deleting a list takes its tasks with it, as a
  Reminders list does. The app deletes a list with a plain DELETE, no
  purge: the list is tombstoned at once (the app shows none of its tasks
  from then), and the collector's next pass, within five minutes, purges
  the list and, in the same pass, the tasks its cascade reaches. Until that
  pass a PUT of the list restores it with its tasks; after it nothing does,
  so the app's question promises no restore. An app that wants to keep the
  tasks moves them first.
- **The states.** The sample's, and since version 2 `proposed`, the state an
  agent's suggestion waits in until the owner adds it (to `open`) or
  dismisses it (to `abandoned`), which the app shows under Suggestions
  ([0247](../../../docs/decisions/0247-a-status-names-the-open-states-a-record-waits-in-until-its-owner-accepts-it.md)).
  `abandoned` is reachable from `open`, which the sample's is not: dropping
  a task is a decision worth keeping, where a delete keeps nothing. `open` to
  `done` and back, `open` to `abandoned` and back, and since version 3
  `proposed` to `done`, for a suggestion the owner already did (an agent
  that sees the reply closes it); nothing else. A create may
  name any of the states, so an importer writes a finished task as
  finished; after that the state moves only by PATCH, so a create replayed
  from the outbox after the task was done never moves it back.
- **`origin` is the record a task was made from**, as an observed row names
  its upstream record
  ([0162](../../../docs/decisions/0162-an-observed-row-names-its-origin-and-source-and-composes-its-id-from-upstream-data.md)):
  the message an agent read, the mail, the issue, the meeting's transcript.
  Unpinned, because naming each kind would make this package depend on every
  provider, and without `mustExist`, because the message may be deleted
  upstream after the task is written. `source` is not the word: on
  substrate it names the app or device a row came through.
- **`people` are the contacts a task involves**: who asked, who is waiting,
  who it is for. Not an assignee: every task in a repository is its owner's.
  Each must exist when it is written; deleting a contact later leaves the
  value pointing at nothing, as any reference without `onDelete` does.
- **Put off, and how often (version 4).** `notBefore` hides a task until
  a moment, and `deferrals` counts how often it was moved later. Nothing on
  the server counts: whoever moves `notBefore` or the due day later adds one
  in the same write. Substrate Tasks reads neither; an app that plans a day
  does ([what Mneme reads and writes](../../today/docs/records.md)).
- **Whose word a priority is (version 4).** `urgent` is the one step an
  assistant, an automation or the API may put on a task without the owner
  asking, so a reader has to know whose word it is, why, and what to put
  back. Whoever sets `urgent` writes `prioritySetBy`, `priorityReason` and
  `priorityWas` in the same write, and whoever takes it off writes
  `priority` back to `priorityWas`. An urgent mark someone else set is
  checked by the assistant, which writes `urgentCheckedAt` where it agrees,
  or `urgentHeldAt` and `urgentHeldReason` where it thinks the task can
  wait, and never takes the mark off. With neither stamp, nobody has checked
  it.
- **How old the matter is (version 5).** `originAt` is when what the task
  was made from was said or happened. A task is often written later than
  its words: an agent reads a day's messages at night, and an importer
  carries months of them over in a minute. The row's creation time then
  says when it was written, so a reader that says "heard on Thursday", and
  a rule that lets an unanswered suggestion fade, count from `originAt`
  and fall back to the creation time only where it is absent. Nothing on
  the server fills it: whoever writes `origin` writes it in the same write.
- **Subtasks (version 6).** `parent` makes a task a step of another, to
  any depth. The parent owns its steps, as a list owns its tasks: deleting a
  task takes its subtasks with it. A subtask sits in its parent's `list`, so
  moving a task to another list rewrites `list` on its subtasks too, one
  patch each; a reader that finds the two differ draws the subtask under its
  parent all the same. `position` orders a task among its siblings, the
  tasks with the same parent (none, for the tasks of the list itself).
  Closing a task closes its open subtasks the same way, done or abandoned,
  in the same pass; reopening it reopens none of them. A writer never makes
  a task its own ancestor. A reader that meets a cycle anyway, from two
  devices' moves crossing, draws the task of the lowest id in it at the top
  and the rest under it, so every task is drawn once.
- **Versions 4, 5 and 6 declare no default.** Each new property is optional and
  absent on every task written before it, and an absent `prioritySetBy`
  reads as the owner's. A default would be a narrowing a repository takes
  only with its owner's review, so the version carries none and a
  repository takes it without one.
- **Reopening clears `completedAt` by hand.** The stamp is written on the
  way in and nothing removes it on the way out, so the app's reopen patch is
  `{"properties": {"status": "open", "completedAt": null}}`, one write.
- **A closed suggestion can wait again (version 9).** `abandoned` and `done`
  move back to `proposed`, with
  `{"properties": {"status": "proposed", "completedAt": null}}`, one write.
  The move stamps `putBackAt`: whatever closes suggestions on what a record
  says takes nothing older than it as a reason to close this one again. The
  app itself reopens a closed task as `open`, as before.
- **`priority` keeps the sample's default**, so a filter on `priority: none`
  means the same in both packages. A declared default is stored into every
  record written without one.

## List

`substrate.reamde.dev/tasks/list`, purpose `primary`, label "Task list",
title `{name}`, trait `substrate.reamde.dev/core/lifecycle` (version 3).

| Property | Type | Why |
| --- | --- | --- |
| `name` | string, required | The list's name, such as Groceries. |
| `position` | decimal | Its place among the lists, lowest first, as a task's is. |
| `description` | markdown, `embed` | What the list is for and where its work stands. Version 3; `embed` in version 7. |
| `status` | state: `active`, `done`, `abandoned` | Born `active`. Version 3. |
| `priority` | enum: `none`, `low`, `medium`, `high` | How much the list's work matters now; absent means none. Version 4. |
| `sources` | repeated reference to any kind | Where the list's work happens, such as a tracker's project, a channel or a repository. Version 4. |
| `parent` | reference to `list`, `mustExist` | The list this one sits under; absent for a list at the top. Version 6. |
| `people` | repeated reference to `core/contact` | Key people or stakeholders associated with this list or project. Version 8. |
| `keywords` | repeated string | Distinctive terms or identifiers that belong to this list or project. Version 8. |
| `exclusions` | repeated string | Terms or patterns that should not be attributed to this list or project. Version 8. |

Notes:

- **A list can be finished.** A list that holds a piece of work ("Budget
  2027") ends one day, and deleting it would delete its tasks, so it is
  closed instead: `active` to `done` or `abandoned`, and back. "Groceries"
  simply stays active. A list from before version 3 is entered at `active`
  when the version is admitted
  ([0082](../../../docs/decisions/0082-a-record-meets-a-new-state-machine-in-its-initial-state.md)).
  The app shows a list's status, and a closed list while it still holds
  open tasks. A list is not one of the app's collections: its own task is
  the collection, and the list is what it groups by.
- **A list as a project (version 4).** A list that holds a piece of work is
  a project to an app that plans a day: it has a `priority` of its own, apart
  from its tasks', on the task's ladder without `urgent`, which is a task's
  step alone. `sources` are the records its work happens in, unpinned as a
  task's `origin` is, because a tracker's project, a channel and a
  repository are three providers' kinds. Both are optional and neither has
  a default.
- **Lists inside lists (version 6).** `parent` puts a list under another,
  to any depth, so a project holds projects. Unlike a task's, it does not
  cascade: deleting a list never deletes the lists under it. An app moves
  them up to the deleted list's own parent first, one patch each, and a
  parent that is gone anyway reads as none. A list holds only its own tasks;
  the lists under it hold theirs. `position` orders a list among its
  siblings. Closing a list leaves the lists under it as they are. Cycles are
  handled as a task's are: never written, and broken at the lowest id where
  read.
- **Not the sample's `project`.** The sample's project also waits `onhold`,
  and its prose is a `summary`. A list has no on-hold state, and its prose
  is `description`, the word the task already uses.
- **Labelled "Task list"**, because "List" alone reads as a page of the
  console rather than a record. The kind's name stays `list`: the package
  segment already says what it lists, and every surface shows the full
  reference.

## Left out, and why

Each is additive later: an optional property, a trait binding whose
properties are optional, or a new kind.

- **Repeating tasks.** The sample binds core's `recurring` and `override`
  and marks each occurrence off with a `tasklog`. Binding them later adds
  `recurrence`, `rdates`, `exdates`, `timezone`, `recurrenceOf` and
  `originalAt`, the sample's names.
- **An assignee, a Linear mapping.** A personal to-do list has one person;
  a task's `people` are who it involves, not who does it. No mapping may
  target the task: a mapped kind takes server-assigned ids only, and the app
  chooses its ids on the device, so a task names the issue it came from
  through `origin` instead.
- **A reminder time apart from the due time.** Notifications fire at `dueAt`,
  or at the app's chosen hour on a task due on a day; both are the device's.
- **Tags, a list's colour or icon.**
- **Indices.** None is declared. A list's tasks are a reverse read through
  the `refs` table, and every single reference gets an index on its path
  without a declaration; a personal list is hundreds of tasks. Declaring one
  later builds it and touches no record.
- **`embed` (version 7).** `description` on both `task` and `list` declares
  `embed: true` so semantic search finds tasks and project descriptions; a
  repository without an embedding model skips embedding automatically.

## Checked

`bin/substratectl validate -f tasks.yaml -f list.yaml -f task.yaml` passes
offline. On a development substrate the package as published is refused to
an owner's token (0210, above), and a copy re-homed onto the repository's
own authority applied and held: a task without `name`, a bare-number
`position` and a `list` naming no list are refused; tasks order by
`position` as numbers (`1.5`, `2`, `10`); `dueDay` filters; a window read
over `at` finds the timed task; the transitions stamp and clear
`completedAt` as above, and `done` to `abandoned` is refused; purging a list
takes its tasks and leaves the task in no list.

Version 3, on a development substrate reading this tree's authority
document: a repository holding version 2 with three lists took the upgrade
through the catalog, and the three were entered at `active`; a migration
then created 101 lists, some `abandoned`, and 955 tasks in each of the four
states, with an `origin` of nine different kinds and `people` naming
contacts, and every one was admitted.
