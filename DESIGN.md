---
name: Substrate Console (Paper)
description: Warm stone workspace for personal data, providers, agents, and tools.
colors:
  cobalt-ink: "#2f6bdb"
  cobalt-deep: "#2358bf"
  cobalt-soft: "#eaf1fd"
  sheet-white: "#ffffff"
  warm-stone: "#fbfaf8"
  sidebar-paper: "#f8f7f5"
  stone-muted: "#f5f4f1"
  stone-secondary: "#f3f2ef"
  rule-hairline: "#ecebe7"
  rule-strong: "#dedcd6"
  charcoal-ink: "#252420"
  slate-muted: "#5d5c56"
  faint-text: "#73716a"
  faint-deco: "#9a9892"
  moss-ok: "#256f46"
  moss-soft: "#e6f4ec"
  ochre-warn: "#94600f"
  ochre-soft: "#fbf1de"
  terracotta-bad: "#b94033"
  terracotta-soft: "#fbe9e6"
  dark-sheet: "#191919"
  dark-panel: "#1d1d1d"
  dark-sidebar: "#202020"
  dark-rule: "#2b2b29"
  dark-rule-strong: "#3a3a37"
  dark-ink: "#e8e7e3"
  dark-slate: "#a9a8a3"
  dark-faint-text: "#8a8983"
  dark-cobalt: "#5b92f0"
  dark-cobalt-deep: "#4a82e6"
  dark-cobalt-text: "#8ab2f6"
  dark-ok: "#5bc08a"
  dark-warn: "#e0a84a"
  dark-bad: "#ea7a6d"
typography:
  display:
    fontFamily: "Geist Variable, sans-serif"
    fontSize: "2rem"
    fontWeight: 700
    lineHeight: 1.15
    letterSpacing: "-0.025em"
  headline:
    fontFamily: "Geist Variable, sans-serif"
    fontSize: "1.625rem"
    fontWeight: 650
    lineHeight: 1.25
    letterSpacing: "-0.02em"
  title:
    fontFamily: "Geist Variable, sans-serif"
    fontSize: "0.9375rem"
    fontWeight: 600
    lineHeight: 1.35
    letterSpacing: "-0.01em"
  body:
    fontFamily: "Geist Variable, sans-serif"
    fontSize: "0.875rem"
    fontWeight: 400
    lineHeight: 1.45
    letterSpacing: "0em"
  label:
    fontFamily: "Geist Variable, sans-serif"
    fontSize: "0.75rem"
    fontWeight: 500
    lineHeight: 1.4
    letterSpacing: "0em"
  mono:
    fontFamily: 'ui-monospace, "SF Mono", SFMono-Regular, Menlo, monospace'
    fontSize: "0.75rem"
    fontWeight: 400
    lineHeight: 1.45
    letterSpacing: "-0.01em"
rounded:
  sm: "0.225rem"
  md: "0.3rem"
  lg: "0.375rem"
  xl: "0.525rem"
  surface: "0.625rem"
  2xl: "0.675rem"
  pill: "9999px"
spacing:
  xs: "0.25rem"
  sm: "0.5rem"
  md: "1rem"
  lg: "1.5rem"
  xl: "2rem"
  2xl: "3rem"
