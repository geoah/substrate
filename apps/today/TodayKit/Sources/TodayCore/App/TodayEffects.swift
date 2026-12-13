import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateDevice
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens
import TodayGlance

/// What the root's events ask the device and the server for, beyond the
/// data link's own (the kit's `LinkedRecords`): what the repository holds,
/// the window reads, the contacts, the device's notes and reminders, and a
/// turn with the assistant.
public extension TodayApp {
    /// Written whole, since the records' own read and watch are held back
    /// while no kind is known: a read over no kinds would read every kind.
    func effects(of event: Event, on state: State, from previous: State, presented presentation: TodayPresentation) -> [Effect] {
        var out: [Effect] = []
        if let records = event.recordsEvent {
            out += linked.effects(of: records, on: state.linked, from: previous.linked).compactMap { effect -> Effect? in
                switch effect {
                case let .read(over: kinds) where kinds.isEmpty: nil
                case let .follow(_, over: kinds) where kinds.isEmpty: nil
                default: .records(effect)
                }
            }
        }
        return out + ownEffects(of: event, on: state, from: previous, presented: presentation)
    }

    func ownEffects(of event: Event, on state: State, from previous: State, presented presentation: TodayPresentation) -> [Effect] {
        var out: [Effect] = []
        let signedIn = state.linked.link?.signedIn == true
        switch event {
        case let .records(records):
            switch records {
            case .opened:
                out += [.loadLocal, .readUsage, .readPermission, .registerNotifications]
            case let .linked(link):
                // At every sign-in and every new approval: what the
                // repository holds may have changed.
                let before = previous.linked.link
                if link.signedIn, before?.signedIn != true || before?.tokenID != link.tokenID || before?.generation != link.generation {
                    out.append(.discover)
                } else if link.signedIn, link.online == true, before?.online != true, let discovery = state.discovery {
                    out.append(.readWindows(discovery))
                }
            case .foregrounded:
                out += [.readUsage, .readPermission]
                if signedIn {
                    if let discovery = state.discovery { out.append(.readWindows(discovery)) } else { out.append(.discover) }
                }
            case .refreshAsked:
                if signedIn { out.append(.discover) }
            case .cleared:
                out += [.readUsage, .saveSources([:]), .saveMoss(MossKept())]
            case let .changed(key, _):
                // A series changed: its occurrences are computed again.
                if let discovery = state.discovery, let kind = RecordReference(path: key)?.kind, discovery.series.contains(kind), signedIn {
                    out.append(.readWindows(discovery))
                }
            case let .changedBatch(changes):
                // Any changed series triggers a window recompute once per batch.
                if let discovery = state.discovery, signedIn,
                    changes.contains(where: { RecordReference(path: $0.key).map { discovery.series.contains($0.kind) } ?? false })
                {
                    out.append(.readWindows(discovery))
                }
            default:
                break
            }
        case let .discovered(discovery):
            out.append(.saveDiscovery(discovery))
            // The data link was opened again over the kinds found.
            let kinds = linked.kinds(in: state.linked)
            if kinds != linked.kinds(in: previous.linked) {
                out += linked.effects(of: .rekinded(kinds), on: state.linked, from: previous.linked).compactMap { effect -> Effect? in
                    switch effect {
                    case let .read(over: kinds) where kinds.isEmpty: nil
                    case let .follow(_, over: kinds) where kinds.isEmpty: nil
                    default: .records(effect)
                    }
                }
            }
            out.append(.readWindows(discovery))
        case let .looked(at, _, _):
            // A build that reads more kinds than the kept answer covers, or
            // an answer hours old, asks the repository again: a package may
            // have been added since.
            if signedIn, state.linked.link?.online != false, let discovery = state.discovery, discovery.stale(at: at) { out.append(.discover) }
        case let .windowsRead(windows, _, _, _, _):
            out.append(.saveWindows(windows))
        case let .sourcesRead(found, _, _):
            if !found.isEmpty { out.append(.saveSources(state.sources)) }
        case let .answer(id, .done):
            if signedIn, let discovery = state.discovery, let exchange = state.exchanges.first(where: { $0.id == id }), case .task = exchange.subject {
                out.append(.readWindows(discovery))
            }
        case let .asked(exchange, message, context):
            let kept = state.threads[exchange.scope]?.thread
            // With no thread kept, what was last asked in the conversation finds it: its message names its thread.
            // So a question sent before the first one's thread was heard of, or after a send that lost its
            // answer, does not open a second conversation.
            let before = kept == nil && !exchange.scope.isEmpty ? previous.exchanges.last { $0.scope == exchange.scope }?.id : nil
            out.append(.ask(exchange, message: message, context: context, thread: kept, after: before))
        case let .stopRequested(id, thread): out.append(.stopRun(id, thread: thread))
        case let .runStopped(id):
            if let exchange = previous.exchanges.first(where: { $0.id == id }) {
                out.append(.stopAsking(exchange.scope))
            }
        case .stopped:
            let asking = previous.exchanges.filter { $0.actionTitle.isEmpty && ($0.state == .waiting || $0.state == .writing) }.map(\.scope)
            for scope in Set(asking).sorted() { out.append(.stopAsking(scope)) }
        case let .later(plan):
            out.append(.remind(plan))
        case .permissionWanted:
            if state.permission == .notAsked || state.permission == nil { out.append(.askPermission) }
        case let .ticked(at):
            // The meetings are read again every quarter of an hour.
            if signedIn, let discovery = state.discovery, at.timeIntervalSince(state.windows.readAt ?? .distantPast) > 15 * 60 {
                out.append(.readWindows(discovery))
            }
        case let .prepCounting(run):
            if case let .counting(until) = run.phase {
                out.append(.prepCount(task: run.taskID, runID: run.runID, until: until))
            }
        case let .prepStarting(run):
            if case .executing = run.phase {
                out.append(.prepExecute(run))
            }
        case let .prepDue(task, runID):
            if let run = state.prepRuns[task], run.runID == runID, case .executing = run.phase {
                out.append(.prepExecute(run))
            }
        case let .prepCancelled(task):
            if let prev = previous.prepRuns[task], case .counting = prev.phase {
                out.append(.stopPrepCount(task: task))
            }
        case .prepLeftFront:
            for (task, prev) in previous.prepRuns {
                if case .counting = prev.phase, state.prepRuns[task] == nil {
                    out.append(.stopPrepCount(task: task))
                }
            }
        case let .prepExecuted(task, runID, nil, at):
            if let prev = previous.prepRuns[task], prev.runID == runID {
                let tz = state.zone.flatMap(TimeZone.init(identifier:)) ?? .current
                let writes = TodayWrites(day: Day(now: at ?? Date(), calendar: Self.calendar(tz)), mint: { UUID() })
                let approve = writes.approvePrep(
                    kind: prev.prepKind, id: prev.prepID, version: prev.prepVersion,
                    edits: prev.edits, at: at ?? Date())
                out.append(.prepWrite(approve))
            }
        case let .evidenceRequested(target, operation, request):
            out.append(.transferEvidence(target, operation, request))
        case let .postingReview(review, payload, key):
            out.append(.submitReview(review, payload, key))
        case let .t3Dispatching(dispatch):
            out.append(.callT3(dispatch))
        default:
            break
        }
        // The contacts the tasks name, read once each.
        if state.linked.records != previous.linked.records || state.windows != previous.windows, signedIn {
            let missing = Self.missingContacts(state)
            if !missing.isEmpty { out.append(.readContacts(missing)) }
        }
        // The pages of what the tasks were made from: a batch is read when it is named, and
        // again when the app comes back, since a read cut short by leaving never answers.
        if !state.sourcesAsking.isEmpty, signedIn {
            var again = false
            if case let .records(records) = event {
                switch records {
                case .foregrounded, .linked: again = true
                default: break
                }
            }
            if again || state.sourcesAsking != previous.sourcesAsking { out.append(.readSources(state.sourcesAsking)) }
        }
        if state.notes != previous.notes, state.notesRead, let notes = state.notes { out.append(.saveNotes(notes)) }
        // The conversations are kept when one opens, and when a question is asked, answered or closed: not at
        // every word of an answer as it arrives.
        if state.notesRead, state.threads != previous.threads || Self.standing(state.exchanges) != Self.standing(previous.exchanges) {
            if case .records(.cleared) = event {} else { out.append(.saveMoss(MossKept(threads: state.threads, exchanges: state.exchanges))) }
        }
        // The reminders follow the plan the presenter made, once the device
        // has said what it allows.
        if state.linked.loaded, state.permission != nil, presentation.reminders != state.scheduled { out.append(.schedule(presentation.reminders)) }
        // The widgets' day follows the state: made again whenever the pane may be drawn otherwise, and closed
        // when the owner signs out or clears what the device kept.
        if glance != nil, let link = state.linked.link {
            let was = previous.linked.link
            if case .records(.cleared) = event {
                out.append(.writeGlance(nil))
            } else if !link.signedIn {
                if was?.signedIn != false { out.append(.writeGlance(nil)) }
            } else if state.linked.loaded, state.revision != previous.revision {
                out.append(.writeGlance(state))
            }
        }
        return out + startEffects(of: event, on: state, from: previous)
    }

