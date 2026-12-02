import Foundation
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens

/// Why a thread is read live.
public enum ReadPurpose: Codable, Equatable, Hashable, Sendable {
    /// The reply was opened: what was said since the ask.
    case open
    /// The ten seconds are over: anything newer than what was shown
    /// withdraws the send.
    case send(receipt: String)
    /// A reply that may have gone is looked for.
    case settle(receipt: String)
}

/// What happens where each thing starts, as the root folds it
/// (`TodayApp.Event.start`).
public enum StartEvent: Codable, Equatable, Sendable {
    /// What the device kept: where replies go, and what was typed.
    case kept(StartsKept?)
    /// The places of the records asked for: the ones found, the ones that
    /// take no reply, and the ones that could not be read.
    case placesRead([String: ReplyPlace], none: [String], failed: [String])
    /// A task's reply was opened. `reads` starts a live read of its thread.
    case replyOpened(task: String, target: ReplyTarget?, after: String?, reads: Bool)
    case typed(task: String, text: String)
    /// Send was pressed and may go: the ten seconds begin.
    case counting(task: String, ReplyDraft.Sending)
    /// Send was pressed and may not go: why, and what was in the field.
    case notSent(task: String, text: String?, words: String)
    case stopped(task: String)
    /// The ten seconds are over, at this instant on the device's clock.
    case due(task: String, receipt: String, at: Date)
    /// A live read answered.
    case threadRead(task: String, for: ReadPurpose, ThreadRead, at: Date?)
    /// How the post ended.
    case posted(task: String, receipt: String, PostOutcome, at: Date?)
    /// A reply that may have gone is looked for in its thread.
    case checking(task: String)
    /// The owner said a reply that may have gone did not: its words come
    /// back to the field.
    case notGone(task: String, receipt: String, text: String)
    /// The owner went to a task's place.
    case placeOpened(task: String, at: Date)
}

/// What an applied event asks the device or the server for
/// (`TodayApp.Effect.start`).
public enum StartEffect: Equatable, Sendable {
    case loadKept
    case saveKept(StartsKept)
    /// The places of these records are read, for where a reply goes.
    case readPlaces([String])
    /// A thread is read from its provider now.
    /// - Parameter after: a message's id or an instant: what came after it.
    case readThread(task: String, for: ReadPurpose, target: ReplyTarget, after: String?)
    /// The ten seconds, which end as `StartEvent.due`.
    case count(task: String, receipt: String, until: Date)
    case stopCounting(task: String)
    /// The message is posted as the owner, under the receipt's id.
    case post(task: String, receipt: String, target: ReplyTarget, text: String)
    /// Writes for the outbox, in order. Their entries' ids are minted as
    /// they are handed over: an effect is a value and mints nothing.
    case write([LocalWrite])
}

// The engine of it: what each event leaves in the state. Pure, as the
// root's own is.
extension TodayApp {
    static let cannotRead = "Could not read the thread just now."

