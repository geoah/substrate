# Built-in kinds

This page maps the vocabulary this binary ships, package by package: the five
packages a repository is seeded with, `substrate.reamde.dev/core`,
`substrate.reamde.dev/llm`, `substrate.reamde.dev/console`,
`substrate.reamde.dev/observations` and `substrate.reamde.dev/assistant`
(agents, no kinds), the eight well-known catalogues it can
add (`health`, `labs`, `environment`, `clinical`, `routines`, `today`,
`banking` and `smarthome`, under the same authority), and the sample packages it can add, the LLM sample among them,
each copied into the repository's local namespace, `~`, when it is added. A
kind is named `<authority>/<package>/<name>`;
the tables give the name, and each heading gives the package as the tree
spells it, a sample's under the placeholder authority adding it rewrites to
`~`. Where a
package lands, what adding a sample rewrites and how an upgrade is offered are in
[bundles](bundles.md#adding-a-package); the provider packages, and the four
samples this page does not table (notes, llm, readinglist and pebble, whose
kinds are described beside the functions and agents that write them), are in
the [bundles catalog](bundles-catalog.md). Every declaration is queryable in
your own repository (`substratectl kinds`, or `GET /api/v1/records` with
`substrate.reamde.dev/core/kind` in `filter.kinds`), descriptions included, so this page
is the map and the repository is the source of truth.

A package states how much its kinds may change in its header's `stability`
([stability](stability.md#on-a-package-for-its-kinds)). Of the packages on
this page, `core` states `stable`; `llm`, `assistant`, `console`
and `observations` state `experimental`; and the catalogues and the samples
state none, which reads as `experimental`.

The tables for core are [below](#substratereamdedevcore); what follows first is
the vocabulary you add.

## samples.substrate.reamde.dev/people (a sample)

| Kind           | What it is                                                                                                                              |
| -------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| `person`       | One human, one record: every pointer that means "a person" lands here. What a single source holds about them is its own record, mapped on. |
| `organization` | An org a person belongs to: employer, workspace, publisher.                                                                             |
| `team`         | A working group finer than an organization: members, leads, and nesting through `parent`.                                               |

This sample also ships four **suggested mappings** onto its own `person`, from
GitHub's `user`, Google's `contact` and `emailaddress`, and Linear's `user`.
Each is admitted only where you already hold the
provider it reads, and reported `waiting` for that provider otherwise
([suggested mappings](bundles.md#suggested-mappings)). Adding the provider
afterwards does not land it: add this sample again, and then a GitHub
identity and the same human's address-book contact converge on one record of
yours.

`person` carries a two-state `prominence` machine: `utility` at birth, `known`
once something promotes it (an address-book sync, or you). Search ranks
`utility` people below every `known` match
([search](api.md#search)). Its `pronouns` are free text, never
an enum, and empty means unknown: a surface rendering a person without a
value says so and falls back to they/them.

## samples.substrate.reamde.dev/messaging (a sample)

| Kind                  | What it is                                                             |
| --------------------- | ---------------------------------------------------------------------- |
| `conversation`        | A DM, a group chat, or a channel.                                      |
| `conversationmessage` | One message in a conversation; outbound ones walk the delivery states. |
| `emailthread`         | One mail thread.                                                       |
| `emailmessage`        | One mail message in a thread.                                          |

## samples.substrate.reamde.dev/scheduling (a sample)

One trait and no kinds. `calendar` and `tasks` both `require` it, and `tasklog`
binds its trait across packages, the way `task` binds core's `temporal`,
`recurring` and `override` ([traits](traits.md)).

| Trait           | What it is                                                                                                                         |
| --------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| `occurrencelog` | The done-or-skipped mark against one occurrence of a recurring record: `status`, `scheduledAt`, `details`. Absence means missed.   |

## samples.substrate.reamde.dev/calendar (a sample)

| Kind                  | What it is                                                              |
| --------------------- | ----------------------------------------------------------------------- |
| `calendar`            | One provider calendar.                                                  |
| `calendarevent`       | Always a concrete occurrence; providers explode series into these.      |
| `calendareventseries` | The recurring definition, RRULE and exceptions, never on the timeline.  |
| `transcript`          | A meeting transcript, pointed at the occurrence that actually happened. |

## samples.substrate.reamde.dev/tasks (a sample)

| Kind      | What it is                                                                  |
| --------- | ---------------------------------------------------------------------------- |
| `task`    | Something to do, with priority and an optional repeat rule seeded off `dueAt`. |
| `project` | What tasks group under: a name, a lifecycle, a summary.                       |
| `tasklog` | The done-or-skipped mark against one occurrence of a recurring task.          |

It ships one **suggested mapping** too, from Linear's `issue` onto its own
`task`: matched on the issue's URL, carrying the heading and the link, and
never `status`, which is a state and moves only through its own transitions.
Like every suggested mapping it lands only where the Linear provider is already
installed, and adding this sample again is what lands it afterwards
([suggested mappings](bundles.md#suggested-mappings)).

## substrate.reamde.dev/health (a well-known catalogue)

A person's body, sleep and training, and what they take. Added from the
catalog, never copied: it lands under `substrate.reamde.dev` and upgrades
from the catalog
([decision 0192](decisions/0192-observations-is-seeded-and-the-well-known-catalogues-are-first-party-packages.md)).
The Apple Health and WHOOP providers require it, so adding either
adds it. Since version 3 it requires [`routines`](#substratereamdedevroutines-a-well-known-catalogue),
and adding it adds `routines` first.

| Kind                 | What it is                                                                                                              |
| -------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| `sleep`              | One night or nap: its span, time in each stage, efficiency and the device's scores.                                     |
| `workout`            | One session: sport, span, distance, active and total energy, heart rate and time in each zone.                          |
| `medication`         | A medicine, supplement or skincare product you take or use: its name, form, strength and category.                      |
| `medicationschedule` | A dose on a rule, pointing at a `medication`. It binds `routines/series`, so each dose taken or skipped is a `routines/routinelog`. |

It ships 33 metric records with ids `health/<name>`, such as
`health/heart_rate` and `health/body_mass`, each with its LOINC,
HealthKit, Health Connect, Google Fit, WHOOP, Garmin or Withings codes. It
ships two units of core's `unit` kind, `mmol/L{glucose}` and
`mg/dL{glucose}`, and the conversion between them, so a meter's glucose in
either unit reads as one series
([glucose in either unit](observations.md#glucose-in-either-unit)), and the
[record views](console.md#record-views) of a sleep and a workout
([the well-known catalogues](observations.md#the-well-known-catalogues)).

## substrate.reamde.dev/labs (a well-known catalogue)

Blood tests and what a lab reports. It requires `health`, and adding it
adds `health` first.

| Kind        | What it is                                                                                            |
| ----------- | ----------------------------------------------------------------------------------------------------- |
| `analyte`   | The lab facts about one blood test metric: LOINC parts, molar mass, conversions, a fallback range.   |
| `labreport` | One report from a lab, with its status and the original document.                                     |
| `labresult` | One analyte's result, binding `observed(single)` and `result`, with the lab's range, flag, specimen and status. |

It ships 22 metric records with ids `labs/<name>`, such as
`labs/ldl_cholesterol`, and 17 `analyte` records: one for each metric of
the eight lab pairs (one analyte in mass and in molar units, and HbA1c as
NGSP % and IFCC mmol/mol), and one for `health/blood_glucose`.
Its function `convertlab`, fired by its trigger `labs-on-labresult` on every
write of a `labresult`, writes the result again in the other metric of its
pair ([lab results in both unit systems](observations.md#lab-results-in-both-unit-systems)).
It ships three [record views](console.md#record-views): the record pages of
a lab report and a lab result, and a lab trend on the seeded `metric` kind.

## substrate.reamde.dev/clinical (a well-known catalogue)

The medical record a care provider keeps about you, one kind per HL7 FHIR R4
resource ([clinical records](clinical.md)). It requires `labs`, whose
reports and results are its test results, and adding it adds `labs`
and `health` first.

| Kind                 | What it is                                                                                       |
| -------------------- | ------------------------------------------------------------------------------------------------ |
| `patient`            | Your registration with one health service: its identifiers, your GP practice and your pharmacy. |
| `organization`       | One care provider, such as a GP practice, a hospital, a pharmacy or a lab.                       |
| `encounter`          | One consultation or other contact, with its coded entries and the lab reports filed at it.      |
| `condition`          | One health condition, its onset, resolution, clinical status and significance.                  |
| `allergy`            | One allergy or intolerance, its substance, criticality and reactions.                           |
| `immunization`       | One vaccination, its status, dose and next due date.                                             |
| `medicationrequest`  | One prescribed medicine, a repeat for its whole course.                                          |
| `medicationdispense` | One item of an issued prescription, as the pharmacy handles it.                                  |
| `appointment`        | One appointment, past or upcoming, its slot, status and channel.                                 |
| `referral`           | One referral to another provider, its status, priority and published waits.                      |
| `document`           | One document, such as a letter or a scanned form, its file and its words.                        |
| `communication`      | One message a care provider sent you.                                                            |

It ships no metrics, functions or record views.

## substrate.reamde.dev/environment (a well-known catalogue)

No kinds: six metric records for a home, a weather station or an energy
meter to write observations against, `environment/air_temperature`,
`environment/relative_humidity`, `environment/illuminance`,
`environment/atmospheric_pressure`, `environment/energy` and
`environment/power`.

## substrate.reamde.dev/banking (a well-known catalogue)

Bank accounts and what moves through them, close to ISO 20022 and the UK Open
Banking account information standard. Amounts are `money` and rates are
`decimal`. Kinds only: it ships no function, trigger or record, and requires
nothing. The [Synci provider](bundles-catalog.md#synci) requires it and fills
it.

| Kind           | What it is                                                                                                                                  |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| `institution`  | One bank or other financial institution, its BIC, country and logo. Every provider that reaches the bank shares the row.                    |
| `account`      | One account, pot, card or wallet, its currency, identifiers and latest balances. A pot names the account it belongs to in `parent`, and `synced` says whether the provider still reads it. |
| `balance`      | One balance a bank reported for an account at one time.                                                                                     |
| `transaction`  | One payment on an account: its signed amount, status, statement line and codes, and either its `counterparty` or, on a transfer, the owner's other account. |
| `counterparty` | One merchant, organisation or person on the other side of payments, with the ways banks spell it. Its `contact` groups several under one.  |

## substrate.reamde.dev/smarthome (a well-known catalogue)

Your home's devices, whoever makes them. It requires the `environment`
catalogue, whose metrics it keeps a room's climate under, and
[the smart home providers](bundles-catalog.md#the-smart-home-providers) require
it and fill it. [The smart home](smart-home.md) is the guide.

| Kind         | What it is                                                                                                                                                                                                                                      |
| ------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `home`       | One place with devices in it: its time zone and position, which say when its automations run.                                                                                                                                                   |
| `room`       | One room or other part of a home, and its `floor`. Rooms of one name at several providers are one record, whose `providerRecords` names each provider's own.                                                                                    |
| `device`     | One thing that is switched, moved or read by itself, with its `category` and how it last stood. How it stands is written by its provider alone, `controls` lists what can be set on it, and `details` holds what only some devices say or take. |
| `scene`      | A set of devices put the way you want at once: one a provider keeps and runs itself (`providerRecord`), or one of yours, whose `devices` and `settings` say how each ends up.                                                                   |
| `automation` | Something the home does by itself: at a time, by the sun or when a device's reading passes a bound, it runs a scene, sets devices, or both.                                                                                                     |
| `command`    | One request to one connected account, and how it ended. It is the queue the providers read ([decision 0375](decisions/0375-the-smart-home-asks-a-provider-through-a-queued-command.md)).                                                        |

It ships nine functions, six triggers, eleven metrics (`smarthome/*`), the
[tabs](console.md#a-collection) of its devices and automations, and the pages of
a room and a device, which show what they read in the last day. Nothing in it
reaches the network. Three functions are [tools](agents.md#offered-functions) an
assistant is offered: `controldevices` (`control_devices`), `runscene`
(`run_scene`) and `homestatus` (`home_status`). The providers call `adopt`, which
also keeps what the devices read as [observations](observations.md). The triggers
fire `planautomations`, which keeps one schedule trigger for each automation that
runs by the clock or the sun, `checkautomations`, which starts the ones that watch
a device, `placedevices`, which puts devices in a new room by their names, and
`tidycommands`, which closes the requests nobody carried out in time. A schedule
trigger that `planautomations` keeps calls `runautomation`.

## substrate.reamde.dev/routines (a well-known catalogue)

What you do on a rule, and whether you did it. Traits and kinds only: it
ships no function, trigger, metric or record, so a package that requires it
(`health` does) takes on nothing but the vocabulary.

| Trait           | What it contracts                                                                                                                                                                                           |
| --------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `series`        | Something done on a rule: `name`, `window` (the part of the day), `status` and `group`. A kind binds it beside core's `temporal(point)` and `recurring`, which give its occurrences on a read that bounds `at`. |
| `occurrencelog` | One occurrence marked done or skipped: `status`, `scheduledAt` and `details`. An occurrence with no log is what missed means.                                                                               |

| Kind      | What it is                                                                                                                                                                                                                                                                                                 |
| --------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `routine` | The general series: a habit, a chore, a ritual or a skincare step, with its rule, the part of the day it belongs to, whether it is active, paused or archived, and the group it is ticked with.                                                                                                              |
| `routinelog` | The done or skipped mark for one occurrence of any series. Its `series` reference is pinned at the `series` trait ([decision 0034](decisions/0034-a-reference-may-pin-a-trait-not-only-a-kind.md)), so it points at a routine, a medication schedule or any other kind that binds it, and at nothing else. |

A log's id is the occurrence's own, `<series id>_<slot>` with the slot as
UTC `YYYYMMDDTHHMMSSZ`, which is the id a [window read](api.md#the-window-read)
gives the computed occurrence. So the kind's ids are named, an occurrence has
at most one log, and a tick made twice lands on one record. A read with
`filter.implements` naming `substrate.reamde.dev/routines/series` and `at`
bounded answers the occurrences of every kind that binds the trait. It does
not leave out a paused series: the read knows nothing of status, so a reader
filters on `status` or drops them itself.

## substrate.reamde.dev/today (a well-known catalogue)

What a day planner keeps beside the records it reads. Mneme (`apps/today`) reads
tasks, task lists, routines and calendar events from the packages that own
them, and keeps here what is its own. It requires nothing: a task and a task
list are the `tasks` package's, which Substrate Tasks publishes through the
project's authority document and not the binary, so a reference to one is
pinned at core's `lifecycle` trait, which both bind, and on a repository
without `tasks` those parts stay empty.

| Kind          | What it is                                                                                                                                              |
| ------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `preference`  | The owner's settings, one record with the id `default`: their zone, when they last looked, whether their day is prepared for them, and what the app adds to an agent session it starts and the address it starts one at (`recipe`, `sessionStart`). |
| `plan`        | One day's plan as the owner saved it, with the id `d<YYYYMMDD>`: what they picked, how overlapping meetings were settled, and where unfinished things went. |
| `advice`      | The verdict on one task, suggested or open (yours and open, cannot be told, already a task, settled, or not yours) with the line it rests on and when it was checked; since version 8 also how it starts (`step`, with a `question`, and quoted `facts`; a `brief` is declared and not written), who asked, as what the task was checked (`checkedAs`), and a suggestion of who the owner is waiting on and why (`holder`, `holderWhy`: the owner asked them, or they said they have it). The suggestion is never a state: a task is with someone else only by the owner's own `correction` of it. Its id is the task's. |
| `digest`      | What happened on one project since the owner last looked: the latest thing in a sentence, and each item with its time. Its id is the project's.         |
| `reviewmark`  | How far the owner has read one project's news. Its id is the project's.                                                                                 |
| `dossier`     | What belongs on one meeting: what it is for, at most three records it rests on, each with the line that proves it, and what to raise. Its id is the occurrence's. |
| `returnpoint` | Where the owner left one record: a note, the last look, or that it arrived unopened. Its id is that record's.                                           |
| `rule`        | A rule the owner keeps about what reaches them: what it matches, and whether to hold, raise, skip or mark it urgent.                                    |
| `preparation` | One thing that was asked to be prepared, written by `prepare`: the day, the reason and the ask in full, and for a check whether it names suggested tasks or open ones (`checks`), and for open ones why (`why`: their place moved, no check read them, or their check is seven days old). |
| `urgentcheck` | The urgent checker's verdict on one urgent mark an automation set: whether the task can wait, and why. Its id is the task's.                            |
| `correction`  | What the owner said was wrong with something that was suggested, or what to do instead, in their words or as the option they chose, with the record it is about. Since version 8 also the owner's word on who has a task: `waiting`, with the person's name, and `withme`; the newer of the two on a task is the one that stands. And their word that a task offered as done is still open (`stillopen`), which a check does not offer the task as done over. |
| `session`     | One of the owner's agent sessions, as the agent host on their machine has it: its name, whether it runs, waits for them or has ended, what it last said and the places it works on. A reader on that machine writes it; its id is the host's name and the session's. |
| `receipt`     | One thing sent from the day planner in the owner's name: their words, where they went, and whether it was sent, refused, or may have gone. The app writes it, under an id it chose, before anything goes out. |

It ships eight functions, three agents and nine triggers. Since version 5
nothing reaches the owner's day unless a record says why it belongs there,
checked against its source: a model chooses and quotes, and code finds the
candidates before it and checks every claim after it. Every call of the
four tools below names the `preparation` it serves, and is refused for any
other meeting or task than that record names.

- `fade`, daily: a task still in its proposed state after seven days with
  nothing new said about it is abandoned, under the version the function
  read, so one the owner answers meanwhile is left alone. The days run from
  the newest message of its thread where a check read one (`quietSince` on
  its advice), from the day it is for and from when it comes back where it
  was put off (`notBefore`), and otherwise from the task's
  `originAt`, and from when the row was written only where it has none: a suggestion carried over from an older store, or written at
  night from the day's messages, is as old as its words. It also deletes
  `preparation` records older than three days. It does nothing until an app
  has written the owner's `preference`, so adding the package alone
  abandons nothing.
- `prepare`, every fifteen minutes, when a calendar event is written, and
  when an urgent mark arrives that nobody has checked. It calls no model: it
  works out what has not been prepared and asks for it as a `preparation`
  record whose id is derived from what is asked, so asking twice is one
  record. It asks for each meeting of the owner's in the next 24 hours that
  has no dossier checked since the event last changed (on a calendar of
  their own, not cancelled, not declined, with someone else in it, not
  ended), at most six a fire, not counting one asked for in the last thirty
  minutes, and once more for one whose first ask left no checked dossier;
  for one batch of at most six suggested tasks
  to check a fire, first the ones with no advice and then the ones whose
  advice is a day old or older than the task's last change, and none that
  a check nobody answered in the last day still waits to be read for; since version 8
  for one batch of at most four open tasks that name an origin, at a fire
  where no suggestion still waits after its own batch, of one of three
  sorts with a limit a day each: the ones whose place moved since their
  check (twelve batches a day, half an hour apart), the ones no check ever
  read (twenty), and the ones whose check is seven days old (four, two
  hours apart). In each the ones the day would show first: flagged high,
  due, on today's plan, said within two weeks. A task that two checks named
  within three days with nothing written waits, and one whose advice does
  not say it was checked as an open task counts as never read. A check
  nobody answered an hour after it was asked does not count toward the
  day's limits, its tasks are not asked about again while it can still be
  served, and the next batch waits longer after each one that went
  unanswered. And for each
  urgent mark an automation sets. What moved is asked place by place: a
  whole conversation by itself, one row each and forty a fire; the threads
  and the mail threads in one read of the newest messages that point at
  them, the origins themselves riding on the read that lists the tasks.
  Where that read comes back full, what it did not show is asked about once
  more and is never taken to have moved. It asks for nothing until an app has
  written the owner's `preference`, and nothing while its
  `assistantPrepares` is false.
- `gather` and `admit`, for a meeting. `gather` reads and writes nothing:
  it answers the candidates one meeting rests on, each found by a hard
  signal (what was said when it was set up, the previous meeting of the
  same title, the title's own words, a task made from one of those) and
  never by a shared person. `admit` takes a choice among them, keeps a link
  only when its quote is one contiguous passage, word for word, of the very
  record it names, and writes the `dossier`. A link's id is the same at the
  next occurrence of a repeating meeting, so the owner's "Not related" holds
  for the series.
- `evidence` and `advise`, for a task, suggested or open. `evidence` reads and
  writes nothing: it answers the whole of what the task was made from, with
  what was said after (the newest end of a long thread, and what is not
  shown said in `incomplete`), the calendar since and similar tasks; since
  version 8 the pull requests the task is about (the origin, or one its own
  words or the task's name or description name) with the owner's own
  reviews, the task's own corrections, the owner's own word on who has it
  (with whether that person has written since, told as loosely as names
  are written, and anything said since where the name is nobody's there),
  and for an open task its conversation up to now. Whoever wrote a message
  is named as the mirror has the person, and by a chat handle only where it
  has no name; a message's text is its own words, with what a mail or a
  chat message quotes apart from it, also inside a line where a mail is
  stored only as its opening, and a message a bot or an app posted is
  marked.
  `advise` takes a verdict, refuses one that rests on nothing in that
  packet, and writes the `advice`: a verdict to settle, merge or drop names
  or quotes what it rests on, `unsure` says it cannot be told, and a
  re-check that cannot confirm an earlier verdict to drop turns it to
  `unsure`. An open task is the owner's already: it is shown, unsure, or
  settled on one of three grounds (a later message of the owner's own that
  is more than an acknowledgement, the origin itself closed and still
  closed, a review of the owner's own that approves or asks for changes on
  a pull request the task is about, by its origin or by its own name or
  description), never merged or dropped, and never offered as done over
  the owner's own later word that it is still open. How a thing starts and who the owner seems to be
  waiting on are checked in code too, and what fails is left out without
  failing the verdict. Who has a task is the owner's word, a `correction`
  of it: the advice only suggests someone, by the last message of the
  task's thread, where the owner asked a named person for it or someone
  said in the first person that they are on it, and never while the owner
  already waits on someone who has not written since. No brief a model
  wrote for an agent session is kept: the app composes what a session is
  started with, and the step `check` is what tells it to offer one. And
  nothing shaped like a secret is written.
- `preparer`, an agent the trigger `today-preparer-on-preparation` runs on
  each new `preparation` for a meeting, with the record as its message. Its
  only tools are `gather` and `admit`, and it writes only `dossier`.
- `checker`, an agent the trigger `today-checker-on-preparation` runs on
  each new `preparation` for a check of suggested tasks or of open ones. Its
  only tools are `evidence` and `advise`, and it writes only `advice`.
- `urgentchecker`, an agent the trigger
  `today-urgentchecker-on-preparation` runs on each new `preparation` for an
  urgent mark. It reads with the query tool and writes one `urgentcheck`
  with the write tool, which reaches that kind alone. It is apart from the
  checker so that no verdict on a suggested task can be written past
  `advise`.

  None is the owner's assistant: each runs on the provider bound to the
  bundle's `model` input, on a mid-priced model, against a
  [daily spend](agents.md#the-daily-spend-cap) of its own (150 cents for the
  preparer and for the checker, 60 for the urgent checker), so preparing a
  day never spends what the owner's chats are bought with. They read what
  other people wrote, so none holds a write on a task, a list or a change
  request. All three are withheld from chat.
- `stampurgent`, when an `urgentcheck` is written: it stamps the task with
  the verdict (`urgentCheckedAt`, or `urgentHeldAt` and `urgentHeldReason`)
  while the mark is still unchecked, and writes nothing else.
- `stamporigin`, when a task names an `origin` and carries no `originAt`:
  it reads the origin and writes its `at` on the task as `originAt`, so the
  rule that a suggestion says when it was said is held by a body and not by
  whoever wrote the task. An origin on no timeline, or one later than the
  task itself, leaves the task without one; the origin's own creation time
  is never used, since that is when a mirror wrote it down.

After adding the package, bind its `model` input to the AI provider its
agents should run on, unless the repository has one provider or one named
`default` ([bundles](bundles.md#what-a-bundle-ships)); until it resolves,
their runs are refused and nothing is prepared.

It also ships twelve [`llm/instruction`](#substratereamdedevllm) records for
the assistant, with ids that start `today-` and `source: import`: how it
suggests a task (with `origin` and `originAt`), adds one the owner asks
for, acts on the owner's correction of a suggestion, proposes a change to
a task that exists, sets and checks an urgent mark, and writes a day as
its date where the owner talks to it. They are records, so the owner
edits or retires one like their own, and an upgrade never writes over a
record its owner changed
([decision 0191](decisions/0191-a-shipped-record-is-held-by-any-hand-but-the-one-that-ships-it.md)).
An instruction names an agent, so these hold wherever the assistant works,
and removing the package leaves them: retire the ones you do not want.

## substrate.reamde.dev/core

The substrate's own machinery, declared as kinds so it lists, reads, and
filters exactly like vocabulary. The package states `stable`, and two parts
of it are outside that label and experimental: the `agent` kind, and the
judge half of `recordpatchpolicy`
([outside the promise](stability.md#outside-the-promise-by-name)). This is
the whole of what a fresh repository speaks:

| Kind                 | What it is                                                                                                                                          |
| -------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| `repository`         | The repository describing itself from the inside: the `authority` it owns, which is its id (`name` is deprecated and holds the same value), and a `lifecycle` state (`active`, `suspended`, `deleting`). |
| `credential`         | The one record (id `self`) holding your auth material by reference into the sealed store ([users and tokens](auth.md)).                                         |
| `token`              | One bearer credential: label, optional expiry, and the hash of its secret.                                                                          |
| `actor`              | One hand that writes: the person, an app, a function, an agent, a package or the system, as its `type`, with a `name` and a link to what it is (`function`, `agent`, `package`, or an app's `publisher`), and `disabled` once its code or approval is gone. The engine writes every one, and every history line, change event and stored attribution links one ([actors](api.md#actors)). |
| `agent`              | One declared agent: an LLM-loop callable ([agents](agents.md)).                                                                                    |
| `blob`               | One content-addressed blob: the manifest is the metadata, the bytes live in the byte store; the digest is the id.                                   |
| `recordmerge`        | One performed merge and what it moved ([merges](projection.md#merges)).                                                                            |
| `recordsplit`        | The undo of one merge, likewise performed on creation.                                                                                              |
| `recordmergerequest` | A proposed merge, performed when its decision is accepted.                                                                                          |
| `recordpatchrequest` | A proposed create, patch, or delete, applied when its decision is accepted ([the patch request sibling](projection.md#the-patch-request-sibling)). |
| `recordpatchpolicy`  | An owner's standing rule for the writes of agents and functions: a `selector` (kinds, ops, agents, functions) and an `action` of `allow`, `gate` or `refuse`, and on a narrow allow the gate it `overrides` ([the policy door](agents.md#the-policy-door)). |
| `setting`            | One configuration value a bundle needs, at `<bundle id>/<name>`: `value` as a string, held on write to a `type` of `string`, `url`, `int`, `bool` or `enum` with `values` ([settings](bundles.md#settings)). |
| `secret`             | The same, with `value` typed `secret`: sealed at rest, injected only into its own bundle's functions, never read back.                               |
| `contact`            | Someone or something you deal with: a person, a business, a group or a bot (`contactType`), with flat name parts, the card's `organizationName` and `jobTitle`, `memberOf` organizations and groups, `emails`, `phones`, `urls`, the `substrate` repository name it lives at, `pronouns`, named `dates` and a `prominence` state (`utility`, `known`, `hidden`). The owner's data, not machinery: it declares `purpose: primary` and merges. Your own contact is the one the setting `substrate.reamde.dev/core/ownerContact` names by its id ([decision 0231](decisions/0231-a-contact-is-a-core-kind-of-the-owners-data-and-a-setting-names-the-owners-own.md)), and core's mappings fill contacts from each installed provider's people ([how they wait](projection.md#cores-mappings-onto-contacts)). |
| `retention`          | How long this repository keeps one kind's history past each record's latest state, in place of what the kind declares: `appliesTo` names the kind's declaration and `retention` is `all`, `none` or an ISO 8601 duration; one live record per kind, deleted to go back to the declared one ([decision 0282](decisions/0282-a-kind-declares-how-long-its-history-is-kept-and-a-repository-may-override-it.md)). |
| `consolepreference`  | The console's preferences for the repository, shared across sessions: navigation (`collapsed`, `favorites`; `sidebarOpen` is deprecated), layout (`recordWidth`, `tableWidth`, `density`, `technicalDetails`, `theme`) and each collection's saved `views`. |

The delivery machinery is core's too, declared as data kinds so a trigger is
console-editable and changelog-visible like anything else
([functions](functions.md#triggers)):

| Kind      | What it is                                                                                                             |
| --------- | ---------------------------------------------------------------------------------------------------------------------- |
| `trigger` | One binding of a source (a record subscription, a schedule, or a public webhook endpoint) to one callable, owning the delivery cursor. |
| `triggerrun` | One trigger delivery attempt, written after it settles: the delivery ledger's row. Runs are pruned to the newest few per trigger, but the newest ok run, the parked runs after it and a parked run whose delivery still waits in the ledger stay ([decision 0178](decisions/0178-a-sync-delivery-that-settles-ok-retires-the-accounts-older-parks-of-the-same-callable.md)). A direct call of a networked function writes one too, with mode `call` and no trigger, never pruned. |
| `alert` | One ongoing problem the substrate found, such as a trigger whose deliveries keep parking: a `key` its id derives from, a `level`, a `summary`, the last error as `detail`, the records it is `about`, when it was first and last seen, a `count` and a `state` of `open` or `resolved`. The engine opens, updates and resolves it ([decision 0148](decisions/0148-an-ongoing-problem-is-one-alert-record-written-under-the-callable-it-is-about.md)). |

The nine [declarable kinds](vocabulary.md#the-declarable-kinds) (`authority`,
`package`, `kind`, `propertytype`, `trait`, `recordmapping`, `function`,
`agent`, `bundle`) live in core too. A `package` record carries
what its header states, such as `description`, `retired` and `stability`
(`stable`, `beta` or `experimental`: the label the package states for its
kinds, absent where the header states none), beside what the engine stamps,
such as `version`, `source` and `declaredBy`. Core also holds the eleven
shipped
traits: `temporal`, which puts a record on the timeline; `recurring` and
`override`, the repeat rule and the moved occurrence ([traits](traits.md));
`sync`, the state a provider's function reports on one connected account;
`accountconfig` and `oauth2`, which the OAuth facility recognizes;
`observed`, which marks a kind whose records hold observed values and holds
every write of one to the trait's rules; `revised`, which refuses a
rewrite whose `revision` is below the stored one; `metric` and `source`,
what a reader takes from the metric and the source an observed value
names; and `result`, a laboratory's result shapes beside
a number. Core also
ships seven host functions as `function` records (`query`, `write`,
`propose`, `ask`, `wait`, `vocabulary`, `edit`), the built-ins an agent calls
([agents](agents.md)).

## substrate.reamde.dev/llm

The second package the binary seeds: the agent runtime's own data, out of core
so core is not everything (decision record
[0077](decisions/0077-the-llm-kinds-live-in-their-own-seeded-package.md)). It
is seeded exactly as core is, so a fresh repository holds these kinds without
adding anything, and one created before a kind existed receives it at its
next open. The package states `experimental`, so every kind in it may
change or go in any release ([stability](stability.md)):

| Kind          | What it is                                                                                       |
| ------------- | ------------------------------------------------------------------------------------------------ |
| `provider`    | One place completions are bought: `label`, `wire` (enum), `baseURL`, `apiKey`, `embedModel`, `headers` (repeated objects), `defaults` (object), and the deprecated `pricing`. The models it offers are `model` records. |
| `model`       | One model a provider offers: `provider` (a reference to the row), `model` (the id its API takes), `label`, `pricing` (USD per 1M tokens) and `contextWindow`. One record per row and model; the seed ships the models of the three seeded rows, and an agent's `runsOn` names these ([agents](agents.md#models), decision record [0242](decisions/0242-a-model-a-provider-offers-is-a-record-and-an-agent-may-run-on-a-list-of-them.md)). |
| `thread`      | One agent run's conversation state, written as the loop runs — its `provider` and `model` included. |
| `message`     | One turn in a thread, with its tool-call audit.                                                  |
| `interaction` | One batch of questions an agent asked the user, waiting in the thread it came from; answering or dismissing it is one reviewed owner transition that resumes the agent. Landed by the `ask` built-in. A chat message that names it moves it to `replied` instead, answered in the person's own words ([agents](agents.md#a-message-that-answers-a-question)). A resolved one links whose hand resolved it, `resolvedBy` ([agents](agents.md#who-resolved-it)). |
| `approval`    | One call an agent made to a function declaring `approval: required`, held before it ran: `agent`, `function`, `tool` and `arguments`, frozen; `thread`, the conversation the owner is in, and `requestedIn`, a sub-agent's own thread. The owner moves it `pending` to `approved` or `denied`; the engine moves an approved one to `running`, then `done` or `failed`, and reports it into the thread ([agents](agents.md#approvals), decision record [0254](decisions/0254-an-agents-call-of-a-function-that-declares-approval-waits-for-the-owner-in-chat.md)). |
| `memory`      | One standing fact or instruction the owner keeps for their agents: `text`, `active` (default true) and `source` (`owner`, `agent` or `import`). The one `primary` kind of the package, because the rows are the owner's data; an agent reads the active ones through `context.pinned` ([agents](agents.md#pinned-context), decision record [0197](decisions/0197-an-agent-pins-standing-context-into-its-prompt-once-per-thread.md)). |
| `agentoverride` | The owner's model, tool review, voice and budget settings for one agent. `autonomy` is the [review its new chats start with](agents.md#tool-review), and only a person writes it. The daily spend cap uses `agent` (a reference to it) and `spendCentsPerDay` (US cents, 0 to 2^53-1), which replaces the agent's declared daily cap on any key. One live record per agent. A second is refused with `conflict`. `internal`, and a control kind, so an editor's rules and a glob in code's writes never reach it ([the daily spend cap](agents.md#the-daily-spend-cap), decision record [0314](decisions/0314-an-owner-overrides-an-agents-budgets-and-the-operator-sets-each-repositorys-allowance.md)). |
| `instruction` | One standing instruction the owner gives one agent about how to work: `agent` (a reference to it), `text`, `active` (default true) and `source`. `primary`, like `memory`. The engine reads an agent's active ones into its system prompt when a thread opens, as the owner's direction; an agent writes one only where its own writes name the kind ([agents](agents.md#owner-instructions), decision record [0241](decisions/0241-the-assistant-ships-with-the-binary-and-the-owner-shapes-it-through-instruction-records.md)). |

The `agent` kind itself stays in core: it is one of the declarable kinds, and a
manifest document is a record of a core kind whatever package it describes.

## substrate.reamde.dev/assistant

The fifth seeded package (decision record
[0241](decisions/0241-the-assistant-ships-with-the-binary-and-the-owner-shapes-it-through-instruction-records.md)):
the owner's assistant, four agents and no kinds, written into every
repository and upgraded at boot, so a prompt fix reaches every repository
with the binary.

- `moss`, the one to chat with: a general assistant that answers a question
  about the world on its own and a question about the owner from their
  records, keeps those records, and changes long text with `edit`.
- `architect`, the one agent holding `vocabulary`: it plans every change to
  the owner's kinds and applies only what the owner asked for. Its writes
  name `core/package` and `core/kind` alone, and it never converts records.
- `librarian`, which Moss calls as a background job for bulk record work.
- `secretary`, which Moss calls for the owner's mail, calendar and Drive
  files over several steps. It takes the Google provider's offered tools by
  pattern, so it has them once the provider is installed and none before; it
  reads and drafts, and sends only what Moss says the owner asked to send
  ([Google's tools](bundles-catalog.md#googles-tools)). Its grant writes no
  record.

Moss itself takes every offered function, Google's tools among them, for a
single step, and hands the secretary anything longer.

The owner shapes them without editing them: `llm/instruction` records
naming one of them ride its system prompt, and Moss proposes one when asked
to change how it works. All four name the seeded `anthropic` row. The
design and the recorded sessions are in [docs/plans/moss.md](plans/moss.md).

## substrate.reamde.dev/console

The third package the binary seeds: what the console shows, as records, so a
sample's kinds are presented from data and no console code names them
(decision record
[0166](decisions/0166-a-record-page-layout-is-a-record-in-a-seeded-console-package.md)).
It is seeded as core and llm are, and a repository created before it receives
it at its next open.

| Kind         | What it is                                                                                       |
| ------------ | ------------------------------------------------------------------------------------------------ |
| `collectionview` | A saved view a package ships for one collection, a tab after All ([saved views](console.md#a-collection)): `appliesTo`, a reference to the kind's declaration; `name`; `where`, one filter condition per property; `sort` (`property:asc` or `:desc`); the `columns` it shows, in order; the property it `group`s by; `nest`, false to show a nesting collection flat; and `default`, the tab a bare address opens on until the reader picks one (decision record [0229](decisions/0229-a-collections-shipped-saved-views-are-records-of-a-seeded-console-kind.md)). |
| `recordview` | How the console lays out the record page of one kind: `appliesTo`, a reference to the kind's declaration; `name` and `intro`; the `window` it reads, by the names of the record's own properties; properties to `fold` away from the sheet, and the rarely read ones it keeps `collapsed`; and `sections`, each one block: `heading`, `text`, `properties`, `related`, `chart`, `spans`, `stats` (tiles, dials and bars against a baseline), `trend` (daily, weekly or monthly strips), `table` (records of one kind as rows), `breakdown` (shares of the record's own properties) or `lanes` (declared, not yet drawn) ([record views](console.md#record-views)). |

A sample, a catalogue or a provider ships its views as records; adding it again
or an upgrade replaces a view only that package and the engine wrote and
leaves one any other hand edited or deleted as it was left
([adding a package](bundles.md#adding-a-package)). The console package ships
collection views in `views.yaml`: two of `llm/memory`, **Active** (the
default) and **Retired**, and six of `core/contact`, **People** (known
persons, the default), **Organizations**, **Groups**, **Bots**, **To sort**
(no `contactType` yet) and **Hidden**. A seeded package's records sit beside its declarations as
a bundle's do, and the record seed writes them at registration and at every
open, under the same rule: a record only the seed and the engine wrote takes
the newer shipped one, and one any other hand wrote or deleted stays.
`consolepreference` stays in core.

## substrate.reamde.dev/observations

The fourth package the binary seeds: measured values and where they came
from, the base every catalogue and every health provider writes into
([decision 0192](decisions/0192-observations-is-seeded-and-the-well-known-catalogues-are-first-party-packages.md)).
It is seeded and upgraded as core is, but its kinds are your data rather
than the substrate's state, so they keep their own purpose and their records
merge. [Observations](observations.md) has every property and the rules a
write is held to.

| Kind          | What it is                                                                                                   |
| ------------- | ------------------------------------------------------------------------------------------------------------ |
| `metric`      | Something that can be measured, binding core's `metric`: its names, codes in other systems, unit, rollup tiers and how its values are read. |
| `observation` | One measured value, binding core's `observed(single)`: a number with its unit, or a code.                   |
| `trace`       | The values of one metric from one source over one fixed period, binding `observed(packed)`.                  |
| `source`      | The device, app, service or lab a value came from, binding core's `source`: its rank per metric.            |
| `sourcelink`  | The sources that are one device reached by several routes, binding core's `sourcelink`.                      |

It ships no metric records: the catalogues and the providers do, each under
its own id prefix (`health/heart_rate`, `whoop/strain`).

Back to [the documentation index](README.md).
