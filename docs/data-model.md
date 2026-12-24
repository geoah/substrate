# The data model

Everything a user has lives in one **repository**, and everything in a
repository is a **record**. A task, a person, a token, a kind declaration:
all records, all reading and writing as one shape. This page is that shape and
the rules around it: the changelog underneath, identity, the envelope, kinds and
references, what a property can hold, traits, and the validation every write
passes.

## The repository and its changelog

Registering creates a user and, in the same transaction, that user's one
repository. A repository is:

- a **changelog**: every write appended in one strictly sequential order,
  with values in the payload, until a compaction replaces what is past a
  kind's retention or an erasure removes a record's history;
- the **records**: the fold of that changelog, which is what reads and queries
  answer from;
- two side stores: **blobs** (content-addressed bytes) and **sealed** (secret
  material, encrypted under the repository's own key, the DEK).

**The changelog is the truth and the records are its fold.** One piece of code turns
the first into the second, so a live write and a full rebuild take the same
path and cannot drift. `substratectl repository rebuild` replays the whole
changelog through that same fold code
([running a substrate](operations.md#operator-recovery)).

The changelog does not carry the side stores' bytes, so **a backup is changelog plus blobs
plus sealed, as one unit**: the repository's archive, which the server writes
behind the commits and which holds all three
([backups](operations.md#backups)).

Sequence numbers are per repository and assigned at commit without a gap,
so commit-visibility order **is** sequence order and a consumer resuming
from a remembered seq misses no record. Past a kind's retention, the
[compaction pass](operations.md#the-compaction-pass) replaces a record's
entries with one holding its state, which leaves gaps between the seqs that
remain, and a resume from below a deletion it forgot is told `compacted`
([the horizon](changelog.md#frames-and-the-horizon)).
[The changelog and watch](changelog.md) is the consumer's side of this.

Every entry carries a SHA-256 checksum of its own canonical line, in the
table and in the archive alike, and `repository verify` reports each seq
whose bytes no longer produce it.
[The checksum and the archive](changelog.md#the-checksum-and-the-archive)
says exactly what that does and does not prove.

## Records and identity

A **record** is one typed thing. Its identity is the pair `(kind, id)`. An id
is unique per kind, never per repository, so a bare id names nothing: a person
and a task may both be `9f2k` and stay unrelated. **Always address a record by
its full identity, on every surface.**

A minted id is a UUIDv7 written as 26 lowercase Crockford base32 characters
(`01h2xcejqtf2nbrexx3vqjhp41`): it sorts by creation time and decodes back to
a UUID. Ids minted before that are 12 characters of lowercase base32 and keep
working. Who may choose a new record's id
([0228](decisions/0228-a-person-an-app-or-an-agent-creates-a-record-under-a-minted-id.md)):

- A kind says who names its records with `ids:` (`minted` or `named`;
  absent, an `internal` kind is `named` and any other `minted`,
  [vocabulary](vocabulary.md#the-reserved-keys)). A metric's ids are named:
  it is found by `health/body_mass`.
- A person, an app or an agent creating a record of a minted kind omits the
  id and the server mints one, or computes one itself in the same shape (or
  as a UUID's canonical lowercase text, the apps' spelling): a fresh UUIDv7
  for an offline create, or one derived from an upstream key
  (`vocabulary.DerivedMintedID`) so a re-sync names the same row. Any other
  id is refused, because an id named after a record's title stops matching
  once the title changes.
- A function, a bundle's install and the engine choose their ids on any
  kind, and any writer chooses the id of a record of a named kind. This is how a provider's sync function composes a stable id
  out of the upstream service's own key. Such ids allow a wider character
  set (RFC 3986 unreserved plus `:`, `@` and `/`, up to 128 characters).
- A kind some `recordmapping` points at is server-assigned for every writer
  ([0049](decisions/0049-the-owner-of-a-mappings-target-declares-it.md)).

Updating a record by its id is not choosing one: a `put` at an existing id
merges into it whoever writes it. Ids
are never derived from a record's content. An id is stable while its record exists, not
unique across time: once the sweep has purged a deleted record, a `put` at the
same kind and id creates a new record there, and a reference another record
still holds resolves to it ([api](api.md#the-five-mutations)).

Three more words, used precisely on every page:

- A **document** is one serialized YAML item, `---`-separated when there are
  several.
- The **envelope** is the four-key document shape every record serializes to:
  `kind`, `metadata`, `data`, `status`.
- A **manifest** is an envelope-shaped document written to be applied
  declaratively: a kind declaration in git, a
  [bundle](bundles.md)'s install closure, anything `apply -f` takes.

The envelope is the YAML form. It is what [`substratectl get -o yaml`](substratectl.md)
emits and what `apply` and the batch vocabulary apply consume.
[REST](api.md) reads return the record flat, as one JSON object, not
wrapped in an envelope.

## The envelope

Here is a task from the to-do list:

```yaml
kind: samples.substrate.reamde.dev/tasks/task
metadata:
  id: t9                          # omit on create; the server assigns one
  labels:                         # short, queryable metadata
    owner/starred: true
data:
  properties:
    name: Buy milk
    description: the oat kind
    status: open                  # a state property, see Validation below
    dueAt: 2026-08-13T09:00:00Z
    project:                      # a reference: reads serve this object; a write may send the bare path
      ref: samples.substrate.reamde.dev/tasks/project/infra7
status:                           # server-set, ignored on input
  version: 4                      # the edit counter
  kindVersion: 3                  # the kind declaration that last wrote it
  createdAt: "2026-08-04T09:00:00Z"
  updatedAt: "2026-08-04T09:12:00Z"
```

Three rules make the envelope predictable:

- **`kind` is the record's kind reference**, and it is the only place the kind
  appears. Nothing splits it into parts.
- **`data` carries one key, `properties`.** Everything authored, the temporal
  properties and every pointer at another record included, lives there, so nothing needs a reserved list to
  name a property. (`title` sits there too, on a kind that does not derive it
  from a [`displayTemplate`](vocabulary.md#admission); `task` derives it from
  `name`, which is why the example above writes that.)
- **`status` is server-set and ignored on input**, so a document you read,
  edit, and re-apply means exactly what it looks like: the block you carried
  along is dropped rather than fought over.

A property is one key under `data.properties`, and a pointer at another record
is one of them: a property of `type: reference` holding the target's path,
`<kind>/<id>`, under the reserved key `ref`. Writing the bare path instead is
accepted as shorthand and stored as the object. Against a declaration pinned
to a kind, a bare id is accepted as the authored short form, because ids are
unique per kind; under a `trait:` pin or no pin, the value carries the kind or
it is refused. A declaration names its pin in full
(`kind: ~/tasks/project`), the kind of the declaring package
included: there is no bare-name shorthand, and `kind: project` is refused
naming every full spelling the repository declares under that word
([0098](decisions/0098-a-declaration-names-a-kind-or-trait-in-full.md)). The
shipped samples spell their pins at `people` as
`kind: samples.substrate.reamde.dev/people/person`, which adding the sample
moves into `~` with the rest, so an added sample points at the copy added
beside it, `~/people/person`, even when the repository also holds the shipped
copy verbatim.
[References](#property-types) below has the rest.

The envelope is the one canonical representation. The flat JSON that the
[API](api.md#the-canonical-envelope) returns is a lossless view of it: the
same `properties` under `data`, the same server-set fields under
`status`. Because the mapping round-trips, a document you
read applies back unchanged, which is what makes `substratectl get -o yaml | substratectl
apply` a no-op on a record that has not changed.

## Labels and annotations

Opinions about a record never get welded into it. They layer on under
`metadata`, in two forms:

- **Labels**: short scalar values under a namespaced key
  (`owner/starred: true`). Indexed, filterable like a property.
- **Annotations**: arbitrary JSON under the same key convention. Fetched
  with the record, never filtered on.

The rule of thumb is mechanical: if you need to filter on it, make it a
label; if it is a blob you only fetch, make it an annotation.

A key is `<namespace>/<name>`, and both halves are lowercase: a letter first,
then letters, digits, `_`, `.` and `-`, with `:` and `*` also allowed in the
namespace so a machine hand's own namespace fits
(`function:web.example.com:harvest/synced`). A key is not a property name, so
camelCase is refused — `mneme/feedbackNote` is `mneme/feedbacknote` or
`mneme/feedback-note` — and the refusal names the half and the character at
fault rather than the shape.

Which namespace a writer may use depends on its **actor**. The repository's
person — any request under a full-access token, the console and
`substratectl` included — and the substrate itself may write any well-formed
key, and `owner/…` is the convention for the person's own opinions rather
than a rule the server holds. Every other actor is bound to a namespace
spelled from what it is: a function writes under
`function:<authority>:<package>:<name>/…`, an agent under
`agent:<authority>:<package>:<name>/…`, a package's own hand under
`bundle:<authority>:<package>/…` and an app under `app:` and its publisher
(`app:example.org/…`, `app:local/…`), so one writer's state cannot be
overwritten by another's, and a key outside it is refused as forbidden. The
spelling names a key's namespace and nothing else: history, the change feed
and every stored attribution link the writer's
[actor record](api.md#actors) by its id.

## Kinds and references

A **kind** is what a record is, and it is named `<authority>/<package>/<name>`:
`samples.substrate.reamde.dev/tasks/task`. Every kind carries an **authority**
([decision 0042](decisions/0042-every-kind-carries-an-authority.md)) and a
**package** inside it
([decision 0047](decisions/0047-a-kind-lives-in-a-package.md)).

An authority is a DNS name, and it says who publishes, or `~`, the
repository's **local namespace**, which holds the packages the repository
declares itself and the samples it adds
([decision 0259](decisions/0259-a-repositorys-own-kinds-live-in-the-local-namespace.md)). `~/tasks/task`
is this repository's tasks kind whatever the repository is called, so the
repository's name never enters its data, and `~` is the one authority without
a dot and the one short form a kind reference has. Every input also accepts
the repository's full name in its place (`ada.example.com/tasks/task`) and
folds it into `~`; every reply says `~`. A package is one word
under an authority, and it is the unit that matters day to day: a declaration takes its
version from its package, a broken closure quarantines its package, and the
package's `source` says who may change the declarations in it — shipped
vocabulary is the substrate's to write, and an installed bundle's kinds belong
to that bundle. Two packages under one authority upgrade and fail
independently, which is what lets `google` and `github` publish under
`providers.substrate.reamde.dev` without sharing a version.

A **record reference** writes kind and id together:
`samples.substrate.reamde.dev/tasks/task/t9`. That is the path form, which a reference
property carries under `ref`; on REST the same reference is the record's
path (`/api/v1/samples.substrate.reamde.dev/tasks/task/t9`), and an agent's
`query` tool takes it as the `kind` and `id` arguments.

The shipped vocabulary is split by subsystem, Kubernetes-style, each subsystem
its own package: `samples.substrate.reamde.dev/people`,
`samples.substrate.reamde.dev/messaging`,
`samples.substrate.reamde.dev/calendar`, `samples.substrate.reamde.dev/tasks`,
`samples.substrate.reamde.dev/scheduling` (the `occurrencelog` trait that
`calendar` and `tasks` require; `recurring` is core's now), and the function
and agent examples `notes`, `llm`, `readinglist` and `pebble`
under the same authority (each a bundle you **add** as a copy); the substrate's
own machinery in `substrate.reamde.dev/core`, the agent runtime's data in
`substrate.reamde.dev/llm`, the console's record views and collection views
in `substrate.reamde.dev/console` and measured values in
`substrate.reamde.dev/observations`, which are the four packages a new
repository is seeded with; and the well-known catalogues
`substrate.reamde.dev/health`, `labs` and `environment`, which a repository
**adds** when it wants them
([0192](decisions/0192-observations-is-seeded-and-the-well-known-catalogues-are-first-party-packages.md)).
Adding a sample lands the closure in your repository's local namespace, so
`samples.substrate.reamde.dev/tasks/task` becomes `~/tasks/task`, the same
in every repository. Registration also writes three
keyless `llm/provider` rows (`openai`, `anthropic`, `gemini`), the `llm/model`
records of the models they offer, the
[shipped units](units.md#the-shipped-units) and the console package's shipped
collection views, and nothing else. Packages namespace names; they never partition the data: a
reference crosses packages as easily as it stays inside one.

A **kind declaration is itself a record**, living in the repository's own changelog
like everything else, whatever package it declares into. Your repository was
seeded with those four packages when it was created, and
everything else (the vocabulary above included) arrived as a catalog add or an
apply you asked for; either way the declarations are rows in your repository, not a file
the server reads at query time. [Vocabulary as records](vocabulary.md) is that whole story.

The to-do list needs two kinds. **`samples.substrate.reamde.dev/people/person`
ships in the binary as the `people` sample and is added on request**, one
record per human, the target of every pointer that means "a person":

```yaml
kind: samples.substrate.reamde.dev/people/person
metadata:
  id: 9f2k                        # server-assigned: nothing external names a human
data:
  properties:
    name: Ada Lovelace
    emails:
      - ada@example.com
```

The task kind is the `tasks` sample's, trimmed here to what the record above
writes. Kinds are manifests: YAML documents, versioned and reviewed in git (or
installed by a [bundle](bundles.md)). A declaration wears the same envelope as
data, and its `kind` is always a core kind — the meta-model lives in
`substrate.reamde.dev/core` whatever package the document declares into:

```yaml
kind: substrate.reamde.dev/core/kind   # kind declarations are core records
metadata:
  id: samples.substrate.reamde.dev/tasks/task        # = <authority>/<package>/<singular>
data:
  authority: samples.substrate.reamde.dev            # who publishes
  package: tasks                                     # the package declared into
  names:
    singular: task
  displayTemplate: "{name}"       # the title is derived from name, never written
  traits:
    - "temporal(point: dueAt)"    # dueAt: the temporal trait's point, renamed
  properties:
    name:
      type: string
    description:
      type: markdown
    url:
      type: url
    status:
      type: state                 # a state machine, declared in place
      states:
        - proposed
        - open
        - done
        - abandoned
      initial: open
      transitions:
        - from: proposed
          to: open
        - from: proposed
          to: abandoned
        - from: open
          to: done
          stamps:
            completedAt: now
        - from: done
          to: open
    project:
      type: reference
      kind: samples.substrate.reamde.dev/tasks/project   # a pin is the full identity
      mustExist: true             # refuse a task filed under no project
    source:
      type: reference             # unpinned: the message, mail, or issue it came from
```

A declaration record's id **is** a kind reference
(`<data.authority>/<data.package>/<data.names.singular>`), which is the one
place a `/` and a dot are legal in an id. The `authority:` and `package:` lines
are both required: every kind carries an authority
([decision 0042](decisions/0042-every-kind-carries-an-authority.md)) and lives
in a package ([decision 0047](decisions/0047-a-kind-lives-in-a-package.md)).

Every property here names a declared property type (`markdown`, `url`,
`state`, `reference`), covered next. `dueAt` is not declared as a property at
all: it is one of the three column-backed datetimes (`at`, `endsAt`, `dueAt`)
that only a [trait](#traits) binding gives a kind, and declaring one under
`properties` is refused.

## Property types

Every property declares a type. The type decides what a write must look like
to be accepted and how a filter compares the value. The operator set follows
one rule rather than a per-type table: `secret` and `digest` refuse filtering
entirely, `reference` takes `eq`, `in`, `contains` and `exists`, and every
other type takes the full grammar (`eq`, `gt`, `gte`, `lt`, `lte`, `in`,
`prefix`, `contains`, `exists`), compared as its declared type; `match`, a
word search over one value, is for string-family and prose properties alone.
Nothing else
about a property is special; the built-in `title` and a declared `description`
are written and filtered the same way.

| Property type      | Validation / meaning                                        |
| ------------------ | ----------------------------------------------------------- |
| `string`           | short, single-line                                          |
| `text`             | long-form prose                                             |
| `markdown`         | `text` renderers treat as Markdown                          |
| `int`, `float`     | numbers, optional `min`/`max`; an `int` is a safe integer, refused past 2^53 - 1 in magnitude because JSON rides float64 |
| `decimal`          | an exact decimal, written as a string (`"19.99"`); a bare JSON number is refused because it may already be rounded; optional `min`/`max`, compared exactly (`min: 0.01` admits `"0.01"`) |
| `money`            | an amount in a currency: `{amount: 1999, currency: EUR}` is 19.99 EUR; optional `min`/`max` on the number it denotes |
| `quantity`         | a measured amount in a unit: `{value: "72.5", unit: kg}`, the digits a string and the unit the id of one of the repository's unit records; optional `unit`, `units`, `delta`, `comparator`, and `min`/`max` as quantities ([units](units.md)) |
| `bool`             | true/false                                                  |
| `datetime`, `date` | RFC 3339 instants / civil dates; the year must fall in Postgres's storable range (4713 BC to 294276 AD) |
| `duration`         | ISO 8601 without years/months (`PT47M12S`, `P2DT3H`, `P1W`); a day is exactly 24h, and the stored form is one canonical decomposition |
| `email`            | refined `string`, RFC 5322 mailbox                          |
| `url`              | refined `string`, absolute URL                              |
| `phone`            | refined `string`, E.164 normalized                          |
| `timezone`         | IANA zone name, spelled as the IANA database spells it, its aliases included (`US/Pacific`); `Local`, the empty string and any other spelling a host's own zone files load (`Europe/athens` on a case-insensitive disk, `posixrules`) are refused on write, because none names the same zone on every host. A value a record already holds is kept, a restore included |
| `recurrence`       | RFC 5545 RRULE string                                       |
| `enum`             | one of declared `values`                                    |
| `state`            | a state machine: `states`, `initial`, `transitions`, stamps |
| `secret`           | a credential: written like a string, read back redacted, stored in the sealed store |
| `digest`           | a server-minted SHA-256 comparator, redacted like a secret  |
| `blobref`          | names stored bytes by digest; optional `mediaTypes` says what the bytes are ([vocabulary](vocabulary.md#the-reserved-keys)) |
| `object`           | inline `fields:` of scalar types, one level                 |
| `reference`        | a typed pointer at another record: `<kind>/<id>`            |
| `json`             | escape hatch: a schemaless blob                             |

Our to-do list already uses five: the task's `name` is a `string`, its
`description` is `markdown`, its `url` is a `url`, `dueAt` is a `datetime`,
and `status` is a `state`.
Every property may also be declared `repeated: true`, which holds a list of
its type and filters with `contains`. The `people` sample's `person` uses it
for addresses:

```yaml
emails:
  type: email
  repeated: true
```

**Enums.** An `enum` accepts one of a declared list of `values`. Each value
is either a bare string or a `{value, label}` pair, where the optional label
is what a client renders in a picker while the value is what is stored and
filtered:

```yaml
kind:
  type: enum
  values:
    - value: direct
      label: Direct message
    - value: group
      label: Group chat
    - value: channel
      label: Channel
```

Validation is on the value alone, so a bare-string list stays valid, and an
empty label leaves the client to humanize the value. Declaration order is
render order.

**Money.** A `money` value is two members, both required and nothing else:
`amount`, an integer count of minor units under the same safe-integer bound
as an `int`, and `currency`, an ISO 4217 code. The currency's ISO 4217
minor unit says where the decimal point sits: 2 digits for EUR, 0 for JPY, 3
for KWD. The value below is 19.99 EUR, and the same amount in JPY is 1999 yen:

```yaml
price:
  amount: 1999
  currency: EUR
```

A code with no minor unit (gold, XDR, the test code XTS) or no ISO 4217
assignment (BTC) is refused, and so is a price finer than its currency's
minor unit: 1.899 EUR a litre is a `decimal`. A code ISO withdraws stays
admitted (the Bulgarian lev, BGN, still records a 2025 receipt), because the
table of codes only grows. A `min` or `max` bounds the exact
number (`min: 0` refuses a refund of -2.50), and `pattern` and `values` are
refused on the declaration. A [filter](api.md#the-filter-grammar) compares
within one currency and an order compares the exact number. A
`displayTemplate` renders the value as `19.99 EUR`. The console edits it as an
amount beside a currency picker.

**Quantities.** A `quantity` value is a measured amount in a unit, and holds
three members: `value`, the exact digits written as a string, as a `decimal`
is (a bare JSON number is refused, and at most 1000 digits); `unit`, the id
of one of the repository's [unit records](units.md); and, only where the
property declares `comparator: true`, `comparator`, one of `<`, `<=`, `>=`
and `>`, which says the true value lies in that half-line. A lab's "below
0.5 ng/mL" is:

```yaml
result:
  value: "0.5"
  unit: ng/mL
  comparator: "<"
```

The stored unit is always the unit's id. A write may send the unit's `code`
or one of its `aliases` instead (`°C`, `degC`, `µg`, `mcg`, `bpm`, `kWh`,
`m³`), and the server stores the id: `°C` is stored as `Cel`, `bpm` as
`1/min`, `[lb_av]` as `lb`. A spelling no unit answers is refused. Units and
the conversions between them are records every repository holds and edits
([units](units.md)); a value converts and compares only within its unit's
linear component, the units that linear conversions join.

A property narrows what it admits:

```yaml
weight:
  type: quantity
  unit: kg                              # every value converts to kg
  units: [kg, lb]                       # optional: only these units
  min: {value: "0", unit: kg}           # optional bounds, themselves quantities
  max: {value: "700", unit: lb}
```

`unit` admits every unit that linear conversions join to it. `units`
narrows that to the listed units, `unit` always admitted; without `unit` it
admits exactly the listed units. With neither, a property admits any unit.
Each is a unit id or any spelling of one, and a declaration naming a spelling
no unit answers is refused when it is applied, as is a listed unit that does
not convert to `unit`. `min` and `max` compare exactly after converting the
value into the bound's unit; a bound reads the stated number, whatever
comparator the value carries. A value whose unit does not convert to a
bound's unit is refused, and so is a declaration listing a unit that does
not. `delta: true` reads every value as a difference, which converts by the
factor alone: a deviation of 0.3 `Cel` is 0.54 `degF`. A quantity takes no
`pattern` and no `values`. A property type may refine `quantity` with `unit`,
`units`, `delta` and `comparator` (`airtemperature`, `base: quantity`,
`unit: Cel`); its bounds are declared on the property that uses it, because a
property type's `min` and `max` are numbers.

What converts, and what never does, is the repository's data: the
[shipped units](units.md#the-shipped-units) keep apart energy and torque, a
count and a percent, NGSP and IFCC HbA1c, and `mg/dL` and `mmol/L`, and a
repository joins two units by writing a conversion. Conversion is exact
rational arithmetic: 155 `lb` is 70.30681735 kg to the last digit, and 1
`degF` is -155/9 `Cel`, a number with no finite decimal.

A [filter](api.md#the-filter-grammar) compares inside the operand's linear component,
and a bounded value matches a comparison only where the comparison holds for
every value its half-line admits. For a stored value of 5 in the operand's
unit:

| Stored | `lt 3` | `lt 5` | `lt 10` | `lte 5` | `eq 5` | `gt 3` | `gte 5` |
| ------ | ------ | ------ | ------- | ------- | ------ | ------ | ------- |
| `5`    | no     | no     | yes     | yes     | yes    | yes    | yes     |
| `<5`   | no     | yes    | yes     | yes     | no     | no     | no      |
| `<=5`  | no     | no     | yes     | yes     | no     | no     | no      |
| `>5`   | no     | no     | no      | no      | no     | yes    | yes     |
| `>=5`  | no     | no     | no      | no      | no     | yes    | yes     |

`in` is refused on a property that declares `comparator: true`, since no set
of values certainly holds a half-line. An order sorts by the value at its
linear component's root, and needs the property to declare `unit` or
`units`. A `displayTemplate` renders the value with the unit's `symbol`:
`72.5 kg`, `37 °C`, `<0.5 ng/mL`, `62 /min`. The console edits a quantity as
its digits beside a unit picker narrowed by `unit` and `units`, with a
comparator picker where the property declares one.

**Secrets.** A `secret` property stores a credential. Writes take a string
like any other property, but the material never lands in the record: the
engine moves it into the sealed store (encrypted with AES-256-GCM under the
repository's own DEK, which the host credential key wraps) and the record and
the changelog carry only an
opaque ref, so rotation deletes the old material instead of retiring it into
the immutable changelog. The deletion reaches the live store alone: a backup
taken while the old value was current still holds it
([what older backups keep](operations.md#a-rotated-or-deleted-secret-stays-in-older-backups)).
Every read, whatever the surface, returns the sentinel
`<redacted>`. Applying a document carrying the sentinel back leaves the
stored value alone, so a read-edit-apply round trip never wipes a
credential. A secret offers no filter operators and cannot be ordered by
(comparing against a redacted value would reconstruct it one probe at a
time), never indexes into [search](api.md#search), never
renders into a title, and a [record mapping](projection.md) may never read
one: a secret never leaves its record.

A `digest` shares the redaction but not the indirection, because the engine
itself must compare it in SQL: a one-way SHA-256 the server minted, stored
as the value. The `substrate.reamde.dev/core/token` kind stores its hash
this way ([users and tokens](auth.md)).

**Objects.** An `object` property declares its fields inline. This is how a
provider's kinds mirror what the upstream service actually sends. In the Google
[provider](bundles-catalog.md#google), a `contact` carries its postal addresses
in the People API's own shape (trimmed here to four of the fields):

```yaml
addresses:
  type: object
  repeated: true
  fields:
    formattedValue:
      type: string
    city:
      type: string
    countryCode:
      type: string
    metadata:
      type: object
      fields:
        primary:
          type: bool
```

A field is a scalar, a reference or another object, and it carries its own
`repeated:`/`keyed:` container. Nesting is bounded: a kind's own property is
level 1 and a field may sit at level 4 at most, so the guards that refuse a
narrowing declaration change can walk the whole shape. `json` is still the only
escape hatch, and it stays reserved for payloads whose shape we do not own —
a `secret`, a `digest`, a `blobref` and a state machine are each a whole
property and never a field.

`repeated: true` over an object holds a list of objects. Object properties
validate recursively on write and stay out of the filter grammar until a
consumer needs them.

**Keyed maps.** `keyed: true` is `repeated:`'s twin: the value is a map whose
KEYS are data and whose every value follows the rest of the declaration —
`{type: int, keyed: true}` is a map of ints, and a keyed object is a map of
that object. An optional `keyPattern:` is the contract the keys hold to,
`camel` (a property-name key) or `kindRef` (a bare or qualified kind
reference); absent, any non-empty key is admitted. A declaration is keyed or
repeated, never both, and a map whose values are themselves a map is not
declarable — flatten it, or make the inner level a repeated list of variants.
Like objects, keyed maps stay out of search and the filter grammar.

**References.** A `reference` is a typed pointer at another record, stored as a
property value: one record **path**, `<kind>/<id>`. It is the only link between
records
([decision record 0044](decisions/0044-a-reference-is-the-only-link-between-records.md)),
so everything one record says about another is a property, declared beside the
rest and written in `data.properties`. A trigger names its callable this way:

```yaml
callable:
  type: reference
  kind: any
```

The **pin** is `kind:` or `trait:`, and it says which records this property may
name. `kind: any`, and an absent pin, leave it unconstrained, and then the
value must carry an explicit kind. Which records a property may name is exactly
what a client needs to offer a picker. A declaration spelling `to:` is refused
naming the pin. **Any kind may be pinned**, a
[mapping's source kind included](projection.md#record-mappings)
([decision 0095](decisions/0095-a-reference-may-pin-a-mapping-source-kind.md)):
a pin at a mirror kind is satisfied by the value as written, which is how a
provider models its API's own relations. Outside that provider's own package,
pin the subject instead and let the hop do the work.

The stored and served value is ONE OBJECT, holding the referent's path under
the reserved key `ref`:

```yaml
provider:
  ref: substrate.reamde.dev/llm/provider/claude
```

That is the shape every read serves and every row stores, whether or not the
declaration carries link properties
([decision 0044](decisions/0044-a-reference-is-the-only-link-between-records.md)).
It is one shape so that a reference can gain an attribute without a response
changing shape: adding `properties:` adds a key beside `ref`, and nothing that
already reads the pointer moves.

**A bare path string is write-time shorthand.** `provider:
substrate.reamde.dev/llm/provider/claude` applies and is stored as the
object above, so a hand-written document stays short. Nothing serves the
shorthand back.

Against a concrete `kind:` pin a bare record id is accepted as the authored
short form too, and canonicalized to the full path on write, so `provider:
openai` stores as `{ref: substrate.reamde.dev/llm/provider/openai}`; under a
`trait:` pin, `kind: any` or no pin, a bare id names no kind and is refused. A
path that contradicts its pin is refused naming both ends.

Splitting a path back into its two halves needs no registry, because an
authority always carries a dot while a package and a kind name never do, and
every kind carries all three
([decision 0042](decisions/0042-every-kind-carries-an-authority.md),
[decision 0047](decisions/0047-a-kind-lives-in-a-package.md)): the kind is the
first three segments and the id is **everything after the kind** — slashes
included, since a declaration record's id is itself a kind reference
(`substrate.reamde.dev/core/kind/samples.substrate.reamde.dev/tasks/task` names one
record).

Validation checks the shape and that the referent **kind** exists. The referent
**record** need not exist, unless the declaration says `mustExist: true`, which
refuses a write whose target is absent. Existence, not liveness: a tombstoned
record still exists and may still be pointed at, so a delete that may yet be
undone does not invalidate the pointers into it.

A dangling `mustExist` target is a **value problem**, not a missing resource:
the write is refused `422 validation`, with one entry in `problemDetails` per
dangling pointer, addressed to the property that holds it (`props.assignee`,
`props.members[0]`) and listed beside every other problem the same write has.
A `404` is the answer to an addressed READ of a record that is not there.

`repeated: true` holds a list of references, ordered as authored and refusing a
duplicate target; `keyed: true` holds a map of them; and a reference is
admitted inside an object or a keyed map at any declared depth. The
[console](console.md) renders a reference as a link to the referent's detail
page.

**Data on the link.** A reference may declare `properties:`, a flat block of
scalars describing the link rather than either end. A person's membership of an
organization is the shipped example: the role and the start date belong to
neither the person nor the organization.

```yaml
memberOf:
  type: reference
  kind: samples.substrate.reamde.dev/people/organization
  repeated: true
  properties:
    role:
      type: string
    since:
      type: date
```

The link properties are the value's other keys, beside the `ref` every
reference already carries:

```yaml
memberOf:
  - ref: samples.substrate.reamde.dev/people/organization/acme
    role: staff engineer
    since: 2024-03-01
```

The shorthand works here too: a bare path normalizes to the object with every
link property absent, so re-writing a reference whose link data is all optional
needs no knowledge of the shape. Link properties are single scalars, optional or
required: no
objects, no state machines, no secrets, no nested references, and none on a
keyed reference.

**Ownership.** `onDelete: cascade` says the referent OWNS this record, so
collecting the referent tombstones everything that names it. Absent, a
reference detaches: the value stays, and it dangles once the referent is
purged. Cascade is declarable on a kind's own single-valued, top-level
reference, pinned or not: a repeated or keyed pointer names no single owner,
and a pointer nested in an object is a field of a value rather than the
record's own claim. A `trait:` pin is what lets a provider-agnostic kind own
any account: the mirror kinds pin their bundle's own `account` kind, and
`calendar`, `conversation` and `emailthread` pin the `accountconfig` trait
every account kind implements
([decision record 0034](decisions/0034-a-reference-may-pin-a-trait-not-only-a-kind.md)).

**Reading backwards.** Every reference answers in reverse, pinned or not:
the `referencing` filter arm of `GET /api/v1/records` lists the records
pointing at one, narrowable by the property name and, through `kinds`, the
source kind ([the API](api.md#who-points-at-a-record-referencing)). A
`subject: true` reference is the one a [record mapping](projection.md)
projects along, and the mapping is what puts it there: the source kind
declares nothing, and admitting the mapping synthesises the reference on it,
`managed: true`
([decision 0096](decisions/0096-a-mapping-synthesises-its-subject-slot.md)).

**Blob references.** A `blobref` names stored bytes by their digest. The bytes
live in the repository's content-addressed blob store
(`PUT /api/v1/blobs`, `GET /api/v1/blobs/{digest}`), and their metadata is an
ordinary `substrate.reamde.dev/core/blob` record whose id **is** the digest, so the same
bytes always mint the same blob. A read resolves the ref to
`{digest, name, mediaType, size, status}`, never to the bytes inline. A write
accepts that same object and uses only its `digest`, so a document read with
`get -o yaml` applies back unchanged while the attachment's manifest exists;
the other keys are the manifest's own, and writing them changes nothing. A
digest whose manifest is gone reads as the bare `{digest}` and is refused on
write as before (`blob … is unknown`). The manifest is always a record in
Postgres; the BYTES sit in the repository's directory under the data root,
and the archive holds a copy of them
([the blob store](operations.md#the-blob-store)).

A blob's `name` and `mediaType` are both **optional and descriptive**. The
upload says them — the name as `?name=` or a `Content-Disposition` filename,
the type as the `Content-Type` header — and neither takes part in dedup,
because the digest is the identity: the same bytes uploaded again under
another name are the same blob, still carrying the first name. A name is a
filename, never a path; one with a separator in it is refused. The read hands
both back, as `Content-Type` and a `Content-Disposition` filename.

### Pictures and files in text

A `markdown` value names a stored blob by its record's address: a picture as
`![The harbour at dusk](substrate://substrate.reamde.dev/core/blob/blob-sha256-…)`
and any other file as `[ferry-tickets.pdf](…)` with the same address
([0369](decisions/0369-text-names-a-stored-file-by-its-blob-address-and-that-keeps-the-file.md)).
The address names no server and no repository, so the text works unchanged
after an export, an import, an `apply` or a rename, and a Markdown reader that
does not know it shows the description or the file's name.

The server counts the address as a use of the blob, as it does a `blobref`:
the blob is kept, an app that reads the record reads the blob
([apps](apps.md#use-the-token)), and
`{"referencing": {"ref": "substrate.reamde.dev/core/blob/<digest>"}}` lists
the records whose text names it. It looks for the address alone, so one inside
a code block counts too. A `blobref` that names an unknown blob is refused; a
text that does is stored.

### Your own property types

A custom property type is a **refinement** of a
base type plus validations, declared as a `propertytype` manifest and local to
its package: a kind resolves the name inside its own package and nowhere else.
A library package would define one for ISBNs like this:

```yaml
kind: substrate.reamde.dev/core/propertytype
metadata:
  id: library.example.com/catalog/isbn
data:
  authority: library.example.com
  package: catalog
  description: "ISBN-10 or ISBN-13, normalized and hyphen-free"
  base: string
  pattern: "^(97[89])?[0-9]{9}[0-9X]$"
```

Because the declaration is a record, clients can query what `isbn`
validates.

**Search coverage.** Full-text search covers the title and every string-family
property by default; a property may additionally declare `embed: true` to opt
into the semantic pipeline. Both are covered in
[search](api.md#search).

## Traits

Some properties mean the same thing on every kind that carries them:
"when does this sit on the timeline" is one question whether the record is a
calendar event, an email, or a task. A **trait** declares such a set of
properties once, as a `trait` manifest, and any kind binds it with one line.
Binding gives the kind the trait's properties, their indexes, and a place in
every `implements` query over the trait.

The one worked example is `temporal`, shipped in core:

```yaml
kind: substrate.reamde.dev/core/trait
metadata:
  id: substrate.reamde.dev/core/temporal
data:
  authority: substrate.reamde.dev
  package: core
  oneOf:
    - name: point
      properties:
        at: datetime
    - name: range
      properties:
        at: datetime
        endsAt: datetime
```

`oneOf` is an ordered **list**, and each variant names itself: a `point` in
time, or a `range` with an end. A variant's `properties` is a map from name to
datatype, exactly as a plain trait's is; the variants themselves are a list
because two data-keyed levels in a row are not declarable: a path into them
would not say which level it addressed.
A calendar event spans time, so its kind binds the range variant under
`traits:`:

```yaml
traits:
  - substrate.reamde.dev/core/temporal(range)
```

and with that one line the kind carries `at` and `endsAt`, indexed, and
answers `implements: temporal`, so "everything on the timeline this week,
whatever its kind" is one query.

A binding may also rename where the trait's property lands. A task's moment
on the timeline is its due date, so the shipped task kind binds:

```yaml
traits:
  - "substrate.reamde.dev/core/temporal(point: dueAt)"
```

which is the point variant with its `at` property carried under the name
`dueAt`. The trait's own document never mentions `dueAt`: the name exists
only through this remap, so a kind that wants the column binds exactly this
line, and writing `dueAt` to a kind without it is refused with the line
quoted. (Temporal properties are the substrate's one "hot" trait: they map
onto dedicated storage columns, which is why the trait lives in core.)

**Repeating things.** Two more core traits sit beside `temporal`, and both
expect it on the same kind. A kind binding **`recurring`** declares
`recurrence` (an RFC 5545 rule), `rdates` and `exdates` (instants the rule
adds and skips) and `timezone`; a record with a rule is a **series**, and
its bound temporal slot is the rule's `DTSTART`, the first occurrence. A kind
binding **`override`** declares `recurrenceOf` (a reference at the series)
and `originalAt` (the slot it replaces); a record with them is an
**override**, one occurrence of a series that was moved or edited, iCalendar's
`RECURRENCE-ID`. The substrate stores the rule and never expands it into
rows ([decision 0039](decisions/0039-the-substrate-stores-a-recurrence-rule-and-never-expands-it.md));
what it does instead is compute, inside the one read that already answers
"what is on my timeline": a records list whose filter bounds `at` on both
ends is a [window read](api.md#the-window-read), and it answers with the rows
in the window and every series' occurrences beside them, minus `exdates` and
minus the slots overrides claim
([decision 0081](decisions/0081-the-window-read-computes-occurrences-and-recurring-is-core.md)).
Cancelling one occurrence is adding its slot to `exdates`; moving or editing
one is writing an override, and on a kind that binds both traits the
computed envelope the read serves is already that override, ready to be put
back at its own id. A kind may bind both (a medication schedule or a
repeating task holds its own overrides) or one (a provider mirror splits
them: its series' envelopes are read-only, its exceptions are rows of
another kind).

**Bundle traits.** A few traits are more than shared properties: the host
recognizes them by identity and builds behavior on top. These are how a
[bundle](bundles.md) declares the pieces the substrate's OAuth
facility and lifecycle machinery need to see. Three ship in core:

- **`accountconfig`** is a **Connection** kind. Binding it gives the kind
  `tokenRef` (a secret), `tokenStatus`, and `grantedScopes` (a plain string
  in the trait; the provider kinds redeclare it `repeated`), the properties
  the OAuth facility owns and writes as a provider account connects and
  syncs.
- **`oauth2`** carries the OAuth client credentials, `clientId` and a
  secret-typed `clientSecret`, for a bundle that speaks OAuth.
- **`sync`** is the synchronization a function drives on a Connection: its
  state, its last run, the owner's request for the next one, its progress
  and its streams, twelve properties the sync function writes through its
  effects and the trigger dispatcher stamps around a delivery
  ([0085](decisions/0085-a-sync-is-a-core-trait-the-dispatcher-stamps.md)).
  [Bundles](bundles.md#connections) has the worked example.

Binding one is the same single line as `temporal`, without a variant. A
provider account kind declares:

```yaml
traits:
  - substrate.reamde.dev/core/accountconfig
```

Because implementing a trait is queryable, a client can page every record of
a trait (`GET /api/v1/records?filter={"implements": …}`), which is how the
console lists every provider's `accountconfig` accounts.
[Bundles](bundles.md) puts these three interfaces to work, and
[traits and interfaces](traits.md) is the worked tour: declaring a trait of
your own, and every query surface binding unlocks.

**Observed values.** Core's `observed` trait marks a kind whose records hold
measured values, one per record (`observed(single)`) or many over a fixed
period (`observed(packed)`). The substrate holds every write of such a kind to
the rules its property list cannot state and computes a packed record's
`stats`; [observations](observations.md) has the rules and the seeded kinds
that bind it.

## Validation and state machines

The substrate has no verb endpoints: no "complete", no "accept", no "close".
Every behavior is a declaration checked on write.

Properties are validated on every write against the kind's declaration, and
unknown ones are rejected: a write naming a property the kind does not declare
fails whole, with the error naming the property. Whatever a property's type,
it is filterable exactly as declared (**filterable, indexed, and declared are
the same set**), so you cannot write a slow query, only extend the vocabulary.
(Vocabulary documents pass through admission of their own;
[vocabulary as records](vocabulary.md) covers that side.)

A `patch` removes a property by naming it with a `null` value, which is why a
stored property never holds `null`: a null always means delete. A property's
value replaces whole, and the [API page](api.md#the-canonical-envelope) pins
the rest of the patch rules (merge depth, status codes, strict decoding).

A `state` property declares a state machine in place: its `states`, its
`initial` state, and its `transitions`, as the task's `status` above shows.
The state property is the entire behavioral seam. Completing a task is a
`patch` setting `status: done`; the declaration checks the transition is
legal and stamps `completedAt` for you. Illegal moves are rejected, so a
state can never be corrupted by an eager writer. The rules, each one
mechanical:

- **Creations are born in the declared `initial` state.** A creating write
  may name any declared state instead (a provider mirroring an item already
  done upstream starts it there); an undeclared state name is refused.
- **A record that predates the machine is entered at admission.** Declaring a
  `state` property on a kind that already holds records writes the machine's
  `initial` state onto every one of them, in the transaction that admits the
  declaration and as ordinary record writes, counted on the
  [conversion plan](vocabulary.md#vocabulary-evolution-and-the-dialect-contract)
  as its own `enter` step
  ([0082](decisions/0082-a-record-meets-a-new-state-machine-in-its-initial-state.md)).
  A record holding no state for a declared machine is therefore a bug and
  never a position: no declared transition leaves it, and the guard refuses
  every move out of it.
- **Transitions travel only as `patch`.** A `put` that would move a state is
  refused ("patch does transitions"), so re-applying a document you read can
  never accidentally complete a task.
- **A patch naming the current state is a no-op**, never an illegal
  transition. This is what lets a [function](functions.md) re-assert `done`
  on every delivery without churning: the re-assertion appends no changelog entry.
- **Stamps record the moment of a transition.** `completedAt: now` writes the
  transition time into a single-valued `datetime` property. The kind may declare
  that property itself, as the shipped `task` declares `completedAt`; a stamp
  target left undeclared is auto-declared as a datetime, so older declarations
  keep loading.
- **Transitions carry no guards**: any actor may perform any declared
  transition. What a transition may additionally do is declared too: an
  `onEnter` effect runs in the same transaction, which is how
  [accepting a merge request](projection.md#merge-requests) performs the
  merge.
- **States are never recomputed.** A state moves through its declared
  transitions or not at all, so no amount of [syncing](projection.md) can
  quietly complete a task.
- **A state cannot be removed out from under its records.** Re-declaring the
  machine without a state some record still occupies is refused with the
  count, like every narrowing vocabulary change
  ([vocabulary evolution](vocabulary.md#vocabulary-evolution-and-the-dialect-contract)).
  Dropping the whole state property is allowed: it removes the state from
  every record, as a lossy step the apply runs only when you confirm it
  ([backfilling and remapping](vocabulary.md#backfilling-and-remapping)).

## The server-owned status

The envelope's `status` block is server-set and ignored on input:
`version`, `kindVersion`, `createdAt`, `updatedAt`, `deletedAt` and
`finalizers` on a tombstone, `formerIds` after a merge, and per-property
provenance ([managed properties](projection.md#managed-properties)).
`version` counts the record's edits; `kindVersion` is the version of the
kind's declaration (its own, else its package's) that validated the record's
data at the write that last moved it, absent on a record not written since
the stamp existed
([0060](decisions/0060-a-record-carries-the-kind-version-that-last-wrote-it.md)).
Two consequences:

- A document you `get`, edit, and `apply` back means exactly what it looks
  like; the `status` you carried along is ignored.
- **Optimistic concurrency** is one field: a write may assert
  `metadata.ifVersion` (`ifVersion` in a REST body, and the `ifVersion` query
  parameter on a `DELETE`) with the version it read, and a mismatch is a
  conflict, so the caller re-reads and retries instead of overwriting a write
  it never saw.

Refused writes come back as one error shape with one code each: `validation`
for a rejected property, `conflict` for a version mismatch, `guard` for an
illegal transition. [The API](api.md#errors) has the full table.

Next: [vocabulary as records](vocabulary.md), how these declarations reach the
repository and evolve without breaking the data underneath them.
