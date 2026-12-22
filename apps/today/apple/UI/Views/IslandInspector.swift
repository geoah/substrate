import SubstrateCore
import SubstrateUI
import SwiftUI
import TodayCore

/// One current explanation and a direct way back to the source. The rest
/// of the record stays available under the task's own disclosure.
struct TaskInspectorOverview {
    let work: ContextAttachment?
    let summary: String?
    let source: ContextAttachment.Link?

    init(page: TaskPage, context: TaskInlineContext?) {
        let work = context?.attachments.first { $0.id == "work-\(page.id)" && $0.phase == .live && $0.status == .ready }
        self.work = work
        let next = work?.badge == "Ready" ? work?.sections.first { $0.id == "work-next" }?.body : nil
        let candidates = [
            next, work?.summary, work == nil ? context?.summary : nil, page.card.details,
            page.suggestion?.quote, page.suggestion?.proof, page.card.why,
        ]
        summary = candidates.compactMap { $0?.trimmingCharacters(in: .whitespacesAndNewlines) }
            .first { !$0.isEmpty && $0 != page.title && $0 != page.line && $0 != page.card.closure?.reason }

        let reply = page.suggestion?.reply ?? page.card.reply
        let origins = (page.suggestion?.links ?? []) + page.card.links + (reply?.ask.links ?? [])
        if let link = origins.first(where: { !$0.url.isEmpty && $0.title != "Record" }) {
            source = .init(id: link.id, label: link.title, url: link.url)
        } else if let link = (work?.links ?? context?.links)?.first(where: {
            $0.kind != .session && ($0.url?.isEmpty == false || $0.record?.isEmpty == false)
        }) {
            // Only use a diff matched to the exact PR and task version by TaskReview.
            // The PR record remains accessible in More details.
            if let review = context?.review, link.record == review.record,
                let diff = work?.actions.first(where: { $0.id == "work-diff" && $0.kind == .openurl }),
                let url = diff.url, url == (link.url ?? "") + "/files"
            {
                source = .init(id: diff.id, label: "View changes", kind: .pr, url: url)
            } else {
                source = link
            }
        } else {
            source = origins.first(where: { !$0.url.isEmpty }).map { .init(id: $0.id, label: $0.title, url: $0.url) }
        }
    }

    var actions: [ContextAttachment.Action] {
        (work?.actions ?? []).filter { action in
            if TaskInlineContext.isMossThreadAction(action) { return false }
            if action.kind == .openurl, let url = action.url, source?.record == nil, source?.url == url { return false }
            return true
        }
    }

    func text(expanded: Bool) -> String? {
        guard !expanded, let summary else { return summary }
        // Markdown renders a view per block, so a line limit alone still draws every paragraph.
        return summary.split(whereSeparator: \.isNewline).first.map(String.init)
    }

    static func needsAttention(_ prep: TaskCard.PrepCard) -> Bool {
        switch prep.state {
        case .requested, .countdown, .executing, .failed: true
        case .ready, .none, .approved, .dismissed: false
        }
    }

    static func needsAttention(_ reply: ReplyCard) -> Bool {
        reply.notice != nil || reply.field?.text.isEmpty == false || [.counting, .sending, .doubt].contains(reply.state)
    }
}

/// Each destination belongs to one list, even when it arrives through a
/// task, a work card and a numbered citation. The primary link stays above.
struct TaskInspectorSections {
    var reason: String?
    var quote: String?
    var proof: String?
    var related: [RelatedRecord] = []
    var relatedLinks: [IslandReferenceItem] = []
    var references: [IslandReferenceItem] = []
    var workSummary: String?
    var notes: [ContextAttachment.Section] = []

    init(page: TaskPage, overview: TaskInspectorOverview, context: TaskInlineContext?, sessions: [AgentSession]) {
        let card = page.card
        let suggestion = page.suggestion
        let work = overview.work
        var shown = Set([page.title, page.line, overview.summary, suggestion?.waiting, suggestion?.doubt].compactMap { $0 })
        func additional(_ value: String?) -> String? {
            guard let text = value?.trimmingCharacters(in: .whitespacesAndNewlines), !text.isEmpty, shown.insert(text).inserted else { return nil }
            return text
        }
        reason = additional(suggestion?.options.rows.first(where: \.suggested)?.reason ?? suggestion?.reason) ?? additional(card.why)
        proof = additional(suggestion?.proof ?? suggestion?.reply?.ask.quote)
        quote = additional(suggestion?.quote)
        if let work {
            notes = work.sections.filter { section in
                if sessions.contains(where: { section.id == "session-" + $0.id }) { return false }
                return additional(section.body) != nil || section.copyable
            }
            workSummary = additional(work.summary)
        }

        var paths = Set(sessions.map(\.path))
        var urls = Set(sessions.compactMap(\.url))
        paths.insert(TodayKinds.task + "/" + page.id)
        for pr in context?.openPullRequests ?? [] {
            if let record = pr.record { paths.insert(record) }
            if let url = pr.url { urls.insert(url) }
        }
        if let record = overview.source?.record { paths.insert(record) }
        if let url = overview.source?.url { urls.insert(url) }
        if let context, context.evidenceTarget != nil {
            for file in context.evidenceFiles { paths.insert(TodayKinds.evidenceFile + "/" + file.id) }
        }
        let steps = Set(card.steps?.items.map(\.id) ?? [])
        for id in steps { paths.insert(TodayKinds.task + "/" + id) }
        var routes = Set<TodayRoute>()
        var links = work?.links ?? []
        // The inline context also aggregates older attachments. When a live
        // card exists, include only the task's own additional links from it.
        for link in context?.links ?? [] where work == nil || link.id.hasPrefix("origin-") || link.id.hasPrefix("artifact-") || link.id.hasPrefix("task-url-") {
            links.append(link)
        }
        for link in card.links + (suggestion?.links ?? []) {
            links.append(.init(id: "source-" + link.id, label: link.title, url: link.url))
        }
        for row in card.related {
            if row.id.hasPrefix("session:"), sessions.contains(where: { "session:" + $0.id == row.id }) { continue }
            if case let .task(id) = row.opens, steps.contains(id) || id == page.id { continue }
            if let route = row.opens, !routes.insert(route).inserted { continue }
            if let url = row.url, !url.isEmpty, row.opens == nil {
                let kind: ContextAttachment.Link.Kind = row.kind == .githubPR ? .pr : .other
                links.append(.init(id: row.id, label: row.title, kind: kind, url: url))
            } else if row.opens == nil, row.id.hasPrefix("origin:") || row.id.hasPrefix("artifact:"),
                let path = row.id.split(separator: ":", maxSplits: 1).last.map(String.init), RecordReference(path: path) != nil
            {
                links.append(.init(id: row.id, label: row.title, kind: row.kind == .githubPR ? .pr : .other, record: path))
            } else {
                related.append(row)
                if let url = row.url { urls.insert(url) }
            }
        }
        let workLinks = links.filter { $0.kind == .pr || $0.kind == .session }
        let sources = (work?.sources ?? []).filter { RecordReference(path: $0) != nil }
        let items = IslandReferenceItem.build(citations: work?.citations ?? [], links: links, sources: sources)
        for item in items {
            let path = item.path.flatMap { RecordReference(path: $0) == nil ? nil : $0 }
            let url = item.url.flatMap { $0.isEmpty ? nil : $0 }
            guard path != nil || url != nil else { continue }
            let freshPath = path.map { paths.insert($0).inserted } ?? true
            let freshURL = url.map { urls.insert($0).inserted } ?? true
            guard freshPath && freshURL else { continue }
            if workLinks.contains(where: { (path != nil && $0.record == path) || (url != nil && $0.url == url) })
                || path?.hasPrefix(TodayKinds.task + "/") == true || path?.hasPrefix(TodayKinds.session + "/") == true
            {
                relatedLinks.append(item)
            } else {
                references.append(item)
            }
        }
    }

    var hasExplanation: Bool { reason != nil || proof != nil || quote != nil || workSummary != nil }
}

