import Foundation
import SubstrateCore

// The island's tabs, made from the day (proposal 112): what needs the owner,
// the Updates feed and its projects, the Moss page and the palette's items.

extension DayEngine {
    // MARK: Which of the day the Now tab keeps

    /// What the Now tab's timeline keeps of the day: no task, done or not
    /// (they are the Tasks tab's), so not what yesterday left, the plan, what
    /// is urgent, or "Earlier today", which counts the tasks done.
    static func islandKeeps(_ item: PaneItem) -> Bool {
        switch item {
        case .earlier, .unfinished: false
        case let .row(row):
            switch row.body {
            case .task, .heard, .urgent, .yesterday, .plan: false
            default: true
            }
        default: true
        }
    }

    // MARK: Approvals

    /// "Moss", from an agent's path: its last part, capitalised.
    static func agentName(_ path: String?) -> String {
        guard let last = path?.split(separator: "/").last.map(String.init), !last.isEmpty else { return "An agent" }
        return last.prefix(1).uppercased() + last.dropFirst()
    }

    /// A tool call that waits for the owner: what it would run, with what, and
    /// the two buttons that answer it.
    func approvalPresentation(_ approval: ApprovalItem) -> ApprovalPresentation {
        let link = SandboxReview.url(server: day.server, thread: approval.thread)
        let review = ButtonPresentation("Review in Substrate", role: .primary, enabled: link != nil, url: link?.absoluteString)
        return .toolCall(
            id: approval.id, version: approval.version, tool: approval.tool, callable: approval.function?.split(separator: "/").last.map(String.init),
            agentName: Self.agentName(approval.agent), argumentsSummary: Assistant.summary(ofArguments: approval.arguments), writes: approval.writes,
            createdAt: approval.createdAt,
            approve: approval.needsPersonalReview
                ? review : ButtonPresentation("Allow", role: .primary, command: .decideApproval(id: approval.id, approve: true)),
            deny: approval.needsPersonalReview ? review : ButtonPresentation("Deny", role: .quiet, command: .decideApproval(id: approval.id, approve: false)))
    }

    /// A change the assistant suggests on a record that exists, as something
    /// that waits for a yes or no.
    func patchPresentation(_ suggestion: Suggestion) -> ApprovalPresentation {
        let reference = RecordReference(path: suggestion.target)
        var title = reference?.recordID ?? suggestion.target
        if let reference {
            if reference.kind == TodayKinds.task, let task = tasksByID[reference.recordID] {
                title = task.name
            } else if reference.kind == TodayKinds.list, let list = listsByID[reference.recordID] {
                title = pathName(list)
            }
        }
        let summary: String
        if let status = suggestion.closingStatus {
            summary = status == "done" ? "Mark done" : "Close"
        } else if let flag = suggestion.flag {
            summary = "Set the priority to \(flag.word)"
        } else if let list = suggestion.list {
            summary = "Move to " + (listsByID[list].map(pathName) ?? "another project")
        } else {
            summary = "Change"
        }
        return .patch(
            id: suggestion.id, version: suggestion.version, targetPath: suggestion.target, targetTitle: title, summary: summary,
            rationale: suggestion.reason, isClosure: suggestion.closingStatus != nil,
            accept: ButtonPresentation("Accept", role: .primary, command: .decideRequest(id: suggestion.id, version: suggestion.version, accept: true)),
            reject: ButtonPresentation("Not now", role: .quiet, command: .decideRequest(id: suggestion.id, version: suggestion.version, accept: false)))
    }

    /// The tool calls that wait, oldest first.
    var toolApprovals: [ApprovalPresentation] {
        day.approvals.filter(\.isPending).map(approvalPresentation)
    }

    // MARK: Recent source records

    /// Whether a string looks like an opaque Unix / Slack timestamp (`"1796470456.680919"`),
    /// which must never be shown to the user as an update title.
    static func isOpaqueTimestamp(_ raw: String) -> Bool {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard trimmed.count >= 9 else { return false }
        let parts = trimmed.split(separator: ".", omittingEmptySubsequences: false)
        guard parts.count <= 2, let whole = parts.first, whole.count >= 9, whole.allSatisfy({ $0.isASCII && $0.isNumber }) else {
            return false
        }
        if parts.count == 2 {
            let frac = parts[1]
            return !frac.isEmpty && frac.allSatisfy { $0.isASCII && $0.isNumber }
        }
        return true
    }

    /// What the connected sources delivered lately, as lightweight update
    /// entries on no project: a title, where it came from and when. Drops
    /// bot/webhook/subtype noise and opaque Slack `ts` fallbacks.
    var recentEntries: [IslandUpdateEntry] {
        let stoppedAt = day.notes.nightFrom ?? day.startOfYesterday
        return day.recentSources.compactMap { record -> IslandUpdateEntry? in
            func first(_ keys: [String]) -> String? {
                for key in keys {
                    if let text = record[key]?.text?.trimmingCharacters(in: .whitespacesAndNewlines), !text.isEmpty { return text }
                }
                return nil
            }
            if record.kind.hasSuffix("/slack/message") || record.kind.hasSuffix("/beeper/message") {
                if record["hidden"]?.bool == true || record["displayAsBot"]?.bool == true { return nil }
                if first(["subtype", "appId", "botId", "workflowId", "triggerId", "username"]) != nil { return nil }
                if record["bot"]?.referencePath != nil { return nil }
            }
            let fallbackTitle = record.title.flatMap { raw -> String? in
                let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
                return trimmed.isEmpty || Self.isOpaqueTimestamp(trimmed) ? nil : trimmed
            }
            let path = "\(record.kind)/\(record.id)"
            guard let words = first(["subject", "title", "name", "text", "body"]) ?? fallbackTitle else { return nil }
            let rawLine = (words.split(whereSeparator: \.isNewline).first.map(String.init) ?? words)
                .trimmingCharacters(in: .whitespacesAndNewlines)
            guard !rawLine.isEmpty, !Self.isOpaqueTimestamp(rawLine) else { return nil }
            let title = Assistant.cut(rawLine, to: 140)
            guard !title.isEmpty else { return nil }
            var kind = RecordKind.classify(path: path, source: nil)
            if kind == .summary { kind = .record }
            let at = record.updatedDate
            let item = UpdateItem(
                id: "recent:" + path, time: clock(at), day: isToday(at) ? nil : dated(at), text: title, source: day.source(of: path), read: at <= stoppedAt,
                links: day.links(for: path), recordPath: path, recordKind: kind, at: at)
            return IslandUpdateEntry(id: item.id, item: item, projectID: TodayKinds.unfiled)
        }
    }

    // A work card is scoped to one exact task, including its kind.
    func workCard(_ task: TaskItem, in attachments: [ContextAttachment]) -> ContextAttachment? {
        attachments.first {
            $0.id == "work-\(task.id)" && $0.phase == .live && $0.status != .skipped && $0.target == task.path
        }
    }

    // MARK: The island

