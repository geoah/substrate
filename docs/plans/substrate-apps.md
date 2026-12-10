# Plan: Substrate Apps, apps the owner builds over their records

Status: prototype, 2026-11-22. A plan, not a contract. It follows
[the applets plan](applets.md) and takes another road to the same place: the
screens are [OpenUI Lang](https://www.openui.com) drawn by a web app of its
own, where an applet's are A2UI drawn by the console.

## What it is

Substrate Apps is a web app, outside the console, where the owner builds
small apps over their own records by asking for them. The owner connects it
to their substrate, says "an app for the books I read", and an agent of
their substrate makes the collection where there is none and writes the app.
The app is stored in the substrate as a record, and Substrate Apps draws it.
The substrate holds the data and the apps; Substrate Apps holds no server of
its own.

What it builds is one of two things: an **app** (screens over records:
lists and walls of pictures, details, forms, filters and counts; also a
page that keeps nothing, such as a calculator) or a **dashboard**
(numbers, trends and breakdowns that change nothing). Each is drawn with
one of OpenUI's component libraries, with components of Substrate Apps'
own added.

## What the owner does

1. Opens Substrate Apps and gives it their substrate's address.
2. Signs in on the substrate's own page and approves full access.
3. Lets it install its package, `~/apps`, the first time.
4. Types what they want. The builder answers in a chat beside a preview, and
   the app takes shape in the preview as the answer streams.
5. Asks for changes in the same chat, or edits the program's text.
6. Opens the app from the list from then on, on any device with a browser.

## The choices

- **Web only, on the web kit.** `apps/apps/web`, made from
  [the template](../../apps/template/web/README.md) on
  [the web kit](../../apps/kit/web/README.md). No Swift core, no Apple or
  Android target, so `app.json` names one platform, `web`.
- **It asks for full access.** The builder reads every kind and declares new
  ones, and a built app reads and writes whatever kinds it is about. An
  app's token reaches an agent only when its scopes cover every kind the
  agent reads, and no scope writes a declaration, so only `full`
  ([0204](../decisions/0204-an-app-may-ask-for-full-access-and-its-owner-approves-it-whole.md))
  can drive the builder.
- **Its package lives in the local namespace, and the app installs it.** A
  request for `full` carries no package entry, so the approval cannot
  install a published package
  ([0214](../decisions/0214-an-apps-approval-installs-published-packages-and-declare-and-the-agent-detail-are-retired.md)).
  A full token is the owner's, and the owner may declare a package under
  `~`. Substrate Apps asks first, then applies `~/apps` through
  `POST /api/v1/vocabulary/apply`, and applies it again when the build it
  runs carries a changed one.
- **An app's screens are one OpenUI Lang program, in one of two
  libraries.** `@openuidev/intelligent-ui-library`, OpenUI's page library,
  for apps, and `@openuidev/dashboard-library` for dashboards. They share
  component names that mean different things (`Card`, `Table`, `Row`), so
  a program is in one library, never a mix, and the app's record says
  which.
- **OpenUI's default library is not used.** The first builds were made in
  the default library of `@openuidev/react-ui`, which was made for an
  answer in a chat: its image has no size or shape, it has no grid, a list
  row has no place for a badge, its date picker cannot hold a record's
  date, and it has nothing to move between screens with. A real app
  rebuilt in it read as a form (below). It was removed, and its package
  with it.
- **Substrate Apps adds the components an app over records is made of.**
  OpenUI's libraries take more components beside their own, each a React
  component with a schema. Thirteen are added to the page library: a bar of
  screens, and tabs or pills inside a screen (`Tabs`, `Tab`), a sheet for
  one record or a form (`Dialog`), a list of records that is also a wall
  of pictures (`Records`, `RecordItem`), one row of choices to filter by
  (`Chips`), a capsule of glass that groups a few controls or floats at
  the bottom of the window (`Island`), stars (`Rating`), a field for
  several values of one property (`Tags`), a bar of progress (`Progress`),
  a record's facts (`Facts`), a message (`Notice`) and what a list shows
  in place of nothing (`Empty`). Its
  `Image` is replaced by one that asks the substrate for a picture on
  another site (`GET /api/v1/images`), so that site never sees the owner's
  browser, and its `Popover` by one whose trigger is named for what it
  opens. A dashboard's card may hold `Records` and a `Notice` beside the
  library's own.
- **Both libraries have OpenUI's own functions.** Only the page library
  ships them: `@Today()`, `@AddDays`, `@DaysBetween`, `@FormatDate`,
  `@GroupBy`, `@Bucket`, `@Between` and some fifty more. A library takes
  functions beside its components, so the dashboard library is extended
  with the ones a dashboard has a use for, less any whose name one of its
  components holds (`Split`). This is what lets a program read the clock
  and reduce rows.
- **Two of OpenUI's parts are left out.** `HtmlView` loads scripts from
  CDNs and `YouTube` embeds a third party's player, and an app in the
  owner's substrate asks no third party for anything.
- **The look is OpenUI's, accented in Substrate Apps' purple, and loaded lazily.**
  Both libraries style themselves at run time in their own `ThemeProvider`
  receiving Substrate Apps' purple accent (`#6E56CF` light / `#A594F9` dark),
  and are dynamically imported on demand (`loadIntelligent`, `loadDashboard`) so
  Screens and Set Up load without either component bundle. Its type tokens name
  Inter, which the app serves from its own files, as static weights. An app is
  drawn in one column at most 820 pixels wide, on OpenUI's own surface colour,
  the same program on a phone and on a desk. Dashboards also expose a **Sources**
  inspect mode (`Provenance`) backed by `@openuidev/react-lang`'s `useDataSources`
  and `readSourceTarget`. The builder's prompt says what an app is made of (a
  head row with icons, screens in a bar, a wall of pictures
  or a list of records with at most two lines above it, a sheet for one
  record, a form), and ends with one worked example, because a model
  copies the look of the example it is given.
