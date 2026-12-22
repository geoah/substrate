# Mneme design guide

This is the design system and interaction specification for **Mneme**
on Apple platforms (macOS, iPadOS, and iOS). It governs spatial layout,
transient surfaces, Visual/Liquid Glass boundaries, typography, color,
corner radii, shared SwiftUI components, and keyboard ergonomics across
[`apps/today/apple/UI/`](../apple/UI/).

Where an implementation diverges from this guide, the target architecture in
this guide defines what converged in the `IslandSheet` unification refactor.

---

## 1. Core Principles

1. **Static spatial canvas — two layers only.**
   - **Layer 0 (Static columns):** `Now | Tasks | Updates` on the ambient
     `Ground`. Columns are read-stable landmarks: opening a detail, starting a
     chat, adding a task, filtering, opening Search (`⌘K`), or following a widget
     link **never** resizes, squeezes, auto-scrolls, covers a tab column, opens a
     4th column, or injects inline cards that push list content down the screen.
   - **Layer 1 (Floating Island + `IslandSheet`):** `IslandBar` floats over the
     bottom edge. Every transient interaction expands **upward from `IslandBar`**
     on macOS/iPadOS—or presents inside **one native `.sheet`** on compact iOS—
     backed by one shared `IslandSheetFrame` and stack (`IslandSheetRoute`).

2. **One transient surface (`IslandSheet`), one anatomy.**
   Every in-flow task — record details (including Project Priorities and Moss
   Settings), Moss chat, `⌘K` search & task capture, Filters, and Project
   Picker — opens inside `IslandSheetFrame` as a single navigation stack
   (`IslandSheetRoute`).
   - Never open a top-floating Spotlight box with a different backdrop when the
     Island lives at the bottom.
   - Never insert inline capture bars or tall filter cards above column lists.
   - Never pop an OS modal `.sheet` for a project picker when you are already
     working on the canvas or inside `IslandSheet`.
   - The **only** other native OS modal in Today is **App Settings** (`⌘,`),
     which is system configuration outside the daily workspace.

3. **Replace vs Push — origin determines stack behavior.**
   - **Outside `IslandSheet`** (tapping a row in `Now`, `Tasks`, `Updates`,
     pressing `⌘K`/`⌘F`/`⌘N`, tapping `+`, `⚑`, `Filters`, or following a widget
     link): **replaces** the `sheetStack` with `[newRoute]`.
   - **Inside `IslandSheet`** (`insideIslandSheet == true` — tapping a related
     record, `✨ Chat with Moss`, `Assign/Change project`, `⚙ Moss`, or
     `Choose projects ›`): **pushes** onto `sheetStack`, revealing `← Back`.

4. **Bottom-first ergonomics & at most one text field per route.**
   Because `IslandSheet` grows upward out of `IslandBar`, the **bottom edge of
   the sheet sits closest to the trigger, thumb, and pointer**:
   - At most **one** text input may exist on any route (`@FocusState` owned by
     `DayScreen` / `IslandSheetFrame`), and it is **always pinned at the bottom**
     (Moss composer in `.chat`, search/capture bar in `.command`, project search
     in `.projectPicker`).
   - Routes that pick or filter (`.command(.add)` and `.filters`) never embed an
     inline searchable tree beside another field or footer — they show a compact
     `"Project ›"` / `"Choose projects ›"` row that **pushes** `.projectPicker`
     and preserves drafts on `IslandNav`.

5. **Liquid Glass never scrolls.**
   `.glassEffect(.regular.interactive(), ...)` belongs strictly on **floating,
   non-scrolling chrome**: `IslandBar` and `IslandSheetIconButton` (`← Back`,
   `⚙ Moss`, `✕ Close` in sheet headers). Scrolling column controls
   (`IslandControlPill`, `IslandFilterChip`, scrolling `IslandIconButton`) use
   crisp solid `TodayLook.card` / `TodayLook.action` surfaces with `0.5pt`
   hairlines, and dense reading sheets use **solid `TodayLook.card`** so text,
   stripes, badges, and hairlines stay sharp over every `Ground`.

