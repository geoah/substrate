import Foundation
import SubstrateCore

// Record enrichment, live fallback related records, contextual actions
// (including subagent dispatch), and background agent run presentations.

extension DayEngine {
    // MARK: - Background agent runs

    /// All active and recent background agent exchanges, newest first,
    /// formatted for both inline record cards and the Island Activity Tray.
    var agentRuns: [AgentRunPresentation] {
        day.exchanges.filter { !$0.actionTitle.isEmpty }.sorted { $0.at > $1.at }.map { ex in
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
            run.stoppedByOwner = ex.stoppedByOwner
            return run
        }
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

        if day.reachable {
            switch subtype {
            case .oneOnOne:
                if !over {
                    actions.append(
                        RecordAction(
                            id: "prep-1on1", title: "Prep 1:1", symbol: "sparkles",
                            kind: .backgroundRun(
                                agent: TodayKinds.assistant, agentName: "Moss", title: meeting.title, subject: subject,
                                prompt:
                                    "Prepare me for my 1:1 \"\(meeting.title)\" with \(firstOther ?? "them"): open tasks between us, recent Slack/email threads, and 3 concrete talking points.",
                                context: contactContext)))
                }
                actions.append(
                    RecordAction(
                        id: "open-with", title: "Open items with \(firstOther ?? "them")", symbol: "checklist",
                        kind: .backgroundRun(
                            agent: TodayKinds.assistant, agentName: "Moss", title: meeting.title, subject: subject,
                            prompt: "List all open tasks, PRs, and unanswered threads between me and \(firstOther ?? attendeeNames.joined(separator: ", ")).",
                            context: contactContext)))
            case .interview:
                actions.append(
                    RecordAction(
                        id: "prep-interview", title: "Prep interview brief", symbol: "person.text.rectangle",
                        kind: .backgroundRun(
                            agent: TodayKinds.assistant, agentName: "Moss", title: meeting.title, subject: subject,
                            prompt:
                                "Prepare an interview brief for \"\(meeting.title)\": summarize any candidate context, resume/notes, role focus areas, and suggest 4 high-signal questions.",
                            context: contactContext)))
                actions.append(
                    RecordAction(
                        id: "draft-scorecard", title: "Draft rubric", symbol: "list.bullet.clipboard",
                        kind: .backgroundRun(
                            agent: TodayKinds.secretary, agentName: "Secretary", title: meeting.title, subject: subject,
                            prompt: "Draft a concise interview evaluation rubric and note-taking template for \"\(meeting.title)\".",
                            context: contactContext)))
            case .external:
                actions.append(
                    RecordAction(
                        id: "external-brief", title: "Attendee & org brief", symbol: "globe",
                        kind: .backgroundRun(
                            agent: TodayKinds.librarian, agentName: "Librarian", title: meeting.title, subject: subject,
                            prompt:
                                "Brief me on the external attendees (\(attendeeNames.joined(separator: ", "))) for \"\(meeting.title)\": recent emails, shared docs, and open commitments.",
                            context: contactContext)))
                if !over {
                    actions.append(
                        RecordAction(
                            id: "prep-3lines", title: "Prep in 3 lines", symbol: "sparkles",
                            kind: .backgroundRun(
                                agent: TodayKinds.assistant, agentName: "Moss", title: meeting.title, subject: subject,
                                prompt: "Prepare me for \"\(meeting.title)\" in 3 concise bullet points.", context: contactContext)))
                }
            case .standup, .team:
                if !over {
                    actions.append(
                        RecordAction(
                            id: "prep-3lines", title: "Prep in 3 lines", symbol: "sparkles",
                            kind: .backgroundRun(
                                agent: TodayKinds.assistant, agentName: "Moss", title: meeting.title, subject: subject,
                                prompt:
                                    "Prepare me for \"\(meeting.title)\" in 3 concise bullet points: what moved since last time and what I should raise.",
                                context: contactContext)))
                }
                actions.append(
                    RecordAction(
                        id: "summarize-blockers", title: "Check blockers", symbol: "exclamationmark.triangle",
                        kind: .backgroundRun(
                            agent: TodayKinds.assistant, agentName: "Moss", title: meeting.title, subject: subject,
                            prompt: "Check recent Slack/Linear/GitHub activity for any blockers relevant to \"\(meeting.title)\".",
                            context: contactContext)))
            case .focus:
                actions.append(
                    RecordAction(
                        id: "suggest-focus", title: "Pick best task", symbol: "target",
                        kind: .backgroundRun(
                            agent: TodayKinds.assistant, agentName: "Moss", title: meeting.title, subject: subject,
                            prompt: "Which single highest-leverage open task should I tackle during \"\(meeting.title)\"?", context: [])))
            }
        }

        if let door = moss?.chat {
            actions.append(RecordAction(id: "ask-moss", title: "Ask Moss", symbol: "bubble.left.and.sparkles", kind: .askMoss(door)))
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

        if day.reachable {
            switch kind {
            case .githubPR:
                actions.append(
                    RecordAction(
                        id: "review-pr", title: "Review PR (Architect)", symbol: "arrow.triangle.pull",
                        kind: .backgroundRun(
                            agent: TodayKinds.architect, agentName: "Architect", title: shortTitle, subject: subject,
                            prompt:
                                "\(lead)\n\nReview this pull request: summarize the change, check for risks/regressions, and list concrete review comments.",
                            context: ctx)))
                actions.append(
                    RecordAction(
                        id: "summarize-pr", title: "Summarize changes", symbol: "text.alignleft",
                        kind: .backgroundRun(
                            agent: TodayKinds.assistant, agentName: "Moss", title: shortTitle, subject: subject,
                            prompt: "\(lead)\n\nSummarize what changed and whether it needs my attention.", context: ctx)))
            case .githubIssue, .linearIssue:
                actions.append(
                    RecordAction(
                        id: "investigate-issue", title: "Investigate (Architect)", symbol: "magnifyingglass",
                        kind: .backgroundRun(
                            agent: TodayKinds.architect, agentName: "Architect", title: shortTitle, subject: subject,
                            prompt: "\(lead)\n\nInvestigate this issue, identify root cause or open questions, and suggest next steps.", context: ctx)))
            case .slack, .email:
                actions.append(
                    RecordAction(
                        id: "summarize-thread", title: "Summarize thread", symbol: "text.alignleft",
                        kind: .backgroundRun(
                            agent: TodayKinds.assistant, agentName: "Moss", title: shortTitle, subject: subject,
                            prompt: "\(lead)\n\nSummarize the full thread, decisions made, and whether anything is waiting on me.", context: ctx)))
                actions.append(
                    RecordAction(
                        id: "draft-reply", title: "Draft reply", symbol: "arrowshape.turn.up.left",
                        kind: .backgroundRun(
                            agent: TodayKinds.secretary, agentName: "Secretary", title: shortTitle, subject: subject,
                            prompt: "\(lead)\n\nDraft a concise, ready-to-send reply for me to review.", context: ctx)))
            case .episode, .summary, .notionPage, .calendarEvent, .task, .suggestedTask, .routine, .agentRun, .record:
                actions.append(
                    RecordAction(
                        id: "extract-actions", title: "Extract action items", symbol: "checklist",
                        kind: .backgroundRun(
                            agent: TodayKinds.assistant, agentName: "Moss", title: shortTitle, subject: subject,
                            prompt: "\(lead)\n\nExtract any concrete action items or follow-ups for me from this.", context: ctx)))
            }
        }

        let door = ChatDoor(scope: "update:" + id, agent: TodayKinds.assistant, name: shortTitle, sends: day.reachable, about: ctx, lead: lead)
        actions.append(RecordAction(id: "ask-moss", title: "Ask Moss", symbol: "bubble.left.and.sparkles", kind: .askMoss(door)))
        return (kind, actions)
    }

    // MARK: - Task enrichment (origin kind + contextual actions)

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
        if let origin = task.origin, let kind = originKind {
            let sourceName = day.source(of: origin) ?? kind.label
            related.append(
                RelatedRecord(
                    id: "origin:" + origin, kind: kind, title: sourceName, subtitle: "Source record", url: links.first?.url))
        }
        for step in openSteps(task).prefix(4) {
            related.append(
                RelatedRecord(
                    id: "step:" + step.id, kind: .task, title: step.name, subtitle: "Step", opens: .task(step.id)))
        }

        let subject = MossSubject.task(task.id)
        let ctx = [task.path, task.origin].compactMap { $0 }
        var actions: [RecordAction] = []

        if day.reachable {
            switch originKind {
            case .githubPR:
                actions.append(
                    RecordAction(
                        id: "review-pr", title: "Review PR (Architect)", symbol: "arrow.triangle.pull",
                        kind: .backgroundRun(
                            agent: TodayKinds.architect, agentName: "Architect", title: task.name, subject: subject,
                            prompt:
                                "Review the GitHub PR for task \"\(task.name)\": inspect the diff, check CI/tests, flag risks, and draft review feedback.",
                            context: ctx)))
                actions.append(
                    RecordAction(
                        id: "check-ci", title: "Check CI & diff", symbol: "checkmark.shield",
                        kind: .backgroundRun(
                            agent: TodayKinds.architect, agentName: "Architect", title: task.name, subject: subject,
                            prompt: "Summarize the diff size, test/CI status, and existing review comments on the PR for \"\(task.name)\".",
                            context: ctx)))
            case .slack, .email:
                actions.append(
                    RecordAction(
                        id: "draft-reply", title: "Draft reply", symbol: "arrowshape.turn.up.left",
                        kind: .backgroundRun(
                            agent: TodayKinds.secretary, agentName: "Secretary", title: task.name, subject: subject,
                            prompt: "Draft a concise reply to resolve \"\(task.name)\" based on the linked thread.", context: ctx)))
                actions.append(
                    RecordAction(
                        id: "summarize-context", title: "Summarize thread", symbol: "text.alignleft",
                        kind: .backgroundRun(
                            agent: TodayKinds.assistant, agentName: "Moss", title: task.name, subject: subject,
                            prompt: "Summarize the latest messages in the thread for \"\(task.name)\" and whether it's still waiting on me.",
                            context: ctx)))
            case .githubIssue, .linearIssue:
                actions.append(
                    RecordAction(
                        id: "investigate-issue", title: "Investigate (Architect)", symbol: "magnifyingglass",
                        kind: .backgroundRun(
                            agent: TodayKinds.architect, agentName: "Architect", title: task.name, subject: subject,
                            prompt: "Investigate the linked issue for \"\(task.name)\" and outline a concrete implementation plan.", context: ctx)))
            default:
                actions.append(
                    RecordAction(
                        id: "break-steps", title: "Break into steps", symbol: "list.bullet.indent",
                        kind: .backgroundRun(
                            agent: TodayKinds.assistant, agentName: "Moss", title: task.name, subject: subject,
                            prompt: "Break \"\(task.name)\" into 3–5 concrete next steps and note any blockers or related context.", context: ctx)))
                actions.append(
                    RecordAction(
                        id: "research-context", title: "Gather context (Librarian)", symbol: "books.vertical",
                        kind: .backgroundRun(
                            agent: TodayKinds.librarian, agentName: "Librarian", title: task.name, subject: subject,
                            prompt: "Search my notes, Slack, email, and docs for everything relevant to \"\(task.name)\".", context: ctx)))
            }
        }

        let door =
            moss?.chat
            ?? ChatDoor(
                scope: subject.scope(on: day.today), agent: TodayKinds.assistant, thread: day.threads[subject.scope(on: day.today)]?.thread,
                name: task.name, sends: day.reachable, about: ctx)
        actions.append(RecordAction(id: "ask-moss", title: "Ask Moss", symbol: "bubble.left.and.sparkles", kind: .askMoss(door)))
        return (originKind, actions, related)
    }
}
