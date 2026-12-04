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
        case .earlier: false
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
        .toolCall(
            id: approval.id, version: approval.version, tool: approval.tool, callable: approval.function?.split(separator: "/").last.map(String.init),
            agentName: Self.agentName(approval.agent), argumentsSummary: Assistant.summary(ofArguments: approval.arguments), writes: approval.writes,
            createdAt: approval.createdAt,
            approve: ButtonPresentation("Allow", role: .primary, command: .decideApproval(id: approval.id, approve: true)),
            deny: ButtonPresentation("Deny", role: .quiet, command: .decideApproval(id: approval.id, approve: false)))
    }

    /// A change the assistant suggests on a record that exists, as something
    /// that waits for a yes or no.
    func patchPresentation(_ suggestion: Suggestion) -> ApprovalPresentation {
        let reference = RecordReference(path: suggestion.target)
        var title = reference?.recordID ?? suggestion.target
        if let reference {
            if reference.kind == TodayKinds.task, let task = day.task(reference.recordID) {
                title = task.name
            } else if reference.kind == TodayKinds.list, let list = day.list(reference.recordID) {
                title = pathName(list)
            }
        }
        let summary: String
        if let status = suggestion.closingStatus {
            summary = status == "done" ? "Mark done" : "Close"
        } else if let flag = suggestion.flag {
            summary = "Set the priority to \(flag.word)"
        } else if let list = suggestion.list {
            summary = "Move to " + (day.list(list).map(pathName) ?? "another project")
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

    /// What the connected sources delivered lately, as lightweight update
    /// entries on no project: a title, where it came from and when. Records
    /// a digest names are dropped by the feed.
    var recentEntries: [IslandUpdateEntry] {
        let stoppedAt = day.notes.nightFrom ?? day.startOfYesterday
        return day.recentSources.compactMap { record -> IslandUpdateEntry? in
            func first(_ keys: [String]) -> String? {
                for key in keys {
                    if let text = record[key]?.text?.trimmingCharacters(in: .whitespacesAndNewlines), !text.isEmpty { return text }
                }
                return nil
            }
            let path = "\(record.kind)/\(record.id)"
            guard let words = first(["subject", "title", "name", "text", "body"]) ?? record.title else { return nil }
            let title = Assistant.cut(words.split(whereSeparator: \.isNewline).first.map(String.init) ?? words, to: 140)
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

    // MARK: The island

    /// The island's tabs and its Moss page, from the pane and the runs the
    /// presenter already made.
    func island(pane: PanePresentation, runs: [AgentRunPresentation]) -> IslandPresentation {
        var out = IslandPresentation()
        let facts = nextFacts
        let tasks = openTasksPage
        let updates = updatesPage
        let feed = IslandUpdateFeed(page: updates, runs: runs, recent: recentEntries)
        out.updates = feed
        out.openTaskIDs = listedTasks.map(\.id)

        // The projects, with what the pages alone do not say: who waits, and what the lists say of themselves.
        var waiting: [String: Int] = [:]
        for hold in waitingOnSomeone { waiting[IslandProjectOption.key(hold.task.list ?? OpenTasksPage.noProject), default: 0] += 1 }
        func projects(_ tab: IslandProjectTab) -> [IslandProjectOption] {
            var options = IslandProjectOption.options(tasks: tasks, updates: updates, tab: tab, feed: feed)
            for index in options.indices {
                let id = options[index].id
                options[index].waitingCount = waiting[id] ?? 0
                if let list = day.list(id) {
                    options[index].flag = list.flag
                    options[index].important = list.flag != nil
                    options[index].active = list.active
                }
            }
            return options
        }
        out.taskProjects = projects(.tasks)
        out.updateProjects = projects(.updates)

        // Needs You: tool calls, and the closures the assistant suggests, then the sessions that wait.
        let calls = toolApprovals
        let suggested = day.suggestions.sorted { $0.id < $1.id }.map(patchPresentation)
        let closures = suggested.filter { if case let .patch(_, _, _, _, _, _, isClosure, _, _) = $0 { isClosure } else { false } }
        let needing = sessionsNeeding
        out.now.approvals = calls + closures
        out.now.sessions = needing
        out.now.urgentTasks = day.tasks.filter { $0.isOpen && $0.urgent }.sorted { ($0.createdAt, $0.id) < ($1.createdAt, $1.id) }
            .map { openRow($0, with: facts) }
        out.now.topNext = Array(pane.next.rows.prefix(5))
        out.now.timeline = (pane.above + pane.today.items).filter(Self.islandKeeps)

        // Moss.
        out.moss.approvals = calls + suggested
        out.moss.runs = runs
        let held = sessions.sorted { ($0.lastActive ?? .distantPast, $0.id) > ($1.lastActive ?? .distantPast, $1.id) }
        out.moss.sessions = held
        out.moss.pendingCount = out.moss.approvals.count + needing.count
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

    static func capitalised(_ word: String) -> String { word.prefix(1).uppercased() + word.dropFirst() }
}