components:
  button-primary:
    backgroundColor: "{colors.cobalt-ink}"
    textColor: "{colors.sheet-white}"
    typography: "{typography.body}"
    rounded: "{rounded.xl}"
    height: "2rem"
    padding: "0 0.625rem"
  button-primary-hover:
    backgroundColor: "{colors.cobalt-deep}"
    textColor: "{colors.sheet-white}"
  button-outline:
    backgroundColor: "{colors.sheet-white}"
    textColor: "{colors.charcoal-ink}"
    typography: "{typography.body}"
    rounded: "{rounded.xl}"
    height: "2rem"
    padding: "0 0.625rem"
  button-outline-hover:
    backgroundColor: "{colors.stone-muted}"
    textColor: "{colors.charcoal-ink}"
  button-destructive:
    backgroundColor: "{colors.terracotta-soft}"
    textColor: "{colors.terracotta-bad}"
    typography: "{typography.body}"
    rounded: "{rounded.xl}"
    height: "2rem"
    padding: "0 0.625rem"
  input-field:
    backgroundColor: "{colors.sheet-white}"
    textColor: "{colors.charcoal-ink}"
    typography: "{typography.body}"
    rounded: "{rounded.xl}"
    height: "2rem"
    padding: "0.25rem 0.625rem"
  card-paper:
    backgroundColor: "{colors.sheet-white}"
    textColor: "{colors.charcoal-ink}"
    rounded: "{rounded.2xl}"
    padding: "1rem"
  pill-status:
    backgroundColor: "{colors.moss-soft}"
    textColor: "{colors.moss-ok}"
    typography: "{typography.label}"
    rounded: "{rounded.pill}"
    padding: "0.0625rem 0.5rem"
  state-badge:
    backgroundColor: "{colors.cobalt-soft}"
    textColor: "{colors.cobalt-deep}"
    typography: "{typography.body}"
    rounded: "{rounded.md}"
    padding: "0.0625rem 0.5rem"
  segmented-control:
    backgroundColor: "{colors.sheet-white}"
    textColor: "{colors.slate-muted}"
    typography: "{typography.label}"
    rounded: "{rounded.lg}"
    padding: "0.125rem"
  kind-glyph:
    backgroundColor: "{colors.cobalt-soft}"
    textColor: "{colors.cobalt-deep}"
    rounded: "{rounded.md}"
    size: "1.25rem"
  sidebar-nav-item:
    backgroundColor: "{colors.sidebar-paper}"
    textColor: "{colors.slate-muted}"
    typography: "{typography.body}"
    rounded: "{rounded.lg}"
    height: "2rem"
    padding: "0.5rem"
---

# Design System: Substrate Console (Paper)

## Overview

**Creative North Star: "The Calm Reference Desk"**

Substrate Console uses the **Paper** system (`web/console/src/index.css`, `docs/console/design-guide.md`): a quiet, archival, precise, and approachable workspace built for personal records, external providers, tools, and agent conversations. Instead of competing for attention with bright chrome or ornamental widgets, Paper puts warm stone surfaces and crisp ink first so a reader can scan structured grids at 30–38px density or read long prose and agent transcripts without fatigue.

Every visual decision favors editorial clarity and restrained precision over novelty. Information leads with everyday language for non-developers while keeping technical references, record identifiers, and schemas cleanly isolated behind the **Technical details** mode and expandable inspectors. We explicitly reject dark-glass AI gradients, neon glows, heavy card shadows, and dense DevTools clutter.

**Key Characteristics:**
- Warm archival paper surfaces anchored by `#ffffff` / `#fbfaf8` in light mode and `#191919` / `#1d1d1d` in dark mode.
- One disciplined cobalt accent reserved for primary commitments, active states, and keyboard focus rings.
- High-legibility Geist Variable typography with a strict `11.5px` size floor and monospace reserved strictly for copyable identifiers.
- Flat, hairline-bordered inline containers that preserve calm scanning density, reserving elevation solely for floating overlays.
- One canonical identity component per concept (`KindGlyph`, `KindRef`, `RecordRef`, `ActorRef`, `StateBadge`, `EnumTag`, `Pill`).

## Colors

Warm archival stone neutrals hold the canvas and navigation rails while cobalt ink and muted botanical semantics mark action, status, and collection identity (`web/console/src/index.css`).

### Primary
- **Cobalt Ink** (`#2f6bdb`; dark `#5b92f0`): Primary action fill, active selection highlights, and keyboard focus rings. Hovering deepens to **Cobalt Deep** (`#2358bf`; dark `#4a82e6`), keeping accessible white or midnight contrast on interactive buttons.
- **Cobalt Deep** (`#2358bf`; dark `#8ab2f6`): Accent text ink inside links, inline highlights, and active state badges paired over **Cobalt Soft** (`#eaf1fd`; dark `rgba(91, 146, 240, 0.16)`).

