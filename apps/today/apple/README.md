# Mneme's screens

`SubstrateTodayUI` draws what `TodayCore` presents and sends its commands, and decides nothing: every word on
a screen is already in the presentation ([the seam](../docs/seam.md)). The look is the design guide of
proposal 098, one pane, and the order is proposal 111's: the day leads with Next.

| Where            | What                                                                                                    |
| ---------------- | ------------------------------------------------------------------------------------------------------- |
| `Sources/App/`   | the app target: its scenes and the updater                                                              |
| `UI/TodayShell`  | the kit's `AppShell` over `TodayApp`, asking for `full`, and the two debug hooks                        |
| `UI/Look/`       | `TodayLook`: the guide's colours, sizes and type, on the kit's tokens where the kit has one; `DisplayFace` and `Fonts/`: Newsreader, the face of a title |
| `UI/Components/` | the guide's seventeen components                                                                        |
| `UI/Views/`      | the day (`DayScreen`, `PaneView` and its named parts), the columns of a wide window (`Arrangement`, `DayColumns`, `NextColumns`, `PageColumn`), the page of every open task (`OpenTasksPageView`), Settings' form, what the views keep to themselves (`PaneViewState`), the root |
| `UI/Pages/`      | the other pages: every update (`UpdatesPage`), priorities, all projects, a project, a person, a meeting, a task, the plan, the suggested tasks, what is not with the owner; and what every page is made of (`PageScaffold`, `PageFold`, `PageDoor`, `SearchFieldView`) |
| `Widgets/`       | the widget extension (`SubstrateTodayWidgets`, iPhone and iPad): the three widgets and the timeline it reads |
| `Widgets/Views/` | the widgets' views and their look, compiled into the extension and into the tests                       |
| `Widgets/Shared/`| the Keychain item the widgets' day is kept in, compiled into the extension and into `SubstrateTodayUI`  |
| `Tests/`         | the gallery: every component, every scene, every page and every widget drawn on the Mac, and the hand-made scenes |

## The components

Each is a view of its own, named for what the guide calls it. They live in the app's framework for now; the
option list, the flag stripe and a pill with a glyph are the ones proposed for the kit, and move there when a
second app draws them.

