# Substrate Today

One pane for the day, on iPhone, iPad and Mac: what to work on next under the
projects you flagged, the clock under that, with the assistant on every
item. It is built on the kit (`apps/kit`) and drawn from records: every
screen is a presentation TodayKit makes, and the SwiftUI views draw it and
send commands, nothing else
([docs/plans/app-kit.md](../../docs/plans/app-kit.md)).

The app asks for `full`, alone, as Substrate Chat does: the pane reads across
packages and talks to the assistant, which reads everything. A `full` request
carries no package details, so the app publishes nothing and sets nothing up.
What it reads comes from packages the owner adds from the catalogue
(`routines`, `health`, `today`) and from `tasks`, which Substrate Tasks
publishes. A part whose package the repository lacks stays empty; the app
never fails because one is missing.

| Where | What |
| --- | --- |
| `app.json` | the app, named once: its ids, its scope (`full`), and that it publishes and asks for no package |
| [`docs/records.md`](docs/records.md) | every kind and property the pane reads and writes, who writes each, and the rules that turn records into the pane |
| [`docs/seam.md`](docs/seam.md) | the presentation types and the commands: what a view draws and sends |
| `TodayKit/` | the core, a Swift package with no UI framework that builds and tests on Linux: `TodayCore`, and `TodayGlance`, the day as a widget draws it |
| `apple/Sources/` | the app target: its scenes and the updater |
| `apple/UI/` | `SubstrateTodayUI`: the kit's `AppShell` over the app's root, the design guide's components, the pane and the pages ([its README](apple/README.md)) |
| `apple/Widgets/` | the widget extension, on iPhone and iPad: three home-screen widgets drawn from `TodayGlance` alone ([Widgets](#widgets)) |
| `apple/Tests/` | the gallery: every component, scene, page and widget drawn on the Mac |
| [`dev/`](dev/README.md) | a dev server with the packages and an invented day, to try the app against |

## The pane

The day leads with Next (proposal 111). From top to bottom, on one column:

1. **The bar**: the date, "Projects", and Settings where the system gives the
   app no menu for it (an iPhone, an iPad).
2. **The night**, one closed line, only while it holds something unread. It is
   "Overnight" until midday and "While you were away" after.
3. **What cannot wait**: an urgent task that was checked, drawn in full above
   everything else.
4. **Priorities**, one line a flagged project: its name and what is open on it,
   "9 open", or "needs you" where a thing of Next is on it. The ones that ask
   something of the owner stand first (a thing of Next is on the project, or
   the assistant suggests a flag for it), then the rest in flag order. Four
   are drawn at most where there are more than five, and the card's last
   line, "3 more", opens in place to the rest. The edit button over them
   opens the page where they are set.
5. **A meeting that is on now or starts within ten minutes**, which ends with
   Join where it has a link.
6. **What yesterday left**, and the plan's row.
7. **What is happening** since the last look, directly above Next.
8. **Next**: at most seven things to work on, each with why it is there.
9. One line for each thing that stands for more, only when it has something:
   "3 look done", "All open tasks, 80".
10. **The clock**: the rest of today's meetings, each its own line, the routines
    still to log at the time each is due, and the wrap as its last line.
11. "Earlier today, 25 done", closed until it is opened.
12. "Suggested tasks, 4", which opens their page. It counts the ones to
    answer: what the assistant would drop is not counted, and where nothing
    else waits the line says so, "Moss would drop 3 suggestions".
13. "Add or ask", fixed at the bottom.

Those are four parts (what stands above Next, Next with its lines, the clock,
and what is below), and a view draws them by name: one column draws them in
this order, and a window with the room can give Next and the clock a column
each with nothing made again.

What is typed into "Add or ask" goes to the assistant, which adds a task
where the words are one and answers where they ask, and it is answered in
place, on a card over the field: the day stays where it is. The
conversation's own screen (one thread a day, read from its start each time)
opens when it is asked for, from that card or from the button before the
field, and never because something was sent. While the assistant cannot be
reached, the words can be kept as a task from the same card. What is said to
the assistant is a conversation it remembers: the day has one a day, and each
task, project, person and meeting has its own, for as long as it lives
([Asking the assistant](docs/seam.md#asking-the-assistant)).

Some things open as [pages](#the-pages); everything else opens in place. An
arrow says what a tap does, the same on the day, on every page and in
Settings: what opens or folds in place ends its line with an arrow down while
closed and up while open, and a line that stands for a page ("All open
tasks, 80", "Suggested tasks, 4", a project's "1 suggested, Lena is
waiting") ends with an arrow right. A line of a list of things (a task, a
project, a meeting) opens that thing's page and draws no arrow for it: its
end is its own control's, a tick, its fold's arrow or its count. No button
with a word carries a tick before it is pressed.

### Next

A row of Next is an open task or a suggested one. It is two lines: its name,
cut at two lines of its own where it is long, and the reason it is there, in
real dates and never a day named from today. It ends with its first step as a
button, else with its tick, and a tap on its words opens it in place to the
task. A suggestion is led by the assistant's mark, and its stripe is hollow.
Nothing is in Next without a reason, so it may hold fewer than seven, and
with none it says "Nothing needs you now".

| Rule | Why it is there                                        | The row says                                                 |
| ---- | ------------------------------------------------------ | ------------------------------------------------------------ |
| 1    | Due today, or was due                                  | "Due today", "Due today at 12:00", "Was due Mon 30 Nov"      |
| 2    | Someone is waiting, by an advice that was checked      | "Lena asked Tue 1 Dec 18:55", "Lena Brandt, since Tue 1 Dec" |
| 3    | Owed at a meeting today, by its dossier                | "For your 15:00 with Tomas"                                  |
| 5    | Picked in today's plan, typed today, or moved to today | "On today's plan", "You added it at 09:12", "Moved to today" |
| 6    | The owner flagged it High                              | "High"                                                       |
| 7    | Put off twice or more                                  | "Put off twice"                                              |

Rule 2 says who asked and when where the task's advice has both (the name
and the time code wrote from the message the task was made from), and else
the check's own words. Who asked is read once for every line that says it: a
suggestion's row ("Lena, Tue 1 Dec 18:55"), this reason, and who waits on a
project ("Lena is waiting: …").

Rules 4 (a session asked something or finished unseen) and 8 (someone waited
on has been quiet for three days) are named in the engine and say nothing
yet: what they read is not in the day.

The order is the owner's High flag first, then the rule, then within a rule a
flagged project's task first, Medium before Low before none, and the most
recent. His flags are his words and a rule is the assistant's reading, so the
flag wins. A thing is listed once, under its first rule. Suggestions take at
most three rows and only by rule 2. A step stands as itself only when rule 1
or 5 names it; otherwise it is reached through its task. What cannot wait is
above the day and not in Next, and neither is a task that looks done or one
hidden until later.

The first step is Open, at the page of what the task was made from, once that
page is read, or Join on a meeting. A row with neither ends with its tick.
Answer and Start a session are in the type and drawn as buttons that open the
row; what they do there is not built.

Under Next, "3 look done" opens in place to the open tasks whose check found
them finished: each with why, the line the check quotes, what it rests on,
and an empty tick, which runs the countdown every tick does. Nothing is
ticked for the owner. "All open tasks, 80" opens their page
([below](#the-pages)).

### The rest of the day

A task's and a routine's closed row ends with a tick, and a task's flag is
its colour stripe alone: the flag is changed from the opened row. Finishing
a thing is taken back, not confirmed: the tick, Done, Taken, All taken, All
done and Skip write nothing on the tap. For three seconds the control is a
countdown and the way back, for two more the thing is drawn crossed out
where it stands, and then it is written; leaving the app writes it at once.
What is finished stays in the day under "Earlier today" as a closed,
crossed-out row whose filled tick takes it back, with a meeting that ended
as a dimmed row, in the order they happened. That line starts closed; it
shows or hides them, and the device keeps the choice.

The rules are the engine's, and a test pins each:

- **Tasks stand in Next, never between meetings.** The clock holds meetings,
  routines and the wrap. A task is in Next when a rule names it, and on the
  page of every open task whether one does or not.
- **Meetings that overlap are one choice.** Two that share time, or a chain of
  more where each overlaps the next, are lines tied to each other with one
  list of options: every way through them, and for two where one starts
  after the other, both. The ones not gone to are struck through.
- **A cold open says so.** Until the first read of the records is in, a
  routine is a line that says "Reading…" and offers nothing to tick, and Next
  says the same: nothing is drawn as open that is not known to be.
- **A reminder asks for the permission.** The app asks to send notifications
  when there is a reminder to plan, not when something is ticked.
- **Tasks and suggested tasks, nothing else.** A suggested task is a task in
  `proposed`. The day draws one only where someone is waiting for it, as a
  row of Next; every one is answered on the suggested tasks' page
  ([below](#the-pages)).
- **Nothing is joined to a meeting.** A meeting's line is its purpose or
  nothing, and its card holds what its dossier holds: the records that bear
  on it, each with the line that proves it and why, what to raise, what the
  invitation links, and the one task open between the owner and the one
  other person. "Not related" on a link is the owner's correction, and the
  link leaves. A meeting with no dossier is its time, its people and its
  join link.
- **What yesterday left is part of the plan.** A task that was due and is
  still open is the first section of the plan page, by name, with its own
  list and nothing chosen for the owner. Saved, the plan keeps a row in the
  day that opens it again.
- **A routine yesterday left says what it left.** A routine of several
  things lists the ones not logged, each with a tick of its own, over two
  options that answer what is still open ("Took the rest yesterday",
  "Skipped the rest"). Its answer is read from the logs, so it is the same
  whichever way it was given, on any device. Answered, it is a row of
  "Earlier today" that opens to the same lines and options. One logged on
  its own day, taken or skipped, is never asked after.
- **Skip skips what is not ticked.** In a routine with some things ticked,
  Skip logs the others as skipped and leaves the ticks. The finished row
  says how many of each ("2 of 5 taken, 3 skipped, at 07:31"): it is not
  said to be taken while part of it was skipped.
- **The assistant suggests and never acts.** Above a Save of one thing its
  option starts selected and nothing takes effect until Save; on the
  suggested tasks' page, where one Save answers many, its answer is said on
  the row and selected only by the owner; where a tap takes effect at once
  its option only carries the pill. A flag or a project it suggests on
  something that exists is a patch request, accepted by choosing it.
- **A choice hides nothing.** An answered thing stays where it was with its
  choice filled and when it was chosen, and another tap moves the choice.
- **A flag is High, Medium or Low.** Urgent is above them and is never
  written by the app: it is taken off by "Not urgent" or by choosing a flag.
  An urgent mark the assistant checked interrupts; one it holds back waits in
  what is happening; one nobody checked waits two minutes, then interrupts.
- **Routines are one row a group a day.** The occurrences of one local day
  whose series share a group are one row and one tap, in slot order; one
  reminder a day at the first slot, whose words name no medicine.
- **No durations.** Only real times: when something starts, how long until it.
- **A step goes with its task.** A task's steps stand under it in its card
  and on its page, "2 of 5 steps", and fold away; the device keeps the fold.
  A step that is due or was put on today is in Next as itself and says its
  task. Ticking a task closes its open steps with it, under its one way
  back; opening it again opens none. A step is added on its task's page, in
  its task's list, and moving a task moves its steps
  ([records](docs/records.md#projects-inside-projects-and-a-tasks-steps-parent)).
- **A tick ends its line, in one column.** On every list of tasks (the day,
  the page of every open task, a project's page, a person's, a task's steps)
  the tick stands at the trailing edge, at the middle of the first line of
  its task's words, and a step's tick stands in the column of its task's:
  under an opened row of the day, in the column of the rows around it.
- **A line says where it came from and opens it.** A line of what is
  happening, of the night or of a project's timeline is written from a
  record (a message, a mail, an issue, an invitation). Under its words are
  the links out: its page at the source ("Slack", "Gmail") once that is
  read, and the record itself. It says its source in words, the channel
  included: "Slack, #api-reliability".

### The pages

The priorities, the list of projects, a project, a person, a meeting, a
task, the plan, the suggested tasks and every open task are pages. A page is
one card under a bar with the way back, and a list on it stands on that card
with no panel of its own, on one grid: a flag's stripe at the card's edge,
then the mark of what the line is, its words, and what ends it.

- **A page is narrowed one way.** Four pages list more than a screen holds,
  and each has the same filter: one line that says what is listed ("Show
  Needs you"), which opens in place to one list of options, each with how
  many it lists. A choice takes effect at once, is seen filled, and the list
  closes over what it left. It writes nothing: the device keeps it while the
  app is open. Two of them have a field as well, which narrows the list as
  it is typed in and looks through everything the page can reach whatever
  the filter, so "No open task matches." is true of all of them; the filter
  steps aside while something is typed.

  | Page            | Its filter                                                             | Its field                       |
  | --------------- | ---------------------------------------------------------------------- | ------------------------------- |
  | All open tasks  | All, Someone is waiting, Flagged projects, No project, Closed projects | a task's name, or its project's |
  | Projects        | Needs you, With open tasks, Flagged, All, Closed with open work        | a project's name, with its path |
  | A project       | Open, Done, All, where one of its tasks is done                        | none                            |
  | Suggested tasks | All projects, or one, for one visit of the page                        | none                            |

- **Every open task is one tap away.** "All open tasks, 80"
  (`substrate-today://tasks`) lists every open task grouped by project: the
  flagged projects first, then the others by name, then what is on no
  project, then a closed project that still holds one. A row is the task's
  name, its tick, and one line of why or when: Next's reason where a rule
  names it, else the day it is due or comes back. A project's head opens the
  project.
- **The suggested tasks are one row each.** A row is the suggestion's name,
  who asked and when ("Lena, Tue 17 Nov 18:55", from its advice where that
  says, else when it was heard or suggested), and what the assistant would
  do, in words: "Moss: make it a task", "Moss: already done", "Moss is not
  sure", and nothing where it was not checked. A row opens in place to what
  was said, what the advice rests on, the links, the five answers and the
  field under "Other", and says who asked once.
- **They are answered in five groups, under one Save.** Someone is waiting,
  Moss would make a task, Moss is not sure, Not checked yet, Moss would
  drop: in that order, each with how many it holds, and none drawn that
  holds nothing. Nothing is selected until the owner chooses, and choosing
  the same answer again takes it back. A group's "Take Moss's answer for all
  8" selects that answer on every row of the group that has none, and writes
  nothing. One Save is fixed at the bottom of the page: it says what it will
  do and how many answers it writes ("Save 3 answers"), and writes exactly
  the chosen ones the page lists. A project's page opens the same page
  narrowed to that project, for that visit: opened again, the page lists
  every project, as the day counts them.
- **What the assistant would drop is the last group, closed.** A suggestion
  its check found to be a task already, done, or not the owner's is not
  counted in the day: it is in the page's last group, "Moss would drop",
  closed until it is opened, and "Take Moss's answer" is not offered on it
  until then. Each keeps its reason, what the reason rests on and every
  option, the assistant's with the Suggested pill. The Save writes only the
  ones the owner chose an answer for, so a wrong verdict closes nothing by
  one tap ([what belongs](docs/relevance.md)).
- **Other.** Every suggestion can be answered in the owner's own words:
  what is wrong, or what to do instead. They are kept as a record for
  whoever suggests tasks, and sent to the assistant with the task. That
  suggestion is then with the assistant and is not asked again.
- **Not mine.** A suggestion that was never the owner's to do is dismissed
  with that said: the same record, with the reason and no words to type.
- **Heard means said.** A suggestion says "Heard" only with the time its
  words were said; one whose record does not say is "Suggested", with the
  time it was written. It is gone after a week with nothing new said
  about it.
- **A project stands once, in its place.** A project inside another is under
  it in the list of projects, which is a tree, as one compact row, and on
  its page behind one line, "2 projects inside"; where it stands alone (the
  priorities, the suggested tasks' filter, every open task, choosing a
  task's project, over its own page's name) it is named with its path,
  written one way everywhere, "Home › Kitchen renovation". A parent that is
  gone reads as none, and a cycle is broken at its lowest id, so nothing is
  drawn twice or lost.
- **A project's row says what is open on it.** In the list of projects every
  row says how many tasks are open and how many people wait ("9 open, 1
  waiting") and, on one line, its most pressing open thing where it has one.
  "Needs you" lists the ones where someone waits, or a task is urgent,
  overdue or due today; "Closed with open work" is where a closed project
  that still holds open tasks or suggestions is reached. A project counts as
  flagged at any depth, in the filter and in the priorities. No two projects
  show the same two letters on their tiles.
- **A project's page is its tasks, then one line each.** Over its name, its
  path; its description as Markdown, the opening words until "Show all,
  1,526 words" opens it in place; then its open tasks, each with its tick,
  in the order of the owner's flags, then dates, ten at first. Under them
  one line each, and only where there is something: "20 more open", "2
  meetings today" (the meetings still ahead that a task of the project is
  tied to, each opening its page), its suggestions ("1 suggested, Lena is
  waiting", which opens the suggested tasks narrowed to the project), the
  projects inside it, "What happened" with its newest day, and "Ask Moss
  about this project". Its flag is changed from the bar. Nothing is headed
  that holds nothing.
- **What happened on a project is in one order by time.** The newest first,
  behind the page's line "What happened, Thu 19 Nov". The first line of each
  day says the day, as a date, and every line has its clock time and one
  link, named for where it came from
  ([the seam](docs/seam.md#a-projects-timeline)).
- **"When" offers real dates.** On a task, "Today", "Tomorrow, Fri 20 Nov",
  "Fri 20 Nov", "Mon 23 Nov": each day is said as its date, and "Today" is
  chosen only for a task that is on today, which choosing it makes true: the
  task is then in Next ("Moved to today"). One with no day says "No day
  yet", and its page says when it is due as a date, once ("Due Wed 25
  Nov.").
- **The assistant is one line on a page.** On a task, a project, a person
  and a meeting, "Ask Moss about this task" is one line that opens the
  thing's conversation; a page holds no box to type in.

## Widgets

Three home-screen widgets, on iPhone and iPad, each in the two sizes that take a
row of the home screen or several (`systemMedium`, `systemLarge`). None is small.

A widget is rows and nothing else. It has no name over them, and each thing is
one row: its flag as a stripe, its glyph, a meeting's start and end, its title, and
quietly at the end what the title leaves room for. The type is small, so a medium
widget holds six rows and a large one sixteen at the default text size; a larger
text size draws fewer. Where a line is left under the rows, it says how the day
stands.

| Widget | Kind | Draws |
| --- | --- | --- |
| Now and next | `today.now` | the day in its order: what leads it (what cannot wait, a meeting about to start, a routine that is due, else the first thing to act on), heavier, then what follows, tasks, routines and meetings alike. The next meeting the owner goes to is always among the rows: where it would fall below the last one, the rows before it give way to "and 4 more". Under them, "3 tasks and 2 meetings left" |
| Tasks | `today.tasks` | the tasks of Next in its order, at most seven, each with its flag as a stripe, and at the end of its row why it is there or its project. Under them, "2 of 6 tasks done" |
| Meetings | `today.meetings` | the meetings of the rest of today, each with its start and its end: the one in progress is heavier and says "now", the ones that share time and wait for a choice (two, or a chain of more) stand on one band, and one the owner does not go to is struck through. Under them, "5 meetings left" |

The count to the next meeting is in minutes, "in 12 min", as the app says it, and
drawn within the hour before it as the app's is. The system counts the minutes
itself, so it moves on the home screen with no new day for each one. A widget cannot
be scrolled or paged: several of them in one place is the system's Smart Stack.

- **The extension reads no record and reaches no server.** The app makes the day
  ahead (`GlancePresenter`, from the pane the engine makes at each instant) and
  writes it into one Keychain item, which the extension reads. The extension links
  `TodayGlance` and nothing else of the app, and draws what it reads.
- **The two share a Keychain access group.** The app and the extension each list
  the app's own identifier as their one Keychain group (`keychain-access-groups`:
  the team's prefix, then `dev.reamde.substrate.today`), as Substrate Chat does for
  its notification extension. A Keychain group is no capability to register with
  Apple, so signing needs nothing set up for it, as Chat's extension ships. The
  item is a generic password, service `dev.reamde.substrate.today.glance`, account
  `day`, readable after the first unlock and never synchronised to iCloud; its
  value is the day's JSON compressed, about six kilobytes for a day of eighteen
  meetings.
- **It stays right while the app is not running.** The item holds the day at each
  instant it changes: now, then each turn of the day (a meeting starts or ends or
  comes near, a routine comes within its hour, the evening begins), up to 24
  instants or the end of tomorrow. Past the last of them a widget says to open the
  app, and never shows a day it does not know.
- **A routine is its group and a count**, as in a reminder: the names and doses of
  what is in it are shown inside the app only
  ([records](docs/records.md)). Titles are marked private, so a locked device hides them.
- **A tap opens the app with a link of its own** (the `substrate-today` scheme):
  `substrate-today://day` anywhere on a widget, and in the large size a row opens
  its page, `substrate-today://task/<id>` or `substrate-today://meeting/<id>` (and
  `plan` and `suggested` for the rows that open those pages). A link the build does
  not know opens the day.
- **Signing out, or clearing what the device kept, takes the day back at once**:
  the item then holds one day that says to open the app.

The widgets' views are in `apple/Widgets/Views/`, compiled into the extension and
into the tests, which draw every widget on the Mac
([the gallery](apple/README.md#the-gallery)). The Keychain item is one definition,
`apple/Widgets/Shared/`, compiled into the extension and into the UI framework.

## TodayKit

`TodayCore`, by folder:

| Folder | What |
| --- | --- |
| `Presentation/` | the values a view draws and the one `TodayCommand` enum; every word shown is here, the labels of each part included |
| `Model/` | the records as values (`Day` and its parts), what the repository holds (`Discovery`), the drafts above each Save, the day's notes the device keeps, and the wording helpers |
| `Engine/` | `DayEngine`: pure functions from a `Day` to the pane and the pages |
| `App/` | the root under the kit's link (`TodayApp`, a `LinkedRecordsApp`): commands to events, effects, the reads beside the linked kinds (two window reads, open requests, sync status), the writes, the assistant's client, Settings |
| `TodayFixtures.swift` | an invented day as records, and one named scene per moment the design draws, each made by running the engine at a fixed instant |
| `GlancePresenter.swift` | the widgets' day at an instant, made from that instant's pane, and the timeline of such days ahead |

`TodayGlance` is the day as a widget draws it (`GlanceDay`, and the `GlanceTimeline`
of them the app writes), over Foundation alone with no dependency, so the widget
extension links it without the kit.

The small kinds (lists, tasks, the series kinds, logs, medications, the app's
own, the assistant's instructions) are read whole and followed through the
watch. Routine occurrences and meetings come from window reads, kept on the
device so the pane draws offline. Every write goes through the outbox in the
shape `docs/records.md` gives it.

Settings is one form, in the order a person reaches for it
(`SettingsPart`, in `apple/UI/Views/SettingsViews.swift`): the link's
standing, the server and repository with Sign Out, what the device keeps,
then the app's own part, then speech, what is this device's alone, and the
app. What waits to be sent is said as what it is, "3 changes". The app's
own part is **How Moss behaves** (the assistant's standing instructions,
one line each, which opens in place to all of its words, its switch and
Edit, written as guarded patches) and **Preparing the day** (whether and
when the assistant prepares, and how long an urgent mark nobody checked
waits), from the one `today/preference`.

## Running it

```bash
mise run apple:build:today   # the Mac app and the simulator app, registering nothing with Apple
mise run apple:test:today    # TodayKit's tests, then the gallery drawn on the Mac
```

`apps/today/dev/server.sh up` starts a dev server with the packages and an
invented day, and a debug build opens it without the approval page
([Driving a debug build](apple/README.md#driving-a-debug-build)). A debug
build also draws any fixture scene with no server at all.

## Not built yet

Lock Screen widgets, a widget on the Mac, App Intents (a widget's lines open
the app and tick nothing), Live Activities, and messages the assistant drafts
for the owner to send. A reminder's actions (Taken, Skip, Later) work from a
notification.
