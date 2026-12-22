import SubstrateCore
import SubstrateUI
import SwiftUI
import TodayCore

/// Page 1 (`Now`):
/// - `Needs you`: one grouped card list of actionable items with typed icons, subtitles,
///   substrate record links (`IslandDetailPanel` sliding up from bottom), and uniform actions.
///   Completed sessions stay out; waiting/failed sessions use a checkbox to settle inline or open.
/// - `Earlier today`: folded summary of earlier completed items.
/// - `Schedule`: today's timeline (meetings + routines + now indicator), with clean subtle overlap text
///   and direct click-to-open in the bottom sliding panel.
struct IslandNowTab: View {
    @Environment(\.pane) private var pane
    @Environment(PaneViewState.self) private var state: PaneViewState?
    @Environment(\.sizes) private var sizes
    @Environment(\.islandOpenSettings) private var openSettings
    @Environment(IslandNav.self) private var envNav: IslandNav?
    @State private var fallbackNav = IslandNav()

    var app: TodayPresentation
    @Binding var scope: IslandScope
    var isSyncing = false

    init(app: TodayPresentation, scope: Binding<IslandScope> = .constant(.all), isSyncing: Bool = false) {
        self.app = app
        self._scope = scope
        self.isSyncing = isSyncing
    }

    private var nav: IslandNav { envNav ?? fallbackNav }
    private var now: IslandNowPresentation { app.island.now }
    private var globalFilter: IslandGlobalFilterModel { IslandGlobalFilterModel(app: app, nav: nav, scope: scope) }

    var body: some View {
        let model = globalFilter
        let filteredNeedsYou = now.needsYou.filter { model.matchesNeedsYou($0) }
        let headerLine = model.hasNowFilters ? "\(app.pane.bar.date) · \(filteredNeedsYou.count) matching" : app.pane.bar.date
        IslandHeader(title: "Today", line: headerLine, isSyncing: isSyncing) {
            IslandIconButton(symbol: "wand.and.stars", label: "Automations & playbooks", on: nav.sheet == .detail(.playbooks)) {
                nav.openDetail(.playbooks, from: .now)
            }
            .help("Automations & playbooks (\(app.island.playbooks.count))")
            #if !os(macOS)
            if let openSettings {
                IslandIconButton(symbol: Symbol.settings.systemName, label: "Settings", action: openSettings)
            }
            #endif
        }
        morningBriefSection()
        needsYou(items: filteredNeedsYou, model: model)
        calendarClashesBanner()
        upcomingAutomationsSection()
        inProgress(model: model)
        schedule()
    }

    // MARK: - Morning Brief

    @ViewBuilder private func morningBriefSection() -> some View {
        if !now.dayBriefs.isEmpty {
            IslandSection(id: "now:morning-brief", title: "Daily brief") {
                VStack(alignment: .leading, spacing: sizes.gap) {
                    ForEach(now.dayBriefs) { brief in
                        morningBriefCard(brief)
                    }
                }
            }
        }
    }

    private func morningBriefCard(_ brief: ContextAttachment) -> some View {
        let detailsOpen = nav.isOpen("daybrief:\(brief.id)")
        let isRefreshing = brief.status == .requested || brief.status == .running
        let statusPill: (String, InlineBadge.Tone)? =
            switch brief.status {
            case .ready, .requested, .running: nil
            case .waiting: ("Waiting", .warning)
            case .error: ("Failed", .attention)
            case .queued, .skipped: (brief.status.rawValue.capitalized, .neutral)
            }

        return VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .center, spacing: 8) {
                Image(systemName: "sparkles")
                    .font(sizes.font(.caption, weight: .semibold))
                    .foregroundStyle(.mossWords)
                Text(brief.title.isEmpty ? (brief.badge ?? "Daily brief") : brief.title)
                    .font(sizes.font(.subheadline, weight: .semibold))
                    .foregroundStyle(.ink)
                    .lineLimit(2)
                Spacer(minLength: 4)
                if let statusPill {
                    IslandInlinePillView(text: statusPill.0, tone: statusPill.1)
                }
                if let updated = brief.updatedAt {
                    Text(updated.formatted(date: .omitted, time: .shortened))
                        .font(sizes.font(.caption2))
                        .foregroundStyle(.inkSecond)
                }
                IslandActionButton(
                    symbol: isRefreshing ? nil : "arrow.clockwise",
                    label: isRefreshing ? "Refreshing…" : "Refresh",
                    prominent: false,
                    busy: isRefreshing
                ) {
                    pane.send(.runAttachment(id: brief.id, version: brief.version))
                }
                .help("Refresh daily brief")
                .accessibilityLabel("Refresh daily brief")
            }