### Tertiary
- **Moss Green** (`#256f46` over `#e6f4ec` **Moss Soft**; dark `#5bc08a`): Confirmed, synced, running, or completed statuses (`Pill` ok tone, `StateBadge` ok tone).
- **Ochre Amber** (`#94600f` over `#fbf1de` **Ochre Soft**; dark `#e0a84a`): Waiting, pending approval, or transient provider trouble without crying alarm.
- **Terracotta Red** (`#b94033` over `#fbe9e6` **Terracotta Soft**; dark `#ea7a6d`): Failed runs, overdue alerts, and irreversible destructive confirmations.
- **Ten Kind Hues & Eight Categorical Series**: Collection glyphs (`KindGlyph`) and enum pills map deterministically across ten soft-fill/accessible-ink pairs (`gray`, `brown`, `orange`, `yellow`, `green`, `teal`, `blue`, `purple`, `pink`, `red`), while measurements and timeline charts assign series linearly across eight mode-tuned categorical tokens (`--series-1` through `--series-8`, accompanied by a legend and table).

### Neutral
- **Sheet White** (`#ffffff`; dark `#191919`): Primary page canvas and flat rest cards.
- **Warm Stone** (`#fbfaf8`; dark `#1d1d1d`): Quiet recessed panels, chat composers, hover card footers, and technical inspection drawers.
- **Sidebar Paper** (`#f8f7f5`; dark `#202020`): Persistent left navigation rail in light mode and elevated popover backdrop in dark mode.
- **Stone Muted & Stone Secondary** (`#f5f4f1` / `#f3f2ef`; dark `#222222` / `#262626`): Subtle container fills, secondary button washes, and table header surfaces; hover and selected states add soft translucent stone/cobalt washes (`--hover`, `--selection`).
- **Rule Hairline & Rule Strong** (`#ecebe7` / `#dedcd6`; dark `#2b2b29` / `#3a3a37`): Crisp 1px section dividers, table cell lines (`--border`), and interactive input/control outlines (`--border-strong`, `--input`).
- **Charcoal Ink & Slate Muted** (`#252420` / `#5d5c56`; dark `#e8e7e3` / `#a9a8a3`): Primary body ink and secondary supporting copy (descriptions, inactive navigation labels).
- **Faint Text & Faint Deco** (`#73716a` / `#9a9892`; dark `#8a8983` / `#74736e`): Accessible quiet text for column headers, timestamps, and counts (`--faint-text`, >= 4.5:1) separated from purely decorative icons and separator slashes (`--faint`).

### Named Rules
**The One Accent Rule.** Cobalt marks primary commitments, focus rings, and active navigation/selection states only — never decorative backgrounds or multi-color marketing gradients.
**The Two-Faints Rule.** Readable quiet copy (counts, meta lines, empty markers, headers) uses `--faint-text` to clear WCAG AA contrast; decorative icons and separator hairlines use `--faint`.
**The Semantic Token Rule.** Pages and components reference semantic Paper CSS variables (`index.css`), never raw hex values or static color palettes, so light and dark modes stay tuned together.

## Typography

**Display Font:** Geist Variable (sans-serif fallback)
**Body Font:** Geist Variable (sans-serif fallback)
**Label/Mono Font:** System Monospace (`ui-monospace`, SF Mono, Menlo, monospace fallback)

**Character:** Crisp geometric neo-grotesque clarity with tight negative tracking on larger headings paired with restrained monospace reserved solely for copyable system artifacts.

