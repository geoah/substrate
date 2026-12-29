# The seam between the core and the views

`TodayCore` makes one value, `TodayPresentation`, and takes one enum, `TodayCommand`. A view draws the first
and sends the second, and decides nothing: every word it shows is already in the presentation, in sentence
case and written to "you". The types are in `TodayKit/Sources/TodayCore/Presentation/` and compile on their
own against the kit.

## What a view keeps to itself

- **Navigation.** A path of `TodayRoute` (`priorities`, `projects`, `project(id)`, `person(id)`,
  `meeting(id)`, `task(id)`, `plan`, `suggested`, `openTasks`, `notWithYou`, `updates`). `TodayPresentation.page(_:)` answers a route with its
  `PagePresentation` each time the view draws; it is cheap and pure. One level: a page opened from a page
  takes its place. The view says which page is on the screen (`opened(route)`), and nothing else of its
  path.
- **Which row of Next is selected.** Where a window draws the page of a thing of Next beside the day
  ([below](#next-a-page-today)), a tap on a row of Next selects it and opens nothing in place:
  `PaneViewState.selected`, by the row's place in the day (`row:task:<id>`). It is kept while the window
  changes its columns and its arrangement, and where a row opens in place it is neither drawn nor forgotten.
  A first step taken from such a row's menu asks its page for the part the step is taken in
  (`PaneViewState.sought`, a `StartPart`: the reply or the brief, by the task's id), until the page has
  brought that part into view.
- **What is open.** Which row, door, flag list, group or folded block is open is view state: the group of
  what the assistant would drop (the `SuggestedPage.Group` that is `closed`, by its `id`) and a meeting's
  line of what only names someone in it (`held:<scope>`) among them, both closed until they are opened. So
  are a row of updates (`update:<project>` in the day, `updates:row:<project>` on the page of every update,
  so a row opened in the day is not opened on the page beside it) and whether its earlier items are listed
  (the row's id and `:earlier`, which closing the row forgets), the line of what looks done
  (`line:<DayLine.id>`) and each of its rows (`looksdone:<task>`),
  what a direct message's "Since then" folds away (`since:<task>`), a
  suggestion's row (`suggested:row:<id>`), a page's filter (`door:opentasks:show`, `door:projects:show`,
  `door:project:<id>:tasks`, `door:suggested:project`), and on a project's page its flag's options
  (`project:<id>`), its whole description (`summary:<id>`) and each line under its tasks
  (`project:more:<id>`, `project:meetings:<id>`, `project:inside:<id>`, `project:happened:<id>`). On a task's
  opened row and page, with its Flag, Project and When, so are "Waiting on…" (`door:<scope>:waiting`) and
  "Brief for a session" (`door:<scope>:brief`), where `scope` is the row's id or `page:<task>`. The row
  whose `state` is `.now`, which is what cannot wait and nothing else, is drawn open with no close button.
- **What is typed.** The text of "Add or ask", until it is sent, kept by the screen and not by a drawing
  of the field (`PaneViewState.typed`): the field is one field, under the day and at the bottom of a page
  that covers the day, and the page's holds the words that were typed under the day. What is typed in a
  page's search field,
  which is never sent (the page answers with what it leaves: `ProjectsPage.shown(typed:)`,
  `OpenTasksPage.shown(typed:)`); and what is typed under "Bad suggestion" on a suggested task
  (`SuggestedItem.other`), until its Save. A view sends that Save as `saveSuggested(ids, words:)` with the
  words of those ids, whatever `words` the button's own command carries.
- **Ticks under "To raise"** on a meeting.
- **The choice between tied meetings**, open or closed: the key `overlap:<MeetingTie.id>`.
- **What was finished a moment ago.** A command that finishes something (`TodayCommand.finishing` is not
  nil: `done`, what a row's menu closes a task with (`row(task:_:)`), `log(row:done:)`,
  `logOccurrence(_:done:)`, and `notRelated(meeting:link:)`, which is taken
  back the same way and cannot be once it is written) is not sent on the tap. The view keeps it in a
  `Finishing`: for `Finishing.countdown` (3 seconds) the control that was pressed is a countdown and the way
  back, for `Finishing.settle` (2 more) the thing is drawn finished where it stands and a tap on its tick
  still takes it back, then the command is sent. Leaving the foreground, or the screen going away, sends
  everything that waits at once. `Finishing` is a value with no clock: the view says what time it is. A
  command that takes a finish back (`reopen`, `unlog`, `unlogRow`) is sent at once. Every command a view
  sends goes through the one `Finishing` the screen keeps
  (`PaneViewState.send`, which `PaneActions.send` calls), so no view sends past it.
  After a command is sent the view goes on drawing the thing finished until the presentation no longer
  holds it as something that can be finished, and while it leaves its place, so it is never seen open again
  between its command and its record.
- **Whether what is done is shown.** The line "Earlier today, 13 tasks and 4 routines done" shows or hides its entries. It starts
  closed, and the device keeps the choice across launches, under a key of its own (`today.earlierShown`): a
  device that kept "shown" under the key before starts closed as every other does.
- **What a project or a task holds, folded away.** A `Disclosure`'s key ("task:<id>", "project:<id>") is folded
  or not, the same wherever the record is drawn: in the day, on a project's page, on the task's own. The device
  keeps the folds across launches, and everything starts shown
  ([below](#projects-inside-projects-and-a-tasks-steps)).
- **Which part goes where.** The day is four parts, in the order drawn (`PanePresentation.above`,
  `updates`, `next`, `today`; `PaneSection` in a view). `above` holds only what interrupts: what cannot
  wait; and a meeting that is on or starts within ten minutes, with what is owed at it directly above it.
  `updates` is the part named Updates, directly above Next: its head and at
  most three rows, one a project ([below](#updates)); nil where nothing came in. `next` is its head (`NextPresentation.head`: its name and its
  `door`, "All tasks, 80"), "Plan the day" while today's plan is not saved (`NextPresentation.plan`, the
  first of `listed`, on the rows' surface and none of the seven), its rows and its lines: what
  looks done, which opens in place. A line that opens a page of its own is none of them: what is not with
  the owner and the suggested tasks are `OpenTasksPage.lines`, the first lines of the page that door opens.
  Nothing stands between Next and Today (the priorities are no part of the day: `ProjectsPage.priorities` is the
  way to them). `today` is the day's last part (`TodayPart`: its name, "Today"; its `door`, "Plan", the way
  back into today's plan once it is saved, which opens the plan's page; and its `items`): what
  yesterday left, what is done today ("Earlier today"), and then the timeline, which says the calendar is
  being read until it is, holds the routines still to log and the meetings in time order, and ends with
  the wrap. One column draws
  them in that order as one list of places, so a thing that moves from one part to another is seen to move:
  a meeting that comes within ten minutes, a task that is finished, and what is owed at a meeting, which is a thing of Next
  (a row, or behind its line) until that meeting is near and a row above it from then on, taken out of
  everything Next's rules hold before Next's rows are counted (`DayEngine.nextParts`), so it costs Next no
  row and no claim on a row takes its place there (`PanePresentation.nextRows` is those
  rows and Next's, the plan's first while it leads, in the order drawn: what a window that selects rows
  selects among). A window that
  gives Next and Today a column each ([below](#next-a-page-today)) draws the pane twice, `above`,
  `updates` and `next` in its first column (`PaneSection.besideToday`) and `today` in its last, and
  nothing is made again for it: what is done today is Today's own line, and stands wherever Today does.
  A named part is headed by `PartHead` and nothing else (`PanePlace.Kind.head`, drawn by `PartHeadView`):
  its name, and at the end of the name's line its one door. Updates is the one part whose head stands
  alone: with nothing new it is its name and its door, since the door still leads to what was read. Next's
  head is drawn wherever Next has a door or
  rows, so the door to every open task also stands over `NextPresentation.empty`, which is said in the
  rows' place; with neither, no name is drawn over nothing. Today's head (`TodayPart.head`) is drawn
  wherever Today has its door or holds anything.
  Where Next holds more than its rows (`NextPresentation.more`), one place stands directly under them, on
  the rows' own surface (`PanePlace.Kind.more`, drawn by `MoreLineView`): the line's words where a row's
  title starts, and the arrow of what opens in place where a row's tick ends. Whether it is open is view
  state under `PanePlace.moreID`. Open, the rows it holds follow it as places of the same list, each a
  `RowView` as Next's own are, and the line of what looks done ends that list, on the same surface. What it
  holds is on the screen only while it is open: a row opened in place behind it is closed with it
  (`PaneViewState.toggle(_:holding:)`), so it is a closed line where it is drawn next, and a card on such a
  row counts as drawn only while the line is open (`ScreenPlaces.behind`). They are
  no `items` of the pane, so one column draws none of them while the line is closed and a widget lists
  none; `PanePresentation.nextRows` has them after Next's own, so a window that selects rows selects among
  them, and `unfinished` has them, so a tick behind the line counts down and is taken back as every tick is.

- **A reply's field, its ten seconds and the clipboard.** What is typed into "Your reply" is the view's
  while it is typed (`PaneViewState.words`, under `replyKey(task)`; the field starts with what the core
  kept, `ReplyCard.Field.text`). The view tells the core when the field is left
  (`.start(.typed(task:text:))`) and Send carries the words as they stand (`.start(.send(task:text:))`), so
  a withdrawn send has them. Send is not ready over nothing (`PaneViewState.sendable`). Nor while the
  microphone listens for that reply (`PaneViewState.ready(_:for:)`, which Send and "Copy and open" are
  drawn by, and which their taps ask again: `PaneActions.send(reply:from:)`, `copy(reply:from:to:)`): the
  field then shows what is being heard after what is typed, and only the typed words are the owner's yet.
  The field's view says while it listens (`PaneViewState.listens`), and the microphone's own tick ends the
  listening and puts what was heard after the words in one step (`PaneViewState.heard(_:for:)`), so Send
  is never ready between the two. When the core locks the field on the words that go
  (`ReplyCard.Field.locked`), the view cancels any listening for that reply and tells the state
  (`PaneViewState.locks`), which takes nothing heard afterwards. The ten seconds are
  the core's: the view sends nothing when they end and holds no command back for them, as it does for a
  finish. It draws how much of `ReplyCard.Countdown.began` to `ends` is left (`PaneViewState.left(of:)`,
  which `Countdown.left(at:)` answers) and says the seconds in the core's words (`Countdown.line(at:)`),
  by its own clock or, in a drawing, at the fixed instant (`PaneViewState.frozen`, or the environment's
  `drawnAt`). The core holds no clipboard: for "Copy and open" and "Copy the brief" a view copies the text
  the presentation hands it (the environment's `copyText`, which a test replaces) and then acts on the
  button (`PaneActions.copy(_:then:to:)`; [below](#where-each-thing-starts)). Acting on a button is doing
  all it says (`PaneActions.perform`): its command, its page and its address. What is typed under "Wrong, and why" is the view's until that
  list's Save, which then carries it (`.start(.saveAnswer(task:words:))`).
- **What has the keyboard stays in view.** Found on a simulator on 2 December: with the reply's field
  focused on a phone, where the reply goes and Send were behind the keyboard. The reply's field, a notice
  that a send was taken back, where the words go and Send (or Stop with its countdown) are one part of the
  scroll view around them (`StartPlace`, drawn under `StartPart.reply`'s anchor), and that scroll view
  keeps the part in view while its field has the keyboard (`ScrollPlace`, which `PaneView` and
  `PageScaffold` hand down as `scrollPlace`). It scrolls no further than shows the part whole: when the
  room it has shrinks (the keyboard comes up under it), when what it holds grows (the field gains a line),
  and once the keyboard is up. Where the room is too low for the whole part its end is shown, so Send is.
  Nothing is drawn twice: there is one Send, and pressing it gives the keyboard up, as before. An opened
  row of the day, a task's page and the page column are each such a scroll view, so it is the same in all
  three.
- **A send, wherever the owner is.** The ten seconds are the core's and run whatever is on the screen, so
  a send must never count with no Stop in view. The core says every reply on its way and every one whose
  last send did not go (`PanePresentation.sends`, a `SendLine` each), and the view draws a line for each
  that no card on the screen shows (`PaneViewState.lines(of:covering:)`), in one place: the bottom of the
  window's first column, over the day's field (`SendLinesView`, on the window's own ground so nothing that
  scrolls is seen through it). A reply's card says while it shows its send (`showsSend(of:notice:)`,
  around its notice, where the words go and Send or Stop): while that part is inside what its scroll view
  shows (`onScrollVisibilityChange`), in the hierarchy, and not covered (`covered`, an environment value
  the screen sets on the day under a page, on a column under a conversation's card and on the window under
  a sheet). And a card counts only while its place is on the screen: whoever draws a card says where it
  stands (`cardPlace`: a page by its route, a row opened in place, the day), and the screen works out what
  it draws now from what it keeps (`ScreenPlaces.of`: the page that covers the day on one column, the page
  beside it, the page column's page; `PaneViewState.inPlace` for the rows, and for a row behind the line
  that says Next holds more, that line being open as well), in the same drawing as a tap
  changes it. A page that is replaced in its column tells its views only once they have finished leaving,
  most of a second later and on some systems never, and a send whose card went that way had no Stop on the
  screen for that long (found on a simulator on 3 December: sent from the page column, another row of Next
  tapped, and the reply went out with nothing said). A card whose place has gone is forgotten
  (`keep(on:)`), so one of the same reply that comes later is another. The system says where a card stands
  a moment after it appears, and for that moment the card goes by what the owner sees (`ShowsSend`): with
  no line of the send on the screen, as where a screen is first drawn with the card on it, the card is
  taken to show its send, so a line is never drawn beside its own card; where the line has stood there
  (`lineStood`), it stays until the card is found in view, so a card that appears below the fold does not
  make it leave and come back. Nor is a line drawn for a reply the screen was asked to bring into view
  (`seek`), until a card of it is found in view: its page scrolls to the reply by the room it has, and the
  line would take some of it. And in the screen's first drawing a send whose card may be on it (a row of
  its task open in place, its task's page on the screen: `DayScreen.mayShow`) has no line, since a card
  speaks only once it has appeared, which is after that drawing. So one send never has two Stops on a
  screen, and never none. Why a send did not go is drawn until the owner has had it: on its card on the
  screen, or by the line's "Close" (`putAway`); a reply that is on its way again has had nothing
  (`followed(sends:)`). "Open the reply" asks the screen for the reply (`want(reply:)`, since a line may
  stand on a sheet), which selects the task's row where a tap selects it and opens the task's page
  elsewhere, with the reply sought (`sought`). A page that covers the day draws the lines over its own
  field or Save (`overField`, read by `PageScaffold`). Each sheet draws every line in a bar at its bottom
  (`SendLinesOver`), and the window under it draws none: the conversation's sheet is the screen's own, and
  Settings' is the root's, which is why the root holds the screen's `PaneViewState` and hands it to
  `DayScreen`.
- **What a send did is said to a screen reader.** The countdown and a notice are only drawn, so each
  time the day is drawn again the screen compares the sends with those before
  (`PaneViewState.followed(sends:after:reply:)`) and posts an announcement: that the ten seconds began
  and Stop takes it back, that a send was taken back, that one did not go, with why and where it was to
  go (`told(of:after:)`), and how a send that was with its provider ended, once its card says so: that
  it went, or, in the card's own words, that it may have gone (`says(of:after:reply:)`). The seconds are
  text that
  updates often, and a send's Stop is told as whose it is (`Countdown.stop.said`, "Stop sending your
  reply to Lena"): two replies may count at once.
- **The row the owner came back to.** A task's card says where they went (`TaskCard.opened`), and where
  that is the place opened last from this device (`OpenedMark.returned`) its row stands opened: once for
  each mark (`PaneViewState.cameBack(to:mark:moving:)`), so a row closed by hand stays closed until they go
  again. It is seen to open where the mark arrives while the row is on the screen; a day that is first
  drawn with the mark has the row open at once, with nothing to move from. Where a tap selects the row it
  is selected instead, and its page, which says when they went, stands in the page column.

- **How it moves.** A view draws every change of the presentation as a move and not a cut: an item of the
  day keeps one place whatever it is drawn as (`PaneItem.id`), so a row that opens is the same row growing,
  and what is finished leaves while the rest closes up. The core says nothing about
  motion but one fact: `TodayPresentation.writing` is true while an answer from the assistant is arriving a
  few words at a time, and the view then draws each change at once.

A task's flag is changed in its opened row (the card's Flag door); a closed row has no flag control. When
that list is closed, or the card is, the view sends `settleFlags`, so the order follows the flags only then.

**What a page lists is the core's.** Which open tasks are listed, which projects, which of a project's
tasks, and which project the suggested tasks are narrowed to are not view state: a filter's row sends
`filter(_:)`, the core keeps the choice with the drafts (`Drafts.filters`, for as long as the app runs),
and makes the page again, so every count a page says and everything its Save writes is of what it lists
([A page's filter and its field](#a-pages-filter-and-its-field)). The suggested tasks' narrowing lasts one
visit of their page: each time the view says the page is on the screen (`opened(.suggested)`) it lists
every project again, as the day counts them, unless a project's page asked for the narrowing in opening it
(`filter(.suggestedFrom(project:))`), which that one arrival keeps.

## Presentation types, and what each draws

| Type                                                         | Draws                                                                                                   |
| ------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------- |
| `TodayPresentation`                                          | The root: `pane`, `page(_:)`, the kit's notices, problem, settings, storage and about, and `writing`    |
| `PanePresentation`                                           | The day: `bar`, then its four parts, each in the order drawn (`above`, `updates`, `next`, `today`; `items` is all of them as one column has them, and `nextRows` the rows of the things to work on wherever each stands), `ground`, `composer`, `answer`, and `lead`, what a widget says first: what cannot wait, a meeting that is on or about to start, a routine that is due, else the first thing to act on in the order drawn (the plan while it is not saved, the first of Next, what yesterday left) |
| `PaneItem`                                                   | One thing of the day: update, earlier, row, meeting, unfinished, line, note, now. An `update` is one project's row of the part named Updates. A `note` is one quiet line: Today's "Reading the calendar…" while the day's meetings are not read |
| `NowLine`                                                    | The line that says now, in Today's timeline (`PaneItem.now`, id `now`): its `time` as it is said everywhere ("13:04") and what a screen reader hears (`said`, "Now, 13:04"). It stands between the last routine that was due before now and is not logged and the first thing after now, and only where there is one of each (`DayEngine.nowLine`); a view draws one thin rule with the time on it (`NowLineView`), and nothing in it acts |
| `TodayPart`                                                  | Today, the day's last part: its `title` ("Today"), its `door` ("Plan", once today's plan is saved: it opens the plan's page, and a screen reader hears "Today's plan"; `head` is the two as a `PartHead`) and its `items` in the order drawn: what yesterday left, what is done today, then the timeline, which ends with the wrap |
| `BarPresentation`                                            | The bar: the date, long and short, and "Projects". A view puts Settings at its end where the system gives the app no menu for it |
| `PartHead`                                                   | The head of a named part of the day: its `title` ("Updates", "Next", "Today") and its one `door`, a button that opens a page ("All updates, 12"; "All tasks, 80"; "Plan"), nil where the part has no page elsewhere |
| `NextPresentation`, `NextRow`, `NextRule`                    | Next: its `title` and its `door` (`head`: "All tasks, 80", which opens the page of every open task and counts what that page lists; nil where it would hold nothing), `plan` ("Plan the day", Next's first row while today's plan is not saved, which opens the plan's page; `listed` is it and then the rows), at most seven `rows`, each a `Row` of the day (an open task's, a suggestion's, or an agent session's) with the rule that put it there; `empty`, said in the rows' place ("Nothing needs you now", or "Reading…" before the records are read); its `lines`; and `more` (`NextMore`), what else has a reason to be in Next and no row there: a `title` that counts them ("More that needs you, 3") and their `rows`, in Next's order, twenty at most, each the row Next would hold. A session that asked something always has a row. A task the saved plan picked takes one too where the plan picked seven tasks or fewer, a suggested task's first and then the last unclaimed thing's; no claim takes another's, so beside a session that asked a plan of seven has its seventh task behind the line. Where the plan picked more, its tasks take a suggested task's row only (`DayEngine.rowClaim`, `split`); what is owed at a meeting about to start is taken out before the rows are counted (`nextParts`), so it is in neither list and costs Next no row. A rule is a case of `NextRule`, in the order they run. A row's `line` is the rule's reason: for someone waiting, who asked and when where the task's advice says both ("Lena asked Tue 1 Dec 18:55"), which a suggestion's row says from the same reading (`SuggestedItem.asked`) |
| `FirstStep`                                                  | The first step of a thing (`Row.step`, `MeetingRow.step`): its `kind` (`answer`, `session`, `open`, `join`), its word (`title`), what VoiceOver is told (`label`: the step with its task, and Answer with who is answered, "Answer Lena: Tell Lena which build goes to the pilot", "Open in Slack: Review the rollout"), and the address `open` and `join` open. `leaves` says it is taken outside the app, at that address; `opensRow` that it is taken in the opened row. A closed row of Next draws no button for it: the opened row holds the step, and the row's menu offers it first ([below](#a-tasks-row-its-tick-and-its-menu)). A meeting's Join is the button its line ends with, and a session's Open ends its line on the page of what is not with the owner |
| `DayLine`, `LooksDone`                                       | One line that stands for more, in the day or at the head of a page: its mark, its words, which say what and then how many once, in digits ("Tasks that look done, 3", "Not with you now, 2", "Suggested tasks, 4", "Priorities, 4"), and what a tap does (`opens`): a page, or in place the open tasks that look done. In the day there is one, what looks done, under Next's rows; the ones that open a page stand at the head of a page (`OpenTasksPage.lines`, `ProjectsPage.priorities`), where a view draws them with `PageLines`. The suggested tasks' line counts the ones to answer, and says "Moss would drop 3 suggestions" where only such wait; its `hint` is what a tap does as a screen reader says it, where the eye has the arrow ("They open as a page, one row each. Nothing changes until you save."). A `LooksDone` is a task's row: its title, the `project` it is on, why it looks done (`reason`), an empty tick, `still`, "Still open", a button that says it is not done (nil where the repository cannot keep the word) and ends the project's line, and a task's `menu`. It opens in place (`looksdone:<task>`) to the line the check quotes and what the check rests on (`evidence`, as a suggestion's: the record's page at its source, which the root reads for it, and the record) |
| `UpdatesPresentation`, `UpdateRow`, `UpdateItem`, `UpdateDecision` | Updates, the part of the day for everything that came in since the owner stopped: its `head` (a `PartHead`: "Updates", and the `door` that counts the new items and opens their page) and at most three `rows`, each one project's updates, which opens in place to its `items`, the newest first, three at most, with the rest as its `earlier` ones behind one line ([below](#updates)) |
| `EarlierPresentation`                                        | "Earlier today": a line of `today`, after what yesterday left and before the timeline. Its title and its count, which a view says as one line ("Earlier today, 13 tasks and 4 routines done": what was finished, named and counted, a meeting that ended and a skipped routine listed and not counted), and its `entries` in one order by when they happened: a `row` for what was finished (`Row.State.done`: crossed out, its filled tick takes it back), a `meeting` that ended (`MeetingRow.ended`: dimmed), a `line` for bookkeeping |
| `TimelineLine`                                               | One line of a project's timeline: a clock time (`time`, "08:23", never a day), who, what happened, and the `links` to what it was written from. On a project's page the first line of each day also says the day (`day`, "Thu 19 Nov") |
| `MarkedBlock`                                                | Something marked urgent and held back: who marked it and its options                                    |
| `Row`, `RowBody`                                             | A row of the day, closed (a line of two: its title, cut at two lines of its own, and one `line`, a fragment with no full stop, as every line under a title is: `Words.fragment`) or open (its body); `Row.Trailing` is what ends the closed line's first line. `lineInCard` says the row's card says `line` again once it is opened (who asked and when over the quoted ask, in the brief drawn in full, or the card's own line of who waits): a view draws the opened head without the line, so a reason is said once. A row of Next also says its `project` before its reason (a `ProjectChip`: the tile and the project's own name; nil on no project, and only there), the two as one paragraph under its title ([the grid](#the-grid-a-closed-line-stands-on)). Its first `step` is no button on the closed row: a tap opens the row, where the step is taken, and `menu` offers it first. A session's row has the body `.session(SessionRow)`, and says what runs it and where (`place`, "Claude Code on studio") where a task's project stands, with no tile. A routine's row of Today has `time`, when it is due ("07:30"), which its closed line draws before its title, in the column the meetings' times stand in; `lineWithTime` is what it says under its name where no time is drawn before it (opened, and in a widget): its `line`, or "At 07:30" where it has none. `.waits` ends nothing: the row's records are not read yet, its line says "Reading…", and it opens nothing. `.tick(button)` ends a task's, a suggested task's and a routine's: open it finishes the thing (a suggested task's answers it "Done"), filled (role `primary`, on a row whose `state` is `.done`) it takes that back. A suggested task's row is a task's with the assistant's mark for its glyph (`Glyph.moss`), which a screen reader is told as `Row.suggestedTask`. `menu` is what a long press on the row offers, closed and opened, its first step first ([below](#a-tasks-row-its-tick-and-its-menu)); `stepEntry` is that entry. The view draws a tick as a box, never a ring, which is an option's mark: empty while the thing is open, with a small ring in it where the button's `part` says some of it is logged (a routine with two of its five items logged: 0.4), its outline draining around the undo arrow while the finish counts down, and filled with the tick once it is finished. `.page(route)` ends with an arrow right, and a tap on the line opens the page; `.opens` ends with the arrow of what opens in place, down while closed and up while open. A closed row draws no chips and no steps: its project, its people and its steps are in its card |
| `RoutineCard`                                                | A routine row, open: its items each with a tick, All taken or All done, Skip beside it, a line if stale |
| `YesterdayCard`                                              | What was not logged yesterday: each routine with the lines it left, a tick on each, and its option list |
| `SuggestedItem`                                              | One suggested task wherever it is drawn: `save` set when drawn alone, `other` while "Bad suggestion" is the pick, `told` once the owner answered it in words. Drawn alone, in the day or on its own page, it has where it starts too: `reply` (with no other answers: the suggestion's own options are those) and `session`, the brief. As a row of the suggested tasks' page it is a suggested task's row as Next has it: its `project` while the page lists every project, `asked` as its reason (who asked and when, "Lena, Tue 17 Nov 18:55"), its `tick`, which answers it "Done", and its `menu`; one the owner answered in words has neither. Under them it says `advised` (what the assistant would do, "Moss: keep as a task", nil where it was not checked) or `chosen` ("Your answer: Won't do", which a closed row says in place of `advised`). Its options are Done, Won't do, Not mine and "Bad suggestion", with "Keep as a task" before them on the suggested tasks' page alone, and none starts selected. From the assistant's check: `proof`, the sentence that makes it the owner's, drawn as a quotation where `quote` does not hold it; `waiting`, who waits and since when; `evidence`, what an advice to drop it rests on (the task it repeats as a line, or links to the record that settles it) under its label; `doubt`, "Moss is not sure: …", where the check could not tell whose it is or whether it was done, and then no option is selected or marked Suggested |
| `PageRowCard`                                                | What a row that opens a page holds: one line and one button ("Open the plan")                           |
| `OverlapCard`, `MeetingTie`                                  | An overlap's options; and what ties the lines of the meetings that share time, two or a chain of more ([below](#meetings-that-share-time)) |
| `MeetingRow`, `MeetingCard`                                  | A meeting as a line, whose `line` is its purpose or nothing and whose `step` is Join while it is on or about to start, and in full: what its dossier holds, in order ([below](#what-belongs-on-a-meeting)) |
| `MeetingCard.Related`, `MeetingCard.Held`                    | One record that bears on a meeting, with its pill, `inferred`, title, date, quote, why, the way to it and "Not related"; and the closed line of what only names someone in it, with the task lines it opens to |
| `TaskCard`, `Door`, `TaskLine`                               | A task open (`why`, chips, `opened`, who has it (`holding`), `details`, the `reply`, the `brief`, doors for Flag, Project and When, its `links`, the assistant's line). It holds no "Done": the tick that ends its row, opened too, and its page's title is what finishes it; a task as a list line, which ends with its `tick` on a list of things to do (a project's page, a person's), where an open task's has the `menu` of a long press, and has none where it only names a task; one that is done there is `done`, crossed out beside its filled tick, and its glyph stays a task's. A `Door` is one line, its `label` over the `value` chosen, that opens in place to its `options`; a view draws the two from one leading edge and keeps no column for the label, and a door that stands at nothing yet says so as its value ("No day yet", "Nobody"); "When" names each day as its date ("Tomorrow, Fri 20 Nov") and selects "Today" only for a task that is on today. `details` is all of the description, in the day as on the task's page. `why` is why the task matters where its record says so, said first on a row of Next that is opened: the closed row said why it is in Next |
| `UrgentCard`                                                 | What cannot wait, in its three states (open, chosen, unchecked)                                         |
| `UnfinishedCard`                                             | The assistant asks where something flagged High goes                                                    |
| `WrapCard`                                                   | The end of the day save card. It lists no suggested task and says no count of them: their own line does, at the head of the page of every open task. `sent` is what went out from here in the owner's name today, over its Save |
| `MossBox`, `AnswerCard`                                      | The assistant about one thing, and one exchange with it as it arrives. On a page a view draws a `MossBox` as one line, its `title` ("Ask Moss about this task", a person's by name), which opens the thing's conversation (`chat`) with nothing sent; what was asked and answered is drawn there ([Asking the assistant](#asking-the-assistant)) |
| `ComposerPresentation`, `ChatDoor`                           | "Add or ask", and the day's conversation as the chat's own screen opens it ([below](#the-days-conversation-and-a-things)) |
| `PagePresentation`                                           | One of: `PrioritiesPage`, `ProjectsPage`, `ProjectPage`, `PersonPage`, `MeetingPage`, `TaskPage`, `PlanPage`, `SuggestedPage`, `OpenTasksPage`, `NotWithYouPage`, `UpdatesPage`, `MissingPage` |
| `UpdatesPage`, `UpdatesPage.Group`                           | Every update, behind the door of the day's part: `coverage` (since when, "Since Tue 1 Dec 18:40."), `stale` (a source that has not synced), its `groups` ("Yours to decide", "On your priorities", "The rest"), each the day's own rows with what holds something new first; `quiet`, the flagged projects that had nothing; `gotIt`, "Got it, all read", while something is new, and `read` ("Read at 08:27.") once all of it was; `empty` where nothing came in ([below](#updates)) |
| `OpenTasksPage`, `OpenTasksPage.Group`, `OpenTasksPage.Row`  | Every open task, and every suggested one that waits for an answer: its `lines`, the page's first, over its field (`DayLine`s that each open a page of their own: "Not with you now, 2", then "Suggested tasks, 4"; each only where it has something), its `filter` (a `Door`: "Show", All, Someone is waiting, Suggested, Flagged projects, No project, Closed projects), its `search` field, the `groups` the filter lists, one a project (flagged first, then by name, then what is on no project, then closed projects that still hold one), and `everything`, which the search looks through. A row is its title, one `line` of why or when (Next's reason where a rule names it), its tick and the `menu` of a long press. A suggested task's (`suggested`) stands after its project's open ones, is led by the assistant's mark, says who asked or who waits, and its tick answers it "Already done". `empty` is said where the filter lists none ([below](#a-pages-filter-and-its-field)) |
| `Nesting`, `Disclosure`                                      | Where a line of a tree stands: the folds it is drawn under (`under`), its depth and its `indent`, and the fold of what it holds, with its count ("2 of 5 steps") and its names ("Show steps", "Hide steps") |
| `Steps`, `Step`, `StepField`                                 | A task's steps where the task is drawn open (its card's, its page's): the fold, and each step with its tick; and "Add a step" on its page |
| `ProjectsPage`, `ProjectLine`                                | The list of projects: `priorities`, its first line ("Priorities, 4", a `DayLine` that opens the page where they are set, led by the assistant's mark where it suggests a change of flag), its `filter` (a `Door`), its `search` field, the `lines` the filter lists and `everything`, which the search looks through ([below](#the-list-of-projects)). A line says how many tasks are open and how many people wait (`line`, "9 open, 1 waiting") and its most pressing open thing (`pressing`) |
| `ProjectPage`                                                | A project's page, in the order drawn: `within` (its path), its name, `summary` and `brief`, the tasks' `filter`, `tasks` and `rest`, then one line each for `more`, `meetings`, `suggested`, `inside`, `happened` and `moss` ([below](#a-projects-page)) |
| `SuggestedPage`, `SuggestedPage.Group`, `SaveBar`            | The suggested tasks as a page: its `filter` by project, `hint`, how it is answered, said once under its name, its `groups` in the order they are answered, each a title, a `count`, the button that takes the assistant's answer (`take`) and its rows, and the page's one `save` ([below](#the-suggested-tasks-page)). The last group, what the assistant would drop, is `closed` |
| `Filters`, `PageFilter`, `SearchField`                       | What a page lists, which the core keeps: `filter(_:)` carries a `PageFilter` (which open tasks, `OpenTasksFilter`; which projects, `ProjectsFilter`; which of a project's tasks, `TasksFilter`; the suggested tasks' project, chosen on their page or asked for by a project's page in opening it). A `SearchField` is the words of a page's field ([below](#a-pages-filter-and-its-field)) |
| `PlanPage.Left`                                              | A task yesterday left, the first section of the plan page: its own list, nothing selected until chosen  |
| `OptionList`, `OptionRow`                                    | The one control for a choice. `mark` round or square; a row's tap sends `command`. A filter's row says how many it would list at its trailing edge (`count`) |
| `ButtonPresentation`, `SaveRow`, `ReadyMessage`              | A button (`command`, `opens` or `url`); the end of a save card; a message ready with its own Send. An icon button with the `done` glyph is a tick, and its `part` is how much of what it finishes is logged already. `said` is what a screen reader is told in place of the word drawn, where the word does not say whose the button is (a send's Stop, a suggested task's tick, an entry of a row's menu); `spoken` is that, else the word |
| `FlagControl`                                                | A flag where it can change: the stripe, the word, the three options, and `open` when drawn open         |
| `Flag`, `Stripe`, `Glyph`, `Tile`, `Badge`, `Icon`, `Pill`   | The marks: flag stripe (hollow when suggested), kind glyph, project tile, person badge, pill            |
| `Chips`, `ProjectChip`, `PersonChip`, `StaleNote`, `Ground`  | Chips under a title, the stale pill with its sentence, the six grounds                                  |
| `WrapLabels`, `MeetingLabels`, `PageLabels`, `ControlWords`  | The fixed words: the label over each part of a card or page, and each icon button's name                |
| `BriefSettings`, `BriefSetting`                              | Settings, "Preparing the day": the two fields about a session's brief, each a label, the text the preference holds, a placeholder and one line of what it is for. A view keeps what is typed until the field is left and then sends `setBrief(_:_:)` |
| `MossSettings`                                               | Settings, "How Moss behaves": the standing instructions behind one `line` that counts them ("Moss's instructions, 14") and opens in place, with the arrow of what does, to each of them: all of its words, its switch (`on`), where it came from and its text to edit. Nothing folds inside what the line opened |
| `TaskPlace`                                                  | A task's place outside the app, which its first step Open opens ([below](#where-each-thing-starts)) |
| `ReplyCard`                                                  | A reply, opened: the `ask` as a quotation (its `line` says who said it and when by the records alone, `DayEngine.speaker`: "Lena, Tue 1 Dec 18:55" for who the advice says asked or the person who wrote the message quoted, "You said Wed 18 Nov 21:37" for the owner's own words, the time alone where no record says who, and never the first person the task names; it is set where a quotation is drawn, and where none is and the task's description does not name who said it; a description that says only the quoted ask is not drawn beside it, `DayEngine.saysOnlyTheAsk`), `question`, `since` (the thread since the ask, read live: its `lines`, and where the ask has no thread of its own the `rest` behind `more`), `facts`, the `field`, where it `goes` (it names who it is to by the same records, `DayEngine.repliedTo`: who asked, else who wrote the message it goes under), and how its send stands (`state`) |
| `ReplyCard.Countdown`, `.CopyAndOpen`, `.Doubt`              | The ten seconds and their Stop, with how much is left at an instant (`left(at:)`) and the line that counts them (`line(at:)`, "Sending in 7 seconds"); the words for the clipboard and the place to open; a reply that may have gone, with "Look again" (it reads the thread again and opens nothing), "Open the thread", what the owner wrote there that a look could not tell from it, and the answers "It went" and "It did not go" |
| `ReplyCard.Answers`, `ReplyAnswer`                           | The other answers under the field (Not now, Not mine, Wrong and why): one `OptionList` of round rows, the field "Wrong, and why" opens to, and their Save |
| `SendLine`                                                   | A reply on its way, or one that did not go, for wherever the owner is (`PanePresentation.sends`, in the order the sends began): the task's id and name, where it goes (`goes`), and by `state` the reply's own `countdown` with its Stop (`counting`), `sending` ("Sending…"), or the `notice` with `open` ("Open the reply", the task's page) and `close` (`notSent`). `said` names it to a screen reader |
| `SessionBrief`                                               | The brief for an agent session, composed by the core from records: its text (`brief`, what is copied and handed over), the same in parts for a view to draw on the card (`opening`, the lines `over` the quotation, `quote`, `links`), the owner's `recipe` under "Added to every brief", "Investigate with Moss", "Copy the brief" and what is said once it was copied. `first` says it is the task's first step, drawn in full; else it stands behind its `title`, "Brief for a session", one line that opens in place |
| `OpenedMark`                                                 | "You opened this at 11:42", and whether it is the place opened last from this device                    |
| `Holding`                                                    | Who has an open task, on its opened row and page: `line` ("Waiting on Dana since Thu 3 Dec", "In a session: …"), `give` ("Give it to me") beside it, and `door`, "Waiting on…", one round `OptionList` of people with nobody selected for the owner; its `value` is who it stands at (who the owner chose, else who is suggested, with the pill, else "Nobody") |
| `SessionRow`, `WaitingRow`, `NotWithYouPage`                 | An agent session wherever it is drawn; a task the owner is waiting on someone for, as a task's row (its `project`, who has it, who waits on the owner for it, `give`, its `tick` and its `menu`); the page of what is not with the owner, with its two groups |
| `ReceiptLine`, `SentSection`                                 | One thing sent in the owner's name, and the close's "Sent from Today in your name, 2"                   |

`Pill.Kind` gives a pill's tone and glyph: `suggested` (sparkles), `urgent` (flame), `stale` (clock),
`caution`, `neutral`. An `OptionRow` with `suggested` carries the Suggested pill, and `reason` is the
assistant's sentence under it.

## What belongs on a meeting

The core joins nothing to a meeting: no task reaches one by who is in it. A card is what the meeting's
`today/dossier` holds ([the contract](relevance.md)), and a dossier that was not checked (no `checkedAt`) or
whose meeting has ended is none. A view draws, in this order, each part only when it has something:

1. `purpose`.
2. `related`, one `RelatedLinkView` each, a hairline between them: its `pill` and beside it `inferred`; its
   `title` and `date` as one run of words; `quote` as a quotation (a rule down its edge, marks around it);
   `why`; then its buttons, the way to it (`links`, which leave the app, or `page`, a task's page) and
   `remove`, "Not related". `remove` sends `notRelated(meeting:link:)`, which waits in the view's
   `Finishing` as a finish does: the button is "Undo" while it counts, the link is dimmed once it has, and
   then the correction is written and the presentation holds the link no more, so it leaves and the rest
   closes up. `remove` is nil where the repository's corrections cannot say why.
3. `raise`, under `labels.raise`: tick rows the view keeps to itself.
4. `invite`, under `labels.invite`: one button a link, wrapping.
5. `between`, under `betweenTitle` ("Open between you and Tomas"): task lines.
6. `held`: its `line`, which opens in place to its `tasks` and, where the dossier lists fewer than it
   counts, `more`. With no tasks the line is words alone.
7. `join` and the event's own page (`links`), then `checked`, the quietest line, and the assistant's line.

`DayEngine.tasks(of:)` is the only way a task is tied to a meeting anywhere else (a project's "2 meetings
today", the plan's "Meetings today"): the tasks its dossier's links name and the ones `between`.

## Meetings that share time

Two meetings that share time, or a chain of more where each overlaps the next (17:00 to 17:30, 17:20 to
17:40, 17:30 to 18:15), are one overlap and one choice. They are `PaneItem.meeting` lines like any other,
one under the other, each with a `MeetingRow.tie` that names the overlap and the others (`others`), whether
it is not the first (`second`) and whether it is the `last`. Nothing is drawn around them and nothing
between them. In Today's timeline they stay together, in order of their start.

- **No choice yet** (`tie.toChoose`): one band marks them all, the last says `tie.ask` ("These two overlap.
  Choose one.", "These four overlap. Choose which you go to."), none says a line of its own, and they have
  one chevron, at the top right of the band. A tap on any opens the options (`MeetingRow.card.overlap`)
  under the last line, in place.
- **The options** are the ways through the overlap: every set of its meetings no two of which share time,
  and to which no other could be added (`DayEngine.ways(through:)`). For two it is each alone, and where one
  starts after the other, both; for four in a row it is the first with the third, the first with the fourth,
  and the second with the fourth. An option's id is the paths of the meetings it goes to, joined by "+", so
  a choice of one meeting is kept as it always was.
- **A choice** sends `decideOverlap` at once. The chosen option is seen filled, then the view closes the
  options by itself. A meeting the owner does not go to is `off`: struck through, with nothing under it.
- **Afterwards** a line the owner goes to opens its own card, which holds the overlap and its options. A
  tap on a struck line opens the options under the lines again.
- Where one of them is open as its card, that card holds the options and the others are plain lines
  (`tie.otherLeads`, or the view's own open state).

A meeting that is on now or starts within ten minutes stands above Next (`PanePresentation.above`), not in
Today, and the lines it is tied to come with it. Where it has a link and the owner goes to it, its
`step` is Join, which the line ends with in place of its arrow. A meeting that has ended has none.

What is owed at such a meeting stands directly above its line: the things in Next that the meeting's
dossier ties to it (`DayEngine.owed(of:at:)`, from `NextFacts.owed`), whatever rule each stands in Next
under, in Next's order. Each is the row Next would hold, a `.row` of `above`, and is not among
`next.rows` as well, so it is listed once; `next.empty` is not said while one stands there. What is
owed at one of several lines tied to each other stands above the first of them, so no row parts the
lines. Above Next, where no head names a part, a task's row and a meeting's line are two runs
(`PaneRun`): each keeps its own surface. Under the head of a named part every closed line is of the
part's one list (`PaneRun.list`), so in Today a routine's line that follows a meeting's shares its
surface and its hairline.

`MeetingRow.until` is set on the next fixed point only within the hour before it: hours ahead, its time says
enough.

## Updates

The day had two things for what came in, under two names: a line for what came in before the first look,
which opened in place to a card of every project, and a line for what came in since, which showed one
project's tile with no name and opened a second card under itself, led by another project. Found on 3
December, after a morning on the build: what opened was not the thing that was tapped, and was too long to
find it in. They are one part now, under one name, and a row of it is one project's.

- **The part** is `PanePresentation.updates` (`UpdatesPresentation`), nil where nothing came in since the
  owner stopped and nothing marked urgent waits. A view draws its `head` with the view every named part
  is headed by (`PartHeadView`; the place's id is `updates:head`), and under it its `rows`, each a
  `PaneItem.update` (`update:<project>`), closed rows on one surface as a list's are (`PaneRun.rows`). The
  `door` of the head opens `TodayRoute.updates` and counts the new items ("All updates, 12", "All
  updates" with none). With nothing new `rows` is empty and the part is its head alone.
- **A row** (`UpdateRow`, drawn by `UpdateRowView`) is one project's updates. Closed: the project's `tile`
  in the box a row's glyph has (kept empty for what is on no project), its `name` on one line, cut at its
  end, and what ends that line, the one small thing (`end`) and the arrow of what opens in place. `end` is
  a pill (the urgent one where something marked urgent waits in the row, else "Yours?" where its `decision`
  is not answered) or a count ("4 new", where more than one is new), never both. Under the name stands the
  first of `items` with `when` before its words (a clock time, after its date where it is of an earlier
  day), two lines at most and all of them at an accessibility text size, where `end` has a line of its
  own under the name. So the closed row shows the thing the opened row starts with: there is no summary to
  differ from it.
- **Opened in place** it is the row's own card (`PanelSurface`, as a task's row opens), with the button that
  closes it at the card's top right: `items`, the newest first, each an `UpdateItemView` under the
  project's name (`time`, all of `text`, `source`, `links`; `day` over the first item of each earlier day;
  dimmed where `read`); `decision` directly under the item it names (`under`), or after the last item
  where it names none; then `gotIt` and `open`.
  "Got it" sends its command and closes the row, which then leaves the day. Something marked urgent that
  the assistant holds back is an item too, the first, with `pill` and `marked`.
- **An opened row is short.** The core decides what is listed first and what is earlier: `items` is the
  first three of what the row holds (`DayEngine.updatesListed`; something marked urgent that waits is one
  of them, and where more than three such things wait all of them are listed), and `earlier` is the rest,
  the newest first, none of them in `items`. The item a decision stands under is always in `items`: after
  the three where it is not one of them. A view draws `items`, then one line for the earlier ones
  (`earlierLine`, "9 earlier", a screen reader hearing `earlierSpoken`, "9 earlier updates") with the arrow
  of what opens in place, then the decision that is the project's, then `gotIt` and `open`. A tap on the
  line lists `earlier` where the line stood and the line is gone. The view keeps that under the row's id
  and `:earlier` (`UpdateRowView.earlierID`), and whatever opens or closes the row forgets it
  (`UpdateRowView.flip`), so a row opens short every time; the day's row and the page's keep their own.
  `end` and the door count all that is new, listed or earlier.
- **What a row holds.** In the day, the project's new items and nothing else, but for the one item a
  decision is about: where that item is read, or older than what the row holds, it is listed all the
  same, last and `read`, so the options have their item over them. On the page a row with nothing new is
  listed too (`read`), and opens to all that came in on it since the owner stopped, each `read`.
- **The decision** (`UpdateDecision`) is one round list of two options, "Take it" and "Not mine", each
  sending `answerNight(project:option:)` at once. A digest's reason for asking (`needsOwnerReason`) is
  written in two ways, and the words tell them apart (`DayEngine.asked`, which compares the words alone,
  whatever their case and marks):
  - **It is one of the project's items, in that item's own sentence.** The decision is that item's: its
    options stand directly under that item (`under`), wherever it stands in the list, and no `question` is
    said. "Take it" makes its task of that item (`DayEngine.takes`), not of the one that leads the row.
  - **It is a sentence of its own**, a question or a statement that is no item's words. The decision is
    the project's: `under` is nil, and it stands after the row's items and before `gotIt` and `open`, with
    that sentence said over its options (`question`), so it is read after the things it is about and
    not under one of them. "Take it" makes its task of the item the row leads with (`DayEngine.leading`),
    and the option's line says which.

  The chosen option's line goes on naming the item the task was made of when a newer one leads the row
  (`DayEngine.taken`). The closed row is the same in both: the "Yours?" pill, and the item that leads.
- **Which rows, in which order** (`DayEngine.projectUpdates`, `order`): a project with something marked
  urgent that waits; the ones that may be the owner's, are not answered and hold something new; what holds
  something new before what is read; then the flagged projects in flag order, then the rest, the newest
  first. The day draws the first three that hold something new or something urgent that waits
  (`DayEngine.updatesShown`); the page's three groups keep the same order.
- **One rule for what is new** (`DayEngine.isNew`): an item is new while it is later than its project's
  review mark, and, where it came in at or before the day's first look, while the night is not read today
  either (`today/preference.nightReadAt`). `gotIt(project:)` moves one project's mark; `readUpdates`
  writes `nightReadAt` and moves the mark of every project that holds something new; opening a row writes
  nothing. `DayEngine.nightWaits`, which makes the ground the planning one, is the same rule asked of what
  came in before the first look.
- **The page** (`UpdatesPage`, `UpdatesPageView`): a card with the page's name, `coverage` and `stale`; the
  `groups` on the ground, each a label over its rows, drawn by the row's own view under ids of their own
  (`updates:row:<project>`); and a last card with `quiet`, and `gotIt` or `read`. In a window with a page
  column it stands there, as every page does.

## What a thing was made from: its links

`TaskCard.links`, `UrgentCard.links`, `SuggestedItem.links`, `MeetingCard.links`, `UpdateItem.links` and
`TimelineLine.links` are `SourceLink`s: buttons that leave the app. A view draws each as a link, in one size wherever one is drawn: its `title` and the arrow of a link
that opens elsewhere. It names it aloud with its `label`, and opens its `url` on a tap. On a task they stand
under its lines; on a suggestion under the line that says when it was heard.

- `source`: the record's page where it came from, titled by the place ("Slack", "Gmail", "Linear",
  "GitHub", "Google Docs", else the host). Present once the root has read that page
  ([records](records.md#where-a-task-came-from-its-links)). It is titled by the place everywhere, also
  where the place is said in words right above the buttons (a line's "Gmail."): a link says where a tap
  leads, and "Open" is the word of a row's first step alone. The `label` is "Open in Slack". The way to a
  message that went (`ReceiptLine.link`, `ReplyCard.sentLink`) is titled the same way.
- `record`: the record itself in the server's console, which a browser opens. Present whenever the thing
  names what it was made from and the server is known.

A thing made from nothing (a task the owner typed) has no links. A meeting has its event's own page in its
calendar. `MeetingCard.Related.links` is the one way out to what a dossier's link quotes: the address the
link holds, else its page at the source where that is read, else the record. `SuggestedItem.Evidence.links`
are the two links of the record an advice rests on.

An item of a project's updates is written from a digest's item and has the same two
(`UpdateItem.links`). They are the links of the first
record the item names in `sources`, its thread's opener. The record link is there at once and the source
link once that record's page is read, so a line may gain its first button a moment after it is drawn. A view
draws them as one row under the line's words, in the words' column and not under the time, as a card's
links are drawn (`SourceLinksView`): a link is one size. A line written from no
record (a meeting ahead, a task the owner finished, an item that names no source) has none. A line of what
happened on a project has one link and not two (`DayEngine.link(to:)`): its page at the source, titled with
where that is ("Slack, #api-reliability"), and the record alone until that page is read.

**Where a line came from, in words** (`SourcePages.label`, `Day.source(of:)`): the place, then what the
source is inside it. The place is known from the record's kind before anything is read (Slack, Gmail,
Google Calendar, Linear, GitHub, Notion), else it is the read page's own name (a file in a drive is "Google
Docs" by its address). A page also says the person who wrote its record and whether that is the owner
(`SourcePage.author`, `SourcePage.mine`), which is what says whose words a quotation of it holds. What it is
inside the place is `SourcePage.group`, known once the page is read: a
Slack message's channel as "#name", "direct message" or "group message". So a line says "Slack" first and
"Slack, #api-reliability" once read. It is joined with a comma, and nothing in the app joins facts with a
middot. `UpdateItem.source` is that label as a sentence ("Slack, #api-reliability."), and what something
marked urgent says there stays as it was.

## A project's timeline

`ProjectPage.timeline` is what happened on the project, behind the page's line `happened` ("What happened,
Thu 19 Nov", which says its newest day). A view draws it in place when that line is opened (`HappenedView`):

- **One order by time, the newest first.** What the digests say of the project and the tasks the owner
  finished are one list. Nothing is grouped by where it came from, and nothing is ahead of now.
- **The first line of each day says the day** (`TimelineLine.day`), as a date: "Thu 19 Nov", with its year
  where that is not this one. Every line has its clock time (`time`), which is read under its day. The
  newest day is the one `happened` ends with, and that line stands directly over its lines, so a view
  draws a day's label over every day but the first.
- **One link a line**, under its words: where it came from, by name, and the record until that is read. A
  line written from no record (a task the owner finished) has none.

A line is named by when it happened, so one that arrives moves the others and none changes its id.

When a page comes onto the screen the view sends `opened(route)` once. For a project's page the root then
reads what its timeline was written from, a few records at a time, the newest lines first
([records](records.md#where-a-task-came-from-its-links)); until a line's record is read it has the record
link alone.

## An arrow says what a tap does

One rule, on the day, on every page and in Settings. The owner, 21 November: "Arrows left/right mean that they
take you to a new page. Up/down mean they expand/collapse."

- **Down opens or folds in place**, and is up while open: a row of the day, a meeting, a row of updates,
  "Earlier today", what looks done, a door and a page's filter, a
  suggestion's row and the group of what the assistant would drop, a page's line that opens in place ("20 more
  open", "2 meetings today", "2 projects inside", "What happened, Thu 19 Nov"), a fold of steps or of projects,
  "Show all, 1,526 words", an instruction in Settings. An open card's close button is the same arrow up.
- **Right opens a page**, on a line that stands for one: "Suggested tasks, 4", the plan's
  row (`Row.Trailing.page`), a project's "1 suggested, Lena is waiting", "Priorities, 4" over the list of
  projects, a project's head over its tasks on the page of every open task, and after the word of a button
  that opens one ("Projects", and the door on a part's head: "All updates, 12", "All tasks, 80", "Plan").
- **A line of a list of things draws none.** A project, a task, a step and a meeting open their own page, and
  their line's end is their own control's: a tick, a fold's arrow, a count, a meeting's Join. Two
  arrows at one end would say two things.
- **No button with a word carries a tick before it is pressed.** What is finished is said by a tick's box,
  filled, and by the line that follows a Save.

## A page's filter and its field

Four pages list more than a screen holds, and each is narrowed the same way.

- **The filter** is a `Door` on the page (`OpenTasksPage.filter`, `ProjectsPage.filter`, `ProjectPage.filter`,
  `SuggestedPage.filter`): its `label`, "Show" on every page, the `value` chosen, and its options as
  one round list, each row with how many it lists at its trailing edge (`OptionRow.count`). A choice that
  holds nothing is not among them ("Closed projects, 0"), unless it is the one chosen (`DayEngine.choices`). A row sends
  `filter(_:)` with its `PageFilter`. The core keeps the choice (`Drafts.filters`), writes nothing, and makes
  the page again; a filter nobody chose is its page's first.
- **A view draws it with `FilterDoor`**: the door's line, which opens its list in place with the arrow of what
  does. A choice is seen filled, then the view closes the list over what it left.
- **The field** is a `SearchField` (`OpenTasksPage.search`, `ProjectsPage.search`): its `placeholder`, and
  `none`, said where nothing matches. What is typed is the view's and is sent nowhere. The page answers
  `shown(typed:)`: what its filter lists while nothing is typed, and else what matches of `everything`, every
  thing the page can reach whatever the filter, so "No open task matches." is true of all of them. A name
  matches where it holds each word typed, in any order, without case or accents. A view hides the filter
  while something is typed, since it does not apply, and draws the field with `SearchFieldView`, whose clear
  button is named `ControlWords.clear`.

| Page            | `PageFilter`                                     | Its options                                                            | `everything`                                 |
| --------------- | ------------------------------------------------ | ---------------------------------------------------------------------- | -------------------------------------------- |
| All open tasks  | `openTasks(OpenTasksFilter)`                     | All, Someone is waiting, Suggested, Flagged projects, No project, Closed projects | every task the page lists, in its group      |
| Projects        | `projects(ProjectsFilter)`                       | Needs you, With open tasks, Flagged, All, Closed with open work                   | every project, the closed with open work too |
| A project       | `tasks(project:_:)`                              | Open, Done, All; no filter where none of its tasks is done                        | no field                                     |
| Suggested tasks | `suggested(project:)`, `suggestedFrom(project:)` | All projects, each project that has one, On no project; for one visit             | no field                                     |

On the page of every open task a search matches a task's name, and a project's own name shows all of its
rows under its head; a group left with no row is not drawn.

## The suggested tasks' page

`SuggestedPage` is one row a suggestion, in groups, under one Save. A view draws, in this order:

1. A card that names the page: its title, `hint` (how the page is answered, said once: "Choose an answer on
   any row. Nothing is written until you save."), and its `filter`, whose rows are "All
   projects", then each project that has suggestions (the flagged first), then "On no project"
   ([above](#a-pages-filter-and-its-field)). With nothing to list the card says `empty`.
2. Each of `groups`, on the ground as the day's rows are: its head (`title`, and `count`, how many it
   holds that wait for an answer, on every head that has one), then `take`, then its rows. The
   groups are "Someone is waiting", "Moss would make a task", "Moss is not sure", "Not checked yet" and
   "Moss would drop", in that order, and one that holds nothing is not in the page. A group that is
   `closed` draws its head alone, with the arrow of what opens in place, until it is opened. Its `take`
   and its rows are drawn only under an open head, so the assistant's answer for what it would drop is
   taken only by an owner who has opened the group.
3. A row (`SuggestedRowView`) is a suggested task's row, drawn by the view that draws its row of Next
   (`RowView`): the assistant's mark, the suggestion's title, its `project` while the page lists every
   project, `asked`, its `tick` in the tick's column and its `menu` behind a long press, and under them
   `chosen` or else `advised`. A tap on its words opens it in place to what the item holds (the links, what
   was said, `proof`, its chips, `evidence`, `doubt`, the five `options`, the field under "Bad suggestion"),
   under the same head, which keeps its tick, has the button that closes the row beside it, and then says
   `asked` alone: the options say what was chosen and what the assistant advises. A closed row is a line of its list and an
   opened one stands out of it as a card.
4. `save` (`SaveBar`), fixed at the bottom of the page in place of the field: `line` says what the Save
   will do ("2 are kept as tasks and 1 is closed as done."), and its button how many answers it writes
   ("Save 3 answers"); with none chosen the bar has no line and is "Save" alone, which cannot be pressed:
   how to choose is the page's `hint`. A page with no rows and nothing chosen draws no bar: it would hold
   that one button and nothing else.

`take` sends `suggestAdvised(ids)`: the core selects the assistant's answer on each of those that has none
chosen, and writes nothing. A row's option sends `suggest(_:_:)`, and the option already chosen takes the
choice back. `save` sends `saveSuggested(ids, words:)` with the ids the page lists that have an answer, so
a row the filter leaves out is not written. Nothing is selected for the owner on this page: `advised` says
the assistant's answer and its option carries the Suggested pill.

## The list of projects

`ProjectsPage` is the line that opens the priorities, a search field, a filter and a tree
([narrowed as every page is](#a-pages-filter-and-its-field)):

- **The priorities** are no card of the day: `priorities` is the page's first line, over its field, a
  `DayLine` that opens the priorities' page. Its words say what and then how many projects are flagged
  ("Priorities, 4"; "Priorities" alone where none is). Where the assistant suggests a change of flag
  (another flag for a flagged project, or a flag for one that has none) its mark is the assistant's
  (`Glyph.moss`) and its `hint` says so to a screen reader. Nil in a repository with no project. A view
  draws it with `PageLines`, on the page's card and on its list's grid.

- **The filter** starts at "Needs you": a project where someone waits (for a task or for a suggestion), or
  a task is urgent, overdue or due today. "Closed with open work" is the only way to a closed project, and
  lists the ones that still hold an open task or a suggestion. A project inside another is listed where it
  passes the filter, under the nearest project above it that does.
- **The search** answers with a flat list of whole rows, each named with its path.
- **A line** (`ProjectLine`): its tile, its name (its path where it stands at the top of the list and is
  inside another), `line` ("9 open, 1 waiting"; "2 suggested" where nothing is open), and `pressing`, one
  line: what is urgent, else what was due, else what is due today, else who waits, with the task's name. A
  flag is the stripe alone and presses on nobody. A project inside another is one `compact` line: a small
  tile, its name and `line`, on one line where they fit and the counts under the name where they do not.
- **Tiles.** No two projects show the same two letters (`Words.letters`): a name's initials, else its
  first two letters, else its first letter with a later one, a digit at the last.
- **One grid, and no panel.** The list stands on the page's card, with no surface of its own, on the grid
  of every list on a card (`PaneSizes.CardList`): a flag's stripe at the card's own edge, whose room a
  row with no flag keeps, so the tiles stand on one line; then the tile's box, the words 8 points after
  it, and what ends the row in a column a whole target wide. The page of every open task, a project's
  tasks and a person's (`TaskLines`) and a list of meetings (`MeetingLines`) are on the same grid, so
  the tasks of a project's page start and end where the same tasks do on the page of every open task.
  Where a project inside another folds, every such row keeps the arrow's room, so their counts end on
  one line; an option list keeps the room of an icon the same way (`OptionListView`). A count ends its
  name's first line, whatever the name's length: a long name runs on under its own first word and the
  count stays where every row's is. Only where a word of the name is wider than the room the count
  leaves it (the narrowest phone, two levels in) does the name take the row and the count stand under
  it at the same edge, so no word is broken to keep a count beside it.

## A project's page

`ProjectPage`, in the order a view draws it, each part only where it has something:

1. `within`, its path above its name ("Redwood ›"), which opens the project it is inside, then its tile
   and name with the flag's stripe. The flag is changed from the page's bar: the button there opens the
   three options (`flag`) at the top of the page.
2. `summary`, its description, drawn as Markdown: emphasis, links that open, a record it names as that
   record's pill. Headings, lists and tick boxes are said with what a paragraph holds (`Words.blocks`). A
   description of more than four lines or 280 letters has a `brief`: its opening words, cut to four lines,
   and "Show all, 1,526 words", which opens all of it in place.
3. `filter` (Open, Done, All, with counts), where the project has a task that is done, then `tasks`:
   the first ten, each followed by its steps and ending with its `tick`. Open tasks are in the order of
   what is urgent, the owner's flags, then their dates; done ones the newest first. `empty` says so where
   there is none.
4. One line each, a hairline between them: `more` ("20 more open", opening `rest` in place), `meetings`
   ("2 meetings today", opening `coming` in place: the meetings still ahead today that a task of the
   project is tied to by its dossier, each a `MeetingLine` that opens its page), `suggested` ("1
   suggested, Lena is waiting", a button that sends `filter(.suggestedFrom(project:))` and opens the
   suggested tasks' page, narrowed to the project for that visit), `inside` ("2 projects inside", opening
   `projects` in place), and `happened` ("What happened, Thu 19 Nov", opening `timeline` in place).
5. `moss`, one line that opens the project's conversation.

## Where each thing starts

A row has its first real step, a reply is written and sent from the row, and the owner can say they are
waiting on someone for a task ([records](records.md#where-each-thing-starts-version-8) has the rules). The
core makes the content as pure functions of the day (`DayEngine`), which the day's rows and the pages are
made from, and sends nothing by itself:

| Function                                  | Answers                                                                                           |
| ----------------------------------------- | ------------------------------------------------------------------------------------------------- |
| `advice(_:)`                              | The advice read for a task: a suggestion's own; an open task's only where it was checked as an open task |
| `firstStep(_:)`                           | A task's `FirstStep`, from its advice and where a reply to it goes; nil where it has none. `stepEntry(_:of:)` is the step as the first entry of its row's menu, in the step's own words |
| `place(of:)`                              | The `TaskPlace` "Open" opens: its origin's page, else a pull request its description names         |
| `reply(_:)`                               | The `ReplyCard` of a task made from a chat message, of one judged an answer that has a place, and of a finished task that was answered from here. Nil otherwise |
| `sessionBrief(_:)`                        | The `SessionBrief`, composed from records: where the check judged `check`, and on any open task with a place |
| `opened(_:)`                              | The `OpenedMark`, where the owner went to the task's place                                         |
| `personHold(_:)`                          | Who the owner is waiting on for a task and since when, by the newest of the task's own `waiting` and `withme` corrections; nil where it is theirs |
| `holdSuggestion(_:)`                      | Who the check reads the thread as waiting on, with the line it rests on: only ever offered         |
| `holder(of:)`, `holderLine(_:)`           | Who has a task (`TaskHolder`: the owner, a person, a session), and that in words: "Waiting on Andrei since Mon 30 Nov", "In a session: Fix the flaky upload test" |
| `holding(_:)`, `waitingPeople(_:)`        | The `Holding` of an opened task: the line, "Give it to me", and "Waiting on…" with the people it offers, each named as a record names them |
| `news(_:)`, `quiet(_:)`, `back(_:)`       | Why a task the owner waits on someone for is back: something was said in its thread since ("Andrei wrote Thu 19 Nov", "Something new was said Thu 19 Nov"), or three quiet days passed (rule 8, "No answer from Andrei since Mon 30 Nov"); `back` is the first that holds |
| `away(_:)`                                | Whether a task is not with the owner now, so not in Next: they wait on someone for it and nothing brought it back, or a session has it |
| `sessionsBack`, `nextRow(_:)`             | Rule 4's sessions, the ones that asked something or ended unseen and were not put away; and one as a row of Next, whose `line` is the reason, "Asked you something Tue 1 Dec 12:29" |
| `notWithYou`, `notWithYouLine`            | The page behind "Not with you now", and its one line at the head of the page of every open task, "Not with you now, 6"; nil with nothing there |
| `looksDone(_:)`, `lookDone`               | Whether an open task's check found it done, and the owner has not said since that it is still open; and the ones offered as done under Next, which are those of them that are with the owner now (`away` keeps the rest where they are held) |
| `sentToday`                               | The close's `SentSection`; nil on a day with no receipt                                            |
| `replyTarget(_:)`, `sendTarget(_:)`       | Where a reply goes, in code and in words; and the same only where it can be sent from here         |

The app's views draw each where it stands (`apple/UI/Components/StartViews.swift`). An opened task holds,
in the order the owner acts: why it matters and its chips; "You opened this at 11:42" (`OpenedMarkView`);
who has it, with "Give it to me" (`HoldingLineView`); its description; the reply (`ReplyCardView`), or the
brief where a session is its first step (`SessionBriefView`); its steps; then its lines that open in place,
Flag, Project, When, "Waiting on…" and "Brief for a session"; and the links to what it was made from.
Nothing of it is a box inside the card, and nothing in it finishes the task: the tick that ends the title
of the opened row, and of the task's page, is Done.

**A reply's states** (`ReplyCard.state`), and what a view draws in each:

- `writing`: the `field`, with the words the core keeps. Where it can be sent, `goes` ("To Lena, direct
  message") and `send`; where it cannot, `copy`: a view copies `copy.text` (or its own field), then acts on
  `copy.button`, which opens the place (`url`) and sends the command that remembers the owner went.
  `notice` says why the last send did not go: "Lena Fischer wrote since. Not sent.", "Could not read the
  thread just now. Not sent.", "The message this answers is no longer there. Not sent.", "It took too
  long. Not sent.", "You left the app. Not sent." (the app left the front
  before the reply was with its provider), "This task was closed. Not sent.", "You are offline. Not sent,
  and nothing is queued.", or the provider's own words after "Not sent.". Under the field, `answers` (the
  other answers, below).
- `counting`: the field `locked` with the words as they go, `goes`, and `countdown`: its line, the instants
  it runs between, and `stop`, which is the same button as Send was.
- `sending`: the field locked and `sending` ("Sending…"). There is nothing to press. It lasts at most
  thirty seconds before the post, and ends as `sent`, `doubt`, or `writing` with a `notice`.
- `doubt`: no field and no Send. `doubt.line` ("This may have gone."), the words, `note`, the way to the
  thread, and what the owner may do. The way to the thread is `open` ("Open the thread"): a view opens its
  `url` and sends its command, as it acts on `copy.button`, so the core knows the owner went. `link` is
  the same address, kept for a view that draws a plain link; one that draws it in place of `open` never
  tells the core, and the two answers below then never appear.
  - at first `note` is why nobody knows, and `check` reads the thread;
  - while it is read, `checking` is true and `note` is "Looking for it in the thread…";
  - where the look came too soon after the post, `checking` stays true, `note` is "Still being checked: a
    reply can take a minute to arrive. The thread is read again then.", and there is no `check` and no
    `notGone`: the core reads again by itself;
  - where the read failed, `note` is "Could not read the thread just now." and `check` is there;
  - once the thread was read whole and late enough and does not hold it, `note` is "Looked at 11:45: your
    reply is not in the thread." and `notGone` is there, for a receipt in `unknown` alone;
  - where no look can settle it, `note` says why and `open` is the way forward (role `secondary`): "The
    thread holds more than could be read from here. Open it to look." (`check` is there too); "You wrote
    there since, and this reply cannot be told from that by its words. Open the thread to look.", with
    those messages of the owner's in `unmatched`, drawn under the note as `since` draws its lines (`check`
    is there too); "The message this answers is no longer there. Open the thread to look." (no `check`:
    no read by that message answers again); "The thread cannot be read from here. Open it to look." (no
    `check`);
  - once the owner opened the thread from the row there, `ask` is "You opened the thread at 11:46. Did
    your reply go?" and both answers are there as their own word: `went` ("It went") and `notGone` ("It
    did not go"). Never before, and only for a receipt in `unknown`;
  - where they opened it before the reply could have arrived, `note` is "A reply can take a minute to
    arrive. Open the thread again to look." and neither answer is there.
- `sent`: `sent` ("Sent at 11:43.") and `sentLink`. A task answered from here is finished, so a view
  meets this on a finished row.

`since` is nil where the thread cannot be read from its provider; otherwise its `lines` are what was said
since the ask, the oldest first, and `note` says "Reading the thread…", "Read at 11:42.", "Read at 11:42.
Only the latest are here: the thread holds more.", "Nothing was said since. Read at 11:42.", "Could not
read the thread just now." or "The message this answers is no longer there.". Where the reply goes into
the conversation, the lines hold what was said in a thread under the asked message too, in the order it
was said, and each message once. Such an ask has no thread of its own, and what was read is everything said
in the conversation since, most of it about other things (`DayEngine.replySince`): `lines` are then what was
said up to and including the owner's own first reply, and `rest` is what followed, behind `more` ("26 more
in this conversation"), which a view opens in place (`since:<task>`). Where the owner has not written there
since, nothing says where the ask's own exchange ends, and all of it is in `lines`; a thread is the ask's
own and is never folded. A person is written by their whole name the first time and by their first name
after (`ReplyCard.Line.who`). A view sends `.start(.reply(task:))` each time the row opens: the thread
is read again from the provider at that moment. A message that read shows after Send was pressed takes
the send back, whenever it answers.

**The other answers** (`ReplyCard.answers`), under the field while the state is `writing`; nil where the
repository can keep none of them. `options` is one round `OptionList`, nothing
selected until the owner picks: "Not now" (an open task alone), "Not mine", "Wrong, and why". A row's
command picks it (`.start(.answer(task:_:))`) and writes nothing. While "Wrong, and why" is the pick,
`wrong` is its field's placeholder and note, and what is typed there is the view's. `save` is enabled
once something is picked; a view sends it as `.start(.saveAnswer(task:words:))` with what was typed, as it
sends a suggested task's Save with its words. [Records](records.md#the-other-answers-under-a-replys-field)
has what each writes.

**A reply on its way is said twice by the core, and drawn once.** `PanePresentation.sends` has a
`SendLine` for every draft that is not `writing` and for every one with a `notice`: `counting` with the
same `Countdown` the card has (its Stop sends the same `start(.stop(task:))`), `sending`, and `notSent`
with the notice. A reply in `doubt` has none: nothing is on its way, and its card asks the owner. The
lines are in the order the sends began (`ReplyDraft.began`, which the ten seconds set and a send taken
back keeps), and which of them a view draws is the view's
([above](#what-a-view-keeps-to-itself)).

**The reply is drawn in the order it is used** (`ReplyCardView`): the ask (who and when where the row has
not said so, the quotation, the links); `since`; the question and the facts under the assistant's mark,
only while there is a field to write in; the field, with the microphone at its end; `notice`; `goes`, said
once, directly over what sends; and Send, the countdown, or "Sending…" in one place. The countdown is the
same button reading "Stop" over a fill that drains, with `Countdown.line(at:)` beside it. Under them the
other answers. In `doubt` the question, the facts, the field and Send are not drawn.

**A session's row** is one type in both places. In Next (`sessionsBack`) `needsYou` is true, `line` is why
it is there, `question` is what it asked and `open` is filled; the row has no tick, ends with the arrow of
what opens in place, and its first step is Open, at the session's address: the opened row's "Open the
session", and the one entry of the row's menu. On the page
(`notWithYou.sessions`) it runs: `line` says when it was last active, "Running, last active today 11:28",
and "Quiet since today 10:50" once that is more than thirty minutes old (never "Running since": its record
holds when the session was made, which is not when its run began); `last` is the end of its last answer,
and `tasks` are the open tasks it has, each with its page; a task named as the session is is not said under
it a second time. `place` names what runs it and where once, "Claude Code on studio", and not the folder
it works in. In both places it stands on the grid a task's row stands on: `place` where a task's project
is and `line` where a task's reason is (`Row.place` in Next). On the page, where its row opens nothing,
Open ends the line that says what runs it; in Next the closed row has no such button.

**A brief** is the text a session is started with, shown before anything is started: `brief`, then
`recipe` under its label where the owner keeps one; `prompt` is the two as one text, and is what is copied
and handed over. A view draws it as the content of the card it stands on and in no box: `opening` as words,
the lines `over` the quotation ("Priya asked Wed 18 Nov 15:20, in Linear:"), `quote` as the app's quotation,
`links` as the buttons every link is, then `recipe`. The marks a plain text needs (a mark before each quoted
line, an address written out) are the text's and are not drawn as words; the task's name is the card's
title and is not drawn again (`quote` is nil where the text quotes only that name). `start` opens the
host's new-session address (`url`), and is nil where the owner keeps no such address; a view copies
`prompt` for `copy`, which has no command, and then says `copied`. `note` says nothing runs until the owner
sends it there. Where `first` is false a view draws `title` as a line that opens in place to the rest.

**"Waiting on…"** (`Holding.door`) is a `Door` like Flag and When: its `value` is who the owner chose,
else who is suggested, with the Suggested pill, else "Nobody". Its rows are round and none is selected for the owner, since a tap takes
effect at once (`.start(.waitOn(task:name:))`); the row drawn filled is who the owner chose. The suggested
row says who wrote the line the reading rests on and when (`line`) and the line (`quote`). The list closes
over the choice a moment after it is made, as a page's filter does.

The page of what is not with the owner has a route, `TodayRoute.notWithYou`, which
`TodayPresentation.page(_:)` answers with `PagePresentation.notWithYou(NotWithYouPage)`: the content
`DayEngine.notWithYou` makes, drawn by `NotWithYouPageView` on the grid of a list on a card. Its line at
the head of the page of every open task opens it; no link does (`TodayLinks`).

## A task's row, its tick and its menu

The owner, 2 December, of a suggested task's row that ended with an arrow: "why can I not complete this?
what is this", and then: "on the row just have a sparkles icon and consider this a task, with the option to
long press and mark as bad suggestion/done/won't do or something".

- **A suggested task's row is a task's row.** In Next (`DayEngine.nextRow`) its glyph is the assistant's
  mark (`Glyph.moss`) and its stripe is hollow, and that is all that says it is suggested: it carries no
  pill, and a view tells a screen reader `Row.suggestedTask` as the row's value. It ends with
  `.tick(button)` as a task's does, has its first `step` as a task's has, and a tap opens it in place to its
  `SuggestedItem`: what was said, and its answers.
- **Its tick answers it "Done".** The button's command is `done(id)`, which on a task in
  `proposed` writes what that answer writes on the suggested tasks' page
  ([records](records.md#a-tasks-row-what-its-tick-and-its-menu-write)). It waits in the view's `Finishing`
  as every tick does, and the same control takes it back.
- **Nothing accepts it first.** No row, menu or opened row offers "Keep as a task". What changes a suggested
  task makes it the owner's in the same write: `setFlag`, `setProject`, `addStep`, and `setWhen` with "today"
  (`TodayWrites.edit`). Its page has the doors every task has (`TaskCard.doors`: flag, project, when) and
  the step field. Drawn alone it says by itself why the assistant would keep it (`SuggestedItem.reason`),
  which the suggested tasks' page says under that answer. Any other `setWhen` puts it off and leaves it
  suggested: it is not asked about until then (`DayEngine.asked`, which Next, "Needs you", the suggested
  tasks' page, a project's, a person's and every count read), and the page
  of every open task lists it with "Comes back Fri 20 Nov". In "Needs you" and in the Tasks tab its row ends
  with the thumbs-down, which is "Won't do", and its tick (`OpenTasksPage.Row.suggestedButtons`); a request
  for a change of a task keeps both thumbs, since it is a decision.
- **A row has no button for its first step: its menu offers it first.** The owner, 3 December, of Next's
  rows: under the task's name the project's name "takes up way too much space". The step's button and
  the project's name were what cost every row a line, and Answer and Investigate with Moss only opened the row,
  which a tap on the row does. So the closed row draws none. The step stays the row's (`Row.step`), the
  opened row is where it is taken, and the first entry of `Row.menu` is the step in its own words
  (`DayEngine.stepEntry`: "Answer Lena", "Investigate with Moss", "Open in Slack", told to a screen reader as the
  step is, `FirstStep.label`). `Row.stepEntry` is that entry. A view acts on it as the step's button did
  (`RowView.perform`): Open is all in its entry, which sends the step's command and opens its address, as
  any button does; Answer and Investigate with Moss carry neither, and the view opens the row
  (`PaneViewState.take`), or, on a row that stands open already, brings the reply or the brief into view
  (`seek`). A session's row, which is no task, offers its step alone ("Open the session").
- **The opened row's way to its place is the step.** A step that leaves the app (Open) was a button of the
  closed row that told the core the owner went, so the row stood opened when they came back. Opened, the
  row has the links to what the task was made from, and the one that goes to the step's place does what
  the step does (`SourceLinksView`, by the environment's `rowStep`, which `RowBodyView` sets): it sends the
  step's command, then opens the address. Where no link of the card goes to that place (a pull request the
  task's description names), the step is a button before the links (`TaskCardView`).
- **A long press offers the rest.** `Row.menu`, `TaskLine.menu` and `OpenTasksPage.Row.menu` are buttons
  in the order drawn (`DayEngine.rowMenu`, after a row of Next's first step), each with the command it
  sends. A view draws them as the
  system's context menu, which a right click opens on a Mac (`rowMenu`), and as the row's accessibility
  actions (`rowActions`), and acts on an entry as on any button (`PaneActions.perform`). `LooksDone.menu`, `WaitingRow.menu` and
  `SuggestedItem.menu` are the same on their lists: every list that draws a task's row. A row keeps its
  menu when it is opened, as it keeps its tick: the long press is then its title's, and what the system
  lifts is the row's closed line. One whose records are not read yet offers nothing. A row with entries is offered
  them wherever it stands, also where the field at the bottom cuts it: on an iPhone and an iPad the system
  then lifts it where it stands, over the field's place. Withholding the menu from a cut row was tried and
  taken out, since with no menu the system does not take the long press, which then fell through to the
  row's own button and opened its page.

| Entry          | On                               | Command                 | What it does                                                         |
| -------------- | -------------------------------- | ----------------------- | -------------------------------------------------------------------- |
| The first step | a row of Next that has one       | the step's own, if any  | First in the menu, in the step's own words. Open: `start(.open(task:))` and the place's address. Answer, Investigate with Moss: nothing is sent, and the view opens the row to the reply or the brief |
| Done           | an open task, a suggested task   | `done(_:)`              | The tick's own command                                               |
| Won't do       | an open task, a suggested task   | `row(task:_:)`, `wontDo` | An open task is dropped, as the plan's "Won't do" drops one; a suggested task is dismissed |
| Bad suggestion | a suggested task                 | `row(task:_:)`, `bad`   | Dismissed, and the owner's correction is kept, so the assistant suggests better. Nothing is sent to the assistant. Offered where the repository keeps corrections. The opened list's "Bad suggestion" saved with nothing typed writes the same |
| Not mine       | a suggested task                 | `row(task:_:)`, `notMine` | Dismissed, with the correction that says it was never the owner's. Offered where a correction can say why |

- **What closes the row waits as a tick does.** `TodayCommand.finishing` answers the task's own key
  (`task:<id>`) for `done` and for every `row` answer. So the row is drawn finished where it
  stands, nothing asks to be confirmed, and one control takes back whichever was chosen: while a choice
  of the menu waits, the tick's place holds that choice under its own word (`PaneViewState.ticking`), its
  outline draining around the undo arrow; once the three seconds have run, a choice that is no Done shows
  the undo arrow in a quiet box and never a filled tick (`FinishingControl.drops`), since the task was not
  done. While such a choice waits the row's own line says it ("Won't do", "Bad suggestion", "Not mine":
  `PaneViewState.choice`), where its reason stood. A screen reader hears what was marked ("Marked as won't do in three seconds. The same button
  undoes it."). Each entry, and a suggested task's tick, is told with its task (`ButtonPresentation.said`:
  "Won't do: Book the room", "Already done: Book the room"), in the menu and among the row's actions; the
  words drawn are the entry's alone. A row of the Tasks tab does the same (`IslandTaskRowAccessory`), where
  "Won't do" on a suggestion waits in the thumbs-down beside the tick.
- **What was chosen and not taken back is written**, also where the suggestion changed while it counted
  down. Given a flag meanwhile it is an open task when "Bad suggestion" or "Not mine" is written: it is
  dropped as "Won't do" drops one, and the correction is kept.
- **The page of every open task lists the suggested tasks that wait.** `DayEngine.listedTasks` is the open
  tasks and the suggested ones to answer (`toAnswer`: a verdict to keep it, `unsure`, or no check yet),
  with the ones the owner put off, and the page's groups, its count, its filter's counts and the door on Next's head ("All tasks, 86") are all
  of that list. In a group the open tasks come first. A suggested task's row there
  (`OpenTasksPage.Row.suggested`) is led by the assistant's mark, says who asked or who waits as its row
  of the suggested tasks' page does (`askedLine`), and has the tick and the menu above. `OpenTasksFilter`
  has `suggested`, which lists them alone. What the assistant would drop (`wouldDrop`) is on the
  suggested tasks' page alone, unless the owner put it off: that page does not ask about it before it is
  back. A row says that it was put off (`Row.putOff`), and the filter, the Tasks tab's counts of
  suggestions and a project's updates hold only the ones that wait for an answer (`Row.asked`).
- **Unchanged.** Next holds a suggested task only where someone waits for it, three at most; the
  suggested tasks' page answers them in groups under its one Save; and one nobody answers fades after
  seven quiet days, or as many as the owner set, unless it is pressing or its check says it still stands.

A context menu is the system's own and is not drawn in a picture: the gallery draws the row
(`start-suggested-row-…`, `start-suggested-open-tasks-…`), with a choice of the menu waiting and counted.

## Asking the assistant

What the owner says to the assistant is a conversation it remembers, and not one message at a time (the
owner, 24 November: "if I talk to it again, it doesn't know what I'm talking about"). A conversation is a
thread on the server, and the app keeps which thread each one is in.

- **A conversation's scope** (`MossSubject.scope(on:)`). Each thing has one conversation for as long as it
  lives: `task:<id>`, `project:<id>`, `person:<path>`, `meeting:<id>`. So a question about a task a week
  later follows what was said before. The day has one a day, in the owner's time zone: `day:2026-11-24`,
  where "Add or ask" and the plan's sends go. What is typed under "Bad suggestion" on a suggested task goes to that task's. An
  exchange keeps the scope it was asked in, so one sent before midnight stays in that day's.
- **Continuing it.** `State.threads` holds the thread of each scope. A question is sent into it
  (`Effect.ask(_:message:context:thread:after:)`), with the thing's record as the turn's context every time,
  so the assistant reads the thing as it is now. The server names the thread in its first line, and that
  is when it is kept: the thread a question opened is the conversation's from then on.
- **A thread that was not heard of.** With no thread kept and something asked in the scope before, the
  question names that exchange (`after`), and `Assistant.thread(of:)` reads the message's own row, which the
  server writes under the id the app chose and which names its thread. So a second question sent before
  the first one's thread arrived, or after a send whose answer was lost, opens no second conversation.
- **A thread that is gone.** The server refuses a thread it does not hold before it writes the message
  (404). The same message is then sent once more with no thread, which opens a new one.
- **A conversation another device opened** (`ChatDoor.opening`). The message that opens a conversation is
  sent under an id made from its scope alone, `today:day:2026-11-24` or `today:task:<id>`, so every device
  makes the same one. The server writes the message's row under it and the row names its thread. A device
  with no thread kept for a scope reads that row (`Assistant.opened`): where it is there, its thread is the
  conversation's; where it is not, the message being sent is the opening and goes under that id. An id taken
  between the read and the send is refused by the server, which writes nothing; the row is read again and
  the message goes into its thread under an id of its own. So a Mac continues what a phone began, and a
  device that forgot what it kept finds its conversations again. A scope that makes no legal record id opens
  nothing this way, and a thread deleted in Chat takes its opening with it: what follows is the device's own.
- **One answer at a time in a conversation.** A question asked while another in the same scope is being
  answered closes that one where it stands (the server takes the new message into the same turn, and the
  answer covers both). Conversations do not wait on each other: each is read under its own effect key.
- **Kept on the device** (`MossKept`, `today-moss.json` in the repository's folder): the threads and the
  exchanges, saved when a question is asked, answered or closed. On opening, today's conversation about the
  day is read back and no earlier day's, an exchange about a thing for thirty days, a thing's thread for
  four months after it was last asked in, and an exchange that was being answered when the app closed is
  closed with a sentence that says so. Clearing what the device kept forgets them all. Signing out does
  not: the file stays in the repository's folder with the app's other kept files (`today-windows.json`,
  `today-sources.json`, `today-day.json`), and is read back at the next sign-in to that repository. Seen on
  the simulator on 25 November; the chat's own copies are removed at a sign-out, these are not yet.

What this does not do: a conversation about a thing is not told what was said about the day, or the reverse
(both read the same records and the assistant's memories); and a conversation opened before the app sent
openings (25 November) is found by no other device.

### The day's conversation, and a thing's

The owner, 25 November: the answer over the field "is too basic. It doesn't correctly stream, it doesn't
correctly show the item", and "when I click on chat, I should see the rest of the discussion that I'm
discussing with the agent for today. So it should be a continuous thread for the whole day". So the day's
conversation is drawn by the chat's own screen, the one Substrate Chat draws a conversation with, from the
kit's `SubstrateChatUI` (`ChatSessionView`; the kit's README, "A conversation in another app").

- **The door** is `ComposerPresentation.chat`, a `ChatDoor`: the day's scope (`day:2026-11-25`), the
  assistant, the thread the scope is kept under where it has one, and the day's name ("Wednesday 25
  November"), which a thread the screen opens is named, so Chat's list says which day it was.
- **A thing's door** is `MossBox.chat`: a task, a project, a person and a meeting each have one
  conversation for as long as they live, opened from the assistant's line on their page ("Ask Moss about
  this task") with nothing sent, and named for the thing. `about` is the thing's record, which goes with
  every message sent in that conversation, so the assistant reads the thing as it is now and the transcript
  says "About" with the record under the message. A meeting's occurrence has no record: `lead` puts its
  name and time before the words sent through the door. A page holds no field for the assistant and draws
  no exchange: what was asked and answered is in the conversation, once.
- **The view** (`ComposerBar`, `DayScreen`). What is sent from the field is asked from the core with
  `addOrAsk` and answered in place, on a card over the field (`PanePresentation.answer`): the day stays
  where it is, and no screen opens because something was sent (proposal 111). The screen opens when it is
  asked for: from that card, which ends with "Open the conversation" (`ControlWords.conversation`), and from
  the button before the field, each with nothing sent. That button is the conversation's on every device,
  and where a drawing has no conversation's screen to open it puts the cursor in the field: a plus there
  said a second way to add, and there is one field. A page that covers the day draws the field at its own
  bottom, and the day under it draws none in the meantime (it keeps the field's room, so it stands where it
  was scrolled): the covered field was still found by a screen reader, a second "Add or ask" with its
  microphone and its conversation. What was asked from the field is in the day's
  thread, so the screen shows it under everything said earlier in the day. What waits to be finished is
  written first (`Finishing.flush`), so the assistant reads the day as it stands.
- **The thread is kept by the core.** The screen says the thread it opened or found with
  `chatThread(scope:thread:)`; the core keeps it in `State.threads` and on the device, as it keeps a thread
  a box's question opened. So the plan's sends, which are about the day too, go into the same thread, and
  the next opening reads the conversation from its start.
- **While the assistant cannot be reached** (`ChatDoor.sends` false: the device is offline, or the last
  question from the core did not get through) the card says so, and its words can be kept as a task
  (`addUnanswered`). Nothing typed is left unsent in a screen, and the door still opens what was said.
- **Where there is no such screen** (a drawing, a fixture scene, a test) `PaneActions.chat` is nil: the
  button before the field is Add, and the card has no way to a conversation.
- **To look at it with nothing pressed**, a debug build launched with `-SUBSTRATE_TODAY_CHAT day` opens
  the day's conversation as the day appears: how the sheet was opened on a Mac.

Not done: the app's own session is the chat's, so the chat reads the list of chats and watches it while only
one conversation is drawn.

### The conversation in a column of its own

The owner, 26 November: "update the iPhone duo and ipad versions so that duo has two columns when open, left
is the today screen, right is the chat. Ipad ideally changes based on size between one and three columns.
Today, today + chat, today + projects + chat."

This is the arrangement Settings names "The day, a page, the conversation" (`Arrangement.day`), and one of
two since proposal 111: the device chooses, and the other is [below](#next-a-page-today).

- **The rule** is `DayColumns.fit(width:height:chat:)`, from the room the window has and nothing else: one
  column under 660 points; the day and the conversation from 660 (an iPhone Duo opened, flat at 951 points
  or turned upright at 669; an iPad held upright); the day, the projects and the conversation from 1,100
  (an iPad on its side). The height it reads is the window's whole height, with what a keyboard covers, so
  a keyboard that comes up never changes the columns under the person typing. A window under 500 points
  high has no column for the conversation, and keeps the day with a page beside it from 900 points wide,
  as before. A window changes its columns as it is resized, as an iPad is turned and as a Duo is opened and
  closed.
- **The widths** are the rule's too (`chatWidth(in:)`, `sideWidth(in:)`): the conversation has a little
  under half beside the day and a little under a third of three, between 320 and 520 points; the day is
  always the widest and has what is left.
- **What each column holds.** The day's column is the pane with no field under it: the conversation's own
  field is the one field. With two columns a page covers the day, as on a phone; with three it stands in
  the middle, where the list of projects stands while no page is open. The conversation's column shows the
  day's conversation, and what a thing's line opens takes its place, with Done to close it back to the
  day's.
- **A sheet and a column are one request.** What was asked for is `DayScreen`'s `asking`: over the day as
  a sheet where the day has the window to itself, and in the column where there is one. A window that
  gains or loses the column while a conversation is open shows the same conversation the other way. The
  words a request was made with are sent once: the chat's screen takes them when it has the conversation
  to send to (`ChatScreen.make`'s `take`, the kit's `takeMessage`), and a screen made for the same request
  afterwards is handed none.
- **The day is one view in every arrangement** (`DayScreen.layout`), so it keeps how far it is scrolled and
  what is open in it when the window changes its columns. Drawn as one of two layouts, a fold or a turn put
  the day back at its top.
- **The column has one navigation stack**, the day's screen's own, for as long as the column is there, and
  the chat's screen is drawn in it with none of its own (the kit's `stack: false`). A sheet is put in a
  stack of its own. Found on an iPad: a question typed in a thing's field opened the conversation while the
  keyboard was leaving, the stack made for it kept the keyboard's room, and the chat's field stood half way
  up the column.
- **The keyboard** is taken by a conversation with nothing in it yet only where it was opened to write in
  (`ChatScreen.make`'s `writes`, the kit's `newChatTakesKeyboard`): a sheet, and a column a thing's line
  opened with no question. The day's conversation in its column leaves the keyboard down, so opening the
  app does not raise it over the day, and so does a column a question opened.
- **A conversation says what it is before its first message**: the day's is titled with the day, a thing's
  with the thing, "with Moss" under it, through the kit's `name`. It was "New Chat" with a choice of
  assistant until something was sent.
- **The conversation is a card on the day's ground.** The owner, of the first columns: "I'm not a HUGE fan of
  the right most part looking so disconnected from the other two. can we not just cut so abrupt to a white
  section and make something that blends more nicely?" It was a panel of the system's page colour from the
  window's top to its bottom, parted from the day by a hairline. The ground now lies under every column, and
  the conversation stands on it as a page beside the day does: the card's fill, corners and shadow
  (`containerBackground` gives the navigation stack the card's fill), `PaneSizes.side` from the window's
  edges and from the column beside it, and no line. It is light or dark as the ground says, with the day's
  cards, so it is dark on the closing ground whatever the system's mode; its tint stays the chat's own.
- **Every column's first card stands at one height.** The day's first card stands under its bar, so the
  page beside the day (the list of projects, or the page that was opened), the conversation's card, and a
  page that covers the day beside the conversation's column all stand under as much room: the bar's height
  as it was laid out and the gap under it, as in the other arrangement ([below](#next-a-page-today)).
  Until 3 December the bar itself was taken for the day's first surface, and the page and the conversation
  began 54 points above the day's first card. The room the system's window controls take on an iPad is left
  above every column where the window has more than one.
- **A Mac has the same columns.** `DayColumns.chatHasColumn` is true on every platform, so a Mac's window
  has the conversation's column at the same widths, each scaled by its text size, and the sheet only where
  it is too narrow for two. `EnvironmentValues.chatColumn` starts at it, and a drawing sets it
  (`GalleryTests.theDayDrawsInColumnsWithTheConversationBesideIt`, with a stand-in for the chat's screen).

Not done: a draft typed into a conversation that has no thread yet is not carried from a sheet to a column,
or back, since each is a view of its own in the chat's list of windows.

### Next, a page, Today

Proposal 111, "Width": a wide window has two arrangements, and the device chooses between them.
`Arrangement.next` is "Next, a page, Today". `Arrangement.day` is "The day, a page, the conversation",
the columns [above](#the-conversation-in-a-column-of-its-own), and nothing about them changes when it is
chosen.

- **The choice** is the device's own, kept in its defaults under `TodayArrangement` and in no record. A
  device that never chose draws `Arrangement.standard`, which is `next`. Settings draws it as one section
  of its form, "Columns", in the part that is the device's own (`SettingsPart.device`, the form's second
  part, after a Mac's text size): `ArrangementSection`, its words in `ArrangementWords`. Its two options
  are the section's own rows, each an option's mark, its name and what choosing it means, on both rows so
  the other is read before it is chosen, with no bed and no fill of their own (`ChoiceRows`); a Mac's text
  size is the same control, a row for each size (`TextSizeSection`). So a choice is drawn as the form's
  other sections are and no panel stands inside a section's. The section is drawn only where the window
  can have two columns, held as it is or turned on its side (`Arrangement.applies`, which the app's root
  works out from the room the window gives the day and hands to the sheet as `columnsApply`): an iPad, an
  iPhone Duo while it is open, and a Mac, whose window can always be made wide enough. Its footer says it
  applies where the window is wide enough for two columns. A
  tap sends the row's command, as in every option list (`settings(.choose(row:option:))` on the row
  `TodayArrangement`), and the section keeps it on the device: it is not sent to the root. The app's root
  hands the choice to the day's screen in its environment (`followingArrangement`). A drawing that names
  none gets `day`, so every picture made before there was a choice draws what it did.
- **The rule** is `NextColumns.fit(width:height:sizes:)`, and the widths at which columns appear are the
  other arrangement's: one column under 660 points, two from 660, three from 1,100, each scaled by a Mac's
  text size. A window under 500 points high has two from 900 points and never three. The rule asks
  `DayColumns.fit` as where there is a conversation to show, so the two cannot drift apart.
- **Two columns** are the day and the page column. The day is one view, as one column has it, so it keeps
  how far it is scrolled and what is open in it when a fold is opened and closed.
- **Three columns** are Next, the page column and Today. The first is the pane with `above`, `updates`
  and `next` (`PaneView(sections:)` with `PaneSection.besideToday`): the one column's order without
  Today, under the day's one bar and over the field. The last is the pane with `today`, and no
  bar. Each scrolls by itself. Going between two columns and three keeps what is selected and what is
  open, and may lose how far the day was scrolled.
- **Today's column is Today, whole.** Its head, with the door to the plan once that is saved, begins the
  column under the room the day's bar takes in the first (`PaneSectionsView.lead`), level with the head
  that leads the first column, and scrolls away with the column as the
  bar does with its own. Under it stand what yesterday left, "Earlier today", which opens in place there as
  it does in the day (the device keeps the one choice for both), and the timeline. While the calendar is
  being read, "Reading the calendar…" follows what is done in every arrangement. Nothing says where a
  thing of Today stands: it is Today's, in the day whole and in Today's own column.
- **The widths** are `NextColumns.widths(in:sizes:)`. Beside the day the page has what the conversation has
  in the other arrangement. Of three Today has a little over a quarter, between 320 and 460 points,
  and Next and the page share the rest evenly, up to 640 each. In a window wider than the three at their
  widest they stand in its middle.
- **The page column** holds what `PageColumn.of(path:selected:entries:)` says, in this order: the page
  that was opened, whatever it is (the page of every open task, the suggested tasks, a project, what is
  not with the owner); the page of the row of Next that was selected; the page of the first row of Next
  that has one (what is owed above a meeting counts as a row of Next here, and comes first:
  `PageColumn.entries(of:)` reads `PanePresentation.nextRows`; while today's plan is not saved the plan's
  row leads Next, and the plan stands there to be made); and where none has a page, the list of
  projects. A row's page is its task's
  (`Row.page`), a suggested task's too. A session's row has none, so it is no entry of the column
  (`PageColumn.entries`): a tap opens it in place where it stands, in columns as in one. A page that was
  opened has the way back to what stood there, in the bar's row above its card, and a row's page has
  nowhere to go back to. A page covers the day only in one column, as on a phone. The core is told which
  page is on the screen as ever (`opened(route)`), the first row's included.
- **A task's page holds what its opened row holds.** The page in the column is the task's own
  (`TaskPage`), and its card is the card the row opens to on a phone: why it matters, "You opened this at
  11:42", who has it with "Give it to me", the reply or the brief, its steps, Flag, Project, When,
  "Waiting on…", "Brief for a session", and Done. A reply acts from there as from the row, since every
  command of it names its task and not where it was pressed: the thread is read as the reply comes onto
  the screen (`start(.reply(task:))`), which for the row the column shows with nothing selected is as the
  day opens, and typing, Send, the ten seconds and their Stop, what is said of a send that was taken back,
  the doubt's "Open the thread" and "Copy and open" are the same views sending the same commands. A send
  that is counting is taken back when the app leaves the front (`leftFront`) whichever column its field
  is in: the ten seconds are the core's, and no column holds anything of them back.
- **A row of Next is selected, not opened in place.** Its tap comes through `PaneViewState.toggle` as every
  row's does. Where the screen says the row is one a tap selects (`selecting`, the rows of
  `PageColumn.entries`), the state selects it (`select`) and empties the path, so its page stands in the
  page column. A step that is taken in its row (Answer, Investigate with Moss), chosen from the row's menu,
  selects it the same way and asks
  its page for the part the step is taken in (`PaneViewState.take(_:in:)`, with `Row.part(of:)`): the page
  brings the reply's field with its Send, or the brief, into view (`StartPlace`), all of it where the
  column holds it, else the reply's end and the brief's first line. A page that arrives with the request
  is first seen there, and one that was standing moves to it. Open and Join leave the app as they do. The
  row's tick and its menu act where they are and select nothing: the tick is laid over the row's own
  button, not inside it ([the grid](#the-grid-a-closed-line-stands-on)), so no two targets meet. The row the owner came back to
  after "Open" is selected too (`PaneViewState.cameBack`). The row whose page stands in the column is
  drawn as selected
  (`SelectedLine`): a fill in ink alone inside its line and an outline round it, one point wide and 3:1 or
  more against the line's own surface on every ground, which move to the row selected next, and the
  row's own button says selected to VoiceOver (`EnvironmentValues.selectedRow`, which `RowView` reads).
  The fill alone was two shades from the rows around it and read as no selection. That is Next's first row
  while nothing was selected, and no row while the page is not a row's. A row behind "More that needs you"
  is one of `PageColumn.entries` too, and is selected the same way while its line is open. In the other
  arrangement the row whose page was opened beside the day is drawn as selected by the same rule.
  Everything else opens in place where it stands: a meeting of Today, what looks done, a row of
  updates, which has no page of its own.
- **What was open in place.** A row that stood open in one column is what was being read: when the window
  gains the page column its page stands there, and the row is a closed line of its list
  (`PaneViewState.inPlace`). In one column again it is open where it was.
- **The conversation is no column.** What asks for one (the button before the field, "Open the
  conversation" on an answer's card, a thing's box) opens it as a card over the last column, Today of
  three or the page of two, and Done gives the column back (`DayScreen.chatCard`). The card, and the
  navigation stack the chat's screen needs for its bar, are on the screen only while a conversation is
  open. Kept there closed, the stack was in the accessibility tree with nothing of it drawn: an element
  named "Toolbar" as large as the card's place, over the page column of an iPad held upright and over
  Today's column on its side, which told a tool that everything in that column was covered; hiding the
  stack's own views from a screen reader did not take it away. While a conversation is open the card is
  one view over whichever column is the last, so a window that goes between two columns and three keeps
  the conversation as it is, and one conversation takes another's place inside the same stack. A stack
  made while a keyboard was leaving kept the keyboard's room, and the chat's field stood half way up the
  card: so a conversation asked for with the keyboard up (the button before the field, while the field
  holds it) has its card once the keyboard has gone, which the system says, or after a moment where it
  does not (`DayScreen.card`). The day's field stands under the
  first column and steps aside while the card is open, since the conversation's own field is then the one
  field to the assistant; it is back, with what was typed in it, when the card is closed. Over the page
  column, a row that is selected and a page that is opened close the conversation: what was asked for has
  the column. In one column it is the sheet, which is light or dark as the ground under it is
  (`Ground.sheetScheme`), as Settings' sheet is.
- **Under the bar's row every column begins at one height**, whatever begins it. The day's parts stand
  under its bar, so the page's card, Today's head and a conversation's card stand under as much room: the bar's
  height as it was laid out (`PaneView.barRoom`), with whatever is said above it. A named part's head has no
  surface, so the first line of a column that a head begins stands one head lower than a card that begins
  one: the head that leads the first column (Updates', or Next's where nothing came in) and Today's in the
  last are on one line, their first lines on another, and a page's card begins on the heads' line. Where
  something stands above the named parts (what cannot wait, a meeting about to start), a card begins the
  first column, on that line. The three share one top
  line, a page's card stays where it is when a way back appears over it, and the margins are the other
  arrangement's (`PaneSizes.side` from the window's edges and from the column beside). The room the
  system's window controls take on an iPad is left above every column, not above the first alone.
- **A page's bar is the bar's row.** In a window with more than one column a page has no bar of its own
  over its card: the way back and the page's one control (a project's flag) stand in the room above the card, on the line the day's date is on, the way back's circle
  starting where the card does and the control's ending where the card ends (`PageScaffold`, told the room
  by `columnLead`; `inColumn`). So a project's page begins where every other page does. It did not: its
  flag's bar pushed its card 42 points further down, and the flag itself was hidden under the ground drawn
  over the bar's row. The row is fixed while the page scrolls under the ground there (`GroundCover`). A
  page that has the window's one column keeps its own bar, fixed at its top, as on a phone.
- **Nothing parts the columns.** A column is a scroll view, which cuts what it holds at its bounds, so a
  card's shadow stopped half way across the gutter as a straight line down the window. Each column's
  scroll view reaches as far as the cards of the column beside it and keeps what it holds where it was
  (`shadowRoom`). The room above a row's page is the page's own and scrolls away with it, as the bar does
  with the day. Under a way back the page scrolls under the window's own ground (`GroundCover`): a fill
  of the ground's top colour, which a page's bar has on a phone, shows in a column as a band with sides.
- **A Mac follows the same widths and rules**, at its text size.

`ArrangementTests` holds the choice, the rule, the widths, the page column and the selection as pure
functions, and the screen in a window that goes from three columns to two, to one and back, and from one
arrangement to the other and back, with what was selected kept. It also holds, in the pictures themselves,
that one column is the same picture in either arrangement, point for point, and that under the bar's row
every column begins at one height in both arrangements, a card on that line and a part's first line one
head lower: with a way back, with a control in the page's bar, with a
conversation open, with nothing in Next and with something that cannot wait, on an iPad both ways and in a Mac's window. And it holds where each thing starts beside the
page column: that a task's page holds what its opened row holds, that a session's row has no page and
opens in place, that a step taken in a row selects it and asks its page for the part, that Answer brings
the reply's field into view in a window that is too low to show it, that the row the owner came back to is
selected, and that what is done is Today's own line, in the day whole and in Today's column. The gallery draws both
arrangements (`arrangement-…`, [the screens](../apple/README.md#the-gallery)).

Not done: what is typed and not sent in a conversation over the page column is lost when a row is selected
there, as it is when a sheet is swiped away.

### The grid a closed line stands on

The owner, 26 November, on the list of meetings: "the alignment of all elements here is really bad, line
height, font sizes, vertical alignment etc". A task, a routine and a meeting are closed lines of one list,
and stand on one grid (`PaneSizes.DayRow`):

- **Three columns down the list.** The glyph's box starts 20 points from the surface's edge (10 after a
  flag's stripe) and is 26 wide; the words start 12 points after it, a meeting's time and a routine's as
  a task's title; what ends the line ends 16 points from the surface's other edge, a chevron's mark as
  a meeting's Join, and a tick's box, 26 points wide in a target of 44 that ends 8 points from that
  edge, a point before it: every tick's centre is one x down a list, 30 points from the edge. A
  line that stands for more and a row of updates are on the same grid: a line's mark and a project's
  tile stand in the glyph's box, and what ends them ends where a tick does.
- **Marks stand on the first line.** A glyph, a badge, a chevron and a tick's box stand at the middle of
  the first line of the words beside them, at every text size and however far the words run
  (`FirstLineMark`: an unseen letter in the words' font gives the line and its baseline). A button that
  ends a row stands there too, with no height of its own (`FirstLineControl`), so a row with a button is
  as tall as one without.
- **A closed row is its title and what stands under it.** Its title is cut at two lines of its own, and
  what is under it runs the row's whole width, under what ends the row: the title's first line keeps the
  control's room, and the control is laid over it. Its people and its steps are in its card.
- **A row of Next ends with what finishes it, and has no button for its first step.** The owner,
  2 December, of rows that ended with a button in the tick's place: "If these are tasks, why can't I mark
  them as done?", and "How can I see what project they belong to?". A task's row ends its first line with
  its tick, in the tick's column, and so does a suggested task's
  ([its tick and its menu](#a-tasks-row-its-tick-and-its-menu)); a session's, which has none, with the
  arrow of what opens in place. The first step is no button of the closed row: the opened row holds it
  and the row's menu offers it first.
- **Under a task's title is one paragraph: where it is and why it is here.** The owner, 3 December, of
  Next's rows: "I have the task name, and underneath it I have the project name, which takes up way too
  much space. Then it says 'due today'." A row was its title, a line for its project with the first
  step's button at its end, and the reason: three or four lines, seven times, on a phone always
  (`RowHead.under` said why: every row of a list one shape, and a reason never beside a button). That is
  overruled. `RowHead` now lays out one paragraph, on every list that draws a task's row with its project:
  - **The tile** of the project, at a chip's size (20 points), stands at the paragraph's leading edge,
    which is the title's, at the middle of the paragraph's first line (`FirstLineMark`, in the words'
    type). The words start 6 points after it (`PaneSizes.DayRow.tileGap`) and wrap beside it: a second
    line starts where the first line's words do, and nothing stands under the tile.
  - **The words** are one run, in the type a reason always had (`PaneSizes.Fonts.second`): the project's
    own name in ink, then the reason in the second ink. What parts them is room, a space made 6 points
    wider (`reasonRoom`), and no comma, middot or other mark; a screen reader hears "Lantern, Lena asked
    Wed 18 Nov 13:05". A session's row says what runs it and where in the project's place, with no tile.
    A step of a task says its task after its project, as its name does (`Row.project`). A row on no
    project says its reason alone, from the title's edge.
  - **One line where it fits; two at most.** The paragraph is the first of these that the row's width
    holds (`RowHead.paragraph`): all of it on one line; the name on the first line and the reason on the
    second, where each fits its line whole, so that no moment is cut in two ("Finished Tue 17" over "Nov
    23:08") and no time stands alone under its sentence (it costs no line: the paragraph was two lines
    either way); the words running on from the end of the name, where two lines hold all of them (a
    step's project and its task, then "Due today"). Past that something is cut, and the reason is the
    last thing to be (`RowHead.held`): a name longer than its line is cut at that line's end and the
    reason has the second line, so a row never says where it is and not why; a name that fits its line
    is not cut, and the reason runs on from it and is cut after the second line. At an accessibility
    text size nothing is cut.
  - **The paragraph stands 3 points under its title**, as the one line of a row with no project does
    (`plainGap`), so in a list of both every reason is one distance under its title; 10 points
    (`underTitle`) where a list's own button ends the paragraph's first line.
  - **While a choice of the row's menu waits**, the reason's place says the choice ("Lantern", then
    "Won't do"), so a paragraph of two lines may become one while it counts.
  Rows with no project to say (a routine, the plan, the wrap, a task on the page of every open task or
  on a project's page, where the project is the list's head) keep the one line under their title.
- **A list may give a task's row one button of its own**, at the end of the first line under the title,
  its edge where a tick's box ends: "Still open" under "Tasks that look done", "Give it to me" on the page
  of what is not with the owner, and a session's Open on that page, where its row opens nothing
  (`TaskRowLine.button`, `.step`). All of the paragraph stands beside the button on that line where it
  fits uncut. Where it does not, the line says where the row is, the tile and the name, cut at its end
  before it would wrap beside the button, and the reason stands under it with the row's whole width,
  from the title's edge; a row on no project has its button on that line and its reason under it. The
  head only keeps the button's room, unseen, and says where it is (`ButtonRoom`); the row lays the button
  over it, outside the row's own button, so a screen reader and a tap tell the two apart. A screen reader
  goes through a row as one group in the order the row, that button, its tick (`heardFirst`,
  `heardSecond`, `heardLast`), not in the order their frames begin, which put the tick first.
- **A title is as tall as its words.** A head given less room than it needs keeps its title's height:
  where a title gave way, the line under it was drawn over it.
- **A tick and a button under it never share a touch.** Where a list's own button ends the line under a
  title, the room under the title keeps it clear of the tick's box (`PaneSizes.DayRow.underTitle`), and
  its target hangs below its shape (`HangingTarget`), so a touch on the tick is never the button's.
- **An opened row keeps its tick.** A task's and a suggested task's: it ends the opened title's first line,
  and the button that closes the row stands beside it, at the card's top right (`RowView.ending`). So does
  a row opened in place on a list on a card (`TaskRowLine`), and a task's page ends its title with the same
  tick (`TaskPage.tick`).
- **A meeting's time and title share a baseline.** The time is the guide's Time (15 points, rounded,
  digits of one width) in the second ink, in a column 44 points wide; the title is a row's title. Where
  the title, the badges and how long until it do not fit on one line, the title keeps its place beside the
  time and runs on under its own first word, and the badges and the time left stand under it from where
  the words begin. A time is never left alone above its title. At the accessibility text sizes the time is
  the first line and the title has the whole column under it.
- **A routine's line has its time in the meetings' column.** The day has one column of times. A
  routine's row of Today carries when it is due as a field of its own (`Row.time`, written as a
  meeting's `start` is), and its closed line draws it as a meeting's line draws its start
  (`RowHead.clock`): the guide's Time in the second ink, at the words' edge, in a column at least 44
  points wide (`PaneSizes.timeColumn`), with 8 points before the name (`PaneSizes.DayRow.timeGap`), on
  the name's baseline. Down the day's list the glyphs, the times and the names are each one column, a
  routine's as a meeting's: the same words drawn as each are the same picture. A name of two lines runs
  on under its own first word. What the routine holds ("5 items", "3 of 5 logged", a dose) is the line
  under it, from the words' edge, where a meeting's second line starts; one thing with nothing to say
  of it has no such line, and is its time and its name. Its tick ends the name's first line, in the
  tick's column. At the accessibility text sizes the time is the first line, with the glyph on it, and
  the name has the whole column under it, as on a meeting's line; the tick ends the name's line, the
  second. Opened, the row is as it was: no time before its name, and one thing alone says when it is
  due under it ("At 07:35", `Row.lineWithTime`), as its line in a widget does. A row where there are no
  times has none: what is done today, what was not logged yesterday.
- **One leading edge of words down Today's list.** A line's words begin with its time, or with its title
  where it has no time: "Not logged yesterday", "Earlier today", "Reading the calendar…" and "Close the
  day" start where the times start, and not where the names after the times do. So the list has one
  leading edge of words, and a second edge, of names, only on the lines that have a time. The line that
  says now has its time in that column too (`NowLineView`), between its two rules. `TodayGridTests` reads
  it in what is drawn: a meeting's start, a routine's time and the time of the line that says now begin
  at one x, and each line with no time at the times' edge.
- **A short line stands in the middle** of the least height (56 points), with as much room above as
  below; a longer one sets its own height, with 8 points above its first line and below its last.
- **A line of two stands alike, whichever it is.** A meeting's line of more than one row of words (its
  purpose under its title, who is in it) is laid out as a row's is: its first line as tall as its words,
  and what it says under that 3 points under it, as under a row's title where a tick ends the first line.
  A routine with "4 items" between two meetings stands in its line as they do in theirs. A meeting's
  glyph had a least height of its own, a box's, which put its first line 3.5 points lower in its line
  than a routine's and its second 5 (`TodayGridTests`).
- **The whole line is its button.** A row's chevron is inside the button it stands for, and a meeting
  line's room above and below is inside its button, so a tap anywhere on the line opens it. A meeting
  line says itself to VoiceOver as one thing: its time, title, who is in it by the initials shown, how long
  until it, its line and whether the owner goes.

## Projects inside projects and a task's steps

A project can be inside a project and a task can have steps, to any depth (`parent`, tasks 6;
[records](records.md#projects-inside-projects-and-a-tasks-steps-parent) has the rules of reading and writing). A
list that is a tree is flat in the presentation, in the order drawn: each line has a `Nesting` that says which
folds it is drawn under, and a view draws it while none of them is folded (`shown(folded:)`), drawn in one step a
level, to `Nesting.deepest` (three), so a deep tree still fits a phone 320 points wide.

- **Dense.** A tree costs almost nothing over a flat list: no row gains a column or a line because it holds
  something. Each level is drawn in 20 points.
- **The fold** (`Disclosure`) is one arrow at the trailing edge of the line that holds something, the app's one
  arrow of what opens in place: down while folded, turned up while shown, in the second ink (`FoldArrow`, over
  `RowChevron`). It is the button, a whole target of its own that no other target reaches into. A task says how many
  of its steps are done as plain words under its own, "1 of 5 steps"; a project that holds projects says how many
  beside its arrow while they are folded away, "2" (`Disclosure.short`). The arrow's name says what a tap does, "Show
  steps" or "Hide steps", "Show projects inside" or "Hide projects inside", and its value is the count. On a Mac the
  right arrow key shows and the left one folds. Nothing folds from the leading side. Everything starts shown, and the
  device keeps each fold by its key (`PaneViewState.folded`).
- **A line of a tree draws no arrow right.** It opens its own page and may end with its fold's arrow
  ([An arrow says what a tap does](#an-arrow-says-what-a-tap-does)).
- **The list of projects** (`ProjectsPage`): one tree under its filter, the branch with the highest flag first,
  each project followed by what is inside it ([above](#the-list-of-projects)). A project at the top keeps its row. A
  project inside another is one compact line (`ProjectLine.compact`): a 20-point tile, its name and its counts,
  "3 open", with no line under it. Only a project at the top has a hairline above it.
- **A project's page** (`ProjectPage.projects`, behind the line "2 projects inside"): the projects under it, compact
  lines each, opening their own pages. Its tasks are its own, each followed by its steps (`TaskLine.nesting`). A step
  is one low line under its task's words: its title in the body's size, a line only where it is dated or flagged, its
  own tick in the tasks' column, and no hairline between steps.
- **An opened row of the day** holds its task's steps in its card, under the label "Steps": how many are done,
  with the fold's arrow at the end of that line, and the steps under it unless folded (`Row.steps`, which is its
  card's), as a checklist: each step's title, and its 20-point tick at the end of its line. The ticks and the
  fold's arrow stand in the column the row's own tick has while it is closed, which is the column of the ticks of
  the rows around the card: a card is inset further than a closed row, so its steps draw their column out by the
  difference (`tickOutset`). On a project's page a step's tick is under its task's the same way. Every line is at
  least a whole target tall, with no hairline between them. No two targets meet. A tick counts down and is taken
  back as every tick is; a step's words open its page. A done step is crossed out and says nothing more. A closed
  row draws no steps: it is two lines.
- **A step drawn on its own** (in the day, on a person's page, in what is done) says the task it is a step of
  under its title (`Row.context`, `TaskLine.context`: "In Triage the Vigil findings"). Its page has that task above its title
  (`TaskPage.within`), in the second ink, which opens it. A closed row of Next that names its project says the
  task after the project instead, in its paragraph (the name of `Row.project`: "Security hardening, in Triage
  the Vigil findings"), and does not draw `context` on a line of its own, where it was cut; opened, and on no
  project, the row draws `context`. A step whose task stands in Next too is no row: the task's row says the
  stronger of their reasons, a step's by the step's name (`DayEngine.merged`).
- **A task's page** lists its steps and has "Add a step" (`TaskCard.addStep`): what is typed is the view's until
  Add or Return sends `addStep(task:name:)`, and the field is empty again. Under its title an open task says why it
  matters, else when it is due as a date ("Due Wed 25 Nov", a fragment as a row's line is), and "When" does not say
  that day again: it says where the task was put ("Today", "Tomorrow, Fri 20 Nov"), and "No day yet" for one that is
  on no day. A late task's pill says its real day in the same words ("Was due Tue 1 Dec"), and is not drawn where
  the line over its card already says that day, on its page and on its opened row. A task's title ends with its
  tick (`TaskPage.tick`), at the middle of the title's first line: empty on an open task, which it finishes, and
  filled on a finished one, which it opens again. The glyph that leads the title stays a task's. Over its title it says when it was done ("Done at 11:52"),
  unless its reply says the same moment ("Sent at 11:43."). A suggested task's page says where it came from
  under its title (`SuggestedItem.origin`, a fragment: "Heard Wed 18 Nov 21:37, from a message, with Kenji"),
  once: where the line over its quoted ask says the same moment, `origin` is empty and no line is drawn for
  it (who it is with is its chip's, and where it is from its links'); and with no quotation to stand over, the
  reply's "who, when" line is not set, since the origin says it.
- **A task ticked with steps still open** closes them with it when its command is sent. The countdown is the
  task's, so one way back covers all of it.

The gallery draws them from the core's own day (`nested-…`): the list of projects unfolded and folded, a
project's page with the projects inside it and a task with its steps, the day with a task's row opened and its
steps unfolded and folded, a task's page with its steps and the field, a step's page, and choosing a task's
project from the tree, at an iPhone's size, an iPad's and a Mac's, in light and in dark, and at 320 points wide.

## The widgets' day

A home-screen widget draws a second, much smaller value: `GlanceDay`, the day at one instant, in
`TodayKit/Sources/TodayGlance/` (Foundation alone, so the widget extension links it without the kit).
`GlancePresenter` makes it from the pane the engine makes at that instant, and works nothing out a second
time: what leads is `PanePresentation.lead` (what cannot wait, else a meeting that is on or about to
start, else a routine that is due, else the first thing to act on in the order drawn: the plan while it is
not saved, the first of Next, and what yesterday left where nothing stands before it), the order is the
order of `items`, the tasks are Next's with what is owed at a meeting about to start before them, as it
stands above that meeting, and a meeting's real instants are the day's own. A row of the day
has no chips, so a task's project is read from its card. Every word a widget shows is in the value, "and 3 more" included.

| Type                             | Holds                                                                                               |
| -------------------------------- | --------------------------------------------------------------------------------------------------- |
| `GlanceTimeline`                 | `writtenAt`, the `entries` in order of `at`, and `until`, the instant past which the day is not known. `days(from:)` is what a widget draws from an instant on |
| `GlanceDay`                      | `at` (from when it holds), the date, `now`, `quiet`, `next`, `left`, `upcoming`, `tasks`, `meetings`, and `message`, which every widget says in place of the day |
| `GlanceItem`                     | One thing on one row: glyph, title, `line` (said at the row's end where there is room), a meeting's start (`time`) and end (`until`), its flag (and whether it is only suggested), its project, a live count's end, and `link` |
| `GlanceMeeting`                  | A meeting with its `start` and `end` as instants: its `time`, its end as words (`until`), its title, `note`, `live`, `off`, its place in a `pair` to choose between, and whether it `counts` |
| `GlanceTasks`, `GlanceMeetings`  | A list: `standing` ("2 of 6 tasks done", "5 meetings left"), `items`, and the sentence for none (`empty`) |
| `GlanceKind`, `GlanceWords`, `GlanceLinks` | The three widgets' kinds, names and descriptions; the fixed words; the link scheme and the day's link |

A widget has no name over its rows and no row taller than one line (the owner, 24 November: "too large
text, too little info, too much wasted space", then "avoid headers and just have single rows with icons and
priorities for each item in order"). A row is a flag's stripe, the kind's glyph, a meeting's start and end,
the title, and what ends it: a count, a note ("now", "Choose one", or "Choose" on a chain of more than two), or quietly the first of `line` and the
project that the title leaves room for. A widget draws as many rows as fit, six in a medium one and sixteen
in a large one at the default text size, and one quiet line under them where a line is left over.

What each widget draws:

- **Now and next** (`today.now`): `now`, heavier, then `upcoming` in its order. Where `next` would fall below
  the last row, the rows before it give way: one quiet row says how many ("and 4 more") and `next` is the last
  row, so the next fixed point is always in the widget. Under the rows, `left`. With nothing leading it says
  `quiet`.
- **Tasks** (`today.tasks`): each of `tasks.items`, and under them `tasks.standing`; `tasks.empty` when there
  is none.
- **Meetings** (`today.meetings`): each of `meetings.items` with its start and its end in one column, and
  what ends its row: the count where `counts`, else `note`. The one in progress is heavier, `off` is struck
  through, and the lines of a `pair` (two, or a chain of more) stand on one band. Under them, `meetings.standing`.

What `GlancePresenter` keeps to:

- **`now`** is the item whose id is `PanePresentation.lead`: a row or a meeting. With none, `quiet` is what
  Next says in its rows' place. **`next`** is the first meeting in the pane that is not on, not `off` and
  does not lead, so a meeting that leads is never said twice. **`upcoming`** is every row and every meeting
  the owner goes to, in the pane's order, without what leads; `next` is among them, in its own place. The
  rows of updates, the lines that stand for more and the line that says now are not things
  ahead, and nor is the saved plan, which is no row of the day.
- **`tasks.items`** are the pane's task rows, which are Next's, what is owed above a meeting about to start,
  and something urgent, in the order drawn.
  **`left`** and **`tasks.standing`** say how the day stands, and count over the day and never over those
  rows, which are seven at most: what is left is every task of today (`DayEngine.tasksAhead`: what the plan
  picked, what is due, what was typed or moved to today, and what cannot wait, each once), and what is done
  is the tasks done today from "Earlier today". A routine is no task. Nor is a suggested task until it is
  made one: open, it is not counted as left, and ticked "Already done" from its row it is a row of what is
  done and is not counted as done (the day's notes keep which, `DayNotes.suggestedTicked`); kept as a task
  or opened again, it is counted as any task is. What is left is never fewer than the task rows drawn
  (`tasksAhead(with:)`): before the plan is saved Next can hold more tasks than today has, and the widget
  lists no task it does not count. Where tasks are left and none is a row of Next,
  `tasks.empty` says that and not that none is left (`GlancePresenter.noTaskNow`: "2 tasks are left today.
  None is in Next."). **`meetings.items`** are in order of their start, wherever the day draws each: the lines of an
  overlap still to choose are the first, the last and what stands between them of one band (`pair`).
- **A routine** is its group and a count, as a reminder says it (`DayEngine.outsideTitle`): a dose in no group
  is "Medication" and "1 item.", and what was not logged yesterday says no more than that. No name and no dose
  of what is in a routine is in the value ([records](records.md)).
- **A count** is real: `count` and `counts` are set exactly where `MeetingRow.until` is, and the view draws the
  minutes left to the meeting's `start`, "in 12 min": a started minute counted, as `Words.until` counts it,
  and never minutes and seconds, which read as a time of day beside the real ones. On the home screen the
  system counts the minutes; `GlanceWords.count(from:to:)` is the same words at one instant, for a picture.
- **A link** is the route of the page a row opens (`TodayLinks`): `substrate-today://task/<id>`,
  `substrate-today://meeting/<id>`, `substrate-today://plan`, `substrate-today://suggested`,
  `substrate-today://tasks`, and `substrate-today://day` for everything else. `TodayLinks.route(_:)` reads one back, and answers nil, the
  day, for one it does not know.

The timeline is the day at `now`, then at each of the day's turns (`DayEngine.turns`: a run of meetings comes
near, a meeting starts or ends, a routine comes within its hour, a task moved to a time reaches it, an
unchecked urgent mark starts to interrupt, the evening and the closing of the day begin, midnight), up to
`GlancePresenter.limit` instants or the end of tomorrow. A turn that changes nothing a widget draws adds no
entry. The instant a count starts to be said is no turn: it is the day before it with the count on. A test
walks the invented day and holds the timeline to the pane at every instant between the turns, so a rule the
engine gains without a turn fails there.

## Commands

| Command                                                                                     | When                                                                                   |
| ------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| `log(row:done:)`, `logOccurrence(_:done:)`, `unlog(_:)`, `unlogRow(_:)`, `later(row:)`      | A routine row: Taken or Done, Skip, one item, an item taken back, the whole row taken back, the notification's Later |
| `answerYesterday(item:option:)`                                                             | An option of a routine not logged yesterday; it answers what is still open, at once    |
| `readUpdates`, `gotIt(project:)`, `answerNight(project:option:)`, `readNight`               | Updates: "Got it, all read" on their page; "Got it" on a project's row; "Take it" or "Not mine" on a row's question; and the night read alone, which no view sends ([below](#updates)) |
| `suggest(_:_:)`, `suggestAdvised(_:)`, `saveSuggested(_:words:)`                            | A draft pick on a suggested task, which the same pick again takes back; the assistant's answer as the draft pick of each id that has none; Save for the ids the page or one item draws that have a pick, with what was typed under "Other" |
| `filter(_:)`                                                                                | What a page lists: which open tasks, which projects, which of a project's tasks, the suggested tasks' project (for one visit of their page). It writes nothing |
| `planPick`, `planFlag`, `planOverlap`, `planSend`, `planLeft`, `planReset`, `planSave`      | The plan page: a draft until `planSave`                                                |
| `decideOverlap(_:option:)`                                                                  | An overlap outside the plan; takes effect at once                                      |
| `notRelated(meeting:link:)`                                                                 | "Not related" on a link of a meeting's dossier: the owner's correction, after the view's wait |
| `setFlag(task:_:)`, `settleFlags`, `setWhen(task:option:)`, `setProject(task:project:)`     | A task's doors; each takes effect at once. On a suggested task each but a day still to come makes it the owner's, open |
| `done(_:)`, `reopen(_:)`, `moveTo(task:option:)`                                            | A task's action, which closes its open steps with it and opens none of them again; where an unfinished thing goes. `done` on a suggested task is its answer "Already done" |
| `row(task:_:)`                                                                              | A choice of a task's row's menu (`RowAnswer`): Won't do, Bad suggestion and Not mine, each after the view's wait, as a finish ([above](#a-tasks-row-its-tick-and-its-menu)) |
| `addStep(task:name:)`                                                                       | "Add a step" on a task's page: a task under it, in its list                            |
| `urgent(task:_:)`                                                                           | Take it now, leave it here, not urgent                                                 |
| `setPriority(project:_:)`, `togglePriority(project:)`, `removePriority(project:)`           | The priorities page, and a project's own page                                          |
| `carry(task:option:)`, `saveWrap`                                                           | The wrap: a draft until `saveWrap`                                                     |
| `addOrAsk(_:)`, `addUnanswered(_:)`, `ask(_:_:)`, `closeAnswer(_:)`, `stopAnswer`           | The field and the assistant's boxes                                                    |
| `chatThread(scope:thread:)`                                                                 | The chat's screen says the thread a conversation is in: kept under its scope           |
| `send(_:)`                                                                                  | Send, under a message that is ready                                                    |
| `instruction(_:on:)`, `rewriteInstruction(_:text:)`, `settings(_:)`                         | Settings: an instruction on or off, its text, a row of the app's own                   |
| `opened(_:)`                                                                                | A page came onto the screen, by its route: sent once each time one appears. It writes nothing; a project's page has what its timeline was written from read for its links, and the suggested tasks' page lists every project again unless a project's page narrowed it in opening it |
| `start(.reply(task:))`, `start(.typed(task:text:))`                                         | A reply was opened: its thread is read live. What is typed, where a view tells the core as it goes |
| `start(.send(task:text:))`, `start(.stop(task:))`                                           | Send, which starts ten seconds and sends nothing before they end; the same button while it counts |
| `start(.check(task:))`, `start(.didNotGo(task:))`, `start(.went(task:))`                    | A reply that may have gone: looked for in its thread again; settled as not sent, or as sent, by the owner's word |
| `start(.open(task:))`                                                                       | The task's place was opened: a return point says so, never over a note. While a reply to the task may have gone, it is the owner's own look for it |
| `start(.waitOn(task:name:))`, `start(.giveToMe(task:))`                                     | "Waiting on…": the owner's word that they wait on this person for the task, written at once, for a name that was offered and no other. "Give it to me": the task is the owner's again, at once |
| `start(.stillOpen(task:))`                                                                  | "Still open": a task offered as done is not, by the owner's word, and is offered as done no more until a later check |
| `setBrief(_:_:)`                                                                            | One of the two fields about a session's brief was left with other words: the preference's property is written, and cleared where the field is empty |
| `start(.answer(task:_:))`, `start(.saveAnswer(task:words:))`                                | The other answers under a reply's field: a pick, which writes nothing, and their Save |
| `looked`, `refresh`, `foreground`, `leftFront`, `clearSaved`, `offered(_:)`, `dismissProblem`, `notificationsAsked` | The app's own. `leftFront`: the app is no longer in front, and every send not yet with the provider is taken back |

Every button and option row in a presentation already carries the command it sends, so a view rarely names
one: it sends `button.command` or `row.command`.

## What the shell wires

- **The root**: `TodayApp(cache:outbox:words:build:folder:glance:)`. Pass `folder: parts.folder`: the kinds
  found at the last sign-in are kept there, and without it the pane opens empty until the server answers.
- **The widgets' day**: `glance` is where the root hands a `GlanceTimeline`, off the main actor: a moment
  after each change that may draw the pane otherwise, once the records are read, and one that says to open
  the app as soon as the owner signs out or clears what the device kept. The shell writes it into the
  Keychain item the widget extension reads (`GlanceKeychain`, in the Keychain group the app and the extension
  share), unless the item already says the same from now on, and has WidgetKit read it again. Nil, as on a
  Mac, writes none.
- **A link**: the scene's `onOpenURL` hands the URL to `Today.open(_:)`, and the day's screen opens
  `TodayLinks.route(_:)` on its path: that page in place of whatever was open, or the day for nil.
  `substrate-today://tasks` is the page of every open task.
- **Coming forward**: the shell's `refresh` is `.foreground`, which reads again and counts as a look. A view
  that shows the pane without the app coming forward sends `.looked`.
- **Leaving the front**: the app's scene sends `.leftFront` (`Today.leftFront()`), and what "in front" is
  differs by system. On an iPhone and an iPad it is the app's phase leaving `.active`, for `.inactive` or
  for the background: `.inactive` comes first and at once, and the system may run the app for seconds
  after. On a Mac, which never suspends an app that lost the front, it is AppKit's word and no scene's
  phase: the app gave up being the active one, or no part of any of its windows can be seen. A window
  that loses focus to another window of the app is not leaving. A shell that never sends it lets a reply
  go out with nobody there.
- **Notifications**: `respond: TodayReminders.command(for:)`. The root registers the category (Taken, Skip,
  Later), plans the reminders (`TodayPresentation.reminders`) and reconciles them itself. It asks for
  permission where a reminder is first needed: on a look (`.looked`, `.foreground`) at a day that holds a
  routine still to come, or on `.notificationsAsked`. Never on a tick: the alert covered the seconds in which
  a tick is taken back.
- **The clock**: the root asks to be drawn again at `TodayPresentation.nextChange` (the next minute, or the
  moment an unchecked urgent mark starts to interrupt), so a view keeps no timer.
- **A debug session**: `TodayFixtures.state(at:)` and `TodayFixtures.present(_:at:)` make any moment of the
  invented day without a server.

## Fixtures

`TodayFixtures.all` is one named scene per moment the design draws, each made by running the root's presenter
over the invented day at a fixed time: waking (and waking where logging has stopped), the routine, before the
call, the catch-up with nothing that came in read yet, the suggested tasks (ten to answer, one of them the assistant is not sure of, and three it would drop,
one in each of its verdicts; a dismissal the assistant objects to, "Bad suggestion" picked, one answered in words, and a
backlog of over a hundred),
the plan's row and a plan draft, working at 11:30, a flag list open, projects inside projects and a task's steps
(`today-nested`, with a task typed today whose project is chosen from the tree), the interrupt, before a meeting, in a
meeting, the gap with something marked urgent and held, the same with the assistant unreachable, the evening,
the wrap, an answer in place, an empty repository, and the day that leads with Next (`TodayFixtures.next`, in
a file of its own): a full Next over a heavy day of eighty open tasks, most with no date, three of which look
done (`today-next-full`), the page of them narrowed to who is waiting (`today-next-waiting`), and a quiet day
where nothing needs the owner (`today-next-empty`). A gallery draws `fixture.app.pane`, and
`fixture.app.page(route)` for each of `fixture.routes`.

The invented day's meetings hold each shape of a dossier (`TodayFixtures.dossiers`): the 1:1 with Tomas has one
link, what is open between the two and two tasks that only name Tomas; the 19:30 call has its purpose and three
links (one arranged, one a guess, one a task), something to raise from one of them and what its invitation links;
the 20:00 sync has only what its invitation links; Henrik's is one written before dossiers were checked, which is
not drawn; and the rest have none. `today-working` names their pages.

The invented day's digests name what each item was written from (`TodayFixtures.written`: messages in
channels with a name, a direct message and a group one, mails with their thread and account, issues, pull
requests, invitations, a document, and a chat that has no page), over two days before the day itself, and
their pages are read already (`writtenPages`, made by `SourcePages` from those records). A state with
`sources` emptied is the day before any page is read.

`TodayFixtures.pages` is the pages under the loads they must hold, in a file of its own
(`TodayFixturesPages.swift`): the suggested tasks with seventy to answer across the five groups, the same with
answers chosen and narrowed to one project, and with four; thirty projects, some inside others, two closed with
work still open, under each filter; and a project with a description of 1,500 words of Markdown, thirty open
tasks, six done, steps, three suggestions and two days of what happened, beside one with nothing in it.

`TodayFixtures.starts` lays where each thing starts over the invented day, on a repository that holds
all it needs: tasks made from a direct message and from a thread in a channel, one the owner said they
are waiting on Andrei for and one whose person has been quiet since Sunday, one a check only suggests
someone for, one whose check asks for a session, one a session works on by its pull request, one made
from a mail, and one answered from here at 11:43 with its receipt; five sessions (running, waiting,
ended unseen, ended and seen, and one put away at its host); and the owner's recipe and session address.
`TodayFixtures.replyStates` names the pilot reply at each state a view draws (`reply-writing`,
`reply-counting`, `reply-sending`, `reply-withdrawn`, `reply-gone`, `reply-refused`, `reply-doubt`,
`reply-still-checking`, `reply-not-found`, `reply-cannot-tell`, `reply-your-word`) and a mail's reply
whose words are copied (`reply-copy`), each as the state the root would hold, and
`TodayFixtures.reply(_:)` is that reply's `ReplyCard`.

`TodayFixtures.glances` is the widgets' day at the moments their gallery draws: waking, the morning, the
afternoon in a meeting with two that share time still to choose between, a repository with nothing to draw a
day from, and signed out.

`NextEngine.swift` is where Next is worked out, as pure functions of the day: `says(_:of:with:)` is what a
rule says of a task, or nil where it does not hold, and a rule is added as a case of `NextRule` and its
branch there. `nextThings` is the tasks and the sessions of Next in their one order, and
`heldElsewhere(_:)` keeps out a task that is not with the owner now (`away`).
