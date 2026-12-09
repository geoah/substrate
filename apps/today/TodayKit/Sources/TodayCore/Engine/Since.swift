import Foundation
import SubstrateCore

// Updates: everything that came in since the owner stopped the day before,
// by project, read from the digests. One rule says what of it is new
// (`isNew`); the day draws at most three projects that hold something new,
// and the page behind the part's door holds them all.

extension DayEngine {
    /// The first look of the day.
    var wokeAt: Date { day.notes.wokeAt ?? now }
    /// When the owner stopped the day before, by their last look of it:
    /// what came in after it is what Updates holds.
    var stoppedAt: Date { day.notes.nightFrom ?? day.startOfToday.addingTimeInterval(-8 * 3600) }

    func name(of key: String) -> String { day.list(key)?.name ?? "On no project" }

    /// What came in on a project since the owner stopped, the newest first.
    func updateItems(_ digest: Digest) -> [Digest.Item] { digest.items.filter { $0.at > stoppedAt && $0.at <= now } }

    /// When the night was read today.
    var nightReadAt: Date? {
        guard let read = day.preference.nightReadAt, read >= day.startOfToday else { return nil }
        return read
    }

    /// The one rule for what is new. An item is new while it is later than
    /// its project's mark (`today/reviewmark`, which "Got it" moves). What
    /// came in before today's first look, or at that very moment, is new
    /// only while the night is not read either (`nightReadAt`, which "Got
    /// it, all read" sets, with every project's mark). Opening a row marks
    /// nothing.
    func isNew(_ item: Digest.Item, in digest: Digest) -> Bool {
        if let mark = day.marks[digest.key], item.at <= mark { return false }
        return item.at > wokeAt || nightReadAt == nil
    }

    /// Whether something from before today's first look is unread, by the
    /// one rule: the ground is the planning one while it is.
    var nightWaits: Bool {
        day.digests.contains { digest in updateItems(digest).contains { $0.at <= wokeAt && isNew($0, in: digest) } }
    }

    /// What a digest's item was written from: the first record it names,
    /// which is its thread's opener. Its links and its source are that
    /// record's.
    func origin(_ item: Digest.Item) -> String? { item.sources.first }

    func line(_ item: Digest.Item, id: String) -> TimelineLine {
        TimelineLine(id: id, time: clock(item.at), text: item.text, links: day.links(for: origin(item)))
    }

    // MARK: A project's updates

    /// One project's updates as the rules read them, before they are a row.
    struct ProjectUpdates {
        /// The project's id, or `TodayKinds.unfiled`.
        var key: String
        /// Nil where the project holds only something marked urgent.
        var digest: Digest?
        /// Everything that came in since the owner stopped, the newest first.
        var items: [Digest.Item] = []
        /// The new ones of them (`isNew`), the newest first.
        var fresh: [Digest.Item] = []
        /// What is marked urgent on the project and waits.
        var urgent: [TaskItem] = []
        /// It may be the owner's to take, and that is not answered.
        var mine = false
        /// The project's place among the priorities; unflagged last.
        var flagged = Int.max
        /// When what its row leads with happened.
        var newest = Date.distantPast

        /// Whether the day draws its row: it holds something new, or
        /// something marked urgent that waits.
        var stands: Bool { !fresh.isEmpty || !urgent.isEmpty }
    }

    /// When something marked urgent that waits is said to have happened:
    /// when the assistant held it back, else when it was marked.
    func heldSince(_ task: TaskItem) -> Date { task.heldAt ?? task.updatedAt }

