# The seam between the core and the views

`TodayCore` makes one value, `TodayPresentation`, and takes one enum, `TodayCommand`. A view draws the first
and sends the second, and decides nothing: every word it shows is already in the presentation, in sentence
case and written to "you". The types are in `TodayKit/Sources/TodayCore/Presentation/` and compile on their
own against the kit.

## What a view keeps to itself

- **Navigation.** A path of `TodayRoute` (`priorities`, `projects`, `project(id)`, `person(id)`,
  `meeting(id)`, `task(id)`, `plan`, `suggested`, `notWithYou`). `TodayPresentation.page(_:)` answers a route with its
  `PagePresentation` each time the view draws; it is cheap and pure. One level: a page opened from a page
  takes its place. The view says which page is on the screen (`opened(route)`), and nothing else of its
  path.
- **What is open.** Which row, door, flag list, group or folded block is open is view state: the group of
  what the assistant would drop (`SuggestedPage.Dropped.id`) and a meeting's line of what only names someone
  in it (`held:<scope>`) among them, both closed until they are opened. The row whose
  `state` is `.now` (and the meeting whose `leads` is true, and the night when `leads`) is drawn open with
  no close button.
- **What is typed.** The text of "Add or ask" and of an assistant box's field, until it is sent; and what
  is typed under "Other" on a suggested task (`SuggestedItem.other`), until its Save. A view sends that Save
  as `saveSuggested(ids, words:)` with the words of those ids, whatever `words` the button's own command carries.
- **Ticks under "To raise"** on a meeting.
- **The choice between two tied meetings**, open or closed: the key `overlap:<MeetingTie.id>`.
- **What was finished a moment ago.** A command that finishes something (`TodayCommand.finishing` is not
  nil: `done`, `log(row:done:)`, `logOccurrence(_:done:)`, and `notRelated(meeting:link:)`, which is taken
  back the same way and cannot be once it is written) is not sent on the tap. The view keeps it in a
  `Finishing`: for `Finishing.countdown` (3 seconds) the control that was pressed is a countdown and the way
  back, for `Finishing.settle` (2 more) the thing is drawn finished where it stands and a tap on its tick
  still takes it back, then the command is sent. Leaving the foreground, or the screen going away, sends
  everything that waits at once. `Finishing` is a value with no clock: the view says what time it is. A
  command that takes a finish back (`reopen`, `unlog`, `unlogRow`) is sent at once.
  After a command is sent the view goes on drawing the thing finished until the presentation no longer
  holds it as something that can be finished, and while it leaves its place, so it is never seen open again
  between its command and its record.
- **Whether what is done is shown.** The header of "Earlier today" shows or hides its entries. The device
  keeps the choice across launches, and it starts shown.
