import Foundation
import SubstrateCore

/// A record supplies the same subject and context to each action on its card.
private struct ActionTarget {
    var title: String
    var subject: MossSubject
    var context: [String]

    func run(_ id: String, _ label: String, symbol: String, agent: RecordAgent = .moss, prompt: String) -> RecordAction {
        RecordAction(
            id: id, title: label, symbol: symbol,
            kind: .command(
                .runAgent(
                    agent: agent.path, agentName: agent.rawValue, title: title,
                    actionTitle: label, subject: subject, prompt: prompt, context: context)))
    }
}

private enum RecordAgent: String {
    case moss = "Moss"
    case architect = "Architect"
    case secretary = "Secretary"
    case librarian = "Librarian"

    var path: String {
        switch self {
        case .moss: TodayKinds.assistant
        case .architect: TodayKinds.architect
        case .secretary: TodayKinds.secretary
        case .librarian: TodayKinds.librarian
        }
    }
}

private extension RecordAction {
    static func askMoss(_ door: ChatDoor) -> Self {
        Self(id: "ask-moss", title: "Ask Moss", symbol: "sparkles", kind: .askMoss(door))
    }
}

extension DayEngine {
    // MARK: - Background agent runs

    /// All active and recent background agent exchanges, newest first,
    /// formatted for their source rows and the Updates feed.
    var agentRuns: [AgentRunPresentation] {
        lazy var currentUpdates = updatesPage
        return day.exchanges.filter { !$0.actionTitle.isEmpty }.sorted { $0.at > $1.at }.map { ex in
            let isRunning = ex.state == .waiting || ex.state == .writing
            let resolvedTitle = ex.title.isEmpty ? subjectTitle(ex.subject) : ex.title
            let resolvedAction = ex.actionTitle.isEmpty ? ex.question : ex.actionTitle
            let chat = ChatDoor(
                scope: ex.scope, agent: ex.agent, thread: ex.thread ?? day.threads[ex.scope]?.thread,
                name: resolvedTitle.isEmpty ? ex.agentName : resolvedTitle, sends: day.reachable,
                about: Assistant.context(ex.subject, day: day), lead: Assistant.lead(ex.subject, day: day))
            var run = AgentRunPresentation(
                id: ex.id, agent: ex.agent, agentName: ex.agentName, title: resolvedTitle, actionTitle: resolvedAction, scope: ex.scope,
                subject: ex.subject, state: ex.state, text: ex.text, thread: ex.thread ?? day.threads[ex.scope]?.thread, at: ex.at,
                stop: isRunning && ex.thread != nil ? ButtonPresentation("Stop", role: .quiet, command: .stopRun(ex.id)) : nil,
                close: isRunning ? nil : ButtonPresentation("Dismiss", role: .quiet, command: .closeAnswer(ex.id)), chat: chat)
            // Digests are time-bounded. Use the captured item for updates, and
            // prefer the current task or meeting while it is still available.
            if case .update = ex.subject {
                run.origin = ex.origin ?? runOrigin(ex.subject, title: resolvedTitle, updates: currentUpdates)
            } else if let current = runOrigin(ex.subject, title: resolvedTitle) {
                run.origin = current
            } else {
                run.origin = ex.origin
                run.origin?.opens = nil
            }
            if let id = run.origin?.projectID, let project = day.list(id) {
                run.origin?.projectName = project.name
                run.origin?.important = project.flag != nil
            }
            if case let .task(id) = ex.subject, let task = day.task(id) { run.closure = closureProposal(for: task) }
            run.stoppedByOwner = ex.stoppedByOwner
            run.steps = ex.steps
            return run
        }
    }