    /// Every project that holds something since the owner stopped, or
    /// something marked urgent that waits, in the one order they are drawn
    /// in: a project with something urgent that waits; the ones that may
    /// be the owner's, are not answered and hold something new; then what
    /// holds something new before what is read; and within each the
    /// flagged projects in flag order, then the rest, the newest first.
    var projectUpdates: [ProjectUpdates] {
        var byKey: [String: ProjectUpdates] = [:]
        var keys: [String] = []
        for digest in day.digests {
            let items = updateItems(digest)
            guard !items.isEmpty else { continue }
            let fresh = items.filter { isNew($0, in: digest) }
            byKey[digest.key] = ProjectUpdates(
                key: digest.key, digest: digest, items: items, fresh: fresh, mine: digest.needsOwner && day.notes.night[digest.key] == nil,
                newest: (fresh.first ?? items[0]).at)
            keys.append(digest.key)
        }
        // What is marked urgent and waits stands in its project's row, whether or not anything came in on it.
        for task in waitingUrgent.sorted(by: { (heldSince($0), $0.id) > (heldSince($1), $1.id) }) {
            let key = day.list(task.list)?.id ?? TodayKinds.unfiled
            if byKey[key] == nil { keys.append(key) }
            var project = byKey[key] ?? ProjectUpdates(key: key)
            project.urgent.append(task)
            project.newest = max(project.newest, heldSince(task))
            byKey[key] = project
        }
        let places = Dictionary(priorities.enumerated().map { ($1.id, $0) }, uniquingKeysWith: { first, _ in first })
        return keys.compactMap { key -> ProjectUpdates? in
            guard var project = byKey[key] else { return nil }
            project.flagged = places[key] ?? Int.max
            return project
        }.sorted { DayEngine.order($0) < DayEngine.order($1) }
    }

    /// Where a project's updates stand among the others (`projectUpdates`).
    static func order(_ project: ProjectUpdates) -> (Int, Int, Int, Int, TimeInterval, String) {
        (
            project.urgent.isEmpty ? 1 : 0, project.mine && !project.fresh.isEmpty ? 0 : 1, project.fresh.isEmpty ? 1 : 0, project.flagged,
            -project.newest.timeIntervalSince1970, project.key
        )
    }

    /// The item of its digest a project's row leads with: its newest new
    /// one, and its newest since the owner stopped where none is new. The
    /// closed row shows it, except where something marked urgent waits in
    /// the row and is shown first.
    func leading(_ digest: Digest) -> Digest.Item? {
        let items = updateItems(digest)
        return items.first { isNew($0, in: digest) } ?? items.first
    }

    /// The item a digest's question is about, where the reason it gives is
    /// one of the project's items in that item's own words (the same
    /// words, whatever their case and marks): the newest such item that
    /// has happened, new or read, since the owner stopped or before. Nil
    /// where the reason is a sentence of its own, a question or a
    /// statement that is no item's words, and where the digest asks
    /// nothing.
    func asked(_ digest: Digest) -> Digest.Item? {
        guard digest.needsOwner, let reason = digest.needsOwnerReason else { return nil }
        return digest.items.first { $0.at <= now && DayEngine.sameWords(reason, $0.text) }
    }

    /// The item "Take it" makes a task of: the one the digest's reason
    /// names, and the one the row leads with where it names none and the
    /// decision is the project's.
    func takes(_ digest: Digest) -> Digest.Item? { asked(digest) ?? leading(digest) }

    /// The item a "Take it" made a task of today, where it did: the task
    /// is among what was added today, on the digest's project, and named
    /// as the item reads. The option's line goes on naming that item when
    /// a newer one leads the row.
    func taken(_ digest: Digest) -> Digest.Item? {
        guard day.notes.night[digest.key] == "take" else { return nil }
        let added = Set(day.notes.added)
        let names = Set(day.tasks.filter { added.contains($0.id) && (day.list($0.list)?.id ?? TodayKinds.unfiled) == digest.key }.map(\.name))
        return digest.items.first { names.contains(DayEngine.taskName(of: $0)) }
    }

    /// What a task made of an item is named: the item's words, to a length
    /// a name holds.
    static func taskName(of item: Digest.Item) -> String { String(item.text.prefix(140)) }

    /// When a row's first item happened, as its closed row says it before
    /// the item's words: its clock time, after its date where it is of an
    /// earlier day.
    func when(_ at: Date) -> String { isToday(at) ? clock(at) : dateTime(at) }

    /// How many things an opened row of updates lists: the rest of what it
    /// holds is behind one line, "9 earlier".
    static let updatesListed = 3

