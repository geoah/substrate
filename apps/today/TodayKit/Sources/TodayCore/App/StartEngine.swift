import Foundation
import SubstrateCore
import SubstrateLocal
import SubstrateRuntime
import SubstrateScreens

/// Why a thread is read live.
public enum ReadPurpose: Codable, Equatable, Hashable, Sendable {
    /// The reply was opened: what was said since the ask.
    case open
    /// The receipt of a send is kept: anything newer than what the owner
    /// had been shown when Send was pressed withdraws it, and nothing new
    /// posts it at once.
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
    /// - Parameters:
    ///   - at: when the answer came, on the device's clock; nil where no
    ///     clock was read.
    ///   - asked: when the read was made. A look for a reply that may have
    ///     gone counts by this one: what the thread held when it was read.
    case threadRead(task: String, for: ReadPurpose, ThreadRead, at: Date?, asked: Date? = nil)
    /// How the post ended.
    case posted(task: String, receipt: String, PostOutcome, at: Date?)
    /// A reply that may have gone is looked for in its thread.
    case checking(task: String)
    /// The owner said a reply that may have gone did not: its words come
    /// back to the field.
    case notGone(task: String, receipt: String, text: String)
    /// The owner said a reply that may have gone went, having opened its
    /// thread from the row: the receipt is sent by their word, and the
    /// task is finished as on any sent reply.
    case saidWent(task: String, receipt: String, at: Date)
    /// The owner went to a task's place.
    case placeOpened(task: String, at: Date)
    /// One of the other answers under a reply's field was picked, or none
    /// is any more.
    case answerPicked(task: String, ReplyAnswer?)
    /// The app is no longer in front: every send not yet with the provider
    /// is taken back.
    case leftFront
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
    /// - Parameter by: the instant past which the call is not made: the
    ///   work reads the clock as it starts, so a post asked for before the
    ///   app was left is not made on the way back to it.
    case post(task: String, receipt: String, target: ReplyTarget, text: String, by: Date)
    /// Writes for the outbox, in order. Their entries' ids are minted as
    /// they are handed over: an effect is a value and mints nothing.
    case write([LocalWrite])
    /// Writes of a receipt that the server refused because the record had
    /// moved are dropped from the outbox, by their ids: the record is
    /// read again, and nothing is sent over what another writer wrote.
    case resolve([UUID])
}

// The engine of it: what each event leaves in the state. Pure, as the
// root's own is: it holds no clock, so every instant it weighs came with
// the event, read off the device's clock where the event was made.
extension TodayApp {
    static let cannotRead = "Could not read the thread just now."
    /// The message a read was made under is gone: the asked message, or
    /// the first of its thread. Not a read to make again.
    static let askGone = "The message this answers is no longer there."
    static let askGoneLook = askGone + " Open the thread to look."
    static let tookTooLong = "It took too long."
    static let wasAway = "You left the app."
    static let taskClosed = "This task was closed."
    static let signInChanged = "The sign-in changed."
    static let wasCleared = "What this device kept was cleared."
    static let hadGone = "The earlier reply had gone after all."

    /// How long the whole run from zero to the post starting may take: the
    /// receipt kept, the thread read. Past it the send is taken back.
    static let runLimit: TimeInterval = 30
    /// How long after its read answered the post may still start. Past it
    /// the read is too old to post against.
    static let postWindow: TimeInterval = 5
    /// How long after a post began a look at its thread must be made to
    /// count as not finding it: the provider's function may run for
    /// thirty seconds, and the message is there only when it has.
    static let postSettles: TimeInterval = 45
    /// The same for a reply this run did not post, counted from when this
    /// device first knew of it by its own clock: whoever is sending it
    /// may still have the whole run before the post, then the post. No
    /// clock of another device is read for it.
    static let seenSettles: TimeInterval = runLimit + postSettles
    /// How long after a post was recorded as in doubt a look must be made
    /// to count as not finding it, whenever the post could last have
    /// begun. A request can reach the server long after it was handed
    /// over, and the function's own thirty seconds start there: a post
    /// the device gave up on may still land that much later.
    static let doubtSettles: TimeInterval = 30

    static let partlyRead = "The thread holds more than could be read from here. Open it to look."
    static let cannotTell = "You wrote there since, and this reply cannot be told from that by its words. Open the thread to look."