/// Content-hugging or scrollable `IslandSheetFrame` inspector used across every tab whenever the user taps
/// a task, meeting, approval, agent session, priority rule, Moss settings, or linked record (`project`, `person`, etc.).
///
/// Layout invariants:
/// 1. Declarative `ViewThatFits` sizing in `.popup` mode and full-height scrolling in `.nativeSheet` mode.
/// 2. One unified header (eyebrow + back/close glass controls, 32pt record badge, real title, trailing primary action).
/// 3. Strict provenance: every shown item is either linked to a real record (`›` / `↗`) or clearly marked with `✨`.
/// 4. Tasks pair Moss and T3 controls. Other records keep their conversation footer.
struct IslandDetailPanel: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    @Environment(\.colorScheme) private var scheme
    @Environment(\.islandAskMoss) private var islandAskMoss
    @Environment(\.copyText) private var copyText
    @Environment(IslandNav.self) private var envNav: IslandNav?
    @Environment(PaneViewState.self) private var envState: PaneViewState?

    var app: TodayPresentation
    var detail: IslandDetail
    var canGoBack = false
    var presentation: IslandSheetPresentation = .popup
    var availableHeight: CGFloat? = nil
    var back: () -> Void = {}
    var close: () -> Void

    @State private var showsOverlapOptions = false
    @State private var openedAsSuggestion = false
    @State private var copiedFeedback = false
    @State private var copiedResetTask: Task<Void, Never>? = nil
    @State private var fallbackState = PaneViewState()
    @State private var prepPayloads: [String: JSONObject] = [:]
    @State private var prepRawInputs: [String: String] = [:]
    @State private var workSessionsExpanded: Bool?
    @State private var t3FollowupTarget: String? = nil
    @State private var t3FollowupDraft = ""

    private var state: PaneViewState { envState ?? fallbackState }

    private var showsFooter: Bool {
        switch detail {
        case .mossSettings, .playbooks, .route(.priorities): false
        case .route(.task(let id)): app.island.taskContexts[id] == nil
        default: true
        }
    }

    var body: some View {
        let info = resolvedHeader
        IslandSheetFrame(
            eyebrow: info.eyebrow,
            title: info.title,
            subtitle: info.subtitle,
            canGoBack: canGoBack,
            presentation: presentation,
            bodyMode: .fitted(),
            availableHeight: availableHeight,
            hasBottom: showsFooter,
            back: back,
            close: close,
            lead: { info.lead },
            headerTrailing: { info.trailing },
            headerAction: { recordDebugHeaderActions },
            bodyContent: { content },
            bottomContent: { showsFooter ? footer : AnyView(EmptyView()) }
        )
        .environment(state)
        .environment(\.islandPresentation, app)
        .environment(\.insideIslandSheet, true)
        .onAppear {
            openedAsSuggestion = inspectedTaskState.hasPrefix("suggested:")
        }
        .onChange(of: detail.id) { _, _ in
            showsOverlapOptions = false
            openedAsSuggestion = inspectedTaskState.hasPrefix("suggested:")
            copiedResetTask?.cancel()
            copiedResetTask = nil
            copiedFeedback = false
            prepPayloads = [:]
            prepRawInputs = [:]
        }
        .onChange(of: inspectedTaskState) { _, newState in
            guard openedAsSuggestion else { return }
            if newState.hasPrefix("closed:") || newState.hasPrefix("missing:") {
                openedAsSuggestion = false
                if canGoBack { back() } else { close() }
            } else if newState.hasPrefix("open:") || newState.hasPrefix("told:") {
                openedAsSuggestion = false
            }
        }
        .onDisappear {
            copiedResetTask?.cancel()
            copiedResetTask = nil
        }
    }

    private struct HeaderInfo {
        var eyebrow: String
        var title: String
        var subtitle: String?
        var lead: AnyView
        var trailing: AnyView
    }

    private var resolvedHeader: HeaderInfo {
        switch detail {
        case let .route(route):
            let page = app.page(route)
            switch (route, page) {
            case let (.task, .task(task)):
                let symbol = "checklist"
                let urgent = task.card.chips.pills.contains { $0.kind == .urgent }
                let tone: IslandTypeBadge.Tone = urgent ? .urgent : .neutral
                let chip = task.suggestion?.chips.project ?? task.card.chips.project
                let label = task.eyebrow ?? (task.suggestion == nil ? "Task" : "Suggested")
                let eyebrow = chip.flatMap { $0.suggested ? nil : "\(label) · \($0.name)" } ?? label
                return HeaderInfo(
                    eyebrow: eyebrow,
                    title: task.title,
                    subtitle: task.line,
                    lead: AnyView(IslandTypeBadge(symbol: symbol, tone: tone, size: 32, sparkle: task.suggestion != nil)),
                    trailing: AnyView(
                        HStack(spacing: 8) {
                            if let suggestion = task.suggestion, suggestion.told == nil, suggestion.chosen == nil, task.tick != nil {
                                let buttons = OpenTasksPage.Row.suggestedButtons(taskID: task.id, title: task.title)
                                IslandRowActionButton(button: buttons.dismiss, symbol: Symbol.thumbsDown.systemName, role: .secondary)
                            }
                            if let tick = task.tick { PaneButton(tick, small: true) }
                        }))

            case let (.meeting, .meeting(meeting)):
                let subtype = meeting.card.subtype
                let kindLabel = (subtype != nil && subtype != .team) ? subtype!.label : "Meeting"
                let eyebrow = meeting.eyebrow.isEmpty ? kindLabel : "\(kindLabel) · \(meeting.eyebrow)"
                let tone: IslandTypeBadge.Tone = meeting.card.overlap != nil ? .caution : .neutral
                var compactJoin = meeting.card.join
                compactJoin?.wide = false
                return HeaderInfo(
                    eyebrow: eyebrow,
                    title: meeting.title,
                    subtitle: meeting.card.meta,
                    lead: AnyView(IslandTypeBadge(symbol: subtype?.symbol ?? "calendar", tone: tone, size: 32)),
                    trailing: AnyView(
                        Group {
                            if let join = compactJoin {
                                PaneButton(join, small: true)
                            }
                        }))

            case let (.project, .project(project)):
                return HeaderInfo(
                    eyebrow: "Project",
                    title: project.name,
                    subtitle: nil,
                    lead: AnyView(TileView(tile: project.tile, size: .page)),
                    trailing: AnyView(EmptyView()))

            case let (.priorities, .priorities(priorities)):
                return HeaderInfo(
                    eyebrow: "Projects",
                    title: "Project priorities",
                    subtitle: priorities.entries.isEmpty ? "No priority projects yet" : "\(priorities.entries.count) prioritized",
                    lead: AnyView(IslandTypeBadge(symbol: "exclamationmark.2", tone: .caution, size: 32)),
                    trailing: AnyView(EmptyView()))

            case let (.person, .person(person)):
                return HeaderInfo(
                    eyebrow: "Person",
                    title: person.name,
                    subtitle: person.sees,
                    lead: AnyView(BadgeView(badge: person.badge, size: .page)),
                    trailing: AnyView(EmptyView()))

            default:
                if case .missing = page, let fallback = fallbackAttachment(for: route) {
                    return attachmentHeader(fallback)
                }
                let meta = routeMeta(route)
                return HeaderInfo(
                    eyebrow: "Record",
                    title: meta.title,
                    subtitle: nil,
                    lead: AnyView(IslandTypeBadge(symbol: meta.symbol, tone: meta.tone, size: 32)),
                    trailing: AnyView(EmptyView()))
            }

        case let .attachment(raw):
            return attachmentHeader(liveAttachment(raw))

        case let .approval(approval):
            switch approval {
            case let .toolCall(_, _, tool, callable, agentName, _, _, createdAt, _, _):
                let detailLine = [callable ?? tool, createdAt.formatted(date: .omitted, time: .shortened)]
                    .joined(separator: " · ")
                return HeaderInfo(
                    eyebrow: "Approval · \(agentName)",
                    title: approval.title,
                    subtitle: detailLine,
                    lead: AnyView(IslandTypeBadge(symbol: "hand.raised.fill", tone: .caution, size: 32, sparkle: true)),
                    trailing: AnyView(EmptyView()))
            case let .patch(_, _, targetPath, targetTitle, summary, _, _, _, _):
                return HeaderInfo(
                    eyebrow: "✨ Suggested change",
                    title: targetTitle,
                    subtitle: summary,
                    lead: AnyView(IslandTypeBadge(symbol: approvalTargetSymbol(targetPath), tone: .moss, size: 32, sparkle: true)),
                    trailing: AnyView(EmptyView()))
            }

        case let .session(rawSession):
            let session = liveSession(rawSession)
            let eyebrow =
                switch session.state {
                case .failed: "Agent session · Failed"
                case .waiting: "Agent session · Waiting"
                case .running: "Agent session · Running"
                case .finished: "Agent session · Finished"
                }
            let symbol = session.state == .failed ? "exclamationmark.triangle.fill" : "terminal.fill"
            let tone: IslandTypeBadge.Tone = session.state == .failed ? .urgent : (session.state == .waiting ? .caution : .neutral)
            let subtitle = [session.project, session.tool, session.host].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
            return HeaderInfo(
                eyebrow: eyebrow,
                title: session.name,
                subtitle: subtitle.isEmpty ? nil : subtitle,
                lead: AnyView(IslandTypeBadge(symbol: symbol, tone: tone, size: 32)),
                trailing: AnyView(
                    Group {
                        if !session.putAway {
                            PaneButton(
                                ButtonPresentation(
                                    "Mark session done",
                                    glyph: .done,
                                    iconOnly: true,
                                    role: .quiet,
                                    command: .settleSession(id: session.id),
                                    said: "Mark \(session.name) done"
                                ),
                                small: true,
                                instead: {
                                    pane.send(.settleSession(id: session.id))
                                    close()
                                }
                            )
                        }
                    }))

        case let .update(raw):
            let entry = liveUpdate(raw)
            let item = entry.item
            let projectShort = entry.projectID == TodayKinds.unfiled ? nil : entry.projectName.map(IslandProjectOption.short)
            let eyebrow = [projectShort, item.recordKind.label].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
            let cleanSource = IslandUpdateEntry.sourceDetail(kindLabel: item.recordKind.label, source: item.source)
            let timestamp = [item.day, item.time].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " ")
            let subtitle = [cleanSource, timestamp].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
            return HeaderInfo(
                eyebrow: eyebrow.isEmpty ? "Update" : eyebrow,
                title: item.text,
                subtitle: subtitle.isEmpty ? nil : subtitle,
                lead: AnyView(IslandTypeBadge(symbol: item.recordKind.symbol, tone: updateBadgeTone(entry), size: 32)),
                trailing: AnyView(EmptyView()))

        case let .run(rawRun):
            let run = liveRun(rawRun)
            let symbol: String
            let tone: IslandTypeBadge.Tone
            if run.stoppedByOwner == true {
                symbol = "stop.circle"
                tone = .neutral
            } else if run.state == .failed {
                symbol = "exclamationmark.triangle.fill"
                tone = .urgent
            } else {
                symbol = "sparkles"
                tone = .moss
            }
            let subtitle = [run.agentName, run.actionTitle, run.statusLabel]
                .filter { !$0.isEmpty }
                .joined(separator: " · ")
            return HeaderInfo(
                eyebrow: "Agent run",
                title: run.title.isEmpty ? run.actionTitle : run.title,
                subtitle: subtitle.isEmpty ? nil : subtitle,
                lead: AnyView(IslandTypeBadge(symbol: symbol, tone: tone, size: 32)),
                trailing: AnyView(EmptyView()))

        case .mossSettings:
            return HeaderInfo(
                eyebrow: "Moss",
                title: "Configure Moss",
                subtitle: "Instructions, attention rules, and memory",
                lead: AnyView(IslandTypeBadge(symbol: "slider.horizontal.3", tone: .moss, size: 32, sparkle: true)),
                trailing: AnyView(EmptyView()))

        case .playbooks:
            return HeaderInfo(
                eyebrow: "Automations",
                title: "Playbooks",
                subtitle: "Triggered prep briefs, drafts, and scheduled actions",
                lead: AnyView(IslandTypeBadge(symbol: "wand.and.stars", tone: .moss, size: 32, sparkle: true)),
                trailing: AnyView(EmptyView()))
        }
    }

    private func approvalTargetSymbol(_ targetPath: String) -> String {
        guard let reference = RecordReference(path: targetPath) else { return "doc" }
        switch reference.kind {
        case TodayKinds.task:
            if case let .task(task) = app.page(.task(reference.recordID)),
                let kind = task.card.originKind,
                kind != .record && kind != .summary
            {
                return kind.symbol
            }
            return "checkmark.circle"
        case TodayKinds.list:
            return "folder.fill"
        default:
            return "doc"
        }
    }

    private func routeMeta(_ route: TodayRoute) -> (symbol: String, tone: IslandTypeBadge.Tone, title: String) {
        switch route {
        case .task: ("checkmark.circle", .neutral, "Task")
        case .meeting: ("calendar", .neutral, "Meeting")
        case .project: ("folder", .neutral, "Project")
        case .projects: ("folder.badge.gearshape", .neutral, "Projects")
        case .person: ("person.crop.circle", .neutral, "Person")
        case .plan: ("sun.horizon", .neutral, "Today's plan")
        case .suggested: ("wand.and.stars", .moss, "Suggested tasks")
        case .priorities: ("exclamationmark.2", .caution, "Priorities")
        case .notWithYou: ("clock.arrow.circlepath", .neutral, "Not with you")
        case .openTasks: ("checklist", .neutral, "Open tasks")
        case .updates: ("tray.full", .neutral, "Updates")
        }
    }

    // MARK: - Body Content

    private var content: AnyView {
        switch detail {
        case let .route(route):
            routeView(route)
        case let .attachment(raw):
            fittedSection { attachmentDetail(liveAttachment(raw)) }
        case let .approval(approval):
            fittedSection { approvalDetail(approval) }
        case let .session(rawSession):
            fittedSection { sessionDetail(liveSession(rawSession)) }
        case let .update(raw):
            fittedSection { updateDetail(liveUpdate(raw)) }
        case let .run(rawRun):
            fittedSection { runDetail(liveRun(rawRun)) }
        case .mossSettings:
            fittedSection { IslandMossSettingsView(app: app) }
        case .playbooks:
            fittedSection { IslandPlaybooksSheet(app: app) }
        }
    }

    private func routeView(_ route: TodayRoute) -> AnyView {
        let page = app.page(route)
        let body: AnyView =
            switch (route, page) {
            case let (.task(id), .task(task)):
                fittedSection {
                    taskDetail(task, runs: app.runs.filter { $0.subject == .task(id) })
                }
            case let (.meeting(id), .meeting(meeting)):
                fittedSection {
                    meetingDetail(meeting, runs: app.runs.filter { $0.subject == .meeting(id) })
                }
            case let (.project(id), .project(project)):
                fittedSection {
                    projectDetail(project, id: id)
                }
            case let (.priorities, .priorities(priorities)):
                fittedSection {
                    prioritiesDetail(priorities)
                }
            case let (.person, .person(person)):
                fittedSection {
                    PersonPageView(page: person, head: false, showMoss: false)
                }
            default:
                missingOrFallbackView(route: route, page: page)
            }
        return AnyView(body.environment(\.cardPlace, .page(route)))
    }

    private func missingOrFallbackView(route: TodayRoute, page: PagePresentation) -> AnyView {
        if case .missing = page, let fallback = fallbackAttachment(for: route) {
            return fittedSection { attachmentDetail(fallback) }
        }
        if case let .missing(missing) = page {
            return fittedSection {
                VStack(alignment: .leading, spacing: 6) {
                    Text(missing.title)
                        .font(sizes.font(.headline, weight: .bold))
                        .foregroundStyle(.ink)
                    Text(missing.line)
                        .font(sizes.text.footnote)
                        .foregroundStyle(.inkSecond)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        return AnyView(
            PageView(page: page, back: nil) { EmptyView() }
                .frame(minHeight: 320)
                .id(detail.id)
        )
    }

    private func fittedSection<Content: View>(@ViewBuilder _ content: () -> Content) -> AnyView {
        AnyView(
            VStack(alignment: .leading, spacing: 16) {
                content()
            }
            .padding(.horizontal, 18)
            .padding(.vertical, 16)
            .frame(maxWidth: .infinity, alignment: .topLeading)
            .id(detail.id)
        )
    }

    @ViewBuilder private func prioritiesDetail(_ priorities: PrioritiesPage) -> some View {
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
        let activeTree =
            app.island.activeProjectTree.isEmpty
            ? app.island.projectTree.filter { $0.active && $0.id != TodayKinds.unfiled }
            : app.island.activeProjectTree

        VStack(alignment: .leading, spacing: 16) {
            Text("Set priorities on the projects that matter most. Moss suggests changes when it sees a reason, and nothing changes until you choose.")
                .font(sizes.text.footnote)
                .foregroundStyle(.inkSecond)
                .fixedSize(horizontal: false, vertical: true)

            if !priorities.suggested.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading(priorities.suggestedTitle ?? "Moss suggests adding")
                    VStack(alignment: .leading, spacing: 0) {
                        ForEach(Array(priorities.suggested.enumerated()), id: \.element.id) { index, entry in
                            if index > 0 {
                                Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5).padding(.leading, 44)
                            }
                            IslandPriorityRow(entry: entry)
                        }
                    }
                    .background(
                        TodayLook.mossFill.color.opacity(scheme == .dark ? 0.55 : 0.45),
                        in: shape
                    )
                    .clipShape(shape)
                    .overlay(shape.strokeBorder(TodayLook.moss.color.opacity(0.28), lineWidth: 0.5))
                }
            }

            VStack(alignment: .leading, spacing: 8) {
                sectionHeading("Priority projects")
                VStack(alignment: .leading, spacing: 0) {
                    if priorities.entries.isEmpty {
                        Text("No priority projects yet.")
                            .font(sizes.text.footnote)
                            .foregroundStyle(.inkSecond)
                            .padding(12)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    } else {
                        ForEach(Array(priorities.entries.enumerated()), id: \.element.id) { index, entry in
                            if index > 0 {
                                Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5).padding(.leading, 44)
                            }
                            IslandPriorityRow(entry: entry)
                        }
                    }
                }
                .background(
                    TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.72 : 0.75),
                    in: shape
                )
                .clipShape(shape)
                .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
            }

            VStack(alignment: .leading, spacing: 8) {
                sectionHeading(priorities.addTitle)
                VStack(alignment: .leading, spacing: 0) {
                    if activeTree.isEmpty {
                        Text(priorities.addEmpty ?? "No projects yet.")
                            .font(sizes.text.footnote)
                            .foregroundStyle(.inkSecond)
                            .padding(6)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    } else {
                        IslandProjectTreeList(
                            projectTree: activeTree,
                            checkState: { option, _ in option.flag != nil ? .on : .off },
                            onToggle: { option, _ in
                                withAnimation(.snappy) {
                                    pane.send(.togglePriority(project: option.id))
                                }
                            },
                            emptyText: priorities.addEmpty ?? "No projects yet."
                        )
                    }
                }
                .padding(10)
                .background(
                    TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.72 : 0.75),
                    in: shape
                )
                .clipShape(shape)
                .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
            }
        }
    }

    // MARK: - Meeting Detail (1. Info, 2. Related records, 3. Actions)

    private func meetingDetail(_ page: MeetingPage, runs: [AgentRunPresentation]) -> some View {
        let card = page.card
        let relatedRows = meetingRelatedRows(card)
        let heldRows = (card.held?.tasks ?? []).compactMap(taskRowToDetailRow)
        let nonChatActions = nonChatActions(card.actions)
        let overlaps = timelineOverlaps(for: page.id)

        return VStack(alignment: .leading, spacing: 16) {
            // 1. Top-level record info + ✨ Moss summary
            if !card.chips.isEmpty || (!card.attendeeNames.isEmpty && card.chips.people.isEmpty) || card.overlap != nil
                || card.purpose != nil || !card.raise.isEmpty
            {
                VStack(alignment: .leading, spacing: 12) {
                    ChipsView(chips: card.chips)
                    if !card.attendeeNames.isEmpty && card.attendeeNames.count > card.chips.people.count {
                        Label(card.attendeeNames.joined(separator: ", "), systemImage: "person.2")
                            .font(sizes.text.footnote)
                            .foregroundStyle(.inkSecond)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    if let overlap = card.overlap {
                        overlapSection(overlap, overlapsWith: overlaps)
                    }
                    if card.purpose != nil || !card.raise.isEmpty {
                        agentCallout(title: "✨ Moss summary") {
                            VStack(alignment: .leading, spacing: 10) {
                                if let purpose = card.purpose {
                                    Text(purpose)
                                        .font(sizes.text.body)
                                        .foregroundStyle(.ink)
                                        .fixedSize(horizontal: false, vertical: true)
                                }
                                if !card.raise.isEmpty {
                                    VStack(alignment: .leading, spacing: 6) {
                                        Text("✨ Suggested talking points")
                                            .font(sizes.font(.caption, weight: .semibold))
                                            .foregroundStyle(.mossWords)
                                        ForEach(Array(card.raise.enumerated()), id: \.offset) { _, point in
                                            let id = "raise:page:\(page.id):\(point)"
                                            Button {
                                                state.tick(id)
                                            } label: {
                                                HStack(alignment: .top, spacing: sizes.gap) {
                                                    OptionMark(mark: .square, selected: state.ticked.contains(id))
                                                    Text(point)
                                                        .font(sizes.text.body)
                                                        .foregroundStyle(state.ticked.contains(id) ? AnyShapeStyle(.inkSecond) : AnyShapeStyle(.ink))
                                                        .multilineTextAlignment(.leading)
                                                        .fixedSize(horizontal: false, vertical: true)
                                                    Spacer(minLength: 0)
                                                }
                                                .frame(minHeight: 32, alignment: .center)
                                                .contentShape(Rectangle())
                                            }
                                            .buttonStyle(.plain)
                                            .accessibilityAddTraits(state.ticked.contains(id) ? .isSelected : [])
                                        }
                                    }
                                }
                                if let checked = card.checked {
                                    Text("✨ \(checked)")
                                        .font(sizes.font(.caption))
                                        .foregroundStyle(.inkSecond)
                                }
                            }
                        }
                    }
                }
            }

            if let context = app.island.meetingContexts[page.id] {
                meetingContextSection(context, page: page)
            }

            // 2. Related records
            if !relatedRows.isEmpty || !heldRows.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Related records")
                    if !relatedRows.isEmpty {
                        detailRecordList(relatedRows)
                    }
                    if let held = card.held, !heldRows.isEmpty {
                        DisclosureGroup("\(held.line) (\(heldRows.count))") {
                            VStack(alignment: .leading, spacing: 8) {
                                detailRecordList(heldRows)
                                if let more = held.more {
                                    Text("✨ \(more)")
                                        .font(sizes.font(.caption))
                                        .foregroundStyle(.inkSecond)
                                }
                            }
                            .padding(.top, 6)
                        }
                        .font(sizes.text.footnote.weight(.medium))
                        .foregroundStyle(.inkSecond)
                    }
                }
            }

            if !runs.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("✨ Agent activity")
                    InlineAgentRunsView(runs: runs)
                }
            }

            // 3. Actions
            if !nonChatActions.isEmpty || !card.links.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Actions")
                    RecordActionBar(actions: nonChatActions, links: card.links)
                }
            }
        }
    }

    private func liveAttachment(_ raw: ContextAttachment) -> ContextAttachment {
        app.island.attachments.first { $0.id == raw.id } ?? raw
    }

    private func fallbackAttachment(for route: TodayRoute) -> ContextAttachment? {
        guard case .missing = app.page(route) else { return nil }
        let recordID: String? =
            switch route {
            case let .meeting(id): id
            case let .task(id): id
            case let .project(id): id
            default: nil
            }
        guard let recordID else { return nil }
        return islandBestAttachment(matchingRecordID: recordID, path: nil, in: app)
    }

    private func attachmentHeader(_ attachment: ContextAttachment) -> HeaderInfo {
        let phaseLabel = attachment.phase.rawValue.capitalized
        let badgeText = attachment.badge ?? attachment.status.rawValue.capitalized
        let eyebrow = "✨ \(phaseLabel) · \(badgeText)"
        let dateRef = attachment.scheduledFor ?? attachment.updatedAt
        let timeWord = dateRef?.formatted(date: .abbreviated, time: .shortened)
        let subtitle = [timeWord, attachment.error == nil ? nil : "Error"]
            .compactMap { $0 }
            .filter { !$0.isEmpty }
            .joined(separator: " · ")
        let tone: IslandTypeBadge.Tone = attachment.status == .error ? .urgent : .moss
        return HeaderInfo(
            eyebrow: eyebrow,
            title: attachment.title.isEmpty ? "Preparation brief" : attachment.title,
            subtitle: subtitle.isEmpty ? nil : subtitle,
            lead: AnyView(IslandTypeBadge(symbol: "sparkles", tone: tone, size: 32, sparkle: true)),
            trailing: AnyView(EmptyView())
        )
    }

    private func meetingContextSection(_ context: MeetingInlineContext, page: MeetingPage) -> AnyView {
        let citations = context.attachments.flatMap(\.citations)
        var sources: [String] = []
        var seenSources: Set<String> = []
        for attachment in context.attachments {
            for source in attachment.sources where !source.isEmpty && seenSources.insert(source).inserted {
                sources.append(source)
            }
        }
        let errorText = context.attachments.compactMap(\.error).first { !$0.isEmpty }
        let distinctSummary: String? = {
            guard let summary = context.summary, !summary.isEmpty, summary != page.card.purpose else { return nil }
            return summary
        }()
        let hasContent =
            context.badge != nil
            || distinctSummary != nil
            || errorText != nil
            || !context.links.isEmpty
            || !citations.isEmpty
            || !sources.isEmpty
            || !context.sections.isEmpty
            || !context.actions.isEmpty
            || context.attachments.contains(where: \.isActionableQueue)
        guard hasContent else { return AnyView(EmptyView()) }

        let primaryTitle =
            context.attachments.first(where: { $0.status != .skipped })?.title
            ?? context.attachments.first?.title
        let calloutTitle =
            primaryTitle.flatMap { $0.isEmpty ? nil : "✨ \($0)" }
            ?? "✨ Prep & follow-up"
        let existingMossThread = context.conversations
            .first(where: { $0.provider == LinkedAgentThread.Provider.moss })?
            .chatDoor?
            .thread

        return agentCallout(title: calloutTitle) {
            VStack(alignment: .leading, spacing: 10) {
                if let badge = context.badge, !badge.isEmpty {
                    IslandInlinePillView(text: badge, tone: context.badgeTone)
                }

                if let errorText {
                    Text(errorText)
                        .font(sizes.text.footnote)
                        .foregroundStyle(.urgentWords)
                        .fixedSize(horizontal: false, vertical: true)
                }

                if let distinctSummary {
                    IslandCitedMarkdownText(text: distinctSummary, citations: citations)
                        .font(sizes.text.body)
                        .foregroundStyle(.ink)
                        .fixedSize(horizontal: false, vertical: true)
                } else if let waiting = context.attachments.first(where: { $0.status == .waiting || $0.status == .running || $0.status == .requested }) {
                    Text(attachmentEmptySummaryText(waiting))
                        .font(sizes.text.footnote)
                        .foregroundStyle(.inkSecond)
                        .fixedSize(horizontal: false, vertical: true)
                }

                if !context.sections.isEmpty {
                    VStack(alignment: .leading, spacing: 8) {
                        ForEach(context.sections) { section in
                            IslandContextSectionView(section: section, citations: citations)
                        }
                    }
                }

                if !citations.isEmpty || !context.links.isEmpty || !sources.isEmpty {
                    IslandCitationsDisclosure(
                        citations: citations,
                        links: context.links,
                        sources: sources,
                        sourceTab: .now,
                        defaultOpen: true
                    )
                }

                IslandContextActionsBar(
                    app: app,
                    actions: context.actions,
                    queuedAttachments: context.attachments,
                    recordPath: page.recordPath,
                    title: page.title,
                    defaultScope: "meeting:\(page.id)",
                    existingMossThread: existingMossThread
                )
            }
        }
    }

    private func attachmentStatusTone(_ status: ContextAttachment.Status) -> InlineBadge.Tone {
        switch status {
        case .ready: .ok
        case .waiting: .warning
        case .error: .attention
        case .queued, .requested, .running, .skipped: .neutral
        }
    }

    private func attachmentEmptySummaryText(_ attachment: ContextAttachment) -> String {
        switch attachment.status {
        case .ready:
            return "Ready."
        case .running, .requested:
            return "Preparing this brief now…"
        case .waiting:
            return attachment.phase == .post ? "Waiting for the meeting transcript or notes before generating the follow-up." : "Waiting on inputs."
        case .queued:
            if let scheduled = attachment.scheduledFor {
                return "Scheduled for \(scheduled.formatted(date: .abbreviated, time: .shortened))."
            }
            return "Queued to run automatically."
        case .error:
            return attachment.error ?? "Preparation failed."
        case .skipped:
            return "Skipped."
        }
    }

    private func attachmentTargetLabel(_ attachment: ContextAttachment, targetPath: String) -> String {
        let stripped = attachment.title
            .replacingOccurrences(of: #"^(?:Prep|Follow-up|Live|Brief|Digest)\s*[·:\-–—]\s*"#, with: "", options: .regularExpression)
            .trimmingCharacters(in: .whitespacesAndNewlines)
        if !stripped.isEmpty { return stripped }
        return RecordReference(path: targetPath)?.recordID ?? targetPath
    }

    private func attachmentDetail(_ attachment: ContextAttachment) -> AnyView {
        let statusText = attachment.badge ?? attachment.status.rawValue.capitalized
        let calloutTitle = "✨ \(attachment.phase.rawValue.capitalized) · \(statusText)"
        let hasActionBar = !attachment.actions.isEmpty || attachment.isActionableQueue || attachment.status == .error

        return AnyView(
            VStack(alignment: .leading, spacing: 16) {
                WrapLayout(spacing: sizes.betweenChips) {
                    IslandInlinePillView(text: attachment.phase.rawValue.capitalized, tone: .neutral)
                    IslandInlinePillView(text: statusText, tone: attachmentStatusTone(attachment.status))
                    if let scheduled = attachment.scheduledFor {
                        PillView(Pill(.neutral, scheduled.formatted(date: .abbreviated, time: .shortened)), symbol: "clock")
                    } else if let updated = attachment.updatedAt {
                        PillView(Pill(.neutral, updated.formatted(date: .abbreviated, time: .shortened)), symbol: "clock")
                    }
                }

                if let error = attachment.error, !error.isEmpty {
                    Text(error)
                        .font(sizes.text.footnote)
                        .foregroundStyle(.urgentWords)
                        .fixedSize(horizontal: false, vertical: true)
                        .padding(12)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(
                            TodayLook.urgentFill.color.opacity(0.45),
                            in: RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
                        )
                        .overlay(
                            RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
                                .strokeBorder(TodayLook.urgentWords.color.opacity(0.24), lineWidth: 0.5)
                        )
                }

                agentCallout(title: calloutTitle) {
                    VStack(alignment: .leading, spacing: 10) {
                        if let summary = attachment.summary, !summary.isEmpty {
                            IslandCitedMarkdownText(text: summary, citations: attachment.citations)
                                .font(sizes.text.body)
                                .foregroundStyle(.ink)
                                .fixedSize(horizontal: false, vertical: true)
                        } else {
                            Text(attachmentEmptySummaryText(attachment))
                                .font(sizes.text.footnote)
                                .foregroundStyle(.inkSecond)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                }

                if !attachment.sections.isEmpty {
                    VStack(alignment: .leading, spacing: 8) {
                        ForEach(attachment.sections) { section in
                            IslandContextSectionView(section: section, citations: attachment.citations)
                        }
                    }
                }

                if (attachment.target?.isEmpty == false) || !attachment.citations.isEmpty || !attachment.links.isEmpty || !attachment.sources.isEmpty {
                    VStack(alignment: .leading, spacing: 8) {
                        sectionHeading("Related & references")
                        if let target = attachment.target, !target.isEmpty {
                            IslandRecordLinkPill(
                                path: target,
                                title: attachmentTargetLabel(attachment, targetPath: target),
                                sourceTab: .now,
                                allowAttachmentFallback: false
                            )
                        }
                        if !attachment.citations.isEmpty || !attachment.links.isEmpty || !attachment.sources.isEmpty {
                            IslandCitationsDisclosure(
                                citations: attachment.citations,
                                links: attachment.links,
                                sources: attachment.sources,
                                sourceTab: .now,
                                defaultOpen: true
                            )
                        }
                    }
                }

                if hasActionBar {
                    VStack(alignment: .leading, spacing: 8) {
                        sectionHeading("Actions")
                        IslandContextActionsBar(
                            app: app,
                            actions: attachment.actions,
                            queuedAttachments: [attachment],
                            recordPath: attachment.target ?? attachment.path,
                            title: attachment.title,
                            defaultScope: "attachment:\(attachment.id)"
                        )
                    }
                }
            }
        )
    }

    private func timelineOverlaps(for meetingID: String) -> [String] {
        for item in app.island.now.timeline {
            if case let .meeting(row) = item, row.id == meetingID {
                return row.overlapsWith
            }
        }
        return []
    }

    private func overlapSection(_ overlap: OverlapCard, overlapsWith: [String]) -> AnyView {
        AnyView(
            VStack(alignment: .leading, spacing: 6) {
                Label(
                    overlapsWith.isEmpty ? overlap.text : "Overlaps with " + overlapsWith.joined(separator: ", "),
                    systemImage: "rectangle.on.rectangle"
                )
                .font(sizes.text.footnote.weight(.medium))
                .foregroundStyle(.cautionWords)
                .fixedSize(horizontal: false, vertical: true)
                if !overlap.options.rows.isEmpty {
                    DisclosureGroup("Attendance options", isExpanded: $showsOverlapOptions) {
                        OverlapCardView(card: overlap, titled: false)
                            .padding(.top, 6)
                    }
                    .font(sizes.text.footnote)
                    .foregroundStyle(.inkSecond)
                }
            }
            .padding(12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(Color.cautionFill.opacity(0.45), in: RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
                    .strokeBorder(TodayLook.cautionWords.color.opacity(0.22), lineWidth: 0.5))
        )
    }

    // MARK: - Task detail

    private func taskDetail(_ page: TaskPage, runs: [AgentRunPresentation]) -> some View {
        let card = page.card
        let scope = "page:" + page.id
        let flagDoor = "door:\(scope):flag"
        let detailsID = "task-details:" + page.id
        let expanded = state.isOpen(detailsID)
        let taskContext = app.island.taskContexts[page.id]
        let overview = TaskInspectorOverview(page: page, context: taskContext)
        let taskScheduled = card.scheduledActions.isEmpty ? (app.island.scheduledActionsByTask[page.id] ?? []) : card.scheduledActions
        let taskSessions =
            taskContext?.sessions
            ?? app.island.sessions.filter { session in
                !session.putAway && (app.island.sessionTasks[session.id] ?? []).contains { $0.id == page.id }
            }
        let workItems = TaskOpenItem.items(taskContext)
        let source = overview.source.flatMap { link in
            let visible =
                taskContext?.openPullRequests.contains {
                    (link.url != nil && $0.url == link.url) || (link.record != nil && $0.record == link.record)
                } ?? false
            return visible ? nil : link
        }
        let projectChip = page.suggestion?.chips.project ?? card.chips.project
        let assignedProjectID = projectChip?.suggested == false ? projectChip?.id : nil
        let sections = TaskInspectorSections(page: page, overview: overview, context: taskContext, sessions: taskSessions)
        let otherSessions = taskSessions.filter { session in
            !session.putAway && !workItems.contains(where: { $0.id == "session:" + session.id })
        }
        let visibleRuns = runs.filter { $0.isRunning || $0.state == .failed || $0.closure != nil }
        let history = runs.filter { !$0.isRunning && $0.state != .failed && $0.closure == nil }
        let reply = page.suggestion?.reply ?? card.reply
        let prep = card.prep.flatMap { overview.work == nil || TaskInspectorOverview.needsAttention($0) ? $0 : nil }
        let draftReady = prep?.state == .ready && prep?.actions.isEmpty == false
        let showsWhy = sections.hasExplanation || !card.provenance.isEmpty || page.suggestion?.evidence != nil
        let relatedCount =
            sections.related.count + sections.relatedLinks.count + otherSessions.count
            + (card.steps?.items.count ?? 0) + (page.within == nil ? 0 : 1)

        return VStack(alignment: .leading, spacing: 12) {
            if let closure = card.closure {
                closureCallout(closure)
            }
            if let line = card.holding?.line { HoldingLineView(line: line, give: card.holding?.give) }
            if let waiting = page.suggestion?.waiting { Text(waiting).font(sizes.text.second.weight(.medium)) }
            if let doubt = page.suggestion?.doubt { NoteText(doubt) }
            if let badge = overview.work?.badge, !["Ready", "Sources", ""].contains(badge) {
                Text(badge).font(sizes.text.footnote.weight(.semibold)).foregroundStyle(.cautionWords)
            }
            if let summary = overview.text(expanded: expanded) {
                IslandCitedMarkdownText(text: summary, citations: overview.work?.citations ?? [])
                    .font(sizes.text.body)
                    .foregroundStyle(.ink)
                    .lineLimit(expanded ? nil : 3)
            }
            if let context = taskContext {
                TaskThreadControls(context: context, openMoss: mossAction, source: source).id(context.id)
                if !workItems.isEmpty {
                    TaskWorkRows(items: workItems, taskID: page.id, listID: assignedProjectID, canSend: app.island.canSendT3)
                }
                if let work = overview.work {
                    let actions = overview.actions
                    if !actions.isEmpty {
                        IslandContextActionsBar(
                            app: app, actions: actions, queuedAttachments: [work], recordPath: work.target ?? work.path,
                            title: page.title, defaultScope: "task:\(page.id)")
                    }
                }
                ForEach(context.deploymentDecisions) { decision in
                    TaskDeploymentControls(decision: decision).id(decision)
                }
                if let target = context.evidenceTarget, context.evidenceStatus != nil {
                    TaskEvidenceControls(target: target, context: context, title: page.title).id(target)
                }
            } else if let source = overview.source {
                TaskSourceLink(source: source)
            }
            if let prep, TaskInspectorOverview.needsAttention(prep) {
                prepCallout(prep)
            }

            if !taskScheduled.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Scheduled actions")
                    scheduledActionsList(taskScheduled)
                }
            }

            if !visibleRuns.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Agent activity")
                    InlineAgentRunsView(runs: visibleRuns)
                }
            }

            VStack(alignment: .leading, spacing: 0) {
                if let review = taskContext?.review {
                    TaskReviewControls(review: review, state: taskContext?.reviewState).id(review.id)
                }
                if let reply {
                    TaskDetailSection(
                        id: "task-reply:" + page.id, title: reply.state == .sent ? "Sent reply" : "Reply",
                        alwaysVisible: TaskInspectorOverview.needsAttention(reply)
                    ) {
                        ReplyCardView(card: reply)
                    }
                }
                if draftReady, let prep {
                    TaskDetailSection(id: "task-drafts:" + page.id, title: "Review drafts", count: prep.actions.count) {
                        prepCallout(prep)
                    }
                }
                if showsWhy {
                    TaskDetailSection(id: "task-why:" + page.id, title: page.suggestion == nil ? "Context" : "Why suggested") {
                        if let suggestion = page.suggestion {
                            let origin = suggestion.origin.isEmpty ? suggestion.reply?.ask.line : suggestion.origin
                            if let origin, !origin.isEmpty { Text(origin).font(sizes.text.footnote).foregroundStyle(.inkSecond) }
                        }
                        if let reason = sections.reason { Text(reason).font(sizes.text.body) }
                        if let proof = sections.proof { QuotationView(proof) }
                        if let quote = sections.quote { QuoteText(quote, whole: true) }
                        if let summary = sections.workSummary {
                            IslandCitedMarkdownText(text: summary, citations: overview.work?.citations ?? []).font(sizes.text.body).foregroundStyle(.ink)
                        }
                        if let evidence = page.suggestion?.evidence { SuggestedEvidenceView(evidence: evidence) }
                        if !card.provenance.isEmpty {
                            sectionHeading("Why linked")
                            provenanceList(card.provenance)
                        }
                    }
                }
                ForEach(sections.notes) { note in
                    TaskDetailSection(id: "task-note:\(page.id):\(note.id)", title: note.title) {
                        IslandCitedMarkdownText(text: note.body, citations: overview.work?.citations ?? []).font(sizes.text.body).foregroundStyle(.ink)
                        if note.copyable {
                            Button("Copy", systemImage: "doc.on.doc") { copyText(note.body) }.buttonStyle(.today(.small))
                        }
                    }
                }
                if relatedCount > 0 {
                    TaskDetailSection(id: "task-related:" + page.id, title: "Related work", count: relatedCount) {
                        if let within = page.within { WithinLink(button: within) }
                        if let steps = card.steps {
                            StepsView(steps: steps, label: card.stepsLabel)
                            if let field = card.addStep { StepFieldView(field: field) }
                        }
                        if !sections.related.isEmpty {
                            detailRecordList(
                                sections.related.map {
                                    DetailRecordRow(
                                        id: $0.id, symbol: $0.kind.symbol, title: $0.title, typeLabel: $0.kind.label, subtitle: $0.subtitle, route: $0.opens,
                                        url: $0.url)
                                })
                        }
                        if !sections.relatedLinks.isEmpty {
                            IslandReferenceList(items: sections.relatedLinks, sourceTab: .tasks)
                        }
                        if !otherSessions.isEmpty {
                            codingSessionsSection(sessions: otherSessions, listID: assignedProjectID, taskID: page.id)
                        }
                    }
                }
                if !sections.references.isEmpty {
                    TaskDetailSection(id: "task-references:" + page.id, title: "References", count: sections.references.count) {
                        IslandReferenceList(items: sections.references, sourceTab: .tasks)
                    }
                }
                if !history.isEmpty {
                    TaskDetailSection(id: "task-activity:" + page.id, title: "Agent activity", count: history.count) {
                        InlineAgentRunsView(runs: history)
                    }
                }
                TaskDetailSection(id: detailsID, title: "Task details") {
                    detailProjectRow(itemTitle: page.title, linkedProject: projectChip, selectedID: assignedProjectID) { projectID in
                        pane.send(.setProject(task: page.id, project: projectID))
                    }
                    if let suggestion = page.suggestion {
                        if !showsWhy, !suggestion.origin.isEmpty {
                            Text(suggestion.origin).font(sizes.text.footnote).foregroundStyle(.inkSecond)
                        }
                        suggestionBody(suggestion, card: card, scope: scope)
                    } else {
                        taskCardDetails(card, scope: scope, summary: overview.summary)
                    }
                    if let field = card.addStep, card.steps == nil {
                        StepFieldView(field: field)
                    }
                    if let prep, !TaskInspectorOverview.needsAttention(prep), !draftReady { prepCallout(prep) }
                    if let context = taskContext {
                        TaskWorkControls(context: context).id(context.id)
                        if let target = context.evidenceTarget, context.evidenceStatus == nil {
                            TaskEvidenceControls(target: target, context: context, title: page.title).id(target)
                        }
                    }
                    let actions = nonChatActions(card.actions)
                    if !actions.isEmpty { RecordActionBar(actions: actions) }
                }
            }
        }
        .onChange(of: state.isOpen(flagDoor)) { _, open in
            if !open { pane.send(.settleFlags) }
        }
        .onDisappear {
            if state.isOpen(flagDoor) { pane.send(.settleFlags) }
        }
    }

    private func taskCardDetails(_ card: TaskCard, scope: String, summary: String?) -> AnyView {
        let inlineDoors = card.doors.filter { $0.id != "project" }
        let hasInlineControls = !inlineDoors.isEmpty || card.holding?.door != nil || card.brief?.first == false
        return AnyView(
            VStack(alignment: .leading, spacing: 12) {
                ChipsView(chips: Chips(people: card.chips.people, pills: card.chips.pills))
                if let opened = card.opened { OpenedMarkView(mark: opened) }
                if let deferred = card.deferred {
                    Text(deferred)
                        .font(sizes.text.second.weight(.medium))
                        .foregroundStyle(.cautionWords)
                }
                if let details = card.details, details != summary {
                    DetailsText(details)
                }
                if let left = card.left {
                    VStack(alignment: .leading, spacing: 3) {
                        SectionLabel(left.heading)
                        Text(left.text)
                            .font(sizes.text.body)
                            .foregroundStyle(.ink)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                if let marked = card.marked {
                    MarkedBlockView(block: marked, title: card.markedTitle)
                }
                if let brief = card.brief, brief.first {
                    agentCallout(title: "✨ \(brief.label)") {
                        SessionBriefView(brief: brief, labelled: false)
                    }
                }
                if hasInlineControls {
                    taskInlineControls(card, scope: scope, inlineDoors: inlineDoors)
                }
                if let said = card.said {
                    SavedLine(said)
                }
            }
        )
    }

    private func displayDoor(_ door: Door) -> Door {
        guard door.id == "flag" else { return door }
        var updated = door
        updated.label = "Priority"
        if updated.value == "No flag yet" {
            updated.value = "None"
        }
        updated.notes = updated.notes.map {
            $0.replacingOccurrences(of: "Choosing a flag here", with: "Choosing a priority here")
        }
        return updated
    }

    private func taskInlineControls(_ card: TaskCard, scope: String, inlineDoors: [Door]) -> AnyView {
        AnyView(
            VStack(spacing: 0) {
                ForEach(inlineDoors) { door in
                    DoorView(door: displayDoor(door), open: state.open("door:\(scope):\(door.id)"))
                }
                if let door = card.holding?.door {
                    FilterDoor(door: door, id: "door:\(scope):\(door.id)")
                }
                if let brief = card.brief, !brief.first {
                    SessionBriefDoor(brief: brief, id: "door:\(scope):brief")
                }
            }
            .padding(.horizontal, 12)
            .background(
                TodayLook.fillQuiet.color.opacity(0.65),
                in: RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
            )
            .overlay(
                RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
                    .strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
        )
    }

    private func closureCallout(_ closure: TaskClosureProposal) -> AnyView {
        agentCallout(title: "✨ Moss suggests closing this task") {
            VStack(alignment: .leading, spacing: 8) {
                if let reason = closure.reason, !reason.isEmpty {
                    RecordMarkdownText(reason)
                        .font(sizes.text.body)
                        .foregroundStyle(.ink)
                }
                WrapLayout(spacing: 8) {
                    PaneButton(closure.accept, small: true)
                    PaneButton(closure.reject, small: true)
                }
            }
        }
    }

    private func suggestionBody(_ item: SuggestedItem, card: TaskCard, scope: String) -> some View {
        // Its project is the row above, as an open task's is.
        let doors = card.doors.filter { $0.id != "project" }
        var suggestion = item
        suggestion.chips.project = nil
        suggestion.doubt = nil
        suggestion.evidence = nil
        suggestion.reply = nil
        return VStack(alignment: .leading, spacing: 10) {
            if let told = suggestion.told {
                ChipsView(chips: suggestion.chips)
                SuggestedToldView(told: told)
            } else {
                SuggestedStartView(item: suggestion)
                if !doors.isEmpty { taskInlineControls(card, scope: scope, inlineDoors: doors) }
                SuggestedAnswersView(item: suggestion, compact: true)
            }
        }
    }

    // MARK: - Approval Detail (1. Info, 2. Related records, 3. Actions)

    private func approvalDetail(_ approval: ApprovalPresentation) -> some View {
        let related = approvalRelatedRows(approval)
        return VStack(alignment: .leading, spacing: 16) {
            // 1. Top-level record info
            VStack(alignment: .leading, spacing: 10) {
                switch approval {
                case let .toolCall(id, _, tool, callable, agentName, arguments, writes, createdAt, _, _):
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Text(agentName).font(sizes.text.bodyStrong).foregroundStyle(.ink)
                        Spacer(minLength: 0)
                        Text(createdAt, style: .relative).font(sizes.text.footnote).foregroundStyle(.inkSecond)
                    }
                    Text(tool)
                        .font(sizes.font(.callout, weight: .bold).monospaced())
                        .foregroundStyle(.ink)
                        .padding(.horizontal, 10)
                        .padding(.vertical, 5)
                        .background(TodayLook.fillQuiet.color, in: RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous))
                    if let callable, !callable.isEmpty, callable != tool {
                        Text(callable).font(sizes.text.footnote).foregroundStyle(.inkSecond).textSelection(.enabled)
                    }
                    if let arguments, !arguments.isEmpty {
                        Text(arguments)
                            .font(sizes.font(.caption).monospaced())
                            .foregroundStyle(.ink)
                            .fixedSize(horizontal: false, vertical: true)
                            .textSelection(.enabled)
                            .padding(10)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(TodayLook.fillQuiet.color, in: RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous))
                    }
                    if !writes.isEmpty {
                        WrapLayout(spacing: sizes.betweenChips) {
                            ForEach(Array(writes.enumerated()), id: \.offset) { _, write in
                                PillView(Pill(.caution, write))
                            }
                        }
                    }
                    Text("\(TodayKinds.approval)/\(id)")
                        .font(sizes.font(.caption).monospaced())
                        .foregroundStyle(.inkSecond)
                        .textSelection(.enabled)

                case let .patch(_, _, targetPath, _, summary, rationale, _, _, _):
                    PillView(Pill(.suggested, summary))
                    if let rationale, !rationale.isEmpty {
                        agentCallout(title: "✨ Moss rationale") {
                            RecordMarkdownText(rationale)
                                .font(sizes.text.body)
                                .foregroundStyle(.ink)
                        }
                    }
                    Text(targetPath)
                        .font(sizes.font(.caption).monospaced())
                        .foregroundStyle(.inkSecond)
                        .textSelection(.enabled)
                }
            }

            // 2. Related records
            if !related.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Related records")
                    detailRecordList(related)
                }
            }

            // 3. Actions
            VStack(alignment: .leading, spacing: 8) {
                sectionHeading("Actions")
                HStack(spacing: 10) {
                    decideButton(approval.yes, primary: true)
                    if approval.no != approval.yes { decideButton(approval.no, primary: false) }
                }
            }
        }
    }

    private func decideButton(_ button: ButtonPresentation, primary: Bool) -> some View {
        Button(button.title) {
            pane.perform(button)
            close()
        }
        .buttonStyle(.today(primary ? .primary : .secondary))
        .disabled(!button.enabled)
    }

    @ViewBuilder
    private func prepCallout(_ prep: TaskCard.PrepCard) -> some View {
        agentCallout(title: "✨ Chief of Staff Prep") {
            VStack(alignment: .leading, spacing: 10) {
                switch prep.state {
                case .none:
                    Text("Prepare a concise brief with linked context and human-approved draft actions.")
                        .font(sizes.text.footnote)
                        .foregroundStyle(.inkSecond)
                        .fixedSize(horizontal: false, vertical: true)
                    Button("Prepare brief") {
                        pane.send(.requestPrep(task: prep.taskID))
                    }
                    .buttonStyle(.today(.secondary))

                case .requested:
                    HStack(spacing: 8) {
                        ProgressView()
                            .controlSize(.small)
                        Text("Preparing brief\u{2026}")
                            .font(sizes.text.footnote)
                            .foregroundStyle(.inkSecond)
                    }

                case .approved:
                    HStack(alignment: .center, spacing: 8) {
                        Label("Approved and executed.", systemImage: "checkmark.circle.fill")
                            .font(sizes.text.footnote.weight(.medium))
                            .foregroundStyle(.ink)
                        Spacer(minLength: 4)
                        Button("Refresh brief") {
                            pane.send(.requestPrep(task: prep.taskID))
                        }
                        .buttonStyle(.today(.secondary))
                    }

                case .dismissed:
                    HStack(alignment: .center, spacing: 8) {
                        Text("Dismissed.")
                            .font(sizes.text.footnote)
                            .foregroundStyle(.inkSecond)
                        Spacer(minLength: 4)
                        Button("Prepare brief") {
                            pane.send(.requestPrep(task: prep.taskID))
                        }
                        .buttonStyle(.today(.secondary))
                    }

                case .ready, .countdown, .executing, .failed:
                    prepBody(prep)
                }
            }
        }
    }

    @ViewBuilder
    private func prepBody(_ prep: TaskCard.PrepCard) -> some View {
        if let risk = prep.riskLevel, !risk.isEmpty {
            WrapLayout(spacing: sizes.betweenChips) {
                let tone: Pill.Kind = risk == "high" ? .urgent : (risk == "medium" ? .caution : .neutral)
                PillView(Pill(tone, "\(risk.capitalized) risk"))
                if let confidence = prep.confidence {
                    PillView(Pill(.neutral, "\(confidence)% confidence"))
                }
            }
        }

        if let summary = prep.summary, !summary.isEmpty {
            RecordMarkdownText(summary)
                .font(sizes.text.body)
                .foregroundStyle(.ink)
        }

        if !prep.missingChecks.isEmpty {
            VStack(alignment: .leading, spacing: 4) {
                Text("Unverified checks")
                    .font(sizes.font(.caption, weight: .semibold))
                    .foregroundStyle(.cautionWords)
                ForEach(Array(prep.missingChecks.enumerated()), id: \.offset) { _, gap in
                    Text("- \(gap)")
                        .font(sizes.font(.caption))
                        .foregroundStyle(.inkSecond)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .padding(8)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(TodayLook.fillQuiet.color.opacity(0.6), in: RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous))
        }

        if !prep.sources.isEmpty {
            WrapLayout(spacing: 6) {
                ForEach(prep.sources) { source in
                    Button(source.title) {
                        pane.openURL(source.url)
                    }
                    .buttonStyle(.today(.secondary))
                }
            }
        }

        if let error = prep.error, !error.isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                Text(error)
                    .font(sizes.text.footnote)
                    .foregroundStyle(.cautionWords)
                    .fixedSize(horizontal: false, vertical: true)
                if prep.actions.isEmpty {
                    Button("Retry brief") {
                        pane.send(.requestPrep(task: prep.taskID))
                    }
                    .buttonStyle(.today(.secondary))
                }
            }
        }

        if prep.state == .countdown, let until = prep.countdownUntil {
            TimelineView(.periodic(from: .now, by: 1)) { context in
                let remaining = max(1, Int(ceil(until.timeIntervalSince(context.date))))
                HStack(spacing: 10) {
                    Text("Sending in \(remaining)s\u{2026}")
                        .font(sizes.text.footnote.weight(.medium))
                        .foregroundStyle(.ink)
                    Spacer(minLength: 4)
                    Button("Cancel") {
                        pane.send(.cancelPrepAction(task: prep.taskID))
                    }
                    .buttonStyle(.today(.secondary))
                }
            }
        } else if prep.state == .executing {
            HStack(spacing: 8) {
                ProgressView()
                    .controlSize(.small)
                Text("Executing approved actions\u{2026}")
                    .font(sizes.text.footnote)
                    .foregroundStyle(.inkSecond)
            }
        }

        let busy = prep.state == .countdown || prep.state == .executing
        if !prep.actions.isEmpty {
            let currentPayloads = Dictionary(uniqueKeysWithValues: prep.actions.map { ($0.id, mergedPayload(for: $0)) })

            VStack(alignment: .leading, spacing: 10) {
                ForEach(prep.actions) { action in
                    prepActionEditor(action, prep: prep, busy: busy)
                }

                let supportedCount = prep.actions.filter(\.supported).count
                HStack(spacing: 8) {
                    if supportedCount >= 2, let prepID = prep.prepID {
                        Button(supportedCount == 2 ? "Approve Both" : "Approve All") {
                            pane.send(.executeAllPrepActions(task: prep.taskID, prepID: prepID, payloads: currentPayloads))
                        }
                        .buttonStyle(.today(.primary))
                        .disabled(busy)
                    }
                    if let prepID = prep.prepID {
                        Button("Dismiss") {
                            pane.send(.dismissPrep(task: prep.taskID, prepID: prepID))
                        }
                        .buttonStyle(.today(.secondary))
                        .disabled(busy)
                    }
                }
            }
        } else if let prepID = prep.prepID {
            Button("Dismiss") {
                pane.send(.dismissPrep(task: prep.taskID, prepID: prepID))
            }
            .buttonStyle(.today(.secondary))
            .disabled(busy)
        }
    }

    private func mergedPayload(for action: TaskCard.PrepActionCard) -> JSONObject {
        var out = action.payload
        for field in action.fields where out[field.id] == nil && field.value != .null {
            out[field.id] = field.value
        }
        if let edits = prepPayloads[action.id] {
            for (key, value) in edits { out[key] = value }
        }
        return out
    }

    private func updatePayloadField(action: TaskCard.PrepActionCard, fieldID: String, value: JSONValue) {
        var obj = mergedPayload(for: action)
        obj[fieldID] = value
        prepPayloads[action.id] = obj
    }

    @ViewBuilder
    private func prepActionEditor(_ action: TaskCard.PrepActionCard, prep: TaskCard.PrepCard, busy: Bool) -> some View {
        let payload = mergedPayload(for: action)

        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(action.label)
                    .font(sizes.text.footnote.weight(.semibold))
                    .foregroundStyle(.ink)
                if let target = action.targetLabel, !target.isEmpty {
                    Text(target)
                        .font(sizes.font(.caption).monospaced())
                        .foregroundStyle(.inkSecond)
                }
            }
            if !action.summary.isEmpty {
                Text(action.summary)
                    .font(sizes.font(.caption))
                    .foregroundStyle(.inkSecond)
                    .fixedSize(horizontal: false, vertical: true)
            }

            ForEach(action.fields) { field in
                prepFieldEditor(field, action: action, value: payload[field.id] ?? field.value, busy: busy)
            }

            if let reason = action.unsupportedReason, !action.supported {
                Text(reason)
                    .font(sizes.font(.caption))
                    .foregroundStyle(.cautionWords)
            } else if let prepID = prep.prepID {
                Button(action.label) {
                    pane.send(.executePrepAction(task: prep.taskID, prepID: prepID, actionID: action.id, payload: payload))
                }
                .buttonStyle(.today(.secondary))
                .disabled(busy)
            }
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(TodayLook.fillQuiet.color.opacity(0.45), in: RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous))
    }

    @ViewBuilder
    private func prepFieldEditor(
        _ field: TaskCard.PrepActionField, action: TaskCard.PrepActionCard, value: JSONValue, busy: Bool
    ) -> some View {
        let rawKey = "\(action.id):\(field.id)"
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 4) {
                Text(field.required ? "\(field.label) *" : field.label)
                    .font(sizes.font(.caption).weight(.medium))
                    .foregroundStyle(.inkSecond)
                if !field.description.isEmpty {
                    Text("— \(field.description)")
                        .font(sizes.font(.caption))
                        .foregroundStyle(.inkSecond)
                        .lineLimit(1)
                }
            }

            switch field.kind {
            case let .choice(options):
                let selection = Binding<String>(
                    get: { value.stringValue ?? (field.required ? (options.first ?? "") : "") },
                    set: { next in
                        updatePayloadField(action: action, fieldID: field.id, value: next.isEmpty ? .null : .string(next))
                    }
                )
                if options.count <= 3 && field.required {
                    Picker(field.label, selection: selection) {
                        ForEach(options, id: \.self) { opt in Text(opt.capitalized).tag(opt) }
                    }
                    .pickerStyle(.segmented)
                    .labelsHidden()
                    .disabled(busy)
                } else {
                    Picker(field.label, selection: selection) {
                        if !field.required { Text("Unset").tag("") }
                        ForEach(options, id: \.self) { opt in Text(opt).tag(opt) }
                    }
                    .pickerStyle(.menu)
                    .labelsHidden()
                    .disabled(busy)
                }

            case .toggle:
                let toggle = Binding<Bool>(
                    get: { value.bool ?? false },
                    set: { updatePayloadField(action: action, fieldID: field.id, value: .bool($0)) }
                )
                Toggle(field.label, isOn: toggle)
                    .font(sizes.text.footnote)
                    .disabled(busy)

            case let .text(multiline):
                let textBinding = Binding<String>(
                    get: { value.stringValue ?? "" },
                    set: { updatePayloadField(action: action, fieldID: field.id, value: .string($0)) }
                )
                TextField(field.label, text: textBinding, axis: multiline ? .vertical : .horizontal)
                    .textFieldStyle(.plain)
                    .font(sizes.text.footnote)
                    .padding(8)
                    .background(TodayLook.fillQuiet.color, in: RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous))
                    .disabled(busy)

            case .integer:
                let intBinding = Binding<String>(
                    get: { prepRawInputs[rawKey] ?? value.int.map(String.init) ?? "" },
                    set: { next in
                        prepRawInputs[rawKey] = next
                        let trimmed = next.trimmingCharacters(in: .whitespacesAndNewlines)
                        if trimmed.isEmpty {
                            updatePayloadField(action: action, fieldID: field.id, value: .null)
                        } else if let n = Int(trimmed) {
                            updatePayloadField(action: action, fieldID: field.id, value: .number(Decimal(n)))
                        }
                    }
                )
                TextField(field.label, text: intBinding)
                    .textFieldStyle(.plain)
                    .font(sizes.text.footnote.monospacedDigit())
                    .padding(8)
                    .background(TodayLook.fillQuiet.color, in: RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous))
                    .disabled(busy)

            case .number:
                let decBinding = Binding<String>(
                    get: { prepRawInputs[rawKey] ?? value.decimal.map { "\($0)" } ?? "" },
                    set: { next in
                        prepRawInputs[rawKey] = next
                        let trimmed = next.trimmingCharacters(in: .whitespacesAndNewlines)
                        if trimmed.isEmpty {
                            updatePayloadField(action: action, fieldID: field.id, value: .null)
                        } else if let d = Decimal(string: trimmed) {
                            updatePayloadField(action: action, fieldID: field.id, value: .number(d))
                        }
                    }
                )
                TextField(field.label, text: decBinding)
                    .textFieldStyle(.plain)
                    .font(sizes.text.footnote.monospacedDigit())
                    .padding(8)
                    .background(TodayLook.fillQuiet.color, in: RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous))
                    .disabled(busy)

            case .json:
                let jsonBinding = Binding<String>(
                    get: {
                        prepRawInputs[rawKey] ?? (value == .null ? "" : value.jsonText)
                    },
                    set: { next in
                        prepRawInputs[rawKey] = next
                        let trimmed = next.trimmingCharacters(in: .whitespacesAndNewlines)
                        if trimmed.isEmpty {
                            updatePayloadField(action: action, fieldID: field.id, value: .null)
                        } else if let data = trimmed.data(using: .utf8), let parsed = try? JSONValue(data: data) {
                            updatePayloadField(action: action, fieldID: field.id, value: parsed)
                        }
                    }
                )
                TextField(field.label, text: jsonBinding, axis: .vertical)
                    .textFieldStyle(.plain)
                    .font(sizes.font(.caption).monospaced())
                    .padding(8)
                    .background(TodayLook.fillQuiet.color, in: RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous))
                    .disabled(busy)
            }
        }
    }

    // MARK: - Session Detail (1. Info, 2. Related records, 3. Actions)

    private func liveSession(_ session: AgentSession) -> AgentSession {
        app.island.sessions.first { $0.id == session.id }
            ?? app.island.moss.sessions.first { $0.id == session.id }
            ?? app.island.now.sessions.first { $0.id == session.id }
            ?? app.island.now.runningSessions.first { $0.id == session.id }
            ?? session
    }

    private func sessionDetail(_ session: AgentSession) -> some View {
        let linkedProject = app.island.sessionProjects[session.id]
        let heldTasks = app.island.sessionTasks[session.id] ?? []
        let related = sessionRelatedRows(session, linkedProject: linkedProject, heldTasks: heldTasks)
        let showsRawRepo: String? = {
            guard let repo = session.project?.trimmingCharacters(in: .whitespacesAndNewlines), !repo.isEmpty else { return nil }
            if let linkedProject {
                let full = linkedProject.name.lowercased()
                let short = IslandProjectOption.short(linkedProject.name).lowercased()
                let lower = repo.lowercased()
                if lower == full || lower == short { return nil }
            }
            return repo
        }()
        return VStack(alignment: .leading, spacing: 16) {
            // 1. Top-level record info
            VStack(alignment: .leading, spacing: 12) {
                WrapLayout(spacing: sizes.betweenChips) {
                    PillView(sessionPill(session))
                    if let showsRawRepo { PillView(Pill(.neutral, showsRawRepo), symbol: "folder") }
                    if let tool = session.tool { PillView(Pill(.neutral, tool), symbol: "cpu") }
                    if let host = session.host { PillView(Pill(.neutral, host), symbol: "desktopcomputer") }
                }

                detailProjectRow(
                    itemTitle: session.name,
                    linkedProject: linkedProject,
                    selectedID: session.list,
                    enabled: app.island.canSetSessionProject,
                    disabledNote: app.island.canSetSessionProject
                        ? nil
                        : "Waiting for server upgrade (today v10) before session projects can be saved."
                ) { projectID in
                    pane.send(.setSessionProject(session: session.id, project: projectID))
                }

                if let question = session.question, !question.isEmpty {
                    agentCallout(title: "✨ Waiting for your answer") {
                        Text(question)
                            .font(sizes.text.body)
                            .foregroundStyle(.ink)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }

                if let last = session.lastLine, !last.isEmpty, last != session.question {
                    agentCallout(title: "✨ Latest agent output") {
                        Text(last)
                            .font(sizes.text.body)
                            .foregroundStyle(.inkSecond)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }

                Text(session.path)
                    .font(sizes.font(.caption).monospaced())
                    .foregroundStyle(.inkSecond)
                    .textSelection(.enabled)
            }

            // 2. Related records
            if !related.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Related records")
                    detailRecordList(related)
                }
            }

            // 3. Actions
            if session.url != nil || !session.putAway {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Actions")
                    WrapLayout(spacing: 10) {
                        if let url = session.url {
                            Button {
                                pane.openURL(url)
                            } label: {
                                Label("Open in T3", systemImage: "arrow.up.right")
                            }
                            .buttonStyle(.today(.primary))
                        }
                        if !session.putAway {
                            Button("Mark done") {
                                pane.send(.settleSession(id: session.id))
                                close()
                            }
                            .buttonStyle(.today(session.url == nil ? .primary : .secondary))
                        }
                    }
                }
            }
        }
    }

    private func detailProjectRow(
        itemTitle: String,
        linkedProject: ProjectChip?,
        selectedID: String?,
        enabled: Bool = true,
        disabledNote: String? = nil,
        onSelect: @escaping (String?) -> Void
    ) -> AnyView {
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
        let projectTree = app.island.assignableProjectTree
        let disabled = !enabled || projectTree.isEmpty
        let actionTitle = selectedID == nil ? "Assign project" : "Change project"
        let currentTitle = linkedProject.map { ($0.suggested ? "✨ " : "") + IslandProjectOption.short($0.name) } ?? "No project"

        return AnyView(
            VStack(alignment: .leading, spacing: 6) {
                Button {
                    envNav?.presentProjectPicker(
                        IslandProjectPickerRequest(
                            title: actionTitle,
                            itemTitle: itemTitle,
                            projectTree: projectTree,
                            selectedID: selectedID,
                            select: onSelect
                        ),
                        push: true
                    )
                } label: {
                    HStack(spacing: 10) {
                        if let linkedProject {
                            TileView(tile: linkedProject.tile, size: .chip)
                        } else {
                            Image(systemName: "folder")
                                .font(sizes.text.footnote.weight(.medium))
                                .foregroundStyle(.inkSecond)
                                .frame(width: 20, height: 20)
                        }

                        VStack(alignment: .leading, spacing: 1) {
                            Text("Project")
                                .font(sizes.font(.caption))
                                .foregroundStyle(.inkSecond)
                            Text(currentTitle)
                                .font(sizes.text.footnote.weight(.semibold))
                                .foregroundStyle(linkedProject == nil ? .inkSecond : .ink)
                                .lineLimit(1)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)

                        Text(actionTitle)
                            .font(sizes.font(.caption, weight: .semibold))
                            .foregroundStyle(.ink)
                            .fixedSize()
                            .padding(.horizontal, 10)
                            .padding(.vertical, 6)
                            .background(
                                TodayLook.card.color.opacity(scheme == .dark ? 0.60 : 0.90),
                                in: Capsule()
                            )
                            .overlay(Capsule().strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
                    }
                    .padding(.horizontal, 12)
                    .padding(.vertical, 10)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .background(TodayLook.fillQuiet.color.opacity(0.65), in: shape)
                    .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
                    .contentShape(shape)
                }
                .buttonStyle(.plain)
                .disabled(disabled)
                .opacity(disabled ? 0.55 : 1)

                if let disabledNote, !disabledNote.isEmpty {
                    Text(disabledNote)
                        .font(sizes.font(.caption))
                        .foregroundStyle(.inkSecond)
                        .padding(.horizontal, 4)
                }
            }
        )
    }

    private func sessionPill(_ session: AgentSession) -> Pill {
        switch session.state {
        case .waiting: Pill(.caution, "Waiting for you")
        case .failed: Pill(.urgent, "Failed")
        case .running: Pill(.neutral, "Running")
        case .finished: Pill(.neutral, "Finished")
        }
    }

    // MARK: - Pinned "✨ Chat with Moss" Footer

    private var mossAction: (() -> Void)? {
        if let door = resolvedChatDoor, let chat = pane.chat {
            return { chat(door, nil) }
        }
        return islandAskMoss
    }

    private var footer: AnyView {
        let scope = resolvedChatDoor?.scope ?? ""
        let chatTitle =
            if scope.hasPrefix("project:") { "Ask Moss about this project" } else if scope.hasPrefix("task:") { TaskInlineContext.mossThreadTitle } else {
                "Chat with Moss"
            }
        let openMoss = mossAction
        let canChat = openMoss != nil
        return AnyView(
            HStack {
                Button {
                    openMoss?()
                } label: {
                    HStack(spacing: 8) {
                        Text("✨")
                            .font(sizes.text.body)
                        Text(chatTitle)
                            .font(sizes.text.button)
                            .foregroundStyle(.mossWords)
                        Spacer(minLength: 4)
                        Image(systemName: "bubble.left.fill")
                            .font(sizes.font(.footnote, weight: .semibold))
                            .foregroundStyle(.mossWords)
                    }
                    .padding(.horizontal, 16)
                    .frame(maxWidth: .infinity, minHeight: 40)
                    .background(
                        TodayLook.mossFill.color.opacity(scheme == .dark ? 0.85 : 0.72),
                        in: Capsule()
                    )
                    .overlay(Capsule().strokeBorder(TodayLook.moss.color.opacity(0.32), lineWidth: 0.5))
                    .contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .disabled(!canChat)
                .opacity(canChat ? 1 : 0.45)
            }
            .padding(.horizontal, 18)
            .padding(.top, 10)
            .padding(.bottom, presentation == .nativeSheet ? 16 : 12)
        )
    }

    private var resolvedChatDoor: ChatDoor? {
        switch detail {
        case let .route(route):
            let page = app.page(route)
            switch (route, page) {
            case let (.meeting(id), .meeting(meeting)):
                if let door = meeting.card.moss?.chat { return door }
                for action in meeting.card.actions {
                    if case let .askMoss(door) = action.kind { return door }
                }
                let attachmentPaths = (app.island.meetingContexts[id]?.attachments ?? [])
                    .filter { $0.status != .skipped }
                    .map(\.path)
                var about: [String] = []
                var seen: Set<String> = []
                for candidate in [meeting.recordPath].compactMap({ $0 }) + attachmentPaths where !candidate.isEmpty {
                    if seen.insert(candidate).inserted {
                        about.append(candidate)
                        if about.count >= 8 { break }
                    }
                }
                return ChatDoor(
                    scope: "meeting:\(id)",
                    agent: TodayKinds.assistant,
                    name: meeting.title,
                    sends: true,
                    about: about,
                    lead: about.isEmpty ? "Meeting: \(meeting.title) (\(meeting.eyebrow))" : nil)
            case let (.task(id), .task(task)):
                if let door = task.card.moss?.chat { return door }
                for action in task.card.actions {
                    if case let .askMoss(door) = action.kind { return door }
                }
                return ChatDoor(
                    scope: "task:\(id)",
                    agent: TodayKinds.assistant,
                    name: task.title,
                    sends: true,
                    about: ["\(TodayKinds.task)/\(id)"])
            case let (.project(id), .project(project)):
                return project.moss?.chat
                    ?? ChatDoor(
                        scope: "project:\(id)",
                        agent: TodayKinds.assistant,
                        name: project.name,
                        sends: true,
                        about: ["\(TodayKinds.list)/\(id)"])
            case let (.person(id), .person(person)):
                return person.moss?.chat
                    ?? ChatDoor(
                        scope: "person:\(id)",
                        agent: TodayKinds.assistant,
                        name: person.name,
                        sends: true,
                        about: ["\(TodayKinds.contact)/\(id)"])
            default:
                if case .missing = page, let fallback = fallbackAttachment(for: route) {
                    return attachmentChatDoor(fallback)
                }
                return app.pane.composer.chat
            }
        case let .attachment(raw):
            return attachmentChatDoor(liveAttachment(raw))
        case let .session(rawSession):
            let session = liveSession(rawSession)
            return ChatDoor(
                scope: "session:\(session.id)",
                agent: TodayKinds.assistant,
                name: session.name,
                sends: true,
                about: [session.path])
        case let .approval(approval):
            let about: [String] =
                switch approval {
                case let .toolCall(id, _, _, _, _, _, _, _, _, _): ["\(TodayKinds.approval)/\(id)"]
                case let .patch(_, _, targetPath, _, _, _, _, _, _): [targetPath]
                }
            return ChatDoor(
                scope: approval.id,
                agent: TodayKinds.assistant,
                name: approval.title,
                sends: true,
                about: about)
        case let .update(raw):
            let entry = liveUpdate(raw)
            for action in entry.item.actions {
                if case let .askMoss(door) = action.kind { return door }
            }
            return ChatDoor(
                scope: "update:\(entry.id)",
                agent: TodayKinds.assistant,
                name: entry.item.text,
                sends: true,
                about: entry.item.recordPath.map { [$0] } ?? [])
        case let .run(rawRun):
            return liveRun(rawRun).chat
        case .mossSettings, .playbooks:
            return nil
        }
    }

    private func attachmentChatDoor(_ attachment: ContextAttachment) -> ChatDoor {
        let about = [attachment.path, attachment.target].compactMap { $0 }.filter { !$0.isEmpty }
        for action in attachment.actions where action.kind == .mnemechat {
            let existingThread = action.payload?["threadId"]?.text ?? action.payload?["thread"]?.text
            return ChatDoor(
                scope: "attachment:\(attachment.id)",
                agent: TodayKinds.assistant,
                thread: existingThread,
                name: attachment.title,
                sends: true,
                about: about,
                lead: action.prompt ?? attachment.summary
            )
        }
        return ChatDoor(
            scope: "attachment:\(attachment.id)",
            agent: TodayKinds.assistant,
            name: attachment.title,
            sends: true,
            about: about,
            lead: attachment.summary
        )
    }

    // MARK: - Helpers & Provenance Building Blocks

    private func nonChatActions(_ actions: [RecordAction]) -> [RecordAction] {
        actions.filter {
            if case .askMoss = $0.kind { return false }
            return true
        }
    }

    private func sectionHeading(_ title: String) -> some View {
        Text(title.uppercased())
            .font(sizes.font(.caption, weight: .semibold))
            .foregroundStyle(.inkSecond)
            .padding(.horizontal, 2)
    }

    private func agentCallout<Content: View>(title: String, @ViewBuilder content: () -> Content) -> AnyView {
        let labeledTitle = title.hasPrefix("✨") ? title : "✨ " + title
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
        return AnyView(
            VStack(alignment: .leading, spacing: 8) {
                Text(labeledTitle)
                    .font(sizes.font(.caption, weight: .semibold))
                    .foregroundStyle(.mossWords)
                content()
            }
            .padding(12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(TodayLook.mossFill.color.opacity(scheme == .dark ? 0.60 : 0.55), in: shape)
            .overlay(shape.strokeBorder(TodayLook.moss.color.opacity(0.28), lineWidth: 0.5))
        )
    }

    // MARK: - Unified Related Record List

    private func provenanceList(_ chips: [TaskCard.ProvenanceChip]) -> some View {
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
        return VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(chips.enumerated()), id: \.element.id) { index, chip in
                if index > 0 {
                    Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
                }
                VStack(alignment: .leading, spacing: 4) {
                    HStack(alignment: .firstTextBaseline, spacing: 6) {
                        Text(chip.label)
                            .font(sizes.text.footnote.weight(.semibold))
                            .foregroundStyle(.ink)
                            .lineLimit(2)
                        Spacer(minLength: 4)
                        Text(chip.sourceLabel)
                            .font(sizes.font(.caption2, weight: .semibold))
                            .foregroundStyle(.inkSecond)
                            .padding(.horizontal, 6)
                            .padding(.vertical, 2)
                            .background(TodayLook.fillQuiet.color, in: Capsule())
                    }
                    if !chip.rationale.isEmpty {
                        Text(chip.rationale)
                            .font(sizes.font(.caption))
                            .foregroundStyle(.inkSecond)
                            .multilineTextAlignment(.leading)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 10)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .background(TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.72 : 0.75), in: shape)
        .clipShape(shape)
        .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
    }

    private struct DetailRecordRow: Identifiable {
        var id: String
        var symbol: String
        var tone: IslandTypeBadge.Tone = .neutral
        var title: String
        var typeLabel: String
        var subtitle: String?
        var quote: String?
        var agentNote: String?
        var isInferred = false
        var detail: IslandDetail? = nil
        var route: TodayRoute?
        var url: String?
        var extraLinks: [SourceLink] = []
        var tick: ButtonPresentation?
        var remove: ButtonPresentation?
    }

    private func detailRecordList(_ rows: [DetailRecordRow]) -> AnyView {
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
        return AnyView(
            VStack(alignment: .leading, spacing: 0) {
                ForEach(Array(rows.enumerated()), id: \.element.id) { index, item in
                    if index > 0 {
                        Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5).padding(.leading, 48)
                    }
                    detailRecordRow(item)
                }
            }
            .background(TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.72 : 0.75), in: shape)
            .clipShape(shape)
            .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
        )
    }

    private func detailRecordRow(_ item: DetailRecordRow) -> AnyView {
        let canTap = item.detail != nil || item.route != nil || item.url != nil
        let unlinkedSparkle = !canTap && !item.isInferred
        let removeEntries = [item.remove].compactMap { $0 }

        return AnyView(
            VStack(alignment: .leading, spacing: 8) {
                HStack(alignment: .top, spacing: 10) {
                    Button {
                        if let detail = item.detail {
                            envNav?.pushDetail(detail)
                        } else if let route = item.route {
                            if islandHasPage(route, in: app) || fallbackAttachment(for: route) != nil {
                                pane.open(route)
                            } else if let url = item.url, !url.isEmpty {
                                pane.openURL(url)
                            }
                        } else if let url = item.url {
                            pane.openURL(url)
                        }
                    } label: {
                        HStack(alignment: .top, spacing: 10) {
                            IslandTypeBadge(symbol: item.symbol, tone: item.tone, size: 28)
                            VStack(alignment: .leading, spacing: 3) {
                                HStack(spacing: 6) {
                                    Text(unlinkedSparkle ? "✨ \(item.typeLabel)" : item.typeLabel)
                                        .font(sizes.font(.caption2, weight: .semibold))
                                        .foregroundStyle(unlinkedSparkle ? .mossWords : .inkSecond)
                                    if item.isInferred {
                                        Text("✨ Inferred")
                                            .font(sizes.font(.caption2, weight: .semibold))
                                            .foregroundStyle(.mossWords)
                                    }
                                    if let subtitle = item.subtitle, !subtitle.isEmpty {
                                        Text("· \(subtitle)")
                                            .font(sizes.font(.caption2))
                                            .foregroundStyle(.inkSecond)
                                            .lineLimit(1)
                                    }
                                }

                                Text(item.title)
                                    .font(sizes.text.footnote.weight(.semibold))
                                    .foregroundStyle(.ink)
                                    .multilineTextAlignment(.leading)
                                    .fixedSize(horizontal: false, vertical: true)

                                if let quote = item.quote, !quote.isEmpty {
                                    QuotationView(quote)
                                        .padding(.top, 2)
                                }

                                if let agentNote = item.agentNote, !agentNote.isEmpty {
                                    Text(agentNote.hasPrefix("✨") ? agentNote : "✨ \(agentNote)")
                                        .font(sizes.font(.caption))
                                        .foregroundStyle(.mossWords)
                                        .multilineTextAlignment(.leading)
                                        .fixedSize(horizontal: false, vertical: true)
                                }
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)

                            if item.detail != nil || item.route != nil {
                                Image(systemName: "chevron.right")
                                    .font(sizes.font(.caption, weight: .semibold))
                                    .foregroundStyle(.inkQuiet)
                                    .padding(.top, 6)
                            } else if item.url != nil {
                                Image(systemName: Symbol.leaves.systemName)
                                    .font(sizes.font(.caption, weight: .semibold))
                                    .foregroundStyle(.inkQuiet)
                                    .padding(.top, 6)
                            }
                        }
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .disabled(!canTap)

                    if let tick = item.tick {
                        PaneButton(tick, small: true)
                    }
                }

                if !item.extraLinks.isEmpty {
                    WrapLayout(spacing: 6) {
                        ForEach(item.extraLinks) { SourceLinkButton(link: $0) }
                    }
                    .padding(.leading, 38)
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 10)
            .rowMenu(removeEntries)
        )
    }

    // MARK: - Record Row Converters

    private func meetingRelatedRows(_ card: MeetingCard) -> [DetailRecordRow] {
        var rows: [DetailRecordRow] = []
        var seenRoutes = Set<TodayRoute>()
        var seenURLs = Set<String>()

        for link in card.related {
            let route = link.page?.opens
            let primaryURL = route == nil ? link.links.first?.url : nil
            let extraLinks = route != nil ? link.links : Array(link.links.dropFirst())
            if let route { seenRoutes.insert(route) }
            if let primaryURL { seenURLs.insert(primaryURL) }
            for extra in extraLinks { seenURLs.insert(extra.url) }

            let kind = route != nil ? RecordKind.task : RecordKind.classify(source: link.pill.word, links: link.links, text: link.title)
            let subtitleParts = [link.date, link.pill.word].compactMap { $0 }.filter { !$0.isEmpty }
            rows.append(
                DetailRecordRow(
                    id: "rel:" + link.id,
                    symbol: kind.symbol,
                    tone: link.inferred != nil ? .moss : .neutral,
                    title: link.title ?? link.links.first?.title ?? link.pill.word,
                    typeLabel: kind.label,
                    subtitle: subtitleParts.isEmpty ? nil : subtitleParts.joined(separator: " · "),
                    quote: link.quote,
                    agentNote: link.why,
                    isInferred: link.inferred != nil,
                    route: route,
                    url: primaryURL,
                    extraLinks: extraLinks,
                    remove: link.remove))
        }

        for task in card.between {
            if let route = task.opens, !seenRoutes.insert(route).inserted { continue }
            let subtitle = [card.betweenTitle, task.line].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
            rows.append(
                DetailRecordRow(
                    id: "between:" + task.id,
                    symbol: RecordKind.task.symbol,
                    tone: task.pill?.kind == .urgent ? .urgent : .neutral,
                    title: task.title,
                    typeLabel: "Task",
                    subtitle: subtitle.isEmpty ? nil : subtitle,
                    route: task.opens,
                    tick: task.tick))
        }

        for item in card.liveRelated {
            if let route = item.opens, !seenRoutes.insert(route).inserted { continue }
            if let url = item.url, !seenURLs.insert(url).inserted { continue }
            rows.append(
                DetailRecordRow(
                    id: "live:" + item.id,
                    symbol: item.kind.symbol,
                    tone: item.kind == .agentRun ? .moss : .neutral,
                    title: item.title,
                    typeLabel: item.kind.label,
                    subtitle: item.subtitle,
                    isInferred: item.kind == .agentRun,
                    route: item.opens,
                    url: item.url))
        }

        for link in card.invite {
            guard seenURLs.insert(link.url).inserted else { continue }
            rows.append(
                DetailRecordRow(
                    id: "invite:" + link.id,
                    symbol: "link",
                    tone: .neutral,
                    title: link.title,
                    typeLabel: "Invite link",
                    subtitle: link.label,
                    url: link.url))
        }

        return rows
    }

    private func taskRowToDetailRow(_ task: TaskLine) -> DetailRecordRow? {
        DetailRecordRow(
            id: "held:" + task.id,
            symbol: RecordKind.task.symbol,
            tone: task.pill?.kind == .urgent ? .urgent : .neutral,
            title: task.title,
            typeLabel: "Task",
            subtitle: task.line,
            route: task.opens,
            tick: task.tick)
    }

    @ViewBuilder private func projectDetail(_ project: ProjectPage, id: String) -> some View {
        let sessionsByID = Dictionary(app.island.sessions.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        let sessions = project.workSessions.compactMap { sessionsByID[$0.id] }
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
        let hasAnyPriority = Flag.allCases.contains { flag in
            project.flag.options.rows.first(where: { $0.id == flag.rawValue })?.selected ?? false
        }
        VStack(alignment: .leading, spacing: 16) {
            ProjectDecisions(page: project)
            if project.livingBrief != nil || project.refreshBrief != nil {
                projectLivingBriefCard(project)
            }

            if !project.clashes.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Calendar clashes")
                    projectClashesSection(project.clashes)
                }
            }

            if !project.openPRs.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Open PRs")
                    projectPRsSection(project.openPRs)
                }
            }

            if !sessions.isEmpty {
                let expanded = Binding(
                    get: { workSessionsExpanded ?? sessions.contains { $0.state == .waiting || $0.state == .failed } },
                    set: { workSessionsExpanded = $0 })
                DisclosureGroup("Work sessions (\(sessions.count))", isExpanded: expanded) {
                    codingSessionsSection(sessions: sessions, listID: id, taskID: nil)
                }
            }

            if let door = resolvedChatDoor, door.sends, let draftChat = pane.draftChat, let draft = project.coordinationDraft {
                Button {
                    var destination = door
                    destination.appendsDraft = true
                    draftChat(destination, draft)
                } label: {
                    Label("Plan next steps", systemImage: "checklist")
                }
                .buttonStyle(.today(.secondary))
            }

            if !project.activeThreads.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Active threads")
                    projectThreadsSection(project.activeThreads)
                }
            }

            if !project.keyDocs.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Key docs & trackers")
                    projectDocsSection(project.keyDocs)
                }
            }

            VStack(alignment: .leading, spacing: 8) {
                sectionHeading("Priority")
                WrapLayout(spacing: 6) {
                    ForEach(Flag.allCases, id: \.self) { flag in
                        let option = project.flag.options.rows.first { $0.id == flag.rawValue }
                        let active = option?.selected ?? false
                        let suggested = (option?.suggested ?? false) && !active
                        IslandFilterPill(title: suggested ? "✨ \(flag.word)" : flag.word, active: active) {
                            IslandFlagSwatch(flag: flag, active: active)
                        } action: {
                            withAnimation(.snappy) {
                                pane.send(option?.command ?? .setPriority(project: id, flag))
                            }
                        }
                    }
                    IslandFilterPill(title: "None", active: !hasAnyPriority) {
                        withAnimation(.snappy) {
                            if hasAnyPriority {
                                pane.send(.removePriority(project: id))
                            }
                        }
                    }
                }
            }
            .padding(12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(
                TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.72 : 0.75),
                in: shape
            )
            .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))

            ProjectPageView(page: project, head: false, showMoss: false)
        }
    }

    // MARK: - Living Project Brief, PRs, Threads, Clashes, Scheduled Actions & T3

    private func projectLivingBriefCard(_ project: ProjectPage) -> some View {
        agentCallout(title: "✨ Living Status Brief") {
            if let brief = project.livingBrief {
                IslandLivingBriefContent(brief: brief, refreshButton: project.refreshBrief)
            } else {
                HStack(alignment: .center, spacing: 8) {
                    Text("Generate a concise summary of PRs, active threads, blockers, and next move.")
                        .font(sizes.text.footnote)
                        .foregroundStyle(.inkSecond)
                        .fixedSize(horizontal: false, vertical: true)
                    Spacer(minLength: 4)
                    if let refresh = project.refreshBrief {
                        Button(refresh.title) {
                            pane.perform(refresh)
                        }
                        .buttonStyle(.today(.secondary))
                    }
                }
            }
        }
    }

    private func openBriefTarget(path: String?, url: String?) {
        islandOpenBriefTarget(path: path, url: url, app: app, nav: envNav, pane: pane)
    }

    private func projectClashesSection(_ clashes: [ProjectBrief.CalendarClash]) -> some View {
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
        return VStack(alignment: .leading, spacing: 8) {
            ForEach(clashes) { clash in
                let windowText: String? = {
                    guard let start = clash.start, let end = clash.end else { return nil }
                    return "\(start.formatted(date: .omitted, time: .shortened))–\(end.formatted(date: .omitted, time: .shortened))"
                }()
                HStack(alignment: .top, spacing: 8) {
                    Image(systemName: "rectangle.on.rectangle")
                        .font(sizes.font(.footnote, weight: .semibold))
                        .foregroundStyle(.cautionWords)
                    VStack(alignment: .leading, spacing: 2) {
                        Text("\(clash.title) \u{2715} \(clash.withTitle)")
                            .font(sizes.text.footnote.weight(.medium))
                            .foregroundStyle(.ink)
                            .fixedSize(horizontal: false, vertical: true)
                        if let windowText {
                            Text(windowText)
                                .font(sizes.font(.caption))
                                .foregroundStyle(.cautionWords)
                        }
                    }
                }
                .padding(10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(TodayLook.cautionFill.color.opacity(0.45), in: shape)
                .overlay(shape.strokeBorder(TodayLook.cautionWords.color.opacity(0.24), lineWidth: 0.5))
            }
        }
    }

    private func projectPRsSection(_ prs: [ProjectBrief.LinkedPR]) -> some View {
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
        return VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(prs.enumerated()), id: \.element.id) { index, pr in
                if index > 0 {
                    Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
                }
                IslandLinkedPRRow(pr: pr)
            }
        }
        .background(TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.55 : 0.7), in: shape)
        .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
    }

    private func projectThreadsSection(_ threads: [ProjectBrief.LinkedThread]) -> some View {
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
        return VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(threads.enumerated()), id: \.element.id) { index, thread in
                if index > 0 {
                    Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
                }
                IslandLinkedThreadRow(thread: thread)
            }
        }
        .background(TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.55 : 0.7), in: shape)
        .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
    }

    private func projectDocsSection(_ docs: [ProjectBrief.LinkedDoc]) -> some View {
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
        return VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(docs.enumerated()), id: \.element.id) { index, doc in
                if index > 0 {
                    Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
                }
                Button {
                    openBriefTarget(path: doc.path, url: doc.url)
                } label: {
                    HStack(alignment: .center, spacing: 10) {
                        IslandTypeBadge(symbol: "doc.text", tone: .neutral, size: 28)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(doc.title)
                                .font(sizes.text.rowTitle)
                                .foregroundStyle(.ink)
                                .lineLimit(1)
                            let meta = [doc.kind, doc.subtitle].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
                            if !meta.isEmpty {
                                Text(meta)
                                    .font(sizes.text.footnote)
                                    .foregroundStyle(.inkSecond)
                                    .lineLimit(1)
                            }
                        }
                        Spacer(minLength: 4)
                        if doc.url != nil || doc.path != nil {
                            Image(systemName: "arrow.up.right")
                                .font(sizes.font(.caption2, weight: .semibold))
                                .foregroundStyle(.inkQuiet)
                        }
                    }
                    .padding(12)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(doc.url == nil && doc.path == nil)
            }
        }
        .background(TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.55 : 0.7), in: shape)
        .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
    }

    private func scheduledActionsList(_ items: [ScheduledActionItem]) -> some View {
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
        return VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(items.enumerated()), id: \.element.id) { index, action in
                if index > 0 {
                    Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
                }
                VStack(alignment: .leading, spacing: 8) {
                    HStack(alignment: .top, spacing: 8) {
                        IslandTypeBadge(symbol: "clock.arrow.circlepath", tone: action.enabled ? .accent : .neutral, size: 28)
                        VStack(alignment: .leading, spacing: 3) {
                            HStack(spacing: 6) {
                                Text(action.label)
                                    .font(sizes.text.rowTitle)
                                    .foregroundStyle(.ink)
                                    .lineLimit(2)
                                if !action.enabled {
                                    PillView(Pill(.neutral, "Paused"))
                                }
                                if let rrule = action.rrule, !rrule.isEmpty {
                                    PillView(Pill(.neutral, "Recurring"))
                                }
                            }
                            let timeLine = action.runAt.formatted(date: .abbreviated, time: .shortened)
                            let detail = [timeLine, action.actionSummary].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
                            Text(detail)
                                .font(sizes.text.footnote)
                                .foregroundStyle(.inkSecond)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                    WrapLayout(spacing: 8) {
                        Button(action.enabled ? "Pause" : "Resume") {
                            pane.send(.toggleScheduledAction(id: action.id, version: action.version, enabled: !action.enabled))
                        }
                        .buttonStyle(.today(.secondary))
                        Button("Cancel", role: .destructive) {
                            pane.send(.cancelScheduledAction(id: action.id, version: action.version))
                        }
                        .buttonStyle(.today(.secondary))
                    }
                }
                .padding(12)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .background(TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.55 : 0.7), in: shape)
        .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
    }

    private func codingSessionsSection(sessions: [AgentSession], listID: String?, taskID: String?) -> some View {
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
        return VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(sessions.enumerated()), id: \.element.id) { index, session in
                if index > 0 {
                    Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
                }
                let threadID = session.resolvedThreadID
                let row = sessionDetailRow(session, inferred: app.island.sessionProjects[session.id]?.suggested ?? false)
                VStack(alignment: .leading, spacing: 8) {
                    Button {
                        if let envNav { envNav.pushDetail(.session(session)) }
                    } label: {
                        HStack(alignment: .center, spacing: 10) {
                            IslandTypeBadge(symbol: row.symbol, tone: row.tone, size: 28)
                            VStack(alignment: .leading, spacing: 3) {
                                WrapLayout(spacing: 6) {
                                    Text(session.name)
                                        .font(sizes.text.rowTitle)
                                        .foregroundStyle(.ink)
                                    if let host = session.host, !host.isEmpty {
                                        PillView(Pill(.neutral, host))
                                    }
                                }
                                if let sub = row.subtitle, !sub.isEmpty {
                                    Text(sub)
                                        .font(sizes.text.footnote)
                                        .foregroundStyle(.inkSecond)
                                        .lineLimit(2)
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

                    if app.island.canSendT3, let threadID {
                        if t3FollowupTarget == session.id {
                            VStack(alignment: .leading, spacing: 6) {
                                TextField("Message \(session.name)…", text: $t3FollowupDraft, axis: .vertical)
                                    .textFieldStyle(.plain)
                                    .font(sizes.text.footnote)
                                    .padding(8)
                                    .background(TodayLook.card.color, in: RoundedRectangle(cornerRadius: TodayLook.Radius.control, style: .continuous))
                                WrapLayout(spacing: 8) {
                                    Button("Send follow-up") {
                                        let text = t3FollowupDraft.trimmingCharacters(in: .whitespacesAndNewlines)
                                        guard !text.isEmpty else { return }
                                        pane.send(.sendT3Message(threadID: threadID, prompt: text, taskID: taskID, listID: listID))
                                        t3FollowupDraft = ""
                                        t3FollowupTarget = nil
                                    }
                                    .buttonStyle(.today(.primary))
                                    .disabled(t3FollowupDraft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                                    Button("Cancel") {
                                        t3FollowupTarget = nil
                                        t3FollowupDraft = ""
                                    }
                                    .buttonStyle(.today(.secondary))
                                }
                            }
                        } else {
                            Button("Follow up in T3") {
                                t3FollowupDraft = ""
                                t3FollowupTarget = session.id
                            }
                            .buttonStyle(.today(.secondary))
                        }
                    }
                }
                .padding(12)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .background(TodayLook.fillQuiet.color.opacity(scheme == .dark ? 0.55 : 0.7), in: shape)
        .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
    }

    private func sessionDetailRow(_ session: AgentSession, inferred: Bool = false) -> DetailRecordRow {
        let statusWord: String =
            switch session.state {
            case .waiting: "Waiting for you"
            case .running: "Running"
            case .failed: "Failed"
            case .finished: "Finished"
            }
        let subtitle = [statusWord, session.tool, session.question ?? session.lastLine]
            .compactMap { $0 }
            .filter { !$0.isEmpty }
            .joined(separator: ", ")
        let tone: IslandTypeBadge.Tone =
            switch session.state {
            case .failed: .urgent
            case .waiting: .caution
            case .running, .finished: .neutral
            }
        return DetailRecordRow(
            id: "session-link:" + session.id,
            symbol: session.state == .failed ? "exclamationmark.triangle.fill" : "terminal.fill",
            tone: tone,
            title: session.name,
            typeLabel: "Coding session",
            subtitle: subtitle,
            isInferred: inferred,
            detail: .session(session))
    }

    // MARK: - Run Detail (1. Info, 2. Related records, 3. Actions)

    private func liveRun(_ raw: AgentRunPresentation) -> AgentRunPresentation {
        app.island.moss.runs.first { $0.id == raw.id }
            ?? app.runs.first { $0.id == raw.id }
            ?? raw
    }

    @ViewBuilder private func runDetail(_ run: AgentRunPresentation) -> some View {
        let related = runRelatedRows(run)
        VStack(alignment: .leading, spacing: 16) {
            // 1. Top-level run info, steps, and Markdown output
            VStack(alignment: .leading, spacing: 12) {
                WrapLayout(spacing: sizes.betweenChips) {
                    PillView(runPill(run))
                    PillView(Pill(.neutral, run.agentName), symbol: "sparkles")
                    PillView(Pill(.neutral, run.at.formatted(date: .abbreviated, time: .shortened)), symbol: "clock")
                }

                if !run.steps.isEmpty {
                    runStepsCard(run.steps)
                }

                if let closure = run.closure {
                    closureCallout(closure)
                }

                if !run.text.isEmpty {
                    agentCallout(title: "✨ \(run.agentName) output") {
                        RecordMarkdownText(run.text)
                            .font(sizes.text.body)
                            .foregroundStyle(run.state == .failed ? AnyShapeStyle(.urgentWords) : AnyShapeStyle(.ink))
                    }
                } else if run.isRunning {
                    agentCallout(title: "✨ \(run.agentName) is working") {
                        HStack(spacing: 8) {
                            ProgressView().controlSize(.small)
                            Text(run.statusLabel)
                                .font(sizes.text.footnote)
                                .foregroundStyle(.inkSecond)
                        }
                    }
                }
            }

            // 2. Related records
            if !related.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Related records")
                    detailRecordList(related)
                }
            }

            // 3. Actions
            if run.stop != nil || run.close != nil {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Actions")
                    WrapLayout(spacing: 10) {
                        if let stop = run.stop {
                            Button(stop.title) {
                                pane.perform(stop)
                            }
                            .buttonStyle(.today(.secondary))
                            .disabled(!stop.enabled)
                        }
                        if let closeButton = run.close {
                            Button(closeButton.title) {
                                pane.perform(closeButton)
                                close()
                            }
                            .buttonStyle(.today(.secondary))
                            .disabled(!closeButton.enabled)
                        }
                    }
                }
            }
        }
    }

    private func runPill(_ run: AgentRunPresentation) -> Pill {
        if run.stoppedByOwner == true { return Pill(.neutral, run.statusLabel) }
        return switch run.state {
        case .waiting, .writing: Pill(.caution, run.statusLabel)
        case .failed: Pill(.urgent, run.statusLabel)
        case .done: Pill(.neutral, run.statusLabel)
        }
    }

    private func runStepsCard(_ steps: [AgentRunStep]) -> some View {
        let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
        return VStack(alignment: .leading, spacing: 10) {
            Text(steps.count == 1 ? "1 tool step" : "\(steps.count) tool steps")
                .font(sizes.font(.caption, weight: .semibold))
                .foregroundStyle(.inkSecond)

            ForEach(steps) { step in
                HStack(alignment: .top, spacing: 8) {
                    Group {
                        switch step.ok {
                        case true?:
                            Image(systemName: "checkmark.circle.fill")
                                .foregroundStyle(.inkSecond)
                        case false?:
                            Image(systemName: "xmark.circle.fill")
                                .foregroundStyle(.urgentWords)
                        case nil:
                            ProgressView().controlSize(.mini)
                        }
                    }
                    .frame(width: 16, height: 18)

                    VStack(alignment: .leading, spacing: 2) {
                        HStack(alignment: .firstTextBaseline, spacing: 6) {
                            Text(step.tool)
                                .font(sizes.font(.caption, weight: .semibold))
                                .foregroundStyle(.ink)
                            if let duration = step.duration {
                                Text(String(format: "%.1fs", duration))
                                    .font(sizes.font(.caption2).monospacedDigit())
                                    .foregroundStyle(.inkSecond)
                            }
                        }
                        if let args = step.argsSummary, !args.isEmpty {
                            Text(args)
                                .font(sizes.font(.caption2))
                                .foregroundStyle(.inkSecond)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                        if step.ok == false, let output = step.outputPreview, !output.isEmpty {
                            Text(output)
                                .font(sizes.font(.caption2))
                                .foregroundStyle(.urgentWords)
                                .fixedSize(horizontal: false, vertical: true)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
        }
        .padding(12)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(TodayLook.fillQuiet.color.opacity(0.65), in: shape)
        .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
    }

    private func runRelatedRows(_ run: AgentRunPresentation) -> [DetailRecordRow] {
        var rows: [DetailRecordRow] = []
        var seenURLs = Set<String>()
        if let origin = run.origin {
            if let route = origin.opens {
                let title = origin.title.isEmpty ? run.title : origin.title
                rows.append(
                    DetailRecordRow(
                        id: "run-origin:" + run.id,
                        symbol: origin.kind.symbol,
                        tone: .neutral,
                        title: title,
                        typeLabel: origin.kind.label,
                        subtitle: origin.source,
                        route: route))
            }
            if !origin.projectID.isEmpty, origin.projectID != TodayKinds.unfiled {
                let shortName = IslandProjectOption.short(origin.projectName)
                let projectName = shortName.isEmpty ? origin.projectID : shortName
                rows.append(
                    DetailRecordRow(
                        id: "run-project:" + origin.projectID,
                        symbol: "folder",
                        tone: .accent,
                        title: projectName,
                        typeLabel: "Project",
                        route: .project(origin.projectID)))
            }
            for link in origin.links {
                guard seenURLs.insert(link.url).inserted else { continue }
                let kind = RecordKind.classify(links: [link], text: link.title)
                rows.append(
                    DetailRecordRow(
                        id: "run-link:\(link.id)",
                        symbol: kind.symbol,
                        tone: .neutral,
                        title: link.title,
                        typeLabel: kind.label,
                        subtitle: link.label == link.title ? nil : link.label,
                        url: link.url))
            }
        }
        return rows
    }

    private func sessionRelatedRows(_ session: AgentSession, linkedProject: ProjectChip?, heldTasks: [TaskLine]) -> [DetailRecordRow] {
        var rows: [DetailRecordRow] = []
        if let chip = linkedProject {
            let option = app.island.taskProjects.first { $0.id == chip.id }
            rows.append(
                DetailRecordRow(
                    id: "session-project:" + chip.id,
                    symbol: "folder",
                    tone: chip.suggested ? .moss : .accent,
                    title: chip.name,
                    typeLabel: "Project",
                    subtitle: option?.counted.isEmpty == false ? option?.counted : nil,
                    isInferred: chip.suggested,
                    route: chip.route))
        }
        for task in heldTasks {
            if let row = taskRowToDetailRow(task) {
                rows.append(row)
            }
        }
        for link in session.links {
            let dummy = SourceLink(id: link, title: link, label: link, url: link)
            let kind = RecordKind.classify(links: [dummy], text: link)
            rows.append(
                DetailRecordRow(
                    id: "session-link:" + link,
                    symbol: kind.symbol,
                    tone: .neutral,
                    title: link,
                    typeLabel: kind.label,
                    url: link))
        }
        return rows
    }

    private func approvalRelatedRows(_ approval: ApprovalPresentation) -> [DetailRecordRow] {
        guard case let .patch(_, _, targetPath, targetTitle, _, _, _, _, _) = approval,
            let ref = RecordReference(path: targetPath)
        else { return [] }

        switch ref.kind {
        case TodayKinds.task:
            return [
                DetailRecordRow(
                    id: "approval-target:" + targetPath,
                    symbol: RecordKind.task.symbol,
                    tone: .neutral,
                    title: targetTitle,
                    typeLabel: "Task",
                    subtitle: targetPath,
                    route: .task(ref.recordID))
            ]
        case TodayKinds.list:
            return [
                DetailRecordRow(
                    id: "approval-target:" + targetPath,
                    symbol: "folder",
                    tone: .accent,
                    title: targetTitle,
                    typeLabel: "Project",
                    subtitle: targetPath,
                    route: .project(ref.recordID))
            ]
        default:
            return []
        }
    }

    // MARK: - Update Detail (1. Info, 2. Related records, 3. Actions)

    private func liveUpdate(_ raw: IslandUpdateEntry) -> IslandUpdateEntry {
        app.island.updates.entries.first { $0.id == raw.id } ?? raw
    }

    private func updateBadgeTone(_ entry: IslandUpdateEntry) -> IslandTypeBadge.Tone {
        if entry.item.pill != nil { return .urgent }
        if entry.isUnread { return .accent }
        return .neutral
    }

    @ViewBuilder private func updateDetail(_ entry: IslandUpdateEntry) -> some View {
        let item = entry.item
        let related = updateRelatedRows(entry)
        let nonChat = nonChatActions(item.actions)

        VStack(alignment: .leading, spacing: 16) {
            // 1. Top-level record info
            VStack(alignment: .leading, spacing: 12) {
                if entry.projectID != TodayKinds.unfiled {
                    let key = IslandProjectOption.key(entry.projectID)
                    let projectOption = app.island.updateProjects.first { $0.id == key }
                    let projectLabel = entry.projectName.map(IslandProjectOption.short) ?? projectOption?.name ?? key
                    let tile = entry.projectTile ?? projectOption?.tile
                    let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
                    Button {
                        pane.open(.project(key))
                    } label: {
                        HStack(spacing: 8) {
                            if let tile {
                                TileView(tile: tile, size: .chip)
                            } else {
                                Image(systemName: "folder")
                                    .font(sizes.font(.caption, weight: .semibold))
                                    .foregroundStyle(.inkSecond)
                            }
                            Text(projectLabel)
                                .font(sizes.text.footnote.weight(.semibold))
                                .foregroundStyle(.ink)
                                .lineLimit(1)
                            Spacer(minLength: 4)
                            Image(systemName: "chevron.right")
                                .font(sizes.font(.caption2, weight: .semibold))
                                .foregroundStyle(.inkQuiet)
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 9)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(TodayLook.fillQuiet.color.opacity(0.65), in: shape)
                        .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
                        .contentShape(shape)
                    }
                    .buttonStyle(.plain)
                }

                if let pill = item.pill {
                    PillView(pill)
                }
                if let marked = item.marked {
                    MarkedBlockView(block: marked)
                }
                if let detail = entry.origin?.detail, !detail.isEmpty, detail != item.source {
                    RecordMarkdownText(detail).font(sizes.text.body).foregroundStyle(.ink)
                }
                if let closure = entry.runs.first?.closure {
                    closureCallout(closure)
                }
                if !entry.runs.isEmpty {
                    let shape = RoundedRectangle(cornerRadius: TodayLook.Radius.card, style: .continuous)
                    InlineAgentRunsView(runs: entry.runs)
                        .padding(12)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(TodayLook.fillQuiet.color.opacity(0.65), in: shape)
                        .overlay(shape.strokeBorder(TodayLook.line(scheme), lineWidth: 0.5))
                }
                if let path = item.recordPath, !path.isEmpty {
                    Text(path)
                        .font(sizes.font(.caption).monospaced())
                        .foregroundStyle(.inkSecond)
                        .textSelection(.enabled)
                }
            }

            // 2. Related records
            if !related.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Related records")
                    detailRecordList(related)
                }
            }

            // 3. Actions
            if !nonChat.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    sectionHeading("Actions")
                    WrapLayout(spacing: 8) {
                        ForEach(nonChat) { action in
                            if case let .command(command) = action.kind {
                                Button {
                                    pane.send(command)
                                } label: {
                                    Label(action.title, systemImage: action.symbol)
                                }
                                .buttonStyle(.today(.secondary))
                            }
                        }
                    }
                }
            }
        }
    }

    private func updateRelatedRows(_ entry: IslandUpdateEntry) -> [DetailRecordRow] {
        var rows: [DetailRecordRow] = []
        var seenURLs = Set<String>()
        if let origin = entry.origin, let route = origin.opens {
            let title = origin.title.isEmpty ? entry.item.text : origin.title
            rows.append(
                DetailRecordRow(
                    id: "origin-route:" + entry.id,
                    symbol: origin.kind.symbol,
                    tone: .neutral,
                    title: title,
                    typeLabel: origin.kind.label,
                    subtitle: origin.source,
                    route: route))
        }
        for link in entry.item.links {
            guard seenURLs.insert(link.url).inserted else { continue }
            let kind = RecordKind.classify(links: [link], text: link.title)
            rows.append(
                DetailRecordRow(
                    id: "update-link:\(link.id)",
                    symbol: kind.symbol,
                    tone: .neutral,
                    title: link.title,
                    typeLabel: kind.label,
                    subtitle: link.label == link.title ? nil : link.label,
                    url: link.url))
        }
        return rows
    }

    private var inspectedTaskState: String {
        guard case let .route(.task(id)) = detail else { return "none" }
        switch app.page(.task(id)) {
        case let .task(task):
            if task.suggestion?.told != nil { return "told:\(id)" }
            if task.suggestion != nil { return "suggested:\(id)" }
            if app.island.openTaskIDs.contains(id) { return "open:\(id)" }
            return "closed:\(id)"
        default:
            return "missing:\(id)"
        }
    }

    private var inspectedRecord: (path: String, secondaryPath: String?)? {
        switch detail {
        case let .route(route):
            switch route {
            case let .task(id):
                if let fallback = fallbackAttachment(for: .task(id)) {
                    return (fallback.path, fallback.target)
                }
                return ("\(TodayKinds.task)/\(id)", nil)
            case let .meeting(id):
                if case let .meeting(meeting) = app.page(.meeting(id)),
                    let path = meeting.recordPath, !path.isEmpty
                {
                    return (path, nil)
                }
                if let fallback = fallbackAttachment(for: .meeting(id)) {
                    return (fallback.path, fallback.target)
                }
                return nil
            case let .project(id):
                guard id != TodayKinds.unfiled, id != OpenTasksPage.noProject, id != "none" else { return nil }
                if let fallback = fallbackAttachment(for: .project(id)) {
                    return (fallback.path, fallback.target)
                }
                return ("\(TodayKinds.list)/\(id)", nil)
            case let .person(id):
                return (id.contains("/") ? id : "\(TodayKinds.contact)/\(id)", nil)
            default:
                return nil
            }
        case let .attachment(raw):
            let attachment = liveAttachment(raw)
            return (attachment.path, attachment.target)
        case let .approval(approval):
            switch approval {
            case let .toolCall(id, _, _, _, _, _, _, _, _, _):
                return ("\(TodayKinds.approval)/\(id)", nil)
            case let .patch(id, _, targetPath, _, _, _, _, _, _):
                return ("\(TodayKinds.patchRequest)/\(id)", targetPath.isEmpty ? nil : targetPath)
            }
        case let .session(session):
            return ("\(TodayKinds.session)/\(session.id)", nil)
        case let .update(raw):
            let entry = liveUpdate(raw)
            let primary = entry.item.recordPath ?? entry.origin?.path
            guard let primary, !primary.isEmpty else { return nil }
            let secondary = entry.origin?.path.flatMap { $0 != primary && !$0.isEmpty ? $0 : nil }
            return (primary, secondary)
        case let .run(raw):
            let run = liveRun(raw)
            let threadPath = run.thread.flatMap { value -> String? in
                let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
                guard !trimmed.isEmpty else { return nil }
                return trimmed.contains("/") ? trimmed : "\(TodayKinds.thread)/\(trimmed)"
            }
            let originPath = run.origin?.path.flatMap { $0.isEmpty ? nil : $0 }
            if let threadPath { return (threadPath, originPath) }
            if let originPath { return (originPath, nil) }
            return nil
        case .mossSettings, .playbooks:
            return nil
        }
    }

    @ViewBuilder private var recordDebugHeaderActions: some View {
        if let rec = inspectedRecord {
            let consoleURL = SourcePages.console(app.server, path: rec.path)
            let recordID = RecordReference(path: rec.path)?.recordID
            let isTask: Bool = if case .route(.task) = detail { true } else { false }
            let copyItems: [IslandSheetMenuItem] = {
                var items: [IslandSheetMenuItem] = []
                if isTask, let consoleURL {
                    items.append(.action(title: "Open in Console") { pane.openURL(consoleURL) })
                }
                if let consoleURL {
                    items.append(.action(title: "Copy Console URL") { performRecordCopy(consoleURL) })
                }
                items.append(.action(title: "Copy Record Path") { performRecordCopy(rec.path) })
                if let recordID, !recordID.isEmpty {
                    items.append(.action(title: "Copy Record ID") { performRecordCopy(recordID) })
                }
                if let secondary = rec.secondaryPath, !secondary.isEmpty, secondary != rec.path {
                    items.append(.divider)
                    if let secondaryURL = SourcePages.console(app.server, path: secondary) {
                        items.append(.action(title: "Open Target in Console") { pane.openURL(secondaryURL) })
                    }
                    items.append(.action(title: "Copy Target Path") { performRecordCopy(secondary) })
                    if let secondaryID = RecordReference(path: secondary)?.recordID, !secondaryID.isEmpty {
                        items.append(.action(title: "Copy Target ID") { performRecordCopy(secondaryID) })
                    }
                }
                return items
            }()
            if !isTask, let consoleURL {
                IslandSheetIconButton(
                    symbol: "arrow.up.right.square",
                    label: "Open in Console",
                    tooltip: "Open record in Console"
                ) {
                    pane.openURL(consoleURL)
                }
            }
            IslandSheetIconMenu(
                symbol: copiedFeedback ? "checkmark" : (isTask ? "ellipsis" : "doc.on.doc"),
                label: isTask ? "Record options" : "Copy record info",
                tooltip: isTask ? "Open or copy record info" : "Copy record URL, path, or ID",
                items: copyItems
            )
        }
    }

    private func performRecordCopy(_ value: String) {
        copyText(value)
        copiedResetTask?.cancel()
        copiedFeedback = true
        copiedResetTask = Task { @MainActor in
            try? await Task.sleep(for: .seconds(1.5))
            guard !Task.isCancelled else { return }
            copiedFeedback = false
        }
    }
}

/// Priority project row inside `IslandDetailPanel`'s Project priorities view, aligned with
/// Island list cards (`StripeView` leading gutter, inline 1-tap `IslandFilterPill` flag choices,
/// and unified square trailing remove action).
private struct IslandPriorityRow: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.pane) private var pane
    var entry: PriorityEntry

    private var subtitle: String? {
        let joined = [entry.path, entry.line].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
        return joined.isEmpty ? nil : joined
    }

    private var suggestionReason: String? {
        entry.flag.options.rows.first(where: { $0.suggested && !($0.reason ?? "").isEmpty })?.reason
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .center, spacing: 8) {
                Button {
                    if let route = entry.opens { pane.open(route) }
                } label: {
                    HStack(alignment: .center, spacing: 8) {
                        TileView(tile: entry.tile, size: .chip)
                        VStack(alignment: .leading, spacing: 2) {
                            Text(entry.name)
                                .font(sizes.text.footnote.weight(.semibold))
                                .foregroundStyle(.ink)
                                .lineLimit(1)
                            if let subtitle {
                                Text(subtitle)
                                    .font(sizes.font(.caption))
                                    .foregroundStyle(.inkSecond)
                                    .lineLimit(2)
                                    .multilineTextAlignment(.leading)
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(entry.opens == nil)

                Spacer(minLength: 4)
                if let remove = entry.remove {
                    IslandRowActionButton(
                        symbol: Symbol.dismiss.systemName,
                        label: "Remove from priorities",
                        tooltip: "Remove priority",
                        role: .secondary
                    ) {
                        pane.perform(remove)
                    }
                }
            }

            if let reason = suggestionReason {
                Text(reason.hasPrefix("✨") ? reason : "✨ \(reason)")
                    .font(sizes.font(.caption))
                    .foregroundStyle(.mossWords)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.leading, 28)
            }

            WrapLayout(spacing: 6) {
                ForEach(Flag.allCases, id: \.self) { flag in
                    let option = entry.flag.options.rows.first { $0.id == flag.rawValue }
                    let active = option?.selected ?? false
                    let suggested = (option?.suggested ?? false) && !active
                    IslandFilterPill(title: suggested ? "✨ \(flag.word)" : flag.word, active: active) {
                        IslandFlagSwatch(flag: flag, active: active)
                    } action: {
                        withAnimation(.snappy) {
                            pane.send(option?.command ?? .setPriority(project: entry.id, flag))
                        }
                    }
                }
            }
            .padding(.leading, 28)
        }
        .padding(.leading, 16)
        .padding(.trailing, 10)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .overlay(alignment: .leading) {
            StripeView(stripe: entry.flag.stripe)
                .padding(.leading, 5)
                .padding(.vertical, 10)
        }
        .rowMenu([entry.remove].compactMap { $0 })
    }
}

/// One independent disclosure per task and section. A live reply keeps
/// its view identity and its Stop button while the state changes.
private struct TaskDetailSection<Content: View>: View {
    @Environment(\.sizes) private var sizes
    @Environment(\.colorScheme) private var scheme
    @Environment(PaneViewState.self) private var state

    let id: String
    let title: String
    var count: Int? = nil
    var alwaysVisible = false
    @ViewBuilder var content: () -> Content

    var body: some View {
        let isOpen = alwaysVisible || state.isOpen(id)
        VStack(alignment: .leading, spacing: 0) {
            if !alwaysVisible {
                Rectangle().fill(TodayLook.line(scheme)).frame(height: 0.5)
                Button {
                    state.toggle(id)
                } label: {
                    HStack(spacing: 8) {
                        Image(systemName: "chevron.right")
                            .font(sizes.font(.caption2, weight: .semibold))
                            .rotationEffect(.degrees(isOpen ? 90 : 0))
                            .frame(width: 10)
                            .accessibilityHidden(true)
                        Text(title).font(sizes.text.footnote.weight(.semibold))
                        if let count {
                            Text("(\(count))").font(sizes.text.footnote.monospacedDigit()).foregroundStyle(.inkSecond)
                        }
                        Spacer(minLength: 0)
                    }
                    .foregroundStyle(isOpen ? AnyShapeStyle(.ink) : AnyShapeStyle(.inkSecond))
                    #if os(macOS)
                    .frame(minHeight: 32)
                    #else
                    .frame(minHeight: 44)
                    #endif
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityValue(isOpen ? "Expanded" : "Collapsed")
                .accessibilityIdentifier(id)
            }
            if isOpen {
                VStack(alignment: .leading, spacing: 10) { content() }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.bottom, 12)
            }
        }
    }
}

private struct TaskReviewControls: View {
    @Environment(\.pane) private var pane
    @Environment(\.sizes) private var sizes
    let review: TaskReview
    let state: ReviewState?
    @State private var note = ""
    @State private var approving = false
    @State private var confirming = false

    var body: some View {
        switch state {
        case .submitted:
            Label("Review posted on \(review.display)", systemImage: "checkmark.circle")
        case .posting:
            ProgressView("Checking \(review.display) and posting…")
        default:
            if case let .failed(message) = state {
                Text(message).font(sizes.text.footnote).foregroundStyle(.cautionWords)
            }
            TaskDetailSection(id: "task-review:" + review.id, title: "Review \(review.display)") {
                VStack(alignment: .leading, spacing: 8) {
                    Text("Last synced commit \(review.head.prefix(12)). GitHub applies the review to the current PR.")
                        .font(sizes.text.footnote).foregroundStyle(.inkSecond)
                    TextField("Review comment", text: $note, axis: .vertical)
                        .lineLimit(2 ... 8)
                        .textFieldStyle(.roundedBorder)
                    WrapLayout(spacing: 8) {
                        Button("Comment…") {
                            approving = false
                            confirming = true
                        }
                        .disabled(note.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                        Button("Approve PR…") {
                            approving = true
                            confirming = true
                        }
                    }
                    .buttonStyle(.today(.secondary))
                }.padding(.top, 6)
            }
            .confirmationDialog(approving ? "Approve \(review.display)?" : "Post on \(review.display)?", isPresented: $confirming, titleVisibility: .visible) {
                Button(approving ? "Approve pull request" : "Post comment") {
                    pane.send(.submitTaskReview(review, approve: approving, body: note))
                }
                Button("Cancel", role: .cancel) {}
            } message: {
                Text(note.isEmpty ? "This posts your approval to GitHub." : note)
            }
        }
    }
}

private struct TaskDeploymentControls: View {
    @Environment(\.pane) private var pane
    let decision: DeploymentDecision
    @State private var confirming = false

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Label("Deploy \(decision.service) to \(decision.environment)", systemImage: "shippingbox")
            Text(decision.revision).font(.caption.monospaced()).textSelection(.enabled)
            Text(decision.function).font(.caption).foregroundStyle(.inkSecond)
            WrapLayout(spacing: 8) {
                Button("Approve deployment…") { confirming = true }
                Button("Deny") { pane.send(.decideDeployment(decision, approve: false)) }
            }.buttonStyle(.today(.secondary))
        }
        .confirmationDialog("Deploy \(decision.service) to \(decision.environment)?", isPresented: $confirming, titleVisibility: .visible) {
            Button("Approve deployment") { pane.send(.decideDeployment(decision, approve: true)) }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Revision \(decision.revision) via \(decision.function)")
        }
    }
}

private struct TaskSourceLink: View {
    @Environment(\.pane) private var pane
    @Environment(\.sizes) private var sizes
    @Environment(\.islandPresentation) private var app
    @Environment(IslandNav.self) private var nav: IslandNav?
    let source: ContextAttachment.Link

    var body: some View {
        Button {
            islandDetailOrFallback(forPath: source.record, url: source.url, app: app, nav: nav, pane: pane, sourceTab: .tasks, push: true)
        } label: {
            HStack(spacing: 4) {
                Text(source.label.isEmpty ? "Source" : source.label).lineLimit(1)
                Image(systemName: source.record == nil ? "arrow.up.right" : "chevron.right")
            }
            .font(sizes.text.footnote.weight(.medium))
            .frame(minHeight: sizes(28))
            .contentShape(Rectangle())
            .foregroundStyle(.link)
        }
        .buttonStyle(.plain)
    }
}

/// The task row and inspector both open the same reviewed, task-linked T3 composer.
struct TaskThreadControls: View {
    @Environment(\.pane) private var pane
    @Environment(\.sizes) private var sizes
    let context: TaskInlineContext
    var openMoss: (() -> Void)?
    var source: ContextAttachment.Link? = nil
    @State private var selected: WorkOffer?
    @State private var drafts: [String: String] = [:]
    @State private var confirming = false

    var body: some View {
        let sessions = context.threadOffers
        VStack(alignment: .leading, spacing: 8) {
            if let delivery = context.delivery {
                Label(delivery.label + (delivery.queued ? " request queued" : " sending…"), systemImage: "clock")
                    .font(sizes.text.footnote)
            }
            WrapLayout(spacing: 8) {
                if let openMoss {
                    Button(action: openMoss) {
                        Label(TaskInlineContext.mossThreadTitle, systemImage: "bubble.left")
                            .font(sizes.font(.footnote, weight: .semibold))
                    }
                    .help("Open the Moss conversation for this task")
                    .fixedSize()
                }
                if !sessions.isEmpty {
                    Menu {
                        ForEach(sessions) { offer in
                            Button(offer.label + (offer.suggestedRepository == true ? " (suggested)" : "")) {
                                selected = offer
                            }
                        }
                    } label: {
                        Label(context.t3ThreadTitle, systemImage: "terminal")
                            .font(sizes.font(.footnote, weight: .semibold))
                    }
                    .help("Choose a repository and review a new T3 thread before starting it")
                    .disabled(context.delivery?.queued == false)
                    .fixedSize()
                }
                if let source { TaskSourceLink(source: source) }
            }
            .buttonStyle(.today(.small))
            if let selected, sessions.contains(selected) {
                let text = Binding(get: { drafts[selected.id] ?? selected.prompt }, set: { drafts[selected.id] = $0 })
                Text(selected.threadTitle ?? selected.label).font(sizes.text.bodyStrong)
                Text(selected.label + " · " + (selected.routingLabel ?? "Project default model · Configured machine"))
                    .font(sizes.text.footnote).foregroundStyle(.inkSecond)
                TextField("Describe the work", text: text, axis: .vertical)
                    .lineLimit(3 ... 9).textFieldStyle(.roundedBorder)
                Text("The thread will be linked to this task. Its status stays the same.")
                    .font(sizes.text.footnote).foregroundStyle(.inkSecond)
                WrapLayout(spacing: 8) {
                    Button("Start thread…") { confirming = true }
                        .buttonStyle(.today(.primary))
                        .disabled(text.wrappedValue.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || text.wrappedValue.utf8.count > 16000)
                    Button("Cancel") { self.selected = nil }.buttonStyle(.today(.secondary))
                }.confirmationDialog("Start in \(selected.label)?", isPresented: $confirming, titleVisibility: .visible) {
                    Button("Start thread") {
                        pane.send(.startWork(selected, prompt: text.wrappedValue, after: context.delivery?.dispatch))
                        self.selected = nil
                    }
                    Button("Cancel", role: .cancel) {}
                } message: {
                    Text(text.wrappedValue)
                }
            }
        }
    }
}

private struct TaskWorkControls: View {
    @Environment(\.pane) private var pane
    @Environment(\.sizes) private var sizes
    let context: TaskInlineContext

    var body: some View {
        let specialized = context.actions.contains { $0.id == "work-evidence" || $0.id == "work-reply" }
        VStack(alignment: .leading, spacing: 8) {
            WrapLayout(spacing: 8) {
                ForEach(context.offers) { offer in
                    if case let .conversation(door) = offer.destination {
                        if door.agent == TodayKinds.sandbox || door.agent == TodayKinds.workspace {
                            let symbol = door.agent == TodayKinds.workspace ? LinkedAgentThread.Provider.workspace.symbol : "shippingbox"
                            if door.thread != nil, let chat = pane.chat {
                                Button(offer.label, systemImage: symbol) { chat(door, nil) }
                            } else if door.thread == nil, let draft = pane.draftChat {
                                Button(offer.label, systemImage: symbol) { draft(door, offer.prompt) }
                                    .help(offer.routingLabel ?? offer.label)
                            }
                        } else if !specialized, let draft = pane.draftChat {
                            Button(offer.label) { draft(door, offer.prompt) }
                        }
                    }
                }
            }
            .buttonStyle(.today(.secondary))
            ForEach(context.conversations.filter { $0.provider == .sandbox || $0.provider == .workspace }) { sandbox in
                Text("\(sandbox.provider.label) · \(sandbox.title)").font(sizes.text.bodyStrong)
                if let preview = sandbox.preview {
                    Text(verbatim: preview).font(sizes.text.footnote).foregroundStyle(.inkSecond).lineLimit(3)
                }
            }
        }
    }
}
