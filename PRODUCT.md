# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

- **Primary users — everyday owners**: Non-developer owners using Substrate on desktop, tablet, and phone (including inside the native Apple/Android app shells in `apps/`, which wrap `web/console` over the HTTP API) to browse, edit, and organize their personal records, connect external providers, talk with agents, and review agent-suggested changes.
- **Secondary users — developers & agent authors**: Repository owners who occasionally need to inspect underlying kind declarations, full references, record IDs, changelog sequence numbers, tool schemas, agent permissions/manifests, YAML/JSON source, or API tokens — without breaking or cluttering the everyday interface.

## Product Purpose

The Substrate Console (`web/console`) is the primary interface for seeing, navigating, and controlling four things in a personal Substrate repository:

1. **Your data**: collections, records, measurements/observations, references, and history — whether created by you, made by an agent/app, or synced from a provider.
2. **Your providers**: connecting external services (Google, Linear, WHOOP, Apple Health, Notion, Beeper, etc.) and remote MCP servers, choosing what syncs, and monitoring sync health.
3. **Your agents**: chatting with AI agents (such as Moss, Architect, and Librarian), reviewing suggested changes and approvals directly inside threads, and configuring what agents can read, write, spend, and invoke.
4. **Your tools**: inspecting the functions and triggers agents and providers use, and running tools interactively.

Success means an everyday owner can accomplish core tasks effortlessly on phone, tablet, or desktop without encountering raw engine plumbing, while developers can inspect internals on demand through progressive disclosure without degrading the rest of the UI.

## Positioning

Unlike SaaS databases or standalone AI chat wrappers, Substrate keeps all personal data, provider sync state, agent conversations, suggested changes, and audit history in one user-owned, schema-governed, changelog-backed repository. The console turns schema declarations, multi-source property ownership (user override vs. provider sync vs. agent suggestion), and human-in-the-loop agent proposals into direct, understandable surfaces.

## Operating Context

- **Deployment & shell**: Built into `cmd/substrated` and served at `/` over same-origin `/api/v1`, also embedded inside native mobile/desktop shells (`apps/`). Supports light, dark, and system appearance.
- **Viewports & input modes**: Used across desktop monitors (1280px+), tablets (768px–1024px portrait/landscape), and phones (320px–430px), with both mouse/keyboard (`⌘K` command menu, table navigation) and coarse touch input (requiring 44px touch targets and zero hover-only traps).
- **Two-reader model**: Everyday copy is the default; technical/developer inspection must remain accessible on demand without mutating global inline layout geometry.

## Capabilities and Constraints

- **Live vocabulary & domain terms** (per `docs/terms.md` and `docs/console/design-guide.md`): `record`, `kind`, `package`, `authority`, `trait`, `vocabulary`, `changelog`, `bundle`, `published`, `provider`, `sample`, `input`, `reference`, `repository`, `identity`, `collection` (everyday word for kind), `property` (not field), `tool` (not function in everyday UI), `History` (not changelog in everyday UI), `Appearance` (not theme), `Apply` / `Dismiss` (not accept/reject). Never use dead words (`entity`, `tenant`, `relationship`, `singleton`, `configType`, `edge`, `integration`).
- **A2UI applets removed**: Starting from PR #1623, A2UI applets (`/applets`, `/a/$id`) are removed in favor of OpenUI Substrate Apps (`apps/apps/web`).
- **Wire & test contracts**: `web/console/src/lib/api/types.ts` mirrors `internal/substrate` (`wire.golden.json`); `pnpm typecheck`, `pnpm lint`, `pnpm fmt:check`, `pnpm test`, and `pnpm build` hold the console.
- **Redesign priorities**: Simplify convoluted Chat/Agents surfaces, fix mobile/tablet responsiveness and touch ergonomics across all pages, isolate developer/technical elements cleanly so enabling them never makes the UI unusable, and elevate visual consistency and polish across pages and shared elements.
- **Undecided product rules**:
  - **Pinch-to-zoom**: Leaning heavily toward keeping pinch-to-zoom disabled on both web and native shells (`no-zoom.ts` / viewport meta) so the console behaves like a focused dashboard app rather than a zoomable webpage; open to revisit only if concrete accessibility needs require it.
  - **`Technical details` persistence**: Undecided whether toggling `Technical details` should become browser-local per device or remain synced server-side across devices (`console-preferences.ts`).

## Brand Commitments

- **Existing design system**: Follow the documented Substrate Console system in `docs/console/design-guide.md` and `docs/console/elements.md` (visual rules recorded separately in `DESIGN.md`).
- **Calm, authoritative clarity**: Plain second-person copy, short sentences, honest empty/error/confirmation states that state consequences clearly, and zero "AI slop" visual decoration.

## Evidence on Hand

- Console source: `web/console/src/` (React 19, Vite 8, Tailwind CSS v4, Base UI / shadcn primitives, TanStack Router, TanStack Query, TanStack Table, CodeMirror, Tiptap).
- Existing design docs: `docs/console/design-guide.md`, `docs/console/elements.md`, `docs/console.md`, `docs/console/reviews/`.
- Browser smoke harness: `web/console/scripts/render-smoke.mjs` (`mise run console:render`).

## Product Principles

1. **Everyday clarity first; developer depth on demand.** Everyday owners see plain names, purposeful content, and calm hierarchy; technical internals live in dedicated inspection surfaces or progressive disclosure that never break layout.
2. **Mobile and tablet are first-class.** Every core workflow—including chat, data grids, inline record editing, filters, and settings—must work seamlessly with touch at 320px–1024px as well as mouse/keyboard on desktop.
3. **One canonical element per concept.** Kinds, records, actors, agents, states, enums, statuses, callouts, and empty/error states each use one consistent component across the console.
4. **Honest progressive disclosure.** Hide execution telemetry, internal policies, raw schemas, and storage plumbing until asked; confirm destructive actions with clear consequences.

## Accessibility & Inclusion

- WCAG AA text contrast (>= 4.5:1 normal, >= 3:1 large text/UI controls) in both light and dark modes (guarded in part by `web/console/src/index-css.test.ts`).
- Respect `prefers-reduced-motion`, keep viewport pinch-to-zoom disabled (dashboard/app-like behavior; rely on responsive reflow and >= 16px mobile inputs instead of page zooming), ensure 44x44px coarse touch targets (`pointer: coarse`), and provide keyboard/touch equivalents for every hover-only card or tooltip.