    /// The instant past which a send's post is not started: the earlier of
    /// the run's limit from zero and the window from its read's answer.
    static func postBy(_ sending: ReplyDraft.Sending) -> Date {
        let zero = sending.zero ?? sending.since.addingTimeInterval(ReplyDraft.countdown)
        return min(zero.addingTimeInterval(runLimit), (sending.readAt ?? zero).addingTimeInterval(postWindow))
    }

    /// Whether a task still takes a reply: it is there, and open or
    /// suggested. One ticked done, dropped or answered "Not mine" while
    /// its reply was on the way, here or on another device, does not.
    static func takesReply(_ task: String, _ state: State) -> Bool {
        guard let record = state.linked.records[RecordFold.key(TodayKinds.task, task)] else { return false }
        let status = record["status"]?.text ?? "open"
        return status == "open" || status == "proposed"
    }

    func applyStart(_ event: StartEvent, to next: inout State, from previous: State) {
        switch event {
        case let .kept(kept):
            next.starts.keptRead = true
            guard let kept else { break }
            next.starts.sends.formUnion(kept.sends)
            // The earlier sight stands: what this run saw before the file was read is no later than now.
            next.starts.sendingSeen.merge(kept.seen) { min($0, $1) }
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
            draft.began = sending.since
            next.starts.replies[task] = draft
        case let .notSent(task, text, words):
            var draft = next.starts.replies[task] ?? ReplyDraft()
            if let text { draft.text = text }
            draft.notice = words
            next.starts.replies[task] = draft
        case let .stopped(task):
            if case .counting? = next.starts.replies[task]?.phase { next.starts.replies[task]?.phase = .writing }
        case let .due(task, receipt, at):
            guard case var .counting(sending)? = next.starts.replies[task]?.phase, sending.receipt == receipt else { break }
            if at.timeIntervalSince(sending.since) > ReplyDraft.countdown + ReplyDraft.late {
                // The app was not running when the ten seconds ended: nothing goes out on the way back to it.
                withdraw(task, Self.wasAway, in: &next)
            } else if !Self.takesReply(task, next) {
                withdraw(task, Self.taskClosed, in: &next)
            } else {
                // Zero. From here the receipt is kept first, so that when the thread has been read nothing slow
                // stands between that read and the post.
                sending.zero = at
                next.starts.replies[task]?.phase = .keeping(sending, entries: [])
                // The device's own from here: kept, so the next launch knows which sends it left on their way.
                next.starts.sends.insert(receipt)
            }
        case let .threadRead(task, purpose, read, at, asked):
            applyRead(task, purpose, read, at: at, asked: asked, to: &next)
        case let .posted(task, receipt, outcome, at):
            let sending = next.starts.replies[task]?.phase.sending.flatMap { $0.receipt == receipt ? $0 : nil }
            if case .sent = outcome {
                finished(task, at: at ?? sending?.since ?? .distantPast, in: &next, from: previous)
                break
            }
            if case let .withdrawn(why) = outcome { next.starts.withdrawn[receipt] = why }
            guard sending != nil, var draft = next.starts.replies[task] else { break }
            draft.phase = .writing
            switch outcome {
            case let .refused(words): draft.notice = "Not sent. " + words
            case let .withdrawn(why): draft.notice = why + ReplyDraft.notSent
            case .unknown, .sent:
                // The receipt says it from here: the row reads it, and offers no second Send. A look counts
                // from the instant its post could last have begun, which the draft holds since then, and no
                // earlier than thirty seconds after this, the moment the doubt is recorded.
                draft.notice = nil
                draft.looks(for: receipt)
                Self.doubted(&draft, at: at)
            }
            next.starts.replies[task] = draft
        case let .checking(task):
            guard let doubt = Self.doubts(next).first(where: { $0.task == task }), Self.looksAgain(doubt, next) else { break }
            Self.look(for: doubt.receipt.id, task, in: &next)
        case let .notGone(task, _, text):
            var draft = next.starts.replies[task] ?? ReplyDraft()
            if draft.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { draft.text = text }
            draft.notFoundAt = nil
            draft.checkProblem = nil
            draft.undecided = nil
            draft.unmatched = []
            draft.openedAt = nil
            draft.notice = nil
            next.starts.replies[task] = draft
        case let .saidWent(task, _, at):
            finished(task, at: at, in: &next, from: previous)
        case let .placeOpened(task, at):
            next.starts.opened = StartsState.Opened(task: task, at: at)
            // The place of a task made from a chat message is its thread. Opened while a reply to it may have
            // gone, it is the owner's own look for that reply: what their word about it rests on where no look of
            // the app's can settle it. A reply this device has no time for yet is known of from now.
            if let doubt = Self.doubts(next).first(where: { $0.task == task }) {
                var draft = next.starts.replies[task] ?? ReplyDraft()
                draft.looks(for: doubt.receipt.id)
                if draft.settlesFrom == nil { draft.settlesFrom = at.addingTimeInterval(Self.seenSettles) }
                draft.openedAt = at
                next.starts.replies[task] = draft
            }
        case let .answerPicked(task, answer):
            // A pick alone is not worth a row in the state: one taken back from nothing leaves none.
            if answer != nil || next.starts.replies[task] != nil { next.starts.replies[task, default: ReplyDraft()].answer = answer }
        case .leftFront:
            // Nobody is there to read a message that arrives, or to press Stop. The system may go on running the
            // app for seconds, and a Mac never stops it, so no late instant would say that the owner left: the
            // send is taken back here, in the words for having been away. One already with the provider is past
            // taking back, and its own answer ends it.
            for (task, draft) in next.starts.replies where draft.phase.withdrawable != nil { withdraw(task, Self.wasAway, in: &next) }
        }
    }