    /// The contacts open tasks and suggested tasks name that the root has
    /// not read or asked for, a few at a time.
    static func missingContacts(_ state: State) -> [String] {
        var wanted: [String] = []
        for record in state.linked.records.values where record.kind == TodayKinds.task {
            let status = record["status"]?.text ?? "open"
            guard status == "open" || status == "proposed" else { continue }
            for path in (record["people"]?.array ?? []).compactMap(\.referencePath) where state.contacts[path] == nil && !state.contactsAsked.contains(path) {
                if !wanted.contains(path) { wanted.append(path) }
            }
        }
        return Array(wanted.sorted().prefix(40))
    }

    /// What of the exchanges is kept as it changes: which there are and how each stands.
    static func standing(_ exchanges: [Exchange]) -> [String] { exchanges.map { $0.id + " " + $0.state.rawValue } }

    func ownKey(of effect: Effect) -> String? {
        switch effect {
        case .records: nil
        case .discover: "discover"
        case .saveDiscovery: "kinds.save"
        case .loadLocal: "local"
        case .readWindows: "windows"
        case .saveWindows: "windows.save"
        case .readContacts: nil
        case .readSources: "sources"
        case .saveSources: "sources.save"
        case .saveNotes: "notes"
        case .saveMoss: "moss.save"
        // One answer is read at a time in a conversation, and the conversations do not wait on each other.
        case let .ask(exchange, _, _, _, _): "ask:" + exchange.scope
        case let .stopRun(id, _): "stop:" + id
        case let .stopAsking(scope): "ask:" + scope
        case .readUsage: "usage"
        case .readPermission, .askPermission: "permission"
        case .registerNotifications: "notifications.register"
        case .schedule: "reminders"
        case .remind: nil
        // A newer day takes the place of one still being made.
        case .writeGlance: "glance"
        case let .start(effect): startKey(of: effect)
        case let .prepCount(task, _, _), let .stopPrepCount(task): "prep.count:" + task
        case let .prepExecute(run): "prep.exec:" + run.runID
        case .prepWrite: nil
        case let .transferEvidence(_, _, request): "image:" + request.uuidString
        case let .submitReview(review, _, _): "review:" + review.id
        case let .callT3(dispatch): "t3.call:" + dispatch.id
        }
    }

