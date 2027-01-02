# Web console

The console is the substrate in a browser: a single-page app served by the
substrate itself at `/`, talking to the same public surface as every other
client. It reads the whole repository and writes through the same public verbs,
so nothing it does needs an endpoint no other client has.

The server image includes the console. The optional Substrate Apps builder
runs separately. See [deploy the console and Substrate Apps](operations.md#deploy-the-console-and-substrate-apps).

Sign in with your name and password, then the current 6-digit code if your
account has a second factor ([users and tokens](auth.md)). If you can open
several repositories, choose one. All tabs on this server in the same browser
profile share one [token record](auth.md#tokens). Signing out, signing in or
renaming the repository in one tab resets the other tabs. Save edits first.
Use separate browser profiles to keep two sign-ins open at once.

The console saves the sign-in encrypted in this browser. On upgrade it
keeps an older sign-in until it can save the encrypted copy. Where secure
browser storage is unavailable, including over plain HTTP away from
localhost, a new sign-in lasts only until you reload or leave the page and
cannot open another tab. Use HTTPS and allow site storage to stay signed in
across reloads.

**Sign out** clears this browser’s sign-in immediately and asks the server to
revoke that token. If the server can’t confirm, the console warns you that a
copy of the token may still work. Once online, sign in again and use
**Settings → Sessions → Sign out everywhere** to end all sign-ins,
including apps and scripts ([what this ends](auth.md#signing-out-everywhere)).
Signing out of this browser alone leaves other tokens and connected providers
in place. It cannot undo a write the server already received.

Register at `/register`, with the invite code as the first field where the
server reads one.

Registration has no key step. A server older than the console (below `auth`
revision 2, [decision 0264](decisions/0264-a-repositorys-secrets-travel-with-its-host-key-or-are-left-behind-by-the-operators-choice.md))
still makes a recovery key for the new repository and answers with it once;
against such a server the page shows it first, under **Save your recovery
key**, with a copy button and **Saved, continue**, because that answer is the
only copy. `substratectl register` prints it the same way.

Once the repository exists, registration asks "What should we call you?".
**Continue** creates your own contact (a
`substrate.reamde.dev/core/contact` record under a minted id, a
known person whose `substrate` is your repository's name) and writes the core
setting `substrate.reamde.dev/core/ownerContact` with that contact's id
([decision 0231](decisions/0231-a-contact-is-a-core-kind-of-the-owners-data-and-a-setting-names-the-owners-own.md)).
The step has no skip: the page goes where registration lands once the name
is saved. A repository registered before this step sets the name under
Settings, Account, **Your name** (`/settings/name`), which also renames it
later.

## What it is for

The console is built around four things, and Home opens on one card for each:

- **Your data**: the collections you keep, and the copies your providers
  bring in. A collection is every record of one kind.
- **Providers**: the outside services the substrate uses a key or a sign-in
  for: the accounts that bring data in, the tools your agents call and the AI
  models they run on.
- **Agents**: the assistants that work on your data, in a chat.
- **Tools**: everything that can act on your data besides you, each saying
  what it may see and change and when it runs.

Everything else (History, Search, Settings) serves those four, and there is
no inbox: a change an agent suggests is a card in its thread, and a merge
request is reached from the records it names
([0130](decisions/0130-the-console-serves-four-things-and-its-navigation-follows-them.md)).
[The console's design guide](console/design-guide.md) describes what every
page shares (the two readers, layout, tokens, words and accessibility), and
[the element catalogue](console/elements.md) the components they are built
from.

## Navigation

The sidebar holds, top to bottom:

- the repository name, which opens the account menu: **Appearance** and
  **Sign out…**, which asks first;
- a search button that opens ⌘K;
- the places: **Home**, **Agents**, [**Scheduled**](#scheduled) and
  [**Observations**](#observations), the last only where some kind records
  measurements;
- **Favorites**;
- **Data**: **All data**, then the collections;
- at the foot, **Manage**: **Providers**, with the provider packages added
  plus the AI models with a key counted beside it, **Secrets**, **Tools**,
  **History** and **Settings**. Settings opens General and unfolds its five sections
  (General, Sessions, Apps, AI assistants, Developer) beneath it; its chevron
  folds them.

Collapsed, the sidebar peeks over the page while the pointer rests at the
window's left side or on its toggle.

The collections are sorted by the package that declares them, and every
surface that lists collections (the sidebar, ⌘K, All data) uses the
same sections:

- **One section per package** that holds your records, titled by the
  package's word (**Training**, **Health**, **Tasks**) and ordered by it:
  your own packages, the samples you added, any other authority's that is
  neither a provider's nor the substrate's machinery, and the substrate's
  packages that hold your records, `observations` and the well-known
  catalogues (`health`, `labs`, `clinical`,
  [0192](decisions/0192-observations-is-seeded-and-the-well-known-catalogues-are-first-party-packages.md)).
  Two packages that share a word under different authorities each carry the
  authority as well (**Training (geoah.me)**, **Training
  (substrate.reamde.dev)**), the repository's own first. This is what you
  create and change, and what your providers' adapters write for you. The
  package is the section because it is what one publisher versions and ships
  together; an authority publishes unrelated packages, and an app's packages
  are read and written by other apps and providers too
  ([0211](decisions/0211-the-console-groups-collections-by-package.md)).
- **From _Provider_**: one section per provider (**From Google**, **From
  GitHub**), holding the copies that provider keeps up to date. The sidebar
  lists it once the provider's four set-up steps on
  [Providers](#providers) are done, or while any of its collections holds a
  record, so a set-up started and left adds no empty collections there and
  what a disconnected provider brought in stays listed. All data, ⌘K and the
  provider's own page list it either way.
- **Contacts** and **Assistant**: the kinds of the substrate's machinery
  packages that hold your own data (`core/contact`, `llm/memory` and
  `llm/instruction`,
  [0231](decisions/0231-a-contact-is-a-core-kind-of-the-owners-data-and-a-setting-names-the-owners-own.md)),
  listed under the purpose each declares. Contacts is a section of its own,
  named for the kind, and a contact's page has one crumb, the collection.
  **Assistant** holds Memories and Instructions together, the facts your
  agents keep and the standing direction you give one of them, and their
  pages read "Assistant / Memories".
- **Substrate**: the substrate's own machinery, the `core`, `llm` and
  `console` packages under `substrate.reamde.dev`. Turn on **Show internal
  kinds** in **All data** or **Settings → Developer** to list this section
  in the sidebar. Apart from the owner data above, every kind in these
  packages reads as `internal`, whatever it declares.

What a section lists is decided by each kind's declared
[`purpose`](vocabulary.md#the-reserved-keys)
([0133](decisions/0133-a-kind-declares-its-purpose.md)): `primary` is a thing
you browse and open directly, `supporting` is a detail of another kind,
reached from the records it belongs to, and `internal` is machinery. A kind
that declares none reads as `primary`, so a kind you or an agent declares is
listed without anyone classifying it, and every kind of the substrate's
machinery reads as `internal`. A section lists its primary collections by
default. **Show internal kinds** also lists internal kinds in their own
sections, including those in provider packages. A section heading folds its section away and
remembers it; provider sections start folded, the others open. Resting on a
collection opens its card beside the sidebar: what it holds, where it comes
from ("Made by _agent_" for an agent's app), how many records it has and its
reference. Hovering a collection also shows a star that adds it to
**Favorites**, above the sections, where up and down controls reorder it.

**⌘K** (Ctrl-K elsewhere) jumps to a collection, a record or a page.
Type `book` and press Enter to open the Books table. The console matches
installed kinds locally. An exact singular name, plural name or kind
reference goes straight to the top without a record search. If several
tables share a name, use the package or full reference to narrow the list.

For a prefix like `boo`, **Collections** lists matching tables as you type.
After a short pause, **Records** shows up to five word matches from primary
records. Choose a row with the arrow keys and Enter, or click it. The last
option sends your query to the [Search page](#search), even when it names
a kind.

If a hidden internal kind matches, **Show internal kinds** appears below
the search box. Turn it
on to see the collection and its full reference. **Search internal records**
also searches the contents of those collections and supporting records.

The header above every page is a breadcrumb that reads as where the page sits:
`Health / Workouts` or `From Google / Contacts` for a collection, its first
crumb opening the package's page, then the record's title. A parent crumb
keeps its label up to a cap and the page's own crumb is cut first; on a phone
the trail shows only the parent and the page.

### Technical details

The console always speaks in everyday words. Each
fact a developer or an agent author needs sits on the page it belongs to
([0340](decisions/0340-the-console-drops-the-technical-details-switch-and-a-developer-fact-sits-where-it-is-used.md),
which supersedes
[0131](decisions/0131-the-console-writes-for-two-readers-behind-one-switch.md)):

- a record's **⋯** menu: **Copy reference** and **View YAML**; its
  **Advanced** tab: what it is connected to, where it comes from, merges,
  history and the **Record details**;
- a collection's **⋯** menu: **View definition (YAML)**, **Copy kind
  reference** and **Open package**;
- **Show internal kinds** and the separate **Show _N_ supporting** on
  All data, authority and package pages;
- **Settings → Developer**: the system kinds, API tokens and this server;
- **Developer details**, folded, on an agent's panel and on a change or
  merge request, and **Show raw details** inside an expanded tool call;
- the hover card every identity mark opens, whose footer carries the full
  reference.

### Display names

A collection is labelled by the display label its kind declares
([0117](decisions/0117-a-kind-may-declare-its-display-label.md)): Slack's
`conversation` reads **Channels**, Google's `calendarseries` **Repeating
events**. A kind that declares none is named from its name (`person` reads
**People**, `calendareventseries` **Calendar event series**, `apikey` **API
keys**; [how](console/design-guide.md#words)). The registry read remembers the
labels, so a surface that holds only a reference names the kind the same way.
A record with no title reads **Untitled _person_**, never its id.

Display names are labels only. The console never sends one to the API and
never lets one stand where a kind is identified: the identifier is always the
full reference `{authority}/{package}/{name}`
([0101](decisions/0101-a-kind-trait-or-callable-is-named-in-full-on-every-surface.md)),
which is what every address and every copy button carries.

### Layout preferences

The console's preferences follow the person: they live on one record,
`substrate.reamde.dev/core/consolepreference/navigation`, so every browser
signed in to the repository looks the same
([0132](decisions/0132-console-preferences-follow-the-person-and-a-window-fact-stays-in-the-browser.md)).
It carries the sidebar's folded groups and favorites (`collapsed`,
`favorites`), whether to list internal kinds (`showInternalKinds`),
each collection's saved views (`views`), the layout settings (`recordWidth`, `tableWidth`, `density`,
`theme`, and the timeline's `connectGaps`) and whether the
[Providers](#providers) welcome was dismissed (`welcomeDismissed`), each
optional, so an absent one is the console's own default.
`technicalDetails` is read only by the app approval page's **Show technical
details** ([apps](apps.md)); the console itself always speaks in everyday
words ([0340](decisions/0340-the-console-drops-the-technical-details-switch-and-a-developer-fact-sits-where-it-is-used.md)). Whether the sidebar is open is a fact about one window, so it is
kept in this browser alone and never written to the record, and a
`sidebarOpen` an older console stored there is ignored. A change is a
read-modify-write under `ifVersion`, retried against fresh state after a
conflict, so two sessions changing different settings keep both.

A repository whose stored `consolepreference` kind predates a setting refuses
the undeclared property, so the console writes a setting (or the views) to the
record only when the stored declaration names it; otherwise it stays in this
browser's `localStorage`, and the first save onto a record that declares it
carries it across. A read takes the record first, then `localStorage`,
then the default, and every written setting is mirrored into `localStorage` as
well, so the sign-in page already starts from it.

The sidebar and the Search page’s ranking choice stay with the browser.
A collection’s last filters, sort, nesting, grouping and columns, along with
views kept only in this browser on older servers, stay with one sign-in.
They survive a reload or rename and clear on sign-out. The console discards
older local views whose sign-in it cannot identify. Views saved in the
repository remain available. Signing out does not erase browser history,
bookmarks or downloaded files.

## Home

**Home** (`/`) opens with four cards. **Data** counts collections and
shows how many are built in. **Providers** counts provider packages in use
and AI models with a key. **Agents** and **Tools** count what you can use.
Each card links to its page. Your collections and favorites stay in the
sidebar and All data. Conversations stay in Agents. Home keeps the guide
available after setup
([decision 0395](decisions/0395-home-offers-setup-lessons-and-projects.md)).

While an [alert](functions.md#driving-triggers) is open, **Needs attention**
sits under the cards. Up to five alerts link to the agent or tool involved.
Its page shows the last error, first and last occurrence, count and a link
to the alert record where you can resolve it by hand
([decision 0148](decisions/0148-an-ongoing-problem-is-one-alert-record-written-under-the-callable-it-is-about.md)).

### Getting started

**Getting started** (`/getting-started`) has three optional steps. Home
checks the repository for progress, including work you did elsewhere.
Choose **Hide** to collapse the checklist or **Show** to reopen it.

1. Connect a chat model to Moss, the built-in assistant. Choose a provider
   or enter an OpenAI-compatible endpoint, model ID and prices. Use a saved
   secret or supply a key, then choose a daily budget. Saving does not
   contact the model. Try a chat to check the connection.
2. Build a collection. You can start without a key. Choose **Create a kind
   for places** and compare the example with the YAML. **Apply** creates an
   empty Places collection.
3. Save the White Tower example or add a place of your own. The kind
   describes what every place can hold. One place is a record.

When you open **Save a record** from Home, the guide prefers a starter
collection whose fields still match its example. Use **Your collection**
to switch. Collections filled by automations, such as Follow-ups and
Snapshots, stay in the list and in **All data**.

**Learn by doing** lists all lessons on one page. Choose a level on Home
to jump to that section or open a lesson directly from its title. The
pills beside each lesson name the concepts you’ll use. For example,
**Give Moss web search** shows **Providers**, **Agents** and **Functions**.
You connect Firecrawl so Moss can call its search function. Intermediate lessons
link visits to places, save a view, create an agent and use a trigger to
flag a keyword. In **Build a list cleaner** you make a function that trims
each line, skips blank lines and can filter, remove duplicates or sort.

The advanced Gmail lessons turn matching messages into follow-ups or a
shortlist of links. The subject must contain the whole word or phrase,
ignoring case. For example, `book` matches “Book club” and skips “Notebook”.
Finish the initial sync first. The trigger sees mail as it arrives,
including older mail still being imported. The shortlist collects links
without visiting them. To practice without a provider, track snapshots of
one text field in a local collection. Rapid edits may share a snapshot.

**Build with Moss** starts with a goal. Pick a new kind, a saved view, a
function to clean up a list of text, or a keyword automation on your own
records. Moss uses a planning chat that can read your records
and spends from its model budget. It asks two questions and can ask one
more pair. Review the suggested changes, ask for revisions or apply them.
The console builds the YAML and CLI command from the same proposal.
For an automation, **Apply and enable** creates a collection and function
before enabling the trigger. If the last write fails, retry just the trigger.

The [guide screenshots](console/screenshots/getting-started/) include
overviews of [Home](console/screenshots/getting-started/home.png),
[Learn by doing](console/screenshots/getting-started/learn.png) and
[Build with Moss](console/screenshots/getting-started/build.png).

## All data

**All data** (`/data`) is every collection, in the sidebar's sections, one
table each: the collection, what it holds and how many records. A package's
section is yours to change; a **From _Provider_** section holds copies that
provider keeps up to date. A section lists its primary collections, and
**Show _N_ supporting** lists the supporting ones it leaves out.
A section holding a package an agent declared adds a **Made by** column.

To debug a model, provider, agent or function, turn on **Show internal
kinds**. Filter by name or kind reference, for example `llm/model`,
`llm/provider`, `core/agent` or `core/function`. Open the collection to
inspect its records. The filter also finds supporting kinds and tells you
how many internal matches are hidden when the switch is off. The switch
changes which kinds the console lists. Access permissions stay the same.

The two segments above a kind each have a page too: `/data/{authority}`
tables every kind that authority publishes, package by package, each package
naming the agent that made it where one did, and
`/data/{authority}/{package}` reads one package as the app it is: its
**Collections**, the **Tools** it ships, and, where an agent declared it,
**Made by** with that agent's card and a way to ask it. Who declared a
package is the `package` row's `declaredBy`, stamped by the engine
([0109](decisions/0109-a-package-row-names-the-actor-that-declared-it.md));
a package created before the stamp names no one. A standard collection's package (below) adds **Updates**: who keeps it
up to date, **Update** when
the catalog offers one (or why it is blocked), **Pause** and **Remove**,
which a provider has on its own page
([0238](decisions/0238-the-catalog-tier-says-who-keeps-a-package-and-what-it-is-for-is-read-from-its-declarations.md));
a package an authority document publishes has its **Update** and **Remove**
in the same section as **Take over…**. That page is a held package's home
even with no collection to list (a package of metrics, an app's agent):
**Added** in Add a collection links to it, and so does each package an app
set up, under [Settings](#settings) › **Apps**. **Remove** there says that
it deletes the records in its collections, which are yours, where a
provider's says it deletes the copies its accounts brought in.

### Add a collection

**Add a collection** offers four ways to start one, and `?add=agent`,
`?add=standard`, `?add=sample` or `?add=yaml` opens it on that way, so
another page can link straight to it:

- **Ask an agent**: say what you want to keep, and the console opens
  [Agents](#agents) in a new chat with an agent that can set a collection up
  (its write grant covers `substrate.reamde.dev/core/kind` and it holds a
  tool that writes) and sends it as the first message. When no agent can,
  the dialog says so and offers a sample instead.
- **Standard collections**: the published packages the catalog says are
  neither a provider nor an add-on and add collections or metrics
  ([0238](decisions/0238-the-catalog-tier-says-who-keeps-a-package-and-what-it-is-for-is-read-from-its-declarations.md)):
  the well-known catalogues (health, lab results, the medical record,
  environment) and a package an app's approval installed. Each is listed by
  the collections it adds, or by what it is where it adds metrics alone, with
  **Add**, which adds it and first anything it requires, and stays in
  the dialog. Its publisher keeps its declarations, so you add the records
  and not the fields; the dialog says so, and points at a sample for a
  collection you can change. One already here reads **Added**, a link to
  its package page.
- **Start from a sample**: the shipped [samples](bundles-catalog.md) that
  declare at least one primary kind (tasks, people, notes and the rest), each
  by the collections it adds and with **Add**. A kind's
  [purpose](decisions/0133-a-kind-declares-its-purpose.md) is read from the
  catalog's closure until the repository holds the kind, so a sample whose
  kinds are all supporting or internal is not offered as a collection. Adding
  one copies it into the repository's local namespace, `~`
  ([0048](decisions/0048-providers-are-published-samples-are-copied.md),
  [0259](decisions/0259-a-repositorys-own-kinds-live-in-the-local-namespace.md)),
  taking first any package it requires that the repository does not hold, and
  says so beforehand. A sample already taken reads **Added**; its package
  page offers the update when the binary ships it at a newer version than the
  copy was taken at, and where the copy was edited since, the confirmation
  says the edits are replaced
  ([0070](decisions/0070-a-copy-is-upgraded-through-its-origin-stamp-and-requires-pins-a-floor.md)).
- **Write it yourself**: a kind is a YAML document naming its properties,
  applied from the command line; the dialog gives the two `substratectl`
  commands, one to print an existing kind to start from and one to apply
  yours. A new kind shows up as soon as it lands.

## A collection

A collection lives at `/data/{authority}/{package}/{kind}`: a data address is
the kind reference, segment for segment. The header carries the kind's glyph,
its display name and its everyday description; a provider's collection says its records are read-only copies kept up to date by
that provider, and has no **New** button. The star beside **New** adds the
collection to the sidebar's **Favorites**, or takes it off. Its **⋯** menu
offers **View definition (YAML)** (`?tab=definition`, the declaration),
**Copy kind reference** and **Open package**.

The records are a grid that fills the page, with a pinned header row and a
pinned title column. The columns come from the declaration: the title first,
then the states, the time stamps the kind's temporal trait binds, the
references (each read as the referent's title, fetched beside the page with
`expand`), the enums and the other short values, and its files; paragraphs
never earn a column, and the last change closes the row. A files cell shows up
to three small pictures, or the first file's name where none is a picture, and
how many more there are. A duration reads in
words (`8m 12s`), as on the record page, the stored text on hover. A column that holds nothing
on the rows loaded opens hidden, and the **Columns** button says how many
are. So does a property the kind marks `deprecated`, and on a provider's
collection every property whose declared `writer:` leaves out a person (sync
cursors, statuses, tokens). The title is the row's one link to the record; a
parent row's chip reads "1 / 3" beside a ring and says "1 of 3 subtasks
done". **Columns**
shows, hides and reorders them, per collection, and Reset returns the
collection's own defaults. **Sort** (or a header click) picks the order; the
default is newest change first.

The grid narrows two ways, and both travel in the URL (`?filter=`,
`?search=`) so a view can be shared. **Filters** are one control per
property, offered only for the properties the server will filter. Typing into
a text property (`string`, `text`, `markdown`) is a full-text `match` on that
property's own words, in the [search grammar](api.md#the-search-grammar):
every word must appear, `lay*` is a word prefix, `"a phrase"` keeps words
together, `-word` excludes, `a OR b` takes either, and a leading `=` asks for
the exact value instead. An email, URL or phone takes the exact value, or a
trailing `*` for starts-with; a state or an enum offers its values; a comma
means any of. A reference pinned to a kind (`assignee`, at `person`) offers
that collection to pick from, by title, with a search on top; several picked
records mean any of them, which is the wire's `in`. A reference pinned to no
kind takes the record's whole `<kind>/<id>` path as text. The **search box**
beside the filters is the same grammar against every text the kind indexes at
once (the filter's `search` arm), each typed word also matching as the start
of a longer one, composed with the filters and the sort, so the grid stays a
grid: the rows that match, in the order you chose, paged like
any other list.

**Group** cuts the grid by an enum, a state or a single reference
(`?group=`): the list is ordered by that property first and the view's own
order inside each group, so every page is whole runs of groups, and each run
sits under a head that names the value, counts the whole group (a bounded
count over the view's filter narrowed to that value) and folds it. A page
heads only the groups its own records are in, which the Group menu says, so a
value with no record on the page has no head there. A run that carries on from
or to another page says so; a run that fills a middle page may begin or end on
it, so it says how many of the group's records are on other pages instead.
Nested, a subtree stays in its top-level row's group, and the tree's own
reference is not offered. The groups
come in the server's order: an enum or a state by its stored value, a
reference by the path it stores, the records with none last.

**Saved views** are the tabs above the toolbar: **All** (the collection as it
opens), the views a package shipped for this collection, each view you saved,
and **Save view**. A view is a
name for a filter, sort, column set, nesting and grouping, never a search or a
page. Yours are kept on the console preference record, so they follow you to
every browser. A tab is lit when the grid shows what it names, the one you
picked where two name the same; the view you picked last stays marked once
you change something, and its menu saves those changes to it or discards
them. Saving what a view already shows is refused, naming that view. Saving,
renaming and deleting ask first.

A **shipped view** is a record of the seeded
`substrate.reamde.dev/console/collectionview` kind that names the collection
in `appliesTo` (decision record
[0229](decisions/0229-a-collections-shipped-saved-views-are-records-of-a-seeded-console-kind.md)).
Shipped views sit after All, in record id order. Its filter is the API's
filter grammar (`where`, one condition per property), and the tab's menu
renames, replaces or deletes the record itself; once you have written it,
no later version of the package changes or restores it. A view whose
condition the filter bar has no control for (a `gt` on a number, say) is
listed but cannot be opened, and its tab says why. The console package ships
two for memories, **Active** (the default) and **Retired**, and six for
contacts: **People** (the default: persons whose prominence is known),
**Organizations**, **Groups**, **Bots**, **To sort** (contacts with no type
yet) and **Hidden**.

Opening a collection at its bare address restores the tab you picked there
last, or the filters, sort, nesting and grouping you last set by hand, All
included. A collection you have never chosen anything on opens on the shipped
view marked `default`, until you pick a tab. An address that names a view
always wins, so a shared view stays exact. A search is never restored: it is
the question of the moment, not the shape of the view.

Besides a value, a collection's filter bar asks whether a property **has a
value** or **has no value** (the filter grammar's `exists`), under every
value step; the control then reads `Type | has no value`.

A kind that declares a single-valued reference at itself (a team's `parent`
pinned at `team`, a thread's `parent` thread) opens as a tree, by `parent`
where it declares one and otherwise by its first such reference. The rows are
the records that name no parent, and each opens in place onto the records that
name it, one level per read, in the order the grid sorts by. The nesting
switch in the toolbar is on by default and remembered per collection; off
(`?nest=false`), the same rows are a flat list. While a filter or a search is
set the grid is flat regardless, so a match is shown wherever it sits.

A page is fifty rows read by offset (the wire's `offset=`), so any page is
one request and `?page=` makes one linkable. The footer shows the range and
the total from a bounded count, marked `+` where the count stopped at its
ceiling. Whether there is a next page is not taken from that count: the page
answers with a cursor when more rows follow, and **Next** is offered on that
alone (the cursor itself is never followed), so a collection past the ceiling
still pages to its end. Under a tree the footer counts the collection and its
top level both.

## A record

A record lives at `/data/{authority}/{package}/{kind}/{id}` and reads like a
document. The head is one row: the kind's glyph, the title on one line
(edited in place where the kind titles itself from a property you write; a
title too long for the line gets **More**, and **Show less** folds it again)
and the **⋯** menu. Under it, one line says what it is and who added and last
changed it; an actor other than you is a link to its tool, agent or provider.
The **⋯** menu holds **Copy link**, **Copy reference**, **Duplicate**, **Who
holds each value**, **View YAML** and **Delete**, which asks first.

The page has two tabs. **Overview** is the record itself: its views, its
properties, its prose and, on an account, its sync. **Advanced** is how it
sits among the rest: what it is connected to, where it comes from, what was
merged into it, its history and its record details. A provider's copy is read-only
here throughout, and says to change it at the provider. So is an adapter's
output, a record naming the provider record it was built from in `origin`
(a packed period's `origins`): it says who wrote it (the function managing
its values, else the origin's provider) and from which record, offers no
edit, no duplicate and no delete (its YAML source offers no **Edit YAML**,
and its edit address says the record is read only),
and says that a correction is the owner's own record from the owner's own
source ranked above the provider's by that source's `priorities`, with
links to a new record of the kind and to the source records
([correcting a value an adapter wrote](observations.md#correcting-a-value-an-adapter-wrote)).

**Rollups** sits above the properties on a metric record (a record of a
kind binding core's `metric` trait): the tiers the observed index keeps for
the metric (`15m`, `1h` and `1d` where it lists none, none where it lists
an empty list), what a tier is for, and that a change, made under Rollups
in the sheet, re-derives the metric's rollups in the background.

**The properties** are a sheet: one row per property, its label on the left
and its value on the right,
with empty properties folded into one line that expands. A duration reads in
words (`1h 51m 31s`), the stored text on hover. A date reads as every
table, chart and record section says one, month first: Today, Tomorrow,
a weekday within the coming week, else `Oct 5` (`Oct 5, 2025` outside
this year), with its clock where it has one. A quantity reads to two
decimal places (`97.18 %`, a kind's property declaring none of its own),
or to its first two significant digits where it is under one (`0.004
mIU/L`), the stored digits on hover.
A value with a comparator is a bound and reads every digit (`<0.005
ng/mL`). Clicking a value
edits it in place, with the control its datatype earns: a text box, a number,
a date and time, a textarea for prose, a list to pick from for an enum, the
moves a state may make, a record picker for a reference, and, for a list of
plain values, a keyed map or JSON, the whole control in a panel under the row.
Enter or leaving the box saves, Esc cancels. A save is a `patch`
naming only that property and carrying the version the page read (`ifVersion`),
so an edit against a stale page is refused and says to reload rather than
silently winning; a state move is the same patch along a declared transition.

A declared object, or a list of them, is a section of its own under the other
properties, read and edited where it sits. A list of items with a few short
fields reads as a table, one row per item. A list of items holding text or
lists of their own reads as stacked items: each is headed by the field that
names it (a `name`, the one record it points at, or its `key`), shows its
values as labelled facts, and shows each of its own lists as a table under
it. A field no item holds is not shown, and two fields named like `repsMin`
and `repsMax` read as one range (`12–15`). Clicking any value, however deep,
opens that value's editor in its place, and the save is the same `patch`,
carrying the whole property with that one value changed. An item's menu adds
an item below it, duplicates it, moves it, sets a field it does not hold, or
removes it after asking. A new or duplicated item is a small form, written
once it holds every field an item must. On a narrow screen a table reads as
labelled rows.
Files (a `blobref`, one or a list) read as pictures that open when clicked,
and as a name, a size and **Download** for anything else. Several are edited in
the panel under the row: **Add files** picks them and a drop adds them, the
arrows move one and the cross removes it. A file over 64 MiB is refused before
it is sent. The console draws a PNG, JPEG, GIF, WebP or AVIF, going by the
bytes; an SVG is a download, because it can carry script.

A row that is not yours to edit says why: the engine stamps it, the host keeps
it (a declared `writer:` that leaves out a person), the whole record is a
provider's copy, or the kind never declared it. The record's prose, where the
kind has a body property, reads under the sheet and edits in place the same
way.

**Pictures and files in prose** go in from the `/` menu (**Picture**,
**File**), by paste or by drop, in every Markdown editor of the console. A
mark in the text names each upload until it is stored; one that fails says why
and offers **Try again** and **Remove**, and the text does not save while an
upload is unfinished. Selecting a picture shows its **Description**, which
starts as the file's name and is what a reader that cannot draw it shows. The
text holds the picture by its
[address](data-model.md#pictures-and-files-in-text). A picture at an address on
the web (`![…](https://…)`) stays in the text as written and reads as a link:
the console never loads it.

Where the record's kind has [record views](#record-views), they sit above
the properties under a **Properties** heading, and the properties a view
shows are folded into one line under the sheet ("2 shown under During
this workout"), which opens them for editing.

**Who holds each value** is read off the record's
[marks](projection.md#where-a-value-came-from-the-marks). A chip at the end
of a row
marks a value someone else holds (the provider's badge and name, or an
agent), and an amber **_Provider_ differs** marks one a live source offers
differently. **Who holds each value** in the ⋯ menu puts a chip on every row.
Opening one says who set the value, whether it is
pinned and what that means for it (**Yours**, **Synced**, **Set by provider**
or **Set by an agent**), the source records it came from, and every other
version a source record offers, with which record offers it and when. **Use
_Provider_'s** writes that value, which pins it as yours; **Stop overriding**
releases the property, so sync picks its value again among the source
records and it follows them; **Keep this value** pins a value sync wrote;
**Use my own value** opens the editor. Each write asks first and names the
consequence.

Under the properties, on Overview:

- **Sync**, on a record of any kind binding the core `sync` trait (a
  provider's account): the trait rendered whole, with **Sync now** and
  **Pause**, and a link to the account on its provider's page.
- **Measurement** or **Readings**, on a record of any kind binding the core
  `observed` trait, sits above the properties instead. A single value (the
  trait's `single` variant) reads its value with its unit, to the places
  its metric declares (`displayPrecision`) as the streams table does,
  beside a lab result's flag and first reference range in words (`108
  mg/dL` beside "normal (under 120 mg/dL)"; a flag with no `display` and an
  HL7 v3 code such as `H` reads as "high"), the metric,
  source and thing it is about as record mentions, the form, the statistic
  and period of a vendor summary, when (one time where `endsAt` equals
  `at`), the revision and the record that delivered it. Where the value and
  the bounds of its first reference range are plain numbers, the bounds in
  the value's unit or a unit that converts to it exactly (converted), a bar
  labelled **Against its range** draws the value against that range: a
  one-sided range ("under 3") from zero where no number is negative, the
  range in the good tone unless the range's own `tone` names another
  (`poor` for a cut-off past which a value is abnormal), a dashed line at
  each bound and each bound printed where it falls, in the digits it was
  written with. Two bounds too close to print apart print once, together
  ("3.9 to 5.6 mmol/L"), and the zero is left out where it would run into a
  bound. A range in a unit that does not convert (mg/dL against mmol/L), or a value or
  bound with a comparator (`<5`), is said in words alone. A trace (the `packed` variant, told apart by declaring
  `values`) draws its values over `[at, endsAt)` as a line broken wherever
  two values sit further apart than its `hold`, its managed `stats` as
  labelled values, and every value with its time in a table fifty to a
  page, each to its metric's places. Both open the timeline on the record's stream. The property sheet
  under it folds the properties the section shows into one line ("12 shown
  under Measurement"), which opens them for editing, and keeps the rest (a
  lab result's coding, specimen and report). A summary opens the timeline
  on its own statistic. A `form` reads in the same words everywhere the
  console shows it: **Level**, **Amount**, **Running total** or **Vendor
  summary**.

On Advanced, in order:

- **Connected to**: the records that point here, read through the
  [`referencing`](api.md#who-points-at-a-record-referencing) filter arm and
  grouped by the kind they are and the property they point through ("Tasks
  with this as their Assignee"), a group whose kind has a done-like state
  saying how much of it is done; then what this record points to. Groups
  already listed in a `via` table or list-mode `related` block of a record
  view above fold into one expandable line ("3 shown under Trip overview").
  The slots a provider's copies point through are left to the next section.
  The substrate's machinery is left out except the merge and change requests
  that name the record, which open their review pages.
- **Where it comes from**: the provider copies that fill this record in, read
  from [`linkedFrom`](projection.md#reading-the-links-back-linkedfrom) and
  grouped by the mapping that links them ("Google contact fills in Name,
  Emails"), each copy with when it last filled anything in. A record nothing
  maps onto says only you have added to it.
- **Merged**, where anything was: each record combined into this one, when,
  and whether you confirmed it through a merge request.
- **History**: this record's own slice of [the changelog](changelog.md) as
  sentences, newest first: who did what, and what each change did to the
  values ("Priority: High → Urgent", "Emails: + grace@example.com"), a
  property rename as one move under the new name ("Display label: renamed
  from Label", its values after it only when they differ), each
  value shown as the sheet shows it, long text cut to a line with the whole in
  the hover. It reads the feed with
  [`values=1`](changelog.md#values-on-request); against a server that predates
  it, a row names the properties it touched instead. A merged record's history under its former
  ids is stitched in, and where the retained changelog does not reach the
  creation, the last row says so from the record's own `createdAt`.
- **Record details**: the full reference, the kind with the version it was
  written under and its purpose, the id and any former ids, and who created
  and last changed it.

**View YAML**, in the **⋯** menu or beside Record details, swaps the page for
the record's [envelope](data-model.md#the-envelope) as YAML, every kind
reference and record reference a link, with **Back to record** above it, and
**Edit YAML** opens the editor.

### Record views

A **record view** says how the record page of one kind is laid out: a record
of the seeded `substrate.reamde.dev/console/recordview` kind
([0166](decisions/0166-a-record-page-layout-is-a-record-in-a-seeded-console-package.md)).
The console reads every view whose `appliesTo` names the page's kind and draws
each, in id order, above the property sheet, under the view's `name` and
`intro`. A kind with no view gets the generic page and nothing else. The
console names no kind of its own accord: a package's kinds get a layout only
from a view a package ships or the owner writes. "Saved view" stays the name
for a table's saved filters and columns, which live elsewhere.

A view binds its **window** by the names of the record's own properties:
`start` and `end` (such as `at` and `endsAt`), and optionally `about` (who
the record is about) and `source` (what recorded it). Every field is
optional. With `open`, a record whose end is unset (the current WHOOP cycle)
is read up to now, and the section says "so far". `last` gives a window to a
record that holds none, such as a room or a meter: the window ends now and is
`last` long (`P1D`, `P7D`). `aboutSelf` makes the record itself who every
read is about, as a room is, and `sourceSelf` makes it the source, as a
device page is; neither is set beside its named twin, and `last` is not set
beside `start`. A view that binds `about` alone has no window: its table
blocks narrow by the record's subject and nothing else. The blocks read the
observations of who the record names, and the owner's where the view binds
no `about` or the record names nobody, never everyone's. Its `fold` lists
properties the sheet folds away because a section shows them, and its
`collapsed` the ones it keeps closed under one line because they are rarely
read, such as an upstream's raw payload; a view that only collapses draws no
section of its own. Then come its
`sections`, in order, each holding one block:

- **heading**: a heading, and an optional `note` under it.
- **text**: a paragraph, in Markdown.
- **properties**: chosen properties of the record in the view's order, each
  under the view's `label` or its own; a property the record does not hold
  is left out.
- **related**: records linked to this one, as a list or a count. Either an
  outgoing reference `property` of the record, or a `kind` (a reference to
  the kind's declaration, as `appliesTo` is) whose records point here
  through its `via` property, not both; `limit` caps the list.
- **chart**: what was measured during the record, one chart per metric in
  `metrics`, read with the aggregate read over the bound window. A view
  names each metric by a reference to the metric's record, never by its id
  alone, because two metric kinds may hold one id; a bare id is a notice. A `bucket`
  of `auto` draws a line in buckets sized to the window, its first reducer in
  the metric's unit as the line and `min` and `max` as its band, and a click
  or a drag zooms into part of it; `minute`, `hour` and `day` fix the size;
  `whole` reads one row over the window and draws a bar per reducer, such as
  one `durationIn` band per heart rate zone. `reducers` are the aggregate
  read's, with `low` and `high` for a `durationIn` band (low under high) and
  `rank` for a percentile, and a `label` each. `sources` is `prefer` (the record's own
  source first, then every other named source alike, in the server's
  stream order of kind and source path, then a value naming none; the
  sources that drew the line are named under it), `only` (the record's own
  source alone) or `priority` (the sources' `priorities` for the metric).
  Where the record names no source, `prefer` and `only` rank by the
  sources' `priorities` too, as `priority` does.
  `from` says where the read takes its values: `raw` (the default),
  `summaries` or `prefer-raw`; `statistic` keeps the one summary statistic
  a summaries read wants, such as `vendor` or `avg`; `channel` keeps one
  channel, and the word `none` keeps the streams naming no channel. `bands`
  are labelled value ranges drawn behind the line, each with a `tone`
  (`good`, `fair`, `poor` or `none`), a `low` it includes and a `high` it
  excludes (an absent bound is open), and a `metric` where it belongs to one
  metric of the block alone. An amount draws bars, a gauge a line. A
  line chart whose metric holds no value over the window draws the
  metric's summaries that lie wholly inside the window instead, under the
  block's narrowing, `channel` and `statistic`: each summary's one value
  as a level stroke across exactly the span it covers, nothing across a
  gap, one line per source and statistic. Where sources' summaries
  overlap, each stretch of time is drawn from the stream `sources` puts
  first there, ranked as above, and of that stream, for each statistic,
  the summary that started last. The part of a later source's summary no
  earlier one covers is still drawn, and its tooltip names the summary's
  whole span. A temperature difference (`delta`) converts without the
  offset. A summary that is a bound (`<0.5 mg/L`) is said under the chart,
  never drawn as a value. A zoom keeps drawing a summary that began before
  the zoomed part, from its first bucket. The chart draws the eight lines
  covering the most time and says how many more there are. The chart reads up to 1,000 summaries, 200 a
  page, and says so where the window holds more; a failed read says so
  with a retry. WHOOP's nightly heart rate variability on a sleep is one
  such summary; a cycle's average heart rate, which reaches past the
  night, is not. With `empty: hide` a chart none of whose metrics was
  measured over the window, by a point or by such a summary, is left
  out, as a night's heart rate is on a sleep a source scored without
  samples; a zoom never hides it, nor a failed read.
- **spans**: a coded amount metric's values over the window as spans, one
  row per code in the order `codes` lists them (a code it does not list goes
  last), each under its `label`. A metric of any other form, or one listing
  no codes, is a notice: a coded gauge's values are instants, not spans. The rows are drawn only where the spans follow one
  another; a source writing one span per code over the whole window gives
  the time in each code alone, which `totals` shows under the rows. Each code
  wears its place in the metric's `codeSet` as its colour, as on the
  timeline, and nothing is drawn before the metric record is read. The
  rows draw one source's spans, so they agree with the totals: under `only`
  the record's own source; otherwise the source the totals were read from
  (the record's own under `prefer` where it fed them, else the source that
  fed the most of them), and where several sources fed the totals the block
  says which one the rows show. The block reads the first 500 spans and
  says so where there are more.
- **stats**: tiles, one per item. Every tile takes one size, whatever it
  holds: up to three to a row, each a third of the row and at most 320 px
  wide, fewer where the page is narrower than three 176 px tiles, and every
  tile as tall as the tallest
  ([0185](decisions/0185-a-table-draws-its-results-as-tiles-and-every-tile-takes-one-size.md)).
  An item is one `reducer` (`last` where
  absent) of one `metric` over the window, the metric a reference property
  of the record holds (`metricProperty`, such as a lab result's `metric`), or
  one `property` of the record, where a dotted path reads into a keyed map
  (`scores.sleepConsistency`). An item takes the chart's `from` and
  `statistic`, and `code` for `timeInState`, `rank` for a percentile and
  `low` and `high` for `durationIn`. `show` is `number`, `dial` (an arc
  between `min` and `max` with the block's bands as arcs, for a bounded
  score) or `bar` (the value against the baseline's range). With `baseline`
  set, each metric tile compares the value against the daily values of that
  many days before the window: their average, lowest and highest. A daily
  value takes the item's reducer, except that a gauge (by its metric
  record's `form`) read by `first` or `last` takes each day's average, since
  a day's last reading is one arbitrary instant. A `last` window of several
  days read by a reducer that adds up over time (`sum`, `count`,
  `timeInState`, `durationIn`) is compared with that many average days: a
  week's time open against seven days at the daily average. A record's own
  window is never scaled, since an open one runs to now. A record's own
  window still running (`open`, the current WHOOP cycle) holds part of its
  whole: a tile whose metric grows over it (strain, calories) says its
  value "so far" and compares it with nothing. A metric whose record places
  a span by its end (`bucketPlace: end`, a night's recovery or HRV) is whole
  once the night ends and is compared as on a closed window. Such a metric
  lands a night on the day it ends, so its baseline days end at the start
  of that day: the window's last day, or for a window running past it (a
  cycle opening with a night), the day of the window's start plus 12 hours.
  A sleep from 23:50 compares with the night before it as one from 00:20
  does. A change of a value in `%`
  reads in points ("+9 points vs the 30-day average of 42 %"), any other
  with its relative change beside it. `better`
  (`higher` or `lower`) colours the change, and a tile in a band names it.
  With `empty: hide` a block where no item holds a value is left out.
- **trend**: strips, one per item, of a metric bucketed by `day`, `week` or
  `month` over `span` buckets ending with the bucket that holds the record,
  that bucket highlighted. `rolling` adds the average over that many buckets
  before each as a dashed line, and the caption gives the record's bucket
  against it. An item names its reducer per bucket as a stats item does,
  with `code`, `rank` or `low` and `high`. `show` is `auto` (by the metric's
  form), `line` or `bars`. With `empty: hide` a block where no strip holds a
  value is left out.
- **table**: records of one `kind` (a reference to its declaration) as rows,
  with the `columns` it names. A labelled table opens with the listed
  kind's glyph, links to its collection and shows its row count beside it.
  Every row links to its record: `title` or the listed kind's title/name
  column renders as a record mention (`RecordRef`), an observed single-value
  row links its `value` cell when no title column is named, and a custom
  column list that omits both adds a trailing open-record link. The rows are
  the records pointing here
  through `via`, those holding the same values as this record in every
  property `sharing` lists (such as `metric` and `channel`; a property this
  record holds none of narrows to the records holding none either), or,
  with `inWindow`, those starting inside the window; exactly one of the three.
  `sameAs` is the older spelling of `sharing` with one name, and reads as
  it ([0184](decisions/0184-a-record-view-grows-by-adding-a-field-never-by-retyping-one.md)).
  A kind binding core's `observed(single)` shows time, value, flag, reference
  range and source where `columns` is absent, and `chart` draws the values
  over time as points, each against its own reference range in that range's
  tone. The chart draws in the first result's unit and converts a result in
  a unit that converts to it exactly (g beside kg); one in a unit that does not,
  or one with a unit under a first result with none, is listed and not
  drawn. A result written as a bound (`<0.5`) draws as a
  triangle toward its open side, joined to no other. Results of several
  channels (a DXA scan's trunk and arms) draw one line each, the channel
  named in the tooltip; among the readings of one instant the pointer's
  height picks one, and its line is drawn in the text colour. `nest` names a
  reference property of the listed kind: a row naming another listed row
  sits under it, as a lab's converted twin does, and its point is hollow.
  A float or decimal column shows two fraction digits at most (`8.3985` as
  `8.4`), the stored digits on hover. With `show: tiles` an observed
  single-value kind's results draw as tiles in the stats block's grid
  instead of rows: each headed by its metric's name (and its channel)
  linked to the result's page, its value with its flag in the flag's tone,
  a bar against its first reference range, and its change since the
  previous result of the same metric and channel ("+0.23 mmol/L (+6%) since
  Oct 15, 2025"). One list read names the metrics and one more finds the
  previous results: the listed kind's records of the listed metrics before
  the earliest listed result, the 100 newest.
  A `nest` row is said on its result's tile ("Also 159.7 mg/dL"), and a
  flagged result comes first, the rest by name. A kind binding no observed
  single value draws rows and says why.
  `orderBy` (default `at:desc`) and `limit` (default 25) shape the read; with
  `empty: hide` a table with no rows is left out, and a view whose every
  block is a chart, table, stats or trend block under `empty: hide` stays
  hidden until one of them draws something.
- **breakdown**: bars from the record's own properties, each as its share
  of the `total` property or of the bars' sum: a keyed map (`property`, such
  as a workout's `zoneDurations`, with `keys` giving the order and labels) or
  a list of scalar properties (`items`). It reads nothing.
- **lanes**: rows of spans on the view's time axis: a kind's records inside
  the window or pointing here, or a coded metric's held states. The grammar
  declares it so the next console draws it without another package version;
  this console shows a notice where it would be.

**Reads.** Each block that reads observations issues one batched aggregate
read naming all its metrics, never one read per metric. A read names a
metric once, so a stats block issues one more read for each further way it
reads a metric it already reads (another `from`, `statistic` or `unit`);
items that read a metric the same way share one read, each adding its
reducer. Items naming a `code` read in reads of their own, grouped by code.
A `baseline` repeats every value read once, by the calendar day over the
days before the window, a gauge's `first` or `last` as `avg`. A chart splits its metrics over more reads only
where their buckets together pass the server's bucket budget. The server
serves two aggregate reads at a time per process, so a page queues the rest:
the WHOOP provider's cycle page costs eight (seven while the cycle is
open, which reads no baseline for the values still growing), and
`web/console/src/components/record-view/shipped-reads.test.tsx` holds every
shipped view to its count. Tables issue one list read (three under `show:
tiles`, adding the metrics' names and the previous results) and
breakdowns none.
A read the server turns away while its aggregate slots are busy (`503
unavailable`) is asked again twice, each after the `Retry-After` the server
names; one turned away while the server re-derives an index is not, nor
one whose `Retry-After` is longer than five seconds (a refusal only a
restart lifts names 30). A
block whose read failed says why, with **Read again**.

The chart and spans blocks share one time axis: a zoom in one moves every
line and spans block of the view, and the bars and totals stay whole. **Open
in the timeline** opens the same window with every metric the view's lines,
spans, stats and trends read. The engine refuses a view whose blocks do not match their
declared shapes. What the declaration cannot say, the console says where the
section would be: a section with no block or two, a block type this console
does not draw (one a newer console package added), a related block naming
both or neither of its two ways, a reducer it does not read, a `durationIn`
without both bounds or with its low not under its high, and a percentile
without its rank. It says so too for a stats or trend item naming none or
two of `metric`, `metricProperty` and `property`, a `timeInState` item
without its `code`, a `from` outside its three words, a table naming none or
two of `via`, `sharing` (or `sameAs`) and `inWindow`, or both `sharing`
and `sameAs`, and a breakdown naming both or
neither of `property` and `items`. A block that reads a window in a view
that binds none says it has nothing to read. On a record that does not hold
the window the view binds (no end yet without `open`, or an end before its
start), the view leaves out the blocks that read the window, and is left out
itself where nothing else remains.

**How a package ships views.** A sample, a catalogue or a provider ships
its views as data records beside its kinds, naming each kind's declaration
in `appliesTo`
(`substrate.reamde.dev/core/kind/substrate.reamde.dev/health/sleep`). The
`health` and `labs` catalogues ship five between them and the WHOOP provider
two ([the well-known catalogues](observations.md#the-well-known-catalogues)).
Adding a sample moves `appliesTo` into `~` with the kind; a view on a provider's
or a catalogue's kind keeps it, because only `samples.substrate.reamde.dev`
is rewritten.

**Upgrades.** An add or an upgrade replaces a shipped view that only the
closure has written. A view you wrote, edited, trimmed or deleted through the
API, the console or `substratectl` stays as you left it on every add
and upgrade. To take a newer shipped view over yours, apply the shipped file
with `substratectl apply -f`, a sample's with its authority rewritten to `~`
([adding a package](bundles.md#adding-a-package) gives the commands),
purging the view first where you added a property the shipped view does not
set.

## The record editor

**New** on a collection opens `/data/{authority}/{package}/{kind}/new`, laid
out like the record it will become: the title as a large input, then the
property rows, the optional ones folded into one line, and the prose under a
divider. **Edit YAML** on a record opens `…/{id}/edit`. Both are two **lenses
over one document**, and the document is the apply-able envelope.

- **Form** is composed from the declaration. A new record's form is the
  record page's own property sheet over an unsaved draft, with the same
  editors: what the kind requires first, then what a record is commonly given
  (the records it points at, the times it is about), the rest folded, and a
  problem named only once a value has moved or **Create** is asked for. An
  edit's form is one control per declared property, carrying its description
  and a worked example. An enum and a `state` are picked from what the kind
  admits, a `reference` picks a record of the kind it points at, a `secret` is
  write-only (a read serves `<redacted>`, and leaving the field blank keeps the
  sealed value), and a `json` property gets a JSON editor. Host-managed
  properties (a declared `writer:` that leaves out a person) are never offered.
- **YAML** is the expert lens: the whole envelope in a code editor that knows
  the kind. **Completion** offers what may be written where the cursor is (the
  envelope's keys, the declared properties with their datatype and one-liner
  and never one already written, an enum's admitted values, a state machine's
  states, the kinds a reference may name), **diagnostics** underline a refused
  value on the line it sits on and mark it in the gutter, and **hovering** a
  property line shows what the kind says about it. **Format** reformats the
  document.

A new record opens on the form; the edit page opens on YAML, with **Use the
form** beside it. Both
lenses edit the same text, so switching loses nothing and a hand-written
comment survives being edited on the form. Everything is checked against the
declaration **as you type** — the datatypes, required properties, unknown
keys, the shape of a reference value, and the two rules that belong to the
write rather than the value: a `put` may not move a state (that transition is
a `patch`), and the id in the document is not a rename. Problems key to their
line, the gutter marks them, and Save is barred while an error stands. A
create goes out as `POST`, an edit as the ordinary `put`, and a refusal from
the server is shown in place.

## Merge and change requests

A proposed [merge](projection.md#merge-requests) is an ordinary
`substrate.reamde.dev/core/recordmergerequest` record, and one opens at
`/merge-requests/{id}`: the matcher's evidence, a property-by-property
comparison of the two records that says what the merge will do to each row
(**Kept** or **Combined**), and **Combine them** or **Keep them apart**, each
behind a confirmation, with an optional note. Combining is an ordinary state
transition, and performing the merge is what that transition does. A folded
**Developer details** at the foot holds the request's reference and who
suggested and decided it.

A [gated](agents.md#the-policy-door) agent write lands as a
`substrate.reamde.dev/core/recordpatchrequest` instead of applying, and one
opens at `/change-requests/{id}`, read like the chat card that led there: the
change it would make to which record, the rationale, and which agent
suggested it and when; then what applying would do — a patch property by
property, the values now beside the values if applied, a create as the record
it would make, a delete as the record it would remove — and **Apply** or
**Dismiss**. Applying is the state transition that applies the change; a
refused apply comes back on the request rather than as a half-applied change.
The **If applied** values are editable with the property sheet's own
editors, and a value can be left out and put back; nothing is stored until
**Apply**, which then sends the owner's values as the accept's `adjustedDiff`
([0115](decisions/0115-an-owner-adjusts-a-change-request-on-the-accepting-write.md)),
checked against the version of the record the page showed. A decided request
the owner adjusted shows what was suggested beside what was applied, and the
chat card and the thread say it was applied with your edits. A folded
**Developer details** at the foot holds the ids, the op and versions, the
policy that held the write, the thread it came from, a judge's verdict, the
raw diff and the adjusted one.

Both queues are collections of the substrate's own `core` package, reached
from **Settings → Developer → System kinds**. A request is also reached from the records it names (their **Connected
to**), and a change request from the agent's thread, as a card.

## Agents

**Agents** (`/agents`) is a chat over your [agents](agents.md): the chats on
the left and the one being read beside them. **Hide chats** folds the column
away on a wide screen; on a narrow one it opens as a sheet. The **ⓘ** button
opens the agent's panel as a sheet.

- **The chats column** has one **New chat**, a search over the chats'
  titles, and the chats under Today, Yesterday and Earlier by when each was
  last active (a continued chat moves to the top). It lists the chats with
  the primary agents you talk to, every chat waiting on you, and the one
  open. With more than one primary agent, **Primary agents** narrows the
  list to one of them, and **More agents…** opens the rest. Its **⋯** menu
  holds **Automated runs**, the threads triggers, schedules, webhooks and
  calls started; **All agents**, a searchable list of the primary,
  supporting and background agents, each tagged with its
  [purpose](agents.md); and **Add agents**, the shipped samples that bring
  agents, each with **Add**, the same add as
  [Add a collection](#add-a-collection)'s samples.
- **Unread chats** carry a dot and a heavier name. A chat is unread when it
  has settled and you have not read through its newest message, on any
  device: how far you have read is a record of yours
  ([read state](agents.md#read-state)), so a reply read in an app is read
  here. Opening a chat reads it once it has been in front for a second.
  A chat's menu offers **Mark as unread**, or **Mark as read** on an
  unread one; a chat marked unread while it is open stays unread until you
  leave it. A chat with a question, a suggested change or a call waiting for
  you says **Waiting on you**. The console reads a chat when it is open and
  its window is in front, and does not check that its last message is
  scrolled into view. On a server from before marks, no chat reads as
  unread.
- **Pinned and archived chats.** Each chat's menu (the **…** beside it) has
  **Pin**, which keeps the chat in a **Pinned** section above the rest
  however old it is, and **Archive**, which takes it out of the list at
  once: nothing is asked first, and **Undo** is offered for a few seconds.
  **Archived**, beside the Chats heading, lists what you put away, a
  hundred at a time with **Older chats** and **Newer chats**, each with
  **Unarchive**. Both follow you to every device and change nobody else's
  list ([pinned and archived chats](agents.md#pinned-and-archived-chats)).
  Archiving deletes nothing and stops nothing: the chat runs on and its cost
  still counts. An archived chat that comes to wait on you shows in the list
  again, marked **Archived**, until it is answered; a reply in one does not
  bring it back. A chat that waits on you is listed however old it is. An archived chat you open says so with **Unarchive** in its
  header, and saying something in it unarchives it. On a server from before
  them, the menu offers neither and there is no Archived view.
- **The conversation** is a thread, and a thread is a run. It is rebuilt from
  the `llm/message` records the loop wrote, not from the browser's memory, so a
  reload shows the same conversation; while a run streams, the same turns fill
  in live and are replaced by the stored rows when it settles. Your messages
  are bubbles; the agent's consecutive turns read as one reply, each tool call
  as one line saying what it did and whether it worked. A call that worked on
  one record names it ("Changed the description of “Dune”", "Looked up
  “Ada”"). A read of one record links it inside the expanded line. A write
  links the changed record directly below the line, and work an agent
  scheduled or stopped links [Scheduled](#scheduled) there. A call that found
  or changed several shows the first three as chips under its line,
  without opening it, and the rest on **and N more**. A web search shows its
  results as numbered source pills and a page read shows the page as one,
  each opening in a new tab; a finished reply lists the pages it cites as a
  **Sources** row under it. Every link that leaves the console carries the
  external-link mark. Opening the line shows the rest of what came back: a
  sub-agent's reply, a function's output, or why the call failed. A call
  with nothing more to say than its check mark does not open. An opened line
  offers **Show raw details**: the function and the request and response
  verbatim. Several routine calls in a row fold into one line, **Checked _N_
  steps**, which opens them. Writes and calls with recorded changes stay
  visible. Suggested changes and questions also stay in view. A batch of
  questions offers its options with **Answer**, **Dismiss**, and **Answer
  in your own words**: that puts the cursor in the message box, which says
  which question the next message answers, and sending it answers the
  question with the message, so the agent replies once
  ([a message that answers a question](agents.md#a-message-that-answers-a-question)).
  On a server from before that, the button is not offered. A question, a
  suggested change and a call that waited for approval each say who resolved
  them once resolved (**Answered by** You, a person's name where you may
  read actors, or Someone else; [who resolved it](agents.md#who-resolved-it));
  one resolved before the server kept that says only how it ended. A job an agent
  ran in the background says when it ended ("Librarian finished in the
  background"), and its call's line shows what it answered. A thread a
  trigger started opens with the record whose change started it.
  When the model exposed its thinking, a turn opens with a folded line,
  **Thought for 12 s**, whose text shows when opened; while the turn is still
  thinking the line reads **Thinking for 3 s** and counts.
- **The message box says who answers and how**: the agent, the model and,
  under **Advanced**, the rest. A new chat offers them as menus. An open chat offers
  its model and reasoning effort as menus too, the one it runs on marked, and a
  choice goes out with the next message
  ([session options](agents.md#session-options); on a server from before
  `agents` revision 22 the model is only shown). It keeps its environment,
  shown in the same place, and pressing the agent's name goes on with another
  agent in a new chat. Typing and Voice share
  one layout, and a setting that does not apply now stays in its place, dimmed.
  The header holds the
  chat's name alone.
- **A chat's name** is its first message until the agent's first reply,
  then a short title the agent's model writes. The pencil beside the name in
  the header renames the chat (Enter saves, Escape cancels), and a rename is
  never replaced by a generated title.
- **A running reply keeps running** when you close the page, reload it or
  open another chat: the turn runs on the server, and coming back to the chat
  picks it up where it is, the stored messages first and the rest live. A
  chat whose turn is still running is marked **Working** in the chats
  column. While a reply streams, **Stop** in the message box ends it; what it
  had written so far stays as its reply, and the chat is ready for the next
  message. The reply that follows an answer you
  gave, a suggestion you decided, a call you approved or a background job
  streams the same way, with Stop. A chat a trigger is still running says
  the agent is working on it in the background, and shows the answer when the
  run finishes.
- **A reply holds still while it streams.** When the connection drops and
  the page picks the reply up again, what it already shows stays where it
  is: the server says where each piece of text belongs, so the page writes
  the pieces it is sent again over the same text
  ([agents](agents.md#calling-an-agent)). Against a server that does not
  say (a console inside an app can meet one), the reply is drawn again from
  its start.
- **A reply that was cut short says so.** When the model reached its limit,
  or the provider withheld the rest, a note under the reply says which
  ("The reply stopped at the model's limit.") with **Continue**, which goes
  on from where it stops.
- **A reply that didn't finish says so.** When a chat's last turn was
  stopped, ran out of time or turns, or failed, a note under the chat says
  which in one sentence, with one button for what to do next. The sentence
  and the button follow the run's [cause](agents.md#what-ended-a-run), never
  the provider's wording:

  | What happened | The note says | The button |
  | --- | --- | --- |
  | The provider refused the key | Anthropic refused the API key. | **Replace the key**, to the provider's card |
  | The provider is limiting requests | Anthropic is limiting requests. Try again in 20 seconds. | **Try again** |
  | The provider's account is out of credit | The Anthropic account is out of credit. | **Try again** |
  | The provider is overloaded, unreachable or failed | Anthropic is having trouble. | **Try again** |
  | The provider refused the request | Anthropic refused the request. | **Open the agent** |
  | The provider does not offer the model to the key | Anthropic does not offer this model to your key. | **Open the provider** |
  | The chat is past the model's window | This chat is too long for the model. | **New chat** |
  | The operator's allowance is spent | Today's allowance is used up. It resets at midnight UTC. | **Add your own key** |
  | The server restarted mid-run | The server restarted while Moss was working. | **Try again**, or **Continue** after a shutdown |
  | Anything else that failed | Moss ran into a problem and didn't finish. | **Try again** |
  | A budget ended the run | Moss ran out of room before finishing. It used all 8 of its turns. | **Continue** |
  | Somebody stopped it | Moss was stopped before it finished. | **Continue** |

  The server's own words are folded under **Details** in the note. Continue
  and Try again go on from the chat as it stands and send no message, so
  nothing you did not write appears in it ([continue](agents.md#continue)),
  and both leave anything you were typing in the box. A chat from before
  runs had causes says what its status alone tells. The chats column marks
  such a chat **Didn't finish**, **Stopped** or **Failed**.
- **A chat at its spend cap says when it can go on.** A message sent at a
  [daily cap](agents.md#the-daily-spend-cap) comes back to the box with a
  note: "Moss has reached its daily spend cap. It can run again from 17:00,
  or as soon as you raise the cap." Work that was to go on by itself waits:
  "This chat is paused. Moss has reached its daily spend cap. Moss goes on by
  itself around 17:00, or a few minutes after you raise the cap." Both have
  **Change the cap**, which opens the agent's page, or Settings for the cap
  that all agents share. The chats column marks a waiting chat **Paused**,
  and **Stop** ends the wait
  ([waiting at a limit](agents.md#a-chat-that-waits-at-a-spend-limit)).
- **Long work goes on by itself.** Where the agent's plan has steps left when
  a run ends, a line in the chat says so ("This run reached its limit. Moss
  goes on by itself with 3 steps left.") and the next run streams under it.
  There is nothing to press, and **Stop** works between the two as well.
  After a restart, or trouble at the provider, the next run can take a few
  minutes to start, or as long as the provider asked for. One that has not
  started five minutes after it was due leaves the note above, with
  **Continue** ([when work goes on](agents.md#work-longer-than-one-run)).
- **A message the server did not answer is sent again by itself.** Every
  message goes out under an id of its own
  ([a message with its own id](agents.md#a-message-with-its-own-id)), so
  sending it again cannot send it twice: the console does so up to three
  times, keeping the message where it is in the chat, and then shows it in a
  note with **Send again**, which sends the request it first went out as,
  to the chat it was for. A message left waiting when you open another chat
  is kept in its own chat with the same button. A message the server refused
  comes back to the box with the server's words, or, where another message
  already has its id (the reason `message_id_taken`), with a sentence saying
  that the next send goes under a new one. Against a server from
  before messages had ids (a console inside an app can meet one), a message
  goes out once, an unanswered one is shown to copy, and Continue sends
  "Continue where you left off." as before.
- **Suggested changes** are cards inside the thread, not a queue somewhere
  else: each reads the change request's live state, says what it would change
  as before and after, and offers **Apply** (**Add it**, **Delete it**, a
  delete confirming first), **Dismiss** and **Review** (the change request
  page). A suggestion a gate held also offers **Always allow this**, which
  asks first ("_Agent_ will add and change tasks without asking. You can
  take this back in the agent's panel."), then saves an `allow` naming that
  gate in `overrides` for this agent, kind and verb, one per door verb
  ([0108](decisions/0108-an-allow-outranks-a-gate-only-by-naming-it.md)),
  and applies the suggestion. A tool call with several changes held has a card
  for each, the first three in view and the rest behind a button. Deciding
  writes a message into the thread and resumes the agent. Questions the agent
  asks are cards too, answered in place.
- **Approvals** are cards for a call that waits for the owner (a send, a
  calendar change): which agent asks, the tool, and each argument it would
  run with, with **Approve** and **Decline**. **Decline** opens a field for
  what should change, which the agent reads as a message of yours. You may
  leave it empty. An open card is the last thing in the chat, under the agent's
  reply, where the chat opens. While you read further up, the button down to the
  end says **Waiting for your approval**.
  An approved call keeps its card there while it runs (**Approved,
  running**). Once it has ended, the card says how: **Approved and done**,
  **Approved, but it didn't work** with the error, or **Declined**. It then
  moves to the tool row that asked, as soon as the run that asked is over.
  The outcome line the engine writes into the thread resumes the agent. A
  sub-agent's call waits at the end too. Its tool rows are in its own thread
  ([agents](agents.md#approvals)), so its card leaves this chat once the run
  is over. The line that called the sub-agent says **Waiting for you** until
  then, and keeps what you decided under it.
- **A proposed pull request** is named on its approval's card: the title, the
  repository and branch it goes into, the GitHub account, how many files and
  lines change, and whether the repository's check passed on it, failed or has
  not run to its end. Where the draft has a pull
  request already, the card says that this adds a commit to it, and the button
  reads **Update pull request**: the title is the commit's, and the pull
  request keeps its own title and description. **Review the change** opens all
  of it on a page over the chat, which fills a phone's screen: the
  description, then every file, each folding to its name and opening again.
  The decision stays at the bottom of that page. Back closes it.
- **The plans and the sandbox** of a chat share one line above the message
  box: the step the agent is at and how many are done, and how the sandbox
  stands. A phone leaves the last out unless something runs in the sandbox or
  gets no answer. The line opens to every unfinished plan with its steps, the
  latest finished one, and the sandbox with its pull request and what still
  runs in it, and folds again. A chat starts with it folded, or, on a wide
  screen, as you last left it.
- **The panel** says what the agent runs on (**Runs on OpenAI, gpt-6.2-sol**, the
  AI model linking to its card on [Providers](#providers)), what it can see,
  change and ask, what it is always allowed to do (each rule with
  **Revoke**) and which tools it uses, and links **Runs and permissions** to
  the agent's page and **Edit agent** to its record. **Developer details**,
  folded, holds the thread and agent references, the run tally, the model
  and provider rows, the write policies and the agent's declaration.

The address names what is open: `?thread=<id>` opens one conversation,
`?agent=<id>` opens a new chat with that agent, and `?prompt=<text>` fills a
new chat's message box, which is how other pages hand over a question;
`?send=1` beside it sends that question as soon as the agent can take it,
once. `?environment=<id>` begins a new chat with that environment chosen.
`?review=<approval id>` beside a thread opens the change that approval
proposes. A bare `/agents` opens a new chat with the primary agent you last
chatted with, or with Moss when there is none, never the last conversation.
A conversation loads its newest 80 messages; **Load earlier messages** at the
top reads the next hundred.

**An agent's page** (`/agents/{id}`; a `?thread=` there still opens the
chat) is what the agent is and may do: **Can see** and **Can change**,
edited by collection and written as its `permissions`, an edit that would
leave a tool it holds without its grant held back with the reason; the tools
it uses and the agents it can ask; **Always allowed**, each rule with
**Revoke**; the other rules its changes go through, in words; its **Daily
spend cap**; and its last fifty **Recent runs**, with how many there were, how many didn't finish, the
tokens and the cost, and per run what started it, how it ended (and why, when
it failed), its tokens and its cost.

**Daily spend cap** says what holds the agent's runs and who set it, beside
what its runs spent in the last 24 hours
([the daily spend cap](agents.md#the-daily-spend-cap)). **Set a cap** and
**Change** write your own cap for it, in US dollars, on the agent's
`llm/agentoverride`, which replaces the one it declares; **Remove your cap**
clears only the daily cap. The declared cap then applies. If an import left
duplicate records, the lowest cap applies and the console disables editing
until you reconcile them. Every price, cost, cap and
allowance the console shows is in US dollars and written `US$`: agent spend
is counted in USD whatever a vendor bills in
([decision 0316](decisions/0316-agent-spend-is-counted-in-us-dollars.md)).

**Tool review** sets what a new chat with the agent asks before it runs
([tool review](agents.md#tool-review)): **Default**, **Ask every time**,
**Ask before writes** or **Auto**. It is written on the same
`llm/agentoverride`. A chat's composer shows it and can change it for that
chat.

The [`llm/provider`](agents.md#providers) rows are the **AI models** on
[Providers](#providers): an agent names one by id, its panel says which and
links to its card, and an agent whose model has no key that resolves (its
own, or the operator's) says so where the conversation would otherwise
fail, with **Add your _Provider_ key**, which opens that card's key form
(`/providers?model=<row id>`). The rows are the
`substrate.reamde.dev/llm/provider` collection, and
[registering one](agents.md#registering-a-provider) is an ordinary record
write that adds a card.

## Scheduled

**Scheduled** (`/scheduled`) lists what runs by itself, in two sections:
**Agents** and **Packages**. Without anything from a package it is one list.

**Agents** holds the work your agents put off with the
[`core/schedule`](agents.md#tools) tool: a request an agent is given later, or
a change to one record, once or again and again. A row says in words how often
it runs and when it is due next, which agent scheduled it and in which chat,
and when it last ran, with a link to the chat that run had. One whose last run
failed says so, and why.

**Active** holds what is still to come, **Ended** what is done, was skipped,
failed or was stopped, and **All** both. The list can be narrowed by words, by
how often a row runs, by the agent that scheduled it and to those with
trouble, grouped by chat or by agent, and ordered by the next run, the last
one, the newest or the name. The address keeps the view
(`/scheduled?show=all&group=chat`).

A row opens to the request or the change in full, what ends it (a number of
runs, a date, its record being closed) and what its chat is told. **Pause**
holds it until **Resume**. One whose time passed meanwhile then runs right
away; made with `missed: skip`, it leaves that run out once the next one's
time has passed too. **Stop for good** asks first. A run already under way
goes on to its end either way. The page does not change when a row runs or
what it does: ask the agent for a new one.

**Packages** holds every [trigger](functions.md) that runs on a schedule, such
as a sync each quarter of an hour. A row says how often it runs and when next,
which package it came with, when it last ran, and why it fails or waits at a
spending limit. One that is switched off says so. It opens to what the tool or
the agent it runs does, with a link to its page. These never end, so **Ended**
holds none of them.

**Filter** keeps one of the two (**From**), then one package or one agent, and
grouping by agent or package gives each a section of its own. The address of
one package's is `/scheduled?from=packages&package=<authority>/<package>`.

## Tools

**Tools** (`/tools`) lists everything that can act on your data besides you,
as cards: **Tools your agents use**, **Syncs** (the functions your providers'
triggers run), **Other tools** that nothing uses yet, and **Built in**, the
substrate's own host functions. Each card says what the tool is for and when it runs.
**Add tools** lists the shipped samples that bring functions (Notes, the
reading list and Pebble), each by the tools it adds and with **Add**, the same
add as [Add a collection](#add-a-collection)'s samples.

A tool is a [function](functions.md), and its page is at
`/tools/{authority}/{package}/{name}`, the function's reference segment by
segment. It says what the tool is allowed to do (can see, can change, the
internet, can ask), when it runs (its triggers in words: a schedule, a change
to a kind, a webhook), which agents use it, what it takes and gives back, and
its **Recent runs**, each with when, what happened and whether it worked. A
tool a trigger runs has **Pause** and **Resume**, and a sync **Sync now**.
**Try it** is a form built from the declared arguments that runs the tool
once, now, through the call API and shows what it gave back; it is offered
where a direct call can run it, which a sync (started with Sync now) and a
host function that writes (bounded by a calling agent's grant) cannot.

[Triggers](functions.md#triggers) have no page of their own: they are
ordinary records, so `substrate.reamde.dev/core/trigger` is their collection,
and one trigger's record page is the trigger.

## Providers

**Providers** (`/providers`) lists every outside service the substrate uses a
key or a sign-in for, in three groups
([0233](decisions/0233-the-providers-page-lists-every-outside-service-the-substrate-uses-a-key-or-a-sign-in-for.md)).
Which packages are providers is the catalog's to say, apart from who keeps them
([0238](decisions/0238-the-catalog-tier-says-who-keeps-a-package-and-what-it-is-for-is-read-from-its-declarations.md)):
a standard collection such as health or the medical record is no provider
and is added from [Add a collection](#add-a-collection), and an add-on such
as Slack live events is listed on the page of the provider it extends.

- **Accounts you connect**: the catalog's
  [providers](bundles-catalog.md) that bring data in, joined with what this
  repository holds of them, one card each.
- **Tools for your agents**: providers that bring tools and no account, as
  the catalog reads them from the closure
  ([0198](decisions/0198-a-bundle-offers-its-functions-and-an-agent-takes-them-by-pattern.md)),
  so a package sits in the same group before it is added and after. The
  group is shown only when it has a card.
- **AI models**: one card per [`llm/provider`](agents.md#providers) row,
  the three seeded and any you made. A row whose label (or, with no label,
  id) is a well-known one is titled by the vendor's name (OpenAI, Anthropic,
  Gemini, Azure OpenAI, OpenRouter, Ollama), so a seeded row labelled
  `openai` reads OpenAI; any other row by its label as written.

Every card says what it gives you, whether it works, and, only where someone
else could supply a key or a sign-in, whose it is: "Using _Site_'s key",
"Using your key", "Through _Site_'s Google sign-in" (with the operator's own
note where it wrote one, such as a Google sign-in still in testing), or
"Using your sign-in details". A provider nobody else supplies a key for
(Linear, Notion, Apple, Apple Health's incoming key) has no such line. The
operator is the one running the deployment, named by its
[site](operations.md) name (_Site_ here) or "this server"; what it supplies is read from
`GET /api/v1/operator/defaults` ([the plan](plans/host-defaults.md)).

An AI model card says **On** when a key resolves, **Set up** when none does
and **Needs attention** when its calls fail, with the server's reason; never
**Paused**, because a row has no off switch. Until the operator's defaults
are read it says **Checking**, and **Couldn't check** where that read failed
(with **Try again** over the cards), never **Set up**: a row with no key of
its own may still run on the operator's; the sidebar shows no count then,
and Home's card says **Couldn't check**. A **Set up** card whose row holds
no key says "Needs a key" beside **Add key**, never the server's sentence
about the row; one whose own key is stored but whose row does not resolve
(no `wire`, no `baseURL`) shows the server's reason. The read is asked whatever
`server.json` lists; only a server older than it (`404`, `405`, `501`) falls
back to each row's own `apiKey`. Its key form opens in place and takes a
key from [Secrets](#secrets) or a new one, which it saves there unless you
say otherwise: **Use your own key** over the operator's,
**Replace key** over your own, **Add key** where there is none, and **Use
_Site_'s key again** where your key replaced one the operator still offers,
which asks first and deletes your key. The key is written under the version
the row had when the form opened, so a key written elsewhere meanwhile is
refused rather than overwritten, and the browser keeps the typed key nowhere
once it is sent. **Save as a secret** moves a key that the row holds itself. Where the operator serves a row, the card names the models its key
allows: "Using _Site_'s key, for gpt-6.2-sol and gpt-6.1-terra." The card that search by meaning runs
through adds "Search by meaning: _Site_'s key" or "Search by meaning: your
key"; choosing another row for it is done on the row's record. A seeded row
you deleted is an **Add** card, which writes it back with the fields it was
seeded with and no key. `?model=<row id>` scrolls to one card
and opens its key form where it has no key.

Where the operator pays for any of them, the **AI models** heading carries
today's allowance: what it has spent of the day's limit, split by what spent
it (chat, search by meaning, tools, sign-in), and when it resets, in your own
time zone. Your own keys do not count against it, and it is separate from
your own daily spend caps, in [Settings](#settings) and on each agent's
page. Where a tool runs on the
operator's key, the **Tools for your agents** heading says "counts toward
today's allowance from _Site_", and the card names the tool by what it does
("Web search for your agents."). The allowance is never at the top of the page
or over the accounts.

Where the deployment loaded an operator defaults file (`server.json` lists
the `operatorDefaults` feature), registering lands here instead of Home,
unless registration began from an app's approval page or chose your own
domain, which keep their return addresses. The page then opens with a
welcome that says what works now on the operator's keys, which accounts wait
on you (each by its brand name, "Connect Google"), and that any key can be
your own; **Done** dismisses it for every
browser, through the [preference record](#layout-preferences).

On an account's card, a pill says where the provider stands (**On**, **Set
up**, **Needs attention**, **Paused**) or the card offers **Add**, and one
line says what is true right now. **Needs attention** lists
each reason under **Why it needs attention**: a provider that failed to load,
an account whose sign-in stopped working, an account whose last sync failed,
an account with a switch turned on that its sign-in was approved before
(**Reconnect** asks the provider to approve it), a gap in its setup, a trigger that cannot run, failed runs waiting to be
retried, an update your records block. A failed sync is not one of them while
its account holds a sync request newer than its last run's start and its
acknowledgement (**Sync now**, or the request a reconnect makes): the account
reads **Checking again…** and the card says it is syncing, because the
failure is the run before the request. When the requested run starts, its
outcome is what shows, so a sync that still fails needs attention again with
the new reason ([0176](decisions/0176-a-reconnect-requests-a-sync.md)). The
console waits up to 15 minutes by the server's clock: past that, with no run
started and no acknowledgement, the account reads **The sync you asked for
15m ago hasn’t started**, the failure needs attention again with that line
under its reason, and **Sync now** asks once more
([0179](decisions/0179-the-console-waits-fifteen-minutes-for-a-requested-sync-to-start.md)).
An account's sync is failing when its `syncState` is `erroring`; a legacy
`syncStatus` that begins with `erroring` counts only on a record with no
`syncState`, since a bundle rewrites that string only when a run ends. Sync
now dates its request by the server's clock, read from the `Date` header of
the console's last response, so a browser clock running ahead cannot date it
after the run that answers it.

The cards a repository already holds show as soon as their status is read,
before the catalog answers; each card's description and what the catalog
alone knows fill in after, in a space held for them, and a card still waiting
on its status says **Checking status** rather than offering **Add**.

A provider's page, `/providers/{authority}/{package}` (a provider is a bundle,
and a bundle's id is its package), is where it is set up and where you come
back to it:

- **Set up** is four numbered steps: add it, give it sign-in details, connect
  your account, choose what to bring in. A done step says what is true; the
  current one is highlighted with its one action. **Sign-in details** asks for
  what to create with the provider (an OAuth client's id and secret, or a
  token provider's key), shows the OAuth callback URL to register as that
  client's redirect URI, and says which secrets are set without ever showing
  one. **Connect your account** opens the account dialog, which asks only what
  the owner decides, read off the account kind's declaration: what to bring
  in, one toggle per stream, what your agents may do (the toggles the
  bundle's `featureScopes` marks `access: write`, each off until you allow
  it), and the sync's schedule and depth. On an OAuth
  provider its one button is **Create and connect**: it creates the account
  and opens the provider's [consent](bundles.md#the-oauth-facility) in a new
  tab. After approval, review the repository, account and permissions in
  that tab. **Confirm connection** activates the grant. In a native app,
  first pair the system browser by signing in as the same person to the
  same repository and choosing **Pair and continue**.
- **Accounts**: one row per account, with how its sync is doing in plain
  words, when it last synced and how often it does, and the verbs an account
  takes: **Connect** or **Reconnect**, **Sync now**, **Pause**, change what it
  brings in, and **Disconnect**. `?account=<id>` scrolls to one and highlights
  it. When an approval returns, the notice says what it starts: the first
  sync on a new account, a sync on an account that synced before, nothing on
  a paused one.
- **What your agents may do**, on a provider whose bundle marks a switch
  `access: write` (Google's **Gmail sending** and **Calendar editing**): one
  row per account and switch, reading **Off** until you allow it, **Needs your
  approval** once it is on and the account's sign-in predates it, and
  **Allowed** once the grant covers it, with **Turn on**, **Reconnect** and
  **Turn off**. An account connected before the provider had the switch reads
  **Off** here.
- **Add-ons**: the packages that extend it (Slack live events on Slack's
  page), each opening its own page, with **Add** or where it stands.
- **What it adds**: what it brings in (its primary kinds, each with what it
  is, how many records it holds, when it last synced and which of your own
  kinds its records fill in through a mapping, with the supporting kinds
  counted) and its tools, each with when it runs and how its last run went.
- **Recent activity**: the newest ten changes the provider and its tools
  made, in History's sentences, and **See all in History**.
- **Settings**: its `setting` and `secret` records as one form
  ([Settings](bundles.md#settings)), a secret write-only, and anything else it
  still needs, in the server's words.

**Pause** and **Remove** sit in the header, each confirmed in plain words.
Remove walks the lifecycle the server enforces: pause, delete what it brought
in, then remove its declarations. An upgrade the binary ships is offered as
**Update**, confirmed first where the preview is lossy, and stated instead of
offered where the server would refuse it, with the guard lines that say what
to migrate. The same page serves any other package the repository holds, such
as an added sample or a standard collection's package, without the setup
steps and accounts, and a package the catalog offers and the repository does
not hold yet (the page an approval's **Open its page** opens): what it is,
what adding it brings, and **Add**.

The old addresses land here: `/registry`, `/connections` and `/services`
open Providers,
`/registry/{bundle id}` that bundle's page (a shipped sample's opens All
data), `/connections/{authority}/{package}/{kind}/{id}` its provider's page at
that account, and `/settings/{bundle id}` that page's Settings.

## Secrets

**Secrets** (`/secrets`) holds every token, key and password you saved, so
that you type each one once and replace it in one place. No page shows a
saved value again, because the server never answers with one. The page is
there when the server lists the `secrets` feature.

- **Your secrets**, one row each: its name, what uses it, which agents reach
  it through that, and when its value was last saved. A secret with a public
  key says **SSH key**.
- **Saved in one place only**: values that a connection, an AI model provider
  or an environment keeps to itself. **Save as a secret** moves one here. The
  server moves it, so you don't type it again, and what used it goes on using
  it. Give it the name of a secret you already have and both use that one, as
  long as the two values are the same; if they differ, nothing changes.
- **Made for one use**: secrets that something else made under an id of its
  own, such as the command line's. You can replace the value of one, but not
  choose it for something else.
- **Asked for by packages**: the secrets of the packages you added, each with
  whether it is set. A row opens the package's **Settings**, where you choose
  one of yours or type a value.

**Add secret** asks for a name and a value. **Make an SSH key** asks for a
name: the server makes the key pair, keeps the private half and shows the
public half, with a copy button, to put on a machine or in GitHub.

A secret's own page (`/secrets/{id}`) lists everything that uses it, each
linking to the place where you choose another, and has **Replace value**,
**Rename** and **Delete secret**. Everything that uses the secret gets the
replaced value from then on. A secret in use can't be deleted: choose
something else in each place first.

### Choosing a secret

Every form that needs a token, a key or a password has the same field: an MCP
connection's bearer token, client secret and secret headers, an AI model
provider's key, an environment's repository token and secret variables, and a
package's settings. It offers your saved secrets, and **Type a new value**. A
value you type is saved as a secret under the name the form proposes, which
you can change. No two secrets have the same name. Clear **Save it in Secrets** to keep it in that one place.
SSH keys are left out where a token is asked for. A value the record
already holds has **Save as a secret** beneath it.

**Save as a secret** reads the page's form again from what is stored, so save
your other changes there first. Move the token of a sandbox, or of an
environment's repository, when no agent works there. Chats that have the
sandbox open can't go on afterwards, and their open work can't be found
again. Start a new chat.

### An environment's variables

An environment's page (`/sandboxes/environments/{id}`) holds the variables
its commands run with. Each has a name and either text, which you can read
again, or one of your secrets. **Save variables** writes the whole list, and
a name or value the server refuses says why beside its row. The page says so
where the environment's worker is too old for variables. An agent's commands
can read every variable, so give an environment only what its work needs.

Secret variables and the repository's token count for the machine, the
connection and the repository they were saved for. After one of these changed,
the environment says **Needs you**, and so does the page of its machine. **Save
variables again** and **Save token again** give the same secrets to what is
there now. A token that was typed on that page has to be entered once more.

## Observations

**Observations** (`/observations`) lists what your devices, apps and providers
measured, one row per metric, thing and channel. A stream is a metric
written by one source about one thing, on one of the source's channels
where a source measures a metric twice (a WHOOP cycle's heart rate beside a
workout's). Where several sources wrote one metric about one thing on one
channel, their streams fold into one row; a channel stays a row of its own
([0188](decisions/0188-the-observations-page-folds-a-metrics-sources-into-one-row-and-keeps-channels-apart.md)).
It is a place in the
sidebar and ⌘K only where some kind binds core's
`observed` trait, which the console finds in the registry by the trait and
never by a fixed authority, so a kind of your own that binds it is found
beside the seeded `observations` kinds. Where nothing records
measurements yet, or nothing has been measured, the page says so and offers
**Add a standard collection** (All data's **Add a collection**, on its
standard collections, where health is) and **Providers**. The rows come from one
aggregate latest read: `GET /api/v1/records` with
`filter={"implements":"substrate.reamde.dev/core/observed"}` and
`aggregate={"groupBy":["metric","source","about","channel","statistic"],"reducers":["last"],"budget":{"maxGroups":2000}}`,
no bucket and no range: a stream whose vendor summaries keep several
statistics answers a row for each, and the page folds them into one row
that knows them. Where the server refuses that read for making more
than 2,000 groups, the page lists the metrics with a point first and reads
their streams a few metrics at a time, and does not ask the refused read
again under the same filters. Each row shows:

- **Metric**: the metric, by its record's name. A folded row has a toggle
  beside it that opens the row to its streams, one row per source, newest
  first.
- **Source**: the source, as a record mention. A folded row names every
  source, newest first.
- **About**: what it is about, **You** where it names nothing, which means
  the owner.
- **Channel**: its channel.
- **Reading**: how its newest value reads, its form in words: **Level**,
  **Amount**, **Running total** or **Vendor summary**, or **Category** for a
  coded stream. Under it are the statistics its vendor summaries keep, such
  as "Summaries: average, highest".
- **Latest**: that value in its unit, to the metric's places. Hover shows
  the stored digits. A category shows the code a coded `last` answers. A summary's
  value follows the statistic it is: "Average 74 /min". A folded row shows
  the newest value across its sources and says whose it is ("from Garmin
  Forerunner 265"); its **Reading** and **When** are that value's.
- **When**: when it was taken. An amount's or a vendor summary's newest
  point covers a window, and **When** says which (`Oct 7, 09:45 to 10:00`),
  so a quarter hour's steps never reads as the day's.
- **Points**: how many points the stream holds; a folded row's are every
  source's together.
- **Covered**: how long the stream's points cover. A folded row leaves it
  empty, because its sources' times overlap; each opened stream says its
  own.

A long metric name and a window wrap to a second line rather than lose
their ends.

The rows sit in the grid a collection's records do
([A collection](#a-collection)), with the same controls, applied in the page
because discovery loads every stream. **Sort** or a header click picks the
order (`?sort=`, newest first by default). **Filters** offer metric, source,
about, reading and channel, each a set of values to pick, several meaning any
of them (`?filter=`). Chosen metrics narrow discovery on the server to one
latest read per metric, so adding a metric keeps the rows already read;
with no metric chosen, the chosen sources and things narrow the one read
instead. Where one chosen metric's stream read fails and another's
answers, a note names the metric, gives the reason and retries that read
alone, and the other metrics' rows stay. The search box matches the rows' words
(`?search=`). **Columns** shows, hides and reorders the columns, and
**Group** cuts the rows by metric, source, about, reading or channel
(`?group=`); grouped by source, the rows are the streams, unfolded, since a
folded row belongs to no one source. The page header and each group head
count streams, not rows. **Saved views** keep a filter, sort, column set and grouping on
the console preference record under the collection key
`observations/streams`; a view is lit while the address matches it and never
holds the search or the selection. A bare address restores the filters, sort
and grouping last used in this browser. A row's metric opens the timeline
narrowed to its stream; an amount's opens on today, bucketed by day, so it
reads the day's total. The link names every key of the stream, a key the
stream names nothing for as `~none` (`?about=~none` for the owner's), so the
timeline reads that stream and not every source's or everyone's values of
the metric. A folded row's metric opens the timeline on every source it
folds, one line each (`?source=<a>,<b>&group=source`), a category one
stack per source. The search matches a folded row by every source it
names. A value of its own
that starts with `~` gets one more in front,
so a channel named `~none` is `?channel=~~none` and is never read as no
channel.

A box on each row selects its stream, and a folded row's box every stream it
folds (half checked where only some are): shift-click selects the run from
the row clicked before, and the header box selects or clears every row
shown.
The selection is in the address (`?select=`, one `metric|source|about|channel`
token per stream: the metric by its record path, the source and the thing by
id where the reference's pin allows), so a link carries
it, and a filter that hides a selected row leaves it selected and drawn.
**Timeline** (`?timeline=true`) opens a panel above the grid that draws the
selected streams in one chart over a range (the last 30 days until you pick
another), with the bucket, where its days start, and what to group the
series by: metric, source or about (`?by=`). Each metric's read is narrowed to
its selected streams' sources, things and channels, a stream naming none
asked for as a null inside `in`: with a typed weigh-in selected beside the
scale's, the read takes those two and no other source. Each keeps its own reducer and unit (`?reducer=`,
`?unit=`), and metrics whose reads match in everything else share one
request, as on the timeline. A stream the read takes that the selection leaves out (WHOOP's
heart rate on no channel, beside its selected workouts) is left out of the
chart where it would draw a line of its own (grouped by source or about, or
on another channel), and named under the chart where it joins a selected
line. The panel reads the
selected metrics' streams on its own and nothing while no stream is
selected; where that read fails, it says why and offers to try again, and
where one selected metric's read fails, the note names that metric and the
others draw.

**The timeline** (`/observations/timeline`) draws the chosen metrics over one
range on one time axis. Opened with no metric, it draws the newest stream's
metric under the chosen sources and things and writes it into the address
(`?metric=`), so a later read never swaps the chart. The address names a
metric by its record path; a bare id is read as an id of the metric kind the
observed kinds pin, never matched against another metric kind's records. They overlay in one chart while they fit two units
and otherwise split into as few charts as hold them two units each: heart
rate, HRV and steps are two charts, heart rate with HRV and then steps. One
row of controls scopes every chart:

- the metrics;
- the range: today, the last 7 or 30 days, 6 months, a year, **All**, or a
  custom range of days on the calendar (`?range=`, `all` for All). All
  runs from the day of the earliest point the chosen streams hold through
  today: the latest read the page discovers streams with answers each
  stream's earliest point (`first`), whatever its form, summaries and
  coded metrics included, so finding it reads no history. The first day is
  the point's recorded date where that is earlier than your own date at its
  instant (23:30 at -07:00 is the next day in UTC), so a read by where you
  were keeps it, and it reaches back to the date a later reading written
  further west (as far as -18:00, the furthest offset the server accepts)
  could record, since a stream's offsets
  may change. All waits until
  every chosen metric's streams are read, and where one metric's read
  failed it says so beside the retry rather than start from the others.
  Automatic then sizes the bucket to the whole span, a week or a month for
  anything past two months, so the read stays inside the bucket budget;
- the bucket: automatic from the range, 1, 5 or 15 minutes, an hour, a day,
  a week or a month. Automatic reads a window of two hours or less, such as
  a workout's trace, by the minute. It reads in days where it would read in
  hours and a metric placed by its end is drawn (its record's `bucketPlace`
  is `end`, as the sleep stages' is), since a source may write a night's
  time in each stage as one span over the whole night;
- where a day, week or month starts: where you were, or your time zone;
- what to group by: metric, source or about. A category metric is always
  grouped by code: grouped by source, each source's codes stack apart
  (two devices' overlapping nights both draw, never one picked by
  priority), and grouped by about its chart says Group by does not apply
  to it. Grouped by source, a metric whose streams' vendor summaries keep
  no statistic one read can share (one source's average beside another's
  highest) is read once per statistic, each plot named for it ("Heart rate
  (average)"), so every stream is drawn: the streams are taken under the
  chosen sources, things and channels first, each takes the statistic the
  single read would where it keeps it, else its own default, a stream
  naming no source included, and each plot reads one thing's streams and
  draws those alone, never more sources than were chosen. Each plot is named
  for its statistic and, where the metric is about several things, for the
  thing ("Heart rate (average, Ada)"); a metric splits into six plots at
  most, and the chart says how many more it leaves unread. A chart has at
  most four reads in flight, the next starting as one settles. Where sources
  overlap, the chart says which comes first only where its read resolves
  them by priority. A category's
  time over its bucket is checked per source and channel, each its own
  stack;
- where to read from: automatic, raw points, vendor summaries, or raw where
  a bucket is covered;
- the sources, things and channels to keep;
- **Connect gaps**: a line breaks where a bucket holds no value, so sparse
  readings draw as dots and short runs. With it on, each break is bridged
  by a dashed segment from the last value before it to the first after it,
  so the line runs on and the gap still shows. It is kept in the address
  (`?connect=true`) and as the `connectGaps` preference, which applies
  where the address does not say.

Under each chart, a table holds each metric's numbers and copies them as
tab-separated text, the exact digits. On screen a value's digits are in
groups of three (`12,008 kJ`). A time of a minute or more in seconds,
minutes or hours reads in words, as a record view reads it (`4h 42m 36s`
for `282.6 min`). The covered time is to the minute from an hour up. The
table shows up to a dozen rows whole and scrolls past that.

**One chart, several metrics.** Above the chart, one row per metric holds
its name, how it reads (**Reading**: Level, Amount and so on), which axis
it reads on, its reducer (**Show**), its output unit and its legend. A
metric drawn as one series has no separate legend: its name is the entry
that hides and shows it. The output unit is one of the units the stored
unit converts to through the repository's linear conversions
([units](units.md)); minutes, seconds or hours for a time in a range.
**Unit** names each unit by its symbol (`°C`, not `Cel`).
Where the stored unit has a list of units it is read in day to day,
**Unit** offers that list (kilograms, pounds and stones for a weight in
kilograms). A quantity's hover gives its symbol and stored digits
(`37 °C`).
**Show** offers every reducer the metric's form takes
([the table](api.md#reducers-by-form)). For a level or an amount these
include the median and the 90th percentile, and for an angle the circular
mean. It offers no `durationIn` band, since no metric says which bands a
reader wants; an address naming one (`durationIn:114,133`) is read and
offered, and a [record view](#record-views) names its own. A vendor summary defaults
to its average, or its total where it keeps a sum or a count. For a level,
the menu says what its two averages are. **Average**, the default, counts
each reading once, so a source that reads more often in a workout weighs
more. **Time-weighted average** weighs each reading by how long it held,
and the menu says so beside why it reads raw points alone where it does.
Where a vendor summary may serve a bucket, the reducers a summary takes
come first and the rest read raw points alone. Picking one of the rest (the
time-weighted average, a percentile, a band) reads the metric from raw
points, and the chart says whose summaries it leaves out. Where you picked
where to read from yourself, such a reducer is listed disabled, with the
reason.
A level is a line, with its lowest-to-highest band where its metric shows
one line and the reducer answers in the metric's own unit (not a count, a
standard deviation, a time in a band or a circular mean). The line joins
across a bucket its hold covered with no reading of its own (a day between
two weigh-ins), and breaks where the answer has no row or filled a gap. An
amount, a count, a counter's increase and a time in a band are bars. A
category is bars stacked per code that counts as one unit, its time, each
code in the colour of its place in the metric's `codeSet` whatever else the
chart draws. The other series take the colours of the codes the answer does
not hold first. The series of one unit
share the left axis and a second unit reads on the right, each axis
captioned with its unit; a third unit is not drawn, and the chart names the
metrics it leaves out and what to deselect to draw them. One crosshair marks
the hovered bucket with a dot on every line, and one tooltip lists every
series there with its value and unit; a chart of one series keeps the full
readout (every reducer, the points, the covered time, the sources, and
where it was read from). Each legend entry hides or
shows its series, and an axis goes with the last series on it. Grouping
applies to the whole chart: heart rate grouped by source is one line per
device, and ungrouped it is one line resolved across them. A source's
channels never merge: where the streams a read takes are on more than one
channel (no channel counting as one), the read groups by channel too and
each channel is a line of its own, named after it ("Heart rate (workout)"). Click a bucket or
drag across several to zoom in; from the keyboard the arrow keys move
between buckets and Enter zooms.

**Days where you were.** A day, week or month bucket reads, by default,
the day as you lived it (**Days**: Where I was): the recorded-local calendar,
each value on the date its own UTC offset names, so a day spent in London
is London's day from midnight to midnight, whatever zone the browser is in.
The read names no `timezone` and sends yours as `bucket.fallbackTimezone`,
which places a value written without an offset and which the server
otherwise refuses. Each bucket is the date its row's `start` names, never
its instant: one slot per date, labelled with it, though a day lived west of
the next overlaps it in time. A range of whole days is read as dates
(`range.recordedLocal`), and the server answers every date in it at
whatever offset it was lived and none outside it; a week or month keeps
the range's own instants. The
tooltip and the table give each row's UTC offsets (`+03:00 to +01:00` on a
flight day) and how many points were written without one. Clicking a day
zooms into the hours it was lived. Picking your zone (`?days=zone`) cuts
the buckets at your midnights instead; an hour or finer is always an
instant. Where a value with a span lands is the server's: a read names no
`bucket.place`, and the server takes the metric record's `bucketPlace`, so
a night of sleep stages lands on the day you woke and a week is the sum of
its days. Where a category's
bucket holds more time than it lasts (a night's spans counted whole in the
hour they start in), the chart says so and suggests a day bucket.

Each metric plans its own read and sends it as a request of its own. Its
row says on its own whether it is loading, refreshing or failed, and where
its read lands with no rows beside a metric that draws, that nothing was
measured in the range, with no axis claimed for it. A refusal sits on the
one metric it concerns, and the others draw. A read the server turns away
while it re-indexes the metric's kind (a `503`, [readiness](api.md#readiness))
says so with **Read again**, not as a failure. A value written
as a bound keeps its comparator (`<0.01 ng/mL`), and a bucket whose reducer
has no number because some of its values are bounds says so in the table,
the tooltip and a note under the chart.
A metric is planned once its streams are read: a metric
being added waits under the charts already drawn, a metric whose stream
read fails is a note with a retry above the charts of the others, and choosing a source, a
thing or a channel re-reads the charts, never the streams. While a changed
read loads, the chart keeps drawing a metric's earlier answer if that
answer has the same unit, grouping and summary
statistic and carries the new reducer. The row then says Updating… After a
change of unit, grouping or statistic, or to a reducer the earlier answer
lacks, the row says Reading… and draws nothing of that metric; the other
metrics' requests are unchanged and keep drawing. A metric that declares no unit is read in the unit of its
newest selected stream, named in the request, so the axis and the answer
agree. Grouped by anything but source, two or more sources (a stream that
names no source counting as one) are resolved by
`sources.policy: priority`. Where you picked sources in the Source filter,
the read sends them as `order`, in the order you picked them, each new
pick last; the Source filter lists the chosen sources in that order, each
with a move up and a move down, and the chart says which source wins.
Picking a source leaves out a stream that names none, unless you pick **No
source** too (`~none`, as **You** is under About and **No channel** under
Channel); the read still sends the named sources as `order`, which ranks
them and narrows nothing, and the server ranks the stream naming none after
every one of them. With no source
picked, and always in the streams page's panel, whose selection is no
order, the read sends no `order`. The server then ranks the sources by each
source record's `priorities` for the metric, then by kind and record path
([the read](api.md#sources-and-from)), and a stream that names no source
after every named one, so a scale's weight wins over a typed one. The chart
says which source wins in that order ("Where sources overlap, My scale is
used first, then Entered by hand"). It reads each source
record's `priorities` from the batch that reads its title. Grouped by
source,
each keeps its own rows, and a source's channels stay apart
(`groupBy: ["source", "channel"]`). Until you pick where to read from, a
metric reads raw points, summaries where every one of its streams keeps
vendor summaries alone, and `prefer-raw` where some keep summaries, since a
raw read takes no summary and WHOOP's summary-only heart rate would draw
nothing. Where one line then
reads a summary in some buckets and raw points in others (a watch's
nightly HRV average on one day, its five-minute trace on the next), the
chart says the line mixes the two. Where every bucket is one summary of
one source (a phone's daily steps over a trip), the chart says so, and for
days that the vendor cut them, so **Days** never re-cuts them. A summary
lands on the date its start names, so **Days** moves it to another date
where the vendor's day starts at another UTC offset than yours (00:00 in
Tokyo is 18:00 the day before in Athens). The chart says Days does not
change them only where it can tell: recorded-local days of the metric read
alone, every one at your own offsets. A stream may keep
both: a watch's HRV may keep each night's average and highest beside its
five-minute trace, and reads `prefer-raw`. A row reads one statistic of the
summaries, so where a metric's summaries keep several (WHOOP's average and
highest heart rate per cycle) the read names one in
`filter.properties.statistic`: the average where they keep it, else the one
kept, else the vendor's own, and **Statistic** picks another
(`?statistic=`). A source whose summaries keep none of it is left out, and
the chart says so; a summary's record opens the timeline on its own
statistic. A metric that answers no values
says why and what helps. A category metric is always grouped by code: a
coded gauge asks for the time in each category (the bare `timeInState`), a
coded amount for its total. A read the console expects to make more than
1,440 buckets (the server's default), counting every group, raises its
budget to the server's cap (`budget.maxBuckets: 10000`), as does a category
whose metric lists no codes, since the codes its streams answered are a
floor. The defaults and caps are the server's own, from the table a Go test
writes for the console. The console does not ask
for a read past the cap, and the metric's row says to pick a larger bucket.
A refusal the server makes anyway is shown with its reason. The read itself is [the aggregate read](api.md#the-aggregate-read).

## History

**History** (`/history`) is [the changelog](changelog.md) as sentences, newest
first, grouped by day, following new changes live. Each sentence is one of the
server's [run summaries](changelog.md#run-summaries) (`runs=1`), so "You added
1,500 organizations" is counted exactly from one read however far the run
reaches; new changes from the live tail continue the newest run. A change to
one record says its values, a run of changes to it their net effect, and a run
across many records the properties they touched, a rename said once by both
names ("Summary renamed to Overview"); the rows behind a sentence are read on
their own, only where it says them. Against a server without `runs=1` the
rows are read and folded in the browser, and the oldest sentence loaded is
said without a count. Four views narrow it by who made the change:
**Everything**, **By you**, **By agents** and **By providers**, each an actor
filter the change feed applies server-side.

Changes to internal kinds (trigger runs, tokens, preferences) are system
changes and are left out server-side (`excludeKinds`), so a run is whole
across them; a line says they are hidden, and **Show** brings them back
(`?system=true`). An actor opens at `/actors/{id}`:
who it is, and History narrowed to it. The old address `/changelog` redirects
here with its filters.

When the server can no longer resume a position the console holds (a
repository restored, for one), it refuses it as `410 compacted`, and every
list and tail the console reads follows one rule: one recovery a minute, by
time alone. A refusal starts a recovery: what was read from the refused
position is dropped, and the list is read again from its first page, or the
live tail opened again at the head, with no error shown. Another refusal less
than 60 seconds (60,000 ms) after that recovery started is the failure,
never a second recovery: History says it didn't load, with **Try again**,
which reads its first page, and the live tail shows **Stopped**. A refusal 60
seconds or more after the recovery started recovers again. Nothing else
restarts the minute: not the tail's bookmark, a page that loaded, a change
that arrived or leaving the page and coming back, since the minute belongs to
what is read (History's filter, a list, a tail), not to the page that shows
it. Whether a refusal recovers or fails, the console never sends the refused
position again, on that page or when you come back to it. A run History reads
to say its values follows the same rule by reading History again, with one
minute per feed, and a run that fails says so beneath its sentence. Every
other list the console pages with **Load more** or reads whole, and every
live tail, does the same, each with a minute of its own; a list paged with
**Load more** says it didn't load, and a tail whose page has no status line
yet stops quietly.

## Search

`/search` is the [ranked read](api.md#search) as a page: a query in the
[search grammar](api.md#the-search-grammar), a collection to narrow to (or
every one), and the hits best first, each with its collection. Each typed
word also matches as the start of a longer one (`ans` finds `Ansel`), and the
server ranks the word itself above its completions. The page searches what
you keep and its details (`filter.purposes` `primary` and `supporting`,
[0136](decisions/0136-search-ranks-by-bm25f-and-a-kinds-purpose.md)), and
picking a collection searches it whatever its purpose. With **Show internal
kinds** on, **Search internal records** widens a search across collections
to every purpose. How to rank is
the reader's choice and it sticks: **Words** (the default: full-text over
every indexed text, free, and it answers on every repository), **Words +
meaning** (the fused hybrid ranking, which falls back to words alone where no
embeddings provider is configured) or **Meaning** alone (embedding similarity
over the properties that opted in, which needs a provider and spends an
embedding call per search). A search the server refuses — a mode with
no provider behind it, a query with no word in it — shows the server's own
problem, verbatim. When the semantic index is still being built, the page says
how many values are pending.

## Settings

**Settings** has five sections, each its own page with the same tabs across
its head and listed under Settings in the sidebar.

**General** (`/settings`):

- **Layout**: record page width (narrow, wide, full; it also sizes tool and
  provider pages), table width (wide, full), table rows (comfortable,
  compact; the height of a collection's rows and All data's), and
  appearance (system, light, dark), saved as
  [layout preferences](#layout-preferences).
- **Agents**: the daily spend cap every agent's runs share, in US dollars,
  and what they spent in the last 24 hours. It is your own cap and separate
  from the operator's allowance, which is on [Providers](#providers) over the
  AI models.
- **Account**: **Your name**, the contact the `ownerContact` setting names,
  linked, or **Tell us your name** where it names none; both open
  `/settings/name`, which renames that contact or creates one. Then the
  repository name you sign in with, and the two credential
  changes: change your password, and replace your authenticator where the
  second factor is on, or turn it on where it is off. Both ask for your
  current password (and code, where the account has one) in the form, because
  [the password-factor rule](auth.md#the-credential-and-the-password-factor-rule)
  refuses a bearer token here.
- **Your data**: **Download everything**, the recovery export of the
  repository as of now ([backups](operations.md#backups)).

**Sessions** (`/settings/sessions`): **Current session**, this browser, as
one card with **Sign out…**; **Other sign-ins**, a table of every other
browser and script holding a token, newest first, each with [when it was last
used](auth.md#when-a-token-was-last-used), when it signed in, when it expires
and **Sign out…**, folded after five behind **Show all
_N_ sessions**; and **Sign out everywhere**. Signing one out asks the
server to delete its token record.

**Apps** (`/settings/apps`): a table of each app you approved through
[app authorization](apps.md): the app, its publisher, its access, when it was
last used and when it expires. **Details** on a row adds when you approved it,
its client id, the name it claims, its scopes and the packages it set up (each a link to its
package page, where it is updated, paused and removed), and **Revoke…**
ends it. An assistant is listed under AI assistants instead.

**AI assistants** (`/settings/assistants`): this server's MCP address, how
to connect Claude Code, Codex, Claude, Cursor or another client, what an
assistant can and cannot do, and the connected ones, each **Revoke…** away.
The Cursor and Other tabs make a token for a client that takes a pasted
header and show it once ([connecting an assistant](mcp.md)).

**Developer** (`/settings/developer`): **Show internal kinds**, the same
preference as on All data, **System kinds**, which browses the
substrate's own machinery under `substrate.reamde.dev`; **API tokens**, under
**Manage** (label, created, last used, expiry; mint one for a script or a device, each
with full access, and revoke); and what this
server says about itself at `/.well-known/substrate/server.json`: its
version, its API endpoint and its features. The features are a table, one
row per group of routes, with the feature's name, its **Stability**
(`stable`, `beta` or `experimental`) and its **Revision**, the number that
goes up when the feature gains something. A **Notice** column appears where
a feature carries one, which is where the server announces a coming break.
A server from before revisions were counted shows a dash there.
[Stability](stability.md) says what each label promises.

The old address `/account` redirects to General, and `/account/tokens` to
Developer.

Next: [running one locally](running-locally.md), the substrate on your own
machine.
