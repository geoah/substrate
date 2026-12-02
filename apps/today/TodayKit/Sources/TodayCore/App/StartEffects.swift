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
/// 1. the thread is read from its provider. Anything newer than what the
///    owner was shown withdraws the send and keeps the words; so does a
///    read that fails;
/// 2. the receipt is handed to the outbox in `sending`, and the message
///    waits until the outbox says the repository holds it. A receipt the
///    server refuses withdraws the send: a message never goes out with
///    no record of it;
/// 3. the provider's post function is called once, under the receipt's
///    id as its idempotency key;
/// 4. the receipt is settled: `sent`, `refused` or `unknown`;
/// 5. on `sent` alone, the task is finished.
extension TodayApp {
    /// How old a receipt still `sending` is before this device marks it
    /// as in doubt, where it did not find it so at its own start: no send
    /// takes that long, so whoever was sending it is gone.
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

        // What each reply moved to.
        for (task, draft) in starts.replies.sorted(by: { $0.key < $1.key }) {
            let before = previous.starts.replies[task] ?? ReplyDraft()
            // One that may have gone, found as the records arrived or the owner looked: its thread is read.
            if draft.checking, !before.checking, let read = Self.settleRead(task, state) { out.append(read) }
            guard draft.phase != before.phase else { continue }
            switch draft.phase {
            case let .counting(sending):
                out.append(.start(.count(task: task, receipt: sending.receipt, until: sending.since.addingTimeInterval(ReplyDraft.countdown))))
            case let .reading(sending):
                out.append(
                    .start(.readThread(task: task, for: .send(receipt: sending.receipt), target: sending.target, after: draft.newest ?? draft.after)))
            case let .keeping(sending, entries):
                // Asked for once: the phase moves again when the entries are known.
                if entries.isEmpty { out.append(.start(.write([StartWrites.receipt(sending, task: task)]))) }
            case let .posting(sending):
                out.append(.start(.post(task: task, receipt: sending.receipt, target: sending.target, text: sending.text)))
            case .writing:
                if case .counting = before.phase { out.append(.start(.stopCounting(task: task))) }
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
                out.append(.start(.write([StartWrites.sent(receipt, ts: ts, url: url)] + Self.closing(previous, task: task, at: at ?? .distantPast).writes)))
            case let .refused(words):
                out.append(.start(.write([StartWrites.refused(receipt, words)])))
            case let .unknown(words):
                out.append(.start(.write([StartWrites.unknown(receipt, words)])))
            }
        case let .start(.threadRead(task, .settle(receipt), .read(messages, _), at)):
            // His own words are in the thread after the receipt's time: it went, and its task is finished.
            if let message = Self.found(receipt, in: messages, previous) {
                out.append(
                    .start(.write([StartWrites.sent(receipt, ts: message.ts, url: nil)] + Self.closing(previous, task: task, at: at ?? .distantPast).writes)))
            }
        case .records(.loaded) where !previous.starts.doubted:
            // A receipt still `sending` when the app opens was never heard of again: the message may have gone.
            let lost = Self.sending(state, before: nil)
            if !lost.isEmpty { out.append(.start(.write(lost.map { StartWrites.unknown($0, "The app closed before the send answered.") }))) }
        case let .looked(at, _, _), let .ticked(at):
            let lost = Self.sending(state, before: at.addingTimeInterval(-Self.sendingAge))
            if !lost.isEmpty { out.append(.start(.write(lost.map { StartWrites.unknown($0, "The send was never heard of again.") }))) }
        default: break
        }
        return out
    }

    /// The read that looks for a task's reply that may have gone: its
    /// thread, from a little before the receipt's time, since the device's
    /// clock and the provider's are not one.
    static func settleRead(_ task: String, _ state: State) -> Effect? {
        guard let doubt = doubts(state).first(where: { $0.task == task }), let target = doubt.target else { return nil }
        let from = Timestamp.format(doubt.receipt.at.addingTimeInterval(-Receipt.skew), precision: .seconds)
        return .start(.readThread(task: task, for: .settle(receipt: doubt.receipt.id), target: target, after: from))
    }

    /// The receipts still `sending` that no send of this run goes out
    /// under, by id: every one, or the ones from before an instant.
    static func sending(_ state: State, before: Date?) -> [String] {
        let flying = state.starts.inFlight
        return state.linked.records.values.compactMap { record -> String? in
            guard record.kind == TodayKinds.receipt, let receipt = Receipt(record), receipt.state == .sending, !flying.contains(receipt.id) else { return nil }
            if let before, receipt.at >= before { return nil }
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
        case let .post(_, receipt, _, _): "starts.post:" + receipt
        case .write: nil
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
            return .once {
                guard let client = await source.current() else {
                    return .start(.threadRead(task: task, for: purpose, .failed("You are signed out."), at: clock.now))
                }
                let read = await Functions.readThread(client, target, after: after, app: Self.appName)
                return .start(.threadRead(task: task, for: purpose, read, at: clock.now))
            }
        case let .count(task, receipt, until):
            return .once {
                guard (try? await clock.sleep(until: until)) != nil, !Task.isCancelled else { return nil }
                return .start(.due(task: task, receipt: receipt, at: clock.now))
            }
        case .stopCounting:
            return .cancel
        case let .post(task, receipt, target, text):
            return .once {
                guard let client = await source.current() else {
                    return .start(.posted(task: task, receipt: receipt, .refused("You are signed out."), at: clock.now))
                }
                let outcome = await Functions.post(client, target, text: text, key: receipt, app: Self.appName) { seconds in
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
        }
    }

    /// What a change of sign-in ends: a post whose answer was dropped may
    /// have gone, and a read that never answered did not read.
    public func ownEnded(bySessionChange effect: Effect) -> Event? {
        guard case let .start(effect) = effect else { return nil }
        switch effect {
        case let .post(task, receipt, _, _):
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