    /// The island's tabs and its Moss page, from the pane and the runs the
    /// presenter already made.
    func island(pane: PanePresentation, runs: [AgentRunPresentation]) -> IslandPresentation {
        var out = IslandPresentation()
        let facts = nextFacts
        let tasks = openTasksPage
        let updates = updatesPage(tasks: tasks)
        let feed = IslandUpdateFeed(page: updates, runs: runs)
        out.tasksPage = tasks
        out.updatesPage = updates
        out.updates = feed
        let listed = listedTasks
        out.openTaskIDs = listed.map(\.id)
        out.proposedTaskIDs = proposed.map(\.id)
        out.canSetSessionProject = day.discovery.sessionList ?? false
        out.activeProjects = self.projects.roots.flatMap { self.projects.branch($0).map(\.id) }.compactMap { listsByID[$0] }.filter(\.active).map {
            ProjectChip(id: $0.id, name: pathName($0), tile: tile($0))
        }

        // The projects, with what the pages alone do not say: who waits, and what the lists say of themselves.
        let waitingHolds = waitingOnSomeone
        var waiting: [String: Int] = [:]
        let blocked = listed.filter { task in
            let work = workCard(task, in: attachments(forTarget: task.path))
            return work?.status == .ready && work?.badge == "Waiting"
        }
        let blockedIDs = Set(blocked.map(\.id))
        let heldTasks = waitingHolds.map(\.task).filter { !blockedIDs.contains($0.id) } + blocked
        for task in heldTasks { waiting[IslandProjectOption.key(task.list ?? OpenTasksPage.noProject), default: 0] += 1 }
        out.waitingTaskIDs = Set(heldTasks.map(\.id) + sessions.filter { $0.state == .running }.flatMap { self.tasks(of: $0).map(\.id) })
        out.hasPrioritySuggestions = day.lists.contains { list in
            guard list.active, let suggested = flagSuggestion(list.path)?.flag else { return false }
            return suggested != list.flag
        }
        func projects(_ tab: IslandProjectTab) -> [IslandProjectOption] {
            var options = IslandProjectOption.options(tasks: tasks, updates: updates, tab: tab, feed: feed)
            for index in options.indices {
                let id = options[index].id
                options[index].waitingCount = waiting[id] ?? 0
                if let list = listsByID[id] {
                    options[index].flag = list.flag
                    options[index].important = list.flag != nil
                    options[index].active = list.active
                    options[index].parentID = self.projects.parents[id]
                    let ancestors = self.projects.ancestors(of: id).reversed().compactMap { listsByID[$0]?.name }
                    options[index].depth = ancestors.count
                    options[index].path = ancestors.isEmpty ? nil : ancestors.joined(separator: " › ")
                }
            }
            return options
        }
        let statusIDs = Set(
            updates.projectStatuses.filter { status in
                status.brief != nil || !status.openPRs.isEmpty || !status.activeThreads.isEmpty
                    || !status.sessions.isEmpty || !status.briefSessions.isEmpty
                    || !status.deltas.isEmpty || !status.proposals.isEmpty
            }.map { IslandProjectOption.key($0.id) }
        )
        let updateIDs = Set(feed.entries.map { IslandProjectOption.key($0.projectID) }).union(statusIDs)
        out.taskProjects = projects(.tasks)
        out.updateProjects = projects(.updates)
        out.projectTree = buildProjectTree(from: out.taskProjects, includeEmpty: false)
        out.updateProjectTree = buildProjectTree(from: out.updateProjects, includeIDs: updateIDs, includeEmpty: false)
        out.activeProjectTree = buildProjectTree(from: out.taskProjects, includeEmpty: true)

        // Needs You: tool calls, all actionable proposed record changes, blocking sessions, urgent tasks, and top actionable tasks.
        let calls = toolApprovals
        let suggested = day.suggestions.filter(isActionableSuggestion).sorted { $0.id < $1.id }.map(patchPresentation)
        var taskSuggestions: [String: [ApprovalPresentation]] = [:]
        for approval in suggested {
            if case let .patch(_, _, targetPath, _, _, _, _, _, _) = approval,
                let reference = RecordReference(path: targetPath),
                reference.kind == TodayKinds.task
            {
                taskSuggestions[reference.recordID, default: []].append(approval)
            }
        }
        let blocking = sessionsBlocking
        let running = sessionsRunning
        let urgent = day.tasks.filter { $0.isOpen && $0.urgent }.sorted { ($0.createdAt, $0.id) < ($1.createdAt, $1.id) }
            .map { openRow($0, with: facts) }
        let urgentIDs = Set(urgent.map(\.id))
        let taskOrdered = nextOrdered(with: facts).filter {
            if case let .task(entry) = $0 { !blockedIDs.contains(entry.task.id) } else { false }
        }
        let owedTasks = owed(of: DayEngine.tasks(of: taskOrdered), at: meetingLines.above)
        let movedToMeeting = Set(owedTasks.values.joined().map(\.task.id))
        let taskOnly =
            movedToMeeting.isEmpty
            ? taskOrdered
            : taskOrdered.filter {
                if case let .task(entry) = $0 { !movedToMeeting.contains(entry.task.id) } else { false }
            }
        let islandNext = split(taskOnly, with: facts).rows.map { nextRow($0) }
        out.now.approvals = calls + suggested
        out.now.sessions = blocking
        out.now.runningSessions = running
        out.now.runningRuns = runs.filter(\.isRunning)
        out.now.urgentTasks = urgent
        out.now.topNext = Array(islandNext.prefix(5))
        out.now.timeline = (pane.above + pane.today.items).filter(Self.islandKeeps)
        out.now.calendarClashes = calendarClashes().map { clash in
            IslandCalendarClash(
                id: "clash:\(clash.first.id)+\(clash.second.id)",
                firstID: clash.first.id,
                firstTitle: clash.first.title,
                secondID: clash.second.id,
                secondTitle: clash.second.title,
                time: "\(clock(clash.start))–\(clock(clash.end))",
                start: clash.start,
                end: clash.end)
        }
        let dayBriefs = day.dayBriefAttachments(on: now, calendar: calendar)
        let dayBriefIDs = Set(dayBriefs.map(\.id))
        out.now.dayBriefs = dayBriefs
        out.now.emergentBrief = nil
        out.now.upcomingScheduledActions = upcomingScheduledActions()
        out.now.queuedAttachments = day.queuedAttachments.filter { attachment in
            guard !dayBriefIDs.contains(attachment.id) else { return false }
            return isUpcomingAutomation(attachment, now: now)
        }
        out.attachments = day.attachments
        out.playbooks = day.playbooks
        out.taskSuggestions = taskSuggestions
        out.scheduledActionsByTask = Dictionary(
            day.tasks.compactMap { task -> (String, [ScheduledActionItem])? in
                let actions = scheduledActions(for: task, onlyScheduled: true)
                return actions.isEmpty ? nil : (task.id, actions)
            },
            uniquingKeysWith: { first, _ in first })
        out.projectBriefs = day.projectBriefs
        out.canStartT3 = day.discovery.t3Start == true || day.discovery.actionFunctions?[TodayKinds.t3Start] != nil
        out.canSendT3 = day.discovery.t3Send == true
        out.meetingContexts = Dictionary(
            day.meetings.map { ($0.id, meetingInlineContext(for: $0)) },
            uniquingKeysWith: { first, _ in first }
        )
        let activeSessions = sessions.sorted { ($0.lastActive ?? .distantPast, $0.id) > ($1.lastActive ?? .distantPast, $1.id) }
        let sessionIndex = SessionTaskIndex(sessions: activeSessions, placeKeysByID: sessionPlaceKeysByID)
        out.taskContexts = Dictionary(
            day.tasks.filter { $0.isOpen || $0.isProposed }.map {
                ($0.id, taskInlineContext(for: $0, sessionIndex: sessionIndex))
            },
            uniquingKeysWith: { first, _ in first }
        )
        var rowsByID: [String: OpenTasksPage.Row] = [:]
        for group in tasks.everything {
            for row in group.rows where rowsByID[row.id] == nil {
                rowsByID[row.id] = row
            }
        }
        out.now.totalSuggestedCount = toAnswer.count
        out.now.needsYou = needsYouItems(
            approvals: out.now.approvals, sessions: blocking, urgentTasks: urgent, topNext: out.now.topNext, urgentIDs: urgentIDs,
            facts: facts, rowsByID: rowsByID)

        // Coding sessions (external T3/Claude sessions belong to projects & tasks, not Moss).
        let held = sessions.sorted { ($0.lastActive ?? .distantPast, $0.id) > ($1.lastActive ?? .distantPast, $1.id) }
        out.sessions = held
        for session in held {
            if let chip = sessionProject(session) { out.sessionProjects[session.id] = chip }
            let linkedTasks = self.tasks(of: session).map { taskLine($0) }
            if !linkedTasks.isEmpty { out.sessionTasks[session.id] = linkedTasks }
        }

        // Moss.
        out.moss.approvals = calls + suggested
        out.moss.runs = runs
        out.moss.sessions = []
        out.moss.pendingCount = out.moss.approvals.count
        out.moss.rules = day.rules.map { rule in
            RulePresentation(
                id: rule.id, text: rule.text, scope: Self.capitalised(rule.scope), match: rule.match, effect: Self.capitalised(rule.effect),
                enabled: rule.enabled,
                toggle: ButtonPresentation(rule.enabled ? "Turn off" : "Turn on", role: .quiet, command: .toggleRule(rule.id)))
        }
        out.moss.memories = day.memories.map { memory in
            let source =
                switch memory.source {
                case "owner": "You"
                case "agent": "Moss"
                case "import": "Imported"
                default: Self.capitalised(memory.source)
                }
            return MemoryPresentation(
                id: memory.id, text: memory.text, active: memory.active, source: source,
                toggle: ButtonPresentation(memory.active ? "Forget" : "Remember", role: .quiet, command: .toggleMemory(memory.id)))
        }

        // ⌘K.
        var commands: [IslandCommandItem] = []
        for group in tasks.everything {
            for row in group.rows {
                commands.append(
                    IslandCommandItem(
                        id: "task:" + row.id, kind: .task, title: row.title, subtitle: IslandProjectOption.short(group.name), route: row.opens,
                        projectID: IslandProjectOption.key(group.id)))
            }
        }
        for meeting in todaysMeetings {
            commands.append(
                IslandCommandItem(
                    id: "meeting:" + meeting.id, kind: .meeting, title: meeting.title, subtitle: "\(clock(meeting.start)) to \(clock(meeting.end))",
                    route: .meeting(meeting.id), url: meeting.join))
        }
        for list in day.lists where list.active {
            commands.append(
                IslandCommandItem(
                    id: "project:" + list.id, kind: .project, title: list.name, subtitle: list.parent.flatMap(day.list).map(pathName), route: .project(list.id),
                    projectID: list.id))
        }
        for entry in feed.entries.prefix(60) {
            commands.append(
                IslandCommandItem(
                    id: "update:" + entry.id, kind: .update, title: entry.title, subtitle: entry.subtitle, route: entry.origin?.opens,
                    url: entry.item.links.first?.url, projectID: entry.projectID))
        }
        for approval in out.moss.approvals {
            commands.append(IslandCommandItem(id: approval.id, kind: .approval, title: approval.title))
        }
        for session in held {
            commands.append(
                IslandCommandItem(
                    id: "session:" + session.id, kind: .session, title: session.name, subtitle: session.question ?? session.lastLine, url: session.url))
        }
        out.commands = commands
        return out
    }