    func applyStart(_ event: StartEvent, to next: inout State, from previous: State) {
        switch event {
        case let .kept(kept):
            next.starts.keptRead = true
            guard let kept else { break }
            // What was read or typed since the app opened stands over what the device kept.
            next.starts.places = kept.places.merging(next.starts.places) { _, read in read }
            for (task, text) in kept.drafts where next.starts.replies[task]?.text.isEmpty ?? true {
                next.starts.replies[task, default: ReplyDraft()].text = text
            }
        case let .placesRead(found, none, failed):
            next.starts.places.merge(found) { _, read in read }
            next.starts.placesNone.formUnion(none)
            next.starts.placesFailed.formUnion(failed)
            next.starts.placesAsking = []
        case let .replyOpened(task, target, after, reads):
            var draft = next.starts.replies[task] ?? ReplyDraft()
            draft.target = target
            draft.after = after
            if reads, target != nil {
                draft.reading = true
                draft.readProblem = nil
            }
            next.starts.replies[task] = draft
        case let .typed(task, text):
            next.starts.replies[task, default: ReplyDraft()].text = text
        case let .counting(task, sending):
            var draft = next.starts.replies[task] ?? ReplyDraft()
            guard draft.phase == .writing else { break }
            draft.text = sending.text
            draft.phase = .counting(sending)
            draft.notice = nil
            next.starts.replies[task] = draft
        case let .notSent(task, text, words):
            var draft = next.starts.replies[task] ?? ReplyDraft()
            if let text { draft.text = text }
            draft.notice = words
            next.starts.replies[task] = draft
        case let .stopped(task):
            if case .counting? = next.starts.replies[task]?.phase { next.starts.replies[task]?.phase = .writing }
        case let .due(task, receipt, at):
            guard case let .counting(sending)? = next.starts.replies[task]?.phase, sending.receipt == receipt else { break }
            if at.timeIntervalSince(sending.since) > ReplyDraft.countdown + ReplyDraft.late {
                // The app was not running when the ten seconds ended: nothing goes out on the way back to it.
                withdraw(task, "The app was away when the ten seconds ended. Not sent.", in: &next)
            } else {
                next.starts.replies[task]?.phase = .reading(sending)
            }
        case let .threadRead(task, purpose, read, at):
            applyRead(task, purpose, read, at: at, to: &next)
        case let .posted(task, receipt, outcome, at):
            let sending = next.starts.replies[task]?.phase.sending.flatMap { $0.receipt == receipt ? $0 : nil }
            if case .sent = outcome {
                finished(task, at: at ?? sending?.since ?? .distantPast, in: &next, from: previous)
                break
            }
            guard sending != nil, var draft = next.starts.replies[task] else { break }
            draft.phase = .writing
            if case let .refused(words) = outcome {
                draft.notice = "Not sent. " + words
            } else {
                // The receipt says it from here: the row reads it, and offers no second Send.
                draft.notice = nil
                draft.notFoundAt = nil
                draft.checkProblem = nil
            }
            next.starts.replies[task] = draft
        case let .checking(task):
            next.starts.replies[task, default: ReplyDraft()].checking = true
            next.starts.replies[task]?.checkProblem = nil
        case let .notGone(task, _, text):
            var draft = next.starts.replies[task] ?? ReplyDraft()
            if draft.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { draft.text = text }
            draft.notFoundAt = nil
            draft.checkProblem = nil
            draft.notice = nil
            next.starts.replies[task] = draft
        case let .placeOpened(task, at):
            next.starts.opened = StartsState.Opened(task: task, at: at)
        }
    }

    /// A send is taken back before anything went out: the field is the
    /// owner's again, with its words, and the row says why.
    private func withdraw(_ task: String, _ words: String, in next: inout State) {
        next.starts.replies[task]?.phase = .writing
        next.starts.replies[task]?.notice = words
    }

    private func applyRead(_ task: String, _ purpose: ReadPurpose, _ read: ThreadRead, at: Date?, to next: inout State) {
        guard var draft = next.starts.replies[task] else { return }
        defer { if next.starts.replies[task] != nil { next.starts.replies[task] = draft } }
        // The provider has no live read: nothing is sent through it, here or on any other task.
        if read == .unavailable, let provider = draft.phase.sending?.target.provider ?? draft.target?.provider { next.starts.noLiveRead.insert(provider) }
        switch purpose {
        case .open:
            draft.reading = false
            switch read {
            case let .read(messages, more):
                let said = Self.since(draft.after, messages)
                let new = said.filter { message in !draft.shown.contains { $0.ts == message.ts } }
                draft.shown = said
                draft.more = more
                draft.readAt = at
                draft.readProblem = nil
                // Something was said while the ten seconds ran: the owner has not read it.
                if case .counting = draft.phase, !new.isEmpty {
                    draft.phase = .writing
                    draft.notice = Self.withdrawn(by: new)
                }
            case .unavailable:
                draft.target = nil
                if case .counting = draft.phase {
                    draft.phase = .writing
                    draft.notice = Self.cannotRead + " Not sent."
                }
            case .failed:
                draft.readProblem = Self.cannotRead
            }
        case let .send(receipt):
            guard case let .reading(sending) = draft.phase, sending.receipt == receipt else { return }
            switch read {
            case let .read(messages, _):
                let newer = Self.since(draft.newest ?? draft.after, messages)
                if newer.isEmpty {
                    draft.phase = .keeping(sending, entries: [])
                } else {
                    draft.shown += newer.filter { message in !draft.shown.contains { $0.ts == message.ts } }
                    draft.readAt = at ?? draft.readAt
                    draft.phase = .writing
                    draft.notice = Self.withdrawn(by: newer)
                }
            case .unavailable, .failed:
                draft.phase = .writing
                draft.notice = Self.cannotRead + " Not sent."
            }
        case let .settle(receipt):
            draft.checking = false
            switch read {
            case let .read(messages, _):
                if Self.found(receipt, in: messages, next) != nil {
                    // His own words are there after the receipt's time: it went.
                    let before = next
                    finished(task, at: at ?? .distantPast, in: &next, from: before)
                } else {
                    draft.notFoundAt = at
                    draft.checkProblem = nil
                }
            case .unavailable, .failed:
                draft.checkProblem = Self.cannotRead
            }
        }
    }

