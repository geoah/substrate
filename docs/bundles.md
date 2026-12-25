# Bundles

A **bundle** is the unit of installation: a closure of declarations and
behavior that teaches the substrate something new, applied as one unit and
removable as one unit. Installing the reading-list sample adds functions and agents;
installing a provider like Google adds account access and sync; installing a
vocabulary bundle adds kinds and rules. All three are bundles — there is no
second word for them, on the wire or anywhere else.

The catalog it comes from holds two sorts of package, and one route adds
either: who keeps the package decides where it lands
([decision 0048](decisions/0048-providers-are-published-samples-are-copied.md),
[0258](decisions/0258-one-catalog-route-adds-a-package-and-keptby-says-who-keeps-it.md)):

| Word            | Means                                                                  |
| --------------- | ---------------------------------------------------------------------- |
| **published**   | a package its publisher keeps (a provider such as `providers.substrate.reamde.dev/google`, a catalogue such as `substrate.reamde.dev/labs`). Adding it lands it under the authority that publishes it, and the publisher ships each change with a version bump the upgrade preview offers |
| **sample**      | a package the repository keeps (`samples/`). Adding it COPIES it into the repository's local namespace, `~` (`samples.substrate.reamde.dev/tasks/task` lands as `~/tasks/task`, the same in every repository), and the copy is the repository's afterwards: writable, and offered an upgrade through the origin stamp adding it left |
| **account**     | one configured connection to a provider: a record of an `accountconfig`-trait kind. The console lists these under **Accounts** on each provider's page |

`keptBy` says who keeps a package, never what it is for. Each catalog entry
says that apart, read from its declarations
([0238](decisions/0238-the-catalog-tier-says-who-keeps-a-package-and-what-it-is-for-is-read-from-its-declarations.md)):
`provider` (it connects the substrate to an outside service), `brings`
(`account`, `tools`, `collections`, `metrics`, `agents`) and `addonFor` (the
provider an add-on extends). Each bundle status carries `provider` and
`addonFor` too, so a reader of the statuses alone can count the providers.

## What a bundle ships

