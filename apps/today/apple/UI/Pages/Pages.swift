import SubstrateUI
import SwiftUI
import TodayCore

/// The page a route names, as the presentation has it now.
struct PageView<Bottom: View>: View {
    var page: PagePresentation
    var back: (() -> Void)?
    /// The field, fixed at the bottom of every page but the ones with a
    /// Save of their own (the plan, the suggested tasks), which takes its
    /// place.
    @ViewBuilder var field: () -> Bottom

    /// The island prototype: Tasks and Updates are tabs, drawn to one pattern (IslandScreen.swift).
    @AppStorage(Island.key) private var island = true

    var body: AnyView {
        if island, case let .task(task) = page {
            return AnyView(
                PageScaffold(back: nil, carded: false) {
                    IslandTaskPage(page: task, back: back)
                } bottom: {
                    field()
                }
                .safeAreaInset(edge: .top, spacing: 0) { WindowControlsRoom() }
            )
        } else if island, case let .meeting(meeting) = page {
            return AnyView(
                PageScaffold(back: nil, carded: false) {
                    IslandMeetingPage(page: meeting, back: back)
                } bottom: {
                    field()
                }
                .safeAreaInset(edge: .top, spacing: 0) { WindowControlsRoom() }
            )
        } else {
            return pages
        }
    }

    private var pages: AnyView {
        switch page {
        case let .plan(plan):
            return AnyView(
                PageScaffold(back: back) {
                    PlanPageView(plan: plan)
                } bottom: {
                    PlanBar(plan: plan)
                }
            )
        case let .suggested(suggested):
            // A title card, then the rows on the ground as the day's are, so the page is no one card.
            return AnyView(
                PageScaffold(back: back, carded: false) {
                    SuggestedPageView(page: suggested)
                } bottom: {
                    // A page with nothing to answer and nothing chosen has no Save: how it is answered is said in the
                    // page, so a bar there would hold one button that cannot be pressed.
                    if !suggested.groups.isEmpty || suggested.save.save.enabled { SaveBarView(bar: suggested.save) }
                }
            )
        case let .updates(updates):
            // A title card, then one row a project on the ground, as the day's own rows of updates are.
            return AnyView(
                PageScaffold(back: back, carded: false) {
                    UpdatesPageView(page: updates)
                } bottom: {
                    field()
                }
            )
        case let .projects(projects):
            return AnyView(
                PageScaffold(back: back) {
                    ProjectsPageView(page: projects)
                } bottom: {
                    field()
                }
            )
        case let .project(project):
            // Its flag is changed from the bar: the options open at the top of the page.
            return AnyView(
                PageScaffold(back: back, control: { top in AnyView(ProjectFlagButton(page: project, top: top)) }) {
                    ProjectPageView(page: project)
                } bottom: {
                    field()
                }
            )
        default:
            return AnyView(
                PageScaffold(back: back) {
                    defaultPageBody
                } bottom: {
                    field()
                }
            )
        }
    }

    private var defaultPageBody: AnyView {
        switch page {
        case let .priorities(priorities): return AnyView(PrioritiesPageView(page: priorities))
        case let .person(person): return AnyView(PersonPageView(page: person))
        case let .meeting(meeting): return AnyView(MeetingPageView(page: meeting))
        case let .task(task): return AnyView(TaskPageView(page: task))
        case let .openTasks(open): return AnyView(OpenTasksPageView(page: open))
        case let .notWithYou(away): return AnyView(NotWithYouPageView(page: away))
        case let .missing(missing):
            return AnyView(
                Group {
                    PageTitle(title: missing.title)
                    PageText(missing.line, quiet: true)
                }
            )
        case .plan, .projects, .project, .suggested, .updates:
            return AnyView(EmptyView())
        }
    }
}

// MARK: Priorities

/// The priorities: only a project is one. A flag opens its three options
/// under the entry and a change applies at once, so what the assistant
/// suggests has the pill and is not selected.
struct PrioritiesPageView: View {
    var page: PrioritiesPage

