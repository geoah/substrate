import Foundation
import SubstrateAPI
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens

/// What this part asks the device and the server for: where replies go,
/// read beside the pages of the same records; a thread read live; and a
/// send, in the order that makes it safe.
///
/// **The order of a send.** Nothing goes out on the press of Send. Ten
/// seconds pass, which the same button stops. Then, each step only once
/// the one before it answered:
/// 1. the receipt is handed to the outbox in `sending`, and the send
///    waits until the outbox says the repository holds it. A receipt the
///    server refuses withdraws the send: a message never goes out with
///    no record of it;
/// 2. the thread is read from its provider. Anything newer than what the
///    owner had been shown when Send was pressed withdraws the send and
///    keeps the words; so does a read that fails;
/// 3. on a clean read the provider's post function is called at once,
///    once, under the receipt's id as its idempotency key. Nothing slow
///    stands between the read and the post;
/// 4. the receipt is settled: `sent`, `refused` or `unknown`;
/// 5. on `sent` alone, the task is finished.
///
/// A send taken back after step 1 leaves its receipt `refused`, in words
/// that say nothing went. Two limits hold by the device's clock, weighed
/// where each answer arrives and again where the post's work starts: the
/// run from zero to the post starting takes at most `runLimit`, and the
/// post starts within `postWindow` of its read's answer. So coming back
/// to the app never starts a post.
extension TodayApp {
    /// How long this device has seen a receipt still `sending` before it
    /// marks it as in doubt, whoever sent it: no send takes that long, so
    /// whoever was sending it is gone. Counted from when this device first
    /// saw it, by its own clock (`StartsState.sendingSeen`), and never
    /// from the receipt's own time, which is its sender's clock. A
    /// device's own are marked when it opens.
    static let sendingAge: TimeInterval = 300