            if brief.status == .error, let err = brief.error, !err.isEmpty {
                Text(err)
                    .font(sizes.text.footnote)
                    .foregroundStyle(.urgentWords)
                    .fixedSize(horizontal: false, vertical: true)
            }

            if let summary = brief.summary, !summary.isEmpty {
                IslandCitedMarkdownText(text: summary, citations: brief.citations)
                    .font(sizes.text.footnote)
                    .foregroundStyle(.ink)
                    .fixedSize(horizontal: false, vertical: true)
            }

            if !brief.actions.isEmpty {
                IslandContextActionsBar(
                    app: app,
                    actions: brief.actions,
                    recordPath: "\(brief.kind)/\(brief.id)",
                    title: brief.title,
                    defaultScope: "today"
                )
            }

            if !brief.citations.isEmpty || !brief.links.isEmpty || !brief.sources.isEmpty {
                IslandCitationsDisclosure(
                    citations: brief.citations,
                    links: brief.links,
                    sources: brief.sources,
                    sourceTab: .now
                )
            }

            if !brief.sections.isEmpty {
                Button {
                    nav.flip("daybrief:\(brief.id)")
                } label: {
                    HStack(spacing: 5) {
                        Image(systemName: "chevron.right")
                            .font(.system(size: 9, weight: .bold))
                            .rotationEffect(.degrees(detailsOpen ? 90 : 0))
                        Text(detailsOpen ? "Hide details" : "Details (\(brief.sections.count))")
                            .font(sizes.font(.caption, weight: .semibold))
                    }
                    .foregroundStyle(.inkSecond)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                if detailsOpen {
                    VStack(alignment: .leading, spacing: 8) {
                        ForEach(brief.sections) { section in
                            IslandContextSectionView(section: section, citations: brief.citations)
                        }
                    }
                    .padding(.top, 2)
                }
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(TodayLook.mossFill.color.opacity(0.45))
        .islandCard()
    }

    // MARK: - Calendar Clashes & Upcoming Automations

    @ViewBuilder private func calendarClashesBanner() -> some View {
        if !now.calendarClashes.isEmpty {
            IslandSection(id: "now:clashes", title: "Calendar clashes", count: "\(now.calendarClashes.count)") {
                IslandList(items: now.calendarClashes) { clash in
                    IslandRow(
                        title: "\(clash.firstTitle) \u{2715} \(clash.secondTitle)",
                        line: "Overlapping · \(clash.time)",
                        tap: .page,
                        action: { nav.openDetail(.route(.meeting(clash.firstID)), from: .now) },
                        lead: {
                            IslandTypeBadge(symbol: "rectangle.on.rectangle", tone: .caution)
                        },
                        accessory: { EmptyView() }
                    )
                }
            }
        }
    }

    private enum UpcomingAutomationRow: Identifiable {
        case scheduled(ScheduledActionItem)
        case attachment(ContextAttachment)

        var id: String {
            switch self {
            case let .scheduled(item): "scheduled:\(item.id)"
            case let .attachment(item): "attachment:\(item.id)"
            }
        }

        var sortDate: Date {
            switch self {
            case let .scheduled(item): item.runAt
            case let .attachment(item): item.scheduledFor ?? item.updatedAt ?? .distantFuture
            }
        }
    }

    @ViewBuilder private func upcomingAutomationsSection() -> some View {
        let items: [UpcomingAutomationRow] =
            (now.upcomingScheduledActions.map(UpcomingAutomationRow.scheduled)
            + now.queuedAttachments.map(UpcomingAutomationRow.attachment)).sorted { ($0.sortDate, $0.id) < ($1.sortDate, $1.id) }

        if !items.isEmpty {
            let hasActiveRun = items.contains { item in
                if case let .attachment(attachment) = item {
                    return attachment.status == .running || attachment.status == .requested || attachment.status == .error
                }
                return false
            }
            IslandSection(
                id: "now:automations",
                title: "Upcoming automations",
                count: "\(items.count)",
                startsFolded: !hasActiveRun
            ) {
                IslandList(items: items) { item in
                    switch item {
                    case let .scheduled(action):
                        let timeWord = action.runAt.formatted(date: .omitted, time: .shortened)
                        let rruleCue = action.rrule != nil ? "Recurring" : nil
                        let detail = [timeWord, rruleCue, action.actionSummary].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
                        let targetRoute = islandRoute(forRecordPath: action.subject)
                        let targetLoaded = targetRoute.map { islandHasPage($0, in: app) } ?? false
                        let fallbackAttachment: ContextAttachment? = {
                            guard !targetLoaded, let subject = action.subject, let ref = RecordReference(path: subject) else { return nil }
                            return islandBestAttachment(matchingRecordID: ref.recordID, path: subject, in: app)
                        }()
                        let consoleURL = action.subject.flatMap { SourcePages.console(app.server, path: $0) }
                        let canTap = targetLoaded || fallbackAttachment != nil || consoleURL != nil
                        IslandRow(
                            title: action.label,
                            line: detail,
                            tap: canTap ? .page : .none,
                            action: {
                                if let targetRoute, targetLoaded {
                                    nav.openDetail(.route(targetRoute), from: .now)
                                } else if let fallbackAttachment {
                                    nav.openDetail(.attachment(fallbackAttachment), from: .now)
                                } else if let consoleURL {
                                    pane.openURL(consoleURL)
                                }
                            },
                            lead: {
                                IslandTypeBadge(symbol: "clock.arrow.circlepath", tone: action.enabled ? .accent : .neutral)
                            },
                            accessory: {
                                IslandRowActionButton(symbol: "xmark", label: "Cancel scheduled action", role: .secondary) {
                                    pane.send(.cancelScheduledAction(id: action.id, version: action.version))
                                }
                            }
                        )

                    case let .attachment(attachment):
                        let timeWord = attachment.scheduledFor.map { date in
                            Calendar.current.isDateInToday(date)
                                ? date.formatted(date: .omitted, time: .shortened)
                                : date.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated).hour().minute())
                        }
                        let statusText: String =
                            switch attachment.status {
                            case .queued:
                                timeWord.map { "Runs automatically at \($0)" } ?? "Runs automatically"
                            case .requested:
                                "Starting run"
                            case .running:
                                "Running now"
                            case .waiting:
                                timeWord.map { "Waiting on transcript · \($0)" } ?? "Waiting on transcript"
                            case .error:
                                timeWord.map { "Failed · \($0)" } ?? "Failed"
                            case .ready:
                                timeWord.map { "Ready · \($0)" } ?? "Ready"
                            case .skipped:
                                timeWord.map { "Skipped · \($0)" } ?? "Skipped"
                            }
                        let note = attachment.error ?? attachment.summary
                        let detail = [statusText, note]
                            .compactMap { $0 }
                            .filter { !$0.isEmpty }
                            .joined(separator: " · ")
                        let targetRoute = islandRoute(forRecordPath: attachment.target)
                        let targetLoaded = targetRoute.map { islandHasPage($0, in: app) } ?? false
                        IslandRow(
                            title: attachment.title,
                            line: detail,
                            tap: .page,
                            action: {
                                if let targetRoute, targetLoaded {
                                    nav.openDetail(.route(targetRoute), from: .now)
                                } else {
                                    nav.openDetail(.attachment(attachment), from: .now)
                                }
                            },
                            lead: {
                                IslandTypeBadge(
                                    symbol: "sparkles",
                                    tone: attachment.status == .error ? .urgent : .moss,
                                    sparkle: true
                                )
                            },
                            accessory: {
                                if attachment.status == .queued || attachment.status == .waiting || attachment.status == .error {
                                    IslandRowActionButton(
                                        symbol: "play.fill",
                                        label: "Run now",
                                        role: attachment.status == .error ? .primary : .secondary
                                    ) {
                                        pane.send(.runAttachment(id: attachment.id, version: attachment.version))
                                    }
                                    IslandRowActionButton(symbol: "forward.end", label: "Skip", role: .secondary) {
                                        pane.send(.skipAttachment(id: attachment.id, version: attachment.version))
                                    }
                                }
                            }
                        )
                    }
                }
            }
        }
    }

    // MARK: - Needs you

    @ViewBuilder private func needsYou(items: [IslandNeedsYouItem], model: IslandGlobalFilterModel) -> some View {
        if !items.isEmpty {
            let groups = IslandProjectGroup.group(items, preserveItemOrder: true) { $0.project }
            let shownSuggestedCount = items.reduce(0) {
                $0 + ($1.nestedItems.isEmpty ? ($1.kind == .suggestedTask ? 1 : 0) : $1.nestedItems.count)
            }
            IslandSection(id: "now:needs-you", title: "Needs you", count: "\(items.count)") {
                VStack(alignment: .leading, spacing: 8) {
                    IslandGroupedList(groups: groups) { item in
                        needsYouRow(item)
                    }
                    if !model.hasNowFilters, now.totalSuggestedCount > shownSuggestedCount {
                        Button("See all \(now.totalSuggestedCount) suggested in Tasks") {
                            withAnimation(Island.motion) {
                                nav.tasksMode = .suggested
                                nav.tab = .tasks
                            }
                        }
                        .buttonStyle(.today(.small))
                        .padding(.horizontal, 4)
                    }
                }
            }
        } else if !now.needsYou.isEmpty, model.hasNowFilters {
            IslandSection(id: "now:needs-you", title: "Needs you", count: "0") {
                VStack(alignment: .leading, spacing: 10) {
                    Text("No items match your focus.")
                        .font(sizes.text.body)
                        .foregroundStyle(.inkSecond)
                    Button("Reset focus") {
                        withAnimation(Island.motion) {
                            IslandGlobalFilterModel.reset(nav: nav, scope: $scope)
                        }
                    }
                    .buttonStyle(.today(.small))
                }
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
                .islandCard()
            }
        }
    }

    @ViewBuilder private func needsYouRow(_ item: IslandNeedsYouItem) -> some View {
        if !item.nestedItems.isEmpty {
            VStack(alignment: .leading, spacing: 0) {
                IslandRow(
                    title: item.title,
                    line: item.subtitle.isEmpty ? item.kind.label : item.subtitle,
                    tap: .none,
                    action: {},
                    lead: {
                        IslandTypeBadge(symbol: item.recordSymbol ?? item.kind.symbol, tone: .moss, sparkle: true)
                    },
                    accessory: {
                        if let url = item.originURL, !url.isEmpty {
                            IslandRowActionButton(
                                symbol: Symbol.leaves.systemName,
                                label: item.originKind.map { "Open in \($0.label)" } ?? "Open source",
                                role: .secondary
                            ) {
                                pane.openURL(url)
                            }
                        }
                    }
                )
                ForEach(item.nestedItems) { child in
                    IslandNestedNeedsYouTaskRow(
                        child: child,
                        open: { openDetail(for: child.target) },
                        accessory: { needsYouAccessory(child) }
                    )
                }
            }
        } else {
            let baseSubtitle = item.subtitle.isEmpty ? item.kind.label : item.subtitle
            let line =
                if item.kind == .proposedChange && item.suggestedChanges.isEmpty && !baseSubtitle.hasPrefix("✨") {
                    "✨ " + baseSubtitle
                } else {
                    baseSubtitle
                }
            let hasSparkle = item.isSuggested || item.kind == .proposedChange || item.kind == .toolApproval || !item.suggestedChanges.isEmpty
            let tone: IslandTypeBadge.Tone = item.isSuggested ? .moss : badgeTone(item.kind)
            let picker = projectPicker(for: item)
            IslandRow(
                title: item.title,
                line: line,
                assignProject: item.project == nil ? picker : nil,
                tap: .page,
                suggestions: item.suggestedChanges,
                onInspectSuggestion: { nav.openDetail(.approval($0), from: .now) },
                action: { openDetail(for: item.target) },
                lead: {
                    IslandTypeBadge(symbol: item.recordSymbol ?? item.kind.symbol, tone: tone, sparkle: hasSparkle)
                },
                accessory: {
                    needsYouAccessory(item)
                }
            )
            .islandProjectContextMenu(chip: item.project, picker: picker)
        }
    }

    private func projectPicker(for item: IslandNeedsYouItem) -> IslandRowProjectPicker? {
        let projectTree = app.island.assignableProjectTree
        switch item.kind {
        case .urgentTask, .actionTask, .proposedChange, .suggestedTask:
            guard item.nestedItems.isEmpty, case let .route(.task(taskID)) = item.target else { return nil }
            let selected = item.project?.suggested == false ? item.project?.id : nil
            return IslandRowProjectPicker(
                itemTitle: item.title,
                projectTree: projectTree,
                selectedID: selected,
                enabled: !projectTree.isEmpty
            ) { projectID in
                pane.send(.setProject(task: taskID, project: projectID))
            }
        case .waitingSession, .failedSession:
            guard case let .session(session) = item.target else { return nil }
            return IslandRowProjectPicker(
                itemTitle: session.name,
                projectTree: projectTree,
                selectedID: session.list,
                enabled: app.island.canSetSessionProject && !projectTree.isEmpty,
                disabledReason: app.island.canSetSessionProject ? nil : "Waiting for server upgrade (today v10)"
            ) { projectID in
                pane.send(.setSessionProject(session: session.id, project: projectID))
            }
        case .toolApproval:
            return nil
        }
    }

    @ViewBuilder private func needsYouAccessory(_ item: IslandNeedsYouItem) -> some View {
        if item.kind == .suggestedTask {
            // As its row in Tasks ends: the way to dismiss it, then a task's tick. Nothing accepts it first.
            if let dismiss = item.secondaryAction {
                IslandRowActionButton(button: dismiss, symbol: Symbol.thumbsDown.systemName, role: .secondary)
            }
            if let done = item.primaryAction { IslandRowTick(button: done) }
        } else if let secondary = item.secondaryAction {
            // A request is a decision: yes or no.
            let dismissSymbol = item.isSuggested ? Symbol.thumbsDown.systemName : Symbol.dismiss.systemName
            let acceptSymbol = item.isSuggested ? Symbol.thumbsUp.systemName : Symbol.tick.systemName
            IslandRowActionButton(button: secondary, symbol: dismissSymbol, role: .secondary)
            if let primary = item.primaryAction {
                IslandRowActionButton(button: primary, symbol: acceptSymbol, role: .primary)
            }
        } else {
            if case let .session(session) = item.target, let url = session.url, !url.isEmpty {
                IslandRowActionButton(
                    symbol: Symbol.leaves.systemName,
                    label: session.tool.map { "Open in \($0)" } ?? "Open session",
                    role: .secondary
                ) {
                    pane.openURL(url)
                }
            }
            if let primary = item.primaryAction {
                if primary.iconOnly && primary.glyph == .done {
                    IslandRowTick(button: primary)
                } else {
                    IslandRowActionButton(button: primary)
                }
            }
        }
    }

    private func badgeTone(_ kind: IslandNeedsYouKind) -> IslandTypeBadge.Tone {
        switch kind {
        case .toolApproval, .waitingSession: .caution
        case .proposedChange, .suggestedTask: .moss
        case .failedSession, .urgentTask: .urgent
        case .actionTask: .accent
        }
    }

    private func openDetail(for target: IslandNeedsYouTarget) {
        switch target {
        case let .route(route): nav.openDetail(.route(route), from: .now)
        case let .approval(approval): nav.openDetail(.approval(approval), from: .now)
        case let .session(session): nav.openDetail(.session(session), from: .now)
        }
    }

    // MARK: - In progress

    @ViewBuilder private func inProgress(model: IslandGlobalFilterModel) -> some View {
        let filteredSessions = now.runningSessions.filter { model.matchesRunningSession($0) }
        let includeRuns =
            nav.selectedProjects.isEmpty && scope == .all && nav.tasksFlagFilters.isEmpty
            && (nav.sourceFilter == nil || nav.sourceFilter == .agentRun)
        let filteredRuns = includeRuns ? now.runningRuns : []
        let total = filteredSessions.count + filteredRuns.count
        if total > 0 {
            IslandSection(id: "now:in-progress", title: "In progress", count: "\(total)") {
                VStack(spacing: sizes.gap) {
                    if !filteredSessions.isEmpty {
                        let groups = IslandProjectGroup.group(filteredSessions, preserveItemOrder: true) { app.island.sessionProjects[$0.id] }
                        IslandGroupedList(groups: groups) { runningSessionRow($0) }
                    }
                    if !filteredRuns.isEmpty {
                        IslandList(items: filteredRuns) { runningRunRow($0) }
                    }
                }
            }
        }
    }

    private func runningRunRow(_ run: AgentRunPresentation) -> some View {
        let lastStep = run.steps.last.map { $0.callable ?? $0.tool }
        let detail = [run.agentName, run.statusLabel, lastStep]
            .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
        return IslandRow(
            title: run.title.isEmpty ? run.actionTitle : run.title,
            line: detail.isEmpty ? run.statusLabel : detail,
            tap: .page,
            action: { nav.openDetail(.run(run), from: .now) },
            lead: {
                IslandTypeBadge(symbol: "sparkles", tone: .moss)
            },
            accessory: {
                if let door = run.chat, let chat = pane.chat {
                    IslandRowActionButton(symbol: "bubble.left.fill", label: "Open thread", role: .secondary) {
                        chat(door, nil)
                    }
                }
                if let stop = run.stop {
                    IslandRowActionButton(button: stop, symbol: "stop.fill", role: .secondary)
                }
            }
        )
    }

    private func runningSessionRow(_ session: AgentSession) -> some View {
        let chip = app.island.sessionProjects[session.id]
        let detail = [chip == nil ? session.project : nil, session.tool, session.lastLine]
            .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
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
        return IslandRow(
            title: session.name,
            line: detail.isEmpty ? "Running" : detail,
            assignProject: chip == nil ? picker : nil,
            tap: .page,
            action: { nav.openDetail(.session(session), from: .now) },
            lead: {
                IslandTypeBadge(symbol: "terminal.fill", tone: .accent)
            },
            accessory: {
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
        )
        .islandProjectContextMenu(chip: chip, picker: picker)
    }

    // MARK: - Schedule & Earlier today

    @ViewBuilder private func schedule() -> some View {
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
        let rawTimeline = now.timeline.filter(Self.showsInSchedule)
        let hasScheduledRow = rawTimeline.contains(where: Self.isScheduledRow)
        let timeline = hasScheduledRow ? rawTimeline : rawTimeline.filter { if case .now = $0 { false } else { true } }
        let count = timeline.count(where: Self.isScheduledRow)
        IslandSection(id: "now:schedule", title: "Schedule", count: count == 0 ? nil : "\(count)") {
            if timeline.isEmpty {
                if app.island.isLoading {
                    HStack(spacing: 8) {
                        ProgressView().controlSize(.small)
                        Text("Loading your day…")
                            .font(sizes.text.body)
                            .foregroundStyle(.inkSecond)
                    }
                    .padding(12)
                    .islandCard()
                } else {
                    Text("Nothing else today.")
                        .font(sizes.text.body)
                        .foregroundStyle(.inkSecond)
                        .padding(12)
                        .islandCard()
                }
            } else {
                IslandList(items: timeline) { item in
                    switch item {
                    case let .meeting(meeting): meetingRow(meeting, done: meeting.ended)
                    case let .row(row): dayRow(row, key: "schedule", done: row.state == .done)
                    case let .now(line): NowLineView(now: line).padding(.vertical, 6)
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
        case .now, .note: true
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

    private func dayRow(_ row: Row, route: TodayRoute? = nil, key: String, done: Bool = false) -> some View {
        let id = "island:\(key):" + row.id
        let resolvedRoute = route ?? routeForRow(row)
        let hasPage = resolvedRoute != nil
        let openInline = !hasPage && row.trailing != .waits && nav.isOpen(id)
        let line = [
            row.time,
            row.project.map { IslandProjectOption.short($0.name) } ?? row.place ?? row.context,
            openInline && row.lineInCard ? nil : row.line,
        ]
        .compactMap(\.self).joined(separator: " · ")
        let settled = state?.phase(row.id) == .settled
        return IslandRow(
            title: row.title,
            line: line,
            tap: row.trailing == .waits ? .none : (hasPage ? .page : .expand),
            open: openInline,
            dim: done || settled,
            action: {
                if let resolvedRoute {
                    nav.openDetail(.route(resolvedRoute), from: .now)
                } else {
                    nav.flip(id)
                }
            },
            lead: {
                dayRowBadge(row, done: done)
            },
            accessory: {
                if case let .tick(tick) = row.trailing { IslandRowTick(button: tick) }
            },
            opened: {
                RowBodyView(row: row).padding(.leading, max(sizes.leadBox, 32) + 12)
            }
        )
    }

    private func routeForRow(_ row: Row) -> TodayRoute? {
        switch row.body {
        case let .heard(heard): return .task(heard.id)
        case .task:
            let raw = row.id.hasPrefix("task:") ? String(row.id.dropFirst("task:".count)) : row.id
            return .task(raw)
        default:
            return nil
        }
    }

    private func dayRowBadge(_ row: Row, done: Bool) -> some View {
        switch row.body {
        case .routine: return IslandTypeBadge(symbol: "repeat", tone: done ? .neutral : .accent)
        case .wrap: return IslandTypeBadge(symbol: "moon.stars", tone: .neutral)
        case .session: return IslandTypeBadge(symbol: "terminal.fill", tone: done ? .neutral : .caution)
        default: return IslandTypeBadge(symbol: Glyph.task.systemName, tone: .neutral)
        }
    }

    private func meetingRow(_ meeting: MeetingRow, done: Bool) -> some View {
        let overlaps = meeting.hasOverlap
        let context = app.island.meetingContexts[meeting.id]
        let rowID = "now-meeting:\(meeting.id)"
        let expanded = nav.isOpen(rowID)
        let timing = "\(meeting.start)–\(meeting.end)"
        let line = [
            timing,
            meeting.project.map { IslandProjectOption.short($0.name) },
            meeting.line ?? context?.summary ?? meeting.card.purpose,
            meeting.attendance,
        ]
        .compactMap(\.self).joined(separator: " · ")
        let caution: String? = overlaps ? (meeting.overlapNote ?? "Overlaps another meeting") : nil
        let statusBadges: [InlineBadge] = {
            if let badge = context?.badge, !badge.isEmpty {
                return [InlineBadge(id: "ctx:\(meeting.id)", kind: .info, label: badge, tone: context?.badgeTone ?? .neutral)]
            }
            return []
        }()
        return IslandRow(
            title: meeting.title,
            line: line,
            cautionLine: caution,
            tap: .expand,
            open: expanded,
            dim: done,
            badges: statusBadges,
            conversations: context?.conversations ?? [],
            action: { nav.flip(rowID) },
            lead: {
                IslandTypeBadge(
                    symbol: overlaps ? "calendar.badge.exclamationmark" : "calendar",
                    tone: overlaps ? .caution : .neutral
                )
            },
            accessory: {
                if let join = meeting.card.join, !done {
                    IslandRowActionButton(
                        button: join,
                        symbol: "video.fill",
                        role: (meeting.live || join.role == .primary) ? .primary : .secondary
                    )
                }
            },
            opened: {
                VStack(alignment: .leading, spacing: 10) {
                    IslandMeetingInlineBody(app: app, meeting: meeting, context: context)
                    HStack {
                        Spacer()
                        Button {
                            nav.openDetail(.route(.meeting(meeting.id)), from: .now)
                        } label: {
                            Label("Open meeting card", systemImage: "arrow.up.right.square")
                                .font(sizes.font(.caption2, weight: .medium))
                                .foregroundStyle(.inkSecond)
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(.leading, max(sizes.leadBox, 32) + 12)
            }
        )
    }
}

/// One suggested task extracted from a shared multi-ask message, nested beneath its origin row.
private struct IslandNestedNeedsYouTaskRow<Accessory: View>: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme

    var child: IslandNeedsYouItem
    var open: () -> Void
    @ViewBuilder var accessory: () -> Accessory

    #if os(macOS)
    @State private var hovering = false
    #else
    private let hovering = false
    #endif

    private var leadWidth: CGFloat { max(sizes.leadBox, 32) }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
            HStack(alignment: .center, spacing: 0) {
                Button(action: open) {
                    HStack(alignment: .center, spacing: 12) {
                        HStack(spacing: 5) {
                            Capsule()
                                .fill(TodayLook.moss.color.opacity(0.7))
                                .frame(width: 2, height: 18)
                            Image(systemName: "sparkles")
                                .font(.system(size: 11 * min(sizes.scale, 1.2), weight: .semibold))
                                .foregroundStyle(.mossWords)
                        }
                        .frame(width: leadWidth, alignment: .trailing)

                        VStack(alignment: .leading, spacing: 2) {
                            Text(child.title)
                                .font(sizes.text.footnote.weight(.semibold))
                                .foregroundStyle(.ink)
                                .lineLimit(2)
                                .multilineTextAlignment(.leading)
                            if !child.subtitle.isEmpty {
                                Text(child.subtitle)
                                    .font(sizes.text.footnote)
                                    .foregroundStyle(.inkSecond)
                                    .lineLimit(2)
                                    .multilineTextAlignment(.leading)
                            }
                        }

                        Spacer(minLength: 4)
                        Image(systemName: "chevron.right")
                            .font(sizes.text.footnote.weight(.semibold))
                            .foregroundStyle(.inkQuiet)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)

                HStack(spacing: IslandRowActionMetrics.spacing(sizes)) {
                    accessory()
                }
                .padding(.leading, 8)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 8)
            .background(
                TodayLook.mossFill.color.opacity(
                    hovering ? (scheme == .dark ? 0.55 : 0.48) : (scheme == .dark ? 0.30 : 0.24)),
                in: Rectangle()
            )
            #if os(macOS)
            .onHover { hovering = $0 }
            #endif
        }
    }
}
