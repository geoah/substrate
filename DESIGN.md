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
  faint-text: "#6a6861"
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
  dark-faint-text: "#9a9993"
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

[Read the full design guide](.impeccable/design-full.md)

<!-- impeccable:design-map -->
Name: Substrate Console (Paper)
Colors: primary: cobalt-ink #2f6bdb; tertiary: moss-ok #256f46; neutral: sheet-white #ffffff; primary: cobalt-deep #2358bf; primary: cobalt-soft #eaf1fd; primary: dark-cobalt #5b92f0 (+28 more in the sidecar)
Fonts: Geist Variable (display, headline, title, body, label); ui-monospace (mono)
Spacing: xs 0.25rem, sm 0.5rem, md 1rem, lg 1.5rem, xl 2rem, 2xl 3rem
Radius: sm 0.225rem, md 0.3rem, lg 0.375rem, xl 0.525rem, surface 0.625rem, 2xl 0.675rem, pill 9999px
North Star: "The Calm Reference Desk"
Rules:
- The One Accent Rule. Cobalt marks primary commitments, focus rings, and active navigation/selection states only — never decorative backgrounds or multi-color marketing gradients.
- The Two-Faints Rule. Readable quiet copy (counts, meta lines, empty markers, headers) uses `--faint-text` to clear WCAG AA contrast; decorative icons and separator hairlines use `--faint`.
- The Semantic Token Rule. Pages and components reference semantic Paper CSS variables (`index.css`), never raw hex values or static color palettes, so light and dark modes stay tuned together.
- The Copyable Mono Rule. Monospace is strictly for what a reader would copy — record IDs, kind references, YAML/JSON payloads, and URLs — never timestamps, verbs, status badges, or numeric counts.
- (+3 more)
Elevation:
- Floating Overlay Lift: 0 1px 2px rgba(0, 0, 0, 0.04), 0 8px 24px rgba(0, 0, 0, 0.08)
Don't:
- Don't invent dark-glass gradients, neon focus glows, multi-accent palettes, or heavy card drop shadows on inline surfaces.
- Don't style timestamps, verbs, status badges, or numeric counts in monospace — monospace belongs solely to copyable identifiers, references, YAML/JSON, and URLs.
- Don't render any label or badge smaller than `11.5px`, or place `< 16px` inputs on touch/mobile screens where focus triggers browser zoom.
- Don't center full-page documents (`DocPage`) or data tables (`TablePage`), and never open more than two inline side-by-side workspace panes inside `<SidebarInset>`.
- Don't hand-draw custom collection icons, use native `<select>` dropdowns instead of `ChoiceList`, or use deprecated vocabulary (`entity`, `tenant`, `relationship`, `singleton`, `configType`, `integration`) in UI copy.
Map: web/console/src/index.css
Map: docs/console/design-guide.md
Full: .impeccable/design-full.md (read a section when you need its detail)