- **What a project or a task holds, folded away.** A `Disclosure`'s key ("task:<id>", "project:<id>") is folded
  or not, the same wherever the record is drawn: in the day, on a project's page, on the task's own. The device
  keeps the folds across launches, and everything starts shown
  ([below](#projects-inside-projects-and-a-tasks-steps)).
- **Whether what waits is shown.** Within ten minutes of a meeting the rows of the stretch are folded into
  one line, "Morning medication, the vendor check and two more wait until you are out." (`ParkedLine`). The
  line holds the rows it folds (`rows`) and opens in place to them: a view draws them under it as rows of the
  day, each with its tick and its own way to open, so a routine is logged and a task ticked in the minutes
  before the meeting. It starts closed. (The owner, 24 November, with the line circled: "I missed saving my
  skincare and some medication and now I can't see and change them." The rows were folded and the line did
  not open.)

- **A reply's field, its ten seconds and the clipboard.** What is typed into "Your reply" may stay the
  view's until Send, which then carries it (`.start(.send(task:text:))`), or be told to the core as it is
  typed (`.start(.typed(task:text:))`); either way the core keeps it, so a withdrawn send has its words.
  The ten seconds are the core's: a view draws how much of `ReplyCard.Countdown.began` to `ends` is left
  and sends nothing when they end. The core holds no clipboard: for "Copy and open" and "Copy the brief" a
  view copies the text the presentation hands it ([below](#where-each-thing-starts)). What is typed under
  "Wrong, and why" is the view's until that list's Save, which then carries it
  (`.start(.saveAnswer(task:words:))`).

- **How it moves.** A view draws every change of the presentation as a move and not a cut: an item of the
  day keeps one place whatever it is drawn as (`PaneItem.id`), so the row that becomes the current item is
  the same row growing, and what is finished leaves while the rest closes up. The core says nothing about
  motion but one fact: `TodayPresentation.writing` is true while an answer from the assistant is arriving a
  few words at a time, and the view then draws each change at once.

A task's flag is changed in its opened row (the card's Flag door); a closed row has no flag control. When
that list is closed, or the card is, the view sends `settleFlags`, so the order follows the flags only then.

## Presentation types, and what each draws

| Type                                                         | Draws                                                                                                   |
| ------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------- |
| `TodayPresentation`                                          | The root: `pane`, `page(_:)`, the kit's notices, problem, settings, storage and about, and `writing`    |
| `PanePresentation`                                           | The day: `strip`, `items` in the order drawn, `ground`, `composer`, `answer`                            |
| `PaneItem`                                                   | One thing in the timeline: night, earlier, happening, row, meeting, parked, unfinished, note            |
| `ParkedLine`                                                 | What waits while a meeting leads: the things in bold (`what`), the rest of the sentence, and the `rows` it folds, which it opens to |
| `StripPresentation`, `StripEntry`                            | The strip: title, date, the flagged projects, "All projects" and the edit icon button. An entry inside another project says so under its name (`context`, "In Home") |
| `NightPresentation`, `NightItem`, `NightDecision`            | The night: one line folded; open, by project, with "Got it"                                             |
| `EarlierPresentation`                                        | "Earlier today": a header with a count, and its `entries` in one order by when they happened: a `row` for what was finished (`Row.State.done`: crossed out, its filled tick takes it back), a `meeting` that ended (`MeetingRow.ended`: dimmed), a `line` for bookkeeping |
| `HappeningPresentation`, `HappeningGroup`, `HappeningItem`   | What is happening: the closed line; open, every project with its lines, flagged first, nothing folded. A line says where it came from (`source`: "Slack, #api-reliability.") and carries its `links` |
| `TimelineLine`                                               | One line of a timeline, the night's or a project's: a clock time (`time`, "08:23", never a day), who, what happened, and the `links` to what it was written from |
| `MarkedBlock`                                                | Something marked urgent and held back: who marked it and its options                                    |
| `Row`, `RowBody`                                             | A row of the day, closed (a line) or open (its body); `Row.Trailing` is what ends the closed line. `.tick(button)` ends a task's and a routine's: open it finishes the thing, filled (role `primary`, on a row whose `state` is `.done`) it takes that back. The view draws a tick as a box, never a ring, which is an option's mark: empty while the thing is open, with a small ring in it where the button's `part` says some of it is logged (a routine with two of its five items logged: 0.4), its outline draining around the undo arrow while the finish counts down, and filled with the tick once it is finished. `.page(route)` draws no arrow: every line can be tapped, and a tap on this one opens the page; `.opens` ends with the arrow of what opens in place, right while closed and turned down while open. A closed row says `line`, or `opening` where it has no line: the opening words of what the open row shows in full, which an open row leaves out |
| `RoutineCard`                                                | A routine row, open: its items each with a tick, All taken or All done, Skip beside it, a line if stale |
| `YesterdayCard`                                              | What was not logged yesterday: each routine with the lines it left, a tick on each, and its option list |
| `SuggestedItem`                                              | One suggested task wherever it is drawn: `save` set when drawn alone, `other` while "Other" is the pick, `told` once the owner answered it in words. From the assistant's check: `proof`, the sentence that makes it the owner's, drawn as a quotation where `quote` does not hold it; `waiting`, who waits and since when; `evidence`, what an advice to drop it rests on (the task it repeats as a line, or links to the record that settles it) under its label; `doubt`, "Moss is not sure: …", where the check could not tell whose it is or whether it was done, and then no option is selected or marked Suggested |
| `PageRowCard`                                                | What a row that opens a page holds where it leads: one line and one button ("Open the plan", "Open the suggested tasks") |
| `OverlapCard`, `MeetingTie`                                  | An overlap's options; and what ties the lines of two meetings that share time ([below](#two-meetings-that-share-time)) |
| `MeetingRow`, `MeetingCard`                                  | A meeting as a line, whose `line` is its purpose or nothing, and in full: what its dossier holds, in order ([below](#what-belongs-on-a-meeting)) |
| `MeetingCard.Related`, `MeetingCard.Held`                    | One record that bears on a meeting, with its pill, `inferred`, title, date, quote, why, the way to it and "Not related"; and the closed line of what only names someone in it, with the task lines it opens to |
| `TaskCard`, `Door`, `TaskLine`                               | A task open (chips, `details`, doors for Flag, Project and When, Done, the assistant's box); a task as a list line. `details` is all of the description, in the day as on the task's page; `brief`, set only on the current item with a long one, is its opening words and the two words of the button that shows all of it in place and puts it back |
| `UrgentCard`                                                 | What cannot wait, in its three states (open, chosen, unchecked)                                         |
| `UnfinishedCard`                                             | The assistant asks where something flagged High goes                                                    |
| `WrapCard`                                                   | The end of the day save card. It lists no suggested task: `unanswered` is one line that says how many wait, and `answer` opens their page |
| `MossBox`, `AnswerCard`                                      | The assistant's box about one thing, and one exchange with it as it arrives. Its exchanges are the thing's conversation, the ones kept from earlier days included ([Asking the assistant](#asking-the-assistant)) |
| `ComposerPresentation`, `ChatDoor`                           | "Add or ask", and the day's conversation as the chat's own screen opens it ([below](#the-days-conversation-and-a-things)) |
| `PagePresentation`                                           | One of: `PrioritiesPage`, `ProjectsPage`, `ProjectPage`, `PersonPage`, `MeetingPage`, `TaskPage`, `PlanPage`, `SuggestedPage`, `MissingPage`, `NotWithYouPage` |
| `Nesting`, `Disclosure`                                      | Where a line of a tree stands: the folds it is drawn under (`under`), its depth and its `indent`, and the fold of what it holds, with its count ("2 of 5 steps") and its names ("Show steps", "Hide steps") |
| `Steps`, `Step`, `StepField`                                 | A task's steps where the task is drawn (a closed row's, its card's, its page's): the fold, and each step with its tick; and "Add a step" on its page |
| `ProjectPage.TimelineGroup`, `TimelineGroup.Section`         | A project's timeline: one group a day, whose `label` says the day once, and in it one section for each place its lines came from, with that place as its `source` ([below](#a-projects-timeline)) |
| `SuggestedPage`, `SuggestedPage.Group`                       | The suggested tasks as a page: one save card for each project, six of a group drawn until `more` is pressed |
| `SuggestedPage.Dropped`                                      | What the assistant would drop, after every group: its title ("Moss would drop 18 suggestions"), the items with their project said, six until `more`, and its own Save. No option of an item starts selected: the assistant's is marked Suggested, and the Save counts and writes only what the owner chose. A view draws it closed until it is opened |
| `PlanPage.Left`                                              | A task yesterday left, the first section of the plan page: its own list, nothing selected until chosen  |
| `OptionList`, `OptionRow`                                    | The one control for a choice. `mark` round or square; a row's tap sends `command`                       |
| `ButtonPresentation`, `SaveRow`, `ReadyMessage`              | A button (`command`, `opens` or `url`); the end of a save card; a message ready with its own Send. An icon button with the `done` glyph is a tick, and its `part` is how much of what it finishes is logged already |
| `FlagControl`                                                | A flag where it can change: the stripe, the word, the three options, and `open` when drawn open         |
| `Flag`, `Stripe`, `Glyph`, `Tile`, `Badge`, `Icon`, `Pill`   | The marks: flag stripe (hollow when suggested), kind glyph, project tile, person badge, pill            |
| `Chips`, `ProjectChip`, `PersonChip`, `StaleNote`, `Ground`  | Chips under a title, the stale pill with its sentence, the six grounds                                  |
| `WrapLabels`, `MeetingLabels`, `PageLabels`, `ControlWords`  | The fixed words: the label over each part of a card or page, and each icon button's name                |
| `MossSettings`                                               | Settings, "How Moss behaves": each standing instruction with a switch and its text to edit              |
| `FirstStep`, `TaskPlace`                                     | A task's first real step (`answer`, `session`, `open`, `none`), and its place outside the app ([below](#where-each-thing-starts)) |
| `ReplyCard`                                                  | A reply, opened: the `ask` as a quotation, `question`, `since` (the thread since the ask, read live), `facts`, the `field`, where it `goes`, and how its send stands (`state`) |
| `ReplyCard.Countdown`, `.CopyAndOpen`, `.Doubt`              | The ten seconds and their Stop; the words for the clipboard and the place to open; a reply that may have gone, with "Check the thread", "Open the thread", what the owner wrote there that a look could not tell from it, and the answers "It went" and "It did not go" |
| `ReplyCard.Answers`, `ReplyAnswer`                           | The other answers under the field (Not now, Not mine, Wrong and why): one `OptionList` of round rows, the field "Wrong, and why" opens to, and their Save |
| `SessionBrief`                                               | The brief for an agent session: the checker's words, the owner's `recipe` under "Added to every brief", "Start a session" and "Copy the brief" |
| `OpenedMark`                                                 | "You opened this at 11:42", and whether it is the place opened last from this device                    |
| `SessionRow`, `WaitingRow`, `NotWithYouPage`                 | An agent session wherever it is drawn; a task the owner is waiting on someone for; the page of what is not with the owner, with its two groups |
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
7. `join` and the event's own page (`links`), then `checked`, the quietest line, and the assistant's box.

`DayEngine.tasks(of:)` is the only way a task is tied to a meeting anywhere else (a project's "Coming up",
the plan's "Meetings today"): the tasks its dossier's links name and the ones `between`.

## Two meetings that share time

They are two `PaneItem.meeting` lines like any other, one under the other, each with a `MeetingRow.tie` that
names the overlap and the other meeting. Nothing is drawn around them and nothing between them.

- **No choice yet** (`tie.toChoose`): one band marks both, the second says `tie.ask` ("These two overlap.
  Choose one."), neither says a line of its own, and the pair has one chevron, at the top right of the band.
  A tap on either opens the options (`MeetingRow.card.overlap`) under the second line, in place.
- **A choice** sends `decideOverlap` at once. The chosen option is seen filled, then the view closes the
  options by itself. The meeting the owner does not go to is `off`: struck through, with nothing under it.
- **Afterwards** the line the owner goes to opens its own card, which holds the overlap and its options. A
  tap on the struck line opens the options under the two again.
- Where one of the two leads the day, or is open as its card, that card holds the options and the other is
  a plain line (`tie.otherLeads`, or the view's own open state).

`MeetingRow.until` is set on the next fixed point only within the hour before it: hours ahead, its time says
enough.

## What a thing was made from: its links

`TaskCard.links`, `UrgentCard.links`, `SuggestedItem.links`, `MeetingCard.links`, `HappeningItem.links` and
`TimelineLine.links` are `SourceLink`s: buttons that leave the app. A view draws each as a small button with its `title` and the arrow of a link
that opens elsewhere, names it aloud with its `label`, and opens its `url` on a tap. On a task they stand
beside "Done"; on a suggestion under the line that says when it was heard.

- `source`: the record's page where it came from, titled by the place ("Slack", "Gmail", "Linear",
  "GitHub", "Google Docs", else the host). Present once the root has read that page
  ([records](records.md#where-a-task-came-from-its-links)). Where the place is said in words right above
  the buttons (a timeline section's "Slack, #api-reliability", a line's "Gmail."), the title is "Open" and
  the place is not said a second time; the `label` is "Open in Slack" either way.
- `record`: the record itself in the server's console, which a browser opens. Present whenever the thing
  names what it was made from and the server is known.

A thing made from nothing (a task the owner typed) has no links. A meeting has its event's own page in its
calendar. `MeetingCard.Related.links` is the one way out to what a dossier's link quotes: the address the
link holds, else its page at the source where that is read, else the record. `SuggestedItem.Evidence.links`
are the two links of the record an advice rests on.

A line written from a digest's item has the same two: `HappeningItem.links` in what is happening, and
`TimelineLine.links` on the night's lines and on a project's timeline. They are the links of the first
record the item names in `sources`, its thread's opener. The record link is there at once and the source
link once that record's page is read, so a line may gain its first button a moment after it is drawn. A view
draws them as one row under the line's words, in the words' column and not under the time, lower and
quieter than a card's (`SourceLinksView(quiet:)`): there is a pair under every line. A line written from no
record (a meeting ahead, a task the owner finished, an item that names no source) has none.

**Where a line came from, in words** (`SourcePages.label`, `Day.source(of:)`): the place, then what the
source is inside it. The place is known from the record's kind before anything is read (Slack, Gmail,
Google Calendar, Linear, GitHub, Notion), else it is the read page's own name (a file in a drive is "Google
Docs" by its address). What it is inside the place is `SourcePage.group`, known once the page is read: a
Slack message's channel as "#name", "direct message" or "group message". So a line says "Slack" first and
"Slack, #api-reliability" once read. It is joined with a comma, and nothing in the app joins facts with a
middot. `HappeningItem.source` is that label as a sentence ("Slack, #api-reliability."), and what something
marked urgent says there stays as it was.

## A project's timeline

`ProjectPage.timeline` is drawn as headings and lines, in this order:

- **One group a day, and its day said once.** "Coming up" (the meetings still ahead whose dossier ties a
  task of the project to them), "Today" (since waking), "Overnight" (the night before it), "Yesterday", and a date for anything
  older, "Tuesday 17 November". No line says a day: `TimelineLine.time` is a clock time alone, and it is
  read under its group's label.
- **Overnight is one night.** It starts at the last look of the day before where that was in its evening
  (`DayEngine.timelineNightFrom`). A last look after midnight leaves it starting at midnight, and one longer
  ago than 16:00 of the day before leaves it starting there, so what an owner who was away finds under
  "Overnight" is one night's lines, and each day before it has its own group.
- **Inside a day, one section for each place its lines came from.** `Section.source` is the label above
  ("Slack, #api-reliability", "Gmail"), said once over the section's lines. All of one source's lines in a
  day are one section, the newest line first. A day with one source still says it.
- **What was written from no record has no label and stands first in its day**, directly under the day's
  name: a task the owner finished, an item that names no source. After a labelled section it would read as
  more of that one. The labelled sections follow in order of each one's newest line.

A view draws the group's label as a heading, each section's `source` as a quiet line, and each line with its
time in the time column and its links under its words (`ProjectTimelineView`). It is one list of headings
and lines whose ids hold: a line is named by when it happened, so one that arrives moves the others, and a
line whose source was just read moves under its new label.

When a page comes onto the screen the view sends `opened(route)` once. For a project's page the root then
reads what its timeline was written from, a few records at a time, the newest lines first
([records](records.md#where-a-task-came-from-its-links)); until a line's record is read it has the record
link alone and its section says the place with no channel.

## Where each thing starts

A row ends with its first real step, a reply is written and sent from the row, and a task can be with
someone else ([records](records.md#where-each-thing-starts-version-8) has the rules). This part of the
core makes the content and sends nothing by itself. It draws no row and no page: the day and the pages
call these, each a pure function of the day (`DayEngine`):

| Function                                  | Answers                                                                                           |
| ----------------------------------------- | ------------------------------------------------------------------------------------------------- |
| `firstStep(_:)`                           | A task's `FirstStep`, from its advice and where a reply to it goes                                 |
| `place(of:)`                              | The `TaskPlace` "Open" opens: its origin's page, else a pull request its description names         |
| `reply(_:)`                               | The `ReplyCard` of a task made from a chat message, of one judged an answer that has a place, and of a finished task that was answered from here. Nil otherwise |
| `sessionBrief(_:)`                        | The `SessionBrief`, where the checker wrote a brief                                                |
| `opened(_:)`                              | The `OpenedMark`, where the owner went to the task's place                                         |
| `holder(of:)`, `holderLine(_:)`           | Who has a task (`TaskHolder`: the owner, a person, a session), and that in words for its row: "With Andrei since Mon 30 Nov", "In a session: Fix the flaky upload test" |
| `away(_:)`                                | Whether a task is not with the owner now, so not in Next: a person has it and has not been quiet for three days, or a session has it |
| `quiet(_:)`                               | Rule 8's reason line, "No answer from Andrei since Mon 30 Nov", once the person has been quiet for three days |
| `sessionsBack`                            | Rule 4's rows: the sessions that asked something or ended unseen, each a `SessionRow` whose `line` is the reason, "Asked you something Tue 12:29" |
| `notWithYou`, `notWithYouLine`            | The page behind "Not with you now", and its one line, "Not with you now, 6"; nil with nothing there |
| `sentToday`                               | The close's `SentSection`; nil on a day with no receipt                                            |
| `replyTarget(_:)`, `sendTarget(_:)`       | Where a reply goes, in code and in words; and the same only where it can be sent from here         |

**A reply's states** (`ReplyCard.state`), and what a view draws in each:

- `writing`: the `field`, with the words the core keeps. Where it can be sent, `goes` ("To Lena, direct
  message") and `send`; where it cannot, `copy`: a view copies `copy.text` (or its own field), then acts on
  `copy.button`, which opens the place (`url`) and sends the command that remembers the owner went.
  `notice` says why the last send did not go: "Lena Fischer wrote since. Not sent.", "Could not read the
  thread just now. Not sent.", "The message this answers is no longer there. Not sent.", "It took too
  long. Not sent.", "The app was away when the ten seconds ended. Not sent." (the app left the front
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
was said, and each message once. A view sends `.start(.reply(task:))` each time the row opens: the thread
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

**A session's row** is one type in both places. In Next (`sessionsBack`) `needsYou` is true, `line` is why
it is there, `question` is what it asked and `open` is filled. On the page (`notWithYou.sessions`) it
runs: `line` is "Running since Thu 11:20", `last` is the end of its last answer, and `tasks` are the open
tasks it has, each with its page.

**A brief**: `brief`, then `recipe` under its label where the owner keeps one. `start` opens the host's
new-session address (`url`), and is nil where the owner keeps no such address; a view copies `prompt`
for `copy`, which has no command. `note` says nothing runs until the owner sends it there.

The page of what is not with the owner has a route, `TodayRoute.notWithYou`, which
`TodayPresentation.page(_:)` answers with `PagePresentation.notWithYou(NotWithYouPage)`: the content
`DayEngine.notWithYou` makes. No link opens it (`TodayLinks`), and the app's page view draws nothing for
it yet.

## Asking the assistant

What the owner says to the assistant is a conversation it remembers, and not one message at a time (the
owner, 24 November: "if I talk to it again, it doesn't know what I'm talking about"). A conversation is a
thread on the server, and the app keeps which thread each one is in.

- **A conversation's scope** (`MossSubject.scope(on:)`). Each thing has one conversation for as long as it
  lives: `task:<id>`, `project:<id>`, `person:<path>`, `meeting:<id>`. So a question about a task a week
  later follows what was said before. The day has one a day, in the owner's time zone: `day:2026-11-24`,
  where "Add or ask" and the plan's sends go. "Other" words on a suggested task go to that task's. An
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
  conversation for as long as they live, opened from the assistant's box on their page and named for the
  thing. `about` is the thing's record, which goes with every message sent in that conversation, so the
  assistant reads the thing as it is now and the transcript says "About" with the record under the
  message. A meeting's occurrence has no record: `lead` puts its name and time before the words sent
  through the door. In the box, the field and the suggested questions open the screen with those words
  sent, and the button before the field opens it with nothing sent; what was answered in place before
  stays drawn in the box.
- **The view** (`ComposerBar`, `DayScreen`). What is sent from the field opens the screen over the day with
  those words sent, under everything said earlier in the day; the button before the field opens it with
  nothing sent. What waits to be finished is written first (`Finishing.flush`), so the assistant reads the
  day as it stands.
- **The thread is kept by the core.** The screen says the thread it opened or found with
  `chatThread(scope:thread:)`; the core keeps it in `State.threads` and on the device, as it keeps a thread
  a box's question opened. So the plan's sends, which are about the day too, go into the same thread, and
  the next opening reads the conversation from its start.
- **While the assistant cannot be reached** (`ChatDoor.sends` false: the device is offline, or the last
  question from the core did not get through) what is typed is asked from the core with `addOrAsk` and
  answered in place, where its words can be kept as a task. Nothing typed is left unsent in a screen, and
  the door still opens what was said. The next answer that arrives sends the field's words to the screen
  again.
- **Where there is no such screen** (a drawing, a fixture scene, a test) `PaneActions.chat` is nil: the
  button before the field is Add, and what is sent goes to the assistant from the core with `addOrAsk`, as
  before, and is answered in place.
- **To look at it with nothing pressed**, a debug build launched with `-SUBSTRATE_TODAY_CHAT day` opens
  the day's conversation as the day appears: how the sheet was opened on a Mac.

Not done: the app's own session is the chat's, so the chat reads the list of chats and watches it while only
one conversation is drawn.

### The conversation in a column of its own

The owner, 26 November: "update the iPhone duo and ipad versions so that duo has two columns when open, left
is the today screen, right is the chat. Ipad ideally changes based on size between one and three columns.
Today, today + chat, today + projects + chat."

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
  day's conversation, and what a thing's box opens takes its place, with Done to close it back to the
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
  (`ChatScreen.make`'s `writes`, the kit's `newChatTakesKeyboard`): a sheet, and a column a thing's box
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
- **Every column's first card stands at one height** (`PaneSizes.columnTop`): the strip, the projects beside
  the day and the conversation. The strip had stood 10 points under a page's card, by the gap an empty
  stack of notices took above it; the day's screen now puts notices there only when there is one.
- **A Mac keeps the sheet.** `EnvironmentValues.chatColumn` is false there (`DayColumns.chatHasColumn`):
  its columns are the day and a page, and a conversation stands over the day, as before. A drawing sets it
  to draw the columns (`GalleryTests.theDayDrawsInColumnsWithTheConversationBesideIt`, with a stand-in for
  the chat's screen).

Not done: a draft typed into a conversation that has no thread yet is not carried from a sheet to a column,
or back, since each is a view of its own in the chat's list of windows; the Mac's window has no column for
the conversation.

### The grid a closed line stands on

The owner, 26 November, on the list of meetings: "the alignment of all elements here is really bad, line
height, font sizes, vertical alignment etc". A task, a routine and a meeting are closed lines of one list,
and stand on one grid (`PaneSizes.DayRow`):

- **Three columns down the list.** The glyph's box starts 20 points from the surface's edge (10 after a
  flag's stripe) and is 26 wide; the words start 12 points after it, a meeting's time as a task's title;
  what ends the line ends 16 points from the surface's other edge, a chevron's mark as a tick's box.
- **Marks stand on the first line.** A glyph, a badge, a chevron and a tick's box stand at the middle of
  the first line of the words beside them, at every text size and however far the words run
  (`FirstLineMark`: an unseen letter in the words' font gives the line and its baseline).
- **A meeting's time and title share a baseline.** The time is the guide's Time (15 points, rounded,
  digits of one width) in the second ink, in a column 44 points wide; the title is a row's title. Where
  the title, the badges and how long until it do not fit on one line, the title keeps its place beside the
  time and runs on under its own first word, and the badges and the time left stand under it from where
  the words begin. A time is never left alone above its title. At the accessibility text sizes the time is
  the first line and the title has the whole column under it.
- **A short line stands in the middle** of the least height (56 points), with as much room above as
  below; a longer one sets its own height, with 10 points above and below its words.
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
  arrow of what opens in place: right while folded, turned down while shown, in the second ink (`FoldArrow`, over
  `RowChevron`). It is the button, a whole target of its own that no other target reaches into. A task says how many
  of its steps are done as plain words under its own, "1 of 5 steps"; a project that holds projects says how many
  beside its arrow while they are folded away, "2" (`Disclosure.short`). The arrow's name says what a tap does, "Show
  steps" or "Hide steps", "Show projects inside" or "Hide projects inside", and its value is the count. On a Mac the
  right arrow key shows and the left one folds. Nothing folds from the leading side. Everything starts shown, and the
  device keeps each fold by its key (`PaneViewState.folded`).
- **No arrow says "opens".** Every row can be tapped, so a line that opens a page (a project, a task, a step, a
  meeting, a group's head) ends with nothing, or with its fold's arrow.
- **The list of projects** (`ProjectsPage`): the flagged ones at the top first, in flag order, then "Other
  projects", each followed by what is inside it. A project at the top keeps its row, and says nothing where nothing
  is on today. A project inside another is one compact line (`ProjectLine.compact`): a 20-point tile, its name and
  its tally, "0/1" (`Tally`, said "0 of 1 done"), with no line under it. Only a project at the top has a hairline
  above it.
- **A project's page** (`ProjectPage.projects`, labelled "Projects inside"): the projects under it, compact lines
  each, opening their own pages. Its tasks are its own, each followed by its steps (`TaskLine.nesting`). A step is one
  low line: a 20-point glyph, its title in the body's size, a line only where it is dated or flagged, and no hairline
  between steps.
- **A closed row of the day** with steps says how many are done under its chips, with the fold's arrow at the end
  of that line, under the row's tick, and the steps under it unless folded (`Row.steps`, which is its card's), as a
  checklist: each step's 20-point tick under the task's words in a column a whole target wide and tall, its title
  after it, every line at least a whole target tall, no hairline between them. No two targets meet. A tick counts down and is taken back as every tick is;
  a step's words open its page. A done step is crossed out and says nothing more. The open card holds the same under
  the label "Steps".
- **A step drawn on its own** (in the day, on a person's page, in what is done) says the task it is a step of
  under its title (`Row.context`, `TaskLine.context`: "In Triage the Vigil findings"). Its page has that task above its title
  (`TaskPage.within`), in the second ink, which opens it.
- **A task's page** lists its steps and has "Add a step" (`TaskCard.addStep`): what is typed is the view's until
  Add or Return sends `addStep(task:name:)`, and the field is empty again.
- **A task ticked with steps still open** closes them with it when its command is sent. The countdown is the
  task's, so one way back covers all of it.

The gallery draws them from the core's own day (`nested-…`): the list of projects unfolded and folded, a
project's page with the projects inside it and a task with its steps, the day with a task's steps unfolded and
folded, a task's page with its steps and the field, a step's page, and choosing a task's project from the tree,
at an iPhone's size, an iPad's and a Mac's, in light and in dark, and at 320 points wide.

## The widgets' day

A home-screen widget draws a second, much smaller value: `GlanceDay`, the day at one instant, in
`TodayKit/Sources/TodayGlance/` (Foundation alone, so the widget extension links it without the kit).
`GlancePresenter` makes it from the pane the engine makes at that instant, and works nothing out a second
time: what leads is `PanePresentation.lead`, the order is the order of `items`, and a meeting's real instants
are the day's own. Every word a widget shows is in the value, "and 3 more" included.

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
the title, and what ends it: a count, a note ("now", "Choose one"), or quietly the first of `line` and the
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
  through, and the two of a `pair` stand on one band. Under them, `meetings.standing`.

What `GlancePresenter` keeps to:

- **`now`** is the item whose id is `PanePresentation.lead`: a row, a meeting, the night. **`next`** is the
  first meeting in the pane that is not on, not `off` and does not lead, so a meeting that leads is never said
  twice. **`upcoming`** is every row and every meeting the owner goes to, in the pane's order, without what
  leads; `next` is among them, in its own place. The saved plan's row is not a thing ahead. The rows a `parked` line folds while a meeting leads are
  still listed, in the engine's order.
- **`tasks.items`** are the pane's task rows, and something urgent, in its order; `standing` counts the tasks
  done today from "Earlier today". A suggested task and a routine are not tasks.
- **A routine** is its group and a count, as a reminder says it (`DayEngine.outsideTitle`): a dose in no group
  is "Medication" and "1 item.", and what was not logged yesterday says no more than that. No name and no dose
  of what is in a routine is in the value ([records](records.md)).
- **A count** is real: `count` and `counts` are set exactly where `MeetingRow.until` is, and the view draws the
  minutes left to the meeting's `start`, "in 12 min": a started minute counted, as `Words.until` counts it,
  and never minutes and seconds, which read as a time of day beside the real ones. On the home screen the
  system counts the minutes; `GlanceWords.count(from:to:)` is the same words at one instant, for a picture.
- **A link** is the route of the page a row opens (`TodayLinks`): `substrate-today://task/<id>`,
  `substrate-today://meeting/<id>`, `substrate-today://plan`, `substrate-today://suggested`, and
  `substrate-today://day` for everything else. `TodayLinks.route(_:)` reads one back, and answers nil, the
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
| `readNight`, `gotIt(project:)`, `answerNight(project:option:)`                              | The night and what is happening                                                        |
| `suggest(_:_:)`, `saveSuggested(_:words:)`, `showSuggested(group:)`                         | A draft pick on a suggested task; Save for the ids a group or one item draws, with what was typed under "Other"; the rest of a group |
| `planPick`, `planFlag`, `planOverlap`, `planSend`, `planLeft`, `planReset`, `planSave`      | The plan page: a draft until `planSave`                                                |
| `decideOverlap(_:option:)`                                                                  | An overlap outside the plan; takes effect at once                                      |
| `notRelated(meeting:link:)`                                                                 | "Not related" on a link of a meeting's dossier: the owner's correction, after the view's wait |
| `setFlag(task:_:)`, `settleFlags`, `setWhen(task:option:)`, `setProject(task:project:)`     | A task's doors; each takes effect at once                                              |
| `done(_:)`, `reopen(_:)`, `moveTo(task:option:)`                                            | A task's action, which closes its open steps with it and opens none of them again; where an unfinished thing goes |
| `addStep(task:name:)`                                                                       | "Add a step" on a task's page: a task under it, in its list                            |
| `urgent(task:_:)`                                                                           | Take it now, leave it here, not urgent                                                 |
| `setPriority(project:_:)`, `togglePriority(project:)`, `removePriority(project:)`           | The priorities page, and a project's own page                                          |
| `carry(task:option:)`, `saveWrap`                                                           | The wrap: a draft until `saveWrap`                                                     |
| `addOrAsk(_:)`, `addUnanswered(_:)`, `ask(_:_:)`, `closeAnswer(_:)`, `stopAnswer`           | The field and the assistant's boxes                                                    |
| `chatThread(scope:thread:)`                                                                 | The chat's screen says the thread a conversation is in: kept under its scope           |
| `send(_:)`                                                                                  | Send, under a message that is ready                                                    |
| `instruction(_:on:)`, `rewriteInstruction(_:text:)`, `settings(_:)`                         | Settings: an instruction on or off, its text, a row of the app's own                   |
| `opened(_:)`                                                                                | A page came onto the screen, by its route: sent once each time one appears. It writes nothing; a project's page has what its timeline was written from read for its links |
| `start(.reply(task:))`, `start(.typed(task:text:))`                                         | A reply was opened: its thread is read live. What is typed, where a view tells the core as it goes |
| `start(.send(task:text:))`, `start(.stop(task:))`                                           | Send, which starts ten seconds and sends nothing before they end; the same button while it counts |
| `start(.check(task:))`, `start(.didNotGo(task:))`, `start(.went(task:))`                    | A reply that may have gone: looked for in its thread again; settled as not sent, or as sent, by the owner's word |
| `start(.open(task:))`                                                                       | The task's place was opened: a return point says so, never over a note. While a reply to the task may have gone, it is the owner's own look for it |
| `start(.giveToMe(task:))`                                                                   | "Give it to me": a task someone has is the owner's again, at once                     |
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
  Later), plans the reminders (`TodayPresentation.reminders`) and reconciles them itself; it asks for
  permission the first time a routine is logged, or on `.notificationsAsked`.
- **The clock**: the root asks to be drawn again at `TodayPresentation.nextChange` (the next minute, or the
  moment an unchecked urgent mark starts to interrupt), so a view keeps no timer.
- **A debug session**: `TodayFixtures.state(at:)` and `TodayFixtures.present(_:at:)` make any moment of the
  invented day without a server.

## Fixtures

`TodayFixtures.all` is one named scene per moment the design draws, each made by running the root's presenter
over the invented day at a fixed time: waking (and waking where logging has stopped), the routine, before the
call, the catch-up with the night leading, the suggested tasks (ten to answer, one of them the assistant is not sure of, and three it would drop,
one in each of its verdicts; a dismissal the assistant objects to, "Other" picked, one answered in words, and a
backlog of over a hundred),
the plan's row and a plan draft, working at 11:30, a flag list open, projects inside projects and a task's steps
(`today-nested`, with a task typed today whose project is chosen from the tree), the interrupt, before a meeting, in a
meeting, the gap with something marked urgent and held, the same with the assistant unreachable, the evening,
the wrap, an answer in place, and an empty repository. A gallery draws `fixture.app.pane`, and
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

`TodayFixtures.starts` lays where each thing starts over the invented day, on a repository that holds
all it needs: tasks made from a direct message and from a thread in a channel, one the owner is waiting
on Andrei for and one whose person has been quiet since Sunday, one with a brief, one a session works on
by its pull request, one made from a mail, and one answered from here at 11:43 with its receipt; four
sessions (running, waiting, ended unseen, ended and seen); and the owner's recipe and session address.
`TodayFixtures.replyStates` names the pilot reply at each state a view draws (`reply-writing`,
`reply-counting`, `reply-sending`, `reply-withdrawn`, `reply-gone`, `reply-refused`, `reply-doubt`,
`reply-still-checking`, `reply-not-found`, `reply-cannot-tell`, `reply-your-word`) and a mail's reply
whose words are copied (`reply-copy`), each as the state the root would hold, and
`TodayFixtures.reply(_:)` is that reply's `ReplyCard`.

`TodayFixtures.glances` is the widgets' day at the moments their gallery draws: waking, the morning, the
afternoon in a meeting with two that share time still to choose between, a repository with nothing to draw a
day from, and signed out.
