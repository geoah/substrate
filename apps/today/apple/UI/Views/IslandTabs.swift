import SwiftUI
import TodayCore

// The island's three tabs (proposal 112), each made of IslandKit's parts
// alone: a head, the projects panel where the tab is about projects, then
// folding sections of rows on cards.

/// The tab the island has chosen, drawn in one column.
struct IslandTabsView: View {
    @Environment(\.sizes) private var sizes
    var app: TodayPresentation
    var tab: IslandTab

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: sizes.gap * 1.5) {
                switch tab {
                case .timeline: IslandTimelineTab(pane: app.pane)
                case .tasks:
                    if case let .openTasks(page) = app.page(.openTasks) { IslandTasksTab(page: page) }
                case .updates:
                    if case let .updates(page) = app.page(.updates) { IslandUpdatesTab(page: page) }
                }
            }
            .padding(.horizontal, sizes.side)
            .padding(.top, sizes.columnTop)
            .frame(maxWidth: 760)
            .frame(maxWidth: .infinity)
        }
        .contentMargins(.bottom, Island.room, for: .scrollContent)
        .safeAreaInset(edge: .top, spacing: 0) { WindowControlsRoom() }
        .edgeFade(.top)
    }
}

/// A head's quiet line and title for every tab: the tab's name, one line.
struct IslandTabHead<Trailing: View>: View {
    @Environment(\.sizes) private var sizes
    var title: String
    var line: String?
    @ViewBuilder var trailing: () -> Trailing

    var body: some View {
        HStack(alignment: .center, spacing: 8) {
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(sizes.text.pageTitle).foregroundStyle(.ink).accessibilityAddTraits(.isHeader)
                if let line { Text(line).font(sizes.text.body).foregroundStyle(.inkSecond).lineLimit(1) }
            }
            Spacer(minLength: 6)
            trailing()
        }
        .padding(.horizontal, 12)
    }
}

extension IslandTabHead where Trailing == EmptyView {
    init(title: String, line: String?) { self.init(title: title, line: line) { EmptyView() } }
}

// MARK: - Timeline

/// The day in time order: what is done folded at the top, a line that says
/// now, then the meetings and routines ahead, and Close the day. No task:
/// tasks are the Tasks tab's.
struct IslandTimelineTab: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(PaneViewState.self) private var state
    var pane_: PanePresentation

    init(pane: PanePresentation) { pane_ = pane }

    var body: some View {
        let items = (pane_.above + pane_.today.items)
        IslandTabHead(title: "Today", line: pane_.bar.date)
        if let earlier = items.compactMap(\.earlier).first {
            let done = earlier.entries.filter(Self.keeps)
            if !done.isEmpty {
                IslandSection(id: "timeline:earlier", title: "Earlier today", count: "\(done.count)", startsFolded: true) {
                    IslandList(items: done) { entry in earlierRow(entry) }
                }
            }
        }
        let ahead = items.filter(Self.ahead)
        IslandSection(id: "timeline:ahead", title: "Coming up", count: ahead.isEmpty ? nil : "\(ahead.count)") {
            if ahead.isEmpty {
                Text("Nothing else today.").font(sizes.text.body).foregroundStyle(.inkSecond).padding(12).islandCard()
            } else {
                IslandList(items: ahead) { item in aheadRow(item) }
            }
        }
    }

    /// What the timeline draws ahead: meetings, routines, the wrap.
    static func ahead(_ item: PaneItem) -> Bool {
        switch item {
        case let .meeting(meeting): !meeting.off && !meeting.ended
        case let .row(row):
            switch row.body {
            case .routine, .wrap, .session: true
            default: false
            }
        default: false
        }
    }

    /// What the folded "Earlier today" keeps: no task.
    static func keeps(_ entry: EarlierPresentation.Entry) -> Bool {
        switch entry {
        case let .row(row):
            switch row.body {
            case .task, .heard, .urgent, .yesterday, .plan: false
            default: true
            }
        case .meeting, .line: true
        }
    }

    @ViewBuilder private func aheadRow(_ item: PaneItem) -> some View {
        switch item {
        case let .meeting(meeting): meetingRow(meeting)
        case let .row(row): dayRow(row)
        default: EmptyView()
        }
    }

    @ViewBuilder private func earlierRow(_ entry: EarlierPresentation.Entry) -> some View {
        switch entry {
        case let .row(row): dayRow(row, done: true)
        case let .meeting(meeting): meetingRow(meeting, done: true)
        case let .line(line):
            IslandRow(title: line.text, line: line.time, tap: .none) {
                GlyphView(glyph: .done)
            } accessory: {
                EmptyView()
            }
        }
    }

    private func meetingRow(_ m: MeetingRow, done: Bool = false) -> some View {
        let id = "island:meeting:" + m.id
        var parts = ["\(m.start)–\(m.end)"]
        if !m.people.isEmpty { parts.append(m.people.count == 1 ? "1 person" : "\(m.people.count) people") }
        if let until = m.until, !done { parts.append(until) }
        return IslandRow(
            title: m.title, line: parts.joined(separator: ", "), tap: .expand, open: IslandNav.shared.isOpen(id), dim: done,
            action: { IslandNav.shared.flip(id) }
        ) {
            GlyphView(glyph: .meeting)
        } accessory: {
            if let join = m.card.join, !done, m.live || m.leads { IslandAction(button: join).padding(.leading, 8) }
        } opened: {
            VStack(alignment: .leading, spacing: 10) {
                if !m.people.isEmpty {
                    HStack(spacing: 4) { ForEach(Array(m.people.prefix(8).enumerated()), id: \.offset) { BadgeView(badge: $0.element) } }
                }
                MeetingCardView(card: m.card, scope: m.id)
            }
            .padding(.leading, sizes.leadBox + sizes.gap)
        }
    }

    private func dayRow(_ row: Row, done: Bool = false) -> some View {
        let id = "island:row:" + row.id
        let line = [row.context, row.line].compactMap(\.self).joined(separator: ", ")
        return IslandRow(
            title: row.title, line: line, tap: done ? .none : .expand, open: IslandNav.shared.isOpen(id), dim: done,
            action: { IslandNav.shared.flip(id) }
        ) {
            GlyphView(glyph: done ? .done : row.glyph)
        } accessory: {
            if !done, case let .tick(tick) = row.trailing {
                TickButton(label: tick.title, done: false) { pane.perform(tick) }
            }
        } opened: {
            RowBodyView(row: row).padding(.leading, sizes.leadBox + sizes.gap)
        }
    }
}