    func isActionableSuggestion(_ suggestion: Suggestion) -> Bool {
        guard let reference = RecordReference(path: suggestion.target) else { return true }
        switch reference.kind {
        case TodayKinds.task:
            guard let task = tasksByID[reference.recordID], task.isOpen || task.isProposed else { return false }
            if let flag = suggestion.flag, task.flag != flag { return true }
            if let list = suggestion.list, task.list != list { return true }
            if suggestion.closingStatus != nil { return true }
            return false
        case TodayKinds.list:
            guard let list = listsByID[reference.recordID], list.active else { return false }
            if let flag = suggestion.flag, list.flag != flag { return true }
            return false
        default:
            return true
        }
    }

    private func taskRecordSymbol(for task: TaskItem?) -> String {
        guard let task else { return RecordKind.task.symbol }
        if let kind = taskEnrichment(task).originKind, kind != .record && kind != .summary {
            return kind.symbol
        }
        return RecordKind.task.symbol
    }

    private func needsYouItems(
        approvals: [ApprovalPresentation], sessions: [AgentSession], urgentTasks: [OpenTasksPage.Row], topNext: [NextRow],
        urgentIDs: Set<String>, facts: NextFacts, rowsByID: [String: OpenTasksPage.Row] = [:]
    ) -> [IslandNeedsYouItem] {
        var items: [IslandNeedsYouItem] = []
        var taskOrder: [String] = []
        var taskPatches: [String: [ApprovalPresentation]] = [:]
        var listOrder: [String] = []
        var listPatches: [String: [ApprovalPresentation]] = [:]
        var otherPatches: [ApprovalPresentation] = []

        for approval in approvals {
            switch approval {
            case let .toolCall(id, _, tool, callable, _, argumentsSummary, _, _, approve, deny):
                let detail = [callable ?? tool, argumentsSummary].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
                var allow = approve
                allow.title = "Allow"
                items.append(
                    IslandNeedsYouItem(
                        id: approval.id, kind: .toolApproval, originKind: .agentRun, title: approval.title, subtitle: detail,
                        recordPath: "\(TodayKinds.approval)/\(id)", target: .approval(approval), primaryAction: allow,
                        secondaryAction: deny))
            case let .patch(_, _, targetPath, _, _, _, _, _, _):
                let reference = RecordReference(path: targetPath)
                switch reference?.kind {
                case TodayKinds.task?:
                    let taskID = reference!.recordID
                    if taskPatches[taskID] == nil { taskOrder.append(taskID) }
                    taskPatches[taskID, default: []].append(approval)
                case TodayKinds.list?:
                    let listID = reference!.recordID
                    if listPatches[listID] == nil { listOrder.append(listID) }
                    listPatches[listID, default: []].append(approval)
                default:
                    otherPatches.append(approval)
                }
            }
        }
        for session in sessions {
            let kind: IslandNeedsYouKind = session.state == .waiting ? .waitingSession : .failedSession
            let projectChip = sessionProject(session)
            let detail = [projectChip == nil ? session.project : nil, session.tool, session.question ?? session.lastLine]
                .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
            items.append(
                IslandNeedsYouItem(
                    id: "session:" + session.id,
                    kind: kind,
                    originKind: .agentRun,
                    title: session.name,
                    subtitle: detail,
                    recordPath: session.path,
                    projectName: projectChip?.name ?? session.project,
                    project: projectChip,
                    target: .session(session),
                    primaryAction: ButtonPresentation(
                        "Mark session done",
                        glyph: .done,
                        iconOnly: true,
                        role: .quiet,
                        command: .settleSession(id: session.id),
                        said: "Mark \(session.name) done"
                    )
                )
            )
        }
        var seenTaskIDs = Set<String>()
        for row in urgentTasks {
            seenTaskIDs.insert(row.id)
            let task = tasksByID[row.id]
            let projectChip = task?.list.flatMap { chip($0) }
            let project = projectChip?.name ?? task?.list.flatMap { listsByID[$0] }.map(pathName).map(IslandProjectOption.short)
            let contextLine = row.context.flatMap { ctx in projectChip?.name == ctx ? nil : ctx }
            let detail = [projectChip == nil ? project : nil, contextLine, row.line].compactMap { $0 }.filter { !$0.isEmpty }
                .joined(separator: " · ")
            let patches = taskPatches[row.id] ?? []
            items.append(
                IslandNeedsYouItem(
                    id: "urgent:" + row.id, kind: .urgentTask, originKind: task.flatMap { taskEnrichment($0).originKind },
                    flag: task?.flag, isUrgent: true, title: row.title, subtitle: detail, recordPath: "\(TodayKinds.task)/\(row.id)",
                    projectName: project, project: projectChip, target: .route(row.opens), primaryAction: row.tick,
                    suggestedChanges: patches))
        }
        for taskID in taskOrder where seenTaskIDs.insert(taskID).inserted {
            let patches = taskPatches[taskID] ?? []
            let task = tasksByID[taskID]
            let open = task.map { openRow($0, with: facts) }
            let projectChip = task?.list.flatMap { chip($0) }
            let project = projectChip?.name ?? task?.list.flatMap { listsByID[$0] }.map(pathName).map(IslandProjectOption.short)
            let contextLine = open?.context.flatMap { ctx in projectChip?.name == ctx ? nil : ctx }
            let baseDetail = [projectChip == nil ? project : nil, contextLine, open?.line].compactMap { $0 }.filter { !$0.isEmpty }
                .joined(separator: " · ")
            let countLabel = patches.count == 1 ? "1 suggested change" : "\(patches.count) suggested changes"
            let subtitle = baseDetail.isEmpty ? countLabel : baseDetail
            let fallbackTitle = if case let .patch(_, _, _, targetTitle, _, _, _, _, _) = patches.first { targetTitle } else { "Task" }
            let target: IslandNeedsYouTarget =
                task != nil ? .route(.task(taskID)) : (patches.first.map { .approval($0) } ?? .route(.task(taskID)))
            items.append(
                IslandNeedsYouItem(
                    id: "task-suggestion:" + taskID,
                    kind: .proposedChange,
                    recordSymbol: taskRecordSymbol(for: task),
                    originKind: task.flatMap { taskEnrichment($0).originKind },
                    flag: task?.flag,
                    isUrgent: task?.urgent ?? false,
                    title: task?.name ?? fallbackTitle,
                    subtitle: subtitle,
                    recordPath: "\(TodayKinds.task)/\(taskID)",
                    projectName: project,
                    project: projectChip,
                    target: target,
                    suggestedChanges: patches
                )
            )
        }
        for listID in listOrder {
            let patches = listPatches[listID] ?? []
            let list = listsByID[listID]
            let projectName = list.map(pathName)
            let parentName = list?.parent.flatMap { listsByID[$0] }.map(pathName)
            let subtitle = parentName.map { "Project · \($0)" } ?? "Project"
            let fallbackTitle = if case let .patch(_, _, _, targetTitle, _, _, _, _, _) = patches.first { targetTitle } else { "Project" }
            let target: IslandNeedsYouTarget =
                list != nil ? .route(.project(listID)) : (patches.first.map { .approval($0) } ?? .route(.project(listID)))
            items.append(
                IslandNeedsYouItem(
                    id: "project-suggestion:" + listID,
                    kind: .proposedChange,
                    recordSymbol: "folder.fill",
                    flag: list?.flag,
                    title: projectName ?? fallbackTitle,
                    subtitle: subtitle,
                    recordPath: "\(TodayKinds.list)/\(listID)",
                    projectName: projectName,
                    project: list.flatMap { _ in chip(listID) },
                    target: target,
                    suggestedChanges: patches
                )
            )
        }
        for approval in otherPatches {
            if case let .patch(_, _, targetPath, targetTitle, summary, rationale, _, accept, reject) = approval {
                let detail = [summary, rationale].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
                items.append(
                    IslandNeedsYouItem(
                        id: approval.id, kind: .proposedChange, title: targetTitle, subtitle: detail, recordPath: targetPath,
                        target: .approval(approval), primaryAction: accept, secondaryAction: reject))
            }
        }
        items += suggestedNeedsYouItems(excluding: &seenTaskIDs, rowsByID: rowsByID)
        return items
    }

