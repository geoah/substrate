import SubstrateUI
import SwiftUI
import TodayCore

struct IslandNowTab: View {
    @Environment(\.pane) private var pane
    @Environment(PaneViewState.self) private var state: PaneViewState?
    @Environment(\.sizes) private var sizes
    @Environment(\.islandOpenSettings) private var openSettings
    @Environment(\.islandColumns) private var islandColumns
    @Environment(IslandNav.self) private var envNav: IslandNav?

    var app: TodayPresentation

    private var nav: IslandNav { envNav ?? IslandNav.shared }
    private var now: IslandNowPresentation { app.island.now }
    private var usesInspector: Bool { islandColumns >= 2 }

    var body: some View {
        IslandHeader(title: "Now", line: app.pane.bar.date) {
            if let openSettings {
                IconButton(.settings, label: "Settings", small: true, action: openSettings)
            }
        }
        needsYou
        schedule
    }

    @ViewBuilder private var needsYou: some View {
        let approvals = now.approvals.prefix(3)
        let approvalCount = app.island.moss.approvals.count
        let next = now.topNext.prefix(3).filter { item in
            guard case let .session(session) = item.row.body else { return true }
            return !now.sessions.contains { $0.id == session.id }
        }
        let count = now.approvals.count + now.sessions.count + now.urgentTasks.count + next.count
        if count > 0 {
            IslandSection(id: "now:needs-you", title: "Needs you", count: "\(count)") {
                ForEach(approvals) { IslandApprovalCard(approval: $0, compact: true) }
                if approvalCount > 3 {
                    Button("View all \(approvalCount) in Moss") { nav.tab = .moss }
                        .buttonStyle(.today(.small))
                }
                ForEach(now.sessions) { IslandSessionCard(session: $0, needsAttention: true) }
                if !now.urgentTasks.isEmpty {
                    IslandList(items: now.urgentTasks) { urgentTask($0) }
                }
                if !next.isEmpty {
                    IslandList(items: next) { item in
                        dayRow(item.row, route: nextTaskRoute(item.row), key: "next")
                    }
                }
            }
        }
    }

    @ViewBuilder private var schedule: some View {
        let earlier = earlierEntries
        if !earlier.isEmpty {
            IslandSection(id: "now:earlier", title: "Earlier today", count: "\(earlier.count)", startsFolded: true) {
                IslandList(items: earlier) { entry in
                    switch entry {
                    case let .meeting(meeting): meetingRow(meeting, done: true)
                    case let .row(row): dayRow(row, key: "earlier", done: true)
                    case .line: EmptyView()
                    }
                }
            }
        }
        let timeline = now.timeline.filter(Self.showsInSchedule)
        let count = timeline.count(where: Self.isScheduledRow)
        IslandSection(id: "now:schedule", title: "Schedule", count: count == 0 ? nil : "\(count)") {
            if timeline.isEmpty {
                Text("Nothing else today.")
                    .font(sizes.text.body).foregroundStyle(.inkSecond).padding(12).islandCard()
            } else {
                IslandList(items: timeline) { item in
                    switch item {
                    case let .meeting(meeting): meetingRow(meeting, done: meeting.ended)
                    case let .row(row): dayRow(row, key: "schedule", done: row.state == .done)
                    case let .now(line): NowLineView(now: line).padding(.vertical, 6)
                    case let .unfinished(card): UnfinishedCardView(card: card).padding(8)
                    case let .note(note): NoteLineView(note: note).padding(12)
                    default: EmptyView()
                    }
                }
            }
        }
    }

    private var earlierEntries: [EarlierPresentation.Entry] {
        (app.pane.above + app.pane.today.items).flatMap { item -> [EarlierPresentation.Entry] in
            guard case let .earlier(earlier) = item else { return [] }
            return earlier.entries.filter { entry in
                switch entry {
                case .meeting: true
                case let .row(row):
                    if case .routine = row.body { true } else { false }
                case .line: false
                }
            }
        }
    }

    private static func showsInSchedule(_ item: PaneItem) -> Bool {
        switch item {
        case .now, .note, .unfinished: true
        default: isScheduledRow(item)
        }
    }

    private static func isScheduledRow(_ item: PaneItem) -> Bool {
        switch item {
        case .meeting: true
        case let .row(row):
            switch row.body {
            case .routine, .wrap, .session: true
            default: false
            }
        default: false
        }
    }

