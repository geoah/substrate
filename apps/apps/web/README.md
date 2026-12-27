# Substrate Apps

A web app where the owner builds small apps over their own records by asking
for them ([the plan](../../../docs/plans/substrate-apps.md)). Each app is one
[OpenUI Lang](https://www.openui.com) program, stored as a record of
`~/apps/app` in the owner's repository and drawn here with one of two
component libraries: OpenUI's page library with Substrate Apps' own
components added, for an app, and OpenUI's dashboard library, for a
dashboard. The substrate stores the data and the apps. The browser talks
directly to its API. React 19, Vite and Tailwind CSS 4, on
[the web kit](../../kit/web/README.md).

It asks for `full` alone ([Full access](../../../docs/apps.md#full-access)):
the builder declares kinds and a built app reaches whatever kinds it is
about, which no scoped token can. A request for `full` installs no package,
so the app applies its own, `~/apps`, through
`POST /api/v1/vocabulary/apply` after connecting: the first time after
asking, and again without asking whenever this build carries declarations
the repository's differ from.

| Screen   | Address        | What it shows                                                                                                                                                                                                                                                                                                     |
| -------- | -------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Connect  |                | the kit's connect screen                                                                                                                                                                                                                                                                                          |
| Set up   |                | what `~/apps` installs and Install; the server's problems when it refuses; a note when no AI provider has a key, the owner's own or the operator's                                                                                                                                                                |
| Apps     | `#/`           | the apps as cards (open, delete), New App (an empty app by name), and the prompt box that starts a build                                                                                                                                                                                                          |
| Build    | `#/build/<id>` | the chat beside Preview and Code; the first message from the prompt box is handed off in memory                                                                                                                                                                                                                   |
| An app   | `#/app/<id>`   | the app in one column on its own surface, with its name, Edit App, a Sources inspector toggle for dashboards, and back; the library's sample while it has no program. The bar leaves its copy of the name out while the app's own heading of that name is on the screen, and shows it once that has scrolled away |
| Settings | `#/settings`   | the kit's sections                                                                                                                                                                                                                                                                                                |

## Install a saved app

Open a built app or dashboard in a browser and choose **Install App** (the
download icon). On iPhone or iPad, use Safari’s **Share** menu and choose
**Add to Home Screen**. To install the builder itself, use the browser’s
install command on the Apps list.

Each saved app has its own install ID, name and icon. The home screen and
browser tab use the same Lucide symbol as the Apps list. An unknown or
missing icon name gets the window symbol. Launching the app opens
`#/app/<id>` in a standalone window, including after sign-in. It reads the
latest saved program from your repository and uses the same Substrate Apps
access. You need a connection to open it. The service worker gets the
manifest from the open tab and caches no records or credentials.

Production builds include the worker. Serve the build over HTTPS or on
loopback. From `apps/apps/web`, check the build in Chrome with three fixture
apps and a simulated connection loss.

```bash
pnpm build
node dev/pwa-check.mjs
```

Set `CHROME_PATH` to use a specific Chromium executable. For a build under
a path, set the same `SUBSTRATE_WEB_URL` for both commands.

## Deploy it

Use the standalone `ghcr.io/geoah/substrate-apps` image on its own HTTPS
origin. Set `SUBSTRATE_WEB_URL` at startup to that origin with a trailing
slash. The console ships with the substrate server and handles approval.
See [deploy the console and Substrate Apps](../../../docs/operations.md#deploy-the-console-and-substrate-apps)
for Docker, the reverse proxy and a sign-in check.

## Run it

The approval page is the console's, so a substrate serving it:

```bash
mise run console:build
SUBSTRATE_DEV_PORT=8131 SUBSTRATE_EGRESS_ALLOW=127.0.0.0/8 mise run dev:up
cd apps && OPENUI_TELEMETRY_DISABLED=1 DO_NOT_TRACK=1 pnpm install
pnpm --filter @substrate/apps-web dev   # http://127.0.0.1:5181, a local app
```

Connect to `http://localhost:8131`. Building an app needs an AI provider
row with a key (the console, Providers).

`@openuidev/lang-core` has an install script that sends telemetry to a
third party. The workspace refuses to run it (`ignoredBuiltDependencies` in
`apps/pnpm-workspace.yaml`); the two variables above are a second guard. In
a development build `@openuidev/react-lang` mounts OpenUI's devtools
widget, which loads its code from a CDN; `vite.config.ts` aliases
`@openuidev/devtools` to a stand-in that mounts nothing
(`src/runtime/devtools.ts`).

The OpenUI packages (`@openuidev/react-lang`, `@openuidev/lang-core`,
`@openuidev/dashboard-library`, `@openuidev/intelligent-ui-library`, and
`@openuidev/react-components`) are pinned exactly: a program's arguments
are positional, so the library's version is part of what a stored program
means, and every app record names the version it was saved under
(`libraryVersion`). `src/runtime/libraries.test.ts` holds the pins to the
installed packages.

## Drive it

`dev/drive.mjs` runs the app in headless Chrome against the dev substrate:
it registers `owner.localhost` through `POST /register` if the substrate
lacks it (no invite code, no second factor), opens the app, connects to the
substrate, signs in and approves on the server's page, runs Set up, and on
Apps creates an empty app, draws the sample, opens a build from the prompt
box, deletes the apps and draws the sample in dark. It writes screenshots
to the directory it is given and logs every response of 400 or more and
any request that leaves localhost.

```bash
cd apps/apps/web && node dev/drive.mjs /tmp/apps-shots
```

Its steps are exported (`launch`, `ensureRegistered`, `connect`,
`signInAndApprove`, `setUp`, `install`, `signedIn`, `createEmptyApp`,
`startBuild`, `deleteApps`, `shot`), so another script starts signed in:

```js
import { launch, signedIn } from "./drive.mjs"
const { browser, page } = await launch()
await signedIn(page) // on Apps, ~/apps installed
```

Sign in once per run and keep the context: the server paces its sign-in
doors per caller (one request per 5 s, register and login in one bucket,
which `ensureRegistered` waits out), and repeated sign-ins of one identity
within a minute stay on the login page. `SUBSTRATE_APPS_URL`,
`SUBSTRATE_URL`, `SUBSTRATE_APPS_IDENTITY`, `SUBSTRATE_APPS_PASSWORD` and
`SUBSTRATE_APPS_BROWSER=chromium` move it.

## A build without a model

`dev/fake-provider.mjs` speaks the OpenAI chat-completions wire, streaming,
with nothing beyond Node, and plays the app builder's part for a books app: a
`query` call for `~/library/book`; where there is none, a `vocabulary` call
with plan true and then applied, which really declares it; a `query`
reading it back; then prose and the whole program, streamed in small
pieces. A later message asking for a rating filter is played as a change
is made: an `edit` view of the app's draft, then one `edit` replace
carrying the six exact replacements that add the filter (1.5 KB against a
program of 7.6 KB), then a sentence and no program. One carrying the
renderer's problems, or one whose context names no draft, answers with
the whole program again. It plays the dashboard builder too (a reading dashboard over the
book kind, or words alone where there are no books), and the app builder
asked for flashcards (it declares `~/language/word` and answers with a
page of them). A request
with no tools is the chooser's, answered in one word from what the owner
asked, or the server's thread title call. It tells the agents apart by the
first sentence of the system prompt and decides the rest from the
conversation's messages.

```bash
cd apps/apps/web
node dev/fake-provider.mjs &                          # http://127.0.0.1:8132/v1
SUBSTRATE_TOKEN=<a full token> node dev/point-provider.mjs fake
# … build. Then, as the substrate seeds the row (any key written before is gone):
SUBSTRATE_TOKEN=<a full token> node dev/point-provider.mjs back
```

The substrate must let its egress reach loopback
(`SUBSTRATE_EGRESS_ALLOW=127.0.0.0/8`, as above).

## A program, without a substrate

`dev/gallery.html` draws one program in the app's frame over rows held in
memory (`dev/fixtures/rows.json`), with the five tools answered in the
page. It is for looking at what the library and the app's styles make of a
program: no sign-in, no server, no model.

```bash
pnpm --filter @substrate/apps-web dev
open 'http://127.0.0.1:5181/dev/gallery.html?p=example'   # the app builder's worked example
node dev/gallery-shot.mjs /tmp/apps-gallery example sample # the same, as pictures
```

`p` is `example` (the app builder's worked example), `dashboard-example`
(the dashboard builder's), `words` (a page of flashcards over records),
`sample` (what an app with no program draws) or the name of a
`dev/fixtures/<name>.openui`; `empty=1` starts with no rows, and `dir=rtl`
lays the page out right to left. A program
named `dashboard-…` is drawn with the dashboard library, any other with
the app library, and `lib=` says otherwise. The fixture's books carry
covers as `data:` addresses, so the page asks no other site for one.
`gallery-shot.mjs` reads `GALLERY_WIDTH`, `GALLERY_HEIGHT`,
`GALLERY_SCHEME` (`light`, `dark`), `GALLERY_CLICK` (what to press first:
a button, a tab or a choice whose name begins with it, several separated
by `|`) and `GALLERY_FULL=0` (the window alone, which is how a sheet or
the bar of screens is seen).

`node dev/gallery-check.mjs` measures the gallery in a real browser, which
the unit tests cannot: they draw the components without layout, so an
overlap or a label cut short passes them. It checks that no text is cut
short on any screen of the worked example at 320, 360 and 390 pixels, that
five screens share the narrowest bar without overlapping, that the dock
rests at the window's foot on a short screen, the keyboard's order, a
refused write in an open sheet, a list reading again after a write, and
the marker and the corner island right to left. It prints a line per
check and exits 1 when one fails. Run it after a change to
`components.css` or to a component's layout, and before showing a
picture.

## The whole walk, as screenshots

`dev/demo.mjs` is one owner's first visit: connect, approve full access, Set
up, ask for an app, see it build, open it over a few records it adds through
the API, ask for a change. It writes a screenshot per step, the chat's text
and the saved program to the folder it is given.

```bash
node dev/fake-provider.mjs &
SUBSTRATE_APPS_IDENTITY=walk.localhost DEMO_PROVIDER=fake node dev/demo.mjs /tmp/apps-walk
```

Without `DEMO_PROVIDER=fake` the provider row is left as it is, so the build
runs on whatever model the row reaches. `DEMO_AFTER_SIGN_IN` is a command run
once signed in, with `SUBSTRATE_TOKEN` and `SUBSTRATE_URL` in its
environment, which is where a row is given its key: no key passes through
the script. A walk wants a repository of its own, since its first shots are
of a first visit. The books it adds carry the addresses of their covers
at Open Library, which the app draws through the substrate's image proxy:
the server fetches them, and the walk still ends with "no request left
localhost". `DEMO_THEN` is more requests, separated by `|`, each built
as an app of its own after the first, through the chooser:
`DEMO_THEN="A dashboard of my reading|Flashcards for the words I am learning"`.

## Module contracts

Three folders under `src/` are modules with a public surface, each its
`index.ts`. Import a module through its `index.ts` alone. `runtime/` knows
nothing of `builder/`, and `builder/` uses `runtime/` through its exports
alone.

### `src/package/`: the `~/apps` package

| Export                                                    | Is                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| --------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `PACKAGE_ID`                                              | `"~/apps"`                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| `APP_KIND`                                                | `"~/apps/app"`                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `DRAFT_KIND`                                              | `"~/apps/draft"`, the copy of an app's program its builder changes, under the app's id                                                                                                                                                                                                                                                                                                                                                      |
| `PACKAGE_KIND`, `KIND_KIND`, `AGENT_KIND`                 | `substrate.reamde.dev/core/package`, `…/core/kind` and `…/core/agent`, the kinds of the three documents                                                                                                                                                                                                                                                                                                                                     |
| `VocabularyDocument`                                      | `{kind: string; metadata: {id: string}; data: Record<string, unknown>}`, one document as the apply route takes it                                                                                                                                                                                                                                                                                                                           |
| `packageDocuments(): VocabularyDocument[]`                | every document of `~/apps`: the package header, the `app` and `draft` kinds, the chooser, then a builder per library. Whatever this returns is what Set up compares and applies                                                                                                                                                                                                                                                             |
| `BUILDER_AGENT_ID`                                        | `"~/apps/builder"`, the app builder: `BUILDER_AGENTS["openui-intelligent"]`                                                                                                                                                                                                                                                                                                                                                                 |
| `builderDocument()`                                       | one builder agent's document, `builderDocument(library = "openui-intelligent")` (below)                                                                                                                                                                                                                                                                                                                                                     |
| `BUILDER_MODELS`                                          | the model records the builders run on, best first: `anthropic:claude-opus-5-5`, `openai:gpt-6.2-sol`, `gemini:gemini-2.5-pro`, one per seeded provider row                                                                                                                                                                                                                                                                                  |
| `builderPrompt(): string`                                 | one builder's prompt, `builderPrompt(library = "openui-intelligent")`: OpenUI's own for that library (inline mode, the record tools, the library's own rules and examples less the ones written for an answer in a chat and not for a stored app), then Substrate Apps' rules and one worked example                                                                                                                                        |
| `APP_TOOLS`                                               | the six tools as OpenUI `ToolSpec`s, what the prompts say of `list_records`, `get_record`, `aggregate_records`, `create_record`, `update_record` and `delete_record`                                                                                                                                                                                                                                                                        |
| `READ_TOOLS`, `toolsFor(library)`                         | the three that read, which a dashboard is given, and the tools a library's programs are given                                                                                                                                                                                                                                                                                                                                               |
| `BUILDER_AGENTS`                                          | the builder of each library: `openui-intelligent` `~/apps/builder`, `openui-dashboard` `~/apps/dashboards`. The Build screen chats with the one the app's library names                                                                                                                                                                                                                                                                     |
| `CHOOSER_AGENT_ID`, `chooserDocument()`, `CHOOSER_MODELS` | `"~/apps/chooser"`, the agent that picks a new app's library, its document, and the small models it runs on (`anthropic:claude-haiku-5-5`, `openai:gpt-6.1-terra`, `gemini:gemini-2.5-flash`)                                                                                                                                                                                                                                               |
| `CHOOSER_PROMPT`, `chosenLibrary(reply)`                  | the chooser's prompt, and the library its one-word reply names (`app`, `dashboard`, `page`; anything else is the app library)                                                                                                                                                                                                                                                                                                               |
| `EXAMPLES`                                                | the worked example each builder teaches with, by library: a books app, a reading dashboard, word flashcards                                                                                                                                                                                                                                                                                                                                 |
| `BOOKS_EXAMPLE`                                           | the prompt's worked example: a whole books app over `~/library/book` (`src/package/examples/books.ts`), which the scripted model also sends                                                                                                                                                                                                                                                                                                 |
| `PackageState`                                            | `{state: "current"}`, `{state: "missing"; ids}` (the package header is absent: the owner has not approved `~/apps`) or `{state: "outdated"; ids}` (the header is there and a document is absent or differs, which Set up applies without asking). `ids` lists every document that is absent or differs                                                                                                                                      |
| `readPackageState(client, signal?)`                       | reads each document's record (`GET /api/v1/<kind>/<id>`) and compares                                                                                                                                                                                                                                                                                                                                                                       |
| `declarationMatches(doc, stored)`                         | whether a stored declaration's `properties` hold every key of `doc.data` with the same value (key order ignored), `version`, `source`, `title` and `declaredBy` aside. A stored reference, `{ref: "<kind>/<id>"}`, reads as the id the document wrote: the server stores an agent's `runsOn`, tool functions and granted kinds that way. A key the stored row has beyond the document is not a difference: an apply merges and never prunes |
| `applyPackage(client, signal?)`                           | `POST /api/v1/vocabulary/apply` with every document; a refusal throws the kit's `SubstrateError` (`message`, `problems`)                                                                                                                                                                                                                                                                                                                    |
| `ensurePackage(client, signal?)`                          | `readPackageState`, then `applyPackage` unless current; answers the state it found. For code that applies without asking: Set up asks before a first install and calls the two itself                                                                                                                                                                                                                                                       |
| `AppKind`                                                 | the kit kind (`defineKind`) of `~/apps/app`, for `useRecords`, `useRecord`, `useKindWrites`                                                                                                                                                                                                                                                                                                                                                 |
| `App`                                                     | `{id, version, name, description, icon, program, library, libraryVersion, thread?: RecordReference}`, every string `""` when absent                                                                                                                                                                                                                                                                                                         |
| `AppDraft`                                                | `{name, program, library, libraryVersion, description?, icon?, thread?: string \| null}`; `thread` is a reference path, `substrate.reamde.dev/llm/thread/<id>`, null clears it. A create sends the four required fields                                                                                                                                                                                                                     |
| `appTitle(app)`                                           | the name, or "Untitled app"                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `hasProgram(program)`                                     | whether the text holds a `root =` statement. New App saves an app whose program is its three header comments alone (`# name:`, `# icon:`, `# description:`), which counts as no program                                                                                                                                                                                                                                                     |

The `app` kind is the plan's table: `name` (string, required),
`description` (text), `icon` (string, a lucide icon name), `program` (text,
required), `library` (string, required: `openui-intelligent` or
`openui-dashboard`), `libraryVersion`
(string, required), `thread` (reference to `substrate.reamde.dev/llm/thread`);
`purpose: internal`, `displayTemplate: "{name}"`.

The builders, one per library (`BUILDER_AGENTS`: `~/apps/builder` for
apps, `~/apps/dashboards` for dashboards), since a builder's prompt is
its library's own and an agent's prompt holds 64 KiB: `purpose:
supporting` and not hidden from chat, since the chat route refuses a
hidden agent. Each runs on `BUILDER_MODELS` with `reasoningEffort: medium`
(every model there takes it) and `maxTokens: 32000` (a program is long,
and the anthropic wire's default of 8192, thinking included, would cut it
short). The app builder's tools are `core/query`, `core/vocabulary` and
`core/edit`; it reads every kind (`*`, and the draft kind by name, since
no glob reaches an internal kind) and writes `core/package`, `core/kind`
and `~/apps/draft`. With no `write` tool, the one record a builder
changes is a draft's text, through `edit`; an app's own record is in no
builder's grant, so what runs is only what the app checked and saved. The
dashboard builder has `core/query` and `core/edit` and writes the draft
alone. Budgets: 16 turns, 32 tool calls, 6 at once, 600 s, and 2000 cents
a day (`BUILDER_SPEND_CENTS_PER_DAY`). The cap was 500: a continued chat
counts its whole thread once a turn of it finishes in the window, an app
has one chat for as long as it is changed, and one app's chat passed 5
dollars at its eleventh request. A description is one sentence of 200
characters at most, which the server holds an agent to.

The chooser, `~/apps/chooser`: hidden from chat and called through the call
route (`POST …/core/agent/~%2Fapps%2Fchooser/call` with `{input}`), no
tool, no grant, one turn, on each row's small model. `chooseLibrary`
(`src/builder/choose.ts`) calls it at a new app's first message and takes
the app library whenever it fails or is slow.

The app builder's prompt adds to OpenUI's: its three tools against the
app's six; whether the thing keeps anything at all (a calculator needs no
records); read, then declare with a plan first, then read back; the
architect's rules for a declaration; the six tools and the flat row; a
new app's answer as prose and one fenced `openui-lang` block holding the
whole program, opening with `# name:`, `# icon:` and `# description:`; a
change to an app that exists as exact edits to its draft (below),
answered in a sentence; and what an app is made of, with Substrate Apps'
own components: a head row whose right side is an `Island` of the lesser
controls of the screen that is open (sorting behind an icon, a switch of
layout), the one main action floating in an `Island` at the bottom
corner, screens in a bar of `Tabs` and views inside a screen as `Tabs`
`"pill"`, a list as `Records` that opens as a wall of pictures where
records have them and says so when it shows only its first rows, two
lines above it and no more (a search box and one filter: OpenUI's
`SegmentedControl` for up to four short choices, `Chips` for more or
where each carries its count; any other filter goes behind an icon in the
head), one record in a `Dialog` read by `get_record`, with a `Progress`
for how far along it is and a Delete that asks first, adding and editing
in one `Dialog` with a `Form`, a `DatePicker` for a day, several values of
one property (tags) as a list in a `Tags` field over a property declared
`repeated`, a list that reads its first 200 rows and ends in a button for
more, numbers from a second query that say so where it holds more than
they counted, `Empty` for nothing to show, a write as the `Mutation`
alone (the renderer reads the queries again and says a refusal itself,
so a program runs no query after a write and draws no notice for one),
never `@ToAssistant` or a Button with no action, nothing of the owner's
data written into the program, rows that fold on a phone. The dashboard builder's adds where the numbers come
from: rows read once per kind and period with `date`, `range` and
`period` (or rolled up on the server via `aggregate_records` for large
collections or observation metrics), reduced with `@Count`, `@Sum`, `@Bucket`
and `@GroupBy`, and that a card may hold a list of records. Each prompt ends with one worked
example over the record tools (`src/package/examples/`), which is what a
model copies the look of: the app's is a books app that opens on a wall
of covers under a search box and one row of choices, with three screens,
a sheet for one book and a form. The first worked example opened on a
list under five rows of controls, and what a real model built from it
did too.
Nine of the page library's own rules are left out of the app builder's
prompt (`NOT_FOR_APPS` in `src/runtime/libraries.ts`): six written for a
model answering a question with a page, and three that these rules and the
worked example say in their own way. The prompt is capped, and each rule
costs it.
`src/package/builder.test.ts` holds every prompt under the agent's 64 KiB
limit (each is between one and two KiB under) and parses
every program they teach, the scripted model's and the captured streams',
with the parser of the library each is in. `src/package/example.test.tsx`
uses the worked example as a person would, over a fake substrate: a
book's own rating from the Reading screen, an empty form after an edit
was cancelled, a Delete that asks, tags saved as a list, a refused write
said in the open sheet. A builder copies what the example does, so what
it does wrong is done wrong in every app.

### `src/runtime/`: drawing a program

| Export                                                      | Is                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `AppRenderer`                                               | React component. Props: `program: string`, `library?: string`, `isStreaming?: boolean` (default false; while true OpenUI draws what has arrived and holds forms), `toolProvider?: ToolProvider`, `inspectSources?: boolean`, `onInspectSourcesChange?: (open: boolean) => void`, `onErrors?: (errors: ProgramError[]) => void` (called only when the set changes, `[]` once none is left), `onAction?: (event: AppAction) => void`, `className?` |
| `AppRendererProps`                                          | its props                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| `LIBRARY_META`, `LIBRARY_IDS`, `LibraryId`, `LibraryMeta`   | light metadata for the two component libraries (`openui-intelligent`, `openui-dashboard`) without pulling OpenUI component bundles into initial screens                                                                                                                                                                                                                                                                                          |
| `loadLibrary(id)`, `peekLibrary(id)`, `useLibrary(id)`      | on-demand dynamic loaders and cache (`loadIntelligent.tsx`, `loadDashboard.tsx`), each returning `{id, version, label, blurb, library, root, prompt(extra?), Theme}` with Substrate Apps' purple accent theme applied                                                                                                                                                                                                                            |
| `libraryMetaOf(id)`, `isLibraryId(id)`                      | light metadata for the library a record names, defaulting to the app library (`DEFAULT_LIBRARY`); whether an id is one this build draws                                                                                                                                                                                                                                                                                                          |
| `AppFrame`                                                  | React component. Props: `children`, `library?`, `above?`, `below?`. The column and the surface a program is drawn on                                                                                                                                                                                                                                                                                                                             |
| `AppAction`                                                 | OpenUI's `ActionEvent`: `{type, params, humanFriendlyMessage, formName?, formState?}`                                                                                                                                                                                                                                                                                                                                                            |
| `ProgramError`                                              | OpenUI's `OpenUIError`: `{source: "parser" \| "runtime" \| "query" \| "mutation"; code; message; statementId?; component?; path?; toolName?; hint?; severity?: "warning"}`                                                                                                                                                                                                                                                                       |
| `hasBlockingErrors(errors)`                                 | any problem that is not a warning                                                                                                                                                                                                                                                                                                                                                                                                                |
| `isFatal(error)`                                            | a problem that leaves nothing drawn: `parse-failed`, `parse-exception`, or a `no-root` that is no warning                                                                                                                                                                                                                                                                                                                                        |
| `describeProgramErrors(errors): string`                     | one line per problem, `- [source/code] statement s, component C: message (hint)`, for sending back to the builder                                                                                                                                                                                                                                                                                                                                |
| `SAMPLE_PROGRAM`                                            | a program with a table, a bar chart and a form in tabs, drawn for an app with no program                                                                                                                                                                                                                                                                                                                                                         |
| `ToolProvider`                                              | `Record<string, (args: Record<string, unknown>) => Promise<unknown>>`, the shape OpenUI's renderer calls                                                                                                                                                                                                                                                                                                                                         |
| `TOOL_NAMES`, `ToolName`                                    | `list_records`, `get_record`, `aggregate_records`, `create_record`, `update_record`, `delete_record`                                                                                                                                                                                                                                                                                                                                             |
| `createToolProvider(client: SubstrateClient): ToolProvider` | the plan's six tools under the client's token. Make one per client and keep it (`useMemo`): the renderer refreshes over what one provider has read. `list_records` also takes `date`, `range` and `period`, reads past a page for a `first` over 500, and every row carries a `<name>Number` beside a decimal, money, quantity or duration; `aggregate_records` delegates server-side rollups to `GET /api/v1/records?aggregate=…`               |
| `Row`, `RecordList`, `AggregateRows`                        | a record as a tool answers it, `{id, kind, ref, title, version, createdAt?, updatedAt?, ...properties}`, `list_records`'s `{rows, count}`, and `aggregate_records`'s `{rows, unit?, from?, to?}`                                                                                                                                                                                                                                                 |
| `toolActivity(provider)`, `ToolActivity`, `ToolEvent`       | a provider's client, the kinds its tools have read, and a subscription to what they read (`{type: "read", kinds, cursor?}`) and write (`{type: "wrote", kind}`); undefined for a provider `createToolProvider` did not make                                                                                                                                                                                                                      |
| `isOpenableUrl(url)`                                        | whether `@OpenUrl` opens it: an absolute `http:` or `https:` address                                                                                                                                                                                                                                                                                                                                                                             |

When you reopen a saved app, it restores search, sort, layout, date range,
status and named filters from this browser's repository cache. Saving a
new revision resets those choices. Signing out clears the cache.

Dashboard 1.2 reads a table's search from a variable such as `$search`.
If an older dashboard passes literal text, the table ignores it and the
app shows a version warning. Use Edit App to bind the table to a search
filter. Opening a dashboard leaves its saved program unchanged.

The renderer draws a program with the library its `library` prop names
(the app record's), loaded lazily on demand and wrapped in Substrate Apps'
purple accent theme (`src/runtime/theme.ts`), in the system's light or
dark. For dashboards, toggling **Sources** mounts `Provenance`
(`src/runtime/Provenance.tsx`) using `@openuidev/react-lang`'s
`useDataSources()` and `readSourceTarget()` so clicking any tile, chart, or
table traces its queries, formulas, and `$variable` filters. Both libraries
style themselves at run time and need no stylesheet of OpenUI's. A record that names a library this build
does not draw is said so in place of the program, and the app is built
again from its build screen (below). `src/runtime/styles.css` loads what
is left:

- **Inter, from the app's own files** (`@fontsource/inter`, weights 400 to
  700), since OpenUI's type tokens name it. The static weights, not the
  variable font: the components set the weight axis to regular on text
  whose token asks for a heavy weight, which only a variable font obeys.
- **The surface a program is drawn on** (`.app-surface`, OpenUI's
  `--openui-foreground`), and the renderer as a container named `app`, so
  a component lays itself out for the width a program is drawn at (a
  phone, the build screen's preview) and not the window's.
- **Substrate Apps' own components' styles** (`components.css`), which
  read the theme's `--openui-*` variables and so follow its light and
  dark.

`AppFrame` is where a built app is drawn: one column on that surface, as
wide as its library reads well at (an app 820 pixels, a dashboard 1440 and
its own padding), with what the app says about the program (`above`,
`below`) outside it. The surface is painted inside the library's theme
provider, which sets its colours on an element of its own and nowhere
outside it.

### The components Substrate Apps adds

OpenUI's page library was made for an answer in a chat: it has layout,
text, inputs, a grid, a tile anything can sit in, charts and drawings, and
nothing an app over records is made of. `src/runtime/components/` holds
what is added to it, each a React component with a schema
(`defineComponent`), so a program calls it like any other and a builder's
prompt lists it with the rest. `COMPONENTS_VERSION` is the last part of a
library's version and rises when a component's props, which are
positional in a program, change.

| Component               | Arguments                                                                                         | Is                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| ----------------------- | ------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Tabs`, `Tab`           | `Tabs(tabs, value?, variant?)`, `Tab(label, children, icon?, badge?)`                             | views one at a time. `"bar"` is an app's main screens: on a phone a capsule of glass floating in the dock at the bottom of the window, its segments of one width, on a wide screen a row above the screens. Inside a screen, `"pill"` is two to four views as one segmented track, drawn as OpenUI's own segmented control is, each segment as wide as its label and a share of the room left, and `"line"` (the default) is for more, scrolling sideways with a fade at the end that has more. A marker slides to the open tab in a bar and in pills, placed where that tab was measured. The arrows, Home and End move between tabs, the other way about where text runs right to left. `value` is a `$variable` holding the open tab's label A panel of words alone is a stop for Tab, since it has nothing else to stop on. One bar is docked: a second, written in a screen of the first, stays where it is written                       |
| `Dialog`                | `Dialog(title, open, children, size?)`                                                            | a sheet over the screen for one record or a form, rising from the bottom of a phone and centred on a wide screen. It is drawn in the page's body and is modal by hand, not the browser's modal dialog: that one makes everything outside itself inert, and OpenUI draws a Select's menu, a DatePicker's calendar and a Popover's panel in the body, where a modal sheet hid them. What was in the body when the sheet opened is inert while it is open, Escape closes what is drawn over it first, and the focus goes back to what opened it. `open` is a `$variable`; its children are drawn only while it is true. Its title has two lines before it is cut short. A write the server refused while it is open is said at the top of the sheet. It takes the focus itself when it opens, so it is read out by its title and no control is ringed. Where the program draws the server's words in a notice of its own, the sheet's is left out |
| `Records`, `RecordItem` | `Records(items, layout?, columns?)`, `RecordItem(title, subtitle?, leading?, trailing?, action?)` | a list of records, a row each (what leads it, two lines, what trails it, a chevron when a tap does something); `layout "grid"` draws the same items as tiles, the picture on top, with three lines for a title; `columns` is how many fit across a phone, and a wider screen fits more. Up to three across, a tile is never drawn under 92 pixels, so a narrow phone draws one fewer. A row with an action is tapped anywhere on it, and its button is its words, stretched over the row: what it trails with may be a button of its own                                                                                                                                                                                                                                                                                                                                                                                                       |
| `Chips`                 | `Chips(value, options)`                                                                           | one row of choices for a filter over a list, each with an optional count. It scrolls sideways and never wraps, so a filter of six values costs the screen one line; the end that has more fades, and the chosen one is scrolled into sight. By the keyboard it is a group of radios: one stop for Tab, and the arrows choose                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `Island`                | `Island(children, float?)`                                                                        | a capsule of glass around a few controls, as one group (the head's icons). With `float` it is drawn in the dock and stays in the window as the screen scrolls: `"bottom-end"` in the corner, for one round main action, `"bottom"` in the middle, for the actions or the total a long screen keeps in reach. Inside a `Dialog` a floating one holds to the foot of the sheet                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `Image`                 | `Image(src, alt, aspectRatio?, radius?, fit?)`                                                    | replaces the page library's own, argument for argument. A picture on another site is fetched through the substrate's image proxy (`GET /api/v1/images?url=`) under the app's token and drawn from a blob, so that site never sees the owner's browser. Pictures are fetched only once they are near the screen, three at a time: a list of a hundred covers asked for at once held every connection the browser has to the server, and the save of the program that drew it waited ten seconds. Without a substrate (the gallery) the address is loaded as it is                                                                                                                                                                                                                                                                                                                                                                               |
| `Popover`               | `Popover(trigger, content)`                                                                       | the page library's own, drawn as it draws it and printed in the prompt as it prints it. Its trigger is named for what its panel holds (a `RadioGroup`'s "Sort by"), where the kit calls every trigger "Show details": an icon that sorts and one that filters, side by side in a head, were both read out as that                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `Rating`                | `Rating(value, max?, action?)`                                                                    | stars. A number is shown; a `$variable` is set by a tap (a tap on its own star clears it) or by the arrows (Backspace clears it), and `action` then runs                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `Tags`                  | `Tags(value, label?, options?, placeholder?)`                                                     | a field for several values of one property, declared `repeated`: each a pill with its own remove, and a place to type the next. `value` is a `$variable` holding a list. Enter or a comma adds what was typed, as does leaving the field; Backspace takes the last away; a value is kept once whatever its capitals. `options` are offered to tap, less what is chosen, and may be other records' values as a program plucks them (a list of lists). It also reads text with commas, which is how a kind with no repeated property keeps several                                                                                                                                                                                                                                                                                                                                                                                               |
| `Progress`              | `Progress(value, max?, label?)`                                                                   | how far along something is, as a bar: a share of `max` (100 when absent), with `label` over it and the share as a percentage. A value of null is an empty bar                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| `Facts`                 | `Facts(items)`                                                                                    | one record's facts as label and value rows; a row with no value is left out. A yes or no reads Yes or No, several values as a list, and a record referred to by its title                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| `Notice`                | `Notice(title, text?, tone?, children?)`                                                          | a message in a tinted box: a warning, a limit reached. Not for a refused write, which the renderer says itself                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `Empty`                 | `Empty(title, text?, icon?, children?)`                                                           | what a list shows in place of nothing, with the button that adds the first                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |

**The dock.** The renderer has one layer, `.sa-dock`, that stays at the
bottom of the window as a program scrolls. A phone's bar of screens and
every floating `Island` are drawn into it through a portal, wherever in
the program they were written, so they share a line where they fit (the
bar on the left, a middle island, a corner island on the right), go one
above the other where they do not, and never cover each other. It is
first in the document, so a keyboard and a screen reader come to the bar
before the screen it switches, and last on the screen, after the program,
so the end of a screen is never under it. While something floats, the
renderer is at least as tall as the room its scroller has for it, and the
dock holds one place: on a screen of two rows it is at the window's foot,
as on one of a thousand, and it does not move when a person goes from one
to the other. For that the renderer measures what stands under it in the
page (`--sa-tail`, a surface's padding and the page's) and how tall
filling the window makes it (`--sa-fill`), since each host frames a
program its own way. It also measures its own width (640 pixels is a
desk) and says so to its components, since a program may be drawn narrow
in a wide window: a bar is docked at a phone's width and stays above its
screens at a desk's.

**Glass.** What floats shares one material, `.sa-glass`: a tint of the
surface that what is behind shows through, blurred and richer in colour,
with a light edge above and a shadow under it. It is the look of Apple's
Liquid Glass and not its bending of what is behind, which only one
browser engine can draw. The tint is three quarters of the surface, so a
label on it reads over a bright picture even where the blur is not drawn.
Where the system asks for less transparency or more contrast it is the
plain surface, and nearly so in a browser that cannot blur what is
behind.

**Text that is cut short.** A label is cut only where the alternative is
worse: a tile's title after three lines, a row's after two, a sheet's
title after two, a bar's label where five screens share the narrowest
phone. A segment of pills is as wide as its label, a row's trailing badge
wraps to a second line before it is squeezed, and a row that scrolls
sideways fades at the end that has more, so what the edge cuts through
reads as more to come.

The dashboard library gets `Records`, `RecordItem`, `Image` and `Notice`:
a card's content may be a list of records or a notice beside the
library's own (`slots: ["Card.content"]`). It also gets the page library's
functions a dashboard has a use for (the clock, `@GroupBy`, `@Bucket`).
Two of the page library's components are left out, `HtmlView` and
`YouTube`, which load from other sites.
`src/runtime/components.test.tsx` draws each from a program over a fake
substrate.

What the renderer does beyond OpenUI's:

- **Live refresh.** With a provider from `createToolProvider`, it follows
  the change feed (`GET /api/v1/changes?watch=1`) over exactly the kinds
  the program has read, from the position of the read that added each, and
  runs every query again 250 ms after a change to one, and at once after
  the program's own write, so a program does not `@Run` its queries after a
  mutation, and its builder is told not to. The same holds over tools that
  say nothing of what they do (the gallery's rows in memory): the renderer
  hears their writes itself. OpenUI gives a host no call that reruns queries; its query
  retry does, when no query has failed, so a refresh is that retry (with a
  failure standing it retries the failed ones, and the rest once it
  clears). The program is not remounted: what a person typed stays, and the
  rows shown stay until the new ones arrive. The cost is every query of the
  program read again per change (a burst of changes is one read), one more
  read after the program's own write when the feed carries it, and one open
  feed per drawn program.
- **Problems are visible.** A query the server refused hides the program
  (still mounted) behind a notice with the server's words and Try Again, so
  it never reads as no rows; a refused mutation is said in the dock, which
  stays in the window wherever the screen has scrolled to, and at the top
  of an open `Dialog`, which covers the dock, until it is dismissed, and
  again when the write is tried again; a fatal problem says the program
  draws nothing. Each also reaches `onErrors`. So a program draws no notice
  of its own for a refused write.
- **A loading line.** While the program's queries are out, a thin line
  runs along the top of the program, and only once a read has taken a
  third of a second: every write is followed by a read, and a mark that
  showed at once would flicker at each. OpenUI's own mark is a ring in the
  corner, where an app has its head's icons.
- **Actions.** `@OpenUrl` opens an `http:` or `https:` address in a new tab
  with `noopener,noreferrer`, and nothing else; every other event goes to
  `onAction`, which a built app does not pass, so `@ToAssistant` does
  nothing there.

### `src/builder/`: the build

| Export                               | Is                                                                                                                                                                                                                                                                                                                                                                                                                     |
| ------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `BuildScreen`                        | React component for `#/build/<id>`: the chat with `~/apps/builder` beside Preview and Code (side by side from 900 px, one at a time below), a header with the app's name, its save state, Open and back. Sends `prompt` once, then drops it from the address. Opening an app with a `thread` shows that chat and continues it; a new app's thread is kept in this browser until the first save writes it on the record |
| `BuildScreenProps`                   | `{appId: string; prompt?: string; onBack: () => void; onOpen: () => void}`. `appId` is an app record's id, or a fresh UUIDv7 no record has yet (from the prompt box), which the build's first save creates with a PUT on that id. `onOpen` goes to `#/app/<appId>`                                                                                                                                                     |
| `BuildSession`                       | one build, the screen's state machine: `send(text)`, `stop()`, `continueRun()`, `repairAgain()`, `resume(thread)` (reads the chat back and attaches to a running turn), `savedByHand(program)`, `adoptWorking(program)`, `edited`, and `subscribe`/`getState` for `useSyncExternalStore`. Takes `BuildDeps`                                                                                                            |
| `BuildDeps`                          | `{client, agent, check(program): Promise<ProgramError[]>, save(BuildSave): Promise<boolean>, draft?: BuildDraft, onThread?, newId?, maxRepairs? (2)}`. The screen's `check` draws the program off screen with the preview's tools and answers once the renderer has gone quiet                                                                                                                                         |
| `BuildDraft`                         | `{path, read(): Promise<string \| null>, write(program): Promise<void>}`: the draft record a builder changes, `~/apps/draft/<appId>`. The screen reads and writes it straight through the client                                                                                                                                                                                                                       |
| `BuildState`                         | `{phase, items, thread?, preview, previewStreaming, working, problems}`. `preview` is what the preview draws: the reply's program as it streams, else `working`, the last program that drew without blocking problems                                                                                                                                                                                                  |
| `BuildPhase`                         | `idle`, `loading`, `sending`, `streaming`, `checking`, `saving`, `stopping`                                                                                                                                                                                                                                                                                                                                            |
| `BuildSave`                          | `{program, header: ProgramHeader, thread?}`, what a save writes                                                                                                                                                                                                                                                                                                                                                        |
| `ChatItem`                           | one entry of the chat: `user` (with `withEdits`), `reply` (the reply split by `extractProgram`), `activity` (a tool call or a step in plain words), `repair` (problems sent back), `notice` (a refusal, a failure or a stop, with a link or an action)                                                                                                                                                                 |
| `extractProgram(reply): ReplyParts`  | the last `openui-lang` block of a reply, open or closed (`{before, after, program: string \| null, open, lines}`); a half-arrived closing fence is not the program's                                                                                                                                                                                                                                                   |
| `readHeader(program): ProgramHeader` | `{name, icon, description}` from the three header comments, `""` for one missing                                                                                                                                                                                                                                                                                                                                       |
| `sameProgram(a, b)`                  | equal but for whitespace at the ends of the program and its lines                                                                                                                                                                                                                                                                                                                                                      |

A turn: the message goes to the chat route (`messageId` set, the app's
thread once it has one); tool events show as lines; the reply's program
goes to the preview as it arrives. When the run ends `ok`, the program is
checked: blocking problems go back to the builder as the next message, at
most twice, and a program with them is never saved over a working one;
without them the record is written (a create on `appId` the first time,
then a patch of `program`, `library`, `libraryVersion`, the header's
fields and `thread`). A stream that ends with no `done` (or with an
`error` that carries no cause, or `lagged`) is attached again through the
thread's `events`, twice at most. A refusal before the run (no provider
key, a spend cap, a busy thread) and an `error` event say what the owner
can do, the provider's case linking the console's Providers page on their
substrate.

**A change is made by edits, not answered whole.** A program that exists
is kept in a draft record, `~/apps/draft/<appId>`, and a turn about it
names the draft in the chat's `context`, so the engine shows the builder
`about: substrate://~/apps/draft/<id>`. The builder changes it with the
server's `core/edit` tool
([decision 0240](../../../docs/decisions/0240-an-agent-changes-long-text-by-exact-replacement-against-the-version-it-read.md)),
which is Anthropic's text editor tool's contract: `op: view` answers
numbered lines and the record's version, and `op: replace` applies a list
of `{old, new}`, each matching exactly one place, against that version,
all or none. The session:

- writes the working program to the draft before the owner's message,
  only where the draft differs, so the version the builder last saw stays
  good and it can replace without viewing again;
- draws the draft in the preview after each replace lands;
- when the run ends with no program in the reply, reads the draft, and
  where it is not as the turn found it, checks it and saves it into the
  app exactly as it does a program answered whole;
- sends blocking problems back to be fixed in the draft, a first build's
  included: a program that did not draw is put in the draft, so its repair
  is an edit and not a second whole answer;
- says so in one line where the draft is not as the builder left it (the
  owner changed the program by hand, or a change was not saved), in place
  of the whole program it used to lead with.

A reply that does carry a program (a new app, or a change to most of its
lines) is taken as before and wins over the draft. Where the draft cannot
be written (a repository whose `~/apps` predates it), the turn names no
draft and the builder answers whole.

On a real model (Claude Opus 5.5) and a program of 201 lines and 30 KB,
a change answered whole took 66 to 132 s and cost $0.36 to $0.56, the
one-line ones included. As edits, three changes took 16, 17 and 25 s. The
two made on a warm cache cost $0.11 and $0.17, and wrote 773 and 2,008
tokens where a whole answer wrote 13,000 to 18,000.

**An app saved in a library that is gone is built again.** Apps were
first built in OpenUI's default library (`openui`), which this build no
longer carries. Such an app's page says so in place of its program, and
its build screen offers Build It Again: one request, in a new chat, that
hands the builder the old program as what the app did and asks for it
anew over the same records (`BuildSession.rebuild`). The save writes the
new program, library and version over the old. A chat another agent
began (a builder a later build renamed or dropped) is not continued
either: the next message starts a new one. On the real model, a
201-line app in the default library came back as 118 lines in the app
library in 124 s for $0.71, with every screen it had and three it lacked
(a wall of covers, a bar of screens, pickers for days).

`src/route.ts`'s `useRoute()` answers `[route, go]`, and
`go(route, {replace: true})` moves without a history entry; an initial
prompt from the Apps screen's box rides in memory rather than the URL hash,
so links never auto-start builds.

## Files

| File                                           | What                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                    |
| ---------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `src/main.tsx`                                 | the manifest (`full`, no details) and `SubstrateApp`, over `AppKind` once Set up has installed it (`src/setupState.ts`)                                                                                                                                                                                                                                                                                                                                                                                 |
| `src/App.tsx`                                  | the routes, behind `SetupGate`                                                                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `src/screens/`                                 | Set up (`SetupGate.tsx`), Apps, An app, Settings, and the AI provider note                                                                                                                                                                                                                                                                                                                                                                                                                              |
| `src/package/`, `src/runtime/`, `src/builder/` | the modules above                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `dev/drive.mjs`                                | the browser harness                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| `dev/demo.mjs`                                 | the whole walk as screenshots (above)                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| `dev/fake-provider.mjs`                        | a scripted builder model on `:8132` (below)                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `dev/point-provider.mjs`                       | points a repository's `anthropic` row at the fake (`fake`) or back (`back`)                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `dev/gallery.html`, `dev/gallery.tsx`          | a program drawn as the app draws it, over rows in memory: no substrate, no model (below)                                                                                                                                                                                                                                                                                                                                                                                                                |
| `dev/gallery-check.mjs`                        | the gallery measured in a real browser: text cut short, overlaps, the dock, the keyboard (above)                                                                                                                                                                                                                                                                                                                                                                                                        |
| `dev/gallery-shot.mjs`                         | the gallery as pictures                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |
| `dev/fixtures/`                                | the books change's program, the gallery's rows (`rows.json`), two programs a real model wrote (`dashboard-spending.openui`, `tip-splitter.openui`), two written by hand, one to show pill tabs and islands (`islands.openui`) and one of the components at their edges (`edges.openui`: five screens, long labels, a row with a button of its own, a refused write), and two chat streams captured from the real route: a build (`book-build.ndjson`) and a change made by edits (`book-change.ndjson`) |