    private func suggestedNeedsYouItems(
        excluding seenTaskIDs: inout Set<String>,
        rowsByID: [String: OpenTasksPage.Row] = [:],
        limit: Int = 12
    ) -> [IslandNeedsYouItem] {
        let cutoff = now.addingTimeInterval(-72 * 3600)
        let proposals = toAnswer
        let cards = Dictionary(
            proposals.compactMap { task in
                workCard(task, in: attachments(forTarget: task.path)).map { (task.id, $0) }
            }, uniquingKeysWith: { first, _ in first })
        func rank(_ task: TaskItem) -> Int {
            if task.urgent { return 0 }
            if cards[task.id]?.requestedDay == day.today { return 1 }
            if task.dueDay == day.today || task.dueAt.map({ calendar.isDate($0, inSameDayAs: now) }) == true { return 1 }
            if task.flag == .high || dueWithinADay(task) { return 2 }
            return cards[task.id]?.badge == "Ready" ? 3 : 4
        }
        let candidates = proposals.filter { task in
            guard !seenTaskIDs.contains(task.id), (task.notBefore ?? .distantPast) <= now else { return false }
            if let card = cards[task.id], ["Waiting", "Resolved", "Check source"].contains(card.badge ?? "") { return false }
            let at = task.originAt ?? task.createdAt
            return rank(task) <= 2 || task.flag != nil || at >= cutoff
        }
        .sorted {
            let left = rank($0)
            let right = rank($1)
            if left != right { return left < right }
            let lAt = $0.originAt ?? $0.createdAt
            let rAt = $1.originAt ?? $1.createdAt
            return (lAt, $0.id) > (rAt, $1.id)
        }
        guard !candidates.isEmpty else { return [] }

        var groupKeys: [String] = []
        var buckets: [String: [TaskItem]] = [:]
        for task in candidates {
            let key = (task.origin?.isEmpty == false) ? task.origin! : "solo:\(task.id)"
            if buckets[key] == nil { groupKeys.append(key) }
            buckets[key, default: []].append(task)
        }
        let multiOrigins = Set(groupKeys.filter { (buckets[$0]?.count ?? 0) >= 2 && !$0.hasPrefix("solo:") })
        var recentByPath: [String: Record] = [:]
        if !multiOrigins.isEmpty {
            for record in day.recentSources {
                let path = "\(record.kind)/\(record.id)"
                if multiOrigins.contains(path) { recentByPath[path] = record }
            }
        }

        func firstCleanLine(_ raw: String?, limit: Int) -> String? {
            guard let raw else { return nil }
            for line in raw.split(whereSeparator: \.isNewline) {
                let trimmed = String(line).trimmingCharacters(in: .whitespacesAndNewlines)
                if !trimmed.isEmpty, !Self.isOpaqueTimestamp(trimmed) {
                    return Assistant.cut(trimmed, to: limit)
                }
            }
            return nil
        }

        func makeSuggestedItem(_ task: TaskItem, nested: Bool) -> IslandNeedsYouItem {
            seenTaskIDs.insert(task.id)
            let existingRow = rowsByID[task.id]
            let buttons = OpenTasksPage.Row.suggestedButtons(taskID: task.id, title: task.name)
            let adv = advice(task)
            let detectedKind = existingRow?.originKind ?? taskEnrichment(task).originKind
            let originKind = detectedKind ?? .suggestedTask
            let recordSymbol =
                (detectedKind != nil && detectedKind != .record && detectedKind != .summary)
                ? detectedKind!.symbol
                : RecordKind.task.symbol
            let sourcePage = task.origin.flatMap { day.sources[$0] }
            let projectChip = task.list.flatMap { chip($0) } ?? listSuggestion(task.path)?.list.flatMap { chip($0, suggested: true) }
            let project = projectChip?.name ?? task.list.flatMap { listsByID[$0] }.map(pathName).map(IslandProjectOption.short)
            let reasonLine = firstCleanLine(cards[task.id]?.summary ?? adv?.reason ?? task.details, limit: 120)
            let place = sourcePage?.group ?? (originKind == .suggestedTask ? nil : originKind.label)
            let detailParts: [String?] =
                nested
                ? [reasonLine ?? adv?.waiting]
                : [sourcePage?.author ?? adv?.asker, place, reasonLine ?? adv?.waiting]
            let detail = detailParts.compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
            let originURL = sourcePage?.url ?? (existingRow?.links ?? day.links(for: task.origin)).first?.url ?? task.url
            return IslandNeedsYouItem(
                id: "suggested:" + task.id,
                kind: .suggestedTask,
                recordSymbol: recordSymbol,
                originKind: originKind,
                flag: task.flag,
                isUrgent: task.urgent,
                isSuggested: true,
                title: task.name,
                subtitle: detail,
                recordPath: task.path,
                projectName: project,
                project: projectChip,
                target: .route(.task(task.id)),
                primaryAction: buttons.keep,
                secondaryAction: buttons.dismiss,
                originURL: originURL
            )
        }

        var out: [IslandNeedsYouItem] = []
        for key in groupKeys {
            if out.count >= limit { break }
            guard let bucket = buckets[key], !bucket.isEmpty else { continue }
            if bucket.count >= 2, let origin = bucket.first?.origin, !origin.isEmpty {
                let children = bucket.map { makeSuggestedItem($0, nested: true) }
                let sourcePage = day.sources[origin]
                let firstLinks = day.links(for: origin)
                let rawKind = RecordKind.classify(path: origin, source: sourcePage?.name, links: firstLinks)
                let parentOriginKind: RecordKind = rawKind == .summary ? .record : rawKind
                let recentRecord = recentByPath[origin]
                let rawSnippet =
                    firstCleanLine(recentRecord?["subject"]?.text, limit: 100)
                    ?? firstCleanLine(recentRecord?["title"]?.text, limit: 100)
                    ?? firstCleanLine(recentRecord?["text"]?.text, limit: 100)
                    ?? bucket.compactMap { firstCleanLine(advice($0)?.quote, limit: 100) }.first
                let author = sourcePage?.author ?? bucket.compactMap { advice($0)?.asker }.first
                let parentTitle =
                    rawSnippet
                    ?? author.map { "Message from \($0)" }
                    ?? "\(parentOriginKind.label) · \(children.count) suggested tasks"
                let place = sourcePage?.group ?? parentOriginKind.label
                let countPart = "\(children.count) suggested tasks"
                let parentSubtitle = [author, place, countPart].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
                let sharedProject =
                    children.compactMap(\.project).first(where: { !$0.suggested })
                    ?? children.compactMap(\.project).first
                let originURL = sourcePage?.url ?? firstLinks.first?.url ?? bucket.first?.url
                out.append(
                    IslandNeedsYouItem(
                        id: "origin-group:" + origin,
                        kind: .suggestedTask,
                        recordSymbol: parentOriginKind.symbol,
                        originKind: parentOriginKind,
                        flag: bucket.compactMap(\.flag).min { $0.rank < $1.rank },
                        isUrgent: bucket.contains(where: \.urgent),
                        isSuggested: true,
                        title: parentTitle,
                        subtitle: parentSubtitle,
                        recordPath: origin,
                        projectName: sharedProject?.name,
                        project: sharedProject,
                        target: .route(.task(bucket[0].id)),
                        originURL: originURL,
                        nestedItems: children
                    )
                )
            } else {
                out.append(makeSuggestedItem(bucket[0], nested: false))
            }
        }
        return out
    }