    private func urgentTask(_ row: OpenTasksPage.Row) -> some View {
        let id = "island:urgent:" + row.id
        return IslandRow(
            title: row.title, line: [row.line, row.context].compactMap(\.self).joined(separator: ", "),
            tap: usesInspector ? .page : .expand, open: !usesInspector && nav.isOpen(id),
            action: { open(row.opens, inline: id) },
            lead: {
                GlyphView(glyph: .urgent)
            },
            accessory: {
                PaneButton(row.tick)
            },
            opened: {
                VStack(alignment: .leading, spacing: 8) {
                    if let pill = row.pill { PillView(pill) }
                    if let details = row.details, !details.isEmpty { DetailsText(details) }
                    RelatedRecordsView(records: row.related)
                    if let closure = row.closure { TaskClosureView(proposal: closure) }
                    InlineAgentRunsView(runs: app.runs.filter { $0.subject == .task(row.id) })
                    RecordActionBar(actions: row.actions, links: row.links, openPage: row.opens)
                }
                .padding(.leading, sizes.leadBox + sizes.gap)
            })
    }

    private func nextTaskRoute(_ row: Row) -> TodayRoute? {
        if case let .heard(item) = row.body { return .task(item.id) }
        if case .task = row.body {
            return .task(row.id.hasPrefix("task:") ? String(row.id.dropFirst("task:".count)) : row.id)
        }
        return nil
    }

    private func dayRow(_ row: Row, route: TodayRoute? = nil, key: String, done: Bool = false) -> some View {
        let id = "island:\(key):" + row.id
        let hasPage = usesInspector && route != nil
        let openInline = !hasPage && row.trailing != .waits && nav.isOpen(id)
        let line = [row.time, row.project?.name ?? row.place ?? row.context, openInline && row.lineInCard ? nil : row.line]
            .compactMap(\.self).joined(separator: ", ")
        let settled = state?.phase(row.id) == .settled
        return IslandRow(
            title: row.title, line: line, tap: row.trailing == .waits ? .none : (hasPage ? .page : .expand),
            open: openInline, dim: done || settled, action: { open(route, inline: id) },
            lead: {
                GlyphView(glyph: done ? .done : row.glyph)
            },
            accessory: {
                if case let .tick(tick) = row.trailing { PaneButton(tick) }
            },
            opened: {
                RowBodyView(row: row).padding(.leading, sizes.leadBox + sizes.gap)
            })
    }

    private func meetingRow(_ meeting: MeetingRow, done: Bool) -> some View {
        let id = "island:meeting:" + meeting.id
        let route = TodayRoute.meeting(meeting.id)
        let overlaps = meeting.hasOverlap
        let timing = "\(meeting.start)–\(meeting.end)"
        let line = [timing, meeting.overlapNote ?? (overlaps ? "Overlap" : nil), meeting.line ?? meeting.card.purpose, meeting.attendance]
            .compactMap(\.self).joined(separator: " · ")
        return IslandRow(
            title: meeting.title, line: line,
            tap: usesInspector ? .page : .expand, open: !usesInspector && nav.isOpen(id), dim: done || meeting.off,
            action: { open(route, inline: id) },
            lead: {
                GlyphView(glyph: .meeting)
            },
            accessory: {
                VStack(alignment: .trailing, spacing: 4) {
                    if overlaps {
                        Button {
                            open(route, inline: id)
                        } label: {
                            PillView(Pill(.caution, "Overlap"), symbol: "rectangle.on.rectangle")
                                .padding(.leading, 4)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .accessibilityHidden(true)
                    }
                    if let join = meeting.card.join, !done, meeting.live || meeting.leads {
                        PaneButton(join, small: true)
                    }
                }
            },
            opened: {
                VStack(alignment: .leading, spacing: 8) {
                    meetingContext(meeting.card)
                    MeetingCardView(
                        card: meeting.card, scope: meeting.id, runs: app.runs.filter { $0.subject == .meeting(meeting.id) },
                        overlapsWith: meeting.overlapsWith)
                }
                .padding(.leading, sizes.leadBox + sizes.gap)
            }
        )
        .meetingOverlapHighlight(overlaps)
    }

    @ViewBuilder private func meetingContext(_ card: MeetingCard) -> some View {
        if card.subtype != nil || !card.attendeeNames.isEmpty {
            WrapLayout(spacing: sizes.betweenChips) {
                if let subtype = card.subtype {
                    PillView(Pill(subtype == .interview || subtype == .external ? .caution : .neutral, subtype.label), symbol: subtype.symbol)
                }
                ForEach(Array(card.attendeeNames.enumerated()), id: \.offset) { _, name in
                    Text(name)
                        .font(sizes.font(.caption, weight: .medium))
                        .foregroundStyle(.inkSecond)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 4)
                        .background(Color.inkQuiet.opacity(0.10), in: Capsule())
                }
            }
        }
    }

    private func open(_ route: TodayRoute?, inline id: String) {
        if usesInspector, let route {
            pane.open(route)
        } else {
            nav.flip(id)
        }
    }
}