    /// One project's updates as a row. It holds what is marked urgent on
    /// the project and waits, and then the project's new items and nothing
    /// else. Opened, it lists the first three of them (`updatesListed`;
    /// every urgent thing that waits, where those are more), and the rest
    /// are its `earlier` ones. The one item a decision is about (`asked`)
    /// is listed with its options whatever its place: after the three
    /// where it is not one of them, read where it is read or older than
    /// what the row holds, and never a second time among the earlier ones.
    /// - Parameter whole: on the page, where a row with nothing new is
    ///   listed too: it opens to all that came in on it since the owner
    ///   stopped, read. The day draws no such row, and one that stands
    ///   there for something urgent alone opens to that alone.
    func updateRow(_ project: ProjectUpdates, whole: Bool = false) -> UpdateRow {
        let list = day.list(project.key)
        let shown = project.fresh.isEmpty && whole ? project.items : project.fresh
        var entries: [(at: Date, item: UpdateItem)] = []
        // What is marked urgent and waits is first in its project's row.
        for task in project.urgent {
            entries.append(
                (
                    heldSince(task),
                    UpdateItem(
                        id: "urgent-" + task.id, time: clock(heldSince(task)), text: task.name + ".",
                        source: task.heldReason.map { "Moss thinks it can wait. \($0)" } ?? "Nobody has checked it yet.", pill: .urgent,
                        marked: markedBlock(task, reasonSaid: task.heldReason != nil), recordPath: task.path, recordKind: .task, at: heldSince(task))
                ))
        }
        // An item is named by when it happened, so one that arrives moves the others and none changes its name.
        var named: Set<String> = []
        func entry(_ item: Digest.Item, read: Bool) -> (at: Date, item: UpdateItem) {
            var id = "\(project.key)-\(Int(item.at.timeIntervalSince1970))"
            while !named.insert(id).inserted { id += "+" }
            let originPath = origin(item)
            let sourceText = day.source(of: originPath).map { $0 + "." }
            let links = day.links(for: originPath)
            let enriched = updateEnrichment(
                item, id: id, projectName: name(of: project.key), originPath: originPath, source: sourceText, links: links)
            return (
                item.at,
                UpdateItem(
                    id: id, time: clock(item.at), text: item.text, source: sourceText,
                    // The button under it is named for where it goes, as every link is.
                    read: read, links: links, recordPath: originPath, recordKind: enriched.kind, actions: enriched.actions, at: item.at)
            )
        }
        // Whose they are is asked where the row lists something that came in, and of the item the digest's reason names.
        let asks = project.digest.flatMap { $0.needsOwner && !shown.isEmpty ? $0 : nil }
        let about = asks.flatMap(asked)
        var under: String?
        for item in shown {
            let made = entry(item, read: project.fresh.isEmpty)
            if item == about { under = under ?? made.item.id }
            entries.append(made)
        }
        // An opened row is short: it lists three, what is marked urgent and waits among them, and the rest are
        // earlier. Something marked urgent is never one of the earlier ones.
        let limit = max(DayEngine.updatesListed, project.urgent.count)
        var listed = Array(entries.prefix(limit))
        var earlier = Array(entries.dropFirst(limit))
        // The item a decision is about is listed with its options whatever its place, so the options have their
        // item over them: after the three where it is not one of them, and then no longer among the earlier
        // ones. Where it is read, or older than what the row holds, it is dimmed.
        if let about {
            if let index = earlier.firstIndex(where: { $0.item.id == under }) {
                listed.append(earlier.remove(at: index))
            } else if under == nil {
                let made = entry(about, read: true)
                under = made.item.id
                listed.append(made)
            }
        }
        // The day is said wherever it changes down the list, which starts at today: the earlier ones follow
        // what is listed.
        var last = day.startOfToday
        func said(_ entry: (at: Date, item: UpdateItem)) -> UpdateItem {
            var item = entry.item
            let start = calendar.startOfDay(for: entry.at)
            if start != last { item.day = dated(entry.at) }
            last = start
            return item
        }
        let items = listed.map(said)
        let before = earlier.map(said)
        var decision: UpdateDecision?
        if let digest = asks, let lead = shown.first {
            let chosen = day.notes.night[project.key]
            // The task is, or was, made of one item: the option's line names that one.
            let subject = taken(digest) ?? about ?? lead
            decision = UpdateDecision(
                // Where the reason is an item's own sentence the decision is that item's: its options stand
                // under it, wherever it stands in the list, and the sentence is not said a second time. Where
                // it is a sentence of its own the decision is the project's: under no item, after them all,
                // with the reason said over its options.
                under: under, question: about == nil ? digest.needsOwnerReason ?? "This may be yours." : nil,
                options: OptionList(
                    .round,
                    [
                        OptionRow(
                            id: "take", name: "Take it", line: "A task on \(list?.name ?? "no project"): \(subject.text)",
                            selected: chosen == "take", command: .answerNight(project: project.key, option: "take")),
                        OptionRow(
                            id: "no", name: "Not mine", line: "Nothing is made. It stays in the timeline as what happened.", selected: chosen == "no",
                            command: .answerNight(project: project.key, option: "no")),
                    ]), chosen: chosen == nil ? nil : "Chosen.")
        }
        // The one small thing its name's line ends with.
        let end: UpdateRow.End? =
            if !project.urgent.isEmpty {
                .pill(.urgent)
            } else if project.mine {
                .pill(Pill(.caution, "Yours?"))
            } else if project.fresh.count > 1 {
                .count("\(project.fresh.count) new")
            } else {
                nil
            }
        return UpdateRow(
            id: project.key, tile: list.map { tile($0) }, name: name(of: project.key), stripe: Stripe(list?.flag), end: end,
            when: when(entries.first?.at ?? now), read: !project.stands, items: items, earlier: before, decision: decision,
            gotIt: project.fresh.isEmpty ? nil : ButtonPresentation("Got it", role: .primary, command: .gotIt(project: project.key)),
            open: list.map { ButtonPresentation("Open the project", role: .quiet, opens: .project($0.id)) })
    }