    /// The messages of a read that came after one message, the oldest first.
    static func since(_ after: String?, _ messages: [ThreadMessage]) -> [ThreadMessage] {
        guard let after else { return messages }
        return messages.filter { ReplyDraft.older(after, $0.ts) }
    }

    /// Why a send was withdrawn, by who wrote since.
    static func withdrawn(by messages: [ThreadMessage]) -> String {
        guard let last = messages.last else { return "Something was said since. Not sent." }
        return last.mine ? "You wrote there since. Not sent." : "\(last.name) wrote since. Not sent."
    }

    /// One receipt as the records hold it now.
    static func receipt(_ id: String, _ state: State) -> Receipt? {
        state.linked.records[RecordFold.key(TodayKinds.receipt, id)].flatMap(Receipt.init)
    }

    /// The message of a read that is a receipt's own: the owner's, with
    /// its words, after its time.
    static func found(_ receipt: String, in messages: [ThreadMessage], _ state: State) -> ThreadMessage? {
        guard let receipt = Self.receipt(receipt, state) else { return nil }
        return messages.first(where: receipt.isMine)
    }

    /// A reply went: its task is finished, as a tick finishes one. The
    /// record's write is the effect's; the day's notes say it at once, so
    /// the task is a row of what is done from this moment, and a
    /// suggestion is one answered "Already done".
    private func finished(_ task: String, at: Date, in next: inout State, from previous: State) {
        next.starts.replies[task] = nil
        let closing = Self.closing(previous, task: task, at: at)
        // With no instant to say it at, the record's own stamp says when, once its write has landed.
        guard var notes = next.notes, !closing.writes.isEmpty, at != .distantPast else { return }
        if closing.suggestion {
            notes.suggestedDone = (notes.suggestedDone ?? []).union([task])
        } else {
            for id in closing.done { notes.doneAt = (notes.doneAt ?? [:]).merging([id: at]) { _, new in new } }
        }
        next.notes = notes
    }

    /// What finishing a task writes, and which tasks it finishes: the task
    /// done with its open steps, in one write, as "Done" writes it; a
    /// suggestion as "Already done". Nothing for a task that is no longer
    /// open: someone finished it meanwhile.
    static func closing(_ state: State, task id: String, at: Date) -> (writes: [LocalWrite], done: [String], suggestion: Bool) {
        let zone = state.zone.flatMap(TimeZone.init(identifier:)) ?? TimeZone(identifier: "UTC")!
        let day = TodayPresenter.day(state, now: at, calendar: calendar(zone))
        guard let task = day.task(id), task.isOpen || task.isProposed, day.discovery.holds(TodayKinds.task) else { return ([], [], false) }
        let engine = DayEngine(day)
        let writes = TodayWrites(day: day, mint: { StartWrites.unminted })
        let steps = engine.openSteps(task)
        if task.isProposed {
            let closed = steps.map { writes.status($0, .done) }
            return ([closed.isEmpty ? writes.answer(task, .done) : writes.together(task, steps: closed, then: writes.answer(task, .done))], [task.id], true)
        }
        return ([writes.close(task, .done, steps: steps)], [task.id] + steps.map(\.id), false)
    }

