# Bundles catalog

The catalog in the binary serves thirty-eight bundles, in the two sorts
[decision record 0048](decisions/0048-providers-are-published-samples-are-copied.md)
draws: twenty-eight published packages (nineteen providers, eight well-known
catalogues, and `labconversion`, which adds one function to the `health`
catalogue) and ten samples. `keptBy` says only who keeps a package; each
entry also says whether it is a provider, what it brings and which provider
an add-on extends
([0238](decisions/0238-the-catalog-tier-says-who-keeps-a-package-and-what-it-is-for-is-read-from-its-declarations.md),
[0258](decisions/0258-one-catalog-route-adds-a-package-and-keptby-says-who-keeps-it.md)),
so the console lists the providers on Providers and offers the catalogues as
standard collections under Add a collection. This page covers the nineteen
providers and four of the samples; the catalogues (`health`, `labs`, `environment`,
`clinical`, `routines`, `today`, `banking` and `smarthome`, under
`substrate.reamde.dev`,
[0192](decisions/0192-observations-is-seeded-and-the-well-known-catalogues-are-first-party-packages.md),
[0193](decisions/0193-the-clinical-record-is-a-first-party-catalogue-shaped-on-fhir.md))
and the vocabulary samples (`people`, `tasks`, `calendar`, `messaging` and
`scheduling`) are in [built-in kinds](builtin-kinds.md).