    // MARK: The part of the day, and its page

    /// How many rows of updates the day draws: the rest are on the page.
    static let updatesShown = 3

    /// How many items are new, on every project: what the part's door counts.
    func newCount(_ projects: [ProjectUpdates]) -> Int { projects.map(\.fresh.count).reduce(0, +) }

    /// Updates as a part of the day: its head, whose door counts the new
    /// items and opens the page of every update, over at most three rows,
    /// only projects that hold something new or something marked urgent
    /// that waits. With nothing new it is its head alone. Nil where
    /// nothing came in since the owner stopped and nothing marked urgent
    /// waits.
    var updates: UpdatesPresentation? {
        let projects = projectUpdates
        guard !projects.isEmpty else { return nil }
        let new = newCount(projects)
        return UpdatesPresentation(
            door: ButtonPresentation(new > 0 ? Words.counted(DayEngine.allUpdates, new) : DayEngine.allUpdates, role: .quiet, opens: .updates),
            rows: projects.filter(\.stands).prefix(DayEngine.updatesShown).map { updateRow($0) })
    }

    /// The door of the part's head, before its count.
    static let allUpdates = "All updates"

    /// The page behind the part's door: everything since the owner
    /// stopped, one row a project, in three groups, alongside each
    /// project's living status brief and open items.
    var updatesPage: UpdatesPage {
        updatesPage(tasks: nil)
    }

    func updatesPage(tasks: OpenTasksPage?) -> UpdatesPage {
        let projects = projectUpdates
        let mine = projects.filter(\.mine)
        let flagged = projects.filter { !$0.mine && $0.flagged != Int.max }
        let rest = projects.filter { !$0.mine && $0.flagged == Int.max }
        var groups: [UpdatesPage.Group] = []
        for (id, label, held) in [("mine", "Yours to decide", mine), ("priorities", "On your priorities", flagged), ("rest", "The rest", rest)]
        where !held.isEmpty {
            groups.append(UpdatesPage.Group(id: id, label: label, rows: held.map { updateRow($0, whole: true) }))
        }
        let count = projects.map(\.items.count).reduce(0, +)
        let new = newCount(projects)
        let quiet = priorities.filter { list in !projects.contains { $0.key == list.id } }
        let stale = day.stale.first.map { source in
            StaleNote("\(source.name) has not synced" + (source.since.map { " since \(dated($0))" } ?? "") + ".")
        }
        let built = updateProjectStatusesWithUnfiled(tasks: tasks, groups: groups)
        return UpdatesPage(
            coverage: "Since \(dateTime(stoppedAt)).", stale: stale, groups: groups, projectStatuses: built.statuses,
            emergentBrief: emergentBrief(), unfiledProposals: built.unfiledProposals,
            quiet: quiet.isEmpty || count == 0 ? nil : "\(Words.num(quiet.count)) had nothing: \(Words.list(quiet.map(\.name))).",
            gotIt: new > 0 ? ButtonPresentation("Got it, all read", role: .primary, wide: true, command: .readUpdates) : nil,
            read: new > 0 ? nil : nightReadAt.map { "Read at \(clock($0))." }, empty: projects.isEmpty ? "Nothing came in since you stopped." : nil)
    }

