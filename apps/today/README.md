# Mneme

**Deprecated since 2026-12-22.** Mneme goes on outside this repository, from
a copy of this code. Nothing is added here and nothing more is released. An
installed copy keeps working, and the code still builds, until the folder is
removed. The `today` package (`kinds/substrate.reamde.dev/today`) is not part
of this: it is kept and still changes.

One pane for the day, on iPhone, iPad and Mac: what to work on next first
and today under it, with the assistant on every item. It was called
Substrate Today up to 0.142, and its folder, its targets, its bundle id, its
links (`substrate-today://`) and its feed keep that name, so an installed
copy updates in place. It is built on the kit (`apps/kit`) and drawn from records: every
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

The day leads with Next (proposal 111): above it stands only what
interrupts, and Updates, the one part for everything that came in. From top
to bottom, on one column:

1. **The bar**: the date, "Projects", and Settings where the system gives the
   app no menu for it (an iPhone, an iPad).
2. **What cannot wait**: an urgent task that was checked, drawn in full above
   everything else that is to do.
3. **A meeting that is on now or starts within ten minutes**, which ends with
   Join where it has a link, and directly above it **what is owed at that
   meeting**: the things with a reason to be in Next that the meeting's
   dossier ties to it, each as the row Next would hold, with its project, its
   reason and its tick. They stand there whatever outranks
   them in Next. Such a thing is listed once: it is no row of Next while it
   stands there, nor behind Next's line, and it is back in Next when the
   meeting is over. Meetings that share time are lines tied to each other, so
   what is owed at any of them stands above the first of their lines.