**Nineteen providers**: Google, GitHub, Linear, WHOOP, Synci, Notion, Beeper,
Slack, Slack live events, Apple, Apple Health, Firecrawl, Philips Hue, Philips
Hue cloud, UniFi, Matter, HomeKit, SwitchBot and Aqara. Each is a package its
publisher owns, installed under `providers.substrate.reamde.dev` and upgraded
there. Fifteen sync from the provider into the repository. Firecrawl syncs
nothing: its two functions are tools an agent calls. Slack live events applies
Slack's pushed events to the Slack bundle's rows and needs that bundle
([0168](decisions/0168-a-provider-s-live-events-ship-as-an-opt-in-bundle-that-requires-it.md)).
Apple's records are pushed by an app on the owner's device, so its package
ships no function. Apple Health has no API to read, so its provider receives
what the Health Auto Export app on the phone sends to a webhook. WHOOP and
Apple Health each also ship an adapter that turns their mirror rows into
[observations](observations.md#the-adapters), and require the `health`
catalogue it writes, which adding either adds first. Synci does the same with
the `banking` catalogue, and [the smart home providers](#the-smart-home-providers)
with `smarthome`. Three also ship writes, functions nothing fires on its
own: Slack's `postmessage`, GitHub's `submitreview`, and Beeper's seven, which
send, edit, delete, react and mark read. A write sends one request with the
credential the sync spends and writes no record; what it changed reaches the
mirror only when the sync's own discovery reads it back, which it does not
always do (see each write below and
[0125](decisions/0125-a-provider-write-is-a-callable-that-writes-no-record.md)).
Do not treat the mirror as confirmation that a write happened. The smart home
providers write the other way round: a record asks one to set a device, and it
says on that record how it went.

**Four samples**: LLM, notes, the reading list and Pebble.
Garmin and Google Fit providers, with their health adapters, are planned and
not shipped.
Each is a worked example to read and copy, added under the repository's own
authority and owned by it afterwards. A fix here reaches a repository that
added it as an upgrade offer read off the copy's origin stamp, taken by
adding it again
([0070](decisions/0070-a-copy-is-upgraded-through-its-origin-stamp-and-requires-pins-a-floor.md);
[0015](decisions/0015-unproven-kinds-stay-out-of-the-stable-set.md) is what
0048 amends).

**No provider ships a mapping.** A mapping onto a kind is declared by the
package that owns that kind
([0049](decisions/0049-the-owner-of-a-mappings-target-declares-it.md)), so no
provider declares a person or task property: the `people` and `tasks`
samples ship the five SUGGESTED MAPPINGS, and each mapping synthesises its
subject slot on the source kind when it installs
([0096](decisions/0096-a-mapping-synthesises-its-subject-slot.md)). Adding a sample
keeps a
suggested mapping only where the provider it reads is installed and fits it,
and reports the rest `waiting`, `blocked` or `ready`: see
[suggested mappings](bundles.md#suggested-mappings) for the rule, and each
provider section below for the mappings pointed at it.

This is the map. The source of truth is each bundle's own manifests, under
`kinds/<authority>/<package>/` for the providers and `samples/<package>/` for
the samples, and everything taking one will add (the declarations and the
records it writes beside them) is previewable through
`GET …/catalog/{id}`.

Kinds, functions, agents, and mappings are named `<authority>/<package>/<name>`;
each section's first line gives the package, and its lists give the name. A
sample's package is given as the tree spells it, and adding the sample lands
it at `~/<package>`, the repository's local namespace
([bundles](bundles.md#adding-a-package)): `samples.substrate.reamde.dev/notes`
lands as `~/notes`. The
package carries the provider, so no name repeats it — GitHub's issue mirror
is `providers.substrate.reamde.dev/github/issue`, Linear's is
`providers.substrate.reamde.dev/linear/issue`, and one record of either is
addressed as `<authority>/<package>/<kind>/<id>`. What a closure declares is
exactly what its `installs:` lists. Beside that closure every bundle may ship **ordinary
records**, written by the same install: a provider's triggers (the
delivery wiring, in
`triggers.yaml`) and the LLM sample's three provider rows are the same kind of
thing, and the Records column counts them.

| Bundle     | Tier     | Auth           | Kinds | Functions | Records | Agents |
| ------------- | -------- | -------------- | ----- | --------- | ------- | ------ |
| Google        | Published | OAuth          | 14    | 4         | 12      | 0      |
| GitHub        | Published | OAuth          | 15    | 2         | 3       | 0      |
| Linear        | Published | API key        | 13    | 1         | 3       | 0      |
| WHOOP         | Published | OAuth          | 7     | 3         | 10      | 0      |
| Synci         | Published | Pasted keys    | 6     | 4         | 5       | 0      |
| Notion        | Published | Internal token | 8     | 1         | 3       | 0      |
| Beeper        | Published | Pasted token   | 9     | 8         | 3       | 0      |
| Slack         | Published | User token     | 9     | 2         | 3       | 0      |
| Apple         | Published | Owner token    | 10    | 0         | 0       | 0      |
| Apple Health  | Published | Webhook key    | 10    | 2         | 2       | 0      |
| Firecrawl     | Published | API key        | 1     | 2         | 2       | 0      |
| Philips Hue   | Published | Bridge button  | 4     | 4         | 7       | 0      |
| Philips Hue cloud | Published | OAuth      | 2     | 4         | 7       | 0      |
| UniFi         | Published | API key        | 2     | 3         | 5       | 0      |
| Matter        | Published | Pairing code   | 3     | 4         | 6       | 0      |
| HomeKit       | Published | Setup code     | 2     | 4         | 6       | 0      |
| SwitchBot     | Published | Token and key  | 4     | 3         | 6       | 0      |
| Aqara         | Published | Emailed code   | 5     | 4         | 8       | 0      |
| LLM           | Sample   | Key, per row   | 1     | 0         | 3       | 3      |
| Notes         | Sample   | none           | 1     | 2         | 0       | 2      |
| Reading list  | Sample   | none           | 2     | 4         | 6       | 3      |
| Pebble        | Sample   | none           | 2     | 1         | 2       | 1      |

## Connecting an OAuth provider

In the console it is the four numbered steps on the provider's page, opened
from **Providers** ([console](console.md#providers)): *Add* it if it is not
there yet; *Sign-in details* asks for the client id and secret of an OAuth
client you create with the provider, and shows the callback URL to register
as that client's redirect URI; *Connect your account* asks what to bring in
and how often, and *Create and connect* opens a new tab. After approving at
the provider, check the destination repository, account and access and
confirm in that tab to start the first sync.

Over the API and the CLI, Google, GitHub, WHOOP and Philips Hue cloud take
the same four steps, because the host runs the flow and the bundle only declares it
([bundles](bundles.md#the-oauth-facility)):

1. **Register an app** with the provider and note its client id and secret.
   Its redirect URI is the host's one callback,
   `https://<your-substrate-host>/api/v1/oauth/callback`, the value of
   `SUBSTRATE_OAUTH_CALLBACK_URL` ([operations](operations.md#configuration)).
2. **Create a `config` record** carrying `clientId` and `clientSecret`. The
   endpoints and the toggle-to-scope map are trusted metadata on the bundle
   document, so there is nothing else to type; the bundle's `client` input
   resolves the record (the sole one, the one named `default`, or a bound one)
   and the flow refuses while it does not.
3. **Create an `account`**, switch on the streams you want, and pick a
   `syncFrequency` and a `backfillDepth`. It starts `tokenStatus: pending`.
4. **Connect** (`substratectl bundle connect <authority>/<package>/<kind>/<id>`,
   or `POST …/oauth/start` with the account's record path as `record`; a bare
   id is refused). Open the CLI's pairing link and sign in to the same
   repository as the person who started the connection. Approve at the
   provider, then confirm the account and destination in the browser.
   Confirmation sets `tokenStatus: connected` and fires each enabled
   stream's on-connect trigger.

Linear, Notion, Beeper, Slack and SwitchBot take a pasted key or token instead:
their `config` record holds it and there is no consent step, so step 4 is the
account's own create. [Aqara](#aqara) takes the keys of a project the same way,
and then sends you a code to type into the account. Philips Hue, UniFi, Matter
and HomeKit have no `config`: a key or a code goes into the account itself, and
a Hue Bridge gives its own key once its button is pressed. Apple Health takes
none of these: the phone sends, and the key is the one set on its webhook
trigger ([Apple Health](#apple-health)).

**`backfillDepth` bounds the FIRST window only.** Every run after it reads
from that stream's own stored watermark instead, so the value decides how far
back the first sync reaches and nothing else: `none` is from connect time
forward, `last2d`, `last30d`, `last90d` and `last1y` reach that far back
(each account kind's `backfillDepth` enum lists the values that provider
declares), and `all` is unbounded (WHOOP reads from a fixed pre-API epoch, its
stand-in for unbounded).

Where that floor is measured from is each bundle's own, and they differ: some
stamp an anchor on the first run and measure every later floor from it, so
the reach cannot creep forward night after night; others compute a dated
window from the clock of the run that needs one, so a first sync deferred by
a day reaches a day later. Each provider section below says which its streams
do, what `none` reaches, and which streams ignore the property because the
provider's own sync token gives them full-plus-incremental with no window.

## LLM (sample)

Package `samples.substrate.reamde.dev/llm`: the decision-loop lessons, three
agents and the scratchpad they practise on. Nothing adds it for you; the
owner's assistant, Moss, ships with the binary instead
([builtin kinds](builtin-kinds.md#substratereamdedevassistant)). Its agents
name the seeded `openai` row, so key that row and they run.

- `substrateEditor` writes scratchpads directly through the `write` built-in,
  the demo for engine-stamped `changes` on a thread's tool rows.
- `substrateArbiter` is a judge you point a trigger at: it accepts or rejects a
  change request through `write`.
- `substrateJudge` is the tool-less verdict agent a
  [`recordpatchpolicy`](agents.md#the-policy-door) names under `judge:`, the
  policy layer's example.

Every repository holds three rows that refuse until you key them: `openai`
on OpenAI's own wire, `anthropic` on Anthropic's, and `gemini` on Google's
OpenAI-compatible endpoint, with the models each offers as `llm/model`
records. Keying one is an ordinary record write, and
[registering a provider](agents.md#registering-a-provider) is where that
write and the wires are described; [models](agents.md#models) is where the
prices are.

## Notes (sample)

Package `samples.substrate.reamde.dev/notes`. The smallest bundle that shows
an agent calling functions as tools and delegating to a sub-agent, and the one
to read first. It needs no network, no credentials and no other bundle's
vocabulary, so it lands on a fresh substrate, and its two functions stand on
their own with no model at all:

```bash
substratectl add samples.substrate.reamde.dev/notes   # or: apply --as-mine -f samples/notes/bundle.yaml
substratectl function call stats --input '{"text": "hello world"}'
```

`notekeeper` is the root agent. It calls `titler` (a sub-agent with its own
budget and thread, no tools and an empty `permissions.writes`), then `stats`
(pure Python, declaring no `permissions.network`, so the sandbox denies it
sockets), then `savenote`,
which writes the one kind the bundle declares — `note`. That write lands only
because the kind is in BOTH the function's writes and the calling agent's,
which is the capability envelope in one closure.

Both agents name `provider: openai`, so running them wants that
`llm/provider` row keyed — [creation seeds it](agents.md#providers), keyless.
Calling an agent is an API call, not a CLI verb. The path segment is the
agent's id, `~/notes/notekeeper` once adding it has copied it into `~`, with
each slash written `%2F`; a bare `notekeeper` is refused
([calling an agent](agents.md#calling-an-agent)):

```bash
curl -s -X POST "$SUBSTRATE_SERVER/api/v1/substrate.reamde.dev/core/agent/~%2Fnotes%2Fnotekeeper/call" \
  -H "Authorization: Bearer $SUBSTRATE_TOKEN" -H 'Content-Type: application/json' \
  -d '{"input": {"text": "id: my-note\n\nSomething worth keeping."}}'
```

One run leaves TWO `llm/thread` rows, the root agent's and the sub-agent's own,
each with its own turn and token tallies; cost rolls up onto the root. These
manifests name models the way OpenAI's wire does (`gpt-6.2-sol`,
`gpt-6.1-terra`), which is what the seeded `openai` row speaks; point that
row at a gateway instead and the model names become the gateway's aliases.

## Google

Package `providers.substrate.reamde.dev/google`. An OAuth provider that
mirrors a Google account's address book, mail, calendars and Drive files into
the repository, in Google's own shape. Four streams share one account:
contacts, gmail, calendar and drive. Each has its own toggle, its own scope,
its own function, its own three triggers, and its own prefixed cadence anchor,
cursor and status on the account, so one stream erroring never stalls another.
The bundle's `oauth2` block derives one scope per toggle: `enabledContacts`
takes `contacts.readonly` and `directory.readonly`, `enabledGmail`
`gmail.readonly`, `enabledCalendar` `calendar.readonly`, `enabledDrive`
`drive.readonly`, and `userinfo.email` rides on all four. The mirror is read
only. Twelve tools an agent calls read Google live and, behind two toggles of
their own, `enabledGmailWrite` (`gmail.modify`) and `enabledCalendarWrite`
(`calendar.events`), draft and send mail and change events
([Google's tools](#googles-tools)).

- **Kinds (14)**: `config` (the OAuth client kind, `oauth2`, named by the
  bundle's `client` input) and `account` (the Connection, `accountconfig` and
  `sync`) hold the connection; `emailaddress` holds one mailbox address per
  account and takes no product prefix, because all four streams converge on
  it. Contacts writes `contact` (one People `Person`, from the address book or
  the Workspace directory) and `contactgroup` (one `ContactGroup` a contact is
  filed under). Gmail writes `gmailthread`, `gmailmessage`, `gmailattachment`
  (one message part carrying a filename) and `gmaillabel`. Calendar writes
  `calendar` (one `calendarList` entry), `calendarseries` (one recurring
  master), `calendarevent` (one single event, or one exception naming the
  series it overrides) and `calendarsync` (one calendar's own drain state).
  Drive writes `drivefile` (one Drive v3 `File`, with the exported text of a
  Doc, a Sheet or a Slides deck).
- **Functions (16)**: `synccontacts` reads one page of `people/me/connections`
  or `people:listDirectoryPeople` per invocation, mirrors each `Person`, walks
  `contactGroups.list`, and stores a People sync token per endpoint.
  `syncgmail` reads one `messages.list` or `history.list` page, or hydrates
  one batch of up to 15 `messages.get`, per invocation. Every unit of its
  work reads one invocation clock before it starts (a fetch, a message's html
  flatten, a host read for a thread, an attachment set or a swept row), and
  what does not fit in 45 s, in 5 MB of staged payloads or in 200 host reads
  goes to the next invocation. One message's flatten stops after 3 s and the
  body says it was cut. A message whose full fetch has failed three fires
  running is read with `format=metadata` (headers, no body), so one message
  cannot hold the account. Each invocation logs how long each phase took. `synccalendar` reads one
  `calendarList` page, or one events page of one calendar, per invocation.
  `syncdrive` reads one `files.list` page, one `changes.list` page, or one
  batch of eight `files.export` calls, per invocation. All four write an
  `emailaddress` row per address they see, and none writes a kind this package
  does not own. The one exception is a relay address in a mail header, one
  that names no party: GitHub's per-thread `reply+…@reply.github.com`, and
  every address at exactly `noreply.github.com` (`repo@`, `mention@` and the
  other notification reasons). `syncgmail` keeps it on the message as written
  and gives it no row, so no contact is made for it, and GitHub's one contact
  is `notifications@github.com`. A subdomain is not a relay:
  `<id>+<login>@users.noreply.github.com` is a person's commit address. The
  list is `REPLY_RELAYS` in that body. Beside the four syncs, twelve tools
  share the `google_api.py` module and write no record; see
  [Google's tools](#googles-tools).
- **Triggers (12)**, three per stream. `google-contacts-on-connect`,
  `google-gmail-on-connect`, `google-calendar-on-connect` and
  `google-drive-on-connect` fire their stream's sync while the account is
  `connected`, carries that stream's toggle, and has no `<stream>LastSyncedAt`
  yet. `google-contacts-scheduled`, `google-gmail-scheduled`,
  `google-calendar-scheduled` and `google-drive-scheduled` sync every account
  due by its own `syncFrequency`. Contacts checks hourly and the other
  streams check every 15 minutes.
  `google-contacts-on-request`, `google-gmail-on-request`,
  `google-calendar-on-request` and `google-drive-on-request` fire while
  `syncRequestedAt` and that stream's own `<stream>SyncRequestedAck` disagree.
- **Mappings**: none. This closure declares no consumer slot and writes no
  person. The `people` sample ships two suggested mappings instead:
  `googlecontactperson` (from `contact`, matching `emailAddresses[].value`
  against a person's emails, and mapping `names[].displayName`,
  `emailAddresses[].value` and `phoneNumbers[].value`) and
  `googleaddressperson` (from `emailaddress`, matching `address`, and mapping
  the address alone, because the hub carries no name). Add `people` with
  this provider installed and both land; add it first and both are reported
  `waiting` for this package, and a later install does not land them on its
  own: add `people` again
  ([suggested mappings](bundles.md#suggested-mappings)).

**All four scopes are wired.** The requested union is derived per consent from
the account's enabled toggles, so turning a stream on after the grant landed
needs a reconnect, which `grantedScopes` drives. `gmail.readonly` and
`drive.readonly` are both restricted Google scopes: a published client needs
CASA verification, and an External plus Testing client has its refresh tokens
revoked after seven days. An account whose grant predates the drive scope
records `driveSyncState: needsreconsent` on its first Drive call while the
other three streams sync on. The facility reads the connected address from
`oauth2/v3/userinfo` into `account.email`, which is why `userinfo.email` rides
on every toggle rather than on one.

**The owner sets access, cadence and depth.** `enabledContacts`
syncs the address book and the Workspace directory, `enabledGmail` the
threads, messages, attachments and labels, `enabledCalendar` the calendar
list, its series and its events, and `enabledDrive` the files and their
exported text. `enabledGmailWrite` and `enabledCalendarWrite` sync nothing:
they are what the writing tools need. `syncFrequency` is `off`, `every15m`,
`hourly` or `daily` (default `daily`). Choosing `off` stops the schedule
without touching a toggle or a cursor.
`backfillDepth` is `none`, `last30d`, `last90d`, `last1y` or `all` (default
`last30d`) and bounds the backfill window. Gmail, Calendar and Drive each
stamp their own backfill anchor on their first run and compute the floor from
that stored instant, so no reach creeps forward, and contacts ignores the
property because the People sync token gives it full-plus-incremental with no
window. Stamping `syncRequestedAt` asks every enabled stream for a sync now;
each stream echoes the value it acted on into its own
`<stream>SyncRequestedAck`, and the account-level `syncRequestedAck` follows
once every enabled stream has answered. `syncPaused` stops every stream on the
account without disabling one.

**Smaller Google mirrors.** Both storage settings default to `keep` in
version 61. Each applies to one account. Neither changes Google's data or
requests another scope.

- `calendarVersions=omit` clears Google's `etag` and `updated` on each full
  read of an event or series. After that, changes to those fields alone
  create no new record version. Changes to attendees, times, recurrence
  and other content still land.
- `gmailPayload=omit` clears the MIME tree on each full message read. You
  lose the original HTML, inline attachment bytes and any text beyond the
  reading index. You keep the headers, addresses, labels, attachment
  metadata and up to 8,000 characters of readable text. Choose `keep` if
  you need a local copy of the original parts.

Back up before clearing values. A pin protects a value from a mapping.
The Google sync writes these fields directly and can clear even a pinned
value. Use `substratectl catalog` to review the upgrade, then choose either
or both settings for the account.

```sh
substratectl add providers.substrate.reamde.dev/google
accountKind=providers.substrate.reamde.dev/google/account
substratectl get "$accountKind"
# Set account to the id from the listing.
substratectl patch "$accountKind" "$account" \
  --prop calendarVersions=omit --prop gmailPayload=omit
```

The settings apply to every full read, including incremental updates.
For example, changing a label on an older message can trigger a full
read and clear its MIME tree even outside the backfill window.
Metadata-only mail reads and cancelled event exceptions leave the
selected fields alone.

To update existing records, let pending syncs finish and use **Sync now**
on the account. This asks every enabled stream to sync. Gmail and Calendar
read the window set by `backfillDepth` again.

For large accounts, check the `STREAMS` column of `substratectl sync status`
after each run. While it shows pending calendars (such as
`calendar=ok(2 pending)`), use **Sync now** again before the next scheduled
run. A scheduled run can use stored sync tokens and skip unchanged events
on the remaining calendars. To prevent that, you can set `syncFrequency` to
`off` before starting and restore it afterwards. With the schedule off,
use **Sync now** to finish pending Gmail reads too.

Setting an option back to `keep` and syncing again can restore only what
Google still serves. Earlier versions stay in the changelog until their
[retention](substratectl.md#how-long-history-is-kept) allows compaction.

**Contacts walks two endpoints into one kind.** `people/me/connections` is the
account's own address book and `people:listDirectoryPeople` is its Workspace
directory, and a `Person` from either lands as one `contact` row keyed on its
`resourceName`. The two sync tokens are separate properties
(`contactsSyncToken` and `contactsDirectorySyncToken`) and are never merged. A
second run reads the delta under the stored token, reconciles a rename through
`metadata.previousResourceNames` and retracts a tombstone; only a structured
`EXPIRED_SYNC_TOKEN` drops back to a full re-read. An account with no
Workspace directory records `contactsDirectoryState: unavailable`, and a
skipped directory never fails the contacts sync.

**Gmail's cursor is the run-start `historyId`.** `users.getProfile` reads the
watermark before a single message is fetched, and `gmailHistoryId` is stamped
only when the drain completes and owes nothing, so a message that changes
mid-drain falls inside the next run's window. A second run reads
`users.history.list` from it. A 404 or **Sync now** starts a full re-read
followed by a sweep scoped to the backfill window. `messages.list` asks for
`includeSpamTrash=true`, so a message in Spam is mirrored with the `SPAM`
label rather than reconciled away. `gmailBackfillResume` holds the page token,
the window floor, the sweep evidence, and the message ids a page listed that
the fire did not hydrate.

**Each calendar keeps its own sync token in a `calendarsync` row**, one row
per calendar, so draining a calendar's events never bumps the `calendar` row's
version and one calendar's advance cannot skip another's tail. The token
commits only from the page that carries `nextSyncToken`, and only once that
page's reconciliation has finished. A 410 starts a full re-read and sweep
of that calendar. **Sync now** requests the same for each calendar, and
a token whose `syncWalk` is out of date also forces a full read. The walk asks
for `singleEvents=false`: a recurring master is one `calendarseries` row
carrying its rule, a modified or cancelled exception is a `calendarevent` row
pointing at the series through `recurrenceOf` and naming its slot in
`originalAt`, and a plain event is a `calendarevent` row. One Google event on
one calendar is one `calendarevent` row: an exception's row id is keyed by its
series, so when a "this and following" edit splits a series and Google
re-parents the later exceptions onto the new master, writing the re-parented
exception retracts the row it left under the old series, found by the
`eventId` the two share. Nothing is expanded
into rows: a records read that bounds `at` computes each series' occurrences
beside the stored rows. `calendarPending` holds the calendar ids an
interrupted walk has not reached, and the next run resumes from exactly those.

**Drive's cursor is a changes start page token.** `changes.getStartPageToken`
is read at the start of a walk and stamped as `driveStartPageToken` only when
the walk completes and owes nothing. The cold walk is `files.list` with
`trashed = false` under the backfill window, newest `modifiedTime` first; a
second run reads `changes.list` from the stored token and stamps the
`newStartPageToken` its last page hands back. A change carrying
`removed: true`, or a file the delta reports trashed, retracts the row after a
read proves the row exists. A Doc, a Sheet or a Slides deck is exported again
only when its `modifiedTime` has moved past the one the stored row was written
with, decided from one read per page. `driveResume` holds the page token, the
window floor, and the exports the fire did not fetch.

**Every fire is self-limiting, and a failing stream stamps only its own
fields.** Each chain watches its invocation count and its wall clock from its
first page, hands back with what it owes on the account, and reports
`ok (N pending)`; `config.drainBudgetMs` overrides the built-in budget,
clamped to 1..110000 ms. A per-account drain that raises stamps that account's
`<stream>SyncState` and `<stream>SyncStatus` once and leaves both
`lastSyncedAt` and `<stream>LastSyncedAt` alone, so the schedule retries and
no window floor advances past unread data. A 429 writes `retryNotBefore` from
Google's `Retry-After`: the quota is the account's, so no stream is due while
that instant is in the future, and a rate limit reads as `throttled` rather
than `erroring`. The account binds the core `sync` trait beside
`accountconfig` ([connections](bundles.md#connections)): every stream writes
`syncStreams.<stream>` as `{state, message, lastAt, pending, requestedAck}`
beside the account-level `syncState`, `syncMessage` and `syncProgress`. The
account-level `lastSyncedAt` and `syncStatus` stay shared: they are the rollup
every connection reports, and whichever stream finishes stamps them.

**What this slice does not do.** No writeback: every call it makes is a GET.
No attachment bytes: `gmailattachment` carries the part's `filename`,
`mimeType`, `size`, its own headers and the `attachmentId` a later
`users.messages.attachments.get` would read the bytes by, and this closure
never makes that call. By default, inline parts ride on
`gmailmessage.payload`, the MIME tree stored whole. Past about 1 MB the
overflowing parts keep `size` and `attachmentId` and lose `data`.
No Drive file bytes either:
`drivefile.text` is the `files.export` of a Doc, a Sheet or a Slides deck,
capped at 200 KB (`exportTruncated` says when the cap cut one), and every
other type has no `text`. The Drive fields mask leaves `capabilities`,
`permissions`, `contentHints`, `spaces`, `labelInfo` and `shortcutDetails`
unrequested, and `gmaillabel` declares `messagesTotal`, `messagesUnread`,
`threadsTotal` and `threadsUnread` but never fills them, because only
`users.labels.get` returns them and the sync never calls it. And no consumer
slot: no person, no task, and no kind this package does not own.

**Upgrading from version 18.** Four kinds are renamed: `event` to
`calendarevent`, `series` to `calendarseries`, `thread` to `gmailthread` and
`message` to `gmailmessage`. All three functions are renamed too:
`contactssync` to `synccontacts`, `gmailsync` to `syncgmail`, and
`calendarsync` to `synccalendar`, which frees the name `calendarsync` for the
new per-calendar state kind. Since version 18 the package gained the drive
stream (`drivefile`, `syncdrive`, and the triggers `google-drive-on-connect`,
`google-drive-scheduled` and `google-drive-on-request`), the kinds
`contactgroup`, `gmailattachment` and `gmaillabel`, the three other
`on-request` triggers, the `enabledDrive` toggle with its
`drive.readonly` scope, `directory.readonly` under `enabledContacts`,
`syncRequestedAt` with one `<stream>SyncRequestedAck` per stream,
`syncPaused`, `retryNotBefore`, `calendarPending`, the core `sync` trait's
twelve properties on the account, and `config.drainBudgetMs`. It removes
`account.calendarSeries`, `series.cancelledSlots` (a cancelled exception is a
`calendarevent` row carrying `status: cancelled` now), `message.labelIds`
(replaced by `gmailmessage.labels`, a repeated reference at `gmaillabel`), and
the `subject` slot on `contact` and `emailaddress`. The `emailaddress` kind
now carries `account` and `address` and nothing else. `account.syncState` is
retyped from an enum to a string, because the `sync` trait contracts the
datatype.

### Google's tools

Twelve callables, each offered to agents under its tool name
([offered functions](agents.md#offered-functions)), so the seeded Moss and
its secretary take them once the provider is installed. No trigger names
them, and none writes a record: what a tool sends or changes reaches the
mirror when its stream next reads it, so the mirror is no confirmation
([decision 0125](decisions/0125-a-provider-write-is-a-callable-that-writes-no-record.md)).

| Tool | Function | Does | Needs |
| --- | --- | --- | --- |
| `gmail_search` | `searchmail` | Gmail's own search, live: threads, newest first | `enabledGmail` or `enabledGmailWrite` |
| `gmail_read_thread` | `readthread` | one thread's messages, bodies as text | the same |
| `gmail_draft` | `draftmail` | a new draft or a reply draft, or one replaced | `enabledGmailWrite` |
| `gmail_send` | `sendmail` | sends a new message or a reply, from its own arguments | `enabledGmailWrite` |
| `gmail_label_thread` | `labelthread` | archive, mark read, star, label a thread | `enabledGmailWrite` |
| `calendar_create_event` | `createevent` | an event, with guests, Meet or a repeat rule | `enabledCalendarWrite` |
| `calendar_update_event` | `updateevent` | only what is passed changes | `enabledCalendarWrite` |
| `calendar_delete_event` | `deleteevent` | an event, or one occurrence | `enabledCalendarWrite` |
| `calendar_respond` | `respondevent` | accept, decline or maybe an invitation | `enabledCalendarWrite` |
| `calendar_free_busy` | `freebusy` | busy ranges of calendars in a window | `enabledCalendar` |
| `drive_search` | `searchdrive` | files by words in name or text, or a Drive query | `enabledDrive` |
| `drive_read_file` | `readfile` | one file as text: a Doc as markdown, a Sheet as CSV | `enabledDrive` |

**The owner says so twice.** A tool acts as an account only when the toggle
it needs is on and the account's `grantedScopes` carries a scope that covers
it. The write toggles ask for their own scopes, so turning one on needs a
reconnect, and until then the tool refuses naming it; turning one off stops
the tools even while the grant still holds the scope. Both declare
`access: write`, so the console lists them under **What your agents may do**
on the provider's page and in the account dialog, and an account connected
before version 51 reads **Off** there. One turned on without a reconnect
needs attention, with **Reconnect**, as does any account whose grant lacks a
switch it has on. `gmail.modify` is
restricted, like `gmail.readonly`, so a published client needs no further
verification for it, and the operator's client must list both write scopes
on its consent screen. A tool takes `account`, the address to act as, which
may be left out when one connected account can; with several it is refused
naming them.

**Ids are Google's.** Each takes the ids a mirror row carries:
`gmailthread.threadId`, `gmailmessage.messageId`, `calendar.calendarId`
(default the primary calendar), `calendarevent.eventId` and
`drivefile.fileId`. A reply names the message it answers in `replyTo`: the
tool reads its threading headers and threads the reply under it. A draft
addresses it to the sender (`replyAll` adds everyone else but the owner) and
keeps the subject when the call names neither; a send never does, so every
recipient and the subject it carries are on the card the owner approves, and
no draft is sent by its id, since its contents could change while the
approval waits. A local event time is read in `timeZone`, else the calendar's own
zone; `freebusy` takes instants with their offsets. A guest is emailed as
`notify` says, and by default whenever the event has guests.

**A send waits for the owner.** `gmail_send` and the four calendar changes
(`calendar_create_event`, `calendar_update_event`, `calendar_delete_event`,
`calendar_respond`) cannot be taken back, and because they return no effect,
neither an agent's emit ceiling nor a policy sees them. Each declares
`approval: required`, so an agent's call of one lands an approval in the
chat and runs only once the owner approves it, exactly as it was asked
([approvals](agents.md#approvals),
[0254](decisions/0254-an-agents-call-of-a-function-that-declares-approval-waits-for-the-owner-in-chat.md)).
A draft, a label and the reads run at once. The owner's own call of one, and
a trigger wired straight to it, are not held.

The token goes only to `https://gmail.googleapis.com` or
`https://www.googleapis.com` on 443, or to a loopback `apiBase`, through an
opener that refuses redirects and the environment's proxy. A Google refusal
fails the call with Google's message.

## GitHub

Package `providers.substrate.reamde.dev/github`. An OAuth provider that mirrors
the code work you are involved in: the connected user, the repositories the
account can reach, and every issue and pull request you author, are assigned,
are mentioned in, comment on, are review-requested on or have reviewed, with
the reviews on those pull requests. The host runs the flow against the endpoints the bundle
document carries and derives the scope union from the account's toggles:
`enabledUser` asks for `read:user`, and `enabledRepos`, `enabledIssues` and
`enabledPullRequests` each ask for `read:user` and `repo`. The sync never
writes to GitHub; `submitreview` is the one write.

- **Kinds (15)**: `config` (the OAuth app, `oauth2`, named by the bundle's
  `client` input) and `account` (the Connection, `accountconfig` and the core
  `sync` trait), then thirteen mirrors: `user` (a person, an organization or a
  bot), `repository` (the full-repository schema, its owner and parent and
  source as references), `license` and `codeofconduct` (the catalogue entries
  behind a repository's keys), `team` (a requested reviewer team), `milestone`,
  `label`, `issuetype` (an organization issue type), `app` (the GitHub App an
  item was performed via), `comment` (today only an issue's pinned comment mints
  one), `issue`, `pullrequest` (keyed on its pull id, carrying its issue id
  beside it) and `review`.
- **Functions (2)**: `githubsync`. One invocation works one stage and
  checkpoints: one search or listing page (100 items), or up to 400 hydration
  entries, stopping once 40 seconds of its 60-second deadline are spent. A
  drain stops itself after 75 seconds, inside the engine's two-minute drain
  deadline, and saves where it got to for the next run. It
  writes only this package's own kinds, and it refuses to send the access token
  anywhere but `https://api.github.com` or a loopback host. `submitreview`
  submits one review on a pull request, `approve` or `comment`, through
  `POST /repos/{owner}/{repo}/pulls/{number}/reviews`; see
  [writing to GitHub](#writing-to-github).
- **Triggers (3)**: `github-on-connect` fires `githubsync` the first time an
  account is `connected` with a toggle on and no `lastSyncedAt`;
  `github-scheduled` fires it hourly and the body syncs the accounts due by
  their own `syncFrequency`; `github-on-request` fires it while
  `syncRequestedAt` differs from the `syncRequestedAck` the sync echoes back.
- **Mappings**: none. `user` declares no person property: the package that owns
  the person declares the mapping (record 0049), and the mapping synthesises the
  subject slot when it installs (record 0096). The `people` sample ships that
  declaration as a SUGGESTED MAPPING (`githubuserperson`, beside
  `googlecontactperson`, `googleaddressperson` and `linearuserperson`): it
  matches the profile's `email` against a person's emails and maps the name, the
  `login` as the display name, and the email. Add `people` with this provider
  installed and it lands; add it first and it is reported `waiting`, and
  adding `people` again after the install is what lands it ([suggested
  mappings](bundles.md#suggested-mappings)).

**Four toggles on the account decide the scopes and the walk.** `enabledUser`
mirrors the connected user's profile and hydrates a full profile (name, public
email) for every other login the sync meets; `enabledRepos` the repositories the
account can reach; `enabledIssues` the issues the connected user is involved in;
`enabledPullRequests` the pull requests the user is involved in,
review-requested on or has reviewed, with their reviews. GitHub's classic scopes are coarse:
there is no read-only repository grant, so the last three all ride the one
`repo` scope, which grants write on private repositories even though this bundle
only ever reads. `user:email` is never requested, so the identity probe reads
the PUBLIC profile email from `GET /user`, and an account whose profile sets
none carries a blank `email`. The bundle declares no `revocationEndpoint`:
disconnecting deletes the stored credential and nothing else. The owner revokes
the grant from GitHub's settings page.

**`syncFrequency` and `backfillDepth` are the owner's two dials.**
`syncFrequency` is `off`, `hourly` or `daily` (default `daily`) and is what the
hourly schedule honours; `syncPaused` holds the schedule and the console's
button both, while an operator naming the account explicitly still gets a run.
`backfillDepth` is `none`, `last30d`, `last90d`, `last1y` or `all` (default
`last30d`) and bounds the FIRST search window only: every run after it reads
from that stage's own stored watermark. `none` is forward-only from the first
run's start, which the stamp persists so the floor ratchets; the dated depths
are computed from the clock of the run that needs one. Stamp `syncRequestedAt`
to ask for a run whatever the cadence says.

**The walk is a stage list, pinned into the cursor at queue head.** `user`
(`GET /user`) always runs, because the searches need the login, and it sets
`account.user`. `enabledRepos` adds `repos` (`GET /user/repos`, one page per
invocation), `reposFetch` and `licensesFetch`; `enabledIssues` adds the `issues`
search; `enabledPullRequests` adds the `pulls`, `pullsReview` and
`pullsReviewed` searches and then `pullsFetch` and `reviewsFetch`; `enabledIssues` then adds `issuesFetch`
and `graphFetch`; `enabledUser` adds `usersFetch`. The four searches are
`GET /search/issues` over `type:issue involves:<login>`,
`type:pr involves:<login>`, `type:pr review-requested:<login>` and
`type:pr reviewed-by:<login>`, because `involves:` covers neither a review
request nor a review, and GitHub drops a requested reviewer from the list once
they review.

**The watermarks and the backlog live on the account and nowhere else.**
`syncCursors` is a keyed `datetime` map with one entry per search stage
(`issues`, `pulls`, `pullsReview`, `pullsReviewed`), stamped with the run's start rather than the
completion clock and re-queried with a 120-second overlap, so one stage stalling
never advances another's tail. `syncPending` is the hydration backlog, keyed by
queue (`repos`, `licenses`, `pulls`, `reviews`, `issues`, `graph`, `users`),
durable because the engine bounds a drain at 512 invocations and two minutes;
`syncProgress` reports `{phase, done, total, pending}` at every checkpoint, so a
console watching a long drain sees the number fall. A run that starts with a
backlog drains the backlog first and then walks the searches in the same run.
A walk that does not fit one drain stops after 75 seconds of it, because the
engine parks a drain that runs past two minutes and drops its last page. The
stop stamps the account and writes `syncWalk`: the stages the walk still owes,
the search position it stopped at (a search past its first page resumes from
the newest `updated_at` it mirrored) and the run start its watermarks will
carry. An account holding `syncWalk` is due on the next hourly tick whatever
its `syncFrequency` says; that run drains the backlog, resumes the walk there,
and clears `syncWalk` when the walk completes. A pull request's `url` is its
own `/pulls/{n}` address from the search hit and the pull read alike.

**A restricted organization is a counted skip.** An organization that has not
approved the OAuth app, or whose SAML session the token has not authorised,
answers every read of its resources with a 403 while the search still lists its
items. The sync skips that item, mints nothing for it, and counts it against
the organization on `syncSkipped`, which holds the count, one repository of
that organization and when it was last refused. The organization is asked once
per run, so a search page full of its items costs one refused request rather
than one per item, and the run ends `ok` with the count and the advice on
`syncStatus` and `syncMessage`. The next run re-asks one
remembered repository per organization (at most eight); once the owner has
approved the app the search watermarks are dropped and the window the refusal
hid is re-walked from the backfill floor, which under `backfillDepth: none` is
empty by definition.

**Errors report on the account.** `syncState` is `never`, `running`, `ok`,
`erroring` or `throttled`; a rate limit is `throttled`, with the retry instant
in `syncMessage`, the one human line the last run left. `syncError` and
`syncErrorAt` hold the last error text and when it was written; a later run
that ends `ok`, scheduled or record-triggered, clears them, and so does a
reconnect. The legacy `syncStatus` string stays beside the trait
with its own prefixes (`ok`, `ok (partial: …)`, `ok (capped: …)`,
`ok (deferred: …)`, `erroring: …`). `syncStreams` is declared because the trait
contracts it and written by nobody: GitHub is one function over one account.

**What this bundle does not do**: the sync writes nothing back (`submitreview`
is the one write). Deletes are not reconciled, because GitHub's search feed
carries no tombstones: a deleted issue stops updating and its mirror stands,
and a hydration read that 404s is counted as `unreachable` on `syncStatus`
rather than removing the row. There is no comments stream, so a `comment` row
exists only where an issue embeds a pinned comment, and a pull request carries
the diff counts and no commit, file or diff rows.

**Upgrading from version 12.** Version 21 installs nine more kinds: `team`,
`milestone`, `label`, `review`, `license`, `codeofconduct`, `issuetype`, `app`
and `comment`. `config` adds `apiBase`, a test-only override that refuses any
origin but `https://api.github.com` or a loopback host. `account` binds the core
`sync` trait beside `accountconfig` and adds `syncPaused`, `syncRequestedAt`,
`syncRequestedAck`, `syncState`, `syncMessage`, `lastSyncStartedAt`,
`lastSyncDurationMs`, `syncProgress`, `syncError`, `syncErrorAt`, `syncStreams`,
`syncPending` and `syncSkipped`; its `syncCursor` (one string) is now
`syncCursors` (a keyed `datetime` map, one entry per search stage), and its
`login` (a string) is now `user`, a reference at the `user` mirror. On the
mirrors `raw` is gone and every documented field has a typed home: `htmlURL` is
`htmlUrl`, `createdAt` is the temporal trait's `at`, `authorLogin` is the `user`
reference, `labels` is a list of references at `label`, `state` is an enum,
GitHub's `title` is `issueTitle` on `issue` and `pullRequestTitle` on
`pullrequest` (`title` is reserved on every record), and `pullrequest` carries
both `pullRequestId` and `issueId`. The function's `permissions.network` adds
`127.0.0.1` and `localhost`, and `triggers.yaml` adds `github-on-request`.

### Writing to GitHub

`submitreview` reviews one pull request as the connected user. It takes
`repository` (`owner/name`, a mirrored repository's `fullName`), `number`,
`event` (`approve` or `comment`), `body` (required for `comment`) and an
optional `account`, the `github/account` id whose token to spend, which may be
left out when one account carries a token. The token is the one the host
injects for the sync, and the `repo` scope that `enabledRepos`,
`enabledIssues` and `enabledPullRequests` ask for is what grants the write; an
account granted neither `repo` nor `public_repo` is refused before a request.
It answers the review's `id`, `state` (`APPROVED` or `COMMENTED`) and `url`,
and it writes no record: the review reaches the `review` mirror on the next
sync. GitHub stops listing a requested reviewer once they review, so the
`reviewed-by:` search is what reads back an approval by an owner who was only
asked to review ([issue #710](https://github.com/geoah/substrate/issues/710)).
A GitHub refusal (`422` for approving your own pull request, `404` for
a repository the grant cannot see) fails the call with GitHub's message.
Redirects are refused rather than followed, so the origin pin holds for the
one request made.

```bash
curl -X POST "$SUBSTRATE_SERVER/api/v1/substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fgithub%2Fsubmitreview/call" \
  -H "Authorization: Bearer $SUBSTRATE_TOKEN" -H 'Content-Type: application/json' \
  -d '{"input": {"repository": "octo-org/octo-repo", "number": 42, "event": "approve"}}'
```

## Linear

Package `providers.substrate.reamde.dev/linear`. A provider that mirrors one
Linear workspace in Linear's own shape: the organization, its teams and
members, the workflow states, labels and project statuses those teams define,
the projects and cycles work is planned into, and the issues, comments and
reactions in the account's window. It authenticates with a pasted personal API
key rather than a consent flow, so the bundle document declares no `oauth2`
block: the key is the `config` record's `apiKey`, sealed against read-back and
injected into the sync body alone, and the body refuses to send it anywhere
but `https://api.linear.app` or a loopback host whatever the config's
`apiBase` says. Read only, and nothing here ever writes back to Linear.

- **Kinds (13)**: `config` (the key and the pinned origin), `account` (the
  connection, its toggles and every watermark the sync keeps), and the mirrors
  `organization`, `team`, `user`, `workflowstate`, `issuelabel`,
  `projectstatus`, `project`, `cycle`, `issue`, `comment` and `reaction`.
- **Functions (1)**: `linearsync` walks the enabled stages in reference order
  and reads at most eight pages of Linear's API per invocation (50 rows a
  page, 25 for issues and for every nested connection), then parks what it did
  not finish on the account.
- **Triggers (3)**: `linear-on-connect` fires `linearsync` when an account
  carries a toggle and has no `lastSyncedAt`; `linear-scheduled` fires it
  hourly; `linear-on-request` fires it while `syncRequestedAt` differs from
  the `syncRequestedAck` the sync echoes back.
- **Mappings**: none. `user` and `issue` declare no person or task property:
  a mapping onto a person or a task is the declaration of the package that
  owns that target (record 0049), and it synthesises the subject slot when it
  installs (record 0096).

The two samples ship them as SUGGESTED MAPPINGS. `people` declares
`linearuserperson`, matching a member's `email` against a person's `emails`
and mapping `name`, `displayName` and the address; `tasks` declares
`linearissuetask`, matching an issue's `url` against a task's `url` and
mapping `issueTitle` onto the task's name beside the link. Add either
sample with this provider installed and its mapping lands; add it first and
the mapping is reported `waiting` for this package, and adding this
package afterwards is not enough on its own: add that sample again
([suggested mappings](bundles.md#suggested-mappings)). A projected task's
`status` is not mapped and cannot be: a state moves through its declared
transitions, never through a mapping
([0040](decisions/0040-the-four-occurrence-logs-say-done.md)), so the task the
mapping mints starts `open` and every move after that is yours. `name` and
`url` are sync's until you pin them, so retyping the heading keeps it and
Linear's next title lands only where you have not.

**Setting it up takes two records and no consent step.** Mint a personal API
key in Linear (Settings, Security & access, Personal API keys), paste it onto
a `config` record as `apiKey`, and leave `apiBase` empty: it is a
loopback-only test override and any other origin refuses to sync. Then create
an `account` with the toggles you want. `enabledWorkspace` mirrors the
organization, teams, members, workflow states, labels and project statuses,
and every other stage references those rows. `enabledProjects` mirrors the
projects and cycles. `enabledIssues` mirrors the issues in the window with
their labels, subscribers, comments and reactions. The account's own create is
what starts the first sync, and `lastSyncedAt` is the completion marker there
is. `syncFrequency` is `off`, `hourly` (the default) or `daily`; `syncPaused`
holds the schedule while it is true; stamping `syncRequestedAt` asks for a run
now whatever the cadence says. `backfillDepth` (`none`, `last14d`, `last30d`
by default, `last90d`, `last1y`, `all`) bounds the first issues walk only, by
the issue's own `updatedAt`, and `none` means from that first run's start
forward.

**The walk is nine stages in reference order**, so a row is never written
before the rows it points at: `viewer`, `organization` (with its project
statuses), `teams`, `users`, `workflowstates`, `labels`, `projects`, `cycles`,
`issues`. The `viewer` stage is not optional: it writes the account's `user`
reference, and the `organization` stage writes its `organization` reference.
Only the issues stage is incremental. It keeps a watermark in the account's
`syncCursors`, walks `updatedAt` order behind it with a 15-minute overlap, and
stamps the run-start instant when it drains. The other stages are a few
hundred rows each and are walked whole every sync, which keeps a renamed team,
a restored label and a reopened cycle correct without a tombstone protocol.
Every root stage connection is read with `includeArchived: true` (the nested
`labels`, `subscribers` and `comments` reads inside an issue are not), and the
users stage adds `includeDisabled: true`, so an archived label or a member who
left stays a reference that resolves.

**One invocation stops at eight pages**, or sooner: a round ends once the
time it has spent plus the 30-second HTTP timeout reaches its 35-second drain
budget, so it never starts a page the function's `PT60S` deadline could kill
mid-write. What it stopped on is parked in the account's `syncPending`: the
stage, its page number, its Linear page cursor and its floor, because the engine
drops a paged checkpoint when it bounds a drain. An account with a parked
walk reports itself due whatever `syncFrequency` says, so the hourly tick is
also the continuation and a cold workspace converges over consecutive ticks
instead of restarting. `lastSyncedAt` marks the attempt finished either way;
`lastCompletedAt` moves only when a walk ran out of work, and only that
decides whether the next walk is cold. A failing run leaves the parked walk
in place, so the next one resumes on the page that failed rather than from
page one.

**The account reports the run.** It binds the core `sync` trait, so
`syncState` is one of `never`, `running`, `ok`, `erroring` and `throttled`,
`syncMessage` is the one line the last run left, `syncError` and `syncErrorAt`
hold the last error until a newer one replaces it or a later run ends `ok`, and `syncProgress` is
`{phase, done, total, pending}` over the stage walk, written at every park so
a cold walk shows a phase that moves. Linear is one stream, so `syncStreams`
is declared and written by nobody and `syncRequestedAck` alone answers a
request. A rate limit reads `throttled` rather than `erroring`: the 429, or
the `RATELIMITED` extension Linear serves inside an HTTP 400, lands on
`retryNotBefore`, and no entry path makes a request before that instant. The
legacy `syncStatus` string stays beside the trait, reading `ok`,
`ok (deferred: issues x1)` while a walk is parked, or `erroring: <reason>`.

**What it does not do.** There is no writeback. Deletes are not reconciled:
Linear's connections carry no tombstones and the sync runs no mark-and-sweep,
so an issue deleted upstream keeps its mirror, and `trashed` and `archivedAt`
cover the two states Linear itself models. An unassignment IS reconciled,
because every payload is authoritative and a selected field returned null is a
clear: the next walk over that issue writes `assignee` back to null.
Initiatives, documents, templates, project milestones, project updates,
attachments and issue relations are not mirrored, and each relation at one is
the API's own id with the scope boundary in its description. A nested
connection is written whole or not at all, so an `issue.labels` page that says
`hasNextPage` leaves the property alone and says
`ok (short: issue.labels past 25)` on the status.

**Upgrading from version 14.** Version 15 adds eight mirrors to the five kinds
version 14 declared, taking the closure to 13: `organization`,
`workflowstate`, `issuelabel`, `projectstatus`, `project`, `cycle`, `comment`
and `reaction`. The function `issuessync` is renamed `linearsync`. The
triggers `linear-issues-on-connect` and `linear-issues-scheduled` are renamed
`linear-on-connect` and `linear-scheduled`, and `linear-on-request` is new.
The bundle document drops its `oauth2` block and the `read` scope with it: the
`config` record now holds `apiKey` and `apiBase` instead of an OAuth client,
and the bundle's one input is `connector`. On `issue`, `assigneeEmail` is
removed and `assignee` is a reference at `linear/user`, and the heading is
`issueTitle`. On `account`, `tokenRef`, `tokenStatus` and `grantedScopes` stay
declared but dormant, the viewer and the workspace are the `user` and
`organization` references (there is no `email` property), and the core `sync`
trait adds `syncPaused`, `syncState`, `syncMessage`, `syncProgress`,
`syncError`, `syncErrorAt`, `syncStreams`, `lastSyncStartedAt` and
`lastSyncDurationMs`. The `people` sample drops `linearissueperson`: the
assignee is a reference at `linear/user`, so a repository reaches the person
through `linearuserperson` and the user mirror.

## WHOOP

Package `providers.substrate.reamde.dev/whoop`. An OAuth provider
that mirrors one WHOOP member's cycles, recoveries, sleeps and workouts from
the WHOOP v2 API at `https://api.prod.whoop.com/developer`. Read only: nothing
in this closure writes back to WHOOP. The bundle's `oauth2` block carries the
endpoints and the toggle-to-scope map, so each consent requests the union the
account's enabled toggles derive: `read:cycles` for `enabledCycles`,
`read:recovery`, `read:cycles` and `read:sleep` for `enabledRecovery` (a
recovery webhook names a sleep, which `whoopwebhook` reads for its cycle),
`read:sleep`, `read:workout`, `read:profile` with `read:body_measurement` for
`enabledProfile`, and `read:profile` with `offline` on every toggle.

- **Kinds (7)**: `config` (the WHOOP OAuth app), `account` (the connection,
  and every cursor in the closure), and the mirrors `user` (the member),
  `cycle` (WHOOP's physiological day, from one sleep onset to the next,
  which WHOOP scores strain over), `recovery` (the verdict on one cycle), `sleep` (a night or a nap, which WHOOP tells apart
  with `nap`) and `workout` (a recorded activity).
- **Functions (3)**: `whoopsync` reads the member's profile and body
  measurement, then walks `/v2/cycle`, `/v2/recovery`, `/v2/activity/sleep`
  and `/v2/activity/workout` in that order (cycles first, because a recovery
  and a sleep reference a cycle). One invocation asks for one page of 25
  records and hands its checkpoint back; a page that drains its collection
  lets the same invocation start the next while its 40-second budget lasts.
  `whoopwebhook` takes one webhook WHOOP posts and rewrites or deletes the one
  mirror row it names. `adaptwhoop` is the adapter
  ([WHOOP to health](#whoop-to-health)).
- **Triggers (5)**: `whoop-on-connect` fires `whoopsync` the first time an
  account is connected, has a toggle on and has no `lastSyncedAt`;
  `whoop-on-request` fires it while `syncRequestedAt` and `syncRequestedAck`
  disagree; `whoop-scheduled` fires it hourly, and the body syncs the
  accounts due by their own `syncFrequency`. `whoop-webhook` is the webhook
  endpoint, declares WHOOP's signature, and fires `whoopwebhook`.
  `whoop-to-health` fires `adaptwhoop`.
- **Mappings**: none shipped. The mirrors describe one member: `user` is that
  member's row, keyed on WHOOP's `user_id`, and `account.user` points at it.
  The `people` sample ships `googlecontactperson`, `googleaddressperson`,
  `githubuserperson` and `linearuserperson` and `tasks` ships
  `linearissuetask`; none maps a WHOOP kind.

**Seven scopes to enable on the WHOOP app**: `read:profile`,
`read:body_measurement`, `read:cycles`, `read:recovery`, `read:sleep`,
`read:workout` and `offline`. `offline` is what mints the refresh token, and
`read:profile` is what lets the facility read the connected member's address
off `GET /v2/user/profile/basic` into the account's `email`. `grantedScopes`
records what the last consent granted, so switching on a toggle whose scope is
not in it needs a reconnect. The `config` record holds the client id, the
sealed client secret and `apiBase`; the sync refuses to send the bearer
anywhere but `https://api.prod.whoop.com` or a loopback host.

**The five toggles choose what the walk reads.** `enabledProfile` fills the
`user` row from `GET /v2/user/profile/basic` and
`GET /v2/user/measurement/body`, the second only while `read:body_measurement`
is in `grantedScopes`. `enabledCycles`, `enabledRecovery`, `enabledSleep` and
`enabledWorkouts` each add their collection. `backfillDepth` bounds the first
window of each collection and nothing else: `none` reads from the run's own
start, `last2d`, `last30d` (the default), `last90d` and `last1y` reach that far
back from the clock of the run that computes them, and `all` reads from
`2015-01-01T00:00:00Z`, a fixed pre-API epoch that stands in for unbounded.
`syncFrequency` is `off`, `hourly` (the default) or `daily`, and the hourly
schedule passes over an account whose `lastSyncedAt` is newer than that.
`syncRequestedAt` is "sync now": stamp it and the next run acts whatever the
cadence says, then echoes the value into `syncRequestedAck`. `syncPaused` stops
the account on every path, the schedule included.

**Windows.** WHOOP's v2 API has no incremental cursor, so each collection is
read over a `[start, end]` window. The sync sends `start` and no
`end`, because WHOOP defaults `end` to now. A collection's first window starts
where `backfillDepth` says, and that floor is banked in `account.syncFloors`
until the collection drains, so a cold walk cut off part way resumes the window
it began rather than a newer one. Every later window starts at the collection's
own `account.syncCursors` entry less 48 hours, because WHOOP re-scores a cycle,
a recovery and a sleep for hours after the record first appears; every row id
is composed from WHOOP's own id, so the overlap converges instead of
duplicating. A collection that drains banks the instant its walk began as its
cursor, not the finishing invocation's clock.

**The account reports the run.** It binds core's `sync` trait
([connections](bundles.md#connections)): `syncState` is `never`, `running`,
`ok`, `erroring` or `throttled`, `syncMessage` is the one human line,
`syncProgress` is `{phase, done, total, pending}` counted in collections, and
`syncError` with `syncErrorAt` holds the last failure. `lastSyncedAt` marks the
last attempt either way; `lastCompletedAt` is written only by a walk that ran
out of work with nothing skipped and nothing abandoned. The older `syncStatus`
string stays beside them (`ok`, `ok (N skipped)`, `ok (M pending)`,
`erroring: <reason>`). A 429
puts WHOOP's `Retry-After` instant on `retryNotBefore` and reads `throttled`
rather than `erroring`; every entry path refuses to start before it. A
malformed record is skipped and counted, and a 401, a 403 or any other 4xx that
is not 408 or 429 abandons that collection for the run. `syncStreams` is
declared and left unwritten: the four collections are one function, one queue
and one outcome.

**WHOOP's own units, WHOOP's own names.** Energy is kilojoules
(`score.kilojoule` on `cycle` and `workout`), distance and height are metres
(`user.heightMeter`, `score.distanceMeter`, `score.altitudeGainMeter`), and
every duration is milliseconds (`score.stageSummary`, `score.sleepNeeded`,
`score.zoneDurations`): kcal and a total-asleep sum are the reader's
arithmetic. The one derived value is `cycle.day`, the date the WHOOP app files
a cycle under, which the API does not send: the day its member woke into,
taken as `start` at `timezoneOffset` moved 12 hours on. A cycle's title reads
it ("Cycle 2026-10-21"). `scoreState` is an enum of `scored`, `pendingscore` and
`unscorable`, each labelled with WHOOP's own spelling, and `score` is present
only where `scoreState` is `scored`. `cycle`, `sleep` and `workout` bind
`temporal(range)`, so `at` is the record's `start` and `endsAt` its `end`; the
current cycle has no `end` and so no `endsAt`. `recovery` binds
`temporal(point)` at `created_at`, and `user` binds no temporal trait.
`sleep.sleepId` and `workout.workoutId` are v2 UUID strings, each carrying the
retired v1 integer beside it as `v1Id`; `cycle.cycleId` and `user.userId` are
integers; a v2 recovery has no id of its own, so its row is keyed on the cycle
it scores and keeps that cycle's `cycleId`, which is what the sync reads it
back by when no cycle row exists. The references are `recovery.cycle`, `recovery.sleep`,
`sleep.cycle`, and `user` and `account` on every mirror.

**Revisions and deletions.** WHOOP's `updated_at` is the only revision an
object has: the sync and the webhook never write a payload whose
`updated_at` is older than the stored row's `updatedAt`, and a payload equal
to the stored row changes nothing, so re-reading a page is silent and a
rescored cycle is rewritten. Each write is made under the version of the row
it was compared with: if another run or a webhook delivery wrote or deleted
the row in between, the write is refused as a conflict and retried against
the row as it now stands. A page can be read before a deletion lands, so a
page record whose row is deleted is not written from the page: the sync reads
the row, then the object by id, and writes the object over the deleted row
only when WHOOP still has it. A deleted object just stops appearing in its
collection. When a collection that already has a cursor drains, `whoopsync`
reads back by id each row the mirror holds in that run's window (the 48
hours before the cursor, and later) that the walk did not see: a `404`
deletes the row, and any other answer keeps it. The collection's cursor
moves only once every read-back has answered, so a `429` part-way leaves the
window to the next run. A first sync reads nothing back, and a deletion
older than the window reaches the mirror only through the webhook.

**Webhooks.** WHOOP posts `{user_id, id, type, trace_id}` to one URL per WHOOP
app when a sleep, a recovery or a workout is written or deleted; it sends no
event for a cycle or the member. To receive them, set the app's webhook URL
in WHOOP's developer dashboard to
`https://<your-substrate-host>/webhooks/<authority>/whoop-webhook` with model
version v2. `substratectl trigger status` prints the path in its `WEBHOOK`
column.

The `whoop-webhook` trigger declares WHOOP's signature: `X-WHOOP-Signature`
is base64(HMAC-SHA256(client secret, `X-WHOOP-Signature-Timestamp` + raw
body)), and the server checks it against the `config` record's client secret
before it stores the request
([webhook signatures](functions.md#webhook-signatures)). The secret never
reaches a function. A delivery whose signature is missing or does not match,
or whose timestamp is more than five minutes from when the server received
it, is answered `404` and leaves nothing behind: the trigger carries no key,
so a refusal gets the answer a trigger that does not exist gets. The trigger
ships enabled because the check fails closed: until the `config` record holds
the client secret, every delivery is refused the same way. A verified event is
matched to every account whose `account.user` is the member row for its
`user_id`, which the first sync writes, and each acts on it under its own
pause, toggles and token. `sleep.updated` and `workout.updated`
read the object by id and rewrite its row; a create arrives as `.updated`.
`recovery.updated` carries the sleep's id, so the body reads that sleep for
its `cycle_id` and then `GET /v2/cycle/{cycle_id}/recovery`. A `404` on any
of those reads deletes the row. `sleep.deleted` and `workout.deleted` delete
the row the id names, and `recovery.deleted` deletes the recovery whose
`sleep` reference is the named sleep. The body reads each row before it asks
WHOOP and writes it under that version, so a sync or another delivery that
writes or deletes the row after that read fails the delivery as a conflict,
and the retry reads again. A paused account drops every event, and a toggle
that is off drops an update. An update the body cannot read now (a `429`, a
`5xx`, no answer, a missing token, a `retryNotBefore` still in the future, or
a `401` or `403`) marks the rows the event names with `refreshRequestedAt`,
and the next sync after the hold reads each marked row back by id, whatever
its age, and clears the mark. A `429` also sets the account's
`retryNotBefore` from its `Retry-After`, so later deliveries mark instead of
asking and the sync waits for it. An update for an object the mirror holds no
row for cannot be marked: on a transient answer the delivery fails, so the
request is kept, retried and then parked for a retry by hand; on a `401` or
`403` it is dropped, and the output's `skipped` names the reason. A recovery
event needs a recovery row to mark: its sleep row is marked too, but a sync
reads a marked sleep back without its recovery. When one account of the
member must keep the request and another finished, the finished account's
rows commit and the parked delivery names only the accounts left to retry.
An account connected with recoveries on before
`enabledRecovery` requested `read:sleep` has its `recovery.updated` events
marked this way until it reconnects. A deletion needs no read and is applied
whatever the toggles say.

**What it does not do.** No writeback, and no mirror carries a `json` blob, a
sync cursor or a page token. There is no `sport` kind: `workout.sportName` is
the API's string and `workout.sportId` its deprecated integer, neither looked
up from the other, and a workout names no cycle because v2 states none. WHOOP's
documented revocation is an OAuth-authenticated `DELETE /v2/user/access`, a
shape the facility cannot speak, so the bundle declares no
`revocationEndpoint`: deleting the account tears down the stored credential,
and the grant itself is revoked by hand in the WHOOP app (App & Privacy,
connected apps).

**Upgrading from version 9.** Version 11 adds the `user` and `cycle` kinds and
the `whoop-on-request` trigger, and reads WHOOP's v2 API. `recovery.cycleId`, a
string, is now `recovery.cycle`, a reference at a `cycle` row; `recovery.sleep`
and `sleep.cycle` are references v2 states on the record; every mirror gains a
`user` reference and the account gains `account.user`. `sleep`'s and
`workout`'s `start` and `end` properties are now the `temporal(range)` trait's
`at` and `endsAt`, `workout.sport` is now `sportName` and `sportId`, and
`hrvMs` is now `score.hrvRmssdMilli`. Version 11 declares no `raw: json` and
none of version 9's derived properties: `recovery.date`, `workout.calories` and
`sleep.durations.asleepMs` are gone. The account adds the `enabledProfile` and
`enabledCycles` toggles for the two new collections, and binds the core `sync`
trait beside its own bookkeeping: `syncPaused`, `syncState`, `syncMessage`,
`syncProgress`, `syncError`, `syncErrorAt`, `lastSyncStartedAt`,
`lastSyncDurationMs` and `syncStreams`.

### WHOOP to health

The provider's adapter turns its mirror rows into
[observations](observations.md) and the `health` catalogue's sleeps and
workouts, all under `substrate.reamde.dev`. It ships in the provider's
package since its version 25 and replaces the `healthwhoop` sample
([0192](decisions/0192-observations-is-seeded-and-the-well-known-catalogues-are-first-party-packages.md)).
WHOOP sends scored summaries, never raw samples, so it writes no traces. Its
outputs are read-only to the owner: each delivery and replay rewrites them,
so a correction is the owner's own record from a source ranked above WHOOP
([correcting a value](observations.md#correcting-a-value-an-adapter-wrote)).

- **Writes**: `observations/observation`, `observations/source`,
  `health/sleep` and `health/workout`, all under `substrate.reamde.dev`.
- **Metrics (3)**: WHOOP's own scores, `whoop/recovery`,
  `whoop/strain` and `whoop/sleep_performance`, as `metric`
  records in `kinds/providers.substrate.reamde.dev/whoop/metrics.yaml`.
  No other vendor reports them, so the provider ships them rather than the
  `health` catalogue.
- **Function**: `adaptwhoop` rebuilds every record one mirror row
  implies and hands the set to `host.observed.reconcile`, which writes what
  changed and deletes the records naming that row in `origin` that it no
  longer implies. A deleted mirror row implies nothing, so its records go with
  it. A sleep delivery rebuilds the recoveries that name the sleep, because
  a recovery's records span its night, and a cycle delivery rebuilds the
  cycle's recoveries whose sleep row is absent.
- **Trigger**: `whoop-to-health` fires `adaptwhoop` on every
  create, update and delete of a WHOOP `cycle`, `recovery`, `sleep` or
  `workout` row. It declares `fromStart`, so the install creates it with its
  cursor at the changelog's start and the rows the mirror held before are
  converted without a replay by hand. Delivering a row already
  converted writes nothing.
- **Views (2)**: [record views](console.md#record-views) in
  `kinds/providers.substrate.reamde.dev/whoop/views.yaml`, at ids under the
  provider's authority. `providers.substrate.reamde.dev/whoop/cycle`, on
  the provider's `providers.substrate.reamde.dev/whoop/cycle` kind, shows
  the cycle's
  recovery, strain and sleep performance as dials in WHOOP's published
  bands, its energy and heart rate, the night's heart rate variability,
  resting heart rate, respiratory rate, blood oxygen and skin temperature
  against the 30 nights before it, the stage totals, the scores' last 30
  days and the workouts inside the cycle. A cycle with no end yet reads up
  to now. `providers.substrate.reamde.dev/whoop/sleep`, on
  `substrate.reamde.dev/health/sleep`, adds WHOOP's scores for the night
  beside the `health` catalogue's own view.

| WHOOP field | Written as | Form | Unit |
| --- | --- | --- | --- |
| recovery `recoveryScore` | `whoop/recovery` | summary, `vendor`, period `sleep`, over the night it scores | `percent` |
| recovery `hrvRmssdMilli` | `health/hrv_rmssd` | summary, `vendor`, period `sleep`, over the night it scores | `ms` |
| recovery `restingHeartRate` | `health/resting_heart_rate` | summary, `vendor`, period `sleep`, over the night it scores | `1/min` |
| recovery `spo2Percentage` | `health/spo2` | summary, `vendor`, period `sleep`, over the night it scores | `percent` |
| recovery `skinTempCelsius` | `health/skin_temperature` | summary, `vendor`, period `sleep`, over the night it scores | `Cel` |
| cycle `strain` | `whoop/strain` | summary, `vendor`, period `cycle` | `score` |
| cycle `kilojoule` | `health/energy_expended` | amount | `kJ`, never converted |
| cycle `averageHeartRate`, `maxHeartRate` | `health/heart_rate` | summary, `avg` and `max`, period `cycle` | `1/min` |
| workout `averageHeartRate`, `maxHeartRate` | `health/heart_rate`, channel `workout` | summary, `avg` and `max`, period `workout`, over the workout's span | `1/min` |
| sleep stage totals (awake, light, slow wave, REM) | `health/sleep_stage`, `code` `awake`, `light`, `deep`, `rem` | amount over the sleep's span | `min` |
| sleep `sleepPerformancePercentage` | `whoop/sleep_performance` | summary, `vendor`, period `sleep` | `percent` |
| sleep `respiratoryRate` | `health/respiratory_rate` | summary, `vendor`, period `sleep` | `1/min` |
| sleep | `health/sleep`: `name` (`Night of Tue 6 Oct` by the evening before the morning it ended, `Nap, Sun 27 Sep 14:20` by its local start), span, `isNap` (WHOOP's `nap`), `timeInBed`, the four stage durations, `timeAsleep` (light, deep and REM together), `efficiency` (WHOOP's own), `respiratoryRate`, `disturbances`, `scores.sleepPerformance` and `scores.sleepConsistency`; WHOOP sends no latency | | |
| workout | `health/workout`: `name` (`Running, Sat 10 Oct 07:08`, the sport and the local start, `Workout` for `other`), span, `sport` (WHOOP's `sportName` mapped onto the workout code set, `other` where it has no value, so `weightlifting` is `strength` and `padel` is `other`) and `sportSource` (the `sportName` itself), `duration`, `distance`, `totalEnergy` (kJ, resting and active together), `averageHeartRate`, `maxHeartRate`, `elevationGain`, `strain`, `zoneDurations` `zone0` to `zone5` | | |

**Ids and spans.** Every id is composed from WHOOP's own identifiers, read off
the mirror row: `whoop/<account record id>/<cycle id>/recovery` (and `hrv`,
`resting_heart_rate`, `spo2`, `skin_temperature`, `strain`, `energy`),
`whoop/<account>/<sleep id>/sleep`, `.../<sleep id>/stage/<code>`,
`.../<sleep id>/sleep_performance` and `respiratory_rate`, and
`whoop/<account>/<workout id>/workout`; the heart rate summaries are
`heart_rate_avg` and `heart_rate_max` under the cycle id or the workout id.
An id that would be longer than 128 characters, which a long account id
causes, is replaced whole by its hash (`host.observed.record_id`). A
cycle's observations span the cycle and carry its id in `periodId`, so two
cycles on one date stay two; a workout's heart rate spans the workout and
carries the workout id. The current cycle has no end yet, so its span ends
at the cycle's `updatedAt` and moves as WHOOP rescores it.
A recovery's observations measure the night the recovery scores: they span
the sleep the recovery names and carry the sleep's id in `periodId`, as the
night's sleep performance and respiratory rate do. Their metrics declare
`bucketPlace` `end`, so a day read puts them on the wake day with no
`bucket.place`, the way it places any nightly summary, and a records-mode
window over the
WHOOP night holds them. A recovery whose sleep row is absent (sleeps toggled
off, or the sleep in a later page) spans its cycle with `period` `cycle`
until the sleep row lands; one whose cycle row is absent too writes nothing.
A cycle runs from one sleep onset to the next, so a cycle's `at` is the
evening the member fell asleep, and `place` `start` files its strain and
energy under that evening's date.
Every record carries `origin` (the mirror row), `revision` (WHOOP's
`updated_at` in seconds since the epoch, for a recovery the later of its own
and its sleep's) and the UTC offset WHOOP recorded. While WHOOP is still
calibrating the member, the recovery score is written with `quality:
estimated`. The source is `whoop/<account record id>`, class `watch`, pointing
at the WHOOP account: the API names no hardware model.

**A stage total spans the whole sleep.** WHOOP reports the minutes in each
stage, not when each stage happened, so each total is one amount with its
stage in `code` beside its minutes in `value`, over the sleep's span. WHOOP's
`totalInBedTimeMilli` is every stage together, so it is the sleep's
`timeInBed` and never an `in_bed` total, which would count the night twice.

**Heart rate.** WHOOP's API has no heart rate samples, only each scored
cycle's and workout's average and maximum. Each is a `summary` with the
statistic it is, `avg` or `max`, not `vendor`. An aggregate read with `from:
summaries` or `prefer-raw` reads one statistic per row, so it names WHOOP's
with `filter.properties.statistic` (`avg` reads the averages beside the other
sources' average summaries) or splits them with `groupBy: ["statistic"]`; a
read that would pool both is refused. A raw read takes gauges alone and
shows no WHOOP heart rate. A workout's two are on the `workout` channel: the
`avg` reducer over summaries is the plain mean of the values in a bucket, so
on one stream a day's average would mix the cycle's with the run's. Group by
`channel` to read the two apart, or filter `channel` with `exists: false`
for the cycles alone.

**Skipped.** A field no metric and no health property holds is counted in the
function's output and not written: a sleep's `sleepNeeded`,
`totalNoDataTimeMilli` and `sleepCycleCount`, and a workout's
`percentRecorded` and `altitudeChangeMeter`. A cycle's `step_count` never
reaches the mirror.

## Synci

Package `providers.substrate.reamde.dev/synci`. It mirrors a person's bank
connections, accounts, balances and transactions from
[Synci](https://synci.io), which reaches UK and European banks through open
banking, and writes them into the
[`banking` catalogue](builtin-kinds.md#substratereamdedevbanking-a-well-known-catalogue),
which adding it adds first. Read only: nothing here moves money or writes to a
bank.

- **Kinds (6)**: `config` (the Synci credentials), `account` (one Synci user,
  and every cursor in the closure), and the mirrors `connection`,
  `financialaccount`, `balance` and `transaction`.
- **Functions (4)**: `synciportal` registers the person with Synci and answers
  a link to its hosted page for connecting a bank, good once and for ten
  minutes; `syncisync` walks the enabled streams a page at a time, reading
  each account whole until Synci holds its full history;
  `synciwebhook` queues a sync when Synci says something changed; `adaptsynci`
  writes one mirror row into `banking`.
- **Triggers (5)**: `synci-on-connect`, `synci-on-request` and
  `synci-scheduled` fire `syncisync`, `synci-to-banking` fires `adaptsynci`,
  and `synci-webhook` is the webhook endpoint. It ships off: the scheduled
  sync reads everything without it, and Synci signs no timestamp, so a server
  with [required webhook authentication](operations.md#webhook-authentication)
  refuses to enable it. Its signing secret is a record the owner adds,
  `webhooks/synci`, which no function is handed.
- **Mappings**: none shipped.

`fullSyncRequestedAt` on the `account` reads every account again from the start
of its backfill depth. The credentials are either a Synci Managed App's `clientId` and
`clientSecret`, or a personal access token in `apiToken`. They go only to
`https://api.synci.io` or a loopback host, through an opener that refuses
redirects. The
[bundle's README](../kinds/providers.substrate.reamde.dev/synci/README.md)
says how to set up either, what a sync reads and deletes, how the walk meets
Synci's limits and how a transaction finds its counterparty or its other side.

## Notion

Package `providers.substrate.reamde.dev/notion`. A provider that mirrors one
Notion workspace: its people, the pages and data sources shared with the
connection its token belongs to, the databases those data sources hang off, and
the blocks the pages are made of. It is authorized by an internal token
(`ntn_…`, the one a workspace owner mints in Notion's settings) pasted onto
the `config` record's `integrationToken` rather than by OAuth: an internal
token has no consent flow, and Notion's public OAuth exchange authenticates
with HTTP Basic, which the host facility does not speak. The token is
origin-pinned. The sync body refuses to send it anywhere but
`https://api.notion.com` or a loopback host, and `api.notion.com`, `127.0.0.1`
and `localhost` are the only entries in the function's `network` permission.
Read only: nothing here writes back to Notion.

- **Kinds (8)**: `config` (the pasted token and the API origin it may reach),
  `account` (one connected workspace: the owner's toggles, the cursors and the
  backlog), the mirrors `user` (a Notion person or bot), `page` (a page, which
  is also how Notion models a row of a data source), `datasource` (a database's
  schema and the set its rows belong to), `database` (the container its data
  sources hang off), `block` (one piece of a page's content: one kind carrying
  34 block-type payload properties), and `pagesync` (connector state, where the
  block walk of one page got to).
- **Functions (1)**: `notionsync` does one page of one walk per invocation,
  writes the rows that page produced, checkpoints its cursor and its backlog on
  the account, and hands the drain back to the engine.
- **Triggers (3)**: `notion-on-connect` fires when an `account` carries
  `enabledPages` true and no `lastSyncedAt`; `notion-on-request` fires while
  `syncRequestedAt` differs from `syncRequestedAck`; `notion-scheduled` fires
  hourly.
- **Mappings**: none shipped. The `people` sample ships `googlecontactperson`,
  `googleaddressperson`, `githubuserperson` and `linearuserperson`, and `tasks`
  ships `linearissuetask`; none of the five reads a Notion kind. `user` is the
  kind a repository maps onto its own people, and `user.person.email` is the
  address such a mapping probes.

Setting it up takes two steps in Notion. Mint an internal token (Settings,
Connections, Develop or manage) with read capabilities (the user-email one
included, or `user.person.email` stays absent; without any user-information
capability the roster is skipped and counted as not read, and only the
authors the pages name land, as thin rows), and paste it onto the `config`
record. Then SHARE each top-level page, database or teamspace with the
connection that token belongs to: `/v1/search` returns only what has been
shared with that connection, so an unshared page is invisible to the sync
rather than refused. Leave the config's `apiBase` empty. It takes a loopback
origin as a test seam and nothing else.

The `account` record carries the owner's settings. `enabledPages` syncs the
workspace roster, the pages, the data sources and the databases, as one toggle:
a page is meaningless without the person who wrote it and the data source it is
a row of. `enabledBlocks` also walks each page's block tree; it is off by
default, because it costs at least one call per page. `syncFrequency` is `off`,
`hourly` (the default) or `daily`, and `syncPaused` stops every path, the hourly
tick included. Stamp `syncRequestedAt` with the current time to sync now,
whatever the cadence says.

**`backfillDepth` is a floor on `last_edited_time`, and it is anchored.** `all`
is NO floor, `none` is the start of the run that set it, and `last30d`,
`last90d` (the default) and `last1y` are that many days before the run that
computed the floor. The floor is stored in `account.syncCursors` beside the
depth that produced it (`floorDepth`), so the same depth keeps its floor for
ever while a changed depth recomputes once and re-anchors. That is what makes a
widened depth reach the walk: `all` stores the depth and no floor, and so clears
a narrower floor an earlier depth left behind.

**The walk is five stages, in order.** `me` reads `GET /v1/users/me` and stamps
`account.user`. `users` pages the roster. `search` makes one descending walk
over `POST /v1/search`, sorted by `last_edited_time`, which returns pages and
data sources together. `databases` makes an addressed `GET /v1/databases/{id}`
for every database a data source named, because search never returns one.
`blocks` pages `GET /v1/blocks/{id}/children` for each queued page and recurses
three levels, stopping at a `child_page` or `child_database` (the search walk
reaches that page on its own). `enabledPages` off drops the `users`, `search`
and `databases` stages; `enabledBlocks` off drops `blocks`. Every call carries
`Notion-Version: 2025-09-03`, the data-source model: under the older 2022-06-28
pin a database that grows a second data source disappears from `/v1/search`
entirely, and the mirror would lose whole databases.

**One invocation does one page of one walk**, 100 objects for search and the
roster, 100 children for one block level, and the hydrating stages check a
40-second wall-clock budget against the function's PT60S deadline. The engine
bounds a whole drain at 512 invocations and two minutes, which a cold walk of a
large workspace does not fit, so the body checkpoints as it goes: the search and
roster cursors land in `account.syncCursors`, the databases and blocks backlogs
in `account.syncPending`, and each page's own block cursor on its `pagesync`
row, where a page of blocks cannot bump the mirrored page's version. An account
carrying pending work reports itself due whatever `syncFrequency` says, so the
hourly tick is also the continuation, and a round that starts with a backlog
runs no search: it is hydration until the queue is clear.

**A delta run short-circuits twice.** The search walk descends by
`last_edited_time` and breaks at the first object below the floor, so a narrow
`backfillDepth` never scans the whole workspace; where the first page of the
walk stops on its first item the status says
`ok (backfill window admitted nothing: floor …, newest object …)` rather than a
bare zero. A page's block tree is skipped when its `pagesync.blocksEditedTime`
is at or past the page's `last_edited_time`, its `blocksCursor` is absent and
its `blocksStatus` is `ok`: Notion bumps a page's instant for any edit anywhere
in it, so nothing has changed to re-read. The sync never calls
`GET /v1/pages/{id}` or `GET /v1/data_sources/{id}`: search returns the same
object.

**The account binds core's `sync` trait, so its health reads like every other
connection's** ([connections](bundles.md#connections)). `syncState` is `ok` only
where the drain ran out of work, `running` while a round left a backlog behind,
`throttled` where Notion answered 429 (the instant from its `Retry-After` lands
on `retryNotBefore` and holds every path, "sync now" included, until it passes),
and `erroring` on a failure, which also writes `syncError` and `syncErrorAt`.
`syncMessage` is the one human line, the sentence the older `syncStatus` carries
without its `erroring:` prefix; both truncate at 400 characters. `syncProgress`
is `{phase, done, total, pending}` over the run's own queue. `syncStreams` is
declared and left unwritten: one function walks one workspace as one stream. A
database or page Notion refuses permanently (`object_not_found`,
`restricted_resource`) is counted on the status as `could not read N:` with
the first few named and why, and a block failure lands on that page's own
`pagesync.blocksStatus`, so one unreadable page never stops the rest.

**What it does not do.** No writeback. No comments: the closure declares no
comment kind, and the `comment_id` a block mention carries stays a string. No
deletion reconciliation: `/v1/search` never returns a trashed page, so a page
deleted in Notion stops appearing and nothing removes its mirror. No workspace
kind, because Notion publishes no workspace resource; the workspace's name and
id arrive on the token's own `bot` object. The `accountconfig` trait's
`tokenRef`, `tokenStatus` and `grantedScopes` are declared and stay unwritten,
since no OAuth flow runs here.

**Upgrading from version 9.** Version 11 installs eight kinds where 9 installed
four: `user`, `datasource`, `block` and `pagesync` are new. The sync function is
renamed from `workspacesync` to `notionsync`, and the trigger
`notion-on-request` joins `notion-on-connect` and `notion-scheduled`. `database`
changed role: version 9 wrote one `database` row per data source, and version 11
writes the schema and the rows on `datasource` and keeps `database` for the
container that data source names. The `page` kind no longer declares `content`
or `pendingParent`: block text lives on `block` rows, and a parent is a
reference composed from the id the payload carries. On the account,
`enabledDatabases` is gone and `enabledBlocks` is new, and the kind binds the
core `sync` trait beside `accountconfig`: `syncRequestedAt`, `syncRequestedAck`
and `lastSyncedAt` keep the names and datatypes they already had, and
`syncPaused`, `syncState`, `syncMessage`, `lastSyncStartedAt`,
`lastSyncDurationMs`, `syncProgress`, `syncError`, `syncErrorAt` and
`syncStreams` are new. Version 9 synced one account per repository and stamped
the rest `ignored: duplicate account`; version 11 syncs every enabled account
that is due.

## Beeper

Package `providers.substrate.reamde.dev/beeper`. A provider that mirrors one
machine's Beeper inbox: the networks it bridges, the logins on them, the
people, the chats and the messages in them. It authenticates with a token
pasted onto a `config` record and declares no `oauth2` block, because Beeper
Desktop serves its own OAuth flow on loopback and the host facility has no
browser to send anywhere. The sync uses GET and downloads no media.
Seven functions write to Beeper, each only when it is called.

- **Kinds (9)**: `config`, `account`, and the mirrors `bridge` (one network
  this Beeper can run), `chataccount` (one login on one bridged network),
  `user` (one person Beeper knows, keyed on a Matrix MXID), `label` (one label
  the owner puts on a chat), `chat` (one conversation, whose id is a Matrix
  room id) and `message` (one message, `timestamp` bound as its instant),
  beside the state kind `chatsync` (this connector's cursors for one chat).
The optional [socket bridge](../cmd/beeper-socket/README.md) refreshes
individual chats through a keyed webhook on `messagessync`. It runs alongside
the history walk and uses the same chat, message and sender records.

- **Functions (8)**: the history walk in `messagessync` makes at most one
  Beeper HTTP call per invocation and pages through eight phases:
  `info`, `accounts`, `bridges`, `labels`, `contacts`, `chats`, `whole` (the
  authoritative `GET /v1/chats/{id}` read, with `maxParticipantCount=-1`, which
  is the only one that returns every participant) and `messages`. The seven
  writes, `sendmessage`, `editmessage`, `deletemessage`, `addreaction`,
  `removereaction`, `markread` and `markunread`, each act once when called;
  see [writing to Beeper](#writing-to-beeper).
- **Triggers (3)**: `beeper-messages-on-connect` fires when an account carries
  `enabledMessages` and no `lastSyncedAt`; `beeper-messages-scheduled` fires
  every 15 minutes and walks the enabled account when it is due;
  `beeper-messages-on-demand` fires while the owner's `syncRequestedAt`
  differs from `syncRequestedAck`.
- **Mappings**: none shipped. `user` is the kind a repository's person mapping
  would probe, and it carries `fullName`, `username`, `email` and
  `phoneNumber` to probe on; it declares no person slot, so the mapping
  synthesises one (record 0096). The `people` sample ships
  `googlecontactperson`, `googleaddressperson`, `githubuserperson` and
  `linearuserperson`, and `tasks` ships `linearissuetask`: none of the five
  reads a Beeper kind.

Setting it up takes two records and no scopes. Paste the token Beeper Desktop
hands out onto a `config` record: it is a secret, redacted on read-back and
injected into every function this bundle ships. Beeper Desktop mints one token
for everything it serves, and the seven writes are the only functions that
call a write route with it. The
config's `apiBase` is the Beeper Desktop origin, `http://localhost:23373` by
default; each function's `permissions.network` lists `localhost` and
`127.0.0.1`, and every body refuses any origin that is not private (loopback,
an RFC 1918 address, or the CGNAT range a tailnet hands out), so an edit of
`apiBase` cannot send the token to a public host.

Then create an `account`. `enabledMessages` is the toggle that runs the walk,
one toggle for everything, because one token opens every bridged network at
once. `enabledContacts` adds each connected network's address book, one page
per invocation, which is where a person with no open chat appears.
`chatFilter` is an optional case-insensitive substring of a chat's title: a
chat whose title does not contain it is still mirrored, but its messages are
not read. `displayName` names the connection wherever accounts are listed.

`syncFrequency` is `hourly` (the default), `daily` or `off`, and it decides
when a NEW walk starts. An account with queued work is due whatever the
cadence says, and `off` still drains work already queued rather than stranding
a chat half read. `backfillDepth` bounds the first walk of each chat and
nothing else: `none` (from the run's own clock forward), `last2d`, `last30d`
(the default), `last90d`, `last1y` or `all` (no floor at all). The window is
measured back from the clock of the run that starts the walk, and a resumed
walk keeps the floor it started with. Stamp `syncRequestedAt` with the current
time to sync now, whatever the cadence says; the walk copies it to
`syncRequestedAck` once it has run out of work. `syncPaused` stops the
scheduled walk, and work already queued stays queued.

One history invocation makes one Beeper call, and the drain stops at 75
seconds and 300 calls, inside the engine's 512 invocations and two minutes. A
cold walk of a large inbox therefore stops cleanly and leaves its queues on the
account, and because an account with pending work is due whatever its cadence
says, the 15-minute tick is also the continuation.

The cursors live in two places. The chat-list cursor, the queue of chats still
to read, the address books still to page and the failure list are the
account's `streamCursors`, opaque and rewritten whole. Each chat's own
`newestCursor`, `oldestCursor`, `backfilledThrough` and `backfillComplete` are
on its `chatsync` row, so a page of history bumps that row and never the
mirrored `chat`. A second run re-lists the chats from the top, asks the
authoritative chat read again only while the list says the roster is still
truncated, and pages each chat's messages `direction=after` from its stored
`newestCursor`, so it sees only what has arrived since. A chat whose backfill
has not reached its floor keeps paging `direction=before` instead.

The `account` binds the core `sync` trait beside `accountconfig`, and that is
where failures are reported. `syncState` is `ok`, `erroring` or `throttled`
(`running` belongs to the dispatcher, and a bounded drain is `ok` with the
count in `syncProgress.pending`), `syncMessage` carries the same sentence as
`syncStatus`, and `syncStreams` breaks the run down into `chats` and
`messages`, each with its own state, message, `pending` count and `lastAt`.
A 429's `Retry-After` sets `retryNotBefore` and holds the whole account until
it passes. A run that cannot reach Beeper Desktop at all (the computer asleep,
the app closed, no route, no name) is `throttled` too, with "Beeper Desktop is
not reachable (since <time>); syncing resumes when it is back" and no
`syncError`: `unreachableSince` holds the first such attempt, the walk keeps
its place, the next tick tries again, and the first run that ends having
reached Beeper deletes it (a run that reached Beeper and then lost it starts
a new stretch). A 4xx, a 5xx, a bad body and the sandbox gate's refusal still read
`erroring`
([0183](decisions/0183-an-unreachable-beeper-desktop-throttles-the-sync-and-throttled-reads-as-waiting.md)).
One chat that will not read is that chat's own business: the reason
lands on its `chatsync.messagesStatus`, the queue moves on, the unit of work
goes onto `streamCursors.failed` with its attempt count (retried up to three
times, and queued again at the top of the next walk), and `syncStatus` gains a
trailing `[N failed]`. One account per repository syncs, since one token
addresses one Beeper Desktop: the lexicographically first account with
`enabledMessages` on is the one that walks, and every other one's status
says it is not syncing because another connection already syncs that Beeper
Desktop, and asks for the duplicate to be removed.

The sync never writes to Beeper. It sends no message, adds no reaction,
archives nothing and marks nothing read. It fetches no media: an attachment is mirrored
as metadata (`mimeType`, `fileName`, `fileSize`, `duration`, pixel `size` and
the `transcription` of a voice note, where Beeper made one), and its `srcUrl`
and its `mxc://` handle are never opened. It calls no search route, so a chat
the chat-list walk does not reach is invisible, and it calls none of a
bridge's capability, login-flow or login endpoints. A merged chat hides its
member chats from the chat list, so those are mirrored thin, from the
reference alone.

**Upgrading from version 10.** Version 10 mirrored a Matrix homeserver into
two kinds, `room` and `message`, each carrying a `raw` blob beside four typed
fields; version 13 mirrors the Beeper Desktop Client API, which the desktop
app serves locally. The kind `room` is removed and `chat` carries the
conversation. No mirror carries `raw`: `json` survives on
`chataccount.capabilities`, `chat.capabilities` and `message.seen`, each
saying why in its own description. `message.sender` is a reference at `user`
rather than a string, and the other relations are references too, so the API's
`…ID` fields are gone with their suffix (`chatID` is `chat`, `accountID` is
`chatAccount`, `linkedMessageID` is `linkedMessage`). The account's filter is
`chatFilter` and it matches a chat's title. The config declares `apiBase`, the
Beeper Desktop origin, in place of a homeserver URL, and the token it holds is
the one Beeper Desktop hands out. The account carries a `user` reference to
the identity the token turned out to belong to, and each chat's cursors moved
off the account onto `chatsync`.

### Writing to Beeper

Seven functions act in Beeper as the owner, on whatever network a chat is
bridged to. Each takes Beeper's own ids, which the mirror carries: `chat` is a
mirrored chat's `chatId` (a Matrix room id), `message` the `messageId` of a
mirrored message in that chat, and `reactionKey` is spelled the way the
message's `reactions[].reactionKey` spells it: the emoji itself, or the
network's own key. Beeper does not turn a name into an emoji, so a reaction of
`thumbsup` can arrive as that text.

| Function | Takes | Calls | Answers |
| --- | --- | --- | --- |
| `sendmessage` | `chat`, `text`, and `replyTo`, the `messageId` it answers, for a reply | `POST /v1/chats/{chatID}/messages`, then the read-back below | `chat`, `pendingMessageId`, `status`, `messageId`, `detail` |
| `editmessage` | `chat`, `message`, `text` | `PUT /v1/chats/{chatID}/messages/{messageID}` | `chat`, `message` |
| `deletemessage` | `chat`, `message`, `forEveryone` | `DELETE /v1/chats/{chatID}/messages/{messageID}?forEveryone=` | `chat`, `message`, `forEveryone` |
| `addreaction` | `chat`, `message`, `reactionKey` | `POST /v1/chats/{chatID}/messages/{messageID}/reactions` | `chat`, `message`, `reactionKey`, `transactionId` |
| `removereaction` | `chat`, `message`, `reactionKey` | `DELETE /v1/chats/{chatID}/messages/{messageID}/reactions/{reactionKey}` | `chat`, `message`, `reactionKey` |
| `markread` | `chat`, and the `message` to stop at, for part of it | `POST /v1/chats/{chatID}/read` | `chat` |
| `markunread` | `chat`, and the `message` to start from, for part of it | `POST /v1/chats/{chatID}/unread` | `chat` |

`editmessage` replaces a message's whole text, and Beeper refuses one with
attachments. `deletemessage` always says which delete it asks for and never
leaves it to Beeper's default: `forEveryone: true` deletes the message for
everyone in the chat where the network allows it, `false` for the owner
alone. Neither can be undone, so `deletemessage` declares its effect
`irreversible` and the other six `external`. `markread` sends a read receipt
where the network has them, so the other people in the chat see it read.

A function that names a message, a reply included, looks it up first
(`GET /v1/chats/{chatID}/messages/{messageID}`), and for one Beeper does not
have it sends nothing. Beeper itself would send the reply as a plain message,
mark the whole chat unread, or never answer the removal of a reaction.
`removereaction` also sends nothing when the message carries no such reaction,
and `addreaction` nothing for a deleted message. The lookup takes
`sendmessage`'s `pendingMessageId` too, and the function then acts on the
message's own id.

Beeper answers an edit with the message as it was before it, and a mark with
the chat as it was, so `editmessage` returns no text and the two marks return
no unread state.

`sendmessage` answers the `pendingMessageId` Beeper Desktop assigns to a send.
After the send it reads the message back under that id for up to about 20
seconds and answers a `status`:

| `status`    | What Beeper says of the message                                                        |
| ----------- | -------------------------------------------------------------------------------------- |
| `delivered` | `sendStatus` `SUCCESS` with someone in `deliveredToUsers`                              |
| `sent`      | `SUCCESS` with no delivery reported, or an id of the message's own and no `sendStatus` |
| `pending`   | `PENDING`, the pending id still, or no answer to the read-back                         |
| `failed`    | `FAIL_RETRIABLE` or `FAIL_PERMANENT`, the reason in `detail`                           |

Some networks report no `sendStatus` at all, Beeper's own among them. A sent
message is read for a few more seconds in case a delivery is reported; many
networks report none. `messageId` is there once the message is sent or
delivered and Beeper has given it an id of its own. A `pending` message may
still arrive, so it is not to be sent again. A `FAIL_RETRIABLE` is read again
until the wait ends, in case Beeper gets it through. Nothing that happens after
Beeper accepts the send fails the call.

Every request carries the config's token under the private-origin rule the
sync holds: a public `apiBase` is refused before a request is built, and a
redirect is refused rather than followed. A refusal fails the call with a
sentence saying what to do, and Beeper's status and message on the line after
it. A write whose answer was lost or unreadable fails too, and says it may
have gone through.

Every write but a plain `sendmessage` needs Beeper Desktop 4.2.808 (May 2026)
or later, which added the lookup, the delete and the two marks and moved the
key `removereaction` sends into the path.

None writes a record, so the mirror is no confirmation of a write. The next
sync lists every chat again, so a mark reaches the chat's `unreadCount` and
`isMarkedUnread`, and a sent message arrives with the chat's newer messages.
An edit, a delete or a reaction changes a message the mirror already holds,
and the scheduled walk reads such a message again only while it is the
chat's newest, through the list's `preview`, since it pages forward from its
cursor. With the optional [socket bridge](../cmd/beeper-socket/README.md)
running, a message Beeper reports changed is read again whatever its age.

All seven declare `approval: required`, so an agent's call of one waits for
the owner ([approvals](agents.md#approvals)). `sendmessage` is the one offered
to agents, as `beeper_send_message`; an agent reaches the other six only by
naming them among its tools.

```bash
curl -X POST "$SUBSTRATE_SERVER/api/v1/substrate.reamde.dev/core/function/providers.substrate.reamde.dev%2Fbeeper%2Fmarkread/call" \
  -H "Authorization: Bearer $SUBSTRATE_TOKEN" -H 'Content-Type: application/json' \
  -d '{"input": {"chat": "!roomid:beeper.local"}}'
```

## Slack

Package `providers.substrate.reamde.dev/slack`. A provider that mirrors one
Slack workspace as Slack's own object model: the workspace, its users, its
conversations (channels, group DMs and 1:1 DMs), the messages in them, the
files they share and the bots that post. It is authorized by a pasted Slack
user token on the `config` record rather than OAuth, and the bundle document
declares no `oauth2:` block: the host's consent URL emits `scope=`, which
Slack reads as the bot scope set, and a bot token sees neither DMs nor group
chats. The sync never posts, reacts or joins; `postmessage` is the one
write, and `readmessages` reads one conversation from Slack when it is
called.

- **Kinds (9)**: `config`, `account`, the mirrors `team`, `user`,
  `conversation`, `message`, `file` and `bot`, and `conversationsync`, the
  connector's own per-conversation cursor row.
- **Functions (3)**: `slacksync` makes at most one Slack Web API call per
  invocation, writes what that page carried, and hands the rest of the queue
  to the next invocation. Its phases run in this order: `auth.test`,
  `team.info`, `users.list`, `conversations.list`, `conversations.info`,
  `conversations.history`, `conversations.replies`, `users.info`,
  `files.info`, `bots.info`, `conversations.members`. `postmessage` posts one
  message, at the top level or in a thread; see
  [writing to Slack](#writing-to-slack). `readmessages` reads one
  conversation or one thread from Slack at the moment it is called; see
  [reading Slack now](#reading-slack-now).
- **Triggers (3)**: `slack-messages-on-connect` fires on an account whose
  `enabledMessages` is true and which carries no `lastSyncedAt`;
  `slack-messages-scheduled` fires every 15 minutes and takes the account
  when it is due; `slack-messages-on-demand` fires while `syncRequestedAt`
  differs from `syncRequestedAck`.
- **Mappings**: none shipped. `user` is the identity kind a repository would
  map onto a person, and `profile.email` is the property a mapping matches
  on.

The walk sees a reaction, an edit or a delete only while the message is
within a day of its conversation's history cursor. The opt-in
[Slack live events](#slack-live-events) bundle applies those changes as Slack
pushes them; this bundle ships no webhook.

**Upgrading from version 21.** Version 21 was on `main` and the `latest`
image only, never in a release. It shipped a `slack-events` webhook trigger,
enabled and keyless, and upgrading to 22 leaves that record in place: a POST
to it starts a `slacksync` walk. In order: stop the Socket Mode bridge,
`substratectl delete substrate.reamde.dev/core/trigger slack-events`, upgrade
the Slack bundle, add Slack live events and write its keyed trigger, then
point the bridge at the new URL.

The token is a secret on the `config` record, origin-pinned: the sync sends
it to `https` on a `slack.com` host or to loopback, and an `apiBase` naming
any other origin refuses to sync before a request is made. Only one account
per repository syncs: the lexicographically first live account is the
connection, and every other live row's `syncStatus` says it is ignored
because another account already syncs the workspace, and asks for it to be
removed.

Setting it up is one paste. Mint a Slack user token (`xoxp-…`) and put it on
`config.userToken`, not on the account: the engine seals an accountconfig's
secrets at rest and the runner injects account properties as stored, so a
token pasted on the account reaches the sync body as ciphertext. The sync
names one scope requirement, `users:read.email`, without which a user
mirror's `profile.email` is absent (it is also absent for most bots).
`postmessage` adds a second, `chat:write` (see
[Writing to Slack](#writing-to-slack)).

The account carries the toggles. `enabledMessages` turns the sync on and
covers people, conversations and messages together. `enabledMembers` adds one
`conversations.members` call per channel and is off by default.
`conversationFilter` is a case-insensitive substring a conversation's name
must contain for its MESSAGES to sync; every conversation is mirrored either
way. `syncPaused` holds the scheduled walk, and a drain already queued stays
queued.

`syncFrequency` is `off`, `hourly` (the default) or `daily`. Under `off` no
new walk starts and work already queued still drains to the end. Unfinished
work outranks the cadence: an account holding a queue reports itself due at
every tick, so a cold sync converges over consecutive ticks rather than
waiting out the cadence between bites. Stamp `syncRequestedAt` with the
current time for a sync now; `syncRequestedAck` equals it once a walk has run
out of work.

`backfillDepth` bounds the FIRST walk only, and adds `last2d` to the usual
`none`, `last30d` (the default), `last90d`, `last1y` and `all`. The floor is
computed once from the clock when the cold walk starts and carried in
`streamCursors`, so a drain that stopped on its own bounds resumes the window
it was in. It scopes history roots and not replies: a thread parent inside
the window brings its whole thread. `lastCompletedAt`, not `lastSyncedAt`, is
what says a walk ran out of work, so a bounded drain is still a first sync.

Slack has no workspace-wide change feed, so the history cursor is per
conversation, on a `conversationsync` row that cascades from the
conversation. It holds `latestTs` (the newest message ts mirrored; the next
run asks `conversations.history` for `oldest=` that value less a day, and
the re-read day stops at the backfill floor),
`repliesTs` (the newest reply ts from any thread there),
`threadWatch` (the ts of every thread parent the conversation has shown,
newest first, capped at 200), `membersSyncedAt` (rosters are walked at most
daily) and `historyStatus`. Keeping them off the conversation means a page of
history bumps the state row's version and never the mirrored row's. A
conversation's `latestTs` moves only after its messages have committed, so a
crash re-reads a window and the repeated writes are absorbed.

The thread walk descends into a parent whose `latest_reply` is newer than
`repliesTs` less a 30-minute margin, and an incremental walk re-asks every
watched thread: an incremental history page never returns a parent more than
a day older than `latestTs`, so a reply to one would otherwise be invisible.
The two go on separate queues in `streamCursors`: `newReplies` for parents
known to have a new reply, `threads` for watch re-checks and retries, and the
walk drains `newReplies` first. A thread already on either queue is not
queued again. A parent's `latestReplyAt` is the instant of its
`latest_reply`, so a reader can see a thread has a newer reply before the
walk has fetched it.
The day of overlap is what finds a FIRST reply: Slack never lists it in
`conversations.history` and the watch holds only parents seen with replies,
so the re-read parent's `reply_count` is the one place it shows. A first
reply to a message more than a day older than the conversation's newest one
is still missed. A `has_more` page
with no cursor continues by window, `latest` at the oldest ts that page
carried, rather than being read as the end of the history.

The drain bounds itself at 75 seconds and 300 Slack calls, inside the
engine's 512 invocations and two minutes. What it did not reach goes to the
account's `streamCursors` (where the `users.list` and `conversations.list`
walks stopped, and the queues of conversations, threads, users, files, bots
and rosters), and `syncStatus` reads `ok (N pending: …)`. A run that resumes
a walk past `history` spends its first 25 seconds and 100 calls on new
history for every conversation, then walks any queued threads before files,
bots and rosters. Every invocation is one Slack call at most, so one run
drains at most about 200 queued items: a backlog of thousands of files takes
many runs. The file, bot and user queues step over a row that its own
endpoint (or `users.list`) already filled in without a call, and a file whose
embed says it was deleted, is past the plan's history limit or is not
readable by the owner is never asked for.

`message_changed` and `message_deleted` are mutation envelopes and are never
mirrored as rows. A change lands on the nested message's own identity, and
`message_deleted` deletes the message its `deleted_ts` names: `parent`, `root`
and `latestReply` are references without `mustExist`, so the hole a delete
leaves is legal. Every other subtype is a message. Joins, topic and purpose
changes, pins and archives are all persisted by `conversations.history` and
all mirrored on the one `message` kind, with `subtype` a string because Slack
extends the list without notice.

The account binds the core `sync` trait, so every run writes `syncState`
(`never`, `running`, `ok`, `erroring` or `throttled`), `syncMessage`,
`syncProgress` and `syncStreams` (`users`, `conversations` and `messages`,
each with its own state, message and pending count) beside the older
`syncStatus`, `lastSyncedAt` and `lastCompletedAt`. `syncError` and
`syncErrorAt` hold the last error text and when it was written; a later run
that ends `ok`, scheduled or record-triggered, clears them, and `syncState` is
what says it is over. A 429 puts
Slack's `Retry-After` on `retryNotBefore`, which the sync honours for every
call including `auth.test`, and reports `throttled`. Work that fails
transiently keeps its attempt count, is re-queued at the top of the next
walk, and after three attempts shows on the status as `[N failed]`. One
conversation's failure is that conversation's: the Slack error
(`not_in_channel`, `channel_not_found`) lands on its
`conversationsync.historyStatus` and the queue moves on. An error that says
the target itself cannot be read (`channel_not_found`, `not_in_channel`,
`is_archived`, `missing_scope`, `thread_not_found`, `file_not_found`,
`bot_not_found`, `user_not_found` and a few more) is a refusal: it goes to
`streamCursors.refused`, the status shows `[N refused]`, and no later walk
asks for that conversation or item again until its `conversations.list`
entry changes, the `config` record is edited (a new token), or a walk starts
with no `lastCompletedAt`. A failure is logged once, by the run it happened
in.

The sync writes nothing back. It spends the token on reads only, and a file's
bytes are never fetched: the `file` row holds what `files.info` returns and
the URLs Slack sends. A conversation the token's user is not a member of is
mirrored as a `conversation` row, but its history is not walked, and neither
is an archived one's. Rosters are walked only with `enabledMembers` on and
only for channels, never for DMs or group DMs. A file re-shared into a new
channel after its row was filled in is not read again, so its `shares` and
`channels` age.

### Writing to Slack

`postmessage` posts one message as the token's user. It takes `channel` (a
mirrored conversation's `conversationId`), `text`, and an optional `threadTs`,
the `ts` of the thread's parent, to reply in that thread. It calls
`chat.postMessage` with the config's token, under the same origin pin as the
sync, and answers the `channel`, the new message's `ts` and its `permalink`.
The permalink is composed as the sync composes a mirrored message's
(`https://<workspace host>/archives/<channel>/p<ts>`, with `?thread_ts=` on a
reply), so it is the link the `message` row carries once a sync reads the
message back. The host comes from the mirrored `team` row the account points
at, the one record the function reads. It reads it after Slack has answered,
and nothing about the link costs the caller that answer: the read is given
two seconds ([a read's own bound](functions.md#the-sdk)), and a row not read
by then, a read that fails, a post that took most of the function's thirty
seconds, or a repository whose workspace no walk has mirrored yet leaves the
answer without a `permalink`. The message is posted all the same, and the
server log says why the link was left out. The row is the mirror's, so it is
as old as the last sync: after a token is changed for another workspace's,
the link's host is the old workspace's until the next one. The pasted token
needs Slack's `chat:write` user scope; without it Slack answers
`missing_scope`, and every refusal (`not_in_channel`, `channel_not_found`)
fails the call with Slack's own error code. It writes no record: the message
reaches the `message` mirror only when the sync reads it back. A top-level
post is read on the next sync. A reply is read when the sync already
watches its thread, which it does for a parent it saw with replies. The next
sync reads a first reply when its parent is within a day of the
conversation's newest message, and misses it otherwise.
Redirects are refused rather than followed, so the origin pin holds for the
one request made.

### Reading Slack now

`readmessages` reads one conversation from Slack at the moment it is called,
as the token's user, and writes no record. It is for a caller that cannot
wait for a walk, such as one about to post in a thread: the mirror is as old
as the last sync, and a first reply to a parent more than a day behind its
conversation's newest message never reaches it. It takes `channel` (a
mirrored conversation's `conversationId`), an optional `threadTs` to read one
thread, an optional `message`, an optional `after`, and a `limit` (30 unless
given, 100 at most). `threadTs` is the `ts` of the thread's first message; a
reply's `ts` reads the thread the reply is in.

What a read sees depends on which of the two it is given:

- **With `threadTs`**, that one thread: its first message and every reply.
- **Without `threadTs`**, the conversation's top level and nothing else.
  Slack keeps a reply in its thread and not in the conversation's history,
  so a reply in a thread is not answered, whoever wrote it and however new
  it is. In a direct conversation that matters: someone who asks at the top
  level and then adds to the question in a thread under their own message
  has said something this read does not show.
- **Without `threadTs` and with `message`**, the top level plus the one
  thread under the message `message` names (a `ts`): that thread's replies
  later than `after` are answered in order among the top-level messages. A
  caller answering a message at the top level names that message here. A
  message that has no thread is not an error, and reads as the top level
  alone; a reply's `ts` names the thread the reply is in; a `ts` the
  conversation does not hold is Slack's `thread_not_found`. `message` is not
  read where `threadTs` is given.

Replies in every other thread stay unread. A top-level message that has
replies says so on itself, with `replyCount` and `latestReply`, but only a
top-level message later than `after` is answered at all, so a new reply
under an older message other than `message` is not seen by this read. The
mirror holds it after the next sync.

It answers:

```json
{"messages": [{"ts": "1747659019.940409",
               "at": "2025-05-19T12:50:19.940409Z",
               "user": {"id": "U0ADA0WNER1", "name": "Ada"},
               "mine": true,
               "text": "@Ben The handover rolls up into the second pass.",
               "raw": "<@U0BEN0WNER2> The handover rolls up into the second pass.",
               "threadTs": "1747649835.282909"}],
 "through": "2025-05-19T12:50:19.940409Z",
 "more": false}
```

- `messages` holds the newest `limit` messages strictly later than `after`,
  oldest first, so the list always ends at the newest message there is. In a
  thread the first message is one of them, and goes with the rest that are
  not later than `after`.
- `at` is the `ts` as an instant, written the way a mirrored message's `at`
  reads back, so the two are the same text for the same message.
- `user.name` is the mirrored `user` row's name (the display name, else the
  real name, else the handle), else the name Slack sends with the message,
  else the id. A bot's post answers the bot's id and the name the post
  carried.
- `mine` is true where the token's user wrote the message.
- `text` is Slack's mrkdwn with its tags and links read as their names: a
  person as `@Name`, a channel as `#name`, a link as its label or else its
  address, and the three characters Slack escapes (`&`, `<`, `>`) as
  themselves. Text a person typed reads as they typed it. A message with no
  text of its own answers the summary of its first attachment, else the
  names of its files.
- `raw` is the message's text exactly as Slack holds it, with its tags, its
  link labels and the characters it escapes untouched, and empty for a
  message with no text of its own.
  `text` is for a person to read and is not a safe way to tell one message
  from another: a tag and the same words typed decode alike, and a labelled
  link loses its address. A caller that wants to know its own post
  recognises it by `mine` and by where its `ts` falls (later than the
  newest message it had read, and the `ts` `postmessage` answered where it
  has one), and compares `raw` with what it sent only as a second check.
- `threadTs` is on a message that is in a thread, the thread's first message
  included once it has a reply, and `subtype` on one Slack gave a subtype (a
  join, a bot's post).
- `replyCount` and `latestReply` are on a top-level message that has
  replies: how many, and the `ts` of the last, as a string. Its replies are
  in the answer only where the read is of that thread.
- `through` is the newest message's instant. When no message is later than
  `after` it is `after` itself, as an instant: the read found nothing later,
  and that is all it knows. With no `after` and no message at all it is five
  seconds before the `Date` of Slack's answer, which is on Slack's clock as
  message times are; an answer that carries no `Date` is then refused. It is
  never this server's clock, which may run ahead of Slack's. A read that
  names `message` is two requests a moment apart, and `through` never passes
  a time one of them has not read to (below).
- `more` is true when older messages later than `after` were left out to
  keep to the limit.

`after` is a Slack `ts` (`1747659019.940409`) or an RFC 3339 instant with its
offset. A `ts`, a message's `at` and an answered `through` all cut to the
microsecond; an instant rounded to milliseconds answers the message it was
rounded from again.

A thread is read with `conversations.replies`, 200 messages a call and
`oldest` where `after` is given. Slack answers a thread oldest first, so the
function follows it to its end, by cursor or, where Slack says `has_more`
without one, by time, from the newest reply the page carried. That window
only moves forward: a page that holds no reply later than its start is the
thread's end, whatever `has_more` says. A thread still not at its end after
ten calls is refused, since part of a thread is not an answer. A
conversation's top level is read with `conversations.history`, newest first,
asking for one message more than the limit and sending no `oldest`: one call
answers however many messages are later than `after`, and the extra message
is what says there are more.

With `message`, the top level is read first and the thread after it, and the
two are merged by `ts`; the thread's first message, which both hold, is
answered as the request that asked last gave it. They are not one moment: a top-level message said
after the first request and before the thread's newest reply would stand
unseen in front of that reply, and a caller asking next for what is later
than `through` would never be shown it. So where the thread holds something
newer than the top level does, the top level is read once more. If that
second read holds something newer still, it is answered too and `through`
stays at the newest reply's instant, the last time both are known to reach;
a read after that `through` answers the newer message again. Where the top
level was cut to keep to the limit, a reply older than the oldest top-level
message read is left out with what is behind the cut, and `more` is true.

Who the token's user is, is asked of Slack on every call: `auth.test` is the
function's first request, and `mine` is decided by the user it names. The
account's `user` is not read for it. A walk writes that reference, so it is
as old as the last sync, and after a token is changed it names the old
token's user until the next one, which would answer the owner's own message
as somebody else's. The only records the function reads are `user` and
`conversation` rows, for names. The token needs Slack's history scope for
the conversation (`channels:history`, `groups:history`, `im:history` or
`mpim:history`). A refusal fails the call with a sentence and Slack's own
error code (`thread_not_found`, `channel_not_found`), and `missing_scope`
names the needed and provided scopes. The origin pin is the sync's, and a
redirect is refused.

It is not named `readthread` because the Google bundle ships a function of
that name, and no two shipped callables share one.

## Slack live events

Package `providers.substrate.reamde.dev/slacklive`. It applies Slack's Events
API, delivered over Socket Mode, to the Slack bundle's mirror rows, so a
reaction, an edit or a delete on an older message reaches the mirror within
seconds instead of waiting for a walk that may never reread it. It declares no
kind: it `requires:` `providers.substrate.reamde.dev/slack` at version 22 or
later, writes that bundle's `team`, `user`, `conversation`, `message`, `bot`
and `file` rows under the same ids `slacksync` writes, and reads the Slack
account it lands on. The bundle's README is
[`slacklive/README.md`](../kinds/providers.substrate.reamde.dev/slacklive/README.md).

- **Kinds**: none.
- **Functions (1)**: `slackevents` applies one batch. Its row makers are a
  copy of `slacksync`'s, kept in step by review.
- **Settings**: the `userToken` secret, the same `xoxp-` token the Slack
  bundle's `config` holds, pasted again because another bundle's injected
  input never reaches this one; and the `apiBase` setting, origin-pinned like
  the Slack bundle's.
- **Triggers**: none shipped. The operator writes the `slack-live-events`
  webhook trigger, key included, in one write.

The Socket Mode bridge, [`cmd/slack-socket`](../cmd/slack-socket/README.md),
holds Slack's websocket, acknowledges each `events_api` envelope after this
trigger accepted it, and POSTs batches of their payloads to
`/webhooks/<authority>/slack-live-events` with
`Authorization: Bearer <key>` from `SUBSTRATE_WEBHOOK_KEY` and
`Content-Type: application/json`:

```json
{"version": 1, "events": [{"type": "event_callback", "team_id": "T…", "event_id": "Ev…", "event_time": 1760000000, "event": {"type": "reaction_added", "…": "…"}}]}
```

**No webhook exists until an operator writes a keyed one.** The webhook door
checks a key only when the trigger declares one. The server refuses to turn
on a keyless webhook trigger a package shipped
([decision 0248](decisions/0248-a-webhook-trigger-a-publisher-ships-is-enabled-only-with-a-key-or-a-signature.md)),
but this bundle ships none, so installing it opens nothing, and the trigger
the operator writes is the operator's own. A server with
[required webhook authentication](operations.md#webhook-authentication)
checks that trigger too. The operator writes the whole `slack-live-events` record, with
`source.webhook.key` (matching `^[A-Za-z0-9_-]{16,128}$`; `openssl rand -hex
32` prints one) and `enabled: true`, in one `substratectl apply -f`; the
bundle's README has the document. It is the operator's record, so a
reinstall or an upgrade of the bundle leaves it and its key alone.

`slackevents` applies the batch to the one live Slack account, chosen as the
walk chooses it, and writes mirror rows only. It moves no `conversationsync`
cursor and writes no account property (`lastSyncedAt`, `streamCursors` and
the trait stay the walk's), so a message posted while the socket was down is
still read by the next walk. A callback whose `team_id` is not the
account's workspace is ignored, as is an event type the body does not know,
and an account that has not synced yet (no `team`) or is paused takes
nothing.

| Event | What it writes |
| --- | --- |
| `message`, every subtype | the message, as history writes it; a reply also sets its parent's `latestReply`, `latestReplyAt`, its author in `replyUsers` and the parent's own thread reference. `replyCount` waits for the walk |
| `message_changed` | the nested message, unless the row holds a later edit |
| `message_deleted` | deletes the message, when the mirror holds it |
| `reaction_added`, `reaction_removed` | the message's whole reaction set from `reactions.get` (`full=true`), and the whole message when the mirror never held it. A reaction on a file is skipped |
| `pin_added`, `pin_removed` | the conversation joins or leaves the message's `pinnedTo`, with `pinnedInfo` |
| `channel_created`, `channel_rename`, `group_rename` | the fields the event carries on the conversation |
| `channel_archive`, `channel_unarchive`, `group_archive`, `group_unarchive` | `isArchived` |
| `channel_deleted`, `group_deleted` | nothing: the walk keeps a deleted conversation's row too |
| `member_joined_channel`, `member_left_channel` | the owner's own `isMember`, and the `members` roster where the row holds one |
| `user_change`, `team_join` | the whole user, as `users.list` writes it |
| `file_shared`, `file_change` | the file, read from `files.info` |
| `file_deleted` | `mode: tombstone` on a mirrored file, as a deleted file's embed reads |

Slack redelivers an event nobody acknowledged and does not promise order, so
every write is one a batch can repeat or reorder. Within a batch the events
run in `event_ts` order, a repeated `event_id` runs once, one message's
reactions are read once, and a message the batch deletes is not written by
its other events. Reactions come only from `reactions.get`, never from an
event's copy of the message, and a payload whose edit is older than the
row's is not written. A message whose conversation the mirror does not hold
yet gets the conversation from `conversations.info`, or a row holding only
its id when Slack refuses. `conversationFilter` holds back messages and
reactions in the conversations it excludes. One order is not covered: a
`message` event that arrives in a later batch than its own
`message_deleted` writes the message back. The bridge posts one batch at a
time in arrival order, but a batch the door refused is left unacked and
Slack redelivers it later, behind newer events.

A batch is bounded like a walk. One invocation starts no Slack call after
10 seconds or 20 calls and pages the rest of the batch to the next; the
whole batch makes at most 150 calls in 75 seconds. A 429 (or a
`retryNotBefore` the walk was given) ends the batch's calls: the events that
need no call are still applied, and the ones that need one are left to the
walk. A refused token (`invalid_auth`, `not_authed`, `account_inactive`,
`token_revoked`, `token_expired`) ends the batch's calls the same way, counts
those events `unauthorized` and puts `authError` in the output, because the
second paste of the token goes stale on its own. A Slack refusal of one
target (`message_not_found`, `missing_scope` when the user token lacks
`reactions:read`) skips that event and the batch goes on. Every delivery logs one line counting what it applied, skipped and
ignored.

## Apple

Package `providers.substrate.reamde.dev/apple`. Apple data that an app on
the owner's device pushes into the repository, in Apple's own shape: the
Contacts framework (`CNContactStore`), EventKit's calendars and reminders
(`EKEventStore`), CoreLocation's visits (`CLVisit`), and what the owner sends
from another app's share sheet. Apple Health is its own package, below, because it arrives
through a webhook. It is the one provider with no server side. The
closure declares kinds and nothing else: no config, no account, no OAuth, no
function and no triggers, because Apple's on-device frameworks have no API a
sync could call.

- **Kinds (10)**: `addressbook` (one device's contact store, as one install
  of the pushing app sees it: `deviceName`, `lastSyncedAt` and
  `contactCount`), `contact` (one `CNContact`, field for field under
  Apple's key names, plus `addressbook` and `displayName`), `eventstore`
  (one device's calendar store: `deviceName`, `calendarCount`, `eventCount`,
  `lastSyncedAt`, and `windowStart`/`windowEnd`, the span the last push
  covered, and `reminderListCount`/`reminderCount`), `calendar` (one
  `EKCalendar` that holds events), `event` (one `EKEvent` occurrence, a
  repeating event being one row per occurrence in the window),
  `reminderlist` (one `EKCalendar` that holds reminders), `reminder` (one
  `EKReminder`, completed or not, a repeating one being one row), `visitstore`
  (one device's recorded visits: `deviceName`, `visitCount`, `lastSyncedAt`),
  `visit` (one `CLVisit`: arrival, departure, coordinate and accuracy, with the
  place name and address Apple Maps gave on the device) and `share` (a link,
  text or up to four images sent from a share sheet, with a note; the images
  are blobs).
- **Functions, triggers**: none.
- **Mappings**: none shipped. A person mapping can match on
  `emailAddresses[].value` and copy `displayName` and `phoneNumbers[].value`,
  as the `people` sample's `googlecontactperson` does for Google's contact.

**The device writes with the owner's token.** A token has full access to its
repository, and a published package refuses only writes to its
declarations, never to its records, so the app uses the ordinary record
routes: `PUT` on `/api/v1/providers.substrate.reamde.dev/apple/<kind>/<id>`
to write a row, `PATCH` with a key set to `null` to clear a field that
vanished from the contact (a put merges and never prunes), and `DELETE` for
a contact gone from the device. No property declares a `writer:`
restriction. Deleting an `addressbook` row collects its contacts on the next
garbage-collection sweep, through the contact's `onDelete: cascade`
reference.

**Ids are computed on the device** with `ExternalID` from
`internal/runner/ids.go`, the algorithm `host.ids.external` runs: the
address book is `ExternalID("apple", "addressbook", <install UUID>)` and a
contact is `ExternalID("apple", <address book id>, <CNContact.identifier>)`,
because Apple's identifier is unique within one contact store and not across
devices. The event store is `ExternalID("apple", "eventstore", <install
UUID>)`, a calendar `ExternalID("apple", <event store id>,
<calendarIdentifier>)`, and an event `ExternalID("apple", <event store id>,
<key>)`, where the key is `calendarItemIdentifier`, followed for an
occurrence of a series by `@` and its `occurrenceDate` in UTC
(`…@2026-10-27T09:00:00Z`). Scoping an event by the store keeps its id when
it moves between calendars. A reminders list and a reminder hash under the
event store too, by `calendarIdentifier` and `calendarItemIdentifier`. A
visit is `ExternalID("apple", <visit store id>, <key>)`, the key its arrival
in UTC (`arrival:…`), or its departure where the arrival is unknown, so its
departure report completes the row its arrival wrote. A share with a link is
`ExternalID("apple", "share", <link>)`, so sharing it again updates the row.
The bundle's README has test vectors for a port.

**The calendar window.** A series repeats without end, so the device pushes
the occurrences between 90 days back and 180 ahead and records the span on
the event store. An event whose start leaves the window keeps its row; one
whose start is inside the window and that the device no longer returns is
deleted, and a calendar gone from the device is deleted with its events.

**Apple's values, as the device reads them.** Labels are plain strings;
a built-in label arrives as a fixed English word ("mobile", "home fax")
whatever the device language, and a custom label as typed. `displayName` is `CNContactFormatter`'s `.fullName`
output. `birthday` and each `dates[]` entry carry `month` and `day` with
`year` optional, because Apple allows a date without a year.
`emailAddresses[].value` is the `email` datatype, as on Google's contact, so
an address that does not parse refuses the write and the app leaves it out.
Phone numbers are `CNPhoneNumber.stringValue` as typed, and URLs are strings.
Every record carries a derived `title`, so Apple's `title` is spelled
`calendarTitle`, `eventTitle`, `listTitle`, `reminderTitle` and
`structuredLocation.locationTitle`. Enum
values are EventKit's case names as one lowercase word (`caldav`,
`notsupported`, `inprocess`).

**What it does not do.** Nothing is read back or written to the device. The
contact omits `note` (it needs an Apple entitlement), the image (it arrives
later as a blob reference) and `nonGregorianBirthday`. The event omits
alarms, attachments and its recurrence rules' day rules; the reminder keeps
its alarms but not a location alarm's place. A visit is only what the device
recorded while Places was on: CoreLocation keeps no history to read. No event kind implements the temporal trait, whose `at` and
`endsAt` would copy `startDate` and `endDate`. No property is
search-indexed, the same as Google's contact: a mapping's match probe reads
the person side, not the contact.

## Apple Health

Package `providers.substrate.reamde.dev/applehealth`. A receiver for what the
Health Auto Export iOS app sends from the phone: Apple Health has no cloud
API, so the app's REST API automation POSTs its JSON export to a webhook and
the bundle writes it as mirror rows, in the app's field names and units.
Nothing here calls out and there is no OAuth.

- **Kinds (10)**: `account` (one phone, created by hand, carrying its
  toggles and the `sync` trait), `export` (the receipt for one delivery), and
  the mirrors `metricbatch` (one metric over one period), `workout`,
  `stateofmind`, `medication`, `symptom`, `cycleevent` (one cycle tracking
  entry), `ecg` and `heartratenotification`.
- **Functions (2)**: `applehealthingest` reads one delivery, resolves its
  account, writes the mirror rows and the receipt, and stamps the account.
  `adaptapplehealth` is the adapter
  ([Apple Health to health](#apple-health-to-health)).
- **Triggers (2)**: `applehealth-webhook`, shipped disabled and without a
  key, and `applehealth-to-health`, which fires `adaptapplehealth`.
- **Mappings**: none.

**Setting it up.** Install it, create an `account` per phone with an id of
your choosing (`iphone`), then set `source.webhook.key` (16 to 128 characters
of `[A-Za-z0-9_-]`) and `enabled: true` on the `applehealth-webhook` trigger
in one write: an enabled trigger with no key would write health records for
anyone who reaches the server, so the server refuses to turn it on without
one
([decision 0248](decisions/0248-a-webhook-trigger-a-publisher-ships-is-enabled-only-with-a-key-or-a-signature.md)).
In the app's automation, the URL is
`https://<your-substrate-host>/webhooks/<authority>/applehealth-webhook`
(`substratectl trigger status` prints the path), the headers are
`Authorization: Bearer <key>` and `X-Substrate-Account: <account id>`, the
format is JSON at Export Version 2, the date range Since Last Sync, Summarize
Data on with a Time Grouping of Minutes or coarser, and Batch Requests on.
The door reads the key and strips `Authorization` before the function runs;
the trigger declares `x-substrate-account` and the five headers the app adds
itself (`automation-name`, `automation-id`, `automation-aggregation`,
`automation-period`, `session-id`), which is what makes them reach the
function ([functions](functions.md#triggers)). With one account the
`X-Substrate-Account` header may be left out.

**What a delivery writes.** Each metric's rows land in `metricbatch` records
keyed `applehealth/<account>/<metric>/<grouping>/<period>` (composed by
`host.observed.record_id`, hashed past 128 bytes; a character a part may not
hold is `~` and two hex digits, so account `phone/a` is `phone~2Fa` and never
`phone-a`), where the grouping is the
`automation-aggregation` header and the period is the UTC hour at seconds or
minutes, the UTC day at hours, the UTC month at days and the UTC year above.
A row is keyed by its instant and never by `source`, because a correction
sends the same bucket again under another label: a later delivery replaces
the batch's rows inside the span it covers for that metric (its first to its
last row), keeps the rest, and leaves a batch whose rows did not change
unwritten. A batch inside that span the delivery carries no row for is read
back and deleted, so a sample deleted in Health leaves the mirror with the
next export that spans it; a delivery reads back at most 1000 such periods per
metric, six weeks of hour batches. After a change of the app's Unit
Preferences, a batch takes the new delivery's `units`, and a row it keeps from
before carries its own `units`. Deliveries apply in the order they arrived: a
batch's `coverage` records the stretch each delivery covered and when it
arrived, and an entry's `receivedAt` the latest delivery that carried it.
Both are recorded where the delivery changed nothing: a batch whose rows stand
gets its `coverage` patched. The export receipt keeps each metric's first to
last row (`metricSpans`), and a delivery reads the receipts of the deliveries
received after it. A parked delivery retried after a later one therefore
leaves the rows inside the later one's stretch, a period the later one emptied
or found empty, and every entry the later one carried as they are, and counts
them in the receipt's `stale`. Every write is guarded by
the version the delivery read, so of two deliveries running at once the one
that commits second fails, is retried, and reads what the first wrote. A
corrected export rewrites a workout or another entry whole: a field it no
longer carries is cleared.
A record deleted here is absent to later deliveries: one that carries it again
writes it again, without the rows the deleted batch held. A workout and a state of mind entry are keyed by
their HealthKit id; a medication dose, a symptom, a cycle tracking entry, an
ECG and a heart rate notification, which carry none, by their name and
start. The `export` receipt, at the webhook fire id, holds the automation's
headers, the body's size and SHA-256 (the body itself is not kept), the
count per section, the metric names, the time span covered, the sections a
toggle dropped, the fields no declaration has a place for, and how many
records the delivery wrote (`written`), left as they were (`unchanged`),
deleted (`deleted`, the batches its spans emptied) and left to a later
delivery (`stale`). A metric batch names the receipt of the delivery that
last changed its rows in `export` and its arrival in `receivedAt`; every
other mirror record names the latest delivery that carried it.

**The app's own words.** Units are the app's Unit Preferences, verbatim
(`count/min`, `kJ`, `kcal/hr·kg`). Every date stays the string the app wrote
(`2026-10-07 08:05:37 +0300`; the offset is the phone's zone when it sent,
not where the sample was taken), and `at` and `endsAt` hold the instants; a
date without an offset is read in the account's `timezone`, else UTC.
`source` is Health's name for the device: a Garmin watch's data arrives as
`Garmin Connect`, a bucket fed by several sources joins them with `|`, and
app 10.0.4 sends merged series with an empty `source`. The app's `Min`,
`Avg` and `Max` are the fields `min`, `avg` and `max`. Workouts carry no
`source`; their `heartRateData` and series rows do.

**Bounds and failures.** The `applehealth-webhook` trigger declares
`maxBody: 8388608`, so a non-multipart body to it may be 8 MiB where the
door's default is 1 MiB ([triggers](functions.md#triggers)); the function writes a large delivery over several
pages so its own response stays under the 8 MiB frame. One record bigger than
6 MiB as written (a workout route of more than about 30,000 points) fits no
frame: it is skipped, and the receipt's `oversized` and the function's output
name it. A full-history export
is hundreds of megabytes and is not supported by push. The app skips a part
answered with anything but 2xx, or not answered in 60 seconds, and never sends
it again in that run. A delivery the function refuses after the door's `202`
(no account, two accounts and no header, a CSV body, a body that is not the
app's JSON, a version 1 workout) parks on the trigger with its body kept, and
`substratectl trigger retry applehealth-webhook <parked-id>` writes it once
the cause is fixed. A section whose toggle is off, and every delivery while
`syncPaused` is true, is dropped unwritten. Since Last Sync misses samples the
phone writes back-dated (a resting heart rate, another app's backfill); a
manual Previous 7 Days export catches them up, and overlapping deliveries
rewrite the same records. The app sends no deletion. A sample deleted on the
phone drops out of a metric batch only when a later export re-sends the
batch's surviving samples on both sides of it; one at the start or end of
what a delivery covers, a lone weigh-in, an emptied hour, and a deleted
workout or other id-keyed record stay mirrored, and so do the health records the
[adapter](#apple-health-to-health) built from them. To remove one,
delete its mirror row (`substratectl delete <kind> <id>`, the kind in full,
such as `providers.substrate.reamde.dev/applehealth/metricbatch`): the
adapter's delete trigger removes what it built. The provider's
[README](../kinds/providers.substrate.reamde.dev/applehealth/README.md) has
the setup as steps.

### Apple Health to health

The provider's adapter turns its mirror rows into
[observations](observations.md), traces and the `health` catalogue's sleeps
and workouts, all under `substrate.reamde.dev`. It ships in the provider's
package since its version 4 and replaces the `healthapple` sample
([0192](decisions/0192-observations-is-seeded-and-the-well-known-catalogues-are-first-party-packages.md)).
Its outputs are read-only to the owner, like every adapter's: each delivery
and replay rewrites them, so a correction is
the owner's own record from a source ranked above the provider
([correcting a value](observations.md#correcting-a-value-an-adapter-wrote)).

- **Function**: `adaptapplehealth` reads one mirror row and writes
  everything that row implies.
- **Trigger**: `applehealth-to-health`, on the provider's `metricbatch`
  and `workout` kinds, for `create`, `update` and `delete`, coalesced. It
  declares `fromStart`, so the install creates it with its cursor at the
  changelog's start and the rows the mirror held before are converted
  without a replay by hand.

**What it writes.** A Health Auto Export metric maps to a `health/` metric
or is skipped and named in the function's `skipped` result, never guessed.
Values are converted into the metric's unit through the repository's
[unit records](units.md) (`host.units`), which read HealthKit's spellings
(`lb`, `mi`, `hr`, `ft`, `st`, `count/min`, `bpm`,
`mmol<180.1558800000541>/L` and the rest) as unit ids, codes or aliases,
and written as the unit record's id. A spelling no unit record answers, or
one no linear conversion joins to the metric's unit, skips its rows and is
named in `skipped`. The app's `count` is the metric's own counted unit
(`steps`, `floors`, `kg/m2`), because the repository's `count` converts to
none of them. Each row converts from the unit
it was sent in: a row the provider kept from before a change of Unit
Preferences names its own `units`. A date reads as the provider read it: a
number, or the decimal text the provider keeps one as, is epoch seconds, and
a date without an offset is on the account's `timezone`, else UTC.

| App metric | Metric | Written as | Unit |
| --- | --- | --- | --- |
| `heart_rate` | `heart_rate` | gauge trace of `Avg`, hold `PT4M` | `1/min` |
| `respiratory_rate` | `respiratory_rate` | gauge trace, hold `PT30M` | `1/min` |
| `blood_oxygen_saturation` | `spo2` | gauge trace, hold `PT20M` | `percent` |
| `step_count` | `steps` | amount trace | `steps` |
| `walking_running_distance` | `distance` | amount trace | `m` |
| `flights_climbed` | `floors` | amount trace | `floors` |
| `active_energy` | `active_energy` | amount trace | `kcal` |
| `basal_energy_burned` | `basal_energy` | amount trace | `kcal` |
| `heart_rate_variability` | `hrv_sdnn` | gauge observation, hold `PT0S` | `ms` |
| `apple_sleeping_wrist_temperature` | `skin_temperature` | gauge observation, hold `PT0S` | `Cel` |
| `vo2_max` | `vo2_max` | gauge observation, hold `PT0S` | `mL/kg/min` |
| `weight_body_mass` | `body_mass` | gauge observation, hold `PT0S` | `kg` |
| `body_fat_percentage` | `body_fat_fraction` | gauge observation, hold `PT0S` | `percent` |
| `body_mass_index` | `bmi` | gauge observation, hold `PT0S` | `kg/m2` |
| `height` | `height` | gauge observation, hold `PT0S` | `m` |
| `blood_pressure` | `systolic_blood_pressure`, `diastolic_blood_pressure` | two gauge observations, each with both as `components`, hold `PT0S` | `mmHg` |
| `blood_glucose` | `blood_glucose` | gauge observation, hold `PT15M`, `mealTime` as a qualifier; a reading keeps its digits, in `mg/dL_glucose` where the app sent mg/dL and `mmol/L_glucose` where it sent mmol/L; another unit is skipped | `mg/dL_glucose`, `mmol/L_glucose` |
| `resting_heart_rate` | `resting_heart_rate` | summary, `statistic: vendor`, `period: day` | `1/min` |
| `sleep_analysis` | `sleep_stage` and a `health/sleep` | amount observations with the stage as `code` and its minutes as `value`; see Sleep below | `min` |
| `basal_body_temperature` | `basal_body_temperature` | gauge observation, hold `PT0S` | `Cel` |
| `mindful_minutes` | `mindful_minutes` | amount trace | `min` |
| `dietary_water` | `water` | amount trace | `mL` |
| `dietary_energy` | `dietary_energy` | amount trace | `kcal` |
| `protein`, `carbohydrates`, `total_fat`, `saturated_fat`, `dietary_sugar`, `fiber` | `protein`, `carbohydrates`, `fat`, `saturated_fat`, `sugar`, `fiber` | amount traces | `g` |
| `sodium`, `cholesterol`, `caffeine` | `sodium`, `cholesterol`, `caffeine` | amount traces | `mg` |

Everything else the app sends (`apple_exercise_time`, `physical_effort`,
`walking_asymmetry_percentage`, `lean_body_mass` and the rest) is skipped.
Cycle tracking stays in its `cycleevent` mirror rows and a workout's route on
its `workout` mirror row: neither is a quantity the catalogue has a metric
for (decision record 0163 keeps positions out of observations).

**Raw values come from the Seconds and Minutes groupings only.** A batch at
Hours, Days or a coarser grouping holds the app's own aggregates, so each row
becomes `summary` observations (`sum` for an amount, `avg` for a gauge, and
`avg`, `min` and `max` for heart rate) with the bucket as `period`, which a
raw read never adds to the minutes. A dense metric is one trace per source and
UTC hour, split where the UTC offset changes; an amount's minute ends in a
`null` where the next minute has no row. A dense gauge carries its metric's
hold from the health catalogue, so a night's last SpO2 reading stops
standing at the hold. A spot reading (a weighing, an HRV or VO2 max
estimate, a night's wrist temperature, a blood pressure) holds `PT0S`: it
is a point in time, so a read's `avg` of it is the mean of the readings,
never weighted by the gaps between them. A glucose reading holds `PT15M`, so
a CGM's readings five minutes apart are weighted by the time each stands,
and meter readings further apart than that each weigh the same.

**Sleep.** A sleep segment is one `amount` observation per segment
(`awake`, `light` for the app's Core, `deep`, `rem`, and `asleep` for Asleep
and Unspecified, sleep the device did not stage). The iPhone's In Bed
segment spans the night under the watches' stages, so it is the night's
`timeInBed` and no stage: summed by code, the night would count twice; the
function's `skipped` result counts it. A night is one `health/sleep`
spanning the time in bed (`inBedStart` to `inBedEnd` where the app names
them), with `timeInBed`, `latency` (from getting into bed to falling
asleep) and `isNap`. An aggregated night row adds its stage durations,
`timeAsleep`, `efficiency` (time asleep over time in bed) and one stage
amount per stage over the sleep, `asleep` included; its `inBed` total is
`timeInBed`, never an `in_bed` amount. Segments that name their night
(`sleepStart` and `sleepEnd`, which every segment repeats) write its
`health/sleep` from those fields, under the source most of the night's
segments come from (the first by name on a tie), unless an aggregated night
of one of those sources overlaps it.

Segments and aggregated nights of one source arrive in different batches (an
hour of segments, a month of nights), so the adapter decides a night from
every sleep batch that holds a row of it, not from the batch that changed.
On each create, update and deletion of a sleep batch it reads every sleep
batch of the account within two days of what the batch holds now and held
before, recomputes every output that reaches that stretch, and reconciles
them for all those batches at once. The outputs therefore depend on the surviving rows
alone, never on the order they arrived. One source's night is told by its
segments or by its totals, never both, so a sum by code counts it once: an
aggregated night that a segment of the same source overlaps writes no stage
amounts, and its `health/sleep`, with the durations, is owned by the
aggregated row's batch. Removing the segments brings the totals back. A
stretch two batches hold (two automations at different groupings) is
written once, from the batch first by id. Durations are measured between
UTC instants, so a night across a change of offset counts its real length.
The app sends no nap flag, so a sleep shorter than three hours that begins between 09:00 and 21:00 on
its own clock is a nap.

A workout is a `health/workout` with its sport, span, duration, distance,
`activeEnergy`, heart rate and climb, attributed to the device its heart rate
rows name. The sport is HealthKit's workout name mapped onto the workout code
set (`Traditional Strength Training` is `strength`), `other` where the name
has no value of its own, and the name itself is `sportSource`. A sleep's and
a workout's `name` is its heading on the clock the app wrote it in: `Night
of Tue 6 Oct`, `Nap, Wed 7 Oct 14:05`, `Running, Wed 7 Oct 08:05`.

**Ids, sources and reconciliation.** Ids are composed: a trace is
`applehealth/<account>/<source>/<metric>/<UTC hour>`, a single value
`applehealth/<account>/<source>/<metric>/<instant>`, a summary
`.../<metric>/<period>/<instant>/<statistic>` (the period keeps an hours and
a days automation's buckets at one instant apart), a workout
`applehealth/<account>/<HealthKit id>`; an id past 128 bytes is hashed
through `host.observed.record_id`. The source is
the row's `source` label with the owner's name taken off (`Ada's Apple Watch`
is `apple-watch`, `Garmin Connect` is `garmin-connect`), and a label that is
empty, absent or joins several devices with `|` is `health`, the phone's
merged series; each is an `observations/source` record at
`applehealth/<account>/<source>`, minted `ifAbsent` so an owner's edit
stands. Every output names its mirror row in `origin` (`origins` on a trace)
and carries `revision`, the row's `receivedAt` in Unix seconds. Each delivery
hands the whole set the row implies to `host.observed.reconcile`, which
leaves an output that already holds it unwritten, never lowers a stored
revision, and deletes the outputs that point at the row and are no longer
implied, so a corrected redelivery rewrites the same ids at a higher revision
and a deleted row (an account deleted, say) takes its outputs with it.

**One rule for the automations.** Send each metric at one raw grouping:
a Seconds automation and a Minutes automation both carrying heart rate write
the same trace ids from two rows, and each delivery replaces the other's
points.

## Firecrawl

Package `providers.substrate.reamde.dev/firecrawl`. No account is connected
and nothing syncs. It is web search and page scraping over the Firecrawl API,
as two functions that offer themselves to agents
([offered functions](agents.md#offered-functions)), behind an API key. It was
a sample until [record 0234](decisions/0234-firecrawl-is-a-provider-whose-tools-are-offered-to-agents.md).

- **Kinds (1)**: `webdocument`, a scraped page kept as markdown, titled by
  its `pageTitle`.
- **Functions (2)**: `websearch` returns hits as title, URL, and snippet and
  writes nothing; `webscrape` scrapes a page to markdown and upserts a
  `webdocument` at the URL's deterministic id, so re-scraping the same URL
  updates the one document. An agent whose `toolsFrom` matches them takes them
  as `web_search` and `web_scrape`, the seeded assistant among them.
- **Settings (2)**: a `secret` at `…/firecrawl/apiKey`, shipped empty and
  required, and a `setting` at `…/firecrawl/baseUrl`, shipped pinned at the
  Firecrawl origin. Both are ordinary records the closure ships
  ([record 0076](decisions/0076-a-bundle-ships-its-settings-as-core-setting-and-secret-records.md)),
  and the bodies read them as `config.settings.apiKey` and
  `config.settings.baseUrl`. The bundle declares no input.
- **Triggers**: none. Both functions are callables an agent or a client invokes
  directly, so the closure is `bundle.yaml` plus the two records in
  `settings.yaml`.

**Where the key comes from.** The person's own key is the `apiKey` secret,
sealed at rest and injected only into this bundle's two functions. Where the
deployment's [operator defaults](operations.md#operator-defaults) list this
package under `functionSecrets` and the secret is empty, a call of a function
the file names gets the operator's key instead, with none of the person's
settings beside it, and counts toward the day's allowance at the file's
`pricePerCall`. While the operator covers the key the bundle carries no setup
item; otherwise the empty key is one, coded `setting`.

**Where the key goes.** Only to `https://api.firecrawl.dev` on port 443, at a
fixed path, through an opener that refuses redirects. The bodies refuse a
`baseUrl` naming any other origin, a path or credentials, so an edit of the
setting can never redirect the key; loopback is the one exception, as the test
seam, and only a key the person wrote can be sent there. Keys come from
[firecrawl.dev](https://www.firecrawl.dev) and look like `fc-…`; a scraped
page's markdown is capped at 24,000 characters, or at the call's `maxChars`, at
most 300,000, and `truncated: true` marks a cut. `status` is the HTTP status the
page itself answered with, so a caller can tell an article from an error page.
An agent sees at most its `maxToolResultBytes` of a page, 48 KiB unless its
budgets say more. An agent that takes `webscrape` must name `webdocument` in its
own `permissions.writes` as well, because a tool's effective writes are its own
intersected with its caller's
([agents](agents.md#sub-agents-budgets-and-the-emit-ceiling)).

**A copy of the old sample.** A repository that copied the Firecrawl sample
keeps it in its local namespace, `~`, with `scrapepage` and its own key, and the
operator's key never reaches it. Its tools derive other names
(`websearch` when an agent names it, `firecrawl_websearch` when its owner
offers it), so the provider's two tools sit beside it rather than collide.

## The smart home providers

Seven providers mirror the devices of a home, and require the
[`smarthome` catalogue](builtin-kinds.md#substratereamdedevsmarthome-a-well-known-catalogue),
which adding one adds first. Look at your devices and set them there:
[the smart home](smart-home.md) says how, and which provider to choose for a
device. The seven work alike:

- **Reading.** An account is read whole by the clock, every five minutes in
  your own network and every 15 in a cloud, or as often as its `syncFrequency`
  says, and when `syncRequestedAt` is stamped. A row keeps how a device stands
  now. What it read before is in the catalogue's observations, so there is no
  `backfillDepth`.
- **Access.** `access` on the account is `read` until the owner sets it to
  `control`. Until then its devices take no setting, and a request for them is
  refused.
- **Writing.** A `command` record of the catalogue names an account and what
  its devices are to be. The provider's control function carries it out, tries
  again while the service cannot be reached, and ends the command as `done`,
  `failed` or `expired`. What it set is on the mirror row at once
  ([decision 0375](decisions/0375-the-smart-home-asks-a-provider-through-a-queued-command.md)).
- **Triggers.** Five are the same in each: one fires the sync when an account
  is connected, one when a sync is asked for and one by the clock, one fires
  the control function on a new command, and one the adapter on every changed
  row. Those with scenes have a sixth, which reads the account again after a
  scene has run.
- **Tools and mappings.** None. The catalogue offers the tools, for every maker
  at once.
- **Your own network.** Hue, UniFi, Matter and HomeKit reach a private address,
  so the operator lists it in
  [`SUBSTRATE_SANDBOX_EGRESS_ALLOW`](operations.md#configuration).

### Philips Hue

Package `providers.substrate.reamde.dev/hue`. The lamps, plugs, sensors,
switches, rooms and scenes of a Hue Bridge, asked for at the bridge itself. No
Hue account is needed.

- **Kinds (4)**: `account` (one bridge, the key it gave and the certificate it
  showed first), and the mirrors `room` (a room or a zone), `device` and
  `scene`.
- **Functions (4)**: `huelink` finds the bridge and has it make a key once its
  button is pressed, `huesync` reads the bridge in one request, `huecontrol`
  sets a lamp or runs a scene, and `adapthue` hands each row to the catalogue.
- **Triggers (7)**: the shared five, the one after a scene, and
  `hue-link-on-connect`, which fires `huelink`.

The [bundle's README](../kinds/providers.substrate.reamde.dev/hue/README.md)
says how to press the button in time, what a lamp with several lights becomes,
and how to take the key back.

### Philips Hue cloud

Package `providers.substrate.reamde.dev/huecloud`, which requires `hue` and
fills that package's kinds. The same bridge through Hue's cloud, for a server
that is not in the home's network. The client is a free app you register at
[developers.meethue.com](https://developers.meethue.com). Hue has no scopes, so
what the token may do is always the whole account.

- **Kinds (2)**: `config` (the client id and secret) and `account`.
- **Functions (4)**: `huecloudlink` has the bridge make a key for a new
  connection, and `huecloudsync`, `huecloudcontrol` and `adapthuecloud` do what
  the local ones do.
- **Triggers (7)**: as the local package's.

The
[bundle's README](../kinds/providers.substrate.reamde.dev/huecloud/README.md)
says how to register the app and how to take the access back at Hue.

### UniFi

Package `providers.substrate.reamde.dev/unifi`. The sensors, cameras,
doorbells, floodlights, chimes and relays of UniFi Protect, asked for at the
UniFi console with an API key made on it.

- **Kinds (2)**: `account` (one console, its key and its certificate) and the
  mirror `protectdevice`.
- **Functions (3)**: `unifisync` reads the console, `unificontrol` sets a
  device, and `adaptunifi` hands each row to the catalogue.
- **Triggers (5)**: the shared five.

No picture is read, and neither is what a camera saw. The
[bundle's README](../kinds/providers.substrate.reamde.dev/unifi/README.md) says
where the console makes a key, what can be set, and where another app of the
console would go.

### Matter

Package `providers.substrate.reamde.dev/matter`. Whatever speaks Matter,
whoever makes it: a lamp or a plug on Wi-Fi, a sensor in a Thread network, or a
bridge with everything behind it. The functions speak Matter to it themselves.

- **Kinds (3)**: `account` (one device or one bridge, its address and the
  pairing with it), and the mirrors `room` (one that a bridge lists) and
  `device`.
- **Functions (4)**: `matterpair` pairs with the code that an app which has the
  device shows, `mattersync` reads it, `mattercontrol` sets it, and
  `adaptmatter` hands each row to the catalogue.
- **Triggers (6)**: the shared five, and `matter-pair-on-connect`.

A device takes several apps at once, so it stays in Apple Home, Google Home or
wherever it is. The
[bundle's README](../kinds/providers.substrate.reamde.dev/matter/README.md) has
the operator's part, where each app has its pairing mode, and what is read and
never set.

### HomeKit

Package `providers.substrate.reamde.dev/homekit`. Whatever works with Apple
Home and has no Matter, such as an Airversa air purifier. The functions speak
HomeKit to it, over Wi-Fi or into a Thread network.

- **Kinds (2)**: `account` (one accessory or one bridge, its address and the
  pairing with it) and the mirror `accessory`.
- **Functions (4)**: `homekitpair` pairs with the setup code printed on it,
  `homekitsync` reads it, `homekitcontrol` sets it, and `adapthomekit` hands
  each row to the catalogue.
- **Triggers (6)**: the shared five, and `homekit-pair-on-connect`.

An accessory takes one app at a time, so it leaves Apple Home first. The
[bundle's README](../kinds/providers.substrate.reamde.dev/homekit/README.md)
has the operator's part and the steps in order.

### SwitchBot

Package `providers.substrate.reamde.dev/switchbot`. Blinds, curtains, switches,
plugs, lamps, fans and sensors, the appliances a SwitchBot hub plays the remote
of, and scenes, through SwitchBot's cloud. Every request carries a token and is
signed with a secret key, both from the SwitchBot app. SwitchBot answers 10,000
requests a day.

- **Kinds (4)**: `config` (the token and the secret key), `account`, and the
  mirrors `device` and `scene`.
- **Functions (3)**: `switchbotsync` lists the devices and asks each how it
  stands, `switchbotcontrol` sets one or runs a scene, and `adaptswitchbot`
  hands each row to the catalogue.
- **Triggers (6)**: the shared five and the one after a scene.

Locks and garage doors are read and never set. The
[bundle's README](../kinds/providers.substrate.reamde.dev/switchbot/README.md)
says where the app shows the two keys and which devices need a hub.

### Aqara

Package `providers.substrate.reamde.dev/aqara`. Wall switches, plugs, lamps,
sensors, rooms and scenes, through Aqara's Open API. Two things sign in: the
keys of a project you make at
[developer.aqara.com](https://developer.aqara.com), and a code Aqara sends to
the address or number of your Aqara account.

- **Kinds (5)**: `config` (the project's keys and the region), `account`, and
  the mirrors `position` (a home or a room), `device` and `scene`.
- **Functions (4)**: `aqarasignin` has the code sent, trades it for a token and
  renews that, `aqarasync` reads the account, `aqaracontrol` sets a device or
  runs a scene, and `adaptaqara` hands each row to the catalogue.
- **Triggers (8)**: the shared five, the one after a scene,
  `aqara-sign-in-on-connect`, and `aqara-renew`, which looks every hour whether
  a token has to be renewed.

Each rocker of a wall switch is a device of its own. Curtains are read and not
set, because Aqara does not document which end is 0. The
[bundle's README](../kinds/providers.substrate.reamde.dev/aqara/README.md) says
how to make the project and what else is read and never set. An Aqara device
that speaks Matter needs none of this: [Matter](#matter) reaches it at home.

## Reading list (sample)

Package `samples.substrate.reamde.dev/readinglist`. The substrate's
shipped end-to-end conformance example: it proves that `bundle`, `kind`,
`function`, `agent`, and `trigger` declarations compose into a real
feature (pull the links out of a chat message, read and classify each page,
propose what to save and a weekly digest) with no bespoke workflow primitive.
It is the running example these pages build on, and it requires
`samples.substrate.reamde.dev/messaging`, whose messages it reads.

- **Kinds (2)**: `page` (a harvested URL and its fetched, classified content)
  and `digest` (a week's summary, written when a rollup proposal is accepted).
- **Functions (4)**: `findurls` extracts URLs from a triggering message and
  mints pending `page` records; `fetchpage` turns a pending page into markdown;
  `setclass` is the classifier's write hand; `stampdigest` writes a digest
  record directly and exists to prove the emit ceiling refuses a write outside
  it.
- **Triggers (4)**: `readinglist-findurls-on-message` runs `findurls` on a new
  conversation message, `readinglist-fetch-on-page` runs `fetchpage` on a
  pending page, `readinglist-classify-on-page` runs the `pageclassifier` agent
  on a fetched, unclassified page, and `readinglist-rollup-weekly` runs the
  `weeklyrollup` agent on a Monday schedule.
- **Agents (3)**: `pageclassifier` classifies a page and delegates to
  `curator`, which proposes adding it to the reading list; `weeklyrollup`
  queries the week's pages and proposes a digest. Both proposals travel as
  `substrate.reamde.dev/core/recordpatchrequest` records for the owner to accept. All
  three name `provider: openai`, which creation seeds, and each
  names its own `model` — what the agent does is what picks the model, not a
  tier.

Its functions are deterministic stubs, because the bundle exists to exercise
the machinery rather than talk to a provider. Its one knob is a shipped
[`setting`](bundles.md#settings) record, `denyDomains`: a
comma-separated list of URL pieces `findurls` skips, empty as shipped, which
the bodies read as `config.settings.denyDomains`. The closure also ships one
`digest` record, `latest`, with an empty `summary`: the rollup only ever
proposes a patch, and a patch of a record that is not there is refused.

## Pebble (sample)

Package `samples.substrate.reamde.dev/pebble`. Voice capture from a Pebble
Index 01 ring: the phone app POSTs each capture to a webhook, and the bundle
saves it as a `recording`, plus an `instruction` an agent turns into tasks when
the capture came from the Double click & hold gesture. It requires
`samples.substrate.reamde.dev/tasks`, which the agent writes into.

- **Kinds (2)**: `recording` (one capture: the `transcription` it heads itself
  with, `recordedAt`, `mode`, `client`, the `audio` blob digest and the app's
  `audioFilename`) and `instruction` (the agent-mode capture's `text`, pointing
  back at its recording, and the agent's one-line `agentResponse`).
- **Functions (1)**: `ingest` writes both records off one webhook fire. The id
  is the app's `X-Index-Delivery` when it sends one (with request signing on),
  else the fire id, so a retried delivery updates the same records.
- **Triggers (2)**: `pebble-webhook` receives the POST; `pebble-on-instruction`
  delivers each new instruction to the agent.
- **Agents (1)**: `assistant` reads the open tasks through the `query` host
  function, writes `samples.substrate.reamde.dev/tasks/task` records through
  `write`, and patches its receipt onto the instruction. It names `provider:
  openai`, which creation seeds: key that row.

**The endpoint** is `POST
https://<your-substrate-host>/webhooks/<authority>/pebble-webhook`, where
`<authority>` is the repository's own authority;
`substratectl trigger status` prints the path in its `WEBHOOK` column. It is
open as shipped: adding the sample makes it the repository's own trigger, which the
server does not hold to a key the way it holds a provider's
([decision 0248](decisions/0248-a-webhook-trigger-a-publisher-ships-is-enabled-only-with-a-key-or-a-signature.md)).
A server with [required webhook authentication](operations.md#webhook-authentication)
refuses to add this sample with its open trigger. On a repository that
already has it, set `source.webhook.key` on the `pebble-webhook` trigger
(16 to 128 characters of `[A-Za-z0-9_-]`) and send it as
`Authorization: Bearer <key>`. The default policy also accepts keys in URLs
([functions](functions.md#triggers)). In the Index app (Settings, Webhook),
each gesture has its own URL, headers and payload mode: give both gestures
this one URL with "Send" set to Transcription only or Both, and leave "Sign
requests" off (the door checks its key; the function verifies no HMAC).

**The request** is version 1 of the app's webhook contract
(`coredevices/mobileapp`, `INDEX_WEBHOOK_API.md`): `multipart/form-data` with
`transcription` (text; absent when the mode is Recording only), `audio`
(`audio/mp4`, `<recordingId>.m4a`; absent when the mode is Transcription
only), `recordedAt` (milliseconds since the Unix epoch, as text) and `client`
(the text `ring`). The host stores the audio in the repository's blob store
before the function runs, and the function writes the digest to the
recording's `audio`. The app adds `X-Index-Webhook-Version: 1`,
`X-Index-Trigger` (`single-click-hold` for Hold & talk, `double-click-hold`
for Double click & hold, `test-event` for the app's "Send test event"),
`X-Index-Test: true` plus a `test=true` part on a test event, `X-Audio-Size`
when audio is included, and with signing on `X-Index-Delivery`,
`X-Index-Timestamp` and `X-Index-Signature`; the `pebble-webhook` trigger
declares all of them in `source.webhook.headers`, which is what makes them
reach the function ([functions](functions.md#triggers)). **The gesture
decides the mode**: `single-click-hold` saves a note,
`double-click-hold` saves the recording and writes an instruction, a test
event is acknowledged and saved nowhere, and a request with no gesture header
is saved as a note. To swap the gestures without touching the repository, add
the custom header `X-Pebble-Mode: note` or `X-Pebble-Mode: agent` to a gesture
in the app; it overrides the trigger header. Transcription alone works; the
recording then has no `audio`. One fire, mimicked by hand:

```bash
printf '' > empty.m4a
curl -s -X POST "https://<your-substrate-host>/webhooks/<authority>/pebble-webhook" \
  -H "X-Index-Webhook-Version: 1" \
  -H "X-Index-Trigger: double-click-hold" \
  -F "transcription=call the dentist tomorrow morning" \
  -F "recordedAt=$(( $(date +%s) * 1000 ))" \
  -F "client=ring" \
  -F "audio=@empty.m4a;type=audio/mp4;filename=recording.m4a"
```

Next: [substratectl](substratectl.md), the command line over all of it.