### Hierarchy
- **Display — Record Title** (700 bold, `32px` / `2rem`, line-height `1.15`, letter-spacing `-0.025em`): Individual record, change request, and merge headers stacked below the collection glyph (`PageHeader` `record` variant).
- **Headline — Page Title** (650 semi-bold, `26px` / `1.625rem`, line-height `1.25`, letter-spacing `-0.02em`): Collection, Providers, Agents, Tools, History, Search, and Settings titles aligned beside the mark (`PageHeader` `page` variant).
- **Title — Section Heading** (600 semi-bold, `15px` / `0.9375rem`, line-height `1.35`, letter-spacing `-0.01em`): All `SectionHead` `h2` dividers (`32px` top margin, `10px` bottom margin).
- **Body** (400 regular, `14px` / `0.875rem`, line-height `1.45`, line measure capped near `68ch` in descriptions and `740px` in chat reading spines): Default prose, property values, chat transcripts, and table cells; mobile text inputs bump to `16px` (`1rem`) below desktop breakpoints to prevent Safari auto-zoom.
- **Label & Meta** (500 medium, `12px`–`13.5px` / `0.75rem`, line-height `1.4`): Status pills (`12px`), page meta lines and column headers (`12.5px`), choice controls (`13px`), and sidebar items (`13.5px`), never dropping below the `11.5px` floor.
- **Copyable Mono** (400 regular, `12px` or `0.86em` inline, letter-spacing `-0.01em`): Record IDs, `{authority}/{package}/{name}` references, YAML/JSON source, and URLs via the `data` utility.

### Named Rules
**The Copyable Mono Rule.** Monospace is strictly for what a reader would copy — record IDs, kind references, YAML/JSON payloads, and URLs — never timestamps, verbs, status badges, or numeric counts.
**The 11.5px Type Floor Rule.** No interface copy, badge letter, or metadata label renders smaller than `11.5px` (`type-floor.test.ts`).

## Layout

Substrate Console anchors every surface from the left edge inside a full-height application shell (`100svh` visual-viewport-aware inset in `AppShell`), avoiding centered hero marketing boxes. Desktop navigation stays anchored in a `248px` (`15.5rem`) left rail with a `44px` (`2.75rem`) breadcrumb and global search bar (`⌘K`) across the top; when collapsed on desktop, hovering the left window edge reveals a `300ms`-debounced overlay peek. Below `1024px` (tablets and phones), the sidebar automatically collapses into a slide-over `288px` (`18rem`) sheet.

Content renders in two explicit page envelopes (`page-layout.tsx`): `DocPage` (prose, Home, Settings, History, record details; `36px` top / `48px` horizontal padding on desktop, `24px` / `16px` on phones, user-selectable `narrow` `720px`, `wide` `960px`, or `full` width) and `TablePage` (collections, All data, Providers, Tools; `24px` top / `32px` horizontal padding on desktop, `24px` / `16px` on phones, `wide` `1200px` or `full`). Split-pane views such as **Agents** measure the live workspace container width (`ResizeObserver`, `720px` threshold) to cap inline columns at two panes (`ThreadList` `260px`–`288px` + flexible `Conversation` up to `740px` reading spine) and route the secondary inspector (`AgentPanel`) into a right slide-over sheet (`Sheet`) so neither desktop Technical Details nor narrow viewports crush the composer.

Grid rows maintain compact scanning cadence: `38px` comfortable or `30px` compact table rows beneath a sticky `34px` header (`DataGrid`), `36px` property-sheet rows (`PropertySheet`), and `30px` rows in sidebars and `ChoiceList` menus, using Tailwind's standard `4px` (`0.25rem`) spacing progression (`8px` small gaps, `16px` card padding, `24px` section separation, `32px` major headings).

### Named Rules
**The Left-Anchored Spine Rule.** Both `DocPage` and `TablePage` flush-align from the left edge of the content inset; neither full-page documents nor tables float in wide centered dead space.

## Elevation & Depth

Surfaces layer primarily through subtle tonal steps (`#ffffff` sheet against `#f8f7f5` sidebar and `#fbfaf8` warm stone panels) separated by crisp 1px `#ecebe7` hairlines (`#2b2b29` in dark mode) rather than drop shadows. Inline cards, composers, message bubbles, tool call disclosures, and property sheets stay completely flat at rest (`0` box shadow, `1px` border or `1px` ring). Depth is introduced sparingly via one ambient shadow token (`shadow-card` / `--elevation`) only when a surface floats over the workspace (hover cards, popovers, command palettes, modal dialogs, dropdown menus), paired with modal backdrop scrims (`rgba(0, 0, 0, 0.25)` light; `rgba(0, 0, 0, 0.60)` dark).