    func startEffects(of event: Event, on state: State, from previous: State) -> [Effect] {
        var out: [Effect] = []
        let signedIn = state.linked.link?.signedIn == true
        let starts = state.starts
        if case .records(.opened) = event { out.append(.start(.loadKept)) }

        // Where replies go: a batch is read when it is named, and again when the app comes back.
        if !starts.placesAsking.isEmpty, signedIn {
            var again = false
            if case let .records(records) = event {
                switch records {
                case .foregrounded, .linked: again = true
                default: break
                }
            }
            if again || starts.placesAsking != previous.starts.placesAsking { out.append(.start(.readPlaces(starts.placesAsking))) }
        }
        if starts.keptRead, starts != previous.starts {
            let kept = StartsKept(starts)
            if kept != StartsKept(previous.starts) { out.append(.start(.saveKept(kept))) }
        }
        // Clearing what the device kept, and signing out: the file is written as the state now stands, which is
        // with nothing typed and no place in it, whether or not it had been read. Nothing the owner typed and did
        // not send outlives either.
        var forgot = false
        if case .records(.cleared) = event { forgot = true }
        if case let .records(.linked(link)) = event, previous.linked.link?.signedIn == true, !link.signedIn { forgot = true }
        if forgot, !out.contains(.start(.saveKept(StartsKept(starts)))) { out.append(.start(.saveKept(StartsKept(starts)))) }

        /// One write of a receipt's standing, on the version seen, with what follows it; nothing where the record
        /// already says as much, or where this device already asked it to say more (`Self.settle`). What it
        /// asked before this step is read from the state before it: the engine notes what this step asks from
        /// these same effects (`remember`), and must be handed the same ones.
        func settle(_ receipt: String, _ change: JSONObject, then more: [LocalWrite] = []) {
            let writes = [Self.settle(receipt, change, in: state, after: previous.starts.said)].compactMap { $0 } + more
            if !writes.isEmpty { out.append(.start(.write(writes))) }
        }
        /// A send taken back with its receipt kept: the receipt says nothing went, and why. One the device or the
        /// server never took is no record to settle, and was not remembered as taken back.
        func withdrawn(_ receipt: String) {
            if let why = starts.withdrawn[receipt] { settle(receipt, StartWrites.withdrawn(why: why)) }
        }
        // The app opened: the records and what the device kept are both read. A send this device left on its way
        // was never heard of again, so its reply may have gone. Another device's send may be going out now, and
        // is not this device's to mark.
        if starts.doubted, !previous.starts.doubted {
            let flying = starts.inFlight
            for id in previous.starts.sends.union(starts.sends).sorted() where !flying.contains(id) && Self.receipt(id, state)?.state == .sending {
                settle(id, StartWrites.unknown("The app closed before the send answered."))
            }
        }

        // What each reply moved to. One that is gone from the state (cleared, signed out) moved to nothing.
        for task in Set(starts.replies.keys).union(previous.starts.replies.keys).sorted() {
            let draft = starts.replies[task] ?? ReplyDraft()
            let before = previous.starts.replies[task] ?? ReplyDraft()
            // One that may have gone, found as the records arrived or the owner looked: its thread is read.
            if draft.checking, !before.checking, let read = Self.settleRead(task, state) { out.append(read) }
            guard draft.phase != before.phase else { continue }
            switch draft.phase {
            case let .counting(sending):
                out.append(.start(.count(task: task, receipt: sending.receipt, until: sending.since.addingTimeInterval(ReplyDraft.countdown))))
            case let .keeping(sending, entries):
                // Asked for once: the phase moves again when the entries are known.
                if entries.isEmpty { out.append(.start(.write([StartWrites.receipt(sending, task: task)]))) }
            case let .reading(sending):
                out.append(.start(.readThread(task: task, for: .send(receipt: sending.receipt), target: sending.target, after: sending.shown)))
            case let .posting(sending):
                out.append(
                    .start(.post(task: task, receipt: sending.receipt, target: sending.target, text: sending.text, by: Self.postBy(sending))))
            case .writing:
                switch before.phase {
                case .counting:
                    out.append(.start(.stopCounting(task: task)))
                case let .keeping(sending, entries):
                    // One not handed to the outbox yet is settled as its receipt arrives there (below): a write
                    // made now could reach the outbox before the record it changes.
                    if !entries.isEmpty { withdrawn(sending.receipt) }
                case let .reading(sending):
                    withdrawn(sending.receipt)
                case .posting, .writing:
                    break
                }
            }
        }

        switch event {
        case let .start(.replyOpened(task, target?, after, true)):
            // Each time the row opens, from the provider at that moment: a newer read takes the place of one still on its way.
            out.append(.start(.readThread(task: task, for: .open, target: target, after: after)))
        case let .start(.checking(task)) where previous.starts.replies[task]?.checking == true:
            // Asked for again while one is on its way: that one may never answer.
            if let read = Self.settleRead(task, state) { out.append(read) }
        case let .start(.posted(task, receipt, outcome, at)):
            switch outcome {
            case let .sent(ts, url):
                settle(receipt, StartWrites.sent(ts: ts, url: url), then: Self.closing(previous, task: task, at: at ?? .distantPast).writes)
            case let .refused(words):
                settle(receipt, StartWrites.refused(words))
            case let .unknown(words):
                settle(receipt, StartWrites.unknown(words))
            case let .withdrawn(why):
                settle(receipt, StartWrites.withdrawn(why: why))
            }
        case let .start(.saidWent(task, receipt, at)):
            // By the owner's word: the receipt says it went and that they said so, and its task is finished.
            settle(receipt, StartWrites.saidWent(), then: Self.closing(previous, task: task, at: at).writes)
        case let .records(.wrote(write)):
            // The receipt of a send taken back between zero and its handing over: it belongs to no send.
            for entry in write.entries where entry.kind == TodayKinds.receipt && entry.method == .put {
                if let why = starts.withdrawn[entry.recordID], !starts.replies.values.contains(where: { $0.phase.sending?.receipt == entry.recordID }) {
                    settle(entry.recordID, StartWrites.withdrawn(why: why))
                }
            }
        case let .start(.threadRead(task, .settle(receipt), .read(messages, _), at, _)):
            // His own words are in the thread, after where it ended before the send: it went, and its task is finished.
            if let message = Self.found(receipt, in: ThreadMessage.ordered(messages), previous) {
                settle(receipt, StartWrites.sent(ts: message.ts, url: nil), then: Self.closing(previous, task: task, at: at ?? .distantPast).writes)
            }
        case let .records(.enqueued(_, queue, _, _)), let .records(.queueReported(queue, _, _)):
            // A write of a receipt the server refused because the record moved is never sent again as it is, and
            // never left for the owner to force: it leaves the outbox, and its record is read again.
            let known = Set(Self.conflicts(previous.linked.queue).map(\.id))
            let fresh = Self.conflicts(queue).map(\.id).filter { !known.contains($0) }
            if !fresh.isEmpty { out.append(.start(.resolve(fresh))) }
        case let .records(.changed(key, _)):
            // The record of a refused write, read again: the write is made again on the version now seen, where it
            // still says more than the record does (`settle`).
            // One that is gone is not written to.
            if let reference = RecordReference(path: key), reference.kind == TodayKinds.receipt, let wanted = previous.starts.settling[reference.recordID],
                Self.receipt(reference.recordID, state) != nil
            {
                settle(reference.recordID, wanted)
            }
        case let .looked(at, _, _), let .ticked(at):
            // A post of this run given up on in this tick, after its fifteen minutes: this run knows that nobody
            // heard of it again, and its receipt says so now.
            for task in previous.starts.replies.keys.sorted() {
                guard case let .posting(sending)? = previous.starts.replies[task]?.phase, starts.replies[task]?.phase.sending == nil else { continue }
                settle(sending.receipt, StartWrites.unknown("The send was never heard of again."))
            }
            // Whoever was sending it is gone: no send takes this long. By this device's clock alone, from when it
            // first saw the receipt; and still only a mark that the reply may have gone, which nothing rests on
            // but a look at the thread.
            for id in Self.sending(state) where state.starts.sendingSeen[id].map({ at.timeIntervalSince($0) > Self.sendingAge }) ?? false {
                settle(id, StartWrites.unknown("The send was never heard of again."))
            }
        default: break
        }
        return out
    }