    /// What the root's other events mean here: the receipt of a send
    /// reaching the outbox, the records arriving, the owner looking.
    func followStart(_ event: Event, to next: inout State, from previous: State) {
        switch event {
        case let .records(records):
            switch records {
            case let .wrote(write):
                // The receipt of a send, handed to the outbox: these are the entries its keeping is known by.
                for (task, draft) in next.starts.replies {
                    guard case let .keeping(sending, entries) = draft.phase, entries.isEmpty else { continue }
                    let own = write.entries.filter { $0.kind == TodayKinds.receipt && $0.recordID == sending.receipt && $0.method == .put }
                    if !own.isEmpty { next.starts.replies[task]?.phase = .keeping(sending, entries: write.entries.map(\.id)) }
                }
            case let .enqueued(_, queue, landed, _), let .queueReported(queue, landed, _):
                kept(queue: queue, landed: landed, &next)
            case let .notQueued(ids, _):
                for (task, draft) in next.starts.replies {
                    guard case let .keeping(_, entries) = draft.phase, !ids.isDisjoint(with: entries) else { continue }
                    withdraw(task, "This device could not keep a record of the send. Not sent.", in: &next)
                }
            case .loaded:
                next.starts.doubted = true
                look(&next)
            case let .linked(link):
                next.starts.placesFailed = []
                if link.online == true, previous.linked.link?.online != true { look(&next) }
            case .foregrounded:
                next.starts.placesFailed = []
            case .cleared:
                next.starts.places = [:]
                next.starts.placesNone = []
                next.starts.placesFailed = []
                next.starts.placesAsking = []
            default: break
            }
        case .looked:
            look(&next)
        case let .ticked(at):
            stale(at, &next)
        default: break
        }
        // Where replies go, a few records at a time and one batch at once, as the pages of the same records are read.
        switch event {
        case .records, .start(.kept), .start(.placesRead):
            if next.starts.placesAsking.isEmpty, next.starts.keptRead, next.linked.link?.signedIn == true, next.linked.link?.online != false {
                next.starts.placesAsking = Self.missingPlaces(next)
            }
        default: break
        }
    }

    /// What the outbox says of a send's receipt. The repository holds it:
    /// now, and not before, the message goes out. The server refused it:
    /// nothing goes out, since a message would then have gone with no
    /// record of it.
    private func kept(queue: [OutboxEntry], landed: Set<UUID>, _ next: inout State) {
        for (task, draft) in next.starts.replies {
            guard case let .keeping(sending, entries) = draft.phase, !entries.isEmpty else { continue }
            if landed.isSuperset(of: entries) {
                next.starts.replies[task]?.phase = .posting(sending)
            } else if queue.contains(where: { entries.contains($0.id) && $0.parked }) {
                withdraw(task, "The server refused to keep a record of the send. Not sent.", in: &next)
            }
        }
    }

    /// How long past the ten seconds a send may stand at each step before
    /// its answer is given up on: a read, the keeping of its receipt, the
    /// post. An answer always comes; this is for the one that never did.
    static let readPatience: TimeInterval = 90
    static let postPatience: TimeInterval = 900

    /// A send whose next step never answered is not left standing. Before
    /// the post nothing went, so it is withdrawn with its words; past it
    /// nobody knows, and the receipt, which no send goes under any more,
    /// is from then on one that may have gone.
    private func stale(_ at: Date, _ next: inout State) {
        for (task, draft) in next.starts.replies {
            guard let sending = draft.phase.sending else { continue }
            let late = at.timeIntervalSince(sending.since) - ReplyDraft.countdown
            switch draft.phase {
            case .counting where late > ReplyDraft.late:
                withdraw(task, "The app was away when the ten seconds ended. Not sent.", in: &next)
            case .reading where late > Self.readPatience:
                withdraw(task, Self.cannotRead + " Not sent.", in: &next)
            case .keeping where late > Self.readPatience:
                withdraw(task, "A record of the send could not be kept in time. Not sent.", in: &next)
            case .posting where late > Self.postPatience:
                next.starts.replies[task]?.phase = .writing
            default: break
            }
        }
    }

    /// Every reply that may have gone is looked for in its thread, where
    /// that can be read now and is not being read already.
    private func look(_ next: inout State) {
        guard next.linked.link?.signedIn == true, next.linked.link?.online != false else { return }
        for doubt in Self.doubts(next) where doubt.target != nil && next.starts.replies[doubt.task]?.checking != true {
            next.starts.replies[doubt.task, default: ReplyDraft()].checking = true
            next.starts.replies[doubt.task]?.checkProblem = nil
        }
    }