### Shadow Vocabulary
- **Floating Overlay Lift** (`box-shadow: 0 1px 2px rgba(0, 0, 0, 0.04), 0 8px 24px rgba(0, 0, 0, 0.08)` light; `0 1px 2px rgba(0, 0, 0, 0.4), 0 10px 30px rgba(0, 0, 0, 0.5)` dark): Applied strictly to overlays, tooltips, `IdentityHoverCard`, popovers, dropdown menus, and dialogs.

### Named Rules
**The Flat-At-Rest Rule.** Inline containers stay flat with tonal fills and `1px` hairline borders; shadows appear strictly on floating overlays and transient elevated pills.

## Shapes

Form language is geometric, quiet, and consistent, deriving every radius from one base `--radius` (`6px` / `0.375rem`). Sharp utility tags and `xs` chips take `3.6px`–`4.8px` (`sm` / `md`); standard menu rows, segmented buttons, and sidebar items take `6px` (`lg`); buttons and inputs step gently to `8.4px` (`xl`); cards, list frames, and `TableFrame` surfaces take `10px` (`surface`); dialogs and sheet panels soften to `10.8px`–`12px` (`2xl`); elevated chat composers step up to `16px`; and status `Pill` badges and actor discs wrap cleanly into `9999px` capsules. Controls rely on crisp `1px` borders (`--input` / `--border-strong`), subtle `1px` inset rings on cards, and a `3px` translucent cobalt `:focus-visible` halo for unmistakable keyboard navigation without visual bloat.

## Components

Controls and identity marks are *refined and restrained — compact crisp controls, hairline borders, quiet hover washes, clear focus rings, and zero decorative chrome*, animating state transitions smoothly at `150ms` (`100ms` on overlay enters) while collapsing to `0.01ms` under `prefers-reduced-motion` (keeping only progress spinners active).

### Buttons
- **Shape:** Gently rounded (`8.4px` / `0.525rem` on default `32px` and large `36px` buttons; tighter `6px`–`7px` on compact `24px`–`28px` sizes; `12px` on chat composer actions).
- **Primary:** Cobalt Ink (`#2f6bdb`) fill with crisp white text (`#ffffff`), shifting to Cobalt Deep (`#2358bf`) on hover; dark mode pairs `#5b92f0` with midnight ink `#0e1420` and `#4a82e6` hover.
- **Hover / Focus:** `150ms` color transition, tactile `1px` press nudge on non-popup triggers, and a sharp `3px` cobalt halo on `:focus-visible`.
- **Secondary / Outline / Ghost / Destructive:** Outline pairs Sheet White (`#ffffff`) with a `1px` `--border` outline and warm stone hover (`#f5f4f1`); Secondary uses Stone Secondary (`#f3f2ef`); Ghost stays transparent until hover; Destructive pairs soft Terracotta (`rgba(185, 64, 51, 0.10)` / `#fbe9e6`) with Terracotta Red (`#b94033`) ink.

### Chips & Status Marks
- **Style:** `Pill` displays live or summary statuses (`Ok`, `Having trouble`) on a soft-tinted `9999px` capsule with an optional `6px` status dot (pulsing subtly when live). `StateBadge` separates collection record lifecycle from operational pills using a colored status dot beside plain charcoal ink (`Suggested`, `Applied`, `Dropped`). `EnumTag` pairs declared property options with deterministic hues.
- **State:** `Segmented` radio groups use either a crisp boxed container (`--border-strong` frame with `#252420` inverted active tab) or a plain inline filter strip with `#f5f4f1` / hover-tinted active pills and roving `tabIndex`. `ToolbarToggle` standardizes `28px` filter/collection toolbar toggle buttons (`aria-pressed` highlights in `--primary-soft` / Cobalt Deep). `Callout` consolidates inline banners across five semantic tones (`neutral`, `accent`, `ok`, `warn`, `bad`) and two padding scales (`default`, `compact`), defaulting `tone="bad"` to `role="alert"`.