    private static func linkKind(for recordKind: RecordKind) -> ContextAttachment.Link.Kind {
        switch recordKind {
        case .githubPR: .pr
        case .email: .email
        case .slack: .thread
        case .agentRun: .session
        case .summary: .briefing
        case .googleDoc, .notionPage, .linearIssue, .githubIssue: .doc
        default: .other
        }
    }

    private func prioritizedMeetingAttachments(for meeting: Meeting) -> [ContextAttachment] {
        let ended = meeting.end <= now
        let phaseOrder: [ContextAttachment.Phase: Int] =
            ended
            ? [.post: 0, .live: 1, .brief: 2, .digest: 3, .pre: 4]
            : [.pre: 0, .live: 1, .brief: 2, .digest: 3, .post: 4]
        let statusOrder: [ContextAttachment.Status: Int] = [
            .ready: 0, .running: 1, .requested: 2, .waiting: 3, .queued: 4, .error: 5, .skipped: 6,
        ]
        return day.attachments(for: meeting).sorted { lhs, rhs in
            let lhsRank = (statusOrder[lhs.status] ?? 9, phaseOrder[lhs.phase] ?? 9, -(lhs.updatedAt?.timeIntervalSince1970 ?? 0), lhs.id)
            let rhsRank = (statusOrder[rhs.status] ?? 9, phaseOrder[rhs.phase] ?? 9, -(rhs.updatedAt?.timeIntervalSince1970 ?? 0), rhs.id)
            return lhsRank < rhsRank
        }
    }

    private func meetingBadge(for attachment: ContextAttachment?, dossier: Dossier?) -> (String?, InlineBadge.Tone) {
        if let attachment {
            let tone: InlineBadge.Tone =
                switch attachment.status {
                case .ready: .ok
                case .waiting: .warning
                case .error: .attention
                case .queued, .requested, .running, .skipped: .neutral
                }
            if let badge = attachment.badge, !badge.isEmpty {
                return (badge, tone)
            }
            let text: String =
                switch attachment.status {
                case .ready:
                    attachment.phase == .post ? "Scorecard draft" : "Prepped"
                case .waiting:
                    attachment.phase == .post ? "Waiting on transcript" : "Waiting"
                case .requested, .running:
                    "Preparing…"
                case .queued:
                    attachment.scheduledFor.map { "Prep · \(clock($0))" } ?? "Queued"
                case .error:
                    "Prep failed"
                case .skipped:
                    "Skipped"
                }
            return (text, tone)
        }
        if let dossier, dossier.purpose != nil || !dossier.links.isEmpty || !dossier.raise.isEmpty || !dossier.raiseFrom.isEmpty {
            return ("Prepped", .neutral)
        }
        return (nil, .neutral)
    }

    func meetingInlineContext(for meeting: Meeting) -> MeetingInlineContext {
        let attachments = prioritizedMeetingAttachments(for: meeting)
        let dossier = day.dossier(meeting)
        let primary = attachments.first(where: { $0.status != .skipped }) ?? attachments.first
        let (badge, tone) = meetingBadge(for: primary, dossier: dossier)

        var links: [ContextAttachment.Link] = []
        var seenLinks: Set<String> = []
        func appendLink(_ link: ContextAttachment.Link) {
            let key = [link.url ?? "", link.record ?? "", link.label].joined(separator: "|")
            guard !key.isEmpty, seenLinks.insert(key).inserted else { return }
            links.append(link)
        }
        for attachment in attachments where attachment.status != .skipped {
            for link in attachment.links { appendLink(link) }
        }
        if let join = meeting.join, !join.isEmpty {
            appendLink(ContextAttachment.Link(id: "meeting-join-\(meeting.id)", label: "Join meeting", kind: .other, url: join))
        }
        if let page = meeting.page, !page.isEmpty {
            appendLink(ContextAttachment.Link(id: "meeting-page-\(meeting.id)", label: "Calendar invite", kind: .other, url: page))
        }
        if let dossier {
            for (index, invite) in dossier.invite.enumerated() {
                appendLink(
                    ContextAttachment.Link(
                        id: "dossier-invite-\(index)", label: invite.title, kind: .other, url: invite.url))
            }
            for link in dossier.links {
                let kind = Self.linkKind(for: RecordKind.classify(path: link.record, source: link.url))
                appendLink(
                    ContextAttachment.Link(
                        id: "dossier-\(link.id)",
                        label: link.title ?? link.label,
                        kind: kind,
                        url: link.url,
                        record: link.record,
                        subtitle: link.why ?? link.quote
                    )
                )
            }
        }

        var sections: [ContextAttachment.Section] = []
        var seenSections: Set<String> = []
        for attachment in attachments where attachment.status != .skipped {
            for section in attachment.sections where seenSections.insert(section.id).inserted {
                sections.append(section)
            }
        }
        if let dossier {
            let raises = dossier.raise + dossier.raiseFrom.map(\.text)
            if !raises.isEmpty {
                let body = raises.map { "- \($0)" }.joined(separator: "\n")
                let secID = "dossier-raises-\(meeting.id)"
                if seenSections.insert(secID).inserted {
                    sections.append(
                        ContextAttachment.Section(
                            id: secID, title: "Topics & questions", body: body, copyable: true,
                            defaultOpen: attachments.isEmpty
                        )
                    )
                }
            }
        }

        var actions: [ContextAttachment.Action] = []
        var seenActions: Set<String> = []
        for attachment in attachments where attachment.status != .skipped {
            for action in attachment.actions where seenActions.insert(action.id).inserted {
                actions.append(enrichAction(action))
            }
        }
        let meetingScope = "meeting:\(meeting.id)"
        let existingMossThread = day.threads[meetingScope]?.thread
        if !actions.contains(where: { $0.kind == .mnemechat }) {
            let summaryText = primary?.summary ?? dossier?.purpose
            let prompt =
                summaryText.map { "Help with meeting \"\(meeting.title)\" (\(clock(meeting.start))–\(clock(meeting.end))).\n\nContext: \($0)" }
                ?? "Help me prepare for or follow up on \"\(meeting.title)\" (\(clock(meeting.start))–\(clock(meeting.end)))."
            actions.append(
                ContextAttachment.Action(
                    id: "default-mneme-meeting-\(meeting.id)", kind: .mnemechat, label: "Ask Moss", prompt: prompt))
        }

        let summary =
            primary?.summary.flatMap { $0.isEmpty ? nil : $0 }
            ?? attachments.compactMap(\.summary).first(where: { !$0.isEmpty })
            ?? dossier?.purpose

        let meetingContext = Assistant.context(.meeting(meeting.id), day: day)
        let conversations = linkedConversations(
            scope: meetingScope,
            name: meeting.title,
            about: meetingContext,
            lead: meetingContext.isEmpty ? "Meeting: \(meeting.title) (\(clock(meeting.start))–\(clock(meeting.end)))" : nil,
            existingMossThread: existingMossThread,
            sessions: []
        )

        return MeetingInlineContext(
            id: meeting.id,
            badge: badge,
            badgeTone: tone,
            summary: summary,
            links: links,
            sections: sections,
            actions: actions,
            attachments: attachments,
            dossierID: dossier?.id,
            conversations: conversations
        )
    }