    /// A send is taken back before anything went out: the field is the
    /// owner's again, with its words, and the row says why. Past zero its
    /// receipt was asked to be kept, so the run remembers that it took
    /// this one back and why, and the effects settle the record as not
    /// sent (`StartEffects`).
    /// - Parameter kept: the receipt is with the outbox or the server, so
    ///   there is a record to settle. False where the device or the server
    ///   never took it.
    private func withdraw(_ task: String, _ why: String, kept: Bool = true, in next: inout State) {
        guard var draft = next.starts.replies[task] else { return }
        Self.withdraw(&draft, why, kept: kept, in: &next)
        next.starts.replies[task] = draft
    }

    private static func withdraw(_ draft: inout ReplyDraft, _ why: String, kept: Bool = true, in next: inout State) {
        if kept, let sending = draft.phase.withdrawable, sending.zero != nil { next.starts.withdrawn[sending.receipt] = why }
        draft.phase = .writing
        draft.notice = why + ReplyDraft.notSent
    }

    /// What this device keeps of where things start is forgotten: what
    /// was typed and not sent, where replies go, the place opened last and
    /// the sends it called its own. A send not yet with the provider was
    /// taken back first. One that is with the provider is past that: it
    /// stands until its answer, with none of its words kept beside it.
    private func forget(_ next: inout State) {
        next.starts.replies = next.starts.replies.compactMapValues { draft in
            guard case .posting = draft.phase else { return nil }
            var bare = ReplyDraft()
            bare.phase = draft.phase
            bare.target = draft.target
            bare.after = draft.after
            bare.checkFor = draft.checkFor
            bare.settlesFrom = draft.settlesFrom
            return bare
        }
        next.starts.places = [:]
        next.starts.placesNone = []
        next.starts.placesFailed = []
        next.starts.placesAsking = []
        next.starts.sends = []
        next.starts.sendingSeen = [:]
        next.starts.opened = nil
    }

    /// A post ended in doubt at this instant: a look that does not find
    /// the reply counts no earlier than `doubtSettles` after it, as well
    /// as by when the post could last have begun. With no instant (the
    /// sign-in changed under the post, and no clock was read) nothing is
    /// known of when: the reply is known of from the next instant the
    /// device reads, as one this run did not post is (`seen`).
    private static func doubted(_ draft: inout ReplyDraft, at: Date?) {
        guard let at else {
            draft.settlesFrom = nil
            return
        }
        draft.settlesFrom = max(draft.settlesFrom ?? at.addingTimeInterval(seenSettles), at.addingTimeInterval(doubtSettles))
    }

    /// A look for a reply that may have gone begins: for this receipt, and
    /// with what a look for another one found forgotten.
    private static func look(for receipt: String, _ task: String, in next: inout State) {
        var draft = next.starts.replies[task] ?? ReplyDraft()
        draft.looks(for: receipt)
        draft.checking = true
        draft.checkProblem = nil
        draft.undecided = nil
        draft.unmatched = []
        next.starts.replies[task] = draft
    }

    /// Whether a doubt's thread is looked in again: it can be read from
    /// here, and no look found the message it hangs under gone.
    static func looksAgain(_ doubt: (task: String, receipt: Receipt, target: ReplyTarget?), _ state: State) -> Bool {
        guard doubt.target != nil else { return false }
        guard let draft = state.starts.replies[doubt.task], draft.checkFor == doubt.receipt.id else { return true }
        return draft.undecided != .gone
    }