    /// Living briefs, deltas (PRs, active threads, T3/agent sessions, activity feed, ready attachments),
    /// and proposals (suggested tasks & patch suggestions) grouped per project without duplicating open tasks.
    func updateProjectStatuses(tasks: OpenTasksPage? = nil, groups: [UpdatesPage.Group] = []) -> [UpdatesPage.ProjectStatus] {
        updateProjectStatusesWithUnfiled(tasks: tasks, groups: groups).statuses
    }

    private func updateProjectStatusesWithUnfiled(
        tasks: OpenTasksPage? = nil,
        groups: [UpdatesPage.Group] = []
    ) -> (statuses: [UpdatesPage.ProjectStatus], unfiledProposals: [UpdatesPage.ProjectStatus.Proposal]) {
        let tasksPage = tasks ?? openTasksPage
        let tasksByKey = Dictionary(
            tasksPage.everything.map { (IslandProjectOption.key($0.id), $0.rows) },
            uniquingKeysWith: { first, second in first + second }
        )

        var sessionsByKey: [String: [AgentSession]] = [:]
        let activeSessions =
            sessions
            .filter { !$0.putAway && $0.state != .finished }
            .sorted { ($0.lastActive ?? .distantPast, $0.id) > ($1.lastActive ?? .distantPast, $1.id) }
        for session in activeSessions {
            let key: String =
                if let chip = sessionProject(session) {
                    IslandProjectOption.key(chip.id)
                } else if let rawList = session.list, let list = day.list(rawList) {
                    list.id
                } else {
                    TodayKinds.unfiled
                }
            sessionsByKey[key, default: []].append(session)
        }

        var feedByKey: [String: [UpdateItem]] = [:]
        for group in groups {
            for row in group.rows {
                let key = row.id == TodayKinds.unfiled || row.id == OpenTasksPage.noProject ? TodayKinds.unfiled : row.id
                feedByKey[key, default: []].append(contentsOf: row.items)
            }
        }

        var attachmentsByKey: [String: [ContextAttachment]] = [:]
        for attachment in day.attachments where attachment.status == .ready {
            guard let target = attachment.target, let ref = RecordReference(path: target) else { continue }
            if ref.kind == TodayKinds.list, let list = day.list(ref.recordID) {
                attachmentsByKey[list.id, default: []].append(attachment)
            } else if ref.kind == TodayKinds.task, let task = day.task(ref.recordID) {
                let key = task.list.flatMap { day.list($0)?.id } ?? TodayKinds.unfiled
                attachmentsByKey[key, default: []].append(attachment)
            }
        }

        var patchProposalsByKey: [String: [UpdatesPage.ProjectStatus.Proposal]] = [:]
        for suggestion in day.suggestions.filter(isActionableSuggestion).sorted(by: { $0.id < $1.id }) {
            let approval = patchPresentation(suggestion)
            guard case let .patch(id, _, targetPath, targetTitle, summary, rationale, _, accept, reject) = approval,
                let ref = RecordReference(path: targetPath)
            else { continue }
            let projectKey: String
            let originKind: RecordKind?
            if ref.kind == TodayKinds.list {
                projectKey = day.list(ref.recordID)?.id ?? TodayKinds.unfiled
                originKind = nil
            } else if ref.kind == TodayKinds.task, let task = day.task(ref.recordID) {
                projectKey = task.list.flatMap { day.list($0)?.id } ?? TodayKinds.unfiled
                originKind = taskEnrichment(task).originKind
            } else {
                projectKey = TodayKinds.unfiled
                originKind = nil
            }
            let detail = [summary, rationale].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
            patchProposalsByKey[projectKey, default: []].append(
                UpdatesPage.ProjectStatus.Proposal(
                    id: "patch:" + id,
                    kind: .patchRequest,
                    title: targetTitle,
                    subtitle: detail.isEmpty ? nil : detail,
                    badge: summary,
                    recordPath: targetPath,
                    projectID: projectKey == TodayKinds.unfiled ? nil : projectKey,
                    originKind: originKind,
                    patchApproval: approval,
                    primaryAction: accept,
                    secondaryAction: reject
                )
            )
        }

        func suggestedProposal(from row: OpenTasksPage.Row, projectID: String?) -> UpdatesPage.ProjectStatus.Proposal {
            let buttons = OpenTasksPage.Row.suggestedButtons(taskID: row.id, title: row.title)
            return UpdatesPage.ProjectStatus.Proposal(
                id: "suggested:" + row.id,
                kind: .suggestedTask,
                title: row.title,
                subtitle: row.line ?? day.task(row.id)?.details,
                badge: "Suggested",
                recordPath: "\(TodayKinds.task)/\(row.id)",
                projectID: projectID,
                originKind: row.originKind,
                suggestedTask: row,
                primaryAction: buttons.keep,
                secondaryAction: buttons.dismiss
            )
        }

        func makeDeltas(
            openPRs: [ProjectBrief.LinkedPR],
            activeThreads: [ProjectBrief.LinkedThread],
            projectSessions: [AgentSession],
            briefSessions: [ProjectBrief.LinkedSessionRef],
            feedItems: [UpdateItem],
            readyAttachments: [ContextAttachment]
        ) -> [UpdatesPage.ProjectStatus.Delta] {
            var items: [UpdatesPage.ProjectStatus.Delta] = []
            for pr in openPRs {
                let meta = [pr.repo, pr.number.map { "#\($0)" }, pr.author, pr.checks, pr.reviewState]
                    .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
                items.append(
                    UpdatesPage.ProjectStatus.Delta(
                        id: "pr:\(pr.id)", kind: .pr, title: pr.title,
                        subtitle: meta.isEmpty ? nil : meta, badge: pr.state,
                        url: pr.url, recordPath: pr.path, waitingOnMe: pr.reviewState == "review_required",
                        pr: pr
                    )
                )
            }
            for thread in activeThreads {
                let meta = [thread.channel, thread.author, thread.summary]
                    .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
                items.append(
                    UpdatesPage.ProjectStatus.Delta(
                        id: "thread:\(thread.id)", kind: .thread, title: thread.title,
                        subtitle: meta.isEmpty ? nil : meta,
                        badge: thread.waitingOnMe ? "Waiting on you" : nil,
                        url: thread.url, waitingOnMe: thread.waitingOnMe,
                        thread: thread
                    )
                )
            }
            for session in projectSessions {
                let meta = [session.tool, session.host, session.question ?? session.lastLine]
                    .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
                items.append(
                    UpdatesPage.ProjectStatus.Delta(
                        id: "session:\(session.id)", kind: .session, title: session.name,
                        subtitle: meta.isEmpty ? nil : meta, badge: session.state.rawValue.capitalized,
                        timestamp: session.lastActive, url: session.url, recordPath: session.path,
                        waitingOnMe: session.needsOwner, session: session
                    )
                )
            }
            let seenSessionIDs = Set(projectSessions.map(\.id))
            for briefSession in briefSessions where !seenSessionIDs.contains(briefSession.id) {
                let meta = [briefSession.tool, briefSession.host, briefSession.lastLine]
                    .compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
                items.append(
                    UpdatesPage.ProjectStatus.Delta(
                        id: "briefsession:\(briefSession.id)", kind: .briefSession, title: briefSession.title,
                        subtitle: meta.isEmpty ? nil : meta, badge: briefSession.state?.capitalized,
                        url: briefSession.url, briefSession: briefSession
                    )
                )
            }
            for feedItem in feedItems {
                let meta = [feedItem.source, feedItem.day ?? feedItem.time].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
                items.append(
                    UpdatesPage.ProjectStatus.Delta(
                        id: "feed:\(feedItem.id)", kind: .activity, title: feedItem.text,
                        subtitle: meta.isEmpty ? nil : meta, timestamp: feedItem.at,
                        url: feedItem.links.first?.url, recordPath: feedItem.recordPath,
                        feedItem: feedItem
                    )
                )
            }
            for attachment in readyAttachments {
                items.append(
                    UpdatesPage.ProjectStatus.Delta(
                        id: "attachment:\(attachment.id)", kind: .attachment, title: attachment.title,
                        subtitle: attachment.summary, badge: attachment.badge ?? "Prepped",
                        timestamp: attachment.updatedAt, url: attachment.links.first?.url, recordPath: attachment.target,
                        attachment: attachment
                    )
                )
            }
            return items
        }

        let hasBriefAddon = !(day.discovery.projectBriefKind ?? "").isEmpty

        func status(for list: ListItem) -> UpdatesPage.ProjectStatus? {
            let brief = day.projectBrief(for: list.id)
            let openPRs = brief?.openPRs ?? []
            let activeThreads = brief?.activeThreads ?? []
            let projectSessions = sessionsByKey[list.id] ?? []
            let briefSessions = brief?.sessions ?? []
            let feedItems = feedByKey[list.id] ?? []
            let readyAttachments = attachmentsByKey[list.id] ?? []
            let allTaskRows = tasksByKey[list.id] ?? []
            let regularOpenRows = allTaskRows.filter { !$0.suggested }
            let suggestedProposals = allTaskRows.filter(\.suggested).map { suggestedProposal(from: $0, projectID: list.id) }
            let proposals = suggestedProposals + (patchProposalsByKey[list.id] ?? [])
            let deltas = makeDeltas(
                openPRs: openPRs, activeThreads: activeThreads,
                projectSessions: projectSessions, briefSessions: briefSessions,
                feedItems: feedItems, readyAttachments: readyAttachments)
            guard brief != nil || !deltas.isEmpty || !proposals.isEmpty else {
                return nil
            }
            let ancestors = self.projects.ancestors(of: list.id).reversed().compactMap { day.list($0)?.name }
            let path = ancestors.isEmpty ? nil : ancestors.joined(separator: " › ")
            let refresh: ButtonPresentation? =
                (hasBriefAddon || brief != nil)
                ? ButtonPresentation(
                    brief?.status == .requested ? "Refreshing…" : "Refresh brief",
                    glyph: .moss, role: .quiet, command: .refreshProjectBrief(project: list.id))
                : nil
            return UpdatesPage.ProjectStatus(
                id: list.id,
                name: list.name,
                path: path,
                tile: tile(list),
                stripe: Stripe(list.flag),
                flag: list.flag,
                active: list.active,
                opens: .project(list.id),
                brief: brief,
                refreshBrief: refresh,
                openPRs: openPRs,
                activeThreads: activeThreads,
                sessions: projectSessions,
                briefSessions: briefSessions,
                openTasks: [],
                openTaskCount: regularOpenRows.count,
                proposals: proposals,
                deltas: deltas,
                feedItems: feedItems,
                readyAttachments: readyAttachments
            )
        }

        func branchBestRank(_ rootID: String) -> Int {
            ([rootID] + self.projects.branch(rootID).map(\.id))
                .compactMap { day.list($0)?.flag?.rank }
                .min() ?? 3
        }

        let sortedRoots = self.projects.roots
            .compactMap(day.list)
            .sorted { (branchBestRank($0.id), $0.name.lowercased(), $0.id) < (branchBestRank($1.id), $1.name.lowercased(), $1.id) }

        var out: [UpdatesPage.ProjectStatus] = []
        var seen: Set<String> = []
        for root in sortedRoots {
            for (id, _) in self.projects.branch(root.id) where seen.insert(id).inserted {
                guard let list = day.list(id), list.active, let entry = status(for: list) else { continue }
                out.append(entry)
            }
        }
        for list in day.lists where !seen.contains(list.id) {
            seen.insert(list.id)
            if let entry = status(for: list) { out.append(entry) }
        }
        let unlinkedSessions = sessionsByKey[TodayKinds.unfiled] ?? []
        let unlinkedFeed = feedByKey[TodayKinds.unfiled] ?? []
        let unlinkedAttachments = attachmentsByKey[TodayKinds.unfiled] ?? []
        let unlinkedTaskRows = tasksByKey[TodayKinds.unfiled] ?? []
        let unlinkedOpenCount = unlinkedTaskRows.filter { !$0.suggested }.count
        let unfiledProposals =
            unlinkedTaskRows.filter(\.suggested).map { suggestedProposal(from: $0, projectID: nil) }
            + (patchProposalsByKey[TodayKinds.unfiled] ?? [])
        let unlinkedDeltas = makeDeltas(
            openPRs: [], activeThreads: [],
            projectSessions: unlinkedSessions, briefSessions: [],
            feedItems: unlinkedFeed, readyAttachments: unlinkedAttachments)
        if !unlinkedDeltas.isEmpty {
            out.append(
                UpdatesPage.ProjectStatus(
                    id: TodayKinds.unfiled,
                    name: "Unlinked",
                    active: true,
                    sessions: unlinkedSessions,
                    openTasks: [],
                    openTaskCount: unlinkedOpenCount,
                    proposals: [],
                    deltas: unlinkedDeltas,
                    feedItems: unlinkedFeed,
                    readyAttachments: unlinkedAttachments
                )
            )
        }
        return (out, unfiledProposals)
    }

