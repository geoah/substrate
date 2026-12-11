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
                tabContent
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

    private var tabContent: AnyView {
        switch tab {
        case .now:
            return AnyView(IslandNowTab(app: app, scope: $scope, isSyncing: isSyncing))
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
                return AnyView(IslandTasksTab(app: app, page: tasksPage, projects: app.island.taskProjects, scope: $scope, isSyncing: isSyncing))
            }
            return AnyView(EmptyView())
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
                return AnyView(
                    IslandUpdatesTab(
                        app: app,
                        page: updatesPage,
                        feed: app.island.updates,
                        projects: app.island.updateProjects,
                        scope: $scope,
                        projectTree: app.island.updateProjectTree,
                        isLoading: app.island.isLoading,
                        isSyncing: isSyncing
                    )
                )
            }
            return AnyView(EmptyView())
        }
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

/// First priority flag found on a project or one of its ancestor projects.
func islandProjectPriority(_ id: String, byID: [String: IslandProjectOption]) -> Flag? {
    var cursor: String? = IslandProjectOption.key(id)
    var visited = Set<String>()
    while let current = cursor, visited.insert(current).inserted {
        if let flag = byID[current]?.flag { return flag }
        cursor = byID[current]?.parentID
    }
    return nil
}

/// Whether a project (or an ancestor) carries one of the selected priority levels.
func islandProjectMatchesPriority(
    _ id: String,
    byID: [String: IslandProjectOption],
    priorities: Set<IslandTaskFlagFilter>
) -> Bool {
    guard let flag = islandProjectPriority(id, byID: byID) else { return false }
    return priorities.contains { $0.matches(flag: flag) }
}

/// Unified project + priority matching shared across Now, Tasks, and Updates.
func islandMatchesProjectAndPriority(
    projectID: String,
    byID: [String: IslandProjectOption],
    picked: Set<String>,
    scope: IslandScope,
    priorities: Set<IslandTaskFlagFilter>,
    combineMode: IslandPriorityCombineMode,
    includeProjectPriority: Bool,
    itemMatchesPriority: Bool?
) -> Bool {
    let hasProjectFilter = !picked.isEmpty || scope != .all
    let hasPriorityFilter = !priorities.isEmpty
    if !hasProjectFilter && !hasPriorityFilter { return true }
    let projectShown = islandProjectShown(projectID, byID: byID, picked: picked, scope: scope)
    if hasProjectFilter && !hasPriorityFilter { return projectShown }
    let projectPriorityMatch = islandProjectMatchesPriority(projectID, byID: byID, priorities: priorities)
    if !hasProjectFilter && hasPriorityFilter {
        if let itemMatch = itemMatchesPriority {
            return itemMatch || (includeProjectPriority && projectPriorityMatch)
        }
        return projectPriorityMatch
    }
    switch combineMode {
    case .either:
        if let itemMatch = itemMatchesPriority {
            return projectShown || itemMatch
        }
        return projectShown || projectPriorityMatch
    case .both:
        if let itemMatch = itemMatchesPriority {
            return projectShown && itemMatch
        }
        return projectShown && projectPriorityMatch
    }
}

/// Coding-session project/priority matching shared across Now and Tasks.
func islandSessionMatchesFilter(
    projectID: String,
    byID: [String: IslandProjectOption],
    picked: Set<String>,
    scope: IslandScope,
    priorities: Set<IslandTaskFlagFilter>,
    combineMode: IslandPriorityCombineMode,
    includeProjectPriority: Bool
) -> Bool {
    let hasProjectFilter = !picked.isEmpty || scope != .all
    let hasPriorityFilter = !priorities.isEmpty
    if !hasProjectFilter && !hasPriorityFilter { return true }
    if hasProjectFilter && !hasPriorityFilter {
        return islandProjectShown(projectID, byID: byID, picked: picked, scope: scope)
    }
    if !hasProjectFilter && hasPriorityFilter {
        return includeProjectPriority && islandProjectMatchesPriority(projectID, byID: byID, priorities: priorities)
    }
    switch combineMode {
    case .either:
        return islandProjectShown(projectID, byID: byID, picked: picked, scope: scope)
    case .both:
        return false
    }
}

private func islandPrioritySummary(_ priorities: Set<IslandTaskFlagFilter>) -> String? {
    guard !priorities.isEmpty else { return nil }
    if priorities == Set(IslandTaskFlagFilter.allCases) { return "any priority" }
    return IslandTaskFlagFilter.allCases
        .filter { priorities.contains($0) }
        .map { $0.title.lowercased() }
        .joined(separator: ", ")
}

private func islandScopeAndPriorityParts(
    scopeLabel: String,
    hasProjectFilter: Bool,
    priorities: Set<IslandTaskFlagFilter>,
    combineMode: IslandPriorityCombineMode
) -> [String] {
    guard let priorityLabel = islandPrioritySummary(priorities) else {
        return [scopeLabel]
    }
    if hasProjectFilter && combineMode == .either {
        return ["\(scopeLabel) + \(priorityLabel)"]
    }
    return [scopeLabel, priorityLabel]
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
        let waiting = waitingIDs
        let matchingNonMode = page.everything.flatMap { group in
            group.rows.filter { matchesNonModeFilters($0, projectID: group.id, byID: byID) }
        }
        let openCount = matchingNonMode.count
        let suggestedCount = matchingNonMode.filter(\.suggested).count
        let activeSessions: [AgentSession] =
            if nav.sourceFilter == nil || nav.sourceFilter == .agentRun {
                app.island.sessions.filter { session in
                    guard !session.putAway && session.state != .finished else { return false }
                    let projectID = app.island.sessionProjects[session.id]?.id ?? TodayKinds.unfiled
                    return islandSessionMatchesFilter(
                        projectID: projectID,
                        byID: byID,
                        picked: nav.selectedProjects,
                        scope: scope,
                        priorities: nav.tasksFlagFilters,
                        combineMode: nav.priorityCombineMode,
                        includeProjectPriority: nav.includeProjectPriority
                    )
                }
            } else {
                []
            }
        let waitingSessions = nav.tasksMode == .waiting ? activeSessions : []
        let waitingCount = matchingNonMode.filter { !$0.suggested && waiting.contains($0.id) }.count + activeSessions.count

        let groups = page.everything.compactMap { group -> OpenTasksPage.Group? in
            var kept = group
            kept.rows = group.rows.filter { keeps($0, projectID: group.id, byID: byID, waiting: waiting) }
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
            let acceptedOpen = max(0, counts.open - counts.suggested)
            var parts = ["\(acceptedOpen) open"]
            if counts.suggested > 0 { parts.append("\(counts.suggested) suggested") }
            if counts.waiting > 0 { parts.append("\(counts.waiting) waiting") }
            return parts.joined(separator: " · ")
        }
        let modeWord = nav.tasksMode.title.lowercased()
        let scopeLabel: String
        if nav.selectedProjects.count == 1, let id = nav.selectedProjects.first {
            scopeLabel = treeByID[id]?.name ?? projects.first { $0.id == id }?.name ?? "1 project"
        } else if nav.selectedProjects.count > 1 {
            scopeLabel = "\(nav.selectedProjects.count) projects"
        } else {
            scopeLabel = scope.label.lowercased()
        }
        var parts = ["\(counts.total) \(modeWord)"]
        parts.append(
            contentsOf: islandScopeAndPriorityParts(
                scopeLabel: scopeLabel,
                hasProjectFilter: !nav.selectedProjects.isEmpty || scope != .all,
                priorities: nav.tasksFlagFilters,
                combineMode: nav.priorityCombineMode
            )
        )
        if let source = nav.sourceFilter {
            parts.append(source.label.lowercased())
        }
        return parts.joined(separator: " · ")
    }

    func matchesItemPriority(_ row: OpenTasksPage.Row) -> Bool {
        nav.tasksFlagFilters.contains { matchesFlagFilter(row, filter: $0) }
    }

    func matchesNonModeFilters(_ row: OpenTasksPage.Row, projectID: String, byID: [String: IslandProjectOption]) -> Bool {
        if let kind = nav.sourceFilter, row.originKind != kind { return false }
        return islandMatchesProjectAndPriority(
            projectID: projectID,
            byID: byID,
            picked: nav.selectedProjects,
            scope: scope,
            priorities: nav.tasksFlagFilters,
            combineMode: nav.priorityCombineMode,
            includeProjectPriority: nav.includeProjectPriority,
            itemMatchesPriority: matchesItemPriority(row)
        )
    }

    func keeps(_ row: OpenTasksPage.Row, projectID: String, byID: [String: IslandProjectOption], waiting: Set<String>) -> Bool {
        switch nav.tasksMode {
        case .open: break
        case .suggested: if !row.suggested { return false }
        case .waiting: if row.suggested || !waiting.contains(row.id) { return false }
        }
        return matchesNonModeFilters(row, projectID: projectID, byID: byID)
    }

    func matchesFlagFilter(_ row: OpenTasksPage.Row, filter: IslandTaskFlagFilter) -> Bool {
        filter.matches(flag: row.stripe.flag, isUrgent: row.pill != nil)
    }

    static func reset(nav: IslandNav, scope: Binding<IslandScope>) {
        nav.tasksMode = .open
        nav.selectedProjects.removeAll()
        scope.wrappedValue = .all
        nav.tasksFlagFilters.removeAll()
        nav.priorityCombineMode = .either
        nav.includeProjectPriority = true
        nav.tasksGroupBy = .project
        nav.sourceFilter = nil
    }
}