6. **One component per concept.**
   One grouped list (`IslandGroupedList`), one flat list (`IslandList`), one
   row (`IslandRow`), one record badge (`IslandTypeBadge`), one `28pt` capsule
   control pill (`IslandControlPill` / `IslandFilterChip` / `IslandFilterPill`),
   one nested project tree (`IslandProjectTreeList` without an embedded search
   box), and one transient shell (`IslandSheetFrame`). Never hand-roll ad-hoc
   sheet chrome, inline `Menu` dropdowns for project picking (right-click
   `.contextMenu` stays), or one-off card corners.

7. **Explicit AI provenance (`✨`) and curated feeds.**
   Every Moss suggestion, inferred project link, proposed patch, or memory uses
   `TodayLook.moss` / `mossWords` + `✨`. Raw provider chat firehoses and
   timestamp/bot stubs never enter curated lists.

---

## 2. Audit of Pre-Unification Drift (Resolved by This Refactor)

Seven competing UI surfaces and drifting corner radii accumulated across
`apps/today/apple/UI/`:

| Flow | Previous implementation | Previous inconsistency | Unified `IslandSheet` target |
| --- | --- | --- | --- |
| **Record detail** | `IslandDetailPanel` (`.popup` / `.overlay` / `.column`) | Duplicated chrome from Chat, dead `.column` branch, `14pt` inner section boxes, `36pt` badge vs `32pt` elsewhere | `.detail(IslandDetail)` in `IslandSheetFrame` (`.fitted()`, `32pt` badge, `12pt` section boxes); footer `✨ Chat with Moss` pushes `.chat` |
| **Moss Chat** | `IslandChatPanel` (`.popup` on Mac/iPad, separate `.sheet` on iPhone) | Could not push/pop across compact iPhone `.sheet` vs `.overlay`; external drag gesture & shadow drift | `.chat(id: UUID)` in `IslandSheetFrame` (`.filled`); `Asking` stays in `DayScreen` and stays mounted hidden under pushed Moss settings |
| **Command Palette & Add Task (`⌘K` / `+` / `⌘N`)** | Top Spotlight `IslandCommandPalette` (`22pt` glass modal at `y = 72pt`) + inline `addBar` with `Menu` dropdown | Top vs bottom search mismatch; inline `addBar` pushed Tasks column down and used SwiftUI `Menu` instead of project tree | `.command(.search)` & `.command(.add)` in `IslandSheetFrame` (`anchor: .bottom`, bottom-up best-match ordering, `↑`/`↓` keys, pushes `.projectPicker`) |
| **Filters (`Tasks` / `Updates`, `⌘F`)** | Tall inline `tasksFilterPanel` / `updatesFilterPanel` inside tab columns + nested `IslandProjectTreePicker` | Pushed task/update lists offscreen; nested `ScrollView` + competing search field; middot label `"Filters · 3"` + rotating chevron | `.filters(IslandTab)` short `.fitted()` sheet (~300pt, no text field); `"Choose projects ›"` pushes `.projectPicker(.multi)`; live filtered subtitle in header |
| **Project Priorities (`⚑`)** | `⚑` on both Tasks & Updates + `Manage flags` in both filter panels + `Chat with Moss` footer | Duplicate entry points & unneeded AI chat footer | Single `⚑` button on `Tasks` header + `⌘K` `"Project priorities"` action → `.detail(.route(.priorities))`, no chat footer |
| **Project Picker** | Separate OS `.sheet(item: nav.projectPicker)` (`IslandProjectPickerSheet`) | Popped a second system dialog over sheets/canvas | `.projectPicker(IslandProjectPickerRequest)` inside `IslandSheetFrame` (single & multi-select, bottom search, `"Remove project"` first row) |
| **Environment & sizing** | `.overlay` outside `.environment(\.colorScheme)` & `windowHeight`; `bodyHeight` `onGeometryChange` round-trip | Popups ignored `.closing` dark mode, fell back to `windowHeight = 760`, and jittered 1 frame at `200pt` | Overlays mounted inside scheme/height environment; declarative `ViewThatFits` `.fitted` vs `.filled` body modes |