    /// The receipts that may stand for a message that went, each with its
    /// task and where its thread is read: `unknown`, or `sending` with no
    /// send of this run under it. The newest of a task alone.
    static func doubts(_ state: State) -> [(task: String, receipt: Receipt, target: ReplyTarget?)] {
        let flying = state.starts.inFlight
        var newest: [String: Receipt] = [:]
        for record in state.linked.records.values where record.kind == TodayKinds.receipt {
            guard let receipt = Receipt(record), let task = receipt.task else { continue }
            guard receipt.state == .unknown || (receipt.state == .sending && !flying.contains(receipt.id)) else { continue }
            if newest[task].map({ ($0.at, $0.id) < (receipt.at, receipt.id) }) ?? true { newest[task] = receipt }
        }
        return newest.sorted { $0.key < $1.key }.map { task, receipt in
            var target: ReplyTarget?
            if let provider = receipt.provider, let channel = receipt.channel, !state.starts.noLiveRead.contains(provider) {
                target = ReplyTarget(provider: provider, channel: channel, thread: receipt.thread, words: receipt.to ?? "")
            }
            return (task, receipt, target)
        }
    }

    /// How many records are read for where a reply goes at once.
    static let placeBatch = 8

    /// The records open tasks and suggested tasks were made from that may
    /// take a reply, and whose place the root has not read or asked for.
    static func missingPlaces(_ state: State) -> [String] {
        var wanted: Set<String> = []
        for record in state.linked.records.values where record.kind == TodayKinds.task {
            let status = record["status"]?.text ?? "open"
            guard status == "open" || status == "proposed", let path = record["origin"]?.referencePath, ReplyPlaces.takesReply(path) else { continue }
            let starts = state.starts
            if starts.places[path] == nil, !starts.placesNone.contains(path), !starts.placesFailed.contains(path) { wanted.insert(path) }
        }
        return Array(wanted.sorted().prefix(placeBatch))
    }
}

/// The writes this part makes outside a command: a receipt kept and
/// settled. Built as values with no id of their own, since an effect mints
/// none; whoever hands them to the outbox gives each entry its id.
enum StartWrites {
    /// The id of an entry not handed to the outbox yet.
    static let unminted = UUID(uuid: (0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0))

    private static var writes: RecordWrites { RecordWrites(mint: { unminted }) }

    /// The receipt of a send, kept before the message leaves.
    static func receipt(_ sending: ReplyDraft.Sending, task: String) -> LocalWrite {
        writes.create(
            TodayKinds.receipt, sending.receipt,
            properties: [
                "task": TodayWrites.reference("\(TodayKinds.task)/\(task)"), "act": "reply", "to": .string(sending.target.words),
                "text": .string(sending.text), "target": sending.target.json, "state": .string(Receipt.State.sending.rawValue), "approved": "send",
                "at": TodayWrites.stamp(sending.since),
            ])
    }

    /// How a receipt ended.
    static func settle(_ receipt: String, _ change: JSONObject) -> LocalWrite {
        writes.change(TodayKinds.receipt, receipt, properties: change, version: nil)
    }

    static func sent(_ receipt: String, ts: String?, url: String?) -> LocalWrite {
        var change: JSONObject = ["state": .string(Receipt.State.sent.rawValue), "error": .null]
        if let ts { change["result"] = .object(url.map { ["ts": .string(ts), "permalink": .string($0)] } ?? ["ts": .string(ts)]) }
        if let url { change["url"] = .string(url) }
        return settle(receipt, change)
    }

    static func refused(_ receipt: String, _ words: String) -> LocalWrite {
        settle(receipt, ["state": .string(Receipt.State.refused.rawValue), "error": .string(words)])
    }

    static func unknown(_ receipt: String, _ words: String) -> LocalWrite {
        settle(receipt, ["state": .string(Receipt.State.unknown.rawValue), "error": .string(words)])
    }

    /// A write with an id on each entry, as the outbox takes it.
    static func minted(_ write: LocalWrite, _ mint: () -> UUID) -> LocalWrite {
        var out = write
        for index in out.entries.indices { out.entries[index].id = mint() }
        return out
    }
}