/// Shared filtering computation consumed by both `IslandUpdatesTab` and `IslandFiltersSheet`.
@MainActor struct IslandUpdatesFilterModel {
    var app: TodayPresentation? = nil
    var page: UpdatesPage
    var feed: IslandUpdateFeed
    var projects: [IslandProjectOption]
    var projectTree: [IslandProjectOption]
    var nav: IslandNav
    var scope: IslandScope

    var effectiveTree: [IslandProjectOption] {
        if let app {
            var seen = Set<String>()
            var merged: [IslandProjectOption] = []
            let candidates =
                app.island.projectTree
                + projectTree
                + app.island.activeProjectTree
                + projects
                + app.island.taskProjects
            for option in candidates where seen.insert(option.id).inserted {
                merged.append(option)
            }
            return merged
        }
        return projectTree.isEmpty ? projects : projectTree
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
            || !nav.tasksFlagFilters.isEmpty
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
        if nav.tasksFlagFilters == Set(IslandTaskFlagFilter.allCases) {
            count += 1
        } else {
            count += nav.tasksFlagFilters.count
        }
        if nav.updatesGroupBy != .project { count += 1 }
        if nav.sourceFilter != nil { count += 1 }
        return count
    }

    var resolvedProjectStatuses: [UpdatesPage.ProjectStatus] {
        if !page.projectStatuses.isEmpty {
            return page.projectStatuses
        }
        guard let app else { return [] }
        let tasksPage: OpenTasksPage? =
            if let precomputed = app.island.tasksPage {
                precomputed
            } else if case let .openTasks(fallback) = app.page(.openTasks) {
                fallback
            } else {
                nil
            }
        let tasksByKey = Dictionary(
            (tasksPage?.everything ?? []).map { (IslandProjectOption.key($0.id), $0.rows) },
            uniquingKeysWith: { first, second in first + second }
        )
        var sessionsByKey: [String: [AgentSession]] = [:]
        for session in app.island.sessions where !session.putAway && session.state != .finished {
            let key = app.island.sessionProjects[session.id].map { IslandProjectOption.key($0.id) } ?? TodayKinds.unfiled
            sessionsByKey[key, default: []].append(session)
        }
        let orderedOptions = effectiveTree.filter { $0.id != TodayKinds.unfiled }
        var seen = Set<String>()
        var out: [UpdatesPage.ProjectStatus] = []
        for option in orderedOptions where seen.insert(option.id).inserted {
            let brief = app.island.projectBriefs[option.id]
            let prs = brief?.openPRs ?? []
            let threads = brief?.activeThreads ?? []
            let sessions = sessionsByKey[option.id] ?? []
            let briefSessions = brief?.sessions ?? []
            let allRows = tasksByKey[option.id] ?? []
            let openTaskCount = allRows.filter { !$0.suggested }.count
            let suggestedProposals = allRows.filter(\.suggested).map { row in
                let buttons = OpenTasksPage.Row.suggestedButtons(taskID: row.id, title: row.title)
                return UpdatesPage.ProjectStatus.Proposal(
                    id: "suggested:\(row.id)", kind: .suggestedTask, title: row.title, subtitle: row.line,
                    badge: "Suggested", recordPath: "\(TodayKinds.task)/\(row.id)", projectID: option.id,
                    originKind: row.originKind, suggestedTask: row,
                    primaryAction: buttons.keep, secondaryAction: buttons.dismiss)
            }
            guard brief != nil || !prs.isEmpty || !threads.isEmpty || !sessions.isEmpty || !briefSessions.isEmpty || !suggestedProposals.isEmpty else {
                continue
            }
            out.append(
                UpdatesPage.ProjectStatus(
                    id: option.id,
                    name: option.name,
                    path: option.path,
                    tile: option.tile,
                    stripe: Stripe(option.flag),
                    flag: option.flag,
                    active: option.active,
                    opens: option.opens,
                    brief: brief,
                    openPRs: prs,
                    activeThreads: threads,
                    sessions: sessions,
                    briefSessions: briefSessions,
                    openTasks: [],
                    openTaskCount: openTaskCount,
                    proposals: suggestedProposals
                )
            )
        }
        return out
    }

    var availableSources: [RecordKind] {
        var kinds = Set(feed.entries.compactMap(\.originKind))
        for status in resolvedProjectStatuses {
            if !status.openPRs.isEmpty { kinds.insert(.githubPR) }
            if !status.activeThreads.isEmpty { kinds.insert(.slack) }
            if status.distinctSessionCount > 0 { kinds.insert(.agentRun) }
            kinds.formUnion(status.proposals.compactMap(\.originKind))
            if status.proposals.contains(where: { $0.kind == .suggestedTask }) { kinds.insert(.suggestedTask) }
        }
        return kinds.sorted { $0.label < $1.label }
    }

    var entryCountsByProject: [String: Int] {
        var map = feed.entries.reduce(into: [String: Int]()) { acc, entry in
            acc[IslandProjectOption.key(entry.projectID), default: 0] += 1
        }
        for status in resolvedProjectStatuses {
            let key = IslandProjectOption.key(status.id)
            let count = status.openItemCount + status.proposals.count + (status.brief != nil ? 1 : 0)
            if count > 0 {
                map[key, default: 0] += count
            }
        }
        return map
    }

    func matchesProjectAndSource(_ entry: IslandUpdateEntry, byID: [String: IslandProjectOption]) -> Bool {
        guard nav.sourceFilter == nil || entry.originKind == nav.sourceFilter else { return false }
        return islandMatchesProjectAndPriority(
            projectID: entry.projectID,
            byID: byID,
            picked: nav.selectedProjects,
            scope: scope,
            priorities: nav.tasksFlagFilters,
            combineMode: nav.priorityCombineMode,
            includeProjectPriority: nav.includeProjectPriority,
            itemMatchesPriority: nil
        )
    }

    func matchesProjectAndSource(_ entry: IslandUpdateEntry) -> Bool {
        matchesProjectAndSource(entry, byID: treeByID)
    }

    private func proposalMatchesPriority(_ proposal: UpdatesPage.ProjectStatus.Proposal) -> Bool {
        guard let row = proposal.suggestedTask else { return false }
        return nav.tasksFlagFilters.contains { $0.matches(flag: row.stripe.flag, isUrgent: row.pill != nil) }
    }

    private func proposalMatchesSource(_ proposal: UpdatesPage.ProjectStatus.Proposal, source: RecordKind) -> Bool {
        switch source {
        case .suggestedTask:
            proposal.kind == .suggestedTask
        default:
            proposal.originKind == source
        }
    }

    func matchingProjectStatus(_ status: UpdatesPage.ProjectStatus, byID: [String: IslandProjectOption]) -> UpdatesPage.ProjectStatus? {
        let projectMatches = islandMatchesProjectAndPriority(
            projectID: status.id,
            byID: byID,
            picked: nav.selectedProjects,
            scope: scope,
            priorities: nav.tasksFlagFilters,
            combineMode: nav.priorityCombineMode,
            includeProjectPriority: nav.includeProjectPriority,
            itemMatchesPriority: nil
        )
        let matchingProposals = status.proposals.filter { proposal in
            islandMatchesProjectAndPriority(
                projectID: status.id,
                byID: byID,
                picked: nav.selectedProjects,
                scope: scope,
                priorities: nav.tasksFlagFilters,
                combineMode: nav.priorityCombineMode,
                includeProjectPriority: nav.includeProjectPriority,
                itemMatchesPriority: proposalMatchesPriority(proposal)
            )
        }
        guard projectMatches || !matchingProposals.isEmpty else { return nil }

        var filtered = status
        if !projectMatches {
            filtered.brief = nil
            filtered.openPRs = []
            filtered.activeThreads = []
            filtered.sessions = []
            filtered.briefSessions = []
            filtered.deltas = []
            filtered.feedItems = []
            filtered.readyAttachments = []
        }
        filtered.proposals = matchingProposals
        if let source = nav.sourceFilter {
            filtered.openPRs = source == .githubPR ? filtered.openPRs : []
            filtered.activeThreads = source == .slack ? filtered.activeThreads : []
            filtered.sessions = source == .agentRun ? filtered.sessions : []
            filtered.briefSessions = source == .agentRun ? filtered.briefSessions : []
            filtered.deltas = filtered.deltas.filter { delta in
                switch delta.kind {
                case .pr: source == .githubPR
                case .thread: source == .slack
                case .session, .briefSession: source == .agentRun
                case .activity: delta.feedItem?.recordKind == source
                case .attachment: source == .agentRun || source == .summary
                }
            }
            filtered.proposals = filtered.proposals.filter { proposalMatchesSource($0, source: source) }
            filtered.brief = nil
        }
        return filtered.hasContent ? filtered : nil
    }

    struct Counts {
        var newItems: [IslandUpdateEntry]
        var earlierItems: [IslandUpdateEntry]
        var matchingStatuses: [UpdatesPage.ProjectStatus]
        var running: Int
        var gotItByProject: [String: ButtonPresentation]

        var statusOpenItemsCount: Int {
            matchingStatuses.reduce(0) { $0 + $1.openItemCount }
        }
    }

