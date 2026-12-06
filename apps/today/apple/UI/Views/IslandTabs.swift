import SubstrateUI
import SwiftUI
import TodayCore

// The island's tabs (proposal 112), each made of IslandKit + RecordKit
// parts: a head, one compact project menu where the tab is about projects,
// then folding sections of typed record rows on cards.

/// The tab the island has chosen, drawn in one column.
struct IslandTabsView: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    var app: TodayPresentation
    var tab: IslandTab
    @Binding var scope: IslandScope
    var isSyncing = false
    var addsWindowControlsRoom = true
    var addsTopEdgeFade = true

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: sizes.gap * 1.5) {
                switch tab {
                case .now:
                    IslandNowTab(app: app, scope: $scope, isSyncing: isSyncing)
                case .tasks:
                    let tasksPage: OpenTasksPage? =
                        if let precomputed = app.island.tasksPage {
                            precomputed
                        } else if case let .openTasks(fallback) = app.page(.openTasks) {
                            fallback
                        } else {
                            nil
                        }
                    if let tasksPage {
                        IslandTasksTab(app: app, page: tasksPage, projects: app.island.taskProjects, scope: $scope, isSyncing: isSyncing)
                    }
                case .updates:
                    let updatesPage: UpdatesPage? =
                        if let precomputed = app.island.updatesPage {
                            precomputed
                        } else if case let .updates(fallback) = app.page(.updates) {
                            fallback
                        } else {
                            nil
                        }
                    if let updatesPage {
                        IslandUpdatesTab(
                            page: updatesPage,
                            feed: app.island.updates,
                            projects: app.island.updateProjects,
                            scope: $scope,
                            projectTree: app.island.updateProjectTree,
                            isLoading: app.island.isLoading,
                            isSyncing: isSyncing
                        )
                    }
                }
            }
            .padding(.horizontal, sizes.side)
            .padding(.top, sizes.columnTop)
            .frame(maxWidth: 760)
            .frame(maxWidth: .infinity)
        }
        #if os(iOS)
        .refreshable {
            pane.send(.refresh)
            try? await Task.sleep(for: .milliseconds(450))
        }
        #endif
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
func islandProjectShown(_ id: String, byID: [String: IslandProjectOption], picked: Set<String>, scope: IslandScope) -> Bool {
    let key = IslandProjectOption.key(id)
    if !picked.isEmpty { return picked.contains(key) }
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

/// Convenience overload when the caller has an array instead of a prebuilt dictionary.
func islandProjectShown(_ id: String, options: [IslandProjectOption], picked: Set<String>, scope: IslandScope) -> Bool {
    islandProjectShown(
        id,
        byID: Dictionary(options.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first }),
        picked: picked,
        scope: scope)
}

// MARK: - Filter Models & Shared Filters Sheet

/// Shared filtering computation consumed by both `IslandTasksTab` and `IslandFiltersSheet`.
@MainActor struct IslandTasksFilterModel {
    var app: TodayPresentation
    var page: OpenTasksPage
    var projects: [IslandProjectOption]
    var nav: IslandNav
    var scope: IslandScope

    var tree: [IslandProjectOption] {
        app.island.projectTree.isEmpty ? projects : app.island.projectTree
    }

