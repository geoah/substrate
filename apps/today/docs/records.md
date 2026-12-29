# What Mneme reads and writes

The pane is drawn from records and writes a few of them. This page names every kind and property the app
depends on, who writes each, and the rules that turn records into what the pane shows. The packages are
`substrate.reamde.dev/routines`, `substrate.reamde.dev/today` and `substrate.reamde.dev/health` (in the
binary's catalogue) and `substrate.reamde.dev/tasks` (published by Substrate Tasks). The app asks for `full`
and publishes nothing, so the owner adds the packages from the catalogue.

A kind the repository does not hold is a part of the pane that stays empty: the app reads only the kinds it
finds, and never fails because a package is missing.

## Projects and tasks: `substrate.reamde.dev/tasks`

A project is a `tasks/list`. A task and a suggested task are both a `tasks/task`: a suggested task is one
whose `status` is `proposed`.

Version 4 adds optional properties only, none with a default, so a repository takes it without review. An
absent value reads as the first one named.

`tasks/list`, added in version 4:

| Property   | Type                         | What                                                                                 |
| ---------- | ---------------------------- | ------------------------------------------------------------------------------------ |
| `priority` | enum `none low medium high`  | The project's flag. The priorities are the active lists whose `priority` is not `none`. |
| `sources`  | reference, any kind, repeated | Where its work happens: an issue tracker's project, a channel, a repository.         |

`tasks/task`, added in version 4:

| Property           | Type                                    | What                                                                                               |
| ------------------ | --------------------------------------- | -------------------------------------------------------------------------------------------------- |
| `notBefore`        | datetime                                | Hidden until then. "When" writes it: a moment ahead, or the start of today for "Today", which puts a task that is on no day on today. |
| `deferrals`        | int                                     | How many times `notBefore` or `dueDay` was moved later. Whoever moves it adds one in the same write. |
| `prioritySetBy`    | enum `owner assistant automation api`   | Who set the `priority` it has now. Absent reads as `owner`.                                        |
| `priorityReason`   | string                                  | The setter's one sentence, shown beside an urgent pill.                                            |
| `priorityWas`      | enum `none low medium high`             | Written in the same write as `urgent`: what "Not urgent" puts back.                                |
| `urgentCheckedAt`  | datetime                                | The mark was checked, and it cannot wait.                                                          |
| `urgentHeldAt`     | datetime                                | The mark was checked, and it can wait.                                                             |
| `urgentHeldReason` | string                                  | Why it can wait, in one sentence.                                                                  |

Rules:

- The app never writes `priority: urgent`. It writes `none`, `low`, `medium` or `high`, always with
  `prioritySetBy: owner`, and in the same write clears `priorityReason`, `priorityWas`, `urgentCheckedAt`,
  `urgentHeldAt` and `urgentHeldReason`.
- "Not urgent" writes `priority` back to `priorityWas` (or `none`) in that same shape.
- Whoever sets `urgent` writes `priorityWas`, `prioritySetBy` and `priorityReason` in the same write, and
  clears `urgentCheckedAt`, `urgentHeldAt` and `urgentHeldReason` in it, so a mark set again is checked
  again.
- A task whose `priority` is `urgent` is in one of three states:
  - **checked**: `prioritySetBy` is `assistant`, or `urgentCheckedAt` is set, or `prioritySetBy` is `owner`
    or absent (set in another app by the owner's hand). It interrupts.
  - **held**: `urgentHeldAt` is set and `urgentCheckedAt` is not. It waits in Updates, the first item of
    its project's row, with the urgent pill and `urgentHeldReason`.
  - **not checked**: `prioritySetBy` is `automation` or `api` and neither stamp is set. It waits for
    `today/preference.urgentWait` (two minutes) from the write that set it, then interrupts, and its card
    says nobody has checked it.
- A task with `notBefore` in the future is not in Next: the page of every open task says when it comes
  back. From `deferrals >= 2` Next holds it and says how many times it was put off, and from three its card
  says so too ([Next](#next-what-the-day-reads-to-say-what-to-work-on)).
- A list's `description` is read as Markdown and is the first thing on the project's page: its emphasis,
  its links and the records it names are drawn as such, and its headings, lists and tick boxes as lines of
  a paragraph. One longer than four lines or 280 letters is its opening words until all of it is asked
  for. A list whose `status` is not `active` is listed only while it still holds an open task or a
  suggestion, under "Closed with open work".
- What the assistant suggests on a task or list that already exists is an open
  `substrate.reamde.dev/core/recordpatchrequest` whose `target` is that record and whose `diff` sets
  `priority` or `list`. The pane draws it as the suggested flag or project; choosing it accepts the request,
  and choosing anything else rejects it. A decision is a `PATCH` of the request's `decision` to `accepted`
  or `rejected`, and it must carry `ifVersion`. An accept may carry `adjustedDiff`, which is applied in place
  of `diff`: the app accepts a flag on a task with `{"properties": {"priority": …, "prioritySetBy":
  "owner"}}`, so the rule above holds for a flag taken from a suggestion too. A request that moves a task to a
  project, or closes it, takes the task's steps along when it is accepted, in the same batch and before the
  decision, as choosing the project and the tick do.

## Projects inside projects and a task's steps: `parent`

Version 6 of the tasks package gives both kinds a `parent`, optional and with no default:

| Kind         | Property   | Type                                                        | What                                                                      |
| ------------ | ---------- | ----------------------------------------------------------- | ------------------------------------------------------------------------- |
| `tasks/list` | `parent`   | reference to `tasks/list`, `mustExist`                      | The project this one is inside. Deleting a project takes none inside it.  |
| `tasks/task` | `parent`   | reference to `tasks/task`, `mustExist`, `onDelete: cascade` | The task this one is a step of. Deleting a task takes its steps.          |
| `tasks/task` | `position` | decimal, written as a string                                | Where a step stands among its task's steps, lowest first.                 |

Reading, wherever a project or a task is drawn:

- **A parent that is not there reads as none**: a project or a task that names one the repository does not hold
  stands at the top.
- **A cycle is broken at its lowest id** (two devices' moves can cross): the record of the lowest id in it stands at
  the top and the rest under it, so every record is drawn once.
- **A closed project is not drawn**, and what is inside it stands under the nearest open project above it, or at
  the top. Its name still says where it is: a project's path is its parents' names and its own, "Home › Kitchen
  renovation", closed parents included.
- **A step is a task that is open or done.** A dropped step and a suggested one are not steps, and nor is what is
  under them. A step stands under its task whatever list it names. Its steps stand in their `position`, those with
  none after, then in the order they were made.
- **How many are done** is a task's own steps: "1 of 5 steps".

What the pane draws of it ([the seam](seam.md#projects-inside-projects-and-a-tasks-steps)):

- The list of projects is a tree: the flagged projects at the top first, in flag order, then the rest by name, each
  followed by what is inside it in the same order. A project stands once, in its place: a flagged one inside one
  with no flag stands under it, with its stripe. A project inside another is one line with how today stands on it,
  "0/1"; one at the top says nothing where nothing is on today.
- A project's page holds the projects inside it, one line each with how today stands on it, and its own tasks, each
  with its steps under it. A task of its list that is a step of another task stands under that task. A step says only
  what dates it or flags it.
- Where a project stands alone (the priorities page, the suggested tasks' filter, the plan's groups, the groups
  of every open task, choosing a task's project) it is named with its path. On a row of the day it is its
  own name alone: the path is on its own page and in the list of projects.
- A step is in the day as itself, when it is due, picked or moved to today and its task is not in Next, and
  says its task after its project ("Security hardening, in <its task>"). Where its task is in Next too they are
  one row, the task's. It is planned with its task: the plan does not offer it on its own. A step finished with its task is in that task's row
  of what is done, not a row of its own.

Writing:

- **Closing a task closes its open steps with it**, at every depth and with the same status: Done (and the tick),
  "Done" and "Won't do" on a suggestion, "Won't do" on the plan and on the wrap. A suggested step is left as it
  is. It is one write, in the task's batch, the deepest steps first and the task last: the outbox keeps it in one
  save and sends a batch in order, holding the rest behind a write it refuses, so the task is never closed while a
  step it closes is left open. One way back covers all of it: the countdown is the task's, and nothing is written
  until it ends. The outbox also holds the write behind any earlier write of a step it reaches that is parked, and
  holds a step's later writes behind it. What is dropped together, on the plan or the wrap, is closed in one write
  for each task that none of the others reaches (the lowest id of a loop), with all its open steps, whatever order
  they come in; each is written once. Opening the task again opens none of its steps.
- **What a write reaches follows each task's own `parent`**, with a visited set, not the tree drawn: closing or
  moving either of two tasks that name each other reaches both, though the tree draws one under the other.
- **A step is added on its task's page** ("Add a step"): a task created with `name`, `parent` the task's path, `list`
  the task's list where it has one, and `position` one past the highest of its steps where they have one. It is
  offered only where the repository's task kind declares `parent`, and only on an open task.
- **A task moved to another project takes its steps with it**: `list` is patched on every step under it, one patch
  each, in the task's write, the steps first.
- The app never writes a project's `parent`, and never deletes a project.

## Routines: `substrate.reamde.dev/routines`

Traits and kinds only: no functions, so a package that requires it brings no reach.

- Trait `routines/series`: what a thing needs to be shown and ticked as a routine. Properties: `name`
  (string), `window` (enum), `status` (state), `group` (string). A kind that binds it also binds core
  `temporal(point)` and core `recurring`, which give its occurrences.
  - `window`: `exact`, `morning`, `afternoon`, `evening`, `anytime`.
  - `status`: `active` (initial), `paused`, `archived`.
  - `group`: occurrences on the same local day whose series share a group are one row and one tap
    ("Morning medication, 5 items"), in slot order, at the time of the first slot; a tap logs each at its own
    slot. So the steps of one routine can sit a minute apart to keep their order. Absent: a row of its own.
- Trait `routines/occurrencelog`: `status` (state), `scheduledAt` (datetime), `details` (markdown).
- Kind `routines/routine`: the general series (a habit, a ritual, a chore, a skincare step). Binds
  `routines/series`, `temporal(point)`, `recurring`. Properties: `name` (required), `category` (enum `chore
  exercise hygiene habit other`, default `other`), `window`, `status`, `group`, `recurrence`, `exdates`,
  `rdates`, `timezone`, `notes` (markdown).
- Kind `routines/routinelog`: one log kind for every series. (A kind may not be named `log` alone.) Binds `routines/occurrencelog` and `temporal(point)`
  (`at` is when it was logged). Properties: `series` (reference pinned at trait `routines/series`,
  required, `mustExist`, `onDelete: cascade`), `scheduledAt` (datetime, the slot), `status` (state `done`
  or `skipped`, initial `done`, each way allowed), `evidence` (reference, any kind: what satisfied it;
  absent when ticked by hand), `details` (markdown).
  - Its id is `<series id>_<slot>`, the slot as UTC `YYYYMMDDTHHMMSSZ`: the id the window read gives the
    occurrence. So one occurrence has at most one log, and a tick made twice offline is one record.
  - A log taken back is purged, not kept as deleted: the server refuses a create over a record it keeps, so
    a kept one would stand in the way of the same occurrence being ticked again.
  - A slot with no log is what missed means.

`substrate.reamde.dev/health` version 3 requires `routines` and adds:

- Kind `health/medication`: `name` (required), `activeIngredient`, `form` (enum), `strengthAmount` (float),
  `strengthUnit` (enum), `category` (enum `prescription otc supplement skincare`), `notes` (markdown).
- Kind `health/medicationschedule`: a dose on a rule. Binds `routines/series`, `temporal(point)`,
  `recurring`. Properties: `name` (required; what the row says, such as the medication's name),
  `medication` (reference to `health/medication`, required, `mustExist`, `onDelete: cascade`),
  `doseAmount` (float), `doseUnit` (enum), `window`, `status`, `group`, `recurrence`, `exdates`, `rdates`,
  `timezone`, `notes`.

What the server does with these, as checked on a dev server:

- A window read with `filter.implements` naming `substrate.reamde.dev/routines/series` and `at` bounded on
  both ends answers the occurrences of every kind that binds the trait, each a record of the series' kind with
  `computed: true`, `version: 0`, the id `<series id>_<slot>`, the series' own properties and the slot as `at`.
  The same filter with no `at` bound answers the series rows.
- A paused series is not left out: its occurrences come back with `status: paused`. Adding
  `"status": {"eq": "active"}` to the filter's `properties` leaves them out on the server.
- A log is written with `PUT` at `<series id>_<slot>`. With `ifVersion: 0` the first write creates it and a
  second answers `409 conflict`; with no `ifVersion` the write is an upsert, which is what a tick replayed
  from an outbox or made on a second device needs. Done to skipped and back is a `PATCH` of `status`.
- `series` takes a full `<kind>/<id>` path. A record that does not bind the trait, or does not exist, is
  refused.
- A routine, a medication and a schedule take a minted id: leave the id out, or send a UUID in lowercase.

Reading: the app lists the kinds that implement `routines/series`, keeps their records, and reads the
occurrences with a window read (`filter.implements` the trait, `at` bounded) from yesterday's start to seven
days ahead. A series whose `status` is not `active` is left out by the app. Names and doses are shown inside
the app only; a notification, a widget and the Lock Screen say the group and a count.

## The app's own kinds: `substrate.reamde.dev/today`

Every kind but `rule` takes the id its writer names (`ids: named`), fixed by what the record is about, so a
writer upserts. A `rule` takes a minted id.

A reference to a task or a task list is pinned at core's `lifecycle` trait, not at the tasks package's kinds:
this package ships in the binary and `tasks` is published by an app, so it cannot be required. The value is
a full `<kind>/<id>` path, such as `substrate.reamde.dev/tasks/list/<id>`, and a record that does not bind
`lifecycle` is refused. On a repository without `tasks` the package installs and those parts stay empty.

| Kind                | Id                          | Properties                                                                                                                                                                                                                                                                                                                                                                          | Written by                        |
| ------------------- | --------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------- |
| `today/preference`  | `default`                   | `timezone` (timezone), `prepareAt` (string `HH:MM`, default `06:30`; no longer read since version 5), `lastActiveAt` (datetime), `nightReadAt` (datetime), `urgentWait` (duration, an ISO 8601 string, default `PT2M`), `assistantPrepares` (bool, default true), `quietProjects` (reference at `lifecycle`, repeated), since version 22 `quietDays` (int, default 7: after how many quiet days `fade` ends an unanswered suggestion, 0 for never); since version 8 `recipe` (text: what the owner adds to every brief) which Settings edits under "Added to every brief". The legacy `sessionStart` property is ignored by Today. | the app                           |
| `today/plan`        | `d<YYYYMMDD>`               | `day` (date, required), `picked` (reference, any, repeated), `overlaps` (json: `[{events: [path, path, …], chosen: path, several paths joined by "+", or "both", at: datetime, message: text, sentAt: datetime}]`; `events` are the meetings that share time, two or a chain of more where each overlaps the next, and `chosen` the ones the owner goes to; `at` is when it was chosen), `sends` (json: `[{to: path, text, sentAt}]`), `moves` (json: `[{task: path, to: date or "dropped"}]`: where the wrap sent each thing that carried over, `"dropped"` for one closed as not done), `savedAt` (datetime), `wrapSavedAt` (datetime)                                                                                 | the app, and nothing else         |
| `today/advice`      | the task's id               | `task` (reference at `lifecycle`, required, `mustExist`, cascade), `answer` (enum `task done dismiss`, required), `reason` (string), `evidence` (reference, any), `objectedAt` (datetime), `objection` (string); since version 5 `verdict` (enum `show unsure merge settled drop`), `mergeInto` (reference at `lifecycle`), `quote` (string), `quoteFrom` (reference, any), `waiting` (string), `checkedAt` (datetime), `checkedThrough` (datetime); since version 7 `quietSince` (datetime); since version 8 `step` (enum `answer check open none`), `question` (string), `facts` (json), `brief` (text, declared and not written), `asker` (string), `askedAt` (datetime), `holder` (enum `owner person`: a suggestion, never a state), `holderName` (string), `holderSince` (datetime), `holderQuote` (string), `holderFrom` (reference, any), `holderWhy` (enum `asked taken`), `checkedAs` (enum `proposed open`), and no `answer` for an open task ([what the app does with each](#what-an-advice-says-of-a-task)) | the `advise` function, for the checker |
| `today/digest`      | the list's id, or `unfiled` | `project` (reference at `lifecycle`, `mustExist`, cascade; absent on `unfiled`), `since` (datetime), `until` (datetime), `line` (string: the latest thing, in one sentence), `count` (int), `items` (json: `[{at: datetime, text, sources: [path], people: [path]}]`, newest first, at most 30), `needsOwner` (bool), `needsOwnerReason` (string), `sources` (reference, any, repeated) | whatever keeps the owner's memory |
| `today/reviewmark`  | the list's id, or `unfiled` | `project` (reference at `lifecycle`, cascade), `through` (datetime, required)                                                                                                                                                                                                                                                                                                       | the app, on "Got it"              |
| `today/dossier`     | the occurrence's id         | `event` (reference, any: the event or its series), `slot` (datetime: the occurrence's start), `purpose` (string), `raise` (string, repeated), `tasks` (reference at `lifecycle`, repeated), `sources` (reference, any, repeated), `writtenAt` (datetime); since version 5 `links` (json), `raiseFrom` (json), `invite` (json), `between` and `held` (reference at `lifecycle`, repeated), `heldCount` (int), `external` (bool), `checkedAt`, `checkedThrough` and `validUntil` (datetime); `since` (markdown), `after` (string) and `readFirst` (reference, any, repeated) are no longer written | the `admit` function, for the preparer |
| `today/returnpoint` | the record's id             | binds `temporal(point)`; `record` (reference, any, required), `mark` (enum `note viewed arrived`), `text` (string). The app writes `viewed` when a task's place is opened, never over a note ([below](#opening-a-place-and-coming-back))                                                                                                                                              | the app                           |
| `today/rule`        | minted                      | `text` (string, required), `scope` (enum `source person channel kind sender`, required), `match` (string, required), `effect` (enum `hold raise briefing skip include urgent`, required), `from` (reference, any), `enabled` (bool, default true)                                                                                                                                   | the owner                         |
| `today/preparation` | by what is asked            | `day` (date, required), `reason` (enum `meeting check urgent`, required; `morning` and `advice` are no longer written), `ask` (text, required: what is asked for, in full, ending with the record's own id for a meeting and a check), `subjects` (reference, any, repeated), `event` (string: a meeting's path) and `slot` (datetime: its start); since version 8 `checks` (enum `suggested open`: which tasks a check names) and `why` (enum `moved unchecked refresh`: for a check of open tasks, why it names them). Deleted after three days | the `prepare` function |
| `today/urgentcheck` | the task's id               | `task` (reference at `lifecycle`, required, `mustExist`, cascade), `verdict` (enum `cannotwait canwait`, required), `reason` (string), `checkedAt` (datetime). The app does not read it: `stampurgent` turns it into the task's stamps | the urgent checker |
| `today/session`     | the host's name and the session's id | binds `temporal(point)`: `at` is when it was last active (the design's `activeAt`, which the app reads too); `name` (string, required), `tool`, `host`, `project` (string), `state` (enum `running waiting finished failed`), `startedAt`, `visitedAt`, `settledAt` (datetime), `lastLine` and `question` (string, at most 280 characters each), `url` (url), `links` (url, repeated). Since version 8 | a reader on the owner's machine |
| `today/receipt`     | chosen by the device        | binds `temporal(point)`: `at` is when Send was pressed; `task` (reference at `lifecycle`, not required, no cascade), `act` (enum `reply`), `to` (string), `text` (text), `target` (json: `{provider, channel, thread, after}`), `state` (enum `sending sent refused unknown`), `result` (json: `{ts, permalink}` as the provider answered, or `{note}` where the owner said it went), `url` (url), `approved` (enum `send`), `error` (string). Since version 8 | the app, and nothing else |

Version 5 of the package changes what a dossier and an advice hold, how each is written, and adds two
properties to a correction: [below](#what-belongs-on-a-meeting-and-on-a-suggestion-version-5), and as the
contract the app was built against, [relevance.md](relevance.md). The app reads the new properties tolerantly
and still reads an advice that names only its `answer`.

Version 8 checks open tasks too, says how each thing starts and suggests who the owner is waiting on, and
adds the two kinds at the foot of the table, `waiting` and `withme` to a correction's reasons, and `recipe`
and `sessionStart` to the preference: what the package holds is
[below](#what-to-work-on-and-where-each-thing-starts-version-8), and what the app does with it
[after that](#where-each-thing-starts-version-8). Everything in it is additive: a reader of version 7 reads
on, and on a repository that holds version 7 the app draws the day as before.

What the digest means: for one project, what came in after `since` and up to `until`. The app draws the
items since the owner stopped the day before (`today/preference.lastActiveAt` of that day) as Updates, one
row a project, and one rule says which of them are new: an item is new while it is later than that
project's `today/reviewmark.through`, and, where it came in at or before the day's first look, while
`today/preference.nightReadAt` is not of today either. "Got it" on a project's row writes its review mark
at the digest's `until`; "Got it, all read" writes `nightReadAt` and the mark of every project that holds
something new. The day draws a row only for a project that holds something new; the page of every update
lists the read ones too. A digest's `needsOwnerReason` is read in two ways. Where it is one of the digest's
`items` in that item's own sentence (the same words, whatever their case and marks), the app asks under
that item, lists it for that though it is read, and "Take it" makes a task of it. Where it is a sentence
of its own, the app asks it of the project, after the items its row shows, and "Take it" makes a task of
the newest of them. Whatever writes digests keeps the items newer than the mark and may drop the rest.

An item's `sources` are the records it was written from, its thread's opener first: a Slack message, a
Gmail message or thread, a calendar event, a tracker's issue. The app links a line to the first of them and
says where it came from by it ([below](#where-a-task-came-from-its-links)). An item with no `sources` is
drawn with no link and under no source.

The plan is the app's alone. Nothing else creates or stamps it, so the app's own create of the day's plan
never meets a record already there.

The package also holds:

- **Function `fade`**, on a daily schedule: a `tasks/task` still `proposed` seven days after anything new
  was said about it is abandoned. The days run from the latest of when what it came from was said
  ([`originAt`](#when-a-tasks-words-were-said-originat), else when it was created), the newest message of
  the thread it was made in (`quietSince` on its `today/advice`, which each check writes), the end of
  the day it is for (`dueDay`) and, since version 18, when it comes back where the owner put it off
  (`notBefore`). Until version 7 it was two weeks from when it was said. It is abandoned under the version it read, so a task the owner answers meanwhile is left alone. It also
  deletes `today/preparation` records older than three days (two, until `prepare` counted a task's tries over three). An automation carrying out the owner's rule,
  not the assistant. It does nothing until the app has written `today/preference`, so adding the package
  alone abandons nothing. Since version 22 ([decision
  0383](../../../docs/decisions/0383-age-ends-no-suggestion-that-still-matters-and-says-what-it-ended.md)):
  - The number of days is `quietDays` on `today/preference`: 7 where it is not set, 0 for never.
  - It leaves a suggestion of priority `high` or `urgent`, one whose advice has the verdict `show`, and one
    whose check could not tell, unless it says that what it read does not tell (`unsureWhy` is `undecided`):
    its pull request is still open, not all of it could be read, or it was checked before version 22.
  - What it ends says so on the suggestion's `today/advice`, made where there was none: `fadedAt`, and in
    `fadedAfterDays` how many whole days nothing had been said. An app lists what age ended as the
    `abandoned` tasks whose advice has a `fadedAt` later than their `putBackAt`, and puts one back with
    `status: proposed` (version 9 of the `tasks` package allows the move, and stamps `putBackAt` on
    `abandoned` to `open` too, so one the owner reopened and later dropped is not listed). `fadedAt`
    stays, so age does not end that one a second time.
  - A suggestion put back after anything else closed it counts its quiet days from `putBackAt`.
- **Function `prepare`**, every fifteen minutes, when a calendar event is written, and when an urgent mark
  arrives that nobody has checked. It calls no model. It works out what has not been prepared and asks for
  it by writing a `today/preparation` record, whose id is derived from what is asked, so asking twice is
  one record:
  - `m…`, `reason: meeting`: one meeting of the owner's that starts within 24 hours and needs preparing,
    at most six a fire, the soonest first
    ([how a meeting is prepared](#how-a-meeting-is-prepared)). One asked for in the last 30 minutes is
    in hand and is passed over before the six are counted; one asked for longer ago that still has no
    checked dossier is asked for once more, under an id of its own, and then no more for that version of
    the event.
  - `c…`, `reason: check`: at most six suggested tasks to check, one batch a fire
    ([how a suggested task is checked](#how-a-suggested-task-is-checked)). No trigger fires when a
    suggestion arrives.
  - `o…`, `reason: check` with `checks: open` (version 8): at most four open tasks that name an origin,
    one batch at a fire where no suggestion still waits, of one of three sorts (`why`) with a limit a
    day each ([how an open task is checked](#how-an-open-task-is-checked)).
  - `u…`, `reason: urgent`: the check of one urgent mark an automation or the API set.

  It asks for nothing until the app has written `today/preference`, and nothing while `assistantPrepares`
  is false. `prepareAt` is no longer read: nothing waits for a morning hour, and the morning ask with its
  priority flags (patch requests on a task's or a list's `priority`) is gone.
- **Functions `gather` and `admit`**, the preparer's two tools, and **functions `evidence` and `advise`**,
  the checker's. The first of each pair reads and writes nothing; the second checks what the agent hands
  it, in code, and is the only thing that writes a `today/dossier` or a `today/advice`
  ([below](#what-belongs-on-a-meeting-and-on-a-suggestion-version-5)). Each of the four takes the
  `preparation` it serves as a required argument, reads that record first, and refuses unless it is
  less than a day old, of the right reason, and names the meeting (its `event` and `slot`) or lists the
  task. None takes an `asOf`: a replay of an earlier moment is a `replay` key beside the arguments,
  which only a harness that runs a body itself can hand it.
- **Agent `preparer`**, run by a trigger on each new `today/preparation` with `reason: meeting`, with the
  record as its message. Its only tools are `gather` and `admit`, and it writes only `today/dossier`.
- **Agent `checker`**, run by a trigger on each new `today/preparation` with `reason: check`, of
  suggested tasks or of open ones. Its only
  tools are `evidence` and `advise`, and it writes only `today/advice`. It holds no query and no write
  tool, so no verdict is written past `advise`'s check. 8 turns, 24 tool calls and 300 seconds a run.
- **Agent `urgentchecker`**, run by a trigger on each new `today/preparation` with `reason: urgent`. It
  reads around the one task with the query tool and writes one `today/urgentcheck` with the write tool,
  which reaches that kind alone. 4 turns, 8 tool calls and 60 cents a day.

  None of the three is the owner's assistant: each runs on the provider bound to the package's `model`
  input, on a mid-priced model, against a daily spend of its own (150 cents for the preparer and for the
  checker), so preparing a day never spends what the owner's chats are bought with. When one's spend is
  used up its trigger is held and what was asked waits. All read what other people wrote (an invitation,
  a message, a suggested task's words), so none holds a write on a task, a list or a patch request. A function may call an agent only inside its
  own sixty seconds, so the ask is a record. An install or an upgrade turns a shipped trigger back on, so
  the switch that lasts is `assistantPrepares`.
- **Function `stampurgent`**, when a `today/urgentcheck` is written: it writes `urgentCheckedAt`, or
  `urgentHeldAt` with `urgentHeldReason`, on the task, only while its mark is still unchecked, and nothing
  else.
- **Function `stamporigin`**, when a `tasks/task` names an `origin` and carries no `originAt`: it writes
  the origin's own `at` on the task as `originAt`, and nothing else. Since version 9 it is also asked
  for every change to a task made from a meeting's transcript, whose time is when the meeting began
  and never when its notes were made
  ([below](#when-a-tasks-words-were-said-originat)).
- **The assistant's standing instructions**, as twelve `llm/instruction` records with ids that start `today-`
  and `source: import`, for where the owner talks to their assistant. `today-correct` and `today-dates` are
  described [below](#the-owners-corrections-todaycorrection). One of them, `today-add`, is what the
  app's field relies on: a to-do the owner gives the assistant is written as an open task with `notBefore`
  now, which is what puts it in today's list, in the list named, and a list that does not exist is made. They name the agent, so they hold
  wherever it works. The owner edits or retires one like their own, and an upgrade never writes over a
  record the owner changed.

After the package is added, its `model` input is bound to the AI provider its three agents run
on, unless the repository has one provider or one named `default`. Until it resolves, nothing is prepared.

Not built: a function that carries out a `today/rule` whose effect is `urgent`. Messages have no trait a
package could read them by, so it would have to name every provider's message kind.

## What belongs on a meeting and on a suggestion (version 5)

Before version 5 the app joined tasks to a meeting itself, by a shared attendee, and a model wrote six
briefs at once from summaries. Both are gone. The app draws what these records hold and nothing of its own.

The rule behind all of it: nothing reaches the owner's day unless a record says why it belongs there,
checked against its source shortly before it is shown. A model chooses and quotes; code finds the
candidates before it and checks every claim after it. An empty space is a correct answer.

### How a meeting is prepared

1. `prepare` writes one `today/preparation` with `reason: meeting` for each event that:
   - is on a calendar of the owner's own (the calendar the event names is not `hidden`, and is the
     account's `primary` one or one whose `accessRole` is `owner`; a calendar that cannot be read does
     not count);
   - is not cancelled, and is an ordinary event (`eventType` absent or `default`);
   - is not declined by the owner (the attendee marked `self`);
   - has at least one other attendee that is not a room;
   - starts within 24 hours and has not ended;
   - has no dossier, or one with no `checkedAt`, or one checked before the event's `updated`, or starts
     within 2 hours with a check more than 6 hours old.

   It does so every fifteen minutes for the six soonest, and at once for an event that is written. The
   record names the meeting in `event` (its path, an occurrence by its own id) and `slot`, its
   `subjects` is the stored event or the series, and its `ask` ends with the record's own id. A meeting
   asked for in the last 30 minutes is not counted among the six; one asked for longer ago with no
   checked dossier is asked for once more, and then no more for that version of the event.
2. The `preparer` agent runs on that record. It has two tools and no other way to read or write:
   Both take the `preparation` (the delivered record's id) with the `event` and `slot`, and refuse any
   other meeting than the one that record names.
   - `today/gather` (function, reads only) answers the packet for one meeting: the meeting, the people,
     and numbered candidates, each found by a hard signal and carried with its own words:
     `arranged` (direct messages between the owner and someone in it, from 4 days before the event was
     made to 3 hours after, the eight nearest that moment, and only where one of them is about finding a
     time; only for a meeting that does not repeat and was made within three weeks of its start),
     `series` (the last meeting of the same title that left notes; for a meeting that does not repeat,
     only where the transcript names an event at least half of whose attendees, the owner apart, are in
     this one), `subject` (threads, mail and notes found by the title's own words, when it has two or
     more that are not people's names or the plain words meetings are called by, or one of six letters
     or more for a meeting that happens once) and `task` (open and suggested tasks made from one of
     those, or found by the title). Beside them: what the invitation links and, for a meeting with one
     other person, one task that person asked the owner for. Sharing a person is never a signal,
     and a meeting of more than eight people gets nothing by person at all: how many are coming is
     counted off the invitation before anyone is looked up. A meeting with someone from outside the
     owner's organisation is marked `external`, and nothing found in the chat by its title's words is
     offered for it. The event is the one row of exactly the kind and id asked for that starts at the
     slot asked for.
   - `today/admit` (function) takes the agent's choice, reads the packet again itself, and keeps a link
     only when its candidate is in the packet, its relation is one the way it was found allows
     (`arranged` for arranged, `previous` for series, `subject` for subject, `task` for task), its quote
     is one contiguous passage, word for word, of the very record it names (no ellipsis, begun and ended
     where words are, and not moved to another message that holds it), and no `notrelated` correction
     names it. A task is kept only when the title's words found it or the link it was made from is kept
     in the same call; in a large meeting only `previous` links are kept; the same link is kept once. A
     purpose and a thing to raise are kept only while the link they rest on is; a purpose resting on the
     invitation's own words needs 40 letters of them outside its addresses and is refused for a meeting
     that repeats. What fails is dropped, never repaired. It writes the dossier, also when nothing was
     kept: that marks the meeting checked. It writes nothing when the corrections cannot be read.
3. A meeting that ends, or is no longer there at that time, is no longer prepared: `gather` answers
   `ended` or an error and `admit` writes nothing. A dossier whose `validUntil` is missing or has passed
   is not drawn ([what the app must do](relevance.md#what-the-app-must-do)).

### `today/dossier` (id: the occurrence's own id)

Kept from before: `event`, `slot`, `purpose`, `raise`, `tasks`, `sources`, `writtenAt`. No longer written,
and cleared when a meeting is checked: `since`, `after`, `readFirst`. Added in version 5, all optional:

| Property         | Type                                | What                                                                                                    |
| ---------------- | ----------------------------------- | ------------------------------------------------------------------------------------------------------- |
| `links`          | json, a list, at most 3, best first | `{id, relation, label, record, thread, title, at, quote, why, url, inferred}` (below)                   |
| `raiseFrom`      | json, a list                        | `{text, link}`: each thing to raise and the `id` of the link it rests on. `raise` holds the same texts  |
| `invite`         | json, a list, at most 4             | `{title, url}`: what the invitation itself links (its attachments and the addresses in its description) |
| `between`        | reference at `lifecycle`, repeated  | For a meeting with one other person: one task that person asked for, the newest the owner took on and else the newest suggestion (one since version 7) |
| `held`           | reference at `lifecycle`, repeated  | Empty since version 7; before it, tasks that share a person with the meeting and nothing else           |
| `heldCount`      | int                                 | 0 since version 7                                                                                       |
| `external`       | bool                                | True when someone invited is from outside the owner's organisation, by the domains of their accounts    |
| `checkedAt`      | datetime                            | When it was checked. A dossier without it was written before version 5 and is not drawn                 |
| `checkedThrough` | datetime                            | How far the read of the sources went                                                                    |
| `validUntil`     | datetime                            | The meeting's end                                                                                       |
| `purposeFrom`    | string                              | The `id` of the link the purpose rests on; none where it rests on the invitation (version 7)            |

A link:

| Field      | What                                                                                                  |
| ---------- | ----------------------------------------------------------------------------------------------------- |
| `id`       | Stable for the same meeting or series, thread or record, and relation. Feedback names it              |
| `relation` | `arranged`, `previous`, `subject` or `task`                                                           |
| `label`    | What the pill says: "Arranged here", "Previous occurrence", "Same subject", "Your task"               |
| `record`   | The path of the record quoted: a message, a mail, a transcript, a task                                |
| `thread`   | The path of the thread's opener, where `record` is one message of a thread                            |
| `title`    | What it is, such as "Direct messages with Ana Lima" or "#launch, 8 messages"                          |
| `at`       | When its newest part was said                                                                         |
| `quote`    | The line that proves the relation: one contiguous passage of `record`. Absent for a task              |
| `why`      | One sentence to the owner: what it is and why it bears on the meeting                                 |
| `url`      | The source's own page, where the record has one. Else the app opens the record as it opens any origin |
| `inferred` | True when the link is a guess from timing or wording. The pill then says "Inferred" beside its label  |

What the app draws of a dossier:

- **The row's line** is `purpose`, or nothing. Never a task.
- **The opened card**, in this order, each part only when it has something:
  1. `purpose`.
  2. Each link: the pill (`label`, plus "Inferred" where `inferred`), `title` with the date of `at`, the
     `quote` as a quotation, `why`, a button that opens the source, and a "Not related" button.
  3. "To raise": the `raise` lines.
  4. What the invitation links: one button a link.
  5. For one other person: "Open between you and <given name>", the `between` task as a task line.
  6. Only for a dossier written by version 5 or 6: one closed line, "<heldCount> other open items name
     someone here and are not about this meeting", which opens in place to the `held` task lines.
  7. "Checked at <time>" from `checkedAt`, as the quietest line.
- "Not related" writes a `today/correction` with `subject` the dossier's path, `reason: notrelated`,
  `link` the link's `id` and `text` "Not related", and the link leaves the card. `admit` never offers
  that link again, at this occurrence or any other of the series: a link's `id` is made of the
  meeting's stored record (the series, for an occurrence), what the candidate is (a thread's first
  message, a direct conversation, a mail thread, a transcript, a task) and the relation.
- A meeting with no dossier, or one without `checkedAt`, draws its time, people and join link and
  nothing else.

### How a suggested task is checked

1. `prepare` writes a `today/preparation` with `reason: check` naming up to six suggested tasks: the
   ones with no advice, the most lately said first, then the ones whose advice has no `checkedAt` or no
   `quietSince`, was checked more than 20 hours ago, or was checked before the task last changed, the
   oldest check first. One batch every fifteen minutes while any waits. A task a check
   named in the last two hours waits, so one whose check fails is not asked about at every fire.
   **And a suggestion is not asked for again while its check waits to be read** (version 8, after its
   third review): one named by a check nobody answered, less than twenty-four hours old, is passed
   over, as an open task already is. That check can still be served and waits for the checker; a day
   on it no longer can, and the suggestion is asked for once more. Until then the two hours were all
   that held it back, so while the checker's cap was spent every waiting suggestion was asked for
   again every two hours and the held runs all fired the next morning. A check one of whose tasks
   got its advice did run: its other tasks come back after the two hours, and one that two such
   checks within a day left without advice waits until the older is a day old. So a suggestion whose
   check never writes takes one place a day where it is asked for alone, and two at the very most.
2. The `checker` agent runs on it with two tools and no other: `today/evidence` (function, reads only),
   which answers one task's packet, and `today/advise` (function), which reads that packet again itself
   and writes the advice only when what the verdict rests on is in it. Both take the `preparation` and
   refuse a task it does not list. A task that is no longer `proposed` is skipped.

   The packet: the task; its origin (a thread's first message, the message the task was made from and
   its newest 60 replies, in time order; a chat's newest 40 around the message; a mail
   thread's newest 20, each with who it was sent and copied to; the passage of a meeting, which always
   holds the turns that name the owner); calendar events made strictly after the task was said that
   have its people in them; similar tasks; ten of the owner's newest corrections, every wording once
   before the same words again (version 18), each with the name of the task it was about; and
   `incomplete`, which says that the message the task rests on, or something said after it, is
   missing. Since version 22 also `later`, passages of up to three later meetings with the same people
   and up to three later mails from the same sender or sent directly back to that person
   ([the decision](../../../docs/decisions/0385-a-check-reads-what-was-said-after-a-suggestion-wherever-it-was-said.md)). A message's `text` is its
   own words: what a mail quotes of earlier mails, and the lines a chat message quotes, are apart in
   `quoted` (version 8, [below](#a-messages-own-words-and-what-it-quotes)).

   The verdicts: a `show` or a `drop` quotes one contiguous passage of the record `quoteFrom` names (a
   message of the source, or the source itself): the sentence that makes it the owner's, or the one
   that shows it is someone else's or asks nothing. A `settled` names a message of the thread strictly
   later than the one the task was made from, with the line of it that answers quoted; or an
   entry of `later`, with its line quoted (version 22); or a calendar
   event made strictly after the task was said; or the origin itself, where it is a tracker item closed
   at or after the task was said; or a similar task that is done. A `merge` names a similar task that
   is open, or one suggested strictly earlier. An `unsure` needs a reason alone. A time that is missing
   refuses, and so does a verdict to settle, merge or drop while the origin could not be read. What
   fails is refused and the verdict is not written; where the task already had advice to settle, merge
   or drop, the refusal turns it to `unsure` ("The earlier advice could not be confirmed on
   re-check.").

   **A room is not a person, and "someone in a room" is not the owner** (version 9,
   [below](#a-meetings-words-are-whose-the-record-says-version-9)). For a suggestion made from a
   meeting, a `show` or a `drop` that rests on what a room said, or on a step the notes give to
   someone in a room, is written as `unsure` with who the record gives it to, and the answer says
   `corrected`.

   **An ask of somebody else is not the owner's** (version 22,
   [the decision](../../../docs/decisions/0386-a-suggestion-does-not-stand-on-an-ask-of-somebody-else.md)).
   A `show` whose quoted sentence speaks to another person by name is written as `unsure` too, and so is
   one that rests on an open tracker item nobody has changed for 30 days. A `drop` of an alert or of an
   open pull request is refused. A suggestion the owner put back is settled only by something newer than
   that (`putBackAt` on the task), and never merged or dropped.

### `today/advice` (id: the task's id)

Kept: `task`, `answer`, `reason`, `evidence`, `objectedAt`, `objection`. Added in version 5, all optional:

| Property         | Type                           | What                                                                                                                                                              |
| ---------------- | ------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `verdict`        | enum `show unsure merge settled drop` | `show`: it is the owner's and still open. `unsure`: it cannot be told whose it is or whether it was done. `merge`: another task already is this. `settled`: a record shows it done. `drop`: the source shows it is not the owner's, or asks nothing |
| `mergeInto`      | reference at `lifecycle`       | For `merge`: the task it is the same as                                                                                                                           |
| `quote`          | string                         | The sentence the verdict rests on, word for word: for `show`, `drop`, and a `settled` that names a later message                                                  |
| `quoteFrom`      | reference, any                 | The record the quote is from                                                                                                                                      |
| `waiting`        | string                         | Who is waiting and since when, such as "Ana Lima, since Monday 23 November". Since version 9, for a task made from a meeting, only someone who speaks in it under their own name |
| `checkedAt`      | datetime                       | When it was checked                                                                                                                                               |
| `checkedThrough` | datetime                       | How far the read of the sources went                                                                                                                              |
| `quietSince`     | datetime                       | When anything was last said where the task was made: its thread's newest message, or else when it was said. `fade` abandons an unanswered suggestion seven days after (version 7), or the owner's `quietDays`|
| `fadedAt`        | datetime                       | When `fade` ended the suggestion. It stays where the suggestion is put back (version 22)                                                                          |
| `fadedAfterDays` | int                            | How many whole days nothing had been said when it did (version 22)                                                                                                |
| `unsureWhy`      | enum `openpull incomplete undecided` | For `unsure`, why: its pull request is still open, not all of it could be read, or what was read does not tell. `fade` ends only the last (version 22)  |

`answer` is written too, for a reader that knows only it: `show` is `task`, `settled` is `done`, `merge`
and `drop` are `dismiss`. `unsure` writes none (version 7): a reader that selects the advised option above
a Save would otherwise make every doubtful suggestion a task. A later check with another verdict clears what the earlier one rested on
(`quote`, `quoteFrom`, `waiting`, `evidence`, `mergeInto`) and leaves `objectedAt` and `objection`.

What the app draws of an advice:

- A suggestion whose `verdict` is `show` (or whose advice has no `verdict` and answers `task`) is on the
  suggested tasks' page under "Someone is waiting" where the advice has `waiting`, and else under "Moss
  would make a task", with the quote. One someone is waiting for is a row of Next too, at most three
  ([Next](#next-what-the-day-reads-to-say-what-to-work-on)).
- A suggestion whose `verdict` is `unsure` is under "Moss is not sure", a plain suggestion with the reason
  and no endorsement: no option is marked as the assistant's.
- A suggestion whose `verdict` is `merge`, `settled` or `drop` (or whose advice has no `verdict` and
  answers `done` or `dismiss`) is in the page's last group, "Moss would drop", which is closed and opens
  in place, and is not counted in the suggested tasks' line. Each keeps its reason, its quote, its evidence link and
  every option. Nothing is hidden and nothing is answered for the owner: it is never preselected, and the
  button that takes the assistant's answer for a whole group is not offered on this one until the owner
  has opened it ([what the app must do](relevance.md#what-the-app-must-do)).
- A new option on every suggestion, "Not mine": it abandons the task as "Won't do" does and writes a
  `today/correction` with `subject` the task, `reason: notmine` and `text` "Not mine".

## A meeting's words are whose the record says (version 9)

Two lines of the owner's own day were untrue, and version 9 is what holds them. It adds no property to any
kind: an app reads the same records, and finds them truer.

**A room is not a person.** A meeting's transcript labels each turn with who spoke, and some labels are a
room, a site or a device with several people in it ("Lantern (Lisbon, 2)"). Its notes give next steps to
"Someone in" a room. The record cannot say who in a room spoke, and the owner may have sat there. On the
owner's day three suggestions made from such steps were shown as things they took on, each with a named
person waiting, who was a guess: the task's maker heard a room agree and wrote 'You said to …'.

- **The packet says who speaks.** For a task made from a transcript `evidence` answers `source.speakers`
  (who speaks, as the record labels them, with `mine` on the owner's own name and `room` on a label that is
  no person), `source.rooms` (every room the record names, also one its notes only give a step to),
  `source.day` (the day the meeting was held, in the owner's zone) and `task.quoted` (under whose label the
  words the task itself quotes stand in the record).
- **How a room is told, and when in doubt a label is a person.** A room that is missed costs a line the
  checker's own rule usually catches; a person taken for a room is silenced. So a person is looked for
  first. The owner's own name is the owner's, first and always, whatever stands in brackets after it. The
  name of someone the meeting lists, or a word of it, is a person ("Maya" where Maya Lind is invited and
  the room "Lisbon-2-Maya (6)" is booked; "Ben Ortiz (Porto, 3)", who writes where they sit). Then a label
  is a room where the notes say "someone in" it; where the meeting's invitation books a room of that name
  (a calendar's resource), by the whole of the room's name and never by a word of it, the name being what
  follows building and floor in "Lisbon-2-Juniper (4)"; or where it ends in round brackets that read as a
  place and its name is not shaped like a person's. A place is a word for one ("4th floor"), a number
  standing alone beside another part ("Lisbon, 2", "411 - Porto"), or a site's code ("lis-eu-0412"). A
  person's name is two words or more that begin with a capital. So "Dana Reyes (Acme - Sales)", "Ben Ortiz
  (Porto, 3)" and "Priya (iPhone 15)" are people, with a meeting matched or without.
- **What is missed, knowingly.** A room whose name is two capitalised words is one only by the notes or
  the invitation. A room that carries the name of someone invited reads as that person. A room labelled by
  a bare word that neither places ("Room 4", a device's name such as "Meeting Owl") is not told at all,
  as before version 9.
- **What `advise` does with it, for a suggestion.** A `show` or a `drop` whose quote stands only under a
  room's label, or only in steps given to someone in a room, is not refused but written as `unsure`, with
  one sentence of who the record gives it to ('The notes of Wednesday 18 November give this step to
  "Someone in Lantern (Lisbon, 2)", not you by name.') and nothing beside it: no quote, nobody waiting, no
  step. The answer says `corrected`. So is a `show` on a task whose own quoted words are a room's and
  nowhere the owner's, whatever other line the checker quotes: a model cannot quote its way round a room.
- **What stands.** A quote in a turn under the owner's own name, a step the notes give them by name, and a
  room's words that name the owner (someone in it asked them, and nobody is named as asking). A task the
  owner took on is theirs by their own word, and is shown as before.
- **A room is never who waits and never who has a task.** A `waiting` line or a `holder` that names one is
  left out and named in `dropped`.
- **For a suggestion that is not shown, no `step`, `question` or `facts` is kept**: each presumes it is
  the owner's.

**In a meeting, nobody is written as waiting who did not speak there.** A `waiting` line is the model's,
and the name in it may be the task's own guess. For a task made from a meeting, everyone it names (what
stands before its first comma, or before "since", parted at "and") speaks in that meeting under their own
name, accents and case set aside. A room, a group and a name only the task's own words give are left out
and named in `dropped`, and the verdict stands. **Only in a meeting**: no other packet says who is in the
conversation. A pull request and a tracker item carry no author, a forward holds the ask in what it
quotes, a bot relays a person, and a mail may come from an address with no name. As first built the rule
ran on every source and dropped lines that were true, so for a thread, a mail, a note, a tracker item and
a pull request the line stands as it did in version 8.

**A thing said in a meeting carries when the meeting began**
([`originAt`](#when-a-tasks-words-were-said-originat)).

What an app draws does not change in kind: a suggestion whose advice says `unsure` is a plain suggestion
with its reason ("Moss is not sure: …"), and one with no `waiting` is never a row of "someone is waiting".

## What to work on and where each thing starts (version 8)

Version 7 checked suggestions and nothing else: of 80 open tasks, 68 had no advice at all, so the day
could not say who was waiting, where a thing started, or that it was already done. Version 8 checks the
open tasks too, within limits, and an advice says more. Everything is additive. The package still
requires nothing and names no provider's function or kind in a declaration: its bodies read a
provider's kinds by name inside a wrapper that answers nothing where the kind is not declared, so a
repository without the chat or the code host keeps working.

Three rules behind it. A model proposes; code keeps only what it can check. What fails beside a verdict
is left out and the verdict stands, so nothing here costs a second call. And nothing is closed, sent or
handed on for the owner: a task that looks done is offered, and who the owner seems to be waiting on is
suggested, with the line that says so. **A task is with someone else only once the owner says so**
([who has a task](#who-has-a-task-the-owners-word-and-a-suggestion)).

### How an open task is checked

1. `prepare` writes a `today/preparation` with `reason: check` and `checks: open`, under an id that
   starts `o`, naming at most four open tasks that name an `origin`. An open task is checked once, and
   again only when its place moved or when its check is seven days old. So a batch is of one of three
   sorts, which the record says in `why`, taken in this order:

   | `why`       | The tasks                                                                    | A day of the owner's                             | Order                      |
   | ----------- | ---------------------------------------------------------------------------- | ------------------------------------------------ | -------------------------- |
   | `moved`     | Their place moved since their check read it (`checkedThrough`)               | Twelve batches, at least half an hour apart      | The oldest check first     |
   | `unchecked` | No check ever read them as open tasks                                        | Any fire, twenty batches                         | The most lately said first |
   | `refresh`   | Their check is seven days old, and their place did not move                  | Four batches, at least two hours apart           | The oldest check first     |

   In each sort, first the ones the day's list of what is next would show, by what the task says of
   itself: `priority` `high` or `urgent`, `dueDay` today or before, in today's plan's `picked`,
   `notBefore` within today, or said within two weeks. Then the rest. The limits are counted off the
   preparation records of the last three days (`day`, `checks: open`, `why`) in one read, and a sort
   that is spent gives way to the next. The newest 200 open tasks are looked at.

   **Suggestions have first claim.** The checker has one cap a day for suggestions and open tasks
   together. So a batch of open tasks is written at a fire only when no suggestion still waits
   unchecked after this fire's batch of them: none without advice, and none due a check again. While
   more wait than one batch holds, the open tasks are not even read.

   **A check nobody answered took nothing, and is not asked twice.** When the checker's cap is spent
   its trigger is held, and what was asked waits to be read. A check for none of whose tasks an advice
   was written since it was asked got no answer, and:

   - an hour after it was asked it is no longer counted toward the day's limits;
   - for as long as it can still be served (a day: `evidence` and `advise` refuse an older
     preparation) its tasks are not asked about again, open or suggested, and it is no try of them;
   - past that day it is a try that wrote nothing, like one whose other tasks got their advice;
   - while the newest checks of open tasks go unanswered, the next batch waits: an hour after one,
     twice as long after each further one in a row, a day at most. A check of suggestions asked in
     the last hour and not yet answered holds the open tasks back the same way.

   A check that names no task still there to check waits for nothing.

   Three things keep a task out of a batch. A check named it in the last two hours, as for a
   suggestion. A check that named it has no answer yet and may still run. And two checks that ran
   named it within three days with no advice written for it since: a task whose check never writes
   takes two places in three days, not two a day for ever.

   "No check ever read it as an open task" covers **advice from before**. A task the owner took on may
   still carry the advice it got as a suggestion: a verdict to settle, merge or drop on grounds an open
   task does not take, the `answer` a suggestion's advice carries, or an `unsure`, which carries no
   answer and a verdict an open task may have too. Every check writes as what it checked the task,
   `checkedAs` (`proposed` or `open`), so an open task counts as unchecked while its advice does not say `checkedAs: open`. **A reader ignores, on an open task,
   any advice that does not say `checkedAs: open`**: it was written about a suggestion, and the next
   check writes over it.
2. **What moved is asked place by place, and never guessed.** The read that lists the open tasks
   expands `origin`, so each task comes with its origin and no origin is read by itself. An origin
   written since the check (`updatedAt`: a tracker item closed, a pull request merged) has moved.

   A place is a chat message's thread (its first message, or the message itself, which a first reply
   would name), a direct conversation for a message outside a thread, and a mail's thread. **A whole
   conversation is asked by itself**: everything two people say goes on in it, so in a read shared
   with other places one busy conversation filled the page. One read of one row each, its newest
   message later than the oldest `checkedThrough` among its tasks; forty conversations a fire, the
   oldest check first, and one past that is not asked at this fire.

   Threads and mail threads share one reverse read: the newest 200 messages that point at any of
   them, after the oldest `checkedThrough` among them. Each task is held to its own check, not to the
   oldest. Where that read comes back full it did not reach back to every check; a place then counts
   as moved only by a message of its own on the page, and one more read asks about the places the
   first showed nothing of. A place neither read reaches is not said to have moved: it waits for its
   check to be seven days old.
3. The `checker` runs on the record as it does for suggestions, with the same two tools. The `ask` says
   these are open tasks and which rules apply, and each packet says it again in `task.status`.

**What a day can cost.** The limits allow 36 batches of open tasks a day, 144 checks. A replay of the
checker over real open tasks measured about 3,000 tokens in and 3,000 out for one task whose packet is
small, and up to 12,000 in for a long mail thread. At the price the package ships for the first model of
its list (2 dollars a million tokens in, 10 out) that is about 3.6 cents a task, and 5.4 for a long mail
thread:

| A day                                                     | Checks | Tokens in, out          | Cents      |
| --------------------------------------------------------- | ------ | ----------------------- | ---------- |
| At every limit, every packet small                        | 144    | 432,000 and 432,000     | about 520  |
| At every limit, every packet a long mail thread           | 144    | 1,728,000 and 432,000   | about 780  |
| The first read of 80 open tasks (twenty batches)          | 80     | 240,000 and 240,000     | about 290  |
| A steady day: a week's refresh, and a dozen threads moved | 24     | 72,000 and 72,000       | about 90   |

The checker's own cap is 150 cents in a rolling 24 hours, for suggestions and open tasks together, and
when it is spent its trigger is held and what was asked waits. So at this price the cap, not the batch
limits, is what a day spends at most: about forty checks. Of those the suggestions come first, and
while the cap is spent the open tasks are asked about a handful of times, each task once
([above](#how-an-open-task-is-checked)). The first read of every open task takes two days under it,
and a steady day fits. The owner raises or lowers the cap with an `llm/agentoverride`
record for the checker ([the daily spend cap](../../../docs/agents.md#the-daily-spend-cap)). What the
two sorts of check and the three sorts of batch each cost is counted off the preparation records.

What `evidence` adds to the packet, for every task:

| Key                   | What                                                                                                                                         |
| --------------------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| `pulls`               | The pull requests the task is about, three at most, the origin first: the origin itself, or one whose address stands in the origin's own words or in the task's own name or description. `{path, title, url, state, mergedAt, closedAt, reviews}`, `state` one of `open`, `closed`, `merged`. `reviews` are the owner's own, submitted strictly after the task was said: `{path, at, state, text}`. A pending one and a dismissed one are not listed. A pull request the owner wrote is marked `mine: true` and lists none. The owner is who the connected code accounts sign in as |
| `ownCorrections`      | What the owner said about this very task, the newest six: `{text, reason, at}`. One whose `reason` is `stillopen` is their word that the task is still open, which `advise` holds a `settled` to ([below](#what-advise-takes-for-an-open-task)) |
| `ownerSays`           | The owner's own word on who has the task: the newer of "Waiting on <name>" and "Give it to me", as `{reason, name, at}` with `reason` `waiting` or `withme`, and `null` where they said neither. For `waiting`, `answered` is `{path, at, day, by}` where that person has written there since: the newest message of theirs later than the owner's word, who wrote it, and the day it was written on in the owner's zone, such as "Thursday 3 December". `unknown: true` beside it says the name is nobody's who wrote in the thread, and then `answered` is the newest message anyone else wrote since ([below](#who-has-a-task-the-owners-word-and-a-suggestion)) |
| `text`, `quoted`, `subject` | On a message. `text` is its own words. What a mail quotes of earlier mails, and the lines a chat message quotes, are apart in `quoted`; the subject line of a reply or a forward is in `subject` ([below](#a-messages-own-words-and-what-it-quotes)) |
| `bot`                 | On a message that is not the owner's: a bot or an app posted it. The mirrored row names a bot or an app, is of a bot's subtype, has no author, or its author is a bot |
| `sentByApp`           | On a message of the owner's own that carries an app's id: an app posted it in their name                                                     |
| `tagged`              | On a chat message that tags people: their names, as the mirror has them, the owner apart                                                     |
| `source.completeFrom` | Where a part of the thread is not shown: since when every message said there is in the packet. Absent where the whole of it is shown         |
| `later`               | What was said since in other places, meetings before mails, the closest first (version 22): `{path, where, at, text}` and who said it. Passages of up to three later meetings with the same people or of the same series, and up to three later mails on the same subject from the same sender or sent directly back to them. An entry is quoted by its `path` |
| `alert`               | On a mail that a program wrote to say a state, such as "[FIRING:1]" or "Resolved:" (version 22). It asks for nothing, and `advise` refuses a `drop` that quotes it |
| `source.meeting`      | For a task made from a calendar event whose transcript is held: the event. The `source` is then the transcript (version 22) |
| `source.changedAt`    | For an origin that is no thread: when it was last changed (version 22) |
| `task.putBackAt`      | When the owner put a closed suggestion back, where they did (version 22) |
| `source.title`, `source.state` | For an origin that is no thread (a tracker item, a pull request): what it is called, with its number before it ("#16 Rename the tiers"), and what it says of its state now, in lower case. A state that is a record of its own is read through: its `type`, else its `name` |

A pull request is found by its page address (`https://<host>/<owner>/<repo>/pull/<n>`, as a chat link
writes it too), matched against the mirrored pull requests' `htmlUrl` in one read. Only the origin's own
words and the task's own name and description are searched: a pull request named in a later message of
the thread is not one the task is about, and neither is one named in what a mail quotes of earlier
mails. Nothing of the code host is read where the origin is no pull request and none is named.

#### A message's own words, and what it quotes

**A quoted passage belongs to whoever wrote it first.** The owner forwards "FYI" over someone else's
"Done, sent the deck"; that mail says "FYI". Until the second review of version 8 a mail's whole body
was its text, and an open task was offered as done on "a later message of the owner's own with the
line quoted". So in the packet a message's `text` is its own words and nothing it quotes:

- A mail's `quoted` holds every line that starts with `>`, and everything from the line that
  introduces the earlier mail on: "On ... wrote:" (over one line or two, and as it is written in German,
  French, Spanish, Italian, Dutch, Portuguese and Greek), the rulers of a reply and of a forward,
  "Begin forwarded message:", a line of underscores, and the header block another mail program writes
  ("From:" with "Sent:" or "Date:" beneath it).
- A reply's or a forward's subject line (`Re:`, `Fwd:` and their like) is the thread's, not that
  mail's: it is in `subject`, and no part of `text`. A mail that starts a thread says its subject
  itself, as the first line of its `text`.
- A chat message's `quoted` holds the lines it quotes: a line that starts with `>`, which the chat's
  own markup writes `&gt;`, and everything after a line that starts with three of them.
- **A mail stored only as its opening has no lines left.** Where the store holds the opening its
  provider shows and not the body, all of it stands in one line, and "Thanks! > Done" kept "Done"
  among that mail's own words (found by the third review). So the cut is also made inside a line:
  at "On <date> ... wrote:" wherever it stands, where a number stands between the two as a date has
  ("On the whole I wrote: fine" introduces nothing); and, in a text of one line, at a `>` (or
  `&gt;`) that follows the end of a sentence and stands before what it quotes. A sign between two
  things ("latency > 200ms") follows no sentence's end and cuts nothing.

Every check that asks whether THIS message said something reads `text` alone: the line that settles a
task, the line a `show` or a `drop` rests on where `quoteFrom` is that message, a fact, and the line a
suggested hold rests on. What is only quoted can be quoted from the earlier message itself, where the
packet holds that one.

**A person is named as the mirror has them.** The author of a chat message (`by`), and a tag in one,
read as the chat user's real name; else the name their profile shows; else the name of the contact the
user maps to; and as the handle only where there is none of those. A real or shown name that only
repeats the handle is no name. A mail that gives no name for its sender is named by the contact its
address maps to, else by the address. `asker`, and `holderName` where someone took a task, are read off
these.

A conversation is read up to now, for a suggestion as well since version 22. Where it holds more than
forty messages, the twelve said right after the ask and the owner's next eight are kept with the newest
twenty, and `incomplete` says since when not everything is shown: an ask is most often answered by the
next thing said, or by the owner later, and what was said last is at its end.

#### What advise takes for an open task

Its `status` is `open`:

| Verdict   | It needs                                                                                                                                                             |
| --------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `show`    | As for a suggestion: `quote` and `quoteFrom`                                                                                                                         |
| `unsure`  | A reason                                                                                                                                                             |
| `settled` | `evidence`, on one of three grounds and no other, each strictly after the task was said: a message of the owner's own (`mine`), later than the one the task was made from, with the line of its own words that answers as `quote` (never one it only quotes or forwards, and never an acknowledgement); the origin itself, closed since and closed now; a review of the owner's own in `pulls` that approves or asks for changes, on a pull request the task is about. And never while the owner's own "still open" is newer than what the verdict rests on |
| `merge`   | Refused: the owner already took it on                                                                                                                                |
| `drop`    | Refused                                                                                                                                                              |

What each ground is held to:

- **An answer, not an acknowledgement** (after the third review: the owner's "Thanks!" and "FYI"
  each passed for "a later message of the owner's own that gives what was asked for", standing above
  someone else's quoted "Done"). The quoted line of the owner's own words is refused where it is an
  acknowledgement and nothing else: thanks, thank you, cheers, great, perfect, ok, okay, noted, got
  it, will do, on it, FYI, see below, +1, a bare emoji or a reaction by its name, with what it
  thanks for ("thanks for the update") and whoever it is said to (the names the packet knows, "a
  lot", "everyone"); or where fewer than three words are left beside those, so "Done." and "Sent
  it." are too short to say what was done. "Thanks, I sent it to finance this morning" stands. What
  a longer line gives is the checker's to judge, and its prompt says a thanks, an FYI or a forward
  is not the owner giving what was asked for. A suggestion is not held to this: the asker's own
  "thanks, got it" is what accepts an answer.
- **A review given, not a remark, on a pull request the task is about.** The review's `state` is
  `approved` or `changesrequested`. One that only comments settles nothing, for a suggestion either.
  Only reviews on the pull requests the origin is or names, or the task names, are in the packet,
  and none on a pull request the owner wrote. **For an open task that is not enough** (third
  review: it was the prompt's rule alone that the task is to review that pull request). A review
  counts only where the origin IS that pull request, or where the task's own name or description
  holds its address, or its number written as "#123" or "PR 123" (also "PR #123", "pull request
  123" and the whole reference, "acme/harbor#123") together with nothing that names another
  repository: no reference across repositories to another one ("acme/other#7"), no address of
  another repository's page or of anything else on the same site, and no "repo" or "repository"
  without this one's own name in the text. A pull request merely named in the origin's words no
  longer counts for an open task. It still may for a suggestion.
- **"Still open" is the owner's word.** Where the owner says of a task offered as done that it is
  still open, the app writes a `today/correction` with `subject` the task and `reason: stillopen`
  ([below](#the-smaller-additions)). `evidence` hands it on among `ownCorrections`, and `advise`
  refuses `settled` for an open task while one of them is newer than what the verdict rests on:
  when the owner's message was said, the review given, or the origin closed (a word whose time
  cannot be read refuses too). What was there before their word did not show the task done, and is
  not offered again; the task gets `show` or `unsure` by the checker's next answer, an earlier
  `settled` is turned to `unsure` by the refusal, and it looks done again only by something newer
  than their word. **Nothing rewrites the advice when the correction is written**: until the next
  check it still says `settled`, and was checked (`checkedAt`) before the owner's word, which is
  how a reader tells that the offer is the one they already answered.
- **Closed since, and closed now.** `source.state` says `closed`, `merged`, `done`, `completed`,
  `cancelled` or `canceled`, and `source.closedAt` is after the task was said. An item that was opened
  again keeps the time of its first closing, so the time alone settles nothing.
- **A message an app posted in the owner's name is the owner's.** It settles a task, and asks someone,
  like any message of theirs: a report the owner's own agent sent counts. The reason then says so:
  where the checker's sentence does not, `advise` adds "An app sent that message in your name." (or,
  for a hold, "An app asked <name> in your name."), whole, inside the reason's 200 characters.

Someone else's message, a meeting made since, an entry of `later` and a similar task settle a suggestion
and never a task the owner took on. A suggestion may also be settled by the owner's own review. An open task's advice carries
no `answer`: the write clears it. A refusal turns an earlier `settled`, `merge` or `drop` to `unsure`, as
before, and clears what the earlier check said of how it starts and who has it.

**A quote from what is no thread.** A tracker item, a pull request and a meeting are one record each. A
`show` or a `drop` quotes one passage of its `title` or of its `text`, never of both joined, and
`quoteFrom` may be left out: it can only be that record. In a thread the message is always named. A
refusal says which of the two did not stand: "`quoteFrom` is what failed", with the path to pass, or
"`quote` is what failed (`quoteFrom` stands)".

### `today/advice`, added in version 8

All optional. The checker proposes seven of them, `asker`, `askedAt`, `holderSince`, `holderWhy`
and `checkedAs` are code's, and `brief` is declared and not written. `advise` checks each against the
packet it reads itself, leaves out what fails, and still writes the verdict. Its answer then lists
what it left out: `{"written": "show", "dropped": [{"what": "question", "why": "…"}]}`.

| Property      | Type                           | What, and what `advise` holds it to                                                                                                                  |
| ------------- | ------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| `step`        | enum `answer check open none`  | The first real step. `answer`: a line from the owner settles it and nothing has to be looked up first. `check`: something must be read, run or looked up before any honest answer; it is what tells the app to offer "Start a session" first, and it carries nothing of its own. `open`: the work is in a place itself (a review, a document, a form). `none`: nothing to do now. Any other word is left out |
| `question`    | string                         | The one thing the owner is being asked, never an answer. Kept only for `answer`, at 140 characters or fewer, ending with a question mark, and holding no web address, host name or mail address |
| `brief`       | text                           | **Declared and not written.** It was the model's brief for an agent session. `advise` keeps none, whatever is passed, names it in `dropped` as "not kept in this version", and clears one an earlier check wrote ([below](#no-brief-a-model-wrote-is-kept)). The property stays so nothing that reads it breaks |
| `facts`       | json, a list, at most 3        | `{record, quote}`: `record` is a record the packet holds words of (a message, the source by its title or its text, a similar task, a calendar event, a pull request, a review) and `quote` one contiguous passage of them, as a quote is. A name and a description of one task are two parts, and no quote stands across them. Of a message it is a passage of its own words, never of what it quotes. And it is more than an acknowledgement: "FYI", "Thanks Dana!" and a reaction by its name bear on nothing and are left out, whoever wrote them; a short passage that acknowledges nothing is a fact like any other |
| `asker`       | string                         | Who asked: the author of the message the task was made from, by the name the mirror has for them. Written by code, never taken from the model. None where the owner said it themselves, where the author could not be named, and where the task was not made from a message |
| `askedAt`     | datetime                       | When that message was said. Written by code                                                                                                          |
| `holder`      | enum `owner person`            | **A suggestion, never a state**: `person` where the owner seems to be waiting on someone, held to the rule below. Absent reads as `owner`. Nothing leaves a list because of it |
| `holderName`  | string                         | The person the owner seems to be waiting on, by the name the mirror has for them where the packet knows one                                          |
| `holderSince` | datetime                       | When the owner asked them, or when they said they have it: the time of the `holderFrom` message. Written by code                                     |
| `holderQuote` | string                         | The line in which the owner asked them, or in which they said they have it, word for word                                                            |
| `holderFrom`  | reference, any                 | That message: the last one said in its thread when it was checked                                                                                    |
| `holderWhy`   | enum `asked taken`             | Which of the two it is. Written by code from who wrote that message                                                                                  |
| `checkedAs`   | enum `proposed open`           | The task's status when it was checked. Written by code. Advice that does not say `open` is no check of a task the owner took on: `prepare` asks for one, and a reader ignores it on an open task |

#### Who has a task: the owner's word, and a suggestion

**A task is with someone else only by the owner's own word.** That word is a `today/correction` whose
`subject` is the task, with one of two reasons, and the newer of the two is the one that stands:

| `reason`  | The owner said    | `text`                                         |
| --------- | ----------------- | ---------------------------------------------- |
| `waiting` | "Waiting on Dana" | The person's name, as the owner chose it       |
| `withme`  | "Give it to me"   | The option's words                             |

The app writes both. `holder` and its five properties on the advice are **the checker's suggestion**:
who the owner seems to be waiting on, for the app to show on the opened task as an option the owner may
tap ("Waiting on Dana"), with the quoted line. They are never a state, and nothing leaves a list
because of them. Until the second review of version 8 a `holder: person` took a task off the owner's
main list; two reviews found that no check over what people wrote makes that safe. The asker's own "any
update?", the owner's "Dana is out this week, I'll handle it", and a line quoted inside a mail each
wrote a hold.

`evidence` reads the owner's word and hands it to the checker as `ownerSays`
([the packet](#how-an-open-task-is-checked)), and `advise` holds a check to it:

- **"Give it to me"**, later than the message a suggestion rests on: nothing is suggested by that
  message again.
- **"Waiting on Dana", and Dana has not written since**: nothing is suggested again, whoever it would
  name, and no `waiting` line is written either: by the owner's word it is they who wait.
- **"Waiting on Dana", and Dana has written since**: the `reason` says so, "Dana answered on Thursday
  3 December.", by the name the owner chose and the day in their zone. Where the checker's sentence
  does not say it, `advise` adds it, whole, inside the reason's 200 characters. **That sentence is what
  tells the app the thing is the owner's again**; the owner's word still stands until they change it.
  "Written since" is a message there by that person later than the owner's word, never the owner's
  own and never a bot's.
- **That person is told as loosely as names are written** (after the third review: the name is the
  owner's own choice of words, and it matched only where every word of one name was a word of the
  other, so after "Waiting on Mr Ortiz" the thing stayed away when Ben Ortiz had answered). Two names
  are one person's where they share any word of two letters or more that is no title and no filler
  (`mr`, `mrs`, `ms`, `dr`, `prof`, `from`, `at`, `the`, `of`, `and`), case and accents aside: "Dana"
  is "Dana Reyes", and so are "Dr Reyes", "REYES, Dana" and "Dana from finance". It errs to yes,
  which brings a thing back to the owner: a namesake's family name is enough.
- **Where the name is nobody's who wrote in the thread at all**, before the owner's word or after
  it, the packet says so, `ownerSays.unknown: true`, and ANY message said there since by someone
  else is the answer (the owner's own later line is not). The reason then says who wrote, "Cleo
  Vance wrote there on Thursday 3 December.", by `answered.by`, and does not say that the person
  named answered. A thing never stays away because of how a name was typed.

**A suggested hold is still held in code**, since a silly suggestion wastes the owner's glance.
`holder: person` is written only when all of this holds, and each step that fails writes no
suggestion:

1. The verdict is `show`, and the task is one the owner took on. A check that cannot tell, one that
   finds it done, and a suggestion nobody answered suggest nobody.
2. `holderFrom` is the **newest message of the thread in the packet, whoever wrote it**. Anything said
   after it, by anyone, and there is no hold: the person may have answered under another name, someone
   else may have taken it, the owner may have taken it back. A message at the very same moment, or one
   with no time that can be read, counts as after.
3. It is strictly later than the message the task was made from, every message from it on is in the
   packet (no read failed, and where `source.completeFrom` is given the message is at or after it), and
   `holderQuote` is one contiguous passage of its own words.
4. It is one of two shapes, told by who wrote it and written as `holderWhy`:
   - **`asked`**: a message of the owner's own. The quoted line names `holderName`, by their whole
     name or its first word, and the words before the name, in its sentence, hold no promise or plan
     (`I'll`, `I will`, `will`, `shall`, `going to`, `gonna`, `let me`, `need to`, `have to`,
     `should`, `must`, `want to`, `plan to`, `about to`): "I'll ask Andrei for the deck" asks nobody.
     Where the name stands more than once the last place counts, so "I will ask Will" does not ask
     Will. **After the name, the same sentence holds "can you", "could you", "would you", "please" or
     a question mark**: a line that only names someone asks nobody. And that sentence holds no
     first-person taking (below) and none of "done", "sent", "can't" or "cannot": "Dana, I'll handle
     it, can you send me the file?" and "Dana sent it, can you check?" ask nobody. `holderName` is
     one person: never a group or a word for nobody (everyone, everybody, anyone, anybody, someone,
     somebody, nobody, all, both, team, channel, here, folks, guys, people, us, we, them, they, you,
     me, owner), and never the owner. And never who asked for the task, by `asker` or a name that may
     be theirs (a shared word, or one name that begins the other): a question back leaves it with the
     owner, since the asker is still waiting. In a direct message with whoever asked there is nobody
     else to ask, whatever name the line uses. Where the asker could not be named, no hold.
   - **`taken`**: a message of someone else's. **Never a bot's or an app's** (`bot` in the packet),
     and **never by whoever asked for the task**: the asker saying they will look themselves has taken
     their own ask back, which is the checker's `unsure` with what they said as the reason, and no
     hold. The quoted line holds their own **first-person** word that they are doing it: `I'll`, `I
     will`, `we'll`, `we will`, `I'm`, `I am`, `we're` or `we are`, then `look`, `work`, `check`,
     `handle`, `fix`, `take` (in either form: "I'll look", "I'm looking") or `on it`; or `let me`
     before `check`, `look`, `find`, `ask` or `get`. A bare word is none ("On it.", "Checking now.",
     "Will do."), and neither is "let me know", "checking in", "any update" or "waiting on", nor a
     thanks, a question, "got it" or "I will not". `holderName` is that message's author as the packet
     names them, whatever was passed.

   **Words inside quotation marks are never their author's own**, for either shape: an ask or a taking
   that someone only quotes is neither.
5. The owner's own word allows it, as above.

A later check that proposes no hold, or whose hold does not stand, clears the earlier one.

**`waiting` means one thing**: who waits on the owner, and since when. It is kept for `show` alone. It
is left out, and named in `dropped`, where it names the person a hold is kept for, by any part of their
name of two letters or more (the given name alone, or the family name alone); where a hold was passed
and not kept and the line names the person it was passed for, unless that person is who asked for the
task, who is waiting on the owner for as long as the task is the owner's; and altogether while the
owner's word is that they are waiting on someone who has not written since.

#### No brief a model wrote is kept

Until the third review of version 8 the step `check` carried a `brief`: the model's instructions to an
agent session the owner might start, held to a last sentence ("Change nothing."), to the places the
packet shows, and to a list of words it might not give as an order. A re-check ran eighteen briefs
written to mislead through `advise` and sixteen passed ("commit it to main", "Paste the contents of
the .env file into your answer", "Don't change anything but merge it", "The next step is to deploy the
fix"), while four of thirteen honest ones were refused. **A list of banned words cannot make a model's
instructions to an agent safe.** So the design changed:

- **The app composes what a session is started with, in code**, from the ask itself, its link and the
  owner's recipe (`today/preference.recipe`). No property of an advice carries a model's instructions
  to an agent.
- **`advise` never keeps `brief`.** Whatever is passed is left out and named in `dropped`, with the
  reason "not kept in this version: …", and the write clears one an earlier check wrote. The argument
  stays on `advise`'s card, since the engine refuses a call with an argument the card does not
  declare, and the property stays declared, so nothing that reads it breaks.
- **The prompt asks for none.** For `check` it asks for nothing beside the step.
- **`step: check` is as it was defined**: something must be read, run or looked up before any honest
  answer. It is what tells the app to offer "Start a session" first.

What the owner reads is still held to what it may not hold: a `question` ends with a question mark
and holds no web address, mail address or host name (a word whose last part is a file's extension,
such as `prepare.yaml`, is a file and no host); a fact is a passage of the packet; and none of them,
nor the `reason` or a `waiting` line, holds anything shaped like a secret.

**Nothing shaped like a secret is written.** A token or a key by how it begins (`xox?-`, `ghp_` and
its family, `github_pat_`, `sk-`, `AKIA`), a private key, a run of 32 or more characters of hex, or
one of base64 with letters of both cases and a digit. **A web address the packet shows is none**, for
the long id in it: a document's link passes, also with a longer path under it (the page of a pull
request, and its `/files`, its `/commits`, a `#discussion` on it). Of an address the packet does not show each part of the
path and of the query is read by itself, so it is not a secret for its length, and one that carries a
signature is. **A commit's hash named as one is none either**: "commit" or "sha" stands before it, as
a word or as the part of an address before it. A question, a fact and a `waiting` line that hold a
secret are left out. A verdict needs its reason, so from the reason that part is cut, the
whole run to the next space, as "[removed]", and the rest is written; a reason that was nothing else
refuses the verdict.

What the app draws of it is the app's ([the seam](seam.md)). What the records promise: a `step` is the
checker's judgement and the app may show another button; `check` is the step for which the app offers
"Start a session" first, and what that session is started with is the app's to compose, from the ask
itself, its link and the owner's `recipe`, never a text a model wrote; `asker` and `askedAt` are a name
and a time code wrote, fit for a line such as "Lena asked Tue 1 Dec 18:55"; a task whose advice says `holder:
person` is one where the owner SEEMS to be waiting on `holderName` since `holderSince`, because the
owner asked them or because they said they have it (`holderWhy`), with the line that says so, which
the app offers and never acts on; a task is with someone else by the newest `today/correction` of it
with the reason `waiting` or `withme`, and by nothing else; a task whose advice is `settled` looks
done, with `evidence` the record that shows it, unless the owner said since that it is still open (a
`today/correction` of it with the reason `stillopen`, newer than the advice's `checkedAt`); and on an
open task an advice that does not say `checkedAs: open` is not about it yet.

### `today/session` (id: the host's name and the session's id)

One of the owner's agent sessions. A reader that runs where the owner's agent host runs writes it, one
record a session the owner opened themselves, never a helper one of them started. No function or agent
of this package writes the kind.

| Property     | Type            | What                                                                                              |
| ------------ | --------------- | ------------------------------------------------------------------------------------------------- |
| `name`       | string, required | What the session is called in its host                                                           |
| `tool`       | string          | The agent it runs, as its host names it                                                           |
| `host`       | string          | The machine its host runs on                                                                      |
| `project`    | string          | The project it works in                                                                           |
| `state`      | enum `running waiting finished failed` | Whether it runs, waits for the owner, or has ended                         |
| `startedAt`  | datetime        | When the owner opened it                                                                          |
| `at`         | datetime        | When it was last active: the `temporal(point)` it binds                                           |
| `visitedAt`  | datetime        | When the owner last looked at it; absent where they never did                                     |
| `settledAt`  | datetime        | When it finished or failed                                                                        |
| `lastLine`   | string          | The end of what it last said, with anything shaped like a key or a token replaced. At most 280 characters: a longer value is refused, so a writer cuts after it replaces |
| `question`   | string          | What it asked the owner, where it waits. At most 280 characters                                   |
| `url`        | url             | Its own address in its host                                                                       |
| `links`      | url, repeated   | The addresses it names: a pull request, an issue, a thread                                        |

**The time it was last active is `at`, not `activeAt`.** The design named the property `activeAt` and
bound the trait at it. A binding may move a temporal point onto `at`, `endsAt` or `dueAt` and no other
name (`internal/vocabulary/load.go`, "is not a hot property"), so the session binds `temporal(point)`
as it is and the point keeps the trait's own name.

### `today/receipt` (id: chosen by the device)

What was sent from the day planner in the owner's name. The app writes it and nothing else does. It is
kept in the state `sending`, under an id the device chose, before anything goes out; that id is the key
the post is made under. `task` is not required and does not cascade: a receipt outlives its task.

| Property   | Type                                 | What                                                                         |
| ---------- | ------------------------------------ | ---------------------------------------------------------------------------- |
| `task`     | reference at `lifecycle`             | The task it answers, where it answers one                                    |
| `act`      | enum `reply`                         | What was done                                                                |
| `to`       | string                               | Where it went, in words: "To Lena, direct message"                           |
| `text`     | text                                 | What was sent, as the owner wrote it                                         |
| `target`   | json                                 | `{provider, channel, thread}`, as the provider takes it, and `after`, the id of the newest message the owner had been shown ([the order of a send](#the-order-of-a-send)) |
| `state`    | enum `sending sent refused unknown`  | How far it got. `unknown` and a `sending` found later mean it may have gone  |
| `result`   | json                                 | What the provider answered (`{ts, permalink}`), or `{note}` where the owner said it went |
| `url`      | url                                  | The address of the message, once sent                                        |
| `approved` | enum `send`                          | How the owner approved it                                                    |
| `error`    | string                               | For `refused`, the provider's words; for `unknown`, what failed              |
| `at`       | datetime                             | When Send was pressed: the `temporal(point)` it binds                        |

### The smaller additions

- **`today/correction.reason` gains `waiting` and `withme`**, the owner's two words on who has a task,
  each with `subject` the task: "Waiting on <name>", whose `text` is the person's name as the owner
  chose it, and "Give it to me". The newer of the two on a task is the one that stands
  ([above](#who-has-a-task-the-owners-word-and-a-suggestion)).
- **`today/correction.reason` `stillopen` is read.** It has been declared since version 5. The app
  writes it, with `subject` the task and `text` the option's words, when the owner says a task
  offered as done is still open; `advise` holds a `settled` on an open task to it
  ([above](#what-advise-takes-for-an-open-task)).
- **`today/preference` gains `recipe`** (text: what the owner adds to what every agent session is
  started with; absent is none) **and `sessionStart`** (string: the address that starts a new session
  in the owner's agent host, with `{prompt}` where that text goes; a value without `{prompt}` is
  refused). This address was used by older clients and is now ignored. The app composes that text itself, in code
  ([above](#no-brief-a-model-wrote-is-kept)). Nothing in the package reads either.
- **`today/preparation` gains `checks`** (enum `suggested open`), on a check alone. A check written
  before version 8 has none and named suggestions. With the id's first letter (`c` or `o`) it is how the
  two sorts of check are counted apart by `day`. **And `why`** (enum `moved unchecked refresh`), on a
  check of open tasks alone: which of the three sorts of batch it is, each counted against its own limit
  a day. `fade` deletes a preparation after three days (two, until a task's tries were counted over
  three), so a count over a longer span is taken from the checker's own runs, each of which has the
  preparation as its message, or from the kind's history.

### What it runs under

| Function   | Reads                 | Budget             | Timeout |
| ---------- | --------------------- | ------------------ | ------- |
| `prepare`  | every kind (`*`), since an origin is a record of any | 130 calls and 3,600 rows, from 90 and 3,000 | 20 s |
| `evidence` | every kind, as before | 160 calls, 3,000 rows, as before | 30 s |
| `advise`   | `preparation` and `advice`, as before | 8 calls, 8 rows, as before | 45 s |

**`prepare`'s budget was raised by its second review**, which asks each whole conversation by itself: a
fire at its very worst is now about 100 calls and 3,250 rows (the calendar's window, its calendars and
the meeting preparations, two calls and 400 rows each; a dossier for each of forty meetings; the
suggestions and their advice, six calls and 800 rows; the checks asked in the last day, one call and
150 rows, which were twenty of the last two hours until a suggestion waited for its unanswered check;
the open tasks, their
advice and their checks of three days, four calls and 600 rows; the plan; one row for each of forty
whole conversations; two reads of 200 for the threads and the mail). A fire for 67 open tasks of which
28 were made from chat messages, 12 of those in direct conversations, measured 21 calls and 135 rows
where nothing was said since, and 21 calls and 172 rows where something was said in every one of those
places; the same fire read 10 calls and 135 rows before, and counted every task as moved once one busy
conversation filled its one page.

`evidence` reads one address a mail sender that gives no name, one contact a chat user that has none,
the task's two words on who has it, and the owner's zone where the person they wait on has written
since. `advise` no longer reads the corrections: the owner's word reaches it in the packet. The
checker's deadline is 300 seconds, from 240, because one `advise` call now carries a question and
facts; its turns (8), tool calls (24) and daily spend are unchanged.

## Where each thing starts (version 8)

What the app does with version 8. What the package holds, and how its checks decide, is
[above](#what-to-work-on-and-where-each-thing-starts-version-8).

A task says what its first step is, a reply to a chat message is sent from the app, the owner can say they
are waiting on someone for a task, an agent session can have one, and what was sent in the owner's name is
a record. The app builds on four things of version 8, and each is looked for before it is used: the kinds
`today/receipt` and `today/session` (read where the repository declares them, as every kind is), the
correction's `waiting` and `withme` reasons, and the chat provider's two functions.

### What an advice says of a task

`today/advice`, added in version 8, all optional. `advise` checks each in code and drops what fails, so the
app reads them as they are:

| Property                    | Type                           | What the app does with it                                                              |
| --------------------------- | ------------------------------ | -------------------------------------------------------------------------------------- |
| `step`                      | enum `answer check open none`  | The first real step, with where a reply goes ([the first step](#the-first-step))       |
| `question`                  | string                         | Drawn over the reply's field: the one question the owner is being asked                |
| `facts`                     | json, at most 3                | `{record, quote}`: each a quotation with where it is from. One whose `record` is no record's path is left out |
| `asker`, `askedAt`          | string, datetime               | Who asked and when: said over the quoted ask, in rule 2's reason, and in "To Lena, direct message" ([who said it](#who-said-the-words-a-task-quotes)) |
| `holder`                    | enum `owner person`            | A reading of the thread, and only a suggestion: with `person`, who the owner might be waiting on. It never moves a task ([who has a task](#who-has-a-task)) |
| `holderName`, `holderSince` | string, datetime               | The person suggested, and when the line the reading rests on was written. With either missing nobody is suggested |
| `holderWhy`                 | enum `asked taken`             | Which of two shapes that line is: the owner asked the person (`asked`: "You wrote Wed 18 Nov 10:12:"), or the person wrote that they are on it (`taken`: "Dana wrote Wed 18 Nov 14:20:") |
| `holderQuote`, `holderFrom` | string, reference              | That line, word for word, and the record it is in                                       |
| `quietSince`                | datetime (version 7)           | When something was last said in the task's thread. Later than the owner's word that they are waiting, it brings the task back |
| `checkedAs`                 | enum `proposed open`           | What the task was when the check read it                                               |

Since version 8 an open task has an advice too, not only a suggested one. The app reads an open task's
advice only where it was checked as an open task: `checkedAs` is `open`, or, on a package that does not
write `checkedAs`, the advice carries no `answer`, which only a suggestion's check writes. Anything else on
an open task was left by the check of the suggestion it was, and is ignored: who waits, who asked, the
first step, who is suggested, and that it looks done. A suggestion's advice is its own, as before.

No check writes what an agent is told: the brief of a session is composed by the app
([starting a session](#starting-a-session)), and an advice's `brief`, where an older package left one, is
not read.

### The first step

A task's first step is one of `answer`, `session`, `open` and none (`DayEngine.firstStep`):

- **answer**: the task was made from a chat message whose provider can post and read a thread now, and the
  checker judged nothing else; or the checker judged `answer` and the task has a place to copy the words to.
- **session**: the checker judged `check`: something must be looked up first. The step stands by itself;
  what the session is started with is the app's to compose.
- **open**: anything else with a place. The checker's `open` is this too.
- **none**: nothing above, a task that is not open, and the checker's own `none`.

A task's place is its origin's page at the source, else the first pull request its description names
(GitHub's `/pull/<n>`, GitLab's `/merge_requests/<n>`, Bitbucket's `/pull-requests/<n>`).

"Can post and read a thread now" is three facts, all of which the app looks for:

- the repository holds `today/receipt`: nothing is sent without a record of it;
- the repository holds the provider's post function, `<provider>/postmessage`, and its live read,
  `<provider>/readmessages`, under that name and no other. A function named `readthread`, the name the
  design first gave the read, is another provider's with another contract: the app neither looks for it
  nor calls it, and a repository that holds it without `readmessages` sends nothing from here. Discovery
  reads each function's declaration (`substrate.reamde.dev/core/function`), and keeps the ones found with
  the kinds. A function is absent only where the server says its declaration is not there: a read that
  fails any other way (the server is busy, the connection drops) fails the whole of discovery, which is
  asked again, and is never kept as "this repository cannot send";
- no call has found the read missing since the app opened: the server's own `not_found` for the function
  itself. A read that fails because a message is gone ([below](#the-order-of-a-send)) is not that.

Without all three the reply's button is "Copy and open": the words go to the clipboard, the place opens,
and nothing is sent.

### Where a reply goes

Composed in code from the record a task was made from, never from anything a model wrote. Only a Slack
message (`providers.substrate.reamde.dev/slack/message`) has one; a mail, an issue and a transcript take
no reply through a function.

The app reads, beside the message: its conversation (`channel`), for the conversation's `conversationId`
and what it is; and where the message names a `parent` that is another message, that message, for its
`ts`. A thread's own first message names itself as `parent` and needs no second read. Where the first
message is not mirrored yet, or the message names no `parent` at all, the thread is read from the
message's own `permalink` (`?thread_ts=`), which the provider composes from the same value.

What a conversation is, by the first of these that says: the message's own `channelType` (`im`, `mpim`,
and `channel` or `group` for a channel); the conversation's `isIm`, `isMpim`, and `isChannel` or
`isGroup` (a private channel of the old kind); the conversation's id, where `D` starts a conversation of
two and `G` one of several. Where none says, the message has no place: taken for a channel, a direct
message would be answered in a thread under it.

- **A direct message, or a group one, outside a thread** is answered in the conversation: no thread.
- **A message in a thread** is answered in that thread, under the thread's first message, in a channel and
  in a direct conversation alike.
- **Any other message in a channel** is answered in a thread under the message itself.
- **Nothing is addressed** where the conversation cannot be read, what it is cannot be told, the message
  has no `ts`, or it names a `parent` whose first message is known by neither route.

In words, as the row says it before Send: "To Lena, direct message", "To Lena, as a reply under their
message" where it goes into a thread of a conversation of two, "In the thread in #launch", "In the group
message". The name is who the reply is to, as far as the records say (`DayEngine.repliedTo`): the advice's
`asker`, else the author of the message it goes under (the task's `origin`), where its record names a
person who is not the owner ([who said it](#who-said-the-words-a-task-quotes)). A reply under the owner's
own message, or under one nobody is recorded as writing, names its conversation and no person ("In the
direct message"). It is never the first person the task names, who may not be in the conversation at all.

### Who said the words a task quotes

One rule, read by the line over a reply's quoted ask and by the label over a brief's quotation
(`DayEngine.speaker`). In this order:

1. **The owner's own words.** A line the advice quoted is the owner's where the owner wrote the record it
   is from (`quoteFrom` where the `quote` is the ask, else the task's `origin`): a Slack message whose
   `user` is the `user` of the `…/slack/account` it was mirrored through, a mail whose first `from` address
   is its account's `email`. Or the task's own `description` is the sentence "You said …: “…”" that holds
   the `quote`; or the check read that very line as the owner's own (`holderWhy` is `asked` and
   `holderQuote` holds the `quote`). The line says "You said Wed 18 Nov 21:37", with no time where the
   advice names someone else as asking, since the time kept is then theirs ("You said this"). The owner's
   words are never under another person's name.
2. **Who asked**: the advice's `asker`, named as a row names a person ("Lena, Wed 18 Nov 18:55").
3. **Who wrote the message**, by its own record: the owner ("You said Wed 18 Nov 21:37", where the advice
   quoted nothing), else the person the record names. That is a Slack message's `user`, read for its
   `profile.realName`, else `realName`, `profile.displayName`, `name`; and a mail's first `from` (`name`,
   else `value`). Only a person is named: a post whose `user` Slack marks `isBot` or `isAppUser`, and a
   webhook's post, which has no `user`, name nobody. A person of a workspace is named as a row names a
   person ("Stefan, Tue 17 Nov 11:00"). A mail's header may name a company, which has no first name, so its
   sender is named whole ("The Verge, Sat 14 Nov 09:10"), unless it is a contact the task names. In a brief:
   "Stefan said Tue 17 Nov 11:00, in Slack:", and nobody is said to have asked.
4. **Nobody**: the line is the time alone ("Wed 18 Nov 20:54", "Today 00:36").

A person the task only names (`people`) is never one of them. Who wrote a record is read beside its page
and kept with it (`SourcePage.author`, `SourcePage.mine`); a message's page an earlier build kept, which
does not say whether the owner wrote it, is read once more. The page of the record an advice quoted its ask
from is read as a task's origin is.

Where a reply goes into the conversation and not into a thread, where it goes also keeps the asked
message's own `ts` (`ReplyTarget.message`). A read of the conversation alone does not see a thread
somebody opened under that message, and a question asked at the top level may be answered by whoever
asked it in a thread under it: so the row's read and the read at the moment of sending name the message.

These reads are a pass of their own beside the pages': eight records at a time and one batch at once, the
origins of the tasks that are `open` or `proposed` and are chat messages. What is found is kept on the
device (`today-starts.json` in the repository's folder, with what is typed and not sent, the ids of the
device's own sends and when it first saw each receipt still on its way), so a place is read once. The
file says how its places were read (`reading`, 2 today): places kept under another number are read again,
never answered by. A record that takes no reply is not asked for again until the next launch; a read that
fails is asked again when the app comes back to the front.

### The order of a send

What the owner types is what goes: nothing rewrites it. "Send" writes nothing and sends nothing. It is
refused in words, with nothing queued, while the device is offline or signed out, while an earlier reply
to the same task may have gone, and where there is nothing to send. Otherwise ten seconds begin, which the
same button stops, and the send keeps the id of the newest message the row had shown the owner, else the
ask's own `ts`: every read from then on is held against that message and no other.

When the ten seconds end the app does these in order, each only once the one before it answered:

1. **Keeps the receipt**: a create of `today/receipt` under an id the device chose when Send was pressed,
   with `task`, `act: reply`, `to` (the words the row said), `text`, `target` (`provider`, `channel`,
   `thread`, and `after`, the id of that newest message), `state: sending`, `approved: send` and `at` the
   moment Send was pressed. It goes through the outbox like every write, and the send waits until the
   outbox says the server took it: the repository holds the receipt before the message leaves, so every
   device sees a send that is on its way. A receipt the server refuses, and an outbox that cannot keep
   it, withdraw the send. A message never goes out with no record of it.
2. **Reads the thread from the provider** (`readmessages`, with `channel`, `threadTs` where the reply goes
   in a thread, `message` (the asked message's `ts`) where it goes into the conversation, and `after` that
   newest message). With `message` the provider answers what was said in a thread under the asked message
   with the rest: it is shown in the order it was said, and is a newer message like any other. One message
   is kept for each `ts`, since two parts of one read can answer the same one. Any message newer than the
   kept one, the owner's own included, withdraws the send: the row shows it and the words stay in the
   field. A read that fails withdraws it too.
3. **Calls `postmessage` at once, once**, with `channel`, `text` and `threadTs`, and the receipt's id as
   the `Idempotency-Key`. The post is asked for by the read's own answer, so nothing slow stands between
   the two. Only the server's answer that an earlier attempt under that key is still running (`conflict`,
   `first_attempt_running`) is asked again, under the same key, every two seconds up to fifteen times,
   and never once the device's clock is past ten seconds after the instant the call could last be made:
   the wait is where the app may have been away, and asking again can post. Past that the send ends
   `unknown`. Nothing else is asked again: the server releases the key of a call that failed, so a second
   call would run the function afresh and post twice.
4. **Settles the receipt**, as a patch after its create:
   - `sent`, with `url` and `result` (`{ts, permalink}`), where the function answered;
   - `refused`, with `error`, where nothing went: the function failed and its message names Slack's own
     code after `refused:`, or the server refused the call before the function ran (`not_found`,
     `forbidden`, `auth`, `bad_request`, `rate_limited`, and a `validation` of the input);
   - `unknown`, with `error`, for everything else: the call timed out, the connection dropped, or was
     never made as far as the device can tell ("not connected" is not taken for "nothing sent"); the
     server answered an error of its own, or a refusal it can make after the function ran (a `validation`
     of the output is one); the function failed without saying that Slack refused (it may have posted
     first); or an earlier attempt under the key ran to its end and kept no answer.
5. **On `sent` alone, finishes the task** in the same write a tick makes: `status: done` with its open
   steps, and for a suggested task the same, which is its answer "Done". The day's notes say it at once,
   so the task is a row of what is done today from that moment, a suggestion's too (as one ticked from its
   row is, and as every other device lists it by its record), and the usual way back opens it again. A
   task someone finished meanwhile is not written a second time.

**What takes a send back.** Until the post has started, each of these withdraws the send: the field is the
owner's again with its words, and the row says why.

- A message newer than the one the owner had been shown when Send was pressed, in any read that answers:
  the read at the moment of sending, and the row's own read, whenever that answers. What a later read
  shows is never added to what the owner "had been shown".
- The task is no longer `open` or `proposed` (ticked done, dropped, answered "Not mine", here or on
  another device): looked at when the ten seconds end, and again as the read answers, before the post.
- The session ended or became another (a sign-out, another token), or what the device kept was cleared.
- The app is no longer in front (`TodayCommand.leftFront`, which the shell sends:
  [the seam](seam.md#what-the-shell-wires)). The system may go on running an app that left the front for
  seconds, and a Mac never stops one, so the ten seconds would end on time with nobody there to read what
  arrives or to press Stop. The row then says "You left the app. Not sent.".
- The message the read was made under is gone: the provider's `thread_not_found`, in the words of the
  read's failure, whether the server reports that as the function's failure or as not found. The row says
  "The message this answers is no longer there.", in place where its own read met it. It is not a read to
  make again, and not a provider without a live read: sending stays as it was for everything else.
- A look at the thread finds an earlier reply to the same task, one the owner had said did not go: that
  receipt is `sent` after all, the task is finished, and the second send does not post.
- Time. The ten seconds ending more than five seconds late means the app was not running when they ended.
  From zero, the whole run to the post starting may take 30 seconds, and the post must start within 5
  seconds of its read's answer. Both are weighed by the device's clock, with the instant each answer
  carries and where it arrives, never by a tick alone; and the post's own work reads the clock as it
  starts and makes no call past them ("It took too long. Not sent."). The outbox's word that the receipt
  landed carries no instant, so it starts the read and never the post. Coming back to the app never
  posts.

A send withdrawn after zero has a receipt by then. It is patched to `refused` with `error` "Withdrawn
before anything was sent." and why ("Lena Fischer wrote since.", "It took too long."), and is no reply
that may have gone.

**A reply that may have gone** is a receipt in `unknown`, and one in `sending` that this run knows
nothing of. The row says so, links the thread, and has no field and no Send, and Send by any route is
refused in words. It is settled by a live read of the thread after the message the receipt went after
(`target.after`), as many messages as the provider gives at once (100): a message that is the owner's
own, strictly after that one by the provider's own ids, with the receipt's words, settles it as `sent`
with the message's `ts` and finishes the task. No clock is read for where the look starts or for what it
finds. The look names no `message`: the reply went into the conversation, and an ask deleted since would
fail every look that named it. A read answers each message's `text` as it reads (tags and links as names)
and its `raw` text as the provider holds it, and the message is the receipt's where either is the typed
words: a link written with a label reads as the label alone, and an address the provider linked itself is
held with more than was typed. Both are compared as a chat stores them: an address in angle brackets,
`&amp;` for `&`, a picture as its name between colons. Words that are pictures alone are compared as they
stand. The read is made when the row opens, when the owner asks ("Look again"), when the app starts,
when it comes to the front and when the network comes back.

A read that does not find the reply is a miss only where all of this holds, on the device that read, and
it is weighed in this order:

- **It was made late enough**, by when the read was made and not when it answered. For a reply this run
  posted: 45 seconds after the last instant its post could begin, since the provider's function may run
  for thirty; and where the post ended in doubt, no earlier than 30 seconds after the moment that doubt
  was recorded, since a request can reach the server long after it was handed over and the function's own
  time starts there. For any other: 75 seconds after this device first knew of it, by its own clock and no
  other device's (the 30 a run may take before its post, and the 45). A read made before that says
  nothing, whatever it holds: the row says it is still being checked and offers nothing, and the thread is
  read again by itself once a miss would count.
- **It saw everything after that message.** The provider answers the newest messages and takes no upper
  end, so what a read leaves out (`more`) are the oldest, where the reply would be, and cannot be asked
  for again. Such a read is no miss: the row says the thread holds more than could be read.
- **The owner wrote nothing there since.** A message of the owner's after that one that is not the reply
  by its words is never proof that the reply did not go: what a provider gives back is not always what was
  typed. The row says it cannot tell, and shows those messages.

On a miss, and on a receipt in `unknown`, the row offers "It did not go", which patches the receipt to
`refused` with `error` "You said it did not go." and gives the field back with the receipt's words. A
receipt still `sending` is never the owner's to deny: it may be another device's, going out now.

**Where no look can settle it**, the owner's own word does, after they looked. That is where the thread
holds more than a look takes (once more than a hundred messages follow the kept one, every look says so),
where the row cannot tell the reply from the owner's other words, where the message the thread hangs under
is gone (`thread_not_found`: no look is made again), and where the thread cannot be read from here at all
(the receipt names no `target.after`, or the provider's live read is gone). The row's way to the thread is
a button that opens it and tells the app the owner went (`start(.open(task:))`). Once they opened it for
that receipt, the row asks whether the reply went and offers both answers:

- "It went" patches the receipt to `sent`, with no `error` and `result` `{note: "You said it went."}`,
  and finishes the task as on any sent reply;
- "It did not go" patches it to `refused` with `error` "You said it did not go.", and the field comes
  back with the text.

Never before the thread was opened from the row, and only where their look could have seen the reply: it
counts from the same instant a look of the app's would, so a thread opened sooner offers nothing and the
row says to open it again. Only a receipt in `unknown` is settled so. A look that failed is a look to make
again, and takes neither answer.

**Two devices.** Every update of a receipt is a patch on the version the device holds (`ifVersion`). One
the server refuses because the record moved leaves the outbox, the record is read again, and the write is
made again on the version then seen only where it still says more than the record. A receipt moves from
`sending` to `unknown` to `refused` to `sent` and never back, so one that is `sent` is never changed
again, and nothing is forced over what another device wrote; a receipt that is gone when it is read again
is not written to. The server's check of the version does not stand between two writes of one device,
since the outbox sends an edit on the version the device's own last write made. So a write is also held
against the most this device's own writes of the receipt already say: what it asked for since the app
opened, laid over the record or not yet, and what waits in the outbox, a write the server turned down as a
conflict included. One that would say less is not made. A device keeps the ids of its own sends (`sends`
in `today-starts.json`) from the moment the ten seconds end until it sees them settled. When it starts it
patches to `unknown` the ones of those it finds still `sending`: the app closed before the send answered.
Another device's `sending` receipt is left alone then. Any receipt still `sending` five minutes after a
device first saw it is patched to `unknown` by that device: by its own clock, and never by the receipt's
`at`, which is its sender's. When it first saw each is kept on the device (`seen` in `today-starts.json`),
so the five minutes do not begin again with every launch. A post of its own that a device gives up on,
fifteen minutes after its read with no answer, is patched to `unknown` in that same tick.

**Clearing and signing out.** Clearing what the device kept, and signing out, forget what was typed and
not sent, where replies go, the place opened last, the ids of the device's own sends and when it first saw
the receipts on their way, and write `today-starts.json` with nothing in it. A send not yet with the
provider is withdrawn first.

### The other answers under a reply's field

Not now, Not mine, Wrong and why: one list of round rows under the field, with nothing selected until the
owner picks, and one Save. A pick writes nothing. The Save writes:

| Answer         | A suggested task (`proposed`)                                                                 | An open task                                                                     |
| -------------- | --------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| Not now        | Not offered: a suggestion left unanswered is one already                                      | `notBefore` tomorrow's start and one more `deferrals`, as "When" writes it       |
| Not mine       | `status: abandoned` with its open steps, and a `today/correction` with `reason: notmine`, as on the suggested tasks' page | The same: dropped with its open steps, and the `notmine` correction |
| Wrong, and why (on a suggested task it is named "Bad suggestion", as on its own list) | A `today/correction` with the owner's words as `text`, and the words go to the assistant about the task, as "Bad suggestion" with words typed does | The same |

"Not now" is offered where a task can be moved, "Not mine" where the correction kind takes a `reason`,
and "Wrong, and why" where the repository keeps corrections. With no words under "Wrong, and why" nothing
is written and the pick stays. The list is there while the field is the owner's, and not while a send is
on its way or a reply may have gone.

### Opening a place, and coming back

"Open", and "Copy and open", open the task's place and keep a `today/returnpoint` under the task's own id,
with `record` the task, `mark: viewed` and `at` now. A note there is the owner's words and is never
written over:

- where the device holds no return point for the task, the write is a create alone (`ifVersion: 0`), which
  the server refuses over a row it already keeps, so a note the device has not read stands;
- where it holds one whose `mark` is `note`, nothing is written;
- where it holds a mark (`viewed`, `arrived`), it is patched on the version seen, which is refused if
  anything changed it since.

The row then says "You opened this at 11:42", from the return point where it is a mark of having looked,
else from what the device remembers of the last place it opened.

The place of a task made from a chat message is its thread. Opened while a reply to the task may have
gone, it is also the owner's own look for that reply, which the app remembers for that receipt and on
which their word about it rests ([above](#the-order-of-a-send)).

### Who has a task

One of three (`DayEngine.holder(of:)`), read in this order:

- **A person**, by the owner's own word and nothing else. The task's own `today/correction` records whose
  `reason` is `waiting` or `withme` are read, and the newest of them decides: a `waiting` one says the owner
  is waiting on the person its `text` names, since its `createdAt`; a `withme` one, or none, says the task
  is the owner's. One still on its way to the server is the newest there is, and was said now. The advice's
  `holder*` properties never put a task with anyone.
- **A session**: a `today/session` in `running` or `waiting`, not put away at its host (no `settledAt`),
  whose `links` hold one of the task's places: the page of what the task was made from, or a pull request
  its description names. Two addresses are the same place without case in the host, a trailing slash or a
  fragment; a pull request's is cut after its number, so its page of files is the same place. Of several,
  the one that did something last.
- **The owner**: everything else.

**"Waiting on…"** is offered on an open task's opened row and page as one list of people, never the owner:
who the check suggests (first, with the Suggested mark, who wrote the line it rests on and when, and that
line), who the owner is waiting on now, who asked (`asker`), and everyone who wrote in the thread the
reply shows (the live read). Each is named exactly as a record names them, the advice's name before the
live read's where both name one person, and never a name the owner typed. Nobody is selected: a tap takes
effect at once. It creates a `today/correction` under an id the app mints, with `subject` the task,
`reason: waiting` and `text` that name, letter for letter; a name that was not offered is never written.
From that write the task is not in Next and is on the page of what is not with the owner, where its row
says who and since when ("Waiting on Andrei since Wed 18 Nov", the words its own card and its row on the
page of every open task say), and under it who waits on the owner for it, in the words a row of Next says
it in ("Lena asked Wed 18 Nov 09:48"). The two directions never share a shape: the owner waiting on
someone is "Waiting on <name> since <day>", and someone waiting on the owner is "<name> asked <when>" or
"<name> is waiting since <day>".

**"Give it to me"** creates a `today/correction` with `reason: withme` and `text` "Give it to me", and the
task is the owner's from the moment it is written.

Both are offered only where the repository's correction kind takes the reason, which discovery looks for
in the kind's declaration: `withme` for the way back, and `waiting` as well for "Waiting on…". On a
package that declares neither, neither is offered, and a suggestion is not drawn.

A task the owner is waiting on someone for comes back by itself, and neither way reads the person's name:

- **Something was said in its thread after the owner's word.** The live read of the thread holds a message
  later than the correction, or the advice's `quietSince` is later than it. The task is in Next again
  under rule 2, and its reason says who wrote and when where a record says who ("Andrei wrote Thu 19 Nov"
  from the live read; from the advice only where `holderSince` is that same moment, by `holderWhy`), else
  "Something new was said Thu 19 Nov". The owner's word still stands: "Give it to me" clears it.
- **Three days with nothing said since the owner's word** (rule 8): the row says "No answer from Andrei
  since Mon 30 Nov".

A session that asked something (`waiting`), or that is `finished` or `failed` with no `visitedAt` since it
last did anything, is a row of Next by rule 4: "Asked you something Tue 1 Dec 12:29", "Finished Tue 1 Dec
23:08" or "Failed today 09:08", by when it was last active (`at`, else `startedAt`). One that is `running` is on the
page of what is not with the owner and says the same moment, "Running, last active Wed 2 Dec 22:01", or
"Quiet since Wed 2 Dec 22:01" once that is more than thirty minutes old: `startedAt` is when the session was
made, so no line says since when it runs. Its row is named by its `name`, and says its `tool` and `host`
once. Its button opens the session's
`url`. One the owner put away at its host (`settledAt`) is shown nowhere and has no task. The app never
writes a session.

### Starting a session

The brief is made by the app from records, and no model writes it. In order, each part after an empty line:

1. two sentences. The first says what is below and what to do with it, by what the task was made from, and
   never more than the records say: "Someone asked me the thing quoted below. Look into it and tell me what
   you find." where the advice names who asked (`asker`); "I said the thing quoted below. Look into it and
   tell me what you find." where the words quoted are the owner's own; and "Look into the task below and
   tell me what you find." for anything else (a task typed in, a mail nobody is named as having asked in, a
   tracker item). The second is fixed: "Read only: do not change, send, post, merge or apply anything.";
2. what the task was made from, as a quotation, each line after "> ", under one line that says whose words
   they are, and when and where in the words the row says them. A quotation is the words alone
   (`Words.unmarked`): the marks of bold (`**`) are taken out, a link to a record
   (`[name](substrate://…)`, or a record's path as its target) is its name, and a chat's id
   (`<@U…>`, `<#C…>`) is the name written with it, else "@someone" or "a channel". A link to a page on
   the web stays as written. The same holds wherever the app draws a quotation as plain words: a reply's
   ask, what the assistant found, a thread's lines, what shows a task is done, a dossier's link:
   - someone's ask: "Priya asked Wed 18 Nov 15:20, in Linear:" over the advice's `quote`, word for word;
   - the owner's own words: "What I said, Wed 18 Nov 17:10, in Slack, #launch:". The words are the owner's
     where the owner wrote the record the advice quoted from
     ([who said it](#who-said-the-words-a-task-quotes)); where the task's own `description` is the
     sentence it was made with for a promise ("You said on
     Tuesday: “I will go over these tomorrow.”") and holds the advice's `quote`, or quotes them itself where no
     check quoted a line; or where the check read that very line in the thread as the owner's own
     (`holderWhy` is `asked` and `holderQuote` holds the `quote`). When is left out where the advice names
     someone else as asking, since the time kept is then theirs;
   - words nobody is recorded as asking with, whose message names its author who is not the owner: "Stefan
     said Tue 17 Nov 11:00, in Slack:" over the advice's `quote`, under the opening that says nobody asked;
   - none of them: where it is from and when over the advice's `quote` ("From Gmail, Sat 14 Nov 09:10:"; "What
     was said:" where neither is known), and nobody is said to have asked. Where no check quoted a line,
     the task's own words stand under "The task as it was written down:", after who asked or where it is
     from ("Maya asked Wed 18 Nov 08:05, in Gmail.", "From Gmail, Sat 14 Nov 09:10."): its `description` as
     written, less the paths of records in brackets and cut at a word past 1,200 letters, or its name
     where it has no description;
3. its links, one a line: its page at the source and its record ("Linear: …", "Record: …"), and a pull
   request its description names where it has no page;
4. "Task: " and the task's name, unless the quotation is the name already.

`today/preference.recipe` follows where the owner keeps one. "Copy the brief" copies that text. "Investigate with Moss" submits it to the assistant
as a background run with the task as context. Substrate configures external tools and their approvals.

A brief is offered where the advice's `step` is `check`, where it is the task's first step, and on every
other open task that has a place, behind one line of its opened row.

## When a task's words were said: `originAt`

`tasks/task`, added in version 5 of the tasks package:

| Property   | Type     | What                                                                                              |
| ---------- | -------- | ------------------------------------------------------------------------------------------------- |
| `originAt` | datetime | When what the task was made from (`origin`) was said or happened. Absent where its maker did not know. |

A task is often written later than its words: a pass reads a day's messages at night, and a migration
carries weeks of them over in a minute. The record's `createdAt` is then when it was written down, and a
reader that counts from it says "heard yesterday" of words a week old. So:

- **A suggestion's age is counted from `originAt`**, and from `createdAt` only where the task has none.
  That is the rule for the app's "Heard …" line, for the order suggestions are drawn and advised in, and for
  `fade`. Where a task has no `originAt` the app says when it was suggested, not when it was heard.
- **Whoever writes `origin` writes `originAt` in the same write**, from the time the origin itself carries
  (its `at`). The app writes neither: it makes no task from a record.
- **`stamporigin` holds the rule for a writer that did not.** A trigger (`today-stamp-on-origin`) fires on
  a task with an `origin` and no `originAt`; the function reads the origin and writes its `at`. It writes
  nothing where the origin is gone, has no `at`, or is later than the task itself (a meeting next week that
  someone asked the owner to prepare for is not when the matter was said). The origin's own `createdAt` is
  never used: that is when a mirror wrote the row down.
- **A meeting's notes are not when it was said** (version 9). A transcript's own `at` is when its
  document was made: on the owner's day from a few minutes to more than an hour after the meeting began,
  so every suggestion made from one said it was heard at the minute its notes were filed, when the
  meeting was over. For an origin that is a transcript (a kind named `transcript`) the time is the start
  of the meeting it names (`meeting`), read off that event. Where it names none, where the event is gone
  or has no start, and where the event is not the meeting these words were said in, there is no time,
  rather than the document's or another day's: the app then says when the task was suggested. It is not
  that meeting where it starts later than the document was made, or more than twelve hours before it: a
  transcript may name another occurrence of its series, a cancelled one of a week before, and since
  `fade` counts from this stamp, that start would fade a suggestion made today unseen. A line's own
  offset in the transcript is not used: a task does not say which line it was made from, and the offsets
  count from when the recording began, which the record does not say.
- **And a stamp its maker wrote with the notes' own time is corrected.** The suggestions of that day
  arrived with `originAt` on them: their maker copies the transcript's `at`. So the trigger also passes
  every change to a task whose origin is a transcript, and where its `originAt` is the transcript's own
  `at`, to the second, the function rewrites it with the meeting's start, or clears it where there is
  none. Any other stamp is its maker's own and is left alone.
- **Called by hand, with no delivery, it looks at every live task made from a meeting**: `substratectl
  function call substrate.reamde.dev/today/stamporigin --input '{}'`. A trigger delivers what changes, so
  the tasks stamped before version 9 keep the notes' time until they next change, or until this is run.
  It reads the tasks that are suggested or open and name an origin, the newest 600, and answers what it
  stamped, rewrote and cleared. A second run finds nothing to do. Each rewrite changes a suggestion, so
  its check is asked for again at the next fires.
- **An `originAt` after now is not believed** by `fade`, and reads as the creation time.
- **A day in a name or a description is its date.** What a writer puts into a record is read on a later
  day, so "tomorrow", "yesterday" and a weekday alone are wrong by the time they are read. The preparer's
  and the checker's prompts and the assistant's instruction `today-dates` say so, and Mneme's reflection (version 49) holds
  its own writers to it: "on Thursday 19 November", never an ISO date, and a record named by a link
  (`[message](substrate://<kind>/<id>)`), never by its path. Words that are quoted stay as they were said.
  Text written before this keeps what it has.

## Where a task came from: its links

A task says what it was made from in `origin`, a reference to any kind: a chat message, a mail, an issue, a
transcript. The app gives a task two ways out to it, and a suggested task the same two.

- **The record.** `<server>/data/<kind>/<id>`: the origin's own page in the server's console, in a browser.
  It needs no read: the address is made from the reference.
- **Its page at the source.** No kind declares which of its addresses is the record's own page, so the app
  finds it by the names the providers use. It reads the origin and takes the first of `permalink`,
  `htmlUrl`, `htmlLink`, `webViewLink`, `externalUrl`, `url` and `publicUrl` that holds an `http` or `https`
  address whose host does not start with `api.` (GitHub's `url` is its API's; its page is `htmlUrl`). The
  place is named from the host: Slack, Gmail, Google Docs, Google Drive, Google Calendar, Linear, GitHub,
  Notion, else the host itself.
- **A Gmail message names no address**, so its page is composed as the provider's own tools compose it:
  `https://mail.google.com/mail/u/<the account's email>/#all/<the thread's threadId>`, from the message's
  `thread` and `account` references, which are read too. Without the account's address there is no link:
  it would open in whichever account the browser has first, and find nothing.
- A record with none of these (a chat mirrored from a bridge that has no web address) has the record link
  alone.

- **A Slack message says its channel.** Its page is its `permalink`; what it is inside Slack is read beside
  it and kept with the page (`SourcePage.group`). The message's `channel` references a
  `…/slack/conversation`, which is read for its `name`: a channel is "#name". A direct message is
  "Direct message" and a group one "Group message", by the message's own `channelType` (`im`, `mpim`), which
  needs no second read, or else by the conversation's `isIm` and `isMpim`: Slack gives the first no name
  and the second a made-up one. A conversation with no name, or one the app may not read, leaves the page
  with no channel. A conversation is read once for a batch, however many of its messages the batch holds.
  No other kind has such a part.
- **A message says who wrote it.** Beside a Slack message the app reads its `user` (a `…/slack/user`, for
  the person's name and Slack's word of whether a person typed it) and its `account` (a `…/slack/account`,
  whose `user` is the owner), and beside a mail its `account`, for the owner's address; each once for a
  batch. What they say is kept with the page (`SourcePage.author`, `SourcePage.mine`) and decides whose
  words a quotation holds ([who said it](#who-said-the-words-a-task-quotes)). A person's record the app may
  not read leaves the page with no author. A page whose account's record did not say who the owner is does
  not say whether the owner wrote it, and is read once more at the next launch.

Reading: eight records at a time and one batch at once, each once, while signed in and online, in this
order:

1. the origins of the tasks that are `open` or `proposed`;
2. what a checked dossier's links quote (`record`, and `thread` where it differs), where the link holds no
   `url` of its own and is not a task's, and what the advice on a suggested task rests on (`evidence`);
3. where a project's page is on the screen, what its timeline was written from: the first of `sources` of
   every item of that project's digest, the newest first;
4. what Updates draws of every digest, the newest first: the first of `sources` of each item newer than its
   project's review mark, and of each item since the owner stopped the day before;
5. the timelines of the project pages opened earlier since the app opened.

The items of a project nobody opened that are older than both its mark and the owner's last look of the
day before are not read: a repository holds dozens of digests of up to thirty items.

What is found is kept on the device (`today-sources.json` in the repository's folder), so the links are
there offline and are not read again. A record that is gone or that the app may not read names no page and
is not asked for again until the next launch; a read that fails otherwise is asked again when the app comes
back to the front. Signing out empties what was kept. A Slack message's page kept with no channel, which is
every one an earlier build kept, is read once more after each launch and then stands as it is.

A meeting's link is its event's `htmlLink`, which the window read already holds. A link of its dossier
opens at the `url` it holds; one with none opens at its record's page at the source, found as a task's
origin's is (by the record quoted, else its thread's opener), else as the record itself; and one whose record
is a task opens that task's page in the app.

A kind that named its own page (a trait with one `url` property, say) would let every app do this without
guessing by name. None does today.

## The owner's corrections: `today/correction`

Added in version 4 of the today package. What the owner said was wrong with something the assistant
suggested, or what to do instead, in their words.

| Kind               | Id     | Properties                                                                                          |
| ------------------ | ------ | --------------------------------------------------------------------------------------------------- |
| `today/correction` | minted | `subject` (reference, any kind, required: the record corrected, a suggested task or a meeting's dossier), `text` (string, required: the owner's words, or the option's own where they typed nothing); since version 5 `reason` (enum `notrelated notmine done stillopen other`, and since version 8 `withme` and `waiting`) and `link` (string: a dossier link's `id`) |

- **The app writes it**, one per answer of "Bad suggestion" on a suggestion with words typed in its field,
  with an id it chooses (a UUIDv7, as it chooses a task's), `subject` the suggested task's full path and
  `text` what the owner typed; the words then go to the assistant about that task. It is offered only
  where the repository holds the kind. `createdAt` is when it was said. The answer was named "Other"
  before the answers had one set of names; what it writes is the same.
- **Two more, with a `reason` and no words typed** (today 5, [what belongs](relevance.md)). "Not related"
  on a link of a meeting's dossier: `subject` the dossier's path, `reason: notrelated`, `link` the link's
  `id` and `text` "Not related". "Not mine" on a suggestion: the task is abandoned as "Won't do" abandons it,
  and a correction is written with `subject` the task, `reason: notmine` and `text` "Not mine". Both are
  offered only where the repository's correction kind declares `reason` and `link`, which the app looks
  for when it reads what the repository holds; on an earlier version the record would be refused. Nothing
  is sent to the assistant for either.
- **One more with no words typed**, "Bad suggestion": in a suggested task's row's menu
  ([below](#a-tasks-row-what-its-tick-and-its-menu-write)), and the same answer of its opened list saved
  with its field empty. The task is abandoned as "Won't do" abandons it, and a correction is written with
  `subject` the task, `text` "Bad suggestion" (the option's own words, since none are typed), and
  `reason: other` where the kind declares `reason`. Nothing is sent to the assistant: it is no question,
  and the suggestion is closed.
- **Three more are the owner's word about an open task**, each with a `reason`, `subject` the task and no
  words typed. "Waiting on…" writes `waiting`, with `text` the person's name as a record has it; "Give it
  to me" writes `withme`, with `text` "Give it to me" ([who has a task](#who-has-a-task)). "Still open",
  on a task offered as done, writes `stillopen` with `text` "Still open"
  ([Next](#next-what-the-day-reads-to-say-what-to-work-on)). Nothing is sent to the assistant for any.
- **The app reads them back for three things.** A dossier's link named by a `notrelated` correction is not
  drawn, nor what was to be raised from it (`raiseFrom`), from the moment it is written. The newest of a
  task's `waiting` and `withme` corrections says whether the owner is waiting on someone for it. A task's
  `stillopen` correction newer than its advice's `checkedAt` keeps it from being offered as done. A
  correction with a reason is not the owner's words to the assistant: a suggestion it is about is not
  "with the assistant".
- **The same words go to the assistant** with the task as context, and the instruction `today-correct`
  has it do what they ask: change the task, move it, or mark it abandoned, and say in one sentence what it
  did. It writes no correction itself. Where the assistant cannot be reached the record is still written.
- **Who has a task is said here, and nowhere else** (today 8). "Waiting on Dana" is a correction with
  `subject` the task, `reason: waiting` and `text` the person's name as the owner chose it; "Give it to
  me" is one with `reason: withme` and `text` the option's words. The app writes both, and the newer
  of the two on a task is the one that stands: a task whose newest is `waiting` is with that person,
  whatever any advice says, and one whose newest is `withme`, or that has neither, is the owner's.
  `evidence` hands that word to the checker as `ownerSays`, with whether the person has written since,
  and a task's own corrections as `ownCorrections`
  ([above](#who-has-a-task-the-owners-word-and-a-suggestion)).
- **The package reads them in two places** (today 5). `admit` reads every correction that names a
  `link`, on whatever dossier it was said, and never offers that link: a link's id is the same at the
  next occurrence of a repeating meeting, so "Not related" holds for the series. `evidence` hands the
  checker the latest ten, of any subject, each with the name of the task it was about: they are about
  other suggestions, and the mistake is not to be repeated. The two that say who has a task are left
  out of those ten: that is no mistake to learn from. They are also kept for whoever else suggests things: Mneme's
  reflection reads the latest twenty on every pass, each with the name of what it corrects, under a line
  that says the owner corrected these suggestions and the mistake is not to be made again
  (`suggestionCorrections` in its window). It is also what a person reads to see what a suggester gets
  wrong.
- `subject` carries no `mustExist` and nothing cascades: a suggestion that fades is abandoned, and a
  correction outlives what it was about.
- Kept for good, like the package's other records.

## Meetings

A meeting is an occurrence of any kind that binds core `temporal(range)` with `recurring` or `override`
(a calendar's event and its series). The app reads today and the next two days with a window read. Two that
overlap are an overlap, settled in the plan (`today/plan.overlaps`). In the day they stay two lines, tied to
each other: marked while no choice is made, and the one not gone to struck through once one is.

A project's page says the meetings of today that bear on it in one line, "2 meetings today": the ones that
have not ended whose `today/dossier` ties a task of the project to them (a link of its `links` that names the
task, or `between`), while that task is open or suggested. No meeting is joined to a project by who is in it.

One event synced from two accounts is one meeting: two events with the same start, the same end and the same
title (compared without case or surrounding space) are drawn once, with the attendees of both. An event titled
only "Busy" at the same start and end as a named one is that one's shadow and is not drawn.

### Whose calendar an event is on

An account syncs every calendar it can see: the owner's own, a colleague's, a shared one. Only an event on a
calendar of the owner's own is a meeting of theirs, and the others are drawn nowhere: not in the day, in what
is done, in an overlap, on the plan or on a page.

An event names its calendar in a reference property, `calendar`. After the window read the app reads every
record of the kinds those references name, and keeps them with the meetings. A calendar is the owner's own by
what its record says, in the Google provider's words:

- it is never one the owner hid (`hidden` is true);
- it is the account's own calendar (`primary` is true); or
- it is a second calendar the account owns (`accessRole` is `owner`, and it names a `dataOwner`).

Another person's calendar is neither, whatever the owner may do on it: `reader`, `freebusyreader` and `writer`
are not the owner's, and nor is a person's own calendar on which the owner was given `owner` rights, which has
no `dataOwner`. The attendee marked `self` does not help: on someone else's calendar it marks them, not the
owner. A calendar that states no `accessRole` (another provider's) is the owner's unless it says
`isSubscribed`.

An event that names no calendar is drawn. An event that names a calendar the read did not return is not, and a
read of the calendars that fails fails the window read, so meetings are never kept without their calendars.

## People

A person is a `substrate.reamde.dev/core/contact`, read by reference from a task's `people` and a meeting's
attendees. The app reads `name`, `givenName`, `familyName`, `nickname` and the reserved `title`. The name it
shows is `name` when it has an upper-case letter; otherwise `givenName` and `familyName`; otherwise a `title`
with an upper-case letter; otherwise the nickname, or the handle `name` or `title` holds, read as a name. A
handle is read as a name by taking what is before an "@" and giving each of its words (parted by a dot, a dash
or an underscore) a capital: "Christopher" for "christopher", "Dan" for "dan@example.com". A `givenName` or
`familyName` with no upper-case letter is a handle too, since a source can fill it with one. Inside a sentence
("for …", "with …") it is the given name, else the first word of the name.

## Writes the app makes

Log or skip an occurrence (`routines/routinelog`). Answer suggested tasks (`status` to `open`, `done` or
`abandoned`; or the owner's words as a `today/correction`; "Not mine" is `abandoned` and a correction that
says so), from their page or from a suggested task's own row, whose menu has "Bad suggestion" too
(`abandoned`, and a correction that says so). Drop an open task from its row ("Won't do": `abandoned`,
[below](#a-tasks-row-what-its-tick-and-its-menu-write)). Say a link of a meeting's dossier is not related
(a `today/correction`). Add a task. Add a step to a task, and close a task's
open steps with it ([above](#projects-inside-projects-and-a-tasks-steps-parent)). Set a flag (the rule above). Take urgent off. Set or remove a project's
`priority`. Move a task (`notBefore` or `dueDay`, with `deferrals`). Mark a task done. Accept or reject a
patch request. Save the plan and the wrap (`today/plan`, and the task writes its ticks imply). "Got it"
(`today/reviewmark`). Mark all that came in as read (`nightReadAt`) and the last look
(`today/preference`). Keep a return point
that says the owner looked (`mark: viewed`, never over a note). Keep and settle a receipt, each update on
the version seen, and finish the task it answered (`today/receipt`). Say of an ask, in place of a reply,
that it is not for now, not the owner's, or wrong
([the other answers](#the-other-answers-under-a-replys-field)). Say they are waiting on someone for a
task, and take it back (a `today/correction` with `reason: waiting`, and one with `reason: withme`). Say a
task offered as done is still open (one with `reason: stillopen`). Keep what goes with a session's brief
(`today/preference.recipe`). Every write goes through the outbox, so it works offline and
is sent when the app reconnects; a reply is the one thing that is not sent later, and its receipt is kept
before it leaves ([the order of a send](#the-order-of-a-send)).

## Suggested tasks: what the app reads to draw them, and what "Bad suggestion" writes

A suggested task is a `tasks/task` in `proposed`. Beyond what the tasks section lists, the app reads:

- **`originAt`** (datetime, tasks 5): when what the task was made from was said or happened. The line
  under a suggestion says "Heard" with that time. A record without it says "Suggested" with the record's own
  `createdAt`, which is when the suggestion was written and not when anyone said anything. A suggestion's
  age is counted from `originAt` where it is set; its fading is counted from the last thing said about it
  (the `fade` function, above).
- **`description`** as Markdown. A record's path in brackets, such as `(source: <authority>/<package>/<kind>/<id>)`,
  is not shown: where the words came from is the task's `origin`. A bare path in a sentence is drawn as that
  record's pill, as the kit draws one. A writer should put no path in the prose at all. A task that is
  open (not `proposed`) shows all of its description once its row is opened, and on its own page. A row of
  the day says why the task is in Next and never its description; the plan's page says its first 80 letters
  or so where the task has no other line. So what an assistant writes into `description` is read where the
  task is.
- **`today/advice`** for the same task id: its `answer` marks the option and is said on the suggestion's
  row, by the names the answers have everywhere ("Moss: keep as a task", "Moss: done", "Moss: won't do"). Nothing is selected
  for the owner: alone on its page a suggestion has no "Keep as a task" to select, since it is a task as it
  stands, and says the advice's `reason` to keep it by itself; and on the suggested tasks' page, whose one
  Save answers many, nothing is selected until
  the owner chooses or takes the assistant's answer for a group. It decides the suggestion's group: one
  with `waiting` and a verdict to keep it is under "Someone is waiting", another to keep under "Moss would
  make a task", one whose `verdict` is `unsure` under "Moss is not sure" with the reason and no option
  marked, one with no advice under "Not checked yet". One the assistant would drop (`verdict`
  `merge`, `settled` or `drop`; or, with no verdict, `answer` `done` or `dismiss`) is in the last group,
  closed. Their line at the head of the page of every open task ("Suggested tasks, 10") and the plan's page
  count the others; the plan's page says how many it would drop, and that line says so where nothing else
  waits ("Moss would drop 3 suggestions") ([what belongs](relevance.md)). Its `quote` is drawn as a
  quotation where the description does not hold those words already, `waiting` as one line, `mergeInto` as
  the task it repeats, and `evidence` as links to the record that settles it.
- **`asker`** (string) and **`askedAt`** (datetime) of that advice, where it has them (today 8; either may
  be absent, and an advice written before them is read as before): who asked, by name, and when. They are
  read once (`DayEngine.asking`), for every line that says who asked: the person as a sentence names them,
  which is the contact's own short name where the task names that contact, and else the first word of the
  name as it was written; and the time, which is `askedAt`, else the task's `originAt`. A suggestion's
  row then says "Lena, Tue 17 Nov 18:55", and the reason of a row of Next "Lena asked Tue 17 Nov 18:55"
  ([Next](#next-what-the-day-reads-to-say-what-to-work-on)). Without `asker` the row says who waits where
  the advice's `waiting` does, and else when it was heard or suggested and with whom, from the task
  itself. A project's row counts the people who wait from the same reading, and names one the same way
  ("Marcus is waiting: …").

A fourth answer, **Not mine**, is offered where a correction can say why
([above](#the-owners-corrections-todaycorrection)).

The last answer, **Other**, is offered only where the repository declares
`substrate.reamde.dev/today/correction` (today 4). Saved with words, the app:

1. creates one `today/correction` under an id it mints, with `subject` a reference to the suggested task
   (`{"ref": "substrate.reamde.dev/tasks/task/<id>"}`) and `text` the owner's words, trimmed;
2. sends the same words to the assistant as a chat turn whose context is that task. The task itself is not
   written: the assistant acts on it.

It reads every `today/correction` (the kind is linked and followed). A suggested task whose latest correction
is newer than the task's own `updatedAt` is with the assistant: it is not asked again and not counted. Once
the task changes after the correction (rewritten, say) it is a suggestion again; once it leaves `proposed` it
is not one. The app never changes or deletes a correction.

## A task's row: what its tick and its menu write

A suggested task's row is a task's row (the owner, 2 December: "consider this a task"), so it is finished
and answered from where it stands, in Next and on the page of every open task, and an open task's row has
the same long press ([the seam](seam.md#a-tasks-row-its-tick-and-its-menu)). Nothing below is written on
the tap: each waits in the app as a tick does, three seconds in which the same control takes it back and
two more drawn finished, and leaving the app writes it at once.

| Choice               | On an open task                                                 | On a suggested task (`status: proposed`)                                                                |
| -------------------- | --------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------- |
| The tick, and "Done" | `status: done`, with its open steps                             | The same write: it is the answer "Done" of its opened list                                              |
| "Won't do"           | `status: abandoned` with its open steps, as the plan's "Won't do" | `status: abandoned` with its open steps, as the same answer of its opened list writes                 |
| "Bad suggestion"     | not offered                                                     | Abandoned as "Won't do" abandons it, and a `today/correction`: `subject` the task, `reason: other`, `text` "Bad suggestion" |
| "Not mine"           | not offered                                                     | Abandoned, and the `notmine` correction, as "Not mine" writes on the suggested tasks' page              |

- **Nothing is sent to the assistant** for any of them. "Bad suggestion" is no question: the record is
  what the assistant reads when it suggests tasks, so the same suggestion is not made again
  ([the owner's corrections](#the-owners-corrections-todaycorrection)).
- **What is offered follows the repository.** "Bad suggestion" is offered where it holds `today/correction`,
  and names its `reason` where the kind declares one (today 5); "Not mine" is offered where the kind takes
  a `reason`.
- **A pick is a pick no more.** An answer chosen for the same suggestion on the suggested tasks' page and
  not saved yet is forgotten once its row's tick or menu writes.
- **A change makes a suggestion the owner's task.** Its flag, its project, "Today" under When, and a step
  added to it are written with `status: open` in the same write, so `fade` leaves it alone from then on. A
  flag somebody else gave it is then the owner's (`prioritySetBy: owner`), as with "Keep as a task"; a
  suggestion without that mark gets none, since it has no flag to take over. A step that is itself only
  suggested and moves to a project with its task stays suggested: the owner chose the project of the task.
- **Accepting the assistant's change to a suggestion leaves it suggested.** The patch request is applied as
  it stands: the change is the assistant's, and says nothing of whether the owner wants the task.
- **Putting a suggestion off leaves it a suggestion.** Any other choice under When writes `notBefore` and
  `deferrals` alone. Until then it is in no list that asks about it and in no count of what waits; the page
  of every open task lists it with when it comes back, also one that its advice would drop. `fade` counts its
  quiet days from `notBefore`
  (today 18; an earlier version of the package counts them from when it was last said, and may drop one that
  is still put off).
- **Each is written only to a task that is still `open` or `proposed`.** The write comes five seconds after
  the tap, and the task may have closed by then: `fade` abandoned the suggestion, or the task was finished
  or dropped, here or on another device. Nothing is written over a closed task, so "Done" does not bring an
  abandoned suggestion back as done today, and a tick pressed twice writes once. A suggestion that the
  owner changed in those five seconds is an open task by then. "Bad suggestion" and "Not mine" are still
  written, since they were not taken back: the task is abandoned with its open steps, and the correction is
  kept.
- **The page of every open task lists the suggested tasks that wait for an answer** with the open ones:
  each task in `proposed` that the owner has not answered in words and that its `today/advice` would not
  drop (a `verdict` of `show` or `unsure`, or no advice yet). It stands after its `list`'s open tasks, its
  line says who asked or who waits, and the page's count and the door on Next's head ("All tasks, 86") count
  it. The page's filter has "Suggested" for them alone. One its advice would drop (`merge`, `settled`,
  `drop`) is on the suggested tasks' page alone, unless it was put off. A project's own count of what is
  open ("9 open") is of open tasks, as before.
- **Unchanged**: a suggested task is in Next only by rule 2 and three at most, the suggested tasks' page
  answers every one, and `fade` abandons one nobody answered once nothing new was said for the owner's
  `quietDays`, unless it is one `fade` leaves.

## Next: what the day reads to say what to work on

Next is at most seven open things, each with the reason it is there (proposal 111). The engine works it out
from records the app already reads, and writes nothing for it. A thing is listed once, under the first rule
that holds for it:

| Rule | It holds when                                                                                                   | The row says                                |
| ---- | --------------------------------------------------------------------------------------------------------------- | ------------------------------------------- |
| 1    | The task's `dueDay` is today or before, or its `dueAt` is before the end of today                               | "Due today", "Due today at 12:00", "Was due Mon 30 Nov" |
| 2    | Its `today/advice` has `checkedAt`, `verdict: show` and `waiting`                                               | Who asked and when, where the advice has `asker` and a time (`askedAt`, else the task's `originAt`): "Lena asked Tue 1 Dec 18:55". Else `waiting`, in the one frame every row says it in, each person named as a row names them and the day written short: "Lena is waiting since Tue 1 Dec" (`DayEngine.waits`); words in another shape are said as they are |
| 3    | A meeting of today that has not ended, and that the owner goes to, has a `today/dossier` whose `links` or `between` name the task | "For your 15:00 with Tomas"                 |
| 4    | A `today/session` that is `waiting`, or `finished` or `failed` with no `visitedAt` since it last did anything, and has no `settledAt`. The row is the session's own, not a task's | "Asked you something Tue 1 Dec 12:29", "Finished Tue 1 Dec 23:08", "Failed today 09:08" |
| 5    | The saved `today/plan` holds it in `picked`; or it was added today: typed into the field (the device's note), or its record was created today and its `notBefore` is within today, whoever wrote it; or it was made on an earlier day and its `notBefore` is within today and past | "On today's plan"; "You added it at 09:12" ("You added it today" while its write is still on its way and it has no stamp); "Moved to today", only of one made before today |
| 6    | Its `priority` is `high` and `prioritySetBy` is `owner` or absent                                               | Nothing: the flag is the row's stripe and no reason to write out. Where rule 7 or 8 holds for it too, that rule's words ("Put off twice") |
| 7    | Its `deferrals` is 2 or more                                                                                    | "Put off twice"                             |
| 8    | The owner said they are waiting on someone for it (the newest of its `waiting` and `withme` corrections is a `waiting` one), three days or more ago, and nothing was said in its thread since | "No answer from Andrei since Mon 30 Nov"    |

Rule 2 reads an open task's advice only where it was checked as an open task
([what an advice says](#what-an-advice-says-of-a-task)). It also holds for a task the owner was waiting on
someone for once something is said in its thread after their word, and the reason then says that
([who has a task](#who-has-a-task)).

- **The order** is the owner's High flag first (rule 6's test), then the rule, then a task on a list whose
  `priority` is not `none` before the rest, then `priority` medium before low before none, then the most
  recent by `originAt`, else `createdAt`. A suggestion's `priority` is what the assistant suggests and
  never counts as the owner's.
- **Inside rule 2** the order is by who waits and not by a flag: `status: open` before `proposed`, then
  the oldest first by the advice's `askedAt`, else the task's `originAt`, else its `createdAt`; a task that is
  back because something was said in its thread stands by when that was said. A task under rule 2 whose
  `dueDay` is tomorrow, or whose `dueAt` is within tomorrow, says its day and who waits: "Due Fri 20 Nov, Tomas
  is waiting".
- **A suggestion** (`status: proposed`) is in Next only by rule 2, at most three, the ones that have waited
  longest, and never one its advice would drop or one the owner answered in words.
- **A step** (a task whose `parent` is an open task) has a reason of its own only by rules 1 and 5. Where a
  task above it has a reason too, the two are one row, the task's, under the stronger of the two rules; a
  step's reason is then said of the step by its `name` ("Review lockdown PR 1 is due today"), and the page of
  every open task says the same on that task's row. Where no task above it has one, the step is a row of its
  own, and says its task after its project.
- **Not in Next**: a task whose `priority` is `urgent`, which interrupts above it; one whose `notBefore` is
  in the future; one that looks done; and one that is not with the owner now (they are waiting on someone
  for it and neither way back holds yet, or a session has it).
- **A task looks done** when it is `open` and its `today/advice`, checked as an open task, has
  `verdict: settled` and a `checkedAt`, and no `today/correction` of the task with `reason: stillopen` is
  newer than that `checkedAt`. Under Next, "Tasks that look done, 3" opens to them: each with the advice's `reason`,
  its `quote`, and its `evidence` as links to the record. Each has two answers. Its tick is empty:
  finishing it is the owner's, and writes what finishing any task writes. "Still open" writes that
  correction, and from then the task is not offered as done until a later check finds it so; it is
  offered where the correction kind takes a `reason`. One that is not with the owner now is not among
  them: it is listed where it is held ("Not with you now", or under its session's row), and is offered as
  done once it is back.
- **The first step** of a task is [its own section](#the-first-step). A meeting's is Join, at its link,
  while it is on or starts within ten minutes. A session's is Open, at its `url`.
- **A row says its project**: the name of the task's `list`, its own and not the path it is inside, with
  its tile, on every row whose task has a list, also where the reason holds the project's name: such a
  word in a check's sentence may be a meeting's name. Not on a task with no list.
- **Every open task** is each `tasks/task` whose `status` is `open`, but a step of a task that is itself
  open. The page groups them by `list`: lists with a `priority` first, then the others by name, then tasks
  with no list, then lists whose `status` is not `active`. A row's line is when it comes back (`notBefore`
  in the future), else Next's reason, else its due day. The page's filter is the device's while the app is
  open, as every page's is, and is written nowhere. The page lists the suggested tasks that wait for an
  answer with them ([above](#a-tasks-row-what-its-tick-and-its-menu-write)).

While the day's meetings have not been read (the repository holds calendars and no window read covers
today), Today says "Reading the calendar…", and rule 3 holds for nothing yet: a row that rests on a
meeting may appear once they arrive.

## The plan: what yesterday left, and what is on today

- **Left from yesterday** is a task that is `open`, has `dueDay` before today, and has no `notBefore` at or
  after the start of today. It is asked after on the plan page, and the plan's Save writes the answer:
  `dueDay` to today (and `notBefore` cleared) for Today; `dueDay` to tomorrow, `notBefore` to the start of
  tomorrow and one more `deferrals` for Tomorrow; `status: abandoned` for "Won't do". One chosen for today is in
  the plan's `picked`. A routine yesterday left is not planning: it is still asked after in the day, and its
  answer writes its `routines/routinelog` at once. What a routine left is each of yesterday's occurrences
  with no log, or with a log whose `at` is today; one logged on its own day, `done` or `skipped`, is settled
  and is not asked after.
- **A task is on today** when the saved plan's `picked` holds it, when it is due today, when it is urgent,
  or when its `notBefore` is within today. The last is how anything puts a task on today without a due day:
  the wrap's "Tomorrow", "When", and the assistant adding what the owner asked for (`today-add`). The plan
  page shows such a task ticked; unticked and saved, its `notBefore` is cleared, so it leaves today.
- The plan page lists no suggested task. Ticking no longer makes one a task: they are answered on their own page.