    func computeCounts() -> Counts {
        let byID = treeByID
        let matchingNew = feed.newEntries.filter { matchesProjectAndSource($0, byID: byID) }
        let matchingEarlier = feed.earlierEntries.filter { matchesProjectAndSource($0, byID: byID) }
        let newItems = matchingNew
        let earlierItems = nav.updatesUnreadOnly ? [] : matchingEarlier
        let matchingStatuses: [UpdatesPage.ProjectStatus] = resolvedProjectStatuses.compactMap { status in
            guard var kept = matchingProjectStatus(status, byID: byID) else { return nil }
            if nav.updatesUnreadOnly {
                guard !kept.proposals.isEmpty else { return nil }
                kept.brief = nil
                kept.openPRs = []
                kept.activeThreads = []
                kept.sessions = []
                kept.briefSessions = []
                kept.deltas = []
                kept.feedItems = []
                kept.readyAttachments = []
            }
            return kept
        }
        let running = (newItems + earlierItems).reduce(0) { $0 + $1.runs.filter(\.isRunning).count }
        let gotItByProject = Dictionary(
            feed.groups.compactMap { group -> (String, ButtonPresentation)? in
                guard let gotIt = group.gotIt else { return nil }
                return (IslandProjectOption.key(group.id), gotIt)
            },
            uniquingKeysWith: { first, _ in first }
        )
        return Counts(
            newItems: newItems,
            earlierItems: earlierItems,
            matchingStatuses: matchingStatuses,
            running: running,
            gotItByProject: gotItByProject
        )
    }