    private struct SessionTaskIndex {
        let sessions: [AgentSession]
        let byPlaceKey: [String: [Int]]
        let byExactLink: [String: [Int]]

        init(sessions orderedSessions: [AgentSession], placeKeysByID: [String: Set<String>]) {
            let active = orderedSessions.filter { !$0.putAway }
            self.sessions = active
            var byPlaceKey: [String: [Int]] = [:]
            var byExactLink: [String: [Int]] = [:]
            for (idx, session) in active.enumerated() {
                if let keys = placeKeysByID[session.id] {
                    for key in keys { byPlaceKey[key, default: []].append(idx) }
                }
                for link in session.links { byExactLink[link, default: []].append(idx) }
                if let task = session.taskPath { byExactLink[task, default: []].append(idx) }
                if let url = session.url { byExactLink[url, default: []].append(idx) }
                byExactLink[session.path, default: []].append(idx)
            }
            self.byPlaceKey = byPlaceKey
            self.byExactLink = byExactLink
        }

        func matching(_ task: TaskItem, taskKeys: Set<String>, work: ContextAttachment?) -> [AgentSession] {
            // A shared project, a URL suffix or an ID mentioned in prose does
            // not establish a task link. Respect explicit assignments first.
            var matched = Set(byExactLink[task.path] ?? [])
            for link in work?.links ?? [] where link.kind == .session || link.record?.hasPrefix(TodayKinds.session + "/") == true {
                for key in [link.record, link.url].compactMap({ $0 }) { matched.formUnion(byExactLink[key] ?? []) }
            }
            for address in [task.origin, task.url].compactMap({ $0 }) + task.artifacts {
                matched.formUnion(byExactLink[address] ?? [])
            }
            if matched.isEmpty {
                for key in taskKeys { matched.formUnion(byPlaceKey[key] ?? []) }
            }
            return matched.sorted().map { sessions[$0] }
                .filter { $0.taskPath == nil || $0.taskPath == task.path }
                .sorted { lhs, rhs in
                    if lhs.holds != rhs.holds { return lhs.holds }
                    return (lhs.lastActive ?? .distantPast, lhs.id) > (rhs.lastActive ?? .distantPast, rhs.id)
                }
        }
    }

    func taskInlineContext(
        for task: TaskItem,
        sessions orderedSessions: [AgentSession]
    ) -> TaskInlineContext {
        let index = SessionTaskIndex(sessions: orderedSessions, placeKeysByID: sessionPlaceKeysByID)
        return taskInlineContext(for: task, sessionIndex: index)
    }

