# Documentation

The substrate keeps your digital life in one place and lets software act on
it. Messages, mail, calendar, people, tasks and media go into one typed set of
records behind one API, stored in Postgres on a machine you run. Assistants
read those records and write back through the same API.

Many semi-trusted programs cooperating over one set of typed records is the
problem Kubernetes already answered, and the design borrows its answer:

- the substrate is the **API server**: typed records, declared validation, an
  ordered change feed;
- every application and provider is a **controller**: it watches, decides,
  and writes back through the same public API;
- behavior lives in **declarations** (kinds, states, mappings, functions), not
  in bespoke endpoints. The write API is five generic mutations, forever:
  `put`, `patch`, `delete`, `merge`, `split`;
- a closure of those declarations installs and uninstalls as one unit, a
  **bundle**, which is how a provider or an automation reaches the
  data without a substrate code change.

These pages build one thing, a to-do list, from registration through to the
API call that completes a task.

## Start here

- [Terms](terms.md) — one word per thing, and the dead words they replaced
- [Getting started](getting-started.md) — register, log in, write a record
- [Your own kinds, a function and an agent](walkthrough.md) — one file of
  YAML from declaration to an agent that works on it
- [Using a substrate from an agent](for-agents.md): what a program acting
  with a token reads first, how it reads and writes, and what it never does
- [Connecting an assistant](mcp.md): Claude Code, Codex, Cursor or Claude
  over MCP, signed in once and revoked in Settings
- [Speech to text](speech.md): dictation on the operator's keys, a
  recording sent whole or a live session streamed to the vendor

## The model

- [The data model](data-model.md) — the repository and its changelog, records and
  kinds, property types, traits, and validation
- [Units](units.md): unit and conversion records, how to add your own, and
  every shipped unit with its exact factor
- [Traits and interfaces](traits.md) — shared properties, declaring your own,
  and the cross-kind queries binding unlocks
- [Observations](observations.md): measured values (readings, traces, lab
  results), core's `observed` trait and the rules every write of one is held
  to, the seeded `observations` package and the `health`, `labs` and
  `environment` catalogues, the observed index, and the
  aggregate reads that answer a screen of a health app
- [Building health apps](health-apps.md): the requests behind each screen of
  a health app (a day, a night, a workout, trends, labs, sync), each run
  against a demo repository
- [Clinical records](clinical.md): the `clinical` catalogue, the medical
  record a care provider keeps as FHIR-shaped kinds, and how an importer
  writes it
- [The smart home](smart-home.md): your rooms and devices whoever makes them,
  what they read over time, scenes, automations and the tools an assistant sets
  them with, and how to connect Philips Hue, UniFi, SwitchBot, Aqara and
  whatever speaks Matter or HomeKit
- [Vocabulary as records](vocabulary.md) — the declarable kinds, admission,
  and how the vocabulary evolves
- [Projection](projection.md) — record mappings, managed properties, and merges

## The API

- [The API](api.md): the records route and the record path, filters, mutations, search, errors
- [Users, tokens, and actors](auth.md)
- [Secrets](secrets.md): one place for a key or token, what uses it, and how
  to replace it
- [Authorizing apps](apps.md): how an app gets a token limited to the kinds the owner approves, with no registration
- [The changelog and watch](changelog.md)
- [The stored format](stored-format.md): the archive the server writes and
  an export carries, line by line and effect by effect, and how an older one
  is converted
- [Stability](stability.md): what `stable`, `beta` and `experimental`
  promise, where a package and a feature state their label, and what an
  upgrade may change

## Bundles

- [Bundles](bundles.md) — installable closures of functions, agents,
  vocabulary, or a provider, applied and removed as one unit
- [Functions and the host SDK](functions.md)
- [Agents](agents.md) — assistants that read your records and write back
  through the same API; this part is experimental
- [Run approved scripts in a disposable workspace](agent-sandbox.md)
- [Let your assistant work on a machine of yours](machines.md): add a machine,
  a repository and an environment, and remove everything again
- [A harness for longer tasks](plans/agent-harness.md)
- [The bundles catalog](bundles-catalog.md)
- [Publishing a package](publishing.md): one of your packages under a domain
  you control, served for another server to install

## Tools and operations

- [substratectl](substratectl.md) — the CLI
- [The web console](console.md), and its [design](console/README.md): the
  [design guide](console/design-guide.md), the
  [element catalogue](console/elements.md), the two design reviews and the
  approved prototype
- [App icons](app-icons.md): the frame every app's icon shares, the glyph
  rules, and how to add an app
- [Running one locally](running-locally.md)
- [Running a substrate](operations.md)
- [Voice Preview Edition bridge (experimental)](voice-pe.md) — click to talk to live Moss on an ESPHome speaker
- [Releasing](releasing.md): how a version is cut from the release pull
  request, and how a change reaches `CHANGELOG.md`
- [Testing](testing.md) — every suite, which to reach for, and how to give the
  live one keys
- [Synthetic provider data](synthetic-data.md): one invented person's 90 days
  in the shapes the provider functions read, for demos and the contract tests
- [Built-in kinds](builtin-kinds.md) — reference

## Design history

- [Decision records](decisions/README.md): one dated page per choice that
  shapes what other code may do, with the options it ruled out
- [Plans](plans/): design proposals for work that was planned or is in
  progress; the code that landed is the contract

---

These pages describe the system as built. Where a page and the code disagree,
the code is right — `AGENTS.md` in the repository root is the working guide,
and the tests are what the substrate actually promises.
