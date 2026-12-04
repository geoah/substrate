import SubstrateUI
import SwiftUI
import TodayCore

// The island's tabs (proposal 112), each made of IslandKit + RecordKit
// parts: a head, one compact project menu where the tab is about projects,
// then folding sections of typed record rows on cards.

/// The tab the island has chosen, drawn in one column.
struct IslandTabsView: View {
    @Environment(\.sizes) private var sizes
    var app: TodayPresentation
    var tab: IslandTab
    @Binding var scope: IslandScope

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: sizes.gap * 1.5) {
                switch tab {
                case .now: IslandNowTab(app: app)
                case .tasks:
                    if case let .openTasks(tasks) = app.page(.openTasks) {
                        IslandTasksTab(app: app, page: tasks, projects: app.island.taskProjects, scope: $scope)
                    }
                case .updates:
                    if case let .updates(updates) = app.page(.updates) {
                        IslandUpdatesTab(page: updates, feed: app.island.updates, projects: app.island.updateProjects, scope: $scope)
                    }
                case .moss: IslandMossTab(app: app)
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

/// Whether a project belongs to what the filter shows: the one picked, else
/// what the scope says.
private func islandProjectShown(_ id: String, options: [IslandProjectOption], picked: String?, scope: IslandScope) -> Bool {
    let key = IslandProjectOption.key(id)
    if let picked { return key == IslandProjectOption.key(picked) }
    let option = options.first { $0.id == key }
    switch scope {
    case .all: return true
    case .important: return option?.important ?? false
    case .noProject: return key == TodayKinds.unfiled
    case .closed: return option.map { !$0.active } ?? false
    }
}

/// A removable capsule that names an active filter.
private struct IslandFilterChip: View {
    @Environment(\.sizes) private var sizes
    var title: String
    var remove: () -> Void

    var body: some View {
        Button(action: remove) {
            HStack(spacing: 6) {
                Text(title).font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.ink).lineLimit(1)
                Image(systemName: "xmark").font(sizes.text.footnote.weight(.bold)).foregroundStyle(.inkSecond)
            }
            .padding(.horizontal, 10).padding(.vertical, 5).contentShape(Capsule())
        }
        .buttonStyle(.plain)
        .glassEffect(.regular.interactive(), in: Capsule())
        .accessibilityLabel(title)
        .accessibilityHint("Removes this filter")
    }
}

/// A compact icon control in a head.
private struct IslandIconButton: View {
    @Environment(\.sizes) private var sizes
    var symbol: String
    var label: String
    var on = false
    var action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol).font(sizes.font(.callout, weight: .medium)).foregroundStyle(on ? .ink : .inkSecond)
                .frame(width: 32, height: 32).contentShape(Circle())
        }
        .buttonStyle(.plain)
        .glassEffect(on ? .regular.tint(TodayLook.ink.color.opacity(0.22)).interactive() : .regular.interactive(), in: Circle())
        .accessibilityLabel(label)
    }
}

// MARK: - Tasks