    /// The read that looks for a task's reply that may have gone: its
    /// thread, after the message the receipt says it went after. By the
    /// provider's own ids: no clock is read for where the look starts.
    static func settleRead(_ task: String, _ state: State) -> Effect? {
        guard let doubt = doubts(state).first(where: { $0.task == task }), let target = doubt.target, let after = doubt.receipt.after else { return nil }
        return .start(.readThread(task: task, for: .settle(receipt: doubt.receipt.id), target: target, after: after))
    }

    /// The receipts still `sending` that no send of this run goes out
    /// under, by id.
    static func sending(_ state: State) -> [String] {
        let flying = state.starts.inFlight
        return state.linked.records.values.compactMap { record -> String? in
            guard record.kind == TodayKinds.receipt, let receipt = Receipt(record), receipt.state == .sending, !flying.contains(receipt.id) else { return nil }
            return receipt.id
        }.sorted()
    }

    func startKey(of effect: StartEffect) -> String? {
        switch effect {
        case .loadKept: "starts.load"
        case .saveKept: "starts.save"
        case .readPlaces: "starts.places"
        // A read for the same reason takes the place of the one before it; reads for different reasons do not meet.
        case let .readThread(task, purpose, _, _):
            switch purpose {
            case .open: "starts.read:" + task
            case .send: "starts.read.send:" + task
            case .settle: "starts.read.settle:" + task
            }
        case let .count(task, _, _), let .stopCounting(task): "starts.count:" + task
        // A post is never cancelled for another: nothing shares its key.
        case let .post(_, receipt, _, _, _): "starts.post:" + receipt
        case .write, .resolve: nil
        }
    }

    static let startsFile = SettingsFile<StartsKept>(name: "today-starts.json")

    func perform(_ effect: StartEffect, in environment: AppEnvironment) -> Work<Event> {
        let folder = environment.folder
        let source = environment.client
        let clock = environment.clock
        let ids = environment.ids
        switch effect {
        case .loadKept:
            return .once { .start(.kept(folder.flatMap { Self.startsFile.load(from: $0) })) }
        case let .saveKept(kept):
            guard let folder else { return .none }
            return .once {
                try? Self.startsFile.save(kept, to: folder)
                return nil
            }
        case let .readPlaces(paths):
            return .once {
                guard let client = await source.current() else { return .start(.placesRead([:], none: [], failed: paths)) }
                let read = await TodayReads.places(client, paths)
                return .start(.placesRead(read.found, none: read.none, failed: read.failed))
            }
        case let .readThread(task, purpose, target, after):
            // A look for a reply that may have gone takes as many messages as the provider gives at once.
            let limit = if case .settle = purpose { Functions.settleLimit } else { Functions.readLimit }
            // The row's read and the read at the moment of sending name the asked message, so what was said in a
            // thread under it is read too. A look for a reply that may have gone never does: that reply went into
            // the conversation, and an ask deleted since would fail every look.
            let message: String? = if case .settle = purpose { nil } else { target.message }
            return .once {
                guard let client = await source.current() else {
                    return .start(.threadRead(task: task, for: purpose, .failed("You are signed out."), at: clock.now))
                }
                let asked = clock.now
                let read = await Functions.readThread(client, target, after: after, message: message, limit: limit, app: Self.appName)
                return .start(.threadRead(task: task, for: purpose, read, at: clock.now, asked: asked))
            }
        case let .count(task, receipt, until):
            return .once {
                guard (try? await clock.sleep(until: until)) != nil, !Task.isCancelled else { return nil }
                return .start(.due(task: task, receipt: receipt, at: clock.now))
            }
        case .stopCounting:
            return .cancel
        case let .post(task, receipt, target, text, by):
            return .once {
                // The clock is read here, where the work starts, and again once the client is in hand: an effect
                // asked for before the app was left may start an hour later, and its read is then an hour old.
                guard clock.now <= by else { return .start(.posted(task: task, receipt: receipt, .withdrawn(Self.tookTooLong), at: clock.now)) }
                guard let client = await source.current() else {
                    return .start(.posted(task: task, receipt: receipt, .withdrawn("You are signed out."), at: clock.now))
                }
                guard clock.now <= by else { return .start(.posted(task: task, receipt: receipt, .withdrawn(Self.tookTooLong), at: clock.now)) }
                // An earlier attempt still running is asked after only until a little past the instant this call
                // could last be made: asking again can post, and the app may have been away in the wait.
                let outcome = await Functions.post(
                    client, target, text: text, key: receipt, app: Self.appName, until: by.addingTimeInterval(Functions.runningMargin),
                    now: { clock.now }
                ) { seconds in
                    (try? await clock.sleep(until: clock.now.addingTimeInterval(seconds))) != nil
                }
                return .start(.posted(task: task, receipt: receipt, outcome, at: clock.now))
            }
        case let .write(writes):
            return .relay { continuation in
                for write in writes where !write.entries.isEmpty {
                    continuation.yield(.records(.wrote(StartWrites.minted(write) { ids.next() })))
                }
            }
        case let .resolve(entries):
            guard let outbox = linked.outbox else { return .none }
            return .once {
                // "Use theirs", as the Status screen calls it: the write goes and the server's record stands.
                for id in entries { try? await outbox.resolve(id, keepMine: false) }
                return nil
            }
        }
    }

