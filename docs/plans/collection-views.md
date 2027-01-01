# Calendar, board and gallery views of a collection

Status: proposal, 2027-01-01. Nothing here is built. All three layouts are
**experimental**: [what that means](#experimental-at-first) is below. The
screenshots are prototypes: a throwaway page drawn with the console's own
components over invented records, and its code was not kept. The reads and
refusals described as today's were run against a server built from `main` at
`00ab369d3`.

## The problem

The console shows a collection one way, as a table. A person moving from
Notion loses three other ways of looking at the same records: a **calendar**
(records on their days), a **board** (records in columns by status, moved from
one to the next) and a **gallery** (cards led by a picture). In a table they
cannot see which week is full, move a job application along in one step, or
compare flats by their photos.

## Recommendation

- **A layout is part of a saved view.** The saved view gains three optional
  fields: `layout`, `date` and `picture`. Kinds declare nothing new.
- **All three ship as experimental**, and the "Show as" menu says so.
- **Build the board first**, then the calendar, then the gallery. The board
  needs no server change. The gallery needs small copies of pictures, which
  the server cannot serve today.
- **A move on the board is the state transition the kind declares.** The
  console offers only the moves the kind allows, and the server still decides.

## Where a view is declared

A saved view already holds a filter, a sort, columns and a grouping, and shows
as a tab
([0229](../decisions/0229-a-collections-shipped-saved-views-are-records-of-a-seeded-console-kind.md)).
A layout is one more part of the same thing:

| Field | Holds | Absent means |
| --- | --- | --- |
| `layout` | `table`, `board`, `calendar` or `gallery` | `table` |
| `date` | the property a calendar places records by | the console picks |
| `picture` | the property a gallery card leads with | the console picks |

The fields a view already has keep their meaning: `group` names the board's
columns, `columns` names what a card shows and in what order, `sort` orders
the cards, and the filter decides what is there.

A saved view is stored in two places, and both gain the fields: a package's
views (`substrate.reamde.dev/console/collectionview`) and the owner's own
(`views` on `substrate.reamde.dev/core/consolepreference`). Both changes are
additive.

**An older console** shows such a view as a table, and can erase the new fields
from the owner's views. Any change to a preference, even a favorite, writes the
whole list of views back without the fields that console does not know
(`viewsFrom` in `web/console/src/lib/saved-views.ts`). The Apple app carries its
own copy of the console, so it can be older than the server. So:

- A release before the first layout makes the console keep fields it does not
  know, and write the views only when a view changed.
- An app build older than that release can still erase a layout. The view
  itself survives, as a table. The release note says to update the app first.

**An older server** refuses fields it does not declare. The console still shows
the layout there, and says it cannot be saved. The gallery is the exception: it
is offered only where the server lists the `blobs` revision that adds small
copies, because an older server ignores the request for one and sends the
original.

Two other places were ruled out:

- **The kind's declaration.** One collection wants several views, and 0229
  already rejected presentation keys on kinds.
- **`substrate.reamde.dev/console/recordview`.** It lays out the page of one
  record, not a list of them.

### Experimental at first

The board, the calendar and the gallery are `experimental` in the sense of
[the stability labels](../stability.md#the-three-labels): each may change or go
in any release, without notice. The table is not.

- **In the console**, the "Show as" menu tags each of the three. The console
  has tags for `alpha` and `beta` today, so the first slice adds
  `experimental`, with the tooltip "Experimental: may change or go in any
  release".
- **In the stored fields.** `collectionview` is in the `console` package, which
  is already `experimental`. The owner's views are in `core`, which is
  `stable`, so the first slice lists `layout`, `date` and `picture` in
  [stability.md](../stability.md#outside-the-promise-by-name) as outside that
  label.
- **If a layout goes**, its value stays valid in storage, and a view that names
  it opens as a table with the same filter and sort. The declaration marks the value `deprecated` instead of
  removing it, because the server refuses an upgrade that removes what stored
  records still hold. No record is lost: a layout stores nothing on the
  records it shows.

Each layout loses the tag on its own, by a later decision.

### Choosing a layout

![Prototype: the Show as menu open on a collection of job applications, with Gallery unavailable](collection-views/8-switcher.png)

*Prototype, invented data. "Show as" lists the four layouts. One the kind
cannot fill is disabled and says why. The tags were added to the picture
afterwards.*

Beside it, one control names the property in use: "Columns: Status",
"Date: When" or "Picture: Photo". On a phone it moves inside the "Show as"
menu. The layout and its property are in the page's address, as the filter and
sort are, so a link opens the same view.

### What the console picks when nobody chose

| Layout | First choice | Otherwise |
| --- | --- | --- |
| Board | the status the kind binds to `lifecycle`, a state or an enum | the only state, else the only enum |
| Calendar | the date the kind binds to `temporal` | the only `date` or `datetime` |
| Gallery | the only `blobref` that accepts images | |

Only properties that hold one value count for a board or a calendar, as for
grouping today. With several candidates the console asks. It cannot take "the first one
declared", because the server does not keep the order properties were declared
in. With no candidate the layout is disabled. Saving a view stores the
property on show, so a property added to the kind later does not change it.

## Board

```yaml
kind: substrate.reamde.dev/core/kind
metadata:
  id: ~/jobs/application
data:
  authority: "~"
  package: jobs
  names:
    singular: application
  displayTemplate: "{role}, {employer}"
  traits:
    - substrate.reamde.dev/core/lifecycle
  properties:
    role:
      type: string
    employer:
      type: string
    interest:
      type: enum
      values: [low, medium, high]
    replyBy:
      type: date
    appliedAt:
      type: datetime
    status:
      type: state
      states: [saved, applied, interview, offer, accepted, closed]
      initial: saved
      done: [accepted]
      dropped: [closed]
      transitions:
        - from: saved
          to: applied
          stamps:
            appliedAt: now
        - from: applied
          to: interview
        - from: applied
          to: closed
        # and the rest: saved, interview and offer to closed,
        # interview to offer, offer to accepted, closed to saved
---
kind: substrate.reamde.dev/console/collectionview
metadata:
  id: application-1-progress
data:
  properties:
    appliesTo:
      ref: substrate.reamde.dev/core/kind/~/jobs/application
    name: In progress
    layout: board               # new
    group: status
    columns: [interest, replyBy]
```

![Prototype: a board of job applications with a column for each status](collection-views/1-board.png)

*Prototype, invented data. A column per state, in the order the kind declares
them. "On cards" chooses the properties a card shows.*

**Moving a card.** Dropping "Translator, Quillfeather Press" on Interview
sends a `PATCH` of `status` with the version the board read (`ifVersion`). While a card is
held, the columns it cannot go to fade and say so:

![Prototype: a card dragged from Applied to Interview while the other columns are faded](collection-views/2-board-drag.png)

*Prototype, invented data.*

- **A move the kind does not allow** cannot be dropped. The console never
  chains two transitions to get there, because each may stamp a time. If the
  server refuses anyway (`403 guard`, or `409 conflict` when somebody changed
  the record first), the card goes back and a message says why.
- **A transition with `onEnter`** is never offered. Approving a
  `recordpatchrequest` or a `recordmergerequest` applies a change or merges
  records that way, so those stay on their review pages. A transition that
  only stamps a time is an ordinary move.
- **An enum's columns** accept any move, since an enum has no transitions.
- **A record with no value** can exist for an enum, not for a state. It goes in
  a last column, "No interest", shown only when it holds something.
- **The view's filter** still applies. A column whose value the filter excludes
  is not shown, so a view of open tasks has no Done column.
- **Nested collections** are drawn flat, each record in the column of its own
  value. The view keeps its nesting for when it is shown as a table.
- **Long columns** load 20 cards and a total, then "Show more".
- **Order inside a column** is the view's sort. There is no hand ordering: it
  would write a position into every record moved. A kind that wants one
  declares a number and sorts by it.
- **A provider's records** move only where the record page already lets the
  owner change that property.
- **References as columns** ("by employer") are left out at first, because the
  set of columns has no bound.

## Calendar

```yaml
kind: substrate.reamde.dev/core/kind
metadata:
  id: ~/studio/session
data:
  authority: "~"
  package: studio
  names:
    singular: session
  displayTemplate: "{name}"
  traits:
    - substrate.reamde.dev/core/temporal(range)   # brings `at` and `endsAt`
    - substrate.reamde.dev/core/recurring
    - substrate.reamde.dev/core/override
  properties:
    name:
      type: string
    type:
      type: enum
      values: [class, open, firing, fair]
    # and the properties `recurring` and `override` ask for
---
kind: substrate.reamde.dev/console/collectionview
metadata:
  id: session-1-month
data:
  properties:
    appliesTo:
      ref: substrate.reamde.dev/core/kind/~/studio/session
    name: This month
    layout: calendar            # new
    date: at                    # new
```

![Prototype: a month of pottery studio sessions, with repeating classes and a fair lasting three days](collection-views/4-calendar.png)

*Prototype, invented data. "Wheel class" is one record that repeats; the time
moved from the 15th to the 16th is a second record that replaces it.*

- **Ranges** are bars across their days. A long one continues on the next row.
- **All-day.** A `date` value is always a whole day. `temporal` has no all-day
  mark, so the calendar draws a range from local midnight to local midnight as
  all-day. A provider's all-day event can look wrong when read in another
  time zone. This proposal accepts that.
- **Time zones.** Times are in the browser's zone, which the page names. A
  `date` never shifts with the zone. A repeating record keeps its own clock
  time, since the server expands it in the zone the record names.
- **Repeats** come from the server already expanded and carry an icon.
  Opening one opens the series, and says which day was clicked.
- **Records without a date** are counted in "No date 3", which opens them as a
  list.
- **Adding.** Choosing an empty day opens a new record with that date set.

Month is the only range at first. Moving a record to another day, and a week
view, come later: moving one time of a repeating record has to ask "this one
or every one".

## Gallery

```yaml
kind: substrate.reamde.dev/core/kind
metadata:
  id: ~/flats/flat
data:
  authority: "~"
  package: flats
  names:
    singular: flat
  displayTemplate: "{address}"
  properties:
    address:
      type: string
    photo:
      type: blobref
      mediaTypes: [image/*]
    rent:
      type: money
    area:
      type: enum
      values: [harbour, market, hillside]
    rooms:
      type: int
---
kind: substrate.reamde.dev/console/collectionview
metadata:
  id: flat-1-photos
data:
  properties:
    appliesTo:
      ref: substrate.reamde.dev/core/kind/~/flats/flat
    name: Photos
    layout: gallery             # new
    picture: photo              # new
    columns: [rent, rooms, area]
    sort: rent:asc
```

![Prototype: eight flats as cards with drawings of houses, one with no photo](collection-views/6-gallery.png)

*Prototype, invented data. The pictures are drawings made for this page.*

- **A record without a picture** keeps its place, with "No photo" where the
  picture goes. So does a file the browser cannot draw.
- **Loading.** Cards come 48 at a time, and a picture loads as it nears the
  screen. The picture is cropped to 3:2.
- **Size.** The server returns only the original file, up to 64 MiB, so a page
  of phone photos could be hundreds of megabytes. The gallery therefore waits
  for a read that returns a small copy, such as
  `GET /api/v1/blobs/{digest}?width=480`. The copy can be made again from the
  original at any time, so it stays out of the archive.
- **Several files on one property.** The card shows the first picture among
  them. Pictures inside a `markdown` property are left out at first.

Pictures as a property and the code that loads them landed while this was
written ([#1896](https://github.com/geoah/substrate/pull/1896)), and the
gallery uses both. That code already makes small pictures for the table, but
in the browser: it downloads each original whole, skips files over 16 MiB, and
makes them at most 256 pixels on the longer side, too few for a card. So the gallery still needs the
server to make them.

## What the server must offer

| A view needs | Today |
| --- | --- |
| A page and a total per board column | Works: one list per column with `first=20&count=1` |
| A month by the date bound to `temporal`, repeats included | Works: the [window read](../api.md#the-window-read), at most 500 a page |
| A month by any other date, such as `replyBy` | Works: a list with a range on that property |
| What is already running when the month opens | Works with a second list (`at` before, `endsAt` after). It misses a repeating record whose range crosses that edge |
| Records without a date | Works: the chosen property with `exists: false` and `count=1` |
| Cards by interest, high to low | Missing: an enum sorts by its text, giving medium, low, high. It should sort in declared order |
| Small copies of pictures | Missing |

Two rules for whoever builds the calendar:

- **Use `at` only to ask for a month by the date bound to `temporal`.** There it
  stands for that date whatever the kind calls it, and a task needs it: a range
  on `dueAt` returns the repeating task once and none of its later times.
  Everywhere else use the chosen property, a task's `completedAt` included. A
  dated task has no `at`, so `at` with
  `exists: false` would count every task as undated.
- **Stop at 2,000 records a month and say so.** The window read refuses `count`
  for a kind that can repeat, so the page says "Showing the first 2,000" and
  cannot say of how many. It also names any series the server could not expand
  (`problems`). A read that counts per day can wait until a real collection
  reaches this.

## Phones, keyboard and screen readers

| Board | Calendar | Gallery |
| --- | --- | --- |
| ![Prototype: board on a phone with the Move menu open](collection-views/3-board-phone.png) | ![Prototype: calendar on a phone with one day's sessions listed](collection-views/5-calendar-phone.png) | ![Prototype: gallery on a phone, two cards across](collection-views/7-gallery-phone.png) |

*Prototypes, invented data, 390 pixels wide.*

- **Board.** A phone shows one column at a time, with the counts above it.
  Every card has a **Move** button on every screen size, which lists the
  columns the card may go to. It is the way to move a card by touch, keyboard
  or screen reader, so dragging is never the only way. After a move the page
  announces "Moved Translator, Quillfeather Press to Interview", and focus
  stays with the card. If the card is no longer on the page, because of the
  filter or the column's length, focus goes to the next card or the column's
  heading.
- **Calendar.** A phone shows dots on the days and lists the chosen day below.
  The month is a grid that the arrow, Page Up and Page Down keys move through,
  as in the console's date picker. A screen reader hears the date and how many
  records it holds, or "at least" that many when the month is incomplete.
- **Gallery.** Cards are a list of links in reading order. The picture has no
  text of its own because the title follows it.

## Order of work

Before the first layout, one small release makes the console keep the fields of
a view it does not know ([why](#where-a-view-is-declared)). Then each slice
ships and is useful alone.

1. **Board with the Move button.** As the first layout it also brings what all
   three share: the fields on both stored shapes, the "Show as" menu with its
   tags, the line in `stability.md`, and a decision record. Enums sorting in
   declared order can go in beside it.
2. **Dragging on the board.**
3. **Calendar month**, for reading and adding.
4. **Moving a record on the calendar**, and the week view.
5. **Small copies of pictures**, on the server. The table can use them too.
6. **Gallery.**

The board goes first because it is the only one of the three that changes
records from the overview, it needs nothing new from the server, and many kinds
already have a status the board can use: every kind that binds `lifecycle`,
tasks included.

## Decisions for the owner

Settled: all three layouts are experimental. Still open, each to be answered
before the slice it affects:

1. **Three fields on the saved view**, and nothing on kinds. Recommended: yes.
2. **Board first, gallery last.** Recommended: yes. If pictures matter most,
   slices 5 and 6 can go first, and then bring the shared parts of slice 1.
3. **No hand ordering of cards.** Notion has it, so people will ask.
   Recommended: leave it out until they do.
4. **No all-day mark on `temporal`.** Midnight to midnight stands in for it.
   Recommended: accept for now, and add the mark if provider calendars look
   wrong in practice.
5. **Enums sort in declared order everywhere**, not only on boards. This
   changes the order of tables already sorted by an enum. Recommended: yes.