    private func applyRead(_ task: String, _ purpose: ReadPurpose, _ answered: ThreadRead, at: Date?, asked: Date?, to next: inout State) {
        guard var draft = next.starts.replies[task] else { return }
        defer { if next.starts.replies[task] != nil { next.starts.replies[task] = draft } }
        // One message a `ts`, the oldest first, wherever a read's answer is taken.
        let read: ThreadRead = if case let .read(messages, more) = answered { .read(ThreadMessage.ordered(messages), more: more) } else { answered }
        // The provider has no live read: nothing is sent through it, here or on any other task.
        if read == .unavailable, let provider = draft.phase.sending?.target.provider ?? draft.target?.provider { next.starts.noLiveRead.insert(provider) }
        switch purpose {
        case .open:
            draft.reading = false
            switch read {
            case let .read(messages, more):
                draft.shown = Self.since(draft.after, messages)
                draft.more = more
                draft.readAt = at
                draft.readProblem = nil
                // Whenever this read answers before the post has started, a message newer than the one the
                // owner had been shown when Send was pressed takes the send back: he pressed without reading it.
                if let sending = draft.phase.withdrawable {
                    let newer = Self.since(sending.shown, messages)
                    if !newer.isEmpty { Self.withdraw(&draft, Self.withdrawn(by: newer), in: &next) }
                }
            case .unavailable:
                draft.target = nil
                if draft.phase.withdrawable != nil { Self.withdraw(&draft, Self.cannotRead, in: &next) }
            case .failed:
                draft.readProblem = Self.cannotRead
            case .gone:
                // Said in its own words, in place. The provider reads live as before, so nothing else changes
                // for it; a send that was on its way had not been shown this.
                draft.readProblem = Self.askGone
                if draft.phase.withdrawable != nil { Self.withdraw(&draft, Self.askGone, in: &next) }
            }
        case let .send(receipt):
            guard case var .reading(sending) = draft.phase, sending.receipt == receipt else { return }
            switch read {
            case let .read(messages, _):
                // Held against what the owner had been shown when Send was pressed, and nothing else.
                let newer = Self.since(sending.shown, messages)
                if !newer.isEmpty {
                    draft.shown = ThreadMessage.ordered(draft.shown + newer)
                    draft.readAt = at ?? draft.readAt
                    Self.withdraw(&draft, Self.withdrawn(by: newer), in: &next)
                } else if let at, let zero = sending.zero, at.timeIntervalSince(zero) <= Self.runLimit {
                    if Self.takesReply(task, next) {
                        // Clean, in time, and the task still wants it: the post is asked for by this same event.
                        sending.readAt = at
                        draft.phase = .posting(sending)
                        // Should it end in doubt, a look that does not find it counts once the post has had its time.
                        draft.looks(for: receipt)
                        draft.settlesFrom = Self.postBy(sending).addingTimeInterval(Self.postSettles)
                    } else {
                        Self.withdraw(&draft, Self.taskClosed, in: &next)
                    }
                } else {
                    // The answer came with no instant, or later than the run may take: the app was left meanwhile.
                    Self.withdraw(&draft, Self.tookTooLong, in: &next)
                }
            case .unavailable, .failed:
                Self.withdraw(&draft, Self.cannotRead, in: &next)
            case .gone:
                Self.withdraw(&draft, Self.askGone, in: &next)
            }
        case let .settle(receipt):
            // A look for a receipt this row no longer doubts says nothing.
            guard draft.checkFor == nil || draft.checkFor == receipt else { return }
            draft.looks(for: receipt)
            draft.checking = false
            // When the thread was read: the instant the read was made, else no later than its limit before the answer.
            let made = asked ?? at.map { $0.addingTimeInterval(-Functions.readTimeout) }
            if draft.settlesFrom == nil, let made { draft.settlesFrom = made.addingTimeInterval(Self.seenSettles) }
            switch read {
            case let .read(messages, more):
                if Self.found(receipt, in: messages, next) != nil {
                    // His own words are there, after where the thread ended before the send: it went. Said not to
                    // have gone meanwhile, and sent again: that second send, where it can still be, is taken back.
                    if draft.phase.withdrawable != nil {
                        Self.withdraw(&draft, Self.hadGone, in: &next)
                        next.starts.replies[task] = draft
                    }
                    let before = next
                    finished(task, at: at ?? .distantPast, in: &next, from: before)
                } else {
                    Self.notFound(receipt, messages, more: more, made: made, at: at, &draft, next)
                }
            case .unavailable, .failed:
                draft.checkProblem = Self.cannotRead
            case .gone:
                // The thread this reply went into hangs under a message that is gone: no look will read it, so
                // none is made again.
                draft.early = false
                draft.checkProblem = Self.askGoneLook
                draft.undecided = .gone
            }
        }
    }