    func runOrigin(_ subject: MossSubject, title: String, updates: UpdatesPage? = nil) -> AgentRunOrigin? {
        var origin = AgentRunOrigin(title: title, kind: .record)
        var project: String?
        switch subject {
        case let .task(id):
            guard let task = day.task(id) else { return nil }
            origin.title = task.name
            origin.kind = task.isProposed ? .suggestedTask : .task
            origin.path = task.path
            origin.source = day.source(of: task.origin)
            origin.detail = task.details
            origin.opens = .task(id)
            origin.links = day.links(for: task.origin ?? task.path)
            project = task.list
        case let .meeting(id):
            guard let meeting = day.meeting(id) else { return nil }
            origin.title = meeting.title
            origin.kind = .calendarEvent
            origin.path = meeting.path
            origin.detail = [Words.shortDate(meeting.start, calendar), clock(meeting.start) + "–" + clock(meeting.end), meeting.place]
                .compactMap { $0 }.joined(separator: " · ")
            origin.links = day.links(for: meeting.path)
            origin.opens = .meeting(meeting.id)
        case let .update(id):
            for row in (updates ?? updatesPage).groups.flatMap(\.rows) {
                if let item = (row.items + row.earlier).first(where: { $0.id == id }) {
                    origin.title = item.text
                    origin.kind = item.recordKind
                    origin.path = item.recordPath
                    origin.source = item.source
                    origin.links = item.links
                    project = row.id
                    break
                }
            }
        case let .project(id):
            guard let list = day.list(id) else { return nil }
            origin.title = list.name
            origin.path = list.path
            origin.opens = .project(id)
            project = id
        case let .person(path):
            guard let person = day.person(path) else { return nil }
            origin.title = person.name
            origin.path = path
            origin.opens = .person(path)
        case .day: break
        }
        if let project, let list = day.list(project) {
            origin.projectID = list.id
            origin.projectName = list.name
            origin.important = list.flag != nil
        }
        return origin
    }

    private func subjectTitle(_ subject: MossSubject) -> String {
        switch subject {
        case let .task(id): day.task(id)?.name ?? "Task"
        case let .project(id): day.list(id)?.name ?? "Project"
        case let .person(path): day.person(path)?.name ?? "Person"
        case let .meeting(id): day.meeting(id)?.title ?? "Meeting"
        case .update: "Update"
        case .day: "Today"
        }
    }

    // MARK: - Meeting enrichment (subtypes, live fallback related records, contextual actions)

