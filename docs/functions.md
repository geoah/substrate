# Functions and the host SDK

A function is a **pure callable**: a named piece of real Python code, carried
inline on its manifest. It has no subscription and no schedule of its own. What
fires it is a separate [trigger](#triggers). When it runs it reads its input,
computes, and returns a list of **effects** the engine applies through the
ordinary write path under the function's own actor, plus an output value for
whoever called it. Writes are never blocked: a function is a subscriber, not a
gatekeeper. There is one reference per function and four ways to invoke it: a
trigger delivery, another function's host call, the HTTP call API, or a manual
per-trigger run.

Functions ship inside a [bundle](bundles.md), beside the kinds they
read and write. Here is one shaped like the reading-list sample's, which turns a
freshly minted `page` record into fetched markdown:

```yaml
kind: substrate.reamde.dev/core/function
metadata: {id: samples.substrate.reamde.dev/readinglist/fetchpage}
data:
  authority: samples.substrate.reamde.dev
  package: readinglist
  description: Fetch one pending page as markdown and mark it fetched.
  runtime: python
  permissions:
    writes: [samples.substrate.reamde.dev/readinglist/page]
  source: |
    def main(input, host):
        env = input.get("envelope") or {}
        page = env.get("record") or {}
        url = (page.get("properties") or {}).get("url", "")
        slug = url.rstrip("/").split("/")[-1] or url
        title = slug.replace("-", " ").strip() or url
        markdown = "# " + title + "\n\nfetched from " + url
        host.effects.patch(
            "samples.substrate.reamde.dev/readinglist/page", page.get("id"),
            properties={"title": title, "content": markdown,
                        "fetch": "fetched"})
        return {"output": {"page": page.get("id")}}
```

The manifest wears the ordinary four-key
[envelope](data-model.md#the-envelope), and its `metadata.id` is the reference
this declaration is known by, `<authority>/<package>/<name>`: the string a
trigger, a host call and the call API all address it with.

## The manifest

`data` carries the whole callable:

- **`authority`** and **`package`** are where it is declared, and together
  they must match the two segments in front of the name in `metadata.id`.
- **`description`** is model-facing and required: the function is its own tool
  card wherever it appears as a callable.
- **`runtime`** is `python` or [`host`](#host-functions).
- **`source`** is the inline body (bounded, at most 256 KiB), on an inline
  runtime. A `host` function has none: the engine is its body.
- **`timeout`** bounds one invocation's wall clock, host calls included. It is
  the `duration` datatype, an ISO 8601 string (`PT30S`); absent defaults to 5s
  and the loader caps it at 60s. Starting the body's process, at admission or
  when a delivery finds it stopped, is bounded apart: by the larger of
  `timeout` and 5s, and by two minutes for a PEP 723 body. One `get` or
  `list` may carry a shorter bound of its own, `host.records.get(kind, id,
  timeout=2)`, in seconds: a read that has not answered by then raises, and
  the body goes on. It is for a read the body can do without, such as the one
  behind a link it adds to an answer, or one source of several.
- Optional **`arguments:`** and **`returns:`** are the flat named IO: a caller's
  arguments are checked before the body runs, the returned value after.
  [Arguments and returns](#arguments-and-returns) is the whole grammar.
- Optional **`effect`** (`read`, `write`, `external` or `irreversible`) is the
  author's statement of what the body does, and **`confirmation`**
  (`policy`, the default, or `always`) is a floor no policy loosens:
  `always` holds every put, patch and delete the body returns for the
  owner's review ([held for review](#held-for-review)). Both are facts about
  the function, never grants.
- Optional **`offer:`** offers the function to agents: `offer: {agents:
  true}`, with an optional `name` for the tool (absent is
  `<package>_<name>`). An agent whose `toolsFrom` matches the function takes
  it as a tool without naming it, its card this declaration's own
  `description` and `arguments`
  ([offered functions](agents.md#offered-functions),
  [0198](decisions/0198-a-bundle-offers-its-functions-and-an-agent-takes-them-by-pattern.md)).
  An offered function declares its `effect`, and a host function is never
  offered.
- Optional **`approval`** (`required`, the one value) holds an agent's call
  of the function before the body runs: the call lands an `llm/approval`
  for the owner to approve or decline in the chat, and runs only once they
  approve it, exactly as asked ([approvals](agents.md#approvals),
  [0254](decisions/0254-an-agents-call-of-a-function-that-declares-approval-waits-for-the-owner-in-chat.md)).
  It is for calls that cannot be taken back and return no effect for
  `confirmation` to hold, such as a send. A direct call, a trigger and a
  host call outside an agent's chain run the body as before, and a host
  call inside one is refused. A `host` function is refused the key.
- Optional **`stream`** names the sync stream the function keeps, the key its
  code writes under the account's `syncStreams`, so `sync status` marks that
  stream `erroring` when a delivery of the function parks
  ([the sync trait](bundles.md#the-sync-trait)).
- Optional **`line:`** says how a call of the function reads to a person, as
  one sentence in three forms ([how a call reads](#how-a-call-reads)).
- Optional **`execution`** (`foreground`, the default, or `background`) says
  how an agent's call runs: `background` answers the agent with a handle at
  once and delivers the result to its thread when the body ends
  ([background jobs](agents.md#background-jobs)). A trigger, a direct call
  and a host call run the body the same way whatever it says, and a `host`
  function is refused it.
- **`permissions:`** is what the function is allowed to do while it runs, and
  it is the whole security boundary. Leave a grant out and what it covers is
  refused:

```yaml
permissions:
  reads:                           # which kinds it may read, and how much
    kinds:
      - samples.substrate.reamde.dev/people/person
    budgets:
      calls: 16
      rows: 500
  writes:                          # which kinds it may create or change
    - samples.substrate.reamde.dev/tasks/task
  call:                            # which other functions its code may invoke
    - samples.substrate.reamde.dev/readinglist/setclass
  agents:                          # which agents its code may run
    - samples.substrate.reamde.dev/notes/titler
  network:                         # the hosts it may reach; any entry grants egress
    - api.example.com
  mutations:                       # the identity-changing operations: merge, split
    - merge
```

One object holds all six, because a bare `emit:` beside `returns:` said
nothing about being a permission. A document that still writes any of them at
the top level (or nests them under the older `capabilities:` wrapper) is
refused naming its place inside `permissions:`.

`permissions.writes` lists the kinds the effects may address: this function may
write those kinds and nothing else. It is **optional**, and declaring none is
how a pure function says so: it returns an output and writes nothing, and every
effect it staged would be refused. `permissions.reads.kinds` is the host-read
allowlist and `permissions.reads.budgets` its budget (defaults 16 calls / 500
rows, raised to at most 1000 calls / 10000 rows); a `reads:` block that declares
no `kinds` is a load error. `permissions.call` is the host-call allowlist; every
target must be a registered function. `permissions.agents` is the same
allowlist for agents: every target must be a registered agent, and an identity
may sit on only one of the two lists ([running an agent](#running-an-agent)).
`permissions.network` is enforced as a
**binary** gate: a function declaring none is denied IPv4 and IPv6 sockets by the
sandbox. Outside code is additionally held to its declared hosts (see
[code from outside authorities](#code-from-outside-authorities)); an app's
approval page shows the hosts beside each function it installs, and holds
what `writes` and `reads.kinds` reach to the scopes the owner approves
([0215](decisions/0215-code-an-approval-installs-reaches-no-further-than-the-scopes-it-approves.md)).
`permissions.mutations` gates the `merge` and
`split` effects, which are refused without it. Every entry in `writes`,
`reads.kinds`, `call` and `agents` is a full reference, `<authority>/<package>/<name>`.
The two KIND lists also take a glob — `*`, `<authority>/*` or
`<authority>/<package>/*`, the spellings a trigger selector uses — which
covers kinds the repository gains later, and never reaches
`substrate.reamde.dev/core/token`, `/credential` or `/secret`
([0080](decisions/0080-a-kind-grant-may-glob-and-a-glob-never-reaches-auth-material.md)).
A `writes` entry that names `/token` or `/credential` outright is refused at
load: they are the owner's alone, and the engine refuses a token delete from
a function whatever its grant says
([auth](auth.md#tokens)).
`call` and `agents` admit no glob: they name callables, not kinds.

The body's entrypoint is `main(input, host)`, and it returns
`{effects, output}`. `input` names the `mode` that woke the body (`record`,
`schedule`, `webhook`, `manual` or `call`) beside an `idempotencyKey`, a
`causalDepth` and a `callDepth`, then carries that mode's payload: a delivery
puts the envelope under `input["envelope"]`, while a direct call puts the
caller's own JSON under **`input["args"]`**, and a schedule fire puts its
trigger's `arguments` there too.

### Arguments and returns

What a call carries and what it answers are declared as **flat named
arguments**: `arguments:` is a list, in declaration order, and `returns:` is
the same list on the result side. Neither nests, and that is the design: one
level of named arguments is what makes a function's tool card valid by
construction and keeps the value check off a recursion.

```yaml
arguments:
  - name: query
    type: string
    required: true
    description: the search query; specific beats terse
  - name: mode
    type: enum
    values: [lexical, semantic, hybrid]
    description: how to search; hybrid by default
  - name: limit
    type: int
    description: max hits to return
returns:
  - name: results
    type: json
    repeated: true
    required: true
```

An entry carries six keys and no others:

- **`name`** is camelCase, and unique within the list.
- **`type`** is one of `string`, `int`, `float`, `bool`, `enum` or `json`.
  `int` and `float` are two words for one wire number, kept apart because the
  declaration is also documentation; `enum` is a string closed over its
  `values`; `json` is the named escape hatch for a value whose shape the
  function does not own, and it checks nothing.
- **`repeated: true`** makes the argument a list of that type.
- **`required: true`** puts it on the required list: a call without it is
  refused before the body runs.
- **`description`** is what the model reads. On a repeated argument it
  describes the list, not each item.
- **`values`** is the admitted set, and belongs to `enum` alone: an enum
  without values is refused (it would be a string), and values on any other
  type are refused too. They are wire values a model echoes back verbatim, not
  declared names, so they are not held to the camelCase rule. A value outside
  the set is refused like a mistyped one, naming the argument and the set:
  `.period: "wekly" is not one of the allowed values: daily, weekly, monthly`.

The engine **compiles** the list into the object schema every consumer reads:
`{type: object, properties: …}`, carrying `required` only when something is
required. That object is closed, so a call passing a name the list does not
declare is refused rather than silently ignored, and a declared `returns:` holds
the answer to the same closure: omitting `output` entirely fails it, because
absent is not an object.

**The tool card is rendered from it.** Where a function is an
[agent's](agents.md#tools) tool, the compiled schema *is* the card's parameter
schema, so what the model is shown and what the engine enforces cannot drift; a
function that declares no `arguments:` is offered as the open object, and the
model may send anything. This is why an enum belongs in `values:` rather than in
prose: the model sees the closed set.

Both sides are checked on every path that carries arguments: the
[call API](#driving-triggers), a [host call](#host-call), and an agent's function
tool. A schedule trigger's `arguments` are checked against the input side
when the trigger is written and again at each fire ([Triggers](#triggers)). A
record or webhook delivery checks neither side, because its payload is the
envelope below rather than `args`, and no delivery checks `returns:`, because a
delivery applies the effects and discards the output.

### How a call reads

A chat shows each call of a tool as one line, and the function says what it
is
([0381](decisions/0381-a-tool-declares-how-a-call-of-it-reads-and-the-engine-writes-the-line.md)):

```yaml
arguments:
  - name: query
    type: string
    required: true
line:
  icon: web
  action: Search the web for “{query}”
  doing: Searching the web for “{query}”
  done: Searched the web for “{query}”
```

The engine places the call's arguments when the call is made, and every
client shows the same words ([what a client reads](agents.md#how-a-call-reads)). The three forms are one sentence, because a call
is stored before it ends:

- **`action`** is what a call would do. It is shown while a call waits for
  approval and after one failed, was declined or was canceled, so it does not
  claim that anything happened. It also reads after "wants to".
- **`doing`** is what a running call is doing.
- **`done`** is what a call that ended well did.
- **`icon`** is optional, one of `web`, `records`, `write`, `command`,
  `files`, `agent`, `plan`, `tools`, `message`, `time` and `tool`. Absent
  means `tool`.

In a form:

- `{query}` places the argument `query`, and `{text|q}` the first of the two
  that has a value.
- `[ for “{q}”]` is a phrase that appears only when every placeholder in it
  has a value. Brackets do not nest.
- Everything else is text. Write your own quotes around a placeholder. A form
  cannot hold a brace or a square bracket of its own.

The loader refuses a form that is not one line of 1 to 100 characters, that
says nothing outside its placeholders and brackets, or that places anything
but a declared top-level argument of type `string`, `int`, `float` or `enum`
that is not `repeated`. A placeholder outside brackets names a `required`
argument: an optional one goes in a bracketed phrase, so a line never has a
hole.

A placed value is text or a number: its first line, without control
characters, at most 60 characters. An address in it shows its host alone. A
rendered form is at most 100 characters.

**An argument has no secret mark**, so do not place one that can hold a
secret, and do not place the words of a message somebody sends: say "Send a
message" instead.

A package that declares a `line` needs vocabulary dialect 10. State it in the
header (`dialect: 10`), so an older server answers with the dialect it lacks
([the dialect](vocabulary.md#vocabulary-evolution-and-the-dialect-contract)).
A function without a `line` reads as its tool name in words and its first
text argument: `Search meetings: “budget review”`. An agent that others call
may declare a `line` too, over its one argument `{input}`
([agents](agents.md#the-manifest)).

## Host functions

`runtime: host` is the function with no body, because the **engine** is its
body. Core ships five of them, and they are the agent
[built-in tools](agents.md#tools):

| Reference | What it does |
| --- | --- |
| `substrate.reamde.dev/core/query` | the capability-scoped read: the [records route](api.md#the-records-route)'s grammar as a tool, one record by `kind` + `id`, a ranked read by `q`, or a filtered, ordered, paged list with one hop of `expand` |
| `substrate.reamde.dev/core/write` | one record write, `{op: put\|patch\|delete, kind, id, input, ifVersion}`, bounded by the calling agent's emit |
| `substrate.reamde.dev/core/propose` | lands one reviewed `recordpatchrequest` |
| `substrate.reamde.dev/core/ask` | lands one `llm/interaction` carrying a batch of at most eight questions for the user; it returns the record id, not the answer, which arrives in a later turn |
| `substrate.reamde.dev/core/wait` | holds the loop on the calling thread's [background jobs](agents.md#background-jobs), `{jobs, timeoutSeconds}`, and answers the ones that finished |

They are **ordinary function records**: seeded into every new repository,
delivered to an existing one by the [boot upgrade](vocabulary.md), listed in
the `function` collection, and named by an agent under `function:` like any
other function. Their declarations are
`kinds/substrate.reamde.dev/core/hostfunctions.yaml`, and the `description` and
`arguments:` there are exactly what a model is shown, rendered by the same code
that renders a bundle function's card: changing what an LLM reads about
`query` is a record write and not a release.

**The grant is the caller's.** `query` is held to the calling agent's reads
and `write` to its effective emit, so neither declares a grant of its own.
`propose` and `ask` each carry a `permissions.writes`, because each writes one
kind and always the same one.

That is also what decides **where each is callable**:

- **As an agent tool**, all five.
- **Through the [call API](#host-call)**, `query` alone: the caller is a token
  that owns the repository, so a read needs no narrower grant. `write`,
  `propose`, `ask` and `wait` refuse there by name: there is no calling agent
  whose grants would bound them, `ask` has no thread to answer into, and `wait`
  no thread whose jobs it waits on. The refusal points at declaring an agent
  that carries the tool.
- **As a [trigger](#triggers)'s callable**, none. A delivery has no caller to
  borrow grants from, so the row is refused at admission rather than parked
  forever, and the refusal names the same shape: an agent carrying the tool,
  with the trigger targeting the agent.
- **As another function's `permissions.call` target**, none: a function body
  has no grants to lend, so naming one is a load error.

Two smaller rules follow. A host function is admissible **only from the shipped
build**, so a bundle or an owner declaring one is refused, and a **bare name
never resolves to one**: the seven are named for what they do, which is exactly
what a repository's own function is likeliest to be called, so `query` keeps
meaning the user's `query` and the built-in answers its full reference.

## The delivery envelope

A record-triggered delivery arrives as `input["envelope"]`, three keys:

```yaml
change:
  seq: 412
  op: update
  kind: providers.substrate.reamde.dev/github/account
  id: gh-acct-1
  actor: 6p9v4bajncg4dt8pjq5mznar32
  actorType: package
  actorPackage: providers.substrate.reamde.dev/github
  changed:
    - tokenStatus
record:
  id: gh-acct-1
  kind: providers.substrate.reamde.dev/github/account
  version: 41
  properties:
    tokenStatus: connected
repository:
  authority: geoah.example.com
```

`change` says what moved (`op` is `create`, `update` or `delete`, and
`changed` names the properties when the payload carries them) and who moved
it. A deleted record that is written again is an `update` with
`restored: true`, and its `changed` names only what differs from the record
that was deleted, so a guard that waits for a record to come back reads
`"restored" in change`. `actor` is the id of the
[actor record](api.md#actors) that wrote the change, and `onBehalfOf`, present
only where it acted for someone, the id of the one it acted for. `actorType`
is that actor's type (`person`, `app`,
`function`, `agent`, `package` or `system`), and `actorPackage`, present for
a function's, an agent's or a package's actor, is the package whose code or
installs it is, as `<authority>/<package>`. The two let a `when:` guard tell
a package's own code apart without reading a record:
`change.actorType == "function" && change.actorPackage ==
"providers.substrate.reamde.dev/google"` is the Google provider's sync
functions, and its first-sync triggers skip their writes with
`!("actorPackage" in change && change.actorPackage ==
"providers.substrate.reamde.dev/google" && change.actorType == "function")`.
`record` is the
row's state **now**, not the old value, and is `null` after a delete, and its
`properties` carry everything the record points at, each as an object holding
the referent's path under `ref`. `version` is the row's edit counter as this
delivery read it, which is what a guarded write stamps itself with
(`host.version(envelope["record"])`, [two invocations over one
record](#two-invocations-over-one-record)). `repository` carries the repository's `authority`, the name it publishes
kinds and webhook URLs under. A schedule or webhook delivery has no changelog
entry underneath it, so its envelope carries
`fire` (the fire's `id` and `at`) and `repository` in place of `change` and
`record`. `at` is RFC 3339 with the fraction of a second it was taken at, if
any; a webhook's is the instant the door received the request.

A delivery through the public webhook endpoint adds `request` beside them: the
HTTP request as it arrived, minus the bytes of any file it carried.

```yaml
fire:
  id: hook-k7f3x2m9ab4c
  at: 2026-09-02T12:00:00.418273Z
repository:
  authority: geoah.example.com
request:
  method: POST
  contentType: multipart/form-data      # the media type, parameters stripped
  headers:                              # names lowercased: the body's, plus
    x-index-trigger: single-click-hold  # the ones source.webhook.headers names
    x-pebble-mode: note
    user-agent: Pebble/1.0
  query: {}
  parts:                                # multipart/form-data only
    - name: transcription
      value: buy milk
    - name: audio                       # a file part: the bytes are in the
      filename: recording.m4a           # blob store, and `blob` is the digest
      mediaType: audio/mp4              # a blobref property takes as its value
      size: 4194304
      blob: blob-sha256-9f2c…
```

A request that is not multipart carries `body` instead of `parts`:
`{text: "…"}` when the bytes are valid UTF-8, `{base64: "…"}` otherwise. Both
are byte-exact. A provider signature the trigger declares is verified by the
door before the fire ([webhook signatures](#webhook-signatures)), and a
request that passed carries `signatureVerified: true`; a scheme the
declaration cannot express (GitHub's `sha256=` prefix on
`X-Hub-Signature-256`) is the body's to verify, by re-encoding the text and
hashing it against a secret it reads from its bundle's configuration. The host stores
a part in the blob store when it declares a filename or a media type outside
`text/*`, and hands every other part inline as `value`. A body up to 1 MiB
rides inline, or up to the trigger's `maxBody` where it declares one (at
most 8 MiB); a multipart request may total 32 MiB, its text parts held to
the same bound. An [agent](agents.md)
callable reads the request in its user message, which is stored as an
`llm/message` record and sent to the model, so a request bound for one
carries at most 1 MiB inline, its body or its parts' values together, and
the door answers a larger one `413`. A retry or a resume runs a stored
request through the callable the trigger names at that time, so a larger
request stored for a function parks without a model turn once the trigger
names an agent. An authenticated wake
(`POST …/trigger/{id}/wake`) carries no `request`.

**One `kind`, everywhere.** A kind is named by a reference:
`<authority>/<package>/<name>` (`samples.substrate.reamde.dev/tasks/task`,
`samples.substrate.reamde.dev/readinglist/page`), and every kind carries both
([decision 0042](decisions/0042-every-kind-carries-an-authority.md),
[decision 0047](decisions/0047-a-kind-lives-in-a-package.md)). The
envelope, the SDK's reads, the SDK's writes and an explicit
`effects` list all spell a kind exactly that one way, so an envelope's
`change` copies straight into a record reference:

```python
source = {"kind": change["kind"], "id": change["id"]}
```

A body compares that kind against the one it cares about to know whether a
delivery is for it. It is the pair a host READ is addressed by, not a property
value: a reference property holds the path `<kind>/<id>` under `ref`, and the
`{kind, id}` pair is the retired shape a write refuses by name.

```python
PAGE = "samples.substrate.reamde.dev/readinglist/page"

def main(input, host):
    record = (input.get("envelope") or {}).get("record") or {}
    if record.get("kind") != PAGE:
        return {"output": {"skipped": True}}
    page = host.records.get(PAGE, record.get("id"))
    return {"output": {"fetch": (page or {}).get("properties", {}).get("fetch")}}
```

The manifest's allowlists take full references, as every declaration does
([0098](decisions/0098-a-declaration-names-a-kind-or-trait-in-full.md)):
`writes`, `reads.kinds` and `call` each name an authority and a package, and a
bare word is refused naming the full spellings the repository declares. A body
names its kinds the same way: `host.records.list(["samples.substrate.reamde.dev/tasks/task"])`,
and the SDK refuses a bare `"task"` before the call leaves the body, exactly as
the engine refuses one at the door
([0101](decisions/0101-a-kind-trait-or-callable-is-named-in-full-on-every-surface.md));
a full reference the registry cannot place is refused as an undeclared kind.

## The interface

A body is written against the **function interface**: the `input` it is
handed ([the delivery envelope](#the-delivery-envelope) and the keys beside
it) and the `host` object it reads and writes through ([the SDK](#the-sdk)).
The interface is labelled `beta`
([stability](stability.md#a-packages-code)): it is supported, and a break
to it is announced one minor release ahead. A break is a new interface
version.

A package names the version its code is written against in its header, under
`interface`
([0265](decisions/0265-a-package-names-the-function-interface-its-code-is-written-against.md)):

```yaml
kind: substrate.reamde.dev/core/package
metadata:
  id: ~/garden
data:
  authority: "~"
  package: garden
  interface: 1
  version: 3
```

- **This server runs interface 1.** A header that names none reads as 1, the
  interface every package was written against before the key existed, and
  nothing is stored for it.
- **A version the server does not run is refused** when the package is
  loaded, at every door a package comes through (the apply door, an install,
  an import, a publisher's refresh, an app's approval), naming the version
  and the ones the server runs. Nothing of the package lands, so its code never fails
  at its first delivery instead. The likely cause is a package written for a
  newer server. A package that requires such a package is refused for that
  reason too: its install names the requirement and the version before
  anything lands, its upgrade preview lists the same line among what blocks
  it, a refresh that leaves the release for review gives it as its reason,
  and an app's set-up shows it on the requirement's step.
- **Within one version the input only gains keys**, so a body ignores a key
  it does not know. The keys a body reads, their JSON types and whether each
  is always there are pinned in
  `internal/engine/testdata/function_input.golden.json`, and the `config`
  the engine resolves for a package's function (its inputs, settings and
  accounts, with the `title` the engine adds to a record's properties) in
  `internal/engine/testdata/function_config.golden.json`. A test fails when
  either moves. A key renamed or removed, or a host call that changes, is a
  new version; what a host call returns is held by review, not by a golden.

**The Python release is part of the interface.** A release of the server
supports the current Python release and the one before: today 3.14 and
3.13. What holds that:

- The published image carries Python 3.14, pinned as `python3~3.14` in the
  `Dockerfile`, so a build that would ship another release fails.
- The runner's host, `internal/runner/host.py`, and every body the binary
  ships are linted for Python 3.9 (`.ruff.toml`), so none of them needs a
  grammar newer than the release before.
- The tests run bodies on one interpreter, the `python3` of the machine that
  runs them. No test runs a body on 3.13.

A server outside the image runs bodies on the `python3` on its `PATH`. A
body whose PEP 723 block asks for a newer `requires-python` than that fails
when it is registered, not at its first delivery.

### When a delivery fails

How a body says its failure is temporary is part of the interface
([0266](decisions/0266-a-temporary-failure-is-retried-over-minutes-and-the-body-says-which-it-is.md)).
A delivery that fails is either temporary or the body's own:

- **Temporary.** The body raises `host.Temporary`, or lets one of these
  escape: a network error (`ConnectionError`, `TimeoutError`, a failed name
  lookup, `urllib.error.URLError`, the `ConnectionError` and `Timeout` of
  `requests`, the `TransportError` and `TimeoutException` of `httpx`), or an
  HTTP answer that means "try later", 408, 429, 502, 503 or 504, from
  `urllib.error.HTTPError` or any exception whose `response.status_code`
  says so. A body that runs past its `timeout` is temporary too.

  ```python
  def main(input, host):
      status, body = fetch_page()
      if status == 503:
          raise host.Temporary("the provider answered 503")
  ```

  The delivery parks at once, and the trigger's cursor moves past it as for
  any park. Its error starts `temporary, retried automatically at <time>:`,
  and no alert is raised. The server retries it at that time, and again
  after each temporary failure, waiting 15 seconds, then 30, then 1, 2, 4,
  8, 16 and 32 minutes: about an hour in all. A retry that delivers retires
  the row, as a retry by hand does. Once the waits are spent, the row is set
  aside for a person like any other park, and the alert is raised. Nothing
  waits in the meantime: the parked row is the schedule, so a restart or a
  restore picks it up.
- **A lost version race.** A write of the body's that carries `ifVersion`
  and, without `onConflict: yield`, finds the record at another version.
  Two deliveries changing one record at the same moment do this, and a
  later try goes through, so it is retried like a temporary failure. The
  delivery is first tried twice more within an eighth of a second; when all
  three tries lose, it parks at once with the temporary error text and no
  alert. The first wait is one minute from that park, as it follows the
  three tries, then 2, 4, 8, 16 and 32 minutes. Past the last wait the row
  is set aside for a person. Any other conflict, one that is not a lost
  version race, is the body's own.
- **The body's own.** Any other exception. The delivery is tried twice more
  within an eighth of a second, for a conflict that clears at once, then set
  aside for a person under `…/parked`. A failure a retry would reproduce, a
  read or a call outside the function's grants or a spent budget, is set
  aside at once.

Nothing that may run an agent is retried this way, because a retry would
run the agent and its writes again: an agent trigger's deliveries settle
through their own claims ([running an agent](#running-an-agent)), and a
function granted `permissions.agents` or `permissions.call` has its temporary
failure set aside for a person at once, like a failure of its own. A row
already waiting is set aside the same way when its retry falls due, if its
function has gained such a grant meanwhile.

## How the body runs

A function's source is prepared **at install**, synchronously, and a body that
cannot run fails the install rather than the first delivery. The source is
registered into a runner process of its own, which speaks a JSON-lines protocol
to the substrate: a child process, never in-process user code. Preparation is
bounded so one apply cannot hold the vocabulary write path: at most 64 bodies
warm per batch, sequentially, under a five-minute aggregate deadline.

Python runs in a child process inside the standard server container.
Concurrent requests for the same installation share one startup. Each
repository has four startup slots for plain Python and two for bodies
with a dependency block. A slot covers preparation through registration,
including wheel installation. Further starts wait within the caller's
deadline. A warm process needs no slot, and the runner releases a slot
before the body can call another function.
These limits bound startup concurrency. CPU, memory, process count and
disk capacity remain shared within the container.

A dependency-free body takes the fast path. A body that needs libraries
declares them with a [PEP 723](https://peps.python.org/pep-0723/) inline
metadata block, and the runner provisions a private virtual environment with
`uv` at registration:

```python
# /// script
# dependencies = ["google-api-python-client"]
# requires-python = ">=3.11"
# ///
```

At registration, `uv sync --script --no-build` installs prebuilt wheels for
the server's Python and platform. This applies to direct and transitive
dependencies of every function. A dependency available only as source
prevents registration. Choose a version that publishes a compatible wheel.
The runner uses the provisioned interpreter directly at invocation.
Packages come from PyPI unless the block names another index or a URL. An
operator may [limit the hosts](operations.md#limiting-where-packages-come-from),
and then a body that needs another one is refused.

Each installation has its own wheel cache, keyed by repository, function
and content. Every process starts with a fresh environment so that package
startup hooks run only under the body's permissions. The runner removes
that environment when the process exits. A restart can reuse the private
wheel cache. Before upgrading, [check existing functions](operations.md#upgrading-the-binary)
with `substratectl database check-python` and allow for downloads and disk
space per installation.

## The sandbox

Every function body is arbitrary third-party code, and it runs **one process
per installation**: keyed by repository plus function plus content hash, with
that process confined by the kernel. There is no shared interpreter: two
functions never meet in one address space, whether they belong to one bundle,
one repository or two.

Three layers, all applied by the substrate to its own children, all
unprivileged, none requiring a container runtime:

- **Landlock** confines the filesystem. A body may read and execute its
  interpreter and the system libraries. The host script and shared modules
  are read-only. Each interpreter gets a fresh writable working directory
  and `TMPDIR`. Calls to a warm interpreter share that scratch space until
  the process exits. A restart gets a new directory even while the old one
  is being removed. The body gets no `/proc`, so it cannot read the
  substrate's own environment. Only provisioning can write the
  installation's `uv` cache. Its body can read and execute the environment.
- **seccomp** removes the syscall classes a body has no use for: `ptrace` and
  the other reach-into-another-process calls, the mount APIs, `io_uring`,
  `bpf`, the kernel keyring, module loading. It refuses a signal addressed to
  the substrate's pid, its process group, pid 1 or every process (`kill(-1)`),
  a signal sent through a pidfd (`pidfd_send_signal`, a body's own children's
  included: signal those by pid), a body's move into the substrate's process
  group, and `fcntl(F_SETSIG)`, so a file whose owner a body sets to the
  substrate can raise only `SIGIO` or `SIGURG`, which the server ignores. It
  does not cover the substrate's thread ids (see below).
  Since v0.141.0 it also refuses changing a file's mode, owner, times or
  extended attributes, in the body's own scratch too, and accepting
  connections. In Python `os.chmod` and `os.utime` raise
  `PermissionError: [Errno 1] Operation not permitted`, and so do
  `shutil.copy`, `shutil.copy2` and `shutil.copytree`, because they copy a
  file's mode with it. **Copy a file with `shutil.copyfile`**, and copy a
  folder by creating it and copying each file. `shutil.move`, `tarfile`,
  `zipfile`, `sqlite3` and `subprocess` work as they are.
  And it enforces the network permission
  in two layers. The coarse one: **a function that
  declares no `permissions.network` is denied `AF_INET` and `AF_INET6` sockets
  outright.** The fine one: a body that *does* declare network reaches the public
  internet but not the deployment's own network. A second seccomp filter routes
  every `connect(2)` to a supervisor in the runner, which refuses loopback,
  link-local (the cloud metadata address among them) and the RFC1918 ranges
  where the substrate's Postgres sits, and allows the rest
  ([0035](decisions/0035-a-network-body-connect-is-filtered-by-destination.md)).
  A local provider (a loopback Ollama) is re-permitted by listing its address in
  `SUBSTRATE_SANDBOX_EGRESS_ALLOW`. The body sees `EACCES`, and a call that then
  fails names the gate and the value to set on its error's first line:
  `the sandbox's connect gate refused 10.0.0.7:5432; allow it with SUBSTRATE_SANDBOX_EGRESS_ALLOW=10.0.0.7`.
  The server's own dials (an `llm/provider` row's `baseURL`) obey
  `SUBSTRATE_EGRESS_ALLOW` instead, and fail with
  `egress blocked by the server's dial gate`. The kernel never finishes a
  `connect` the supervisor has only inspected: the supervisor makes every
  connect it allows itself, with its own copy of the address, so a second
  thread that rewrites the address mid-check changes nothing. **A network
  body cannot connect a unix socket**: every unix `connect`, by path or by
  abstract name, is refused with `EACCES`. The supervisor would have to make
  that connect, and the listener would then see the supervisor's process,
  not the body's. A `socketpair` still works, so does the `AF_UNSPEC`
  `connect` that drops a socket's peer, and glibc's name lookup reads its
  refused nscd socket as no nscd. Python's `multiprocessing` connects a unix
  socket to reach a manager and to start a process under its `forkserver`
  method, the default on Linux from Python 3.14, so a network body uses no
  manager and starts processes with `multiprocessing.get_context("spawn")`.
  A body that declares no network may connect a unix socket, but no body can
  listen on one, so both fail there too. A netlink
  `connect` is refused too; runtimes bind a netlink socket and send on it
  instead.
  A network body's internet sockets are TCP streams and datagram sockets.
  SCTP, MPTCP and raw sockets are refused with `EACCES`, because SCTP opens
  an association without `connect`, MPTCP is not the TCP the supervisor
  connects, and a raw socket writes packets to any address. A send with
  `MSG_FASTOPEN` (TCP Fast Open, which opens a connection from `sendto`,
  `sendmsg` or `sendmmsg`) is refused too. So is setting `SO_LINGER`
  with `setsockopt`, in every body, with or without network: the
  supervisor closes its own duplicate of a body's socket, and a linger
  time would make that close wait on the body's peer.
  Binary-shipped code keeps the public-destination policy. Outside code is
  additionally held to its declared hosts through a per-body proxy. The supervisor half of that fine layer is the one
  piece of the sandbox that needs something from the deployment: it reads the
  destination with `process_vm_readv(2)` and duplicates the body's socket with
  `pidfd_getfd(2)`, which a container's default seccomp profile permits only
  with `CAP_SYS_PTRACE` in its bounding set. Where it is missing, a body that
  declares network is **refused** rather than run unfiltered, in every mode but
  `off` ([running a substrate](operations.md#the-function-sandbox)).
- **rlimits** cap descriptors and file size, and disable core dumps.

The process environment is separately default-deny: every child starts from a
named allowlist of variables, never the substrate's own environment, so the
credential key, the database URL and the gateway keys are excluded by
construction rather than by filtering.

### Platforms

The sandbox is **Linux only**, and every layer works on `linux/amd64` and
`linux/arm64`: the two architectures the image ships. The seccomp filter
carries a syscall table per architecture, because a filter written against the
wrong numbering does not fail loudly, it denies and permits the wrong calls; an
architecture with no table gets no filter rather than a guess, and says so.

On **macOS** there is no confinement at all. Landlock and seccomp are Linux
facilities and Seatbelt is a different design with its own policy language, so a
laptop running `mise run dev` executes bodies exactly as it did before the
sandbox existed. The boot log names the platform rather than reporting a
degraded kernel, because there is no kernel setting to fix. Note that
`SUBSTRATE_SANDBOX=enforce` there refuses to run any function at all, which is
what enforcing means when nothing can be enforced. Running the substrate in
Docker on a Mac is a different case: the body runs in the Linux VM and is
confined by *its* kernel.

`SUBSTRATE_SANDBOX` chooses how hard the substrate insists: `off`,
`best-effort` (the default: apply every layer the kernel offers, and log
loudly about any it does not) or `enforce` (refuse to run a body at all unless
the filesystem and syscall layers both applied). The effective state is logged
once at boot; a degraded sandbox logs at ERROR, because a confinement that
quietly does less than it claims is worse than none. The destination filter is
outside that choice: `best-effort` degrades a layer it cannot apply to the body
itself, but where the *supervisor* cannot run, a body that declares network is
refused under `best-effort` too, because running it would mean handing it the
deployment's own network rather than a weaker version of the internet. The
same holds when the syscall filter itself cannot be installed: a body that
declares network, or runs outside code, is refused rather than started with
the connect gate alone, because its socket rules live in that filter.

**What it does not do.** It is not a container. A body still shares a uid and a
pid namespace with the substrate. On Landlock ABI 6 (Linux 6.12) and newer,
Landlock scopes a body's signals and abstract unix socket connects to the
body's own processes. Below ABI 6 only the seccomp refusal above applies, and
a body can still stop the server: `os.kill(os.getppid() + 1, signal.SIGTERM)`
signals one of the substrate's threads, `kill(2)` on any thread signals the
whole process, and the substrate's thread ids are usually its pid plus a small
offset. A body can also signal another body by its pid. A syscall filter
cannot tell either id from one of the body's own children, so only ABI 6
closes this. The boot line's `kernel` attribute says which applies
(`signals:`). There is no memory or process-count ceiling, because
that needs a cgroup and `/sys/fs/cgroup` is read-only in a stock container.
The container's own limits (`pids_limit` in `compose.yaml`, `resources.limits`
in Kubernetes) bound the substrate and its bodies together: they keep a
runaway body from exhausting the host and the database beside it, and a body
that reaches one takes the substrate down with it
([running a substrate](operations.md#the-published-image)). A body that *is* granted network has its
`connect` destinations filtered: the runner connects to the address it verified
and installs that socket into the body, so a multi-threaded body cannot race the
destination past the check. One residual remains: a datagram (UDP) body
reaching a private service through `sendto` with no `connect` is not filtered
(Postgres is TCP, so the proven path is closed). On non-Linux hosts (a macOS laptop running
`mise run dev`) none of it applies, and the boot log says so.

### Shared modules

A bundle may ship library modules its functions import (`modules:` on the
bundle manifest, filename to inline source, at most 256 KiB each), so a
provider's functions dedupe a shared HTTP client or normalizers instead of
every body re-implementing them. A module is a `.py` file and lands on a
per-installation module path (appended after the interpreter boots, so no
`sitecustomize.py` can auto-run and no `json.py` can shadow the stdlib).
Modules are inline sources on the bundle document, not closure members, so they
never appear in `installs:`, and changing one re-registers the function exactly
like changing the body.

## Effects

Effects are the ordinary [five mutations](api.md#the-five-mutations),
applied through the write path in the same transaction as the delivery's
cursor advance, every one held to the write allowlist by the kind it names.
Every effect names its target the same way, a `kind` carrying a kind
reference:

- **`put`** `{action: put, kind, id, ifAbsent?, ifVersion?, onConflict?, properties?}`.
  `ifAbsent: true` is create-only: a live row is a no-op, so a minting
  function never resets state a later stage owns, and a tombstone counts as
  absent, so the put restores it and a `patch` after it lands on a live row. `ifAbsent` must be a boolean, and it cannot combine with
  `ifVersion` on one put (the version check would be silently dropped).
  A pointer at another record is one of the `properties`, written as the
  `{ref: "<kind>/<id>", …}` object or as the bare path, which the engine
  normalizes to it.
- **`ifVersion`** (put, patch and delete) is the optimistic-concurrency precondition: an
  integer the write applies against only if the stored version equals it (a
  non-existent record is version 0), else the whole delivery fails
  `conflict`. It is the safe read-then-conditional-write primitive.
- **`onConflict`** (put, patch and delete, beside `ifVersion`) is what LOSING that race
  means. `park` is the default and today's behaviour: the delivery fails
  `conflict`, which is what a writer that expected to win wants. `yield` says
  the race is an ordinary outcome — the whole delivery rolls back, writes
  nothing and settles as a **skip** with the conflict as its reason, the
  trigger's cursor moves past it, and nothing parks. It is refused without an
  `ifVersion` (no precondition, no race to lose) and an unknown value is
  refused rather than defaulted
  ([0093](decisions/0093-a-guarded-write-may-declare-that-losing-is-normal.md)).
- **`patch`** `{action: patch, kind, id, ifVersion?, onConflict?, properties}`. A state value among the
  properties is a transition; re-asserting the current state is a no-op.
- **`delete`** `{action: delete, kind, id, ifVersion?, onConflict?}` tombstones.
  Under `ifVersion`, a row written since the body read it is not deleted.
- **`merge`** `{action: merge, kind, id, loser}` (`id` is the winner) and
  **`split`** `{action: split, kind, merge}`, both refused unless
  the `permissions.mutations` grant names them; the `*request` records stay the polite
  default for agent chains.

A put or patch addressed to a former id resolves onto the canonical winner
instead of parking. Ids are required on every action but split (whose address
is the merge record), and because a function composes the ids of what it
writes, put/patch/delete replays are idempotent by construction.
Merge and split are replay-safe by verification instead: re-merging a loser
already former to the winner, or re-splitting an already-tombstoned merge, is
a verified no-op, and any other state is a conflict that parks.

### Held for review

A put, patch or delete can land as a `recordpatchrequest` instead of a write,
for the owner to accept or reject. Two things hold one, and the body does not
change for either:

- a [`recordpatchpolicy`](agents.md#the-policy-door) whose `selector.functions`
  names the function (or the root of its call chain) and whose action is
  `gate`;
- the function's own `confirmation: always`, which holds every such effect
  with no policy and cites none. It also holds the effects of the functions
  it calls, and it refuses a `merge` or `split`, which no request can carry.

This holds on every path that runs the function: a trigger delivery, a
schedule or webhook fire, each page of a drain, a direct call, and an agent's
tool call. The engine writes the request after the body returns, under the
function's actor and in the transaction that settles the run, with `op`
(`create` when the target is absent, `patch` when it is live, or `delete`),
the proposed `diff`, and `function` naming the function. The target is not
touched until the request is accepted, and accepting it applies the diff as
the owner. A function never writes the request itself, and installed code
never decides one: an agent or function whose grants cover the request kind
and the target is still refused. A create-only put (`ifAbsent`) of a live
target holds nothing, since the put would have been a no-op.

The rest of the batch applies in order, so an effect that needs a held one
first (a patch of the record a held put creates) fails the run as it would
with the target absent. A run's summary counts held effects as `gate`, and a
direct call's `effects` counts only the effects that applied. A replay or a
manual run of the same change holds the same effect as the same request, and
writes no second one.

An agent's tool call differs, since the agent is there to plan again: with one
effect held, nothing of the batch applies. The agent writes a request for every
held effect, and the tool's answer names them all. A refused effect leaves no
request.

The grant is never widened: an effect on a kind outside `permissions.writes`
is refused before the door is read, so the delivery parks and no request is
queued.

```yaml
kind: substrate.reamde.dev/core/function
metadata:
  id: crew.example.com/bots/triage
data:
  authority: crew.example.com
  package: bots
  description: files one task per new widget, for the owner to approve
  runtime: python
  confirmation: always
  permissions:
    writes:
      - samples.substrate.reamde.dev/tasks/task
  source: |
    def main(input, host):
        tid = "t-" + input["envelope"]["change"]["id"]
        host.effects.put("samples.substrate.reamde.dev/tasks/task", tid,
                         properties={"name": "review " + tid})
        return {"output": {"task": tid}}
```

Every delivery of this function leaves the task unwritten and one request
reading `op: create` and `targetId: t-<id>`, its `function` naming
`crew.example.com/bots/triage`. The owner accepts it by moving its `decision`
to `accepted`, and that write creates the task.

**Reporting a sync.** A function that synchronizes a provider account
reports through the core [`sync` trait](bundles.md#the-sync-trait) on the
account it was delivered, in the same patch effect it already makes for its
cursor: `lastSyncedAt`, `syncMessage`, `syncState` (on a schedule run, where
the dispatcher is not there to write it), `syncProgress` while a drain pages,
`syncStreams.<name>` for each stream it owns, and `syncRequestedAck` once it
has served the owner's `syncRequestedAt`. Around a record-sourced delivery to
a function of the account kind's own package, the dispatcher writes the
other half itself — `running` and the start before the body, `ok` and the
duration with the body's last effects, `erroring` and the cause with a
park — under the function's own actor, so the account's kind declares those
properties `writer: [function, agent]` exactly as the ones the body writes ([decision 0085](decisions/0085-a-sync-is-a-core-trait-the-dispatcher-stamps.md)).

## The SDK

The runner passes one `host` object to every body: a namespaced surface whose
multi-field calls take keyword arguments. The SDK is
`internal/runner/host.py`, and its docstrings are the reference for each call.
The whole surface:

```python
host.records.get(kind, id, timeout=None)          # the record, or None; timeout bounds this one read, in seconds
host.records.list(kinds, where=None, first=None, after=None, order=None, timeout=None)
host.records.search(q, kinds, k=None, mode=None)  # hits, with .pending beside them
host.records.aggregate(body)                      # the aggregate read's result
host.functions.call(function, input=None)         # permissions.call gated
host.agents.call(agent, input)                    # permissions.agents gated
host.effects.put(kind, id, properties=None, if_absent=False, if_version=<int>,
                 on_conflict=None)                # None | "park" | "yield"
host.effects.patch(kind, id, properties=None, if_version=<int>, on_conflict=None)
host.effects.delete(kind, id)
host.effects.merge(kind, id, loser)
host.effects.split(kind, merge)
host.effects.propose(id, target_kind, target_id, diff=None, op="patch", rationale=None)
host.ids.external(provider, account, external_id)
host.ids.url(url)
host.ids.minted(*parts)                           # a minted-shape id derived from parts
host.page.resume()                                # the previous page's cursor
host.page.more(cursor)                            # the continuation to return
host.units.convert(value, from_unit, to_unit, *, delta=False)  # a decimal str; .exact
host.units.canonical(spelling)                    # "bpm" -> "1/min"
host.units.converts(a, b)                         # "kg", "lb" -> True
host.observed.trace(points, *, metric, source, unit, form, period="PT1H",
                    hold=None, about=None, channel=None, reset_rule=None,
                    wrap_at=None, delta=None, circular=None, start=None, end=None)
host.observed.local_day(at, utc_offset_minutes)   # "2026-10-07"
host.observed.period_id(at, period)               # "2026-10-07T06"
host.observed.decimal(value)                      # 1e-05 -> "0.00001"
host.observed.number(value)                       # 26.0 -> "26"; None if not a number
host.observed.quantity(value, unit)               # {"value": "61.3", "unit": "1/min"}
host.observed.duration(seconds)                   # 28489 -> "PT7H54M49S"
host.observed.instant(at)                         # "2026-10-07T06:00:00Z"
host.observed.parse_instant(text)                 # RFC 3339 -> aware datetime, or None
host.observed.utc_offset(tzd_or_datetime)         # "+03:00" -> 180
host.observed.percent(part, whole)                # {"value": "87.50", "unit": "%"}
host.observed.record_id(provider, account, *parts)  # composed, hashed past 128 bytes
host.observed.ref_id(reference, kind)             # the id a reference to kind names
host.observed.sleep_name(nap, start, end, start_offset=None, end_offset=None)
host.observed.workout_name(sport, start, offset=None)  # "Running, Sat 11 Oct 08:43"
host.observed.reconcile(origins, outputs, *, owned, adapter=None, stored=None)
host.version(record)                              # an int, for if_version
host.config()
host.log(msg)
raise host.Temporary(msg)                         # retried over minutes
except host.Compacted:                            # a list cursor the substrate can no longer resume
```

A body run as an agent's tool writes as the agent, and an agent creates a
record of a kind that is not `internal` under a minted id alone
([0228](decisions/0228-a-person-an-app-or-an-agent-creates-a-record-under-a-minted-id.md)).
Such a body derives one with `host.ids.minted`: the same parts give the same
id, so a retry names the same record. A body run by a trigger or a schedule
writes as the function and composes its ids as it likes.

A `patch` onto a tombstone is refused `not found` and fails the delivery
([api](api.md#the-five-mutations)), so a function that patches a mirror it may
have lost puts it first; `if_absent=True` is enough.

A body may ask from several threads of its own, such as one for each page it
fetches: the calls that need an answer take turns.

`if_version` is unset unless a caller passes one, and the sentinel for that is
private, so `if_version=0` is a real precondition meaning "no such record". A
`put` refuses `if_absent` and `if_version` together: `if_absent` makes an
existing row a no-op before the version check could run. `on_conflict` needs an
`if_version` under it, and takes `"park"` or `"yield"` and nothing else.

The `effects` calls stage into a write-only buffer and return a handle, never
a record: there is no `flush()`, the buffer is the return, and a body either
returns an explicit `effects` list **or** stages on the builder, never both.
The builder validates shape locally so a mistake is a body error rather than an
engine park; the rest is the engine's half, and this is what it holds bodies
to.

`order` on a `list` takes either spelling the [records
route](api.md#the-filter-grammar) takes: the compact string (`"at"`,
`"at:desc,createdAt"`, a missing direction meaning ascending) or a list of
`{"property": …, "desc": …}`. One parser reads both, so a body may sort the
way a URL does.

A `list` whose `where` bounds `at` on both ends is the records route's
[window read](api.md#the-window-read): the page carries the plain events and
overrides in the window and, merged by slot, the occurrences computed from
every series among the kinds read, with overrides and `exdates` folded in and
`computed: true` on each ([decision 0111](decisions/0111-a-function-and-an-agent-list-read-is-the-window-read.md)).
Series rows are not on the page; read them with a one-sided `at` bound or by
`ids`. A body never expands a recurrence rule itself. The window read's rules
hold: `order` is `at` alone and defaults to `at` ascending, `offset` is
refused, and pages follow `after`. Bounds take the forms a plain list takes
(RFC 3339, zone-less or date-only, the last two as UTC). A computed row is
read-only: a patch at its id fails `not found`, and a put at it creates an
override where the kind binds `override`.

```python
page = host.records.list(["providers.substrate.reamde.dev/google/calendarseries"],
                         where={"at": {"gte": "2026-09-24T00:00:00Z",
                                       "lt": "2026-09-25T00:00:00Z"}})
# page["records"]: [{"id": "abc_20260924T130000Z", "computed": True, ...}, ...]
```

`host.records.aggregate(body)` is the records route's
[aggregate read](api.md#the-aggregate-read), its parameters as one document:
`{"filter": ..., "aggregate": ..., "downsample": ...}`. `filter.kinds` names
the observed kinds it reads (and `aggregate.bucket.records.filter.kinds` the
records mode's), each held to the reads allowlist; a body that names none
trips the allowlist. So are the kind of every metric `metric` and `metrics`
name, whose record the read looks up, the targets of either filter's
`referencing` (as a list's are), and, where a `priority` or `summaries`
policy names no `order`, the kind of the source records whose priorities
rank the sources, and under any `priority` policy every kind binding core's
`sourcelink`, whose records say which sources are one device
([observations](observations.md#one-device-by-several-routes)). It answers the result dict, and pays one call and its
rows against the read budget. Before the read runs, its `budget.maxBuckets`
(and on the latest read `budget.maxGroups`) is lowered to the rows left. The
read checks its series times the buckets it answers, the rows it could
answer, against that before it takes a point (a rolling window's buckets
before the range, and the records a records-mode source policy drops, are
not counted), so a read that could pass the row budget is refused
before it runs, however few points it holds: a read by day over 2025 and
2026 makes 730 buckets, over the default 500 rows. That refusal is a budget
trip like any other. A larger `budget.maxBuckets` does not help, because it
is lowered again; a larger `permissions.reads.budgets.rows` does.

```python
# permissions.reads.kinds grants observations/trace and observations/metric
res = host.records.aggregate({
    "filter": {"kinds": ["substrate.reamde.dev/observations/trace"]},
    "aggregate": {
        "metric": {"ref": "substrate.reamde.dev/observations/metric/health/heart_rate"},
        "range": {"gte": "2026-09-01T00:00:00+03:00", "lt": "2026-10-01T00:00:00+03:00"},
        "bucket": {"calendar": "day", "timezone": "Europe/Athens"},
        "reducers": [{"percentile": 0.05}, "min"],
    },
})
# res["rows"]: [{"start": "2026-09-01T00:00:00+03:00", "values": [...], ...}, ...]
```

**Reads are scoped and budgeted.** Reads see committed state, never this
delivery's own staged effects, so a local overlay can never lie. They are held
to the `permissions.reads` grant: with no `reads:` block the allowlist is
empty, so every `list` and `search` is refused and every `get` answers absent.
A `list` whose `filter.referencing` names a record of a kind outside the
allowlist trips as one naming that kind in `filter.kinds` does, and a `list`
does not take
[`filter.referencedBy`](api.md#what-points-at-each-record-referencedby),
which names a second kind: it is refused by name. The record
the delivery's envelope names is the exception, a delete's included: a
`list` or `aggregate` may name it, which is how `host.observed.reconcile`
finds what the body wrote from that record before, whatever kinds the
trigger fires on.
A forbidden kind answers exactly like an absent id, same nil shape and same
budget charge, so a disallowed `get` is never an existence or kind oracle.
Calls are charged before they run, `first` and `k` clamp to the remaining row
budget, and returned rows charge on top. One exception: a window read folds in
every override that claims a slot, whatever its kind, so an override of a kind
outside the allowlist still removes its slot from the page (decision 0111).

**Writes are held to the declaration.** The engine stays authoritative for the
emit ceiling and kind admission, on a staged effect exactly as on a returned
one ([effects](#effects)). A proposing function names the
`recordpatchrequest` kind in its `permissions.writes` and nothing else: it is
not writing the target, it is asking. The diff is validated against the target
kind at admission, so a malformed proposal is a refused write the delivery
parks on, never a request the owner cannot accept, and an `op: delete`
proposal carries no diff at all: passing one is refused rather than dropped.

**A deterministic id is scoped to one kind.** The same derived id used for two
different kinds names two independent records, so the writer names the kind on
every put and get that uses it.

**A paged body runs at constant causal depth.** The host drains the pages off
the causal chain, every re-invocation carrying the delivery's original causal
depth, and each page's effects commit with its cursor, so a backfill of any
length costs one depth and a crash mid-drain resumes from the last committed
page. The cursor is kept in the database, not the changelog, until a park: a
drain that parked resumes after an import into an empty database, and one
that stopped between pages starts over from its first page, so a body keys
its effects to survive a repeated page.

**A list cursor the substrate can no longer resume is `host.Compacted`.**
`host.records.list` raises it, a `HostError`, for a cursor the substrate
refuses, and sending the same cursor again is refused again
([pagination](api.md#pagination)). A list cursor stops being resumable
four ways:

- the history it was cut from was replaced: a restore, or the operator's
  `repository rotate-generation` after a database restored from a dump;
- the server's paging changed: an upgrade that raises the cursor's
  version, which ships a repository migration that starts every paged
  drain over at the first open, as repository migration 7 did
  (`TestEveryKeysetVersionStartsTheDrainsOver` holds every version to one);
- a unit or a conversion the list's filter or order converts through
  changed;
- a declaration changed the order the list's filter and order read in.

A body that lists from a cursor catches `host.Compacted` and lists again from
the first page, without `after`, dropping what it saved. That is the body's
part wherever the cursor came from, and the only one where it lists through
units or orders on a property whose declaration may change.

A paged drain's continuation is the engine's, so the engine answers for the
cursor it holds. The rule: once the engine has recorded a refusal of a
cursor the continuation holds, no run sends it again; a server stopped
before that costs one more refused request at the next start. The runner
records every list of a run the substrate refused, and the exact cursor
each sent, as it answers the call, never from an error's words, and those
of every function the run called through `host.call`, at any depth. They
travel with whichever way the run ends: an error the body raised or let
escape, a timeout, a lost process, and an answer too, when what follows it
fails (its effects refused, its page's commit). A run that caught a refusal
and answers with the refused cursor as its continuation fails too. When a
run of a drain resumed from its saved continuation fails so, and the
continuation holds one of those cursors, anywhere in it, the delivery parks
at once, never retried over minutes though the run timed out, saying why,
and the park drops the continuation in the same write, so nothing sends
that position again and no stop between the two leaves the drain free to
start over unasked. A person's retry (`substratectl trigger
retry`, or Retry in the console) then runs the drain from its first page,
doing the pages it had done again. If the continuation holds none of them,
the body sent cursors it keeps itself (a record, a setting): the run is a
failure like any other, its continuation kept, and its words still say a
list cursor was refused and why.

A restore keeps every continuation, as a park promises
([0141](decisions/0141-a-paged-drain-names-its-cursor-by-hash-and-a-park-carries-it-whole.md)).
A drain over an outside service resumes from the page it reached. One that
held the server's own list cursor parks once with "the repository's history
was replaced since it was saved", and a retry runs it from its first page.
The shipped providers' drains meet only the first two ways. google's sweeps
and whoop's scan keep a list cursor in their continuations, and filter on
the account, on a reference, or on `at`, `endsAt` or `modifiedTime` from a
floor, with no order and no unit.

**`host.config()` resolves the callable's configuration.** It carries the
owning `bundle`, which is its package identity, the bundle's
`inject: functions` inputs each resolved to one record under `inputs` (an
unresolved input's key is absent), the bundle's own
[settings](bundles.md#settings) under `settings`, and every
[connection](bundles.md#connections) the bundle declares under `accounts`,
each flattened to its id, kind, version and stored properties — the `version`
is there for the same reason the delivery envelope carries one, because a
provider sync reaches its account through `config` and never through a host
read. For an OAuth bundle the
host resolves each account's credential itself and hands the body a live
`token` on the account entry, or a `tokenError` string when the grant is dead,
so one broken account never parks the whole delivery. The OAuth facility's own
secrets, the client record's `clientSecret` and an account's `tokenRef`, are
never injected, and every injected secret value is scrubbed out of whatever
crosses back over the runner boundary.

`settings` is a flat map of name to value: one entry per core `setting` or
`secret` record whose id sits under the bundle's own id, keyed by the part of
the id after it, so a bundle shipping `<authority>/<package>/apiKey` reads it
as `config.settings.apiKey`. A `secret` arrives as the material itself, held
to the runner boundary by the same scrubber. The key is absent when the bundle
ships no settings, and one setting's own key is absent when nobody has written
its value at all, so a body that needs one refuses in its own words
([record 0076](decisions/0076-a-bundle-ships-its-settings-as-core-setting-and-secret-records.md)).

**Units come from the repository's unit graph.** `host.units.convert`,
`canonical` and `converts` are host calls answered by the repository's
[unit and conversion records](units.md), loaded at the invocation's first
unit call and kept for the rest of it; there is no Python copy of them. No
grant gates them, and each call charges one call against the invocation's
budget. A value holds at most 1000 digits, and a call made after the
invocation's deadline is refused. `convert` takes the value as digits (a
`str`, an `int` or a `Decimal`; a `float` is written as its shortest repr),
reads any spelling of either unit (an id, a code or an alias: `°C`, `kWh`,
`mmHg`) and answers a decimal `str` in the target unit's id: every digit
when the result has a finite decimal expansion (37 `Cel` is exactly 98.6
`degF`), else 20 significant digits (72.4 `kg` is 159.61467782185136844
`lb`, rounded), and at most 1000 digits, so the answer can be written back.
A longer one is rounded to the fraction digits its integer part leaves, and
one that cannot fit raises a `HostError`. The answer's `exact` attribute is
`False` exactly when it was rounded, or when the route crossed an
expression conversion. `delta=True` converts a difference, dropping every
offset: a deviation of 0.3 `Cel` is 0.54 `degF`. `delta` is a keyword and a
bool; a fourth positional argument or `measure=` raises `ValueError`. Two units no route joins
(`kg` to `J`) raise a `HostError` carrying the engine's refusal.
`canonical` answers the unit id a spelling resolves to, and raises for a
spelling no unit answers. `converts(a, b)` is `True` where linear
conversions join the two units, which is when a filter, a bound or an
aggregate converts between them, and `False` otherwise, a spelling no unit
answers included.

**`host.observed` builds observed values in the body.** It is pure Python and
writes nothing; [observations](observations.md) has the rules its output
meets. `trace(points, ...)` packs `[(at, value)]` or `[(at, code)]`,
each `at` a timezone-aware `datetime` and a value `None` where the source had
nothing, into the property maps a trace kind (one binding core's
`observed(packed)`) admits: one map per fixed UTC period (`period`, aligned to
the epoch, so `PT1H` is the UTC hour), split where the points' UTC offset
changes so each map has one offset, and split again before a map passes
20,000 points or 1 MiB less 64 KiB of JSON with the `stats` the engine
stamps on it (the 64 KiB is left for the properties the body adds, such as
`origins`). A map takes `every` where the points are regularly spaced from
its start and `offsets` in milliseconds otherwise, and names every key it
does not use as `None` (`every` or `offsets`, `values` or `codes`, `unit` on
a trace of codes, and `source`, `about`, `channel`, `hold`, `resetRule`,
`wrapAt`, `delta` and `circular` where not given), so a put over a period
stored in another shape or with other reading rules replaces them. Points
that are all `None` make a trace of codes when `unit` is `None` and of
numbers otherwise. `start` and
`end` bound the span the delivery covers: each map claims only the part of
its period inside `[start, end)`, so two deliveries that share an hour write
two maps side by side, and a point outside them raises. A counter with
`reset_rule="wrap"` needs `wrap_at`; `delta=True` marks temperature
differences and `circular=True` angles. Ids are the caller's: compose each from
`period_id(doc["at"], period)`, which writes `at` in UTC at the period's
resolution (`2026-10-07T06` for `PT1H`) and adds the finer fields a split
part's later start needs (`2026-10-07T06:40`). `local_day(at, offset)` is the
civil date at that offset, the day a daily summary belongs to.

`decimal`, `duration` and `instant` write a number, a length of time and an
instant in the one spelling the engine stores: digits without an exponent
(a float is its shortest repr written out, so `1e-05` is `0.00001`), the
canonical ISO 8601 duration to the microsecond, and RFC 3339 UTC.
`percent(part, whole)` is part over whole as a `%` quantity rounded half up
to two places, the shape of a night's `efficiency`, and None where the whole
is not above zero. `record_id(provider, account, *parts)` joins
`<provider>/<part>/...` into an id and hashes it through `host.ids.external`
only where it would leave the id alphabet or pass 128 bytes. It is the one
rule a provider composes its mirror row ids by and an adapter its output
ids by.

The readers are what every adapter reads a mirror row through, so two
adapters cannot read one field two ways. `number` writes a JSON number as
the digits it was sent with, a whole float whole (`26.0` is `26`), and
answers None for anything that is not a finite number; `quantity(value,
unit)` is that beside the unit as the engine stores it. `parse_instant`
reads RFC 3339 with its offset, and None for a timestamp without one;
`utc_offset` is the minutes east of UTC of a designator (`+03:00`, `-0530`,
`Z`) or an aware datetime. `ref_id(reference, kind)` is the id a stored
reference names, in either spelling, with only the kind's prefix taken off.
`sleep_name` and `workout_name` write the `name` heading a sleep and a
workout carry, on the clock they were recorded on: `Night of Fri 10 Oct`,
`Nap, Sun 12 Oct 14:30`, `Running, Sat 11 Oct 08:43`, and ` UTC` after the
time where the offset is unknown. `host.units` asks the engine each
question once per invocation, so a body need not keep its own memo.

`reconcile(origins, outputs, *, owned, adapter=None)` is the per-origin
loop every health adapter runs, and the one call here that reads and
stages. `origins` is the path of the row the outputs come from (a list
where one delivery answers for several); `outputs` maps `(kind, id)` to the
properties the row implies now; `owned` maps each output kind to every
property the body sets on it. It reads the stored records of those kinds
whose `origin` or `origins` names the path, page by page (another
reference, such as `derivedFrom`, does not count). That read needs no grant
for the row the delivery's envelope names; every other origin's kind must
be in `permissions.reads`. It then reads by id each
output that read did not find, 500 ids to a call against the read budget,
because another origin may hold it: an hour's trace built from several rows
names all of them. Then it:

- writes each output in one put naming every owned property, `None` for
  one the row no longer implies, which the put clears;
- leaves unwritten an output that already holds those properties,
  `revision` aside;
- writes `revision` as the higher of the one given and the one stored,
  because the write path refuses a falling revision and a delivery that
  reads its rows as they stand computes a lower one only when a row it was
  built from went away;
- deletes every output the origin's read holds that `outputs` does not
  name, and never one only the read by id found.

It answers `{"written": n, "unchanged": n, "deleted": n}`, stamps `adapter`
on every output where given, and takes `stored=` where the body has
already read the records.

The example is an adapter in a sample, so its kinds are the copy's, in `~`,
the repository's own namespace, in every repository that adds it. Adding the
sample moves a kind reference its code spells whole under the sample's
authority (`"samples.substrate.reamde.dev/observations/trace"`) to `~`, and
nothing else in the code, so a body that builds a name from parts spells `~`
itself
([decision 0189](decisions/0189-the-observation-source-kind-stays-in-the-observations-sample.md),
[decision 0259](decisions/0259-a-repositorys-own-kinds-live-in-the-local-namespace.md)).

```python
home = "~"  # the copy's own namespace, in every repository
device = "chest"
docs = host.observed.trace(
    [(sample_time, sample["bpm"]) for sample in samples],
    metric={"ref": home + "/observations/metric/health/heart_rate"},
    source={"ref": home + "/observations/source/strap/%s/%s" % (account_id, device)},
    unit="1/min", form="gauge", hold="PT4M")
for doc in docs:
    period = host.observed.period_id(datetime.fromisoformat(doc["at"]), "PT1H")
    host.effects.put(home + "/observations/trace",
                     "strap/%s/%s/heart_rate/%s" % (account_id, device, period), doc)
```

**Two ceilings.** `host.log(msg)` and `print` write a line to the server log
the moment the body writes it, as `substrate: function log` with the function,
an `invocation` id and the `delivery` key, so a body the runner kills at its
`timeout` has still said where it was; the kill itself follows as `substrate:
function invocation failed` under the same `invocation`, with the whole error
and its traceback. An agent that called the function reads what the body raised
and no traceback. A line is truncated at 4096 characters, and an invocation
keeps 200 of them, with the rest counted in one last line rather than kept. The parent also enforces the line and
frame limits before keeping or forwarding logs. A child that exceeds
the protocol limits is stopped and its invocation fails.
One message between a body and the
runner is a single JSON line capped at **8 MiB**, and a response that would
exceed it is replaced by a clear error rather than a truncated frame, which is
the real reason a body that walks a provider pages instead of returning
everything at once.

## Two invocations over one record

Nothing stops two invocations of one function running over one record at once:
an on-request trigger fires while a scheduled one is mid-drain, or an operator
calls the function directly beside either. For a provider sync that means both
read the account's cursor, both advance it, and one write wins — duplicated
work (pages re-read, hydration re-queued), never lost data. The engine offers
no lock for this, because the dispatcher does not know which records an
invocation is about to work: a scheduled sweep is one delivery over every
account, its on-request twin is one delivery per account. The body knows, so
the body says so, with a guarded write
([0093](decisions/0093-a-guarded-write-may-declare-that-losing-is-normal.md)).
Two walks of one record trigger never overlap, a wake's included
([0182](decisions/0182-a-record-trigger-is-walked-by-one-caller-at-a-time.md));
this section is about two triggers, a direct call beside one, or a hand
retry of a parked delivery (`retry`), which takes no walk hold and can run
while a walk of the same trigger delivers a newer change for the same
account.

**Stamp the version you read, and declare that losing is fine.** The version is
already in hand — `envelope["record"]["version"]` for a record delivery,
`config["accounts"][n]["version"]` for a provider's account — so the guard costs
no read:

```python
acct = config["accounts"][0]
host.effects.patch(acct["kind"], acct["id"],
                   properties={"syncCursors": cursors},
                   if_version=host.version(acct), on_conflict="yield")
```

The winner's write lands. The loser's whole delivery rolls back, writes
nothing, and settles as a skip naming the conflict — no park, no alarm, and the
cursor never goes backwards.

**Claim first if the duplicated WORK is the cost.** A non-paged body's effects
all commit at the end, so a losing invocation has already done the work by the
time it finds out. A [paged](#the-sdk) body commits each page before the next
runs, so it can stake the record on its FIRST page and do the work from the
second:

```python
def main(input, host):
    cur = host.page.resume()
    if cur is None:                       # page 0: claim, do nothing else
        acct = host.config()["accounts"][0]
        host.effects.patch(acct["kind"], acct["id"],
                           properties={"syncRun": run_id},
                           if_version=host.version(acct), on_conflict="yield")
        return {"more": host.page.more({"run": run_id, "stage": "user"})}
    ...                                   # page 1+: this invocation owns it
```

A second invocation that starts at the same moment stamps the same version and
yields before it fetches anything; one that starts later reads `syncRun` off the
account, sees a run in flight and returns. Two rules bound it: a claim is held
for the length of ONE drain, not across invocations — there is no expiry and no
reaper, so a body that wants to know whether an old claim is dead writes a
timestamp beside it and decides for itself — and a conflict AFTER a page has
committed is an ordinary park, because by then this invocation owns the chain
and dropping it would strand the pages it already wrote.

Through the [call API](#driving-triggers) there is a caller to tell, so a
yielded conflict is answered rather than swallowed: the call fails `conflict`,
the same 409 a stale `ifVersion` has always produced.

## Host call

`host.functions.call(function, input)` runs another function to completion
inside the caller's invocation. The runner refuses a target outside the
caller's `permissions.call` and `permissions.agents` grants and charges the call budget before executing; the
engine refuses a target already on the call stack (direct and mutual recursion
both) and one that would exceed the causal-depth cap. The callee gets its own
fresh read budgets and its own timeout (bounded by the caller's remaining
deadline), and its output returns to the calling body. Its effects do not apply
on the spot: they accumulate, decoded against the callee's own capability
envelope, and land in the caller's delivery transaction, sub-call effects first
in call order, all under the delivery's actor. One delivery is one transaction,
so a caller that fails after a sub-call rolls the sub-call's writes back with
it.

### Running an agent

`host.agents.call(agent, input)` runs an agent the body names under
`permissions.agents` to settlement and returns
`{"reply": ..., "thread": ..., "status": ...}`
([0121](decisions/0121-a-function-body-runs-an-agent-under-permissions-agents.md)).
`input` becomes the agent's first user message: a string as written, anything
else as JSON. An input that carries a secret injected into the body (its
bundle config or an account token) verbatim is refused before the agent runs,
because the message commits to the changelog and goes to the LLM provider.
The gates are a function call's: the runner checks the grant and
charges the call budget, and the engine refuses an agent whose bundle is
disabled, an agent already on the call stack, and a call past the causal-depth
cap. The call stack carries on into the agent, so a tool of that agent that
names a function already running is refused as recursion.

The agent's writes do not wait for the caller. The loop commits its thread,
its messages and its tools' effects as it runs, under the agent's own actor and
`permissions.writes`, so a caller that fails afterwards leaves them in place.
When the body runs as an agent's function tool, the calling agent's effective
emit caps those writes, as it caps a sub-agent's
([emit ceiling](agents.md#sub-agents-budgets-and-the-emit-ceiling)): an agent
that may not write a kind cannot reach it through a tool's agent.
They are not counted in the caller's effects: a body that only runs an agent
records `ran = 0` on its run and answers `effects: 0` on the call API. So that
a retry does not repeat them, a trigger delivery claims itself in the
transaction that opens the thread, as an agent trigger does before its loop:
the cursor or fire state moves there, and the delivery is listed under the
trigger's failures as in flight until the body settles. A second dispatch of
the change finds the claim and runs no agent, and a crash leaves the claim,
which the first trigger pass after the restart reruns once: the body runs
again from its start, and its agent under a fresh thread. A guarded write that yields its version race after the thread
opened settles as a skip, and the skip retires the claim. A delivery that fails
after the thread opened parks on that attempt, also when the dispatcher is
stopping. A call under an
`Idempotency-Key` binds the key to the first thread, so a repeat is `409
conflict` naming it ([idempotency](api.md#idempotency-and-retries)). A retry of
the parked delivery by hand runs the agent again. On a record delivery every row
the agent writes names the delivery's change as its cause, and the thread's
first message is attributed to the calling function.

A trigger never delivers a function the writes of the agents it grants, as it
never delivers a function its own writes. Without that, a function watching a
kind its agent writes would wake on each row the agent wrote, until the
causal-depth cap stopped the chain. The cost is that the function also misses
those agents' writes from their other runs. The agent runs
inside the caller's `timeout`: its deadline is the earlier of its own
`budgets.deadlineSeconds` and the caller's, and when that passes it settles its
thread and the caller fails its timeout. A function's timeout is
at most 60s, so a body that runs an agent declares one that covers the
agent's work.

```python
def main(input, host):
    out = host.agents.call("samples.substrate.reamde.dev/notes/titler",
                           {"text": input["args"]["text"]})
    return {"output": {"title": out["reply"], "status": out["status"]}}
```

## Triggers

A function does not watch anything. A **trigger** is a data record of
`substrate.reamde.dev/core/trigger`, console-editable and `substratectl apply`-able like
any other, that binds one source to one callable and owns the delivery. Here
is the trigger that drives the function above:

```yaml
kind: substrate.reamde.dev/core/trigger
metadata: {id: readinglist-fetch-on-page}
data:
  properties:
    enabled: true
    source:
      record:
        kinds: [samples.substrate.reamde.dev/readinglist/page]
        ops: [create]              # create | update | delete
        when: 'record != null && record.properties.fetch == "pending"'
    callable: substrate.reamde.dev/core/function/samples.substrate.reamde.dev/readinglist/fetchpage
```

`source` is required and takes exactly one arm:

- A **`record`** arm subscribes to the [changelog](changelog.md): the trigger owns
  a cursor and, for every committed change to a matched kind and op whose
  `when:` guard passes, delivers the callable the record's **current** state.
  Each entry in `kinds:` is a kind reference, `<authority>/<package>/*` for one
  package, `<authority>/*` for every package an authority publishes, or `*` for
  everything; those four spellings are the whole glob grammar. `ops:` omitted means all three, and its three words
  are change classes rather than write verbs: a `put` that created the row is
  a `create`, a `put` over a live row is an `update`
  ([change verbs](changelog.md#change-verbs)). Optional
  `coalesce: true` keeps only the latest matched change per record in a batch.
  A new trigger's cursor starts at the changelog's head, so it delivers what
  happens next. Optional `fromStart: true` starts it at 0 instead, the
  position a replay from 0 sets, so the trigger also delivers the matching
  changes written before it existed. It is read once, when the trigger is
  created: an edit never moves the cursor. An adapter sample declares it, so
  adding the adapter after its provider has synced converts the rows
  already there.
- A **`schedule`** arm fires the callable on an RRULE `recurrence` (with a
  `timezone` and optional `startsAt`), with no changelog entry underneath and no
  guard. Optional `missed` says what the trigger does with occurrences it
  missed while the server was down, the trigger disabled or a repository
  restored to an older fire state
  ([0267](decisions/0267-a-schedule-trigger-says-what-it-does-with-runs-it-missed-and-runs-the-latest-by-default.md)).
  `latest`, the default, fires the newest due occurrence alone, and the fire
  state moves over the ones before it: a sync that was off for a week runs
  once, not 168 times. `all` fires every occurrence once, oldest first, at
  most ten per dispatcher pass however long the pass lasts, or per turn of an
  agent's trigger behind the pass, and none is coalesced away: the choice for
  a trigger whose every occurrence is work of its own, such as a reminder per
  occurrence. A failed occurrence of an `all` schedule stays parked when a
  later one settles, for its own retry. A trigger an edit makes a schedule
  takes its fire state at that edit, as a created one does, so its first fire
  is the next occurrence.
  The trigger's optional `arguments` property is a map of named arguments
  each fire, and each retry of a parked one, hands a function as
  `input["args"]`, so one function serves several schedules. The map is
  checked against the function's declared `arguments:` when the trigger is
  written and again at every fire; a fire the live declaration refuses parks
  after one attempt. `arguments` is refused on a record or webhook source,
  on an agent, and on a function that declares no `arguments:`. Every write
  to the trigger re-checks the whole record, so once the function narrows, a
  patch that only sets `enabled: false` is refused too: the patch must fix or
  drop `arguments`. A manual run (`POST .../run`) passes no `arguments`
  ([decision 0110](decisions/0110-a-schedule-trigger-passes-declared-arguments-to-its-function.md)).
- A **`webhook`** arm is a public endpoint: `POST
  /webhooks/{repository}/{trigger}`, where `repository` is the repository's
  id, as the trigger's status gives it out, or its authority, and `trigger`
  the record's id,
  delivers one fire carrying the request
  ([the delivery envelope](#the-delivery-envelope)), and an authenticated wake
  delivers one bare fire. By default, an endpoint without a key or
  signature accepts every POST that reaches it. Send a declared `key`
  as `Authorization: Bearer <key>`. The default policy also accepts it as a
  trailing path segment or as `?key=`. `substratectl
  trigger status` prints the path; the key stays on the record
  ([decision 0045](decisions/0045-a-webhook-trigger-is-a-public-endpoint-with-an-optional-key.md)).
  A webhook trigger a publisher shipped, one a builtin or published
  package's install or upgrade wrote, is enabled only with a `key` or a
  `signature`: a write that leaves it enabled with neither is refused,
  naming the trigger and its package, and so is the console's Resume, a
  patch of `enabled` alone. Such a package ships its webhook disabled and
  keyless; the owner sets the key in the write that enables it, or approves
  the app that sets it up, which writes both at once
  ([apps](apps.md#ask-for-set-up)). An install of a package that ships one
  enabled with neither is refused. By default the owner's own trigger
  and one an added sample shipped keep the open endpoint. A trigger an older server
  let its owner enable keyless stays as it was: the server logs it whenever
  the repository opens, and the next write must key it or turn it off
  ([decision 0248](decisions/0248-a-webhook-trigger-a-publisher-ships-is-enabled-only-with-a-key-or-a-signature.md)).
  A server running with [required webhook authentication](operations.md#webhook-authentication)
  checks every enabled trigger, including existing ones and those a sample
  adds. It requires a key or a signature covering a timestamp and refuses
  keys in URLs.
  `headers` is the list of header names the callable reads, each matched
  case-insensitively by exact name (`^[A-Za-z0-9-]{1,64}$`, at most 32, no
  duplicates): a fire carries those and the ones that describe the body
  (`content-type`, `content-length`, `content-encoding`, `user-agent`,
  `date`), and nothing else. Declaring `authorization`,
  `proxy-authorization`, `cookie` or `set-cookie` is refused at write time,
  because the door never forwards the credential it was reached with, and so
  are `host` and `transfer-encoding`, which the HTTP server consumes before
  any handler sees the request. A
  trigger written before this rule, with `webhook: {}` or `webhook: {key: …}`,
  now receives the body-describing headers alone: the record declares, or the
  header does not arrive
  ([decision 0097](decisions/0097-a-webhook-trigger-declares-the-headers-its-callable-reads.md)).
  `signature` is the provider's HMAC, which the door verifies before it
  stores the request ([webhook signatures](#webhook-signatures)).
  `maxBody` is the bytes a request's body may carry, or a multipart
  request's text parts together: 1 MiB (1048576) when absent, at most 8 MiB
  (8388608). The door reads the trigger, and checks its key, before it reads
  a byte of the body, so a request that names no trigger, or a keyed trigger
  without its key, is never read past the default. A sender has 30 seconds
  per started MiB of the bound to deliver the body. An agent callable reads
  at most 1 MiB whatever `maxBody` says. Apple Health's trigger declares
  8 MiB, because a day of minute-grouped samples passes 1 MiB.

`callable` is a [reference](data-model.md#property-types) naming the function
or [agent](agents.md) to run, written as one `<kind>/<id>` path (the example
above): the kind is `substrate.reamde.dev/core/function` or
`substrate.reamde.dev/core/agent`, and the id is that callable's own reference.
`enabled` defaults to true, and setting it false stops delivery without losing
the cursor's position. `label` is an optional short name: the trigger's title
reads it, and a trigger without one is titled by its callable, so several
triggers on one function list apart once each carries a label. Every trigger write is admitted: the guard must
compile, the recurrence and timezone must parse, and the callable must resolve
to a registered callable of its kind.

**The body a delivery runs is the one the last apply landed.** A dispatcher
pass reads its triggers once and can then run for minutes — a paged drain, the
retry backoffs, a repository's whole trigger set — so the callable is resolved
again in the moment before each delivery rather than once per pass. An apply
that lands mid-pass reaches the very next delivery, and a callable that
disappeared in that window skips the delivery with its cursor standing still,
exactly as one that was already gone when the pass loaded
([#576](https://github.com/geoah/substrate/issues/576)).

**A matching write starts a pass.** A commit that appends a change a record
trigger may deliver asks the dispatcher for a pass of its repository, and the
callable runs without waiting for the dispatcher's tick
([decision 0378](decisions/0378-a-commit-asks-the-dispatcher-for-a-pass-and-the-tick-stays-behind-it.md)).
Asks coalesce: a repository has one pass at a time, and one that commits asked
for starts at least 250 ms after the last one started, so a burst of a thousand
writes is a few passes. Such a pass runs the record triggers alone, for 5
seconds and the delivery in hand, and leaves the rest to the tick. Schedules,
the retries of temporary failures and the resumes of webhook requests keep the
pace of the tick, every 5 seconds by default (`SUBSTRATE_TRIGGER_INTERVAL`),
which also delivers any change whose ask was lost. Two kinds of change wait for
the tick: one the engine writes by itself, with no change as its cause (an
alert, say), and one that only a trigger with `coalesce: true` matches whose
callable is an agent or a function that may call one. Each run of a model is
paid for, so its changes still collapse over the tick.

**A pass runs schedules beside the record triggers and gives each trigger a
budget.** One dispatcher pass over a repository has two lanes that run at the
same time. The record lane walks the record triggers in id order. The
schedule lane fires every due schedule occurrence, then looks again every 5
seconds until the record lane is done, so an occurrence that falls due while
record backlogs drain starts within about 5 seconds
([decision 0147](decisions/0147-a-pass-runs-its-schedule-triggers-in-a-lane-beside-its-record-triggers.md)).
The schedule lane fires up to four triggers at once
(`SUBSTRATE_TRIGGER_LANE_WORKERS`), each trigger's occurrences one at a time
and oldest first, so the syncs due at the top of the hour start together
instead of one after another
([decision 0150](decisions/0150-a-schedule-lane-fires-its-due-triggers-in-parallel-one-fire-per-trigger.md)).
Triggers that name the same Python function still fire one after another:
the runner keeps one process per function and sends it one invocation at a
time. The record lane delivers one at a time. A trigger never has two
deliveries in flight from the dispatcher, but a schedule fire can run while a
record trigger delivers, so two invocations of one function can overlap
([two invocations over one record](#two-invocations-over-one-record)). Each
trigger gets 30 seconds of its lane: past that it stops after the delivery in
hand and the lane moves on, and the next pass resumes from its cursor. A
record trigger with a slow callable and a long backlog therefore takes many
passes to drain, and holds back neither the schedules nor, for longer than its
30 seconds, the record triggers after it
([#638](https://github.com/geoah/substrate/issues/638)). The budget is per
trigger and the pass as a whole has none: a trigger can overrun its 30
seconds by the one delivery in hand. The cursor still moves only past rows
that were delivered or matched nothing. A `wake` runs without the budget and
drains to head.

**Agents run behind the pass.** An agent works for minutes where a function
takes seconds, so a pass does not wait for the agents that triggers name
([decision 0353](decisions/0353-an-agents-trigger-runs-behind-the-pass.md)).
It puts each trigger of an agent that has something to do in a queue and goes
on. It still waits for a function that calls an agent. From the queue a
repository works on up to four of its record triggers and up to four of its
schedule triggers at once, the longest wait first
(`SUBSTRATE_TRIGGER_LANE_WORKERS`). A turn is what it would be in the pass: 30
seconds and the delivery in hand, after which a trigger with more to do waits
again, behind the others. A trigger has one turn at a time. Two record triggers
of one agent have theirs one after the other as well, since they often tell of
one thing. What an agent writes reaches the triggers that listen to it with a
later pass.

**One walk per record trigger at a time.** A pass's turn and a `wake` take
the same per-trigger hold in the process, and neither waits for it. A wake
that finds a pass or another wake walking the trigger runs nothing and
answers `{"ran": 0}`; the walk in progress or a later pass delivers the
woken rows. A pass's turn that has spent its budget stops after the delivery
in hand, so the woken rows may wait for a later pass. A pass that finds a wake
walking the trigger moves on and comes back at its next pass. Without the
hold, a pass could skip a change a wake's paged delivery had already
acknowledged and move the cursor, and the wake's park would lose the cursor
swap with no failure recorded
([0182](decisions/0182-a-record-trigger-is-walked-by-one-caller-at-a-time.md)).

**A record trigger reads only the kinds it names.** The dispatcher's
changelog read asks Postgres for the entries of the source's kinds past the
cursor, and moves the cursor over every other entry in one step
([#637](https://github.com/geoah/substrate/issues/637),
[decision 0123](decisions/0123-a-trigger-read-names-its-kinds.md)). Each
batch reads each named kind in seq order from the cursor through the
`(repository, kind, seq)` index and stops at 200 entries, so a batch reads
at most 200 entries per kind and sorts nothing, however dense the kind is.
A drain, and a `replay` from seq 0, therefore read the kinds' entries and
not the whole changelog. A package or authority glob matches against the
kinds the changelog holds at each read, so a kind whose first entry lands
mid-drain is read too. A `*` source still reads every entry.

The `when:` guard is the one place [CEL](https://cel.dev) survives. It is a
boolean over three read-only bindings, `change`, `record` (null after a
delete), and `repository`. There is deliberately no clock and no way to fetch
other records: a guard is a cheap filter, not the computation. The computation
is the function body.

### Webhook signatures

A webhook trigger that declares `source.webhook.signature` has the door check
each request's signature before the body becomes a blob, before a delivery is
appended and before anything runs. The repository keeps no trace of a
request that fails. On a trigger with no `key` the door answers it `404`, the
answer it gives every refusal, so a POST cannot tell that the repository has
the trigger installed; for the same reason, a body it cannot read, one past
`maxBody` and headers past the cap are `404` there too, never `400`, `413` or
`431`. A request that carried the trigger's `key` already
proved it knows the endpoint, so it is answered `401` with the body `webhook
signature refused`, which tells the sender the signature is what failed. The
secret stays in the server, so the callable verifies only what the door
cannot
([decision 0164](decisions/0164-a-webhook-signature-is-verified-by-the-host-when-the-trigger-declares-one.md)).
This is WHOOP's documented scheme as a trigger declares it:

```yaml
source:
  webhook:
    signature:
      algorithm: hmac-sha256
      signatureHeader: X-WHOOP-Signature
      timestampHeader: X-WHOOP-Signature-Timestamp
      timestampUnit: milliseconds
      maxSkew: PT5M
      message: "{timestamp}{body}"
      encoding: base64
      secret: oauthClientSecret
```

| Field | Required | What it is |
| --- | --- | --- |
| `algorithm` | yes | `hmac-sha256`, the one the door computes |
| `signatureHeader` | yes | the header the provider puts the signature in |
| `timestampHeader` | no | the header carrying the signed Unix time, in decimal digits with no leading zero |
| `timestampUnit` | with `timestampHeader` | `seconds` or `milliseconds`, the unit of that time; refused without `timestampHeader`. The door never guesses it from the value: under `{timestamp}{body}`, the header `1791720000` with the body `123456` signs the same bytes as `1791720000123` with `456`, and a reader that took both units would admit either |
| `maxSkew` | no | how far that time may sit from when the door received the request: an ISO duration from `PT1S` to `PT1H`, `PT5M` when absent; needs `timestampHeader` |
| `message` | no | the signed bytes as a template: literal text, `{body}` exactly once (the raw body, byte-exact) and `{timestamp}` exactly when `timestampHeader` is declared; `{body}` when absent |
| `encoding` | yes | `hex` or `base64`, how the header spells the MAC |
| `secret` | yes | `substrate.reamde.dev/core/secret/<id>` for a [`secret` record](bundles.md#settings), or `oauthClientSecret` for the client secret of the callable's bundle's OAuth client input |

The door refuses a request whose signature header is missing or does not
match, whose timestamp is missing or outside `maxSkew`, whose body is
multipart (the door keeps no raw bytes of one), or whose secret does not
resolve: a missing or empty `secret` record, or a bundle whose `config` holds
no client secret yet. A secret that does not resolve is also logged for the
operator, at most once a minute per trigger, each line counting the refusals
since the last one, because anyone who posts reaches that check. The key is
checked first and a wrong one answers `404`, so a trigger may carry both. A
store that fails while the door reads the secret refuses nothing: the door
answers `500`, stores nothing, and checks the sender's retry afresh.
`oauthClientSecret` on a callable whose bundle declares no `oauth2` block is
refused when the trigger is written. A `secret` record whose id sits under a
bundle's prefix is also injected into that bundle's functions
([decision 0076](decisions/0076-a-bundle-ships-its-settings-as-core-setting-and-secret-records.md)),
so a secret meant for the door alone takes an id outside every bundle's
(`webhooks/github`).

A repeat of the same verified MAC under the same repository and trigger
inside the signed timestamp's `maxSkew` gets `202` with the first fire id.
The door writes no second request. While the first is still being stored,
a repeat gets `503` with `Retry-After`. The id derives from the repository
id, trigger id and decoded MAC. A restart recovers it from the spool file
name or, after the drain, the receipt written to Postgres in the same
transaction as the pending delivery. Receipts expire just past two hours
from admission, covering the full range of a timestamp up to an hour ahead
and a `maxSkew` of up to an hour. A stale signature is always refused.
Receipts share the idempotency table's cleanup and are absent from the
archive.

A provider that signs the same event again with a new timestamp produces a
new MAC. A signature without a `timestampHeader` has no freshness window,
and each valid request is a new delivery. Deduplicate these cases by the
provider's event id inside the signed body. The signature covers the
timestamp, if present, and the body alone. The headers a trigger keeps
through `headers` reach the callable unsigned, and `signatureVerified`
says nothing about them.

The door reuses a signing key it resolved for up to five seconds, so a
stream of requests does not open the sealed secret once each. A secret
rotated inside that window is checked against the old one until the window
passes; an edit of the trigger takes effect at once, and a secret that did
not resolve is looked up again on the next request.

With required authentication, a resume or retry first checks that the
trigger still meets the policy and the stored request carries proof of a
key, an app grant in its place or a verified timestamped signature at
admission. A request without proof, including one from before the server
recorded it, parks before any function or agent runs. Adding a key later
cannot authorize an earlier delivery.

Once the policy allows delivery, the signature check works as follows.
A request whose signature the door verified carries `request.signatureVerified: true`,
and a resumed pending delivery or a retry by hand runs it without checking
its timestamp again, however long after `maxSkew` it runs. A request stored
while the trigger declared no signature carries no such mark. Once the
trigger declares one, the resume, a retry by hand and the rerun of an
interrupted agent delivery check that request's kept body and headers
against the declaration, measuring the timestamp against `fire.at`, when the
door received it, to the microsecond. An envelope stored before `fire.at`
kept a fraction of a second names only the whole second: the check then
uses the receipt the door recorded in the request's admission entry, and
without one treats the receipt as the start of that second. A request that
verifies runs. One that does not, because
it is unsigned, its signature header is not among the headers the trigger
kept, or its signature does not match, is parked with an error starting
`webhook signature refused at delivery`, and the callable never runs it. A
declaration that signs no timestamp checks the body alone and never reads
the receipt. A store that fails during the check refuses nothing: the
delivery is retried like any other transient failure.

## What makes this safe to run unattended

- **Idempotent by construction.** A function composes its own ids, `put`
  upserts, and identical writes are suppressed. Replaying a trigger over the
  whole changelog is a no-op where it already ran. The dispatcher advances a
  record trigger's cursor and writes its `triggerrun` record in the same transaction
  as a function's effects, so substrate-side consequences are effectively-once
  and no crash leaves effects with no record of the delivery. An
  [agent](agents.md) delivery claims the cursor before its loop runs and
  completes the claim after: a crash mid-loop leaves the delivery parked under
  `…/parked` as interrupted, the first trigger pass after the restart reruns
  it once, and a run interrupted twice waits for a hand.
  External consumers get an at-least-once floor, made safe by the same id
  composition.
- **No loops.** Every function-authored write records the change that caused
  it, and a trigger never delivers writes made by its own callable's
  [actor record](api.md#actors). A function and an agent are each an actor
  record of their own, linking the callable's record, so two packages
  declaring a callable of one name are two actors and neither reads as the
  other's echo. A function
  that grants agents under `permissions.agents` is not delivered those
  agents' writes either ([running an agent](#running-an-agent)). A causal chain deeper
  than the engine's cap (16) parks instead of spinning.
- **No wedging.** A delivery that keeps failing is parked (3 attempts with
  backoff; a deterministic trip like an allowlist or budget violation, an
  installation retired by a redeploy mid-delivery, or a failure after the body
  ran an agent, parks on the first, and a temporary failure parks on the
  first and is retried over minutes,
  [when a delivery fails](#when-a-delivery-fails)) and the trigger's cursor moves on. A false `when` is a skip, not a
  failure, and so is a guarded write that yielded its version race — a race two
  triggers are designed to have is not an operator's problem
  ([two invocations over one record](#two-invocations-over-one-record)).

## Driving triggers

Delivery bookkeeping lives on the trigger, not on the function, and the verbs
that drive it live at the trigger resource, under
`/api/v1/substrate.reamde.dev/core/trigger/…` (a resource's verbs live at the
resource). No path carries a repository segment: the bearer token implies the
repository.

- `GET …/trigger/status` is the one collection-level verb: every trigger's
  kind, callable, cursor, head, lag, last fire, next fire (for one on a
  schedule that has a run to come), parked count, pending count
  (accepted webhook requests whose fire has not settled) and in-flight count
  (deliveries the server runs now, a record trigger's included) in a single
  answer. `lastPassAt` is when a dispatcher pass, or an agent's turn behind
  it, last reached a record or schedule trigger, and `lastDeliveredAt` when a
  delivery of it last settled (ran, skipped or parked past). The server
  process keeps those two in memory, not in the database, so a restart clears
  them and a webhook trigger carries neither. A trigger with lag and an old
  `lastPassAt` is one no pass reaches, or an agent's that waits for its turn.
  `substratectl trigger status` prints them as `LASTPASS` and
  `LASTDELIVERED`. An agent trigger whose deliveries wait at a spend cap
  carries `held` ([the daily spend cap](agents.md#the-daily-spend-cap)),
  printed as `HELD`, and so does a trigger of a function that runs on the
  operator's key while the day's allowance leaves less than its price
  ([operator defaults](operations.md#operator-defaults)). There is no per-trigger `status`.
- `POST …/trigger/{id}/replay` takes `{"from": seq}` and resets a
  record-sourced trigger's cursor for a retrospective run.
- `POST …/trigger/{id}/run` takes `{"kind": …, "id": …}`, both required, and
  synthesizes one delivery of that record's current state (guard applied,
  source filter not, cursor untouched).
- `POST …/trigger/{id}/wake` scans now: a webhook fires once with no
  `request`, a record trigger drains its backlog to head (the dispatcher's per-trigger
  budget does not apply) unless another walk of it is in progress, in which
  case it answers `{"ran": 0}` and the walk in progress or a later pass
  delivers, a schedule checks its
  due occurrence.
- `POST /webhooks/{repository}/{trigger}` delivers the request in the
  envelope and answers `202` with `{"fire": id}` once the request is on
  disk in the repository's spool. A missing, disabled or policy-blocked
  trigger and a wrong key all receive the same `404`
  ([other responses](api.md#webhooks)). The callable's output is never the
  response. The spooled file is the request narrowed as the changelog
  records it (below), sealed under the repository's data-encryption key and
  fsynced before the answer, so the answer never waits for the changelog
  lock ([decision 0167](decisions/0167-the-webhook-door-answers-after-a-sealed-spool-write.md)).
  A drain records each spooled request in arrival order as a `delivery`
  entry that lists it under the trigger's parked failures as `delivery
  accepted`, with `pending: true` so a client never reads it as a failure,
  until the fire settles, deletes the file, and starts the fire
  ([decision 0068](decisions/0068-an-accepted-webhook-is-a-pending-entry-in-the-delivery-ledger.md)).
  A spooled request the drain cannot open, or whose admission is refused for
  its own content (a validation error, or a string Postgres cannot store:
  SQLSTATE `22P05` for a NUL, `22021` for bytes that are not UTF-8), is
  renamed `<name>.unreadable` or `<name>.refused`, logged, and passed over, so
  it never holds up the requests after it; any other failure stops the drain
  at that request and retries it
  ([decision 0206](decisions/0206-a-spooled-webhook-request-refused-for-its-own-content-is-set-aside.md)).
  Until the drain has recorded it, a request is in no list and no count, and
  a full spool (10,000 requests or 256 MiB per repository) answers `503`
  with `Retry-After`. A server that stops after the `202` drains the spool
  on its trigger dispatcher's next pass over the repository, and one that
  stops while the fire runs, before its effects commit, runs the fire again
  under the same id on that pass (an operator's process does neither); a
  fire that fails parks the same entry. An agent
  callable's fire claims that entry before its loop, so one interrupted
  mid-loop is parked as interrupted and rerun once, like every agent
  delivery (next item).
- `GET …/trigger/{id}/parked` lists the deliveries the trigger gave up on,
  and the agent runs it is delivering right now: those carry `running: true`,
  a retry of one answers `409`, and the trigger's status counts them as
  `inFlight`, not `parked`. A server that starts finds every agent run the
  last one left unfinished: it settles each `running` thread to `error` with
  the reason `interrupted: the server stopped during the run`, and parks its
  delivery at attempt 1 with an error that says so. The server's first
  trigger dispatcher pass over the repository then reruns each such delivery
  once, through the same path as a retry by hand, and logs one line per
  delivery naming the trigger, the failure id, the callable it ran and the
  outcome as one word (`ok`, `parked`, `canceled`, `running`, `retired`,
  `held`, `capped`, `unavailable` or `error`). Like a retry by hand, the rerun runs the
  trigger as it stands then, callable and arguments included: a trigger
  edited to another callable since the claim reruns the delivery on the new
  one. A function body that runs an agent runs again from its start. This
  covers a row an earlier binary parked as interrupted and a claim a live
  process lost (a canceled request, a panic), whatever their age. Before the rerun
  starts, the row is rewritten to attempt 2 with an error saying it was
  started once more, so a server that stops again during the rerun leaves a
  row no later start reruns. A run interrupted twice waits under `…/parked`
  for a hand, because each run may have spent tokens and written records:
  read its threads, then retry the delivery or forget it. The rerun skips a
  delivery a hand is already retrying, and a retry by hand of one the rerun
  is running answers `409`. A disabled trigger, one whose callable does not
  resolve, or one whose agent is at a spend cap keeps its interrupted
  delivery parked for a hand or the next start, and an operator's process (`repository rebuild`)
  reruns nothing
  ([decision 0151](decisions/0151-an-agent-delivery-a-restart-interrupted-is-rerun-once-at-the-first-pass.md)).
  `POST …/trigger/{id}/parked/{failureId}/retry` re-runs one, and `DELETE
  …/trigger/{id}/parked/{failureId}` forgets one — the two ways a hand ends
  a parked row. A RETRY runs the delivery and settles the row whatever the delivery
  then does: effects, or a `when` that no longer matches, which is a settled
  delivery and not a reason to leave the row parked. A retry whose delivery
  fails AGAIN leaves the row parked one attempt older, carrying the new
  error, and answers `409` `parked` with that error's first line — the
  retry's outcome, not a server fault, so never a bare `500`. A FORGET runs
  nothing and needs nothing to resolve: it is the answer for a delivery that can never be
  made again — the callable uninstalled, the record deleted, the work done by
  another route — and it answers `204`, or `404` when the row is already gone
  ([#579](https://github.com/geoah/substrate/issues/579)). A
  schedule trigger's parked fire also ends without a hand: when a later
  occurrence of the same trigger settles, dispatched or retried, every
  parked fire at or before it is retired through the same unpark, because retrying one would repeat the
  work the settled fire just did. A webhook request's park and an agent run
  a stop interrupted are never retired this way
  ([decision 0142](decisions/0142-a-schedule-fire-that-settles-retires-its-triggers-older-parked-fires.md)).
  Nor is another occurrence's park, when the schedule states `missed: all`
  as the settling occurrence commits, whatever it stated when that run
  began: every occurrence of it is owed, so each failed one waits for its
  own retry, the automatic one of a temporary failure or yours.
  A record trigger's park is retired only by a delivery that stamps a sync
  (the record's kind binds `sync` and the callable is a function of the
  kind's own package): when one settles ok, and the body left the record at
  neither `erroring` nor `throttled`, every older park of a record change
  naming the same record, of any trigger with the same callable, retires
  with it, because the sync read the account as it stands
  ([decision 0178](decisions/0178-a-sync-delivery-that-settles-ok-retires-the-accounts-older-parks-of-the-same-callable.md)). A
  failure's id is the seq of the changelog entry that parked it, so it
  survives a restore ([backups](operations.md#backups)). A webhook request
  is recorded there minus what a replay does not need, from its drain on:
  only the headers that describe the body (`content-type`, `content-length`,
  `content-encoding`, `user-agent`, `date`) and the ones the trigger declares
  in `source.webhook.headers` are kept, the query string is dropped, and the
  body and every inline multipart value are
  stored in the blob store rather than in the changelog; the fire, a resumed
  fire and a retry all deliver the request with those headers, an empty
  query, and the body and parts as they arrived. A retry of an entry whose
  fire this server is running answers `409`.

`replay` answers the cursor it set; `run`, `wake` and `retry` answer
`{"ran": n}`, the number of deliveries that applied effects (a `wake` of a
record trigger that another walk holds answers 0), and a forget
answers no body at all. Every settled
dispatched delivery writes a `substrate.reamde.dev/core/triggerrun` row as the
`system` [actor](api.md#actors), in the transaction that commits its effects and its cursor
or fire-state motion: the trigger, the callable, the mode, the seq or fire id,
the status (`ok`, `skipped` or `parked`), the attempt count and the
applied-effects summary. The callable lands twice from the one value —
`callableRef`, a reference at the function or agent record, which is what
`filter.referencing` follows to read every run of one callable, and
`callable`, the deprecated bare id of that record. A retry by hand of a
parked delivery writes one too, mode `manual`, in the transaction that
settles it: `ok`, `skipped` when the guard no longer matches, or `parked`
with the new error and attempt when it fails again
([decision 0152](decisions/0152-a-hand-retry-writes-a-run-row-and-the-newest-ok-run-outlives-retention.md)).
The newest twenty runs per trigger stay and older ones tombstone. Three
kinds of run are kept beside the twenty: the trigger's newest `ok` run
however old, the parked runs after it, and a parked run whose delivery still
stands parked. A park older than the newest `ok` run whose delivery was
retried or forgotten leaves with the rest
([decision 0178](decisions/0178-a-sync-delivery-that-settles-ok-retires-the-accounts-older-parks-of-the-same-callable.md)).
A manual run and a host call mint nothing.

**A trigger whose deliveries park has one open alert.** The transaction that
parks a delivery, including the open-time park of an agent run a stop
interrupted, also writes a `substrate.reamde.dev/core/alert` record whose
key and id are `trigger.parked/<trigger id>`, at level `error`: `summary`
names the trigger and its callable, `detail` holds the park's error, `count`
the trigger's parked deliveries as its status counts them (an accepted webhook
request and an agent run this server is running are not counted), and `about`
references the trigger, the callable and, for a record trigger, the parked
change's record, each once. A trigger has one alert
however many deliveries park: a park within five minutes of the alert's last
write changes nothing, and a later one rewrites `lastSeenAt`, `count` and
`detail`. A retry that delivers or skips, a forget, and a settled schedule
fire's or sync's retirement recount it, and set `state` to `resolved` once
nothing of the trigger stands parked. A trigger that works again closes it too:
once the newest park is older than `SUBSTRATE_HEALTH_FAILING_AFTER` and a later
run settled `ok`, the next dispatcher pass resolves the alert, while the parked
deliveries stay on the trigger to retry or forget
([decision 0387](decisions/0387-a-parked-deliveries-alert-ends-when-its-trigger-works-again.md)).
The next park reopens it. The owner may put `resolved` by hand. The next dispatcher pass after a trigger is deleted
resolves its alerts
([decision 0177](decisions/0177-a-failing-alert-needs-a-standing-park-and-ends-with-the-last-one-or-its-trigger.md)). The alert is
written under the callable's actor, so a record trigger over `core/alert`
never receives the alert about its own callable: such a trigger, on a function
that calls a webhook or sends an email, is how to be notified, and one whose
code always fails parks once instead of feeding itself
([decision 0148](decisions/0148-an-ongoing-problem-is-one-alert-record-written-under-the-callable-it-is-about.md)). `substratectl alerts` lists the open
alerts, and the console shows them on the provider's, agent's, tool's and
MCP connection's pages.

**A trigger whose every delivery fails for an hour reads `failing`.** The
dispatcher reads each trigger's run rows beside its passes, at most once a
minute, and opens a second alert, keyed `trigger.failing/<trigger id>` at level
`error`,
when an enabled trigger has parked runs since its newest `ok` run, at least
one of them for a delivery that still stands parked (or is being retried),
and the oldest parked run from the first standing one on is older than
`SUBSTRATE_HEALTH_FAILING_AFTER` (`1h` by default). A run a retry by hand writes counts like a dispatched one, and a
skipped run neither starts nor ends the streak. `count` is those parked runs,
`detail` the newest one's error, `firstSeenAt` the oldest one's time, and
`about` the trigger and its callable; a later refresh of the open alert counts
from its `firstSeenAt`. The next `ok` delivery of the trigger, dispatched or
retried by hand, resolves it in the transaction that settles the delivery;
so does the transaction that ends the streak's last standing park (a
forget, a retry that skips, a retirement), and the next read resolves it when
no park of the streak stands or the trigger is disabled or deleted. A park
from before the newest `ok` run never holds it open, and a retry that fails
again adds a parked run without moving `firstSeenAt`
([decision 0177](decisions/0177-a-failing-alert-needs-a-standing-park-and-ends-with-the-last-one-or-its-trigger.md)).
While it is open, `trigger status` and `sync status` read `health: failing`
with `failingSince` set to its `firstSeenAt`; `lastOkAt` is the newest `ok`
run. Only parks after the alert's last resolve reopen it, so the owner who
resolves it by hand silences it until a delivery parks again and that park
outlives the window; forgetting every park, or disabling the trigger,
silences it the same way. A trigger whose parks were all forgotten while its
callable is still broken reads `ok` until a new park outlives the window.

**A trigger whose agent never finishes reads `failing` too.** An agent's run
that uses up its turns, its tool calls, its time or its model's output ends
before its work is finished. Its delivery still settles `ok`, because what the
run wrote stands and nothing retries it, so neither alert above opens. When a
limit ended the last three runs of a trigger's agent, or as few as its
schedule fires in a week (the first one of a weekly job), the same read opens an
alert keyed `trigger.unfinished/<trigger id>` at level `error`: `detail` names
the limit the newest run hit and what to change, `count` is the runs in a row,
and `about` references the trigger, the agent and the newest run's thread,
which the run row holds as `thread`. A thread counts as it stands when the
pass reads it, so one that somebody continued and that then finished is a
finished run. Parked runs, and threads that run again or were stopped, neither
count nor end the streak. The pass that finds a finished run resolves the
alert, and so does the one after the trigger is disabled or deleted. The owner
who resolves it by hand hears again after as many more such runs. It
counts for `health` and `failingSince` as the failing alert does.

**A direct call of a networked function writes a run row.** A call through
the call API of a function that declares `permissions.network`, or whose
`permissions.call` grant reaches one that does at any depth, writes one
`triggerrun` row with mode `call` and no `trigger`, because what such a body
sends out (a message, a review) leaves nothing else in the repository
([decision 0119](decisions/0119-a-direct-call-of-a-networked-function-writes-a-run-row.md)).
The row names the callable, the `caller` (a reference to the
[actor record](api.md#actors) that made the call: the person, or the app
whose token it was), the `token` (the id of the token that made the call,
which the deprecated `principal` held before), `startedAt` and `finishedAt`,
the status, the applied-effects summary,
`outputBytes`, and `output` itself when it encodes to at most 4096 bytes of
JSON and carries no NUL (U+0000), which no row stores. A call that settles writes it in the transaction that commits its
effects and its idempotency key, as `ok`. A call whose body ran and failed
(a raise, an output outside `returns:`, a commit that failed) writes it alone,
as `failed`, with the error in `reason`; so does a runner that failed before
the body started (provisioning, spawn). A call refused before its body runs
(an unknown function, input outside `arguments:`, a disabled bundle) and the
replay of a stored `Idempotency-Key` outcome write nothing. Call runs are
never pruned. A function with no network grant still writes no row: its
effects in the changelog are its whole trace, made by the function on
behalf of the person whose request called it.

`substratectl function call <name> --input <json>` invokes one function directly,
applies its effects under the function's actor, and prints the effect count
beside the output. Over HTTP that is
`POST /api/v1/substrate.reamde.dev/core/function/{name}/call` with `{"input": …}`,
answering `{"output": …, "effects": n}`; what you send arrives at the body as
`input["args"]`. A call moves no cursor, and its effects land under the
function's actor as a fresh causal root. An app's token calls a function
under a `call:` scope that names it, and only where the token's read and
write scopes cover the function's reach ([apps](apps.md#run-functions)).
The trigger rows are ordinary records, so `get` / `apply` / `delete` edit
them like anything else.

### Code from outside authorities

Code from outside publishers is `experimental` at 1.0
([stability](stability.md#a-packages-code)): how it is reviewed and confined
below may change in any release, whatever the package's own label says.

A package installed from an authority document carries `publishedFrom` on
its package record. Its functions reach only exact DNS hosts and wildcard
suffixes (`*.example.com`) in `permissions.network`. No declaration means
no network. Binary-shipped functions retain the destination rules above.

Outside bodies reach the network only through the proxy named by the
supplied `HTTP_PROXY` and `HTTPS_PROXY` settings, so their clients must
honor those settings; an HTTPS request goes through it as HTTP CONNECT.
Direct IP connections, DNS sockets, datagram sockets and every internet
socket but a TCP stream are refused. The proxy checks
hostnames before resolution and applies the deployment-address deny rules
to every resolved dial. `SUBSTRATE_SANDBOX_EGRESS_ALLOW` permits a declared
host to resolve to a private address; it never grants an undeclared host.

`SUBSTRATE_OUTSIDE_CODE=refuse` refuses installation and execution. Otherwise
outside code requires filesystem and syscall confinement and a working
connect gate. An operator can explicitly accept unconfined execution with
`SUBSTRATE_INSECURE_UNCONFINED_OUTSIDE_CODE=true`. This includes non-Linux
hosts. Outside OAuth endpoints must use HTTPS; they can belong to the
provider the package connects to, independently of the publisher's domain.

Upgrade reviews show changed function source and permissions, agent and
mapping declarations, shared modules, triggers and OAuth metadata.

Next: [agents](agents.md), callables whose body is an LLM loop.