    func performOwn(_ effect: Effect, in environment: AppEnvironment) -> Work<Event> {
        let folder = environment.folder
        let notifications = environment.devices.notifications
        let source = environment.client
        let clock = environment.clock
        let timeZone = environment.timeZone
        switch effect {
        case .records:
            return .none
        case .discover:
            return .once {
                guard let client = await source.current() else { return nil }
                do {
                    return .discovered(try await TodayReads.discover(client, now: clock.now))
                } catch {
                    return .discoveryFailed(explain(error, app: Self.appName, server: client.server))
                }
            }
        case let .saveDiscovery(discovery):
            guard let folder else { return .none }
            return .once {
                try? Self.kindsFile.save(discovery, to: folder)
                return nil
            }
        case .loadLocal:
            return .once {
                let now = clock.now
                return .localRead(
                    notes: folder.flatMap { Self.notesFile.load(from: $0) }, windows: folder.flatMap { Self.windowsFile.load(from: $0) },
                    sources: folder.flatMap { Self.sourcesFile.load(from: $0) }, moss: folder.flatMap { Self.mossFile.load(from: $0) }, at: now,
                    today: CivilDay(now, in: Self.calendar(timeZone)), zone: timeZone.identifier)
            }
        case let .readWindows(discovery):
            return .once {
                guard let client = await source.current() else { return nil }
                do {
                    let windows = try await TodayReads.windows(client, discovery: discovery, now: clock.now, calendar: Self.calendar(timeZone))
                    async let requests = TodayReads.requests(client)
                    async let stale = TodayReads.stale(client)
                    async let approvals = TodayReads.approvals(client)
                    return .windowsRead(windows, requests: await requests, stale: await stale, approvals: await approvals, recent: [])
                } catch {
                    return .windowsFailed(explain(error, app: Self.appName, server: client.server))
                }
            }
        case let .saveWindows(windows):
            guard let folder else { return .none }
            return .once {
                try? Self.windowsFile.save(windows, to: folder)
                return nil
            }
        case let .readContacts(paths):
            return .once {
                guard let client = await source.current() else { return nil }
                return .contactsRead(await TodayReads.contacts(client, paths), asked: paths)
            }
        case let .readSources(paths):
            return .once {
                guard let client = await source.current() else { return .sourcesRead([:], none: [], failed: paths) }
                let read = await TodayReads.sources(client, paths)
                return .sourcesRead(read.found, none: read.none, failed: read.failed)
            }
        case let .saveSources(sources):
            guard let folder else { return .none }
            return .once {
                try? Self.sourcesFile.save(sources, to: folder)
                return nil
            }
        case let .saveNotes(notes):
            guard let folder else { return .none }
            return .once {
                try? Self.notesFile.save(notes, to: folder)
                return nil
            }
        case let .saveMoss(kept):
            guard let folder else { return .none }
            return .once {
                try? Self.mossFile.save(kept, to: folder)
                return nil
            }
        case let .ask(exchange, message, context, thread, after):
            return .relay { continuation in
                guard let client = await source.current() else {
                    continuation.yield(.answer(exchange.id, .failed("Moss could not be reached. You are signed out.")))
                    return
                }
                for await event in Assistant.ask(
                    client, message: message, context: context, timezone: timeZone.identifier, messageID: exchange.id, thread: thread, after: after,
                    opening: ChatDoor.opening(exchange.scope), agent: exchange.agent, app: Self.appName)
                {
                    continuation.yield(.answer(exchange.id, event))
                }
            }
        case let .stopRun(id, thread):
            return .once {
                guard let client = await source.current() else { return .stopFailed("Sign in to stop the run.") }
                do {
                    try await client.send("POST", "api/v1/\(TodayKinds.thread)/\(segment(thread))/stop", timeout: 45)
                    return .runStopped(id)
                } catch {
                    return .stopFailed("Could not stop the run. " + error.localizedDescription)
                }
            }
        case .stopAsking:
            return .cancel
        case .readUsage:
            guard let folder else { return .none }
            return .once { .usage(folder.usage()) }
        case .readPermission:
            guard let notifications else { return .none }
            return .once { .permission(await notifications.permission()) }
        case .askPermission:
            guard let notifications else { return .none }
            return .once { .permission(await notifications.requestPermission()) }
        case .registerNotifications:
            guard let notifications else { return .none }
            return .once {
                await notifications.register([TodayReminders.categoryValue])
                return nil
            }
        case let .schedule(plan):
            guard let notifications else { return .none }
            return .once {
                await notifications.reconcile(plan.map(TodayReminders.request), prefix: TodayReminders.prefix)
                return .scheduled(plan)
            }
        case let .remind(plan):
            guard let notifications else { return .none }
            return .once {
                await notifications.schedule(TodayReminders.request(plan))
                return nil
            }
        case let .writeGlance(state):
            guard let glance else { return .none }
            return .once {
                guard let state else {
                    // Signed out, or cleared: what the widgets showed is taken back at once.
                    await glance(.closed(at: clock.now))
                    return nil
                }
                // A moment, so a run of changes makes the day once: a newer one cancels this.
                guard (try? await clock.sleep(until: clock.now.addingTimeInterval(Self.glanceDelay))) != nil else { return nil }
                let timeline = GlancePresenter.timeline(state, now: clock.now, calendar: Self.calendar(timeZone)) { Task.isCancelled }
                guard !Task.isCancelled else { return nil }
                await glance(timeline)
                return nil
            }
        case let .start(effect):
            return perform(effect, in: environment)
        case let .prepCount(task, runID, until):
            return .once {
                guard (try? await clock.sleep(until: until)) != nil, !Task.isCancelled else { return nil }
                return .prepDue(task: task, runID: runID)
            }
        case .stopPrepCount:
            return .cancel
        case let .prepExecute(run):
            return .once {
                guard let client = await source.current() else {
                    return .prepExecuted(task: run.taskID, runID: run.runID, error: "You are signed out.", at: clock.now)
                }
                for step in run.steps {
                    let result = await Functions.call(
                        client, step.callable, input: step.payload, key: step.idempotencyKey, timeout: Functions.postTimeout, app: Self.appName)
                    if case let .failure(failure) = result {
                        return .prepExecuted(task: run.taskID, runID: run.runID, error: "\(step.label): \(failure.words)", at: clock.now)
                    }
                }
                return .prepExecuted(task: run.taskID, runID: run.runID, error: nil, at: clock.now)
            }
        case let .prepWrite(write):
            let ids = environment.ids
            return .once {
                guard !write.entries.isEmpty else { return nil }
                return .records(.wrote(StartWrites.minted(write) { ids.next() }))
            }
        case let .transferEvidence(target, operation, request):
            return .once {
                guard let client = await source.current() else {
                    return .evidenceReturned(request, .failed("Sign in to access evidence."))
                }
                return .evidenceReturned(request, await target.perform(operation, client: client))
            }
        case let .submitReview(review, payload, key):
            return .once {
                guard let client = await source.current() else {
                    return .reviewReturned(review, error: "Sign in before posting a review.")
                }
                let refresh = await Functions.call(
                    client, TodayKinds.githubRefresh,
                    input: ["url": .string("https://github.com/\(review.repository)/pull/\(review.number)")],
                    timeout: Functions.postTimeout, app: Self.appName)
                guard case let .success(pr) = refresh, pr.output["ref"]?.text == review.record,
                    pr.output["state"]?.text == "open", pr.output["merged"]?.bool == false, pr.output["draft"]?.bool == false
                else {
                    return .reviewReturned(review, error: "Couldn’t verify an open, ready pull request with GitHub. Nothing was posted.")
                }
                let check = await Functions.call(
                    client, "mneme.rxtx.dev/assistant/taskcontext", input: ["taskId": .string(review.task)], timeout: Functions.readTimeout, app: Self.appName)
                guard case let .success(response) = check, response.effects == 0, let card = response.output["context"], review.matches(card) else {
                    return .reviewReturned(review, error: "Couldn’t confirm the latest version. Refresh and check the diff. Nothing was posted.")
                }
                let result = await Functions.call(
                    client, TodayKinds.githubSubmitReview, input: payload, key: key, timeout: Functions.postTimeout, app: Self.appName)
                switch result {
                case let .success(answer) where (answer.output["id"]?.int ?? 0) > 0:
                    return .reviewReturned(review, error: nil)
                case .success:
                    return .reviewReturned(review, error: "Review unconfirmed. Check GitHub before retrying.")
                case let .failure(failure):
                    return .reviewReturned(review, error: failure.words)
                }
            }
        case let .callT3(dispatch):
            return .once {
                guard let client = await source.current() else {
                    return .t3Dispatched(id: dispatch.id, error: "You are signed out. Nothing was sent.")
                }
                let result = await Functions.call(
                    client, dispatch.callable, input: dispatch.input, key: dispatch.idempotencyKey,
                    timeout: Functions.postTimeout, app: Self.appName)
                switch result {
                case let .success(response):
                    if dispatch.workVersion != nil {
                        guard response.output["state"]?.text == "queued",
                            response.output["receipt"]?.text?.hasPrefix("~/t3/launch/") == true,
                            response.output["project"]?.text == dispatch.input["project"]?.text,
                            dispatch.input["environmentId"] == nil || response.output["environment"] == dispatch.input["environmentId"],
                            response.output["task"]?.text == dispatch.input["task"]?.text
                        else {
                            return .t3Dispatched(id: dispatch.id, error: "Receipt unconfirmed. Check work sessions before retrying.")
                        }
                    }
                    return .t3Dispatched(id: dispatch.id, error: nil)
                case .failure(.refused) where dispatch.fallbackInput != nil:
                    if let fallback = dispatch.fallbackInput {
                        let retry = await Functions.call(
                            client, dispatch.callable, input: fallback, key: dispatch.idempotencyKey,
                            timeout: Functions.postTimeout, app: Self.appName)
                        if case let .failure(failure) = retry {
                            return .t3Dispatched(id: dispatch.id, error: "\(dispatch.label): \(failure.words)")
                        }
                        return .t3Dispatched(id: dispatch.id, error: nil)
                    }
                    return .t3Dispatched(id: dispatch.id, error: "\(dispatch.label): Refused.")
                case let .failure(failure):
                    return .t3Dispatched(id: dispatch.id, error: "\(dispatch.label): \(failure.words)")
                }
            }
        }
    }
}