A `bundle` document wears the ordinary
[envelope](data-model.md#the-envelope) (`kind:`, `metadata:`, `data:`, and the
server-owned `status:`) and declares the one **package it owns**. Its `metadata.id` IS that package
([decision 0047](decisions/0047-a-kind-lives-in-a-package.md)): a closure and
the thing that installs it can never be spelled apart, and a document whose id
says anything else is refused naming the package. The package's own word is the
bundle's name and the middle segment of every installed kind's reference, so it
is one lowercase word. Two authorities may publish a package of the same word:
an install writes as the package's own [actor record](api.md#actors), which
links the package by its full reference, so they stay two writers, and every
kind reference carries its full authority, so the two never collide.
`installs:` lists the exact references of everything the closure ships: its [kinds](data-model.md#kinds-and-references),
[traits](data-model.md#traits),
[property types](data-model.md#property-types),
[record mappings](projection.md), [functions](functions.md), and
[agents](agents.md). The reading-list bundle's document, its description elided:

```yaml
kind: substrate.reamde.dev/core/bundle
metadata:
  id: samples.substrate.reamde.dev/readinglist
data:
  authority: samples.substrate.reamde.dev
  package: readinglist
  requires:
    - samples.substrate.reamde.dev/messaging
  installs:
    - samples.substrate.reamde.dev/readinglist/digest
    - samples.substrate.reamde.dev/readinglist/page
    - samples.substrate.reamde.dev/readinglist/findurls
    - samples.substrate.reamde.dev/readinglist/fetchpage
    - samples.substrate.reamde.dev/readinglist/setclass
    - samples.substrate.reamde.dev/readinglist/stampdigest
    - samples.substrate.reamde.dev/readinglist/pageclassifier
    - samples.substrate.reamde.dev/readinglist/curator
    - samples.substrate.reamde.dev/readinglist/weeklyrollup
```

The document's own id is the package it owns
(`samples.substrate.reamde.dev/readinglist`), and every entry in `installs:` is a full
kind reference, never a bare name. The bundle document never travels alone: the
[`package`](vocabulary.md) document that heads the closure, and every member
`installs:` names, belong to the same apply. A closure applied without that
header is refused — `package samples.substrate.reamde.dev/readinglist: no package
manifest declares it` — and `installs:` is held equal to what the package
actually declares, both ways, so a member left out and a name that is not there
are each refused by the same rule: the closure is the package.

Two more fields matter, both covered below. `inputs:` declares the bundle's
configuration needs by name, each naming a kind whose records satisfy it. No
cardinality is enforced on such a kind: any number of records may exist. The
engine resolves one record per input, in order: the bound record (a reference
the bind verb writes on the bundle's own row); else the record whose id is
`default`; else the sole live record of the kind; else nothing. An unresolved
input is a first-class state the bundle's status reports per input; the engine
never tie-breaks. The one input that may resolve to no record and still work
is a published provider's OAuth client, where the operator supplies one
([the operator's OAuth client](#the-operators-oauth-client)). An input with `inject: functions` crosses
into the bundle's function invocations under its name; one without is read by
a host facility alone (the OAuth client). A bundle that needs nothing
declares no inputs, and nothing anywhere implies configuration. The second
field is an optional `oauth2:` block of trusted provider endpoints and
scopes, whose `clientInput:` names the input carrying the client
credentials. A bundle may also
carry `modules:`, inline shared library source its functions import
([Functions](functions.md#shared-modules)); modules are sources rather than
closure members, so they never appear in `installs:`.

The installed callables react through the ordinary machinery: a bundle's
functions and agents run on the same [changelog](changelog.md) every other write
lands in, its [mappings](projection.md) fold provider records onto your people
and tasks, and its writes carry their own machine hands, each an
[actor record](api.md#actors) the install writes: one per function for its
effects, one per agent for its, and the package's own for the declarations
an install lays down.

A bundle need not ship an agent for the owner's assistant to use it: a
function that declares `offer: {agents: true}` is taken as a tool by every
agent whose `toolsFrom` matches it, for as long as the bundle is enabled
([offered functions](agents.md#offered-functions)).

## Install and lifecycle

Installing is one atomic apply of the whole closure: the same admission as any
[vocabulary batch](vocabulary.md#admission), every document admitted or none, active
on commit. The apply replaces the owned package whole, and the loader holds
`installs:` equal to what the package actually declares, both ways, so
nothing is smuggled in or orphaned. **Upgrade is the same verb**, re-applying
the full new closure, and it refuses breakage inside that same transaction, all
problems at once: a dropped kind with live records, a narrowing change that
would strand them (a property dropped or given a new name, a changed property
kind, a removed enum value or state, a newly required property), or the removal
of a callable a live trigger still references. Additive changes (a new kind, a
new optional property, a new enum value or state) admit freely, so ship without
ceremony; [vocabulary evolution](vocabulary.md#vocabulary-evolution-and-the-dialect-contract)
is the full contract a bundle author designs against. Accounts, triggers,
and cursors persist by reference across upgrades.

A **provider** is a bundle whose package a publisher owns, such as `google`,
`github` or `hue`; the shipped ones are all published under
`providers.substrate.reamde.dev` ([the list](#providers)). Adding one from the
catalog writes `source: published` on its package, and from then on only an
install or an upgrade writes its declarations: a `POST …/vocabulary/apply`
naming that package is `403` for every token, because a mirror kind edited
under the sync
that writes it breaks the next sync. Nothing else about the bundle changes.
Its records are the repository's to write, delete and purge, disable and
enable and uninstall work as they do on any bundle, and the upgrade offer is
the same preview and the same button
([decision 0048](decisions/0048-providers-are-published-samples-are-copied.md)).
A token cannot apply the same closure by hand from the shipped files: it
creates a package only in its repository's local namespace, `~`
([decision 0210](decisions/0210-a-token-declares-new-packages-only-under-its-repositorys-authority.md),
[decision 0259](decisions/0259-a-repositorys-own-kinds-live-in-the-local-namespace.md)), so `substratectl add` is the one door. A
copy a repository already holds as `installed`, applied by hand before that
rule, stays editable until adding it again promotes it. The eight well-known
catalogues under `substrate.reamde.dev` (`health`, `labs`, `environment`,
`clinical`, `routines`, `today`, `banking` and `smarthome`) take
the same door and land published the same way ([the catalog](#the-catalog)).

The upgrade has a read-only **preview** beside it: the catalog compares the
shipped closure's declaration versions against the stored ones (the same diff
the boot upgrade runs for core, engine `PlanBundleUpgrade`) and attaches the
result to the catalog read as `upgrade`, with the same refuse-breakage guard
lines the install would refuse on as `blockers`. A preview that cannot run at
all (a database fault, a closure this repository cannot admit) still leaves
the entry in the listing, with one fixed blocker line ("the upgrade preview
failed; see the server log") and no version motion; the error itself goes to
the server log, never to a repository token. The catalog reuses a preview
until the repository's changelog head moves, so a listing read twice with no
write between counts each closure once, and any write, to a declaration or to
a record, counts it again. A PROVIDER is previewed as
shipped, and measured from the shipped version its last install took: the
install stamps it on the package row as `shippedVersion`, and the preview
offers any shipped closure past it. The package's own version is the API's
and only rises, so an install over a package that hand applies ran past the
shipped line (stored 35, shipped 33) lands at stored+1 (36), and the stamp
is what still offers shipped 34. Where the stamp drives the offer, the
preview's `changes` are read by content, each at the version the install
lands it at. The package header counts like any other declaration: a
release that changes its description or its retired names is offered,
naming the package, and lands it at stored+1. A shipped release past the
stamp is offered even when `changes` is empty, because it can change a data
record the closure ships (a trigger) that no declaration diff lists; taking
it lands those records and moves the stamp. A package installed before the
stamp existed is measured from its stored version until its next install,
and so is one applied by hand after an uninstall, which clears the stamp;
a sample installed verbatim is never stamped, because it stays editable
and nothing would record its edits. A SAMPLE is previewed as adding it would land it, copied into
`~`, and only through the origin stamp adding it
left on the copy
([0070](decisions/0070-a-copy-is-upgraded-through-its-origin-stamp-and-requires-pins-a-floor.md)):
the shipped sample moved when its version is past the copy's `originVersion`,
and the copy was edited when its stored declarations no longer hash to
`originDigest`, in which case the preview says `discardsEdits: true` and
adding it again takes the same confirmation a lossy plan does (below). A package
with no stamp is one the user declared or a copy taken before the stamp
existed, and the shipped sample claims no upgrade over it.

The preview also carries the **conversion plan** the install would run
([decision 0067](decisions/0067-a-lossy-conversion-runs-only-with-a-confirmation-bound-to-its-preview.md)):
`steps`, one per record rewrite the closure declares against the live records
(`move`, `rename`, `backfill`, `enter`, `remap` and `null`, [vocabulary
evolution](vocabulary.md#backfilling-and-remapping); `enter` writes a state
machine's initial state onto every record holding none,
[0082](decisions/0082-a-record-meets-a-new-state-machine-in-its-initial-state.md)),
each with the number of live records it touches; `work`, the sum of those counts; `lossy`, true when a
step removes values from the fold (a dropped property nulled, an enum value
renamed onto a value live records already hold); and `planHash` and
`changelogSeq`, the plan's identity and the changelog head it was counted at.
The hash covers the steps and their counts, the id and version of every
record a step rewrites, and the stored declaration of every kind a step
converts.
A `move` step is a whole kind's rows travelling to the kind that named it with
`movedFrom:` ([decision
0078](decisions/0078-a-kind-move-is-ordinary-record-writes.md)): same id, same
properties, every reference at the old kind repointed, the old kind left
declared and empty. It runs first, loses nothing, and is never lossy.
A lossless plan lands on the bare `POST …/add`. A lossy one runs only
with a body confirming what was previewed, `{"confirm": {"planHash",
"changelogSeq"}}`: without it the add is refused with the `lossy` code,
and with a hash that is not the recounted plan's with `conflict`, which is
what a write since the preview to a record the plan rewrites or a declaration
it converts produces: preview again. A write anywhere else moves the
changelog head and leaves the confirmation standing ([decision
0105](decisions/0105-a-lossy-confirmation-binds-to-what-the-plan-affects.md));
a `changelogSeq` past the head is refused with `conflict` too. The console's Providers page offers
**Update** where nothing blocks, asks first (listing the lossy steps) where the preview is lossy, asks first
too, whoever keeps the package, where the preview keeps some kind's history for less time
(`retentionShortens`, listed for review), and states the guard lines where
something blocks; `substratectl add <package>
--allow-data-loss` reads the preview, prints the steps and confirms exactly
that hash. The old values stay in the changelog either way; a lossy step
removes them from the fold and nothing erases them. A plan whose `work` is
above the deployment's ceiling (`SUBSTRATE_CONVERSION_CEILING`, 10000 records
by default, [operations](operations.md#configuration)) is refused and the
preview lists the refusal among `blockers`.

The seeded `core` package is not a catalog entry, so its preview is its own
read: `GET /api/v1/vocabulary/upgrade` answers one entry per package the
binary ships and seeds, `{package, upgrade}` under an `{items}` envelope, with
the same `upgrade` shape.
It is the boot upgrade's decision computed at read against the running
binary, and `available` says the upgrade has not landed here. Two states
follow from `blockers`. Refused: a guard refused the boot upgrade, the
repository opened on its stored declarations and `blockers` carries the guard
lines the server logged, which name the records to migrate. Admitted:
`blockers` is empty (the last blocking record was migrated, or nothing ever
blocked) but the boot upgrade runs only at a repository's first open under a
binary, so the stored declarations stay old until the server starts again.
The boot upgrade has nobody to confirm a lossy plan, so it never runs a lossy
step: a shipped change whose plan is lossy here is refused, and the step is
among the `blockers` with its count, cleared by rewriting the records it
names. `substratectl catalog` prints
every package's motion with `blocked` or, for core, `lands at restart`, and
the steps each upgrade would run beneath.

A changed declaration therefore **must** ship a changed version, or no
repository ever learns it moved; CI enforces that (`mise run kinds:check`,
AGENTS.md).

After that, an installed bundle carries runtime lifecycle **state** the
substrate owns: `disabled`, `uninstalled` and `purging`, each moved by a
`PATCH` of the bundle record
([decision 0033](decisions/0033-the-path-grammar-has-no-separators.md)). Each
transition is guarded by one repository-wide lock: in-flight function and agent
work finishes first, and no new work starts while it runs. A chain of nested
calls acquires the lock once, at its root, and holds it until its last effect
commits, so a nested or cross-bundle call can neither begin after the transition
has returned nor commit behind it.

- **disable** (reversible): the bundle's triggers stop delivering (cursors
  stand still, losing no position) and its functions and agents refuse to run on
  every path — dispatch, the call and chat APIs, host calls, function tools,
  sub-agents. Its config and account records freeze. Its declarations and its
  data otherwise stay untouched, so its kinds keep appearing in the kind
  registry and its other data stays readable and writable. **enable** reverses
  it, and the backlog delivers.
- **uninstall**: the bundle goes. The owned package's declarations (the
  bundle, its kinds, functions, agents, traits, property types, and
  mappings) are torn down through the same admission an apply uses, the
  actor records of the package, its functions and its agents are disabled
  (never deleted, so their old writes still link them), and the delivery
  wiring — every trigger referencing the package's callables — is
  tombstoned in the same transaction, before the dropped-callable guard, so a
  full teardown never refuses on its own triggers. Afterwards the kinds leave
  the registry, the callables stop running, and a read of one is a 404.
  Uninstall is governed by the same refuse-with-instances rule a kind drop is:
  while live data records of the package's kinds exist it refuses with a guard
  error carrying the count. Purge first. Uninstall is not reversible;
  re-applying the closure is a fresh install into an empty package.
- **purge**: the explicit destructive verb, refused while the bundle is live
  (disable it first). It tombstones every live data record of the owned
  package's kinds through the ordinary soft-delete path, connected accounts
  first so their OAuth finalizers run to completion against the still-live
  config, config last. It never touches declarations; it clears the data so a
  following uninstall passes the refuse-with-instances guard. The destructive
  order is disable, then purge, then uninstall.

An installed closure that stops admitting under a newer binary is
[quarantined](vocabulary.md#quarantine), exactly as the shipped vocabulary is,
rather than allowed to brick the repository. On a bundle that means its status
reports `installed: false` beside the `quarantined`/`quarantineReason` pair,
in the list and in the one-bundle status alike;
re-installing it clears the marker, and uninstall still works on one, resolved
straight from its stored rows.

Status is computed, never stored. `GET …/substrate.reamde.dev/core/bundle/status` answers
every installed bundle under an `{items}` envelope and
`…/substrate.reamde.dev/core/bundle/{id}/status` answers
one: `{id, name, authority, package, installed, enabled, inputs, setup,
accounts, functions, kinds, liveRecords, version}`, plus the quarantine pair
when it applies and, on a copied sample, the `origin`, `originVersion` and
`modified` its [stamp](#adding-a-package) carries. On a published package the
catalog installed, `shippedVersion` is the shipped package version that install took,
which can sit below `version`: the API lands every change at stored+1, so an
install over hand applies lands above the shipped number. `id` is the package the bundle
owns, and `name` and `package` are both that package's own word.
`inputs` is each declared input's resolution: `{name, kind, description?,
record?, via?}`,
where `via` names the matching rule from
[the resolution order above](#what-a-bundle-ships) (`bound`, `default` or
`sole`). `setup` lists what stands between the
bundle and every runtime path it ships (`{code, input?, kind?, record?,
message}`: codes `missing`, `ambiguous`, `dangling`, `oauth-client`,
`provider` and `setting`), mirrors only refusals dispatch would actually make, and is
empty when the bundle is ready. `POST …/substrate.reamde.dev/core/bundle/{id}/bind` with
`{input, record}` binds an input to a chosen record (empty `record` unbinds).
Disable, enable, uninstall and purge are runtime state the substrate owns
([decision 0033](decisions/0033-the-path-grammar-has-no-separators.md)), so each
is a `PATCH …/substrate.reamde.dev/core/bundle/{id}` carrying the state change:
`{"properties": {"disabled": true}}` disables (and `false` enables),
`{"properties": {"uninstalled": true}}` uninstalls, `{"properties": {"purging":
true}}` purges. Every path on this page hangs off `/api/v1`, and none of them
names a repository: the token does. The CLI faces are `substratectl bundle
list/status/disable/enable/uninstall/purge` (purge takes `--yes`), plus
`substratectl bundle connect` for the consent flow below; install and upgrade
stay `substratectl apply` of the closure.

## Providers

A **provider** is a package that connects the substrate to an outside
service: the shipped ones are every package under
`providers.substrate.reamde.dev` (`google`, `github`, `linear`, `notion`,
`whoop`, `synci`, `beeper`, `slack`, `slacklive`, `apple`, `applehealth`,
`firecrawl`, `hue`, `huecloud`, `unifi`, `matter`, `homekit`, `switchbot` and
`aqara`), and a package from an authority document is one when it
declares an account kind. For the shipped ones it is read from the tree the
closure came from, never guessed from an OAuth block or from the package's
name: a token or webhook provider may declare no OAuth, and Apple's devices
push, so it declares no account kind at all.

An OAuth provider (Google, GitHub, WHOOP, Philips Hue cloud) ships, on top of the usual closure,
the pieces the substrate's OAuth facility recognizes by
[trait](data-model.md#traits): an `accountconfig` kind (the Connection, one
record per account, required to carry `tokenRef`, `tokenStatus` and
`grantedScopes`) and a client kind wearing the `oauth2` trait — client id and
secret, nothing else — named by the bundle's `oauth2.clientInput`, plus the
trusted `oauth2:` block on the bundle. Every host check compares the resolved
trait reference (`substrate.reamde.dev/core/accountconfig` and its siblings),
so a bundle's own trait wearing a core name cannot counterfeit the interface.
A token provider (Linear, Notion, Beeper, Slack) ships the same
`accountconfig` kind and no `oauth2:` block: the pasted key or token lives on
its `config` record, and the trait's `tokenRef`, `tokenStatus` and
`grantedScopes` stay declared and unwritten.
A pushed provider (Apple) ships neither: an app on the owner's device writes
its records with the owner's token through the ordinary record routes, so
the closure declares kinds and no account, config or function. A webhook
provider (Apple Health) ships the same `accountconfig` kind, no `oauth2:`
block and no `config` record: the sender authenticates with the key on its
webhook trigger, and the owner creates each account by hand.

A provider's records mirror in as ordinary records of the bundle's own kinds,
under ids composed from the provider's own identifiers
([`host.ids.external`](functions.md)), so a re-sync is an idempotent upsert
rather than a duplicate: syncing the same page twice writes the same rows.

## The OAuth facility

The substrate holds the OAuth engine and the credential store itself, as a host
facility, and bundles declare auth rather than implementing it. Two rules keep
a stored row from ever redirecting a credential.

**Provider endpoints and scopes are trusted manifest metadata, never
config-record properties.** A bundle's `oauth2:` block carries
`authorizationEndpoint`, `tokenEndpoint`, an optional `revocationEndpoint`,
`featureScopes` (a map from a declared boolean toggle to the scopes it
requests), and an optional `emailEndpoint`/`emailProperty` pair, the profile
call the facility reads the account's own address from. Start, callback,
refresh and revoke read endpoints only from this compiled metadata, so a
config-row edit can never point a token exchange at an attacker's server.
Endpoints are validated https (http only for a loopback test provider), and
every `featureScopes` key must name a toggle the bundle declares.

```yaml
oauth2:
  clientInput: client
  authorizationEndpoint: https://accounts.google.com/o/oauth2/v2/auth
  tokenEndpoint: https://oauth2.googleapis.com/token
  revocationEndpoint: https://oauth2.googleapis.com/revoke
  featureScopes:
    enabledContacts:
      scopes:
        - https://www.googleapis.com/auth/contacts.readonly
```

A toggle's entry is an object carrying `scopes:`, never a bare list: a keyed map
of lists is the one shape the property dialect cannot state, since `keyed` and
`repeated` are its two containers and a declaration is one or the other. So the
value takes a field, and a bare list is refused naming it.

An entry may also say `access: write` (absent is `read`): the toggle's scopes
let the bundle's code change the provider, not read it, so the console lists
it under what the owner's agents may do rather than what the account brings
in ([0255](decisions/0255-a-providers-writes-ride-toggles-of-their-own-and-a-seeded-secretary-takes-the-providers-tools-by-pattern.md)).
The facility requests both alike. A bundle's status lists every toggle as
`features`, each with its `scopes` and its `access`, which is how the console
compares an account's `grantedScopes` with what it has turned on.

**The requested scope set is derived per consent from the account's enabled
toggles**, unioned through `featureScopes`. A toggle that maps to no scope
requests nothing, which is exactly how a declared-but-unwired feature stays off
the wire. The scopes actually granted, which the provider's answer separates
with spaces or, as GitHub's does, with commas, persist on the account as
`grantedScopes`, so enabling a further stream after the grant landed does not
widen it: the account needs a reconnect before that stream can succeed.

A property's `writer:` backs this on the row: it names the types of
[actor](api.md#actors) that may write the property
([0290](decisions/0290-a-propertys-writer-names-types-of-actor.md)), and an
account kind uses three: `system`, the substrate's own hand, holding
`tokenRef`, `tokenStatus`, `grantedScopes` and the `email` it read from the
grant; `[function, agent]`, the sync's installed code, holding a sync's own
state (`syncToken`, `lastSyncedAt`, `syncStatus`), its resume cursors and the
identity references it mints once it knows whose token it holds
(`account.user`, `account.address`); and `person`, the owner, holding the
feature toggles, `syncFrequency` and `backfillDepth`. A writer is declared on
a property of any shape, a scalar, an object or a reference, and enforced in
the write path for REST and the CLI alike, not just in the console, which
offers only the properties a person may write for editing. The write path
reads the type of the write's actor, and the system may write any property:
the OAuth confirmation patch is the system's, so it writes the facility's own
properties, clears `syncError` and `syncErrorAt` at the bundle tier, and
stamps `syncRequestedAt` at the owner tier as the owner's request
([0176](decisions/0176-a-reconnect-requests-a-sync.md)), each half only where
the kind gives it to the hand it stands for.

An administrator starts a connection with a full-access token. The token
must belong to a person who can still write the account. The whole flow,
including pairing, expires fifteen minutes after it starts.

1. In a browser, `POST /api/v1/oauth/start?pair=0` with the account's full record
   path in `record` (`<authority>/<package>/<kind>/<id>`,
   [0102](decisions/0102-the-oauth-surface-takes-the-full-identity-only.md)).
   For an MCP server use `POST /api/v1/mcp/servers/{id}/oauth/start?pair=0`.
   Open the returned `url` (MCP's `authorizeURL`) in the same browser. The
   response sets an independent, short-lived, host-only Secure and HttpOnly cookie
   for this attempt. Keep the browser signed in.
2. The provider redirects to `GET /api/v1/oauth/callback`. The server checks
   the cookie and the HMAC-signed state, spends its nonce once and exchanges
   the code with PKCE. The grant stays sealed in temporary storage outside
   the account, credentials, changelog and sync. On success a 303 sends the
   browser to `/connect/<id>`. Failure shows only a correlation id.
3. The console sends `POST /api/v1/oauth/consent` with
   `{"id":"<id>","action":"review"}`. Review the repository, record,
   authorization server, provider account where available, granted scopes
   and any MCP destination. If the provider omits the scope field the
   requested scopes are shown. Submit the same request with action
   `confirm` to connect or `cancel` to discard the grant. This requires the
   same browser and bearer session. The server rechecks both the initiating
   and confirming sessions, the person's access, the account version and
   the client and destination settings before committing the credential and
   account change together. Any change requires a fresh start. Sync or MCP
   discovery can now begin. Only confirmation reports success to the tab
   that opened the connection.

For a CLI or native app, use `?pair=1` on either start request. For
older clients that omit the parameter, a start without an `Origin` header
returns a pairing link. With an origin it starts in the same browser.
Both paths require a signed-in browser to confirm the connection.
`substratectl bundle connect <authority>/<package>/<kind>/<id>` prints
the resulting pairing link. Open it in the intended browser, sign in as the
same person to the same repository and check the destination and requested
permissions. The console uses the same review request with the pairing id.
Choosing **Pair and continue** sends action `pair`, spends the link and
starts the browser flow above with its own cookie and provider `url`.
Keep both sessions active until confirmation. Cancelling or abandoning the
flow leaves any previous connection unchanged.

The facility then keeps the grant alive without the bundle: a service loop
trades the refresh token for every credential expiring within ten minutes,
marks `tokenStatus: erroring` when that fails, and skips disabled bundles.
Beside `erroring` it writes `tokenError` (the provider's HTTP status and RFC
6749 error code, never its description) and `tokenErrorAt`, on an account kind
that declares both `writer: system`; a good refresh or a reconnect clears them.
On a `sync`-trait account all three also appear on its `GET
/api/v1/sync/status` row and in the `TOKEN` column of `substratectl sync
status`.
A provider that answers `invalid_grant` has rejected the refresh token itself,
so the loop stops refreshing that credential until a reconnect stores a new
one. Any 4xx answer other than 408 and 429, `invalid_grant` included, also
backs the credential off: neither the loop nor an invocation asks the provider
again for a minute, then two, doubling up to six hours, and meanwhile an
invocation gets the last refusal as the account's `tokenError`. A reconnect or
a good refresh ends the backoff. It lives in memory, so a restart starts it
over. A credential refused until its backoff step reaches an hour (the
seventh refusal, about an hour after the first) is taken off the loop like an
`invalid_grant` one, and its `tokenError` says how many times it was refused
since when and asks for a reconnect; a later refusal of that grant, by an
invocation once the backoff ends, keeps that wording with the count moved on.
A refusal counts only against the grant
it was sent for: a reconnect that lands while the old grant's refusal is in
flight stays `connected`. A 5xx, a 408, a 429 or a network failure is retried
on the next pass and never takes a credential off the loop. Once a refresh is
sent, the call and the store of the fresh token run to their own bounds
whatever the caller does, because a provider that rotates refresh tokens
(WHOOP) has spent the old one by the time it answers; the store's bound starts
once the provider has answered. A store that fails three times keeps the fresh
token in memory and logs an error. The next refresh of that credential tries
to store it first, and until a store lands the kept token stands in for the
stored one, so a refresh that is due sends the kept refresh token, never the
spent one. A restart before a store lands loses it, a reconnect drops it, and
deleting the account revokes it beside the stored token. A process that cannot
write (it lost its writer lease, or it is open read-only) sends no refresh at
all, because the provider would spend the refresh token and the store would be
refused
([0180](decisions/0180-a-refresh-stores-its-rotated-token-and-an-hour-of-refusals-parks-the-credential.md)).
An invocation that refreshes a token on the spot reports a failure the same
way. Two refreshes of one credential never overlap: the second waits for the
first and uses the token it stored. Every token call gives up after 30
seconds.
Deleting a connected account revokes best-effort against the declared
`revocationEndpoint`, deletes the stored credential, and only then releases the
record. A function never sees any of it — its injected config carries a
resolved `token`, never the client secret or the reference.

### The operator's OAuth client

An operator's defaults file may list a published provider under
`oauthClients` with a client id and secret
([operator defaults](operations.md#operator-defaults)). That client is used
only when the provider's OAuth client input resolves to no record at all: no
binding, no `default` record and no live record of the client kind. A record
of the person's always wins, and inputs that resolve wrong keep their setup
item and refuse the flow as before: two records with none bound
(`ambiguous`), a binding to a deleted record (`dangling`), or a record missing
its id or secret (`oauth-client`). The id and the secret come from the same
client, never one from each. Only a package the repository holds as
`published` qualifies, so a copy the repository owns signs in through its own
records.

The operator's client takes the same paths a record's does: the consent, the
code exchange, the refresh, the revoke and a webhook's `oauthClientSecret`
signing key. Its secret stays in the server process: no record, sealed value,
changelog entry, export or function receives it. A function of a provider
signed in this way reads no client record in `config.inputs`, so it calls the
provider's own API, never an `apiBase` a record could name. An invocation
resolves the client input once, and both the record in `config.inputs` and
the client its accounts' grants are checked against come from that one
resolution. The bundle status
lists no setup item for a client input the operator covers, and `GET
/api/v1/operator/defaults` answers one `oauth/<package>` item per listed
provider ([operator defaults](api.md#operator-defaults)).

Each account records the client its grant was issued to, in `oauthClient`, a
`writer: system` object of `clientId` and `source` (`operator` or `own`) that
confirmation writes. Google, GitHub, WHOOP and Philips Hue cloud declare it. A grant works only
with the client that issued it, so the refresh loop and an invocation compare
the record with the client resolving now. On a mismatch the account is not
refreshed, an invocation gets no token for it, and the account reads
`tokenStatus: erroring` with `tokenError` "the OAuth client changed since this
account connected; reconnect the account"; a reconnect records the new client.
An account connected before the record existed counts as connected through the
person's own client. The operator's client serves a provider only where every
account kind of the package declares `oauthClient`, so an install of an older
version keeps asking for a client record until it is upgraded.

The comparison reads the stored token and the account's `oauthClient` in one
statement, and it runs on every read whose token an invocation receives or
whose refresh token is sent, including the reads after a refresh that waited
behind another or was refused while a reconnect landed. A reconnect through
another client between a check and the token's read therefore cannot hand its
token to an invocation built for the old client. The `erroring` stamp resolves
the client again inside its own transaction, which no write of a client record
or an input binding can interleave with, so an owner who removes or restores
their client record before the stamp commits is judged by the client resolving
then. The stamp is written only while the credential is still the one that was
compared, so a reconnect that lands first keeps its `connected`, as a
refusal's stamp does
([0180](decisions/0180-a-refresh-stores-its-rotated-token-and-an-hour-of-refusals-parks-the-credential.md)).
Once the client that issued the grant resolves again, the next refresh that
succeeds clears the stamp; a token without expiry is never refreshed, so the
next invocation that receives it clears the stamp instead.
If the operator removes a provider from `oauthClients`, an account connected
through its client has no client to refresh through: nothing is sent to the
provider, and at its next refresh or invocation the account reads `erroring`
with the same reason.

## Settings

A bundle that needs one key and one URL for the whole repository does not
declare a kind for them. It ships two ordinary records instead — a core
`setting` for a plain value and a core `secret` for credential material — and
the user fills them in
([record 0076](decisions/0076-a-bundle-ships-its-settings-as-core-setting-and-secret-records.md)).
Nothing new is parsed: a closure already carries data records, so a bundle
declares a setting by writing an empty one.

**The id is the ownership.** A setting's id is `<bundle id>/<name>`, and the
bundle id is `<authority>/<package>`, so the Firecrawl provider ships
`providers.substrate.reamde.dev/firecrawl/apiKey`, and a sample's settings
move into `~` with the rest of its closure when it is added
(`~/readinglist/denyDomains`). Two bundles may each own an `apiKey`, and the prefix
is the only thing that says whose a record is — a hand-written record under
another bundle's prefix is that bundle's setting.

```yaml
kind: substrate.reamde.dev/core/secret
metadata:
  id: providers.substrate.reamde.dev/firecrawl/apiKey
data:
  properties:
    displayName: API key
    required: true
```

A `setting` carries `value` as a string plus a `type` hint the engine holds it
to on write — `string`, `url`, `int`, `bool`, or `enum` with a `values` list —
so a value that does not parse is refused naming the property. An empty value
is always admitted, because empty is the unfilled state every shipped setting
starts in. A `secret` has the same fields with `value` typed `secret`: sealed
at rest and never read back over the API. Instead of a value it may name one of
the user's own [secrets](secrets.md) in `valueFrom`, which only the user
chooses; the functions read the same `config.settings.<name>`. The type is a hint on a record, not
a property type in the kind system, so a richer shape (an object, a list) is
still a kind of the bundle's own.

Every setting and secret under a bundle's prefix reaches its functions as
`config.settings.<name>`, the secret in plaintext inside the runner boundary
and held there by the invocation scrubber, exactly as an input's secret is
([Functions](functions.md#the-sdk)). A secret whose id is one name, without a
package before it, is the user's own and reaches no package by itself. A
`required` one whose value is still empty is a setup item on the bundle's status, coded `setting`, so the
console's provider page asks for it. Purging a bundle removes its settings;
uninstall leaves them, as it leaves every record.

**The operator's key.** A published package the deployment's
[operator defaults](operations.md#operator-defaults) file lists under
`functionSecrets` may run on the operator's key. While the package's own
`apiKey` secret is empty, a call of a function the file names gets that key
as `config.settings.apiKey` and no other setting beside it, so a value the
person wrote never reaches a call the operator pays for. The call reserves the
file's `pricePerCall` against the day's allowance first, and is refused with
reason `quota` when it does not fit; a trigger of that function waits at the
limit instead, unclaimed, and the first dispatcher pass after the reset
delivers it. A paged drain the limit stops after its first page parks
instead, keeping its checkpoint, and a retry after the reset resumes it. The
key never becomes a record, and the
empty secret is no setup item while the operator covers it. A key the person
writes wins, and clearing it returns the calls to the operator's
([0234](decisions/0234-firecrawl-is-a-provider-whose-tools-are-offered-to-agents.md)).

## Connections

A **Connection** is one configured provider account: a record of an
`accountconfig`-trait kind. Its operational health lives on the record, held
there by the OAuth facility rather than by hand: the token reference, a
`tokenStatus` (`pending`, `connected` or `erroring`), and the `grantedScopes`
the account actually holds. A single provider can back several accounts, so a
Connection is one account, not one provider. The client record is ordinary
too — several may exist, resolution picks one — and until the client input
resolves to a record carrying its credentials, the status says so and the
OAuth flow refuses.

A connected Google account reads back as:

```yaml
kind: providers.substrate.reamde.dev/google/account
metadata:
  id: george-work
data:
  properties:
    email: george@example.com
    tokenStatus: connected
    grantedScopes:
      - https://www.googleapis.com/auth/contacts.readonly
```

The console lists these under **Accounts** on each provider's page, one row
per account, read from the native `accountconfig` records that provider
bundles ship. It pages every implementor of the `accountconfig` trait, which is a plain query
(`GET /api/v1/records?filter={"implements": "accountconfig"}`, with
`…/trait/{id}/implementors` for the kinds themselves), because implementing a
trait is queryable.

### The sync trait

The token is the facility's; the synchronization is the bundle's, and until
[decision 0085](decisions/0085-a-sync-is-a-core-trait-the-dispatcher-stamps.md)
the substrate had no word for it: each sync function wrote its outcome onto
the account as free text under names it chose, and the console could show
token status only. The core **`sync`** trait is that word. An account kind
binds it beside `accountconfig` and redeclares its twelve properties, each
with a `writer:` — the PERSON's two hands, and the SYNC's ten:

```yaml
traits: [substrate.reamde.dev/core/accountconfig, substrate.reamde.dev/core/sync]
properties:
  syncRequestedAt:    {type: datetime, writer: person}             # Sync now
  syncPaused:         {type: bool, writer: person}                 # Pause / Resume
  syncState:          {type: string, writer: [function, agent]}    # never | running | ok | erroring | throttled
  syncMessage:        {type: string, writer: [function, agent]}    # the one human line
  lastSyncedAt:       {type: datetime, writer: [function, agent]}
  lastSyncStartedAt:  {type: datetime, writer: [function, agent]}  # stamped by the dispatcher
  lastSyncDurationMs: {type: int, writer: [function, agent]}       # stamped by the dispatcher
  syncRequestedAck:   {type: datetime, writer: [function, agent]}  # equals syncRequestedAt once served
  syncProgress:       {type: json, writer: [function, agent]}      # {phase, done, total, pending}
  syncError:          {type: string, writer: [function, agent]}
  syncErrorAt:        {type: datetime, writer: [function, agent]}
  syncStreams:        {type: json, writer: [function, agent]}      # name -> {cursor, lastAt, pending, state, message, requestedAck}
```

(Flow mappings here for the page's width; a shipped declaration writes each
as a block, which is what `lint:yaml` admits.) The state is a plain string,
not a `state` machine: the substrate and the body both write it and no move
between its five words is illegal, so a machine would only refuse a sync
([0019](decisions/0019-a-lifecycle-is-a-state-machine-only-where-the-substrate-owns-it.md)).
`syncProgress` and `syncStreams` are `json`, because a trait contracts a
datatype and their shape is this prose: progress is one bounded drain's
`{phase, done, total, pending}`; streams is a map from a stream's name to its
own `{cursor, lastAt, pending, state, message, requestedAck}`, so a provider
with several streams (Google's contacts, Gmail, calendar and Drive) reports each.

**What the engine does with it.** Around a record-sourced delivery of a
binding record whose `when` passed, to a function of the package that
declares the kind, the trigger dispatcher writes
`syncState: running` and `lastSyncStartedAt` before the body runs, in a
transaction of its own so the run is visible while it runs; `ok` and
`lastSyncDurationMs` in the transaction that commits the body's last effects
(`ok` only where the body left the state at `running` — a body that wrote
`throttled` or `erroring` itself has said more than the engine knows, and a
run that ends `ok` clears a `syncError` and `syncErrorAt` older than the run);
and `erroring`, `syncError` and `syncErrorAt` in the transaction that parks a
delivery that failed out, so no reader meets a parked delivery whose record
still says `running`. An OAuth reconnect clears the error pair too, at the
bundle tier, and leaves `syncState` for the next run; on an account that has
synced before and is not paused it also stamps `syncRequestedAt`, at the owner
tier, so the account's on-request trigger runs that next run now. The clear,
the request and the new `tokenStatus` are one patch, so the trigger sees them
in one change and fires once. A first connect stamps no request: the
on-connect trigger runs the first sync
([0176](decisions/0176-a-reconnect-requests-a-sync.md)). The stamps are written under the CALLABLE's own actor at
the bundle tier, the write context the body's effects use: `writer: [function,
agent]` holds, and a record trigger never delivers its own callable's writes, so a
stamp cannot fire the trigger that made it. A record whose owner set
`syncPaused` has those deliveries settled as skips, so a pause stops the sync
without the body knowing. A function of any other package triggered on the
same record (an identity resolver, a mirror) is not the sync: its deliveries
run as any other delivery does, paused or not, and the dispatcher stamps
nothing around them. At open, a record still `running` becomes
`erroring: interrupted`, because a repository has one writer
([0083](decisions/0083-a-repository-has-one-writer-and-a-second-is-refused-at-open.md))
and nothing can be in flight. A SCHEDULE-sourced delivery names no record, so
the dispatcher stamps nothing around the shipped bundles' hourly runs: there
the body's own writes are the whole truth, with one addition. A write by the
kind's own package (its package actor, or one of its functions or agents) that
moves `lastSyncedAt` and leaves `syncState` at `ok` also clears a `syncError`
and `syncErrorAt` older than the new `lastSyncedAt`, unless the write names
either half of the pair itself. An account that recovers on the schedule
stops showing its last failure.

**What the body does with it.** Everything else, through `host.effects.patch`
on the account, in the same patch it already makes: `lastSyncedAt` and
`syncMessage` when a run finishes, `syncState` too on a schedule run (the
dispatcher is not there to write it), `syncProgress` while a drain pages,
`syncStreams.<name>` for each stream it owns, `syncError` and `syncErrorAt`
when it records a failure without raising, and the acknowledgement of a
request. `throttled` is the word for a provider holding the sync back that
will let it through on its own: a 429's `Retry-After`, or a provider the body
cannot reach at all and will try again (Beeper Desktop on a sleeping computer,
[0183](decisions/0183-an-unreachable-beeper-desktop-throttles-the-sync-and-throttled-reads-as-waiting.md)).
Its reason goes in `syncMessage`, and the console words it as waiting, not
failing. Beeper's unreachable stamp writes no `syncError`; a rate-limit
`throttled` stamp may (Google, GitHub and Linear record the 429 in the
pair). A record-sourced run that meets a failure it already recorded still
writes the failing `syncState`, and leaves an error pair the account holds as
it stands: the settle reads a `running` it finds as a healthy run and clears
the pair.

**How a failure is worded.** `syncMessage`, `syncError`, a stream's
`message` and a per-item status are read by the owner, so their first line is
a sentence: what failed, why, and what to do about it, in the provider's own
terms ("Notion no longer accepts the token. Paste a new one on the Notion
settings."). It carries no error code, exception name or URL path, a status
number appears only in parentheses where it adds something ("Slack had a
problem on its side (HTTP 503)"), and a failure that passes on its own says
so. Whatever the
provider or the library said goes on the lines after it: the console shows the
first line and folds the rest under Technical details. A cap on the field cuts
the technical part, never the sentence. A connect the sandbox refused (the
body sees `EACCES`) names the address and the operator's variable,
`SUBSTRATE_SANDBOX_EGRESS_ALLOW`, because the gate's own explanation reaches
only the server's log when the body records the failure without raising. The
OAuth facility's `tokenError` follows the same rule.
A write to `syncStreams` merges one stream at a time: each entry it
names replaces that stream's entry, a null entry removes one, and the rest
stand, so two functions that keep separate streams of one account write
their own entries without undoing each other's.
The **request pair** is how Sync now works: the owner stamps
`syncRequestedAt`; an on-request trigger on the account kind, guarded on the
stamp being unanswered, fires the function; the function writes
`syncRequestedAck` equal to the stamp it served. A provider with several
functions answers per stream inside `syncStreams.<name>.requestedAck`, guards
each trigger on its own stream's answer, and writes the account-level
`syncRequestedAck` once every enabled stream has answered — the shipped
Google bundle's four `google-<stream>-on-request` triggers are the worked
example, `coalesce: true` so one request is one delivery per stream.

**Reading it.** `GET /api/v1/sync/status` lists every binding record's
sync properties joined with the status of the record triggers on its kind
(cursor, head, lag, parked, pending), one row per account. The row also
carries the OAuth facility's `tokenStatus`, `tokenError` and `tokenErrorAt`
off the same record, so a reader of the status alone can tell a failing
sign-in from a failing run. A refusal (a 4xx such as `invalid_grant`) needs a
reconnect; a 5xx or a timeout clears on the next good refresh. The row's
`parked` also counts the parks of a schedule or webhook trigger that fires
the same callable (a scheduled run names no account, so each account of the
kind counts it), and `lastParkedError` and `lastParkedAt` give the newest
park's first error line and when it parked. A schedule's parks leave the
count when a later fire of the same trigger settles, which retires them
([functions](functions.md#driving-triggers)). An account's own parks (a
request or connect delivery of its record) leave it when a later delivery
of the same function on that account settles ok and leaves the account at
neither `erroring` nor `throttled`
([decision 0178](decisions/0178-a-sync-delivery-that-settles-ok-retires-the-accounts-older-parks-of-the-same-callable.md));
`substratectl sync status` prints the same, and the console renders it on
each provider's page, with a Sync section on the record page of any binding
kind. A function that keeps one stream declares it as `stream: <name>`, the
key its code writes under `syncStreams`, and a park of a trigger that fires
it also marks that stream `erroring`, with the park's first error line as
its `message`, while the park is newer than the stream's `lastAt` (a
scheduled park marks the stream on every account that lists it). A function
without `stream`, such as Slack's and Beeper's, which keep several streams in
one body, leaves the streams as the body wrote them and marks the account
alone.

**Migrating a bundle.** Bind the trait, declare the twelve properties with
their writers, add the `syncStreams`/`syncState`/`syncMessage`/`syncRequestedAck`
writes beside the patch the function already makes, add an on-request
trigger per function, and bump the package version: every step is additive,
so the upgrade lands on live accounts without a conversion. Keep the
bundle's own free-text status properties (`syncStatus`, `<stream>SyncStatus`)
through that version so a reader of the old shape keeps working; drop them at
the next major. Of the ad hoc fields the shipped and third-party bundles
carry today, `syncStatus` maps onto `syncMessage` (its `erroring: …` prefix
onto `syncState: erroring` plus `syncError`), `lastSyncedAt` is the trait's
own, `syncRequestedAt` is the trait's own, a per-stream `<stream>SyncRequestedAck`
lands as `syncStreams.<stream>.requestedAck`, `syncCursors` or `streamCursors`
land as `syncStreams.<stream>.cursor`, `syncPending` or `<stream>Pending`
queues land as `syncStreams.<stream>.pending` (a count) or as
`syncProgress.pending` for one drain, and `<stream>LastSyncedAt` as
`syncStreams.<stream>.lastAt`. A body's private resume state (a sync token, a
history id, a backfill anchor, a page token) has no home in the trait and
stays the bundle's own property; a stream's cursor may still be echoed as a
count into `syncStreams.<stream>.cursor` for the page to read.

## The catalog

The **catalog** lists everything shipped in the binary, in the two sorts
[0048](decisions/0048-providers-are-published-samples-are-copied.md) draws:
the nineteen **providers** under `kinds/providers.substrate.reamde.dev`, the
eight well-known **catalogues** under `kinds/substrate.reamde.dev`
(`health`, `labs`, `environment`, `clinical`, `routines`, `today`,
`banking` and `smarthome`),
which are added the same way and are no providers, and the
ten **samples** under `samples/` (`people`, `tasks`, `messaging`,
`calendar`, `scheduling`, `ink`, and the worked examples `llm`, `notes`,
`readinglist` and `pebble`). A catalogue is a first-party package:
it lands under `substrate.reamde.dev`, published, and upgrades from the
catalog as a provider does, but no seed writes it
([0192](decisions/0192-observations-is-seeded-and-the-well-known-catalogues-are-first-party-packages.md)).
A repository takes a sample
itself: registration seeds
`substrate.reamde.dev/core`, `llm`, `console` and `observations` and the
`llm` sample's three keyless `provider` rows (`openai`, `anthropic`,
`gemini`), and adds no sample.

The catalog is a read model over the bundle closures baked in, parsed once at
boot: each entry carries `id` (the package it ships), `name`, `authority`,
`package`, `description`, `version`, `keptBy` (`publisher` or `repository`), `inputs`, `requires`,
`requiresAtLeast`, `suggestedMappings` (each with the state it has here, and
the ids it lands under, below), the held copy's `origin`, `originVersion` and
`modified` where this repository holds one, and `closure`, which previews the
`kinds`, `traits`, `functions` and `agents` it declares (each with its
description), its `mappings`, its `triggers` with the callable each invokes,
and the `records` the add writes beside them (a bundle's triggers, the
llm example's provider rows), so the console can show what the package will
add before it runs. Every one of those is a record: the declarations are
records of the core meta-kinds, and `records` are ordinary rows the moment
they land. A shipped directory carrying no bundle document is not an entry, and a
malformed one is dropped with a logged warning rather than failing the whole
catalog.

`requires` is the entry's declared vocabulary dependency: the packages its
mappings, references and trigger subscriptions point at. Adding a package
resolves a requirement the catalog PUBLISHES (a provider or a catalogue):
one the repository lacks, or holds under its `requiresAtLeast` floor, is
added first, the same way and its own requirements first, so adding
`whoop` adds `health` and adding `slacklive` adds `slack`
([0192](decisions/0192-observations-is-seeded-and-the-well-known-catalogues-are-first-party-packages.md)).
Each requirement commits on its own, before the bundle that needs it, so a
bundle refused after its requirements landed leaves them installed, as
adding them one by one would have. The upgrade preview stages the same
requirements ahead of the closure, so an upgrade that brings one is offered
unblocked and lists what the requirement adds.
A required SAMPLE is never taken for you, because a copy is the owner's to
take: adding `tasks` to a repository that has not added `people` is
**refused** by the ordinary admission, before anything is touched, with a
problem naming what to add first, and that order is yours.

`requiresAtLeast` is the floor under a requirement
([0070](decisions/0070-a-copy-is-upgraded-through-its-origin-stamp-and-requires-pins-a-floor.md)):
a map on the bundle document from a package `requires` lists to the least
package version that satisfies it, `samples.substrate.reamde.dev/people: 4`.
A minimum is the whole grammar: a copy's version only rises, so an exact pin
or a ceiling would refuse the next fix to the very package the closure needs.
Admission compares the floor against the stored package version and refuses
while the repository holds the package below it, naming both versions; the
loader refuses a key `requires` does not list, a value that is not an integer
of at least 1, and any other constraint key. The shipped samples pin the
versions they were verified against, so adding `tasks` over a `people`
copy taken before version 4 says to add `people` again first, and the
console reads the floor against each held bundle's `version` before the button
is pressed. The floor binds a COPY
([0100](decisions/0100-a-requires-floor-binds-a-copy-not-a-hand-declared-package.md)):
against a `people` the repository declared by hand in `~`,
whose version line has nothing to do with the sample's, adding it drops the
floor from the landing bundle and the requirement is met by name, with the
closure's pins holding the package to the kinds it declares.
`requiresAtLeast` is a dialect key
([0020](decisions/0020-dialect-keys-are-reserved-not-tolerated.md)): a binary
from before it refuses a closure that carries one.

`GET …/catalog` lists every shipped bundle under an `{items}`
envelope, each flagged `installed` for this repository;
`GET …/catalog/{id}` is one entry with its closure, and an
unknown id is a 404 `not_found`. The id is a package identity, so it carries a
`/` and a URL percent-encodes it once:
`…/catalog/samples.substrate.reamde.dev%2Ftasks`.
The closure names every kind, trait, function, agent, mapping and shipped
record, each declaration's description beside it, and in `kindPurposes` each
kind's declared [`purpose`](decisions/0133-a-kind-declares-its-purpose.md)
(absent where the kind declares none, which reads as `primary`), so a client
can tell a sample's collections from its machinery before taking it.

<!-- The anchor keeps decision record 0166 resolving: it links
#the-two-doors, and an accepted record's body may not change. -->
<a id="the-two-doors"></a>

### Adding a package

The add route is a thin wrapper over the ordinary apply, never a parallel path:
it applies the entry's closure exactly the way `substratectl apply -f
bundle.yaml -f triggers.yaml` does: the declarations through the batch
[admission](vocabulary.md#admission), the delivery wiring as ordinary records,
both committing as one repository transaction. It is idempotent, so a
second call changes nothing: a declaration counts as changed only when its
coerced form differs from its stored row (a reference compared as the `{ref:
…}` object the row holds, a duration in its normalized spelling), so taking an
unchanged closure again writes no changelog entry and keeps every version.
It is refused with a 403 for any [actor](api.md#actors) but the
person, and an assistant at the MCP door, which acts as the owner, before
the closure is touched: taking bundle code is a person's action.

Adding a package writes a shipped data record (a record view, a metric record, any
record a closure ships beside its declarations) only where no other hand ever
wrote or deleted the one at its id: every entry in the record's changelog is
the closure's own package actor's, the core package's (the seed) or the
system's. An edit, a removed property and a deletion stay as they were left
through every add and upgrade, whoever made them: the owner through any
client, an agent, a function or another bundle. A record only the closure and the engine wrote takes the
newer shipped one. Triggers are the exception: they name the callables the
same closure ships, so the route writes them, unless a live trigger with the
same id delivers to another package's callable, which the route refuses with a
409 naming both rather than repoint someone else's delivery
([0192](decisions/0192-observations-is-seeded-and-the-well-known-catalogues-are-first-party-packages.md)). To take a newer shipped
record over an edited one, apply the shipped document by hand
([0166](decisions/0166-a-record-page-layout-is-a-record-in-a-seeded-console-package.md),
[0191](decisions/0191-a-shipped-record-is-held-by-any-hand-but-the-one-that-ships-it.md)).
Purge the record first: `apply` never prunes, and a put at a tombstone
restores the old properties, so a property you added survives anything
short of a purge. A provider's or a catalogue's record keeps the ids and
references it ships with, so its file applies as it stands. For the
`health` catalogue's sleep view:

```bash
bin/substratectl delete --purge substrate.reamde.dev/console/recordview substrate.reamde.dev/health/sleep
bin/substratectl apply -f kinds/substrate.reamde.dev/health/views.yaml
```

The file holds one other view, the workout's, and the apply writes it back
to the shipped view's properties, undoing any edit you made there. To take
one view alone, copy the file, delete every other document from it, and
apply the copy. A sample's record is different: adding the sample moved it
into `~`, while the shipped file still names
`samples.substrate.reamde.dev` in its ids and references. Applied unchanged,
that file writes records of a copy the repository may not hold and leaves
the copied record alone, and `--as-mine` does not help, because it
rehomes from the authority a declaration names and a data file holds none.
Rewrite the authority with `sed` first (`sed
's|samples\.substrate\.reamde\.dev/|~/|g'`), the same in every
repository.

`POST …/catalog/{id}/add` takes either sort, and who keeps the package
decides where it lands ([0258](decisions/0258-one-catalog-route-adds-a-package-and-keptby-says-who-keeps-it.md)). Its body is optional:
`confirm`, above, and for a published package `expect`, the `version` and
`digest` the reader reviewed. A **published** package, a provider and a
catalogue alike, lands verbatim, under the authority that
publishes it, with the shipped version it
took stamped as `shippedVersion` on the package row, and the version bump the
publisher ships next is what the upgrade preview above offers.

A **sample**'s closure is COPIED into the repository's local namespace, `~`,
first ([decision 0259](decisions/0259-a-repositorys-own-kinds-live-in-the-local-namespace.md)):
`samples.substrate.reamde.dev` is read where the closure names something, and
there it becomes `~`: the ids, the declared `authority`, the reference pins,
`installs` and `requires`, a function's `writes`, a mapping's `from`/`to`, a
record the closure carries (its kind, its id, a trigger's selectors and
callable), and a kind reference a function's source or an agent's prompt
spells whole (`"samples.substrate.reamde.dev/tasks/task"`). Every other
mention stays as written: a URL's host or path, a port, an email address, a
word in prose. Only then does the closure meet admission, and a declaration
that still mentions the placeholder is refused. So
`samples.substrate.reamde.dev/tasks/task` lands as `~/tasks/task`,
`source: installed` and writable through the API, and the bundle record it
lands as is `~/tasks`, not the id the request named. It lands at
`~/<package>` in every repository, so two people's copies of `tasks` are one
kind, `~/tasks/task`, from one origin. What it landed belongs to the repository; the upgrade a later
binary offers it is adding it again, previewed through the stamp below. `requires:`
and `requiresAtLeast:` move into `~` with everything else, so adding `tasks`
before `people` is refused by the ordinary admission naming
`~/people`, the sample to add first.

The copy records where it came from. Adding a sample stamps three managed
properties on the landed package row: `origin`, the shipped bundle id
(`samples.substrate.reamde.dev/tasks`), `originVersion`, the shipped package
version it was copied at, and `originDigest`, a digest of the declarations it
landed. The bundle status and the catalog entry carry `origin` and
`originVersion` back, plus `modified`, which the server derives by recomputing
the digest from the stored declarations: a kind, trait, property type, mapping,
function, agent or bundle document edited, added or removed since the copy
was taken reads `modified: true`. Versions alone could not say so, because a kind edit
moves the kind's version and not the package's, and an addition moves nothing.
`modified` covers declaration data only: labels, annotations and the data
records a sample ships beside its closure do not flip it.
Adding a published package stamps no origin (only its `shippedVersion`), and neither
does a hand `apply -f` unless the request names an `origin`: `substratectl apply --as <authority>` sends
the package the input was authored as when the input carries its package
document (one package per run; an input carrying several is refused, since
one request names one origin), and the server records the claim as adding a sample records its
own, with a digest of what landed
([0070](decisions/0070-a-copy-is-upgraded-through-its-origin-stamp-and-requires-pins-a-floor.md)).
So a package with no `origin` is a published package, the repository's own
from the start, or a copy taken before the stamp existed, which nothing
reconstructs.

**The stamp is the sample's upgrade path.** The catalog previews a stamped
copy against the shipped sample, copied into `~`, exactly as the provider preview
above: `upgrade.available` when the shipped version is past `originVersion`
(or a declaration moved), the same `changes`, `blockers` and conversion plan,
and `discardsEdits: true` when the copy was edited since its stamp, because
adding it again replaces the package whole (record 0048) and every edit goes with
it. That preview stays on the entry even when nothing shipped moved, so
adding it again can be confirmed. The add route refuses it over an
edited copy the way it refuses a lossy plan, `403 lossy`, until the body
carries `confirm: {planHash, changelogSeq}` from that preview; the hash binds
the edited state, so one more edit refuses it as one more write to a record
the plan rewrites does. A
confirmed add re-stamps the copy, and it reads pristine again. The
console offers Upgrade on a moved sample through the add route,
asks first where the copy was edited, and sends the confirmation on Add
again too; `substratectl add <sample> --allow-data-loss` reads the preview,
says what goes and confirms exactly that plan. A hand `apply --as` over an
edited copy is refused the same way, and `apply --as --allow-data-loss`
previews with the origin (`POST /api/v1/vocabulary/plan` takes `origin` too)
and confirms.

`expect` on a sample is refused with 400 `bad_request`: no publisher keeps a
sample, so there is no published version to expect. Adding a sample always
copies it, and no route admits one verbatim under the placeholder authority
([0258](decisions/0258-one-catalog-route-adds-a-package-and-keptby-says-who-keeps-it.md)).

**No provider requires a sample package, so every provider installs on a
bare repository.** A provider ships mirror kinds in its own shape and writes
nothing else: no reference pinned at a sample kind, no core row. So the
console can add any of them to a repository that holds no sample,
and the console's Add button is never disabled for a missing requirement. The
eleven that require anything require a published package, which their Add
takes first: `slacklive` requires the Slack provider and writes its rows
([0168](decisions/0168-a-provider-s-live-events-ship-as-an-opt-in-bundle-that-requires-it.md)),
`whoop` and `applehealth` require the `health` catalogue their adapters
write
([0192](decisions/0192-observations-is-seeded-and-the-well-known-catalogues-are-first-party-packages.md)),
`synci` requires `banking` in the same way, and `hue`, `huecloud`, `unifi`,
`matter`, `homekit`, `switchbot` and `aqara` require
[`smarthome`](smart-home.md). `huecloud` requires `hue` too, whose kinds it
fills.

What reaches a `person`, an `emailmessage` or a `task` is the mapping the
repository declares, from a mirror onto a kind of its own. A mapping onto a
kind is the declaration of the package that owns that kind
([decision record 0049](decisions/0049-the-owner-of-a-mappings-target-declares-it.md)),
and the mapping BRINGS THE SLOT WITH IT: installing it synthesises the subject
reference on the mirror kind, named by the mapping's `property` and pinned at
its `to`
([decision record 0096](decisions/0096-a-mapping-synthesises-its-subject-slot.md)).
A provider therefore declares no slot at all — it ships GitHub, or Google, or
Linear, and nothing that names a word its consumer might use. Until a mapping
lands the mirrors sync and reach nothing, which is the whole of what an install
delivers.

### Suggested mappings

A sample ships the mappings the repository would otherwise have to write. The
`people` sample declares four, onto its own `person`: from GitHub's `user`,
from Google's `contact` and `emailaddress`, and from Linear's `user`. The
`tasks` sample declares one, from Linear's `issue`
onto its own `task`. They are the sample's declarations, under its package, so
adding it lands them as yours: edit them, delete them, version them like
everything else you own.

A suggested mapping names a kind in a package you may not have, and admission
refuses a mapping whose source kind is absent or shaped wrong. So **adding a sample
is conditional**: a suggested mapping (and its `installs:` entry) is admitted
only where this repository can resolve it, and dropped otherwise. Adding
`people` to a repository with no provider lands three kinds and no mapping,
rather than being refused for vocabulary you never asked for. A hand apply of
the same files, copied into `~` with `substratectl apply --as-mine`, takes only the `waiting` half of this rule, with `substratectl
apply --hold-waiting-mappings` (`holdWaitingMappings` on `POST
/api/v1/vocabulary/apply`): it holds back the mappings whose provider is absent
and reports them as `waiting`, and a `blocked` mapping still refuses the whole
batch ([decision 0106](decisions/0106-the-apply-door-holds-back-a-mapping-whose-provider-is-absent.md)).

Every door and every surface says which of four states each mapping is in. The
state is the MAPPING RECORD's, not the provider's: installing GitHub lands
mirror kinds and nothing else, so "GitHub is installed" and "GitHub identities
reach my people" are two different answers.

| State     | What it means                                       | What lands it            |
| --------- | --------------------------------------------------- | ------------------------ |
| `landed`  | the declaration is here; the projection runs        | nothing left to do       |
| `ready`   | the provider is here and the mapping fits it        | add the sample again     |
| `waiting` | the provider package is absent                      | add it, then add the sample again |
| `blocked` | the provider is older than the mapping needs        | upgrade it, then add the sample again |

`blocked` carries the resolution problems with it (a mapped property, a match
probe or a `from` kind the installed version does not declare), so a mapping
the shipped sample outgrew names what to fix instead of failing the add. A
SUBJECT SLOT is never one of them any more: the mapping synthesises its own
(record 0096), and the one thing that can go wrong there is a collision with a
property the mirror declares for itself.

**Adding a provider does not land a mapping.** Add the sample AGAIN,
which is what applies the closure with the mapping in it. That second add
REPLACES the package rather than merging into it, the cost every second add
carries
([0048](decisions/0048-providers-are-published-samples-are-copied.md)): a kind
or a property you added since is dropped by it, or the narrowing guard refuses
it while live records hold the old shape. Every surface that offers the
second add says so: the console puts an **Add again** action on the page
of a held sample whose mapping is `ready` and states the replacement in the
confirmation, and `substratectl add` prints the same warning beside each
line.

**A landed mapping changes how you may write its target.** Nothing external
names a subject, so once a mapping points at your `person` or your `task` their
ids are server-assigned: `apply -f` of a new task carrying
`metadata.id: groceries` is refused from that moment on (0049, `checkCreateID`).
Addressing a record that already exists is not naming one, so an update by id
keeps working.

**No sample ships a mapping onto a message, a thread or a calendar event**, and
that is a limit rather than an omission. A mapping's only creator is a shell
mint, a bare subject with no references, and `emailmessage` declares a required
`thread` reference a shell cannot fill (0049 records it). A repository that
wants its own message or event rows writes them from a function of its own,
reading the mirrors.

What lands either way is a copy: the bundle's own declarations, written into
this repository's changelog by the package's own actor. So the
catalog is the source and the changelog is the truth, and nothing on the
serving path reads the catalog again. The response is the landed bundle's
computed status. Uninstall, disable, enable, and purge are the lifecycle verbs
above; the catalog does not duplicate them.

The CLI faces are `substratectl add <package>` for the add route, and
`substratectl apply -f <files> --as-mine`, which runs the same copy into `~`
client-side over files on disk.

The shipped bundles, one by one (what each declares, its functions and its
triggers), are the [Bundles catalog](bundles-catalog.md).

## Packages published through authority documents

The catalog also resolves a package id through its publisher's authority
document. Use the same add command or catalog add route as for a
shipped provider. Requirements can come from either source; shipped ids
always use the binary. The package page identifies the publisher and its
document, or says that it came from a file on this server.

Published packages keep their release version and closure digest.
Reinstalling a held version with different bytes or installing an older
release is refused. Additive kinds-only releases may refresh automatically;
other changes remain an upgrade offer, and so does a release that keeps any
kind's history for less time than the one held: the offer names each such
kind ([retention](vocabulary.md#the-reserved-keys)). An offer names connected app builds
holding a narrowing release back.

**Take over…** makes a document-published package yours to edit and stops
publisher upgrades. Your records remain in the package.

An agent can consume an input of kind `substrate.reamde.dev/llm/provider`
by naming it in `providerInput`, beside its ordered `models` list. It
uses the same bound, default, sole resolution as other inputs; it does
not need `inject: functions`. The owner's binding survives upgrades.

## Configuration during app approval

An app's approval can fill the empty core `setting` and `secret` records a
package ships, including its requirements' settings. The record id must
start with the package id followed by `/`. The page shows the description
and required flag; secrets use password fields. Only the owner submits
values, and the setup writes them through the ordinary sealed record path
after installing the package. Existing values are left alone.

A document listing's `addonFor` makes a package optional at app approval.
If its provider is absent, the approval waits on the app's token. A later
provider install replans live approvals, installs what it can as the bundle,
and reports what remains waiting. Required configuration cannot be saved on
a waiting token: fill it through the package's settings page.

Next: [functions](functions.md), the callables a bundle ships, and the
host SDK.