    func subtitle(counts: Counts) -> String? {
        let running = counts.running
        let newCount = counts.newItems.count
        let earlierCount = counts.earlierItems.count
        let statusCount = counts.matchingStatuses.count
        let openItemCount = counts.statusOpenItemsCount

        if running > 0 {
            return running == 1 ? "1 agent run in progress" : "\(running) agent runs in progress"
        }
        if !hasNonGroupingFilters {
            var parts = [
                newCount > 0 ? "\(newCount) new" : nil,
                earlierCount > 0 ? "\(earlierCount) earlier" : nil,
            ]
            .compactMap { $0 }
            if parts.isEmpty, statusCount > 0 {
                parts.append(statusCount == 1 ? "1 project" : "\(statusCount) projects")
                if openItemCount > 0 { parts.append("\(openItemCount) open") }
            }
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
        var parts: [String] = []
        if nav.updatesUnreadOnly {
            parts.append("\(total) unread")
            let proposalCount = counts.matchingStatuses.reduce(0) { $0 + $1.proposals.count }
            if proposalCount > 0 {
                parts.append("\(proposalCount) suggested")
            }
        } else if total > 0 {
            parts.append("\(total) updates")
            if statusCount > 0 && openItemCount > 0 {
                parts.append("\(openItemCount) open")
            }
        } else if statusCount > 0 {
            parts.append(statusCount == 1 ? "1 project" : "\(statusCount) projects")
            if openItemCount > 0 {
                parts.append("\(openItemCount) open")
            }
        } else {
            parts.append("0 updates")
        }
        parts.append(
            contentsOf: islandScopeAndPriorityParts(
                scopeLabel: scopeLabel,
                hasProjectFilter: !nav.selectedProjects.isEmpty || scope != .all,
                priorities: nav.tasksFlagFilters,
                combineMode: nav.priorityCombineMode
            )
        )
        if let source = nav.sourceFilter {
            parts.append(source.label.lowercased())
        }
        return parts.joined(separator: " · ")
    }

    static func reset(nav: IslandNav, scope: Binding<IslandScope>) {
        nav.updatesUnreadOnly = false
        nav.selectedProjects.removeAll()
        scope.wrappedValue = .all
        nav.tasksFlagFilters.removeAll()
        nav.priorityCombineMode = .either
        nav.includeProjectPriority = true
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
        for status in updatesPage?.projectStatuses ?? [] {
            if !status.openPRs.isEmpty { kinds.insert(.githubPR) }
            if !status.activeThreads.isEmpty { kinds.insert(.slack) }
            if status.distinctSessionCount > 0 { kinds.insert(.agentRun) }
            kinds.formUnion(status.openTasks.compactMap(\.originKind))
        }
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

    func matchesNeedsYou(_ item: IslandNeedsYouItem) -> Bool {
        if let source = nav.sourceFilter, item.originKind != source {
            return false
        }
        let projectID: String =
            if let explicit = item.project?.id {
                explicit
            } else if case let .route(.project(listID)) = item.target {
                listID
            } else {
                TodayKinds.unfiled
            }
        let itemMatch = nav.tasksFlagFilters.contains { matchesFlag(item, filter: $0) }
        return islandMatchesProjectAndPriority(
            projectID: projectID,
            byID: treeByID,
            picked: nav.selectedProjects,
            scope: scope,
            priorities: nav.tasksFlagFilters,
            combineMode: nav.priorityCombineMode,
            includeProjectPriority: nav.includeProjectPriority,
            itemMatchesPriority: itemMatch
        )
    }

    func matchesFlag(_ item: IslandNeedsYouItem, filter: IslandTaskFlagFilter) -> Bool {
        filter.matches(flag: item.flag, isUrgent: item.isUrgent || item.kind == .urgentTask)
    }

    func matchesRunningSession(_ session: AgentSession) -> Bool {
        if let source = nav.sourceFilter, source != .agentRun { return false }
        let projectID = app.island.sessionProjects[session.id]?.id ?? TodayKinds.unfiled
        return islandSessionMatchesFilter(
            projectID: projectID,
            byID: treeByID,
            picked: nav.selectedProjects,
            scope: scope,
            priorities: nav.tasksFlagFilters,
            combineMode: nav.priorityCombineMode,
            includeProjectPriority: nav.includeProjectPriority
        )
    }

    static func reset(nav: IslandNav, scope: Binding<IslandScope>) {
        nav.selectedProjects.removeAll()
        scope.wrappedValue = .all
        nav.sourceFilter = nil
        nav.tasksMode = .open
        nav.tasksFlagFilters.removeAll()
        nav.priorityCombineMode = .either
        nav.includeProjectPriority = true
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
                            title: "Focus",
                            count: activeCount,
                            highlighted: true
                        ) {
                            Image(systemName: "scope")
                                .font(sizes.font(.caption, weight: .semibold))
                                .foregroundStyle(.onAction)
                        }
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel("Focus")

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

                    let hasProjectFilter = !nav.selectedProjects.isEmpty || scope != .all
                    let hasPriorityFilter = !nav.tasksFlagFilters.isEmpty

                    if hasProjectFilter && hasPriorityFilter {
                        Button {
                            withAnimation(Island.motion) {
                                nav.priorityCombineMode = nav.priorityCombineMode == .either ? .both : .either
                            }
                        } label: {
                            IslandControlPill(title: nav.priorityCombineMode.shortLabel, quiet: true)
                        }
                        .buttonStyle(.plain)
                        .help(
                            nav.priorityCombineMode == .either
                                ? "Showing selected projects plus matching priority from other projects. Click to require both."
                                : "Showing only matching priority inside selected projects. Click to also include other projects."
                        )
                    }

                    if nav.tasksFlagFilters == Set(IslandTaskFlagFilter.allCases) {
                        IslandFilterChip(title: "Any priority") {
                            Image(systemName: "exclamationmark.2")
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

                    if !hasProjectFilter && hasPriorityFilter && !nav.includeProjectPriority {
                        IslandFilterChip(title: "Items only") {
                            withAnimation(Island.motion) { nav.includeProjectPriority = true }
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
                        app: app,
                        page: updatesPage,
                        feed: app.island.updates,
                        projects: app.island.updateProjects,
                        projectTree: app.island.updateProjectTree,
                        nav: nav,
                        scope: scope
                    )
                    let byID = updatesModel.treeByID
                    let counts = updatesModel.computeCounts()
                    let feedAll =
                        updatesModel.feed.newEntries.filter { updatesModel.matchesProjectAndSource($0, byID: byID) }.count
                        + updatesModel.feed.earlierEntries.filter { updatesModel.matchesProjectAndSource($0, byID: byID) }.count
                    let statusItems = updatesModel.resolvedProjectStatuses
                        .compactMap { updatesModel.matchingProjectStatus($0, byID: byID) }
                        .reduce(0) { $0 + max(1, $1.openItemCount) }
                    let allCount = feedAll > 0 ? feedAll : statusItems
                    let unreadCount = updatesModel.feed.newEntries.filter { updatesModel.matchesProjectAndSource($0, byID: byID) }.count
                    return (counts, allCount, unreadCount)
                }()
            } else {
                nil
            }

        let summaryParts: [String] = [
            "\(needsYouCount) needs you",
            tasksCounts.map { "\($0.total) \(nav.tasksMode.title.lowercased())" },
            updatesInfo.map {
                let count = nav.updatesUnreadOnly ? $0.unreadCount : $0.allCount
                return "\(count) updates"
            },
        ]
        .compactMap { $0 }

        sheetShell(
            title: "Work focus",
            subtitle: (summaryParts + ["Schedule always shown"]).joined(separator: " · "),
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
                let hasProjectFilter = !nav.selectedProjects.isEmpty || scope != .all
                HStack {
                    sectionTitle("Priority")
                    Spacer()
                    Button(allSelected ? "Clear" : "Any priority") {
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
                if !nav.tasksFlagFilters.isEmpty {
                    VStack(alignment: .leading, spacing: 5) {
                        if hasProjectFilter {
                            WrapLayout(spacing: 6) {
                                ForEach(IslandPriorityCombineMode.allCases) { mode in
                                    IslandFilterPill(title: mode.title, active: nav.priorityCombineMode == mode) {
                                        withAnimation(Island.motion) { nav.priorityCombineMode = mode }
                                    }
                                }
                            }
                            Text(
                                nav.priorityCombineMode == .either
                                    ? "Show selected projects, plus matching priority items from other projects."
                                    : "Show only matching priority items inside selected projects."
                            )
                            .font(sizes.font(.caption))
                            .foregroundStyle(.inkSecond)
                            .fixedSize(horizontal: false, vertical: true)
                        } else {
                            WrapLayout(spacing: 6) {
                                IslandFilterPill(title: "Items & projects", active: nav.includeProjectPriority) {
                                    withAnimation(Island.motion) { nav.includeProjectPriority = true }
                                }
                                IslandFilterPill(title: "Items only", active: !nav.includeProjectPriority) {
                                    withAnimation(Island.motion) { nav.includeProjectPriority = false }
                                }
                            }
                            Text(
                                nav.includeProjectPriority
                                    ? "Includes matching items and all work in projects of this priority."
                                    : "Only items explicitly set to this priority."
                            )
                            .font(sizes.font(.caption))
                            .foregroundStyle(.inkSecond)
                            .fixedSize(horizontal: false, vertical: true)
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
                        ForEach(IslandTasksGrouping.allCases, id: \.self) { grouping in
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
            eyebrow: "Focus",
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
                IslandTypeBadge(symbol: "scope", tone: .neutral, size: 32)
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
                        Image(systemName: hasPrioritySuggestions ? "sparkles" : "exclamationmark.2")
                            .font(.system(size: 10, weight: .semibold))
                        Text("Set priorities")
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
                        eyebrow: "Focus",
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
    @Environment(\.colorScheme) private var scheme
    @Environment(PaneViewState.self) private var viewState: PaneViewState?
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

        HStack(spacing: 6) {
            IslandFilterPill(title: "Open", count: counts.open, active: nav.tasksMode == .open) {
                withAnimation(Island.motion) { nav.tasksMode = .open }
            }
            IslandFilterPill(title: "Suggested", count: counts.suggested, active: nav.tasksMode == .suggested) {
                withAnimation(Island.motion) { nav.tasksMode = .suggested }
            }
            IslandFilterPill(title: "Waiting", count: counts.waiting, active: nav.tasksMode == .waiting) {
                withAnimation(Island.motion) { nav.tasksMode = .waiting }
            }
            Spacer(minLength: 4)
        }
        .padding(.horizontal, 4)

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
            return "No prioritized task matches here."
        }
        switch nav.tasksMode {
        case .open: return page.empty ?? "No open task here."
        case .suggested: return "No suggested task here."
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
                    Button("Reset focus") {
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
            let nodes = flatProjectNodes(groups: groups, tree: tree)
            if !nodes.isEmpty {
                let rowCount = groups.reduce(0) { $0 + $1.rows.count }
                IslandSection(id: "tasks:list:\(nav.tasksMode.rawValue)", title: nav.tasksMode.title, count: "\(rowCount)") {
                    LazyVStack(alignment: .leading, spacing: sizes.gap) {
                        ForEach(nodes) { node in
                            flatProjectCard(node, taskProjectByID: taskProjectByID, waiting: waiting)
                        }
                    }
                }
            }
        case .horizon:
            let rows = groups.flatMap(\.rows)
            ForEach(Horizon.allCases, id: \.self) { horizon in
                let bucket = rows.filter { ($0.horizon ?? .later) == horizon }
                if !bucket.isEmpty {
                    IslandSection(id: "tasks:horizon:" + horizon.rawValue, title: horizon.title, count: "\(bucket.count)") {
                        taskListFlat(bucket) { row in
                            taskRow(
                                row,
                                project: taskProjectByID[row.id],
                                showProjectInSubtitle: true,
                                isWaiting: waiting.contains(row.id),
                                showHorizonBadge: false
                            )
                        }
                    }
                }
            }
        case .priority:
            let rows = groups.flatMap(\.rows)
            ForEach(priorityBuckets(rows), id: \.title) { bucket in
                IslandSection(id: "tasks:priority:" + bucket.title, title: bucket.title, count: "\(bucket.rows.count)") {
                    taskListFlat(bucket.rows) { row in
                        taskRow(
                            row,
                            project: taskProjectByID[row.id],
                            showProjectInSubtitle: true,
                            isWaiting: waiting.contains(row.id),
                            showHorizonBadge: true
                        )
                    }
                }
            }
        case .flat:
            let rows = groups.flatMap(\.rows)
            if !rows.isEmpty {
                IslandSection(id: "tasks:list:\(nav.tasksMode.rawValue)", title: nav.tasksMode.title, count: "\(rows.count)") {
                    taskListFlat(rows) { row in
                        taskRow(
                            row,
                            project: taskProjectByID[row.id],
                            showProjectInSubtitle: true,
                            isWaiting: waiting.contains(row.id),
                            showHorizonBadge: true
                        )
                    }
                }
            }
        }
    }

    private struct FlatProjectNode: Identifiable {
        var id: String
        var key: String
        var name: String
        var path: String?
        var tile: Tile?
        var stripe: Stripe
        var route: TodayRoute?
        var isClosed: Bool
        var rows: [OpenTasksPage.Row]
        var todayCount: Int
        var suggestedCount: Int
        var briefSummary: String?
        var stateBand: String?
        var stateWord: String?
        var openPRCount: Int
        var sessionCount: Int
    }

    private func isProjectFolded(_ key: String) -> Bool {
        let foldKey = "tasks-project:\(key)"
        return viewState?.isFolded(foldKey) ?? nav.isOpen(foldKey)
    }

    private func toggleProjectFold(_ key: String) {
        let foldKey = "tasks-project:\(key)"
        withAnimation(Island.motion) {
            if let viewState {
                viewState.fold(foldKey, !viewState.isFolded(foldKey))
            } else {
                nav.flip(foldKey)
            }
        }
    }

    private func flatProjectNodes(groups: [OpenTasksPage.Group], tree: [IslandProjectOption]) -> [FlatProjectNode] {
        let groupsByKey = Dictionary(uniqueKeysWithValues: groups.map { (IslandProjectOption.key($0.id), $0) })

        func horizonSorted(_ rows: [OpenTasksPage.Row]) -> [OpenTasksPage.Row] {
            rows.enumerated().sorted { lhs, rhs in
                if lhs.element.suggested != rhs.element.suggested {
                    return !lhs.element.suggested
                }
                let lh = lhs.element.horizon?.sortOrder ?? 3
                let rh = rhs.element.horizon?.sortOrder ?? 3
                return lh == rh ? lhs.offset < rhs.offset : lh < rh
            }.map(\.element)
        }

        func oneLineBrief(_ summary: String?) -> String? {
            guard let summary else { return nil }
            let line = summary.split(whereSeparator: \.isNewline).first.map(String.init) ?? summary
            let trimmed = line.trimmingCharacters(in: .whitespacesAndNewlines)
            return trimmed.isEmpty ? nil : String(trimmed.prefix(140))
        }

        var out: [FlatProjectNode] = []
        var seenKeys = Set<String>()

        for option in tree {
            guard let group = groupsByKey[option.id], !group.rows.isEmpty, seenKeys.insert(option.id).inserted else { continue }
            let unlinked = option.id == TodayKinds.unfiled
            let brief = app.island.projectBriefs[option.id]
            let parentPath = group.path ?? option.path
            out.append(
                FlatProjectNode(
                    id: group.id,
                    key: option.id,
                    name: unlinked ? "Unlinked" : (group.shortName ?? option.name),
                    path: unlinked ? nil : parentPath,
                    tile: unlinked ? nil : (group.tile ?? option.tile),
                    stripe: group.stripe,
                    route: unlinked ? nil : (group.opens ?? option.opens),
                    isClosed: group.pill != nil || !option.active,
                    rows: horizonSorted(group.rows),
                    todayCount: group.todayCount,
                    suggestedCount: group.rows.filter(\.suggested).count,
                    briefSummary: group.briefSummary ?? oneLineBrief(brief?.summary),
                    stateBand: group.stateBand ?? brief?.stateBand,
                    stateWord: group.stateWord ?? brief?.stateWord,
                    openPRCount: group.openPRCount,
                    sessionCount: group.sessionCount
                )
            )
        }

        for group in groups where !group.rows.isEmpty {
            let key = IslandProjectOption.key(group.id)
            guard !seenKeys.contains(key) else { continue }
            seenKeys.insert(key)
            let unlinked = key == TodayKinds.unfiled
            let brief = app.island.projectBriefs[group.id]
            let ancestors = group.name.components(separatedBy: " › ").dropLast()
            let fallbackPath = ancestors.isEmpty ? nil : ancestors.joined(separator: " › ")
            out.append(
                FlatProjectNode(
                    id: group.id,
                    key: key,
                    name: unlinked ? "Unlinked" : (group.shortName ?? IslandProjectOption.short(group.name)),
                    path: unlinked ? nil : (group.path ?? fallbackPath),
                    tile: unlinked ? nil : group.tile,
                    stripe: group.stripe,
                    route: unlinked ? nil : (group.opens ?? .project(group.id)),
                    isClosed: group.pill != nil,
                    rows: horizonSorted(group.rows),
                    todayCount: group.todayCount,
                    suggestedCount: group.rows.filter(\.suggested).count,
                    briefSummary: group.briefSummary ?? oneLineBrief(brief?.summary),
                    stateBand: group.stateBand ?? brief?.stateBand,
                    stateWord: group.stateWord ?? brief?.stateWord,
                    openPRCount: group.openPRCount,
                    sessionCount: group.sessionCount
                )
            )
        }
        return out
    }

    private func flatProjectCard(
        _ node: FlatProjectNode,
        taskProjectByID: [String: ProjectChip],
        waiting: Set<String>
    ) -> some View {
        let folded = isProjectFolded(node.key)
        let hasSecondaryMeta = node.todayCount > 0 || node.suggestedCount > 0 || node.openPRCount > 0 || node.sessionCount > 0 || node.isClosed
        let cleanSummary = node.briefSummary.map(stripInlineMarkdown)
        return VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 8) {
                    Button {
                        toggleProjectFold(node.key)
                    } label: {
                        Image(systemName: "chevron.right")
                            .font(sizes.font(.caption2, weight: .bold))
                            .foregroundStyle(.inkSecond)
                            .rotationEffect(.degrees(folded ? 0 : 90))
                            .frame(width: 18, height: 22)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityLabel(folded ? "Expand \(node.name)" : "Collapse \(node.name)")

                    Group {
                        if let route = node.route {
                            Button {
                                pane.open(route)
                            } label: {
                                projectHeaderTitle(node)
                            }
                            .buttonStyle(.plain)
                        } else {
                            projectHeaderTitle(node)
                        }
                    }
                    .layoutPriority(1)

                    Spacer(minLength: 4)

                    if let label = node.stateWord ?? ProjectBrief.bandDisplayLabel(node.stateBand), !label.isEmpty {
                        IslandProjectMetaBadge(text: label, tone: islandBriefBandTone(node.stateBand))
                    }
                    Text("\(node.rows.count)")
                        .font(sizes.font(.caption, weight: .semibold).monospacedDigit())
                        .foregroundStyle(.inkSecond)
                    let addProjectID: String? = (node.id == TodayKinds.unfiled || node.id == OpenTasksPage.noProject) ? nil : node.id
                    Button {
                        nav.openCommand(mode: .add, projectID: addProjectID)
                    } label: {
                        Image(systemName: "plus")
                            .font(sizes.font(.caption, weight: .semibold))
                            .foregroundStyle(.inkSecond)
                            .frame(width: 24, height: 24)
                            .background(TodayLook.ink.color.opacity(scheme == .dark ? 0.12 : 0.06), in: Circle())
                            .contentShape(Circle())
                    }
                    .buttonStyle(.plain)
                    .help("New task in \(node.name)")
                    .accessibilityLabel("New task in \(node.name)")
                }

                if hasSecondaryMeta {
                    WrapLayout(spacing: 4) {
                        if node.todayCount > 0 {
                            IslandProjectMetaBadge(text: "\(node.todayCount) today", tone: .attention)
                        }
                        if node.suggestedCount > 0 {
                            IslandProjectMetaBadge(text: "\(node.suggestedCount) suggested", tone: .warning)
                        }
                        if node.openPRCount > 0 {
                            IslandProjectMetaBadge(text: "\(node.openPRCount) PR", tone: .neutral)
                        }
                        if node.sessionCount > 0 {
                            IslandProjectMetaBadge(text: "\(node.sessionCount) T3", tone: .neutral)
                        }
                        if node.isClosed {
                            IslandProjectMetaBadge(text: "Closed", tone: .neutral)
                        }
                    }
                    .padding(.leading, 26)
                }

                if let cleanSummary, !cleanSummary.isEmpty {
                    Text(cleanSummary)
                        .font(sizes.font(.caption))
                        .foregroundStyle(.inkSecond)
                        .lineLimit(2)
                        .padding(.leading, 26)
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .frame(maxWidth: .infinity, alignment: .leading)
            .overlay(alignment: .leading) {
                StripeView(stripe: node.stripe)
                    .padding(.leading, 4)
                    .padding(.vertical, 6)
            }
            .background(TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.55 : 0.72), in: Rectangle())

            if !folded && !node.rows.isEmpty {
                let openRows = node.rows.filter { !$0.suggested }
                let suggestedRows = node.rows.filter(\.suggested)
                if !openRows.isEmpty && !suggestedRows.isEmpty {
                    taskRowsContent(openRows, showDividerBeforeFirst: true) { row in
                        taskRow(
                            row,
                            project: taskProjectByID[row.id],
                            showProjectInSubtitle: false,
                            isWaiting: waiting.contains(row.id),
                            showHorizonBadge: true
                        )
                    }
                    VStack(alignment: .leading, spacing: 0) {
                        Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
                        HStack(spacing: 6) {
                            Text("SUGGESTED")
                                .font(sizes.font(.caption2, weight: .semibold))
                                .foregroundStyle(.inkSecond)
                            Text("\(suggestedRows.count)")
                                .font(sizes.font(.caption2, weight: .semibold).monospacedDigit())
                                .foregroundStyle(.inkQuiet)
                            Spacer(minLength: 4)
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 6)
                        Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
                    }
                    taskRowsContent(suggestedRows, showDividerBeforeFirst: false) { row in
                        taskRow(
                            row,
                            project: taskProjectByID[row.id],
                            showProjectInSubtitle: false,
                            isWaiting: waiting.contains(row.id),
                            showHorizonBadge: true
                        )
                    }
                } else {
                    taskRowsContent(node.rows, showDividerBeforeFirst: true) { row in
                        taskRow(
                            row,
                            project: taskProjectByID[row.id],
                            showProjectInSubtitle: false,
                            isWaiting: waiting.contains(row.id),
                            showHorizonBadge: true
                        )
                    }
                }
            }
        }
        .islandCard()
    }

    private func projectHeaderTitle(_ node: FlatProjectNode) -> some View {
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.micro, style: .continuous)
        return HStack(spacing: 8) {
            if let tile = node.tile {
                TileView(tile: tile, size: .chip)
            } else {
                Image(systemName: "plus")
                    .font(sizes.font(.caption2, weight: .bold))
                    .foregroundStyle(.inkSecond)
                    .frame(width: 20, height: 20)
                    .overlay(
                        shape.strokeBorder(TodayLook.line(scheme), style: StrokeStyle(lineWidth: 1, dash: [3, 2]))
                    )
                    .accessibilityHidden(true)
            }
            VStack(alignment: .leading, spacing: 1) {
                if let path = node.path, !path.isEmpty {
                    Text(path)
                        .font(sizes.font(.caption2))
                        .foregroundStyle(.inkSecond)
                        .lineLimit(1)
                }
                Text(node.name)
                    .font(sizes.text.footnote.weight(.bold))
                    .foregroundStyle(.ink)
                    .lineLimit(1)
            }
        }
        .contentShape(Rectangle())
    }

    private func taskListFlat<RowView: View>(
        _ rows: [OpenTasksPage.Row],
        @ViewBuilder row: @escaping (OpenTasksPage.Row) -> RowView
    ) -> some View {
        taskRowsContent(rows, showDividerBeforeFirst: false, row: row)
            .islandCard()
    }

    private func taskRowsContent<RowView: View>(
        _ rows: [OpenTasksPage.Row],
        showDividerBeforeFirst: Bool,
        @ViewBuilder row: @escaping (OpenTasksPage.Row) -> RowView
    ) -> some View {
        let firstID = rows.first?.id
        return LazyVStack(alignment: .leading, spacing: 0) {
            ForEach(rows) { item in
                if showDividerBeforeFirst || item.id != firstID {
                    Rectangle()
                        .fill(TodayLook.line(scheme))
                        .frame(height: 0.5)
                        .padding(.leading, item.id == firstID ? 0 : 16 + max(sizes.leadBox, 32) + 12)
                }
                row(item)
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
        isWaiting: Bool,
        showHorizonBadge: Bool = false
    ) -> some View {
        let priorityLabel: String? =
            if row.pill != nil {
                "Urgent"
            } else if row.stripe.flag == .high && nav.tasksGroupBy != .priority {
                "High"
            } else {
                nil
            }
        let context = app.island.taskContexts[row.id]
        let baseSubtitle = [
            showProjectInSubtitle ? project.map { IslandProjectOption.short($0.name) } : nil,
            priorityLabel,
            row.context,
            row.line,
        ]
        .compactMap { $0 }
        .filter { !$0.isEmpty }
        .joined(separator: " · ")
        let subtitle: String? = baseSubtitle.isEmpty ? row.originKind?.label : baseSubtitle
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
        var badges = row.badges
        if let ctxBadge = context?.badge, !ctxBadge.isEmpty {
            badges.append(InlineBadge(id: "ctx:\(row.id)", kind: .info, label: ctxBadge, tone: .ok))
        }
        if let session = context?.sessions.first, !badges.contains(where: { $0.kind == .session }) {
            let sessLabel = [session.tool ?? "T3", session.state.rawValue.capitalized].joined(separator: " · ")
            badges.append(
                InlineBadge(
                    id: "ctx-sess:\(session.id)",
                    kind: .session,
                    label: sessLabel,
                    tone: session.state == .waiting ? .warning : (session.state == .failed ? .attention : .ok),
                    url: session.url
                )
            )
        }
        let drawerID = "tasks-task:\(row.id)"
        let isExpanded = nav.isOpen(drawerID)
        return IslandRow(
            title: row.title,
            line: subtitle,
            cautionLine: caution,
            stripe: row.stripe,
            assignProject: project == nil ? picker : nil,
            tap: .expand,
            open: isExpanded,
            indentLevel: 0,
            badges: badges,
            horizonBadge: showHorizonBadge ? row.horizon : nil,
            subtaskCount: row.steps.count,
            subtasksExpanded: isExpanded,
            onToggleSubtasks: row.steps.isEmpty ? nil : { nav.flip(drawerID) },
            suggestions: suggestions,
            onInspectSuggestion: { nav.openDetail(.approval($0), from: .tasks) },
            conversations: context?.conversations ?? [],
            action: { nav.flip(drawerID) },
            lead: {
                IslandTypeBadge(
                    symbol: badge.symbol, tone: badge.tone, sparkle: row.suggested || !suggestions.isEmpty || !(context?.attachments.isEmpty ?? true))
            },
            accessory: {
                IslandTaskRowAccessory(row: row)
            },
            opened: {
                taskInlineDrawer(row, project: project, context: context)
                    .padding(.leading, max(sizes.leadBox, 32) + 12)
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

    @ViewBuilder private func taskInlineDrawer(
        _ row: OpenTasksPage.Row,
        project: ProjectChip?,
        context: TaskInlineContext?
    ) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            if !row.steps.isEmpty {
                VStack(alignment: .leading, spacing: 6) {
                    Text("SUBTASKS (\(row.steps.count))")
                        .font(sizes.font(.caption2, weight: .semibold))
                        .foregroundStyle(.inkSecond)
                    ForEach(row.steps) { step in
                        HStack(spacing: 8) {
                            IslandRowTick(button: step.tick)
                            Button {
                                nav.openDetail(.route(step.opens), from: .tasks)
                            } label: {
                                Text(step.title)
                                    .font(sizes.text.footnote)
                                    .foregroundStyle(.ink)
                                    .multilineTextAlignment(.leading)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                            }
                            .buttonStyle(.plain)
                        }
                    }
                }
                .padding(8)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(
                    TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.5 : 0.7),
                    in: RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous)
                )
            }

            if let sessions = context?.sessions, !sessions.isEmpty {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(sessions) { session in
                        HStack(alignment: .center, spacing: 8) {
                            IslandTypeBadge(
                                symbol: session.state == .failed ? "exclamationmark.triangle.fill" : "terminal.fill",
                                tone: session.state == .waiting ? .caution : (session.state == .failed ? .urgent : .moss),
                                size: 24
                            )
                            VStack(alignment: .leading, spacing: 1) {
                                Text(session.name)
                                    .font(sizes.font(.caption, weight: .semibold))
                                    .foregroundStyle(.ink)
                                    .lineLimit(1)
                                let statusLine = [session.tool, session.state.rawValue.capitalized, session.question ?? session.lastLine]
                                    .compactMap { $0 }
                                    .filter { !$0.isEmpty }
                                    .joined(separator: " · ")
                                if !statusLine.isEmpty {
                                    Text(statusLine)
                                        .font(sizes.font(.caption2))
                                        .foregroundStyle(.inkSecond)
                                        .lineLimit(2)
                                }
                            }
                            Spacer(minLength: 4)
                            if let threadID = session.resolvedThreadID, app.island.canSendT3 {
                                Button("Continue T3") {
                                    pane.send(
                                        .sendT3Message(
                                            threadID: threadID,
                                            prompt: "Continue working on: \(row.title)",
                                            taskID: row.id,
                                            listID: project?.id
                                        )
                                    )
                                }
                                .buttonStyle(.today(.small))
                            }
                            if let url = session.url, !url.isEmpty {
                                Button {
                                    pane.openURL(url)
                                } label: {
                                    Label("Open in T3", systemImage: "arrow.up.right")
                                        .font(sizes.font(.caption2, weight: .medium))
                                }
                                .buttonStyle(.today(.small))
                            }
                        }
                        .padding(8)
                        .background(
                            TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.5 : 0.7),
                            in: RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous)
                        )
                    }
                }
            }

            let citations = context?.attachments.flatMap(\.citations) ?? []
            let existingMossThread = context?.conversations.first(where: { $0.provider == LinkedAgentThread.Provider.moss })?.chatDoor?.thread

            if let summary = context?.summary, !summary.isEmpty {
                IslandCitedMarkdownText(text: summary, citations: citations)
                    .font(sizes.text.footnote)
                    .foregroundStyle(.ink)
                    .fixedSize(horizontal: false, vertical: true)
            }

            if !citations.isEmpty || !(context?.links.isEmpty ?? true) {
                IslandCitationsDisclosure(citations: citations, links: context?.links ?? [], sourceTab: .tasks)
            }

            if let sections = context?.sections, !sections.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(sections) { section in
                        IslandContextSectionView(section: section, citations: citations)
                    }
                }
            }

            if let prep = context?.prep, prep.status == .ready, !prep.actions.isEmpty {
                HStack(spacing: 8) {
                    IslandActionButton(symbol: "checkmark.seal.fill", label: "Approve", prominent: true) {
                        let payloads = Dictionary(uniqueKeysWithValues: prep.actions.map { ($0.id, $0.payload) })
                        pane.send(.executeAllPrepActions(task: row.id, prepID: prep.id, payloads: payloads))
                    }
                    Text("\(prep.actions.count) drafted action\(prep.actions.count == 1 ? "" : "s")")
                        .font(sizes.font(.caption2))
                        .foregroundStyle(.inkSecond)
                }
            }

            IslandContextActionsBar(
                app: app,
                actions: context?.actions ?? [],
                queuedAttachments: context?.attachments ?? [],
                recordPath: "\(TodayKinds.task)/\(row.id)",
                title: row.title,
                defaultScope: "task:\(row.id)",
                defaultProject: context?.t3Project,
                primaryTaskID: row.id,
                primaryListID: project?.id,
                existingMossThread: existingMossThread
            )

            HStack {
                Spacer()
                Button {
                    nav.openDetail(.route(row.opens), from: .tasks)
                } label: {
                    Label("Open task detail", systemImage: "arrow.up.right.square")
                        .font(sizes.font(.caption2, weight: .medium))
                        .foregroundStyle(.inkSecond)
                }
                .buttonStyle(.plain)
            }
        }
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
    @Environment(\.colorScheme) private var scheme
    @Environment(PaneViewState.self) private var viewState: PaneViewState?
    @Environment(IslandNav.self) private var envNav: IslandNav?
    @State private var fallbackNav = IslandNav()
    private var nav: IslandNav { envNav ?? fallbackNav }
    var app: TodayPresentation? = nil
    var page: UpdatesPage
    var feed: IslandUpdateFeed
    var projects: [IslandProjectOption]
    @Binding var scope: IslandScope
    var projectTree: [IslandProjectOption] = []
    var isLoading = false
    var isSyncing = false

    var body: some View {
        let model = IslandUpdatesFilterModel(
            app: app,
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
            line: model.subtitle(counts: counts),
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

        if let emergent = page.emergentBrief,
            emergent.summary?.isEmpty == false || emergent.nextMove?.isEmpty == false
                || !emergent.openPRs.isEmpty || !emergent.activeThreads.isEmpty || emergent.status == .requested
        {
            emergentBriefCard(emergent)
        }

        if !page.unfiledProposals.isEmpty {
            unfiledProposalsSection(page.unfiledProposals)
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
            if !counts.matchingStatuses.isEmpty {
                IslandSection(
                    id: "updates:projects",
                    title: nav.updatesUnreadOnly
                        ? "Suggested tasks"
                        : (newGroups.isEmpty && earlierGroups.isEmpty ? "Projects" : "Project briefs & deltas"),
                    count: "\(counts.matchingStatuses.count)"
                ) {
                    LazyVStack(alignment: .leading, spacing: sizes.gap) {
                        ForEach(counts.matchingStatuses) { status in
                            projectStatusCard(status)
                        }
                    }
                }
            }
            if !earlierGroups.isEmpty {
                IslandSection(
                    id: "updates:earlier",
                    title: "Earlier",
                    count: "\(counts.earlierItems.count)",
                    startsFolded: !newGroups.isEmpty || !counts.matchingStatuses.isEmpty
                ) {
                    groupedList(earlierGroups, gotItByProject: [:])
                }
            }
            if newGroups.isEmpty && earlierGroups.isEmpty && counts.matchingStatuses.isEmpty
                && page.emergentBrief == nil && page.unfiledProposals.isEmpty
            {
                emptyState(activeCount: model.activeCount)
            }
        case .time:
            if !counts.newItems.isEmpty {
                IslandSection(id: "updates:new", title: "New", count: "\(counts.newItems.count)") {
                    IslandList(items: counts.newItems) { entry in updateRow(entry, showProjectInSubtitle: true) }
                }
            }
            if !counts.matchingStatuses.isEmpty {
                IslandSection(
                    id: "updates:projects",
                    title: nav.updatesUnreadOnly ? "Suggested tasks" : "Project briefs & deltas",
                    count: "\(counts.matchingStatuses.count)"
                ) {
                    LazyVStack(alignment: .leading, spacing: sizes.gap) {
                        ForEach(counts.matchingStatuses) { status in
                            projectStatusCard(status)
                        }
                    }
                }
            }
            if !counts.earlierItems.isEmpty {
                IslandSection(
                    id: "updates:earlier",
                    title: "Earlier",
                    count: "\(counts.earlierItems.count)",
                    startsFolded: !counts.newItems.isEmpty || !counts.matchingStatuses.isEmpty
                ) {
                    IslandList(items: counts.earlierItems) { entry in updateRow(entry, showProjectInSubtitle: true) }
                }
            }
            if counts.newItems.isEmpty && counts.earlierItems.isEmpty && counts.matchingStatuses.isEmpty
                && page.emergentBrief == nil && page.unfiledProposals.isEmpty
            {
                emptyState(activeCount: model.activeCount)
            }
        }

        if let stale = page.stale { StaleNoteView(note: stale).padding(.horizontal, 12) }
        hiddenActivity(byID: model.treeByID, statuses: model.resolvedProjectStatuses)

        if nav.selectedProjects.isEmpty, scope == .all, nav.sourceFilter == nil, nav.tasksFlagFilters.isEmpty, let quiet = page.quiet {
            Text(quiet).font(sizes.text.footnote).foregroundStyle(.inkSecond).padding(.horizontal, 12)
        }
    }

    @ViewBuilder private func emergentBriefCard(_ emergent: ProjectBrief) -> some View {
        IslandSection(id: "updates:emergent", title: "Emergent · Needs attention") {
            VStack(alignment: .leading, spacing: 8) {
                HStack(alignment: .center, spacing: 8) {
                    Image(systemName: "sparkles")
                        .font(sizes.font(.caption, weight: .semibold))
                        .foregroundStyle(.mossWords)
                    Text(emergent.stateWord ?? "Needs attention")
                        .font(sizes.font(.caption, weight: .semibold))
                        .foregroundStyle(.mossWords)
                    Spacer(minLength: 4)
                    if emergent.status == .requested {
                        ProgressView().controlSize(.mini)
                    }
                    Button {
                        pane.send(.refreshProjectBrief(project: emergent.id))
                    } label: {
                        Image(systemName: "arrow.clockwise")
                            .font(sizes.font(.caption, weight: .semibold))
                            .foregroundStyle(.inkSecond)
                    }
                    .buttonStyle(.plain)
                    .disabled(emergent.status == .requested)
                    .accessibilityLabel("Refresh emergent brief")
                }
                IslandLivingBriefContent(brief: emergent, showUpdatedAndRefresh: false)
                if !emergent.openPRs.isEmpty {
                    ForEach(emergent.openPRs) { pr in
                        IslandLinkedPRRow(pr: pr, padding: 8)
                    }
                }
                if !emergent.activeThreads.isEmpty {
                    ForEach(emergent.activeThreads) { thread in
                        IslandLinkedThreadRow(thread: thread, padding: 8)
                    }
                }
            }
            .padding(14)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(TodayLook.mossFill.color.opacity(0.45))
            .islandCard()
        }
    }

    @ViewBuilder private func unfiledProposalsSection(_ proposals: [UpdatesPage.ProjectStatus.Proposal]) -> some View {
        IslandSection(id: "updates:unfiled-proposals", title: "Proposed tasks", count: "\(proposals.count)") {
            LazyVStack(alignment: .leading, spacing: 0) {
                ForEach(Array(proposals.enumerated()), id: \.element.id) { index, proposal in
                    if index > 0 { statusRowHairline }
                    proposalRow(proposal)
                }
            }
            .islandCard()
        }
    }

    @ViewBuilder private func projectStatusCard(_ status: UpdatesPage.ProjectStatus) -> some View {
        let existingSessionIDs = Set(status.sessions.map(\.id))
        let extraBriefSessions = status.briefSessions.filter { !existingSessionIDs.contains($0.id) }
        let briefOnlyUpdated: Bool = status.brief?.updatedAt != nil
        let activityItems = status.feedItems
        let attachmentItems = status.readyAttachments
        let hasDeltas =
            !status.openPRs.isEmpty || !status.activeThreads.isEmpty || !status.sessions.isEmpty
            || !extraBriefSessions.isEmpty || !activityItems.isEmpty || !attachmentItems.isEmpty

        VStack(alignment: .leading, spacing: 0) {
            VStack(alignment: .leading, spacing: 4) {
                HStack(spacing: 8) {
                    Group {
                        if let route = status.opens {
                            Button {
                                nav.openDetail(.route(route), from: .updates)
                            } label: {
                                projectStatusHeaderTitle(status)
                            }
                            .buttonStyle(.plain)
                        } else {
                            projectStatusHeaderTitle(status)
                        }
                    }
                    .layoutPriority(1)

                    Spacer(minLength: 4)

                    if let brief = status.brief,
                        let label = brief.stateWord ?? ProjectBrief.bandDisplayLabel(brief.stateBand),
                        !label.isEmpty
                    {
                        IslandProjectMetaBadge(text: label, tone: islandBriefBandTone(brief.stateBand))
                    }
                    if status.openTaskCount > 0 {
                        Button {
                            withAnimation(Island.motion) {
                                nav.selectedProjects = [IslandProjectOption.key(status.id)]
                                nav.tasksMode = .open
                                nav.tab = .tasks
                            }
                        } label: {
                            Text("\(status.openTaskCount) open")
                                .font(sizes.font(.caption2, weight: .semibold).monospacedDigit())
                                .foregroundStyle(.ink)
                                .padding(.horizontal, 7)
                                .padding(.vertical, 3)
                                .background(TodayLook.fillQuiet.color, in: Capsule())
                        }
                        .buttonStyle(.plain)
                        .help("Filter Tasks column to \(status.name)")
                    }
                    if let refresh = status.refreshBrief {
                        Button {
                            pane.perform(refresh)
                        } label: {
                            Image(systemName: status.brief?.status == .requested ? "hourglass" : "arrow.clockwise")
                                .font(sizes.font(.caption2, weight: .semibold))
                                .foregroundStyle(.inkSecond)
                                .frame(width: 22, height: 22)
                                .contentShape(Circle())
                        }
                        .buttonStyle(.plain)
                        .disabled(status.brief?.status == .requested)
                        .help(refresh.title)
                        .accessibilityLabel(refresh.title)
                    }
                }

                let metaBadges: [(String, InlineBadge.Tone)] = [
                    !status.openPRs.isEmpty ? ("\(status.openPRs.count) PR", .neutral) : nil,
                    !status.activeThreads.isEmpty ? ("\(status.activeThreads.count) thread", .attention) : nil,
                    status.distinctSessionCount > 0 ? ("\(status.distinctSessionCount) T3", .neutral) : nil,
                    !activityItems.isEmpty ? ("\(activityItems.count) feed", .neutral) : nil,
                    !attachmentItems.isEmpty ? ("\(attachmentItems.count) prepped", .ok) : nil,
                    !status.proposals.isEmpty ? ("\(status.proposals.count) proposal\(status.proposals.count == 1 ? "" : "s")", .warning) : nil,
                    !status.active ? ("Closed", .neutral) : nil,
                ].compactMap { $0 }

                if !metaBadges.isEmpty {
                    WrapLayout(spacing: 4) {
                        ForEach(Array(metaBadges.enumerated()), id: \.offset) { _, badge in
                            IslandProjectMetaBadge(text: badge.0, tone: badge.1)
                        }
                    }
                    .padding(.leading, 28)
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 9)
            .frame(maxWidth: .infinity, alignment: .leading)
            .overlay(alignment: .leading) {
                StripeView(stripe: status.stripe)
                    .padding(.leading, 4)
                    .padding(.vertical, 6)
            }
            .background(TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.55 : 0.72), in: Rectangle())

            if let brief = status.brief {
                Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
                VStack(alignment: .leading, spacing: 6) {
                    IslandLivingBriefContent(brief: brief, showUpdatedAndRefresh: false)
                    if briefOnlyUpdated, let updated = brief.updatedAt {
                        Text("Updated \(updated.formatted(date: .abbreviated, time: .shortened))")
                            .font(sizes.font(.caption2))
                            .foregroundStyle(.inkQuiet)
                    }
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .frame(maxWidth: .infinity, alignment: .leading)
            }

            if !status.proposals.isEmpty {
                statusSubsectionHeader("Proposals", count: status.proposals.count)
                ForEach(Array(status.proposals.enumerated()), id: \.element.id) { index, proposal in
                    if index > 0 { statusRowHairline }
                    proposalRow(proposal)
                }
            }

            if hasDeltas {
                let deltaCount =
                    status.openPRs.count + status.activeThreads.count + status.distinctSessionCount
                    + activityItems.count + attachmentItems.count
                statusSubsectionHeader("What changed", count: deltaCount)

                ForEach(Array(status.openPRs.enumerated()), id: \.element.id) { index, pr in
                    if index > 0 { statusRowHairline }
                    IslandLinkedPRRow(pr: pr, padding: 12)
                }

                ForEach(Array(status.activeThreads.enumerated()), id: \.element.id) { index, thread in
                    if !status.openPRs.isEmpty || index > 0 { statusRowHairline }
                    IslandLinkedThreadRow(thread: thread, padding: 12)
                }

                ForEach(Array(status.sessions.enumerated()), id: \.element.id) { index, session in
                    if !status.openPRs.isEmpty || !status.activeThreads.isEmpty || index > 0 { statusRowHairline }
                    statusSessionRow(session)
                }

                ForEach(Array(extraBriefSessions.enumerated()), id: \.element.id) { index, ref in
                    if !status.openPRs.isEmpty || !status.activeThreads.isEmpty || !status.sessions.isEmpty || index > 0 {
                        statusRowHairline
                    }
                    statusBriefSessionRow(ref)
                }

                ForEach(Array(activityItems.enumerated()), id: \.element.id) { index, item in
                    if !status.openPRs.isEmpty || !status.activeThreads.isEmpty || !status.sessions.isEmpty
                        || !extraBriefSessions.isEmpty || index > 0
                    {
                        statusRowHairline
                    }
                    statusFeedItemRow(item)
                }

                ForEach(Array(attachmentItems.enumerated()), id: \.element.id) { index, attachment in
                    if !status.openPRs.isEmpty || !status.activeThreads.isEmpty || !status.sessions.isEmpty
                        || !extraBriefSessions.isEmpty || !activityItems.isEmpty || index > 0
                    {
                        statusRowHairline
                    }
                    statusAttachmentDeltaRow(attachment)
                }
            }
        }
        .islandCard()
    }

    private func projectStatusHeaderTitle(_ status: UpdatesPage.ProjectStatus) -> some View {
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.micro, style: .continuous)
        return HStack(spacing: 8) {
            if let tile = status.tile {
                TileView(tile: tile, size: .chip)
            } else {
                Image(systemName: "folder")
                    .font(sizes.font(.caption2, weight: .bold))
                    .foregroundStyle(.inkSecond)
                    .frame(width: 20, height: 20)
                    .overlay(shape.strokeBorder(TodayLook.line(scheme), style: StrokeStyle(lineWidth: 1, dash: [3, 2])))
                    .accessibilityHidden(true)
            }
            VStack(alignment: .leading, spacing: 1) {
                if let path = status.path, !path.isEmpty {
                    Text(path)
                        .font(sizes.font(.caption2))
                        .foregroundStyle(.inkSecond)
                        .lineLimit(1)
                }
                Text(status.name)
                    .font(sizes.text.footnote.weight(.bold))
                    .foregroundStyle(.ink)
                    .lineLimit(1)
            }
        }
        .contentShape(Rectangle())
    }

    private var statusRowHairline: some View {
        Rectangle()
            .fill(TodayLook.line(scheme))
            .frame(height: 0.5)
            .padding(.leading, 16 + max(sizes.leadBox, 32) + 12)
    }

    private func statusSubsectionHeader(_ title: String, count: Int) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
            HStack(spacing: 6) {
                Text(title.uppercased())
                    .font(sizes.font(.caption2, weight: .semibold))
                    .foregroundStyle(.inkSecond)
                Text("\(count)")
                    .font(sizes.font(.caption2, weight: .semibold).monospacedDigit())
                    .foregroundStyle(.inkQuiet)
                Spacer(minLength: 4)
            }
            .padding(.horizontal, 12)
            .padding(.top, 8)
            .padding(.bottom, 2)
        }
    }

    private func statusSessionRow(_ session: AgentSession) -> some View {
        let statusLabel =
            switch session.state {
            case .failed: "Failed"
            case .waiting: "Waiting"
            case .running, .finished: "Running"
            }
        let detail = [session.tool, session.question ?? session.lastLine ?? statusLabel]
            .compactMap { $0 }
            .filter { !$0.isEmpty }
            .joined(separator: " · ")
        let tone: IslandTypeBadge.Tone =
            switch session.state {
            case .failed: .urgent
            case .waiting: .caution
            case .running, .finished: .moss
            }
        return IslandRow(
            title: session.name,
            line: detail,
            tap: .page,
            action: { nav.openDetail(.session(session), from: .updates) }
        ) {
            IslandTypeBadge(symbol: session.state == .failed ? "exclamationmark.triangle.fill" : "terminal.fill", tone: tone)
        } accessory: {
            if let threadID = session.resolvedThreadID, app?.island.canSendT3 == true {
                IslandRowActionButton(symbol: "arrow.up.circle", label: "Continue in T3", role: .primary) {
                    pane.send(.sendT3Message(threadID: threadID, prompt: "Continue on \(session.name)", taskID: nil, listID: session.list))
                }
            }
            if let url = session.url, !url.isEmpty {
                IslandRowActionButton(
                    symbol: Symbol.leaves.systemName,
                    label: session.tool.map { "Open in \($0)" } ?? "Open session",
                    role: .secondary
                ) {
                    pane.openURL(url)
                }
            }
        }
    }

    private func statusBriefSessionRow(_ ref: ProjectBrief.LinkedSessionRef) -> some View {
        let detail = [ref.host, ref.state, ref.tool, ref.lastLine]
            .compactMap { $0 }
            .filter { !$0.isEmpty }
            .joined(separator: " · ")
        return IslandRow(
            title: ref.title,
            line: detail.isEmpty ? nil : detail,
            tap: .none,
            action: {}
        ) {
            IslandTypeBadge(symbol: "terminal.fill", tone: .neutral)
        } accessory: {
            EmptyView()
        }
    }

    private func statusFeedItemRow(_ item: UpdateItem) -> some View {
        let subtitle = [item.source, item.day ?? item.time]
            .compactMap { $0 }
            .filter { !$0.isEmpty }
            .joined(separator: " · ")
        let firstURL = item.links.first?.url
        let entry = IslandUpdateEntry(id: item.id, item: item, projectID: TodayKinds.unfiled)
        return IslandRow(
            title: item.text,
            line: subtitle.isEmpty ? nil : subtitle,
            tap: .page,
            action: { nav.openDetail(.update(entry), from: .updates) }
        ) {
            IslandTypeBadge(symbol: item.recordKind.symbol, tone: .neutral)
        } accessory: {
            if let firstURL, !firstURL.isEmpty {
                IslandRowActionButton(symbol: Symbol.leaves.systemName, label: "Open source", role: .secondary) {
                    pane.openURL(firstURL)
                }
            }
        }
    }

    @ViewBuilder private func statusAttachmentDeltaRow(_ attachment: ContextAttachment) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Button {
                if let targetRoute = islandRoute(forRecordPath: attachment.target), islandHasPage(targetRoute, in: app) {
                    nav.openDetail(.route(targetRoute), from: .updates)
                } else {
                    nav.openDetail(.attachment(attachment), from: .updates)
                }
            } label: {
                HStack(alignment: .center, spacing: 8) {
                    IslandTypeBadge(symbol: "sparkles", tone: attachment.status == .error ? .urgent : .moss, sparkle: true)
                    VStack(alignment: .leading, spacing: 1) {
                        Text(attachment.title)
                            .font(sizes.text.rowTitle)
                            .foregroundStyle(.ink)
                            .lineLimit(2)
                        let meta = [attachment.badge, attachment.phase.rawValue.capitalized, attachment.updatedAt?.formatted(date: .omitted, time: .shortened)]
                            .compactMap { $0 }
                            .filter { !$0.isEmpty }
                            .joined(separator: " · ")
                        if !meta.isEmpty {
                            Text(meta)
                                .font(sizes.text.footnote)
                                .foregroundStyle(.inkSecond)
                                .lineLimit(1)
                        }
                    }
                    Spacer(minLength: 4)
                    Image(systemName: "chevron.right")
                        .font(sizes.font(.caption2, weight: .semibold))
                        .foregroundStyle(.inkQuiet)
                }
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            if let summary = attachment.summary, !summary.isEmpty {
                IslandCitedMarkdownText(text: summary, citations: attachment.citations)
                    .font(sizes.text.footnote)
                    .foregroundStyle(.ink)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if !attachment.citations.isEmpty || !attachment.links.isEmpty || !attachment.sources.isEmpty {
                IslandCitationsDisclosure(
                    citations: attachment.citations,
                    links: attachment.links,
                    sources: attachment.sources,
                    sourceTab: .updates
                )
            }
            if !attachment.sections.isEmpty {
                ForEach(attachment.sections) { section in
                    IslandContextSectionView(section: section, citations: attachment.citations)
                }
            }
            if let app, !attachment.actions.isEmpty {
                IslandContextActionsBar(
                    app: app,
                    actions: attachment.actions,
                    queuedAttachments: [],
                    recordPath: attachment.target,
                    title: attachment.title,
                    defaultScope: "attachment:\(attachment.id)"
                )
            }
        }
        .padding(12)
    }

    @ViewBuilder private func proposalRow(_ proposal: UpdatesPage.ProjectStatus.Proposal) -> some View {
        switch proposal.kind {
        case .suggestedTask:
            if let row = proposal.suggestedTask {
                let subtitleParts = [row.context, row.line].compactMap { $0 }.filter { !$0.isEmpty }
                let subtitle = subtitleParts.isEmpty ? "✨ Suggested" : "✨ " + subtitleParts.joined(separator: " · ")
                let badgeSymbol = row.originKind?.symbol ?? Glyph.task.systemName
                IslandRow(
                    title: row.title,
                    line: subtitle,
                    stripe: row.stripe,
                    tap: .page,
                    badges: row.badges,
                    horizonBadge: row.horizon,
                    action: { nav.openDetail(.route(row.opens), from: .updates) }
                ) {
                    IslandTypeBadge(symbol: badgeSymbol, tone: .moss, sparkle: true)
                } accessory: {
                    IslandTaskRowAccessory(row: row)
                }
            }

        case .patchRequest:
            let symbol = proposal.originKind?.symbol ?? "sparkles"
            IslandRow(
                title: proposal.title,
                line: proposal.subtitle,
                tap: proposal.patchApproval != nil ? .page : .none,
                action: {
                    if let approval = proposal.patchApproval {
                        nav.openDetail(.approval(approval), from: .updates)
                    }
                }
            ) {
                IslandTypeBadge(symbol: symbol, tone: .moss, sparkle: true)
            } accessory: {
                if let reject = proposal.secondaryAction {
                    IslandRowActionButton(button: reject, symbol: Symbol.thumbsDown.systemName, role: .secondary)
                }
                if let accept = proposal.primaryAction {
                    IslandRowActionButton(button: accept, symbol: Symbol.thumbsUp.systemName, role: .primary)
                }
            }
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
                    Button("Reset focus") {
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

    /// Agent activity or project work hidden by the active filter.
    @ViewBuilder private func hiddenActivity(byID: [String: IslandProjectOption], statuses: [UpdatesPage.ProjectStatus]) -> some View {
        let hiddenRun = feed.entries.contains {
            !$0.runs.isEmpty
                && !islandMatchesProjectAndPriority(
                    projectID: $0.projectID,
                    byID: byID,
                    picked: nav.selectedProjects,
                    scope: scope,
                    priorities: nav.tasksFlagFilters,
                    combineMode: nav.priorityCombineMode,
                    includeProjectPriority: nav.includeProjectPriority,
                    itemMatchesPriority: nil
                )
        }
        let hiddenStatus = statuses.contains {
            $0.hasContent
                && !islandMatchesProjectAndPriority(
                    projectID: $0.id,
                    byID: byID,
                    picked: nav.selectedProjects,
                    scope: scope,
                    priorities: nav.tasksFlagFilters,
                    combineMode: nav.priorityCombineMode,
                    includeProjectPriority: nav.includeProjectPriority,
                    itemMatchesPriority: nil
                )
        }
        if hiddenRun || hiddenStatus {
            Button("Show activity in all projects") {
                scope = .all
                nav.selectedProjects.removeAll()
                nav.tasksFlagFilters.removeAll()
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