    func meetingEnrichment(
        _ meeting: Meeting, who: [(name: String, person: Person?)], dossier: Dossier?, moss: MossBox?
    ) -> (subtype: MeetingSubtype, attendeeNames: [String], liveRelated: [RelatedRecord], actions: [RecordAction]) {
        let attendeeNames = who.map(\.name)
        let subtype = MeetingSubtype.classify(title: meeting.title, attendeeCount: who.count, external: meeting.external)
        let over = meeting.end <= now

        // Live fallback related records when a dossier is absent or sparse:
        // show open tasks and recent updates that explicitly reference this event.
        var liveRelated: [RelatedRecord] = []
        if dossier == nil || (dossier?.links.isEmpty == true && dossier?.between.isEmpty == true) {
            let eventPaths = Set(([meeting.id] + meeting.also).map { meeting.kind + "/" + $0 })
            var seenTaskIDs: Set<String> = []
            for task in day.tasks where task.isOpen || task.isProposed {
                guard let origin = task.origin, eventPaths.contains(origin),
                    seenTaskIDs.insert(task.id).inserted
                else { continue }
                let originKind = task.origin.map { RecordKind.classify(path: $0, links: day.links(for: $0)) }
                liveRelated.append(
                    RelatedRecord(
                        id: "task:" + task.id, kind: originKind ?? (task.isProposed ? .suggestedTask : .task), title: task.name,
                        subtitle: task.isProposed ? "Suggested task" : (day.list(task.list)?.name ?? "Open task"), opens: .task(task.id)))
                if liveRelated.count >= 4 { break }
            }
            if liveRelated.count < 5 {
                for digest in day.digests {
                    for item in updateItems(digest).prefix(6) {
                        guard !eventPaths.isDisjoint(with: item.sources),
                            abs(item.at.timeIntervalSince(meeting.start)) <= 7 * 86400
                        else { continue }
                        let originPath = origin(item)
                        let links = day.links(for: originPath)
                        let kind = RecordKind.classify(path: originPath, source: day.source(of: originPath), links: links, text: item.text)
                        liveRelated.append(
                            RelatedRecord(
                                id: "upd:\(digest.key):\(Int(item.at.timeIntervalSince1970))", kind: kind, title: item.text,
                                subtitle: [day.source(of: originPath), clock(item.at)].compactMap { $0 }.joined(separator: " · "),
                                url: links.first?.url))
                        if liveRelated.count >= 5 { break }
                    }
                    if liveRelated.count >= 5 { break }
                }
            }
        }

        // Contextual actions by meeting subtype.
        var actions: [RecordAction] = []
        let subject = MossSubject.meeting(meeting.id)
        let firstOther = who.first.map { $0.person?.short ?? ($0.name.split(separator: " ").first.map(String.init) ?? $0.name) }
        let contactContext = who.compactMap { $0.person?.path }

        let target = ActionTarget(title: meeting.title, subject: subject, context: subtype == .focus ? [] : contactContext)
        if day.reachable {
            switch subtype {
            case .oneOnOne:
                if !over {
                    actions.append(
                        target.run(
                            "prep-1on1", "Prep 1:1", symbol: "sparkles",
                            prompt:
                                "Prepare me for my 1:1 \"\(meeting.title)\" with \(firstOther ?? "them"): open tasks between us, recent Slack/email threads, and 3 concrete talking points."
                        ))
                }
                actions.append(
                    target.run(
                        "open-with", "Open items with \(firstOther ?? "them")", symbol: "checklist",
                        prompt: "List all open tasks, PRs, and unanswered threads between me and \(firstOther ?? attendeeNames.joined(separator: ", "))."))
            case .interview:
                actions.append(
                    target.run(
                        "prep-interview", "Prep interview brief", symbol: "person.text.rectangle",
                        prompt:
                            "Prepare an interview brief for \"\(meeting.title)\": summarize any candidate context, resume/notes, role focus areas, and suggest 4 high-signal questions."
                    ))
                actions.append(
                    target.run(
                        "draft-scorecard", "Draft rubric", symbol: "list.bullet.clipboard", agent: .secretary,
                        prompt: "Draft a concise interview evaluation rubric and note-taking template for \"\(meeting.title)\"."))
            case .external:
                actions.append(
                    target.run(
                        "external-brief", "Attendee & org brief", symbol: "globe", agent: .librarian,
                        prompt:
                            "Brief me on the external attendees (\(attendeeNames.joined(separator: ", "))) for \"\(meeting.title)\": recent emails, shared docs, and open commitments."
                    ))
                if !over {
                    actions.append(
                        target.run(
                            "prep-3lines", "Prep in 3 lines", symbol: "sparkles",
                            prompt: "Prepare me for \"\(meeting.title)\" in 3 concise bullet points."))
                }
            case .standup, .team:
                if !over {
                    actions.append(
                        target.run(
                            "prep-3lines", "Prep in 3 lines", symbol: "sparkles",
                            prompt: "Prepare me for \"\(meeting.title)\" in 3 concise bullet points: what moved since last time and what I should raise."))
                }
                actions.append(
                    target.run(
                        "summarize-blockers", "Check blockers", symbol: "exclamationmark.triangle",
                        prompt: "Check recent Slack/Linear/GitHub activity for any blockers relevant to \"\(meeting.title)\"."))
            case .focus:
                actions.append(
                    target.run(
                        "suggest-focus", "Pick best task", symbol: "target",
                        prompt: "Which single highest-leverage open task should I tackle during \"\(meeting.title)\"?"))
            }
        }

        if let door = moss?.chat {
            actions.append(.askMoss(door))
        }
        return (subtype, attendeeNames, liveRelated, actions)
    }

    // MARK: - Update enrichment (typed record kind + contextual actions)