    // MARK: Earlier today

    /// What is done today, in one order by when it happened: what was
    /// finished as rows, a meeting that ended as its own row, and what is
    /// only bookkeeping as small lines.
    /// The tasks finished today, each with when, as "Earlier today" lists
    /// them and as every line that counts them does: the day's first line
    /// and the close. A suggestion answered "Done" on its page is
    /// finished, but is not something done today; a step finished with
    /// its task is in that task's row, and is not counted beside it.
    var finishedToday: [(task: TaskItem, at: Date)] {
        let answered = day.notes.suggestedDone ?? []
        var done: [(task: TaskItem, at: Date)] = []
        for task in day.tasks where task.status == .done && !answered.contains(task.id) {
            // Marked here a moment ago: the server's stamp has not come back yet.
            guard let at = task.completedAt ?? day.notes.doneAt?[task.id], isToday(at), at <= now else { continue }
            done.append((task, at))
        }
        let finished = Set(done.map(\.task.id))
        return done.filter { !steps.ancestors(of: $0.task.id).contains(where: finished.contains) }
    }

    /// Whether a routine's row was done, all of it: one that was skipped,
    /// or of which a part was, is answered but is not something done.
    func wasDone(_ row: RoutineRow) -> Bool {
        doneAt(row) != nil && row.occurrences.allSatisfy { day.logs[$0.id]?.done == true }
    }

