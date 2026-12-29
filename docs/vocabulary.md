# Vocabulary as records

Vocabulary is data. Every vocabulary element is a manifest, a document in the same
[envelope](data-model.md#the-envelope) as everything else, and every
declaration is an ordinary record in the repository's own changelog, readable
through the same collections as data. "What does the vocabulary say" is a query,
not a file read.

## The declarable kinds

Nine kinds declare everything:

| Kind                           | Declares                                              | Taught on                                         |
| ------------------------------ | ----------------------------------------------------- | ------------------------------------------------- |
| `substrate.reamde.dev/core/authority`     | one authority: the DNS name packages publish under    | [Data model](data-model.md#kinds-and-references) |
| `substrate.reamde.dev/core/package`       | one package: the set of kinds one authority versions together, and its version | [Data model](data-model.md#kinds-and-references) |
| `substrate.reamde.dev/core/kind`          | one kind: the properties its records carry            | [Data model](data-model.md#kinds-and-references) |
| `substrate.reamde.dev/core/propertytype`  | one custom property type: a refinement of a base type | [Data model](data-model.md#property-types)       |
| `substrate.reamde.dev/core/trait`         | one trait, bound by kinds                             | [Data model](data-model.md#traits)               |
| `substrate.reamde.dev/core/recordmapping` | how a source record's properties reach its subject    | [Projection](projection.md)                      |
| `substrate.reamde.dev/core/function`      | one pure callable in Python                           | [Functions](functions.md)                        |
| `substrate.reamde.dev/core/agent`         | one callable whose body is an LLM loop                | [Agents](agents.md)                              |
| `substrate.reamde.dev/core/bundle`        | one bundle: the closure it installs as a unit      | [Bundles](bundles.md)                      |

A manifest wears the same four-key [envelope](data-model.md#the-envelope) as
any record. Its `kind:` is one of the nine above, always a core kind whatever
package the document declares into, and any other envelope key is a load
error. `substrate.reamde.dev/core/actor` was a tenth until vocabulary
dialect 4: an actor is now a record the substrate writes for everything that
acts ([actors](api.md#actors)), and a package that ships an actor document is
refused at load.

A declaration's id is its declared name. For a `kind` that name is the
kind reference, and it must equal
`<data.authority>/<data.package>/<data.names.singular>`: a manifest that spells
them differently is a load error, never a silent rename. A `propertytype`,
`trait`, `recordmapping`, `function` and `agent` take the same
`<authority>/<package>/<name>` form. A `package`'s id is
`<authority>/<package>`, and a `bundle`'s id is the package it owns
(`providers.substrate.reamde.dev/google`). An `authority` document's id is the
DNS name itself.

An authority is a DNS name, or `~`, the repository's **local namespace**
([decision 0259](decisions/0259-a-repositorys-own-kinds-live-in-the-local-namespace.md)). The packages a
repository declares itself and the samples it adds live there, so a kind it
declares is `~/garden/plant`, its package `~/garden` and its
`data.authority` `~`, whatever the repository is called. `~` is the one
authority without a dot and the one short form a kind reference has. A
document may spell it with the repository's full name instead
(`ada.example.com/garden/plant`), and admission folds that into `~`; every
read says `~`. Its hands carry `~` as their package does
(`bundle:~:garden`), so their actor records are the same whatever the
repository is called. In YAML, quote a bare `~`
(`authority: "~"`), which unquoted is null; `~/garden/plant` needs no
quotes.

The closure header, a package, is seven lines:

```yaml
kind: substrate.reamde.dev/core/package
metadata:
  id: samples.substrate.reamde.dev/tasks
data:
  authority: samples.substrate.reamde.dev
  package: tasks
  version: 1
```

A header's keys are a closed set. `authority` and `package` repeat the id and
must agree with it, and `version` is the closure's version. Five more are
optional: `description`; `retired`, the kind names the package has spent
([retiring a name](#retiring-a-name)); `stability`, the label the package
states for its kinds, one of `stable`, `beta` and `experimental`
([the reserved keys](#the-reserved-keys)); `interface`, the function
interface its code is written against
([functions](functions.md#the-interface)); and `dialect`, the vocabulary
dialect it needs
([the dialect](#vocabulary-evolution-and-the-dialect-contract)).

Each declarable kind has a collection under `substrate.reamde.dev/core`, named
for the kind. A declaration is read there like any other record, and listed
through `GET /api/v1/records` with its kind in `filter.kinds`. A
declaration's id is the one id form that carries a `/`, which is legal in a
URI path segment only percent-encoded, so a REST path spells it `%2F` and the
API decodes it once:

```http
GET /api/v1/substrate.reamde.dev/core/kind/samples.substrate.reamde.dev%2Ftasks%2Ftask
```

## How the vocabulary reaches a repository

The binary's embedded tree is a seed, not a package. A declaration is a
record in the repository's own changelog, and there are exactly three ways one gets
there, each an ordinary changelog entry attributed to the hand that wrote it and
auditable in the [changelog](changelog.md):

- **The seed, once, at creation.** Creating a repository writes the binary's
  shipped vocabulary, the `substrate.reamde.dev` authority (`core`, `llm` and
  `console`),
  into the new repository's changelog as ordinary record entries, by the
  core package's [actor](api.md#actors), in the same transaction as the
  repository itself. The
  provider closures embedded beside it are the catalog, not the seed, and the
  LLM sample is copied in the same creation
  ([getting started](getting-started.md#registration)). After that the tree
  has no standing over that repository: nothing
  re-projects it at open, and nothing is ever pruned. A shipped package the
  tree stops declaring stays in every repository that already holds it.
- **The boot-time upgrade, at the first open under a new binary.** Every
  declaration carries a `version`, its package's unless the declaration
  overrides it. The first open of a repository in a process diffs
  the binary's shipped declarations against the stored ones and appends the
  difference as explicit entries by the `system` actor: one transaction
  per repository, convergent and idempotent, so an unchanged tree writes
  nothing at all. Only same-or-newer wins, never a downgrade and never a
  prune, and a repository nobody opens is never touched. A version is an
  incremental integer, ordered as plain integers; 0 is the absent version
  and orders below everything. A package whose stored rows belong to
  somebody else here is skipped whole: the upgrade never seizes a name it
  does not already own. The transaction re-derives no stored record's
  indexes: a kind whose reference sites or `fts` flags moved has the rows
  that carry a moved property re-derived behind the open
  ([operations](operations.md#what-happens-at-boot)), as the search index
  is when its rules change. An apply and a provider upgrade leave the
  search index of those rows to the same pass, behind their commit
  ([admission](#admission)). The conversions a shipped declaration declares
  (below) still rewrite the records they name inside it.
- **An install, which is a copy.** Installing a bundle writes that
  bundle's manifests into the repository's changelog by the package's own
  actor ([Bundles](bundles.md)). The shipped catalog is a source, never a
  package, and nothing on the serving path reads it.

**A package row names who declared it.** The write that creates a
`package` row stamps the managed `declaredBy` property with a reference to
that write's [actor record](api.md#actors): the core package's for a seeded
package, the package's own for a catalog add, the system's for a shipped
package a boot upgrade adds to an existing repository, the person's for a
hand apply through any client, and a function's or an agent's for a
callable. Every later apply, upgrade or add leaves it alone, so it names the
first declarer, and no
document may write it. A package created before the stamp existed carries none
([0109](decisions/0109-a-package-row-names-the-actor-that-declared-it.md)).
The package's record read (`GET
/api/v1/substrate.reamde.dev/core/package/<authority>%2F<package>`) returns it
in `properties`.

Install and apply are one path. `POST …/vocabulary/apply` with
`{"documents": […]}` is the batch verb, the same closure an install applies,
and where `substratectl apply` routes any vocabulary documents it is given. A generic
PUT, PATCH, or DELETE of a vocabulary record is a batch of one. On every one
of these paths the engine maintains the `version` itself: an incoming value is
honored only when it moves past the stored one, a changed definition lands at
stored+1, an unchanged one keeps its stored version, and a changed or deleted
declaration that cannot carry a version of its own (a trait, a function)
moves its package's forward instead, so nobody bumps by hand.

**A mapping whose provider is absent refuses the batch, unless the request
asks to hold it.** A `recordmapping` resolves its `from` kind at admission, so
one mapping onto a provider this repository does not have takes the whole batch
down. With `"holdWaitingMappings": true` in the body (`substratectl apply
--hold-waiting-mappings`), the door holds back each suggested mapping (onto the
declaring package's own kind from another package's kind) whose source kind
neither the repository nor the batch declares, prunes its `installs:` entry,
commits the rest, and names what it held
([decision 0106](decisions/0106-the-apply-door-holds-back-a-mapping-whose-provider-is-absent.md)):

```http
POST /api/v1/vocabulary/apply
{"documents": […], "holdWaitingMappings": true}

→ 200 {"records": […],
       "heldMappings": [
         {"id": "~/people/slackuserperson",
          "from": "providers.substrate.reamde.dev/slack/user",
          "to": "~/people/person",
          "package": "providers.substrate.reamde.dev/slack",
          "state": "waiting"}]}
```

Nothing is stored for a held mapping: it lands on the first apply of the same
documents after its provider is installed. Only an ABSENT source is held: a
mapping whose source kind is present and does not fit it (`blocked` in the
catalog, which drops it) still refuses the batch, naming the problem. `POST
…/vocabulary/plan` takes the same key, so the preview is of the batch the apply
commits; the plan response does not list the held mappings.

**The package chokepoint** decides who may write a declaration, which is what
a package is for. Shipped vocabulary, a package whose stored rows say
`source: builtin`, is writable only through a substrate path: the seed, an
upgrade, an install, which is what the `system` actor and a package's own
actor write. A generic API write into one is `forbidden`, and no request
writes as either: a request's actor is the person or an app.

A **published** package is refused on the same terms. Adding one from the
catalog (a provider such as
`providers.substrate.reamde.dev/google`, or a catalogue such as
`substrate.reamde.dev/labs`) writes `source: published` on its package row and
its declarations,
and afterwards a `POST …/vocabulary/apply` naming that package is `403`,
whoever holds the token. The publisher ships each change with a version bump
and the [upgrade preview](bundles.md#install-and-lifecycle) offers it; the
RECORDS of a provider's kinds are the repository's as usual, and so is every
lifecycle verb on its bundle
([decision 0048](decisions/0048-providers-are-published-samples-are-copied.md)).

Everything else, the kinds the repository declares itself and the sample
packages it added, is the user's to write.

**A token creates a new package only in `~`**
([decision 0210](decisions/0210-a-token-declares-new-packages-only-under-its-repositorys-authority.md),
[decision 0259](decisions/0259-a-repositorys-own-kinds-live-in-the-local-namespace.md)), the repository's
full name folded into it first. Every other authority reaches a repository from
the binary: the seed, the boot upgrade, or a catalog add,
which copies a sample's closure into `~` anyway. A `POST
…/vocabulary/apply` (or `substratectl apply -f`) that would create a package
under any other authority is `403`, whoever writes it: the owner's doors, an
app, an agent or a function. The refusal names `substratectl add
<package>` and `POST /api/v1/catalog/{id}/add`, the route that brings a
provider or a catalogue. A package the repository already holds under another
authority keeps the rules above: an `installed` copy applied by hand before
this rule stays editable, and adding it again promotes it to `published`.

Opening a repository rebuilds its registry from the stored declaration
records, shipped, published and installed alike, each carrying the source its
rows record. Nothing consults the embedded tree, and a repository whose rows hold
no vocabulary at all refuses to open rather than serving a substrate in which
nothing resolves.

## When an index exists

`indices:` says which orders and filters of a kind are worth an index. Beside
them the engine adds one index per single (neither `repeated` nor `keyed`)
reference property, on the path it points at, so ordering by a pointer never
needs an entry.

**A declaration builds none of them.** Every filter and order works from the
moment the kind is there, and answers the same with an index as without one.
The server builds a kind's indexes in the background once a repository holds
2,000 records of it, which it looks at every 5 minutes and after each apply,
and drops them when no repository holds 1,000 any more. Records in the trash
count until they are purged. The kinds a release ships follow the same rule.
Below the limit a read goes through the kind's own records, and takes longer
the larger they are: about 2 ms for 2,000 records of ordinary size, 17 ms where
each holds 8 KB of text, 60 ms for 950 records of 128 KB
([decision 0391](decisions/0391-an-index-exists-while-its-kind-holds-enough-records-and-no-declaration-waits-for-one.md)).

**An index takes values of up to about 2,700 bytes.** While it stands, a write
of a longer value to an indexed property is refused. Before it is built nothing
refuses one, and a kind that holds one gets no index until the value is
shorter; every read goes on without it. So index short properties, such as a
name or a date, and not a text or an address of any length.

`substratectl indexes` says which of your kinds' indexes are still to be built,
what a build waits for and which could not be built. It reads
`GET /api/v1/vocabulary/progress`, which only an admin's token may, and whose
answer leaves out what there is nothing of:

| Field | What it says |
| ----- | ------------ |
| `apply.step`, `apply.startedAt` | what the vocabulary batch under way does, in words, and since when it runs |
| `apply.waitingFor` | the transaction the batch waits for |
| `indexes.pending`, `indexes.kinds` | how many indexes your records are worth and the database lacks, counted when you ask, and for which kinds |
| `indexes.building` | the index being built now: its `number` `of` how many in this pass over all repositories, `startedAt`, `waitingFor`, and its `kind` where that is one of yours |
| `indexes.failed` | each index of yours the server could not build: `kind`, `properties`, `reason`, and `retryAt`, which is absent where the declaration itself is at fault |

A `waitingFor` names the oldest transaction in the way by its connection's
`application`, says `since` when it is open where the server may see that, and
`writes: true` where it is a write.

## Admission

An apply, a generic vocabulary write, and an install all pass the same
admission: **the loader is the validator.** Not a separate validation package, not a
webhook: the rules live where the manifest is parsed. A batch is **one
transaction, every document admitted or none** (a refusal carries the full
problem list), and a committed batch is active immediately, no restart
anywhere. A candidate registry is built and compiled whole, closure
resolution and CEL guards and templates included, before the write transaction opens, so a broken closure fails the
batch rather than half-loading. Inside the transaction every write is held to
that candidate, the closure's own data documents included, so a closure may
ship a record, a reference, a mapping source or a trigger of a kind or callable
it declares in the same batch. An `indices:` entry the engine cannot build
refuses the batch with nothing landed; the index itself is built later, if at
all ([when an index exists](#when-an-index-exists)).
One per-repository mutex serializes vocabulary writes
against each other, and a registry-dependency lock orders them against data
writes: a data write holds it shared from kind resolution to commit, an apply
holds it exclusive, so no write lands a value against a declaration the apply
is replacing. The committed registry publishes after the commit and before
watchers are signaled, so a watcher woken by a kind's entry resolves the kind.

A batch that moves a kind's reference sites or `fts` flags (an apply, an
install, a provider upgrade) re-derives the indexes of the stored rows that
carry a property whose declaration moved, since every other row derives the
same indexes under either declaration. Every row of the kind re-derives
instead where the change reaches all of them: the kind is declared on one
side of the batch only (new, or dropped, as an uninstall drops a parked
package's kinds), the order of its indexed properties moves, or its rows belong to a package that does not parse. The
refs rows are re-derived inside the transaction, so a reverse read is
current when the batch answers. The search index is re-derived after the
commit, by the background pass the boot upgrade uses
([operations](operations.md#what-happens-at-boot)), so the batch does not
hold the registry lock for it. Until the pass reaches a row, a search
answers for the declaration the batch replaced; a row written after the
commit is indexed under the new one.

The loader's rules are hard errors, never warnings. The load-bearing ones:

- **Casing is one rule.** Every declared name and system key is camelCase
  with initialisms uppercase (`displayTemplate`, `oneOf`, `ifVersion`,
  `onEnter`, `endsAt`). Snake spellings are errors, not aliases. A kind name
  and a package name stay `[a-z][a-z0-9]*`; an authority stays a dotted
  lowercase DNS name; enum and state values stay lowercase words.
- **Reserved property names.** `title`, `at`, `endsAt` and `dueAt` are the
  four properties every record already carries, each with its own storage
  column; redeclaring one is a load error naming the built-in. The temporal
  three arrive through the `temporal` trait. `body` is not reserved: it is an
  ordinary property, declared with any type, as any other name is
  ([decision record 0273](decisions/0273-body-is-an-ordinary-property-and-no-property-name-is-stored-apart.md)).
  The built-in `title` is not a
  kind's display storage either: a kind that has a heading declares its own
  property for it (`name`, `summary`, `subject`) and renders the title with a
  `displayTemplate`, which is what the engine writes into the column. On a
  kind that declares one, a written `title` is IGNORED rather than refused, so
  a writer that means the heading writes the declared property
  ([decision record 0016](decisions/0016-a-kind-titles-itself-from-a-declared-property.md)).
- **A `displayTemplate` is literal text and tokens**, and a token is a
  pipe-separated list of alternatives, the FIRST ONE THAT RENDERS SOMETHING
  winning (`{displayName|name|id}`). An alternative is one of five things: a
  property of the kind (`{name}`, and a reference property renders its
  referents' titles, comma-joined); a dotted hop (`{author.name}` one property
  of the record a reference names, `{name.displayName}` one field of an object
  property); a LIST HEAD (`{names[].displayName}` the first entry's field of a
  repeated object, `{assignees[].login}` the first referent's property of a
  repeated reference, `{emails[]}` the first value of a repeated scalar); one
  of the derived tokens `{snippet}` (the opening of the record's longest text),
  `{localName}` and `{id}`; or one of the
  column-backed names every record carries (`{title}`, `{at}`, `{endsAt}`,
  `{dueAt}`). `{localName}` and `{id}` yield to a real property of that name.
  `{snippet}` never does, so it means the same on every kind, and a kind that
  declares a `snippet` of its own reads it as `{.snippet}`, a spelling the
  loader refuses on any other name. `[]` is a SUFFIX on the head and never a
  subscript — `{names[0].displayName}` is refused, because an index promises an
  order a provider array does not have — and the entry taken is the first that
  renders anything, so an entry missing the field does not title a record with
  nothing. An empty list, an absent property, a value of whitespace alone and a
  missing referent all render nothing and hand the next alternative its turn,
  which is what lets a mirror whose provider sends arrays title itself
  ([decision record 0086](decisions/0086-the-head-of-a-repeated-source-is-spelled-with-brackets.md)).
  A state property renders the state the record is in (`{status}` is `open`),
  and an instant renders as the RFC 3339 value a read returns, though both
  live outside the record's other properties.
  Every token is checked against the kind's own declarations at load, so a typo
  fails on the manifest and not as an empty title: a `[]` head that is not
  repeated is refused naming the plain spelling, and a sensitive property never
  renders into a title at all. A dotted token over a repeated object
  (`{names.displayName}`) still loads and renders nothing;
  `{names[].displayName}` is the spelling that reads it.
- **Unknown keys anywhere in `data` are refused**, so a typo cannot be
  silently ignored.
- **Mapping constraints**: a `recordmapping` is declared by the package that
  owns its `to` kind, and by no other
  ([decision record 0049](decisions/0049-the-owner-of-a-mappings-target-declares-it.md));
  `from` may name a kind in any package, and it resolves at install. At most
  one mapping per (`from` kind, `property`) pair and one per (`from` kind, `to`
  kind), so one mirror kind reaches two subject kinds through two references
  and never one kind twice. Its `property` NAMES A REFERENCE THE MAPPING OWNS:
  the from-kind declares nothing, and admitting the mapping synthesises the
  slot on it, single, `mustExist: true`, never cascading, pinned at the
  mapping's `to` and `managed: true`
  ([decision record 0096](decisions/0096-a-mapping-synthesises-its-subject-slot.md)).
  A name the from-kind declares for itself is a collision and refuses the
  mapping; a `subject: true` reference it already declares is adopted, pin and
  marker stamped, which is what keeps a bundle written before the rule
  loading. A mapping's `to` kind
  may not itself be any mapping's `from` (bipartite, one level). Every `map`
  path type-checks against both declared kinds at load, so a disagreement
  fails on the manifest that caused it, never on the first sync that hits it.
  A rule's `merge:` is what the two ends' repetitions are held to: `union`
  needs a repeated target, `first` takes the head of a repeated source into a
  single-valued one, and under neither the two ends must agree
  ([projection](projection.md#record-mappings) has the behaviour).
- **States**: `type: state` requires `states` and `transitions`; `initial` is
  a single declared state; every `from`/`to` is a declared state. A stamp
  target declared in `properties` must be a single-valued `datetime`; one
  left undeclared is auto-declared as that, so declarations written before
  targets were declarable keep loading. Transitions carry no guard.
- **Enum values are an ordered list**, each entry either a bare value
  (`values: [off, hourly, daily]`) or a `{value, label}` mapping. Declaration
  order is render order, and validation reads the value alone.
- **A kind may declare its display label**, both forms, for a kind whose
  name reads wrong to a person (`conversation` is what Slack calls a
  channel). `label:` is a mapping of `singular` and `plural`, both required
  when the block is present, each a trimmed single-line caption of at most 80
  characters:

  ```yaml
  names:
    singular: conversation
  label:
    singular: Channel
    plural: Channels
  ```

  The vocabulary read carries it as `label` beside `description`, absent
  when the kind declares none. It is display text: the collection segment is
  still the kind's name, and no route, filter, reference or grant reads it
  ([decision record 0117](decisions/0117-a-kind-may-declare-its-display-label.md)).

Three guardrails worth knowing:

- **Deleting a kind with live records is refused**, with the count, inside
  the same transaction. Cascade is never a default, and a dropped kind's
  history orphans by design and stays readable. The name is free to be
  declared again unless the package [retires it](#retiring-a-name).
- **Narrowing a kind that has live records is refused**, with the count. The
  next section is the contract.
- **Shipped vocabulary refuses a generic API write**; the repository's own
  kinds and its installed bundles are what change through the API.

The seed, the boot-time upgrade and the open-time rebuild are not admission:
a shipped change lands with the binary, and quarantine is the backstop for a
stored closure the binary no longer accepts.

## Vocabulary evolution and the dialect contract

The vocabulary changes over the life of a repository, and v1 fixes how, so a binary
upgrade or a bundle upgrade can never silently corrupt data already written
against the old shape. The contract has three parts.

**The vocabulary dialect.** The dialect is the number of the declaration
format a server reads: the closed key sets of every declaration document
([decision 0268](decisions/0268-a-new-declaration-key-raises-the-dialect-and-a-package-states-the-dialect-it-needs.md),
which amends [0020](decisions/0020-dialect-keys-are-reserved-not-tolerated.md)).
It is 10 today. A server refuses a document carrying a key it does not know,
so every key added to a declaration, removed from one or moved between two
raises the number, in the release that admits it. Dialect 10 added `line`
on a function and an agent declaration
([0381](decisions/0381-a-tool-declares-how-a-call-of-it-reads-and-the-engine-writes-the-line.md));
dialect 6 added
`retention` on a kind and a package header
([0282](decisions/0282-a-kind-declares-how-long-its-history-is-kept-and-a-repository-may-override-it.md));
dialect 5 made a property's `writer:` name types of actor
([0290](decisions/0290-a-propertys-writer-names-types-of-actor.md)), so
every `writer:` a package carries needs it;
dialect 4 took the actor document out, so a package declares no actor
([0270](decisions/0270-every-hand-that-writes-is-an-actor-record.md));
dialect 3 added the package
header's `stability`, `interface` and `dialect`; dialect 2 marked the seeded
closure that brought `oneOf` reference properties and the `quantity` type.
`internal/vocabulary/testdata/dialect.golden.json` records every key set
under the number it was admitted at: a test refuses a key set that moved
under an unchanged number, and a closed check written inline instead of
through a registered set in either of the two shapes one takes: a key a
loop ranges over compared with `!=` to a word, in either order, or switched
over with a word among its cases and a `default` for the rest. It does not
see a check written with `==` alone, or a key read by name without a loop,
which review holds. `mise run dialect:check` holds the same against the base
branch. Each key that arrived after dialect 2 is listed beside the dialect
it arrived in (`keyIntroducedAt` in `internal/vocabulary/dialect.go`), so the
loader knows the least dialect a package's declarations and the records it
ships beside them need: a step that adds a key adds its line there, at the
number it raises the dialect to. The golden holds that table too, and the
test and `dialect:check` refuse a key added without its line at the new
number, a line whose number moved, and a line dropped while its key stays
in its set.

The number is read in three places:

- **Discovery.** A server publishes the dialect it reads as
  `vocabulary.dialect` in [discovery](api.md#discovery).
- **A package header.** A package states the dialect it needs under
  `dialect`:

  ```yaml
  kind: substrate.reamde.dev/core/package
  metadata:
    id: ~/garden
  data:
    authority: "~"
    package: garden
    dialect: 3
    version: 4
  ```

  A server that reads a lower dialect refuses the package, naming both
  numbers. A header may not state less than its declarations need, the
  highest dialect any key they use arrived in; one that does is refused,
  naming the key, so a server older than that key is never told the package
  is written for it. `dialect` arrived in dialect 3 itself, so a header that
  carries it states 3 or more. A header that states none stores nothing.
- **A publisher's document.** Each version a publisher lists may carry the
  dialect its closure needs, beside its `closure` and `sha256`
  ([publishing a package](apps.md#publish-a-package)). The catalog installs
  the newest version at or above the floor asked for whose dialect the
  server reads, and a refresh passes over a version written for a newer one,
  so a publisher that adopts a new key leaves an older server installing the
  version before. A version that states no dialect is fetched, and passed
  over the same way when its closure's header states a newer one. A version
  listed below what its closure needs is a broken release, refused as such,
  since an older server would fetch it and stop on a key it does not know.

**A repository is stamped with the dialect.** A repository is stamped at the
binary's dialect when it is created, and one stamped lower is raised to it
at its first open. A binary whose dialect is below a repository's stamp
refuses to open that repository with a named error ("the store speaks a
newer schema dialect than this binary"), rather than opening it and
misreading rows written in a newer format; the API surfaces the refusal as
`503 repository temporarily unavailable`, never as an invalid token, and
[upgrading the binary](operations.md#upgrading-the-binary) is where that
lands on an operator. A new dialect therefore closes the way back to the
release before it. A dialect that changes what a stored declaration row
holds ships the step that rewrites the rows and stamps the new number in
the same transaction. A release before dialect 3 reads the stamp in the
directory manifest only when it imports a directory its database has no
repository row for, so a database restored with the repository row still in
it imports the directory without reading the manifest, which is why a
rollback restores the database and the data root together. A change to what
a row's values may SAY, with the row's shape as it was and no key added, is
not a dialect: it is a
[repository migration](operations.md#upgrading-the-binary), code that runs
once per repository at its first open and rewrites the rows through the
changelog. The first one wrote the full identity into every stored bare name
after [decision 0098](decisions/0098-a-declaration-names-a-kind-or-trait-in-full.md).

**Admission refuses narrowing.** A declaration change that would strand
existing data is refused at admission, as a `guard` error naming every
narrowed property with the count of live records affected, all problems at
once. The narrowing diffs that refuse:

- dropping a property a record still carries (renaming it with
  `renamedFrom:`, below, is not a drop: the values move)
- changing a property's datatype, or its container: a `repeated:` flip and a
  `keyed:` flip both count, because a map is not a list and neither is a scalar,
  and no stored value converts between them
- removing an enum value a record still holds
- adding a `values:` list to a property that had none, while a record holds
  a value outside it, on a type a write is held to the list: a string, a
  text, a date, a duration, an email, a URL, a phone number, a time zone, a
  recurrence. Such a record could not be saved again. A list on a type no
  write is held to (a number, a date and time, a decimal, json) strands
  nothing and admits
- removing a state a record still occupies
- narrowing a `reference` property's `kind:` or `trait:` pin while records
  point outside the new one (unconstrained to a pin, or one pin to another;
  widening back to `any` narrows nothing)
- tightening a keyed map's `keyPattern:` while records hold a key the new
  contract refuses, since a key is not rewritable in place
- changing or adding a `pattern:` while records hold a value the new
  expression refuses. Any change to the expression counts, because whether one
  regular expression admits everything another does is not decidable. The
  count runs the write path's compiled regexp over the stored values in Go,
  so it agrees with the write, and a change every stored value still matches
  admits. A `secret` is stored sealed, so its values cannot be matched: any
  pattern change on a secret property refuses while a record holds one
- raising or adding `min:`, and lowering or adding `max:`, while records hold
  a number outside the new bound. A `decimal`, and the number a `money` value
  denotes, are compared exactly against the number the bound names, as
  `coerceDecimal` and `coerceMoney` compare them, so `min: 0.01` admits
  `"0.01"`. That number is the shortest decimal that reads back as the
  bound's float64, which is how every door carries a bound and how a read of
  the kind writes it back: the digits you wrote when they are at most 15
  significant ones
- on a `quantity` property, naming or moving `unit:`, adding a `units:` list
  or dropping a unit from it, adding or moving a `min:` or `max:`, or turning
  `comparator:` off, while records hold a value the new declaration refuses.
  The count runs the write path's own quantity check over each stored value
  in Go, through the repository's [unit graph](units.md), which SQL cannot
  read. Flipping `delta:` is refused while a live or deleted record holds a
  value whose unit sits in a linear component with offsets, where a
  difference and an absolute value read apart (10 `Cel` is 10 K as a
  difference and 283.15 K as a temperature); a deleted record counts because
  a restore keeps its value. Dropping `units:`, or turning
  `comparator:` on, only widens and admits
- every one of those inside an object property's declared `fields:`, at each
  level the dialect nests: a dropped field, a field whose datatype or container
  changed, a field's removed enum value, a field's tightened keys, a field's
  changed pattern or tightened bound, a field reference's narrowed target, each
  counted where the value actually sits
- adding `required:` to a property a record lacks, and declaring a **new**
  property `required:`, which strands every live record at once: none of them
  can carry a property no declaration had
- adding `mustExist:` to a reference whose stored values name records that are
  not there
- the same shapes on a reference's own
  [link properties](#reference-properties) (dropped, retyped, an enum value
  removed, `required:` added, a pattern changed or a bound tightened), counted
  over the stored values that carry them

Widening diffs (a new kind, a new optional property, a new enum value, a new
state or transition, removing `required:`) always admit, and a new `state`
PROPERTY admits too, entering the records that predate it
([below](#backfilling-and-remapping)). The guard counts, it
never blanket-refuses the class: removing an enum value no record holds
admits, and dropping a property admits once every record has nulled it. As a
minimal example, re-applying the task kind with `abandoned` removed refuses
while one task still sits in it:

```yaml
properties:
  status:
    type: state
    states:
      - proposed
      - open
      - done
```

`required:` is enforced on writes, against the record the write produces: a
create that omits the property is refused with `422`, and so is a patch that
clears it, while a patch that never mentions it is not. An empty value is no
value: `""`, `[]` and `{}` are refused exactly as an absent property is. On a
declared object's `fields:` the same rule holds against the object the write
stores, since an object value is written whole. A required reference is no
different: every write leaves the record carrying one, or it is refused. An
`object` property takes `required:` too, on a kind's own property and on a
field, and `{}` does not satisfy it: core's `trigger` requires its `source`
this way.

A `default:` beside it is what a create that does not name the property stores,
materialized into the row and the changelog entry at the write. A default
alone never rewrites a stored record, so
adding `required:` without one is still a narrowing: the guard counts the
records that hold no value for it, by the same rule the write path refuses
them, and tells you to declare a default or write them. With a `default:`
beside it the apply backfills them instead ([below](#backfilling-and-remapping)).
Nothing discards your records behind your back; a conversion writes values
the changelog keeps, and a lossy one runs only when you confirm the plan you
previewed ([below](#backfilling-and-remapping)).

A `default:` on a field inside `fields:` is what an object value stores for
that field when the object leaves it out:

```yaml
properties:
  contact:
    type: object
    fields:
      email: {type: email}
      locale: {type: string, default: en}
```

A create writing `contact: {email: a@example.com}` stores
`contact: {email: a@example.com, locale: en}`, in the row and in the changelog
entry. The default fills only the objects a write sends:

- a create without `contact` stores no `contact`;
- each item of a `repeated` object and each value of a `keyed` one is filled,
  and so is `{}`, which is an object the writer sent;
- a nested object the writer left out stays out, since an object field takes
  no `default:`;
- a put or a patch that writes `contact` replaces it whole and gets the same
  fill, while one that does not name `contact` leaves the stored object as it
  is;
- a field the writer sets to `null` keeps no value.

The loader holds a field's default to the field's type as it holds a
property's, and the apply refuses one no write could store. A field default
never backfills: a field that becomes required, or is added as required,
while stored objects lack it is refused even beside a default, and the
refusal says so. Write those objects with a value first.

**Moving: `movedFrom:` carries the records.** A KIND may declare the reference
it used to be spelled as. The boot upgrade of the shipped tree honors it: on a
repository that still declares the old kind, it carries every live row here,
same id and same properties, repoints every live reference at it, and
tombstones the old rows: one transaction, ordinary record writes, one `move`
step on the conversion plan saying how many records travelled ([decision
0078](decisions/0078-a-kind-move-is-ordinary-record-writes.md)). The old kind
stays declared and empty, never pruned and never retired, and a second open
finds nothing to move. The rows travel with their properties untouched, so a
property the old kind declares and the new one does not, one the new kind
takes over under a new name, or one only the new kind declares and requires,
refuses the move; an optional property only the new kind declares is admitted.
A kind a `recordmapping` names at either end, or one that declares a subject
reference, is not moved. These checks are asked only while the old kind holds
live rows: an old kind left declared and empty trips none of them ([decision
0257](decisions/0257-a-kind-move-is-checked-only-while-its-old-kind-holds-rows-and-may-add-optional-properties.md)).
This is how the agent runtime's four kinds left `core` for
`substrate.reamde.dev/llm`.

Every other door refuses a move: the apply door, a catalog install, import
and upgrade, a publisher's refresh and an app's approval. A `movedFrom:`
naming a kind the repository still declares is refused, and
`substratectl publish --check` refuses a release that declares one at all. A
publisher may not rename a kind, because other repositories hold records of
it under its name
([decision 0269](decisions/0269-a-publisher-may-not-rename-a-kind-and-code-from-outside-publishers-is-experimental.md)):
it keeps the old kind, marks it `deprecated: true`, and declares the new one
beside it. A `movedFrom:` naming a kind the repository does not declare
moves nothing and is stored as written.

**Renaming: `renamedFrom:` moves the values.** A property may declare the name
it replaces:

```yaml
properties:
  dimensions:
    type: string
    renamedFrom: size
```

Admitting the declaration moves every live record's `size` value to
`dimensions` in the same transaction, as ordinary record writes: one changelog
entry per record, a `patch` whose payload carries `renamed: {size: dimensions}`
beside the two property names, so a rebuild replays the rename as values and
never reads the declaration
([decision 0063](decisions/0063-a-property-rename-is-ordinary-record-writes.md)).
Each rewritten record moves its `version`, and a record that did not carry the
old name is left alone. So is a tombstoned one: it keeps the old name until a
put restores it, and that put moves the value to the new name
([Restoring a tombstone](#restoring-a-tombstone)). What travels with the value:
the property's mark (whether it is pinned, who set it, which sources back it), the offer rows a
mapping wrote onto it, and the embeddings of an `embed: true` property, which
are rekeyed and re-enqueued under the new name so no vector is bought twice. A
secret moves as its sealed reference. The key stays on the stored declaration
afterwards, and the one thing that acts on it again is a put restoring a
record tombstoned before the rename.

A rename moves values and changes nothing else about them. Whatever else the
new declaration changes is classified against the old one and counted under
the old name: `dimensions: {type: int, renamedFrom: size}` while records hold
strings refuses as `property "size" changes kind string → int`, and
`required: true` on the new property counts the records that lack `size`
unless a `default:` stands beside it, in which case the rename moves the
values and the backfill fills the rest. The
rename is also refused while something still reads the old name: a mapping
whose `map:` or `match:` names it (every mapping from or onto the kind is
re-resolved against the new declaration, so rewrite a mapping in the kind's own
package in the same apply; a mapping in another package, such as yours from a
provider's mirror kind, cannot name the new property before the rename lands,
because its path is type-checked against the stored declaration, so delete it,
let the rename land, and declare it again on the new name), the kind's own
`displayTemplate`, and another kind's `displayTemplate`
reading it through a reference that can resolve to the kind (`{gizmo.size}` over
a reference pinned at the kind, at nothing, or at a trait it implements). A
rename also takes a name the stored kind does not declare, and one no live
record carries (a restored tombstone may hold a dropped name): a destination
that exists would merge two properties, and is refused, the live case with
the count. A trigger's or a policy's CEL guard naming the old property is not
checked, because an expression is compiled against the record it runs on and
not against a declaration: rewrite it with the rename. A state property
carries no `renamedFrom:`, and two properties may not name the same previous
name.

The cost is the live count: a kind with a thousand records carrying the old
name rewrites a thousand rows and appends a thousand entries in one
transaction, holding the repository's vocabulary write lock for the duration.
The deployment caps it: a plan whose summed record count is above
`SUBSTRATE_CONVERSION_CEILING` (10000 records by default) is refused, and the
way through is the expand-and-contract route, declaring the new shape beside
the old one and moving the records through ordinary writes first. The boot
upgrade of the shipped tree converts the same way, at the first open of a
repository under the binary that ships the rename, and logs the count as
`convertedRecords`.

### Backfilling and remapping

Two more declaration changes rewrite live records the way a rename does
([decision 0066](decisions/0066-a-backfill-and-an-enum-remap-are-ordinary-record-writes.md)).

**A `default:` beside a new `required:` backfills.** A property that becomes
required, or is added as required, with a default declared, has the default
written onto every live record holding no value for it: the key absent, or
one of the empty values `required:` refuses. No marker is needed; the pair is
the trigger. The value is coerced as a create's default is, the record's
mark for it is set by the actor that applied the declaration, and a
property with `embed: true` is queued to embed. A record already carrying a
value is left alone, and so is a default declared without `required:`, which
seeds creates and nothing else. A required property's default may not be an
empty value (`""`, `[]`, `{}`), because `required:` refuses those on every
write; the pair is refused at admission. The backfill is a kind's own
property's: a field's `default:` beside a new `required:` backfills no stored
object, and the declaration is refused while one lacks the field.

**A new `state` property enters every record.** A machine declared on a kind
that already holds records writes its `initial` state onto every record
holding no state for it, in the admitting transaction and as ordinary record
writes, counted as its own `enter` step
([decision 0082](decisions/0082-a-record-meets-a-new-state-machine-in-its-initial-state.md)).
A state takes no `default:` and no marker: the machine's own `initial` is the
value, and there is nothing else it could be. Without this the records would
stand outside the machine forever — no transition leaves an absent state, and
a `put` may not move a state at all — so an absent state on a declared machine
is a bug and never a position. It writes no mark, because a machine's
position is nobody's property, and a machine every record already stands in is
not a step, so admitting the same declaration again enters nothing.

**`renamedFrom:` on a value respells it.** An enum value, or any value in a
`values:` list, may declare the spelling it replaces:

```yaml
properties:
  status:
    type: enum
    values:
      - open
      - value: working
        renamedFrom: active
      - closed
```

Admitting the declaration rewrites `active` to `working` on every live
record, in a scalar, in each element of a `repeated:` list and in each value
of a `keyed:` map. The mark stays: the spelling moved, not who wrote
it. The same list rules hold as for a property's `renamedFrom:`: the previous
value may not still be declared, two values may not name the same previous
value, and the key is refused inside `fields:` and on a
[link property](#reference-properties), where nothing rewrites a value. It is
a reserved key of the value entry, so a binary older than it refuses a closure
that carries it, as every new key does.

**Dropping a property nulls its values.** A property the new declaration no
longer names, and no `renamedFrom:` takes, has its value removed from every
live record carrying it: the record's mark for it, its embedding and,
for a secret, its sealed material go with the value, exactly as a patch
clearing the property would leave it. The old values stay in the changelog,
where a rebuild replays the removal as the write it was. A `type: state`
property drops the same way: its state is removed from every live record, as
the same `null` step. The drop is not a transition, so it writes no stamp and
runs no `onEnter` effect or `notifies:` resume. A record that was a tombstone
at the drop keeps its values and its state until a put restores it, and the
restored record holds only the properties and machines the kind still
declares. A mapping whose `where:`
names the dropped property refuses the apply, and a trigger's `when:` guard
that reads it finds no key and evaluates false. A drop retires no name;
`retired:` does that ([Retiring a name](#retiring-a-name)).

**A lossy plan runs only when you confirm it.** Two steps remove values from
the fold: the null above, and a rename onto a value some live record already
holds (`{value: open, renamedFrom: active}` while a record holds `open` makes
the records holding either one set; while none does, the same rename loses
nothing). A plan with either, judged over the whole change and the records it
counts, is **lossy**
([decision 0067](decisions/0067-a-lossy-conversion-runs-only-with-a-confirmation-bound-to-its-preview.md)).
`POST /api/v1/vocabulary/plan` with the same `documents` answers the plan
without writing: every step with the live records it touches, `work`, `lossy`,
a `planHash` and the `changelogSeq` it was counted at. The apply then takes
`confirm: {planHash, changelogSeq}` beside `documents`; without it a lossy
batch is refused with the `lossy` code. The hash covers the steps and their
counts, the id and version of every record a step rewrites, and the stored
declaration of every kind a step converts, so a confirmation is refused
(`conflict`, preview again) when the plan recounts to another hash: another batch, or a write since the
preview to a record the plan rewrites or to a declaration it converts. A write
to any other record, the same kind's included, leaves it standing
([decision 0105](decisions/0105-a-lossy-confirmation-binds-to-what-the-plan-affects.md)).
The `changelogSeq` dates the preview, and one past the head is refused
(`conflict`). A lossless plan (renames, backfills, state entries, remaps onto
new values) runs unconfirmed. `substratectl apply --allow-data-loss` previews first,
prints the steps and confirms exactly that hash; the console's Providers page asks
before a lossy upgrade. The boot upgrade of the shipped tree has nobody to
confirm it, so it never runs a lossy step: it refuses and `GET
/api/v1/vocabulary/upgrade` names the step, cleared by rewriting the records
it counts.

The five compose. Every step one apply declares against a kind runs in one
pass over its records, renames first, then backfills, then state entries, then
remaps, then nulls, and a record any step touches is rewritten once: one
`patch` entry whose payload carries `renamed`, `backfilled`, `remapped` or
`nulled` beside the property names — a state entry says `backfilled` too,
because the key means a value the record was missing was filled in.
A converted record is a source write like any other, so the
records a mapping from its kind projects onto follow it in the same
transaction, offer rows included. A tombstoned record is neither counted nor
converted; the put that restores it is
([Restoring a tombstone](#restoring-a-tombstone)).
The cost is the same count a rename has, and the same replay guarantee: a
rebuild and an import reproduce the converted records from the changelog
alone.

### Restoring a tombstone

A conversion rewrites live records alone, so a record deleted before an apply
keeps the shape it was deleted in. The `put` that restores it rewrites that
shape into the one the kind declares now, before the put's own properties
merge in
([decision 0144](decisions/0144-a-restoring-put-completes-the-conversions-a-tombstone-missed.md)):

- a value under a name some property declares as its `renamedFrom:` moves to
  that property, with its mark;
- a value holding a spelling some value declares as its `renamedFrom:` takes
  the new spelling;
- every other value is held to what a `put` naming it would store: kept in
  that stored form where the declaration admits it, and removed with its
  mark, its embedding and its sealed material where it does not (a
  property the kind no longer declares, a removed enum value, a changed type,
  a tightened pattern or bound, a reference its pin no longer admits, a blob
  that is gone). An object value takes the defaults its fields declare,
  since a put naming it would;
- a `required:` property with a `default:` receives the default where the
  record holds no value, managed by the actor that restored it.

A property the put names is the put's: its value, or its `null`, stands. The
declaration is the only history read, so a name or a spelling it no longer
mentions (a second rename over the first) is removed rather than followed.
With `status` declared as above and a record deleted while it held `active`:

```bash
substratectl apply -f widget.yaml   # a put onto the tombstone, without `status`
substratectl get '~/shop/widget' w1 -o yaml   # status: working
```

The restoring entry names each step under the keys a conversion uses
(`renamed`, `remapped`, `backfilled`, `nulled`), and its delta carries the
values, so a rebuild replays the restored row without reading a declaration.
A record nobody restores is never rewritten.

## Retiring a name

Removing a declaration does not spend its name: a dropped kind, property,
enum value or state may be declared again later, and nothing stops the new
declaration from meaning something else while history and tombstoned records
still carry the old meaning. `retired:` is how an author spends a name
([decision 0055](decisions/0055-a-retired-name-is-declared-and-never-inferred-from-a-prune.md)).
A package header retires kind names; a kind retires its own property names,
enum values by property and states by property:

```yaml
kind: substrate.reamde.dev/core/package
metadata:
  id: ~/shop
data:
  authority: "~"
  package: shop
  retired:
    kinds: [gadget]
---
kind: substrate.reamde.dev/core/kind
metadata:
  id: ~/shop/widget
data:
  authority: "~"
  package: shop
  names:
    singular: widget
  properties:
    level:
      type: enum
      values: [high]
  retired:
    properties: [size]
    values:
      level: [low]
    states:
      phase: [archived]
```

Retirement is explicit: a prune without the entry keeps today's behavior, and
a name is spent only when it is written here. The block is stored on the
declaration row, so a rebuild and `get -o yaml` carry it; the engine copies a
stored entry into every later document of the same package or kind, so a
document that omits the list does not lift it and the list never shrinks
while the row stands; and a declaration of a retired name is refused on every
path with the same sentence, `a retired name is never declared again`: the
apply verb, a bundle install or adding a sample (a sample copied into `~`
that declares a name the repository retired under the same package is
refused too), the boot upgrade of the shipped tree, and `mise run kinds:check` for the
tree itself. A retired name is not a `deprecated:` one: `deprecated:` keeps
the name usable and asks clients to stop offering it.

The row is the scope. A kind's list lives as long as the kind: deleting the
kind (once no live record remains) and declaring it again starts a kind with
no retirements, so a property, value or state name that must stay spent
across a kind delete is held by retiring the kind name itself in the
package's `retired.kinds`. A package's list lives as long as the package.

The block's shape is held at load: every entry is a valid name, no entry is
listed twice, and a name both declared and retired in the same document is
refused, a stamp target a transition writes included. A retired value bites
only while its property is an enum and a retired state only while its
property is a machine; under another datatype the entry lies dormant, so the
property is free to change shape. An entry needs no live subject, so
`values.level` may name a property the kind no longer declares. Nested object
fields, a reference's link properties, traits, property types, functions and
agents have no reservation today.

## The reserved keys

A declaration's key set is closed, so a key one binary does not know
[quarantines](#quarantine) the package that ships it. That makes adding a
key an upgrade of every binary that might read the closure, which is why a key
enters the dialect before anything acts on it. Three are reserved today: each is
admitted, validated at load and stored on the declaration, and none changes a
write. `renamedFrom:`, above, was reserved the same way and is acted on now,
on a property and on a value entry alike. A kind's `purpose:` sits between the
two: it changes no write either, but it is not waiting on anything, because
the reader it exists for is a client. A package's `stability:` is the same.
A kind's `ids:` is acted on from the
start: it decides whether a create may name its record. `retention:`, on a
kind and on a package header, is reserved as `unique:` is: admitted,
validated and stored, and acted on by nothing until the compaction that drops
history past it lands.

**`unique:` marks one value per record.** At most one live record of the kind
carries any given value, which is the constraint behind "one person per email"
and "one book per ISBN":

```yaml
properties:
  email:
    type: email
    unique: true
```

**Nothing enforces it yet**: no index exists and no duplicate write is
refused. It is refused where it could not be stated: on a `repeated:` or
`keyed:` property, on an object's field, and on `object`, `json`, `state`,
`secret` and `blobref`, whose stored values have no equality an index could
police.

**`deprecated:` marks what a client should stop offering.** A property, an
object property, a state property, a reference and a single enum value each
take it:

```yaml
properties:
  size:
    type: string
    deprecated: true
  flavor:
    type: enum
    values:
      - sweet
      - value: salty
        deprecated: true
  predecessor:
    type: reference
    deprecated: true
```

The declaration still validates and still stores, so every existing record
keeps working; what changes is what a picker offers, a form shows and a tool
card suggests writing. This repository prefers add-and-deprecate to narrowing,
and the marker is what makes the deprecated half tellable from the live one. A
`deprecated:` declaration may not also be `required:`, because a form cannot
both stop offering a value and refuse to submit without it.

**`mediaTypes:` names the format a blob-ref's bytes are**
([record 0190](decisions/0190-a-blobref-declares-the-media-types-of-its-bytes.md)):

```yaml
properties:
  scan:
    type: blobref
    mediaTypes: [application/pdf, image/*]
  ink:
    type: blobref
    mediaTypes: [application/vnd.inkidian+json]
```

Each entry is a lowercase `type/subtype` without parameters, or `type/*`.
`*/*`, a duplicate and an empty list are refused, and so is the key on any
other datatype. A client reads it to pick a renderer and to filter an upload.
**Nothing enforces it yet**: a write that points a `blobref` at bytes of
another media type is stored like any other.

**`purpose:` says why a kind exists**
([record 0133](decisions/0133-a-kind-declares-its-purpose.md)). It sits on the
kind, beside `names:`, and takes one of three values:

```yaml
kind: substrate.reamde.dev/core/kind
metadata:
  id: providers.substrate.reamde.dev/google/calendarsync
data:
  authority: providers.substrate.reamde.dev
  package: google
  purpose: internal
  names:
    singular: calendarsync
```

- `primary` is a thing a person browses and opens directly: a task, a person,
  a mail thread.
- `supporting` is a detail of another kind, reached from the records it
  belongs to: a calendar series, an email address, a label, a comment.
- `internal` is machinery: an account, a sync cursor, a provider's
  configuration, the vocabulary itself. Every seeded kind is `internal`.

An absent `purpose:` reads as `primary`, so a kind a user or an agent declares
is listed without anyone classifying it; the default is the reader's and is
never written into the stored declaration. Any other value, or a value that is
not a word, is refused with the three named. No write is refused over it. A
client reads it off the kind's `definition` to decide what its navigation
lists, and still reaches every kind by its reference. On the server,
[`filter.purposes`](api.md#the-filter-grammar) narrows a list or a ranked read
to the kinds of the named purposes, and [search](api.md#search) ranks
`supporting` and `internal` records lower
([record 0136](decisions/0136-search-ranks-by-bm25f-and-a-kinds-purpose.md)).
An agent's kinds list in its system prompt leaves out the `internal` kinds
its grant reaches only through a glob
([record 0172](decisions/0172-an-agent-names-the-kinds-it-searches-and-its-prompt-lists-them.md)). A kind's `purpose:` is
not a property named `purpose` — a kind may declare one of those too, under
`properties:`, and it is an ordinary property.

**`stability:` says how much a package's kinds may change**
([record 0256](decisions/0256-a-stability-label-sits-on-a-package-and-on-a-feature-and-a-feature-carries-a-revision.md)).
It sits on the package header and takes one of three values, `stable`,
`beta` or `experimental`:

```yaml
kind: substrate.reamde.dev/core/package
metadata:
  id: ~/garden
data:
  authority: "~"
  package: garden
  stability: beta
  version: 3
```

It is the package's label for every kind it declares, and no kind carries one
of its own. An absent `stability:` stores nothing, and a reader treats the
package as `experimental`, the weakest promise, so a package that never said
is told apart from one that wrote the word. Any other value is refused,
naming the three. No write is refused over it: it is the publisher's
statement, read by a client off the package record, and
[stability](stability.md) says what each label promises. Through
`POST /api/v1/vocabulary/apply` a changed label moves the package to its next
version, like any other change to the header, and dropping the key clears
it from the record. The key is a package
header's alone: an authority document and a bundle document refuse it.

**`retention:` says how long a kind's history is kept**
([record 0282](decisions/0282-a-kind-declares-how-long-its-history-is-kept-and-a-repository-may-override-it.md)).
Every record's latest state is always kept; this is how long the changelog
keeps the entries about it past that: `all` (every entry), `none` (nothing
past the latest state) or an ISO 8601 duration, in the one
[duration grammar](data-model.md#property-types) (`P30D`, `P1W`, `PT12H`; no years or
months, and no zero, which is `none`):

```yaml
kind: substrate.reamde.dev/core/kind
metadata:
  id: ada.example.com/journal/entry
data:
  retention: all
```

A package header may state it for the kinds that state none, and a kind's
own key wins; absent on both reads as `all`, and nothing is written into
the declaration. Any other value is refused with a reason, at the apply
door, the catalog and the boot upgrade alike, because all three load
through the same loader. The shipped defaults follow two classes:

- **Everything is kept, but bookkeeping.** A kind states nothing and keeps
  all of its history, whether a person writes it or a provider's sync
  mirrors an outside service into it. A mirror keeps the earlier states the
  service no longer has, and the service is not their backup: nothing can
  fetch them again
  ([record 0333](decisions/0333-a-mirror-of-an-outside-service-keeps-all-of-its-history.md)).
  An owner who wants less of a kind writes an override, below. A record of
  such a kind deleted, here or at the service, and then purged keeps all of
  its history too
  ([record 0334](decisions/0334-every-deletion-is-kept-unless-a-deployment-sets-how-long.md)):
  the [compaction pass](operations.md#the-compaction-pass) forgets a purge
  only on a deployment that sets `SUBSTRATE_DELETIONS_KEPT`, and then
  whatever its kind keeps, unless a line of it is held or a package shipped
  it.
- **Bookkeeping keeps seven days** (`P7D`): what the substrate or a sync
  writes about its own runs, core's `triggerrun` and `alert`
  ([record 0283](decisions/0283-trigger-run-records-keep-a-week-of-history-and-positions-stay-in-the-log.md))
  and a `trigger`'s own history, its deliveries and the edits to it, whose
  delivery state the compaction keeps in its ledger entry
  ([record 0320](decisions/0320-a-triggers-own-history-is-bookkeeping-and-keeps-seven-days.md)),
  a sync's progress through one item (`beeper/chatsync`,
  `google/calendarsync`, `notion/pagesync`, `slack/conversationsync`) and
  Apple Health's delivery receipt (`applehealth/export`).

`kinds/retention.golden.json` holds every shipped kind's value, and a test
refuses a new kind until its author says which class it is in.

**An upgrade a person takes never shortens a kind's history unasked.** A
kind's retention is compared by what it keeps (its effective retention: the
owner's override, else its own key, else its header's, else `all`, and a
duration by its length, so `P30D` and `PT720H` are one value). An upgrade
that keeps a kind's history for less time, a header gaining a default or a
kind gaining a shorter key among them, is never a safe addition: a
published package's refresh leaves it for the owner, and every upgrade
preview names each such kind under `retentionShortens`. Each door a person
takes an upgrade through asks: the console's Update opens a review that
lists them, whoever keeps the package; `substratectl add` refuses it until
`--allow-shorter-history` takes it; an app's approval sends the person to
the package's page in the console; and MCP's `packages` `add` refuses it,
telling the agent to send the person there. Two doors take the caller's word
by design and ask nothing: the API's add route and the vocabulary apply, so
a client of either reads `retentionShortens` first. One that keeps the same
or longer is safe.

The seeded packages (`core`, `llm`, `console`, `observations`) upgrade with
the binary at its boot, which asks nobody, so they take the shipped values
as they stand, and a release that shortens one says so in its notes. A
restart alone brings those; an installed provider keeps the retention it had
until it is upgraded, and from then its sync's bookkeeping kind, where it
has one, keeps seven days and every other kind of it keeps all; the upgrade
asks first where that keeps a kind for less time than it does now. The
release that brought `retention` removes, rewrites
or compacts no history: an override that a kind move carries, or one it
makes redundant, is an ordinary write. The
release that brought `retention` moved `core/triggerrun` and `core/alert`
from all of their history to seven days, and the release of record 0320
moved `core/trigger`. An override keeps a kind's history whatever its
declaration says, written before an upgrade or after it:

```yaml
kind: substrate.reamde.dev/core/retention
metadata:
  id: triggerruns
data:
  properties:
    appliesTo:
      ref: substrate.reamde.dev/core/kind/substrate.reamde.dev/core/triggerrun
    retention: all
```

`substratectl apply -f` takes it, and `substratectl retention
substrate.reamde.dev/core/triggerrun` then shows `all` under EFFECTIVE.

A repository overrides one kind's with a record of
`substrate.reamde.dev/core/retention`: `appliesTo` names the kind's
declaration, `retention` takes the same values, and one live record per
kind is admitted. Deleting it restores the declared one. An override takes
effect at the compaction pass's next run, for every record that pass has not
yet reached; what earlier passes compacted stays as they left it
([operations](operations.md#the-compaction-pass)). An override of a
kind the repository does not declare applies to nothing until the kind is
declared, and a kind removed keeps all of its history whatever its override
said. A kind move on the shipped upgrade carries the override with the rows
to the kind they moved to; where that kind holds an override of its own,
the one that keeps longer stands on it and the other is deleted.
`GET /api/v1/retention` and `substratectl retention` answer what applies
([retention](api.md#retention)).

**`ids:` says who names a new record of the kind**
([record 0228](decisions/0228-a-person-an-app-or-an-agent-creates-a-record-under-a-minted-id.md)).
`type: minted` means the substrate assigns the id, a UUIDv7 in 26 lowercase
Crockford base32 characters, and a person, an app or an agent may create a
record only under an id in that shape. `type: named` means the writer
chooses the id, because other records resolve the record by it:

```yaml
kind: substrate.reamde.dev/core/kind
metadata:
  id: substrate.reamde.dev/observations/metric
data:
  ids:
    type: named
```

An absent `ids:` reads as `named` for an `internal` kind and `minted` for any
other, and the default is never written into the declaration. A function, a
bundle's install and the engine name their records on any kind. `ids:` is a
mapping so a later key, such as a function that generates the ids, joins
`type` without changing its shape; today `type` is its only key.

**`done:` and `dropped:` say which values close a record.** An enum or a
state property lists, among its own values, the ones that mean the work was
done and the ones that mean it was dropped, and every other value is open
([record 0226](decisions/0226-a-kinds-status-is-the-core-lifecycle-trait-and-names-its-done-and-dropped-states.md)).
A kind that binds core's [`lifecycle`](traits.md#a-kinds-status-lifecycle)
lists at least one done value, so an app that draws the kind's own states
still knows which of them end the work:

```yaml
traits:
  - substrate.reamde.dev/core/lifecycle
properties:
  status:
    type: state
    states: [todo, doing, done, skipped]
    initial: todo
    transitions:
      - from: todo
        to: doing
      - from: doing
        to: done
      - from: todo
        to: skipped
    done:
      - done
    dropped:
      - skipped
```

The rules:

- Each entry names one of the property's own values.
- No value is in both lists, and at least one is in neither.
- A machine's initial state is in neither.
- They sit on a kind's own property that holds one value. An object field,
  link data, a list, a map or any other datatype refuses both keys.

Like `purpose:`, they change no write and no stored record, so editing them
is not a narrowing.

**`proposed:` says which open values wait for the owner.** A suggestion an
agent or a sync wrote waits in a proposed value until the owner accepts it
into an open one or dismisses it into a dropped one
([record 0247](decisions/0247-a-status-names-the-open-states-a-record-waits-in-until-its-owner-accepts-it.md)):

```yaml
status:
  type: state
  states: [proposed, open, done, abandoned]
  initial: proposed
  transitions:
    - from: proposed
      to: open
    - from: proposed
      to: abandoned
    - from: open
      to: done
  done:
    - done
  dropped:
    - abandoned
  proposed:
    - proposed
```

- Each entry names one of the property's own values, and none is in `done:`
  or `dropped:`.
- At least one value is in none of the three lists, the state a proposal is
  accepted into.
- A machine's initial state may be proposed, and each proposed state has a
  transition to an open one.
- It sits where `done:` and `dropped:` may, and changes no stored record.

## Who may write a property

A property's `writer:` names the types of [actor](api.md#actors) that may
write it
([decision 0290](decisions/0290-a-propertys-writer-names-types-of-actor.md)):
one type, or a list of them, from the six an actor record's `type` holds,
`person`, `app`, `function`, `agent`, `package` and `system`.

```yaml
properties:
  syncFrequency:
    type: string
    writer: person             # the person, through any of their tokens
  syncToken:
    type: string
    writer: [function, agent]  # a sync's installed code
  tokenRef:
    type: secret
    writer: system             # the substrate's own hand, the OAuth facility
```

- **Absent**, any actor may write the property.
- **The check** reads the type of the hand that chose the value: a scoped
  app's token and an assistant's write as their app, a person's sign-in and
  any other full-access token as the person, installed code as its function
  or agent, and the substrate as the system. A write by any other type is
  refused `403 forbidden`, naming the property, the types it admits, and
  the hand in words with its type. A scoped token whose client id names no
  app reads as the person and writes no property with a `writer:`.
- **The system's own pass** writes any property, for what the engine itself
  decides or replays: the OAuth facility's tokens, a sync's run cut short, a
  migration's rewrite. A value it only carries is held to the hand that
  chose it. A [mapping](projection.md#record-mappings)'s recompute writes no
  property with a `writer:`, whoever started it: what the engine keeps of
  who wrote a source is attribution, not proof of who chose each value, so
  the write that would carry or remove such a value is refused. A
  change-request policy that accepts a request carries the request's values
  for the person whose rule it is, and is held as the person is.
- **Any shape** takes it on a property: a scalar, an object or a reference.
  A state machine does not, since its transitions say what moves it. A
  field of an object takes none: the property's `writer:` guards its whole
  value, and one on a field is refused at load.
- **The console** offers a property for editing only where a person may
  write it.
- **Refused at load**, naming what is wrong: an empty list (it admits no
  writer), a type named twice, a word that is not a type of actor, and the
  three words `writer:` took before actor types, each naming its
  replacement: `owner` is `person`, `connector` is `[function, agent]` and
  `oauth` is `system`. A declaration stored with one of them is rewritten at
  the repository's first open under this release, by repository migration 10,
  as ordinary record writes, whatever its package's admission; one stored on
  a field, which never had an effect, is removed. The key's value changed
  shape at vocabulary dialect 5, which a package that declares it states.

## Reference properties

A link can carry values of its own: where it sits in a list, what role it
names, when it started. They are declared under the reference's own
`properties:`, and what is not declared is refused:

```yaml
properties:
  author:
    type: reference
    kind: samples.substrate.reamde.dev/people/person
    repeated: true
    properties:
      order:
        type: int
        description: where this one sits in the list
      role:
        type: enum
        values:
          - value: writer
          - value: editor
```

Three names are reserved and refused as a link property: `ref`, which holds
the referent's path; `target`, held for a referent a read may one day inline;
and `repository`, held for the repository a referent lives in, once a
reference can point into another one. A kind's own property may still be named
`repository`.

A write sends them beside the value's `ref` key, and the engine coerces each
one exactly as it coerces a record's own property, against the declared
datatype, enum set, pattern and bounds. An undeclared name answers `422`, on
every reference: `ref` alone is always legal, because it is what a read serves,
and a reference declaring no block admits nothing beside it. The value is
written whole, like every property value, so a name the write leaves out is a
name the link stops carrying, and `required:` here means every stored value of
the property has one.

A link property is a flat single value: one scalar, enum or refinement, and
never a list, a map, an object, a machine or another reference. The block is
legal on a single or a `repeated:` reference and refused on a `keyed:` one,
where the map key already carries what distinguishes the entries. That bound is
what lets core's own `kind` declaration state the block field by field, and it
is the line the dialect draws: anything a link cannot hold under it is a record
with a reference at each end.

Two spellings a record property takes are refused here, both because the
stored value has to be the document that was written. A value is a mapping
(`{value: writer}`), never the bare word `writer`, and a property is a mapping
(`{type: int}`), never a bare datatype.

The block evolves under the
[narrowing](#vocabulary-evolution-and-the-dialect-contract) guards, counted
over the stored values that carry them: dropping a declared link property,
retyping one, removing an enum value it holds, and adding `required:` are each
refused while live values would be stranded. The reference itself is classified
the same way. Dropping it, taking `repeated:` off one that holds several
targets, repointing its pin at a narrower kind and adding `mustExist:` all
count the values they would strand.

## Quarantine

A binary that tightens a vocabulary or trait contract can make an
already-installed bundle's stored closure fail admission at the next
repository open. When that happens the substrate does not brick the
repository: it installs the maximal admissible subset of the installed
packages and **quarantines** the rest. Each quarantined package is
logged with its admission reason, left out of the live registry (its kinds
refuse writes and its callables do not run), and marked `quarantined: true`
with a `quarantineReason` on its `package` record. The package is the unit, so
one broken closure parks it and leaves every other package its authority
publishes serving. The console says such a bundle failed to load and offers
to add it again. Re-applying a valid closure clears
the marker, and so does a later open under a binary that relaxed the contract
again.

A quarantined package's records keep their search index and their reference
rows: the fold derives both from the package's stored declaration, which it
reads for nothing else, so `repository rebuild` and a boot import reproduce
them. A source record of another package keeps the reference row of the
subject slot a quarantined mapping gave its kind, the same way. A package whose stored declaration no longer parses has nothing to
derive them from, and a rebuild indexes its records by title alone,
with no reference rows. The fold snapshot names such a package under
`unparsed_packages`. Uninstalling a quarantined bundle re-indexes its
remaining records the same way.

Next: [projection](projection.md), how many source records describe one
subject.