    private func taskInlineContext(
        for task: TaskItem,
        sessionIndex: SessionTaskIndex
    ) -> TaskInlineContext {
        let taskKeys = placeKeys(task)

        let rawAttachments = self.attachments(forTarget: task.path)
        let workAttachment = workCard(task, in: rawAttachments)
        let matchingSessions = sessionIndex.matching(task, taskKeys: taskKeys, work: workAttachment)
        let attachments =
            workAttachment.map { card in
                [card] + rawAttachments.filter { $0.id != card.id }
            } ?? rawAttachments
        // A verified live work card is the current task brief; the older prep
        // record may describe a different point in the task's history.
        let prep = workAttachment == nil ? day.preps[task.path] : nil
        let primaryAttachment = workAttachment ?? attachments.first(where: { $0.status == .ready }) ?? attachments.first(where: { $0.status != .skipped })

        var links: [ContextAttachment.Link] = []
        var seenLinks: Set<String> = []
        func appendLink(_ link: ContextAttachment.Link) {
            let url = link.url?.trimmingCharacters(in: .whitespacesAndNewlines)
            let record = link.record?.trimmingCharacters(in: .whitespacesAndNewlines)
            let key: String
            if let url, !url.isEmpty {
                key = "url:" + url
            } else if let record, !record.isEmpty {
                key = "record:" + record
            } else {
                return
            }
            guard seenLinks.insert(key).inserted else { return }
            links.append(link)
        }
        for attachment in attachments where attachment.status != .skipped {
            for link in attachment.links { appendLink(link) }
        }
        if let origin = task.origin {
            let sourceLinks = day.links(for: origin)
            let kind = Self.linkKind(for: RecordKind.classify(path: origin, source: day.sources[origin]?.name, links: sourceLinks))
            if sourceLinks.isEmpty {
                let name = day.sources[origin]?.name ?? RecordReference(path: origin)?.kind.split(separator: "/").last.map(String.init)?.capitalized ?? "Source"
                appendLink(ContextAttachment.Link(id: "origin-\(origin)", label: name, kind: kind, url: day.sources[origin]?.url, record: origin))
            } else {
                for (index, sl) in sourceLinks.enumerated() {
                    appendLink(ContextAttachment.Link(id: "origin-\(index)-\(origin)", label: sl.title, kind: kind, url: sl.url, record: origin))
                }
            }
        }
        for artifact in task.artifacts {
            let sourceLinks = day.links(for: artifact)
            let kind = Self.linkKind(for: RecordKind.classify(path: artifact, source: day.sources[artifact]?.name, links: sourceLinks))
            if sourceLinks.isEmpty {
                let name = day.sources[artifact]?.name ?? RecordReference(path: artifact)?.recordID ?? "Artifact"
                appendLink(ContextAttachment.Link(id: "artifact-\(artifact)", label: name, kind: kind, url: day.sources[artifact]?.url, record: artifact))
            } else {
                for (index, sl) in sourceLinks.enumerated() {
                    appendLink(ContextAttachment.Link(id: "artifact-\(index)-\(artifact)", label: sl.title, kind: kind, url: sl.url, record: artifact))
                }
            }
        }
        if let rawURL = task.url?.trimmingCharacters(in: .whitespacesAndNewlines), !rawURL.isEmpty {
            let label = URL(string: rawURL).map(SourcePages.name(of:)) ?? "Open link"
            appendLink(ContextAttachment.Link(id: "task-url-\(task.id)", label: label, kind: rawURL.contains("/pull/") ? .pr : .other, url: rawURL))
        }
        if let prep {
            for sourcePath in prep.sources {
                let sourceLinks = day.links(for: sourcePath)
                let kind = Self.linkKind(for: RecordKind.classify(path: sourcePath, source: day.sources[sourcePath]?.name, links: sourceLinks))
                let label = day.sources[sourcePath]?.name ?? RecordReference(path: sourcePath)?.recordID ?? "Source"
                appendLink(
                    ContextAttachment.Link(id: "prep-src-\(sourcePath)", label: label, kind: kind, url: day.sources[sourcePath]?.url, record: sourcePath))
            }
        }

        let current = workAttachment.map { [$0] } ?? attachments.filter { $0.status != .skipped }
        var sections: [ContextAttachment.Section] = []
        var seenSections: Set<String> = []
        for attachment in current {
            for section in attachment.sections where seenSections.insert(section.id).inserted {
                sections.append(section)
            }
        }
        if let prep, !prep.missingChecks.isEmpty, seenSections.insert("prep-checks-\(prep.id)").inserted {
            sections.append(
                ContextAttachment.Section(
                    id: "prep-checks-\(prep.id)", title: "Missing checks",
                    body: prep.missingChecks.map { "- \($0)" }.joined(separator: "\n"),
                    copyable: false, defaultOpen: false
                )
            )
        }

        var summary: String? = primaryAttachment?.summary.flatMap { $0.isEmpty ? nil : $0 }
        if summary == nil {
            summary = current.compactMap(\.summary).first { !$0.isEmpty }
        }
        if summary == nil, let prepSummary = prep?.summary, !prepSummary.isEmpty {
            summary = prepSummary
        }
        if summary == nil, let details = task.details, !details.isEmpty {
            summary = details
        }

        var actions: [ContextAttachment.Action] = []
        var seenActions: Set<String> = []
        for attachment in current {
            for action in attachment.actions where seenActions.insert(action.id).inserted {
                actions.append(enrichAction(action))
            }
        }

        let hasExplicitCodingAction = actions.contains {
            $0.kind == .t3start || $0.kind == .t3send || $0.callable == TodayKinds.t3Start || $0.callable == TodayKinds.t3Send
        }
        // Choose the recipient in the inspector. Never message the first matching session.
        let agentBrief: String?
        let ready = workAttachment?.status == .ready && workAttachment?.badge == "Ready"
        let canBrief = workAttachment == nil ? task.isOpen : (task.isOpen || task.isProposed) && ready
        if canBrief, day.reachable, matchingSessions.isEmpty, !hasExplicitCodingAction,
            closureRequest(for: task) == nil, day.discovery.actionFunctions?[TodayKinds.t3Start]?.approval == "required"
        {
            let goal = workAttachment?.sections.first(where: { $0.id == "work-next" })?.body ?? task.name
            agentBrief = """
                Help me with “\(task.name)”.

                Verify the current evidence and configured T3 project. If work is still needed, ask for approval to start a session linked to \(task.path). Ask me before guessing a destination.

                Goal — \(goal)
                """
        } else {
            agentBrief = nil
        }

        let originTakesReply = task.origin.map { ReplyPlaces.takesReply($0) } ?? false
        let originKindIsComms =
            task.origin.map {
                let kind = RecordKind.classify(path: $0)
                return kind == .email || kind == .slack
            } ?? false
        let isCommsTask =
            originTakesReply
            || originKindIsComms
            || links.contains(where: { $0.kind == .email || $0.kind == .thread })
        if workAttachment == nil, isCommsTask, !actions.contains(where: { $0.kind == .draftreply }) {
            let replyTarget = links.first(where: { $0.kind == .email || $0.kind == .thread })
            let prompt =
                summary.map { "Draft a reply for \"\(task.name)\".\n\nContext: \($0)" }
                ?? "Draft a reply for \"\(task.name)\"."
            actions.append(
                ContextAttachment.Action(
                    id: "default-draftreply-\(task.id)",
                    kind: .draftreply,
                    label: "Draft reply",
                    summary: replyTarget?.label,
                    url: replyTarget?.url,
                    prompt: prompt
                )
            )
        }

        let taskScope = "task:\(task.id)"
        let existingMossThread = day.threads[taskScope]?.thread
        if !actions.contains(where: TaskInlineContext.isMossThreadAction) {
            let prompt =
                summary.map { "Help with task \"\(task.name)\".\n\nContext: \($0)" }
                ?? "Help with task \"\(task.name)\"."
            actions.append(
                ContextAttachment.Action(
                    id: "default-mneme-\(task.id)",
                    kind: .mnemechat,
                    label: TaskInlineContext.mossThreadTitle,
                    prompt: prompt
                )
            )
        }

        let conversations = linkedConversations(
            scope: taskScope,
            name: task.name,
            about: Assistant.context(.task(task.id), day: day),
            lead: nil,
            existingMossThread: existingMossThread,
            sessions: matchingSessions
        )

        var result = TaskInlineContext(
            id: task.id,
            sessions: matchingSessions,
            prep: prep,
            attachments: attachments,
            links: links,
            sections: sections,
            actions: actions,
            summary: summary,
            badge: primaryAttachment?.badge,
            agentBrief: agentBrief,
            conversations: conversations
        )
        for worker in SandboxProvider.allCases {
            guard let door = worker.door(for: task, context: result, day: day), let id = door.thread else { continue }
            let summary = day.chatThreads[id]
            let waiting = (summary?.waitingOnPerson ?? 0) > 0 || day.approvals.contains { $0.thread == id && $0.isPending }
            let receipt = day.sandboxResults[id]
            let title = waiting ? "Needs review" : receipt?.label ?? (worker == .workspace ? "Patch discussion" : "Task conversation")
            let preview = waiting ? "Review the request in Substrate" : receipt?.preview ?? summary?.lastReply
            result.conversations.append(
                LinkedAgentThread(
                    id: "\(worker.rawValue):\(id)", provider: worker == .workspace ? .workspace : .sandbox,
                    title: title, preview: preview, status: summary?.status, updatedAt: summary?.updatedAt, chatDoor: door))
        }
        result.offers = offers(for: task, context: result)
        result.evidenceTarget = evidenceTarget(task)
        result.evidenceFiles = (day.evidenceFiles[task.id] ?? []).sorted { ($0.attachedAt, $0.id) > ($1.attachedAt, $1.id) }
        let projectPRs = task.list.flatMap { listsByID[$0] }.flatMap(projectBrief(for:))?.openPRs ?? []
        result.openPullRequests = Self.linkedOpenPRs(task: task, work: workAttachment, taskKeys: taskKeys, projectPRs: projectPRs)
        result.review = reviewTarget(task)
        result.deploymentDecisions = deployments(for: task)
        return result
    }

    /// Match by the record or the full repository URL. An old project
    /// snapshot cannot reopen a PR the task's work card has already closed.
    static func linkedOpenPRs(task: TaskItem, work: ContextAttachment?, taskKeys: Set<String>, projectPRs: [ProjectBrief.LinkedPR]) -> [ContextAttachment.Link]
    {
        var keys = Set(task.artifacts + [task.origin, task.url].compactMap { $0 }).union(taskKeys)
        var seen = Set<String>()
        var results: [ContextAttachment.Link] = []
        func destinations(_ path: String?, _ url: String?) -> Set<String> {
            Set([path, url.flatMap(placeKey)].compactMap { $0 }.filter { !$0.isEmpty })
        }
        let links = work?.status == .ready ? work?.links.filter { $0.kind == .pr } ?? [] : []
        for link in links where ["closed", "merged"].contains(link.subtitle?.lowercased() ?? "") {
            seen.formUnion(destinations(link.record, link.url))
        }
        for link in links {
            let ids = destinations(link.record, link.url)
            keys.formUnion(ids)
            guard link.subtitle?.lowercased() == "open", !ids.isEmpty, seen.isDisjoint(with: ids) else { continue }
            seen.formUnion(ids)
            results.append(link)
        }
        for pr in projectPRs {
            let ids = destinations(pr.path, pr.url)
            guard !keys.isDisjoint(with: ids), seen.isDisjoint(with: ids),
                pr.state == nil || pr.state?.lowercased() == "open"
            else { continue }
            seen.formUnion(ids)
            let number = pr.number.map { "#\($0) " } ?? ""
            let label = pr.title.hasPrefix("#") ? pr.title : number + pr.title
            results.append(.init(id: pr.id, label: label, kind: .pr, url: pr.url, record: pr.path, subtitle: "Open"))
        }
        return results
    }