    var body: some View {
        PageTitle(title: page.title)
        PageText(page.note, quiet: true)
        if !page.suggested.isEmpty {
            PageSection(label: page.suggestedTitle) {
                ForEach(Array(page.suggested.enumerated()), id: \.element.id) { index, entry in
                    PriorityEntryView(entry: entry, first: index == 0)
                }
            }
        }
        PageSection(label: page.entriesTitle) {
            ForEach(Array(page.entries.enumerated()), id: \.element.id) { index, entry in
                PriorityEntryView(entry: entry, first: index == 0)
            }
        }
        PageSection(label: page.addTitle) {
            if let empty = page.addEmpty {
                PageText(empty, quiet: true)
            } else {
                OptionListView(page.add)
            }
        }
    }
}

/// One priority on its page: its stripe, its tile at the middle of the
/// first line of its name, the name with the row's width, where the
/// project is under it in small type, how today stands, and the flag icon
/// button, which opens the flag's three options under the row. "Remove" is
/// used rarely and is not on every row: it is behind the row's long press,
/// and under the flag's options while they are open.
struct PriorityEntryView: View {
    @Environment(\.sizes) private var sizes
    var entry: PriorityEntry
    var first = false

    @Environment(PaneViewState.self) private var state
    @Environment(\.pane) private var pane