/// The reminders this device shows for routines: one for each row still
/// open, at its slot, with Taken, Skip and Later. Their words name no
/// medicine, person or clinic: the group, or "Medication", and a count.
public enum TodayReminders {
    /// Every routine reminder's id starts with it, so the app cancels its
    /// own alone.
    public static let prefix = "today.routine."
    public static let category = "today.routine"
    public static let taken = "taken"
    public static let skip = "skip"
    public static let later = "later"

    public static var categoryValue: NotificationCategory {
        NotificationCategory(
            id: category,
            actions: [
                NotificationAction(id: taken, title: "Taken"), NotificationAction(id: skip, title: "Skip"),
                NotificationAction(id: later, title: "Later"),
            ])
    }

    public static func request(_ plan: ReminderPlan) -> NotificationRequest {
        NotificationRequest(
            id: plan.id, title: plan.title, body: plan.body, fireAt: plan.fireAt, thread: "today.routines", category: category,
            timeSensitive: true, userInfo: ["row": plan.row])
    }

    /// The app's command for a notification the owner answered: Taken and
    /// Skip log the row, Later brings it back in an hour, and a tap opens
    /// the pane, where the row leads.
    public static func command(for response: NotificationResponse) -> TodayCommand? {
        guard response.category == category, let row = response.userInfo["row"] else { return nil }
        switch response.action {
        case .named(taken): return .log(row: row, done: true)
        case .named(skip): return .log(row: row, done: false)
        case .named(later): return .later(row: row)
        case .open: return .looked
        default: return nil
        }
    }
}