    func updateEnrichment(
        _ item: Digest.Item, id: String, projectName: String, originPath: String?, source: String?, links: [SourceLink]
    ) -> (kind: RecordKind, actions: [RecordAction]) {
        let kind = RecordKind.classify(path: originPath, source: source, links: links, text: item.text)
        let subject = MossSubject.update(id)
        let shortTitle = item.text.count > 56 ? String(item.text.prefix(54)) + "…" : item.text
        let ctx = [originPath].compactMap { $0 }
        let lead =
            "About this \(kind.label.lowercased()) update in \(projectName): \(item.text)"
            + (links.isEmpty ? "" : "\nLinks: " + links.map(\.url).joined(separator: ", "))
        var actions: [RecordAction] = []

        let target = ActionTarget(title: shortTitle, subject: subject, context: ctx)
        if day.reachable {
            switch kind {
            case .githubPR:
                actions.append(
                    target.run(
                        "review-pr", "Review PR (Architect)", symbol: "arrow.triangle.pull", agent: .architect,
                        prompt: "\(lead)\n\nReview this pull request: summarize the change, check for risks/regressions, and list concrete review comments."))
                actions.append(
                    target.run(
                        "summarize-pr", "Summarize changes", symbol: "text.alignleft",
                        prompt: "\(lead)\n\nSummarize what changed and whether it needs my attention."))
            case .githubIssue, .linearIssue:
                actions.append(
                    target.run(
                        "investigate-issue", "Investigate (Architect)", symbol: "magnifyingglass", agent: .architect,
                        prompt: "\(lead)\n\nInvestigate this issue, identify root cause or open questions, and suggest next steps."))
            case .slack, .email:
                actions.append(
                    target.run(
                        "summarize-thread", "Summarize thread", symbol: "text.alignleft",
                        prompt: "\(lead)\n\nSummarize the full thread, decisions made, and whether anything is waiting on me."))
                actions.append(
                    target.run(
                        "draft-reply", "Draft reply", symbol: "arrowshape.turn.up.left", agent: .secretary,
                        prompt: "\(lead)\n\nDraft a concise, ready-to-send reply for me to review."))
            case .episode, .summary, .googleDoc, .notionPage, .calendarEvent, .task, .suggestedTask, .routine, .agentRun, .record:
                actions.append(
                    target.run(
                        "extract-actions", "Extract action items", symbol: "checklist",
                        prompt: "\(lead)\n\nExtract any concrete action items or follow-ups for me from this."))
            }
        }

        let door = ChatDoor(scope: "update:" + id, agent: TodayKinds.assistant, name: shortTitle, sends: day.reachable, about: ctx, lead: lead)
        actions.append(.askMoss(door))
        return (kind, actions)
    }

    func closureRequest(for task: TaskItem) -> Suggestion? {
        guard task.isProposed || task.isOpen else { return nil }
        return day.suggestions.first { $0.target == task.path && $0.closingStatus != nil }
    }

    func closureProposal(for task: TaskItem) -> TaskClosureProposal? {
        guard let request = closureRequest(for: task) else { return nil }
        func choice(_ accept: Bool) -> TodayCommand {
            .decideTaskClosure(task: task.id, request: request.id, version: request.version, accept: accept)
        }
        return TaskClosureProposal(
            reason: request.reason,
            accept: ButtonPresentation(
                request.closingStatus == "done" ? "Mark done" : (task.isProposed ? "Close suggestion" : "Close as no longer needed"), role: .secondary,
                command: choice(true)),
            reject: ButtonPresentation("Keep open", role: .quiet, command: choice(false)))
    }

    // MARK: - Task enrichment (origin kind + composable artifact actions)

    private static func artifactURLs(in text: String?) -> [String] {
        guard let text, !text.isEmpty else { return [] }
        var out: [String] = []
        for raw in text.split(whereSeparator: { $0.isWhitespace || "()[]<>\"'".contains($0) }) {
            var candidate = String(raw)
            while let last = candidate.last, ".,;:!?".contains(last) { candidate.removeLast() }
            let lower = candidate.lowercased()
            guard lower.hasPrefix("https://") || lower.hasPrefix("http://") else { continue }
            let isArtifact =
                (lower.contains("github.com") && (lower.contains("/pull/") || lower.contains("/issues/")))
                || (lower.contains("linear.app") && lower.contains("/issue/"))
                || lower.contains("docs.google.com") || lower.contains("drive.google.com")
                || lower.contains("notion.so")
            guard isArtifact, !out.contains(candidate) else { continue }
            out.append(candidate)
        }
        return out
    }

