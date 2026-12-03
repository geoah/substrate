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

    var body: some View {
        switch page {
        case let .plan(plan):
            PageScaffold(back: back) {
                PlanPageView(plan: plan)
            } bottom: {
                PlanBar(plan: plan)
            }
        case let .suggested(suggested):
            // A title card, then the rows on the ground as the day's are, so the page is no one card.
            PageScaffold(back: back, carded: false) {
                SuggestedPageView(page: suggested)
            } bottom: {
                SaveBarView(bar: suggested.save)
            }
        case let .projects(projects):
            PageScaffold(trailing: projects.edit, back: back) {
                ProjectsPageView(page: projects)
            } bottom: {
                field()
            }
        case let .project(project):
            // Its flag is changed from the bar: the options open at the top of the page.
            PageScaffold(back: back, control: { top in AnyView(ProjectFlagButton(page: project, top: top)) }) {
                ProjectPageView(page: project)
            } bottom: {
                field()
            }
        default:
            PageScaffold(back: back) {
                switch page {
                case let .priorities(priorities): PrioritiesPageView(page: priorities)
                case let .person(person): PersonPageView(page: person)
                case let .meeting(meeting): MeetingPageView(page: meeting)
                case let .task(task): TaskPageView(page: task)
                case let .openTasks(open): OpenTasksPageView(page: open)
                case let .notWithYou(away): NotWithYouPageView(page: away)
                case let .missing(missing):
                    PageTitle(title: missing.title)
                    PageText(missing.line, quiet: true)
                case .plan, .projects, .project, .suggested: EmptyView()
                }
            } bottom: {
                field()
            }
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

/// One priority on its page: stripe, tile, name, how today stands, the
/// flag icon button and Remove.
struct PriorityEntryView: View {
    @Environment(\.sizes) private var sizes
    var entry: PriorityEntry
    var first = false

    @Environment(PaneViewState.self) private var state
    @Environment(\.pane) private var pane
    @Environment(\.dynamicTypeSize) private var typeSize

    private var flagID: String { "priority:" + entry.id }
    private var flagOpen: Bool { state.isOpen(flagID) || entry.flag.open }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if typeSize.isAccessibilitySize {
                VStack(alignment: .leading, spacing: 4) {
                    name
                    HStack(spacing: 6) { controls }
                }
            } else {
                HStack(alignment: .center, spacing: 6) {
                    name
                    controls
                }
            }
            if flagOpen { FlagOptionsView(control: entry.flag).transition(.unfold) }
        }
        .padding(.vertical, 6)
        .rowLine(!first)
    }

    private var name: some View {
        Button {
            if let route = entry.opens { pane.open(route) }
        } label: {
            HStack(alignment: .center, spacing: sizes.lead) {
                TileView(tile: entry.tile, size: .row)
                VStack(alignment: .leading, spacing: 1) {
                    Text(entry.name).font(sizes.text.rowTitle).foregroundStyle(.ink).multilineTextAlignment(.leading)
                    if let line = entry.line {
                        Text(line).font(sizes.text.second).foregroundStyle(.inkSecond).multilineTextAlignment(.leading)
                    }
                }
                Spacer(minLength: 0)
            }
            .stripe(entry.flag.stripe, inset: 2)
            .frame(maxWidth: .infinity, minHeight: sizes.target, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(entry.opens == nil)
        .accessibilityValue(entry.flag.stripe.spoken)
    }

    @ViewBuilder private var controls: some View {
        IconButton(
            Symbol.flag, label: "Flag: \(entry.flag.word). Show the three options", small: true, look: flagOpen ? .pressed : .quiet
        ) {
            state.toggle(flagID)
        }
        if let remove = entry.remove { PaneButton(remove).fixedSize() }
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

    var body: some View {
        PageTitle(icon: .badge(page.badge), title: page.name)
        if let sees = page.sees { PageText(sees, quiet: true) }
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
        if let moss = page.moss { MossBoxView(box: moss) }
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

    var body: some View {
        // The task it is a step of, above its title, and the way to it.
        if let within = page.within { WithinLink(button: within) }
        PageTitle(eyebrow: page.eyebrow, icon: .glyph(page.glyph), title: page.title, stripe: page.stripe) {
            // A finished task's filled tick, which opens it again.
            if let tick = page.tick { PaneButton(tick, small: true) }
        }
        if let line = page.line { PageText(line, quiet: true) }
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

/// A button with a word that ends a line of a list on a card, as the
/// first step ends a row of Next: low, at the trailing edge of the line
/// under the title, its edge where a tick's box ends.
struct LineEndButton: View {
    @Environment(\.sizes) private var sizes
    var button: ButtonPresentation

    @Environment(\.pane) private var pane

    var body: some View {
        FirstLineControl(font: sizes.text.second) {
            Button {
                pane.perform(button)
            } label: {
                ButtonWord(text: button.title, glyph: button.wordGlyph, opensPage: button.opens != nil).lineLimit(1)
            }
            .buttonStyle(.today(.step))
        }
    }
}

/// What stands under the title of a line that ends with a button: its
/// words, and the room of the button at the end of their first line where
/// both fit on it. Where they do not, the words have their lines whole and
/// the button a line of its own under them, at the trailing edge. Nothing
/// is cut for the button.
struct LineWithButton<Control: View>: View {
    @Environment(\.sizes) private var sizes
    /// Who, and since when; how it stands.
    var line: String
    /// One more line under it, quieter.
    var note: String?
    @ViewBuilder var control: () -> Control

    var body: some View {
        ViewThatFits(in: .horizontal) {
            VStack(alignment: .leading, spacing: sizes.row.textGap) {
                HStack(alignment: .firstTextBaseline, spacing: sizes.row.reasonGap) {
                    words(limit: 1)
                    Spacer(minLength: 0)
                    control()
                }
                more
            }
            VStack(alignment: .leading, spacing: sizes.row.stepGap) {
                VStack(alignment: .leading, spacing: sizes.row.textGap) {
                    words(limit: nil)
                    more
                }
                HStack(spacing: 0) {
                    Spacer(minLength: 0)
                    control()
                }
            }
        }
    }

    private func words(limit: Int?) -> some View {
        Text(line).font(sizes.text.second).foregroundStyle(.inkSecond)
            .multilineTextAlignment(.leading)
            .lineLimit(limit)
            .fixedSize(horizontal: false, vertical: limit == nil)
    }

    @ViewBuilder private var more: some View {
        if let note {
            Text(note).font(sizes.text.footnote).foregroundStyle(.inkSecond)
                .multilineTextAlignment(.leading)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}

/// A task the owner is waiting on someone for, on the page of what is not
/// with them: its name; who, and since when they said so, with "Give it to
/// me" at that line's end; and who is waiting on the owner for it. A tap
/// on its words opens the task's page, and it draws no arrow for that, as
/// no line of a list of things does: its end is its own control's.
struct WaitingRowView: View {
    @Environment(\.sizes) private var sizes
    var row: WaitingRow
    var first = true

    @Environment(\.pane) private var pane

    var body: some View {
        Button {
            pane.open(row.page)
        } label: {
            VStack(alignment: .leading, spacing: sizes.row.stepGap) {
                HStack(alignment: .firstTextBaseline, spacing: sizes.list.gap) {
                    FirstLineMark(width: sizes.leadBox) { GlyphView(glyph: .task) }
                    Text(row.title).font(sizes.text.rowTitle).foregroundStyle(.ink)
                        .multilineTextAlignment(.leading)
                        .lineLimit(2)
                        .fixedSize(horizontal: false, vertical: true)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                LineWithButton(line: row.line, note: row.waiting) {
                    // Its room alone: the button is laid over it, outside this line's own button.
                    if let give = row.give { LineEndButton(button: give).keepsRoom() }
                }
                .padding(.leading, sizes.leadBox + sizes.list.gap)
            }
            .padding(.vertical, sizes.gap)
            .frame(maxWidth: .infinity, minHeight: sizes.target, alignment: .topLeading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityValue(row.stripe.spoken)
        .accessibilityHint("Opens its page")
        .overRoom {
            if let give = row.give { LineEndButton(button: give) }
        }
        // The flag's stripe runs the height of the line, at the card's own edge; a line with no flag keeps its room.
        .stripe(row.stripe, inset: 8, room: sizes.list.stripeRoom)
        .padding(.leading, row.stripe.flag == nil ? sizes.list.stripeRoom : 0)
        .rowLine(!first)
    }
}

/// An agent session, on the page of what is not with the owner: its name;
/// how it stands, with the button that opens it at its host at that line's
/// end; where it runs; and the tasks it works on. It has no page here: its
/// place is its host's.
struct SessionLineView: View {
    @Environment(\.sizes) private var sizes
    var row: SessionRow
    var first = true

    var body: some View {
        VStack(alignment: .leading, spacing: sizes.row.stepGap) {
            HStack(alignment: .firstTextBaseline, spacing: sizes.list.gap) {
                FirstLineMark(width: sizes.leadBox) { GlyphView(glyph: .session) }
                Text(row.title).font(sizes.text.rowTitle).foregroundStyle(.ink)
                    .multilineTextAlignment(.leading)
                    .lineLimit(2)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .accessibilityElement(children: .combine)
            VStack(alignment: .leading, spacing: 4) {
                LineWithButton(line: row.line, note: row.place) {
                    if let step = row.step { FirstLineControl(font: sizes.text.second) { StepButton(step: step) {} } }
                }
                if !row.tasks.isEmpty { HeldTasksView(label: row.tasksLabel, tasks: row.tasks) }
            }
            .padding(.leading, sizes.leadBox + sizes.list.gap)
        }
        .padding(.vertical, sizes.gap)
        .padding(.leading, sizes.list.stripeRoom)
        .frame(maxWidth: .infinity, minHeight: sizes.target, alignment: .topLeading)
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
