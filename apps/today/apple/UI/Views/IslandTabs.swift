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
    var addsWindowControlsRoom = true
    var addsTopEdgeFade = true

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
                        let prioritiesPage: PrioritiesPage? = if case let .priorities(p) = app.page(.priorities) { p } else { nil }
                        IslandUpdatesTab(
                            page: updates,
                            feed: app.island.updates,
                            projects: app.island.updateProjects,
                            scope: $scope,
                            projectTree: app.island.updateProjectTree,
                            prioritiesPage: prioritiesPage
                        )
                    }
                }
            }
            .padding(.horizontal, sizes.side)
            .padding(.top, sizes.columnTop)
            .frame(maxWidth: 760)
            .frame(maxWidth: .infinity)
        }
        .contentMargins(.bottom, Island.room, for: .scrollContent)
        .safeAreaInset(edge: .top, spacing: 0) {
            if addsWindowControlsRoom { WindowControlsRoom() }
        }
        .modifier(OptionalTopEdgeFade(enabled: addsTopEdgeFade))
    }
}

private struct OptionalTopEdgeFade: ViewModifier {
    var enabled: Bool

    func body(content: Content) -> some View {
        if enabled {
            content.edgeFade(.top)
        } else {
            content
        }
    }
}

/// Whether a project belongs to what the filter shows: picked projects if non-empty, else scope.
private func islandProjectShown(_ id: String, options: [IslandProjectOption], picked: Set<String>, scope: IslandScope) -> Bool {
    let key = IslandProjectOption.key(id)
    if !picked.isEmpty { return picked.contains(key) }
    let byID = Dictionary(uniqueKeysWithValues: options.map { ($0.id, $0) })
    let option = byID[key]
    switch scope {
    case .all: return true
    case .important:
        var cursor: String? = key
        var visited = Set<String>()
        while let current = cursor, visited.insert(current).inserted {
            if byID[current]?.important == true { return true }
            cursor = byID[current]?.parentID
        }
        return false
    case .noProject: return key == TodayKinds.unfiled
    case .closed: return option.map { !$0.active } ?? false
    }
}

// MARK: - Tasks