4. **Updates**, directly above Next: everything that came in since the owner
   stopped the day before, by project. Its name, with the door to all of it
   at the end of the name's line ("All updates, 12"), and under it at most
   three rows, one a project ([Updates](#updates)).
5. **Next**, under its head: its name, and at the end of the name's line
   the door to every open task, "All tasks, 80", which says how many there
   are. Its first row is "Plan the day" while today's plan is not saved:
   planning is the next thing to do. Then at most seven things to work on,
   each with why it is there and where it starts. Where more things have a
   reason to be in Next than it has rows, one line under the seventh says
   so, "More that needs you, 3", and opens in place to them
   ([Next](#next)).
6. Under Next's rows, only what opens in place: the line that says Next
   holds more, and "Tasks that look done, 3" where a check found some
   finished. Each names what it stands for and then says how many, in
   digits. What is not with the owner now and the suggested tasks are lists
   of their own and no lines of the day: the page of every open task has
   the way to each ([The pages](#the-pages)).
7. **Today**, under its head, the day's last part: nothing stands between
   Next and it. Once today's plan is saved the head has a door, "Plan",
   which is the way back into the plan from then on. Under the head, in
   this order:
   - **what yesterday left**, "Not logged yesterday", while a routine of
     yesterday's is still to answer;
   - "Earlier today, 13 tasks and 4 routines done": what is finished today,
     closed until it is opened, and opening in place. It counts what the
     owner finished and names it; a meeting that merely ended is listed and
     not counted, and nor is a routine that was skipped;
   - "Reading the calendar…", one quiet line, while the day's meetings have
     not been read yet;
   - everything still open, in time order: the rest of today's meetings,
     each its own line, and the routines still to log at the time each is
     due; and among them, where something open was due before now and
     something comes after now, one thin line that says now, with the time
     on it ("13:04");
   - the wrap, "Close the day", as its last line.
8. "Add or ask", fixed at the bottom.

The priorities are no part of the day: they are looked up and not worked
from, and the list of projects has the way to them as its first line
([The pages](#the-pages)).

**A named part is one list under its head.** Its closed lines stand on one
surface, parted by hairlines, whatever each is a line of. In Updates that
is its rows, one a project. In Next it is "Plan the day", the rows, the
line that says Next holds more and the line of what looks done. In Today it
is what yesterday left, "Earlier today", the routines, the meetings and the
close of the day: a routine's line that follows a meeting's shares its
surface. A list is broken only by what is a card of its own: a row, a
project's updates or a meeting opened in place, what is done while it is
shown, what the assistant asks about something a meeting cuts short, and
the line that says now, which stands on the ground between what is before
it and what is after. Above the named parts, where nothing is named, a
task's row and a meeting's line are each a surface.

Those are four parts (what stands above the named parts, 2 and 3; Updates,
4; Next with its lines, 5 and 6; and Today, 7), and a view draws them by
name: one column draws them in this order, and a window with the room gives
Today a column of its own with nothing made again: its first column is then
the same order without Today ([A wide window](#a-wide-window)). The three
that have a name are each under a head that says it and has the part's one
door, wherever the part has a door or holds anything; what is done today is
Today's own line, so it stands wherever Today does. What
leads the day, which a widget says first, follows the same
order: what cannot wait, else a meeting that is on or about to start, else
a routine that is due, else the first thing to act on as it is drawn (the
plan while it is not saved, the first of Next, and what yesterday left only
where nothing stands before it).

What is typed into "Add or ask" goes to the assistant, which adds a task where
the words are one and answers where they ask, and it is answered in place, on
a card over the field: the day stays where it is. The conversation's own
screen (one thread a day, read from its start each time) opens when it is
asked for, from that card or from the button before the field, and never
because something was sent. That button is the conversation's on every device;
nothing before the field says "add", since the field is where a thing is
added. It is one field wherever the owner is: a page that covers the day has
it at its bottom with the words that were typed under the day, and the day
under the page draws none, so one "Add or ask" is on the screen and one is
read by a screen reader. While the assistant cannot be reached, the words can
be kept as a task from the same card. What is said to the assistant is a
conversation it remembers: the day has one a day, and each task, project,
person and meeting has its own, for as long as it lives
([Asking the assistant](docs/seam.md#asking-the-assistant)).

Some things open as [pages](#the-pages); everything else opens in place. An
arrow says what a tap does, the same on the day, on every page and in
Settings: what opens or folds in place ends its line with an arrow down while
closed and up while open, and what stands for a page ends with an arrow
right: a line ("Suggested tasks, 4", a project's "1 suggested, Lena is
waiting") and the door on a part's head ("All updates, 12", "All tasks, 80", "Plan"). A line of a list of things (a task, a
project, a meeting) opens that thing's page and draws no arrow for it: its
end is its own control's, a tick, its fold's arrow or its count. No button
with a word carries a tick before it is pressed.

### Updates

One part for everything that came in since the owner stopped the day before,
under one name. It was two things with two names (a line for what came in
before the first look, which opened in place to a card of every project, and
a line for what came in since, which opened a second card under itself);
"Updates" is what both are called now, on every screen and to a screen
reader.

**A row is one project's updates.** Its first line is the project's tile, in
the box a row's glyph has, and the project's own name, on one line and cut
at its end. That line ends with one small thing and the arrow of what opens
in place: the pill "Yours?" where the updates may be the owner's to take and
that is not answered, else how many are new where more than one is ("4
new"), else nothing. Under the name stands the newest new thing itself, with
its time before its words ("12:40 Ilse Brandt asked who signs the vendor's
data terms."), in two lines at most, and in all of its words at an
accessibility text size, where the one small thing has a line of its own. It
is the thing, and no summary of the project: the closed row shows what the
opened row starts with. What is on no project is one row, "On no project",
with no tile.

**A tap opens the row in place, to that project's new items and nothing
else.** The newest first, the first being the one the closed row showed;
each with its time, all of its words, where it came from ("Slack,
#api-reliability.") and the links to what it was written from. A time is a
clock time, and the first item of an earlier day says the day over it ("Wed
18 Nov"). Then "Got it" (this project's are read: the row leaves the day)
and "Open the project". The opened row is the row's own card, as a task's
row opens: no second panel stands under the line, and nothing is nested in
it.

**An opened row is short: it lists three things at most**, the newest three
of what it holds, so "Got it" and "Open the project" are on the screen when
it opens. Where it holds more, one line under the three says how many came
in before them, in digits as the row's end counts ("9 earlier"), with the
arrow of what opens in place. A tap lists them where the line stood, and
the line is gone: there is no "show less", and closing the row puts it
back, so a row opens short every time. Something marked urgent that waits
is still first, and is one of the three. What the row's end and the door
count does not change: they count all that is new. The page of every
update lists a row the same way, a read one too.

**Where the updates may be the owner's, the row holds one list of two
options, "Take it" and "Not mine".** What asks gives its reason in one of
two ways. Where the reason is one of the project's items, in that item's
own sentence, the options stand directly under that item, wherever it stands
in the list, and no question is said: the item's words are it. "Take it"
makes a task of that item, on the project. An item that is read, or older
than what the row holds, is listed for its options all the same, last and
dimmed; and one that is not among the three a row lists is listed after
them with its options, and not a second time among the earlier ones. Where the reason is a sentence of its own ("Nobody has these in the
sources checked. Are they yours?"), it is about the project: it is said over
the options after the row's items, before "Got it", so it is read after the
things it is about and not under one of them, and "Take it" makes a task of
the thing that leads the row. The closed row is the same in both: the
"Yours?" pill, and the thing that leads.

**Something marked urgent that the assistant holds back** is the first item
of its project's row, with the urgent pill, who marked it, why it can wait
and its options. That row stands first in the part, ends its name's line
with the urgent pill, and is drawn while the thing waits, whether or not
anything on the project is new.

**The day draws three rows at most**, and only projects that hold something
new, or something urgent that waits. In this order: a project with something
urgent that waits; the ones that may be the owner's and are not answered;
then the flagged projects in flag order; then the rest, the newest first.

**The door at the end of the name's line opens the page of every update**
([below](#the-pages)), and counts the new items: "All updates, 12". With
nothing new it says "All updates" and the part is its name and its door
alone, with no row and no line said in their place. With nothing at all
since the owner stopped, and nothing urgent that waits, the part is not
drawn.

**One rule says what is new.** An item is new while it is later than its
project's mark, which "Got it" moves; and what came in before the day's
first look, or at that very moment, only while "Got it, all read" was not
pressed today either, which marks every project as well. Opening a row marks
nothing. While something from before the first look is unread, the ground is
the planning one ([records](docs/records.md)).

### Next

A row of Next is an open task, a suggested one, or an agent session that
waits on the owner. Nothing is in Next without a reason, so it may hold fewer
than seven, and with none it says "Nothing needs you now".

**"Plan the day" leads Next while the plan is not saved.** It is Next's
first row, on the rows' surface, and ends with the arrow of what opens a
page: a tap opens the plan. Under its name it says what there is to plan
("What is for today and how much each matters, two overlaps to choose, one
left from yesterday"). It is none of the seven, costs Next no row, and is
never behind "More that needs you". Where it is all Next holds, Next does
not say that nothing needs the owner. Once the plan is saved the row is
gone from the day, and the way back into the plan is the door on Today's
head, "Plan": the plan's page says when it was saved and how much it was
saved with ("Plan saved at 08:44, thirteen tasks."), and under that what it
still holds for today.

**Next's head says how many tasks there are.** The part's name stands on a
line of its own, on the ground, and the line ends with the part's one door,
a quiet button with the arrow of what opens a page: "All tasks, 80". It
counts what the page of every open task lists and opens that page, so the
seven rows are never read as all there is. The head is drawn wherever Next
has a door or rows: also over "Nothing needs you now", which is said of
what has a reason to be in Next and not of every task that is open. With
no task open and nothing in Next there is no door, and no name is drawn
over nothing.

**Next says when it holds more.** Where more than seven things have a reason
to be in it, the seven are its rows and one line stands directly under them on
the rows' own surface: "More that needs you, 3". A tap opens it in place to
the rest, in Next's own order, each the row Next would hold (its project, its
reason, its tick and its long press), and a second tap closes it. It lists twenty at most and counts what it lists; a task past the
twentieth is still on the page of every open task, and a session, which is in
no other list, is never the one left out. Two things keep a row whatever else
has a reason to be there. A session that asked the owner something always has
one: a suggested task gives way to it, the last of them first, and where none
is among the seven, the last thing with no such claim does. A task the saved
plan picked for today takes a row the same way where the plan picked seven
tasks or fewer: a suggested task's first, and then the last thing's with no
claim. No claim takes a row from another, so beside a session that asked a
plan of seven has six of its tasks in Next and the seventh behind the line. A
longer plan is a list of its own, which its page holds: its tasks take a
suggested task's row and no row of a task the owner took on, so a plan of
thirteen does not put every task someone waits for behind the line. The plan
is counted as it was saved, so Next does not turn over as its tasks are
ticked. What is owed at a meeting that is on or about to start stands above
that meeting, whatever outranks it and whatever claims a row: it is taken out
before Next's rows are counted, so it costs Next none of its seven, and it is
no row of Next and none of what is behind the line.

A task has one row, and it is this one wherever a task is a line of a list:
in Next, on the page of every open task, among the suggested tasks, under
"Tasks that look done", on the page of what is not with the owner, and on a
project's page and a person's. Its first line is its name, cut at two lines
of its own where it is long, and what ends it. A task's row always ends with
its tick, in the column every tick is in, so it can be marked done from
where it stands, and a suggested task's is a task's row; a session's ends
with the arrow of what opens in place, since it has no tick. Under the name
is one paragraph that says where the row is and why it is here: the tile of
the project it is on, small; the project's own name, in ink (never the path
it is inside; for a session what runs it and where, "Claude Code on
studio"); and then the reason it is there, in the quieter ink. It is one
line where it fits, runs to a second where it must and is cut after two, and
is drawn in all of its words at an accessibility text size. A list under a
project's own head (the page of every open task, a project's page) leaves the
project out, and the row's line is its reason alone. A moment is said one
way on every row, card and page: its real date and its clock time, "Wed 18
Nov 18:55", "Wed 18 Nov" where it has no time, and "today 08:05" for one of
today; never a weekday alone with a time, a day named from today, or today's
date beside a time. What a check wrote in its own words has its days written
the same way ("since Thu 19 Nov"). A row always names its project, also
where its reason happens to hold the project's name ("the Lantern standup"
in a reason is a meeting, and no stand-in for the project Lantern); one on
no project shows its reason alone.

The line under a name is a fragment and has no full stop, on every row of
the day, of a page and of a widget: "5 items", "At 07:45", "3 of 5 logged",
"Done at 09:20", "Taken at 07:33", "Due Fri 20 Nov", "19:30 to 20:00". A
line the app puts together of several parts joins them with commas ("Saved
at 08:44, thirteen tasks, one left from yesterday"). Words a record wrote as
one sentence (why a task matters, what a meeting is for) lose their last
stop there, and words written as several sentences stay as they were
written. A sentence that stands by itself in an opened card keeps its stop:
"Sent at 11:43.", "Read at 11:29.", "Done at 09:20.".

A closed row has no button for its first step (the owner, 3 December: under
the task's name the project's name "takes up way too much space"; the
button and the project's name were what cost every row a line, and Answer
and Investigate with Moss only opened the row, which a tap on the row does). The
opened row holds the step, and the row's long press offers it first
([Where a thing starts](#where-a-thing-starts)). And the project's name has
no line of its own: it leads the reason's, so a row is its name and one line
wherever the two fit ("Lantern", then "Due today"), on a phone too. The
words wrap beside the project's tile, a second line starting where the first
line's words do. Where the paragraph needs a second line and the project's
name and the reason each fit a line, the reason is that second line, so no
date is cut in two and no time stands alone; a name or a reason longer than
a line runs on as words do, where two lines hold it all. Where they do not,
a name longer than its line is what is cut, at that line's end, and the
reason keeps the second line: a row never says where it is and not why.
Where a list gives a task's row a button of its own ("Still open" under
"Tasks that look done", "Give it to me" on the page of what is not with the
owner), that button ends the first line under the name. All of the paragraph
stands beside it there where it fits; where it does not, the project's name
does, cut at its end before it would wrap beside the button, and the reason
stands under it with the row's whole width. A tap on the row's words opens
it in place; beside the page column of a wide window the tap selects it
instead ([A wide window](#a-wide-window)).

**An opened row keeps what finishes it.** Its tick ends its title's first
line, as it did closed, and the button that closes the row stands beside it,
at the card's top right. A long press on its title still offers its menu.
The card holds no "Done" of its own: the tick is Done, on the opened row and
at the title of the task's page.

**A suggested task is a task's row.** The assistant's mark stands where a
task's glyph stands and its stripe is hollow, and nothing else says it is
suggested: it carries no pill, and a screen reader is told "Suggested task".
It ends with a tick in the tick's column. The tick answers it "Done"
after the three seconds every tick has, and the same control takes that
back. A tap opens it in place to what was said and its answers, and its long
press offers its first step first, as a task's does.

**Nothing asks to keep a suggestion.** It is a task as it stands: it can be
done, dismissed, put off or changed. Changing what it says makes it the
owner's task, in the same write: its priority, its project, a step of its
own, or "Today" under When. It then no longer fades. Putting it off answers
nothing: it is out of sight until its day, is suggested again then, and its
week with nothing new counts from there. The week is `quietDays` on the
day's preference, 0 for never, and a suggestion that is high or urgent, that
its check says still stands or could not judge, or that faded once before does
not fade. The page counts down the last days of one that does, and says
nothing of the others. Meanwhile the page of every open
task lists it, and says when it comes back.

**A long press on a task's row** opens the system's menu, which a right click
opens on a Mac and a screen reader offers as the row's actions:

| On               | The menu, in its order                   |
| ---------------- | ---------------------------------------- |
| An open task     | Done, Won't do                           |
| A suggested task | Done, Won't do, Bad suggestion, Not mine |

A row of Next offers its first step before these, in the step's own words:
"Answer Lena", "Investigate with Moss", "Open in Slack". It does what the step
does ([Where a thing starts](#where-a-thing-starts)). A session's row, which
is no task, offers its step alone: "Open the session".

What is done with a suggested task has one set of names, the owner's own,
wherever it is offered or said: Done, Won't do, Bad suggestion, Not mine. The
menu has them, the opened row's list has them (in its order: Done, Won't do,
Not mine, Bad suggestion), the suggested tasks' page says what the assistant
would do and what the owner chose in them ("Moss: won't do", "Your answer:
Won't do"), a suggested task's tick is named "Done", and the plan and the
close of the day offer "Won't do" for a task that will not be done. The
suggested tasks' page, where many are answered in one go, has one more:
"Keep as a task", which says that a suggestion was right.

"Done" is the tick. "Won't do" drops an open task as the plan's "Won't do"
does, and dismisses a suggested one. "Bad suggestion" dismisses it and keeps
the owner's correction, so the assistant suggests better; nothing is sent to
the assistant. "Not mine" dismisses it and says it was never the owner's to do.
Every one that closes the row waits as a tick does: for three seconds the
tick's place is the countdown and the way back, for two more the row is
drawn crossed out where it stands, and then it is written. While it waits
the row's own line says which choice it was ("Won't do", "Bad suggestion",
"Not mine"), so a row closed from its menu is not read as one ticked done.
Nothing asks to be confirmed. The same menu, without a first step, is on a
task's row on every other list that draws one: a project's page and a
person's, the page of every open task, the suggested tasks' page, what looks
done and what is not with the owner
([what each writes](docs/records.md#a-tasks-row-what-its-tick-and-its-menu-write)).

A screen reader goes through a row as the row, then the button its list
gave it where it has one ("Still open", "Give it to me"), then its tick: one
group, in that order, on every list. The row's first step is among the
row's actions, with the rest of its menu.

| Rule | Why it is there                                         | The row says                                                 |
| ---- | ------------------------------------------------------- | ------------------------------------------------------------ |
| 1    | Due today, or was due                                   | "Due today", "Due today at 12:00", "Was due Mon 30 Nov"      |
| 2    | Someone is waiting, by an advice that was checked       | "Lena asked Tue 1 Dec 18:55", "Lena is waiting since Tue 1 Dec" |
| 3    | Owed at a meeting today, by its dossier                 | "For your 15:00 with Tomas"                                  |
| 4    | A session asked something, or ended with nobody looking | "Asked you something Tue 1 Dec 12:29", "Finished today 09:08" |
| 5    | Picked in today's plan, added today, or moved to today  | "On today's plan", "You added it at 09:12", "Moved to today" |
| 6    | The owner flagged it High                               | nothing: its stripe says it                                  |
| 7    | Put off twice or more                                   | "Put off twice"                                              |
| 8    | Someone the owner waits on has been quiet three days    | "No answer from Andrei since Mon 30 Nov"                     |

Rule 2 says who asked and when where the task's advice has both (the name
and the time code wrote from the message the task was made from), and else
the check's own words in one frame: "Marcus is waiting since Thu 22 Oct",
never a name and a date alone, which could be read as either of the two
waiting on the other. The owner waiting on someone is said the other way
round, and the same everywhere: "Waiting on Andrei since Wed 18 Nov". A
person is named one way on every row, by the name a sentence gives them
("Marcus", never "Marcus Bell" on one row and "Marcus" on the next). Who
asked is read once for every line that says it: a
suggestion's row ("Lena, Tue 1 Dec 18:55"), this reason, and who waits on a
project ("Lena is waiting: …"). A task the owner was waiting on someone for
stands under rule 2 again once anything is said in its thread, and its reason
says so: "Andrei wrote Thu 19 Nov", or "Something new was said Thu 19 Nov"
where the app cannot tell who.

An open task's advice is read only where it was checked as an open task: it
says so (`checkedAs: open`), or, written by a package that does not say, it
carries no answer, which only a suggestion's does. What a check left while the
task was still a suggestion says nothing of the task the owner took on.

A task added today says so: one typed into the field, and one made today and
put on today as it was made, whoever wrote its record for the owner (the
assistant, asked to add it), reads "You added it at 20:54". "Moved to today"
is said only of a task that was made on an earlier day, and the close of the
day does not say "It was not done today" of something added that day.

A flag is not a reason. A row that is in Next only for the owner's High flag
is its name and its project, with no line of why: the stripe says it, to a
screen reader too ("High flag"). One that is flagged and has another reason
(it is due, someone waits, it was put off) says that reason.

The order is fresh and priority-flagged items first (older tasks over seven days
without a priority flag are demoted behind them), then the owner's High flag
first, then the rule, then within a rule a flagged project's task first, Medium
before Low before none, and the most recent. His flags are his words and a rule
is the assistant's reading, so the flag wins. Where someone is waiting (rule 2)
the order inside the rule is theirs and no flag's: the tasks the owner took on
before the suggested ones, and of fresh ones whoever has waited longest first
(demoted stale ones sort most recent first). A task someone waits for that is
due within a day says both, the day first: "Due Fri 20 Nov, Tomas is waiting". A
thing is listed once, under its first rule. Suggestions take at most three rows
and only by rule 1 (checked `.due` suggestions, ranked after open due tasks) or
rule 2: the three that lead.

A step and its task are one thing in Next. A step has a reason of its own
only by rule 1 or 5; otherwise it is reached through its task. Where its task
has a reason too there is one row, the task's, with the stronger of the two
reasons, and a step's reason is said of the step by its name: "Review
lockdown PR 1 is due today". The page of every open task says the same of
that task. Where only the step has a reason its row says its task after its
project, in the row's paragraph: "Security hardening, in Triage the Vigil
findings", and then the reason. What cannot wait is above the day and not in
Next, and neither is a task that looks done, one hidden until later, or one
that is not with the owner now.

### Where a thing starts

A thing of Next has one first step, or none. A closed row draws no button
for it: a tap on the row opens it, where the step is taken, and the row's
long press offers the step as its first entry, in the step's own words. A
meeting's Join is no row's step, and stays the button its line ends with.

| Step                | When                                                                                                                 | Where it is taken                                              | Its entry of the row's menu |
| ------------------- | -------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------- | --------------------------- |
| **Answer**          | The task was made from a chat message whose provider can post and read a thread now, and the check judged no other   | In the opened row: the reply, its field and Send               | "Answer Lena", which opens the row |
| **Investigate with Moss** | The check judged that something must be looked up first                                                              | In the opened row: the brief, and "Investigate with Moss"            | "Investigate with Moss", which opens the row |
| **Open**            | Anything else with a place: a pull request, a document, a mail, a session                                            | At its place: the opened row has the links there, and a session's its "Open the session" | "Open in Slack", "Open the session": opens the place, and remembers the owner went |
| **Join**            | A meeting that is on, or starts within ten minutes, with a link                                                      | The button its line ends with opens the link                   | none: a meeting has no menu |
| none                | Nothing above                                                                                                        | The row opens to the task                                      | none                        |

Beside the page column of a wide window, the entries of Answer and Start a
session select the row and bring the reply's field or the brief into view on
its page; Open and Join leave the app as they do everywhere. Chosen on a row
that stands open already, they bring the reply or the brief into view there.

**The reply** is drawn in the opened row and on the task's page, in the order
the owner acts: the ask as a quotation, with who said it and when and the way
to where it was said; what was said in that thread since, read from its
provider as the row opens (a person by their whole name once and by their
first name after; and where the ask has no thread of its own, so that what
was read is the whole conversation since, what was said up to the owner's
own first reply, with the rest behind one line that opens in place, "26 more
in this conversation"); the one question, and up to three passages the
assistant found, word for word, each with its source; one field, with the
app's own dictation; where the words go, said once ("To Lena, direct
message"); and Send, which is never ready over an empty field. What goes is
exactly what the owner has finished: what they typed, and what they dictated
once the microphone's own tick ended the listening. While the microphone
listens the field shows what is being heard after what was typed, and Send
and "Copy and open" are not ready, drawn as over an empty field. A send that
starts ends any listening for its reply, and nothing heard after it is added.
The ask is said once on an opened task: where it is
drawn as a quotation with who said it and when, a description that says
only that ask (the quotation's words, or the sentence the task was made
with around them, "Lena asked you on Tuesday: “…”") is not drawn beside
it, and one that says more stays; where no check quoted the ask, the
description stays and who and when are not said under it again. The line
over a quotation names a person only where a record says that person said
it: who the task's advice says asked ("Lena, Wed 18 Nov 18:55"), else who
wrote the message quoted, where its record names a person who is not the
owner (a bot's post names nobody). The owner's own words say so, "You said
Wed 18 Nov 21:37", and never stand under another person's name. Where no
record says who, the line is the time alone. It is never the first person
the task names: a task about Kenji is not Kenji's words. The label of a
brief's quotation follows the same rule, and where a reply goes names who it
is to by the same records: who the advice says asked, else who wrote the
message it goes under ("To Lena, direct message"), and nobody where that is
the owner or no record says ("In the direct message"); an opened
row's head does not say a reason its card says; who waits is said once on
an opened suggested task; and a passage the thread already shows under
"Since then" is not listed again as something the assistant found. The
assistant's question is new, and stays. While the field has the keyboard, the field, a notice
that a send was taken back, where the words go and Send stay in view above
it, as the field grows by a line too: the page scrolls to keep them, there
is one Send, and pressing it puts the keyboard away. Send becomes a ten
second countdown on the same button, which a tap stops, drawn as the three
second countdown of a finish is and
saying the seconds left in words, so it is never read as sent. Then the row
says "Sending…", and on a reply that went, "Sent at 11:43." with the way to
the message, and the task is finished. A send that was taken back says why
in place and keeps the words. A reply that may have gone has no field and no
second Send: it says so, opens the thread (which the app remembers), reads
the thread again, and where no look can tell, asks the owner whether it went
once they have opened the thread from that row. Where no function can send
it, the button is "Copy and open". Under the field are the answers that are
no reply, one list with nothing chosen and its own Save: Not now, Not mine,
Wrong and why (a task the owner took on is no suggestion, so its list has no
"Bad suggestion"). [The order of a send](docs/records.md#the-order-of-a-send)
has what is written and when.

**A send follows the owner inside the app.** The ten seconds are the reply's
and not its card's: they run on while the owner closes the row, opens a page,
selects another row, or opens the conversation or Settings. So wherever no
card on the screen shows that send, it has one line at the bottom of the
window, over the day's field as the assistant's answer arrives over it: where
the reply goes and the same countdown with its Stop while it counts;
"Sending…" and where it goes once the ten seconds are over; and for a send
that did not go, why, where it was to go, "Open the reply" (the task's page
with the reply brought into view) and "Close". A reply that went needs no
line. There is never a second Stop for one send on one screen: the line is
drawn only while no card shows the send, and a card shows it only while that
part of it is inside what its scroll view shows, nothing covers it, and its
place is what the screen draws now: its page the one that stands there, its
row open. So the moment another row is selected, a page is opened or left, or
the row is closed, the send has its line, and it does not wait for the card's
view to have gone. Why a send did not go is said until the owner has had it
once, on the reply's card on the screen or by "Close". A page that covers the
day on one column has the line at its own bottom, over its field or its Save.
The two sheets (the conversation and Settings) each have every line in a bar
at their bottom, since no card under a sheet is seen, and the window under a
sheet draws none. Two sends at once are two lines on one surface, in the order
they began. Leaving the app still takes back a send that is not yet with its
provider: on the way back the reply's card says "You left the app. Not sent."
where it is on the screen, and the line says it, with the way to the reply,
where it is not. It says no more than that, since the send is taken back as
the app leaves and not when the ten seconds end. A screen reader is told what a
send did as it happens: that the ten seconds began and that Stop takes it
back, that it was taken back or did not go and why, and that it went or may
have gone. Stop, a first step, a suggested task's tick and the entries of a
row's menu say whose they are to it ("Stop sending your reply to Lena",
"Answer Lena: Tell Lena which build goes to the pilot"), and the words drawn
stay as short as they are.

**The brief** for an agent session is made by the app from records, and no
model writes it. Its first sentence says what is below and never more than
the records do: "Someone asked me the thing quoted below." where a record
names who asked, "I said the thing quoted below." where the words are the
owner's own, and "Look into the task below" for anything else; each goes on
"and tell me what you find", and one fixed sentence follows that says to
change nothing. Then what the task was made from as a quotation, under whose
words they are, when and where (the line a check quoted; else the task's own
words, said to be the task's); the links to its source and its record; the
task's name; then what the owner adds to every brief. A quotation holds the
words that were said and none of the marks of where they were written, in
the brief as it is drawn, copied and handed over, and on every card: no
bold marks, a record link as the name it was written under ("Ilse Brandt"),
and a chat's id for a person as the name written with it, else
"@someone".
The opened row shows the brief before anything is started, as the card's own
content and in no box of its own: its opening sentences as words, what the
task was made from as the app's quotation under the line that says whose
words they are, its links as the buttons every link is, and what the owner
adds to every brief under its label. The task's name, which the card's title
says, is not said again there. What is handed over is the text, unchanged:
"Investigate with Moss" sends it to the assistant with the task as context.
"Copy the brief" puts the same text on the clipboard. Substrate controls which
tools Moss can use and which calls need the owner's approval. It is the first step where the check judged so, and stands behind one
line, "Brief for a session", on every other task that has a place.

**Coming back.** "Open in Slack", from the row's menu, opens the place and
keeps a return point for the task. Back in the app that row stands opened, with "You opened this at 11:42"
and its tick. Beside the page column it is selected, and its page says so.

**Not with you now** is one line at the head of the page of every open
task, "Not with you now, 2", and the page behind it with two groups. A task is *waiting on someone* by the owner's own word and never by a
reading: its opened row and its page offer "Waiting on…", one list of the
people of its thread and who asked, never the owner. The line says who it
stands at, as every line that opens a list of choices does, also where that
is nobody yet ("Nobody"). Where the check read the
thread as waiting on someone, that person is first, with the Suggested mark
and the line the reading rests on; nobody is chosen for the owner. A tap
writes his word at once and the task leaves Next; its row then says "Waiting
on Dana since Thu 3 Dec" and offers "Give it to me", which takes it back at
once. It comes back by itself when anything is said in its thread after his
word, and after three quiet days (rule 8). A task is *in a session* while an
agent session that names its place runs; a session that asks something or
ends unseen is a row of Next (rule 4) whose button opens it, and one the
owner put away at its host is shown nowhere. A session that runs says what
its record holds and no more: "Running, last active Wed 2 Dec 22:01", and
"Quiet since Wed 2 Dec 22:01" once that is more than thirty minutes old,
under its own name, with what runs it and where said once ("Claude Code on
studio"). On the page each is a row on Next's grid: a task the owner waits
on someone for is a task's row, with its project and "Give it to me" at that
line's end, who has it, who waits on the owner for it, and its tick; a
session's has what runs it where a task's project stands, with Open at that
line's end. The page of every open task says who has a task on its row.

**Looks done.** Under Next, "Tasks that look done, 3" opens in place to the open tasks
whose check found them finished, each a task's row: its name, its project
with "Still open" at that line's end, why it looks done, and its tick. A tap
on a row's words opens it in place to all of its name and of why, the line
the check quotes, and what the check rests on, with the way to that record's
page at its source as well as to the record. The empty tick finishes it,
after the countdown every tick has; "Still open" says it is not done, and it
is then not offered as done again until a later check finds it so. Nothing is ticked
for the owner. A task that is not with the owner now is not offered here as
well: it is said once, where it is held, and is offered as done when it is
back.

**The close** says how many tasks were done in one line, "13 tasks done
today", the count "Earlier today" has: they are that list's rows, and are not
written out a second time. No line lowers the first letter of a name to fit
it into a sentence: a task's name, a routine's and Moss's are written as they
are ("From yesterday: Verify the vendor claims, moved to today.", "Set by
Moss"). It says what went out from here: "Sent from Today in your name,
2", each with its words, where it went, "You pressed Send at 11:43", how it stands,
and the way to the message.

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

- **Tasks stand in Next, never between meetings.** Today holds meetings,
  routines and the wrap. A task is in Next when a rule names it, and on the
  page of every open task whether one does or not.
- **Meetings that overlap are one choice.** Two that share time, or a chain of
  more where each overlaps the next, are lines tied to each other with one
  list of options: every way through them, and for two where one starts
  after the other, both. The ones not gone to are struck through.
- **A line says now.** A routine that was due in the morning and is not
  logged stands in Today at its time, before the meetings: one thin line
  with the time stands under it, between what was due before now and is
  still open and the first thing after now, and so says why it stands
  there. It is drawn only where there is one of each: nothing open before
  now, or nothing after it but the close of the day, and there is no
  line. A routine is before now from the minute after the one it is due
  in. A meeting that is on stands above Next and is never before the
  line. It is one line of the day: as the minute changes its time counts
  on where it stands, and as a routine's time passes it moves below that
  routine. A screen reader hears "Now, 13:04". A widget says nothing of
  it.
- **A cold open says so.** Until the first read of the records is in, a
  routine is a line that says "Reading…" and offers nothing to tick, and Next
  says the same: nothing is drawn as open that is not known to be.
- **A reminder asks for the permission.** The app asks to send notifications
  when there is a reminder to plan, not when something is ticked.
- **Tasks and suggested tasks, nothing else.** A suggested task is a task in
  `proposed`. The day draws one only where a check confirmed it is due or someone
  is waiting for it, as a row of Next, three at most. The ones that wait for an
  answer are listed with the open tasks on their page, and every one is answered
  on the suggested tasks' page ([below](#the-pages)).
- **Nothing is joined to a meeting.** A meeting's line is its purpose or
  nothing, and its card holds what its dossier holds: the records that bear
  on it, each with the line that proves it and why, what to raise, what the
  invitation links, and the one task open between the owner and the one
  other person. "Not related" on a link is the owner's correction, and the
  link leaves. A meeting with no dossier is its time, its people and its
  join link.
- **What yesterday left is part of the plan.** A task that was due and is
  still open is the first section of the plan page, by name, with its own
  list and nothing chosen for the owner. Saved, the plan is opened again
  from the door on Today's head.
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
  option starts selected and nothing takes effect until Save; a suggested
  task's answers are selected only by the owner, on its own page and on the
  page where one Save answers many, which says the assistant's on the row;
  where a tap takes effect at once its option only carries the pill. A flag or a project it suggests on
  something that exists is a patch request, accepted by choosing it.
- **A choice hides nothing.** An answered thing stays where it was with its
  choice filled and when it was chosen, and another tap moves the choice.
- **A flag is High, Medium or Low.** Urgent is above them and is never
  written by the app: it is taken off by "Not urgent" or by choosing a flag.
  An urgent mark the assistant checked interrupts; one it holds back waits in
  Updates, in its project's row; one nobody checked waits two minutes, then
  interrupts.
- **Routines are one row a group a day.** The occurrences of one local day
  whose series share a group are one row and one tap, in slot order; one
  reminder a day at the first slot, whose words name no medicine.
- **One column of times.** A routine's line of Today has when it is due
  before its name, where a meeting's line has its start: glyph, time, name,
  one grid down the day's list ("07:30", then "Morning medication"). What it
  holds stays under it ("5 items", "3 of 5 logged", a dose), and its tick
  ends its name's line at every text size; at an accessibility text size the
  time stands over the name, as a meeting's does. Opened, the row is as it
  was, and one thing alone says when it is due under its name ("At 07:45"),
  as its line in a widget does. What is done today says when it was done,
  and has no time before its name. The line that says now has its time in
  the same column, and a line with no time ("Earlier today", "Close the
  day") starts its words where the times start: one leading edge of words
  down Today's list. A routine's line of two and a meeting's stand alike:
  the first line as far under the line's top, and what is under it as far
  under that.
- **No durations.** Only real times: when something starts, how long until it.
- **A step goes with its task.** A task's steps stand under it in its card
  and on its page, "2 of 5 steps", and fold away; the device keeps the fold.
  A step that is due or was put on today is in Next as itself and says its
  task after its project; where its task is in Next too, the two are one
  row, the task's. Ticking a task closes its open steps with it, under its one way
  back; opening it again opens none. A step is added on its task's page, in
  its task's list, and moving a task moves its steps
  ([records](docs/records.md#projects-inside-projects-and-a-tasks-steps-parent)).
- **A tick ends its line, in one column.** On every list of tasks (the day,
  the page of every open task, a project's page, a person's, a task's steps)
  the tick stands at the trailing edge, at the middle of the first line of
  its task's words, and a step's tick stands in the column of its task's:
  under an opened row of the day, in the column of the rows around it.
- **A line says where it came from and opens it.** An item of a project's
  updates and a line of a project's timeline are written from a record (a
  message, a mail, an issue, an invitation). Under its words are
  the links out: its page at the source ("Slack", "Gmail") once that is
  read, and the record itself. A link is named for where it goes wherever
  one is drawn ("Slack", "Gmail", "Linear", "GitHub", "Record"), also under
  a passage the assistant quoted and on a reply that went; "Open" is the
  word of a row's first step alone. It says its source in words, the channel
  included: "Slack, #api-reliability".

### The pages

When the repository has Mneme prep 69 or later, open a task or suggestion
and choose **Attach evidence**. On a Mac, select one window in the system
picker or choose an image file. On an iPhone or iPad, choose a photo or file.
Check the preview for sensitive material before choosing **Attach image**.
The signed-in repository receives a PNG of up to 12 MB. Imported images show
when they were attached. Window captures show the device capture time.

**View images** opens the attached images, including ones from earlier task
versions. Attaching an image does not complete the task or submit it to
another service. If the task changed while the image was uploading, reopen
the task to check the result before retrying.

The priorities, the list of projects, a project, a person, a meeting, a
task, the plan, the suggested tasks, every open task and every update are
pages. A page is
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

  | Page            | Its filter                                                                        | Its field                       |
  | --------------- | --------------------------------------------------------------------------------- | ------------------------------- |
  | All open tasks  | All, Someone is waiting, Suggested, Flagged projects, No project, Closed projects | a task's name, or its project's |
  | Projects        | Needs you, With open tasks, Flagged, All, Closed with open work                   | a project's name, with its path |
  | A project       | Open, Done, All, where one of its tasks is done                                   | none                            |
  | Suggested tasks | All projects, or one, for one visit of the page                                   | none                            |

- **The priorities are one line of the list of projects.** The day draws
  no card of them. The list of projects, which the bar's "Projects" opens
  and which stands in the page column of a wide window while no page is
  open, has one line over its field: "Priorities, 4", what they are and
  then how many projects are flagged ("Priorities" alone where none is). It
  opens the page where they are set. Where the assistant suggests a change
  of flag (another flag for a flagged project, or a flag for one that has
  none) the line is led by the assistant's mark, and nothing changes until
  the owner chooses on that page.
- **Every update is one tap away.** "All updates, 12", the door on the head
  of Updates in the day, opens everything that came in since
  the owner stopped: "Since Tue 1 Dec 18:40.", and a source that has not
  synced, at the top; then one row a project, the day's own rows, in three
  groups, "Yours to decide", "On your priorities" and "The rest", each with
  what holds something new first. A row opens in place as it does in the
  day. One with nothing new is drawn quiet, and opens to all that came in
  on it, dimmed, the newest first. Under the groups the flagged projects
  that had nothing are said once ("Three had nothing: Hiring, Tally and
  Home."), and "Got it, all read" reads all of it; once it is read the page
  says when ("Read at 08:27.").
- **Every open task is one tap away.** The door on Next's head, "All tasks,
  80", opens their page (`substrate-today://tasks`), "All open tasks", which
  lists every open task grouped by project: the
  flagged projects first, then the others by name, then what is on no
  project, then a closed project that still holds one. A row is a task's
  row as Next has it: the task's mark, its name in a row's own type, its
  tick, and why or when (Next's reason where a rule names it, else the day
  it is due or comes back). Its project is its group's head, which opens the
  project.
- **That page has the way to two more lists.** Its first lines, over its
  field, each stand for a page of their own and open it, with the arrow
  right: "Not with you now, 2" (what the owner waits on someone for, and
  what a session has) and "Suggested tasks, 4". The second counts the
  suggested tasks to answer: what the assistant would drop is not counted,
  and where nothing else waits the line says so, "Moss would drop 3
  suggestions". Each is there only when it has something, in that order;
  with neither the page starts with its field. They stood under Next in
  the day, which draws neither now. The door on Next's head is there while
  the page holds a task or either line, so neither list is out of reach on
  a day with no open task: it then says "All tasks", with no count.
- **The suggested tasks that wait are on that page too.** Each stands after
  its project's open tasks, as a task's row with the assistant's mark, its
  tick and the same long press, and its line says who asked or who waits.
  The page's count and the door on Next's head count them ("All tasks, 86"),
  and "Suggested" narrows the page to them. What the assistant would drop is
  not there: it stays on the suggested tasks' page. A suggestion that was put
  off is there until it is back, and is not counted as suggested meanwhile.
- **The suggested tasks are one row each.** A row is a suggested task's row
  as Next has it: the assistant's mark, the suggestion's name, its project
  while the page lists every project, who asked and when ("Lena, Tue 17 Nov
  18:55", from its advice where that says, else when it was heard or
  suggested), its tick, which answers it "Done" after the wait every tick
  has, and its menu behind a long press. Under them it says what the
  assistant would do, in words: "Moss: keep as a task", "Moss: done",
  "Moss: won't do", "Moss is not sure", and nothing where it was not
  checked. A row opens in place, with its tick kept, to what was said, what the advice rests on, the links, the five
  answers and the field under "Bad suggestion", and says who asked once. An
  answer has a line under its name only where the line says more than the
  name: "Keep as a task" says the day it is for and its flag where it has
  them, and "Bad suggestion" says nothing, since its field says what to
  write.
- **They are answered in five groups, under one Save.** Someone is waiting,
  Moss would make a task, Moss is not sure, Not checked yet, Moss would
  drop: in that order, each with how many it holds, and none drawn that
  holds nothing. Nothing is selected until the owner chooses, and choosing
  the same answer again takes it back. A group's "Take Moss's answer for all
  8" ("for both" of two) selects that answer on every row of the group that
  has none, and writes nothing. The page says how it is answered once, under
  its name: "Choose an answer on any row. Nothing is written until you
  save." One Save is fixed at the bottom of the page: once an answer is
  chosen it says what it will do and how many answers it writes, both in
  digits ("2 are kept as tasks and 1 is closed as not done." over "Save 3
  answers"), and writes exactly the chosen ones the page lists; with none
  chosen it is its button alone, and a page with nothing to answer has no
  bar. A project's page opens the same page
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
- **Bad suggestion.** Every suggestion can be answered in the owner's own
  words: what is wrong, or what to do instead. Typed, they are kept as a
  record, so the assistant suggests better, and sent to the assistant with
  the task; that suggestion is then with the assistant and is not asked
  again. With nothing typed the answer is what the row's menu writes under
  the same name: the suggestion is dismissed, and the fixed words are kept.
  While the field has the keyboard, what is typed, the line under it and the
  Save that keeps it stay in view above it, as a reply's field does.
- **Not mine.** A suggestion that was never the owner's to do is dismissed
  with that said: the same record, with the reason and no words to type.
- **Heard means said.** A suggestion says "Heard" only with the time its
  words were said; one whose record does not say is "Suggested", with the
  time it was written. It is gone after a week with nothing new said
  about it, unless it is one that does not fade.
- **A project stands once, in its place.** A project inside another is under
  it in the list of projects, which is a tree, as one compact row, and on
  its page behind one line, "2 projects inside"; where it stands alone on a
  page (the suggested tasks' filter, every open task, choosing a task's
  project, over its own page's name) it is named with its path, written one
  way everywhere, "Home › Kitchen renovation". The priorities' page gives
  its own name the row's width and says where it is under it, in small type
  ("In Home"); "Remove" is used rarely and is not on every row there: it is
  behind the row's long press, and under the flag's options while they are
  open. On a row of the day it is its own name alone. A parent that is
  gone reads as none, and a cycle is broken at its lowest id, so nothing is
  drawn twice or lost.
- **A project's row says what is open on it.** In the list of projects every
  row says how many tasks are open and how many people wait ("9 open, 1
  waiting") and, on one line, its most pressing open thing where it has one.
  A project inside another says it at the trailing edge of its name's first
  line, however long the name: the counts are read down one edge.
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
  yet", and its page says when it is due as a date, once, in the words a
  row of Next says it in ("Due Wed 25 Nov", "Due today at 12:00"), as its
  line on its project's page does. The plan and the close name a later day
  the same way, never without its date: "Tomorrow, Fri 20 Nov", "Next week,
  Mon 23 Nov". The plan's bar says whether a message goes only where the
  plan holds one that could.
- **The assistant is one line on a page.** On a task, a project, a person
  and a meeting, "Ask Moss about this task" is one line that opens the
  thing's conversation; a page holds no box to type in.

### A wide window

A window with the room draws more beside the day, and Settings chooses what,
under "Columns". The choice is the device's own, and it applies where the
window is wide enough for two columns: from 660 points, with three from 1,100.
A narrower window draws the day alone whichever is chosen, and a row opens in
place there.

| Arrangement                                                        | Two columns                   | Three columns                                                                                     |
| ------------------------------------------------------------------ | ----------------------------- | ------------------------------------------------------------------------------------------------- |
| **Next, a page, Today**, which a device that never chose draws     | The day, and the page column  | What stands above, Updates and Next; the page column; Today                                       |
| **The day, a page, the conversation**                              | The day, and the conversation | The day; a page or the projects; the conversation                                                 |

Where the day leads with Next:

- **A tap on a task's row of Next selects it.** Its page stands in the page
  column and the row is drawn as selected, a quiet fill and an outline round
  it, with nothing opened in place. A row behind "More that needs you" is
  selected the same way once its line is open. The
  page holds everything the opened row holds on a phone: the reply with its
  field and Send, the brief, "Waiting on…", "You opened this at 11:42", and
  the task's tick, at the end of its title. A reply does from there all it does from the row: it is typed and
  sent, its ten seconds count and are stopped, a send that was taken back
  says why, and "Open the thread" and "Copy and open" open their place.
- **The row's own controls act where they are.** Its tick ticks and its long
  press opens its menu. From that menu, Open leaves the app for its place,
  and Answer and Investigate with Moss select the row and bring the reply's field
  or the brief into view on its page. A meeting's Join opens its link. None
  selects by accident, and no two targets meet.
- **A session's row has no page**, so it opens in place, in columns too.
- **A row of updates opens in place in every column.** It has no page of its
  own, so a tap selects nothing. The page of every update, behind the
  part's door, stands where every page does.
- **With nothing selected** the page column holds the page of the first row
  of Next that has one, and the list of projects where none has. While
  today's plan is not saved that row is "Plan the day", so the plan stands
  there to be made. What is
  owed at a meeting about to start stands above that meeting and is a row
  like Next's: a tap selects it, and it is the first of them while it is
  there.
- **A page that is opened stands in the page column**, with the way back to
  what stood there: the page of every open task, the suggested tasks, a
  project, what is not with the owner, and every other page.
- **Today is the last of three columns**, whole: its head with the door to
  the plan, what yesterday left, "Earlier today" and the timeline. In one
  column and in two the day is whole, and Today is its last part.
- **The first of three columns is the day's order without Today**: what
  stands above the named parts, Updates, then Next and its lines.
- **The conversation is no column.** It opens as a card over the last column
  when it is asked for, and Done gives the column back. "Add or ask" stands
  under the first column, and steps aside while the card is open: the
  conversation's own field is then the one field to the assistant.
- **Leaving the front takes back a send that is counting**, whichever column
  its field is in.

Under the bar's row every column begins at one height, in both
arrangements, whatever begins it: a card, or a named part's head with its
first line one head lower. So the head that leads the first column
(Updates', or Next's where nothing came in) and Today's head in the last
stand on one line, and so do their first lines; a page's card begins on the
heads' line. A page beside the day has no bar of its own there: its way
back and its one control (a project's flag) stand in the bar's row, on the
line the day's date is on
([the seam](docs/seam.md#next-a-page-today)). In the other arrangement
the day is as one column draws it, a row opens in place, and the conversation
has a column of its own
([the seam](docs/seam.md#the-conversation-in-a-column-of-its-own)); the row
whose page was opened beside the day is drawn as selected there too. Settings
is a sheet on an iPhone and an iPad and a window on a Mac, in either. The
sheet, and the conversation's where it is one, is light or dark as the day
under it is: dark over the closing ground whatever the system's mode.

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
| Tasks | `today.tasks` | the tasks of Next in the order the day draws them (what is owed at a meeting about to start first, as it stands above that meeting), at most seven, each with its flag as a stripe, and at the end of its row why it is there or its project. Under them, "2 of 6 tasks done", which counts every task of today and not those rows alone |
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
- **How the day stands is said of today's tasks.** "3 tasks and 2 meetings left" and
  "2 of 6 tasks done" count what is on today (what the plan picked, what is due, what
  was typed or moved to today, what cannot wait), however many of them Next draws. A
  suggested task is counted on neither side until it is made a task. A widget lists
  no task it does not count: where Next shows more tasks than today has (before the
  plan is saved, flagged ones that are not due today), the ones it shows are counted.
  Where tasks are left and Next draws none of them, the Tasks widget has no row and
  does not say that none is left: "2 tasks are left today. None is in Next."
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
standing, the server and repository with Sign Out, what is this device's
alone, what the device keeps, then the app's own part, then speech, and the
app. What waits to be sent is said as what it is, "3 changes". The app's
own part is **How Moss behaves** (the assistant's standing instructions
behind one line, "Moss's instructions, 14", which opens in place to each of
them with all of its words, its switch and Edit, written as guarded
patches) and **Preparing the day** (whether and
when the assistant prepares, how long an urgent mark nobody checked
waits, and the owner's instructions under "Added to every brief"), from the one `today/preference`. What is this
device's alone is a Mac's text size and **Columns**, what a wide window
draws beside the day ([A wide window](#a-wide-window)). Each is one section
of the form whose options are its own rows, with the round mark of a choice
of one, kept on the device and in no record; both of Columns' options say
what choosing them means. Columns is drawn only where the window can have
two columns, held as it is or turned on its side: an iPad, an iPhone Duo
while it is open, a Mac. A phone that never has two draws no such section.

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