extension PaneItem {
    var earlier: EarlierPresentation? {
        if case let .earlier(e) = self { e } else { nil }
    }
}

// MARK: - Tasks

/// Every open task: the projects panel as the filter, then one folding
/// section a project, its tasks as rows that open their page.
struct IslandTasksTab: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    var page: OpenTasksPage
    @AppStorage("island.tasks.scope") private var scope: IslandScope = .important
    @State private var picked: String?

    var body: some View {
        let projects = page.everything.map { group in
            IslandProject(
                id: group.id, name: IslandProject.short(group.name), tile: group.tile, important: group.stripe.flag != nil,
                count: group.rows.count, counted: group.rows.count == 1 ? "1 task" : "\(group.rows.count) tasks")
        }
        let groups = page.everything.filter { group in
            if let picked { return group.id == picked }
            return scope == .all || group.stripe.flag != nil
        }
        let total = groups.reduce(0) { $0 + $1.rows.count }
        IslandTabHead(title: "Tasks", line: "\(total) open" + (scope == .important && picked == nil ? " on important projects" : ""))
        IslandProjectsPanel(projects: projects, scope: $scope, picked: $picked)
        ForEach(groups) { group in
            IslandSection(id: "tasks:" + group.id, tile: group.tile, title: IslandProject.short(group.name), count: "\(group.rows.count)") {
                IslandList(items: group.rows) { row in
                    IslandRow(title: row.title, line: row.line ?? row.context, tap: .page, action: { pane.open(row.opens) }) {
                        GlyphView(glyph: row.suggested ? .moss : .task)
                    } accessory: {
                        TickButton(label: row.tick.title, done: false) { pane.perform(row.tick) }
                    }
                }
            }
        }
        if groups.isEmpty {
            Text(page.empty ?? "No open task here.").font(sizes.text.body).foregroundStyle(.inkSecond).padding(.horizontal, 12)
        }
    }
}

// MARK: - Updates

/// What came in: the projects panel as the filter, then one folding
/// section a project, its items as rows that open their source.
struct IslandUpdatesTab: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    var page: UpdatesPage
    @AppStorage("island.updates.scope") private var scope: IslandScope = .important
    @State private var picked: String?

    var body: some View {
        let rows = page.groups.flatMap(\.rows)
        let projects = rows.map { row in
            let fresh = row.items.filter { !$0.read }.count
            return IslandProject(
                id: row.id, name: IslandProject.short(row.name), tile: row.tile, important: row.stripe.flag != nil,
                count: fresh, counted: fresh == 0 ? "Nothing new" : "\(fresh) new")
        }
        let shown = rows.filter { row in
            if let picked { return row.id == picked }
            return scope == .all || row.stripe.flag != nil
        }
        IslandTabHead(title: "Updates", line: page.coverage ?? page.read) {
            if let gotIt = page.gotIt { IslandAction(button: gotIt) }
        }
        IslandProjectsPanel(projects: projects, scope: $scope, picked: $picked)
        ForEach(shown) { row in
            let items = row.items + row.earlier
            IslandSection(id: "updates:" + row.id, tile: row.tile, title: IslandProject.short(row.name), count: "\(items.count)") {
                if let gotIt = row.gotIt { IslandAction(button: gotIt) }
            } content: {
                IslandList(items: items) { item in
                    let link = item.links.first
                    IslandRow(
                        title: item.text, line: [item.day, item.time, item.source].compactMap(\.self).joined(separator: ", "), lines: 3,
                        tap: link == nil ? .none : .link, action: { if let link { pane.openURL(link.url) } }
                    ) {
                        IslandNewDot(fresh: !item.read)
                    } accessory: {
                        EmptyView()
                    }
                }
            }
        }
        if shown.isEmpty {
            Text(page.empty ?? "Nothing here.").font(sizes.text.body).foregroundStyle(.inkSecond).padding(.horizontal, 12)
        }
        if let quiet = page.quiet { Text(quiet).font(sizes.text.footnote).foregroundStyle(.inkSecond).padding(.horizontal, 12) }
    }
}