    private var flagID: String { "priority:" + entry.id }
    private var flagOpen: Bool { state.isOpen(flagID) || entry.flag.open }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .top, spacing: sizes.row.controlGap) {
                name
                // At the middle of the name's first line, as the tile is.
                EndRoom(font: sizes.text.rowTitle) {
                    IconButton(
                        Symbol.flag, label: "Flag: \(entry.flag.word). Show the three options", small: true, look: flagOpen ? .pressed : .quiet
                    ) {
                        state.toggle(flagID)
                    }
                }
                .padding(.top, sizes.gap)
            }
            if flagOpen {
                // One view that arrives (a transition on several views at once lays them out as its own).
                VStack(alignment: .leading, spacing: 8) {
                    FlagOptionsView(control: entry.flag)
                    if let remove = entry.remove { PaneButton(remove) }
                }
                .padding(.bottom, 6)
                .transition(.unfold)
            }
        }
        .rowLine(!first)
        // A long press on a priority: the system's menu, with Remove.
        .rowMenu([entry.remove].compactMap { $0 })
    }

    private var name: some View {
        Button {
            if let route = entry.opens { pane.open(route) }
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: sizes.lead) {
                FirstLineMark(width: sizes.leadBox, font: sizes.text.rowTitle) { TileView(tile: entry.tile, size: .row) }
                VStack(alignment: .leading, spacing: 1) {
                    Text(entry.name).font(sizes.text.rowTitle).foregroundStyle(.ink).multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                    if let path = entry.path {
                        Text(path).font(sizes.text.footnote).foregroundStyle(.inkSecond).multilineTextAlignment(.leading)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    if let line = entry.line {
                        Text(line).font(sizes.text.second).foregroundStyle(.inkSecond).multilineTextAlignment(.leading)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .stripe(entry.flag.stripe, inset: 2)
            .padding(.vertical, sizes.gap)
            .frame(maxWidth: .infinity, minHeight: sizes.target, alignment: .topLeading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(entry.opens == nil)
        .accessibilityValue(entry.flag.stripe.spoken)
        .accessibilityHint(entry.opens == nil ? "" : "Opens its page")
        .rowActions([entry.remove].compactMap { $0 })
    }
}

// MARK: Lists a page holds

/// Meetings as a list of rows that open their pages, on the card they are
/// drawn on with no surface of their own, on the grid of every list on a
/// card (`PaneSizes.CardList`).
struct MeetingLines: View {
    @Environment(\.sizes) private var sizes
    var lines: [MeetingLine]
    @Environment(\.pane) private var pane

    var body: some View {
        VStack(spacing: 0) {
            ForEach(Array(lines.enumerated()), id: \.element.id) { index, line in
                Button {
                    pane.open(line.opens)
                } label: {
                    ListHead(icon: .glyph(.meeting), title: line.title, line: line.line)
                        .padding(.leading, sizes.list.stripeRoom)
                        .padding(.vertical, sizes.gap)
                        .frame(maxWidth: .infinity, minHeight: sizes.target, alignment: .topLeading)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .rowLine(index > 0)
                .accessibilityHint("Opens its page")
            }
        }
    }
}

// MARK: A person, a meeting, a task

/// A person's page: the tasks that involve the person, the suggestions,
/// and when the owner sees the person. A person has no flag.
struct PersonPageView: View {
    var page: PersonPage
    var head = true
    var showMoss = true

    var body: some View {
        if head {
            PageTitle(icon: .badge(page.badge), title: page.name)
            if let sees = page.sees { PageText(sees, quiet: true) }
        }
        // No heading over nothing: with no task open, one sentence says so.
        if page.tasks.isEmpty {
            if let empty = page.tasksEmpty { PageText(empty, quiet: true) }
        } else {
            PageSection(label: page.tasksTitle) { TaskLines(lines: page.tasks) }
        }
        if !page.suggested.isEmpty {
            PageSection(label: page.labels.suggested) {
                ForEach(Array(page.suggested.enumerated()), id: \.element.id) { index, item in
                    SuggestedItemView(item: item, first: index == 0)
                }
            }
        }
        if !page.meetings.isEmpty {
            PageSection(label: page.labels.meetings) { MeetingLines(lines: page.meetings) }
        }
        if showMoss, let moss = page.moss { MossBoxView(box: moss) }
    }
}

struct MeetingPageView: View {
    var page: MeetingPage

    var body: some View {
        PageTitle(eyebrow: page.eyebrow, icon: .glyph(.meeting), title: page.title)
        if let meta = page.card.meta { PageText(meta, quiet: true) }
        MeetingCardView(card: page.card, scope: "page:" + page.id)
    }
}

struct TaskPageView: View {
    @Environment(\.sizes) private var sizes
    var page: TaskPage
    /// False under the island's own head (IslandTaskPage).
    var head = true

    var body: some View {
        if head {
            // The task it is a step of, above its title, and the way to it.
            if let within = page.within { WithinLink(button: within) }
            PageTitle(eyebrow: page.eyebrow, icon: .glyph(page.glyph), title: page.title, stripe: page.stripe) {
                // Its tick ends its title, at the middle of the title's first line, as it ends its row: empty on an
                // open task, which it finishes after the countdown every tick has; filled on a finished one, which
                // it opens again.
                if let tick = page.tick { EndRoom(font: sizes.text.pageTitle(page.title)) { PaneButton(tick, small: true) } }
            }
            if let line = page.line { PageText(line, quiet: true) }
        }
        if page.suggestion != nil, let closure = page.card.closure { TaskClosureView(proposal: closure) }
        if let suggestion = page.suggestion {
            // Not drawn where the line over its quoted ask says the same.
            if !suggestion.origin.isEmpty {
                Text(suggestion.origin).font(sizes.text.footnote).foregroundStyle(.inkSecond)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if let quote = suggestion.quote { QuoteText(quote, whole: true) }
            SuggestedProofView(item: suggestion)
            if let told = suggestion.told {
                ChipsView(chips: suggestion.chips)
                SuggestedToldView(told: told)
            } else {
                SuggestedStartView(item: suggestion)
                TaskStepsView(card: page.card)
                TaskDoorsView(card: page.card, scope: "page:" + page.id)
                SuggestedAnswersView(item: suggestion)
            }
            if let moss = page.card.moss { MossBoxView(box: moss) }
        } else {
            TaskCardView(card: page.card, scope: "page:" + page.id)
        }
    }
}

// MARK: Not with you now

/// "Not with you now", as a page: where a thing is while nobody needs the
/// owner, in two groups. What they are waiting on someone for, by their
/// own word, each with who, since when, who is waiting on them for it and
/// "Give it to me"; and what an agent session has. Not a list to work
/// through: each comes back by itself. Its lines stand on the grid of
/// every list on a card (`PaneSizes.CardList`).
struct NotWithYouPageView: View {
    var page: NotWithYouPage

    var body: some View {
        PageTitle(icon: .glyph(.away), title: page.title)
        if let empty = page.empty { PageText(empty, quiet: true) }
        if !page.waiting.isEmpty {
            PageSection(label: page.waitingLabel) {
                VStack(spacing: 0) {
                    ForEach(Array(page.waiting.enumerated()), id: \.element.id) { index, row in
                        WaitingRowView(row: row, first: index == 0)
                    }
                }
            }
        }
        if !page.sessions.isEmpty {
            PageSection(label: page.sessionsLabel) {
                VStack(spacing: 0) {
                    ForEach(Array(page.sessions.enumerated()), id: \.element.id) { index, row in
                        SessionLineView(row: row, first: index == 0)
                    }
                }
            }
        }
    }
}

/// A button with a word that a list gives its rows ("Still open", "Give it
/// to me"): low, at the trailing edge of the first line under the title,
/// its edge where a tick's box ends.
struct LineEndButton: View {
    @Environment(\.sizes) private var sizes
    var button: ButtonPresentation
    /// It stands under a tick: its target hangs below it and leaves the
    /// room over it to the tick.
    var below = false

    @Environment(\.pane) private var pane

    var body: some View {
        FirstLineControl(font: sizes.text.second) {
            Button {
                pane.perform(button)
            } label: {
                ButtonWord(text: button.title, glyph: button.wordGlyph, opensPage: button.opens != nil).lineLimit(1)
            }
            .buttonStyle(TodayButtonStyle(kind: .step, hangs: below))
            // The word drawn is the button's; a screen reader is told whose it is.
            .said(button.said)
        }
    }
}

/// A task the owner is waiting on someone for, on the page of what is not
/// with them. It is a task's row, as Next's are (`TaskRowLine`): its
/// title, its project with "Give it to me" at that line's end, who has it
/// and since when, who waits on the owner for it, and its tick. A tap on
/// its words opens the task's page, and it draws no arrow for that, as no
/// line of a list of things does: its end is its own control's.
struct WaitingRowView: View {
    var row: WaitingRow
    var first = true

    @Environment(\.pane) private var pane

    var body: some View {
        TaskRowLine(
            title: row.title, project: row.project, line: row.line, more: [row.waiting].compactMap { $0 }, stripe: row.stripe, tick: row.tick,
            menu: row.menu, button: row.give
        ) {
            pane.open(row.page)
        }
        .rowLine(!first)
    }
}

/// An agent session, on the page of what is not with the owner. It stands
/// on the grid a task's row does (`TaskRowLine`): its name; what runs it
/// and where, where a task's project stands, with the button that opens it
/// at its host at that line's end; how it stands; and under them the tasks
/// it works on. It is no task and has no tick, and it has no page here:
/// its place is its host's.
struct SessionLineView: View {
    @Environment(\.sizes) private var sizes
    var row: SessionRow
    var first = true

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            TaskRowLine(icon: .glyph(.session), title: row.title, place: row.place, line: row.line, step: row.step)
            if !row.tasks.isEmpty {
                HeldTasksView(label: row.tasksLabel, tasks: row.tasks)
                    .padding(.leading, sizes.list.words)
                    .padding(.bottom, sizes.gap)
            }
        }
        .rowLine(!first)
    }
}

/// The task a step is a step of, above the step's title as the way back
/// to it: its words in the second ink, left to wrap as far as they run.
struct WithinLink: View {
    var button: ButtonPresentation

    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane

    var body: some View {
        Button {
            if let route = button.opens { pane.open(route) }
        } label: {
            HStack(alignment: .firstTextBaseline, spacing: 4) {
                Text(button.title)
                    .font(sizes.text.sectionLabel)
                    .foregroundStyle(.inkSecond)
                    .multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .touchTargetHeight()
        }
        .buttonStyle(.plain)
        .accessibilityHint("Opens its page")
    }
}

// MARK: The plan

/// The plan, as a page: what yesterday left, then everything on the table
/// today, grouped by project. A draft until it is saved, and saving keeps
/// only what was ticked.
struct PlanPageView: View {
    @Environment(\.sizes) private var sizes
    var plan: PlanPage

    @Environment(PaneViewState.self) private var state

    var body: some View {
        PageTitle(icon: .glyph(.plan), title: plan.title)
        if let saved = plan.saved { SavedLine(saved) }
        if let opening = plan.opening { PageText(opening, quiet: true) }
        if let empty = plan.empty {
            PageText(empty, quiet: true)
        } else {
            PageText(plan.hint)
            PageText(plan.prioritiesLine, quiet: true)
        }
        if !plan.left.isEmpty {
            PageSection(label: plan.leftTitle) {
                ForEach(Array(plan.left.enumerated()), id: \.element.id) { index, left in
                    PlanLeftView(left: left, first: index == 0)
                }
            }
        }
        ForEach(plan.groups) { PlanGroupView(group: $0) }
        if let suggested = plan.suggested {
            // The suggested tasks have a page of their own: here, how many wait and the way to them.
            VStack(alignment: .leading, spacing: 8) {
                PageText(suggested, quiet: true)
                if let open = plan.suggestedOpen { PaneButton(open) }
            }
            .padding(.top, 8)
        }
        if !plan.overlaps.isEmpty {
            PageSection(label: plan.overlapsTitle) {
                ForEach(plan.overlaps) { overlap in
                    VStack(alignment: .leading, spacing: 4) {
                        Text(overlap.name).font(sizes.text.rowTitle).foregroundStyle(.ink)
                        Text(overlap.text).font(sizes.text.second).foregroundStyle(.inkSecond)
                            .fixedSize(horizontal: false, vertical: true)
                        OptionListView(overlap.options).padding(.top, 2)
                    }
                    .padding(.bottom, 6)
                }
            }
        }
        if !plan.sends.isEmpty {
            PageSection(label: plan.sendsTitle) {
                if let hint = plan.sendsHint { PageText(hint, quiet: true) }
                OptionListView(plan.sends)
            }
        }
        ForEach(plan.sent, id: \.self) { SavedLine($0) }
        if let note = plan.note {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: Glyph.moss.systemName).font(sizes.font(.footnote, weight: .semibold)).accessibilityHidden(true)
                Text(note).font(sizes.text.second).fixedSize(horizontal: false, vertical: true)
            }
            .foregroundStyle(.mossWords)
        }
    }
}

/// One project's part of the plan: its header, which opens the project,
/// then what could be for today.
struct PlanGroupView: View {
    @Environment(\.sizes) private var sizes
    var group: PlanPage.Group

    @Environment(PaneViewState.self) private var state
    @Environment(\.pane) private var pane

    private var moreID: String { "plan:more:" + group.id }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Button {
                if let route = group.opens { pane.open(route) }
            } label: {
                HStack(spacing: 8) {
                    if let tile = group.tile { TileView(tile: tile, size: .row) }
                    Text(group.name).font(sizes.font(.headline, weight: .bold)).foregroundStyle(.ink).multilineTextAlignment(.leading)
                    Spacer(minLength: 4)
                    Text(group.count).font(sizes.text.footnote.weight(.medium)).foregroundStyle(.inkSecond).fixedSize()
                }
                .stripe(group.stripe, inset: 4)
                .frame(minHeight: sizes.target)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .disabled(group.opens == nil)
            .accessibilityValue(group.stripe.spoken)
            if let meetings = group.meetings {
                Text(meetings).font(sizes.text.footnote).foregroundStyle(.inkSecond).fixedSize(horizontal: false, vertical: true)
            }
            if let empty = group.empty, group.items.isEmpty {
                Text(empty).font(sizes.text.footnote).foregroundStyle(.inkSecond)
            }
            ForEach(Array(group.items.enumerated()), id: \.element.id) { index, item in
                PlanItemView(item: item, first: index == 0)
            }
            if !group.more.isEmpty, let title = group.moreTitle {
                OpensInPlace(id: moreID) {
                    Text(title).font(sizes.text.button).foregroundStyle(.inkSecond)
                }
                .frame(minHeight: sizes.target)
                if state.isOpen(moreID) {
                    ForEach(Array(group.more.enumerated()), id: \.element.id) { index, item in
                        PlanItemView(item: item, first: index == 0).transition(.unfold)
                    }
                }
            }
        }
        .padding(.top, 8)
    }
}

/// One task yesterday left: its name, when it was due and why it matters,
/// its project and its people, and its own list. Nothing is chosen until
/// the owner chooses, and the plan's Save writes it.
struct PlanLeftView: View {
    var left: PlanPage.Left
    var first = true

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            RowHead(icon: .glyph(.task), title: left.title, line: left.line, stripe: left.stripe)
            ChipsView(chips: left.chips)
            OptionListView(left.options)
        }
        .padding(.vertical, 8)
        .rowLine(!first)
    }
}