/// Every open task: a head with add and project priorities, a compact unified
/// filter bar with an inline expandable filter card (`Status`, `Task flag`,
/// searchable nested `Projects`, `Group by`, `Source`), and tasks grouped on
/// `IslandGroupedList` with `FlagStripe` and bottom detail sheets.
struct IslandTasksTab: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.colorScheme) private var scheme
    @Environment(IslandNav.self) private var envNav: IslandNav?
    private var nav: IslandNav { envNav ?? IslandNav.shared }
    var app: TodayPresentation
    var page: OpenTasksPage
    var projects: [IslandProjectOption]
    @Binding var scope: IslandScope

    @State private var adding = false
    @State private var newTaskTitle = ""
    @State private var newTaskProjectID: String?
    @State private var focusProjectSearch = 0
    @FocusState private var addFocused: Bool

    /// The tasks someone else has: waiting on someone, or in a session.
    private var waitingIDs: Set<String> {
        guard case let .notWithYou(away) = app.page(.notWithYou) else { return [] }
        return Set(away.waiting.map(\.id) + away.sessions.flatMap { $0.tasks.map(\.id) })
    }

    private var treeOptions: [IslandProjectOption] {
        app.island.projectTree.isEmpty ? projects : app.island.projectTree
    }

    private var filterProjectID: String? {
        nav.selectedProject.flatMap { $0 == TodayKinds.unfiled || $0 == OpenTasksPage.noProject ? nil : $0 }
    }

    private var hasNonModeHeaderFilters: Bool {
        !nav.selectedProjects.isEmpty
            || scope != .all
            || !nav.tasksFlagFilters.isEmpty
            || nav.tasksSourceFilter != nil
    }

    private func activeFilterCount(compactProjects: [IslandCompactProjectChip]) -> Int {
        var count = 0
        if nav.tasksMode != .open { count += 1 }
        if !nav.selectedProjects.isEmpty {
            count += compactProjects.count
        } else if scope != .all {
            count += 1
        }
        if nav.tasksFlagFilters == Set(IslandTaskFlagFilter.allCases) {
            count += 1
        } else {
            count += nav.tasksFlagFilters.count
        }
        if nav.tasksGroupBy != .project { count += 1 }
        if nav.tasksSourceFilter != nil { count += 1 }
        return count
    }

    var body: some View {
        let tree = treeOptions
        let treeByID = Dictionary(uniqueKeysWithValues: tree.map { ($0.id, $0) })
        let children = IslandProjectTreeHelper.childrenByParent(in: tree)
        let compactProjects = IslandProjectTreeHelper.compactSelectedChips(
            selected: nav.selectedProjects,
            tree: tree,
            fallback: projects,
            children: children
        )
        let activeCount = activeFilterCount(compactProjects: compactProjects)

        let prioritiesPage: PrioritiesPage? = if case let .priorities(p) = app.page(.priorities) { p } else { nil }
        let priorityCount = prioritiesPage?.entries.count ?? tree.filter(\.important).count
        let hasPrioritySuggestions =
            prioritiesPage.map { !$0.suggested.isEmpty || $0.entries.contains { $0.flag.open } } ?? false

        let inProject = page.everything.filter {
            islandProjectShown($0.id, options: tree, picked: nav.selectedProjects, scope: scope)
        }
        let waiting = waitingIDs
        let availableSources = Set(page.everything.flatMap(\.rows).compactMap(\.originKind))
            .sorted { $0.label < $1.label }
        let matchingNonMode = inProject.flatMap(\.rows).filter { matchesNonModeFilters($0) }
        let openCount = matchingNonMode.filter { !$0.suggested }.count
        let suggestedCount = matchingNonMode.filter(\.suggested).count
        let activeSessions: [AgentSession] =
            if nav.tasksFlagFilters.isEmpty && nav.tasksSourceFilter == nil {
                app.island.sessions.filter { session in
                    guard !session.putAway && session.state != .finished else { return false }
                    let projectID = app.island.sessionProjects[session.id]?.id ?? TodayKinds.unfiled
                    return islandProjectShown(projectID, options: tree, picked: nav.selectedProjects, scope: scope)
                }
            } else {
                []
            }
        let waitingSessions = nav.tasksMode == .waiting ? activeSessions : []
        let waitingCount = matchingNonMode.filter { !$0.suggested && waiting.contains($0.id) }.count + activeSessions.count

        let groups = inProject.compactMap { group -> OpenTasksPage.Group? in
            var kept = group
            kept.rows = group.rows.filter { keeps($0, waiting: waiting) }
            return kept.rows.isEmpty ? nil : kept
        }
        let total = groups.reduce(0) { $0 + $1.rows.count } + waitingSessions.count

        IslandHeader(
            title: "Tasks",
            line: subtitle(
                open: openCount,
                suggested: suggestedCount,
                waiting: waitingCount,
                total: total,
                treeByID: treeByID
            )
        ) {
            HStack(spacing: 6) {
                IslandIconButton(symbol: "plus", label: "Add a task", on: adding) {
                    withAnimation(.snappy) { adding.toggle() }
                    if adding { addFocused = true }
                }
                .help("Add task")
                IslandIconButton(
                    symbol: hasPrioritySuggestions ? "flag.badge.ellipsis" : "flag",
                    label: "Project priorities",
                    on: hasPrioritySuggestions
                ) {
                    nav.openDetail(.route(.priorities), from: .tasks)
                }
                .help("Project priorities")
            }
        }
        .onChange(of: adding) { _, now in
            if now { newTaskProjectID = filterProjectID }
        }
        .onChange(of: nav.selectedProjects) { _, _ in
            if adding { newTaskProjectID = filterProjectID }
        }
        .onChange(of: nav.searchRequestedTab, initial: true) { _, requested in
            guard requested == .tasks else { return }
            withAnimation(.snappy) { nav.tasksFiltersOpen = true }
            focusProjectSearch += 1
            nav.searchRequestedTab = nil
        }

        if adding { addBar }
        filterBar(compactProjects: compactProjects, activeCount: activeCount)
        if nav.tasksFiltersOpen {
            tasksFilterPanel(
                open: openCount,
                suggested: suggestedCount,
                waiting: waitingCount,
                tree: tree,
                availableSources: availableSources,
                priorityCount: priorityCount,
                hasPrioritySuggestions: hasPrioritySuggestions,
                activeCount: activeCount
            )
        }
        taskGroups(groups, tree: tree, waiting: waiting)
        if !waitingSessions.isEmpty {
            let sessionGroups = IslandProjectGroup.group(waitingSessions, preserveItemOrder: true) {
                app.island.sessionProjects[$0.id]
            }
            IslandSection(id: "tasks:waiting-sessions", title: "Coding sessions", count: "\(waitingSessions.count)") {
                IslandGroupedList(groups: sessionGroups) { sessionRow($0) }
            }
        }
        if groups.isEmpty && waitingSessions.isEmpty {
            emptyState(activeCount: activeCount)
        }
    }

    private func subtitle(
        open: Int,
        suggested: Int,
        waiting: Int,
        total: Int,
        treeByID: [String: IslandProjectOption]
    ) -> String {
        if !hasNonModeHeaderFilters, nav.tasksMode == .open {
            var parts = ["\(open) open"]
            if suggested > 0 { parts.append("\(suggested) suggested") }
            if waiting > 0 { parts.append("\(waiting) waiting") }
            return parts.joined(separator: " · ")
        }
        let modeWord = nav.tasksMode == .suggested ? "suggested" : nav.tasksMode == .waiting ? "waiting" : "open"
        let scopeLabel: String
        if nav.selectedProjects.count == 1, let id = nav.selectedProjects.first {
            scopeLabel = treeByID[id]?.name ?? projects.first { $0.id == id }?.name ?? "1 project"
        } else if nav.selectedProjects.count > 1 {
            scopeLabel = "\(nav.selectedProjects.count) projects"
        } else {
            scopeLabel = scope.label.lowercased()
        }
        var parts = ["\(total) \(modeWord)", scopeLabel]
        if nav.tasksFlagFilters == Set(IslandTaskFlagFilter.allCases) {
            parts.append("any flag")
        } else if !nav.tasksFlagFilters.isEmpty {
            let names = IslandTaskFlagFilter.allCases
                .filter { nav.tasksFlagFilters.contains($0) }
                .map { $0.title.lowercased() }
            parts.append(names.joined(separator: ", "))
        }
        if let source = nav.tasksSourceFilter {
            parts.append(source.label.lowercased())
        }
        return parts.joined(separator: " · ")
    }

    private func resetFilters() {
        nav.tasksMode = .open
        nav.selectedProjects.removeAll()
        scope = .all
        nav.tasksFlagFilters.removeAll()
        nav.tasksGroupBy = .project
        nav.tasksSourceFilter = nil
    }

    private var emptyLine: String {
        if !nav.tasksFlagFilters.isEmpty {
            if nav.tasksFlagFilters.count == 1, let flag = nav.tasksFlagFilters.first {
                return "No \(flag.title.lowercased()) task matches here."
            }
            return "No flagged task matches here."
        }
        switch nav.tasksMode {
        case .open: return page.empty ?? "No open task here."
        case .suggested: return "No suggested task waits for an answer here."
        case .waiting: return "Nobody is holding a task here."
        }
    }

    @ViewBuilder private func emptyState(activeCount: Int) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(emptyLine)
                .font(sizes.text.body)
                .foregroundStyle(.inkSecond)
            if activeCount > 0 {
                Button("Clear filters") {
                    withAnimation(.snappy) {
                        resetFilters()
                    }
                }
                .buttonStyle(.today(.small))
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .islandCard()
    }

    private func matchesNonModeFilters(_ row: OpenTasksPage.Row) -> Bool {
        if !nav.tasksFlagFilters.isEmpty,
            !nav.tasksFlagFilters.contains(where: { matchesFlagFilter(row, filter: $0) })
        {
            return false
        }
        if let kind = nav.tasksSourceFilter, row.originKind != kind { return false }
        return true
    }

    private func keeps(_ row: OpenTasksPage.Row, waiting: Set<String>) -> Bool {
        switch nav.tasksMode {
        case .open: if row.suggested { return false }
        case .suggested: if !row.suggested { return false }
        case .waiting: if row.suggested || !waiting.contains(row.id) { return false }
        }
        return matchesNonModeFilters(row)
    }

    private func matchesFlagFilter(_ row: OpenTasksPage.Row, filter: IslandTaskFlagFilter) -> Bool {
        switch filter {
        case .urgent: row.pill != nil
        case .high: row.pill == nil && row.stripe.flag == .high
        case .medium: row.pill == nil && row.stripe.flag == .medium
        case .low: row.pill == nil && row.stripe.flag == .low
        }
    }

    // MARK: Head controls

    private var addBar: some View {
        let selectedChip = app.island.activeProjects.first { $0.id == newTaskProjectID }
        let trimmed = newTaskTitle.trimmingCharacters(in: .whitespacesAndNewlines)
        return HStack(spacing: 8) {
            TextField("New task\u{2026}", text: $newTaskTitle)
                .textFieldStyle(.plain)
                .font(sizes.text.body)
                .focused($addFocused)
                .onSubmit(submitTask)
            Menu {
                Button {
                    newTaskProjectID = nil
                } label: {
                    if newTaskProjectID == nil { Label("Unlinked", systemImage: "checkmark") } else { Text("Unlinked") }
                }
                if !app.island.activeProjects.isEmpty {
                    Divider()
                    ForEach(app.island.activeProjects) { option in
                        Button {
                            newTaskProjectID = option.id
                        } label: {
                            if newTaskProjectID == option.id {
                                Label(option.name, systemImage: "checkmark")
                            } else {
                                Text(option.name)
                            }
                        }
                    }
                }
            } label: {
                HStack(spacing: 6) {
                    if let selectedChip {
                        TileView(tile: selectedChip.tile, size: .chip)
                        Text(IslandProjectOption.short(selectedChip.name))
                            .font(sizes.text.footnote.weight(.semibold))
                            .foregroundStyle(.ink)
                            .lineLimit(1)
                    } else {
                        let box = RoundedRectangle(cornerRadius: 4, style: .continuous)
                        Image(systemName: "plus")
                            .font(sizes.font(.caption2, weight: .bold))
                            .foregroundStyle(.inkSecond)
                            .frame(width: 20, height: 20)
                            .overlay(
                                box.strokeBorder(TodayLook.line(scheme), style: StrokeStyle(lineWidth: 1, dash: [3, 2]))
                            )
                        Text("Unlinked")
                            .font(sizes.text.footnote.weight(.medium))
                            .foregroundStyle(.inkSecond)
                            .lineLimit(1)
                    }
                    Image(systemName: "chevron.down")
                        .font(sizes.font(.caption2, weight: .semibold))
                        .foregroundStyle(.inkQuiet)
                }
                .padding(.horizontal, sizes(10))
                .frame(height: IslandPillMetrics.height(sizes))
                .background(TodayLook.fillQuiet.color, in: Capsule())
                .contentShape(Capsule())
            }
            .buttonStyle(.plain)
            .menuIndicator(.hidden)
            .fixedSize()
            .accessibilityLabel("New task project")
            IslandRowActionButton(
                symbol: "plus",
                label: "Add task",
                role: .primary,
                enabled: !trimmed.isEmpty,
                action: submitTask
            )
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .islandCard()
    }

    private func submitTask() {
        let trimmed = newTaskTitle.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        pane.send(.addTaskInProject(title: trimmed, listID: newTaskProjectID))
        newTaskTitle = ""
        addFocused = true
    }

    // MARK: Unified filters

    private func filterBar(compactProjects: [IslandCompactProjectChip], activeCount: Int) -> some View {
        WrapLayout(spacing: 6) {
            Button {
                withAnimation(.snappy) {
                    nav.tasksFiltersOpen.toggle()
                }
            } label: {
                IslandGlassPill(
                    title: activeCount > 0 ? "Filters · \(activeCount)" : "Filters",
                    highlighted: nav.tasksFiltersOpen || activeCount > 0
                ) {
                    Image(systemName: "line.3.horizontal.decrease")
                        .font(sizes.font(.caption, weight: .semibold))
                        .foregroundStyle(activeCount > 0 ? .ink : .inkSecond)
                } trail: {
                    Image(systemName: "chevron.down")
                        .font(sizes.font(.caption2, weight: .bold))
                        .foregroundStyle(.inkQuiet)
                        .rotationEffect(.degrees(nav.tasksFiltersOpen ? 180 : 0))
                }
            }
            .buttonStyle(.plain)
            .accessibilityLabel(nav.tasksFiltersOpen ? "Hide filters" : "Show filters")

            if nav.tasksMode != .open {
                IslandFilterChip(title: nav.tasksMode.title) {
                    withAnimation(.snappy) { nav.tasksMode = .open }
                }
            }

            if nav.selectedProjects.isEmpty, scope != .all {
                IslandFilterChip(title: scope.label) {
                    Image(systemName: scope.symbol)
                        .font(sizes.font(.caption, weight: .semibold))
                        .foregroundStyle(.inkSecond)
                } remove: {
                    withAnimation(.snappy) { scope = .all }
                }
            }

            ForEach(compactProjects) { chip in
                IslandFilterChip(title: chip.title) {
                    if let tile = chip.tile {
                        TileView(tile: tile, size: .chip)
                    }
                } remove: {
                    withAnimation(.snappy) {
                        nav.selectedProjects.subtract(chip.removedIDs)
                    }
                }
            }

            if nav.tasksFlagFilters == Set(IslandTaskFlagFilter.allCases) {
                IslandFilterChip(title: "Any flag") {
                    Image(systemName: "flag.fill")
                        .font(sizes.font(.caption, weight: .semibold))
                        .foregroundStyle(.cautionWords)
                } remove: {
                    withAnimation(.snappy) { nav.tasksFlagFilters.removeAll() }
                }
            } else {
                ForEach(IslandTaskFlagFilter.allCases.filter { nav.tasksFlagFilters.contains($0) }) { flagFilter in
                    IslandFilterChip(title: flagFilter.title) {
                        IslandFlagSwatch(filter: flagFilter)
                    } remove: {
                        withAnimation(.snappy) { _ = nav.tasksFlagFilters.remove(flagFilter) }
                    }
                }
            }

            if nav.tasksGroupBy != .project {
                IslandFilterChip(title: "Group: \(nav.tasksGroupBy.title)") {
                    withAnimation(.snappy) { nav.tasksGroupBy = .project }
                }
            }

            if let kind = nav.tasksSourceFilter {
                IslandFilterChip(title: "Source: \(kind.label)") {
                    withAnimation(.snappy) { nav.tasksSourceFilter = nil }
                }
            }

            if activeCount > 0, !nav.tasksFiltersOpen {
                Button {
                    withAnimation(.snappy) { resetFilters() }
                } label: {
                    Text("Clear")
                        .font(sizes.text.footnote.weight(.semibold))
                        .foregroundStyle(.inkSecond)
                        .padding(.horizontal, 6)
                        .frame(height: IslandPillMetrics.height(sizes))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.horizontal, 12)
    }

    private func tasksFilterPanel(
        open: Int,
        suggested: Int,
        waiting: Int,
        tree: [IslandProjectOption],
        availableSources: [RecordKind],
        priorityCount: Int,
        hasPrioritySuggestions: Bool,
        activeCount: Int
    ) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 8) {
                Text("Filters")
                    .font(sizes.font(.headline, weight: .bold))
                    .foregroundStyle(.ink)
                Spacer()
                if activeCount > 0 {
                    Button("Reset") {
                        withAnimation(.snappy) { resetFilters() }
                    }
                    .buttonStyle(.plain)
                    .font(sizes.text.footnote.weight(.semibold))
                    .foregroundStyle(.inkSecond)
                }
                Button("Done") {
                    withAnimation(.snappy) { nav.tasksFiltersOpen = false }
                }
                .buttonStyle(.today(.small))
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)

            Rectangle()
                .fill(TodayLook.line(scheme))
                .frame(height: 0.5)

            VStack(alignment: .leading, spacing: 14) {
                VStack(alignment: .leading, spacing: 7) {
                    panelSectionTitle("Status")
                    WrapLayout(spacing: 6) {
                        statusPill(.open, title: "Open", count: open)
                        statusPill(.suggested, title: "Suggested", count: suggested)
                        statusPill(.waiting, title: "Waiting", count: waiting)
                    }
                }

                VStack(alignment: .leading, spacing: 7) {
                    let allSelected = nav.tasksFlagFilters == Set(IslandTaskFlagFilter.allCases)
                    HStack {
                        panelSectionTitle("Task flag")
                        Spacer()
                        Button(allSelected ? "Clear" : "All flagged") {
                            withAnimation(.snappy) {
                                if allSelected {
                                    nav.tasksFlagFilters.removeAll()
                                } else {
                                    nav.tasksFlagFilters = Set(IslandTaskFlagFilter.allCases)
                                }
                            }
                        }
                        .buttonStyle(.plain)
                        .font(sizes.font(.caption, weight: .semibold))
                        .foregroundStyle(.inkSecond)
                    }
                    WrapLayout(spacing: 6) {
                        ForEach(IslandTaskFlagFilter.allCases) { filter in
                            let active = nav.tasksFlagFilters.contains(filter)
                            IslandFilterPill(title: filter.title, active: active) {
                                IslandFlagSwatch(filter: filter, active: active)
                            } action: {
                                withAnimation(.snappy) {
                                    if active {
                                        _ = nav.tasksFlagFilters.remove(filter)
                                    } else {
                                        _ = nav.tasksFlagFilters.insert(filter)
                                    }
                                }
                            }
                        }
                    }
                }

                VStack(alignment: .leading, spacing: 7) {
                    HStack {
                        panelSectionTitle("Projects")
                        Spacer()
                        Button {
                            nav.openDetail(.route(.priorities), from: .tasks)
                        } label: {
                            HStack(spacing: 4) {
                                if hasPrioritySuggestions {
                                    Text("✨")
                                        .font(sizes.font(.caption2))
                                }
                                Text(priorityCount > 0 ? "Manage flags (\(priorityCount))" : "Manage flags")
                                    .font(sizes.font(.caption, weight: .semibold))
                                    .foregroundStyle(hasPrioritySuggestions ? .mossWords : .inkSecond)
                                Image(systemName: "chevron.right")
                                    .font(.system(size: 9, weight: .bold))
                                    .foregroundStyle(.inkQuiet)
                            }
                        }
                        .buttonStyle(.plain)
                    }
                    IslandProjectTreePicker(
                        projectTree: tree,
                        scope: $scope,
                        selectedProjects: Binding(get: { nav.selectedProjects }, set: { nav.selectedProjects = $0 }),
                        focusSearchTrigger: focusProjectSearch
                    )
                }

                VStack(alignment: .leading, spacing: 7) {
                    panelSectionTitle("Group by")
                    WrapLayout(spacing: 6) {
                        ForEach([IslandTasksGrouping.project, .priority, .flat], id: \.self) { grouping in
                            IslandFilterPill(title: grouping.title, active: nav.tasksGroupBy == grouping) {
                                withAnimation(.snappy) { nav.tasksGroupBy = grouping }
                            }
                        }
                    }
                }

                if !availableSources.isEmpty {
                    VStack(alignment: .leading, spacing: 7) {
                        panelSectionTitle("Source")
                        WrapLayout(spacing: 6) {
                            IslandFilterPill(title: "All", active: nav.tasksSourceFilter == nil) {
                                withAnimation(.snappy) { nav.tasksSourceFilter = nil }
                            }
                            ForEach(availableSources, id: \.self) { kind in
                                IslandFilterPill(title: kind.label, active: nav.tasksSourceFilter == kind) {
                                    Image(systemName: kind.symbol)
                                        .font(.system(size: 10, weight: .semibold))
                                } action: {
                                    withAnimation(.snappy) {
                                        nav.tasksSourceFilter = nav.tasksSourceFilter == kind ? nil : kind
                                    }
                                }
                            }
                        }
                    }
                }
            }
            .padding(16)
        }
        .islandCard()
        .transition(Island.reveal)
    }

    private func panelSectionTitle(_ title: String) -> some View {
        Text(title)
            .font(sizes.font(.caption, weight: .semibold))
            .foregroundStyle(.inkSecond)
    }

    private func statusPill(_ mode: IslandTasksMode, title: String, count: Int) -> some View {
        IslandFilterPill(title: title, count: count, active: nav.tasksMode == mode) {
            withAnimation(.snappy) { nav.tasksMode = mode }
        }
    }

    // MARK: Groups

    private func projectChip(for group: OpenTasksPage.Group) -> ProjectChip? {
        let key = IslandProjectOption.key(group.id)
        guard key != TodayKinds.unfiled else { return nil }
        let short = IslandProjectOption.short(group.name)
        let tile = group.tile ?? Tile(initials: String((short.isEmpty ? "PR" : short).prefix(2)).uppercased(), hue: 0)
        return ProjectChip(id: group.id, name: group.name, tile: tile)
    }

    @ViewBuilder private func taskGroups(
        _ groups: [OpenTasksPage.Group],
        tree: [IslandProjectOption],
        waiting: Set<String>
    ) -> some View {
        let taskProjectByID = Dictionary(
            groups.flatMap { group -> [(String, ProjectChip)] in
                guard let chip = projectChip(for: group) else { return [] }
                return group.rows.map { ($0.id, chip) }
            },
            uniquingKeysWith: { first, _ in first }
        )
        switch nav.tasksGroupBy {
        case .project:
            let treeIndex = Dictionary(uniqueKeysWithValues: tree.enumerated().map { ($0.element.id, $0.offset) })
            let sortedGroups = groups.enumerated().sorted { lhs, rhs in
                let li = treeIndex[IslandProjectOption.key(lhs.element.id)] ?? Int.max
                let ri = treeIndex[IslandProjectOption.key(rhs.element.id)] ?? Int.max
                return li == ri ? lhs.offset < rhs.offset : li < ri
            }
            .map(\.element)
            let projectGroups = sortedGroups.map { group -> IslandProjectGroup<OpenTasksPage.Row> in
                let key = IslandProjectOption.key(group.id)
                let unlinked = key == TodayKinds.unfiled
                return IslandProjectGroup(
                    id: key,
                    name: unlinked ? "Unlinked" : IslandProjectOption.short(group.name),
                    tile: unlinked ? nil : group.tile,
                    route: unlinked ? nil : (group.opens ?? .project(group.id)),
                    stripe: group.stripe,
                    items: group.rows
                )
            }
            let closedIDs = Set(sortedGroups.filter { $0.pill != nil }.map { IslandProjectOption.key($0.id) })
            if !projectGroups.isEmpty {
                IslandGroupedList(groups: projectGroups) { group in
                    if closedIDs.contains(group.id) {
                        Text("Closed")
                            .font(sizes.font(.caption2, weight: .semibold))
                            .foregroundStyle(.inkSecond)
                    }
                } row: { row in
                    taskRow(
                        row,
                        project: taskProjectByID[row.id],
                        showProjectInSubtitle: false,
                        isWaiting: waiting.contains(row.id)
                    )
                }
            }
        case .priority:
            let rows = groups.flatMap(\.rows)
            ForEach(priorityBuckets(rows), id: \.title) { bucket in
                IslandSection(id: "tasks:priority:" + bucket.title, title: bucket.title, count: "\(bucket.rows.count)") {
                    IslandList(items: bucket.rows) { row in
                        taskRow(
                            row,
                            project: taskProjectByID[row.id],
                            showProjectInSubtitle: true,
                            isWaiting: waiting.contains(row.id)
                        )
                    }
                }
            }
        case .flat:
            let rows = groups.flatMap(\.rows)
            if !rows.isEmpty {
                IslandList(items: rows) { row in
                    taskRow(
                        row,
                        project: taskProjectByID[row.id],
                        showProjectInSubtitle: true,
                        isWaiting: waiting.contains(row.id)
                    )
                }
            }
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

    private func taskRow(
        _ row: OpenTasksPage.Row,
        project: ProjectChip?,
        showProjectInSubtitle: Bool,
        isWaiting: Bool
    ) -> some View {
        let priorityLabel: String? =
            if row.pill != nil {
                "Urgent"
            } else if row.stripe.flag == .high && nav.tasksGroupBy != .priority {
                "High"
            } else {
                nil
            }
        let baseSubtitle = [
            showProjectInSubtitle ? project.map { IslandProjectOption.short($0.name) } : nil,
            priorityLabel,
            row.context,
            row.line,
        ]
        .compactMap { $0 }
        .filter { !$0.isEmpty }
        .joined(separator: " · ")
        let fallbackSubtitle = baseSubtitle.isEmpty ? row.originKind?.label : baseSubtitle
        let subtitle: String? =
            if row.suggested {
                if let fallbackSubtitle, !fallbackSubtitle.isEmpty {
                    fallbackSubtitle.hasPrefix("✨") ? fallbackSubtitle : "✨ " + fallbackSubtitle
                } else {
                    "✨ Suggested"
                }
            } else {
                fallbackSubtitle
            }
        let suggestions = app.island.taskSuggestions[row.id] ?? []
        let hasClosureSuggestion = suggestions.contains {
            if case let .patch(_, _, _, _, _, _, isClosure, _, _) = $0 { isClosure } else { false }
        }
        let caution: String? =
            if hasClosureSuggestion {
                nil
            } else {
                row.closure.map {
                    let reason = $0.reason?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                    return "✨ \(reason.isEmpty ? "Looks finished" : reason)"
                }
            }
        let projectTree = app.island.assignableProjectTree
        let picker = IslandRowProjectPicker(
            itemTitle: row.title,
            projectTree: projectTree,
            selectedID: project?.id,
            enabled: !projectTree.isEmpty
        ) { projectID in
            pane.send(.setProject(task: row.id, project: projectID))
        }
        let badge = badgeStyle(for: row, isWaiting: isWaiting)
        return IslandRow(
            title: row.title,
            line: subtitle,
            cautionLine: caution,
            stripe: row.stripe,
            assignProject: project == nil ? picker : nil,
            tap: .page,
            suggestions: suggestions,
            onInspectSuggestion: { nav.openDetail(.approval($0), from: .tasks) },
            action: { nav.openDetail(.route(row.opens), from: .tasks) },
            lead: {
                IslandTypeBadge(symbol: badge.symbol, tone: badge.tone, sparkle: row.suggested || !suggestions.isEmpty)
            },
            accessory: {
                if row.suggested {
                    IslandRowActionButton(symbol: Symbol.dismiss.systemName, label: "Won't do", role: .secondary) {
                        pane.send(.row(task: row.id, .wontDo))
                    }
                    IslandRowActionButton(symbol: Symbol.tick.systemName, label: "Keep as a task", role: .primary) {
                        pane.send(.row(task: row.id, .keep))
                    }
                } else {
                    if let link = row.links.first {
                        IslandRowActionButton(symbol: Symbol.leaves.systemName, label: "Open in \(link.title)", role: .secondary) {
                            pane.openURL(link.url)
                        }
                    }
                    IslandRowTick(button: row.tick)
                }
            }
        )
        .islandProjectContextMenu(
            chip: project,
            picker: picker,
            actions: row.menu,
            currentFlag: row.stripe.flag,
            onSetFlag: { flag in
                pane.send(.setFlag(task: row.id, flag))
                pane.send(.settleFlags)
            }
        )
    }

    private func badgeStyle(for row: OpenTasksPage.Row, isWaiting: Bool) -> (symbol: String, tone: IslandTypeBadge.Tone) {
        if row.pill != nil {
            return (row.originKind?.symbol ?? Glyph.urgent.systemName, .urgent)
        }
        if row.suggested {
            let symbol = row.originKind.flatMap { $0 != .record && $0 != .summary ? $0.symbol : nil } ?? Glyph.task.systemName
            return (symbol, .moss)
        }
        if isWaiting {
            return (row.originKind?.symbol ?? "hourglass", .caution)
        }
        return (row.originKind?.symbol ?? Glyph.task.systemName, .accent)
    }

    private func sessionRow(_ session: AgentSession) -> some View {
        let chip = app.island.sessionProjects[session.id]
        let statusLabel =
            switch session.state {
            case .failed: "Failed"
            case .waiting: "Waiting"
            case .running, .finished: "Running"
            }
        let detail = [chip == nil ? session.project : nil, session.tool, session.question ?? session.lastLine ?? statusLabel]
            .compactMap { $0 }
            .filter { !$0.isEmpty }
            .joined(separator: " · ")
        let projectTree = app.island.assignableProjectTree
        let picker = IslandRowProjectPicker(
            itemTitle: session.name,
            projectTree: projectTree,
            selectedID: session.list,
            enabled: app.island.canSetSessionProject && !projectTree.isEmpty,
            disabledReason: app.island.canSetSessionProject ? nil : "Waiting for server upgrade (today v10)"
        ) { projectID in
            pane.send(.setSessionProject(session: session.id, project: projectID))
        }
        let tone: IslandTypeBadge.Tone =
            switch session.state {
            case .failed: .urgent
            case .waiting: .caution
            case .running, .finished: .moss
            }
        let settleTick = ButtonPresentation(
            "Mark session done",
            glyph: .done,
            iconOnly: true,
            role: .quiet,
            command: .settleSession(id: session.id),
            said: "Mark \(session.name) done"
        )
        return IslandRow(
            title: session.name,
            line: detail,
            assignProject: chip == nil ? picker : nil,
            tap: .page,
            action: { nav.openDetail(.session(session), from: .tasks) }
        ) {
            IslandTypeBadge(
                symbol: session.state == .failed ? "exclamationmark.triangle.fill" : "terminal.fill",
                tone: tone
            )
        } accessory: {
            if let url = session.url, !url.isEmpty {
                IslandRowActionButton(
                    symbol: Symbol.leaves.systemName,
                    label: session.tool.map { "Open in \($0)" } ?? "Open session",
                    role: .secondary
                ) {
                    pane.openURL(url)
                }
            }
            if !session.putAway {
                IslandRowTick(button: settleTick)
            }
        }
        .islandProjectContextMenu(chip: chip, picker: picker)
    }
}

// MARK: - Updates

/// What came in: typed records (Episodes, Summaries, Slack, Email, GitHub PRs,
/// Linear, Notion), aligned with Tasks — unified inline expandable `Filters` card,
/// project grouping via `IslandGroupedList` with flag stripes, uniform square trailing
/// actions, and bottom `IslandDetailPanel` inspection.
struct IslandUpdatesTab: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.colorScheme) private var scheme
    @Environment(IslandNav.self) private var envNav: IslandNav?
    private var nav: IslandNav { envNav ?? IslandNav.shared }
    var page: UpdatesPage
    var feed: IslandUpdateFeed
    var projects: [IslandProjectOption]
    @Binding var scope: IslandScope
    var projectTree: [IslandProjectOption] = []
    var prioritiesPage: PrioritiesPage? = nil

    @State private var focusProjectSearch = 0

    private var effectiveTree: [IslandProjectOption] {
        projectTree.isEmpty ? projects : projectTree
    }

    private var hasNonGroupingFilters: Bool {
        nav.updatesUnreadOnly
            || !nav.selectedProjects.isEmpty
            || scope != .all
            || nav.updatesSourceFilter != nil
    }

    private func matchesProjectAndSource(_ entry: IslandUpdateEntry) -> Bool {
        islandProjectShown(entry.projectID, options: effectiveTree, picked: nav.selectedProjects, scope: scope)
            && (nav.updatesSourceFilter == nil || entry.originKind == nav.updatesSourceFilter)
    }

    private func activeFilterCount(compactProjects: [IslandCompactProjectChip]) -> Int {
        var count = 0
        if nav.updatesUnreadOnly { count += 1 }
        if !nav.selectedProjects.isEmpty {
            count += compactProjects.count
        } else if scope != .all {
            count += 1
        }
        if nav.updatesGroupBy != .project { count += 1 }
        if nav.updatesSourceFilter != nil { count += 1 }
        return count
    }

    var body: some View {
        let tree = effectiveTree
        let treeByID = Dictionary(uniqueKeysWithValues: tree.map { ($0.id, $0) })
        let children = IslandProjectTreeHelper.childrenByParent(in: tree)
        let compactProjects = IslandProjectTreeHelper.compactSelectedChips(
            selected: nav.selectedProjects,
            tree: tree,
            fallback: projects,
            children: children
        )
        let activeCount = activeFilterCount(compactProjects: compactProjects)

        let priorityCount = prioritiesPage?.entries.count ?? tree.filter(\.important).count
        let hasPrioritySuggestions =
            prioritiesPage.map { !$0.suggested.isEmpty || $0.entries.contains { $0.flag.open } } ?? false

        let availableSources = Set(feed.entries.compactMap(\.originKind))
            .sorted { $0.label < $1.label }
        let entryCountsByProject = feed.entries.reduce(into: [String: Int]()) { map, entry in
            map[IslandProjectOption.key(entry.projectID), default: 0] += 1
        }
        let matchingNew = feed.newEntries.filter(matchesProjectAndSource)
        let matchingEarlier = feed.earlierEntries.filter(matchesProjectAndSource)
        let newItems = matchingNew
        let earlierItems = nav.updatesUnreadOnly ? [] : matchingEarlier
        let running = (newItems + earlierItems).reduce(0) { $0 + $1.runs.filter(\.isRunning).count }
        let gotItByProject = Dictionary(
            feed.groups.compactMap { group -> (String, ButtonPresentation)? in
                guard let gotIt = group.gotIt else { return nil }
                return (IslandProjectOption.key(group.id), gotIt)
            },
            uniquingKeysWith: { first, _ in first }
        )

        IslandHeader(
            title: "Updates",
            line: subtitle(
                running: running,
                newCount: newItems.count,
                earlierCount: earlierItems.count,
                treeByID: treeByID
            )
        ) {
            HStack(spacing: 6) {
                if let gotIt = page.gotIt {
                    Button("Mark all read") { pane.perform(gotIt) }
                        .buttonStyle(.today(.small))
                        .disabled(!gotIt.enabled)
                }
                IslandIconButton(
                    symbol: hasPrioritySuggestions ? "flag.badge.ellipsis" : "flag",
                    label: "Project priorities",
                    on: hasPrioritySuggestions
                ) {
                    nav.openDetail(.route(.priorities), from: .updates)
                }
                .help("Project priorities")
            }
        }
        .onChange(of: nav.searchRequestedTab, initial: true) { _, requested in
            guard requested == .updates else { return }
            withAnimation(.snappy) { nav.updatesFiltersOpen = true }
            focusProjectSearch += 1
            nav.searchRequestedTab = nil
        }

        if let stale = page.stale { StaleNoteView(note: stale).padding(.horizontal, 12) }
        filterBar(compactProjects: compactProjects, activeCount: activeCount)
        if nav.updatesFiltersOpen {
            updatesFilterPanel(
                allCount: matchingNew.count + matchingEarlier.count,
                unreadCount: matchingNew.count,
                tree: tree,
                entryCountsByProject: entryCountsByProject,
                availableSources: availableSources,
                priorityCount: priorityCount,
                hasPrioritySuggestions: hasPrioritySuggestions,
                activeCount: activeCount
            )
        }
        hiddenActivity

        switch nav.updatesGroupBy {
        case .project:
            let newGroups = groupedByProject(newItems, tree: tree, treeByID: treeByID)
            let earlierGroups = groupedByProject(earlierItems, tree: tree, treeByID: treeByID)
            if !newGroups.isEmpty {
                IslandSection(id: "updates:new", title: "New", count: "\(newItems.count)") {
                    groupedList(newGroups, gotItByProject: gotItByProject)
                }
            }
            if !earlierGroups.isEmpty {
                IslandSection(id: "updates:earlier", title: "Earlier", count: "\(earlierItems.count)", startsFolded: !newGroups.isEmpty) {
                    groupedList(earlierGroups, gotItByProject: [:])
                }
            }
            if newGroups.isEmpty && earlierGroups.isEmpty {
                emptyState(activeCount: activeCount)
            }
        case .time:
            if !newItems.isEmpty {
                IslandSection(id: "updates:new", title: "New", count: "\(newItems.count)") {
                    IslandList(items: newItems) { entry in updateRow(entry, showProjectInSubtitle: true) }
                }
            }
            if !earlierItems.isEmpty {
                IslandSection(id: "updates:earlier", title: "Earlier", count: "\(earlierItems.count)", startsFolded: !newItems.isEmpty) {
                    IslandList(items: earlierItems) { entry in updateRow(entry, showProjectInSubtitle: true) }
                }
            }
            if newItems.isEmpty && earlierItems.isEmpty {
                emptyState(activeCount: activeCount)
            }
        }

        if nav.selectedProjects.isEmpty, scope == .all, nav.updatesSourceFilter == nil, let quiet = page.quiet {
            Text(quiet).font(sizes.text.footnote).foregroundStyle(.inkSecond).padding(.horizontal, 12)
        }
    }

    private func subtitle(
        running: Int,
        newCount: Int,
        earlierCount: Int,
        treeByID: [String: IslandProjectOption]
    ) -> String? {
        if running > 0 {
            return running == 1 ? "1 agent run in progress" : "\(running) agent runs in progress"
        }
        if !hasNonGroupingFilters {
            let parts = [
                newCount > 0 ? "\(newCount) new" : nil,
                earlierCount > 0 ? "\(earlierCount) earlier" : nil,
            ]
            .compactMap { $0 }
            if !parts.isEmpty {
                return parts.joined(separator: " · ")
            }
            return page.read ?? page.coverage
        }
        let total = newCount + earlierCount
        let scopeLabel: String
        if nav.selectedProjects.count == 1, let id = nav.selectedProjects.first {
            scopeLabel = treeByID[id]?.name ?? projects.first { $0.id == id }?.name ?? "1 project"
        } else if nav.selectedProjects.count > 1 {
            scopeLabel = "\(nav.selectedProjects.count) projects"
        } else {
            scopeLabel = scope.label.lowercased()
        }
        var parts = [
            nav.updatesUnreadOnly ? "\(total) unread" : "\(total) updates",
            scopeLabel,
        ]
        if let source = nav.updatesSourceFilter {
            parts.append(source.label.lowercased())
        }
        return parts.joined(separator: " · ")
    }

    private func resetFilters() {
        nav.updatesUnreadOnly = false
        nav.selectedProjects.removeAll()
        scope = .all
        nav.updatesGroupBy = .project
        nav.updatesSourceFilter = nil
    }

    @ViewBuilder private func emptyState(activeCount: Int) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            Text(nav.updatesUnreadOnly ? "Nothing new here." : (page.empty ?? "Nothing here."))
                .font(sizes.text.body)
                .foregroundStyle(.inkSecond)
            if activeCount > 0 {
                Button("Clear filters") {
                    withAnimation(.snappy) {
                        resetFilters()
                    }
                }
                .buttonStyle(.today(.small))
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .islandCard()
    }

    private func filterBar(compactProjects: [IslandCompactProjectChip], activeCount: Int) -> some View {
        WrapLayout(spacing: 6) {
            Button {
                withAnimation(.snappy) {
                    nav.updatesFiltersOpen.toggle()
                }
            } label: {
                IslandGlassPill(
                    title: activeCount > 0 ? "Filters · \(activeCount)" : "Filters",
                    highlighted: nav.updatesFiltersOpen || activeCount > 0
                ) {
                    Image(systemName: "line.3.horizontal.decrease")
                        .font(sizes.font(.caption, weight: .semibold))
                        .foregroundStyle(activeCount > 0 ? .ink : .inkSecond)
                } trail: {
                    Image(systemName: "chevron.down")
                        .font(sizes.font(.caption2, weight: .bold))
                        .foregroundStyle(.inkQuiet)
                        .rotationEffect(.degrees(nav.updatesFiltersOpen ? 180 : 0))
                }
            }
            .buttonStyle(.plain)
            .accessibilityLabel(nav.updatesFiltersOpen ? "Hide filters" : "Show filters")

            if nav.updatesUnreadOnly {
                IslandFilterChip(title: "Unread") {
                    withAnimation(.snappy) { nav.updatesUnreadOnly = false }
                }
            }

            if nav.selectedProjects.isEmpty, scope != .all {
                IslandFilterChip(title: scope.label) {
                    Image(systemName: scope.symbol)
                        .font(sizes.font(.caption, weight: .semibold))
                        .foregroundStyle(.inkSecond)
                } remove: {
                    withAnimation(.snappy) { scope = .all }
                }
            }

            ForEach(compactProjects) { chip in
                IslandFilterChip(title: chip.title) {
                    if let tile = chip.tile {
                        TileView(tile: tile, size: .chip)
                    }
                } remove: {
                    withAnimation(.snappy) {
                        nav.selectedProjects.subtract(chip.removedIDs)
                    }
                }
            }

            if nav.updatesGroupBy != .project {
                IslandFilterChip(title: "Group: \(nav.updatesGroupBy.title)") {
                    withAnimation(.snappy) { nav.updatesGroupBy = .project }
                }
            }

            if let kind = nav.updatesSourceFilter {
                IslandFilterChip(title: "Source: \(kind.label)") {
                    withAnimation(.snappy) { nav.updatesSourceFilter = nil }
                }
            }

            if activeCount > 0, !nav.updatesFiltersOpen {
                Button {
                    withAnimation(.snappy) { resetFilters() }
                } label: {
                    Text("Clear")
                        .font(sizes.text.footnote.weight(.semibold))
                        .foregroundStyle(.inkSecond)
                        .padding(.horizontal, 6)
                        .frame(height: IslandPillMetrics.height(sizes))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
        }
        .padding(.horizontal, 12)
    }

    private func updatesFilterPanel(
        allCount: Int,
        unreadCount: Int,
        tree: [IslandProjectOption],
        entryCountsByProject: [String: Int],
        availableSources: [RecordKind],
        priorityCount: Int,
        hasPrioritySuggestions: Bool,
        activeCount: Int
    ) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 8) {
                Text("Filters")
                    .font(sizes.font(.headline, weight: .bold))
                    .foregroundStyle(.ink)
                Spacer()
                if activeCount > 0 {
                    Button("Reset") {
                        withAnimation(.snappy) { resetFilters() }
                    }
                    .buttonStyle(.plain)
                    .font(sizes.text.footnote.weight(.semibold))
                    .foregroundStyle(.inkSecond)
                }
                Button("Done") {
                    withAnimation(.snappy) { nav.updatesFiltersOpen = false }
                }
                .buttonStyle(.today(.small))
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)

            Rectangle()
                .fill(TodayLook.line(scheme))
                .frame(height: 0.5)

            VStack(alignment: .leading, spacing: 14) {
                VStack(alignment: .leading, spacing: 7) {
                    panelSectionTitle("Show")
                    WrapLayout(spacing: 6) {
                        IslandFilterPill(title: "All", count: allCount, active: !nav.updatesUnreadOnly) {
                            withAnimation(.snappy) { nav.updatesUnreadOnly = false }
                        }
                        IslandFilterPill(title: "Unread", count: unreadCount, active: nav.updatesUnreadOnly) {
                            withAnimation(.snappy) { nav.updatesUnreadOnly = true }
                        }
                    }
                }

                VStack(alignment: .leading, spacing: 7) {
                    HStack {
                        panelSectionTitle("Projects")
                        Spacer()
                        Button {
                            nav.openDetail(.route(.priorities), from: .updates)
                        } label: {
                            HStack(spacing: 4) {
                                if hasPrioritySuggestions {
                                    Text("✨")
                                        .font(sizes.font(.caption2))
                                }
                                Text(priorityCount > 0 ? "Manage flags (\(priorityCount))" : "Manage flags")
                                    .font(sizes.font(.caption, weight: .semibold))
                                    .foregroundStyle(hasPrioritySuggestions ? .mossWords : .inkSecond)
                                Image(systemName: "chevron.right")
                                    .font(.system(size: 9, weight: .bold))
                                    .foregroundStyle(.inkQuiet)
                            }
                        }
                        .buttonStyle(.plain)
                    }
                    IslandProjectTreePicker(
                        projectTree: tree,
                        scope: $scope,
                        selectedProjects: Binding(get: { nav.selectedProjects }, set: { nav.selectedProjects = $0 }),
                        countForOption: { option, _, children in
                            let kids = children[option.id] ?? []
                            if kids.isEmpty {
                                return entryCountsByProject[option.id] ?? 0
                            }
                            let ids = [option.id] + IslandProjectTreeHelper.descendants(of: option.id, children: children)
                            return ids.reduce(0) { $0 + (entryCountsByProject[$1] ?? 0) }
                        },
                        focusSearchTrigger: focusProjectSearch
                    )
                }

                VStack(alignment: .leading, spacing: 7) {
                    panelSectionTitle("Group by")
                    WrapLayout(spacing: 6) {
                        ForEach([IslandUpdatesGrouping.project, .time], id: \.self) { grouping in
                            IslandFilterPill(title: grouping.title, active: nav.updatesGroupBy == grouping) {
                                withAnimation(.snappy) { nav.updatesGroupBy = grouping }
                            }
                        }
                    }
                }

                if !availableSources.isEmpty {
                    VStack(alignment: .leading, spacing: 7) {
                        panelSectionTitle("Source")
                        WrapLayout(spacing: 6) {
                            IslandFilterPill(title: "All", active: nav.updatesSourceFilter == nil) {
                                withAnimation(.snappy) { nav.updatesSourceFilter = nil }
                            }
                            ForEach(availableSources, id: \.self) { kind in
                                IslandFilterPill(title: kind.label, active: nav.updatesSourceFilter == kind) {
                                    Image(systemName: kind.symbol)
                                        .font(.system(size: 10, weight: .semibold))
                                } action: {
                                    withAnimation(.snappy) {
                                        nav.updatesSourceFilter = nav.updatesSourceFilter == kind ? nil : kind
                                    }
                                }
                            }
                        }
                    }
                }
            }
            .padding(16)
        }
        .islandCard()
        .transition(Island.reveal)
    }

    private func panelSectionTitle(_ title: String) -> some View {
        Text(title)
            .font(sizes.font(.caption, weight: .semibold))
            .foregroundStyle(.inkSecond)
    }

    /// Agent activity in a project the filter hides.
    @ViewBuilder private var hiddenActivity: some View {
        let hidden = feed.entries.contains {
            !$0.runs.isEmpty && !islandProjectShown($0.projectID, options: effectiveTree, picked: nav.selectedProjects, scope: scope)
        }
        if hidden {
            Button("Show activity in all projects") {
                scope = .all
                nav.selectedProjects.removeAll()
            }
            .buttonStyle(.today(.small))
            .padding(.horizontal, 12)
        }
    }

    private func groupedByProject(
        _ entries: [IslandUpdateEntry],
        tree: [IslandProjectOption],
        treeByID: [String: IslandProjectOption]
    ) -> [IslandProjectGroup<IslandUpdateEntry>] {
        var buckets: [String: [IslandUpdateEntry]] = [:]
        var fallbackOrder: [String] = []
        var sampleByKey: [String: IslandUpdateEntry] = [:]
        for entry in entries {
            let key = IslandProjectOption.key(entry.projectID)
            if buckets[key] == nil {
                fallbackOrder.append(key)
                sampleByKey[key] = entry
            }
            buckets[key, default: []].append(entry)
        }
        let treeIndex = Dictionary(uniqueKeysWithValues: tree.enumerated().map { ($0.element.id, $0.offset) })
        let sortedKeys = fallbackOrder.sorted { lhs, rhs in
            let lUnlinked = lhs == TodayKinds.unfiled
            let rUnlinked = rhs == TodayKinds.unfiled
            if lUnlinked != rUnlinked { return !lUnlinked }
            let li = treeIndex[lhs] ?? Int.max
            let ri = treeIndex[rhs] ?? Int.max
            if li != ri { return li < ri }
            return (sampleByKey[lhs]?.projectName ?? lhs) < (sampleByKey[rhs]?.projectName ?? rhs)
        }
        return sortedKeys.compactMap { key -> IslandProjectGroup<IslandUpdateEntry>? in
            guard let items = buckets[key], !items.isEmpty else { return nil }
            let unlinked = key == TodayKinds.unfiled
            let option = treeByID[key] ?? projects.first { $0.id == key }
            let sample = sampleByKey[key]
            let rawName = option?.name ?? sample?.projectName ?? key
            return IslandProjectGroup(
                id: key,
                name: unlinked ? "Unlinked" : IslandProjectOption.short(rawName),
                tile: unlinked ? nil : (option?.tile ?? sample?.projectTile),
                route: unlinked ? nil : (option?.opens ?? .project(key)),
                stripe: unlinked ? .none : Stripe(option?.flag),
                items: items
            )
        }
    }

    private func groupedList(
        _ groups: [IslandProjectGroup<IslandUpdateEntry>],
        gotItByProject: [String: ButtonPresentation]
    ) -> some View {
        IslandGroupedList(groups: groups) { group in
            if let gotIt = gotItByProject[group.id], gotIt.enabled {
                Button {
                    pane.perform(gotIt)
                } label: {
                    Image(systemName: "checkmark.circle")
                        .font(sizes.font(.footnote, weight: .semibold))
                        .foregroundStyle(.inkSecond)
                        .frame(width: 22, height: 22)
                        .contentShape(Circle())
                }
                .buttonStyle(.plain)
                .help(gotIt.title)
                .accessibilityLabel("Mark \(group.name) updates read")
            }
        } row: { entry in
            updateRow(entry, showProjectInSubtitle: false)
        }
    }

    private func updateRow(_ entry: IslandUpdateEntry, showProjectInSubtitle: Bool) -> some View {
        let item = entry.item
        let run = entry.runs.first
        let key = IslandProjectOption.key(entry.projectID)
        let projectShort = key == TodayKinds.unfiled ? nil : entry.projectName.map(IslandProjectOption.short)
        let cleanSource = IslandUpdateEntry.sourceDetail(kindLabel: item.recordKind.label, source: item.source)
        let timestamp = [item.day, item.time].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " ")
        let subtitleParts = [
            showProjectInSubtitle ? projectShort : nil,
            item.recordKind.label,
            cleanSource,
            timestamp,
        ]
        .compactMap { $0 }
        .filter { !$0.isEmpty }
        let subtitle = subtitleParts.joined(separator: " · ")
        let caution: String? =
            if let closure = run?.closure {
                "✨ \((closure.reason?.trimmingCharacters(in: .whitespacesAndNewlines)).flatMap { $0.isEmpty ? nil : $0 } ?? "Looks finished")"
            } else if item.pill != nil {
                "Urgent"
            } else {
                nil
            }
        let tone: IslandTypeBadge.Tone = item.pill != nil ? .urgent : (entry.isUnread ? .accent : .neutral)
        let hasContextMenu =
            (key != TodayKinds.unfiled && nav.selectedProject != key)
            || entry.origin?.opens != nil
            || !item.links.isEmpty

        return IslandRow(
            title: item.text,
            line: subtitle.isEmpty ? nil : subtitle,
            cautionLine: caution,
            activity: run.map { "\($0.agentName), \($0.actionTitle), \($0.statusLabel)" },
            preview: run?.text,
            lines: 2,
            tap: .page,
            action: { nav.openDetail(.update(entry), from: .updates) }
        ) {
            IslandTypeBadge(symbol: item.recordKind.symbol, tone: tone)
                .overlay(alignment: .topTrailing) {
                    if entry.isUnread {
                        Circle()
                            .fill(TodayLook.ink.color)
                            .frame(width: 7, height: 7)
                            .overlay(Circle().stroke(.card, lineWidth: 1.5))
                            .offset(x: 2, y: -2)
                    }
                }
        } accessory: {
            if let link = item.links.first {
                IslandRowActionButton(symbol: Symbol.leaves.systemName, label: "Open in \(link.title)", role: .secondary) {
                    pane.openURL(link.url)
                }
            }
        }
        .modifier(
            UpdateRowContextMenuModifier(
                enabled: hasContextMenu,
                projectName: key != TodayKinds.unfiled && nav.selectedProject != key ? projectShort : nil,
                onFilterProject: {
                    withAnimation(.snappy) { nav.selectProject(key) }
                },
                openRoute: entry.origin?.opens,
                openLabel: entry.origin.map { "Open \($0.kind.label.lowercased())" },
                onOpenRoute: { route in
                    nav.openDetail(.route(route), from: .updates)
                },
                links: item.links,
                onOpenURL: { url in
                    pane.openURL(url)
                }
            ))
    }
}

private struct UpdateRowContextMenuModifier: ViewModifier {
    var enabled: Bool
    var projectName: String?
    var onFilterProject: () -> Void
    var openRoute: TodayRoute?
    var openLabel: String?
    var onOpenRoute: (TodayRoute) -> Void
    var links: [SourceLink]
    var onOpenURL: (String) -> Void

    func body(content: Content) -> some View {
        if enabled {
            content.contextMenu {
                if let projectName {
                    Button("Filter by \(projectName)", action: onFilterProject)
                }
                if let openRoute, let openLabel {
                    Button(openLabel) {
                        onOpenRoute(openRoute)
                    }
                }
                if (!links.isEmpty) && (projectName != nil || openRoute != nil) {
                    Divider()
                }
                ForEach(links) { link in
                    Button("Open in \(link.title)") {
                        onOpenURL(link.url)
                    }
                }
            }
        } else {
            content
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