| Guide               | View                                                                    |
| ------------------- | ----------------------------------------------------------------------- |
| Project tile        | `TileView`, and `ProjectChipView` where it is named                     |
| Person badge        | `BadgeView`, and `PersonChipView`                                       |
| Kind glyphs         | `GlyphView`, `IconView`, `RowChevron`                                   |
| Flag stripe         | `StripeView`, `FlagSwatch`, `.stripe(_:)`                               |
| Pill                | `PillView`                                                              |
| Buttons             | `TodayButtonStyle`, `IconButton`, `PaneButton`                          |
| Option list         | `OptionListView`, `DoorView` (its head alone is `DoorHead`), `FlagOptionsView` |
| A page's filter and field | `FilterDoor`, a `DoorView` that closes after a choice, and `SearchFieldView`: the one way a page is narrowed (every open task, the projects, a project's tasks, the suggested tasks) |
| Rows                | One head for a task's row wherever it is a line of a list, `RowHead`: its mark, its title cut at two lines with what ends the row on the first, and under it one paragraph that says where it is and why it is here: the project's tile at a chip's size, its name in ink (or a session's place) and the reason in the second ink, as one run of words beside the tile. A routine's line of Today's timeline has its time before its title, where a meeting's line has its start (`RowHead.clock`, from `Row.time`). `RowView` is a row of the day, closed and opened, and draws a suggested task's row on the suggested tasks' page too; `TaskRowLine` is the same row on every other list (the page of every open task, what is not with the owner, what looks done, a project's page and a person's through `TaskLineView`); `MeetingRowView` is a meeting's. A row ends its first line with its tick (a task's, and a suggested task's, which is a task's row led by the assistant's mark) or the arrow of what opens in place (a session's), in an `EndRoom`. Its first step is no button of the closed row: the opened row holds it, and the row's menu offers it first. Where a list gives a task's row a button of its own ("Still open", "Give it to me"; a session's Open, a `StepButton`, on the page of what is not with the owner), it ends the line that says where the row is, in a `FirstLineControl`. An opened row keeps its tick, with the button that closes it beside it. A task's row has its menu behind a long press (`rowMenu`, and `rowActions` for a screen reader), closed and opened, and a row of Next acts on its first entry as the step's button did (`RowView.perform`). A row of Next whose page stands beside the day is drawn as selected by `SelectedLine` |
| The line that says now | `NowLineView`: one thin rule across the column, on the ground between two surfaces, with the time on it in the column the meetings' times stand in, in ink; one accessibility element ("Now, 13:04") |
| A part's head       | `PartHeadView`: the part's name on the ground, and at the line's end its one door, a quiet button with the arrow of what opens a page ("All updates, 12" on Updates', "All tasks, 80" on Next's, "Plan" on Today's). Every named part of the day is headed by it and by nothing else (`PanePlace.Kind.head`) |
| A line that stands for more | In the day, `DayLineView` over `LineFace` ("Tasks that look done, 3"); at the head of a page, `PageLines` over `PageLineView`, on the page's card and its list's grid ("Not with you now, 2" and "Suggested tasks, 4" over every open task, "Priorities, 4" over the list of projects). In the day, with `LooksDoneRowView` for a task that looks done, a task's row (`TaskRowLine`) with "Still open" at the end of its project's line, which opens in place to the line the check quotes and what it rests on; `EarlierView` is such a line over what is done, a line of Today's list; `NoteLineView` is one quiet line of what is still being read |
| Where a thing starts | `StartViews`: `ReplyCardView` (the ask, `ReplySinceView`, which folds what follows the owner's own reply in a conversation behind one line, `ReplyFoundView`, `ReplyFieldView` with dictation, `ReplySendView` whose Send becomes `SendCountdownView`, `ReplyAnswersView`, `ReplyDoubtView`, `ReplySentView`); `SessionBriefView`, which draws the brief's parts as the card's own content and in no box, and `SessionBriefDoor` where the brief is not the first step; `OpenedMarkView`; `HoldingLineView`; `SessionCardView` and `HeldTasksView`; `SentSectionView` in the close. The part a step is taken in is named for the scroll view around it (`startPlace`, over `ScrollPlace`), which brings it into view and keeps it there while its field has the keyboard; what is typed under "Bad suggestion" is kept in view with its Save the same way (`keptInView`) |
| A send, wherever the owner is | `SendLines`: `SendLinesView` (the lines on one surface at the bottom of the window, a hairline between two) over `SendLineView` (where it goes with `SendCountdownView`, "Sending…", or why it did not go with "Open the reply" and "Close"); `SendLinesOver` is the same as a bar at the bottom of a sheet; a card says it shows its send with `showsSend(of:notice:)`, and what covers a card says so with `covered(_:)` |
| What is not with the owner | `NotWithYouPageView`: `WaitingRowView` and `SessionLineView`, each a `TaskRowLine`: a task's row with "Give it to me" (a `LineEndButton`) at the end of its project's line and its tick, and a session's with Open (a `StepButton`) at the end of the line that says what runs it |
| A meeting in full   | `MeetingCardView`: each link of its dossier is a `RelatedLinkView` (a quotation is `QuotationView`), what the invitation links are `SourceLinksView`, and what only names someone is a line that opens to a list (`OpensToList`) |
| A tree's rows       | `Indented`, `FoldArrow`, `StepsCount`, `StepsView`, `StepLineView`, `StepFieldView` |
| A row opened        | `RowView` with its body from `DayCards`: opened in place, or drawn in full where it cannot wait |
| The bar             | `BarView`: the date, "Projects", and Settings where the system has no menu for it |
| Updates             | `UpdateRowView`, one project's updates: a line of its list that opens in place as its own card, with `UpdateItemView` for each thing that came in (its links under its words, `SourceLinksView`) and `UpdateDecisionView`, the options of whose they are, under the item they are about, or after the items with the reason said over them where they are about the project. It lists three things at most, and one line (`OpensToList`, "9 earlier") lists the earlier ones where it stood until the row is closed. The part is headed by `PartHeadView`, as every named part is. `UpdatesPageView` over `UpdatesGroupView` is the page of every update |
| The urgent card     | `UrgentCardView`, on `.card(urgent: true)`                              |
| The save card       | `SuggestedItemView` (one suggestion, with `SuggestedProofView`, `SuggestedEvidenceView`, `SuggestedOtherField` and `SuggestedToldView`), `WrapCardView`, `PlanPageView` (with `PlanLeftView`), with `SaveRowView` |
| The suggested tasks | `SuggestedPageView`: `SuggestedGroupView` (a group's head, the button that takes the assistant's answer, its rows; closed until opened where the group is), `SuggestedRowView` (one suggestion as a suggested task's row, drawn by `RowView`: the assistant's mark, its project, its tick and its menu, opening in place to its `SuggestedItemView`), and `SaveBarView`, the page's one Save |
| Add or ask          | `ComposerBar`                                                           |
| Moss's line         | `MossBoxView` opens the record’s conversation. `RecordActionBar` groups contextual actions and source links. `AgentRunCard` renders each run in the activity list and on the originating record. |
| A page              | `PageScaffold`, `PageTitle`, `PageView`; a line of a page that opens in place is `PageFold`, one that opens a page `PageDoor`, which ends with the arrow right |
| Projects            | `ProjectsPageView` (the line that opens the priorities, a `PageLines` of one `PageLineView`: a line that stands for more, drawn on the page's card and on its list's grid; its field, its filter, `ProjectLines`), `ProjectPageView` (`ProjectDescription`, `ProjectFlagButton` in the bar, `TaskLines`, `MeetingLines` behind "2 meetings today", `HappenedView` over `TimelineLineView`) |
| Every open task     | `OpenTasksPageView` (its first lines, `PageLines`, which open what is not with the owner and the suggested tasks; its field, its filter, `OpenTasksGroupView` over `OpenTaskRowView`, a `TaskRowLine` with the task's mark, the assistant's on a suggested one) |
| Ground colours      | `GroundView`                                                            |

The rules the guide gives hold in the views, not in each screen:

- A line that opens a list of choices (`DoorHead`: Flag, When, "Waiting on…", a page's "Show") draws its
  label over its value, both from the row's leading edge, and keeps no column for the label; one that
  stands at nothing yet says so as its value, and one that is no choice ("Brief for a session") is its words
  in the value's own type.
- A choice is always an `OptionListView`; every row stays, and a tap only sends the row's command. Inside a
  section of a form (Settings' "Columns", a Mac's text size) the options are the section's own rows
  (`ChoiceRows`), each with the round mark, its name and what choosing it means, which draw no bed and no
  fill of their own: a panel inside the section's is one more box to read.
- A button is one of three (`TodayButtonStyle`): primary, filled in ink, one on a card at most; secondary,
  tinted; and a link, tinted and low with the arrow of a link that opens elsewhere, in one size wherever one
  is drawn (`SourceLinksView`). A face is a whole target tall where it stands by itself and low (28 points)
  where it ends a line of words, with the same target around it. Nothing is outlined, and the assistant’s action uses the small secondary style.
- Anything that acts is a `Button` in a `TodayButtonStyle` or an `IconButton`, with a 44 point target.
- `RowChevron` is the only arrow, at the trailing edge of its line, in the second ink, and it says what a tap
  does, the same on the day, on a page and in Settings: down for what opens or folds in place, turned up while
  open (a row, a meeting, a row of updates, "Earlier today", what looks done, a
  suggestion's row and the group of what would be dropped, a door and a page's filter, a project's or a task's
  fold, `FoldArrow`, a page's line that opens in place, `PageFold`, an instruction in Settings), and right for
  what stands for a page (`DayLineView`, the plan's row, a project's head on the page of every open
  task, `PageDoor`, `PageLineView`, and after the word of the door on a part's head). An open card's close button is the same arrow up, and "Show all" has the arrow of what
  opens in place after its words. A line of a list of things (a task, a project, a step, a meeting) opens that
  thing's page and draws no arrow for it: its end is its own control's, a tick, its fold's arrow, its count or
  a meeting's Join, and two arrows at one end would say two things. No system disclosure is used:
  its arrow points right for what opens in place.
- A closed row is its title, cut at two lines of its own, and what stands under it. What ends it stands at the
  middle of the title's first line, and ends where every other row's does (`PaneSizes.DayRow`). What is under
  the title has the row's whole width: the title's first line keeps the control's room (`RowHead.end`), and
  the control is laid over it, beside the row's own button and not inside it. A task's row says where it is
  and why it is here there, in one paragraph (`RowHead.under`): the project's tile at its leading edge, at
  the middle of its first line, then the project's name in ink and the reason in the second ink, one run
  of words that wraps beside the tile. It is one line where it fits, on a phone too; where it needs two
  and the name and the reason each fit a line, the reason is the second, so no date is cut in two; else
  it runs on, where two lines hold it; else a name longer than its line is cut and the reason keeps the
  second line (`RowHead.held`); and at an accessibility text size nothing is cut
  ([the grid](../docs/seam.md#the-grid-a-closed-line-stands-on)). The row has no button for its first
  step: a tap opens the row, where the step is taken, and the row's menu offers it first. Where a list
  gives the row a button of its own ("Still open", "Give it to me"), it ends the first line under the
  title, low (`TodayButtonStyle.Kind.step`, 28 points) and laid over the room the head keeps for it
  (`ButtonRoom`): the paragraph stands beside it on that line where all of it fits, and else the
  project's name does, cut before it would wrap beside the button, with the reason under it at the row's
  whole width. Under a tick that button's target hangs below its shape (`HangingTarget`), so the two
  never share a touch. A screen reader goes through a row as one group (`rowGroup`): the row, that
  button where it has one, its tick.
- What starts a thing is drawn on the card it is opened in, in the order it is used, and in no box of its own:
  a field and an option list have their bed, a quotation its rule, and nothing else is framed. A send's ten
  seconds are drawn as a finish's three are, a fill draining under the button's word, and say in words that
  nothing has gone ("Sending in 7 seconds").
- A send is never without its Stop on the screen, and never has two. A reply's card shows its send while
  that part of it is in view (`showsSend`) and its place is what the screen draws (`cardPlace`, which
  whoever draws a page or opens a row sets; `ScreenPlaces`), so the line comes in the same drawing as the
  tap that takes the card away. Wherever the card is not, the send has a line at the bottom of the
  window (`SendLinesView`), over the day's field, over the field or the Save of a page that covers the
  day (`overField`), and in a bar at the bottom of each sheet (`SendLinesOver`). The line holds nothing
  new: where the reply goes, the reply's own countdown, and for a send that did not go its notice with
  one button to the reply and one to put the line away. It stands on the window's own ground
  (`groundUnder`), so what scrolls under it is not seen through it.
- What goes is what the owner has finished. While the microphone listens for a reply, its Send and its
  "Copy and open" are drawn as over an empty field and do nothing (`PaneViewState.ready`), and the
  microphone's own tick ends the listening first. A field that is locked on a send listens to nothing.
- The arrow of a link that opens elsewhere stands after its word on every button that leaves the app
  (`ButtonWord`, `StepButton`, `SourceLinksView`).
- A step is taken in the opened row. A closed row of Next has no button for its first step, so the row a
  tap opens is where it is taken: Answer in the reply, Start a session in the brief, and Open by the
  card's own link to the step's place, which does what the step does and tells the core the owner went
  (`rowStep`, which `RowBodyView` hands down and `SourceLinksView` reads); where no link of the card goes
  there, the step is a button before the links (`TaskCardView`).
- A button does all it says (`PaneActions.perform`): it sends its command, opens its page and opens its
  address. "Open the thread", on a reply that may have gone, is one button that opens the thread and tells
  the core the owner went; "Copy and open" puts the words on the clipboard first (`PaneActions.copy`).
- A row is as tall as its lines, whatever room it is offered. A frame with a least height
  (`frame(minHeight:)`) is followed by `fixedSize(horizontal: false, vertical: true)`, as the title's own
  line is: a stack offers each of its parts an equal share of its room before it hands out what is left,
  and a row that takes less than its lines need is drawn with them over each other and over what stands
  under it (the review's A2, in a sheet of several parts). `RowLayoutTests` draws a head and a whole row
  offered less than they take.
- A task's row has a menu behind a long press, closed and opened, and it is the system's own: a context
  menu, which a right click opens on a Mac (`rowMenu`), and the same entries as a screen reader's actions
  (`rowActions`). The menu's view is one shape whatever its entries, so a row whose entries come and go
  stays the same view. Opened, a row's head is no button, and the long press is taken by a layer behind
  it, which lifts the row's closed line as the menu's picture. While a choice that is no Done waits, the
  row's line says the choice (`PaneViewState.choice`).
  The entries are the presentation's (`Row.menu`, `TaskLine.menu`, `OpenTasksPage.Row.menu`). What closes
  the row waits in the tick's place as a tick's own finish does (`PaneViewState.ticking`), and a choice
  that is no Done ends as the undo arrow in a quiet box, never as a filled tick (`FinishingControl`).
- What has the keyboard stays in view. A scroll view of the day's screen hands down a `ScrollPlace`
  (`scrollPlace`, on `PaneView` and `PageScaffold`), and a part of a card names itself to it (`startPlace`):
  the reply's field with its notice, where the words go and Send. While the field has the keyboard, the
  scroll view brings that part into view when its room shrinks, when the part grows by a line, and once the
  keyboard is up, moving no further than shows it whole, and where the room is too low, its end. The same
  name is what a first step taken from a row's menu beside the page column asks its page for
  (`PaneViewState.sought`).
- Every line of the day stands on one grid: the bar's date, the name over a part, a row's
  glyph, a line's mark and the tile of a project's updates start on one edge, their words on another, and
  what ends them (a tick, a button, an arrow, a count, the bar's buttons, a part's door) ends on a third.
- A named part of the day is one list under its head (`PaneRun.list`): its closed lines share one surface and
  a hairline, whatever each is a line of (a project's updates; a task's row, the line that says Next holds
  more, what looks done; what yesterday left, "Earlier today", a routine, a meeting, "Reading the calendar…",
  the close of the day). The list is broken only by what is a card of its own: a row, a project's updates or
  a meeting opened in place, what is done while it is shown, a card that asks where something goes, and the
  line that says now. Above the named parts, where no head names a part, a row and a meeting are lines of
  two kinds, each on its own surface.
- A list on a card has no surface of its own: a project's tasks, a person's, a meeting's, the projects and
  the open tasks stand on the card they are drawn on, parted by hairlines, and on one grid
  (`PaneSizes.CardList`): a flag's stripe at the card's own edge, the box of what leads the line (a tile, a
  glyph) after the stripe's room, the words 8 points after it, and what ends the line in a column a whole
  target wide at the card's other edge. A panel inside a card is one more box to read.
- The day is drawn by part (`PaneSection`, in the order drawn: what stands above the named parts, Updates,
  Next, Today). Above the named parts stand only what cannot wait and a meeting that
  is on or about to start with what is owed at it directly above it; then Updates, under its head, one row a
  project; "Plan the day"
  is Next's first row while the plan is not saved; and Today, the day's
  last part, has the way back into the saved plan as the door on its head, begins with what yesterday left
  and "Earlier today" and goes on as the timeline. The priorities
  are no part of it: the list of projects has the way to them. `PaneSectionsView` draws the parts it is given as one list of places, so one column draws
  all four and a thing that changes part is seen to move (a meeting that comes near), and a window
  that gives Today a column of its own draws two lists side by side (`PaneView(sections:)`: every part
  but Today, `PaneSection.besideToday`, and Today). A named part is under its head (`PartHeadView`): Updates'
  wherever anything came in, over its rows and over none; Next's
  wherever Next has a door or rows, also over what it says in its rows' place; and Today's wherever Today
  has its door or holds anything; no part draws a name over nothing. In a column of its own Today leaves
  the room the day's bar takes over its head (`PaneSectionsView.lead`), so under the bar's row every column
  begins at one height: a card, or a part's head with its first line one head lower.
- A button with a word draws no tick before it (`ButtonPresentation.wordGlyph`): what is finished is said by a
  tick's box, filled, and by the line that follows a Save.
- A flag is drawn by `StripeView` alone, and its word is given to VoiceOver as the row's value.
- A control whose word is the same on every row says whose it is to a screen reader, and draws its word
  alone: a button reads `ButtonPresentation.spoken` (`PaneButton`, `SendCountdownView`, `said(_:)` on a
  menu's entry and `rowActions`), a first step its `label` (its entry of the row's menu; a meeting's Join
  and a session's Open, `StepButton`). What a send did is announced
  (`PaneViewState.followed(sends:after:reply:)`), and the seconds of its countdown are marked as text that
  updates often.
- Colour is `TodayLook`'s and nothing else names one. The mock-up is light only; the dark values are
  `TodayLook`'s second column, chosen so words stay at 4.5:1. A flag is its stripe's colour alone, so each of the
  three reads at 3:1 or more on a card and on a list over every ground, in both appearances, and they stay apart
  in lightness (`LookTests`).
- Text is a Dynamic Type style through `PaneSizes.font`, and each view reads its type and every size from
  its environment (`sizes`), never from a global. On a Mac, which has no text size of its own, the pane is
  drawn at the sizes an iPhone draws by default, so it is one design on every screen, or smaller: Settings
  and the View menu (⌘+, ⌘−, ⌘0) choose a `TextSize`, which scales the type and every size alike, and the
  widths the columns change at with them. A new size draws each view again where it stands, so the page
  that is open and the conversation, with what is typed in it, stay.

A window with the room draws columns, in the arrangement the device chose in Settings (`Arrangement`): two
from 660 points and three from 1,100, each scaled by a Mac's text size, and in a window under 500 points high
two from 900 and never three. Where the day leads with Next (`NextColumns`), two are the day and the page of
what is selected in Next, and three are Next (with what stands above it), that page and
Today, whole under its head; a conversation opens as a card over the last of
them, and the day's own field steps aside while it is open. A task's row of Next is selected by
a tap, and by a step that is taken in it (Answer, Start a session, from its menu), which asks its page for
the reply or the brief (`PaneViewState.take`); it is drawn with a quiet fill and an outline
(`SelectedLine`). Its tick and its menu act where they are, and a
session's row, which has no page, opens in place. In the other arrangement (`DayColumns`), two are the day
and the conversation, and three are
the day, a page or the projects, and the conversation; a screen with no conversation to show (a drawing with
no chat's screen) has the day and a page or the projects from 900 points
([the seam](../docs/seam.md#next-a-page-today)).

## Driving a debug build

Three hooks, in a debug build only:

- `SUBSTRATE_TODAY_DEMO=<scene>` (or the launch argument `-SUBSTRATE_TODAY_DEMO <scene>`) draws one of
  `TodayFixtures.all` by name (`today-working`, or `working`) with no server and no session. Its commands
  go nowhere; lines still open in place and pages open from the fixture.
- `SUBSTRATE_TODAY_SESSION="<server> <repository> <token>"` opens a real server with a token already held,
  without the approval page. The session is written under a Keychain service and a folder of its own
  (`dev.reamde.substrate.today.debug`, `SubstrateToday-Debug`), so it shares nothing with a signed-in
  build. A fourth word, `app`, keeps it as an app session with `full`; without it the session reads as a
  password one.

- `SUBSTRATE_TODAY_ZONE=<IANA zone>` reads the day in that time zone. With `dev/seed.py --timezone` naming the
  same zone, the invented day can be tried at another hour than this machine's: `Etc/GMT+12` is the morning when
  it is evening in London.

On a simulator the environment reaches the app as `SIMCTL_CHILD_SUBSTRATE_TODAY_DEMO`, and so on.

## The gallery

```bash
mise run apple:test:today   # TodayKit's tests, then every picture must draw
mise run apps:gallery       # the same pictures, written under build/gallery/apple/today
```

`Tests/GalleryTests.swift` draws, at an iPhone's size in light and in dark: each of the guide's components
with its states (`guide-<id>`), each scene of `TodayFixtures.all` and each page it names (`scene-…`), the
whole day drawn long (`long-…`), the wide layout at an iPad's and a Mac's size (`wide-…`), and the states one
invented day does not reach, from values made by hand in `Tests/HandScenes.swift` (`hand-…`). The day that
leads with Next is drawn by the same suite from `Tests/NextGalleryTests.swift` (`next-…`): a full Next over
eighty open tasks, an empty one, a morning, a
meeting about to start with what is owed at it directly above it, the evening and the page of every open
task, each at an iPhone's size, an iPad's upright and on its side, and a Mac's, in light and in dark; the
same drawn long, with what looks done opened, a row opened, a row opened with its steps, a chain of four
meetings to choose between and a cold open; the morning that had the most above Next before the day led
with it (nothing of what came in read, what yesterday left, the plan not saved: `next-heaviest-morning-…`), where four
whole rows of Next are on an iPhone's first screen; the page narrowed, searched and at the narrowest phone; and each way a row ends, from
`Tests/NextScenes.swift`. The two arrangements of a wide window are drawn from
`Tests/ArrangementGalleryTests.swift`, at an iPhone Duo opened and held upright (669 points wide), an iPad
upright and on its side, and a Mac, in light and in dark. Over the day of eighty open tasks
(`arrangement-next-…`, `arrangement-day-…`): with nothing selected, with a row selected (in the other
arrangement, opened in place) and with a conversation open, where a stand-in says where the chat's own
screen is; the states and the windows between; and the setting as Settings draws it
(`arrangement-setting-…`). Over the day where each thing starts (`arrangement-start-…`): a row selected with
its reply on its page, a send counting there, the conversation over the last column, "Earlier today" opened
in Today's column, and the other arrangement once at each size; then the brief asked for
from its row, a session's row opened in place, each page that opens in the column, the row the owner came
back to, the reply's other states, a window too low for the reply until Answer brings it into view, and
Today while the calendar is read. What belongs
on a meeting and on a suggestion is drawn from the core's own day (`relevance-…`): a meeting with three
links, a 1:1 with what is open between the two and what only names the other, one with only its
invitation's links, two with no dossier, "Not related" while it counts and once the link is gone, and the
suggested tasks with what the assistant would drop closed and opened, and one the assistant is not sure
of on its own page. What the
day's lines were written from is drawn from the core's own day (`sources-…`): a project's timeline by day
and by source, rows of updates opened in the day and on their page, each item with its links, and the same
before any page is read (`sources-unread-…`), where a line has its record alone and a source says no
channel.

Updates is drawn by `Tests/UpdatesGalleryTests.swift` (`updates-…`), from hand-made scenes and from the
core's own day (`updates-core-…`), on a phone in light and in dark, at the narrowest phone and at a large
text size: the part under its head with its three rows (one that may be the owner's, one with several new
things, one on no project), with a project's name too long for its line, with something marked urgent
that waits, and with nothing new, its head alone (`updates-part-…`); a row opened in place as its own
card, with its new items and their links, the question that is about the project after them, the options
under their own item where the question is one of the items (`updates-row-open-its-item`), answered, and
holding something marked urgent (`updates-row-open-…`); a busy row opened, three of nine things listed over
the line "6 earlier" and the buttons, and the same with the line tapped, with a question about the fifth,
and on the page for a row that is new and for one that is read (`updates-row-open-many-…`,
`updates-page-open-many-…`); the page of every update with its three groups,
rows opened, one of them read, and the page once all of it is read (`updates-page-…`); and the part in the
first column of three, with a row opened there and the page in the page column, in two columns and in the
other arrangement (`updates-columns-…`). The component sheet `guide-updates` has each state of a row.

Where each thing starts is drawn from the core's own day by `Tests/StartGalleryTests.swift` (`start-…`),
each scene at an iPhone's size, an iPad's upright and on its side, and a Mac's, in light and in dark: the day
with each kind of thing that starts somewhere (a task to answer, one for a session, one with a place, a
session's row), none with a button for its step, at the narrowest phone too; Today while the calendar is read; the reply in each of
`TodayFixtures.replyStates`, in its opened row and on its task's page, the ten seconds drawn three seconds
in; the reply in a short frame, as over a keyboard, and the page and the opened row brought to where a
keyboard brings them, in a frame 480 points high that holds the field with two lines of words, where they
go and Send, the countdown or the notice of a send taken back (`start-…-keyboard-page`,
`start-…-keyboard-row`); a suggested task as a task's row, with its tick counting and counted, "Won't do"
waiting in the tick's place, opened to its answers, once done, and beside the page column
(`start-suggested-row-…`), and the page of every open task with the suggested ones in their groups, its
filter opened and narrowed to them (`start-suggested-open-tasks-…`); the answers that are no reply; the
brief as a first
step, behind its line, with no address, and once copied; the row the owner came back to; "Waiting on…" with
a suggestion, with the people of a thread, and on a task they wait on someone for; the page of what is not
with them; a session's row opened; what looks done with "Still open"; the close with what was sent; and
Settings' two fields about a brief (`settings-brief-fields-…`). `Tests/StartStateTests.swift` holds what the
screen keeps of them: how far a send's countdown has run, the reply while it is typed, and the row the owner
came back to.

A send that left its card is drawn by `Tests/SendLineGalleryTests.swift` (`send-line-…`): the line in
each state (counting three seconds in, past zero, not sent) on a phone in light and in dark, at the
narrowest phone and at a large text size; beside the page column at each size the arrangements are looked
at, in three columns and in two; two sends at once and three; on a page that covers the day, over its
field and over a Save; over a keyboard's frame while another reply is typed; in the other arrangement;
and at the bottom of each sheet. `Tests/SendLineTests.swift` holds what the screen keeps of them: which
sends have a line, that a card in view takes its line away and one below the fold, under a page or under
a conversation's card does not, and that a notice is said until the owner has had it.

One row for a task, everywhere, is drawn by `Tests/RowsGalleryTests.swift` (`rows-…`), from the core's own
day: Next with a row of each kind (`rows-kinds-…`: a task with a short title on a project, one with a long
title on a project with a long name and a long reason, one on no project, a step of a task, a session, a
suggested task and one flagged High), each with its paragraph and none with a button for its step, at
each size, at the narrowest phone, at a large text size and beside the page column; the same day with a
row opened to its brief and to its reply, on the page of every open task and on a project's page, and
with a tick counting, a row closed as "Won't do" and what is done today; a project's name too long for
its line, on a phone, at the narrowest phone, in a column of a phone's width and on wide rows, where
project and reason share a line; a routine's line among the lines of Today (`rows-routine-times-…`),
with its time in the meetings' column, opened, not read yet, and at a large text size, where the time
stands over the name; a row opened with its tick, the tick counting on the opened row, and a task's page
with its tick at its title; the suggested tasks' page with a row closed, opened, ticked and closed from
its menu, and narrowed to one project; what looks done and what is not with the owner under long names,
and a looks-done row opened in place; a direct message's "Since then" folded and opened; the field under
"Bad suggestion" with its Save; and the priorities' page and the list of projects with a long name inside
another.
`Tests/RowLayoutTests.swift` holds the row's own layout by what is drawn: that a title never gives way to
the line under it; that where a row is and why it is here are one paragraph, one line where they fit, on
a narrow row as on a wide one; that the paragraph runs to a second line beside its tile and is cut after
two; that it breaks between the project's name and the reason where each then fits its line; that where
it must be cut the reason keeps its line and the name is what is cut; that a button of the list's own
ends the first line under the title, with a long name cut beside it and the reason under it; that a
reason is drawn whole at an accessibility size; that a closed row draws no button for its first step and
keeps no room for one; that a routine's time and name are drawn where a meeting's start and title are,
point for point, with what it holds under its time, and that at an accessibility size the time stands
over the name and the tick ends the name's line; that a project's counts end its name's first line and no
word of the name is broken for them; and what the screen keeps of a row.

The day in its named parts is drawn by `Tests/PartsGalleryTests.swift` (`parts-…`), from the core's own
day: the day at four moments (waking, with nothing of what came in read, the plan not saved and a routine
yesterday left; mid morning, with a routine not logged and meetings ahead, so the line that says now is
drawn; a meeting about to start with something owed at it; the evening, with the day closing:
`parts-day-…`), each on a phone in light and in dark, the whole day drawn long, at the narrowest phone, at
a large text size, in two columns and in three, and once in the other arrangement; what opens in place in
the joined day, one project's updates and a task's row with its first step as its first button
(`parts-open-…`); Next's head with its door, over its rows and over "Nothing needs you now"
(`parts-next-head-…`); "Plan the day" leading Next (`parts-plan-leads-…`); the page of every open task
with its two first lines and with neither (`parts-tasks-lines-…`); and the list of projects with the way
to the priorities as its first line (`parts-projects-…`). `Tests/TodayGridTests.swift` reads the grid of
Today's list in what is drawn: the times of a meeting, a routine and the line that says now at one x, a
line with no time at the times' edge, and a routine's line of two standing as a meeting's does.

`Tests/PagesGallery.swift` draws the pages under the loads they must hold, from `TodayFixtures.pages`
(`pages-…`): the suggested tasks with seventy to answer and with four, rows opened, the last group opened,
the filter opened, answers chosen; thirty projects under each filter, a branch folded, and the search
narrowing the list; a project with a description of 1,500 words and thirty tasks, the description and each
line under the tasks opened, its flag's options, what is done, a project that holds projects, an empty one,
a closed one, and one with a meeting today, closed and opened; and a task's page with "When" closed and
opened. The first screen
at an iPhone's size, an iPad's and a Mac's in light and in dark, the whole page drawn long (`pages-long-…`,
`pages-wide-long-…`), and the heaviest at 320 points wide and at a large text size.
`Tests/SettingsGallery.swift` draws Settings' form in its order, with the assistant's instructions closed
behind their line and opened in place, at a Mac's width, and as a window that never has two columns draws
it, without "Columns" (`settings-form-…`). `Tests/FrameGalleryTests.swift` draws the frame in the states
the others do not reach: the line that says Next holds more, closed and opened, on a phone, at the
narrowest one and at a large text size, and beside the page column with a row behind it selected
(`frame-more-…`); and the field to the assistant at each size, with the conversation's card open over the
last column, where the day's own field has stepped aside (`frame-field-…`). `Tests/FrameTests.swift` holds,
in a hosted window, that a page over the day leaves one field in the window with the words that were typed,
and that the day's field steps aside while a conversation's card is open and is back when it is closed.

A picture is drawn offscreen on the Mac, so glass is a translucent fill there, and a text size above the
default changes only the layout that depends on it: a Mac has no text size to grow. What the system draws
over a window is in no picture: a row's menu, a keyboard. The row and the frame a keyboard leaves are.

## The widgets

`Widgets/` is the extension: `SubstrateTodayWidgets` (the bundle and the three `StaticConfiguration`s, medium
and large), and `GlanceProvider`, which reads the Keychain item the app wrote and hands WidgetKit the days in
it. It works nothing out: with no item, its one entry says to open the app.

`Widgets/Shared/` is that item, `GlanceKeychain`: one generic password (service
`dev.reamde.substrate.today.glance`, account `day`, readable after the first unlock, never synchronised) whose
value is the timeline's JSON compressed. It is compiled into the extension, which reads it, and into
`SubstrateTodayUI`, whose `TodayGlanceWriter` writes it. It names no access group: the app's entitlements and
the extension's each list the app's own identifier as their one Keychain group
(`$(AppIdentifierPrefix)dev.reamde.substrate.today`), so that is where a write goes and what a read searches,
as Chat's session reaches its notification extension. A Keychain group is no capability, so nothing is
registered for it. `GlanceKeychainTests` holds what names the item, the group in the three entitlements
files, and the value there and back.

`Widgets/Views/` draws a `GlanceDay` and decides nothing: `GlanceWidgetView` is one widget at one instant, over
`NowGlanceView`, `TasksGlanceView` and `MeetingsGlanceView`. The extension links no part of the app, so
`GlanceLook` repeats the few colours, sizes and glyphs a widget draws with, and `WidgetLookTests` holds each to
`TodayLook`'s and to the app's own glyphs.

- Every widget is rows and nothing else: no name over them, and no row taller than one line. `GlanceRow`
  draws one (`GlanceRowContent`, made from a `GlanceItem` or a `GlanceMeeting`): the stripe, the glyph in a
  box as tall as the words (so every row is one height whatever its glyph), a meeting's start and end, the
  title, and what ends the row. `ViewThatFits` drops what the title has no room for, in order: the quiet
  words at the end, then a meeting's end, and only then is the title cut. In the Meetings widget the times
  keep the room of the widest, so the titles stand on one edge.
- The type is the app's, two steps smaller (`GlanceLook.Role`): 13 points for a title, 12 for a time, 11 for
  what is said quietly, and a row is 20 points, so a medium widget holds six rows and a large one sixteen.
  A weight is set on the font (`Font.system(style, design:).weight(…)`): a text style named with its weight
  drew at the regular one on a device.
- A flag is its stripe alone, as in the pane, hung in the widget's margin as the stripe of the pane's leading
  row is, so rows with a flag and rows without one keep their glyphs on one edge. Where the system draws a
  widget in one tint, the glyphs and the stripes are what it tints (`widgetAccentable`), and High is the most
  solid of the three.
- The count to a meeting (`GlanceCount`) is the system's own count of whole minutes over the time left
  (`Date.ComponentsFormatStyle`, "12 min") after the core's word "in", so it moves by itself and reads
  "in 12 min". The system drops a minute that has started and the app counts it, so the stretch it counts
  runs 59.9 seconds past the start; `WidgetLookTests` holds what it says to `GlanceWords.count(from:to:)`,
  the words a picture draws. At the start itself the timeline's next day takes the count away.
- A list draws as many rows as fit (`GlanceList`), so a larger text size draws fewer and cuts none, and one
  quiet line under them where a line is left over: how the day stands ("2 of 6 tasks done"). Now and next
  always reaches the next fixed point: where it would fall below the last row, the rows before it give way
  and one quiet row says how many ("and 4 more").
- The background is the card colour, given to the system as the widget's container background.

The gallery draws them at an iPhone's sizes, 338 by 158 and 338 by 354, in light and in dark:
`widget-<now|tasks|meetings>-<medium|large>-<moment>` for each of `TodayFixtures.glances` (waking, the morning,
the afternoon in a meeting with two to choose between, a repository with nothing to draw, signed out), and
`widget-sheet-<moment>`, the three side by side in both sizes. `widget-sheet-afternoon-large-text` is drawn a
third larger, and `widget-sheet-afternoon-tinted` as the widgets draw themselves for one tint, without the
system's tint over them. A picture's count to a meeting stands at the day's own instant, in the same words
the running one says; on a device it runs.