    var treeByID: [String: IslandProjectOption] {
        Dictionary(tree.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
    }

    var children: [String: [String]] {
        IslandProjectTreeHelper.childrenByParent(in: tree)
    }

    var compactProjects: [IslandCompactProjectChip] {
        IslandProjectTreeHelper.compactSelectedChips(
            selected: nav.selectedProjects,
            tree: tree,
            fallback: projects,
            children: children
        )
    }

    var filterProjectID: String? {
        nav.selectedProject.flatMap { $0 == TodayKinds.unfiled || $0 == OpenTasksPage.noProject ? nil : $0 }
    }

    var hasNonModeHeaderFilters: Bool {
        !nav.selectedProjects.isEmpty
            || scope != .all
            || !nav.tasksFlagFilters.isEmpty
            || nav.sourceFilter != nil
    }

    var activeCount: Int {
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
        if nav.sourceFilter != nil { count += 1 }
        return count
    }

    var waitingIDs: Set<String> {
        if app.island.tasksPage != nil || !app.island.waitingTaskIDs.isEmpty {
            return app.island.waitingTaskIDs
        }
        guard case let .notWithYou(away) = app.page(.notWithYou) else { return [] }
        return Set(away.waiting.map(\.id) + away.sessions.flatMap { $0.tasks.map(\.id) })
    }

    var availableSources: [RecordKind] {
        Set(page.everything.flatMap(\.rows).compactMap(\.originKind))
            .sorted { $0.label < $1.label }
    }

    var hasPrioritySuggestions: Bool {
        if app.island.tasksPage != nil || app.island.hasPrioritySuggestions {
            return app.island.hasPrioritySuggestions
        }
        if case let .priorities(p) = app.page(.priorities) {
            return !p.suggested.isEmpty || p.entries.contains { $0.flag.open }
        }
        return false
    }

    struct Counts {
        var open: Int
        var suggested: Int
        var waiting: Int
        var total: Int
        var groups: [OpenTasksPage.Group]
        var waitingSessions: [AgentSession]
    }

    func computeCounts() -> Counts {
        let byID = treeByID
        let inProject = page.everything.filter {
            islandProjectShown($0.id, byID: byID, picked: nav.selectedProjects, scope: scope)
        }
        let waiting = waitingIDs
        let matchingNonMode = inProject.flatMap(\.rows).filter { matchesNonModeFilters($0) }
        let openCount = matchingNonMode.filter { !$0.suggested }.count
        let suggestedCount = matchingNonMode.filter(\.suggested).count
        let activeSessions: [AgentSession] =
            if nav.tasksFlagFilters.isEmpty && (nav.sourceFilter == nil || nav.sourceFilter == .agentRun) {
                app.island.sessions.filter { session in
                    guard !session.putAway && session.state != .finished else { return false }
                    let projectID = app.island.sessionProjects[session.id]?.id ?? TodayKinds.unfiled
                    return islandProjectShown(projectID, byID: byID, picked: nav.selectedProjects, scope: scope)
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
        return Counts(
            open: openCount,
            suggested: suggestedCount,
            waiting: waitingCount,
            total: total,
            groups: groups,
            waitingSessions: waitingSessions
        )
    }

    func subtitle(counts: Counts) -> String {
        if !hasNonModeHeaderFilters, nav.tasksMode == .open {
            var parts = ["\(counts.open) open"]
            if counts.suggested > 0 { parts.append("\(counts.suggested) suggested") }
            if counts.waiting > 0 { parts.append("\(counts.waiting) waiting") }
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
        var parts = ["\(counts.total) \(modeWord)", scopeLabel]
        if nav.tasksFlagFilters == Set(IslandTaskFlagFilter.allCases) {
            parts.append("any flag")
        } else if !nav.tasksFlagFilters.isEmpty {
            let names = IslandTaskFlagFilter.allCases
                .filter { nav.tasksFlagFilters.contains($0) }
                .map { $0.title.lowercased() }
            parts.append(names.joined(separator: ", "))
        }
        if let source = nav.sourceFilter {
            parts.append(source.label.lowercased())
        }
        return parts.joined(separator: " · ")
    }

    func matchesNonModeFilters(_ row: OpenTasksPage.Row) -> Bool {
        if !nav.tasksFlagFilters.isEmpty,
            !nav.tasksFlagFilters.contains(where: { matchesFlagFilter(row, filter: $0) })
        {
            return false
        }
        if let kind = nav.sourceFilter, row.originKind != kind { return false }
        return true
    }

    func keeps(_ row: OpenTasksPage.Row, waiting: Set<String>) -> Bool {
        switch nav.tasksMode {
        case .open: if row.suggested { return false }
        case .suggested: if !row.suggested { return false }
        case .waiting: if row.suggested || !waiting.contains(row.id) { return false }
        }
        return matchesNonModeFilters(row)
    }

    func matchesFlagFilter(_ row: OpenTasksPage.Row, filter: IslandTaskFlagFilter) -> Bool {
        switch filter {
        case .urgent: row.pill != nil
        case .high: row.pill == nil && row.stripe.flag == .high
        case .medium: row.pill == nil && row.stripe.flag == .medium
        case .low: row.pill == nil && row.stripe.flag == .low
        }
    }

    static func reset(nav: IslandNav, scope: Binding<IslandScope>) {
        nav.tasksMode = .open
        nav.selectedProjects.removeAll()
        scope.wrappedValue = .all
        nav.tasksFlagFilters.removeAll()
        nav.tasksGroupBy = .project
        nav.sourceFilter = nil
    }
}

/// Shared filtering computation consumed by both `IslandUpdatesTab` and `IslandFiltersSheet`.
@MainActor struct IslandUpdatesFilterModel {
    var page: UpdatesPage
    var feed: IslandUpdateFeed
    var projects: [IslandProjectOption]
    var projectTree: [IslandProjectOption]
    var nav: IslandNav
    var scope: IslandScope

    var effectiveTree: [IslandProjectOption] {
        projectTree.isEmpty ? projects : projectTree
    }

    var treeByID: [String: IslandProjectOption] {
        Dictionary(effectiveTree.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
    }

    var children: [String: [String]] {
        IslandProjectTreeHelper.childrenByParent(in: effectiveTree)
    }

    var compactProjects: [IslandCompactProjectChip] {
        IslandProjectTreeHelper.compactSelectedChips(
            selected: nav.selectedProjects,
            tree: effectiveTree,
            fallback: projects,
            children: children
        )
    }

    var hasNonGroupingFilters: Bool {
        nav.updatesUnreadOnly
            || !nav.selectedProjects.isEmpty
            || scope != .all
            || nav.sourceFilter != nil
    }

    var activeCount: Int {
        var count = 0
        if nav.updatesUnreadOnly { count += 1 }
        if !nav.selectedProjects.isEmpty {
            count += compactProjects.count
        } else if scope != .all {
            count += 1
        }
        if nav.updatesGroupBy != .project { count += 1 }
        if nav.sourceFilter != nil { count += 1 }
        return count
    }

    var availableSources: [RecordKind] {
        Set(feed.entries.compactMap(\.originKind))
            .sorted { $0.label < $1.label }
    }

    var entryCountsByProject: [String: Int] {
        feed.entries.reduce(into: [String: Int]()) { map, entry in
            map[IslandProjectOption.key(entry.projectID), default: 0] += 1
        }
    }

    func matchesProjectAndSource(_ entry: IslandUpdateEntry, byID: [String: IslandProjectOption]) -> Bool {
        islandProjectShown(entry.projectID, byID: byID, picked: nav.selectedProjects, scope: scope)
            && (nav.sourceFilter == nil || entry.originKind == nav.sourceFilter)
    }

    func matchesProjectAndSource(_ entry: IslandUpdateEntry) -> Bool {
        matchesProjectAndSource(entry, byID: treeByID)
    }

    struct Counts {
        var newItems: [IslandUpdateEntry]
        var earlierItems: [IslandUpdateEntry]
        var running: Int
        var gotItByProject: [String: ButtonPresentation]
    }

    func computeCounts() -> Counts {
        let byID = treeByID
        let matchingNew = feed.newEntries.filter { matchesProjectAndSource($0, byID: byID) }
        let matchingEarlier = feed.earlierEntries.filter { matchesProjectAndSource($0, byID: byID) }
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
        return Counts(newItems: newItems, earlierItems: earlierItems, running: running, gotItByProject: gotItByProject)
    }

    func subtitle(running: Int, newCount: Int, earlierCount: Int) -> String? {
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
        if let source = nav.sourceFilter {
            parts.append(source.label.lowercased())
        }
        return parts.joined(separator: " · ")
    }

    static func reset(nav: IslandNav, scope: Binding<IslandScope>) {
        nav.updatesUnreadOnly = false
        nav.selectedProjects.removeAll()
        scope.wrappedValue = .all
        nav.updatesGroupBy = .project
        nav.sourceFilter = nil
    }
}

/// Unified filter model shared across Now, Tasks, Updates, `IslandGlobalActiveFilterBar`, and `IslandFiltersSheet`.
@MainActor struct IslandGlobalFilterModel {
    var app: TodayPresentation
    var nav: IslandNav
    var scope: IslandScope

    var tasksPage: OpenTasksPage? {
        if let precomputed = app.island.tasksPage {
            return precomputed
        }
        if case let .openTasks(fallback) = app.page(.openTasks) {
            return fallback
        }
        return nil
    }

    var updatesPage: UpdatesPage? {
        if let precomputed = app.island.updatesPage {
            return precomputed
        }
        if case let .updates(fallback) = app.page(.updates) {
            return fallback
        }
        return nil
    }

    var tree: [IslandProjectOption] {
        var seen = Set<String>()
        var merged: [IslandProjectOption] = []
        let candidates =
            app.island.projectTree
            + app.island.updateProjectTree
            + app.island.activeProjectTree
            + app.island.taskProjects
            + app.island.updateProjects
        for option in candidates where seen.insert(option.id).inserted {
            merged.append(option)
        }
        return merged
    }

    var treeByID: [String: IslandProjectOption] {
        Dictionary(tree.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
    }

    var children: [String: [String]] {
        IslandProjectTreeHelper.childrenByParent(in: tree)
    }

    var compactProjects: [IslandCompactProjectChip] {
        IslandProjectTreeHelper.compactSelectedChips(
            selected: nav.selectedProjects,
            tree: tree,
            fallback: app.island.taskProjects + app.island.updateProjects,
            children: children
        )
    }

    var availableSources: [RecordKind] {
        var kinds = Set<RecordKind>()
        kinds.formUnion(app.island.now.needsYou.compactMap(\.originKind))
        if let tasksPage {
            kinds.formUnion(tasksPage.everything.flatMap(\.rows).compactMap(\.originKind))
        }
        kinds.formUnion(app.island.updates.entries.compactMap(\.originKind))
        return kinds.sorted { $0.label < $1.label }
    }

    var activeCount: Int {
        var count = 0
        if !nav.selectedProjects.isEmpty {
            count += compactProjects.count
        } else if scope != .all {
            count += 1
        }
        if nav.sourceFilter != nil { count += 1 }
        if nav.tasksMode != .open { count += 1 }
        if nav.tasksFlagFilters == Set(IslandTaskFlagFilter.allCases) {
            count += 1
        } else {
            count += nav.tasksFlagFilters.count
        }
        if nav.updatesUnreadOnly { count += 1 }
        if nav.tasksGroupBy != .project { count += 1 }
        if nav.updatesGroupBy != .project { count += 1 }
        return count
    }

    var hasNowFilters: Bool {
        !nav.selectedProjects.isEmpty
            || scope != .all
            || nav.sourceFilter != nil
            || !nav.tasksFlagFilters.isEmpty
    }

    var hasPrioritySuggestions: Bool {
        if app.island.tasksPage != nil || app.island.hasPrioritySuggestions {
            return app.island.hasPrioritySuggestions
        }
        if case let .priorities(p) = app.page(.priorities) {
            return !p.suggested.isEmpty || p.entries.contains { $0.flag.open }
        }
        return false
    }

    func matchesProjectScope(projectID: String?) -> Bool {
        if nav.selectedProjects.isEmpty && scope == .all { return true }
        return islandProjectShown(projectID ?? TodayKinds.unfiled, byID: treeByID, picked: nav.selectedProjects, scope: scope)
    }

    func matchesNeedsYou(_ item: IslandNeedsYouItem) -> Bool {
        let projectID: String =
            if let explicit = item.project?.id {
                explicit
            } else if case let .route(.project(listID)) = item.target {
                listID
            } else {
                TodayKinds.unfiled
            }
        guard islandProjectShown(projectID, byID: treeByID, picked: nav.selectedProjects, scope: scope) else {
            return false
        }
        if let source = nav.sourceFilter, item.originKind != source {
            return false
        }
        if !nav.tasksFlagFilters.isEmpty,
            !nav.tasksFlagFilters.contains(where: { matchesFlag(item, filter: $0) })
        {
            return false
        }
        return true
    }

    func matchesFlag(_ item: IslandNeedsYouItem, filter: IslandTaskFlagFilter) -> Bool {
        let urgent = item.isUrgent || item.kind == .urgentTask
        switch filter {
        case .urgent: return urgent
        case .high: return !urgent && item.flag == .high
        case .medium: return !urgent && item.flag == .medium
        case .low: return !urgent && item.flag == .low
        }
    }

    func matchesRunningSession(_ session: AgentSession) -> Bool {
        guard nav.tasksFlagFilters.isEmpty else { return false }
        if let source = nav.sourceFilter, source != .agentRun { return false }
        let projectID = app.island.sessionProjects[session.id]?.id ?? TodayKinds.unfiled
        return islandProjectShown(projectID, byID: treeByID, picked: nav.selectedProjects, scope: scope)
    }

    static func reset(nav: IslandNav, scope: Binding<IslandScope>) {
        nav.selectedProjects.removeAll()
        scope.wrappedValue = .all
        nav.sourceFilter = nil
        nav.tasksMode = .open
        nav.tasksFlagFilters.removeAll()
        nav.tasksGroupBy = .project
        nav.updatesUnreadOnly = false
        nav.updatesGroupBy = .project
    }
}

/// Compact global active filter strip anchored above the Island columns whenever any filter is active.
struct IslandGlobalActiveFilterBar: View {
    @Environment(\.sizes) private var sizes
    @Environment(IslandNav.self) private var envNav: IslandNav?
    @State private var fallbackNav = IslandNav()

    var app: TodayPresentation
    @Binding var scope: IslandScope

    private var nav: IslandNav { envNav ?? fallbackNav }

    var body: some View {
        let model = IslandGlobalFilterModel(app: app, nav: nav, scope: scope)
        let activeCount = model.activeCount
        if activeCount > 0 {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 6) {
                    Button {
                        nav.openFilters()
                    } label: {
                        IslandControlPill(
                            title: "Filters",
                            count: activeCount,
                            highlighted: true
                        ) {
                            Image(systemName: "line.3.horizontal.decrease")
                                .font(sizes.font(.caption, weight: .semibold))
                                .foregroundStyle(.onAction)
                        }
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Filters")

                    if nav.selectedProjects.isEmpty, scope != .all {
                        IslandFilterChip(title: scope.label) {
                            Image(systemName: scope.symbol)
                                .font(sizes.font(.caption, weight: .semibold))
                                .foregroundStyle(.inkSecond)
                        } remove: {
                            withAnimation(Island.motion) { scope = .all }
                        }
                    }

                    ForEach(model.compactProjects) { chip in
                        IslandFilterChip(title: chip.title) {
                            if let tile = chip.tile {
                                TileView(tile: tile, size: .chip)
                            }
                        } remove: {
                            withAnimation(Island.motion) {
                                nav.selectedProjects.subtract(chip.removedIDs)
                            }
                        }
                    }

                    if let kind = nav.sourceFilter {
                        IslandFilterChip(title: "Source: \(kind.label)") {
                            withAnimation(Island.motion) { nav.sourceFilter = nil }
                        }
                    }

                    if nav.tasksMode != .open {
                        IslandFilterChip(title: "Tasks: \(nav.tasksMode.title)") {
                            withAnimation(Island.motion) { nav.tasksMode = .open }
                        }
                    }

                    if nav.tasksFlagFilters == Set(IslandTaskFlagFilter.allCases) {
                        IslandFilterChip(title: "Any flag") {
                            Image(systemName: "flag.fill")
                                .font(sizes.font(.caption, weight: .semibold))
                                .foregroundStyle(.cautionWords)
                        } remove: {
                            withAnimation(Island.motion) { nav.tasksFlagFilters.removeAll() }
                        }
                    } else {
                        ForEach(IslandTaskFlagFilter.allCases.filter { nav.tasksFlagFilters.contains($0) }) { flagFilter in
                            IslandFilterChip(title: flagFilter.title) {
                                IslandFlagSwatch(filter: flagFilter)
                            } remove: {
                                withAnimation(Island.motion) { _ = nav.tasksFlagFilters.remove(flagFilter) }
                            }
                        }
                    }

                    if nav.updatesUnreadOnly {
                        IslandFilterChip(title: "Updates: Unread") {
                            withAnimation(Island.motion) { nav.updatesUnreadOnly = false }
                        }
                    }

                    if nav.tasksGroupBy != .project {
                        IslandFilterChip(title: "Tasks: \(nav.tasksGroupBy.title)") {
                            withAnimation(Island.motion) { nav.tasksGroupBy = .project }
                        }
                    }

                    if nav.updatesGroupBy != .project {
                        IslandFilterChip(title: "Updates: \(nav.updatesGroupBy.title)") {
                            withAnimation(Island.motion) { nav.updatesGroupBy = .project }
                        }
                    }

                    if !nav.isFiltersOpen {
                        Button {
                            withAnimation(Island.motion) {
                                IslandGlobalFilterModel.reset(nav: nav, scope: $scope)
                            }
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
                .padding(.horizontal, sizes.side)
                .padding(.top, 4)
                .padding(.bottom, 6)
            }
        }
    }
}

/// Single global `.filters` panel rendered inside `IslandSheetFrame`.
/// Updates Now, Tasks, and Updates live and pushes `.projectPicker(.multi)` when choosing projects.
struct IslandFiltersSheet: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    @Environment(IslandNav.self) private var envNav: IslandNav?
    @State private var fallbackNav = IslandNav()

    var app: TodayPresentation
    @Binding var scope: IslandScope
    var canGoBack = false
    var presentation: IslandSheetPresentation = .popup
    var availableHeight: CGFloat? = nil
    var back: (() -> Void)? = nil
    var close: () -> Void

    private var nav: IslandNav { envNav ?? fallbackNav }

    var body: some View {
        let model = IslandGlobalFilterModel(app: app, nav: nav, scope: scope)
        let needsYouCount = app.island.now.needsYou.filter { model.matchesNeedsYou($0) }.count
        let tasksCounts = model.tasksPage.map {
            IslandTasksFilterModel(app: app, page: $0, projects: app.island.taskProjects, nav: nav, scope: scope).computeCounts()
        }
        let updatesInfo: (counts: IslandUpdatesFilterModel.Counts, allCount: Int, unreadCount: Int)? =
            if let updatesPage = model.updatesPage {
                {
                    let updatesModel = IslandUpdatesFilterModel(
                        page: updatesPage,
                        feed: app.island.updates,
                        projects: app.island.updateProjects,
                        projectTree: app.island.updateProjectTree,
                        nav: nav,
                        scope: scope
                    )
                    let byID = updatesModel.treeByID
                    let counts = updatesModel.computeCounts()
                    let allCount =
                        updatesModel.feed.newEntries.filter { updatesModel.matchesProjectAndSource($0, byID: byID) }.count
                        + updatesModel.feed.earlierEntries.filter { updatesModel.matchesProjectAndSource($0, byID: byID) }.count
                    let unreadCount = updatesModel.feed.newEntries.filter { updatesModel.matchesProjectAndSource($0, byID: byID) }.count
                    return (counts, allCount, unreadCount)
                }()
            } else {
                nil
            }

        let summaryParts: [String] = [
            "\(needsYouCount) needs you",
            tasksCounts.map { "\($0.total) \(nav.tasksMode == .suggested ? "suggested" : nav.tasksMode == .waiting ? "waiting" : "open")" },
            updatesInfo.map {
                let count = nav.updatesUnreadOnly ? $0.counts.newItems.count : ($0.counts.newItems.count + $0.counts.earlierItems.count)
                return "\(count) updates"
            },
        ]
        .compactMap { $0 }

        sheetShell(
            title: "All pages",
            subtitle: summaryParts.joined(separator: " · "),
            activeCount: model.activeCount
        ) {
            IslandGlobalFilterModel.reset(nav: nav, scope: $scope)
        } content: {
            projectsSection(
                tree: model.tree,
                compactProjects: model.compactProjects,
                itemTitle: "All items",
                hasPrioritySuggestions: model.hasPrioritySuggestions,
                countForOption: nil
            )

            if !model.availableSources.isEmpty {
                VStack(alignment: .leading, spacing: 7) {
                    sectionTitle("Source")
                    WrapLayout(spacing: 6) {
                        IslandFilterPill(title: "All", active: nav.sourceFilter == nil) {
                            withAnimation(Island.motion) { nav.sourceFilter = nil }
                        }
                        ForEach(model.availableSources, id: \.self) { kind in
                            IslandFilterPill(title: kind.label, active: nav.sourceFilter == kind) {
                                Image(systemName: kind.symbol)
                                    .font(.system(size: 10, weight: .semibold))
                            } action: {
                                withAnimation(Island.motion) {
                                    nav.sourceFilter = nav.sourceFilter == kind ? nil : kind
                                }
                            }
                        }
                    }
                }
            }

            VStack(alignment: .leading, spacing: 7) {
                let allSelected = nav.tasksFlagFilters == Set(IslandTaskFlagFilter.allCases)
                HStack {
                    sectionTitle("Priority (Needs you & Tasks)")
                    Spacer()
                    Button(allSelected ? "Clear" : "All flagged") {
                        withAnimation(Island.motion) {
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
                            withAnimation(Island.motion) {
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

            if let tasksCounts {
                VStack(alignment: .leading, spacing: 7) {
                    sectionTitle("Tasks")
                    WrapLayout(spacing: 6) {
                        taskStatusPill(.open, title: "Open", count: tasksCounts.open)
                        taskStatusPill(.suggested, title: "Suggested", count: tasksCounts.suggested)
                        taskStatusPill(.waiting, title: "Waiting", count: tasksCounts.waiting)
                    }
                }
            }

            if let updatesInfo {
                VStack(alignment: .leading, spacing: 7) {
                    sectionTitle("Updates")
                    WrapLayout(spacing: 6) {
                        IslandFilterPill(title: "All", count: updatesInfo.allCount, active: !nav.updatesUnreadOnly) {
                            withAnimation(Island.motion) { nav.updatesUnreadOnly = false }
                        }
                        IslandFilterPill(title: "Unread", count: updatesInfo.unreadCount, active: nav.updatesUnreadOnly) {
                            withAnimation(Island.motion) { nav.updatesUnreadOnly = true }
                        }
                    }
                }
            }

            VStack(alignment: .leading, spacing: 7) {
                sectionTitle("Group by")
                if tasksCounts != nil {
                    WrapLayout(spacing: 6) {
                        ForEach([IslandTasksGrouping.project, .priority, .flat], id: \.self) { grouping in
                            IslandFilterPill(title: "Tasks: \(grouping.title)", active: nav.tasksGroupBy == grouping) {
                                withAnimation(Island.motion) { nav.tasksGroupBy = grouping }
                            }
                        }
                    }
                }
                if updatesInfo != nil {
                    WrapLayout(spacing: 6) {
                        ForEach([IslandUpdatesGrouping.project, .time], id: \.self) { grouping in
                            IslandFilterPill(title: "Updates: \(grouping.title)", active: nav.updatesGroupBy == grouping) {
                                withAnimation(Island.motion) { nav.updatesGroupBy = grouping }
                            }
                        }
                    }
                }
            }
        }
    }

    private func sheetShell<BodyContent: View>(
        title: String,
        subtitle: String?,
        activeCount: Int,
        reset: @escaping () -> Void,
        @ViewBuilder content: @escaping () -> BodyContent
    ) -> some View {
        IslandSheetFrame(
            eyebrow: "Filters",
            title: title,
            subtitle: subtitle,
            canGoBack: canGoBack,
            presentation: presentation,
            bodyMode: .fitted(),
            availableHeight: availableHeight,
            hasBottom: true,
            back: back,
            close: close,
            lead: {
                IslandTypeBadge(symbol: "line.3.horizontal.decrease", tone: .neutral, size: 32)
            },
            headerTrailing: { EmptyView() },
            headerAction: { EmptyView() },
            bodyContent: {
                VStack(alignment: .leading, spacing: 14) {
                    content()
                }
                .padding(.horizontal, 18)
                .padding(.vertical, 14)
            },
            bottomContent: {
                HStack(spacing: 10) {
                    if activeCount > 0 {
                        Button("Reset") {
                            withAnimation(Island.motion) {
                                reset()
                            }
                        }
                        .buttonStyle(.plain)
                        .font(sizes.text.footnote.weight(.semibold))
                        .foregroundStyle(.inkSecond)
                    }
                    Spacer(minLength: 8)
                    Button("Done", action: close)
                        .buttonStyle(.today(.small))
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 10)
            }
        )
    }

    @ViewBuilder private func projectsSection(
        tree: [IslandProjectOption],
        compactProjects: [IslandCompactProjectChip],
        itemTitle: String,
        hasPrioritySuggestions: Bool,
        countForOption: (@MainActor (IslandProjectOption, [String: IslandProjectOption], [String: [String]]) -> Int)?
    ) -> some View {
        let hasClosed = tree.contains { !$0.active && $0.id != TodayKinds.unfiled }
        let presets: [IslandScope] = hasClosed ? [.all, .important, .noProject, .closed] : [.all, .important, .noProject]
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
        let selectionLabel: String =
            if compactProjects.isEmpty {
                scope.label
            } else if compactProjects.count == 1, let single = compactProjects.first {
                single.title
            } else {
                "\(compactProjects.count) projects selected"
            }

        VStack(alignment: .leading, spacing: 8) {
            HStack {
                sectionTitle("Projects")
                Spacer()
                Button {
                    nav.pushSheet(.detail(.route(.priorities)))
                } label: {
                    HStack(spacing: 4) {
                        Image(systemName: hasPrioritySuggestions ? "flag.badge.ellipsis" : "flag")
                            .font(.system(size: 10, weight: .semibold))
                        Text("Priorities")
                    }
                }
                .buttonStyle(.plain)
                .font(sizes.font(.caption, weight: .semibold))
                .foregroundStyle(hasPrioritySuggestions ? TodayLook.action.color : .inkSecond)
                .accessibilityLabel("Project priorities")
            }
            WrapLayout(spacing: 6) {
                ForEach(presets, id: \.self) { preset in
                    let active = nav.selectedProjects.isEmpty && scope == preset
                    IslandFilterPill(title: preset.shortLabel, active: active) {
                        Image(systemName: preset.symbol)
                            .font(.system(size: 11, weight: .semibold))
                    } action: {
                        withAnimation(Island.motion) {
                            scope = preset
                            nav.selectedProjects.removeAll()
                        }
                    }
                }
            }

            Button {
                nav.presentProjectPicker(
                    IslandProjectPickerRequest(
                        title: "Choose projects",
                        itemTitle: itemTitle,
                        projectTree: tree,
                        mode: .multi(
                            selected: { nav.selectedProjects },
                            countForOption: countForOption,
                            onToggle: { updated in
                                nav.selectedProjects = updated
                            }
                        )
                    ),
                    push: true
                )
            } label: {
                HStack(spacing: 10) {
                    Image(systemName: "folder")
                        .font(sizes.text.footnote.weight(.medium))
                        .foregroundStyle(.inkSecond)
                        .frame(width: 20, height: 20)
                    Text(selectionLabel)
                        .font(sizes.text.footnote.weight(.semibold))
                        .foregroundStyle(.ink)
                        .lineLimit(1)
                    Spacer(minLength: 4)
                    Text(compactProjects.isEmpty ? "Choose" : "Edit")
                        .font(sizes.font(.caption, weight: .semibold))
                        .foregroundStyle(.inkSecond)
                    Image(systemName: "chevron.right")
                        .font(sizes.font(.caption2, weight: .bold))
                        .foregroundStyle(.inkQuiet)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(TodayLook.fillQuiet.color.opacity(0.65), in: shape)
                .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
                .contentShape(shape)
            }
            .buttonStyle(.plain)

            if !compactProjects.isEmpty {
                WrapLayout(spacing: 6) {
                    ForEach(compactProjects) { chip in
                        IslandFilterChip(title: chip.title) {
                            if let tile = chip.tile {
                                TileView(tile: tile, size: .chip)
                            }
                        } remove: {
                            withAnimation(Island.motion) {
                                nav.selectedProjects.subtract(chip.removedIDs)
                            }
                        }
                    }
                }
            }
        }
    }

    private func taskStatusPill(_ mode: IslandTasksMode, title: String, count: Int) -> some View {
        IslandFilterPill(title: title, count: count, active: nav.tasksMode == mode) {
            withAnimation(Island.motion) { nav.tasksMode = mode }
        }
    }

    private func sectionTitle(_ title: String) -> some View {
        Text(title)
            .font(sizes.font(.caption, weight: .semibold))
            .foregroundStyle(.inkSecond)
    }
}

// MARK: - Tasks

/// Every open task: a unified head with `+` Add Task, global filters managed from the bar,
/// and collapsible `IslandSection` task groups on `IslandGroupedList` with `FlagStripe`.
struct IslandTasksTab: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(IslandNav.self) private var envNav: IslandNav?
    @State private var fallbackNav = IslandNav()
    private var nav: IslandNav { envNav ?? fallbackNav }
    var app: TodayPresentation
    var page: OpenTasksPage
    var projects: [IslandProjectOption]
    @Binding var scope: IslandScope
    var isSyncing = false

    var body: some View {
        let model = IslandTasksFilterModel(app: app, page: page, projects: projects, nav: nav, scope: scope)
        let counts = model.computeCounts()

        IslandHeader(
            title: "Tasks",
            line: model.subtitle(counts: counts),
            isSyncing: isSyncing
        ) {
            IslandIconButton(symbol: "plus", label: "Add a task", on: nav.sheet == .command(.add)) {
                nav.openCommand(mode: .add, projectID: model.filterProjectID)
            }
            .help("Add task (⌘N)")
        }

        taskGroups(counts.groups, tree: model.tree, waiting: model.waitingIDs)
        if !counts.waitingSessions.isEmpty {
            let sessionGroups = IslandProjectGroup.group(counts.waitingSessions, preserveItemOrder: true) {
                app.island.sessionProjects[$0.id]
            }
            IslandSection(id: "tasks:waiting-sessions", title: "Coding sessions", count: "\(counts.waitingSessions.count)") {
                IslandGroupedList(groups: sessionGroups) { sessionRow($0) }
            }
        }
        if counts.groups.isEmpty && counts.waitingSessions.isEmpty {
            emptyState(activeCount: model.activeCount)
        }
    }

    private func resetFilters() {
        IslandGlobalFilterModel.reset(nav: nav, scope: $scope)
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
            if app.island.isLoading && activeCount == 0 {
                HStack(spacing: 8) {
                    ProgressView().controlSize(.small)
                    Text("Loading tasks…")
                        .font(sizes.text.body)
                        .foregroundStyle(.inkSecond)
                }
            } else {
                Text(emptyLine)
                    .font(sizes.text.body)
                    .foregroundStyle(.inkSecond)
                if activeCount > 0 {
                    Button("Clear filters") {
                        withAnimation(Island.motion) {
                            resetFilters()
                        }
                    }
                    .buttonStyle(.today(.small))
                }
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .islandCard()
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
            let treeIndex = Dictionary(tree.enumerated().map { ($0.element.id, $0.offset) }, uniquingKeysWith: { first, _ in first })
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
                let rowCount = groups.reduce(0) { $0 + $1.rows.count }
                IslandSection(id: "tasks:list:\(nav.tasksMode.rawValue)", title: nav.tasksMode.title, count: "\(rowCount)") {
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
                IslandSection(id: "tasks:list:\(nav.tasksMode.rawValue)", title: nav.tasksMode.title, count: "\(rows.count)") {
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

/// What came in: typed records grouped via `IslandGroupedList` or flat chronological `IslandList`,
/// paired with the shared `Filters` bar opening `.filters(.updates)` inside `IslandSheetFrame`.
struct IslandUpdatesTab: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(IslandNav.self) private var envNav: IslandNav?
    @State private var fallbackNav = IslandNav()
    private var nav: IslandNav { envNav ?? fallbackNav }
    var page: UpdatesPage
    var feed: IslandUpdateFeed
    var projects: [IslandProjectOption]
    @Binding var scope: IslandScope
    var projectTree: [IslandProjectOption] = []
    var isLoading = false
    var isSyncing = false

    var body: some View {
        let model = IslandUpdatesFilterModel(
            page: page,
            feed: feed,
            projects: projects,
            projectTree: projectTree,
            nav: nav,
            scope: scope
        )
        let counts = model.computeCounts()

        IslandHeader(
            title: "Updates",
            line: model.subtitle(
                running: counts.running,
                newCount: counts.newItems.count,
                earlierCount: counts.earlierItems.count
            ),
            isSyncing: isSyncing
        ) {
            if let gotIt = page.gotIt {
                IslandIconButton(
                    symbol: "checkmark",
                    label: "Mark all read",
                    disabled: !gotIt.enabled
                ) {
                    pane.perform(gotIt)
                }
                .help("Mark all read")
            }
        }

        switch nav.updatesGroupBy {
        case .project:
            let newGroups = groupedByProject(counts.newItems, tree: model.effectiveTree, treeByID: model.treeByID)
            let earlierGroups = groupedByProject(counts.earlierItems, tree: model.effectiveTree, treeByID: model.treeByID)
            if !newGroups.isEmpty {
                IslandSection(id: "updates:new", title: "New", count: "\(counts.newItems.count)") {
                    groupedList(newGroups, gotItByProject: counts.gotItByProject)
                }
            }
            if !earlierGroups.isEmpty {
                IslandSection(id: "updates:earlier", title: "Earlier", count: "\(counts.earlierItems.count)", startsFolded: !newGroups.isEmpty) {
                    groupedList(earlierGroups, gotItByProject: [:])
                }
            }
            if newGroups.isEmpty && earlierGroups.isEmpty {
                emptyState(activeCount: model.activeCount)
            }
        case .time:
            if !counts.newItems.isEmpty {
                IslandSection(id: "updates:new", title: "New", count: "\(counts.newItems.count)") {
                    IslandList(items: counts.newItems) { entry in updateRow(entry, showProjectInSubtitle: true) }
                }
            }
            if !counts.earlierItems.isEmpty {
                IslandSection(id: "updates:earlier", title: "Earlier", count: "\(counts.earlierItems.count)", startsFolded: !counts.newItems.isEmpty) {
                    IslandList(items: counts.earlierItems) { entry in updateRow(entry, showProjectInSubtitle: true) }
                }
            }
            if counts.newItems.isEmpty && counts.earlierItems.isEmpty {
                emptyState(activeCount: model.activeCount)
            }
        }

        if let stale = page.stale { StaleNoteView(note: stale).padding(.horizontal, 12) }
        hiddenActivity(byID: model.treeByID)

        if nav.selectedProjects.isEmpty, scope == .all, nav.sourceFilter == nil, let quiet = page.quiet {
            Text(quiet).font(sizes.text.footnote).foregroundStyle(.inkSecond).padding(.horizontal, 12)
        }
    }

    private func resetFilters() {
        IslandGlobalFilterModel.reset(nav: nav, scope: $scope)
    }

    @ViewBuilder private func emptyState(activeCount: Int) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            if isLoading && activeCount == 0 {
                HStack(spacing: 8) {
                    ProgressView().controlSize(.small)
                    Text("Loading updates…")
                        .font(sizes.text.body)
                        .foregroundStyle(.inkSecond)
                }
            } else {
                Text(nav.updatesUnreadOnly ? "Nothing new here." : (page.empty ?? "Nothing here."))
                    .font(sizes.text.body)
                    .foregroundStyle(.inkSecond)
                if activeCount > 0 {
                    Button("Clear filters") {
                        withAnimation(Island.motion) {
                            resetFilters()
                        }
                    }
                    .buttonStyle(.today(.small))
                }
            }
        }
        .padding(16)
        .frame(maxWidth: .infinity, alignment: .leading)
        .islandCard()
    }

    /// Agent activity in a project the filter hides.
    @ViewBuilder private func hiddenActivity(byID: [String: IslandProjectOption]) -> some View {
        let hidden = feed.entries.contains {
            !$0.runs.isEmpty && !islandProjectShown($0.projectID, byID: byID, picked: nav.selectedProjects, scope: scope)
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
        let treeIndex = Dictionary(tree.enumerated().map { ($0.element.id, $0.offset) }, uniquingKeysWith: { first, _ in first })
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