/// Every open task: a head with add, search and a menu for grouping and
/// source, one filter row (mode and project), then the tasks grouped as
/// chosen, as expandable record rows.
struct IslandTasksTab: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.islandColumns) private var columns
    @Environment(IslandNav.self) private var envNav: IslandNav?
    private var nav: IslandNav { envNav ?? IslandNav.shared }
    var app: TodayPresentation
    var page: OpenTasksPage
    var projects: [IslandProjectOption]
    @Binding var scope: IslandScope

    @State private var adding = false
    @State private var newTaskTitle = ""
    @State private var searching = false
    @State private var searchText = ""
    @FocusState private var addFocused: Bool
    @FocusState private var searchFocused: Bool

    /// The tasks someone else has: waiting on someone, or in a session.
    private var waitingIDs: Set<String> {
        guard case let .notWithYou(away) = app.page(.notWithYou) else { return [] }
        return Set(away.waiting.map(\.id) + away.sessions.flatMap { $0.tasks.map(\.id) })
    }

    private var selected: Binding<String?> {
        Binding(get: { nav.selectedProject }, set: { nav.selectedProject = $0 })
    }

    var body: some View {
        let inProject = page.everything.filter {
            islandProjectShown($0.id, options: projects, picked: nav.selectedProject, scope: scope)
        }
        let waiting = waitingIDs
        let scoped = inProject.flatMap(\.rows)
        let openCount = scoped.filter { !$0.suggested }.count
        let suggestedCount = scoped.filter(\.suggested).count
        let waitingCount = scoped.filter { !$0.suggested && waiting.contains($0.id) }.count
        let groups = inProject.compactMap { group -> OpenTasksPage.Group? in
            var kept = group
            kept.rows = group.rows.filter { keeps($0, waiting: waiting) }
            return kept.rows.isEmpty ? nil : kept
        }
        let total = groups.reduce(0) { $0 + $1.rows.count }
        IslandHeader(title: "Tasks", line: subtitle(total)) {
            HStack(spacing: 6) {
                IslandIconButton(symbol: "plus", label: "Add a task", on: adding) {
                    withAnimation(.snappy) { adding.toggle() }
                    if adding { addFocused = true }
                }
                IslandIconButton(symbol: "magnifyingglass", label: "Search tasks", on: searching) {
                    withAnimation(.snappy) {
                        searching.toggle()
                        if !searching { searchText = "" }
                    }
                    if searching { searchFocused = true }
                }
                overflow
            }
        }
        if adding { addBar }
        if searching { searchBar }
        filterRow(open: openCount, suggested: suggestedCount, waiting: waitingCount)
        if nav.tasksGroupBy != .project || nav.tasksSourceFilter != nil {
            WrapLayout(spacing: 6) {
                if nav.tasksGroupBy != .project {
                    IslandFilterChip(title: "Grouped by \(nav.tasksGroupBy.title)") { nav.tasksGroupBy = .project }
                }
                if let kind = nav.tasksSourceFilter {
                    IslandFilterChip(title: "Source: \(kind.label)") { nav.tasksSourceFilter = nil }
                }
            }
            .padding(.horizontal, 12)
        }
        taskGroups(groups)
        if groups.isEmpty {
            Text(emptyLine).font(sizes.text.body).foregroundStyle(.inkSecond).padding(.horizontal, 12)
        }
    }

    private func subtitle(_ total: Int) -> String {
        var line = "\(total) \(nav.tasksMode == .suggested ? "suggested" : nav.tasksMode == .waiting ? "waiting" : "open")"
        if let id = nav.selectedProject, let name = projects.first(where: { $0.id == id })?.name {
            line += ", " + name
        } else {
            line += ", " + scope.label.lowercased()
        }
        return line
    }

    private var emptyLine: String {
        if !searchText.isEmpty { return page.search.none }
        switch nav.tasksMode {
        case .open: return page.empty ?? "No open task here."
        case .suggested: return "No suggested task waits for an answer here."
        case .waiting: return "Nobody is holding a task here."
        }
    }

    private func keeps(_ row: OpenTasksPage.Row, waiting: Set<String>) -> Bool {
        switch nav.tasksMode {
        case .open: if row.suggested { return false }
        case .suggested: if !row.suggested { return false }
        case .waiting: if row.suggested || !waiting.contains(row.id) { return false }
        }
        if let kind = nav.tasksSourceFilter, row.originKind != kind { return false }
        let typed = searchText.trimmingCharacters(in: .whitespacesAndNewlines)
        if !typed.isEmpty, !SearchField.matches(row.title, typed: typed) { return false }
        return true
    }

    // MARK: Head controls

    private var overflow: some View {
        let kinds = Set(page.everything.flatMap(\.rows).compactMap(\.originKind)).sorted { $0.label < $1.label }
        return Menu {
            Section("Group by") {
                ForEach([IslandTasksGrouping.project, .priority, .flat], id: \.self) { grouping in
                    Button {
                        nav.tasksGroupBy = grouping
                    } label: {
                        if nav.tasksGroupBy == grouping { Label(grouping.title, systemImage: "checkmark") } else { Text(grouping.title) }
                    }
                }
            }
            if !kinds.isEmpty {
                Section("Source") {
                    Button {
                        nav.tasksSourceFilter = nil
                    } label: {
                        if nav.tasksSourceFilter == nil { Label("All sources", systemImage: "checkmark") } else { Text("All sources") }
                    }
                    ForEach(kinds, id: \.self) { kind in
                        Button {
                            nav.tasksSourceFilter = kind
                        } label: {
                            if nav.tasksSourceFilter == kind { Label(kind.label, systemImage: "checkmark") } else { Text(kind.label) }
                        }
                    }
                }
            }
        } label: {
            Image(systemName: "ellipsis.circle").font(sizes.font(.callout, weight: .medium)).foregroundStyle(.inkSecond)
                .frame(width: 32, height: 32).contentShape(Circle())
        }
        .buttonStyle(.plain)
        .menuIndicator(.hidden)
        .glassEffect(.regular.interactive(), in: Circle())
        .accessibilityLabel("More")
    }

    private var addBar: some View {
        HStack(spacing: 8) {
            TextField("New task\u{2026}", text: $newTaskTitle)
                .textFieldStyle(.plain).font(sizes.text.body).focused($addFocused)
                .onSubmit(submitTask)
            Button("Add", action: submitTask).buttonStyle(.today(.small))
                .disabled(newTaskTitle.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
        }
        .padding(.horizontal, 12).padding(.vertical, 8)
        .islandCard()
    }

    private func submitTask() {
        let trimmed = newTaskTitle.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        let project = nav.selectedProject.flatMap { $0 == TodayKinds.unfiled || $0 == OpenTasksPage.noProject ? nil : $0 }
        pane.send(.addTaskInProject(title: trimmed, listID: project))
        newTaskTitle = ""
        addFocused = true
    }

    private var searchBar: some View {
        HStack(spacing: 8) {
            Image(systemName: "magnifyingglass").foregroundStyle(.inkQuiet).accessibilityHidden(true)
            TextField(page.search.placeholder, text: $searchText).textFieldStyle(.plain).font(sizes.text.body).focused($searchFocused)
            Button {
                withAnimation(.snappy) {
                    searchText = ""
                    searching = false
                }
            } label: {
                Image(systemName: "xmark.circle.fill").foregroundStyle(.inkQuiet)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Close search")
        }
        .padding(.horizontal, 12).padding(.vertical, 8)
        .islandCard()
    }

    // MARK: Filter row

    private func filterRow(open: Int, suggested: Int, waiting: Int) -> some View {
        let mode = Binding(get: { nav.tasksMode }, set: { nav.tasksMode = $0 })
        let picker = Picker("Show", selection: mode) {
            Text(IslandTasksMode.open.title).tag(IslandTasksMode.open)
            Text("\(IslandTasksMode.suggested.title) (\(suggested))").tag(IslandTasksMode.suggested)
            Text("\(IslandTasksMode.waiting.title) (\(waiting))").tag(IslandTasksMode.waiting)
        }
        .pickerStyle(.segmented)
        .labelsHidden()
        let menu = IslandProjectMenu(
            projects: projects, tab: .tasks, scope: $scope, selectedProject: selected, browseAll: { pane.open(.priorities) })
        return ViewThatFits(in: .horizontal) {
            HStack(spacing: 10) {
                picker.frame(maxWidth: 360)
                Spacer(minLength: 0)
                menu
            }
            VStack(alignment: .leading, spacing: 8) {
                picker
                menu
            }
        }
        .padding(.horizontal, 12)
    }

    // MARK: Groups

    @ViewBuilder private func taskGroups(_ groups: [OpenTasksPage.Group]) -> some View {
        switch nav.tasksGroupBy {
        case .project:
            ForEach(groups) { group in
                IslandSection(id: "tasks:" + group.id, tile: group.tile, title: IslandProjectOption.short(group.name), count: "\(group.rows.count)") {
                    IslandList(items: group.rows) { row in taskRow(row) }
                }
            }
        case .priority:
            let rows = groups.flatMap(\.rows)
            ForEach(priorityBuckets(rows), id: \.title) { bucket in
                IslandSection(id: "tasks:priority:" + bucket.title, title: bucket.title, count: "\(bucket.rows.count)") {
                    IslandList(items: bucket.rows) { row in taskRow(row) }
                }
            }
        case .flat:
            let rows = groups.flatMap(\.rows)
            if !rows.isEmpty { IslandList(items: rows) { row in taskRow(row) } }
        }
    }

    private func priorityBuckets(_ rows: [OpenTasksPage.Row]) -> [(title: String, rows: [OpenTasksPage.Row])] {
        let order: [(String, (OpenTasksPage.Row) -> Bool)] = [
            ("Urgent", { $0.pill != nil }),
            ("High", { $0.pill == nil && $0.stripe.flag == .high }),
            ("Medium", { $0.pill == nil && $0.stripe.flag == .medium }),
            ("Low", { $0.pill == nil && $0.stripe.flag == .low }),
            ("No priority", { $0.pill == nil && $0.stripe.flag == nil }),
        ]
        return order.compactMap { title, test in
            let kept = rows.filter(test)
            return kept.isEmpty ? nil : (title, kept)
        }
    }

    // MARK: Row

    private func taskRow(_ row: OpenTasksPage.Row) -> some View {
        let id = "island:task:" + row.id
        let wide = columns >= 2
        let selected = wide && nav.selectedRoute == row.opens
        let matchingRuns = app.runs.filter { $0.subject == .task(row.id) }
        var metaParts: [String] = []
        if let kind = row.originKind { metaParts.append(kind.label) }
        if let line = row.line ?? row.context, !line.isEmpty { metaParts.append(line) }
        return IslandRow(
            title: row.title, line: metaParts.isEmpty ? nil : metaParts.joined(separator: ", "), tap: wide ? .page : .expand,
            open: !wide && nav.isOpen(id),
            action: {
                if wide { pane.open(row.opens) } else { nav.flip(id) }
            }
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
            expanded(row, runs: matchingRuns).padding(.leading, sizes.leadBox + sizes.gap)
        }
        .background(selected ? AnyShapeStyle(.inkQuiet.opacity(0.14)) : AnyShapeStyle(.clear))
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    /// The task's full card in place: what its own page draws, once, with no second Moss box.
    @ViewBuilder private func expanded(_ row: OpenTasksPage.Row, runs: [AgentRunPresentation]) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            if row.originKind != nil || row.pill != nil || row.suggested {
                WrapLayout(spacing: 6) {
                    if let kind = row.originKind { PillView(Pill(kind.tone, kind.label), symbol: kind.symbol) }
                    if row.suggested { PillView(.suggested) }
                    if let pill = row.pill { PillView(pill) }
                }
            }
            if case let .task(taskPage) = app.page(.task(row.id)) {
                let card = taskCard(taskPage.card)
                TaskCardView(card: card, scope: "island:" + row.id, runs: runs, related: row.related)
                if card.actions.isEmpty, !row.actions.isEmpty || !row.links.isEmpty {
                    RecordActionBar(actions: row.actions, links: row.links, openPage: row.opens)
                }
            } else {
                if let details = row.details, !details.isEmpty { DetailsText(details).lineLimit(6) }
                if !row.related.isEmpty { RelatedRecordsView(records: row.related) }
                if let closure = row.closure { TaskClosureView(proposal: closure) }
                InlineAgentRunsView(runs: runs)
                RecordActionBar(actions: row.actions, links: row.links, openPage: row.opens)
            }
        }
    }

    /// The card without its Moss box where the row has actions of its own.
    private func taskCard(_ card: TaskCard) -> TaskCard {
        var card = card
        card.moss = nil
        return card
    }
}