### Cards / Containers
- **Corner Style:** Soft card contour (`10px` `surface` radius on bordered cards, list frames, and `TableFrame` containers; `10.8px`–`12px` on dialog and sheet containers).
- **Background:** Sheet White (`#ffffff`) in light mode or `#1d1d1d` in dark mode, often paired with Warm Stone (`#fbfaf8`) footers or recessed permission sub-panels.
- **Shadow Strategy:** Completely flat at rest (`0` shadow), relying on `1px` subtle ring (`--border` / 10% foreground ink) for separation.
- **Border:** Crisp `1px` hairline ring; active/selected chat threads tint softly with cobalt selection (`rgba(47, 107, 219, 0.09)`).
- **Internal Padding:** `16px` (`1rem`) standard card spacing (`12px` in compact cards and dense agent inspector cards).

### Inputs / Fields
- **Style:** Single-line inputs sit at `32px` height (`2rem`) with `8.4px` radius, `1px` `--input` border (`#dedcd6` light / `#3a3a37` dark), transparent light background (30% dark tint in dark mode), and `10px` horizontal padding; mobile inputs maintain `>= 16px` font size to avoid viewport zoom triggers.
- **Focus:** Border shifts immediately to Cobalt (`#2f6bdb`) with a `3px` translucent focus ring.
- **Error / Disabled:** Validation errors paint `--destructive` borders and rings; disabled fields wash with muted `--input` fill at 50% opacity.

### Navigation
- **Style & States:** `Sidebar` sits on Sidebar Paper (`#f8f7f5` / `#202020`) with `30px`–`32px` full-width `6px`-rounded navigation rows in Slate Muted (`#5d5c56`), shifting to darker ink and semi-bold weight on active hover washes (`rgba(55, 53, 47, 0.055)`). Desktop collapses smoothly to an edge-peek trigger; viewports under `1024px` switch automatically to a full-height sheet overlay paired with explicit header triggers.

### Signature Identity Marks
- **Consistent Domain Objects:** `KindGlyph` stamps each collection's deterministic Lucide icon on one of ten accessible hue tiles (`16px` `xs` to `40px` `lg`); `KindRef`, `RecordRef`, `ActorRef`, `AgentRef`, `ProviderBadge`, and `OriginMark` wrap those marks with uniform `500ms`-delayed `IdentityHoverCard` previews whose warm stone footer carries the copyable full reference even when **Technical details** is off. Inline technical identifiers render via `IdText` with a `24px`-hit-area `CopyButton` that stops click propagation.

## Do's and Don'ts

### Do:
- **Do** enforce WCAG AA contrast (`>= 4.5:1` body/meta text via `--faint-text`, `>= 3:1` UI borders/controls) across both light and dark Paper modes.
- **Do** route every kind, record, actor, agent, status, state, enum, and empty cell (`EmptyValue`) through its single canonical component in `components/identity/`.
- **Do** give interactive touch controls `>= 44×44px` hit areas on coarse pointers (`pointer: coarse`), wrap dense tables/grids safely without horizontal trap peepholes, and ensure keyboard/touch equivalents exist for every hover-only disclosure or card.
- **Do** keep technical internals (record IDs, kind paths, YAML source, budgets, tool schemas, write policies) tucked inside **Technical details** mode or collapsed `Developer details` drawers that preserve outer layout stability.
- **Do** confirm irreversible or destructive actions with `ConfirmDialog` using second-person plain English (`Apply`/`Dismiss`, never `Accept`/`Reject`) that states the exact consequence.

### Don't:
- **Don't** invent dark-glass gradients, neon focus glows, multi-accent palettes, or heavy card drop shadows on inline surfaces.
- **Don't** style timestamps, verbs, status badges, or numeric counts in monospace — monospace belongs solely to copyable identifiers, references, YAML/JSON, and URLs.
- **Don't** render any label or badge smaller than `11.5px`, or place `< 16px` inputs on touch/mobile screens where focus triggers browser zoom.
- **Don't** center full-page documents (`DocPage`) or data tables (`TablePage`), and never open more than two inline side-by-side workspace panes inside `<SidebarInset>`.
- **Don't** hand-draw custom collection icons, use native `<select>` dropdowns instead of `ChoiceList`, or use deprecated vocabulary (`entity`, `tenant`, `relationship`, `singleton`, `configType`, `integration`) in UI copy.
