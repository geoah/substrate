# The API

The substrate serves one REST surface, under `/api/v1`, and every client
speaks it: the console, the CLI and an agent's `query` tool all learn the one
grammar written here. Records are read at **one route**, `GET /api/v1/records`,
which lists, ranks or tails them depending on its parameters, and are written
at the **record path**, `/api/v1/{authority}/{package}/{kind}/{id}`, which is
the record's reference value. A new kind never adds an endpoint: the routes
are the same for every package. This page is the surface: the records route and
its four modes, the record path, the filter grammar, pagination, the five
mutations, discovery, search and the errors. Authentication has a page of its
own, [users and tokens](auth.md).

## Calling it from a browser

Any origin may call the server: a web application on another host reads and
writes the API with a bearer token. An application that is not the owner's own
should get that token through [app authorization](apps.md), which asks the
owner and limits the token to the kinds and agents they approve, rather than
by asking for the password. Every response to a request carrying `Origin` names
`Access-Control-Allow-Origin: *` and exposes `ETag`, `Location`,
`Retry-After`, `Content-Disposition`, `WWW-Authenticate` and `X-Request-Id`;
the one exception is `GET /oauth/authorize`, a page the browser navigates to,
which answers no CORS headers. A preflight is answered with `204` before routing, allowing
every method the server serves and echoing the headers it asks for.