// MARK: - Updates

/// What came in: typed records (Episodes, Summaries, Slack, Email, GitHub PRs,
/// Linear, Notion), newest first with each one's project on it, or grouped
/// by project, expanding with contextual actions.
struct IslandUpdatesTab: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(IslandNav.self) private var envNav: IslandNav?
    private var nav: IslandNav { envNav ?? IslandNav.shared }
    var page: UpdatesPage
    var feed: IslandUpdateFeed
    var projects: [IslandProjectOption]
    @Binding var scope: IslandScope

    private var selected: Binding<String?> {
        Binding(get: { nav.selectedProject }, set: { nav.selectedProject = $0 })
    }

    private func shown(_ entry: IslandUpdateEntry) -> Bool {
        islandProjectShown(entry.projectID, options: projects, picked: nav.selectedProject, scope: scope)
            && (!nav.updatesUnreadOnly || entry.isUnread)
    }

    var body: some View {
        let newItems = feed.newEntries.filter(shown)
        let earlierItems = feed.earlierEntries.filter(shown)
        let running = (newItems + earlierItems).reduce(0) { $0 + $1.runs.filter(\.isRunning).count }
        IslandHeader(
            title: "Updates",
            line: running == 0 ? (page.coverage ?? page.read) : (running == 1 ? "1 agent run in progress" : "\(running) agent runs in progress")
        ) {
            HStack(spacing: 6) {
                if let gotIt = page.gotIt {
                    Button("Mark all read") { pane.perform(gotIt) }.buttonStyle(.today(.small)).disabled(!gotIt.enabled)
                }
                overflow
            }
        }
        if let stale = page.stale { StaleNoteView(note: stale).padding(.horizontal, 12) }
        filterRow(hasEarlier: !feed.earlierEntries.isEmpty)
        hiddenActivity
        switch nav.updatesGroupBy {
        case .time:
            if !newItems.isEmpty {
                IslandSection(id: "updates:new", title: "New", count: "\(newItems.count)") {
                    IslandList(items: newItems) { entry in updateRow(entry) }
                }
            }
            if !earlierItems.isEmpty {
                IslandSection(id: "updates:earlier", title: "Earlier", count: "\(earlierItems.count)", startsFolded: !newItems.isEmpty) {
                    IslandList(items: earlierItems) { entry in updateRow(entry) }
                }
            }
            if newItems.isEmpty && earlierItems.isEmpty { emptyLine }
        case .project:
            let groups = feed.groups.compactMap { group -> IslandUpdateGroup? in
                guard islandProjectShown(group.id, options: projects, picked: nav.selectedProject, scope: scope) else { return nil }
                var kept = group
                kept.entries = group.entries.filter { !nav.updatesUnreadOnly || $0.isUnread }
                return kept.entries.isEmpty ? nil : kept
            }
            ForEach(groups) { group in
                IslandSection(id: "updates:" + group.id, tile: group.tile, title: IslandProjectOption.short(group.name), count: "\(group.entries.count)") {
                    if let gotIt = group.gotIt { IslandAction(button: gotIt) }
                } content: {
                    IslandList(items: group.entries) { entry in updateRow(entry) }
                }
            }
            if groups.isEmpty { emptyLine }
        }
        if nav.selectedProject == nil, scope == .all, let quiet = page.quiet {
            Text(quiet).font(sizes.text.footnote).foregroundStyle(.inkSecond).padding(.horizontal, 12)
        }
    }

    private var emptyLine: some View {
        Text(nav.updatesUnreadOnly ? "Nothing new here." : (page.empty ?? "Nothing here."))
            .font(sizes.text.body).foregroundStyle(.inkSecond).padding(.horizontal, 12)
    }

    private var overflow: some View {
        Menu {
            Section("Group by") {
                ForEach([IslandUpdatesGrouping.time, .project], id: \.self) { grouping in
                    Button {
                        nav.updatesGroupBy = grouping
                    } label: {
                        if nav.updatesGroupBy == grouping { Label(grouping.title, systemImage: "checkmark") } else { Text(grouping.title) }
                    }
                }
            }
            Toggle("Unread only", isOn: Binding(get: { nav.updatesUnreadOnly }, set: { nav.updatesUnreadOnly = $0 }))
        } label: {
            Image(systemName: "ellipsis.circle").font(sizes.font(.callout, weight: .medium)).foregroundStyle(.inkSecond)
                .frame(width: 32, height: 32).contentShape(Circle())
        }
        .buttonStyle(.plain)
        .menuIndicator(.hidden)
        .glassEffect(.regular.interactive(), in: Circle())
        .accessibilityLabel("More")
    }

    private func filterRow(hasEarlier: Bool) -> some View {
        HStack(spacing: 8) {
            IslandProjectMenu(
                projects: projects, tab: .updates, scope: $scope, selectedProject: selected, browseAll: { pane.open(.priorities) })
            if hasEarlier {
                let on = nav.updatesUnreadOnly
                Button {
                    withAnimation(.snappy) { nav.updatesUnreadOnly.toggle() }
                } label: {
                    Text("Unread").font(sizes.text.footnote.weight(on ? .semibold : .regular)).foregroundStyle(.ink)
                        .padding(.horizontal, 10).padding(.vertical, 6).contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .glassEffect(on ? .regular.tint(TodayLook.ink.color.opacity(0.22)).interactive() : .regular.interactive(), in: Capsule())
                .accessibilityAddTraits(on ? .isSelected : [])
            }
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 12)
    }

    /// Agent activity in a project the filter hides.
    @ViewBuilder private var hiddenActivity: some View {
        let hidden = feed.entries.contains {
            !$0.runs.isEmpty && !islandProjectShown($0.projectID, options: projects, picked: nav.selectedProject, scope: scope)
        }
        if hidden {
            Button("Show activity in all projects") {
                scope = .all
                nav.selectedProject = nil
            }
            .buttonStyle(.today(.small))
            .padding(.horizontal, 12)
        }
    }

    private func updateRow(_ entry: IslandUpdateEntry) -> some View {
        let item = entry.item
        let id = "island:update:" + entry.id
        let run = entry.runs.first
        let meta = [item.recordKind.label, item.day, item.time, item.source].compactMap(\.self).filter { !$0.isEmpty }.joined(separator: ", ")
        let projectName = entry.projectID == TodayKinds.unfiled || nav.selectedProject == entry.projectID ? nil : entry.projectName
        return IslandRow(
            title: item.text, line: meta, activity: run.map { "\($0.agentName), \($0.actionTitle), \($0.statusLabel)" },
            preview: run?.text, lines: 3, tap: .expand, open: nav.isOpen(id),
            action: { nav.flip(id) }
        ) {
            ZStack(alignment: .topTrailing) {
                Image(systemName: item.recordKind.symbol)
                    .font(sizes.font(.callout, weight: .medium))
                    .foregroundStyle(entry.isUnread ? .ink : .inkQuiet)
                if entry.isUnread {
                    Circle().fill(TodayLook.ink.color).frame(width: 6, height: 6).offset(x: 4, y: -3)
                }
            }
        } accessory: {
            if let name = projectName {
                Button {
                    withAnimation(.snappy) { nav.selectProject(entry.projectID) }
                } label: {
                    HStack(spacing: 4) {
                        if let tile = entry.projectTile { TileView(tile: tile, size: .row) }
                        Text(IslandProjectOption.short(name)).font(sizes.text.footnote.weight(.medium)).foregroundStyle(.inkSecond)
                            .lineLimit(1).frame(maxWidth: 96, alignment: .leading)
                    }
                    .padding(.horizontal, 8).padding(.vertical, 4)
                    .background(.inkQuiet.opacity(0.10), in: Capsule())
                    .contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Show updates for \(name)")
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
    var runs: [AgentRunPresentation] = []

    var body: some View {
        IslandDetailHeader(back: back, place: page.eyebrow, symbol: page.card.originKind?.symbol, glyph: page.glyph, title: page.title, line: page.line) {
            if let tick = page.tick { PaneButton(tick, small: true) }
        }
        if let within = page.within { WithinLink(button: within) }
        if page.suggestion != nil {
            TaskPageView(page: page, head: false)
            if !runs.isEmpty { InlineAgentRunsView(runs: runs).padding(14).islandCard() }
        } else {
            TaskCardView(card: page.card, scope: "page:" + page.id, runs: runs)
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
    var runs: [AgentRunPresentation] = []

    var body: some View {
        IslandDetailHeader(back: back, place: page.eyebrow, glyph: .meeting, title: page.title, line: page.card.meta) { EmptyView() }
        MeetingCardView(card: page.card, scope: "page:" + page.id, runs: runs)
            .padding(14)
            .islandCard()
    }
}