    /// Resolves linked Moss threads and coding sessions into clickable child conversation summaries.
    private func linkedConversations(
        scope: String,
        name: String,
        about: [String],
        lead: String?,
        existingMossThread: String?,
        sessions: [AgentSession]
    ) -> [LinkedAgentThread] {
        var result: [LinkedAgentThread] = []
        if let threadID = existingMossThread, !threadID.isEmpty {
            let summary = day.chatThreads[threadID]
            let title = (summary?.subject.isEmpty == false ? summary?.subject : nil) ?? name
            let preview = summary?.lastReply?.trimmingCharacters(in: .whitespacesAndNewlines)
            let door = ChatDoor(
                scope: scope,
                agent: TodayKinds.assistant,
                thread: threadID,
                name: name,
                sends: day.reachable,
                about: about,
                lead: lead
            )
            result.append(
                LinkedAgentThread(
                    id: "moss:\(threadID)",
                    provider: .moss,
                    title: title,
                    preview: preview?.isEmpty == false ? preview : "Open conversation with Moss",
                    status: (summary?.waitingOnPerson ?? 0) > 0 ? "waiting" : summary?.status,
                    updatedAt: summary?.updatedAt ?? day.threads[scope]?.at,
                    chatDoor: door
                )
            )
        }
        for session in sessions {
            let preview = [session.question, session.lastLine]
                .compactMap { $0?.trimmingCharacters(in: .whitespacesAndNewlines) }
                .first { !$0.isEmpty }
            let provider: LinkedAgentThread.Provider =
                (session.tool?.localizedCaseInsensitiveContains("t3") == true
                    || session.url?.localizedCaseInsensitiveContains("t3") == true
                    || session.resolvedThreadID != nil)
                ? .t3 : .other
            result.append(
                LinkedAgentThread(
                    id: "session:\(session.id)",
                    provider: provider,
                    title: session.name,
                    preview: preview,
                    status: session.state.rawValue,
                    updatedAt: session.lastActive,
                    url: session.url
                )
            )
        }
        return result
    }

    /// Normalizes action labels ("Ask Mneme" -> "Ask Moss") and adds truncated PR titles
    /// onto bare `"Open PR #1234"` actions using `action.summary` or indexed PR records.
    private func enrichAction(_ action: ContextAttachment.Action) -> ContextAttachment.Action {
        var copy = action
        copy.label = ContextAttachment.Action.normalizeLabel(action.label)
        guard copy.kind == .openurl else { return copy }
        var hint = copy.summary
        if (hint ?? "").isEmpty, let url = copy.url,
            let pullMatch = url.range(of: #"/pull/(\d+)"#, options: .regularExpression)
        {
            let numberText = url[pullMatch].replacingOccurrences(of: "/pull/", with: "")
            let prNumber = Int(numberText)
            if let briefMatch = day.projectBriefs.values.flatMap(\.openPRs).first(where: {
                $0.url == url || (prNumber != nil && $0.number == prNumber)
            }) {
                hint = briefMatch.title
            } else if let recordMatch = day.recentSources.first(where: {
                $0["htmlUrl"]?.text == url || $0["url"]?.text == url || (prNumber != nil && $0["number"]?.int == prNumber)
            }) {
                hint = recordMatch["title"]?.text ?? recordMatch.title
            }
        }
        copy.label = copy.displayLabel(titleHint: hint)
        return copy
    }

    private func buildProjectTree(
        from options: [IslandProjectOption],
        includeIDs: Set<String>? = nil,
        includeEmpty: Bool = false
    ) -> [IslandProjectOption] {
        let byID = Dictionary(uniqueKeysWithValues: options.map { ($0.id, $0) })
        var included = Set<String>()
        for list in day.lists where list.active {
            let option = byID[list.id]
            let hasWork: Bool =
                if let includeIDs {
                    includeIDs.contains(list.id)
                } else {
                    (option?.openCount ?? 0) + (option?.suggestedCount ?? 0) > 0
                }
            if includeEmpty || hasWork || list.flag != nil {
                included.insert(list.id)
                for ancestor in self.projects.ancestors(of: list.id) {
                    included.insert(ancestor)
                }
            }
        }
        func branchBestRank(_ rootID: String) -> Int {
            ([rootID] + self.projects.descendants(of: rootID))
                .compactMap { listsByID[$0]?.flag?.rank }
                .min() ?? 3
        }
        let sortedRoots = self.projects.roots
            .filter { included.contains($0) }
            .compactMap { listsByID[$0] }
            .sorted { (branchBestRank($0.id), $0.name.lowercased(), $0.id) < (branchBestRank($1.id), $1.name.lowercased(), $1.id) }

        var result: [IslandProjectOption] = []
        for root in sortedRoots {
            for (id, depth) in self.projects.branch(root.id) where included.contains(id) {
                guard let list = listsByID[id] else { continue }
                let existing = byID[id]
                let ancestors = self.projects.ancestors(of: id).reversed().compactMap { listsByID[$0]?.name }
                let path = ancestors.isEmpty ? nil : ancestors.joined(separator: " › ")
                result.append(
                    IslandProjectOption(
                        id: list.id,
                        name: list.name,
                        tile: existing?.tile ?? tile(list),
                        important: list.flag != nil,
                        counted: existing?.counted ?? "",
                        flag: list.flag,
                        openCount: existing?.openCount ?? 0,
                        suggestedCount: existing?.suggestedCount ?? 0,
                        waitingCount: existing?.waitingCount ?? 0,
                        unreadUpdatesCount: existing?.unreadUpdatesCount ?? 0,
                        active: true,
                        opens: .project(list.id),
                        parentID: self.projects.parents[list.id],
                        path: path,
                        depth: depth
                    )
                )
            }
        }
        guard !includeEmpty else { return result }
        if includeIDs == nil || includeIDs?.contains(TodayKinds.unfiled) == true {
            if let unlinked = byID[TodayKinds.unfiled] {
                result.append(unlinked)
            } else if includeIDs?.contains(TodayKinds.unfiled) == true {
                result.append(IslandProjectOption(id: TodayKinds.unfiled, name: "Unlinked"))
            }
        }
        for option in options where !option.active && option.id != TodayKinds.unfiled {
            if let includeIDs, !includeIDs.contains(option.id) { continue }
            result.append(option)
        }
        return result
    }

    private func isUpcomingAutomation(_ attachment: ContextAttachment, now: Date) -> Bool {
        switch attachment.status {
        case .running, .requested:
            return true
        case .queued:
            if let scheduledFor = attachment.scheduledFor {
                return scheduledFor >= now.addingTimeInterval(-3600)
            }
            return true
        case .waiting:
            let anchor = attachment.targetSlot ?? attachment.scheduledFor ?? attachment.updatedAt
            if let anchor {
                return anchor >= now.addingTimeInterval(-6 * 3600)
            }
            return true
        case .ready, .skipped, .error:
            return false
        }
    }

    static func capitalised(_ word: String) -> String { word.prefix(1).uppercased() + word.dropFirst() }
}