Each authenticated caller supplies its own bearer token. The short-lived
cookie for [account consent](bundles.md#the-oauth-facility) binds a callback
to a browser and cannot authenticate an API call. The server never sends
`Access-Control-Allow-Credentials`. Applications keep their tokens themselves.

## REST resources

Two shapes carry every record read and write. The **records route** is the
one list, and the **record path** is one record's URL: the kind's three
segments and the id, which is exactly its
[reference](data-model.md#kinds-and-references) value under `/api/v1/`
([decision 0033](decisions/0033-the-path-grammar-has-no-separators.md),
[decision 0047](decisions/0047-a-kind-lives-in-a-package.md),
[decision 0079](decisions/0079-graphql-is-removed-and-the-records-read-is-one-route.md)):

```http
GET    /api/v1/records?filter&orderBy&first&after|offset&expand&withAnnotations&count  # the list
GET    /api/v1/records?q&mode&filter&first                                  # the ranked read
GET    /api/v1/records?watch=1&filter&from&generation                       # the tail
GET    /api/v1/records?aggregate&downsample&filter                          # the aggregate read
POST   /api/v1/records                            # create; the body names `kind`, the server assigns the id
GET    /api/v1/{authority}/{package}/{kind}/{id}  # takes no query parameter
PUT    /api/v1/{authority}/{package}/{kind}/{id}  # upsert at the given id
PATCH  /api/v1/{authority}/{package}/{kind}/{id}  # patch, including state transitions
DELETE /api/v1/{authority}/{package}/{kind}/{id}  # soft delete; ?ifVersion= guards it, ?purge=true collects it now
```

There is no per-kind list route: `/api/v1/{authority}/{package}/{kind}` names
nothing and answers the router's JSON `404`, and a wrong method at a path that
exists answers `405`. Neither ever falls through to a write.

A few runtime verbs sit one segment past a record path and act on that
record, never on its data. A chat turn runs detached from the request that
started it, so the `substrate.reamde.dev/llm/thread` record it runs on carries
three ([agents](agents.md#calling-an-agent)):

```http
GET  /api/v1/substrate.reamde.dev/llm/thread/{id}/events    # attach to the running chat turn: replay, then live ndjson
POST /api/v1/substrate.reamde.dev/llm/thread/{id}/stop      # stop it; answers the settled result
POST /api/v1/substrate.reamde.dev/llm/thread/{id}/continue  # go on with no new message; streams as a chat does
```

An app's token reaches the chat, these three routes and the change feed only
under the scopes [app authorization](apps.md#talk-to-agents) describes, and
the function call under a `call:` scope ([run functions](apps.md#run-functions)).

An admin signed in as the person who opened a sandbox can end its idle draft
without sending a chat message.

```http
POST /api/v1/substrate.reamde.dev/llm/task/{id}/close
Content-Type: application/json

{"ifVersion": 4}
```

Use the local `workspace_open` task's id and current record version.
The server checks the conversation, its selected environment and current
access, then asks the worker to discard that exact draft revision only if
idle. A running turn, unresolved approval, active watch, expired draft or
stale version returns `409`. A changed binding or revoked access returns `403`.
On success the response is `{"discarded":true}` and the task phase is
`closed`. The worker keeps a published draft that holds anything its pull
request lacks, and that answers `409` too. The conversation and saved results
remain. A draft that [ended with its merge](agent-sandbox.md#when-the-pull-request-is-merged)
has the phase `merged`, and a helper's draft that its caller took has `taken`. Ending a sandbox
requires a worker advertising `idleOnly` on `workspace_close` and the
agent's live access to `workspace_status`. The owner can also discard a
helper's draft without giving that tool to the helper. An app cannot call
this route.

**There is no repository segment anywhere.** The bearer token names the
repository, so an address never has to, and there is nothing to get wrong.

The record path carries a record's **full identity**: `{authority}/{package}/{kind}`
names the kind, `{id}` the id within it. Ids are unique per kind, so the same
id may exist under two kinds as two unrelated records, and a record read is
always scoped to its kind. There is no cross-kind read by bare id anywhere on
the surface; a list that spans kinds names each one in `filter.kinds`.

**A repository's own kinds are under `~`.** The packages a repository
declares and the samples it adds live in its local namespace, the authority
`~`, so a record of its tasks kind is at `/api/v1/~/tasks/task/01jd8…`
whatever the repository is called
([decision 0259](decisions/0259-a-repositorys-own-kinds-live-in-the-local-namespace.md)). The repository's
full name is another spelling of `~` on every input: an address
(`/api/v1/ada.example.com/tasks/task/01jd8…`), a body's `kind`,
`filter.kinds`, a reference value, a [vocabulary apply](vocabulary.md)'s
documents and an [app](apps.md)'s requested scopes all accept it and fold it
into `~`. Every reply says `~`: a record's `kind`, a reference's `ref`, a
declaration's id and a kind's `authority`.

An id that holds a `/` needs care: a client percent-encodes each `/` in it,
and the API decodes it exactly once. Unencoded, each `/` starts a path
segment, so the path names no record. A [kind declaration](vocabulary.md)'s
id **is** a kind reference, so it always holds two, and most ids the
[observation adapters](observations.md#the-adapters) write hold several:

```http
GET /api/v1/substrate.reamde.dev/core/kind/samples.substrate.reamde.dev%2Ftasks%2Ftask
GET /api/v1/substrate.reamde.dev/observations/trace/applehealth%2Fiphone%2Fapple-watch%2Fsteps%2F2026-08-26T19
```

An adapter's `record_id` ([the SDK](functions.md#the-sdk)) hashes an id that
would leave the id alphabet or pass 128 bytes into one with no `/`, such as
`applehealth-` and a 32-digit hexadecimal digest, which needs no encoding.

### The records route

`GET /api/v1/records` is every "read some records" question, in **four modes**
told apart by their parameters. The four share `filter`
([the grammar](#the-filter-grammar)), and that is where the sharing ends: each
mode names the parameters and the filter arms it honors and **refuses the rest
by name** (`400 bad_request`), because a silently ignored parameter returns
unfiltered rows that look filtered. One route to look at and one filter to
learn, not one uniform grammar.

| Mode | Selected by | Parameters | Filter arms | Answer |
| --- | --- | --- | --- | --- |
| **list** | none of `q`, `watch=1`, `aggregate` and `downsample` | `filter`, `orderBy`, `first`, `after` or `offset`, `expand`, `withAnnotations`, `count` | all of them (`referencedBy` is this mode's alone) | `{records, cursor?, head, generation, included?, matches?, count?}` |
| **ranked** | `q` | `q`, `mode`, `filter`, `first` | `kinds` and `purposes` | `{records, scores, pending}` |
| **watch** | `watch=1` | `watch`, `filter`, `from`, `generation` | `kinds` alone | the ndjson tail |
| **aggregate** | `aggregate` (or `downsample`) | `aggregate`, `downsample`, `filter` | a metric read: `kinds`, `implements` and the stream properties; a property read: all of them but `referencedBy` | `{metric?, property?, unit?, units?, bucket?, from?, exact, rows, sources?, head}` ([the aggregate read](#the-aggregate-read)) |

A kind named in `filter.kinds` that this repository never declared is
`404 not_found`, exactly as the record path answers for an unknown kind.

**The list** is the general read: distinct records across any set of kinds,
filtered, ordered, keyset-paged ([pagination](#pagination)), with two optional
sidecars and an optional [count](#counting-the-filtered-set). `withAnnotations=1` adds each row's `annotations`, off by default
so a list of a heavily annotated record stays small.

Use `select=name,dueAt` on a list, window or ranked search to return only
those keys in each record's `properties`. The page echoes the selection
as `"select":["name","dueAt"]`. Each selected record carries `"partial":true`,
even if every requested key is absent. Include the selection in cache keys
and never replace a full record with a partial one at the same version.
Selection reduces transfer size. Access rules still apply to the whole
read, and `expand` can return full records. A key outside the selection may still
have a value. Unknown names contribute no keys, so a selection can span
kinds. Omit `select` to receive every property. Filtering, order, counts
and the records under `included` are unchanged.

`expand` follows
references one hop:

```http
GET /api/v1/records?filter={"kinds":["~/tasks/task"],
                             "properties":{"status":{"eq":"open"}}}
                    &orderBy=dueAt&first=20&expand=project,assignee

→ {"records": [...], "cursor": "eyJv…", "head": 4207, "generation": "7f3a0c2e9b1d4e6f",
   "included": {"~/tasks/project/01jbx9m2qz7k4c5v8n3w6t1hrd": {"id": "01jbx9m2qz7k4c5v8n3w6t1hrd",
                  "kind": "~/tasks/project", "properties": {…}, …},
                "~/people/person/9f2k": {…}}}
```

`expand=a,b` names **reference properties declared by the kinds the filter
admits**, and the page carries their referents under `included`, keyed by the
record path exactly as the pointing row wrote it, each referent once however
many rows point at it. A client that wants the join inline does one map
lookup per `ref`. The rules: one hop only; a single or `repeated` reference
expands and a `keyed: true` map of pointers does not; a pointer written under a former id resolves to the canonical
record; a dangling pointer has no entry, and the row's own `{ref}` value still
says where it pointed; a name no admitted kind declares as a reference is
`422 validation` listing what could have been expanded; and a page whose
expansion would load more than 500 referents is `422` telling you to lower
`first` or expand fewer properties. A single-record `GET` does not expand.

**The ranked read** is [search](#search): `q` scores and orders instead of
filtering, `mode` picks the arm, `first` is the hit count, and `filter.kinds`
and `filter.purposes` narrow the candidates. It carries `records` in rank order, a `scores` sidecar
keyed by record path, and `pending`; no `cursor`, `head` or `generation`,
because a ranking has no keyset and opens no single snapshot, so it claims
none. Every other list parameter (`orderBy`, `after`, `offset`, `expand`,
`withAnnotations`) and every filter arm but `kinds` and `purposes` is refused
with `q` by name: both ranking arms cap candidates BEFORE hydration, so a predicate applied
to the top-k afterwards would not be the filtered top-k, and the substrate does
not pretend otherwise.

**The tail** is the [watch](changelog.md#watching) narrowed to a set of kinds:
`GET /api/v1/records?watch=1&filter={"kinds":[…]}&from=&generation=` streams
the same ndjson frames `GET /api/v1/changes?watch=1` does, opened with a
bookmark and resumable from one. The change filter has no property arms, so
under `watch=1` the `filter` admits `kinds` alone and every other arm is
refused by name; `/changes` keeps its own richer change filter (`ops`,
`actors`, their exclusions, `recordId`+`recordKind`, `q`) and alone takes
`values=1`, each property's [before and after](changelog.md#values-on-request).

### Who points at a record: `referencing`

The reverse read is a filter arm, not a sub-resource. `referencing` narrows
the list to the records holding a reference AT one record, optionally through
one named property:

```http
GET /api/v1/records?filter={"referencing":{"ref":"~/tasks/project/01jbx9m2qz7k4c5v8n3w6t1hrd",
                                            "property":"project"}}

→ {"records": [...], "head": 4207, "generation": "…",
   "matches": {"~/tasks/task/t9": [{"property": "project"}],
               "~/notes/note/n4": [{"property": "project"},
                                   {"property": "links", "path": "related.project"}]}}
```

The target is matched by its canonical id **and every former id**, so a pointer
written before a [merge](projection.md#merges) still counts, and every declared
reference answers, pinned or not, a kind's own property or one nested inside an
object. The answer is a page of distinct RECORDS, the same envelope as every
other list, and it composes with the rest of the grammar (`kinds` for the
source kind, `properties`, `orderBy`, `first`/`after`, `expand`). One source
can point at the target from two sites, so the page carries `matches` beside
it: for each record on the page, keyed by its record path, every site at which
it points at the target, `property` naming the reference and `path` locating
a nested site (absent at the top level). A `ref` that is not a `<kind>/<id>`
path, or whose kind is unknown, is `422 validation`.

A page carries no total. [`count=1`](#counting-the-filtered-set) asks for the
number of records pointing at the target, and that count scans every pointer
at it, so a reader paging a record with thousands of pointers asks on its
first page alone and carries the number forward.

`refs` in place of `ref` names several targets, and the page is the records
pointing at ANY of them: one read for "what points at me" when the owner holds
a work address, a personal one and an alias. Each target is matched by its
canonical and former ids as `ref` is, the targets may be of different kinds,
and `property` narrows the same way:

```http
GET /api/v1/records?filter={"kinds":["providers.substrate.reamde.dev/google/calendarevent"],
                            "referencing":{"refs":["providers.substrate.reamde.dev/google/emailaddress/work",
                                                   "providers.substrate.reamde.dev/google/emailaddress/home"],
                                           "property":"attendees"}}
```

A record pointing at two of the targets is on the page once, counted once by
`count`, and its `matches` entry names each site it points from. `refs` takes
at most 256 paths; a longer list, a filter setting both `ref` and `refs`, and
a `referencing` naming neither are `422 validation`, and the message says
which.

It is the GENERAL question, and it stays paged for that reason: any record can
be pointed at from anywhere, by any property. The narrow one — which MIRRORS
converged on this subject — is answered inline on the single-record read, as
[`linkedFrom`](#the-flat-record).

### What points at each record: `referencedBy`

`referencedBy` narrows a list by the records of ONE other kind that point at
each row, from revision 9 of `records`
([decision 0322](decisions/0322-a-person-pins-and-archives-a-thread-on-their-own-mark-and-a-list-is-narrowed-by-the-records-that-point-at-its-rows.md)).
It is for a fact about a row that is kept on another record. Whether a
person archived a chat is on their own [mark](agents.md#read-state) of the
thread, so "the threads I have not archived" is the threads no mark of mine
with `archived: true` points at:

```http
GET /api/v1/records?filter={"kinds":["substrate.reamde.dev/llm/thread"],
                            "referencedBy":{"kind":"substrate.reamde.dev/llm/threadmark",
                                            "property":"thread",
                                            "properties":{"readBy":{"eq":"me"},"archived":{"eq":true}},
                                            "exists":false}}
                    &orderBy=updatedAt:desc&first=100
```

| Key | Holds |
| --- | --- |
| `kind` | the kind whose records point, in full; an unknown one is `404` |
| `property` | a single reference that kind declares, the one that points at the row |
| `properties` | conditions on the POINTING record, one per property, in the grammar `filter.properties` takes, `me` included; optional |
| `exists` | absent or `true` keeps a row at least one such record points at; `false` keeps a row none points at |

Only live pointing records count. A pointer written under an id the row had
before a [merge](projection.md#merges) counts, as it does for `referencing`.
The answer is an ordinary page: the arm composes with `kinds`, `properties`,
`orderBy`, the cursor and `count`, and it filters before the page is cut, so
a page is never short for it.

What it refuses, each `422 validation` naming the fault: a missing `kind` or
`property`; a `property` that is not a single reference of the kind (a
repeated or keyed one, or no reference at all); a condition on a name the
pointing kind does not declare, which would otherwise read as "none of
them"; and a `property` that can point at no kind in `filter.kinds`.

**A list alone takes it.** The ranked read, the tail and a metric aggregate
refuse it by name (`400 bad_request`), and the window read and a property
aggregate with `422`. An agent's `query` tool, an agent's pinned read and a
function body's `list` refuse it too: each holds a read to an allowlist of
kinds by `filter.kinds`, and this arm names a kind beside them. An app's
token names a kind its scopes read whole, or, on a list of threads, a kind
its `agents:` scope reaches through its thread, through `thread`
([apps](apps.md#talk-to-agents)).

**What it costs.** Each row the read passes over costs one probe of the
index of pointers and one read of each record of the kind that points at it.
A page is cut from the rows that pass, so a list most of whose rows are
filtered out reads further than its page: the cost follows the rows passed
over, not the page size. It is not one of the index-backed conditions the
grammar otherwise holds itself to. Where it was measured, a page of 100 from
3,000 threads with 6,300 marks pointing at them took 30 to 50 ms.

### Creating a record: `POST /api/v1/records`

`POST /api/v1/records` is the one body-addressed write: the body is the put
input WITH `kind`, and the server assigns the id.

```http
POST /api/v1/records
{"kind": "~/tasks/task",
 "properties": {"name": "Buy milk", "dueAt": "2026-08-13T09:00:00Z"}}

→ 201 {"id": "01jbx9m2qz7k4c5v8n3w6t1hrd", "kind": "~/tasks/task", …, "version": 1}
```

A body with no `kind` is `422`, an unknown kind `404`, and a body carrying an
`id` is `422` naming the door for a chosen id: `PUT` at the record path, which
fixes `(kind, id)` in the URL. Letting `POST` upsert under a supplied id would
make two doors to one write with two answers about what a repeat does. The
status is `201` for a create and `200` for an update, the same rule `PUT`
follows, and `Idempotency-Key` binds to it
([idempotency](#idempotency-and-retries)). One kind's id is built rather
than minted: a [thread mark](agents.md#read-state) is named for its thread
and the person the write acts for, so a `POST` of one may find the mark
there, and is then a write of it, answered `200`.

A `PUT` that would CREATE a record of a kind whose ids are minted (its
`ids.type`, [vocabulary](vocabulary.md#the-reserved-keys)), sent by a person,
an app or an agent, is `422` unless its id has the minted shape: 26 lowercase
Crockford base32 characters with the first `0` to `7`, or a UUID's canonical
lowercase text (`0188bac7-4afa-78aa-bc3b-bd1eef28d881`). The server mints a UUIDv7 for a `POST`; a
client may mint one itself for an offline create, or derive one from an
upstream key so a re-sync names the same row. A `PUT` at a record that exists
is an update and takes any id. Functions and bundles keep their composed ids,
and a named kind (a metric, an Apple mirror row, every `internal` kind) takes
the writer's
([0228](decisions/0228-a-person-an-app-or-an-agent-creates-a-record-under-a-minted-id.md)).

## The flat record

Requests and responses carry the **flat record**: one JSON object with
`properties` and the server-set fields at the top level. The
four-key [envelope](data-model.md#the-envelope) is the YAML document form;
REST never wraps. `title` and the temporal properties appear inside
`properties` and nowhere else, so `PutInput` and `PatchInput` accept them only
there. `PutInput` carries an optional top-level `kind`, `id` and `ifVersion`;
the CLI is what maps `metadata.id` and `metadata.ifVersion` onto them. With
`"rehomed": true` it says that somebody else wrote the record, and one that
names or writes a [saved secret](secrets.md) of the owner's is then `403`;
`substratectl apply --as` sends it. On a
`PUT` the path names both the kind and the id, so the path is what the write
addresses; on `POST /api/v1/records` the body's `kind` names the kind and an
`id` is refused ([above](#creating-a-record-post-apiv1records)).

A worked sequence over the to-do list. Add a task (the body names the kind,
the server assigns the id):

```http
POST /api/v1/records
{"kind": "samples.substrate.reamde.dev/tasks/task",
 "properties": {"name": "Buy milk", "dueAt": "2026-08-13T09:00:00Z"}}

→ 201 {"id": "01jbx9m2qz7k4c5v8n3w6t1hrd", "kind": "samples.substrate.reamde.dev/tasks/task",
       "properties": {"name": "Buy milk", "title": "Buy milk", "status": "open",
                      "dueAt": "2026-08-13T09:00:00Z"},
       "version": 1, "createdAt": "2026-08-04T10:00:00Z",
       "updatedAt": "2026-08-04T10:00:00Z"}
```

List what is open, soonest first (the filter is URL-encoded JSON, the grammar
is below):

```http
GET /api/v1/records
      ?filter={"kinds":["samples.substrate.reamde.dev/tasks/task"],
               "properties":{"status":{"eq":"open"}}}&orderBy=dueAt

→ {"records": [...], "cursor": "eyJv…", "head": 4207, "generation": "7f3a0c2e9b1d4e6f"}
```

Complete one. A state change is just a patch, and the
[declaration](data-model.md#validation-and-state-machines) stamps
`completedAt`:

```http
PATCH /api/v1/samples.substrate.reamde.dev/tasks/task/01jbx9m2qz7k4c5v8n3w6t1hrd
{"properties": {"status": "done"}}
```

Read the person GitHub linked up. Single-record reads carry two sidecars a
list never does. `marks` is per property: whether sync may replace it, who
set it, the source records behind it, when it was set, and the alternatives
other source records offer
([managed properties](projection.md#managed-properties) explains the
mechanism). `linkedFrom` is the records that map ONTO this one
([reading the links back](projection.md#reading-the-links-back-linkedfrom)).
And, if you asked by an id that was merged away, `canonicalId` tells you where
it went ([merges](projection.md#merges)):

```http
GET /api/v1/samples.substrate.reamde.dev/people/person/9f2k

→ {"id": "9f2k", "kind": "samples.substrate.reamde.dev/people/person",
   "properties": {"name": "Ada Lovelace", "emails": ["ada@example.com"]},
   "marks": {"name": {"pinned": true,
     "setBy": {"ref": "substrate.reamde.dev/core/actor/6nk6ekkczdgh399nt2pqpccjz0"},
     "setAt": "2026-08-04T09:12:00Z",
     "alternatives": [
       {"derivedFrom": {"ref": "providers.substrate.reamde.dev/github/user/ada"},
        "value": "ada", "updatedAt": "2026-08-04T08:00:00Z"}]}},
   "linkedFrom": [
     {"ref": "providers.substrate.reamde.dev/github/user/ada",
      "kind": "providers.substrate.reamde.dev/github/user", "title": "ada",
      "property": "person",
      "mapping": "samples.substrate.reamde.dev/people/githubuserperson"},
     {"ref": "providers.substrate.reamde.dev/slack/user/U42",
      "kind": "providers.substrate.reamde.dev/slack/user", "title": "Ada L.",
      "property": "person",
      "mapping": "samples.substrate.reamde.dev/people/slackuserperson"}]}
```

`setBy` links the [actor record](#actors) of the person, who typed the
name, so it is pinned. An alternative is keyed by the source record it is
read from, its `derivedFrom`, and its `updatedAt` is that record's, not the
target's; a value sync wrote names the records behind it in its own
`derivedFrom`. `POST …/<id>/pin` and `POST …/<id>/release`, each with
`{"properties": [...]}`, pin a value against sync and hand it back.
[Where a value came from](projection.md#where-a-value-came-from-the-marks)
has the rules.

`linkedFrom` is one entry per source record whose mapping-owned subject slot
points here: `ref` its record path, `kind` the same kind said on its own,
`title` its display title, `property` the slot it points from and `mapping`
the [recordmapping](projection.md#record-mappings) that owns that slot, sorted
by kind then id. The target is matched by its canonical id AND every former
id, so a mirror linked before a merge still counts. The key is ABSENT — never
an empty array — on a kind no mapping targets, so "nothing maps onto this
kind" and "nothing has linked yet" are the same absence rather than two
answers. A list read never carries it and there is no opt-in: it is one query
per record, and [`referencing`](#who-points-at-a-record-referencing) is the
bulk answer
([decision record 0088](decisions/0088-a-single-record-read-carries-its-inbound-mapping-owned-links.md)).

## The five mutations

These five mutations are the complete write surface, for every actor, forever.
Each one addresses its
target by **full identity**: the kind beside the id (the record path's
`{authority}/{package}/{kind}` names the kind for `put`, `patch` and `delete`;
`POST /api/v1/records` and `merge` carry it in the body; an agent's `write`
tool takes it as an argument), because an id is unique per kind, never per
repository:

| Mutation | What it does                                                                                                                                                        |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `put`    | Create or upsert. Merges and never prunes: what the document omits is left alone.                                                                                   |
| `patch`  | Edit in place: properties, labels, annotations. A null value deletes a key. State [transitions](data-model.md#validation-and-state-machines) travel only this way. |
| `delete` | Soft delete: tombstones the record; hard deletion waits for finalizers to release.                                                                                  |
| `merge`  | Join two records of one kind; the loser's id resolves to the winner while the winner exists ([merges](projection.md#merges)).                                       |
| `split`  | Reverse one merge, restoring the loser from the merge record.                                                                                                       |

Beside them, two actions move a property's [mark](projection.md#where-a-value-came-from-the-marks)
and no value: `POST <record path>/pin` keeps the named properties' values
against sync, and `POST <record path>/release` hands them back to it, which
picks each value again among what its source records offer. Each takes
`{"properties": ["name"], "ifVersion": 3}` (`ifVersion` optional), answers
the record with its marks, works on a required property, and is an entry of
the record's history, a `patch` whose payload names what it `pinned` or
`released`. A property the record holds no value for, or the subject slot a
mapping fills, is refused.

A pointer at another record is a property, so it is written by `put` and
`patch` like every other value, and a record and everything it points at commit
as one write. A mapping's subject reference is the one a generic write may not
change once the record exists; create-time resolution, `merge` and `split` are
what move it.

A `put` onto a tombstone restores that record: same id, same row, one
changelog row saying so. The tombstone lasts until the garbage collector's
next pass (every five minutes) purges it, or for as long as a finalizer holds
it ([operations](operations.md#what-happens-at-boot)); after the purge the id is free, the same `put` creates a fresh record with a new
history, and a reference another record still holds resolves to the new one.
Ids are stable while a record exists; they are not promised unique across
time, so a writer that composes an id from a provider's key may delete and
recreate at will.

`DELETE ?purge=true` runs that purge in the delete itself, so a writer can
start a record over: the tombstone lands if the record was live, what it owns
through `onDelete: cascade` is tombstoned for the sweep, the row is
hard-deleted, and the changelog keeps a `gc` entry with reason `purged` and
no value, by the caller, where the record's history was.
The next `put` at the id creates a fresh record, and a mapping source
resolves its subject again through the probes when that `put` leaves the
subject slot out, which is how one identity is re-resolved after a mapping's
probes improve. A `put` that names the slot keeps the subject it names, so
put back the old `properties` without it. The old subject is not deleted or
re-pointed. On a kind a mapping points at, that `put` is refused like any
client-supplied create id ([idempotency](#idempotency-and-retries)), so a
purged subject comes back through `POST` with a new id. `purge` takes `true`
or `1`, and `false` or `0` is a plain delete; it combines with `ifVersion`.
A retried purge answers `404 not found`, because the record no longer exists.
A record a finalizer holds answers `409 conflict` and nothing changes, the
tombstone included: delete it without `purge`, wait for the finalizers to
release, then purge. A purge through a merge loser's former id answers `409
conflict` naming the canonical id, because the former id resolves to the
winner. A declaration record answers `422 validation`: it leaves through
admission
([decision record 0122](decisions/0122-a-delete-may-purge-so-a-put-starts-the-record-over.md)).

A purge also erases the record's history
([decision record 0304](decisions/0304-a-permanent-delete-erases-the-records-history-and-the-intent-is-in-the-history.md)):
no value of it is left in the changelog, the records or the key store, and
the archive holds none once its next pass has published. It reaches what
holds the record's values by a typed link: the change requests that target
it, the records merged into it, the merge's and split's own records, and each
mapped target's copy of a value it derived
([0305](decisions/0305-a-permanent-delete-reaches-what-holds-the-records-values-and-not-what-it-owns.md)),
all in the delete's one transaction, which a finalizer on any record it
would take (the merge's own hold on its loser aside) refuses whole, `409
conflict` naming that record, and leaves the `gc` line with no value. What the record owns is not
erased with it: it is tombstoned for the sweep, as above, and its own history
stays until it is permanently deleted itself, or until the compaction pass
forgets old deletions on a deployment that sets `SUBSTRATE_DELETIONS_KEPT`. The
reply carries `erasure`: `purged` names, by record path, every other record
the delete purged and erased with it; `tombstoned`, where the record owned
any, counts the records its cascade tombstoned, which keep their history as
said; `kept` names each record whose copy of a value the erasure leaves,
by record path, and why; `pending` is false once the history is erased,
and while it is not, `waits` names each
enabled trigger it waits for (one that has not been delivered the deletion
and is delivering), `held` says what else holds it, and `damaged` names the
line known not to verify it waits on until its row is written back. The
compaction pass finishes what waits. A history longer than the pass's bounds
is erased in steps: the reply reads pending and `held` says how far the
erasure has gone
([0330](decisions/0330-an-erasure-longer-than-the-passs-bounds-is-done-in-steps.md)). A stored `Idempotency-Key` outcome of the
record goes with it, and a retry under that key is told so. Out of reach: text
another record quotes, a request already in the webhook spool, a provider's
sync, and every copy taken before. A copy a mapping made that has since been
removed is not found either, because the delete reads the current mappings and
marks: forget the history of the record that holds the copy
([#1395](https://github.com/geoah/substrate/issues/1395)). Nor is a value a
merge moved onto the record it was merged into, where a split later gave
it back: the merge's line keeps it among the other record's rows, and the
reply's `kept`, which names the merge's and split's own records, does not
name the line. A build of main before the fix for #1460 took it out with
the merge's whole resync, which left a history no rebuild could replay (see
[#1462](https://github.com/geoah/substrate/issues/1462)). A mapped target
whose own history no erasure can cross (below) keeps its copy, and the
reply's `kept` names it; the delete itself goes ahead.

`POST <record path>/forget` is the owner's: on a live record it erases the
history before its current state, the same way
([0306](decisions/0306-a-record-has-a-forget-door-that-erases-its-history-before-its-current-state.md)),
and waits for a parked failure or a drain on one of its lines; on a record
whose erasure waits, it takes the erasure's next step. `{"finish": true}`
passes every trigger the erasure waits for. A forget, with `finish` or
without, and a permanent delete take one step each: an erasure within the
compaction pass's bounds is done in it, and a longer one answers `pending`,
and a client calls again, a step a call, or leaves the rest to the pass.
It answers the `erasure`. It erases across a merge or
a split the record took part in, and across an earlier permanent deletion of
the record a release before this one kept, but a forget whose record such a
deletion took a former id from is refused, `409 conflict`, saying so, and
leaves nothing ([#1401](https://github.com/geoah/substrate/issues/1401)).
What the record's merge's and split's own records copied of it (what a merge
overwrote, what a split moved back) stays with them, because a later split
needs the merge's record; the reply's `kept` names each, and a permanent
delete erases them ([#1408](https://github.com/geoah/substrate/issues/1408)). A record a package ships (a
seeded one, or one an installed package's install created) keeps its owner's
changes from the next open or upgrade by the hands that wrote it, which its
history keeps through every compaction. Forgetting its history is not a
write of it, so the next open treats it after a forget as it did before. Its
permanent delete stands, and the `gc` line it leaves names who deleted it
and is never forgotten
([0319](decisions/0319-the-hands-that-wrote-a-shipped-record-outlive-its-history.md)).
So does what a permanent delete takes with the record it names: a shipped
record merged into it, or one it owned that its cascade deletes, is the
deleter's deletion too, and neither the next open nor an upgrade writes it
again
([0311](decisions/0311-a-purge-the-engine-writes-for-a-hand-is-that-hands-deletion-of-a-shipped-record.md)).
Purging an account runs its whole `onDelete: cascade` inside the request,
under the repository's write lock, and the mirrors it owns are only
tombstoned: a sync within the sweep window restores them with their old
properties and subjects, so purge those mirrors first when they must start
over too. `purge` is a REST and `substratectl` option only: an agent's
`write` tool and a function's `delete` effect always delete plainly, because
a purge cannot be undone. It differs from the bundle lifecycle's `purge`
([bundles](bundles.md)), which tombstones a bundle's records for the sweep.

A `patch` onto a tombstone is refused `404 not found` and changes nothing:
a patch edits a record that exists, and a tombstone is gone to every list.
The one patch a tombstone takes releases finalizers (`removeFinalizers` and
nothing else), which is how a teardown lets the collector take it.

A `put` addressed to a former id (the loser of a merge) is refused `409
conflict` naming the canonical id: a supplied id is the writer's own key, not
an address to resolve. Reads, `patch` and `delete` through a former id resolve
to the canonical record
([merges](projection.md#former-ids-resolve-to-the-winner)).

Every mutation takes an optional version precondition, and a stale one fails
the whole write with a `conflict` (`409`) and changes nothing. `put` and
`patch` take `ifVersion` in the body: the write applies only if the addressed
record's stored version equals it (a non-existent record is version 0). `delete`
takes it as the `?ifVersion=` query parameter, since a `DELETE` body is dropped
by enough clients to be no place for a guard; a delete addressed through a
former id compares the canonical record, the row the tombstone lands on. `merge`
takes `winnerVersion` and `loserVersion` in its body, each optional, each
holding that one participant; `split` takes `ifVersion` on the `recordmerge`
record alone, because the pair change with every edit after the merge and a
split keeps those edits. Every one of them is the safe read-then-conditional-write
primitive, and every one moves the version it checked, so a retry under the
same precondition is a `conflict` rather than a silent second effect.

A version counts the writes of one record's life, not of its id. After a
purge, the one `?purge=true` runs or the sweep's, a `put` at the same id
creates a fresh record at version 1, so a guard of `ifVersion: 1` a client
saved before the purge passes against the new record. Providers rely on
reusing an id that way, so the server does not reserve a purged id
([decision 0072](decisions/0072-reserve-a-purged-record-id-against-reuse.md)).
A client that must know it is still writing the record it read compares the
record's `createdAt` as well as its version.

```http
DELETE /api/v1/samples.substrate.reamde.dev/people/person/9f2k?ifVersion=4
POST   /api/v1/merge   {"kind": "samples.substrate.reamde.dev/people/person",
                        "winner": "9f2k", "loser": "7hd1",
                        "winnerVersion": 4, "loserVersion": 2}
POST   /api/v1/split   {"merge": "m3x8", "ifVersion": 1}
```

One rule places every verb, written into the contract: **a resource's
operational verbs live at the resource**, its own
`{authority}/{package}/{kind}/{id}` path, one level below the id where no id
can sit. That is why the trigger verbs live under
`substrate.reamde.dev/core/trigger/…` — trigger records are core's, so their
verbs sit beside them — and why `merge` and `split`, which act on two records,
sit at the version root instead. A record's reverse read is not a verb: it is
the [`referencing` filter arm](#who-points-at-a-record-referencing) of the
records route. The one cross-kind status read, `GET /api/v1/sync/status`,
sits at the root for the same reason: it lists every record of any kind
binding the core `sync` trait, with the trait's properties joined to the
record triggers on its kind ([connections](bundles.md#connections)).

### Idempotency and retries

A retried write is safe when the request names its own target. `put` with an id
is a primary-key upsert, so retrying it lands the same row. Any of the five
mutations under its version precondition (`ifVersion` on `put`, `patch`,
`delete` and `split`, `winnerVersion` and `loserVersion` on `merge`) is
compare-and-set: the second attempt sees the version it already moved and fails
`conflict`. A blob `PUT` is content addressed by its digest. The trigger
delivery path carries its own idempotency key, so a redelivered change applies
once. The exception is a function body that runs an agent: the agent commits
its writes as it runs, so the delivery claims itself when the agent opens its
thread. A delivery that fails after that parks instead of retrying, one a crash
interrupted is parked as interrupted and rerun once by the first trigger pass
after the restart, and a retry of either by hand runs the agent again
([running an agent](functions.md#running-an-agent)).

A retried write is NOT safe on its own when the server assigns the identity or
the effect. `POST /api/v1/records` mints a random id, so a client that
retries after a timeout creates a second record.
`POST …/core/function/{name}/call` and `…/core/agent/{name}/call` run the body
again, with its effects. A retried `merge` or `split` under a version
precondition fails `conflict`, because the first attempt moved the versions,
and the client cannot tell that from a merge somebody else made.

Those five operations take the `Idempotency-Key` request header: the client's
name for one attempt, any string up to 255 bytes (a UUID is the usual choice).
So do `put`, `patch` and `delete` at a record's path, since revision 2 of the
`records` feature, for the retry a guard alone cannot make safe: a guarded
write whose answer was lost and that is sent again meets the version its first
attempt moved, and its `conflict` may be its own.
A function or agent body hands its own external effects an idempotency key
derived from the client's, so a retry presents the same key downstream too.

An admin's writes of people and roles reject `Idempotency-Key`. If the
answer to adding a person without a sign-in is lost, check the actors
before retrying. Another create gives the person a second actor.

```http
POST /api/v1/records
Idempotency-Key: 6f1c2e3a-9b0d-4c7e-8a21-5d3f0b9e7c44
Content-Type: application/json

{"kind": "samples.substrate.reamde.dev/tasks/task",
 "properties": {"name": "file the report"}}
```

The contract, per key:

- The effect runs once. A repeat under the same key with the same body
  answers the first attempt's outcome, the same body and the same status code
  (`201` for the record a create, a merge or a split made, and for a `put`
  that created its record; `200` for any other `put`, a `patch`, a `delete`
  and a call), for 24 hours from
  the moment the first attempt's outcome committed (not from when the request
  arrived); after that the key is free again. The key is
  looked up before the callable is resolved or admitted, so the repeat
  answers even after the function or agent was disabled, uninstalled or
  redeclared in between.
- The key binds to the repository and the operation, never to the token: a
  retry after `logout` and `login` still matches, and the same string sent to
  `/merge` and to a create is two keys. A `put`, a `patch` and a `delete` are
  three operations, and each binds the key to the record it addresses as
  well as the body, so the same key at another record is a different
  request.
- The same key with a different body is `409 conflict`. So is a repeat that
  arrives while the first function or agent call is still running: the
  server does not hold the second request open for a body of unknown length,
  and the client retries after the first answers. A create, `put`, `patch`,
  `delete`, merge or split runs inside the repository's one write
  transaction, so its repeat waits for that commit and then answers the
  stored outcome. A running call's claim on
  its key lasts its own deadline plus a minute of slack (a function call adds
  two minutes for provisioning a PEP 723 body before its timeout starts); a
  claim a dead server left behind is cleared when the repository next opens.
- A function call under a key does not end with its request. Once the body
  runs, it runs to its end or to its own timeout, also when the client has hung
  up, so a client that gave up waiting asks again under the key and gets the
  outcome, and what the body had already sent out is not sent twice. A function
  call without a key ends with its request.
- A failed attempt stores no outcome. A `422`, a `500 function_failed` or, on a
  write of a record, a connection lost before the commit leaves no key behind,
  and the retry runs the operation again. The exceptions are an agent call and a
  function call whose body ran an agent, in the next item.
- An agent call binds its key to the thread the moment the thread opens,
  because the loop's tool effects commit one by one before the run settles.
  A repeat after the first attempt failed mid-run, or after the server died
  before settling, is `409 conflict` naming the thread: the client reads the
  thread (its messages record every effect) and runs again under a new key.
  One key never opens two threads. A function call whose body runs an agent
  binds its key to the first thread the same way, so a repeat after the body
  failed is `409 conflict` naming that thread.
- A stored outcome is capped at 1 MiB. A larger one is not kept: the effect
  still ran once, and the repeat is `409 conflict` saying the outcome was not
  retained. For a write of a record the message names the record the first
  attempt wrote, so the client reads it instead.
- Agent chat streams and is excluded; there is no stored outcome to replay.
  A chat message is repeated safely under its own `messageId` instead
  ([a message with its own id](agents.md#a-message-with-its-own-id)).
  `vocabulary/apply`, catalog add and `POST /tokens` do not take the header.
  A write of a vocabulary kind (`kind`, `trait`, ...) refuses it (`422`),
  through `POST /api/v1/records` or at the record's path: a declaration is
  addressed by its own id. So does a bundle's lifecycle `PATCH` (`400`),
  which is a transition and not a record write.

The key store is a Postgres table, `idempotency_keys`, and not part of the
changelog: a repository restored from its archive alone
([Backups](operations.md#backups)) forgets every key, and the first retry
after such a restore runs once more. Keys survive a restart and a
`repository rebuild`, which replay nothing the keys answer for.

Whether a create needs the header depends on the kind. A kind no
`recordmapping` points at accepts a client-supplied id: `put` at
`…/{kind}/{id}` creates the record on the first attempt and upserts the same
row on the retry. A kind some mapping points at does not: `checkCreateID`
refuses a client id on a record that does not exist yet, a `validation` error
(`422`) saying "ids are server-assigned", because nothing external names a
subject ([0049](decisions/0049-the-owner-of-a-mappings-target-declares-it.md)).
The `people` and `tasks` samples ship mappings onto their own `person` and
`task`, so those two are server-assigned from the moment the mappings land
([Suggested mappings](bundles.md#suggested-mappings)), and `Idempotency-Key`
on the `POST` is the one safe create for them.

### What a client may conclude after a failure

A write of one record (`put`, `patch`, `delete`, a create, `merge`, `split`)
runs in one transaction, so it lands whole or not at all. What a client may
conclude when it does not get the answer it expected:

| After | It may conclude |
| --- | --- |
| A timeout on a `put` at an id it chose, with no guard | Retry. A `put` that changes nothing adds nothing to the changelog. |
| A timeout on a guarded write, sent with an `Idempotency-Key` | Retry under the same key within 24 hours. If the first attempt landed, the retry answers its outcome. |
| A timeout on a guarded write, sent without a key | Nothing. A retry's `conflict` may be its own first attempt: read the record and compare. |
| A timeout on a create, a function or agent call, a merge or a split, sent with a key | Retry under the same key within 24 hours. |
| `500 internal` or `503 unavailable` with the reason `in_doubt` | The write may have landed: the server lost the database's answer to its commit, or a step after the commit failed. Read the record, or retry under the same key. |
| `409 conflict` with the reason `first_attempt_landed`, on a request repeated under a key | This request did not run, and the first attempt landed: its outcome was too large to keep, so read what it wrote, which the message names. |
| `409 conflict` with the reason `first_attempt_running`, on a request repeated under a key | This request did not run, and the first attempt has not answered: it may still land. Retry under the same key once it has. |
| Any other error on a write of one record | It did not land. A function or agent call is not one record: its body may have committed effects before the error, as [above](#idempotency-and-retries) says. |
| A dropped watch | Resume from the saved position: in order, nothing skipped, possibly a repeat. A `410 compacted` means list again ([the changelog](changelog.md#watching)). |
| A `410 compacted` on a list page | List again from the first page ([pagination](#pagination)). |

One case is not detected. A database restored from a dump keeps the history
generation the dump held, so a client resuming a cursor it saved after the
dump was taken resumes silently wrong, unless the operator runs the step the
restore procedure names ([backups](operations.md#backups)).

## The filter grammar

A filter is one JSON document, URL-encoded in the records route's `?filter=`,
and the same document an agent's [`query` tool](agents.md#tools) and the CLI's
`--filter` take:

```json
{"kinds": ["samples.substrate.reamde.dev/tasks/task"],
 "properties": {"status": {"eq": "open"},
                "dueAt": {"lt": "2026-08-11T00:00:00Z"}},
 "labels": {"owner/starred": {"eq": true}}}
```

- `kinds` names kinds by reference, in full (`<authority>/<package>/<name>`,
  `~/<package>/<name>` for the repository's own); a bare word is
  `422 validation` naming every kind the repository declares under it
  ([0101](decisions/0101-a-kind-trait-or-callable-is-named-in-full-on-every-surface.md)).
  Absent, the list spans every kind in the repository; a kind the repository
  never declared is `404`.
- `properties` carries one condition per property. The operator set is one
  rule, not a per-type table: `secret` and `digest` properties refuse
  filtering entirely, `reference` takes `eq`, `in`, `contains` and `exists`
  and is filtered by the PATH string it points at (not by the object the read
  serves) — a single reference as one indexed equality on that path, an index
  the engine builds for every kind's single references without a declaration,
  a `repeated` one through the index the reverse read walks; a reference
  pinned to `substrate.reamde.dev/core/actor` also takes the word `me` in
  `eq` and `in`, the actor of the person the read acts for
  (`{"readBy": {"eq": "me"}}`, from revision 8 of `records`), which is `422`
  on a read that acts for nobody, such as a trigger's — and every
  other declared property takes the full grammar (`eq`, `gt`,
  `gte`, `lt`, `lte`, `in`, `prefix`, `contains`, `exists`), compared as its
  declared [property type](data-model.md#property-types). State properties
  filter here like any other. A `money` property takes `eq`, `in`, the four
  comparisons and `exists`, and each operand is itself a money value:
  `{"price": {"gte": {"amount": 1000, "currency": "EUR"}}}` is every price
  of at least 10.00 EUR. The comparison holds within the operand's currency;
  a bare number carries no currency and is refused. A `quantity` property
  takes the same operators, and each operand is itself a quantity value
  without a comparator:
  `{"weight": {"lt": {"value": "160", "unit": "lb"}}}` is every weight
  below 160 pounds, a stored 72.4 kg among them. The operand's unit is any
  spelling of one of the repository's [unit records](units.md). The engine
  converts the operand exactly into each unit of the operand's linear
  component that the filtered kinds' stored values use, so a unit nobody
  stores never reaches the query; a stored value outside that component
  never matches. An operand whose unit does not convert to the property's
  declared `unit` through linear conversions is refused. On a kind binding
  the [observed](observations.md) trait, a `value` whose row says `delta:
  true` holds a difference: the filter compares it with the operand read as
  a difference, so `{"value": {"gt": {"value": "0.3", "unit": "Cel"}}}` is a
  deviation above 0.3 K on such a row and a temperature above 0.3 °C on any
  other. A property declaring `delta: true` compares every value that way.
  The units each kind stores are found through the repository's index of
  unit uses, one probe per spelling, and a filter whose operand reaches more
  than 256 stored spellings is refused. A filter without `filter.kinds`
  compares a quantity over every kind that declares the name, where each
  declares it as one quantity: a kind whose declared `unit` the operand does
  not reach matches nothing, and the operand is refused only where no kind
  remains. A filter that names its kinds refuses such an operand.
  Where some kind declares the name as something else (a string, a state), a
  quantity operand is refused and the request names its kinds. A value stored with a
  comparator (`<0.5`) matches only where the comparison holds for its whole
  half-line, and `in` is refused on a property that declares `comparator:
  true` ([the table](data-model.md#property-types)). `match` is the one operator that reads words
  rather than values: a query in the [search grammar](#the-search-grammar)
  against ONE property's own text, so `{"notes": {"match": "rack lay*"}}` is
  every record whose `notes` holds a word `rack` and a word starting `lay`,
  in any form and any case. It applies to string-family and prose properties
  (scalar or repeated, whose items are matched together), `title` and
  labels, and is refused by name on a number, an instant, a boolean, a state
  or a reference, which have no words. It vectorizes the value at read time,
  so it is exact to the property and not index-backed; the index-backed
  whole-record form is `search`.
- `search` narrows to the records whose **search index** matches a query in
  the [search grammar](#the-search-grammar): every text the kind indexes at
  once (the title, every string-family property, prose that has not opted
  out), index-backed. It is a PREDICATE like every other arm, so it composes
  with `properties`, `labels` and the rest, keeps the caller's `orderBy` and
  pages by the same keyset cursor. It says nothing about rank: that is `q`,
  the ranked read, which takes the same grammar and answers scores instead of
  a page. A query with no word to match (`"*"`, `"-"`) is `422 validation`
  naming the arm, never an empty page.
- `labels` matches the short, indexed metadata, and takes the **same condition
  objects** a property does: `{"owner/starred": {"eq": true}}`, never a bare
  value.
- `ids` narrows to a list of ids within the kinds already selected.
- `deleted` picks the tombstones: absent or `false` lists only live records,
  `true` lists only soft-deleted ones.
- `orphaned` picks the **orphaned mapping targets**: `true` lists only the
  records the engine has marked — a kind something maps onto, no live covered
  source left, and nothing on it pinned — and `false`
  only the unmarked. Absent is every record. It is derived state, not a
  property, so a re-linked record leaves the set on its next write
  ([the orphan mark](projection.md#when-the-last-source-goes-the-orphan-mark)).
- `ambiguous` picks the **ambiguous mapping sources**: `true` lists only the
  records the engine has marked (a source a mapping left unlinked because its
  probe found several candidates), and `false` only the unmarked. Absent is
  every record. Derived state like `orphaned`, it clears on the write that
  links the source
  ([`onAmbiguous`](projection.md#when-a-probe-finds-several-candidates-onambiguous)).
- `implements` selects every kind carrying one [trait](data-model.md#traits),
  across every package. Every arm narrows, so `implements` intersects with the
  kinds already in play rather than widening them; alone it is the cross-kind
  query. A pair that can match nothing is a `validation` error naming the
  mismatch, not an empty page.
- `purposes` selects the kinds declaring one of the named
  [purposes](vocabulary.md#the-reserved-keys), `primary`, `supporting` or
  `internal`, an undeclared purpose reading as `primary`:
  `{"purposes": ["primary", "supporting"]}` is everything but machinery. It
  intersects with `kinds` like `implements` does, and a set that admits no
  kind is an empty page, because a repository with no supporting kinds has no
  supporting records. Any other word is `422 validation` naming the three.
  The ranked read takes it beside `kinds`; the tail refuses it.
- `referencing` is the reverse read: the records pointing at one record,
  `{"ref": "<kind>/<id>", "property": …}` with `property` optional, or at any
  of several, `{"refs": ["<kind>/<id>", …]}`, at most 256
  ([above](#who-points-at-a-record-referencing)).
- `referencedBy` narrows by the records of one other kind that point at each
  row, or keeps the rows none points at:
  `{"kind": "<kind>", "property": "<reference>", "properties": {…}, "exists": false}`.
  A list alone takes it
  ([above](#what-points-at-each-record-referencedby)).

Ordering is `orderBy` with camelCase columns (`dueAt`, `at:desc,createdAt`, or
a JSON list of `{property, desc}`). A kind and an id sort in plain byte order,
whatever the database's locale: upper case before lower case, and punctuation
by its byte. A number sorts as a number and an instant
as an instant; a `money` property sorts by the exact number it denotes, across
currencies, so a list that wants one currency filters on it. A `quantity`
property sorts by its value converted to the root of its linear component
([units](units.md#how-the-server-converts)), kept to 40 decimal places of the
root unit (two values that agree that far tie and sort by kind and id): 155
`lb` sorts between 50 kg and 71000 g. The order needs every candidate
declaration to anchor the property with `unit` or `units`, all in one linear
component, and is refused otherwise, so an order by an observed `value`,
whose unit the metric decides per row, is refused. A row marked `delta:
true`, or a property declaring it, sorts as a difference. `rad` sorts by its
own number. A declared index on a quantity property is refused, because its
key would depend on one repository's units. A list cursor whose filter or
order converted a quantity carries the unit graph's revision, and a page
asked after a unit or conversion changed is refused. The engine resolves an order over the kinds the filter
selects (`kinds`, narrowed by `implements` and `purposes`), or over every kind
when the filter names none, so another kind's declaration of the same name
changes nothing. Where two selected kinds declare the name differently (a
quantity on one, a string on another), the order sorts by the property's
stored JSON text, and a filter naming the one kind restores the typed order. A
name any selected kind declares `secret` or `digest` is refused. Only declared
properties filter and order:
**filterable, indexed, and declared are the same set**, so a query that would
be slow is one the grammar cannot express.

A parameter or a filter arm a given [mode](#the-records-route) does not honor
is a `bad_request` that names it, never a silent success: `orderBy` with `q`,
`filter.properties` with `watch=1`, a `first` misspelled `First`. A misspelled
ordering column is refused naming the camelCase replacement, and a malformed
filter document is refused naming the field that would not decode. The
single-record `GET` honors no parameter at all, so once its kind resolves any
one it is sent (`expand`, `withEdges`, a typo) is the same `bad_request`. A
record's `PUT` and `PATCH` honor none either: their `ifVersion` is in the body,
so a `?ifVersion=` is refused rather than writing with no guard. `DELETE`
refuses every parameter but `ifVersion` and `purge`. A query string
that does not parse (a `;` separator, a bad `%` escape) is a `bad_request` on
each of these routes and `/changes`, naming the parse error, because the pair
it drops would otherwise read as absent.

### The window read

A list whose filter bounds `at` on **both** ends (`gte` or `gt`, and `lt` or
`lte`) over kinds that bind `temporal` is a **window read**, and it answers
with more than rows: every series among the kinds in play (a record of a kind
binding [`recurring`](data-model.md#traits) whose `recurrence` or `rdates` is
set) is expanded inside the window, and its occurrences are merged into the
page beside the plain rows and the overrides, ordered by slot
([decision 0081](decisions/0081-the-window-read-computes-occurrences-and-recurring-is-core.md)).
The series start counts once even if `rdates` supplies the only other
dates or repeats the start. Existing series with only `rdates` can now
show one more occurrence. Clients that schedule reminders from windows
should refresh those dates.
A slot the series' `exdates` names, or that an `override` row claims through
`recurrenceOf` and `originalAt` (whatever that row's own `at` and kind), is
left out; the series row itself is never on the page, it is on the timeline
only through its occurrences.

```http
GET /api/v1/records
      ?filter={"implements":"substrate.reamde.dev/core/temporal",
               "properties":{"at":{"gte":"2026-07-01T00:00:00Z","lt":"2026-07-08T00:00:00Z"}}}
      &orderBy=at

→ {"records": [
     {"id": "levo_20260701T060000Z", "kind": ".../health/medicationschedule",
      "properties": {"name": "Levothyroxine", "at": "2026-07-01T06:00:00Z",
                     "recurrenceOf": {"ref": ".../health/medicationschedule/levo"},
                     "originalAt": "2026-07-01T06:00:00Z", ...},
      "version": 0, "computed": true, ...},
     {"id": "dentist", "kind": ".../calendar/calendarevent", "properties": {...}, "version": 3, ...},
     ...],
   "cursor": "w.eyJh…", "head": 4211, "generation": "7f3a0c2e9b1d4e6f"}
```

A **computed occurrence** is served in the record envelope so nothing has to
render it differently: the series' kind, the id `<seriesId>_<slot>` (the slot
in UTC, `YYYYMMDDTHHMMSSZ`), the series' properties with `recurrence`,
`rdates` and `exdates` removed and the slot written under the series' own
temporal name (`endsAt` keeps the anchor's duration in the rule's zone's wall
clock), `version` 0, and `computed: true`. When the series' kind binds
`override` too (`task` and `medicationschedule` do), the envelope also
carries `recurrenceOf` and `originalAt`, so a `PUT` at the id, the envelope
as its body, **materializes the occurrence as an override**: that is how one
instance is moved, edited or given more detail. `GET` at that id answers the
same envelope while the series produces the slot and nothing overrides it. A
kind that does not bind `override` (a provider's series mirror, whose
exceptions are rows of another kind) gets a read-only envelope without the
pair. Cancelling one occurrence is adding its slot to the series' `exdates`.
A stored record at a computed id always wins.

The rules that hold the page correct: `orderBy` is `at`, ascending or
descending, and nothing else (a `bad_request` names it); the candidate series
are enumerated whole, and more than 10,000 in one window is a `validation`
error rather than a short page; a series whose rule the expander cannot walk
(too dense for its budget, an unknown zone) is named on the page's
`problems` and the page stands without it; a cursor is pinned to the filter
and direction it was minted under. One bound alone (`at` with only `gte`) is
an ordinary list: the rows are filtered as ever and nothing is computed.

A function body's `host.records.list` and an agent's `query` tool answer the
same window read for the same filter
([decision 0111](decisions/0111-a-function-and-an-agent-list-read-is-the-window-read.md)).

## Pagination

Lists page forward with a keyset cursor carried behind one opaque token. You
pass `first` for the page size (default 50, at most 500) and, on the next
request, the `cursor` a page returned as `after`:

```http
GET /api/v1/records?filter={"kinds":["samples.substrate.reamde.dev/tasks/task"]}&first=50
→ {"records": [...], "cursor": "eyJv…", "head": 4211, "generation": "7f3a0c2e9b1d4e6f"}

GET /api/v1/records?filter={"kinds":["samples.substrate.reamde.dev/tasks/task"]}&first=50&after=eyJv…
→ {"records": [...], "cursor": "eyJv…", "head": 4211, "generation": "7f3a0c2e9b1d4e6f"}
```

The cursor is **opaque**, so treat it as a token and never parse it. Its
payload is a keyset position (the last row's sort-key values plus the
`(kind, id)` tiebreak), not an offset, so a deep page costs the same as a
shallow one, and the walk is stable under concurrent writes. The tiebreak is
the pair, not the id alone: an id is unique only within a kind, so a cross-kind
walk needs both for a strict total order. The **stability guarantee** is exact:
a cursor walk sees every row that existed for the whole walk exactly once. A
row inserted or deleted mid-walk may or may not appear; a row that lived
throughout is never skipped and never repeated. The token is bound to the
`orderBy` AND the `filter` it was minted for, so replaying it against a
different order or a different predicate is refused (`422 validation`) rather
than silently seeking past rows the new predicate admits and answering a short
page that looked complete. An exhausted list carries no `cursor` at all: there
is no next page.

A token the server can no longer resume, through nothing the client did, is
refused with one answer, `410 compacted`, carrying the `head` and `generation`
to start over from: list again from the first page. It is the answer for a
request that is still valid and whose continuation is not. Four causes lead
there. The history was replaced since the walk began (a restore). The same
`filter` and `orderBy` now order the rows differently, because a declaration
or a [unit](units.md) they read changed: installing a package that declares a
property the order reads, for one, or, for an app's token, a kind its grant
reads declared since, which the same request now reaches (a cursor is bound to
the request the client sent, never to what its grant narrowed it to). For an
app's token, the request now reaches nothing it can read, as when the one kind
it read no longer has the purpose or binds the trait it asks for; the same
request without a cursor answers an empty page. Or the token was cut in
another order of kinds and ids: it carries, as its version, the order a
record's kind and id compare in, and a server refuses a token cut in an order
it does not compare in rather than resume it in its own. An upgrade that
changes that order, as the one that put kinds and ids in byte order did, ends
every walk in progress once, with a `410`. A request the server would refuse
as a fresh one gets that refusal with a cursor too: one that names a kind
since removed, or a trait whose last implementer went, or, for an app's token,
a kind it may no longer read, answers what the same request without a cursor
answers (`404`, `422`).
The [window read](#the-window-read)'s token follows the same rules.

### Addressing a page by its number

A reader that draws a numbered pagination bar cannot walk to page seven, so
the list takes `offset` as well: the count of ordered rows to discard before
the page begins ([decision 0084](decisions/0084-a-records-list-pages-by-offset-beside-the-keyset-cursor.md)).

```http
GET /api/v1/records?filter={"kinds":["samples.substrate.reamde.dev/tasks/task"]}&first=50&offset=300
→ {"records": [...], "cursor": "eyJv…", "head": 4211, "generation": "7f3a0c2e9b1d4e6f"}
```

`offset` and `after` are **alternatives**, and sending both is refused
(`422 validation`): a cursor seeks to a position in the order and an offset
skips a count of rows, so a page cannot do both. Two properties of the keyset
walk are given up by asking for a page this way, and neither is recoverable:

- **It is not stable.** An offset page is a snapshot of one instant. A row
  inserted or deleted by a concurrent writer shifts every later page, so a row
  can be skipped or seen twice across two offset reads. A walk that must see
  each row exactly once — an export, a sync, an agent reading a feed — pages
  with `after`.
- **It costs what it skips.** The rows before the page are ordered and then
  discarded, so a deep offset page costs more than a shallow one, where a
  keyset seek costs the same at any depth.

An offset page still returns a `cursor` minted from its last row, so a reader
that jumped to a page can hand off to a stable walk from there. `offset` is
refused on the [window read](#the-window-read) (`400 bad_request`), which
merges computed occurrences into the page and so has no row count to skip, and
on the ranked read, which has no keyset at all.

### Counting the filtered set

`count=1` asks the list for the size of the whole set its filter admits, and
the page answers it as `count` beside the rows
([decision 0134](decisions/0134-the-records-list-counts-its-filtered-set-on-request.md)):

```http
GET /api/v1/records?filter={"kinds":["samples.substrate.reamde.dev/tasks/task"],
                             "properties":{"status":{"eq":"open"}}}&first=1&count=1
→ {"records": [...], "cursor": "eyJv…", "head": 4211, "generation": "7f3a0c2e9b1d4e6f", "count": 312}
```

The count is the filter's, not the page's: `first`, `after` and `offset`
do not move it, so every page of one walk answers the same number unless a
write lands between them. It honors every arm the list does (`kinds`,
`implements`, `purposes`, `properties`, `labels`, `search`, `ids`, `referencing`,
`deleted`, `orphaned`, `ambiguous`) and excludes exactly what the list
excludes, a tombstone and a merged-away loser included. It is read in the
page's own snapshot, so the rows and the number agree. Zero is a count and is
answered; a list that did not ask carries no `count` at all. `1` is the only
value: any other is `400 bad_request` naming it, because a `count=true` read
as "no" would answer a page without the number its caller is about to render.
A reader that wants the number asks `first=1`, which answers it alongside
at most one record.

**It costs a scan of every matching row.** The count runs the list's own
predicate as one `SELECT count(*)` with no ordering and no row read out, so
it is served by the same indexes the list is, and the engine caps nothing.
Postgres has no cheaper exact count: a count over a million matching rows
visits a million index entries or rows. That is why it is opt-in, paid only
by the reader who asks.

A [window read](#the-window-read) counts the full time range before
pagination when none of the selected kinds binds `core/recurring`.
Otherwise it refuses `count` (`400 bad_request`) because a row count
would omit computed occurrences. This applies even to an empty recurring
kind. Installing a kind can change whether a broad filter accepts counts.
Name the kinds explicitly. If a window with an optional count returns
`400 bad_request`, retry once without `count` and surface any remaining
error. The ranked
read and the tail refuse it with every other parameter they do not honor.

Two continuation styles exist, and the parameter name says which you are
holding. The changelog uses real sequence numbers, `from` forward and `before`
backward, because a seq is a meaningful ordinal (its history response returns
a `cursor` seq to pass as the next `before`). Record lists use an opaque
cursor, passed back as `after`, or `offset` for a numbered page.

Every list response also carries the changelog **head** seq captured at the snapshot
it was served from, pinned once at the walk's start and carried through the
cursor, so every page of one walk reports the same head, and the history
**generation** that head belongs to. List, then resume a
[watch](changelog.md#watching) with `from={head}&generation={generation}`:
every listed row's change is at or before `head`, and the watch replays exactly
the changes after it, so the handoff has no gap and no double-see. A cursor
minted under one generation is refused after a restore replaces the history
with the same `410 compacted` the changefeed gives a stale `from=`, its
problem object naming the current `head` and `generation`: list again, never
a `422` a client would read as its own mistake.

## Discovery

`GET /.well-known/substrate/server.json` is discovery. It is unversioned and
unauthenticated, and opens no repository, so a client can call it before it
holds a token. The well-known path is what lets an outside system ask whether
a domain is a substrate at all before it speaks the rest of the contract, the
same way `/.well-known/openid-configuration` works for an OIDC issuer. It
reports: the served API versions; the server build; the
[changelog horizon](changelog.md#frames-and-the-horizon) for the server as a
whole, 0 (a repository's own is on its change pages); the reference
grammar this deployment speaks; the authentication endpoints beside the
versioned API (`/register`, `/login`, `/tokens`, `/password`, `/totp`); what
registration asks for; the request surface,
with its endpoint and its compatibility; the
[vocabulary dialect](vocabulary.md#vocabulary-evolution-and-the-dialect-contract)
this server reads, `vocabulary.dialect`, since the `discovery` feature's
revision 2; and a feature list. A publisher compares the dialect with the one
each version of a package needs. The
[changelog dialect](changelog.md#the-dialect-a-changelog-is-written-in) is not
on the wire: it is stored per repository, and a binary too old for a store
refuses to open it, which surfaces as `unavailable`. That
feature list is what a client reads instead of trying a route to see whether
it exists: each entry names a feature, which is a group of routes, with its
stability, its revision and the `surfaces` that serve it:

```json
{"versions": [{"name": "v1", "status": "served"}],
 "server": {"version": "…", "build": "…"},
 "changelog": {"horizon": 0},
 "vocabulary": {"dialect": 6},
 "features": [{"name": "records", "stability": "stable", "revision": 1, "surfaces": ["rest"]},
              {"name": "auth", "stability": "beta", "revision": 2, "surfaces": ["rest"],
               "notice": "Before 1.0, sign-in names a person, who then picks a repository."},
              {"name": "search", "stability": "beta", "revision": 1, "surfaces": ["rest"]},
              {"name": "agents", "stability": "experimental", "revision": 1, "surfaces": ["rest"]}],
 "surfaces": {"rest": {"endpoint": "/api/v1", "compatibility": "supported"},
              "mcp": {"endpoint": "/mcp", "compatibility": "preview"}},
 "grammar": {"kind": "<authority>/<package>/<name>",
             "record": "<authority>/<package>/<kind>/<id>",
             "collection": "/api/v1/records",
             "recordPath": "/api/v1/{authority}/{package}/{kind}/{id}",
             "actorTypes": ["person", "app", "function", "agent", "package", "system"]},
 "endpoints": {"register": "/register", "login": "/login", "tokens": "/tokens",
               "password": "/password", "totp": "/totp",
               "authorize": "/oauth/authorize", "token": "/oauth/token"},
 "registration": {"closed": false, "inviteRequired": true, "totpRequired": true,
                  "totpEnrollmentRequired": false, "nameHost": "substrate.example.com"},
 "oauth": {"callbackUrl": "https://substrate.example.com/api/v1/oauth/callback"}}
```

The example's feature list is abridged; [the features](#the-features) below
names every entry. `grammar.collection` is the records route and
`grammar.recordPath` the record path, so a client checks the two shapes it
must agree with the substrate about before it addresses anything.
`grammar.actorTypes` is the types of [actor record](#actors) a write may
link, since the `discovery` feature's revision 3, where it replaced
`grammar.actors`, the list of actor spellings.

`surfaces` is the verdict per request surface, and it is a different axis from
a feature's stability. `compatibility` is `supported` on `rest`: the REST API
is the interface a client builds on, and a break there is announced, never
silent. It is `preview` on `mcp`, at `/mcp`, whose tools may still move. A second, preview surface used to sit beside it and is gone
([decision 0079](decisions/0079-graphql-is-removed-and-the-records-read-is-one-route.md));
the object is keyed so its removal was one key leaving, not a reshaped
document. A feature's `stability` says how that feature's own routes may
change.

As of `discovery` revision 5, read `registration.closed` first. When
true, neither registration call is available. Otherwise
`registration.inviteRequired` says whether both calls require an
[invite code](auth.md#the-invite-code).

| `registration.totpRequired` | `registration.totpEnrollmentRequired` | Registration and sign-in |
| --- | --- | --- |
| true | false | Offer enrollment and allow explicit `skipTotp`. Always verify codes for enrolled people. |
| true | true | Require enrollment and verify codes for every person. |
| false | false | Local development only. Skip enrollment and code prompts. |

The existing `totpRequired` field continues to report verification for
enrolled accounts. Servers before revision 5 omit
`totpEnrollmentRequired` and allow explicit skips.
Sign-in clients can send the password first and prompt on `401 totp_required`.

`registration.nameHost` is the host a short name is
completed under at a registration and a rename, the host of
`SUBSTRATE_PUBLIC_URL`, empty where none is configured, and then a name is
typed whole ([the default name](auth.md#the-default-name)); a client previews
the name with it.

`oauth.callbackUrl`, since the `discovery` feature's revision 6, is the
redirect URI to register on an app created with a provider
([connecting an OAuth provider](bundles-catalog.md#connecting-an-oauth-provider)):
the value of `SUBSTRATE_OAUTH_CALLBACK_URL`, empty where it is unset, and then
no provider sign-in can start.

### The features

A feature's entry carries:

| Key | What it says |
| --- | ------------ |
| `name` | The feature. |
| `stability` | `stable`, `beta` or `experimental`: how the feature's routes may change. It is a promise about change, not about quality, and everything listed is served and works today ([stability](stability.md#the-three-labels)). |
| `revision` | A number that starts at 1 and only goes up. It goes up when the feature gains something a client may want to check for: a route, a parameter, a request field, a response field. Always present. |
| `surfaces` | The request surfaces that serve the feature's own operations, each a key of the document's `surfaces` object. They say nothing about its records: a trigger and a blob manifest are ordinary records and read through the records route whatever the entry lists. |
| `notice` | Present only where the server announces a coming break to a beta feature, or a deprecation. |

Every route the server registers is in exactly one feature, so an entry
stands for every route behind it. The entries, in the order the document lists
them:

| Feature | Stability | What it covers |
| ------- | --------- | -------------- |
| `discovery` | `stable` | This document and `GET /healthz`. Revision 5 distinguishes closed registration, optional enrollment and mandatory TOTP. Revision 6 adds `oauth.callbackUrl`. |
| `records` | `stable` | [The records route](#the-records-route), `GET` and `POST /api/v1/records`, the record path with its four verbs, and its `pin` and `release` (revision 4 adds them, and `marks` in place of `propertyMeta`) and `forget` (revision 7 adds it, and the record's `erasure`, `kept` among its fields, on a permanent delete's reply; revision 8 adds `me` in a filter on a reference to an actor; revision 9 adds the `referencedBy` filter arm). Revision 10 adds property selection with `select`. Revision 11 allows counts on windows without recurring kinds. |
| `errors` | `stable` | The [error](#errors) shape and its closed code set. It holds no route: every route answers with it. |
| `changefeed` | `stable` | `GET /api/v1/changes`, and the `watch=1` tail of the records route ([the changelog and watch](changelog.md)). |
| `blobs` | `stable` | [Blob](#blobs) upload and read. Revision 2 counts a blob that `markdown` text names as in use: it is kept, an app's token reads it, and [`referencing`](#who-points-at-a-record-referencing) lists the records that name it. |
| `triggers` | `stable` | A trigger's status, `run`, `wake` and `replay`, its parked deliveries, and the [webhook](#webhooks) door. |
| `functions` | `stable` | The function call ([functions](functions.md)). |
| `bundles` | `stable` | Bundle status and `bind`, and the catalog with its one `add` ([bundles](bundles.md)). |
| `auth` | `beta` | `/register`, `/login`, `/password`, `/totp`, `/tokens`, `/identity`, `/repository/delete`, `/repository/rename` and `/signout/everywhere` ([users and tokens](auth.md)). Since revision 3 a sign-in names a person, `identity`, and may name the repository it opens ([decision 0274](decisions/0274-a-person-signs-in-as-an-identity-beside-the-repositories-and-picks-the-repository.md)). Since revision 4 every token is held to its person's roles, a person who is not an admin reaches `/tokens` and `/identity` for their own, and `GET /identity` lists the roles held in each repository ([roles](auth.md#roles)). Since revision 5 an admin renames the repository at `/repository/rename`, its former name resolving for 90 days ([renaming a repository](auth.md#renaming-a-repository)). Revision 6 adds reading and acknowledging [server release notes](auth.md#server-release-notes) at `/identity/release-notes`. Since revision 7 a token an app's token minted names it in `mintedUnder` and [ends with it](auth.md#a-token-an-app-makes). Since revision 8 `GET /tokens` says [when each token was last used](auth.md#when-a-token-was-last-used), in `lastUsedAt`, `neverUsed` and `usesRecordedFrom`. |
| `apps` | `beta` | App authorization: `/oauth/authorize`, `/oauth/token`, `/oauth/revoke` and their two metadata documents, the owner's `/api/v1/authorizations`, and `POST /api/v1/vocabulary/takeover` ([authorizing apps](apps.md)). |
| `vocabulary` | `beta` | `/api/v1/vocabulary/apply`, `/plan`, `/upgrade` and, since revision 5, `/progress`, and a trait's implementors ([vocabulary](vocabulary.md)). Since revision 3 a kind's description says its `control` class ([roles](auth.md#roles)). |
| `retention` | `experimental` | `GET /api/v1/retention`: how long each kind's history is kept, as declared, overridden and in effect ([retention](#retention)). |
| `merge` | `beta` | `POST /api/v1/merge` and `POST /api/v1/split`. |
| `secrets` | `experimental` | `POST /api/v1/secrets/move` and `POST /api/v1/secrets/ssh-key`: the two ways to make one of your own secrets beside writing its record ([secrets](secrets.md#the-api)). |
| `connect` | `beta` | Revision 2 requires [browser confirmation](bundles.md#the-oauth-facility) with `POST /api/v1/oauth/start`, `GET /api/v1/oauth/callback` and `POST /api/v1/oauth/consent`. Use `?pair=0` in the same browser and `?pair=1` for another device. Without that parameter a request lacking `Origin` starts pairing. |
| `sync` | `beta` | `GET /api/v1/sync/status`. Since revision 2 a row says when the account's [newest item](traits.md#the-newest-item) is from, `newestItemAt`, and since when it is quiet, `quietSince`. |
| `domain` | `beta` | [Verify domain](auth.md#verify-domain): `POST /api/v1/repository/domain` and its `/verify`. |
| `export` | `beta` | `GET /api/v1/export`, the repository's recovery export: its archive as one tar, the manifest last ([backups](operations.md#backups), [the stored format](stored-format.md#the-archive)). Revision 2 is the archive's layout. |
| `search` | `beta` | The ranked read, `q=` on the records route ([search](#search)). It has no route of its own. Revision 2 adds property selection with `select`. |
| `metrics` | `beta` | `GET /metrics`. |
| `site` | `beta` | The deployment's site under `/site/`, and its tab icon. |
| `passages` | `experimental` | [Search passages](#search-passages) on ranked reads and lists with `filter.search`. |
| `aggregate` | `experimental` | [The aggregate read](#the-aggregate-read), `aggregate=` on the records route. |
| `embeddings` | `experimental` | The semantic arm of `q=`, its one door. |
| `units` | `experimental` | `GET /api/v1/units` and `GET /api/v1/units/convert` ([units](#units-and-conversions)). |
| `agents` | `experimental` | The agent chat and call routes, and a thread's `events`, `stop` and `continue` ([agents](agents.md)). Since revision 6 a message sent while a chat turn runs joins it ([a message while a turn runs](agents.md#a-message-while-a-turn-runs)). Since revision 7 a chat message may name the question it answers, `repliesTo` ([a message that answers a question](agents.md#a-message-that-answers-a-question)), and a resolved question, approval and change request link whose hand resolved it ([who resolved it](agents.md#who-resolved-it)). Since revision 8 the tool events and a tool row say when the call ran, `startedAt` and `finishedAt` ([when a call ran](agents.md#when-a-call-ran)). Revision 9 adds optional [chat effort](agents.md#chat-effort). Revision 10 adds [desktop expiry and owner stop requests](agent-sandbox.md#use-an-offline-desktop) on approval records. Revision 11 adds [tool review](agents.md#tool-review) through `autonomy` on chat and the thread, plus [task history and grants](agents.md#work-across-turns). Revision 15 adds [`cutBy` on the result](agents.md#a-reply-that-was-cut-short) and the causes `output_limit` and `output_filtered` for empty cuts. Revision 17 adds owner-initiated disposal of an idle draft at `llm/task/{id}/close`. Revision 18 lets an agent [open the sandbox a request needs](agent-sandbox.md) and starts its new chats with the review its owner chose. Revision 19 lets [work longer than one run](agents.md#work-longer-than-one-run) go on by itself, with `continues` on the result and on the `error` event. Revision 21 says which [spend limit a chat waits at](agents.md#a-chat-that-waits-at-a-spend-limit), `paused`, and keeps a thread's cost by the hour, `hourlyCost`. Revision 22 lets a message name [another model for an open chat](agents.md#session-options). Revision 23 lets the owner [decline a call with a reason](agents.md#approvals). Revision 24 adds [chat images](agents.md#chat-images). Revision 25 adds `line` to the tool events, to each `toolCalls` entry of a stored message and to an approval ([how a call reads](agents.md#how-a-call-reads)). |
| `mcp` | `experimental` | The MCP door at `/mcp` and its protected-resource metadata ([connecting an assistant](mcp.md)). Revision 5 adds optional [effort](agents.md#chat-effort) to the chat tool. Revision 6 adds `cutBy` to the chat answer and reports empty cuts as `failed`. Revision 7 adds JSON chunks for oversized structured properties. Revision 8 adds `select` to query. Revision 9 adds `passages`. |
| `images` | `experimental` | The outbound image proxy `GET /api/v1/images` ([image proxy](#image-proxy)). |
| `operatorDefaults` | `experimental` | `GET /api/v1/operator/defaults` ([operator defaults](#operator-defaults)). |
| `speech` | `experimental` | `GET /api/v1/speech`, `POST /api/v1/speech/transcriptions` and `POST /api/v1/speech/sessions`: speech to text on the operator's keys ([speech to text](speech.md)). |
| `push` | `experimental` | `GET /api/v1/push/key`, `GET /api/v1/push/badge` and `GET /api/v1/push/events/{eventId}`, the `core/device` kind, and pushes for `reply`, `failed`, `request` and `read` ([push](#push)). Listed only while the operator leaves push on. |
| `publishing` | `experimental` | Publishing one of the repository's own packages under an authority it proved: `POST /api/v1/packages/publish`, `POST /api/v1/packages/release` (a package's next release, not a record's `…/release`, which is the marks'), `GET /api/v1/packages/releases`, and the document and closures another server installs from under `/published/` ([publishing](publishing.md)). |
| `neighborhood` | `experimental` | `POST /api/v1/neighborhood`: 1- or 2-hop temporally filtered subgraph traversal over record references. |
| `mcpClients` | `experimental` | Remote MCP client presets, tool discovery refresh, and OAuth start: `GET /api/v1/mcp/presets`, `POST /api/v1/mcp/servers/{id}/refresh`, and `POST /api/v1/mcp/servers/{id}/oauth/start`. Revision 2 uses the same [pairing and confirmation](bundles.md#the-oauth-facility) as provider accounts. Revision 3 keeps a discovered tool's `title` and declared `line` ([remote MCP tools](agents.md#remote-mcp-tools)). |
| `machineAgent` | `experimental` | The [agent of a machine](machines.md), which the machine downloads from its server without a token: `GET /agent/install.sh` is the script that installs it, `GET /agent/{system}/substrate-sandbox` the program for a system such as `linux-arm64`, with its SHA-256 as the `ETag`, and `GET /agent/{system}/substrate-sandbox.sha256` that hash. |
| `machines` | `experimental` | [Machines](machines.md) that environments run on: `POST /api/v1/machines/{provider}/token` makes the token that a machine's agent connects with and answers with it once, `GET /api/v1/machines/connect` takes that agent's WebSocket, `POST /api/v1/machines/{provider}/connect` tries a machine now, and `POST /api/v1/environments/{id}/prepare` prepares an environment anew. Revision 2 also reads a private repository with an SSH key: `checkoutToken` of an `llm/environment` takes a private key as well as a token. |
| `voice` | `experimental` | `GET /api/v1/voice`, `POST /api/v1/voice/tickets`, `GET /api/v1/substrate.reamde.dev/core/agent/{name}/voice` and `GET /api/v1/voice/control`: live bidirectional audio sessions and proactive control events. Revision 2 adds [session speech preferences and per-call progress](#live-conversation-events). Revision 4 lists each live provider's `voices` and adds the `openailive` wire (OpenAI's GPT-Live models). Revision 5 adds `line` to `moss.progress`. |

Every entry lists the `rest` surface except `mcp`, which lists `mcp` alone.

The list is the same for every deployment of a given build, with one
exception. `operatorDefaults` is listed only where the server booted with an
[operator defaults](operations.md#operator-defaults) file, and its entry is
what tells a client the operator pays for anything. `metrics` and `site` are
listed on every server, whether or not the deployment turns their routes on:
the list says what the build serves and what it promises about it, and
whether a deployment has a site is the document's own `site` object.

`embeddings` is listed like the rest. Discovery opens no repository, so it
does not answer the narrower question of whether the CALLER's repository
declares an [`llm/provider` row](agents.md): the first semantic query answers
that one, naming the property no row declares.

The list is built from one table in the server
(`internal/api/features.go`), and a test holds that table to the router: a
route no feature holds fails it, and so does a feature naming a route the
server does not serve.

### Reading a revision

The server refuses a request field it does not know with `400 bad_request`,
so a client that sends a field a later release added fails on an older
server. The revision is how it asks first:

- **Check a feature's revision before sending something that revision
  added.** Find the entry by `name` and compare its `revision` with the one
  the field, parameter or route arrived at. A server from before revisions
  sends none, which meets no minimum.
- **Ignore a response field you do not know.** A later release may add one
  to any answer.

A definition's `writer:` is an example: from revision 4 of `records`,
revision 2 of `vocabulary` and revision 3 of `mcp` it is a type of actor or
a list of them ([who may write a property](vocabulary.md#who-may-write-a-property)),
where it was one of three words before. A client that reads or sends one
checks the revision of the feature it goes through.

Read the `stability` beside it for how the feature may change, and the
`notice` for a break that is coming. [Stability](stability.md) is the whole
policy: what each label promises, the label a package states for its kinds,
and what an upgrade may change.

### The API version

Send every request to the `/api/v1` prefix. It is the only prefix served,
and `versions` lists it with status `served`; `deprecated` is the other value
the field declares.

Under `/api/v1` the API **only gains things**: routes, parameters and fields
are added, and nothing a stable feature serves is removed, renamed or
narrowed. A beta feature may break after a notice a release ahead, and an
experimental one may change or lose a route in any release
(`POST /api/v1/embeddings/reembed` was withdrawn that way, and re-embedding is
the operator's `substratectl repository reembed`). A later `/api/v2` would be
served beside `/api/v1`, for a period the release that adds it states. A kind
is never served in two shapes at once, and there is no Kubernetes-style
multi-version conversion machinery
([stability](stability.md#only-additions-surface-by-surface)). Those promises
are written for 1.x: the server is below 1.0, and until then a release may
still break a stable feature, with the steps in its release notes
([what is not in force yet](stability.md#what-is-not-in-force-yet)).

## Search

Search is the records route's **ranked read**, `GET /api/v1/records?q=`, and
there is no other door: `?filter=` selects rows by predicate, `q` scores and
orders them, and the two answer different questions.

```http
GET /api/v1/records?q=quarterly+review&mode=hybrid
                    &filter={"kinds":["~/notes/note"]}&first=20

→ {"records": [{"id": "n4", "kind": "~/notes/note", …}, …],
   "scores": {"~/notes/note/n4": {"lexical": 0.42, "semantic": 0.81}, …},
   "pending": 0}
```

It has two arms:

- **Lexical**, on by default for every kind. The title and every
  string-family property index into full-text search, weighted in three bands
  (title first, then declared string properties, then the rest), and `q` takes
  the [search grammar](#the-search-grammar) below. A property opts
  out with `fts: false`; secret-typed properties never index. An email
  address, a URL or a path also indexes the words inside it
  (`ada@inbox.example` is found by `ada`, `inbox` and `inbox.example`), and a
  word with a diacritic also indexes its folded spelling (`José` is found by
  `jose`). Changing what a kind indexes re-indexes its existing records in the
  same apply, and a binary whose indexing rules changed re-indexes every
  record at the repository's next open, in both cases without moving a
  `version` or `updatedAt`.
- **Semantic**, strictly opt-in per property with `embed: true` (the shipped
  vocabulary opts in long prose: message and mail bodies, task and event
  descriptions, and transcripts). Opted-in text is chunked into overlapping windows
  and embedded **asynchronously** after commit, off a queue, so writes never
  wait on an embedding call. Vectors live in Postgres (pgvector) beside
  everything else, 1536 wide
  ([0026](decisions/0026-embedding-vectors-are-1536-wide-or-refused.md)).

**How the lexical arm ranks.** Its candidates are the records holding ANY of
the query's words, every `-exclusion` still applied, so a query with one word
no record holds still finds the records holding the others. The records
holding every word rank first. Within that, the arm ranks by
[BM25F](decisions/0136-search-ranks-by-bm25f-and-a-kinds-purpose.md): each band is a
field with its own weight (title 3, short strings 1.5, prose 1) and its own
length normalization, a word held by few records weighs more than one held by
many, and repetition saturates, so a title match outranks a long text that
repeats the word. A prefix (`lay*`) ranks the word itself above its
completions. `filter.search` and `match` stay predicates: they require every
word, exactly as the grammar reads.

**How the lexical arm is bounded.** Each candidate pass reads at most 2000
matching records, newest first, and the records matching every word are kept
first. Within a pass, the best 400 (more for a large `first`) are kept by the
pre-rank: `ts_rank` against the query's positive words, divided by log2 of
the record's length plus one. A long text that repeats a word therefore does
not crowd out short records naming it; the cost is that a long record titled
by the word can be cut when many short records hold it. The arm runs under a
5 s budget, and the records matching every word get half of it to be found
and pre-ranked, because both read each record's text, which a cold disk
serves slowly. When counting or finding them runs past that half (a common
word, read on the row newest first), 400 of them are taken from the full-text
index instead, whichever it answers first, or all of them where the index
holds no more. That read stops at three quarters of the budget; past it, and
whenever the budget runs out before any match was read, the lexical arm
answers no hits, with a note saying the matches could not be read in time,
never a 503. When the pre-rank runs past the half, the newest 400 are taken.
Either way they go to scoring without a pre-rank, and the relaxed pass is
skipped.
The relaxed pass itself stops at four fifths of the budget. When BM25F scoring of the candidates does not finish within
the budget, the lexical hits are ordered by the pre-rank instead (in
`lexical` mode the records matching every word still come first), or newest
first where the pre-rank was skipped, and `scores.lexical` carries that
order as a value in (0, 1). So a common word searched cold can take the
whole 5 s and answer its matches newest first, not by relevance. Any of
these cuts sets `capped: true` beside the ranking and a
`note` saying which cut happened and how to narrow the query.

**How the semantic arm is bounded.** The arm reads its candidates from an
approximate nearest-neighbor index (HNSW) over half-precision copies of the
stored vectors: four chunks for every record the arm ranks, at least 100 and
at most 1000. An approximate index can miss a near neighbor, so a record
whose best chunk is close to the query is not certain to be found, and a
search narrowed to a kind that holds few of the vectors may find fewer
candidates. Each candidate is then rescored exactly against its
full-precision vector, and `scores.semantic` is that exact cosine. The arm,
embedding the query included, runs under the same 5 s budget as the lexical
arm. When it does not finish within the budget, or the embeddings provider
fails to embed the query, `hybrid` answers from the lexical arm alone with a
`note` saying the hits are ranked by their words only and why; `capped` is
not set, because a narrower query would not help. `semantic` mode has no
other arm, so it fails with the `unavailable` code. The arm needs pgvector
0.8 or later; on an older one, `hybrid` always answers by its words.

`mode` picks `lexical`, `semantic`, or `hybrid` (the default): hybrid runs both
arms and fuses them by rank (reciprocal rank fusion), so a record near the
top of both ranks highest and neither arm's scale decides. Every hit's score
is then weighed by its kind's [purpose](vocabulary.md#the-reserved-keys):
`primary` 1, `supporting` 0.8, `internal` 0.4, so machinery (accounts, sync
state, the vocabulary itself) ranks below the data it describes without being
hidden; `filter.purposes` hides it. `first` is the hit count, 20 by default.
The answer is the records in rank order, each one's raw per-arm scores under
`scores` keyed by record path (`lexical` is the BM25F sum, unbounded, or
`ts_rank` between 0 and 1 when scoring fell back as described above;
`semantic` cosine similarity; 0 where an arm did not rank), so a caller can
threshold rather than trust a rank, as long as it reads `note` on a `capped`
page first, and `pending`: the number of properties
the drain has yet to buy vectors for, counted whenever the semantic arm was
asked for. Non-zero means the ranking covers a partial index (a repository
[restored from its archive](operations.md#backups), a `reembed` in
progress), and it falls to 0 as the drain buys. In a repository that has named
no embeddings provider, hybrid degrades to lexical and `semantic` reports an
error rather than pretending. While properties are queued and no vector from
the resolved provider and model has landed yet, `semantic` refuses with the
`unavailable` code and the count, so "no vectors yet" never reads as "no
matches"; hybrid returns its lexical arm alone. With nothing queued, a
repository with nothing embeddable returns no hits, and a row re-pointed at a
model nobody ran `substratectl repository reembed` for is refused naming the
command.

**Which model bought the vectors is data, per repository.** The one
[`llm/provider`](agents.md#providers) row declaring `embedModel` is where a
repository buys them, each stored vector names that row and that model, and the
semantic arm scores only the currently resolved pair. Re-point the row and the
older vectors stop being scored rather than being ranked against the new ones:
cosine distance between two models' vectors is not a distance. `substratectl
--dsn … repository reembed <repository>` queues their replacement, which the
server's drain loop buys a batch at a time. There is no REST verb for it: it is
the operator's hat, on the box.

### The search grammar

One grammar is read wherever words are matched against a record: the ranked
read's `q`, the list's [`search`](#the-filter-grammar) arm and a property's
`match`. It is web-search syntax plus a word prefix, and every word is
matched in any form (`racks` finds `rack`, the dictionary's stemming) and any
case:

| You type | It means |
| --- | --- |
| `rack layout` | every word, in any order |
| `lay*` | a word starting with `lay` (a star anywhere in a word marks it a prefix of its letters: `*lay*` and `lay*` are one query, because the index holds whole words and can answer "starts with" but never "contains"). A prefix is matched as typed, not stemmed: `ans*` finds `Ansel` and not `anthropic`, and it also finds the word's own stemmed form |
| `"rack layout"` | the words adjacent, in that order |
| `-lunch` | without this word; `-"weekly sync"` without this phrase |
| `rack OR lunch` | either word (`OR` in capitals; `or` is a word) |

Quoted phrases can miss matches late in a long record.
[Postgres limits](https://www.postgresql.org/docs/current/textsearch-limitations.html)
positions in a search vector to 16,383 and stores at most 256 positions
per lexeme. Once the index loses positions it cannot reliably tell which
words are adjacent. A negated phrase can also let such a record through.
Search without quotes to find candidates, then check the original text
for the exact phrase.

A word with a diacritic also matches its folded spelling, so `José` and
`jose` find the same records. Nothing typed reaches the query parser as an
operator: `geo:*` is the word `geo:` as a prefix, `a&b` is one word.
A query that is stars, quotes and dashes alone has no word to match and is
refused as `422 validation` naming the door (`q`, `filter.search`, or the
property), never answered as "no matches". The semantic arm embeds the query
as typed: a prefix means nothing to an embedding.

### Search passages

The experimental `passages` feature previews text on a ranked read or a
list with `filter.search`. Check discovery before requesting it.
`passages=1` searches only the properties returned by `select`. To preview
other visible text while downloading just titles, ask explicitly for
`GET /api/v1/records?q=layout&select=title&passages=all`.

```json
{"passages":{"~/notes/note/abc":[{"version":7,"property":"body","offset":128,"text":"Rack layout for floor two"}]}}
```

Each offset counts Unicode code points from the start of that property
at that record version. Pass the offset to MCP's `query` and check the
version again before citing the source. MCP spells the two options
`passages:"selected"` and `passages:"all"`.

An edit to a series can change a computed occurrence's text while its
version stays zero. The server keeps those occurrences in the window,
omits their previews and sets `passagesIncomplete:true`. Stored overrides
have their own versions and can still return previews.

A preview shows nearby text. It cannot explain the ranking. The server
checks short excerpts of indexed strings and titles against the lexical
query, keeping words joined by AND together. A match across properties,
a long phrase or a relaxed or semantic hit may have no preview.
Semantic-only mode refuses `passages` with `400 bad_request`. Previews
cannot recover records missing from search.

The server keeps up to three disjoint previews per record. It skips any
excerpt that overlaps one it kept, even if another match falls in the
part outside the overlap. Use the source text to check every occurrence.

At most one extra database query shares the search time budget. The
page sets `passagesIncomplete:true` if extraction fails, runs out of time
or space, skips an unbroken stretch of text or hits the limit on disjoint
previews. Even a complete scan can return hits without previews.

The substrate does retrieval only: it returns typed records with scores, and
anything generative built on top (a RAG loop, an assistant) is a client
reading this API like every other. [Functions](functions.md) run on the shared
runner and reach the same search through a host call, under their declared
read allowlist, and an agent reaches it through the `q` arm of its
[`query` tool](agents.md#tools).

One ranking rule is built in: the shipped `person` carries a two-state
`prominence` machine (`utility` at birth, `known` once something promotes it,
an address-book sync or the owner), and search ranks `utility` people below
every `known` person, however well they score, so the recruiter who emailed
once never outranks a friend. Against the hits of other kinds a `utility`
person's score is halved and competes like any other, so a contact synced a
moment ago still outranks the machinery their name happens to match, and a
strong match on a task still outranks them.

## The aggregate read

`GET /api/v1/records?aggregate=` reduces measured values into time buckets
([decision 0161](decisions/0161-the-aggregate-read-is-a-mode-of-the-records-route-checked-before-it-runs.md)):
average heart rate per week, steps per day, hours a door was open. It reads
the observed index the fold derives from every kind that binds core's
`observed` trait ([observations](observations.md#the-observed-index)), or a
declared number of the filtered kinds. `aggregate` and `downsample` are strict
JSON, so a misspelled key is a `400` naming it (a key removed before v1 is a
`400` saying what replaced it, [removed keys](#removed-keys)), and the mode
refuses `q`,
`watch`, `count`, `orderBy`, `first`, `after`, `offset`, `expand` and
`withAnnotations` by name. Everything else a request can be refused for is a
`422 validation` naming the limit, the form, the unit or the parameter, and
it is refused before any point or rollup row is reduced: the one statement
that finds which forms and codes the range holds runs first, over the rollup
rows' keys and the points at the range's cut ends. Two budget checks come
later, before a row is written; [budgets](#budgets) names them. A metric,
downsample or latest read over a kind whose observed index the background
pass is re-deriving is a `503 unavailable` with `Retry-After`, checked in the
read's own snapshot before anything is read ([readiness](#readiness)).

```http
GET /api/v1/records?filter={"kinds":["substrate.reamde.dev/observations/trace"]}
  &aggregate={"metric": {"ref": "substrate.reamde.dev/observations/metric/health/heart_rate"},
              "range": {"gte": "2026-07-20T00:00:00+03:00", "lt": "2026-07-27T00:00:00+03:00"},
              "bucket": {"calendar": "week", "weekStart": "monday", "timezone": "Europe/Athens"},
              "reducers": [{"durationIn": [95, 114]}, {"durationIn": [114, 133]}, "avg"],
              "maxGap": "PT5M",
              "sources": {"policy": "priority", "order": ["applehealth/iphone/apple-watch", "whoop/e2e"]},
              "durationUnit": "min"}

→ {"metric": "substrate.reamde.dev/observations/metric/health/heart_rate",
   "unit": "1/min",
   "bucket": {"calendar": "week", "timezone": "Europe/Athens", "weekStart": "monday"},
   "from": "raw", "exact": false,
   "rows": [{"start": "2026-07-20T00:00:00+03:00", "end": "2026-07-27T00:00:00+03:00",
             "form": "gauge", "from": "raw",
             "sources": ["substrate.reamde.dev/observations/source/applehealth/iphone/apple-watch"],
             "coverage": "P5DT3H33M",
             "values": [{"reducer": {"durationIn": [95, 114]}, "value": "19", "unit": "min"},
                        {"reducer": {"durationIn": [114, 133]}, "value": "35", "unit": "min"},
                        {"reducer": "avg", "value": "65.0605308112775", "unit": "1/min"}],
             "count": 1933}],
   "sources": ["substrate.reamde.dev/observations/source/applehealth/iphone/apple-watch"],
   "head": {"changelog": 72469, "generation": "pn2vgcqd6wfg"}}
```

The `order` ranks the Apple Watch first, and each source below it fills
what the ones above it do not cover. WHOOP writes heart rate only as
summaries, so a read of raw points finds none of its values and the row
names the watch alone. The `avg` is the week's time-weighted mean heart
rate. The watch samples about every five minutes and holds each value four,
so `coverage` is about three quarters of the week.

[Building health apps](health-apps.md) has a section for each screen of a
health app, each with the reads that fill it and the answer a demo
repository gave.

A function reads the same body with
[`host.records.aggregate`](functions.md#the-sdk), an agent with the `query`
tool's `filter`, `aggregate` and `downsample` arguments
([agents](agents.md#tools)), and a person with
[`substratectl aggregate`](substratectl.md#reading), which has a flag for
each field except a `metrics` entry's own options, which go in `--body`. A
function's and an agent's read is refused before it runs where
its series times buckets pass the rows left of their read budget.

### The request

| Key | Means | Default |
| --- | --- | --- |
| `metric` | `{"ref": "<metric record path>"}`: read the observed index for this metric; a path that is not a metric's, or that no metric record has and no observed value names, is a `422` | |
| `metrics` | `[{"ref", "unit"?, "durationUnit"?, "reducers"?, "from"?, "statistic"?}]`: up to 16 metrics in one read ([several metrics](#several-metrics-in-one-read)) | `durationUnit`, `reducers` and `from` are the read's |
| `property` | `{"name", "anchor"?, "utcOffset"?, "groupBy"?, "sources"?}`: reduce a declared number or duration of the filtered kinds instead, placed in time by `anchor` ([the property read](#the-property-read)) | `anchor` is `at` |
| `latest` | `true`: [the latest read](#the-latest-read), each group's newest point instead of buckets | `false` |
| `range` | `{"gte", "lt"}`, two RFC 3339 instants, the half-open range; with `recordedLocal: true`, whole recorded-local dates ([below](#the-four-time-modes)) | required, except on the latest read |
| `bucket` | one of the four time modes below; absent is one bucket over the whole range | |
| `reducers` | the reducers, each a name or a one-key object with its argument | required, except on a downsample and on a `metrics` read whose every entry names its own |
| `groupBy` | any of `source`, `about`, `code`, `metric`, `channel`, and `statistic` on a read from summaries or the latest read | |
| `from` | `raw` (gauges, amounts, counters), `summaries` (summary points) or `prefer-raw` | `raw` |
| `sources` | `{"policy", "order"?}`: `separate` or `priority` | `separate` |
| `unit` | the unit the values answer in, which converts to the metric's `unit` through linear conversions; refused beside `metrics`, whose entries name their own | the metric record's `unit`, else the first stream's |
| `durationUnit` | a unit of duration (`ms`, `s`, `min`, `h`, `d`, `wk`) `durationIn` and `timeInState` answer their times in | `s` |
| `maxGap` | an ISO 8601 duration capping how long a gauge's value holds after its point | none |
| `fill` | `zero`: a bucket a series holds no row in answers zero | none |
| `rolling` | `{"buckets", "reducers"?, "through"?}`: `avg`, `sum`, `min`, `max` or `stddev` over a window of buckets ending at this bucket (`through: "current"`) or the one before it (`"previous"`) | `reducers` is `["avg"]`, `through` is `current` |
| `budget` | `{"maxBuckets"?, "maxSamples"?, "maxGroups"?}` | see [budgets](#budgets) |

At most one of `metric`, `metrics` and `property`; two is a `422`, and a
bucketed read with none is a `422` too. The latest read may name none and
select its streams by `filter` alone. A bucketed read with no `range` is a
`422` pointing at `"latest": true`. A metric read's
`filter` takes `kinds` and `implements` (a kind that does not bind `observed`
is refused by name) and `eq` or `in` on the stream properties `source`,
`about`, `metric` and `channel`; `eq` beside `in` on one property admits what
both admit, as the list's filter does. Any other arm is a `400`. A property
read takes the whole [filter grammar](#the-filter-grammar).

A `source`, `about` or `metric` value is a record path, `{ref}`, or a bare id
the read completes with the kind the selected kinds' reference pins, as the
list's filter does: `manual` is `substrate.reamde.dev/observations/source/manual` and
never `.../source/whoop/e2e/manual`. A bare id is a `422` where those kinds
pin no kind, any kind (`about`) or two. A path no stream holds answers no
rows.

A value may leave out its `source`, `about` or `channel`. The filter selects
those streams with `{"exists": false}`, and the others with
`{"exists": true}`. A `null` inside `in` is the absent key, so
`{"channel": {"in": [null, "workout"]}}` is "no channel, or workout". `eq`
on `""` is refused.

`code` filters the intervals by code after they are built from every
transition, so a door's `closed` still ends the `open` before it.
`statistic` (`eq` or `in`) narrows the summaries to those statistics; a
gauge's, an amount's or a counter's values carry none and are kept.

### The four time modes

| `bucket` | Buckets | A row's `start` and `end` |
| --- | --- | --- |
| `{"every": "PT5M", "origin"?, "place"?}` | fixed lengths counted from `origin` (the Unix epoch by default), on UTC instants | in the range's offset |
| `{"calendar": "day", "timezone": "Europe/Athens", "weekStart"?, "place"?}` | `hour`, `day`, `week` or `month` in the zone; a day across a clock change is 23 or 25 hours | in the zone, each with its own offset |
| `{"calendar": "day", "fallbackTimezone"?, "place"?}` (no `timezone`) | the recorded-local calendar: each point lands on the date its own UTC offset names, so a travel day can be 20 or 31 hours | `start` at the offset of the row's own first point, `end` at its last point's (points at one instant ordered by record id, then index); a row with no point, at the offsets of the first and last value held in it; a row `fill` makes, at its bucket's other rows', else the range's |
| `{"records": {"filter", "sources"?, "utcOffsets"?}}` | each record the filter matches with `at` inside the range is one bucket, `[at, endsAt)`, less the records `sources` drops | the record's window, in the range's offset, or with `utcOffsets` (`{"start": "utcOffsetStart", "end"?: "utcOffsetEnd"}`, the records' declared `int` properties holding minutes east of UTC; `end` is `start`'s where absent) `start` at the record's start offset and `end` at its end offset, the range's where the record holds none; the row carries `record: {ref, version}` and `nonAdditive: true`, because windows may overlap |

`weekStart` is a day name (`monday` by default). A bucket that the range cuts
is clipped to the range, and its `start` or `end` says so.

`place` says where a value with a span lands: `start` puts it in the bucket
its start lies in, `end` in the bucket its last instant lies in, so a night
from 23:00 to 07:00, or from 00:30 to 08:00, lands on the day it ends and each
day holds one night. Where the request names no `place`, the metric record's
`bucketPlace` decides it in the `every` and `calendar` modes (`end` for
sleep stages), else `start`, and the answer's `bucket.place` says which; a
metric whose values are all instants places them by start either way. A span ending at midnight lands on the day
before. Under `end` the read takes the values whose end lies in the range,
wherever they start (a night started the evening before the range counts),
reads amounts from raw points, and is a `422` where the request names it and
it would take a gauge's or a counter's points, which are instants; the
records mode and the property read refuse it. In the recorded-local calendar a value carries one UTC offset, its
start's, so `end` dates its last instant at that offset: a day summary whose
offset changes before it ends (the autumn clock change, a westward travel
day) lands on the next date. A value with no offset under
`fallbackTimezone` takes the zone's offset at its last instant and lands on
its own day, as a calendar in a named zone places it.

**Where a value lands.** In the `every` and `calendar` modes a point lands
whole in the bucket its start lies in (its end under `place` `end`), so an
amount that runs past the bucket's end counts whole there, and a gauge's
held time is cut at each bucket's start and end. In the records mode a
gauge's held time is cut at each window's start and end, and an amount
counts in every window its span meets by the part inside: a sleep stage from
23:59:59.5 to 00:30 counts 29 minutes 59.5 seconds in a window opening at
midnight, and one running ten minutes past the window's end counts up to
it. The part is clipped to the window, so the row's `coverage` is the time
inside, and its number is taken in proportion to the time inside, linearly:
exact for a stage whose value is its duration, an approximation for an
amount spread unevenly over its span. Each row counts such amounts in
`count` and says how many it cut in `prorated`. A summary, a gauge's point
and a counter's reading land in a window by their instant, so a value
stamped at the instant a window ends falls outside it (the window is
`[at, endsAt)`; [reading](observations.md#reading)). The records mode reads
amounts from raw points. A point or a held interval in several windows is a
copy in each, and every copy past the first counts against `maxSamples`.

**The records' source policy.** Several sources write one night or one run
as a record each, and the records mode makes a window of every record the
filter matches, so a night three devices recorded is three windows.
`bucket.records.sources` chooses among them:

```json
{"policy": "priority", "order": ["whoop/e2e", "applehealth/iphone/apple-watch"], "property": "source", "match": ["sport"]}
```

`property` names the records' declared property that holds their source (a
reference, a string or an enum, declared by every kind the filter selects),
and `order` ranks up to 100 of its values, first highest; a reference's
bare id is completed as the filter completes it. A record whose own
`[at, endsAt)` overlaps a kept record of a higher-ranked source is dropped
and makes no window. A record with no `endsAt` is an instant: a kept
higher-ranked record whose span holds its `at`, or an instant at the same
`at`, drops it, and it drops no record with a span, so a night a band
wrote before it had an end does not drop the watch's whole night. A source
the order does not name ranks last, and two records of one rank never drop
each other. `match` (optional) names
declared string, enum or reference properties that must also be equal: with
`["sport"]` a band's three-hour activity drops neither the run nor the walk
a watch recorded inside it unless they name its sport. A record outside the
range that overlaps one inside still drops it where the policy keeps it,
which the read decides from the records ranked above it, beyond the range
too. A record is kept or dropped as a range holding them all would decide,
so two adjacent ranges never count one night twice and never drop one from
both. `separate`, the default, keeps every record. This
policy chooses the windows, the request's `sources` chooses among the points
inside each window, and each takes its own `order`.

In the recorded-local calendar the range selects points by instant, so a day
at another offset than the range's is cut where the range starts and ends: a
range of 2026-09-21 at `+03:00` over points at `+01:00` answers 2026-09-20
from `22:00+01:00` to midnight and 2026-09-21 from midnight to `22:00+01:00`.
A row's `start` and `end` are its own group's and code's, whatever else the
read selects, except on a [several-metric read](#several-metrics-in-one-read).

To read whole dates instead, set `range.recordedLocal: true` on a
recorded-local day read (`calendar` `day`, no `timezone`). `gte` and `lt`
then name dates, `2026-09-21` or a midnight whose date is read as written,
and the answer holds a row for each date in `[gte, lt)` that a point was
lived on, at whatever offset: the read takes the instants from the first
date's start at `+14:00` to the last date's end at `-12:00` and answers no
row of a date outside the range. Those dates count against no budget but
`maxSamples`: one date reads under `maxBuckets: 1`. Any other bucket refuses the flag with a
`422` naming `aggregate.range.recordedLocal`.

A value written without a UTC offset has no recorded-local date. A
recorded-local read of a stream holding one in the range is a `422` naming
the stream and `bucket.fallbackTimezone`, decided before any point is
reduced. With `fallbackTimezone` (an IANA zone) the read places each such
value by that zone's clock at its instant, reads the stream from raw points,
and counts the values it placed so in the row's `offsetless`. A calendar in a
named `timezone` places every value by that zone and takes no
`fallbackTimezone`.

### The latest read

`"latest": true` is the newest point of each group, straight from the index's
latest table: the dashboard's "current value of everything". It answers one
`last` value per row, with the value's `comparator` where it was written with
one, and the instant of the group's earliest point in `first`, one index
probe per stream whatever its length. `metric` is optional (the filter's `properties.metric` may select
several), `groupBy` takes the stream keys and `statistic` (a night's latest
average and maximum, a row each), and each row's `start` and `end` are the
newest point's `ts` and `ts_end` at its own offset, its `count` the group's
point count. It takes `groupBy`, `unit` (beside a `metric`) and the filter
alone: `range`, `bucket`, `reducers`, `fill`, `rolling`, `maxGap`,
`durationUnit`, a `from` other than `raw`, a `sources` policy other than
`separate`, `groupBy` `code`, `metrics`, `property`, `downsample` and
`filter.properties.code` are each a `422`.

```json
{"filter": {"implements": "substrate.reamde.dev/core/observed"},
 "aggregate": {"latest": true, "groupBy": ["metric", "source", "about"]}}
```

### Several metrics in one read

`metrics` names up to 16 metrics read over one `range`, `bucket`,
`groupBy`, `sources` policy, `fill`, `rolling` and `budget`, so a day's
screen is one request. Sleep, resting heart rate, HRV and steps for
2026-08-12 in Athens, each night on the day it ended:

```http
GET /api/v1/records?aggregate=
  {"metrics": [{"ref": "substrate.reamde.dev/observations/metric/health/sleep_stage", "reducers": ["sum"], "unit": "h"},
               {"ref": "substrate.reamde.dev/observations/metric/health/resting_heart_rate", "from": "summaries", "statistic": "vendor"},
               {"ref": "substrate.reamde.dev/observations/metric/health/hrv_rmssd", "from": "summaries", "statistic": "vendor"},
               {"ref": "substrate.reamde.dev/observations/metric/health/steps", "reducers": ["sum"]}],
   "range": {"gte": "2026-08-12T00:00:00+03:00", "lt": "2026-08-13T00:00:00+03:00"},
   "bucket": {"calendar": "day", "timezone": "Europe/Athens", "place": "end"},
   "groupBy": ["code"],
   "sources": {"policy": "priority"},
   "reducers": ["last"]}

→ {"units": {"substrate.reamde.dev/observations/metric/health/hrv_rmssd": "ms",
             "substrate.reamde.dev/observations/metric/health/resting_heart_rate": "1/min",
             "substrate.reamde.dev/observations/metric/health/sleep_stage": "h",
             "substrate.reamde.dev/observations/metric/health/steps": "steps"},
   "bucket": {"calendar": "day", "timezone": "Europe/Athens", "place": "end"},
   "exact": false,
   "rows": [{"start": "2026-08-12T00:00:00+03:00", "end": "2026-08-13T00:00:00+03:00", "form": "summary",
             "group": {"metric": "substrate.reamde.dev/observations/metric/health/hrv_rmssd"}, "from": "summaries",
             "sources": ["substrate.reamde.dev/observations/source/whoop/e2e"], "coverage": "PT7H52M0.438S",
             "values": [{"reducer": "last", "value": "59.692649", "unit": "ms"}], "count": 1},
            {"start": "2026-08-12T00:00:00+03:00", "end": "2026-08-13T00:00:00+03:00", "form": "summary",
             "group": {"metric": "substrate.reamde.dev/observations/metric/health/resting_heart_rate"}, "from": "summaries",
             "sources": ["substrate.reamde.dev/observations/source/applehealth/iphone/health"], "coverage": "P1D",
             "values": [{"reducer": "last", "value": "54", "unit": "1/min"}], "count": 1},
            {"start": "2026-08-12T00:00:00+03:00", "end": "2026-08-13T00:00:00+03:00", "form": "amount",
             "group": {"code": "deep", "metric": "substrate.reamde.dev/observations/metric/health/sleep_stage"}, "from": "raw",
             "sources": ["substrate.reamde.dev/observations/source/applehealth/iphone/apple-watch"], "coverage": "PT7H45M",
             "values": [{"reducer": "sum", "value": "1.73916666666667", "unit": "h"}], "count": 1},
            {"start": "2026-08-12T00:00:00+03:00", "end": "2026-08-13T00:00:00+03:00", "form": "amount",
             "group": {"metric": "substrate.reamde.dev/observations/metric/health/steps"}, "from": "raw",
             "sources": ["substrate.reamde.dev/observations/source/applehealth/iphone/apple-watch",
                         "substrate.reamde.dev/observations/source/applehealth/iphone/iphone"], "coverage": "PT2H56M",
             "values": [{"reducer": "sum", "value": "7465.4839260528", "unit": "steps"}], "count": 176}],
   "sources": ["substrate.reamde.dev/observations/source/applehealth/iphone/apple-watch",
               "substrate.reamde.dev/observations/source/applehealth/iphone/health",
               "substrate.reamde.dev/observations/source/applehealth/iphone/iphone",
               "substrate.reamde.dev/observations/source/whoop/e2e"],
   "head": {"changelog": 72469, "generation": "pn2vgcqd6wfg"}}
```

The answer above leaves out the sleep stages other than `deep`; each code is
a row of its own. With no `order` and no source record ranking these
metrics, `priority` ranks the sources by path, so the Apple Watch's sleep
wins over WHOOP's night and the watch's step amounts win over the phone's
where they overlap.

- An entry names the metric by its record path in `ref`, the unit its values
  answer in (the metric record's `unit` by default), the unit its durations
  answer in (`durationUnit`), its `reducers` and `from` (the read's by
  default), and `statistic`, the one summary statistic
  its summaries are read at. `statistic` is refused on an entry read from
  `raw`, which reads no summaries. The read's own `unit` is refused beside
  `metrics`, because each metric's values convert within their own unit's
  linear component.
- The filter and every other option are the read's and apply to every
  metric. `filter.properties.statistic` narrows every metric's summaries
  beside an entry's `statistic`; `filter.properties.code` filters every
  metric's values, so a metric whose values carry no code answers no row
  under it; `filter.properties.metric` narrows too, so a metric it leaves
  out answers none.
- Every row names its metric in `group.metric`, whatever `groupBy` says,
  and the rows are ordered by bucket, then metric path, then the other
  groups and the code. Each value carries its unit. The response has no
  `metric` and no `unit`: `units` names each metric's, its values' unit or a
  coded metric's durations unit. `from` is the metrics' `from` where they
  all read from the same points, and absent otherwise.
- Each metric's reducers, unit, forms and statistics are checked on their
  own before any rollup row or point is read for a reduction, and a refusal
  names the entry. Where the option is the entry's, the path names it
  (`aggregate.metrics[1].reducers[0]: durationIn does not apply to an amount`).
  Where the option or budget is the read's, the message opens with the
  entry and its metric (`aggregate.reducers[0]: in aggregate.metrics[1]
  (<metric path>), sum does not apply to a gauge`). Summaries holding two
  statistics are refused at the entry, which names one in its `statistic`.
  A metric named twice is a `422`.
- The budgets hold the metrics together: `maxGroups` counts every metric's
  groups, `maxBuckets` every metric's series times the buckets, and
  `maxSamples` adds up every metric's statements.
- In the recorded-local calendar the rows of one bucket share its `start`
  and `end`: the offsets of the first and last value the read takes in that
  bucket over every metric and group. A client joins the metrics of one day
  on `start` however far the day's points were apart.
- The metrics share one list of buckets, so in the recorded-local calendar
  a day that one metric's values name is a bucket of every metric. With
  `fill`, a metric answers a made row on a day only another metric's values
  named, and `rolling` gives that row its window's values; the metric's own
  read answers no row there. Resting heart rate read beside heart rate from
  2026-09-21 at `+03:00`, while the points are at `+01:00`, answers a
  synthetic 2026-09-20 row from `22:00+01:00` to midnight, because heart
  rate has points there.
- The latest read selects several metrics with `filter.properties.metric`,
  and a downsample reads one metric: `metrics` is refused on both.
- Each metric places its values by its own `bucketPlace` where the request
  names no `place`.

### Reducers, by form

Every reducer is checked against the forms the read takes: each form a
stream's points hold inside the range (or the records-mode windows),
including a gauge whose value from before the range still holds into it.
The form of a stream's newest point decides nothing. A reducer the form does
not take is a `422` naming the form: `sum does not apply to a gauge`.

| Form | Reducers |
| --- | --- |
| gauge | `count`, `avg` (time-weighted), `min`, `max`, `first`, `last`, `stddev`, `{"percentile": q}`, `{"durationIn": [lo, hi]}`, `circularMean` (an angle stream only) |
| coded gauge | `count`, `first`, `last`, `timeInState` |
| amount | `count`, `sum`, `avg`, `min`, `max`, `first`, `last`, `stddev`, `{"percentile": q}` |
| coded amount | `count`, `sum`, `min`, `max`, grouped by `code` |
| counter | `count`, `first`, `last`, `min`, `max`, `increase`, `rate` |
| summary | `count`, `first`, `last`, `avg`, `min` and `max` over the row's summaries, all of one `statistic`; `sum` where that statistic is `sum` or `count`; under `prefer-raw`, only the reducer the statistic matches, `null` otherwise |

- A gauge's `avg` is its time-weighted mean
  ([decision 0158](decisions/0158-a-gauge-carries-a-hold-a-null-ends-it-and-its-mean-is-time-weighted.md)):
  each value weighs the time it holds in the row, until the next point of its
  stream, its own `hold`, or `maxGap`, whichever comes first, a value held in
  from before the row included. A heart rate read every minute in a workout
  and every five otherwise is not pulled toward the workout. A row whose
  values hold for no time (each written with `hold` `PT0S`, a blood
  pressure, a weigh-in) answers the mean of its values, each weighing one.
  Where any value holds time, a value held for none weighs nothing: a row
  with a reading held an hour and a `PT0S` reading answers the first. A discrete
  reading (a weigh-in) that should count once carries a short `hold`, so the
  week's `avg` is the mean of its weigh-ins. On every other form `avg` is the
  mean of the values, each weighing one.
- `durationIn` is the time a value in `[lo, hi)` holds; `lo` and `hi` are in
  the values' unit. `timeInState` is the time each code holds: `{"timeInState":
  ["open"]}` names the codes, and the bare word or `[]` answers one value per
  code the bucket holds, each with its `code`.
- `increase` is a counter's change under its contract (decision 0157), the
  step in from the stream's previous reading included, so consecutive buckets
  add up; `rate` is that over the time its steps span, in the unit over `s`.
  Both are `null` in a bucket whose readings have no reading before them.
  A counter's `min` and `max` are in the read's unit; its steps are taken on
  the stored digits.
- `circularMean` averages angles on the circle and answers in `deg`; it has no
  answer when the angles cancel.
- A `{"timeInState": [...]}` with `groupBy: ["code"]` answers each row's own
  code.
- A row reads the summaries of one `statistic`. A group whose summaries hold
  two (a night's `avg` and `max` from one source) is a `422` naming them:
  pick one with `filter.properties.statistic`, or split them with
  `groupBy: ["statistic"]`, which a bucketed read takes only from summaries.
  On a read from summaries, `avg`, `min` and `max` then reduce that
  statistic's values whatever it is, so the weekly mean of a daily `vendor`
  resting heart rate is the mean of those values (a summary of summaries),
  and `first`, `last` and `count` read that statistic alone. `sum` adds only
  `sum` and `count` summaries; over any other statistic a read from
  summaries is a `422`.
- Under `priority` each bucket takes the summaries of the
  source the policy keeps there, so the one-statistic rule holds per source:
  each source's summaries are of one statistic, and two sources may differ.
  A read of a ring's nightly HRV (`vendor`) and a watch's (`avg`), with
  `filter.properties.statistic` `{"in": ["avg", "vendor"]}` and `priority`
  over `[watch, ring]`, answers each night from the watch and the nights
  the watch missed from the ring; the row's `sources` say which. A row that would
  take two statistics (a week of nights each source filled alone) is a `422`
  naming each source's statistic: read by the bucket each source fills alone,
  or name one statistic. So is a `rolling` window whose values come from
  rows of two statistics (a seven-night baseline over the watch's and the ring's
  nights), at `aggregate.rolling`; on a read from summaries,
  `groupBy: ["statistic"]` rolls each statistic apart. Under `prefer-raw` a
  reducer answers `null` from a summary row of another statistic, so a
  rolling `avg` takes one statistic's values and only a rolling `count` is
  refused.
- Under `prefer-raw` one series holds raw rows and summary rows, so a bucket
  that falls to summaries answers a reducer only from the statistic that is
  the same quantity over raw points: `sum` from `sum`, `avg` from `avg`,
  `min` from `min`, `max` from `max` and `last` from `last`. Over any other
  statistic the reducer answers `null`, `first` is always `null` there, and
  `count` counts the summaries. A series of daily maxima therefore never
  answers a day's average where the raw points ran out, and a source's
  `vendor` daily total refuses none of the days its raw points cover.

A row never mixes forms: a group whose streams hold two forms is a `422`
asking to group them apart.

A logarithmic unit's values do not add: 61 dB and 62 dB are not 123 dB.
Over a unit whose [`scale`](units.md#unit-records) is `level` (`dB`, `pH`) or
`powerlevel` (`dBSPL`, `dBW`, `dBm`), `sum`, `increase` and `rate` are a
`422` naming the reducer and the unit, on every form, a summary of any
statistic included, and so is a rolling `sum`. Over a `powerlevel` unit,
`avg`, `stddev` and a rolling `avg` or `stddev` are a `422` too: their mean
is the level of the mean power (60 and 80 dBSPL, an hour each, hold 77.0
dBSPL), not the mean of the decibels. A `level` (a hearing threshold, a pH)
averages arithmetically; the mean of pH values is the pH of the geometric
mean activity. `count`, `min`, `max`, `first`, `last`, `percentile` and
`durationIn` read any level as it is.

### Units

Each value carries its own `unit`. The values' unit is the request's `unit`,
else the metric record's `unit`, else the first stream's. A request `unit`
that does not convert to the metric's `unit` through linear conversions is a
`422` naming the units it may name instead; a unit of duration there names
`durationUnit`, the unit `durationIn` and `timeInState` answer their times
in (`ms`, `s`, `min`, `h`, `d` or `wk`; `s` otherwise). `count` has no unit,
`stddev` is a difference (a temperature's has no offset), and `circularMean`
answers in the read's unit, which needs a [`turn`](units.md#unit-records).
Every stored value and rollup row converts from its own unit at read,
through the repository's [conversions](units.md), so a corrected conversion
corrects every answer with no re-derivation. The conversion is exact where
the factor has a finite decimal expansion, and a converted value or factor
past the range of a float64 is a `422`. A value the read takes whose unit
does not convert is a `422` naming its unit and, where the read knows it,
its source: a point in the range that the code filter and the source policy
keep, a rollup row, or a gauge's value held into the range. A value the read
drops refuses nothing: one outside the range, one whose `hold` or `maxGap`
ends before the range, a code the filter leaves out, or a source the policy
sets aside. One entry in a unit that does not convert therefore refuses only
the reads that take it.

### Sources and `from`

- `separate` keeps every source apart: one row per source per bucket, each
  naming its source in `sources`. It splits by source alone: one source's
  channels and `about` values share its row, so WHOOP's cycle heart rate
  and a workout's reduce together. `groupBy: ["channel"]` (or
  `["about"]`) splits them, the group with no key being the streams without
  one, and the filter's `exists` picks one side.
- `priority` resolves an ordered list (`order` names sources as the filter
  does: a record path, or a bare id completed exactly, so an entry no stream
  holds ranks nothing) per stored interval before any bucket is cut: the first
  source holds where it has a value, the next fills what it does not cover,
  and a lower source's point inside a higher source's hold, or at the instant
  of a higher source's point (a `PT0S` reading, such as a blood pressure two
  apps deliver), is dropped. An amount
  or a summary of a lower source is dropped whole where it overlaps a higher
  source's, wherever the higher one lies: the read also weighs the
  higher-ranked amounts and summaries around its windows, which drop and are
  never placed. It reaches as far as a chain of overlapping values can, one
  link per stream of the group (sources tied in rank are ordered by stream,
  so each is a link of its own), each link as long as the longest span among the values
  that end after where the link before it can start. A total therefore
  depends neither on the bucket width nor on where the range or a
  records-mode window starts. Finding that reach visits every value with a
  span the selected streams hold from before the first window's start to
  their newest, and counts each against `maxSamples`. Two counters are
  refused under `priority`. Over summaries (`"from": "summaries"`) the
  highest-ranked source's summary of a night or a day drops the others'.
  Before any of this, sources that a `sourcelink` record names as one
  device answer each metric and `about` from the highest-ranked of them
  holding a value in the range and `from`, and the others' streams leave the
  read; each link reference read counts against `maxSamples`
  ([one device by several routes](observations.md#one-device-by-several-routes)).

Where `priority` names no `order`, the read ranks the
selected sources by each source record's `priorities` for the metric's id
([observations](observations.md#the-base-kinds)), 1 first; a source the record does
not rank, or with no record, goes after the ranked ones, and the stream order
(by kind, then source path) breaks ties. An `order` in the request wins
whole, the sources it does not name after those it does. Either way a stream
that names no source (a value typed in by hand) ranks after every named
source, so a scale's weight wins over a typed one in a bucket both hold.

`from: "prefer-raw"` reads raw points where the bucket holds at least one and
they cover at least 0.9 of the row (held time for a gauge, the union
of spans for an amount, over the row's own `start` to `end`), and the
summaries otherwise. A bucket with no summary is served from its raw points
whatever they cover, and one with no raw point from its summaries. A gauge's value held in from an earlier bucket, under its
`hold` and `maxGap`, adds held time but is no reading of the bucket: a day
with no reading of its own is served by its summary. A bucket never mixes the
two, and each row's `from` says which served it; the row's `form` is `summary`
where summaries did.

### The response

| Key | Means |
| --- | --- |
| `metric`, `property` | what was read; neither on a several-metric read |
| `unit` | the values' unit (a coded read's durations unit); absent on a several-metric read |
| `units` | on a several-metric read, each metric's unit by its record path |
| `bucket` | the bucket as the read applied it, defaults filled in; a downsample's computed columns |
| `from` | the request's `from`; on a several-metric read, the metrics' `from` where they all read from the same points |
| `exact` | `false` when any value came from a float64 reduction (`sum`, `avg`, `stddev`, `rate`, `percentile`, `circularMean`, a rolling value) or a conversion rounded to 20 significant digits. `min` and `max` compare the stored digits exactly and answer the winner's, so they are exact unless their conversion rounds. It is about the digits alone: a read over an index being re-derived is refused ([readiness](#readiness)) |
| `rows` | one per bucket and group, ordered by bucket, then group, then code |
| `sources` | every source that fed a row, by record path; a stream that names no source adds none |
| `head` | `{changelog, generation}`: the changelog position and history generation the read was served at, as a list page's `head` and `generation` |

| Row key | Means |
| --- | --- |
| `start`, `end` | the bucket, each with its own offset |
| `form` | the form of the points that fed the row; absent on a property read |
| `group` | present with `groupBy`: a record path for `source`, `about` and `metric`, the code for `code`, the summaries' statistic for `statistic`; a money property's `currency` |
| `record` | `{ref, version}`, the records mode's matched record |
| `from` | `raw` or `summaries` |
| `sources` | the sources that fed the row, by record path; a stream that names no source adds none |
| `coverage` | an ISO 8601 duration: held time for a gauge, the union of spans for an amount or a summary, the time a counter's steps span |
| `values` | one per reducer in request order (`timeInState` without states, one per code), then the rolling values |
| `count` | the points that fed the row; on the latest read the group's point count |
| `first` | on the latest read, the instant of the group's earliest available point (a null value is no point), at its record's offset |
| `bounded` | the values among `count` written with a comparator (a lab's `<0.01`), whose true number is unknown; absent when none ([censored values](#censored-values)) |
| `offsetless` | in the recorded-local calendar, the points among `count` written without a UTC offset, placed by `bucket.fallbackTimezone`; absent when none |
| `prorated` | in the records mode, the amounts among `count` the window cut, each counted by the part of its span inside; absent when none |
| `synthetic` | a row `fill` made; absent otherwise |
| `nonAdditive` | the records mode: windows may overlap |

A value is `{reducer, value, comparator?, unit?, code?, at?, rolling?, of?,
n?}`. `value` is a decimal string, or `null` where the reducer has no answer
(an average of no points, or of a censored value). `comparator` (`<`, `<=`,
`>=`, `>`) says the true number lies beyond `value`. The read never rounds for display: an average or a conversion
carries up to 20 significant digits (`72.272608695652173913`), and a client
shows it at the metric record's `displayPrecision` decimal places. A coded
`first` or `last` answers its `code` with `value` `null`.
On a downsample, `at` is the instant a column's `first`, `last`, `min` or
`max` was taken at, in the row's offset; a `min` or `max` served from rollup
rows may leave it out ([downsample](#fill-rolling-and-downsample)). A
rolling value names the reducer it rolls over in `of`, the window in
`rolling`, and in `n` the buckets of the window that held a value.

### Where a bucket is served from

The index keeps rollup rows per stream in the tiers its metric names
(`5m`, `15m`, `1h`, `1d`; by default `15m`, `1h` and `1d`), each bucket
aligned to its group's own UTC offset
([observations](observations.md#rollup-tiers)), and a group's buckets are
served from them where every reducer merges exactly from rows: `count`,
`sum`, `avg`, `min`, `max`, `first`, `last`, `stddev`, `increase`, `rate`,
`circularMean` and `timeInState`. For each stream the read takes the
coarsest tier whose buckets fit its own (a Berlin day is one `1d` row where
the stream kept one offset that day), finer tiers where they do not, and
raw points where no tier fits. A gauge's rows serve only while every row's
largest gap is within `maxGap` (or there is none), else the next finer
tier's, and its `avg` and `timeInState` come from the rows' held time. Each
row is converted from its own unit before it merges. A gauge's held time is
walked across the rows, the value current at each window's start read with
one lookup per stream and window. The part of an amount's or a counter's
bucket no row covers (a range starting at 10:07, a records window) is read
from raw points and merged in, and in the records mode an amount is read
from raw points alone, because a window takes the part of an amount that
started in a row before it. Raw points are derived from the records whose
segments meet the windows: those that start no earlier than the stream's
longest record before a window. Each point a read derives counts against
`maxSamples`, where a rollup row counts once, so a records-mode read of a
dense amount over many long windows costs more than an `every` or
`calendar` read of the same span. An amount's coverage is the union of its
spans on both paths: the rows' covered times add where their spans cannot
overlap, and where they may (two overlapping traces) the union is taken from
the raw spans.

Everything else reads raw points: `percentile` and `durationIn`, an amount
in the records mode, a `maxGap` tighter than the finest rows' gaps,
`priority` over two or more streams, a gauge's bucket no tier fits whole, a
row holding a censored value (it keeps how many, not which), a
recorded-local read no tier covers whole or of a stream with a value never
given an offset (placed by `fallbackTimezone`), and every summary. Raw
points and rollups answer the same, to float rounding: `internal/observed`
holds both.

### `fill`, `rolling` and `downsample`

`"fill": "zero"` makes each group's buckets dense with rows of `"0"`; a
`timeInState` keeps its state, and a coded `first` or `last` answers
nothing. Each made row is `synthetic`.

`fill` makes rows only where a series has none. A gauge's bucket holding a
value carried in from before but no point of its own is a real row with
`count` 0: `avg`, `durationIn` and `timeInState` answer the held value
there, and the reducers over points (`first`, `last`, `min`, `max`,
`stddev`, `percentile`) answer `null`.
A series with no row in the range has no shape to fill from and gets none:
a range where a source has no point and holds no value answers no row for
it under any `fill`.

`rolling` then adds, to every row, each rolling reducer over each of its
values across a window of `buckets` buckets: that bucket and the
`buckets - 1` before it, or with `"through": "previous"` the `buckets` before
it, so a baseline leaves the day itself out. Filled rows are in the window,
and a bucket with no row or a `null` value is skipped. Each rolling value
carries `n`, the buckets in its window that held a value, so a window over a
gap says so. A window reaches before the range: the read reduces the buckets
it needs there (with `fill` applied) and answers none of them; `maxBuckets`
leaves those buckets out, and the series times every bucket the read
reduces, the lookback's included, is held to the 10,000 cap (a `422` at
`aggregate.rolling.buckets`). A bucket's rolling value does not depend on
where the range starts, and the rows a rolling read answers are the rows the
same read answers without it. In the recorded-local calendar a value before the range
counts only in the days before the range's first. A day before the range's
first that the range also reaches (a value at an offset west of the range's)
answers its values in the range alone, and is one place in every window,
holding the whole day: its values from both sides of the range's start. That
day's own window reaches back no further than the read's lookback, and its
`n` says so. `stddev` is the population deviation of the window's values.
A window holding a censored value (a `min` of `<0.01`) answers a rolling
`sum`, `avg` and `stddev` of `null`, and a rolling `min` and `max` with a
comparator where the bounds decide them, as a row's own do
([censored values](#censored-values)).
`rolling` is refused in the records mode and without a `bucket`.

`downsample={"points": 800}` beside an `aggregate` naming a
`metric` and a `range` cuts the range into at most `points` columns, each
answering `first`, `last`, `min` and `max`: the four values a chart needs per
pixel column. Each of the four carries `at`, the instant its point was taken
at, so a chart draws them in time order where they lie in the column; of
equal extremes, the earliest. A column is widened to whole quarter hours
where the range allows, so its rows are whole rollup rows; the response's
`bucket` names the width. A rollup row keeps its extremes and not their
instants, so a column served from rows finds each extreme's point in the
row's bucket, deriving the records there, its points counted against
`maxSamples`. Where those points would pass what the read has left
of `maxSamples`, the read skips that statement: it answers the same values,
and the `min` and `max` served from rows carry no `at`. A dense stream hits
this first: at one point a second a row holds 900 points, so 800 columns
need about 1.4 million. It is refused beside `reducers`, `rolling`, `fill`
and `bucket`.

### The property read

`{"property": {"name": "amount", "anchor": "paidAt"}}` reduces a declared
`int`, `float`, `decimal`, `quantity`, `money` or `duration` property of the
filtered kinds with `count`, `sum`, `avg`, `min`, `max` and `stddev`, in
exact arithmetic: money grouped by currency (each row's `group.currency`,
the values' `unit` the currency), a quantity converted into `unit` or the
first value's unit, a duration into `unit`, a duration unit, or `s`. A
quantity's comparator is not read: a property read reduces the stored
number.
`stddev` is the population deviation: the variance is exact and its square
root has 20 significant digits, so the read is `exact` only where the root
is. The anchor is `at`, `endsAt`, `dueAt`, `createdAt`, `updatedAt`, a
declared `datetime`, or a declared `date`, which places its record at the
start of its day in the calendar's `timezone` (UTC in the `every` mode and
with no bucket); any other column or property is a `422` naming it. The
records mode is refused. Spending per month, from an `expense` kind a
repository declares itself with a `money` property `amount` and a
`datetime` property `paidAt` (no sample ships one):

```json
{"filter": {"kinds": ["~/finance/expense"]},
 "aggregate": {"property": {"name": "amount", "anchor": "paidAt"},
               "range": {"gte": "2026-01-01T00:00:00Z", "lt": "2027-01-01T00:00:00Z"},
               "bucket": {"calendar": "month", "timezone": "Europe/Athens"},
               "reducers": ["sum", "count"]}}
```

**The recorded-local calendar.** A record's UTC offset is a property its
kind declares (`health/sleep` and `health/workout` declare `utcOffsetStart`
and `utcOffsetEnd`, minutes east of UTC), so `property.utcOffset` names the
declared `int` property that holds the anchor's offset, and each record
lands on the date its own offset names, as a metric read's point does: a
night that ends at 01:30Z in Los Angeles is on its wake day there. A record
that holds no offset is a `422` naming it, decided before any value is
reduced, unless `bucket.fallbackTimezone` places it by that zone's clock at
its anchor and the row counts it in `offsetless`. Under `property.sources`
only a record the policy keeps is placed, so a dropped record's missing
offset refuses nothing. A row's `start` and `end` are
written at the offsets of its first and last records and clipped to the
range. `utcOffset` is refused outside the recorded-local calendar, and a
`date` anchor, which names its day already, inside it.

**Groups.** `aggregate.groupBy` is refused on a property read. `property.groupBy` names the records'
own declared string, enum or reference properties (`sport`, `source`), and
the read makes a row per bucket and combination of their values, each row
naming them in `group.properties`, a reference as its record path. A record
without one of them is grouped with the others that lack it, and that key
is absent from its row's `properties`. `maxGroups` counts the combinations,
with the currencies, before a value is read.

**Sources.** `property.sources` is the [records' source
policy](#the-four-time-modes), applied to the records the read reduces
before any value is: a weekly running distance over workouts four devices
each recorded counts each run once. It weighs the records that hold the
property, so a higher-ranked source's workout without a `distance` drops no
other source's. The request's `sources` is the points' policy and is refused
on a property read.

Average sleep per wake day, by week, each night on the local day it ended
and one device's night where several recorded it:

```json
{"filter": {"kinds": ["substrate.reamde.dev/health/sleep"], "properties": {"isNap": {"eq": false}}},
 "aggregate": {"property": {"name": "timeAsleep", "anchor": "endsAt", "utcOffset": "utcOffsetEnd",
                            "sources": {"policy": "priority", "property": "source",
                                        "order": ["whoop/e2e", "applehealth/iphone/apple-watch"]}},
               "range": {"gte": "2026-09-06T00:00:00+03:00", "lt": "2026-10-04T00:00:00+03:00"},
               "bucket": {"calendar": "week", "weekStart": "sunday"},
               "reducers": ["avg", "stddev", "count"],
               "unit": "h"}}
```

### Budgets

Every budget is checked before the work it bounds, and a request over one is
a `422` naming the limit; a result is never cut short. The range's buckets
and the records mode's records are counted as they are enumerated, the
records against `maxSamples`. The
groups, the code series and series times buckets are checked after the
statement that finds the range's forms and codes, before any point is read
for a reduction. Each statement that reads raw points or rollup rows counts
them first and adds them to the read's `maxSamples` total: in the records
mode, the values with a span visited to find how far amounts reach into the
windows, and under `priority`, those visited to find how far a higher
source's amounts and summaries reach (each counted as it is read, and the
statement stops one past the budget); finding the forms
(the points of the records that cross a window's start or end), the rollup rows (one
statement for every group they serve; a group sent to raw points after all
gives its rows back), the reduction's raw points, and the raw spans an
amount's coverage is joined from where two rollup rows may overlap, which is
counted once the rows are merged. Every copy of a point or a held interval in
a further records-mode window counts as it is made, and a `rolling` read
counts the values its windows read (rows times values times rolling
reducers times `buckets`) before it rolls. A rollup row counts as one: a
year of daily means is about 365 rows a stream from the `1d` tier, and about
35,000 from the `15m` tier alone. The one point per stream and window a gauge's value is carried in from
counts against no budget. A recorded-local read can meet days its range's
offsets do not name (a point at another offset); those buckets are counted
after the points are evaluated, before a row is made. A metric read also
counts the groups and codes that hold a row against `maxGroups` once the
rows are assembled, before it answers.

| Budget | Bounds | Default | Cap |
| --- | --- | --- | --- |
| `maxBuckets` | series times the buckets the read answers, a series being a group, or with `groupBy` on `code` a group's code (columns on a downsample, the records' windows the source policy keeps in the records mode), over every metric of a several-metric read; a rolling window's buckets before the range are not counted; a `fill` is checked again before it makes a row, and no read answers more rows | 1,440 | 10,000 |
| `maxSamples` | the work a read holds in memory: the raw points it derives and the rollup rows it takes, each counted before they are read and added up (a record's points count whole for every window it meets, and so do those of the record it derives to find the value current at a window's start); the records the records mode matches and its source policy weighs; every further window copy of a point; the values a `rolling` window reads; the records a property read takes, and those outside the range its source policy weighs | 1,000,000 | 2,000,000 |
| `maxGroups` | the groups a `groupBy` or the `separate` policy makes, every metric's together on a several-metric read; a `groupBy` on `code` counts the codes the selected streams' points hold in the range, before a point is read for a reduction; a property read counts its kinds, currencies and `property.groupBy` values before it reads a value | 200 | 2,000 |
The `maxSamples` cap is what one server holds for one read: a raw point is
about 1.3 KB at the reduction's peak (its row, its cell's copy, the
reducers' copy and a gauge's held span, measured on a heart-rate stream), so
a read at the cap holds about 2.6 GB. A client merging several metrics into
one read asks one read's budget, never the sum of theirs.

The whole read runs under one deadline, 30 seconds inside any earlier one the
caller set: its wait for a slot, its statements (each under a statement
timeout of what is left) and the work after them. A read its own deadline
ends is a `422` at `aggregate` naming the limit; one the caller's ends is the
caller's cancellation. The work after the statements checks the read's
context and stops at the first check after it ends: every thousand points,
spans, extents, rows, slots, cover intervals or filled buckets it
copies, walks, selects or reduces, inside each reducer, an amount's coverage
and the `priority` resolution too; between a sort's runs of a thousand
elements and every thousand indexes it writes, merges or moves; and before
each row a rolling window is computed for. The points of a bucket end that
cuts a rollup row are merged as one row, the one step that can take more
than constant work before the next check.

A server runs two aggregate reads at once, every door's together (REST,
functions, agents). A read that waits 10 seconds for a slot is a `503
unavailable` with `Retry-After`.

### Readiness

A metric, downsample or latest read over a kind whose observed index the
background pass still owes is a `503 unavailable` with `Retry-After`: the
pass is queued, part done, or was interrupted by a shutdown and resumes at
the next open, or the repository's index was derived under older rules than
the server's and no open has asked for the re-derivation yet (a read-only
process). Until the pass reaches a record, the index holds the points the
record's previous declaration or rules derived, so an answer would not be
the records'. The check runs in the read's own snapshot, before anything is
read, and covers the kinds the filter admits (every observed kind where it
names none); a re-derivation owed for another kind refuses nothing. A
re-derivation a metric's `rollups` change queued covers that metric alone:
a read naming another metric of the same kind answers, and a read naming
that metric, or a latest read naming no metric, is refused. A
property read reads records and is never refused for it. The refusal's
error carries `"reason": "observed_rederiving"` beside `"code":
"unavailable"`, so a client tells it from every other `503`
([errors](#errors)).
[Observations](observations.md#the-observed-index) says when a
re-derivation is owed.

### Censored values

A value written with a comparator (a lab's `<0.01`, a sensor's `>250`) is
censored: its true number is unknown, only the side of the bound it lies on.
Each one keeps its comparator on the index point, and the read answers:

- `count` counts it, and the row's `bounded` says how many it held;
- `first`, `last` and the latest read answer it with its `comparator`;
- `min` and `max` answer with a comparator where the bounds decide it
  (`<0.01` beside 0.5 and 2: the minimum is `<0.01`, the maximum 2), and
  `null` where they do not (5 beside `>3`: the minimum lies in (3, 5]);
- every other reducer (`sum`, `avg`, `stddev`, `percentile`, `durationIn`,
  `circularMean`, `increase`, `rate`) answers `null` for that row;
- a gauge's censored value that holds into a row from before it is no member
  of the row, so `count`, `min` and `max` do not read it, but it holds time
  there: that row's time-weighted `avg` and its `durationIn` answer `null`.

A rollup row keeps how many censored values it holds and not which, so a
group whose rows hold one, or into whose window a censored value holds, is
read from raw points. A property read reduces
the stored number and does not read the comparator.

### Removed keys

These keys were part of the read before v1. Each is a `400` naming it and
what replaced it, and each value below is a `422`:

| Removed | Instead |
| --- | --- |
| `minCoverage` | `prefer-raw` takes raw points where they cover 0.9 of a bucket |
| `bucket.offset` | a calendar bucket starts where the calendar does |
| `bucket.records.around` | a window is its record's `[at, endsAt)` |
| `bucket.records.maxRecords` | `budget.maxSamples` counts the records |
| `downsample.method` | every downsample is M4 |
| reducer `twa` | `avg` on a gauge is time-weighted |
| `sources.policy` `summaries` | `"from": "summaries"` under `priority` |
| `groupBy` `kind` | narrow `filter.kinds`; a property read groups by `property.groupBy` |
| `fill` `null` and `locf` | leave `fill` out, or `zero` |
| `calendar` `minute` and `year` | `every` `PT1M`; `month` |
| `unit` naming a duration unit beside `durationIn` or `timeInState` | `durationUnit` |
| the latest read by `reducers: ["last"]` and no range | `"latest": true` |
| `unavailable` on a row | a read over an index being re-derived is a `503` |

### The refusals

- `400`: a misspelled or removed key in `aggregate` or `downsample`; a
  parameter of another mode; `downsample` without `aggregate`; a filter arm a
  metric read cannot test.
- `404`: a kind in `filter.kinds` the repository never declared.
- `422`: two selectors, or a bucketed metric read with neither; a `metric.ref`
  that names no metric; no range or no reducers; a removed value
  ([removed keys](#removed-keys)); a `durationUnit` that is not a unit of
  duration, or beside neither `durationIn` nor `timeInState`; a read past its
  deadline; `metrics` empty, over 16, naming
  a metric twice, beside the read's `unit`, on the latest read or beside
  `downsample`; an entry's `statistic` where the entry reads `raw`; an
  unknown reducer or a bad
  argument; a reducer the form does not take (naming the form); `circularMean`
  in a unit with no turn; a reducer that adds or averages a level's values
  (naming the unit); a `unit` that does not convert to the metric's (naming
  the units that do); a value the
  read takes whose unit does not convert; a group of two forms; a
  recorded-local read of a stream holding a value written without a UTC offset
  and no `bucket.fallbackTimezone`, or a `fallbackTimezone` outside the
  recorded-local calendar; a `place` `end` the request names over a gauge or
  a counter, in the records mode or on a property read; a group whose
  summaries hold two statistics (under `priority`, a source whose summaries
  hold two, or a row that would take two), or `sum` over a statistic other
  than `sum` and `count` on a read from summaries; `groupBy` `statistic` on
  a bucketed read that is not from summaries; `priority` over two counters; a budget below zero or over its
  cap, or a read over a budget (naming the limit); `rolling` without a
  `bucket`; `downsample` beside `reducers`, `rolling`, `fill` or `bucket`;
  on the latest read, `range`, `bucket`, `reducers`, `fill`, `rolling`,
  `maxGap`, `durationUnit`, a `from` other than `raw`, a `sources` policy
  other than `separate`, `groupBy` `code`, `unit` without `metric`, or
  `filter.properties.code`; `aggregate.groupBy` on a property read; a records source policy that is not `separate` or
  `priority`, a `priority` without `property` or `order`, or a `property`
  or `match` entry the selected kinds do not all declare as a single
  string, enum or reference; a `utcOffsets` property the selected kinds do
  not all declare as an `int`; `sources` on a property read; on a property
  read, a `utcOffset` outside the recorded-local calendar, the
  recorded-local calendar without one, a record holding no offset there
  without `bucket.fallbackTimezone`, or a `property.groupBy` property that is
  not a declared single string, enum or reference.

## Units and conversions

`GET /api/v1/units` answers the repository's [unit and conversion
records](units.md) as one graph. The route takes no parameter:

- `units`: every unit record, with `id`, `name`, `symbol`, `code`,
  `aliases`, `scale` and `turn` as the record holds them, and `root`,
  `factor` and `offset`, the unit's exact map to the root of its linear
  component (`root = value x factor + offset`). Two units with one `root`
  convert exactly.
- `conversions`: every conversion record, with `id`, `from`, `to` (unit ids)
  and either `factor` and `offset` or `expr` and `inverse`.
- `revision`: the graph revision, which every write of a unit or conversion
  record moves. A client caches the answer by it.
- `unseeded`: the shipped records the last open's seed skipped, each with
  `kind`, `id` and `reason` ([seeding](units.md#seeding)).

`GET /api/v1/units/convert` converts one value through the same graph, as
`host.units.convert` does in a function. `value` is exact digits, at most
1000 of them; `from` and `to` are any spelling of a unit (an id, a code or
an alias), percent-encoded in the query; and `delta=true` converts a
difference, dropping every offset:

```http
GET /api/v1/units/convert?value=72.4&from=kg&to=lb
```

```json
{"value": "159.61467782185136844", "unit": "lb", "exact": false}
```

`unit` is the target unit's id. `value` is every digit where the result has
a finite decimal expansion, else 20 significant digits with `exact: false`.
Either way it holds at most 1000 digits, so a write takes it back: a longer
answer is rounded to the fraction digits its integer part leaves, with
`exact: false`, and one whose integer part or first significant digit lies
past 1000 digits is a `422`. A route across an [expression
conversion](units.md#conversion-records) answers a float's shortest digits,
never exact; a difference never crosses one. A missing parameter or an
unknown one is `400 bad_request`; a value, a spelling no unit answers, or
two units no route joins (`kg` to `J`) is `422 validation` naming why. Both
routes read the repository's graph at one revision.

## Retention

`GET /api/v1/retention` answers how long each kind's history is kept past
each record's latest state ([retention](vocabulary.md#the-reserved-keys)),
one item per kind the repository declares, in reference order:

```json
{"items": [
  {"kind": "providers.substrate.reamde.dev/google/calendarsync", "declared": "P7D", "effective": "P7D"},
  {"kind": "providers.substrate.reamde.dev/google/message", "effective": "all"},
  {"kind": "substrate.reamde.dev/core/triggerrun", "declared": "P7D", "override": "P30D",
   "overrideId": "keep-runs", "effective": "P30D"}
]}
```

Each value is `all`, `none` or an ISO 8601 duration. `declared` is what the
kind's declaration states, its own `retention` else its package header's,
and is absent where neither states one, which reads as `all`. `override`
and `overrideId` are the repository's `substrate.reamde.dev/core/retention`
record for the kind, absent where none stands, and `effective` is the one
that applies. An override is written and deleted through the record routes
like any other record: `appliesTo` names the kind's declaration
(`{"ref": "substrate.reamde.dev/core/kind/<kind>"}`), `retention` holds the
value, a malformed value answers `422 validation` with the reason, and a
second record for a kind that has one answers `409 conflict` naming it. A
scoped app's token is refused with `403 forbidden`; an app the owner
approved for `full` access holds a token without scopes, like a sign-in's
([0204](decisions/0204-an-app-may-ask-for-full-access-and-its-owner-approves-it-whole.md)),
and reads the list. The `retention` feature in
discovery is `experimental`. The
[compaction pass](operations.md#the-compaction-pass) compacts what is past
each kind's `effective` retention.

## Operator defaults

`GET /api/v1/operator/defaults` answers each slot the repository spends a
key through that the operator, whoever runs the deployment, could fill
([decision 0235](decisions/0235-an-empty-key-on-an-operator-listed-provider-row-runs-on-the-operators-transport-under-a-daily-allowance.md)):
one item per `llm/provider` row, one `embeddings` item, one `oauth/<package>`
item per provider the operator's file lists under `oauthClients`, and one
`function/<package>` item per package it lists under `functionSecrets`. Each
item has its `slot` (`llm`, `embeddings`, `oauth` or `function`), its `source`
(`operator`, `own` or `none`), `operatorOffers`, its `readiness` and, where it
is not `ready`, a `message`. `operatorOffers` is true when the operator's file serves the slot
to this repository, whatever the source, the readiness or the allowance:
removing your own key would fall back to the operator's. A row, or the
`embeddings` item, whose key the vendor refused reads `failing` with the
vendor and the status, "OpenAI refused the key (401)", until a call the
vendor accepts or a new key is written; the operator's key is one fact for
every repository it serves, and a key of your own is your repository's
alone. A refusal is a `401`, or a `403` whose error names the key
(`authentication_error`, `invalid_api_key`); a `403` about one request (a
region, a model, a missing permission, moderation) fails that request and
leaves the key `ready`. Otherwise a row whose agent has an open alert reads
`failing` with the alert's error. An agent call that meets a refused key
answers `503 unavailable` with the reason `key_refused` and a one-minute
`Retry-After`, and a chat turn ends with an `error` event, both in words
like "OpenAI refused this key (401). Add a working key on the OpenAI card
under Providers.", never the vendor's own response. The `embeddings`
item's `target` is the row whose card shows the search line: the row that
declares `embedModel`, else the row the operator's embeddings entry is
nested under, absent when that row does not exist. An `oauth` item's
`target` is the package and its `notice` is the operator's own words about
the client; its source is `operator` where the provider's client input
resolves to no record, `own` where a record of the person's resolves, its
`operatorOffers` is false where the operator's client cannot serve the
installed package (a copy the repository owns, or an installed version whose
account kinds do not record the client), and its
readiness is `needs-connect` until an account holds a grant,
`reconnect-needed` when an account's grant came from another client than the
one resolving now or its last refresh failed, `not-set-up` while the package
is not installed, and `install-failed`, with the error, when the operator's
install of it failed ([the operator's OAuth
client](bundles.md#the-operators-oauth-client)). A `function` item's
`target` is the package; its source is `own` while the package's `apiKey`
secret holds a value, `operator` while it is empty and the package is
installed as the published provider, and `none`, `not-set-up`, while the
package is not installed, or `install-failed`, with the error, when the
operator's install of it failed. Where the deployment
loaded an [operator defaults](operations.md#operator-defaults) file,
`operator` carries the site's name from `site.yaml` and today's `allowance`:
`centsPerDay` and `usedCents` in US cents (open reservations count at their ceiling),
`resetsAt` (the next 00:00 UTC) and `bySlot`. A scoped app token is refused
with `403`; a full-access one reads it as the owner does. The shape is
`OperatorDefaults` in `internal/substrate/operatordefaults.go`.

### Operator limit errors

An operator-paid call that cannot reserve its estimated usage answers
HTTP 403 with `error.code = "guard"` and `error.reason = "quota"`.
The `errors` feature at revision 9 adds two optional fields. Read
`error.limitKind` to decide what to show. A daily refusal includes
`error.retryAt`, the next midnight UTC in RFC 3339 format. An estimate
may exceed the remaining allowance before it reaches zero. Some
reservations settle for less, so a later call can fit sooner.

| `limitKind` | What happened | What to offer |
| --- | --- | --- |
| `repository_spend` | The call would exceed this repository's daily allowance. | Show the reset time or use a personal key. |
| `shared_spend` | The site's daily spending limit would be exceeded. | Show the reset time or use a personal key. |
| `shared_requests` | Today's shared request count is full. | Show the reset time or use a personal key. |
| `shared_tokens` | The estimated token count would exceed the shared daily limit. | Show the reset time or use a personal key. |
| `concurrent` | All available calls are busy. | Try again shortly. |
| `paused` | The operator has paused coverage for this call. | Use a personal key where available. |

The last two have no scheduled reset. A reset makes the daily allowance
available again. A request larger than the entire allowance may still
need a smaller input or a lower output ceiling. Shared totals and limits
stay private. For an absent or unfamiliar kind, show a general allowance
message without inferring a reset time.

The same fields appear on a failed chat turn with `cause = "allowance_spent"`
(`agents` revision 14), on a held trigger beside `held` (`triggers`
revision 3), and on the fatal voice error frame at session start
(`voice` revision 3). The voice frame carries `code`, `reason` and
`message` at its top level. A model context overflow still uses
`context_too_long`.

Speech to text the operator pays for, a recording transcribed whole or a
live session the app streams to the vendor itself, is charged to the same
allowance under the slot `speech` ([speech to text](speech.md)).

### Spend limit errors

A run refused at the person's own
[daily spend cap](agents.md#the-daily-spend-cap) answers HTTP 403 with
`error.code = "guard"` and `error.reason = "spend_cap"`. Since revision 10 of
the `errors` feature it carries the same two fields as an
[operator limit](#operator-limit-errors):

| `limitKind` | What happened | What to offer |
| --- | --- | --- |
| `agent_cap` | The agent's runs have spent its daily cap. | Show when a run may start, or change the agent's cap. |
| `repository_cap` | The runs of all agents have spent the repository's daily cap. | Show when a run may start, or change the cap in Settings. |
| `cap_unreadable` | The repository's daily cap is not a whole number of cents, so it holds every agent. | Correct the cap in Settings. |

`error.retryAt` is the time at which enough spend has left the last 24 hours
for a run to start, if nothing else is spent until then. It is absent where
no time helps: at a cap of 0, and at one that cannot be read. A raised cap
lets a run start at once. The
fatal voice error frame at session start carries both fields as well.

A thread whose next run waits at one of these limits, or at an operator
limit, holds them in
[`paused`](agents.md#a-chat-that-waits-at-a-spend-limit).

## Live conversation events

Open the agent's voice WebSocket using a bearer token or a single-use
ticket from `POST /api/v1/voice/tickets`. Send a JSON `session.start`
frame with a `threadId` to continue a chat. Wait for `session.ready` and
use its `threadId`, `codec`, `sampleRateIn` and `sampleRateOut`. Typed
input goes over the same connection as `{"type":"text","text":"…"}`, and
is answered aloud whether or not the client is sending audio.
The server sends `transcript.user` and `transcript.assistant` with `text`
and `final`. Replace partial words in place. Reconcile a final with the
thread by its `messageId` when present. The thread keeps the history. Where the
provider marks the end of each spoken turn, as Soniox does, words spoken or
typed during a reply are final, and stored, after what was heard of that reply.
They come before it when the reply goes on to call a tool, or when they answer
a request. OpenAI marks no such end, and Gemini not always, so there a turn that
interrupts a reply can be split around it.
A nonfatal `error` can report a missing transcript or a failed save.

A binary frame carries one codec byte (1 for PCM16, 2 for ADPCM), a
four-byte big-endian audio epoch and the payload. Epochs begin at 1.
`turn.complete` ends generation. Keep listening and allow interruption
until playback drains. On a button press, gesture or local interruption,
stop the player immediately, send `{"type":"barge_in","epoch":1,"playedMs":420}`
with the epoch being stopped and the duration actually heard, then
discard audio from that epoch. Apply the new epoch in `turn.interrupted`.
Revision 2 ignores a delayed stop for an old epoch. A stop without an
epoch still applies to the current reply. Stopping audio does not cancel
a tool or reverse an action.

`GET /api/v1/voice` lists each live provider with its `wire`, its
`models` and, where the wire publishes them, its `voices`, default first.
A row named `openai` speaks `openailive`, OpenAI's GPT-Live sessions
(`gpt-live-1.2` by default, voice `marin`). That model calls no tools: in
dual-brain mode it delegates, the engine hands what the owner said since
the last delegation to the full agent, and the agent's answer is spoken
back. It has no `end_session`, so a session ends from the client or at
its idle timeout. It reports no turn boundaries, so a reply's turn ends
after a short pause in its speech, and the session is priced by the
second it reports.

### Work in progress

- `moss.working` opens a handoff with a `callId` and `summary`.
  `moss.done` closes it and reports its `status`, `running` where the work
  [goes on by itself](agents.md#work-longer-than-one-run) in the chat.
- `moss.progress` describes an invocation by `callId` and, from revision 2,
  `toolCallId`. The latter matches the thread's tool call. A direct tool
  uses the same id for both. From revision 5 it carries `line`,
  [how the call reads](agents.md#how-a-call-reads): show its `doing` form
  while `state` is `started`, or `tool` and optional `callable` where there
  is none. A `finished` event carries `ok`. A background job can still be
  running after the call returns a handle.
- `tool.cancel` names the affected parent `callIds`. Keep unrelated calls
  visible. Use the thread for results, approvals and background job state.
  Progress is temporary and may arrive before its saved message.

### Answers by voice

The voice model reads a request for approval out, and the person can answer it
aloud ([decision 0394](decisions/0394-a-spoken-yes-approves-only-what-was-read-out-whole.md)):

- Only a sentence that says yes and nothing else approves: "yes please", "okay,
  go ahead". "Approve what?" is a question and goes to the agent. A no may
  stand in a longer sentence.
- A yes must start after the reply reading the request has finished playing.
  If the person or provider cuts it off, the server asks for the whole request
  to be read again. The person must then give a fresh answer.
- Arguments over 400 bytes, and scripts, are not read out. The agent points to
  the card, and a spoken yes is refused. A spoken no still declines.
- A question with options takes the option's `value` or `label`, with words
  such as "the" or "please" around it.

Show the card of every request in the current thread, whatever was said. A press
on it sends `approval.decide`.

### Announcements

From revision 2, `session.ready` reports whether the agent supports
unsolicited spoken updates (`proactive`) and the effective opt-in for this
connection (`proactiveSpeech`, off by default). Request it in
`session.start` or send `{"type":"session.preferences","proactiveSpeech":true}`.
The server answers with `session.preferences` and the effective boolean.
A missing field on an older server gives no assurance of silence.

This gates new spoken prompts for `job.completed` and other threads'
generic `proactive.prompt` updates. Visual events still arrive. Answers
and requests for decisions in the current conversation remain interactive.
A notification from another thread cannot become a spoken approval target.
A device sending `approval.decide` must name an item offered in the current
thread. Open the other thread to act on its request.
Revoking permission cannot recall audio already requested. Enforce mute
and output-route policy locally, including on the separate idle
`GET /api/v1/voice/control` socket.

## Push

An app that takes pushes to a closed device asks its server three things,
each for the asking token alone, and writes one record
([push in the agents guide](agents.md#push), [the plan](plans/push.md)).
They are the `push` feature, listed only while the operator leaves push on
(`SUBSTRATE_PUSH`, [configuration](operations.md#configuration)), so an app
reads discovery before it registers and never probes. Every route answers
`403 forbidden` with the reason `push_off` when push is off. The replies are
`PushKey`, `PushBadge` and `PushEventInfo` in `internal/substrate/push.go`.

**`GET /api/v1/push/key`** answers the asking token's public key, the one
its pushes are signed with, and the relay the server sends them to:

```json
{"publicKey": "q1x3Lk…", "relay": "https://push.example.com"}
```

The relay is the `push.relay` of the entry for the token's `clientId` in the
authority document of the token's verified app. The app compares it with its
build and its publisher's document and registers only when the three agree;
it never sends to the address it reads here. A token of no app (a password
sign-in's, the console's), of an app whose publisher was not verified or
whose access went to a local program, or whose publisher's document names no
relay for it is answered `403 forbidden` with the reason `no_relay`. A
document that cannot be read just now is `503 unavailable` with
`Retry-After: 60`.

**`GET /api/v1/push/badge`** answers `{"badge": 3}`: the number a push to
this token sets. It counts the live `llm/thread` rows the token's view
reads whose `mode` is `chat`, that act for the token's person
(`heldTo.onBehalfOf`) and whose `status` is not `running`, that are unread
for the person ([read state](agents.md#read-state)), and that the person has
not archived unless `waitingOnPerson` is above 0, and stops at 999. Another
person's chats never count, even for an admin who may read them.

**`GET /api/v1/push/events/{eventId}`** answers what an event id a push
carried names. The id is sealed by this server for one token: it opens only
for that token, for 24 hours.

```json
{"event": "request", "thread": "8f2c41d07a",
 "item": {"kind": "substrate.reamde.dev/llm/approval", "id": "01h2xcejqtf2nbrexx3vqjhp42", "version": 4},
 "actions": true}
```

| `event` | `item` | Also |
| --- | --- | --- |
| `reply` | the `llm/message`, at its version | |
| `failed` | the `llm/thread`, at the version that settled | |
| `request` | the `llm/interaction`, `llm/approval` or `core/recordpatchrequest`, at the version that started to wait | `actions` |
| `read` | none | `covers` |

`actions` is decided when the id is resolved: `true` only while the record
still waits on a person at the version the id names (a newer version of the
record is a new item), the token's view reads it, the person's roles and the
token write its kind whole (an app's agent scopes may reach the row; a
person's roles never do by a row), and the token passes the continuation
check the decision's own write passes. A `read` answers the alerts it takes back, by the
fingerprint of each one's event id (`pushwire.EventFingerprint`):

```json
{"event": "read", "thread": "8f2c41d07a", "covers": {"alerts": ["3q2-7wAAAACVYm9vbGVhbg"]}}
```

The id is `404 not_found` when it was sealed for another token, is older
than 24 hours, does not open, or names a thread or an item the token's view
no longer reads. A `failed` resolves only while its thread's `status` is
still `error` or `overbudget`: later writes move the thread's version, so
the version is not compared.

**The device record.** Each install that takes pushes is one
`substrate.reamde.dev/core/device` record whose id is the id of the token it
signed in with (the token exchange answers it as `token_id`). The app writes
it with a put at its own address:

```http
PUT /api/v1/substrate.reamde.dev/core/device/71ac09be44
Authorization: Bearer <the app's token>

{"properties": {"name": "iPhone", "platform": "ios", "pushKey": "v1.Qm9vbGVhbi…",
                "notifies": ["replies", "requests"]}}
```

| Answer | When |
| --- | --- |
| `201` with the record | there was none, or only a deleted one the sweep already purged |
| `200` with the record | it existed, or a deleted one not yet purged, which the put restores, and the write merged into it |
| `400 bad_request` | a key the body may not carry, such as `data` or a misspelled `ifVersion` |
| `422 validation` | a property out of bounds, an unknown value, `notifies` empty, `notifies` missing on a create, a name over 100 characters |
| `403 forbidden` | an agent, a function or a package wrote; the token's person's roles do not write `core/device`; an id that is not the request's own token's, or a `token` or `person` that is not the request's |

A put merges: an update that leaves `notifies` out keeps the stored value,
and `required` is held on the record it leaves, so `"notifies": []` is
refused. The server fills `token` and `person` from the request and fixes
them at the create, and stamps `seenAt`; the body leaves all three out. A
`POST /api/v1/records` names no id, so it cannot write a device. The record
is read with `GET` and deleted with `DELETE` at the same address: by its own
token, by any other token of the same person, or by an admin. A person who
is not an admin reads their own devices alone, by id, in a list and in the
change feed. The shipped `viewer` role writes the kind, held to the person's
own devices. An app with scopes needs `write:substrate.reamde.dev/core/device`,
the one kind of `core` a scope writes, named exactly. The server deletes a
device itself when its token is deleted (the token reference cascades), when
its token expires (the periodic sweep), and when the relay answers one of the
deleting codes with the status it pairs with (`410 gone`; `401
signature_refused`; `403` with `key_refused`, `key_expired`, `topic_refused`
or `environment_refused`).

The `errors` feature's revision 8 adds the two reasons.

## Actors

Every write is made by an **actor**: one record of
`substrate.reamde.dev/core/actor` for each hand that writes in the
repository. The engine writes them, no package declares one, and no request
names one
([0270](decisions/0270-every-hand-that-writes-is-an-actor-record.md)). An
actor record says what the hand is in its `type`, carries a `name` to show,
and links what it is:

| `type` | The hand | Its link | Written |
| --- | --- | --- | --- |
| `person` | the repository's one person, through any of its tokens | none | at the repository's creation |
| `app` | an app the person approved | `publisher`: its verified authority, the host of its client id, or `local` where its access went to a loopback address ([0209](decisions/0209-an-app-is-verified-by-its-authoritys-txt-record-and-document.md)) | at its approval |
| `function` | an installed function | `function`, its `core/function` record | when its package is installed |
| `agent` | an installed agent | `agent`, its `core/agent` record | when its package is installed |
| `package` | a package's own hand: the declarations an install or the seed lays down | `package`, its `core/package` record | when the package is installed |
| `system` | the substrate itself: recompute, merges, the boot upgrade, and the auth paths that write the credential and token records | none | at the repository's creation |

A hand the repository holds no record for yet gets one at its first write.
The record's id is derived from the hand, so it is opaque, in the minted
shape, and the same in every rebuild and import: the person is one record,
and so is the system. An uninstall disables the actor records of the
package, its functions and its agents (`disabled: true`) rather than deleting
them, so their old writes still link something, and an install of the
package again enables each. The record API reads actor records and refuses
to write one, and a package that ships a document of the actor kind is
refused at load: an actor is a record the substrate writes for everything
that acts. A package
under `~`, and its functions and agents, act as `bundle:~:<package>`,
`function:~:<package>:<name>` and `agent:~:<package>:<name>`, so the actor
record of one of the repository's own hands has the same id whatever the
repository is called ([0259](decisions/0259-a-repositorys-own-kinds-live-in-the-local-namespace.md)).

**What a write records** is three links, on its
[changelog entry](changelog.md) and on every change event: `actor`, the id of
the actor record that wrote it; `onBehalfOf`, the id of the one it acted
for, absent where it acted for no one; and `token`, the id of the token
record it stood behind, absent where none did and on every read but the
owner's (an app's grant and an assistant's read leave it out):

| Write | `actor` | `onBehalfOf` | `token` |
| --- | --- | --- | --- |
| A person edits in the console | the person | none | its sign-in's token |
| The person uses an app | the app | the person | the app's token |
| An agent the person started | the agent | the person | none |
| A sync on a schedule | the sync function | none | none |
| The engine merging synced values | the system | none | none |

An app always acts for the person. Installed code and the engine act for
the person only when a person's request started them: a delivery the
trigger pass fires acts for no one. Work that goes on after the request
that started it returned acts for, and is held to, whom its own record's
`heldTo` names
([0276](decisions/0276-one-check-holds-every-hand-that-writes-and-one-list-names-the-control-kinds.md)):
a background job its tool row's, an approved call its approval's, a resumed
turn the report's that starts it, a thread's title the thread's. A
settlement after a restart is that work's too, and a run a restart cut
short in its turn is the thread's. A policy's judge acts for whom the line
that created the request it decides names. Where `heldTo` is empty (a
trigger's run) the work acts for no one; where a record has none, it was
written before this release, and its work is refused: the person asks
again.

**No request names its actor.** A full-access token writes as the person,
and an app's token as its app; which client made a write is its token's.
This is **attribution, not authorization**: a full-access token has its
whole repository whatever it writes as, so there is nothing an actor could
unlock, and the substrate's own hands write past checks a request must not
skip, so none is a request's to claim. An `X-Substrate-Actor` header an older
client still sends is ignored, not refused.

Where else a hand is named, it is by the same link: a property's mark's
`setBy` and `onBehalfOf` in a record's `marks` (since revision 4 of the
`records` feature), a package's `declaredBy`, a blob's `createdBy`, a
call run's `caller`, and the [change feed's](changelog.md#watching)
`actors=` and `excludeActors=` filters, which take actor record ids.
Discovery's `grammar.actorTypes` lists the six types.

Attribution is load-bearing three ways:

- **Provenance**: every accepted write marks each property it sets with its
  actor and the one it acted for
  ([managed properties](projection.md#managed-properties)), and every
  [changelog row](changelog.md) names its actor, the one it acted for and its
  token.
- **Yield**: mapping recompute yields to a pinned value, which is how a hand
  edit survives a sync; whether a write pins is its actor's type.
- **Self-exclusion**: a [function](functions.md) never sees writes made by
  its own actor, which is one half of what keeps functions from looping.

Whether a write **pins** what it writes is stored with it, from the type of
the actor that wrote it: a person's, an app's, a function's and an agent's
direct write pins, a package's and the engine's do not. [Managed
properties](projection.md#managed-properties) owns the rules, and how
recompute yields to a pin.

## The canonical envelope

The [document envelope](data-model.md#the-envelope) (kind, metadata, data,
status) is the one canonical representation of a record. The flat JSON that
REST carries is a lossless view of it: `properties`
lands under `data`, `metadata` holds the id and the authored key spaces, and the
server-set fields (version, timestamps, provenance) land under `status`. The
mapping round-trips exactly, so `substratectl get -o yaml` output applies back with no
edit, and a generic client can read, modify, and write the same object.

A reference is a property value like any other, so it round-trips the same way:
the object `{ref: "<kind>/<id>"}`, with any declared
[link properties](vocabulary.md#reference-properties) beside `ref`. That is what
a read serves, whether or not the declaration carries link properties; a bare
path string is accepted on the way in and stored as the object. A
read-modify-write of a record that points at others is a fixed point.

Every versioned write body and every filter document is decoded **strictly**.
An unknown key, a miscased key (a lowercase `ifversion` is not `ifVersion`), or
a duplicate key is a `bad_request` naming it, never a silently dropped
precondition or a broadened filter. Openness stays only inside the map-valued
fields that are meant to be open: `properties`, `labels`, `annotations`, an
object-typed or `json`-typed property, and the filter's per-property operators.
An agent's `write` tool decodes its `input` through the same strict path.

`PATCH` semantics are pinned:

- A property value **replaces whole**. The merge is key-wise across the
  property map only (depth one): patching `{"properties": {"a": {...}}}`
  replaces the whole value of `a`, it does not deep-merge into it. `labels`
  and `annotations` merge the same way, key by key.
- A top-level `null` **deletes** that property (or label or annotation).
- A literal `null` as a value is therefore **unwritable**: a null always means
  delete, so a property can never read back holding `null`.
- A state value among the properties is a **transition**, not a plain write:
  `{"properties": {"status": "done"}}` drives the state machine and stamps any
  declared clock.

Status codes follow the write: a create is `201`, an update, a replace or a
write that changes nothing is `200`, consistently across `POST
/api/v1/records` and `PUT` at the record path. Count creates by the status,
never by `version`: a record no write has changed stays at `1`.

## Blobs

A blob is bytes addressed by their SHA-256. `PUT /api/v1/blobs` stores the
request body and answers `201` with the manifest, whose `digest`
(`blob-sha256-<hex>`) is the blob's address; `PUT /api/v1/blobs/{digest}`
does the same and answers `400` when the body does not hash to the digest.
`GET /api/v1/blobs/{digest}` answers `200` with the bytes, the manifest's
media type as `Content-Type`, the digest as `ETag`,
`Cache-Control: private, max-age=31536000, immutable` (a digest names the same
bytes forever) and `Vary: Authorization` (the token decides which
repository answers)
([the blob store](operations.md#the-blob-store)). A `GET` whose
`If-None-Match` names that `ETag` answers `304` with no body, and the server
reads no bytes for it. A `PUT` body has 10 minutes to arrive, and one that
has not answers `400`. A `GET` response has 10 minutes to be read. An app's
token stores a blob only when it writes a kind that declares a `blobref` or
a `markdown` property, and reads one only when a record it reads names it
([apps](apps.md#use-the-token)).

**A blob is kept while a record names it**, by a `blobref` property or by its
address in a `markdown` value
([pictures and files in text](data-model.md#pictures-and-files-in-text)). One that no
live record names is deleted at a sweep once its upload is a minute old, so
write the record right after the upload.

**A read hashes what it serves.** The server reads the whole blob and checks
its SHA-256 and its size against the digest and the manifest before it sends
the status line, so stored bytes that fail the check are never served. The
read answers `500` with code `internal` and a message naming the digest, and
the server logs one ERROR line, `request failed`, carrying the same message:

```json
{"error": {"code": "internal", "message": "substrate: stored data is corrupt: blobbytes: the stored bytes do not match their digest: blob-sha256-4f2a… hashes to blob-sha256-9c01…"}}
```

It is a `500` and not a `409`: the damage is in the server's store and no
request the client can make repairs it, while `conflict` tells a client to
re-read and retry. [`repository verify`](operations.md#operator-recovery)
lists every damaged blob.

The export (`GET /api/v1/export`) streams the repository's archive as a tar
after its `200` is sent
([backups](operations.md#backups)). It hashes each blob as it copies and
holds back the blob's last chunk until the digest checks, and holds every
history line to the checksum the table stamped for it. On a mismatch the
server cuts the connection: the handler aborts with `http.ErrAbortHandler`,
which closes an HTTP/1.1 connection before the chunked body's terminator and
resets an HTTP/2 stream. It logs `export aborted mid-stream` with the error.
The client sees a failed transfer and a tar with no manifest, which the
archive writes last, never a complete `200`.

## Image proxy

`GET /api/v1/images?url=<https address>` fetches an image an app or client names
on another site for the owner's token or a full-access one (a scoped app token
is refused): https only, public addresses only, checked at every connect and
redirect, PNG, JPEG, GIF, WebP and AVIF and never SVG, at most 8 MiB, eight
fetches at a time. The answer carries `Cache-Control: private, max-age=86400`
and a sandboxing CSP. Every way the address fails to give an image is a `404`
saying which, keeping the origin's `img-src` locked down and hiding the viewer
from the image host.

## Webhooks

`POST /webhooks/{repository}/{trigger}` uses the trigger's own authentication.
`repository` names the repository by its id (`rnd-…`, the address
a trigger's `webhookPath` gives out, which a rename will not change) or by its
name, its authority; `trigger` is the id of a
`substrate.reamde.dev/core/trigger` record whose source is the `webhook` arm;
the request becomes the delivery's envelope and the trigger's callable runs in
the background ([functions](functions.md#the-delivery-envelope)). When the
trigger declares `source.webhook.key`, send `Authorization: Bearer <key>`.
By default a trailing path segment (`/webhooks/{repository}/{trigger}/{key}`)
or `?key=` also works, and a trigger with neither key nor signature is open.
With [required webhook authentication](operations.md#webhook-authentication),
keys in URLs are refused and every enabled endpoint requires a key or a
signature with a signed timestamp.
An app's token that holds `webhook:<trigger>` stands in for
the key as `Authorization: Bearer`, and is read again once the body has
arrived; any other token there is read as a key
([apps](apps.md#deliver-to-a-webhook)). Its delivery acts for the token's
person, and the callable's run is held to their roles, read when it runs;
a token whose person holds no role in the repository is read as a key. When the trigger declares
`source.webhook.signature`, the server verifies the provider's signature
before it stores anything ([functions](functions.md#webhook-signatures)).

| Answer | When |
| --- | --- |
| `202 {"fire": "hook-…"}` | the request is on disk in the repository's spool, sealed; a drain records it in the changelog and starts the fire, and a restart drains and resumes it under the same id, which names its `triggerrun` row. A repeat of a signed request the door admitted, inside its timestamp's `maxSkew`, gets the first request's fire id and stores nothing |
| `401 auth` | the trigger declares a key and a signature, the request carries the key, and its signature is missing or wrong, its timestamp is missing or stale, its body is multipart, or the signing secret does not resolve; the body says `webhook signature refused` and nothing is stored, the spool included |
| `404 not_found` | no such repository, trigger or key, a disabled trigger, a trigger or URL key blocked by the host policy, or a trigger of another source, all given before the body is read; or a request the signature of a trigger with no key refuses. A trigger with no key and a signature also answers `404` in place of the `400`, `413` and `431` below, and refuses a multipart request unread, because nothing has authenticated the sender yet: one answer for all of them |
| `400` | a multipart body the server cannot parse, a part whose name or filename decodes to a NUL (`name*=utf-8''a%00b`), which no row stores, or a body not received in time from the headers: 30 seconds per started MiB of the trigger's `maxBody` for a non-multipart body (30 seconds at the 1 MiB default, 4 minutes at 8 MiB), 2 minutes for multipart |
| `413` | a non-multipart body past the trigger's `maxBody` (1 MiB when it declares none, at most 8 MiB), a multipart request over 32 MiB, or more than 1 MiB of body or inline part values for a trigger whose callable is an agent |
| `431` | headers over 16 KiB |
| `503` + `Retry-After` | more than eight deliveries in flight (while they are, a request the door would answer `404` before reading its body gets this `503` instead), a repeat of a signed request the door is still recording, the store failing while the door reads a signing secret or checks a receipt, or the repository's spool holds 10,000 requests or 256 MiB that the drain has not recorded; the reason `set_aside` and a five-minute wait for a repository addressed by its id that the server [set aside](operations.md#a-repository-set-aside-at-start-up) at its start or its first open (by its name, the `404`) |

A multipart/form-data request's file parts are stored in the repository's
blob store (`PUT /api/v1/blobs`) before the fire; the callable reads their
digests. Nothing about the callable's output reaches the sender.

## Errors

Errors are one shape everywhere, with `problems` carrying the full list when a
batch or a multi-part validation refuses:

```json
{"error": {"code": "validation", "message": "…", "problems": ["…"]}}
```

Each problem is a `path: message` string (`props.name: required`). A
`problemDetails` array carries the same list split into `{path, message}`
objects, so a form maps a problem to the input it concerns without parsing the
prose; `problems` stays beside it for readers that do not need the split.

The code set is closed. The client-error codes:

| Code           | HTTP | When                                                                                             |
| -------------- | ---- | ------------------------------------------------------------------------------------------------ |
| `bad_request`  | 400  | A malformed request, an unknown field, or an unsupported query parameter.                        |
| `validation`   | 422  | An undeclared property, a malformed value, a type mismatch, or a `mustExist` reference naming a record that does not exist — a value in the body, addressed by `problemDetails[].path`. |
| `conflict`     | 409  | A version check failed (`ifVersion`); re-read and retry. Also the accept of a change request whose change no longer applies, whatever the cause ([the patch request sibling](projection.md#the-patch-request-sibling)) — the message says which, and only an `ifVersion` says "version conflict". |
| `parked`       | 409  | A retry of a parked delivery (`POST …/parked/{failureId}/retry`) ran and failed again: the row stays parked one attempt older, and the message names the new error's first line ([functions](functions.md#triggers)). |
| `guard`        | 403  | A refused state transition, or a protected operation (a subject reference, a kind with live records). |
| `lossy`        | 403  | A declaration change would remove values from the fold, or adding a sample again would replace a copy edited since it was added, and no confirmation for that plan came with it; preview the plan and confirm it ([bundles](bundles.md#install-and-lifecycle)). |
| `forbidden`    | 403  | The caller may not do this at all.                                                               |
| `auth`         | 401  | Missing, invalid, or expired token, a refused login, or a webhook signature that a keyed trigger declares and that a request carrying the key fails; a trigger with no key answers that refusal `404` ([webhooks](#webhooks)). A stream whose token is revoked, or whose person signs out everywhere, ends with it too ([signing out everywhere](auth.md#signing-out-everywhere)). |
| `totp_required` | 401 | A login or a credential change with the right password and no code, on an account that has a second factor: send it again with the code ([logging in](auth.md#logging-in)). |
| `not_found`    | 404  | No such record ADDRESSED by the request; a former id is not this, it resolves ([merges](projection.md#merges)). A referent a write's body names is `validation`, not this. |
| `rate_limited` | 429  | Retry after the delay in `Retry-After`. [Authentication limits](auth.md#rate-limits) apply to sign-in attempts and can also apply before bearer lookup. Authenticated requests are paced per person ([`SUBSTRATE_REQUESTS_PER_PERSON`](operations.md#configuration)). |

`bad_request` is also the code on a `405` (a wrong method at an `/api` path),
on a `413` (a request body past its cap) and on the `431` a webhook request
past its header cap receives ([webhooks](#webhooks)). A JSON request body is
capped at 1 MiB, and the vocabulary batch (`POST /api/v1/vocabulary/apply` and
`POST /api/v1/vocabulary/plan`) at 32 MiB. A body that has not arrived 30
seconds after its headers (2 minutes for the vocabulary batch) answers `400`
with code `bad_request`. The form bodies at `POST /oauth/token` and
`POST /oauth/revoke` have an 8 KiB limit and the same 30-second deadline.
An incomplete or oversized form answers `400` with OAuth error
`invalid_request`.

The server-error family is split so a client can tell "try again" from "never
going to work": `internal` (500, an unexpected fault), `function_failed` (500, a
callable's body faulted while running, distinct from `validation` so a caller
tells its own bad arguments from the function failing to execute), and
`unavailable` (503, always with a `Retry-After`). Two
cases are worth calling out: a well-formed token whose repository cannot be
opened answers `unavailable`, never a masked `401`, so a store the binary
cannot serve is diagnosable instead of looking like a bad credential; and a
`semantic` search over a repository whose vectors have not been bought yet
answers `unavailable` with the number of properties still queued, so an empty
index is never mistaken for an empty match. A repository that refuses writes
until the server restarts (a vocabulary change's commit answered failure and
may have committed, so the server cannot tell which declarations it holds)
also answers `unavailable`, with a 30-second `Retry-After` and a message that
names the restart.

A `reason` beside the code narrows it where a client acts on the case. The
set is closed and has ten members: `observed_rederiving` on `unavailable`,
an aggregate read over an observed index the server is re-deriving
([readiness](#readiness)); `key_refused` on `unavailable`, a model call the
vendor refused for its key, which answers the same until someone writes a
working key ([operator defaults](#operator-defaults)); `set_aside` on
`unavailable`, since revision 3 of the `errors` feature, with a
five-minute `Retry-After`, a repository the server found damaged when it
started, which it serves again only once its
operator repairs it and restarts the server
([a repository set aside](operations.md#a-repository-set-aside-at-start-up));
`quota` on
`guard`, an operator-paid call refused at an [operator limit](#operator-limit-errors);
and `stale_revision` on `validation`, a write whose `revision` is below the
stored one, so a newer write of the record landed first and this one never
lands ([observations](observations.md#the-rules-the-substrate-refuses)).
`in_doubt` on `internal` and on `unavailable`, since revision 2 of the
`errors` feature, says a write may have landed: the server lost the
database's answer to its commit, or a step after the commit failed, and an
error without it on a write of one record means this request's write did
not land, though a first attempt under the same `Idempotency-Key` may have,
which the next two reasons say
([what a client may conclude](#what-a-client-may-conclude-after-a-failure),
[decision 0271](decisions/0271-an-error-that-may-follow-a-writes-commit-says-so-and-a-write-of-a-named-record-takes-a-retry-key.md)).
`first_attempt_running` and `first_attempt_landed` on `conflict` say that the
refusal of a request repeated under an `Idempotency-Key` is about the first
attempt under that key, not this one, which did not run: the first has not
answered yet and may still land, or it landed and its outcome was too large
to keep, so its write stands and the message names what it wrote.
`repository_required` on `conflict`, since revision 4 of the `errors`
feature, answers a sign-in of a person who may open several repositories and
named none: the refusal carries them in `repositories`, each with its `id`
and `name`, and the same request naming one signs in
([logging in](auth.md#logging-in)).
`not_permitted` on `forbidden`, since revision 5 of the `errors` feature,
says a rule refused the request: the roles of the person it acts for, or the
rules of the hand that writes for them, do not reach it, so another person,
or the same one with another role, may make it ([roles](auth.md#roles)).
`thread_busy` and `nothing_to_continue` on `conflict`, since revision 6 of
the `errors` feature, are about the thread a chat message or a continue
addresses: a turn is running on it, so the client attaches to that turn or
stops it, or its last turn finished with a whole reply, so there is nothing
for a continue to take up and the next message is what goes on
([continue](agents.md#continue)). Since revision 6 of the `agents` feature a
chat message that names its `messageId` is not refused `thread_busy` on a
thread a chat turn runs on: it joins that turn
([a message while a turn runs](agents.md#a-message-while-a-turn-runs)).
`message_id_taken` on `conflict`, at the same revision of `errors`, is a chat
message whose `messageId` names a record that is not this message: the same
request meets the same answer, so the client sends the message under a new id
([a message with its own id](agents.md#a-message-with-its-own-id)).
Since revision 7 of the `errors` feature an agent run names why it was
refused or failed ([calling an agent](agents.md#calling-an-agent)):
`turn_cap` on `conflict`, the person's chat turns are all running;
`spend_cap` on `guard`, a [daily spend cap](#spend-limit-errors) is reached; `provider_key_missing`
on `validation`, the provider row has no key; `provider_rate_limited`,
`provider_billing`, `provider_overloaded`, `provider_unavailable` and
`model_unavailable` on `unavailable`, the provider failed an agent call, with
a `Retry-After`; and `context_too_long` and `provider_rejected` on
`validation`, the provider refused the request as it stands. The last seven
are the [cause](agents.md#what-ended-a-run) the run's thread settled with.
Since revision 8 of the `errors` feature the push routes name why they
refuse ([push](#push)): `no_relay` on `forbidden`, the asking token's app
names no push relay, and `push_off` on `forbidden`, the operator turned
push off.
`stale_revision` rides the whole refusal whenever one of its problems is the
falling revision, at `props.revision`, and says that one record write in the
request was superseded: a client drops a queued write of one record on it,
but a function call that applies several effects is refused whole when one of
them is stale, and dropping that call drops the others too. A write that
removes a stored revision carries no reason. A client that does not know a
reason acts on the code.

The closed set of reasons: `context_too_long`, `first_attempt_landed`,
`first_attempt_running`, `in_doubt`, `key_refused`, `message_id_taken`,
`model_unavailable`, `no_relay`, `not_permitted`, `nothing_to_continue`,
`observed_rederiving`, `provider_billing`, `provider_key_missing`,
`provider_overloaded`, `provider_rate_limited`, `provider_rejected`,
`provider_unavailable`, `push_off`, `quota`, `repository_required`,
`set_aside`, `spend_cap`, `stale_revision`, `thread_busy`, `turn_cap`.

```json
{"error": {"code": "validation", "reason": "stale_revision", "message": "…",
  "problems": ["props.revision: 2 is below the stored revision 3; …"],
  "problemDetails": [{"path": "props.revision", "message": "2 is below the stored revision 3; …"}]}}
```

Every response carries an `X-Request-Id` header: 16 characters the server
mints for the request, never one the caller sent. The server's log line about
a failed request names the same id as `request`, so a failure a client reports
can be found in the log. A handler that panics answers `500 internal`.

The same problem object appears in the [watch stream](changelog.md)'s terminal
error frame and as an agent tool's error, so an error means the same thing
wherever it surfaces. An unmatched path under an API prefix is that same
object with `404 not_found` — never the console's HTML with a 200.

One more code answers a cursor from a history the server no longer holds:
`compacted` (410) answers a `from=` or `before=` the changelog cannot resume,
below the retention [horizon](changelog.md#frames-and-the-horizon), above the
head, or under a history generation the server does not hold, and a list
`after=` cursor the server cannot resume ([pagination](#pagination)). Its problem object names the
current `head` and `generation`, telling a consumer that has fallen too far
behind, or resumes after a restore, to re-list rather than silently miss rows.

Every code a request can receive is above, and nothing else appears in
`error.code`.

The closed set: `auth`, `bad_request`, `compacted`, `conflict`, `forbidden`,
`function_failed`, `guard`, `internal`, `lossy`, `not_found`, `parked`,
`rate_limited`, `totp_required`, `unavailable`, `validation`.

The [policy door](agents.md#the-policy-door)'s `gate` verdict is not one of them: it
holds an agent's write for the owner's review and surfaces as a tool result
inside the agent loop, never as an HTTP response
([0037](decisions/0037-gated-is-an-agent-loop-verdict-not-a-wire-code.md)).

Next: [users and tokens](auth.md), the way in and what a token is.