- **OpenUI is pinned exactly, and reaches no third party.** The OpenUI
  packages (`@openuidev/react-lang`, `@openuidev/lang-core`,
  `@openuidev/dashboard-library`, `@openuidev/intelligent-ui-library`,
  `@openuidev/react-components`) carry exact pins, since a stored program's
  arguments are positional and the library's version is part of what it
  means. `@openuidev/lang-core`'s install script, which sends telemetry, is
  refused by the workspace, and the devtools widget `@openuidev/react-lang`
  mounts in development, which loads its code from a CDN, is aliased to a
  stand-in that mounts nothing.
- **The browser runs the program.** OpenUI's renderer evaluates it, and its
  `Query` and `Mutation` statements call six tools Substrate Apps supplies,
  which are plain REST calls under the owner's token. The server learns
  nothing new: no route, no check at the write. That is the cost of a quick
  prototype, named under [what this leaves out](#what-this-leaves-out).
- **One builder agent per library, and a chooser.** A builder's prompt is
  its library's own, and an agent's prompt holds 64 KiB, which one
  library's prompt with the rules nearly fills. So `~/apps` carries two
  builders, and a new app's first message goes first to a small agent that
  answers one word (app or dashboard) on each provider's small model. The
  owner may pick instead. Whatever goes wrong with the choice, the build
  goes on as an app.
- **The builder answers a new program, changes one that exists by edits,
  and Substrate Apps saves it.** A new program's reply streams, so the
  preview draws while it is written. A change is exact replacements in a
  draft of the program, with the server's `edit` tool. The builder writes
  no app record itself: its grant names the draft's kind and not the
  app's.
- **A collection the app needs is declared by the builder.** It carries the
  `vocabulary` tool itself
  ([0239](../decisions/0239-an-agent-declares-kinds-through-the-vocabulary-tool-under-its-writes.md)),
  with the declaration rules it needs in its own prompt, so a new kind
  lands under `~`. It names no sub-agent: one model and one chain of calls
  is cheaper, and a scripted provider can drive the whole build in a test.
  The dashboard builder declares nothing and has no tool that could: a
  dashboard shows what the records hold.

## The package, `~/apps`

Applied by Substrate Apps from documents it builds in the browser, so the
builder's prompt always describes the component library the build draws
with.

**`~/apps/app`**, one app. `internal`, so it stays out of All data and no
agent's glob reaches it.

| Property         | Type                      | Is                                                                        |
| ---------------- | ------------------------- | ------------------------------------------------------------------------- |
| `name`           | string, required          | the app's name, and the record's title                                    |
| `description`    | text                      | one sentence on what it is for                                            |
| `icon`           | string                    | a lucide icon name                                                        |
| `program`        | text, required            | the OpenUI Lang program                                                   |
| `library`        | string, required          | the library the program is in: `openui-intelligent` or `openui-dashboard` |
| `libraryVersion` | string, required          | that library's version, as the build that saved it carried                |
| `thread`         | reference to `llm/thread` | the chat that built it, which a change continues                          |

`libraryVersion` matters because a program's arguments are positional: a
library that reorders a component's props changes what a stored program
means. Substrate Apps warns when it opens an app saved under another
version.

**`~/apps/draft`**, the copy of one app's program that its builder
changes, kept under the app's id. `internal`, with one property, `program`
(text, required). A builder's grant names this kind and not the app's, so a
builder never writes what runs: Substrate Apps draws a draft and saves it
into the app when it has no problems.

**The agents.** Three, applied with the package:

| Agent               | Builds                               | Library              | Its own tools                 |
| ------------------- | ------------------------------------ | -------------------- | ----------------------------- |
| `~/apps/builder`    | apps, and pages that keep nothing    | `openui-intelligent` | `query`, `vocabulary`, `edit` |
| `~/apps/dashboards` | dashboards                           | `openui-dashboard`   | `query`, `edit`               |
| `~/apps/chooser`    | nothing: it answers which of the two |                      | none                          |

A builder's prompt is OpenUI's own prompt for its library, with that
library's rules and examples kept (less the examples that call the
assistant, and the dashboard one over a SQL tool), then the record tools,
then Substrate Apps' rules, then one worked example over the record tools.
Each builder reads every kind and has a daily spend cap of 20 dollars,
which the owner changes with an `llm/agentbudget` record. It was 5: a
continued chat counts its whole thread against the cap once a turn of it
finishes in the window, and an app has one chat for as long as it is
changed, so one app's chat passed 5 dollars at its eleventh request. The chooser is
hidden from chat and called through the call route.

