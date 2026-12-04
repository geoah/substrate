import SubstrateUI
import SwiftUI
import TodayCore

// The island's three tabs (proposal 112), each made of IslandKit + RecordKit
// parts: a head, the projects panel where the tab is about projects, then
// folding sections of typed record rows on cards with uniform action bars.

/// The tab the island has chosen, drawn in one column.
struct IslandTabsView: View {
    @Environment(\.sizes) private var sizes
    var app: TodayPresentation
    var tab: IslandTab
    @Binding var scope: IslandScope
    @Binding var picked: Set<String>

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: sizes.gap * 1.5) {
                switch tab {
                case .timeline: IslandTimelineTab(pane: app.pane, runs: app.runs)
                case .tasks, .updates:
                    if case let .openTasks(tasks) = app.page(.openTasks), case let .updates(updates) = app.page(.updates) {
                        let feed = IslandUpdateFeed(page: updates, runs: app.runs)
                        let projects = IslandProject.options(tasks: tasks, updates: updates, tab: tab, feed: feed)
                        if tab == .tasks {
                            IslandTasksTab(page: tasks, runs: app.runs, projects: projects, scope: $scope, picked: $picked)
                        } else {
                            IslandUpdatesTab(page: updates, feed: feed, projects: projects, scope: $scope, picked: $picked)
                        }
                    }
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

// MARK: - Timeline

/// The day in time order: what is done folded at the top, then the meetings
/// and routines ahead, and Close the day. No task: tasks are the Tasks tab's.
struct IslandTimelineTab: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(PaneViewState.self) private var state
    var pane_: PanePresentation
    var runs: [AgentRunPresentation] = []

    init(pane: PanePresentation, runs: [AgentRunPresentation] = []) {
        pane_ = pane
        self.runs = runs
    }

    var body: some View {
        let items = (pane_.above + pane_.today.items)
        IslandHeader(title: "Today", line: pane_.bar.date)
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
        if let subtype = m.card.subtype, subtype != .team { parts.append(subtype.label) }
        if !m.people.isEmpty { parts.append(m.people.count == 1 ? "1 person" : "\(m.people.count) people") }
        if let until = m.until, !done { parts.append(until) }
        let matchingRuns = runs.filter { $0.subject == .meeting(m.id) }
        return IslandRow(
            title: m.title, line: parts.joined(separator: " · "), tap: .expand, open: IslandNav.shared.isOpen(id), dim: done,
            action: { IslandNav.shared.flip(id) }
        ) {
            GlyphView(glyph: .meeting)
        } accessory: {
            if let join = m.card.join, !done, m.live || m.leads { IslandAction(button: join).padding(.leading, 8) }
        } opened: {
            VStack(alignment: .leading, spacing: 10) {
                // Context strip: detected meeting subtype + full attendee names.
                if m.card.subtype != nil || !m.card.attendeeNames.isEmpty {
                    WrapLayout(spacing: 6) {
                        if let subtype = m.card.subtype {
                            PillView(Pill(subtype == .interview || subtype == .external ? .caution : .neutral, subtype.label), symbol: subtype.symbol)
                        }
                        ForEach(Array(zip(m.people, m.card.attendeeNames).prefix(6).enumerated()), id: \.offset) { _, pair in
                            HStack(spacing: 5) {
                                BadgeView(badge: pair.0)
                                Text(pair.1).font(sizes.font(.caption, weight: .medium)).foregroundStyle(.ink).lineLimit(1)
                            }
                            .padding(.trailing, 8)
                            .background(.inkQuiet.opacity(0.10), in: Capsule())
                        }
                    }
                }
                MeetingCardView(card: m.card, scope: m.id, runs: matchingRuns)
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
                // PaneButton wires FinishingControl so top-level checkboxes get the countdown & undo animation.
                PaneButton(tick)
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
/// section a project, its tasks as expandable record rows with animated
/// top-level checkboxes, contextual actions, and full-page drill-in.
struct IslandTasksTab: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    var page: OpenTasksPage
    var runs: [AgentRunPresentation] = []
    var projects: [IslandProject]
    @Binding var scope: IslandScope
    @Binding var picked: Set<String>

    var body: some View {
        let groups = page.everything.filter { group in
            if !picked.isEmpty { return picked.contains(IslandProject.key(group.id)) }
            return scope == .all || group.stripe.flag != nil
        }
        let total = groups.reduce(0) { $0 + $1.rows.count }
        IslandHeader(title: "Tasks", line: "\(total) open" + (scope == .important && picked.isEmpty ? " on important projects" : ""))
            #if DEBUG
        .task(id: groups.count) {
            // Debug: SUBSTRATE_TODAY_PEEK=task opens the first task's page.
            guard !IslandNav.peeked, TodayDebug.value("SUBSTRATE_TODAY_PEEK") == "task", let row = groups.dropFirst().first?.rows.first
            else { return }
            IslandNav.peeked = true
            try? await Task.sleep(for: .seconds(4))
            pane.open(row.opens)
        }
            #endif
        IslandProjectsPanel(projects: projects, scope: $scope, picked: $picked)
        ForEach(groups) { group in
            IslandSection(id: "tasks:" + group.id, tile: group.tile, title: IslandProject.short(group.name), count: "\(group.rows.count)") {
                IslandList(items: group.rows) { row in
                    taskRow(row)
                }
            }
        }
        if groups.isEmpty {
            Text(page.empty ?? "No open task here.").font(sizes.text.body).foregroundStyle(.inkSecond).padding(.horizontal, 12)
        }
    }

    private func taskRow(_ row: OpenTasksPage.Row) -> some View {
        let id = "island:task:" + row.id
        let matchingRuns = runs.filter { $0.subject == .task(row.id) }
        var metaParts: [String] = []
        if let kind = row.originKind { metaParts.append(kind.label) }
        if let line = row.line ?? row.context, !line.isEmpty { metaParts.append(line) }
        return IslandRow(
            title: row.title, line: metaParts.isEmpty ? nil : metaParts.joined(separator: " · "), tap: .expand,
            open: IslandNav.shared.isOpen(id), action: { IslandNav.shared.flip(id) }
        ) {
            if let kind = row.originKind {
                Image(systemName: kind.symbol).font(sizes.font(.callout, weight: .medium)).foregroundStyle(.inkSecond)
            } else {
                GlyphView(glyph: row.suggested ? .moss : .task)
            }
        } accessory: {
            // PaneButton wires FinishingControl so top-level task checkboxes animate with countdown & undo.
            PaneButton(row.tick)
        } opened: {
            VStack(alignment: .leading, spacing: 10) {
                if row.originKind != nil || row.pill != nil || row.suggested {
                    WrapLayout(spacing: 6) {
                        if let kind = row.originKind { PillView(Pill(kind.tone, kind.label), symbol: kind.symbol) }
                        if row.suggested { PillView(.suggested) }
                        if let pill = row.pill { PillView(pill) }
                    }
                }
                if let details = row.details, !details.isEmpty {
                    DetailsText(details).lineLimit(6)
                }
                if !row.related.isEmpty {
                    RelatedRecordsView(records: row.related)
                }
                if let closure = row.closure { TaskClosureView(proposal: closure) }
                InlineAgentRunsView(runs: matchingRuns)
                RecordActionBar(actions: row.actions, links: row.links, openPage: row.opens)
            }
            .padding(.leading, sizes.leadBox + sizes.gap)
        }
    }
}

// MARK: - Updates

/// A source appears once per project. Its running or most recent investigation
/// brings it to the top, including when there is no digest for that project.
struct IslandUpdateFeed {
    struct Entry: Identifiable {
        var id: String
        var item: UpdateItem
        var runs: [AgentRunPresentation] = []
        var origin: AgentRunOrigin? { runs.first?.origin }
    }

    struct Group: Identifiable {
        var id: String
        var name: String
        var tile: Tile?
        var important: Bool
        var gotIt: ButtonPresentation?
        var entries: [Entry] = []
    }

    var groups: [Group]

    init(page: UpdatesPage, runs: [AgentRunPresentation]) {
        let rows = page.groups.flatMap(\.rows)
        var order = rows.map(\.id)
        var groups = Dictionary(
            uniqueKeysWithValues: rows.map { row in
                (
                    row.id,
                    Group(
                        id: row.id, name: row.name, tile: row.tile, important: row.stripe.flag != nil, gotIt: row.gotIt,
                        entries: (row.items + row.earlier).map { Entry(id: $0.id, item: $0) })
                )
            })
        let locations = rows.reduce(into: [String: String]()) { map, row in
            for item in row.items + row.earlier { map[item.id] = row.id }
        }
        let sorted = runs.sorted {
            if $0.isRunning != $1.isRunning { return $0.isRunning }
            return $0.at == $1.at ? $0.id < $1.id : $0.at > $1.at
        }
        var ranks: [String: Int] = [:]
        for (rank, run) in sorted.enumerated() {
            let origin = run.origin
            if case let .update(id) = run.subject, let project = locations[id],
                let index = groups[project]?.entries.firstIndex(where: { $0.id == id }),
                let item = groups[project]?.entries[index].item,
                origin == nil || (origin?.path == item.recordPath && (item.recordPath != nil || origin?.title == item.text))
            {
                groups[project]?.entries[index].runs.append(run)
                if ranks[id] == nil { ranks[id] = rank }
                continue
            }
            let project = origin?.projectID ?? TodayKinds.unfiled
            if groups[project] == nil {
                order.append(project)
                groups[project] = Group(id: project, name: origin?.projectName ?? "On no project", important: origin?.important ?? false)
            }
            // The conversation scope includes the record type; a task and an
            // occurrence can have the same record ID.
            let suffix = ":run:" + run.id
            let subject = run.scope.hasSuffix(suffix) ? String(run.scope.dropLast(suffix.count)) : run.scope
            var key = "agent:" + (subject.isEmpty ? run.id : subject)
            if case .update = run.subject, let origin { key += ":" + (origin.path ?? origin.title) }
            if let index = groups[project]?.entries.firstIndex(where: { $0.id == key }) {
                groups[project]?.entries[index].runs.append(run)
            } else {
                let item = UpdateItem(
                    id: key, time: run.at.formatted(date: .abbreviated, time: .shortened), text: origin?.title ?? run.title, source: origin?.source, read: true,
                    links: origin?.links ?? [], recordPath: origin?.path, recordKind: origin?.kind ?? .record)
                groups[project]?.entries.append(Entry(id: key, item: item, runs: [run]))
                ranks[key] = rank
            }
        }
        self.groups = order.compactMap { key in
            guard var group = groups[key] else { return nil }
            group.entries = group.entries.sorted { (ranks[$0.id] ?? Int.max) < (ranks[$1.id] ?? Int.max) }
            return group
        }
    }
}

/// What came in: typed records (Episodes, Summaries, Slack, Email, GitHub PRs,
/// Linear, Notion) grouped by project, expanding with contextual actions.
struct IslandUpdatesTab: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    var page: UpdatesPage
    var feed: IslandUpdateFeed
    var projects: [IslandProject]
    @Binding var scope: IslandScope
    @Binding var picked: Set<String>

    var body: some View {
        let shown = feed.groups.filter { row in
            if !picked.isEmpty { return picked.contains(IslandProject.key(row.id)) }
            return scope == .all || row.important
        }
        let running = shown.reduce(0) { total, group in
            total + group.entries.reduce(0) { $0 + $1.runs.filter(\.isRunning).count }
        }
        IslandHeader(
            title: "Updates",
            line: running == 0 ? (page.coverage ?? page.read) : (running == 1 ? "1 agent run in progress" : "\(running) agent runs in progress")
        ) {
            if picked.isEmpty, scope == .all, let gotIt = page.gotIt { IslandAction(button: gotIt) }
        }
        #if DEBUG
        .task(id: shown.count) {
            // Debug: SUBSTRATE_TODAY_PEEK=update opens the first update shown.
            guard !IslandNav.peeked, let peek = TodayDebug.value("SUBSTRATE_TODAY_PEEK"), peek == "update", let row = shown.first,
                let item = row.entries.first
            else { return }
            IslandNav.peeked = true
            IslandNav.shared.flip("island:update:" + item.id)
        }
        #endif
        IslandProjectsPanel(projects: projects, scope: $scope, picked: $picked)
        let visible = Set(shown.map(\.id))
        if feed.groups.contains(where: { !visible.contains($0.id) && $0.entries.contains(where: { !$0.runs.isEmpty }) }) {
            Button("Show activity in all projects") {
                scope = .all
                picked.removeAll()
            }
            .buttonStyle(.today(.small))
        }
        ForEach(shown) { row in
            let items = row.entries
            IslandSection(id: "updates:" + row.id, tile: row.tile, title: IslandProject.short(row.name), count: "\(items.count)") {
                if let gotIt = row.gotIt { IslandAction(button: gotIt) }
            } content: {
                IslandList(items: items) { entry in
                    updateRow(entry)
                }
            }
        }
        if shown.isEmpty {
            Text(page.empty ?? "Nothing here.").font(sizes.text.body).foregroundStyle(.inkSecond).padding(.horizontal, 12)
        }
        if picked.isEmpty, scope == .all, let quiet = page.quiet { Text(quiet).font(sizes.text.footnote).foregroundStyle(.inkSecond).padding(.horizontal, 12) }
    }

    private func updateRow(_ entry: IslandUpdateFeed.Entry) -> some View {
        let item = entry.item
        let id = "island:update:" + entry.id
        let run = entry.runs.first
        let meta = [item.recordKind.label, item.day, item.time, item.source].compactMap(\.self).filter { !$0.isEmpty }.joined(separator: " · ")
        return IslandRow(
            title: item.text, line: meta, activity: run.map { "\($0.agentName) · \($0.actionTitle) · \($0.statusLabel)" },
            preview: run?.text, lines: 3, tap: .expand, open: IslandNav.shared.isOpen(id),
            action: { IslandNav.shared.flip(id) }
        ) {
            ZStack(alignment: .topTrailing) {
                Image(systemName: item.recordKind.symbol)
                    .font(sizes.font(.callout, weight: .medium))
                    .foregroundStyle(item.read ? .inkQuiet : .ink)
                if !item.read {
                    Circle().fill(TodayLook.ink.color).frame(width: 6, height: 6).offset(x: 4, y: -3)
                }
            }
        } opened: {
            VStack(alignment: .leading, spacing: 10) {
                WrapLayout(spacing: 6) {
                    PillView(Pill(item.recordKind.tone, item.recordKind.label), symbol: item.recordKind.symbol)
                    if let pill = item.pill { PillView(pill) }
                }
                if let marked = item.marked { MarkedBlockView(block: marked) }
                if let detail = entry.origin?.detail, !detail.isEmpty, detail != item.source {
                    RecordMarkdownText(detail).font(sizes.text.body)
                }
                if let closure = entry.runs.first?.closure { TaskClosureView(proposal: closure) }
                InlineAgentRunsView(runs: entry.runs)
                RecordActionBar(actions: item.actions, links: item.links, openPage: entry.origin?.opens)
            }
            .padding(.leading, sizes.leadBox + sizes.gap)
        }
    }
}

// MARK: - Record pages

/// A task's page beside the tabs: the island's head, then what the task
/// card says on one card. A suggested task keeps its own page's parts.
struct IslandTaskPage: View {
    var page: TaskPage
    var back: (() -> Void)?

    var body: some View {
        IslandDetailHeader(back: back, place: page.eyebrow, symbol: page.card.originKind?.symbol, glyph: page.glyph, title: page.title, line: page.line) {
            if let tick = page.tick { PaneButton(tick, small: true) }
        }
        if let within = page.within { WithinLink(button: within) }
        if page.suggestion != nil {
            TaskPageView(page: page, head: false)
        } else {
            TaskCardView(card: page.card, scope: "page:" + page.id)
                .padding(14)
                .islandCard()
        }
    }
}

/// A meeting's page beside the tabs: the same head, its when and where
/// as the quiet line, then the meeting's card.
struct IslandMeetingPage: View {
    var page: MeetingPage
    var back: (() -> Void)?

    var body: some View {
        IslandDetailHeader(back: back, place: page.eyebrow, glyph: .meeting, title: page.title, line: page.card.meta) { EmptyView() }
        MeetingCardView(card: page.card, scope: "page:" + page.id)
            .padding(14)
            .islandCard()
    }
}