**Actual dead code cleaned up (and live legacy symbols preserved):**
- **Removed:** `IslandPanelPresentation`, `IslandChatPresentation`, `presentedInSheet`, `IslandInspector`, `IslandPage`, `islandPage(_:)`, `IslandProjectPickerSheet`, `IslandProjectTreePicker`, `rightPanelOpen` param on `Island.visibleTabColumns`, `detailFocusCount`, `commandPaletteOpen`, `searchRequestedTab`, `tasksFiltersOpen`, `updatesFiltersOpen`, `projectPicker`, `IslandPagerPage` `coveredRoute` cover branch, `IslandNav.shared` fallback lookups.
- **Preserved (still live outside Island tabs):** `PaneSizes.cardRadius` / `listRadius` (used by `Surfaces.swift`, `SendLines.swift`, `ComposerBar.swift`), `IslandDetailHeader` / `IslandTaskPage` / `IslandMeetingPage` (used by `Pages.swift` and `StartGalleryTests.swift`).

---

## 3. Spatial Architecture & Breakpoints

```
┌─────────────────────────────────────────────────────────────────────────┐
│ Top Chrome (shared, outside horizontal pager)                           │
│   WindowControlsRoom(showsBackground: false)  +  notices()              │
│   Background: IslandTopBackdrop (solid ground.top + 18pt EdgeFade)      │
├─────────────────────────────────────────────────────────────────────────┤
│ Layer 0: Static Column Canvas (full height, never squeezes or shifts)   │
│                                                                         │
│   Compact (< 820pt):     [ Visible Tab (1 of 3) ]                       │
│   Medium (820–1159pt):   [ Visible Tab A ] │ [ Visible Tab B ]          │
│   Wide (≥ 1160pt):       [ Now ] │ [ Tasks ] │ [ Updates ]              │
│                                                                         │
│ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ ─ │
│ Layer 1: Floating Island + Transient Surface (pinned at bottom)         │
│                                                                         │
│                   ┌───────────────────────────────┐                     │
│                   │       IslandSheetFrame        │  ← expands upward   │
│                   │  (maxWidth: 540 on Mac/iPad)  │    from IslandBar   │
│                   └───────────────────────────────┘                     │
│                       ( SendLinesOver )                                 │
│                   [ Now · Tasks · Updates ] (⌘K) (✨)  ← IslandBar      │
└─────────────────────────────────────────────────────────────────────────┘
```

### Breakpoints (`Island.columns` in `IslandScreen.swift`)

| Width tier | Columns | Pager behavior | `IslandBar` offers | Transient surface |
| --- | --- | --- | --- | --- |
| **Compact** (`< 820pt`) | `1` column (`iPhone`, iPad Slide Over, narrow Mac) | Horizontal snap pager `[Now, Tasks, Updates]` | `[Now, Tasks, Updates]` + `⌘K` + `✨` | iOS: **one native `.sheet`** (`IslandSheetPresentation.nativeSheet`) hosting `IslandSheetRoute` stack; macOS: centered `IslandSheetFrame` popup (`maxWidth: 540`) |
| **Medium** (`820–1159pt`) | `2` static columns (iPad portrait, medium Mac) | Horizontal 2-page window (`Now+Tasks` or `Tasks+Updates`) with `1pt` `IslandHairline` | `[Now, Tasks, Updates]` sliding 2-tab lens + `⌘K` + `✨` | Centered `IslandSheetFrame` popup (`maxWidth: 540`) |
| **Wide** (`≥ 1160pt`) | `3` static columns (`Now | Tasks | Updates`) | Pager scroll disabled; all 3 tabs visible (`1pt` `IslandHairline` dividers) | Empty tab pill; `⌘K` + `✨` centered | Centered `IslandSheetFrame` popup (`maxWidth: 540`) |

### Layout Invariants

- **Top chrome invariance:** `WindowControlsRoom` and `notices()` live **once**
  above the horizontal pager backed by `IslandTopBackdrop`. Horizontal pager
  children (`IslandTabsView`) set `addsWindowControlsRoom: false` and
  `addsTopEdgeFade: false` so tab switches never re-measure top insets or jump
  vertically.