The rules every builder's prompt adds:

- Read the declaration of every kind the program shows before writing, and
  use its property names and enum values exactly.
- Answer a new app with a line or two of plain text and one fenced
  `openui-lang` block holding the whole program.
- Change an app that exists by exact edits to its draft, with the
  server's `edit` tool
  ([decision 0240](../decisions/0240-an-agent-changes-long-text-by-exact-replacement-against-the-version-it-read.md)):
  `view` for numbered lines and the record's version, `replace` for a list
  of `{old, new}` against that version. Then answer in a sentence, with no
  program.
- Begin the program with three comment lines, `# name:`, `# icon:` and
  `# description:`, which Substrate Apps reads for the record.
- Reach records only through the record tools. Never `@ToAssistant`: a
  built program runs without a model.

What each adds for its own library:

- **Apps**: whether the thing keeps anything at all (a calculator needs
  no records), and what an app is made of: a head row whose right side
  is an `Island` of icons, the one main action floating in an `Island`,
  screens in a bar of `Tabs` and views inside a screen as pills, a list
  as `Records` that opens as a wall of pictures where records have them,
  at most two lines above it (a search box and one filter, a segmented
  control or a row of `Chips`), one record in a `Dialog` read by
  `get_record`, adding and editing in one `Dialog` with a `Form`, a
  `DatePicker` for a day and `@Today()` for today, `Empty` for nothing to
  show, a write as the `Mutation` alone (the renderer reads the queries
  again and says a refusal itself), a Delete that asks first, several
  values of one property as a list in a `Tags` field, a list that ends in
  a button for more, and rows that fold on a phone.
- **Dashboards**: where the numbers come from. A `Query` reads rows and the
  program reduces them, since there is no SQL: one read per kind and
  period, the date filter's `$variable` passed as `range` with the kind's
  own date property as `date`, the period before through
  `period: "previous"`, headline numbers with `@Count`, `@Sum` and `@Avg`,
  a series with `@Bucket`, a breakdown with `@GroupBy` and a label map
  written from the declaration's enum, a reference grouped through
  `expand`.

## The six tools

An app is given all six; a dashboard the three that read.

Each takes one object and answers JSON. A record is answered flat, its
properties beside its `id`, so `books.rows.title` plucks a column.

| Tool                | Takes                                                                                                        | Answers                                           |
| ------------------- | ------------------------------------------------------------------------------------------------------------ | ------------------------------------------------- |
| `list_records`      | `kind`, and optionally `where`, `search`, `orderBy`, `first`, `expand`, `date`, `range`, `period`            | `{rows, count}`, and `from` and `to` with a range |
| `get_record`        | `kind`, `id`, optionally `expand`                                                                            | the row, or null                                  |
| `aggregate_records` | `kind`, `property` or `metric`, optionally `anchor`, `reducers`, `bucket`, `timezone`, `groupBy`, `where`, `range`, `period`, `unit`, `fill` | `{rows}`, and `unit`, `from`, `to` when present   |
| `create_record`     | `kind`, `properties`                                                                                         | the row                                           |
| `update_record`     | `kind`, `id`, `properties`                                                                                   | the row                                           |
| `delete_record`     | `kind`, `id`                                                                                                 | `{deleted: true}`                                 |

What a call takes:

| Key          | Is                                                                                                                                                                                                                                                         |
| ------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `kind`       | a kind reference in full, such as `~/library/book`                                                                                                                                                                                                         |
| `id`         | a record id                                                                                                                                                                                                                                                |
| `where`      | one entry per property (`title` too): a bare value for equal, a bare list for `in`, or an object of `{eq}`, `{in: [...]}`, `{prefix}`, `{match}`, `{contains}`, `{gt}`, `{gte}`, `{lt}`, `{lte}`, `{exists}`, several at once (`{gte: 100, lte: 300}`)     |
| `search`     | text searched in the kind's records                                                                                                                                                                                                                        |
| `orderBy`    | `"title"`, `"rating:desc"`, `{property, desc}`, or a list of them; a declared property, `title`, `createdAt` or `updatedAt`                                                                                                                                |
| `first`      | how many rows, 100 when absent and 5000 at most; past 500 the tool reads page after page                                                                                                                                                                   |
| `expand`     | the reference properties whose records come along                                                                                                                                                                                                          |
| `range`      | the records in a span of days on the viewer's own calendar: a preset counted back from today and ending today (`7d`, `30d`, `2w`, `12m`, `1y`, `ytd`, `mtd`, `today`), two days (`2026-01-01..2026-01-31`), or `all`; what a dashboard's date filter holds |
| `date`       | with a range, the kind's `date` or `datetime` property that says when a record happened                                                                                                                                                                    |
| `period`     | `previous` reads the equal span of days just before the range                                                                                                                                                                                              |
| `properties` | property names to values; a reference takes the other row's `ref` (the row itself and `{ref}` are read for it)                                                                                                                                             |