    func taskEnrichment(_ task: TaskItem, moss: MossBox? = nil) -> (originKind: RecordKind?, actions: [RecordAction], related: [RelatedRecord]) {
        let links = day.links(for: task.origin)
        let originKind: RecordKind? =
            if let origin = task.origin {
                RecordKind.classify(path: origin, source: day.source(of: origin), links: links, text: task.name)
            } else if task.name.lowercased().contains("pr #") || task.name.lowercased().contains("review pr")
                || (task.details?.lowercased().contains("github.com") == true && task.details?.lowercased().contains("/pull/") == true)
            {
                .githubPR
            } else {
                nil
            }

        var related: [RelatedRecord] = []
        var seenURLs = Set<String>()
        var detectedKinds = Set<RecordKind>()
        var artifactURLList: [String] = []
        if let originKind { detectedKinds.insert(originKind) }

        if let origin = task.origin, let kind = originKind {
            let sourceName = day.source(of: origin) ?? kind.label
            let originURL = links.first?.url
            if let originURL { seenURLs.insert(originURL) }
            related.append(
                RelatedRecord(
                    id: "origin:" + origin, kind: kind, title: sourceName, subtitle: "Source record", url: originURL))
        }

        func addArtifactURL(_ rawURL: String, path: String? = nil, page: SourcePage? = nil) {
            let trimmed = rawURL.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !trimmed.isEmpty, seenURLs.insert(trimmed).inserted else {
                if let kind = path.map({ RecordKind.classify(path: $0) }) { detectedKinds.insert(kind) }
                return
            }
            let artLinks = [SourceLink(id: "artifact", title: page?.name ?? "", label: "", url: trimmed)]
            let kind = RecordKind.classify(path: path, source: page?.name, links: artLinks)
            detectedKinds.insert(kind)
            artifactURLList.append(trimmed)
            let fallbackTitle = URL(string: trimmed).map(SourcePages.name(of:)) ?? kind.label
            let title = page?.name.isEmpty == false ? page!.name : fallbackTitle
            related.append(
                RelatedRecord(
                    id: "artifact:" + (path ?? trimmed),
                    kind: kind,
                    title: title,
                    subtitle: kind.label,
                    url: trimmed))
        }

        for path in task.artifacts {
            if let page = day.sources[path] {
                addArtifactURL(page.url, path: path, page: page)
            } else {
                let kind = RecordKind.classify(path: path)
                detectedKinds.insert(kind)
                related.append(
                    RelatedRecord(
                        id: "artifact:" + path,
                        kind: kind,
                        title: kind.label,
                        subtitle: "Linked artifact"))
            }
        }
        if let taskURL = task.url {
            addArtifactURL(taskURL)
        }
        for detailURL in Self.artifactURLs(in: task.details) {
            addArtifactURL(detailURL)
        }

        for step in openSteps(task).prefix(4) {
            related.append(
                RelatedRecord(
                    id: "step:" + step.id, kind: .task, title: step.name, subtitle: "Step", opens: .task(step.id)))
        }

        let taskSessions = sessions.filter { !$0.putAway && self.tasks(of: $0).contains { $0.id == task.id } }
        for session in taskSessions {
            let subtitle = [session.tool, session.host, session.state.rawValue].compactMap { $0 }.joined(separator: " · ")
            related.append(
                RelatedRecord(
                    id: "session:" + session.id,
                    kind: .agentRun,
                    title: session.name,
                    subtitle: subtitle.isEmpty ? "Coding session" : subtitle,
                    opens: nil,
                    url: session.url))
        }

        let subject = MossSubject.task(task.id)
        var ctx: [String] = []
        for path in [task.path] + [task.origin].compactMap({ $0 }) + task.artifacts where !ctx.contains(path) {
            ctx.append(path)
        }
        let artifactNote = artifactURLList.isEmpty ? "" : "\nLinked artifacts: " + artifactURLList.joined(separator: ", ")

        var actions: [RecordAction] = []
        var seenActions = Set<String>()
        func addAction(_ action: RecordAction) {
            if seenActions.insert(action.id).inserted { actions.append(action) }
        }

        let target = ActionTarget(title: task.name, subject: subject, context: ctx)
        if day.reachable {
            if originKind == .slack || originKind == .email {
                addAction(
                    target.run(
                        "draft-reply", "Draft reply", symbol: "arrowshape.turn.up.left", agent: .secretary,
                        prompt: "Draft a concise reply to resolve \"\(task.name)\" based on the linked thread.\(artifactNote)"))
                addAction(
                    target.run(
                        "summarize-context", "Summarize thread", symbol: "text.alignleft",
                        prompt: """
                            Summarize the thread for "\(task.name)". Read the current task at \(task.path), the source thread, and the specific linked
                            PR or issue. If the evidence shows the requested work is resolved, use propose to create a patch on this task for the owner
                            to review. Set only status to abandoned if the request is obsolete, or done if the requested work was completed.
                            Cite the resolving record and why it settles this exact request in the rationale. Reuse any pending equivalent proposal.
                            Leave the task unchanged until the owner accepts. If evidence is inconclusive, say what remains open.\(artifactNote)
                            """))
            }
            if detectedKinds.contains(.githubPR) {
                addAction(
                    target.run(
                        "review-pr", "Review PR (Architect)", symbol: "arrow.triangle.pull", agent: .architect,
                        prompt:
                            "Review the GitHub PR for task \"\(task.name)\": inspect the diff, check CI/tests, flag risks, and draft review feedback.\(artifactNote)"
                    ))
                addAction(
                    target.run(
                        "check-ci", "Check CI & diff", symbol: "checkmark.shield", agent: .architect,
                        prompt:
                            "Summarize the diff size, test/CI status, and existing review comments on the PR for \"\(task.name)\".\(artifactNote)"))
            }
            if detectedKinds.contains(.githubIssue) || detectedKinds.contains(.linearIssue) {
                addAction(
                    target.run(
                        "investigate-issue", "Investigate (Architect)", symbol: "magnifyingglass", agent: .architect,
                        prompt: "Investigate the linked issue for \"\(task.name)\" and outline a concrete implementation plan.\(artifactNote)"))
            }
            if detectedKinds.contains(.googleDoc) || detectedKinds.contains(.notionPage) {
                addAction(
                    target.run(
                        "summarize-doc", "Summarize doc", symbol: "doc.richtext",
                        prompt:
                            "Summarize the linked document for \"\(task.name)\", highlighting decisions, open questions, and what needs your input.\(artifactNote)"
                    ))
            }
            if actions.isEmpty {
                addAction(
                    target.run(
                        "break-steps", "Break into steps", symbol: "list.bullet.indent",
                        prompt: "Break \"\(task.name)\" into 3–5 concrete next steps and note any blockers or related context."))
                addAction(
                    target.run(
                        "research-context", "Gather context (Librarian)", symbol: "books.vertical", agent: .librarian,
                        prompt: "Search my notes, Slack, email, and docs for everything relevant to \"\(task.name)\"."))
            }
        }

        let canStartT3 = day.discovery.t3Start == true || day.discovery.actionFunctions?[TodayKinds.t3Start] != nil
        if canStartT3 && (task.isOpen || task.isProposed) {
            let projectArg = t3ProjectName(for: task)
            let promptArg =
                task.details?.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty == false
                ? "\(task.name)\n\n\(task.details!)"
                : task.name
            addAction(
                RecordAction(
                    id: "t3-start", title: "Start T3 session", symbol: "terminal",
                    kind: .command(.startT3Session(project: projectArg, prompt: promptArg, taskID: task.id, listID: task.list))))
        }

        if day.discovery.t3Send == true, let t3Session = taskSessions.first(where: { !$0.putAway && $0.resolvedThreadID != nil }),
            let threadID = t3Session.resolvedThreadID
        {
            addAction(
                RecordAction(
                    id: "t3-send:\(t3Session.id)", title: "Follow up in T3", symbol: "arrow.up.circle",
                    kind: .command(.sendT3Message(threadID: threadID, prompt: "Follow up on: \(task.name)", taskID: task.id, listID: task.list))))
        }

        let door =
            moss?.chat
            ?? ChatDoor(
                scope: subject.scope(on: day.today), agent: TodayKinds.assistant, thread: day.threads[subject.scope(on: day.today)]?.thread,
                name: task.name, sends: day.reachable, about: ctx)
        actions.append(.askMoss(door))
        return (originKind, actions, related)
    }

    func t3ProjectName(for list: ListItem?) -> String {
        let allowed =
            day.discovery.actionFunctions?[TodayKinds.t3Start]?.arguments
            .first(where: { $0.name == "project" })?.enumValues ?? []
        if let list {
            let root = projects.ancestors(of: list.id).last.flatMap(day.list) ?? list
            let candidates = [list.name, root.name]
            for name in candidates {
                if let matched = allowed.first(where: { $0.caseInsensitiveCompare(name) == .orderedSame }) {
                    return matched
                }
            }
            if allowed.isEmpty { return list.name }
        }
        return allowed.first ?? list?.name ?? "default"
    }

    func t3ProjectName(for task: TaskItem) -> String {
        t3ProjectName(for: task.list.flatMap(day.list))
    }
}