- **Ground environment wrapping:** `.overlay(alignment: .bottom)` and `.sheet`
  inherit `.environment(\.colorScheme, app.pane.ground.scheme(in: system))` and
  `.environment(\.windowHeight, height)` so `.closing` dark grounds apply to
  every transient surface.
- **No column mutation on inspection or deep links:** Tapping rows, opening chat,
  adding tasks, filtering, or opening widget links (`links?.take()`) opens or
  replaces `sheetStack` cleanly without covering tabs with `state.path`.

---

## 4. The One Transient Surface: `IslandSheet`

### Anatomy (`IslandSheetFrame`)

```
┌────────────────────────────────────────────────────────────────────┐
│  [‹ Back (when stack > 1)]   EYEBROW      [HeaderAct] [ ✕ ] (30pt) │
│  [32pt Badge]  Title (title3 bold)               [HeaderTrailing]  │
│                Subtitle (footnote, inkSecond)                      │
├────────────────────────────────────────────────── 0.5pt hairline ──┤
│                                                                    │
│  Body (.fitted ViewThatFits / ScrollView, OR .filled full height)  │
│                                                                    │
├────────────────────────────────────────────────── 0.5pt hairline ──┤
│  Bottom Interactive Zone (closest to IslandBar / thumb / pointer)  │
│   • Single bottom text input + submit/quick actions (.chat/.command│
│     /.projectPicker), OR                                           │
│   • Primary footer action bar (Reset · Done / ✨ Chat with Moss)   │
└────────────────────────────────────────────────────────────────────┘
```

### Presentation & Sizing Rules

- **Mac & regular iPad (`.popup`):**
  - `maxWidth: 540`, `maxPopupHeight = max(260, min(600, availableHeight * 0.72, availableHeight - 110))`.
  - `.fitted(anchor:)`: Uses `ViewThatFits(in: .vertical)` wrapping short content at its natural height and falling back to `ScrollView` capped at `maxBodyHeight` when taller — zero `onGeometryChange` frame-lag. `.command(.search)` uses `anchor: .bottom` so results anchor right above the input field.
  - `.filled`: Fixed popup height (`max(280, min(580, availableHeight * 0.68, availableHeight - 110))`) for `.chat` transcripts.
- **Compact iOS (`< 820pt` on iOS, `.nativeSheet`):**
  - Presented inside **one** system `.sheet` (`presentationBackground(TodayLook.card.color)`, `presentationDragIndicator(.visible)`).
  - Detents: `.large` for `.chat`, `.command`, `.projectPicker` (keyboard/input heavy routes); `[.medium, .large]` for `.detail`, `.filters` (scannable routes), automatically handled by UIKit keyboard avoidance.

### Dismissal Classes & Esc Rule

| Class | Routes | Outside tap on Mac/iPad | `Esc` key order |
| --- | --- | --- | --- |
| **Persistent** | `.detail`, `.chat`, `.filters` | Background remains live (scroll, tap rows to replace stack); `✕` or `Esc` closes | 1. Pop if `sheetStack.count > 1` → 2. Close sheet |
| **Transient** | `.command`, `.projectPicker` | Invisible backdrop catcher (`Color.clear`) intercepts click outside sheet to pop/close without triggering underlying rows | 1. Clear non-empty `commandQuery`/`projectSearchQuery` → 2. Pop if `sheetStack.count > 1` → 3. Close sheet |

### Canonical 5-Route Matrix (`IslandSheetRoute`, Equatable by `id`)

