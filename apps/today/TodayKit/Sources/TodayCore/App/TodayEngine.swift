import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens

/// The root's engine: what each event leaves in the state. Pure, so a test
/// folds events through it.
public extension TodayApp {
    func apply(_ event: Event, to state: State, from previous: State) throws -> State {
        var next = state
        switch event {
        case let .records(records):
            switch records {
            case let .notQueued(_, words): next.problem = words
            case .cleared:
                next.windows = Windows()
                next.requests = []
                next.approvals = []
                next.decidedApprovals = []
                next.recentRecords = []
                next.contacts = [:]
                next.contactsAsked = []
                next.sources = [:]
                next.sourcesNone = []
                next.sourcesFailed = []
                next.sourcesChecked = []
                next.sourcesAsking = []
                next.projectsOpened = []
                next.exchanges = []
                next.threads = [:]
                next.reviews = nil
                next.evidence = nil
                next.deliveries = nil
            // Back in front, or linked again: what could not be read is asked for again.
            case .foregrounded: next.sourcesFailed = []
            case let .linked(link):
                next.sourcesFailed = []
                let before = previous.linked.link
                if !link.signedIn || before?.server != link.server || before?.repository != link.repository || before?.tokenID != link.tokenID {
                    next.evidence = nil
                }
            default: break
            }
            // The night starts at the last look of the day before: once the
            // preference is read, where the device's notes did not say.
            if var notes = next.notes, notes.nightFrom == nil, let woke = notes.wokeAt,
                let last = next.linked.records[RecordFold.key(TodayKinds.preference, TodayKinds.preferenceID)]?["lastActiveAt"]?.text
                    .flatMap(Timestamp.parse), last < woke
            {
                notes.nightFrom = last
                next.notes = notes
            }
        case let .discovered(discovery):
            next.discovery = discovery
            next.discoveryProblem = nil
            if discovery.linked != linked.kinds(in: next.linked) { next.linked = linked.apply(.rekinded(discovery.linked), to: next.linked) }
        case let .discoveryFailed(words):
            next.discoveryProblem = words
        case let .localRead(notes, windows, sources, moss, at, today, zone):
            // What was read since the app opened stands over what the device kept.
            if let sources { next.sources = sources.merging(next.sources) { _, read in read } }
            if let moss = moss?.recent(at: at, today: today) {
                next.threads = moss.threads.merging(next.threads) { _, opened in opened }
                let asked = Set(next.exchanges.map(\.id))
                next.exchanges = moss.exchanges.filter { !asked.contains($0.id) } + next.exchanges
            }
            next.notesRead = true
            next.zone = zone
            next.notes = Self.rolled(notes, at: at, today: today)
            if let windows, next.windows.readAt == nil { next.windows = windows }
        case let .windowsRead(windows, requests, stale, approvals, recent):
            next.windows = windows
            next.requests = requests
            next.approvals = approvals
            next.decidedApprovals = []
            next.recentRecords = recent
            next.stale = stale
            next.windowsProblem = nil
        case let .windowsFailed(words):
            next.windowsProblem = words
        case let .contactsRead(records, asked):
            for record in records { next.contacts["\(record.kind)/\(record.id)"] = record }
            next.contactsAsked.formUnion(asked)
        case let .sourcesRead(found, none, failed):
            next.sources.merge(found) { _, read in read }
            next.sourcesNone.formUnion(none)
            next.sourcesFailed.formUnion(failed)
            next.sourcesChecked.formUnion(found.keys)
            next.sourcesAsking = []
        case let .pageOpened(route):
            // A project's page: what its timeline was written from is read for its pages, the latest opened first.
            if case let .project(id) = route, next.projectsOpened.last != id {
                next.projectsOpened.removeAll { $0 == id }
                next.projectsOpened.append(id)
            }
        case let .looked(at, today, zone):
            next.zone = zone
            if next.notesRead { next.notes = Self.rolled(next.notes, at: at, today: today) }
        case let .drafted(drafts):
            next.drafts = drafts
        case let .noted(notes):
            next.notes = notes
        case let .decided(ids):
            next.requests.removeAll { ids.contains($0.id) }
        case let .approvalsDecided(ids):
            for id in ids where !next.decidedApprovals.contains(id) { next.decidedApprovals.append(id) }
        case let .asked(exchange, _, _):
            // A conversation takes one question at a time. What was still being answered in it is closed where it
            // stands: the server takes the new message into the same turn, and its answer covers both.
            for index in next.exchanges.indices where next.exchanges[index].scope == exchange.scope && !exchange.scope.isEmpty {
                guard next.exchanges[index].state == .waiting || next.exchanges[index].state == .writing else { continue }
                next.exchanges[index].state = .done
                if next.exchanges[index].text.isEmpty { next.exchanges[index].text = MossKept.superseded }
            }
            next.exchanges.removeAll { $0.subject == exchange.subject && $0.state != .waiting && $0.state != .writing && $0.subject == .day }
            next.exchanges.append(exchange)
        case let .threadKept(scope, thread, at):
            next.threads[scope] = MossThread(thread: thread, at: at)
        case let .answer(id, part):
            guard let index = next.exchanges.firstIndex(where: { $0.id == id }) else { break }
            guard next.exchanges[index].stoppedByOwner != true else { break }
            switch part {
            case let .thread(thread):
                // The thread the question went into is the conversation's from here on: the next one continues it.
                next.exchanges[index].thread = thread
                let scope = next.exchanges[index].scope
                if !scope.isEmpty { next.threads[scope] = MossThread(thread: thread, at: next.exchanges[index].at) }
            case let .delta(text):
                next.exchanges[index].text += text
                next.exchanges[index].state = .writing
                next.reachable = true
            case .step:
                let said = next.exchanges[index].text
                if !said.isEmpty, !said.hasSuffix("\n") { next.exchanges[index].text += "\n\n" }
            case let .toolStarted(id, tool, callable, argsSummary, startedAt):
                let said = next.exchanges[index].text
                if !said.isEmpty, !said.hasSuffix("\n") { next.exchanges[index].text += "\n\n" }
                let step = AgentRunStep(id: id, tool: tool, callable: callable, argsSummary: argsSummary, startedAt: startedAt)
                // A replay may deliver the same call twice: it is one step.
                if let at = next.exchanges[index].steps.firstIndex(where: { $0.id == id }) {
                    next.exchanges[index].steps[at].callable = next.exchanges[index].steps[at].callable ?? callable
                    next.exchanges[index].steps[at].argsSummary = next.exchanges[index].steps[at].argsSummary ?? argsSummary
                    next.exchanges[index].steps[at].startedAt = next.exchanges[index].steps[at].startedAt ?? startedAt
                } else {
                    next.exchanges[index].steps.append(step)
                }
            case let .toolFinished(id, tool, ok, outputPreview, finishedAt):
                if let at = next.exchanges[index].steps.firstIndex(where: { $0.id == id }) {
                    next.exchanges[index].steps[at].ok = ok
                    next.exchanges[index].steps[at].outputPreview = outputPreview
                    next.exchanges[index].steps[at].finishedAt = finishedAt
                } else {
                    // Its start was missed: the step is known by its end.
                    next.exchanges[index].steps.append(
                        AgentRunStep(id: id, tool: tool, ok: ok, outputPreview: outputPreview, startedAt: nil, finishedAt: finishedAt))
                }
            case let .done(reply):
                if let reply, !reply.isEmpty { next.exchanges[index].text = reply }
                next.exchanges[index].state = .done
                next.reachable = true
            case let .failed(words):
                next.exchanges[index].text = words
                next.exchanges[index].state = .failed
                if words.hasPrefix("Moss could not be reached") { next.reachable = false }
            }
        case let .answerClosed(id):
            next.exchanges.removeAll { $0.id == id }
        case let .kept(id):
            guard let index = next.exchanges.firstIndex(where: { $0.id == id }) else { break }
            next.exchanges[index].text = "Added as a task. Moss did not see it."
            next.exchanges[index].state = .done
        case .stopRequested: break
        case let .stopFailed(words): next.problem = words
        case let .runStopped(id):
            if let index = next.exchanges.firstIndex(where: { $0.id == id }) {
                next.exchanges[index].state = .done
                next.exchanges[index].stoppedByOwner = true
            }
        case .stopped:
            for index in next.exchanges.indices
            where next.exchanges[index].actionTitle.isEmpty && (next.exchanges[index].state == .waiting || next.exchanges[index].state == .writing) {
                next.exchanges[index].state = .done
                if next.exchanges[index].text.isEmpty { next.exchanges[index].text = "Stopped." }
            }
        case .later:
            break
        case let .usage(usage):
            next.usage = usage
        case let .offered(version):
            next.offered = version
        case .problemDismissed:
            next.problem = nil
        case .permissionWanted:
            break
        case let .permission(permission):
            next.permission = permission
        case let .scheduled(plan):
            next.scheduled = plan
        case let .ticked(at):
            // Midnight passed with the pane open: the notes are a new day's.
            if next.notesRead, let zone = next.zone.flatMap(TimeZone.init(identifier:)) {
                let today = CivilDay(at, in: Self.calendar(zone))
                if next.notes?.day != today { next.notes = Self.rolled(next.notes, at: at, today: today) }
            }
        case let .start(event):
            applyStart(event, to: &next, from: previous)
        case let .prepCounting(run):
            next.prepRuns[run.taskID] = run
        case let .prepStarting(run):
            next.prepRuns[run.taskID] = run
        case let .prepDue(task, runID):
            if var run = next.prepRuns[task], run.runID == runID, case .counting = run.phase {
                run.phase = .executing
                next.prepRuns[task] = run
            }
        case let .prepCancelled(task):
            next.prepRuns.removeValue(forKey: task)
        case .prepLeftFront:
            for (task, run) in next.prepRuns {
                if case .counting = run.phase { next.prepRuns.removeValue(forKey: task) }
            }
        case let .prepExecuted(task, runID, error, _):
            if let error {
                if var run = next.prepRuns[task], run.runID == runID {
                    run.phase = .failed(error)
                    next.prepRuns[task] = run
                }
            } else if next.prepRuns[task]?.runID == runID {
                next.prepRuns.removeValue(forKey: task)
            }
        case let .evidenceRequested(target, _, request):
            next.evidence = EvidenceTransfer(target: target, request: request, status: .busy)
        case let .evidenceReturned(request, status):
            if let active = next.evidence, active.request == request {
                next.evidence = EvidenceTransfer(target: active.target, request: request, status: status)
            }
        case .evidenceCleared:
            next.evidence = nil
        case let .postingReview(review, _, _):
            if next.reviews == nil { next.reviews = [:] }
            next.reviews?[review.id] = .posting
        case let .reviewReturned(review, error):
            next.reviews?[review.id] = error.map(ReviewState.failed) ?? .submitted
        case let .t3Dispatching(dispatch):
            if let version = dispatch.workVersion, let task = dispatch.taskID {
                if next.deliveries == nil { next.deliveries = [:] }
                next.deliveries?[task] = WorkDelivery(dispatch: dispatch.id, version: version, label: dispatch.label, queued: false)
            }
        case let .t3Dispatched(id, error):
            if let task = next.deliveries?.first(where: { $0.value.dispatch == id })?.key {
                if error == nil { next.deliveries?[task]?.queued = true } else { next.deliveries?[task] = nil }
            }
            if let error, !error.isEmpty { next.problem = error }
        }
        followStart(event, to: &next, from: previous)
        remember(event, in: &next, from: previous)
        // The pages of what the tasks were made from and the digests were
        // written from, a few at a time and one batch at once: the next is
        // named when the last has answered.
        switch event {
        case .records, .localRead, .sourcesRead, .pageOpened:
            if next.sourcesAsking.isEmpty, next.notesRead, next.linked.link?.signedIn == true, next.linked.link?.online != false {
                next.sourcesAsking = Self.missingSources(next)
            }
        default: break
        }
        if next != previous { next.revision = previous.revision &+ 1 }
        return next
    }