    /// What a look that did not find the reply says, in this order:
    /// - made too soon after the post, nothing: the message may not be
    ///   there yet, and the thread is read again once a miss would count;
    /// - it left older messages out, where the reply would be: no miss;
    /// - the owner wrote there since in words that are not the reply's:
    ///   never a miss, since what a provider gives back is not always what
    ///   was typed. The row says it cannot tell and shows those messages;
    /// - else, and only then, a miss.
    private static func notFound(
        _ receipt: String, _ messages: [ThreadMessage], more: Bool, made: Date?, at: Date?, _ draft: inout ReplyDraft, _ state: State
    ) {
        draft.notFoundAt = nil
        draft.checkProblem = nil
        draft.undecided = nil
        draft.unmatched = []
        draft.early = false
        guard let made, let from = draft.settlesFrom, made >= from else {
            draft.early = true
            return
        }
        let own = Self.receipt(receipt, state).map { kept in messages.filter(kept.mayBeMine) } ?? []
        if more {
            draft.checkProblem = Self.partlyRead
            draft.undecided = .partly
        } else if !own.isEmpty {
            draft.checkProblem = Self.cannotTell
            draft.undecided = .cannotTell
            draft.unmatched = own
        } else {
            draft.notFoundAt = at ?? made
        }
    }

    /// The messages of a read that came after one message, the oldest first.
    static func since(_ after: String?, _ messages: [ThreadMessage]) -> [ThreadMessage] {
        guard let after else { return messages }
        return messages.filter { ReplyDraft.older(after, $0.ts) }
    }

    /// Why a send was withdrawn, by who wrote since.
    static func withdrawn(by messages: [ThreadMessage]) -> String {
        guard let last = messages.last else { return "Something was said since." }
        return last.mine ? "You wrote there since." : "\(last.name) wrote since."
    }

    /// One receipt as the records hold it now.
    static func receipt(_ id: String, _ state: State) -> Receipt? {
        state.linked.records[RecordFold.key(TodayKinds.receipt, id)].flatMap(Receipt.init)
    }

    /// The message of a read that is a receipt's own: the owner's, with
    /// its words, after the message the thread ended with before it went.
    static func found(_ receipt: String, in messages: [ThreadMessage], _ state: State) -> ThreadMessage? {
        guard let receipt = Self.receipt(receipt, state) else { return nil }
        return messages.first(where: receipt.isMine)
    }

    /// A reply went: its task is finished, as a tick finishes one. The
    /// record's write is the effect's; the day's notes say it at once, so
    /// the task is a row of what is done from this moment. A suggestion is
    /// one too, as a suggestion ticked from its row is: the owner answered
    /// it here and now, and every other device lists it by its record. It
    /// was never a task of theirs, so a widget's count leaves it out
    /// (`suggestedTicked`).
    private func finished(_ task: String, at: Date, in next: inout State, from previous: State) {
        next.starts.replies[task] = nil
        let closing = Self.closing(previous, task: task, at: at)
        // With no instant to say it at, the record's own stamp says when, once its write has landed.
        guard var notes = next.notes, !closing.writes.isEmpty, at != .distantPast else { return }
        for id in closing.done { notes.doneAt = (notes.doneAt ?? [:]).merging([id: at]) { _, new in new } }
        if closing.suggestion { notes.suggestedTicked = (notes.suggestedTicked ?? []).union([task]) }
        next.notes = notes
    }