| Trigger | Route | Body mode | Body contents | Bottom zone | Chat footer |
| --- | --- | --- | --- | --- | --- |
| Tap row / widget link / `⚑` Priorities / `⚙` Moss | `.detail(IslandDetail)` | `.fitted` | Record info (`12pt` boxes), related records (`›` pushes), actions | `✨ Chat with Moss` on task/meeting/project/person/approval/session/update/run; **none** on `.priorities` or `.mossSettings` | Pushes `.chat(id:)` |
| `✨` bar button / swipe up / `Chat with Moss` footer | `.chat(id: UUID)` | `.filled` | `ChatSessionView` transcript (payload in `DayScreen.asking`; mounted hidden if `.mossSettings` pushed on top) | Moss composer + Send/Stop | Built into `ChatSessionView` |
| `⌘K` / Search pill / `+` Tasks / `⌘N` | `.command(.search \| .add)` | `.fitted(.bottom)` | **`.search`:** Bottom-up list capped at 8 rows (best match at index `0` closest to bottom field; empty query shows `Project priorities`, `Chat with Moss`, `Settings` + recent items). **`.add`:** Single compact `"Project ›"` row pushing `.projectPicker(.single)`. | **Single bottom `TextField`** + clear button + (`+ Task` & `✨ Moss` in `.search` when typed; `+ Add` in `.add`). `↑`/`↓` move highlight, `↩` runs highlighted/first action. | No |
| `Filters` pill (`Tasks` or `Updates`) / `⌘F` | `.filters(IslandTab)` | `.fitted` | Live count subtitle in header; Status/Unread, Flag, Scope pills, selected chips + `"Choose projects ›"` row pushing `.projectPicker(.multi)`, Group by, Source. Zero text fields. | **`Reset` (quiet) + `Done` (primary)** | No |
| `"Assign/Change project"` / `"Choose projects ›"` | `.projectPicker(request)` | `.fitted` | Optional first `"Remove project"` / `"Unlinked"` row (`.single`), searchable `IslandProjectTreeList` (`.` single checkmarks or multi checkboxes) | **Single bottom project search `TextField`** (`magnifyingglass`) + `"Done"` button in `.multi` mode | No |

App **Settings** (`⌘,` / `⚙` in `Now` header on iOS) remains a separate system `.sheet`.

### Focus Ownership

- One `@FocusState` (`sheetInputFocused`) owned at the sheet container level, driven by `.task(id: route.id)`.
- Auto-focuses `.command` on all platforms, `.projectPicker` on macOS only (never forces the iPhone software keyboard up when pushing `.projectPicker` or returning via `← Back`).

---

## 5. Design Tokens

### Corner Radius Scale (`TodayLook.Radius`)

All `Island` surfaces use named continuous (`style: .continuous`) radii:

| Token | Value | Use for |
| --- | --- | --- |
| `TodayLook.Radius.micro` | `4pt` | `TileView` project monograms, unlinked dashed square (`5pt` tree checkboxes) |
| `TodayLook.Radius.control` | `8pt` | Bottom search/input beds, hover/selection highlights inside lists (`IslandTypeBadge` uses `(size * 0.28).rounded()` ≈ `9pt` at `32pt`, matching its icon proportion) |
| `TodayLook.Radius.card` | `12pt` | `IslandCard` containers (`IslandGroupedList`, `IslandList`, empty states) and section boxes inside `IslandSheet` |
| `TodayLook.Radius.sheet` | `16pt` | `IslandSheetFrame` popup container (single unified `0.75pt` `TodayLook.line(scheme)` stroke, shadow `radius: 22, y: 8, opacity: dark ? 0.42 : 0.16`) |
| **Pill / Circle** | `Capsule()` / `Circle()` | `IslandBar`, `IslandSheetIconButton` (`30pt`), `IslandControlPill` / `IslandFilterChip` / `IslandFilterPill` (`28pt` height), primary footer buttons |

Note: Legacy `PaneSizes.cardRadius` (`26pt`) and `PaneSizes.listRadius` (`22pt`)
remain active for `Surfaces.swift`, `SendLines.swift`, and `ComposerBar.swift`
outside Island views.

### Color & Surface Roles (`TodayLook` in `TodayLook.swift`)

Warm paper and ink, as Mneme's desktop app is drawn: one green for what acts and what is chosen, vermilion for what needs attention, and colour nowhere else but the flags and the moments of the day.