An entry of `where` whose value is null, `""` or `[]` is dropped, `{in: []}`
and an empty `search` too, so a filter nobody has set shows everything.

`{match}` is the words of one text property (`"pira*"`); `{contains}` is
membership in a repeated property, never a substring. A number or a
boolean property takes the text a form field holds (`"272"`, `"true"`), in
`where` and in `properties`, and text that is no number is refused before
it is sent. A `where` or `orderBy` naming a property the kind does not
declare is refused, naming the ones it does, after reading the declaration
again: the server answers such a filter with an empty page. In
`properties`, null, and `""` on a property that is not text, is left out
of a create and clears the property in an update. `get_record` with no `id`
answers null and asks nothing, so a detail nobody has picked draws empty;
with `expand` it reads a list narrowed to the one id, since a single-record
read does not expand.

A range is turned into a filter on the date property by the tool, because a
program has no other way to hand a query "the last thirty days": whole
days for a `date`, instants from the first midnight to the one after the
last for a `datetime`. A `where` on the same property is refused, as is a
range with no `date`.

A row is `{id, kind, ref, title, version}`, `createdAt` and `updatedAt`
where the server gives them, and each property under its own name. A
`decimal`, `money`, `quantity` or `duration` property also comes as a plain
number under its name with `Number` added (`amountNumber` 19.99,
`sleptNumber` in seconds), since a program cannot add `"19.99"` or
`"PT7H30M"`. A decimal a program computed is written as its digits. `ref` is
`<kind>/<id>`. A reference named in `expand` is its record's row; any other
is `{ref}`. A property named `id`, `kind`, `ref`, `title`, `version`,
`createdAt` or `updatedAt` never replaces the row's own. `count` is the size
of the whole filtered set, whatever `first` cut it to.

A call the server refuses rejects with the server's own words, which a
`Mutation`'s `error` then holds.

Every tool refuses a kind whose declared purpose is `internal`: tokens,
agents, threads, provider rows and Substrate Apps' own apps are never a
built app's to touch, whatever its program says. A record of such a kind
that `expand` would bring along is left behind, and its reference stays
`{ref}`.

A change to a kind a program lists, made anywhere, runs its queries again:
the renderer follows the change feed over the kinds the tools have read,
and reruns every query 250 ms after a change and at once after the
program's own write, without remounting, so what a person typed stays.
OpenUI has no call for it; its query retry reruns every query when none
has failed, and that is what the refresh calls.

## A build, step by step

1. A new app's first message goes to `~/apps/chooser`, unless the owner
   picked a library: one word back, in about a second. An app that has a
   program or a chat is in the library its record names.
2. The message goes to that library's builder over the chat route, on the
   app's thread or a new one.