    /// What "Earlier today" says it holds, after its name: what was
    /// finished, named and counted in digits, "13 tasks and 4 routines
    /// done". A meeting that merely ended is listed and is not counted as
    /// done, and nor is a routine that was skipped. With nothing finished
    /// it says what it lists: "2 meetings", else "nothing done yet".
    static func doneCount(tasks: Int, routines: Int, meetings: Int) -> String {
        var parts: [String] = []
        if tasks > 0 { parts.append("\(tasks) \(tasks == 1 ? "task" : "tasks")") }
        if routines > 0 { parts.append("\(routines) \(routines == 1 ? "routine" : "routines")") }
        if !parts.isEmpty { return Words.list(parts) + " done" }
        return meetings > 0 ? "\(meetings) \(meetings == 1 ? "meeting" : "meetings")" : "nothing done yet"
    }

    var earlier: EarlierPresentation? {
        var entries: [(at: Date, entry: EarlierPresentation.Entry)] = []
        var lines: [(at: Date, line: EarlierPresentation.Line)] = []
        let done = finishedToday
        for (task, at) in done { entries.append((at, .row(doneRow(task, at: at)))) }
        var routines = 0
        for row in todaysRoutines {
            guard let at = doneAt(row) else { continue }
            entries.append((at, .row(doneRow(row, at: at))))
            if wasDone(row) { routines += 1 }
        }
        // A meeting is shown by its start, so it stands by its start: sorted by their ends, two that started
        // together stood above one that started before them.
        var meetings = 0
        for meeting in todaysMeetings where meeting.end <= now && attends(meeting) != false {
            var row = meetingRow(meeting, leads: false)
            row.ended = true
            row.until = nil
            entries.append((meeting.start, .meeting(row)))
            meetings += 1
        }
        if let saved = day.notes.suggestedSavedAt {
            lines.append((saved, .init(id: "suggested", time: clock(saved), text: "Suggested tasks saved: " + Words.low(savedLine(day.notes.suggestedSaved)))))
        }
        // The plan's own row, under this, is the way back into it.
        if let saved = day.plan?.savedAt, isToday(saved) { lines.append((saved, .init(id: "plan", time: clock(saved), text: "Plan saved."))) }
        // Each thing yesterday left, by name and with its answer: the same words for each would say nothing. A
        // routine is a row, which opens to its lines and options, so its answer can still be changed; a task's
        // answer was the plan's, and is a line.
        for item in yesterdayLeft {
            guard let at = item.at else { continue }
            if let row = yesterdayDoneRow(item) {
                entries.append((at, .row(row)))
            } else if let line = yesterdayAnswer(item) {
                lines.append((at, .init(id: "y:" + item.id, time: clock(at), text: line)))
            }
        }
        if let closed = day.plan?.wrapSavedAt { lines.append((closed, .init(id: "wrap", time: clock(closed), text: "Day closed."))) }
        entries += lines.map { ($0.at, .line($0.line)) }
        guard !entries.isEmpty else { return nil }
        entries.sort { ($0.at, $0.entry.id) < ($1.at, $1.entry.id) }
        return EarlierPresentation(count: DayEngine.doneCount(tasks: done.count, routines: routines, meetings: meetings), entries: entries.map(\.entry))
    }
}