- **Text ink:** `ink` (`#282521` / `#F3EFE8` dark) for titles, and filled for a project's tile, whose letters are `onInk`; `inkSecond` (`#5E574F` / `#BCB5AA` dark, ≥ 4.5:1 contrast) for subtitles, headers, timestamps, counts; `inkQuiet` for non-text marks (chevrons, unchosen rings).
- **Cards & separators:** `card` (`#FFFDFA` / `#242320` dark) for all `IslandCard`s, scrolling control pills, and `IslandSheet` panels; `fillQuiet` (`#F6F3ED` / `#302E2A` dark) for project group headers, nested inset panels, and secondary buttons; `edge` (`#DDD6CC` / `#403C37` dark) at `1pt` round a card, which carries the card more than its shadow does, round an unchosen pill, and between two columns (`IslandHairline`); `line(scheme)` at `0.5pt` between rows (`0.75pt` sheet border).
- **Semantic accents:** `action`/`onAction` (`#225847` / `#A2D7BC` dark) for the primary button, a ticked box, a chosen pill and, at `14%`, the shape behind the open tab, whose words are `ink`; `moss`/`mossWords`/`mossFill`, the same green, always beside `✨`; `urgent`/`urgentWords`/`urgentFill`, `cautionWords`/`cautionFill`, `flagHigh`/`flagMedium`/`flagLow` (`4pt` `StripeView`).
- **Ambient backdrop:** `Ground` gradient, down to paper: `working` is paper itself, a shade deeper at the top, and `waking` (apricot), `planning` (straw), `meeting` (heather) and `urgent` (clay) tint it; `.closing` (dusk) forces `.dark` color scheme automatically across columns and sheets.

`LookTests` holds words to 4.5:1 and marks (`inkQuiet` among them) to 3:1 on every one of these surfaces, in both appearances, and what is chosen in the bar apart from what is not in lightness as well as hue.

### Type