    /// How many records are read for their page at once.
    static let sourceBatch = 8

    /// The records whose page the root has not read or asked for, a few at
    /// a time, in the order they are wanted:
    /// - what open tasks and suggested tasks were made from;
    /// - what a meeting's dossier links, where the link names no page of
    ///   its own, and what the assistant's advice on a suggestion rests on;
    /// - what the timeline of the project's page opened last was written
    ///   from, since that page is on the screen;
    /// - what Updates draws of every digest, the newest first: each item
    ///   newer than its project's review mark, each since the owner
    ///   stopped the day before, and the item a digest's question is
    ///   about however old it is, since a row of updates lists it with its
    ///   options (`DayEngine.asked`);
    /// - the timelines of the project pages opened before.
    ///
    /// A digest's item is read for the first record it names, its thread's
    /// opener. The other items of a project nobody opened that are older
    /// than both its mark and the owner's last look of the day before are
    /// not read: a repository holds dozens of digests of up to thirty
    /// items.
    static func missingSources(_ state: State) -> [String] {
        var wanted: [String] = []
        var named: Set<String> = []
        func want(_ paths: some Sequence<String>) {
            for path in paths where named.insert(path).inserted && !sourceKnown(path, in: state) { wanted.append(path) }
        }
        var origins: Set<String> = []
        // What a dossier's links quote and what an advice rests on: read as a task's origin is, for the way out to it.
        var cited: Set<String> = []
        var proposed: Set<String> = []
        var open: Set<String> = []
        var rests: [String: [String]] = [:]
        // Where each task's check quoted from: its page says who wrote the words a quotation holds.
        var quoted: [String: String] = [:]
        // Of each digest, by its project: the first record each item names whose page is not known, and when
        // the item happened. An item whose page is known costs a look-up and no more, since this is asked at
        // every change of the records.
        var unknown: [String: [(at: Date, path: String)]] = [:]
        var marks: [String: Date] = [:]
        // What each digest's question is about, where its reason is one of its items in that item's own words.
        var about: Set<String> = []
        for record in state.linked.records.values {
            switch record.kind {
            case TodayKinds.task:
                let status = record["status"]?.text ?? "open"
                if status == "open" || status == "proposed" {
                    if let path = record["origin"]?.referencePath { origins.insert(path) }
                    for path in (record["artifacts"]?.array ?? []).compactMap(\.referencePath) { origins.insert(path) }
                }
                if status == "proposed" { proposed.insert(record.id) }
                if status == "open" { open.insert(record.id) }
            case TodayKinds.dossier:
                // One checked against its sources (today 5); a link with a page of its own, or to a task, needs no read.
                guard record["checkedAt"]?.text != nil else { break }
                for link in record["links"]?.array ?? [] where link["url"]?.text == nil {
                    for path in [link["record"]?.referencePath, link["thread"]?.referencePath].compactMap({ $0 })
                    where RecordReference(path: path).map({ $0.kind != TodayKinds.task }) ?? false {
                        cited.insert(path)
                    }
                }
            case TodayKinds.advice:
                let task = record["task"]?.referenceID ?? record.id
                rests[task] = [record["evidence"]?.referencePath].compactMap { $0 }.filter { path in
                    RecordReference(path: path).map { $0.kind != TodayKinds.task } ?? false
                }
                // Only the quote of an ask is drawn as what was said (`askQuote`): one that settles a task is not.
                let verdict = record["verdict"]?.text.flatMap(Advice.Verdict.init(rawValue:))
                if verdict == nil || verdict == .show, let from = record["quoteFrom"]?.referencePath,
                    RecordReference(path: from).map({ $0.kind != TodayKinds.task }) ?? false
                {
                    quoted[task] = from
                }
            case TodayKinds.digest:
                let listed = record["items"]?.array ?? []
                let items = listed.compactMap { item -> (at: Date, path: String)? in
                    guard let path = item["sources"]?.array?.lazy.compactMap(\.referencePath).first, !sourceKnown(path, in: state) else { return nil }
                    guard item["text"]?.text != nil, let at = item["at"]?.text.flatMap(Timestamp.parse) else { return nil }
                    return (at, path)
                }
                if !items.isEmpty { unknown[record["project"]?.referenceID ?? record.id] = items }
                // The item the question is about is listed with its options whatever the mark and the owner's stop
                // say (`DayEngine.asked`), so it is among what Updates draws whatever they say.
                if record["needsOwner"]?.bool == true, let reason = record["needsOwnerReason"]?.text {
                    for item in listed {
                        guard let text = item["text"]?.text, DayEngine.sameWords(reason, text) else { continue }
                        if let path = item["sources"]?.array?.lazy.compactMap(\.referencePath).first { about.insert(path) }
                    }
                }
            case TodayKinds.reviewmark:
                if let through = record["through"]?.text.flatMap(Timestamp.parse) { marks[record["project"]?.referenceID ?? record.id] = through }
            default: break
            }
        }
        func newestFirst(_ items: [(at: Date, path: String)]) -> [String] { items.sorted { ($0.at, $1.path) > ($1.at, $0.path) }.map(\.path) }
        want(origins.sorted())
        for (task, path) in quoted where open.contains(task) || proposed.contains(task) { cited.insert(path) }
        // What an advice rests on: a suggestion's, and an open task's, whose row says "What shows it is done" with
        // the way to that record's page at its source as well as to the record.
        for (task, paths) in rests where proposed.contains(task) || open.contains(task) { cited.formUnion(paths) }
        want(cited.sorted())
        if let shown = state.projectsOpened.last { want(newestFirst(unknown[shown] ?? [])) }
        if wanted.count < sourceBatch {
            // When the owner stopped the day before, as the device's notes hold it: Updates draws every item since.
            // Where the notes hold no stop this reads from eight hours before the first look, and the engine draws
            // from eight hours before the day began (`DayEngine.stoppedAt`): the few items between the two are drawn
            // without their pages.
            let stopped = state.notes.flatMap { $0.nightFrom ?? $0.wokeAt?.addingTimeInterval(-8 * 3600) }
            var drawn: [(at: Date, path: String)] = []
            for (project, items) in unknown {
                let from = [marks[project], stopped].compactMap({ $0 }).min()
                drawn += items.filter { item in from.map { item.at > $0 } ?? false || about.contains(item.path) }
            }
            want(newestFirst(drawn))
        }
        if wanted.count < sourceBatch {
            for project in state.projectsOpened.dropLast().reversed() { want(newestFirst(unknown[project] ?? [])) }
        }
        return Array(wanted.prefix(sourceBatch))
    }