/// One thing that could be for today: a square to tick, its reason, and
/// the flag icon button. Nothing moves on a tick.
struct PlanItemView: View {
    @Environment(\.sizes) private var sizes
    var item: PlanPage.Item
    var first = true

    @Environment(PaneViewState.self) private var state
    @Environment(\.pane) private var pane

    private var flagID: String { "plan:flag:" + item.id }
    private var flagOpen: Bool { state.isOpen(flagID) || item.flag.open }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .top, spacing: 4) {
                Button {
                    pane.send(item.toggle)
                } label: {
                    HStack(alignment: .top, spacing: sizes.gap) {
                        OptionMark(mark: .square, selected: item.ticked)
                        VStack(alignment: .leading, spacing: 3) {
                            Text(item.title)
                                .font(sizes.text.rowTitle)
                                .foregroundStyle(item.ticked ? AnyShapeStyle(.ink) : AnyShapeStyle(.inkSecond))
                                .multilineTextAlignment(.leading)
                                .fixedSize(horizontal: false, vertical: true)
                            if item.suggested { PillView(.suggested) }
                            if let why = item.why {
                                Text(why).font(sizes.text.second).foregroundStyle(.inkSecond).multilineTextAlignment(.leading)
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                            if let line = item.line {
                                Text(line).font(sizes.text.footnote).foregroundStyle(.inkSecond).multilineTextAlignment(.leading)
                                    .fixedSize(horizontal: false, vertical: true)
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .stripe(item.flag.stripe, inset: 0, room: 12)
                    .frame(minHeight: sizes.target, alignment: .top)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(item.ticked ? .isSelected : [])
                .accessibilityValue(item.flag.stripe.spoken)
                IconButton(
                    Symbol.flag, label: "Flag: \(item.flag.word). Show the three options", small: true, look: flagOpen ? .pressed : .quiet
                ) {
                    state.toggle(flagID)
                }
            }
            if flagOpen { FlagOptionsView(control: item.flag).transition(.unfold) }
        }
        .padding(.vertical, 8)
        .rowLine(!first)
    }
}

/// The plan's bar, in place of the field: one line that says exactly what
/// Save does, then the button.
struct PlanBar: View {
    @Environment(\.sizes) private var sizes
    var plan: PlanPage

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(plan.barLine).font(sizes.text.second).foregroundStyle(.ink)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.horizontal, 12)
            PaneButton(plan.save)
            if let reset = plan.reset { PaneButton(reset) }
        }
        .padding(8)
        .padding(.top, 4)
        .glass(in: RoundedRectangle(cornerRadius: 30, style: .continuous), dense: true)
        .padding(.horizontal, sizes.side - 2)
        .padding(.bottom, 6)
    }
}