    /// What a change of sign-in ends: a post whose answer was dropped may
    /// have gone, and a read that never answered did not read.
    public func ownEnded(bySessionChange effect: Effect) -> Event? {
        guard case let .start(effect) = effect else { return nil }
        switch effect {
        case let .post(task, receipt, _, _, _):
            return .start(.posted(task: task, receipt: receipt, .unknown("The sign-in changed while this was being sent."), at: nil))
        case let .readThread(task, purpose, _, _):
            return .start(.threadRead(task: task, for: purpose, .failed("The sign-in changed while the thread was being read."), at: nil))
        case let .readPlaces(paths):
            return .start(.placesRead([:], none: [], failed: paths))
        default:
            return nil
        }
    }
}

extension TodayReads {
    /// Where a reply to each record named goes: the record read, with its
    /// conversation and the first message of its thread beside it
    /// (`ReplyPlaces.related`). A record that is gone, that the app may not
    /// read, or that a reply cannot be addressed to has no place; a read
    /// that fails otherwise is asked again later.
    static func places(_ client: SubstrateClient, _ paths: [String]) async -> (found: [String: ReplyPlace], none: [String], failed: [String]) {
        enum Read: Sendable {
            case record(Record)
            case none
            case failed
        }
        func read(_ paths: some Sequence<String>) async -> [String: Read] {
            await withTaskGroup(of: (String, Read).self) { group in
                for path in paths {
                    group.addTask {
                        guard let reference = RecordReference(path: path) else { return (path, .none) }
                        do {
                            return (path, try await client.record(reference.kind, reference.recordID).map(Read.record) ?? .none)
                        } catch let error as ServerError where error.status == 403 {
                            return (path, .none)
                        } catch is InsufficientScope {
                            return (path, .none)
                        } catch {
                            return (path, .failed)
                        }
                    }
                }
                var out: [String: Read] = [:]
                for await (path, answer) in group { out[path] = answer }
                return out
            }
        }
        let records = await read(Set(paths))
        var beside: Set<String> = []
        for case let .record(record) in records.values { beside.formUnion(ReplyPlaces.related(record)) }
        let related = await read(beside)
        var out: (found: [String: ReplyPlace], none: [String], failed: [String]) = ([:], [], [])
        for path in paths {
            guard case let .record(record)? = records[path] else {
                if case .failed? = records[path] { out.failed.append(path) } else { out.none.append(path) }
                continue
            }
            var with: [String: Record] = [:]
            var failed = false
            for other in ReplyPlaces.related(record) {
                switch related[other] {
                case let .record(record)?: with[other] = record
                case .failed?: failed = true
                default: break
                }
            }
            if failed {
                out.failed.append(path)
            } else if let place = ReplyPlaces.place(of: record, with: with) {
                out.found[path] = place
            } else {
                out.none.append(path)
            }
        }
        return out
    }
}