    /// What finishing a task writes, and which tasks it finishes: the task
    /// done with its open steps, in one write, as "Done" writes it; a
    /// suggestion as "Done". Nothing for a task that is no longer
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
                // A write of a receipt's standing the server refused because the record had moved: what it wanted
                // is remembered, and weighed against the record once that is read again.
                for entry in Self.conflicts(queue) {
                    guard let wanted = entry.properties else { continue }
                    let held = next.starts.settling[entry.recordID]
                    if Self.rank(wanted) >= held.map(Self.rank) ?? -1 { next.starts.settling[entry.recordID] = wanted }
                }
            case let .changed(key, _):
                // Read again. What follows is the effects': the write is made again on the version now seen, where
                // it still says more than the record does.
                if let reference = RecordReference(path: key), reference.kind == TodayKinds.receipt { next.starts.settling[reference.recordID] = nil }
            case let .notQueued(ids, _):
                for (task, draft) in next.starts.replies {
                    guard case let .keeping(_, entries) = draft.phase, !ids.isDisjoint(with: entries) else { continue }
                    withdraw(task, "This device could not keep a record of the send.", kept: false, in: &next)
                }
            case .loaded:
                look(&next)
            case let .linked(link):
                next.starts.placesFailed = []
                // The session ended or became another: a send made under the one before does not go out under
                // this one. One already with the provider is past taking back, and its own answer ends it.
                if Self.sessionEnded(from: previous.linked.link, to: link) {
                    for (task, draft) in next.starts.replies where draft.phase.withdrawable != nil { withdraw(task, Self.signInChanged, in: &next) }
                }
                // Signed out: nothing typed here, and nothing of where replies go, stays on the device.
                if previous.linked.link?.signedIn == true, !link.signedIn {
                    forget(&next)
                    next.starts.said = [:]
                }
                if link.online == true, previous.linked.link?.online != true { look(&next) }
            case .foregrounded:
                next.starts.placesFailed = []
            case .cleared:
                // The owner cleared what the device kept: the words typed and not sent go with the rest.
                for (task, draft) in next.starts.replies where draft.phase.withdrawable != nil { withdraw(task, Self.wasCleared, in: &next) }
                forget(&next)
            default: break
            }
        case let .looked(at, _, _):
            seen(at, &next)
            sighted(at, &next)
            look(&next)
        case let .ticked(at):
            stale(at, &next)
            seen(at, &next)
            sighted(at, &next)
        default: break
        }
        // A send taken back is remembered until its record says how it ended.
        if case .records = event, !next.starts.withdrawn.isEmpty {
            next.starts.withdrawn = next.starts.withdrawn.filter { id, _ in Self.receipt(id, next).map { $0.state == .sending } ?? true }
        }
        // The device's own sends are its own until their records say how they ended. Once both the records and
        // what the device kept are read, the ones it left on their way are marked (the effects' part).
        if next.linked.loaded, next.starts.keptRead {
            if case .records = event, !next.starts.sends.isEmpty {
                let flying = Set(next.starts.replies.values.compactMap(\.phase.sending?.receipt))
                next.starts.sends = next.starts.sends.filter { id in Self.receipt(id, next).map { $0.state == .sending } ?? flying.contains(id) }
            }
            next.starts.doubted = true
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

    /// The writes of a receipt's standing that the outbox holds as
    /// refused because the record had moved since the version they were
    /// made on.
    static func conflicts(_ queue: [OutboxEntry]) -> [OutboxEntry] {
        queue.filter { $0.kind == TodayKinds.receipt && $0.method == .patch && $0.parked && $0.conflict }
    }

    /// How much the state a change writes says (`Receipt.State.rank`).
    static func rank(_ change: JSONObject) -> Int { change["state"]?.text.flatMap(Receipt.State.init(rawValue:))?.rank ?? -1 }

    /// A change of a receipt's standing as a write, or nil where it would
    /// say no more than the record already does: a receipt that is `sent`
    /// is never changed again, and one a device knows not to have gone is
    /// not put back in doubt by another. It is an edit on the version this
    /// device holds of the record, so a record another writer moved since
    /// refuses it, and it is weighed again once the record is read.
    ///
    /// Nor is it made where it would say less than this device's own
    /// writes of the receipt already say (`most`). The outbox sends an
    /// edit on the version the device's own last write made, so the
    /// server's check of the version does not stand between two writes of
    /// one device: a write that says less, queued behind one that says
    /// more, would land over it.
    /// - Parameter said: the most this device asked each receipt to say
    ///   before this step; nil reads it from `state`.
    static func settle(_ receipt: String, _ change: JSONObject, in state: State, after said: [String: Receipt.State]? = nil) -> LocalWrite? {
        let record = state.linked.records[RecordFold.key(TodayKinds.receipt, receipt)]
        let says = rank(change)
        if let held = record.flatMap(Receipt.init), says <= held.state.rank { return nil }
        if says < most(receipt, in: state, after: said ?? state.starts.said) { return nil }
        return StartWrites.settle(receipt, change, seen: record?.version)
    }

    /// The most this device's own writes of a receipt say, as a rank: what
    /// it asked for since the app opened, laid over the record or not
    /// yet, and what waits in the outbox. A write the server turned down
    /// because the record had moved counts, though the records do not show
    /// it: it is made again once the record is read. One the server
    /// refused for itself does not: it will never land as it is.
    static func most(_ receipt: String, in state: State, after said: [String: Receipt.State]) -> Int {
        var most = said[receipt]?.rank ?? -1
        for entry in state.linked.queue where entry.kind == TodayKinds.receipt && entry.recordID == receipt && (!entry.parked || entry.conflict) {
            most = max(most, entry.properties.map(rank) ?? -1)
        }
        return most
    }

    /// What a step has this device say of receipts is remembered: the
    /// writes laid over the records in it, and the ones its effects ask
    /// the outbox for, which are laid over only when they are handed
    /// there. Between the asking and the handing the record still reads
    /// as before, so without this a second write could be weighed against
    /// it and say less.
    func remember(_ event: Event, in next: inout State, from previous: State) {
        var writes: [LocalWrite] = []
        if case let .records(.wrote(write)) = event { writes.append(write) }
        // The same effects the runtime is handed for this step: they read what was said before it, never what
        // is noted here, so both come out alike.
        for case let .start(.write(asked)) in startEffects(of: event, on: next, from: previous) { writes += asked }
        for entry in writes.flatMap(\.entries) where entry.kind == TodayKinds.receipt {
            guard let state = entry.properties?["state"]?.text.flatMap(Receipt.State.init(rawValue:)) else { continue }
            if state.rank > next.starts.said[entry.recordID]?.rank ?? -1 { next.starts.said[entry.recordID] = state }
        }
    }

    /// Whether the session a send was made under is over: signed out, or
    /// signed in under another token.
    static func sessionEnded(from before: LinkSnapshot?, to link: LinkSnapshot) -> Bool {
        guard let before, before.signedIn else { return false }
        return !link.signedIn || before.tokenID != link.tokenID || before.generation != link.generation
    }

    /// What the outbox says of a send's receipt. The repository holds it:
    /// now, and not before, the thread is read for the last time, and the
    /// message follows that read at once. The server refused it: nothing
    /// goes out, since a message would then have gone with no record of
    /// it. The outbox's word carries no instant, so nothing is posted on
    /// it: the read it starts answers with one, and that is weighed.
    private func kept(queue: [OutboxEntry], landed: Set<UUID>, _ next: inout State) {
        for (task, draft) in next.starts.replies {
            guard case let .keeping(sending, entries) = draft.phase, !entries.isEmpty else { continue }
            if landed.isSuperset(of: entries) {
                next.starts.replies[task]?.phase = .reading(sending)
            } else if queue.contains(where: { entries.contains($0.id) && $0.parked }) {
                withdraw(task, "The server refused to keep a record of the send.", kept: false, in: &next)
            }
        }
    }

    /// How long a post may stand with no answer before it is given up on.
    /// An answer always comes; this is for the one that never did.
    static let postPatience: TimeInterval = 900

    /// A send whose next step never answered is not left standing. Before
    /// the post nothing went, so it is withdrawn with its words once the
    /// run's limit has passed; past it nobody knows, and the receipt,
    /// which no send goes under any more, is from then on one that may
    /// have gone. This is the tick's part alone: an answer that does come
    /// is weighed by its own instant where it arrives.
    private func stale(_ at: Date, _ next: inout State) {
        for (task, draft) in next.starts.replies {
            guard let sending = draft.phase.sending else { continue }
            let zero = sending.zero ?? sending.since.addingTimeInterval(ReplyDraft.countdown)
            switch draft.phase {
            case .counting where at.timeIntervalSince(sending.since) > ReplyDraft.countdown + ReplyDraft.late:
                withdraw(task, Self.wasAway, in: &next)
            case .keeping where at.timeIntervalSince(zero) > Self.runLimit, .reading where at.timeIntervalSince(zero) > Self.runLimit:
                withdraw(task, Self.tookTooLong, in: &next)
            case .posting where at.timeIntervalSince(sending.readAt ?? zero) > Self.postPatience:
                // In doubt from this tick: a look for it counts from here on as for any post that ended so.
                var given = draft
                given.phase = .writing
                given.looks(for: sending.receipt)
                Self.doubted(&given, at: at)
                next.starts.replies[task] = given
            default: break
            }
        }
    }

    /// Every reply that may have gone is looked for in its thread, where
    /// that can be read now and is not being read already.
    private func look(_ next: inout State) {
        guard next.linked.link?.signedIn == true, next.linked.link?.online != false else { return }
        for doubt in Self.doubts(next) where Self.looksAgain(doubt, next) && !Self.looking(doubt, next) {
            Self.look(for: doubt.receipt.id, doubt.task, in: &next)
        }
    }

    /// Whether a doubt's thread is being read for it now.
    private static func looking(_ doubt: (task: String, receipt: Receipt, target: ReplyTarget?), _ state: State) -> Bool {
        guard let draft = state.starts.replies[doubt.task] else { return false }
        return draft.checking && draft.checkFor == doubt.receipt.id
    }

    /// An instant passes with replies in doubt. One this device has no
    /// time for yet is known of from now, by this device's own clock. One
    /// whose last look came too soon after its post is looked for again
    /// once a miss would count, so the owner is not left pressing a button
    /// until it does.
    private func seen(_ at: Date, _ next: inout State) {
        let reads = next.linked.link?.signedIn == true && next.linked.link?.online != false
        // One whose thread cannot be read from here is known of from now as well: the owner's own look for it
        // counts from the same instant a look of the app's would.
        for doubt in Self.doubts(next) {
            var draft = next.starts.replies[doubt.task] ?? ReplyDraft()
            draft.looks(for: doubt.receipt.id)
            if draft.settlesFrom == nil { draft.settlesFrom = at.addingTimeInterval(Self.seenSettles) }
            if reads, doubt.target != nil, draft.early, !draft.checking, let from = draft.settlesFrom, at >= from {
                draft.checking = true
                draft.checkProblem = nil
            }
            next.starts.replies[doubt.task] = draft
        }
    }

    /// An instant passes with receipts still `sending` that no send of
    /// this run goes out under. One this device has no time for yet was
    /// first seen now, by this device's own clock; what it kept of one
    /// that is settled or gone since is dropped. Only once the records are
    /// read: before that nothing here says what is still on its way.
    private func sighted(_ at: Date, _ next: inout State) {
        guard next.linked.loaded else { return }
        let going = Set(Self.sending(next))
        next.starts.sendingSeen = next.starts.sendingSeen.filter { going.contains($0.key) }
        for id in going where next.starts.sendingSeen[id] == nil { next.starts.sendingSeen[id] = at }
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
            // Where its thread is read: nowhere, for one that does not say after which message it went.
            var target: ReplyTarget?
            if receipt.looks, let provider = receipt.provider, let channel = receipt.channel, !state.starts.noLiveRead.contains(provider) {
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
                "text": .string(sending.text), "target": sending.target.json(after: sending.shown),
                "state": .string(Receipt.State.sending.rawValue), "approved": "send",
                "at": TodayWrites.stamp(sending.since),
            ])
    }

    /// How a receipt stands from here, as an edit on the version seen: the
    /// outbox sends it on that version (moved along this device's own
    /// writes since), and a record anyone else moved refuses it.
    static func settle(_ receipt: String, _ change: JSONObject, seen version: Int?) -> LocalWrite {
        writes.edit(TodayKinds.receipt, receipt, properties: change, seen: version)
    }

    /// Sent by the owner's own word, after they looked in the thread: no
    /// answer of the provider's says so, and the receipt says that.
    static func saidWent() -> JSONObject {
        ["state": .string(Receipt.State.sent.rawValue), "error": .null, "result": ["note": .string(Receipt.saidWent)]]
    }

    static func sent(ts: String?, url: String?) -> JSONObject {
        var change: JSONObject = ["state": .string(Receipt.State.sent.rawValue), "error": .null]
        if let ts { change["result"] = .object(url.map { ["ts": .string(ts), "permalink": .string($0)] } ?? ["ts": .string(ts)]) }
        if let url { change["url"] = .string(url) }
        return change
    }

    static func refused(_ words: String) -> JSONObject {
        ["state": .string(Receipt.State.refused.rawValue), "error": .string(words)]
    }

    static func unknown(_ words: String) -> JSONObject {
        ["state": .string(Receipt.State.unknown.rawValue), "error": .string(words)]
    }

    /// The receipt of a send the app took back before anything went out:
    /// not sent, in words that say so and why.
    static func withdrawn(why: String) -> JSONObject { refused(Receipt.withdrew + " " + why) }

    /// A write with an id on each entry, as the outbox takes it.
    static func minted(_ write: LocalWrite, _ mint: () -> UUID) -> LocalWrite {
        var out = write
        for index in out.entries.indices { out.entries[index].id = mint() }
        return out
    }
}
