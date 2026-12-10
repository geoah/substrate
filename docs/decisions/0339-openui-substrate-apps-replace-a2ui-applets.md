---
status: accepted
date: 2026-12-10
decision-makers: George Antoniadis
---

# 0339. OpenUI Substrate Apps replace server-rendered A2UI applets

## Context and Problem Statement

[0243](0243-an-applet-is-a2ui-screens-the-server-runs-and-the-console-gives-applets-a-place.md)
and
[0244](0244-an-applet-names-its-runtime-and-a2ui-is-the-one-the-server-runs.md)
placed custom apps inside the seeded `substrate.reamde.dev/applets` package,
validated and rendered server-side from A2UI v1.0 component trees, hosted
inside the console under `/applets` and `/a/{id}`, and authored by Moss's
`designer` subagent and an `applets` MCP tool.

Every new UI pattern, derived view, chart, or layout required extending
server-side A2UI schema checks, the console's custom A2UI renderer, and
Moss's seeded agent prompts. Meanwhile, the rest of the first-party app
architecture already treats web and native clients as separate OAuth apps
([0194](0194-an-app-gets-a-scoped-token-through-a-registration-free-authorization-flow.md),
[apps](../apps.md)) running outside the server binary.

## Considered Options

- Replace server-rendered A2UI applets with **Substrate Apps** (`apps/apps/web`),
  a standalone web app authoring and hosting [OpenUI Lang](https://www.openui.com)
  programs stored under the repository's local namespace (`~/apps`), and remove
  the A2UI applet package, runtime, API endpoints, MCP surface, `designer`
  subagent, and console outlets.
- Keep A2UI applets in the server and console alongside Substrate Apps until
  migration tooling exists.
- Extend the server A2UI catalog with conditional rendering, computed views,
  and charts.

## Decision Outcome

Chosen: replace A2UI applets with Substrate Apps across the server, console, and
seeded assistant package, while retaining the outbound image proxy
(`GET /api/v1/images`) and frozen repository migration 4.

- **Client-side OpenUI authoring and runtime.** Substrate Apps requests `full`
  OAuth access, installs its own `~/apps` package under the repository's local
  namespace, builds apps via its own builder agent over OpenUI's component and
  dashboard libraries, and executes reads, writes, and aggregates directly
  against the standard HTTP API under the user's token.
- **Server and console removal.** The seeded `substrate.reamde.dev/applets`
  package, `internal/applet` A2UI renderer/checker, applet REST routes
  (`/render`, `/act`, `/preview`, recorded in `removedFeatures`), `applets` MCP
  tool and `new_applet` prompt, Moss's `designer` subagent, `ControlApplets`,
  and console `/applets` and `/a/{id}` routes are removed.
- **Image proxy retained.** `GET /api/v1/images` remains served for web apps and
  moves into its own `images` discovery feature so browsers can fetch external
  record images without cross-origin credential leaks.
- **Frozen history compatibility preserved.** Repository migration 4
  (`repomigration_0004_name_applet_runtimes.go`) remains unchanged with minimal
  constants in `internal/applet/applet.go`, and existing repositories that
  already recorded `substrate.reamde.dev/applets` in their changelogs continue
  to open and upgrade cleanly.

### Consequences

- Good, because UI components, charts, dashboard aggregations, and builder
  prompts evolve in `apps/apps/web` independently of core server binaries and
  console routes.
- Good, because removing the A2UI validator, renderer, console catalog, and
  `designer` subagent eliminates ~8,000 lines of special-purpose server and
  console code and keeps `GET /api/v1/images` under standard API discovery.
- Bad, because repositories written under the unreleased A2UI proof of concept
  no longer have a UI or server runtime for old `substrate.reamde.dev/applets/applet`
  records, whose data remains readable through `/api/v1/records`.

### Confirmation

- `TestEveryRouteIsInOneFeature`, `TestFeatureTableEntriesAreReadable`, and `mise run features:check` verify `applets` moves to `removedFeatures` while `GET /api/v1/images` stays discovered under `images` at revision 1.
- `TestTheImageProxy*` holds auth, HTTPS-only egress, and MIME restrictions on `GET /api/v1/images`.
- `TestRepositoryMigrationNamesTheRuntimeOfEveryApplet` and `TestKeptDirectories` verify frozen repository migration 4 and historical repository upgrades remain intact.
- `mise run ci:apps:web` and `mise run lint` hold Substrate Apps tests, typechecking, formatting, bundle checks, and console route removal.