- **Titles** (a tab's name, a page's title, a sheet's title) are set in Newsreader SemiBold (`PaneSizes.Fonts.pageTitle(_:)` at `32pt`, `sheetTitle(_:)` at `24pt`), the serif Mneme's desktop app sets its own in, and grow with Dynamic Type. The file is in the framework (`UI/Look/Fonts/`), unchanged, under the SIL Open Font License beside it.
- **Newsreader draws Latin alone.** A title with a letter it has not (Greek, Cyrillic, an emoji) is set whole in the system's serif (`DisplayFace.draws(_:)`), so no line changes face in the middle. That is why both take the words they set.
- **Everything else** is the system's font, in the Dynamic Type styles of `PaneSizes.Fonts`. A title is the only serif on a screen.

### Motion & Transitions

| Surface | Motion token | Behavior |
| --- | --- | --- |
| **Tab paging (`ScrollPosition`)** | `.snappy(duration: 0.30)` | Driven solely by `scrollPosition.scrollTo(id: target, anchor: .leading)` with `programmaticScrollTarget` guard |
| **`IslandBar` sliding lens** | `.spring(response: 0.35, dampingFraction: 0.82)` | Smoothly spans 1 or 2 visible tabs inside `IslandBar` |
| **`IslandSheet` expand / collapse** | `.spring(response: 0.34, dampingFraction: 0.84)` | Asymmetric bottom-anchored scale (`0.78` in / `0.86` out) + vertical offset (`24pt` in / `16pt` out) + opacity; honors `accessibilityReduceMotion` (`.opacity` + `.easeOut(duration: 0.15)`) |
| **In-place folds & chip toggles** | `Island.motion` (`.snappy(duration: 0.24)`) | Section collapse/expand, tree folder disclosure, filter chip updates |

---

## 6. Canonical Component Catalogue

| Concept | Component | Location | Usage rule |
| --- | --- | --- | --- |
| **Transient overlay shell** | `IslandSheetFrame` & `IslandSheetRoute` | [`IslandScreen.swift`](../apple/UI/Views/IslandScreen.swift) | **Only** shell for all transient popups/sheets (`popup` on Mac/iPad, `nativeSheet` on compact iOS) |
| **Floating sheet chrome buttons** | `IslandSheetIconButton` | [`IslandScreen.swift`](../apple/UI/Views/IslandScreen.swift) | **Only** `30pt` Liquid Glass circle button (`←`, `⚙`, `✕`) inside `IslandSheetFrame` |
| **Scrolling pill controls** | `IslandControlPill`, `IslandFilterChip`, `IslandFilterPill`, `IslandIconButton` | [`IslandKit.swift`](../apple/UI/Views/IslandKit.swift) | Solid `28pt` capsule / `32pt` circle controls (`Filters` with monospaced count badge — no middot, no chevron) |
| **Card container** | `.islandCard()` (`IslandCard`) | [`IslandKit.swift`](../apple/UI/Views/IslandKit.swift) | Solid `12pt` card container for lists and empty states |
| **Project-grouped / flat lists & rows** | `IslandGroupedList`, `IslandList`, `IslandRow`, `IslandTypeBadge`, `IslandRowActionButton`, `IslandRowTick` | [`IslandKit.swift`](../apple/UI/Views/IslandKit.swift) | Shared `32pt` badge + `12pt` cards + `32pt` trailing action slots |
| **Nested project tree** | `IslandProjectTreeList` & `IslandProjectPickerView` | [`IslandKit.swift`](../apple/UI/Views/IslandKit.swift) | Read-only `query` driven by parent bottom search bar (`checkmark` single or `checkbox` multi-select) |
| **Floating Island chrome** | `IslandBar` | [`IslandScreen.swift`](../apple/UI/Views/IslandScreen.swift) | Bottom glass navigation capsule + `⌘K` search pill + `✨` Moss trigger + upward swipe gesture |

---

## 7. Keyboard Shortcuts, Feed Hygiene & Anti-Patterns

### Keyboard Shortcuts (`DayScreen.islandShortcuts`)

- `⌘K`: Toggle `.command(.search)` sheet.
- `⌘N`: Open `.command(.add)` sheet scoped to active single project filter (if any).
- `⌘F`: Open `.filters(targetTab)` on visible `Tasks`/`Updates` column (or `.command(.search)` when only `Now` is visible).
- `⌘,`: Open App Settings modal.
- `↑` / `↓` & `↩`: Navigate bottom-up command results & submit active form (`.command(.search)`, `.command(.add)`, Chat message).
- `Esc`: Clear non-empty `.command`/`.projectPicker` search query → else pop `sheetStack` → else close sheet.

### Never Do (Anti-Patterns)

- **Never** add a 4th docked column, resize `Now | Tasks | Updates`, or push `state.path` over tabs on inspection or widget links.
- **Never** insert inline text fields or multi-section filter panels above lists inside tabs.
- **Never** embed a second text field or nested `ScrollView` inside a `.fitted` `IslandSheet` body.
- **Never** put `.glassEffect` on scrolling pills, chips, cards, or multi-line body text.
- **Never** use an inline `Menu` dropdown for project selection (`contextMenu` on rows stays).
- **Never** bypass `IslandSheetFrame` / `TodayLook.Radius` with custom popup corners, shadows, or OS picker sheets.

---

## 8. Unification Convergence Phases (Completed)

- **Phase A0 + A:** Fixed `DayScreen` color scheme/height environment scope, extracted `IslandTasksFilterModel` & `IslandUpdatesFilterModel`, hoisted drafts & `sheetStack` (`IslandSheetRoute`) into `IslandNav`, routed widget links to details, added `TodayLook.Radius`, and built `IslandSheetFrame` with `ViewThatFits` `.fitted` vs `.filled` body modes and single-owner focus.
- **Phase B:** Migrated `IslandDetailPanel` (all `32pt` badges, `12pt` inner boxes, stack pushing for detail → chat / projectPicker / priorities / mossSettings), `IslandChatPanel` (mounted-state preservation), `IslandProjectPickerView` (single + multi select), scrolling solid pills/buttons, and compact iOS single native `.sheet`.
- **Phase C:** Rebuilt `⌘K` (`.search` bottom-up list + `↑`/`↓`/`↩` + stable `+ Task` & `✨ Moss`, `.add` mode with compact project row), short `.filters` sheet (`Tasks` / `Updates`), single `⚑` entry point, and removed inline `addBar` / `tasksFilterPanel` / `updatesFilterPanel`.
- **Phase D:** Removed legacy presentation enums, `IslandInspector`, `IslandPage`, `IslandProjectPickerSheet`, `IslandProjectTreePicker`, `coveredRoute`, `IslandNav.shared` fallbacks, and updated `IslandWaveTests` across all 5 canonical routes and 3 width tiers.