3. Tool events show as lines in the chat ("Reading your kinds", "Declaring
   `~/library/book`").
4. As the reply streams, Substrate Apps takes the fenced block out of it and
   hands it to the renderer, which draws what has arrived.
5. At the end it draws the program off screen with its own library and
   collects the renderer's errors. With errors, it sends them
   back to the builder as the next message, at most twice.
6. Without errors, it writes the app record: a create the first time, a
   patch of `program` after.

A change to an app that exists differs in steps 2, 4 and 5:

- Before the message goes, Substrate Apps puts the working program in the
  app's draft, `~/apps/draft/<id>`, where the draft does not hold it
  already, and names the draft in the chat's `context`.
- The builder views the draft where it has not seen it and replaces what
  changes. Each replace that lands is drawn in the preview.
- At the end, a draft that is not as the turn found it is the program:
  it is drawn off screen, and saved or sent back like one answered whole.
  Problems are fixed in the draft, a first build's too.

## Screens

| Screen  | Address        | Shows                                                                                                                                                                                               |
| ------- | -------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Connect |                | the kit's connect screen                                                                                                                                                                            |
| Set up  |                | asks, then installs `~/apps` the first time; updates it without asking after; shows the server's problems when it refuses; says when no AI provider has a key, the owner's own or the operator's    |
| Apps    | `#/`           | the owner's apps as cards, the box that starts a new one with what to draw it as (Auto, App, Dashboard), and New App, an empty app by name                                                          |
| Build   | `#/build/<id>` | the chat, and beside it Preview and Code, with the library the app is in beside its name; `?prompt=` carries the first message and `?library=` the owner's pick, and the build drops both once sent |
| An app  | `#/app/<id>`   | the app, in one column on its own surface, with its name, Edit App and back; an app with no program yet draws a sample of the library                                                               |
| Settings | `#/settings`  | the kit's sections                                                                                                                                                                                  |

A new app from the prompt box has an id and no record until its build first
saves. New App writes a record at once whose program is the three header
comments alone, which counts as no program.

## Where the code is

```
apps/apps/app.json          the app, named once; its one platform is web
apps/apps/web/src/
  package/     the ~/apps documents, the builders' prompts and worked examples, the chooser, install and update
  runtime/     the two libraries, Substrate Apps' own components, the renderer, the record tools, date ranges, rows, refresh, errors
  builder/     the chat stream, the fenced block, the choice of library, the build turn, the Build screen
  screens/     Apps, An app, Set up, Settings
apps/apps/web/dev/           the browser harness, the walk as screenshots, a scripted model, the gallery
```

`runtime/` knows nothing of `builder/`, and `builder/` uses `runtime/`
through its exports alone. Each module's exports are written down in
[the app's README](../../apps/apps/web/README.md#module-contracts).

## Running it

```bash
mise run console:build                         # the approval page is the console's
SUBSTRATE_DEV_PORT=8131 mise run dev:up        # a substrate
cd apps && pnpm install
pnpm --filter @substrate/apps-web dev          # http://127.0.0.1:5181
```

The builder runs once an AI provider row has a key (console, Providers), or
where the server's operator pays for one of the builder's models
(`GET /api/v1/operator/defaults`), as a hosted substrate may.

## What it looks like

A first visit, driven in a browser by `apps/apps/web/dev/demo.mjs` against a
dev substrate. The builders' model here is the scripted one
(`dev/fake-provider.mjs`), which plays real builds: it reads the kinds,
really declares `~/library/book` through the vocabulary tool, and streams
the program, and makes the change by edits to its draft. It answers for
the chooser too. The books were added through the API after the first
build. The pictures of the app itself are of the same program in the
gallery, whose books carry drawn covers.

| Set up, after approving full access    | The build, mid-stream                              | A change, asked for in the same chat         |
| -------------------------------------- | -------------------------------------------------- | -------------------------------------------- |
| ![set up](substrate-apps/1-set-up.png) | ![streaming](substrate-apps/2-build-streaming.png) | ![change](substrate-apps/3-build-change.png) |

| The app                          | Its numbers                              | Adding a book                        |
| -------------------------------- | ---------------------------------------- | ------------------------------------ |
| ![app](substrate-apps/4-app.png) | ![chart](substrate-apps/5-app-chart.png) | ![add](substrate-apps/8-app-add.png) |

| On a phone, as covers                    | One book, in the dark                   | Apps                               |
| ---------------------------------------- | --------------------------------------- | ---------------------------------- |
| ![phone](substrate-apps/6-app-phone.png) | ![dark](substrate-apps/12-app-dark.png) | ![apps](substrate-apps/7-apps.png) |

"A dashboard of my reading", which the chooser sent to the dashboard
builder, over the same books, and "Flashcards for the words I am
learning", which it sent to the app builder:

| The dashboard's build                           | The dashboard                                 | On a phone                                      | A page                              |
| ----------------------------------------------- | --------------------------------------------- | ----------------------------------------------- | ----------------------------------- |
| ![build](substrate-apps/18-dashboard-build.png) | ![dashboard](substrate-apps/19-dashboard.png) | ![phone](substrate-apps/20-dashboard-phone.png) | ![page](substrate-apps/21-page.png) |

Any program can be looked at without a substrate or a model:
`dev/gallery.html?p=<name>` draws `dev/fixtures/<name>.openui` over rows
held in memory, and `node dev/gallery-shot.mjs <dir> <name>` saves it as a
picture.

## What a real model built

Run on 2026-11-22 and 23 on Claude Opus 5.5, the first model the builders
run on, in three rounds: eight turns (seven builds and one change), 2.67 US
dollars by the builders' threads' own tallies, and no turn needed a repair.
The chooser's calls on the small model are not in that sum; each is a
fraction of a cent. Three later rounds (a real app rebuilt, its changes
made as edits, and the same app built again in the app library, five
times, with one small app more) are under their own headings below and
cost 10.42 dollars more. The apps of the
rounds before the last were written in OpenUI's default library, which
was then removed; their programs and pictures are kept here as they were.

**The first round** ran before the look was set up, and what it built was
plain: no surface, no Inter, headings and numbers as bare text. The builder
had copied the prompt's worked example, which was written with the plainest
components. **The second** ran after the look and the layout rules were in,
and looked designed, but a house-plants app still asked its owner to type
today's date and kept a day number on every plant, because a program could
not read the clock. **The third** ran with the three libraries, OpenUI's
functions and the date ranges:

- **House plants again** (an app; 56 seconds, 18 cents with the prompt
  cached). [71 lines](substrate-apps/plants.openui) where the second round
  wrote 96. It declared `lastWatered` as a date and nothing else to count
  with, and reads the clock itself: Watered writes `@Today()`, a plant is
  due when `@DaysBetween(lastWatered, @Today())` reaches its interval, and
  the next day due is shown. It asks the owner for no date.
- **Expenses** (an app; 78 seconds, 45 cents). "Track my expenses: what I
  paid for, the amount in euros, the category, the day I paid, and whether
  I was paid back. Show what I spent this month, and let me add an expense
  quickly." It declared `~/money/expense` with a decimal amount and wrote
  [102 lines](substrate-apps/expenses.openui): a month to step through,
  totals in euros, a quick-add panel that saves as paid today, and three
  views.
- **Spending** (a dashboard; 20 seconds, 28 cents). "A dashboard of my
  spending: how much I spend, by category and by month, and my biggest
  expenses." The chooser sent it to the dashboard builder, which read the
  expense kind and wrote [22 lines](substrate-apps/spending.openui) as its
  prompt lays out: one read per period with the date filter as `range`,
  the period before for comparison, sums over `amountNumber`, `@Bucket` by
  a unit that follows the range, `@GroupBy` with labels from the
  declaration, `@Top` for the biggest ten.
- **A tip calculator** (a page; 21 seconds, 22 cents), with no record
  behind it: [26 lines](substrate-apps/tip.openui).

| Expenses                                         | Spending                                         | Spending, on a phone                                |
| ------------------------------------------------ | ------------------------------------------------ | --------------------------------------------------- |
| ![expenses](substrate-apps/13-real-expenses.png) | ![spending](substrate-apps/14-real-spending.png) | ![phone](substrate-apps/15-real-spending-phone.png) |

| House plants                                 | A tip calculator                       |
| -------------------------------------------- | -------------------------------------- |
| ![plants](substrate-apps/17-real-plants.png) | ![tip](substrate-apps/16-real-tip.png) |

What the rounds showed:

- **A model copies the look of the example in its prompt.** The plain first
  round and the designed second differ by one rewritten example and a
  section of layout rules.
- **The clock had to come from the library.** No rule could make a program
  work with dates while the language had none. OpenUI's functions did, once
  the libraries carried them.
- **The dashboard library needs no layout rules of ours.** Its own grammar
  (a lead strip of numbers, sections, rows of cards) and its own rules were
  enough; what it lacked was where the numbers come from.
- **Its bar chart stays slim.** With seven months of bars the dashboard
  library draws them in a narrow band and leaves the card empty beside
  them, as the picture shows. The builder's prompt now says to draw months
  and weeks as an area.
- **A hundred-line app takes one to two minutes** on this model at medium
  effort, and a dashboard twenty seconds.
- **It fits a phone.** The dashboard library folds its filters into one
  button and stacks its cards. The default library's tables scroll
  sideways, showing two columns.
- **The first replies were Markdown, and the chat showed it as written.**
  The builders' prompts ask for plain sentences, and the later replies
  were.

### A real app, rebuilt

On 2026-11-23 an agent with no part in this build was given an iPhone
app for cataloguing books, as its feature list and five screenshots, and
asked to rebuild it as the owner of a fresh substrate would: by asking
the builders, changing none of this code. It made two apps over one
collection of 103 books in 11 requests, 17 minutes of builder time and
4.66 dollars: a library (list, search, status filters with counts, a tag
filter, sort, the book's details with rating, reading status, progress,
wishlist and lending, adding by hand and by ISBN, and a reading screen)
and a dashboard of library numbers. Every build drew at its first check.

It did not get a grid of covers (three requests: a picture's shape cannot
be set in the default library), barcode scanning, a catalogue search
inside the app, offline use or sharing. Filling a book in from its ISBN
worked once the agent wrote a function and a trigger by hand; the builder
had answered that it could not be done. Three features were saved broken
and found by use, and each change cost 0.36 to 0.56 dollars and one to
two minutes, since the whole program of 30 KB was answered again. What
that left out is listed below.

### Changes as edits

The same day the builders were given the server's `edit` tool and a draft
to use it on. Three more changes to the same library app, 201 lines:

| Change                             | Time | Cost  | Written       | Calls |
| ---------------------------------- | ---- | ----- | ------------- | ----- |
| a change answered whole, as before | 96 s | $0.42 | 14,229 tokens | 1     |
| rename a button                    | 16 s | $1.28 | 621 tokens    | 3     |
| pages left, on the reading screen  | 17 s | $0.11 | 773 tokens    | 2     |
| a filter for books lent out        | 25 s | $0.17 | 2,008 tokens  | 3     |

All three drew at their first check. The first of them paid 1.21 dollars
to write the chat's 150,000 tokens to the provider's cache again, because
the builder's prompt had just changed; the other two ran on that cache.
What a change still costs is nearly all the chat being read back, 300,000
to 470,000 cached tokens a change, most of it the eight whole programs
answered before. The builder skipped the view after the first change: it
kept the version each replace answered.

### Built again, in the app library

Then OpenUI's default library was removed, the page library took its
place with Substrate Apps' own components, and the book catalogue's
library app, whose program could no longer be drawn, was built again with
one tap of Build It Again:

| Request                            | Time  | Cost  | Program            |
| ---------------------------------- | ----- | ----- | ------------------ |
| build it again                     | 124 s | $0.71 | 118 lines, was 203 |
| four covers across, a larger cover | 13 s  | $0.31 | 3 edits            |

It came back with everything it did and what it could not do before: a
bar of three screens (library, reading, on loan), the list also as a wall
of upright covers, a sheet for one book with stars to tap, days picked
from a calendar, and covers fetched through the substrate. Rating a book,
moving it between statuses, the search and the lent-out filter were each
checked against the records.

It still read as busier than a page of twelve lines written by hand
over the same books: a wall of covers under a search box and one row of
choices. The two differed in what stood above the list, and neither
needed a component made for books. The builder had copied its worked
example, which opened on a list under a pill for every status, and it
kept a tag picker, a sort picker and a tags button beside them: five rows
of controls before the first book. The example and the rules were
reshaped (the wall first where records have pictures, at most a search
box and one row of choices above it, the rest behind icons in the head),
one component was added (`Chips`, a row of choices that scrolls sideways
and never wraps), and the app was built once more: 165 seconds, 0.82
dollars, 139 lines. It opened on the wall, with two scrolling rows of
choices (statuses and tags, each with its count) and sorting, tags and
the list behind icons, which is the original app's own layout.

The page written by hand kept one thing the builder's lacked: its filter
was OpenUI's segmented control, one track with a raised pill on the
chosen value. Two things followed. `Tabs` took a third look, `"pill"`,
the same track for two to four views inside a screen, and the worked
example's filter became the segmented control itself. And what floats
became one material: an `Island`, a capsule of glass that groups a few
controls where it is written or floats at the bottom of the window, and
the phone's bar of screens in the same glass, both drawn in one dock so
they share a line and never cover each other. Built a third time (120
seconds, 0.72 dollars, 115 lines), the app put the head's three icons in
one island, floated the round Add beside the bar, and split its reading
screen into Reading now and Finished with pills. It kept `Chips` for its
six statuses, which are too many for a segmented control on a phone.
This build's library, reading and book screens were looked at on a
phone; its writes were not tried again.

What that build still made from plainer parts: a bar of progress (drawn
as two rectangles), a message that goes away by itself with an Undo (a
notice with two buttons and seven queries run again), a field for several
values (tags kept as text with a sheet to manage them), and a picker of
another kind's record that can add one (a select, a text box and a
button). It also ran its queries again after its writes, 42 times in 115
lines, which the renderer does by itself, and drew fifteen notices,
twelve of them to say a write was refused.

The third build and the components were then reviewed twice, once by the
model that wrote them and once by another, and the built app was measured
for text cut short. What that found, and what was changed:

- **The bar of screens stood half way up a short screen.** The dock held
  to the foot of a long screen and not of a short one. The renderer now
  fills the room its scroller has while something floats, and the dock
  holds one place on every screen.
- **Text was cut short all over a phone.** 42 of the first screen's 200
  lines of tile text ended in an ellipsis at 390 pixels, a sheet's title
  was one line, pills were of one width whatever their labels, five
  screens overlapped in a bar at 320 pixels, and a row of choices looked
  cut at the edge. Tiles took three lines of title, a sheet's title two,
  a pill became as wide as its label, the bar gives each screen an equal
  part, and a row that scrolls fades at the end that has more. 14 lines
  are cut now, each a title longer than three lines or an author line of
  two people.
- **A row could not hold a button.** A row with an action was a button,
  and the delete button a builder trailed it with was a button inside a
  button. A row's button is now its words, stretched over the row.
- **A refused write could go unseen.** It was said above the program,
  which a sheet covers and a scrolled screen leaves behind, so the builder
  was told to draw a notice for every write, and one it forgot said
  nothing. The renderer now says a refusal in the dock and in the open
  sheet, and a program draws none.
- **The builder was told to do what the renderer does.** Running every
  query again after a write is the renderer's, and the rule that asked a
  program to do it is gone, with the worked example's own.
- **Delete did not ask, and the builder made up an Undo** that created a
  second record and announced a removal the server might have refused.
  The worked example's Delete now asks first.
- **A keyboard came to the bar of screens last**, after the screen it
  switches, and chips and stars were radios that the arrows did not move.
  The dock is first in the document, and both take the arrows.
- **The glass let a bright cover through** where the blur was not drawn.
  Its tint is three quarters of the surface.

One component was added, `Progress`. Built a fourth time (130 seconds,
0.74 dollars, 110 lines), the app ran 18 writes and no query after them
(42 before), drew one notice, a warning (15 before), drew its progress as
a `Progress`, asked before deleting, moved lending to a small sheet of its
own and its tags behind an icon, and said when a list showed only its
first 200. This time its writes were tried on a phone: adding a book,
rating it, marking it Reading, turning ten pages and deleting it each
reached the record, and the list followed without being asked.

A second pass took up what the first left:

- **The app's name stood twice on a phone**, in the bar above and as the
  app's own heading. The bar leaves its copy out while the app's is on
  the screen and shows it once that has scrolled away.
- **The icons in a head were all called "Show details"**, which is what
  OpenUI calls every popover's trigger. The page library's `Popover` is
  replaced by one that names its trigger for what its panel holds ("Sort
  by", "Tag"), printed in the prompt as before.
- **Tags were text with commas.** The substrate has a property that holds
  several values (`repeated`), and nothing drew one. `Tags` is a field of
  pills with a place to type the next, over a `$variable` that holds a
  list, and the builder is told to declare such a property `repeated`.
- **A list stopped at its first 200 rows.** It now ends in a button that
  shows more, and numbers counted over rows say so where the collection
  holds more than they read.
- **A sheet opened with a ring on its close button** in Safari, a panel of
  words alone was passed by the Tab key, a second bar of screens could be
  written into the first, and a program written under the old rules had
  its refusal said twice in a sheet. Each is fixed.
- **A check that needs a browser.** `dev/gallery-check.mjs` measures what
  the unit tests cannot: text cut short, overlaps, where the dock rests,
  the keyboard's order, right to left. And the worked example is now used
  in a test as a person would use it.

The glass was looked at in Safari on an iOS simulator, since the test
browser's WebKit draws no blur at all: it blurs there, and labels on it
read over covers.

Built a fifth time (137 seconds, 0.76 dollars, 117 lines), the library
app kept its tags as text, because that is how its hundred books hold
them and a declared property is never retyped, and took the rest: a
button for more, a question before a delete, writes alone. A new app
asked for with tags ("an app for my recipes", 37 seconds, 0.13 dollars,
40 lines) declared them `repeated`, drew the `Tags` field in its form and
a row of tag chips with their counts, and filtered by `contains`. Tried
on a phone, two recipes were added with tags, the second was offered the
first one's, and choosing a tag found the one recipe that had it.

What is still worth adding: a message that goes away by itself, which
needs an undo the substrate does not have (a delete is put back only as
another record), a picker of another kind's record that can add one, and
counts over more than 5000 records, which need the server's aggregate
read.

One fault showed in the run. The new `Image` asked the substrate for
every cover of a list at once, a hundred of them, which held every
connection the browser has to the server: the save of the program that
drew the list waited ten seconds behind them, and a tab closed in that
time lost the build. Pictures are now fetched only once they are near the
screen, three at a time, and the same save lands in a tenth of a second.

What OpenUI's own guides say that this build has not taken up:

- **Its guide for coding agents** is a skill at `thesysdev/skills`, which
  `openui.com/AGENTS.md` points at. The first build was made from the docs
  and the packages, without it. Its setup for styles, themes and libraries
  is now followed. Its advice to route the model through OpenUI's gateway,
  which corrects a program as it streams, does not fit an agent that runs
  in the owner's substrate, and its hosted dashboards keep the dashboard in
  OpenUI's cloud.
- **Edit mode**: the prompt option `editMode` has the model answer with the
  changed statements alone, and `mergeStatements` folds them into the
  program. The builders do not use it. They change a program with the
  substrate's own `edit` tool, which works on any text, refuses an edit
  made against a version the builder did not read, and does not depend on
  what a builder remembers of a program it wrote many turns ago.

## What this leaves out

- **A check at the write.** A program is checked by the browser that draws
  it, never by the server, so an assistant writing an app record through
  another door gets no check. A server check needs an OpenUI Lang parser in
  Go.
- **Mixing libraries.** An app with a form and a dashboard's charts on one
  screen is two apps today. The libraries' shared names keep them apart.
- **Choosing again.** An app stays in the library it was first built in; a
  wrong choice is a new app.
- **More of our own components.** Nothing scans a barcode with the
  camera, puts a file or a photo into the substrate, or picks a record of
  another kind by searching it. A reference is a `Select` over another
  kind's rows.
- **A check that an app works.** A build is drawn before it is saved, and
  an app that draws is taken as good. Three features of the book catalogue
  below were saved broken: a filter that found nothing, a list with no
  options, and an Undo the server refused.
- **Reaching outside the records.** A program has no camera and fetches
  nothing, and a builder cannot write the function that would. The book
  catalogue's lookup by ISBN needed a function and a trigger written by
  hand.
- **A spend cap that counts a chat's own day.** A continued chat counts
  its whole thread once a turn of it finishes in the window, so an app
  changed over weeks meets the cap sooner each time. The builders' cap was
  raised from 5 to 20 dollars a day; what the cap counts is the server's
  rule.
- **A change of prompt costs every open chat once.** A builder's prompt
  leads its chats, so applying a new one writes each chat to the
  provider's cache again at its next turn: 1.21 dollars for a chat of
  150,000 tokens.
- **A token per app, shares, and a native shell.**

## Open questions

- The word "app" already means a program that holds a token
  ([apps](../apps.md)). Here it also names what the owner builds.
- Resolved in decision
  [0339](../decisions/0339-openui-substrate-apps-replace-a2ui-applets.md):
  Substrate Apps replaces A2UI applets across console and server.