    /// Whether a record's page needs no read: it was read, it names none,
    /// or its read failed and waits for the app to come back. A Slack
    /// message's page that says no channel is one an earlier build kept,
    /// or one whose channel has no name: it is read once more. So is a
    /// message's page that does not say whether the owner wrote it: an
    /// earlier build kept it without, or the records did not say.
    static func sourceKnown(_ path: String, in state: State) -> Bool {
        if state.sourcesNone.contains(path) || state.sourcesFailed.contains(path) { return true }
        guard let page = state.sources[path] else { return false }
        if state.sourcesChecked.contains(path) { return true }
        return (page.group != nil || !SourcePages.namesGroup(path)) && (page.mine != nil || !SourcePages.namesAuthor(path))
    }

    /// The day's notes after a look: the same day's with the look kept, or
    /// a new day's that starts the night at the look before.
    static func rolled(_ notes: DayNotes?, at: Date, today: CivilDay) -> DayNotes {
        if var notes, notes.day == today {
            if notes.wokeAt == nil { notes.wokeAt = at }
            notes.lastLook = at
            return notes
        }
        var fresh = DayNotes(day: today)
        fresh.nightFrom = notes?.lastLook ?? notes?.wokeAt
        fresh.wokeAt = at
        fresh.lastLook = at
        return fresh
    }
}
