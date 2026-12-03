import Foundation
import SubstrateCore
import SubstrateRuntime

// Where each thing starts (proposal 111): what the root keeps to answer an
// ask, to remember that the owner went somewhere, and to say who has a
// task; and the same as the engine reads it.

/// One message of a thread, as a provider's live read answers it.
public struct ThreadMessage: Codable, Equatable, Hashable, Sendable {
    /// Its id in its conversation.
    public var ts: String
    public var at: Date
    /// Who wrote it, as the provider names them.
    public var name: String
    /// The connected person wrote it: the owner.
    public var mine: Bool
    /// Its text as it reads: tags and links as names.
    public var text: String
    /// Its text exactly as the provider holds it, where the read gave it:
    /// an address in angle brackets, a tag as an id, `&amp;` for `&`. What
    /// was typed may be the one or the other, so a reply is looked for by
    /// both.
    public var raw: String?

    public init(ts: String, at: Date, name: String, mine: Bool = false, text: String, raw: String? = nil) {
        self.ts = ts
        self.at = at
        self.name = name
        self.mine = mine
        self.text = text
        self.raw = raw
    }

    /// The messages of a read as the app takes them: one message a `ts`,
    /// the first of each kept, the oldest first. Two chained reads can
    /// answer the same message twice, and a message counted twice would be
    /// two lines under one id.
    public static func ordered(_ messages: [ThreadMessage]) -> [ThreadMessage] {
        var seen: Set<String> = []
        return messages.filter { seen.insert($0.ts).inserted }.sorted { ReplyDraft.older($0.ts, $1.ts) }
    }
}

/// A reply the owner is writing to what a task was made from, and how far
/// its send has come. Nothing here is a record: the receipt is, once Send
/// has counted down.
public struct ReplyDraft: Codable, Equatable, Sendable {
    /// One send, fixed when Send was pressed: what goes, where, the
    /// receipt it goes under, and how far the owner had read. The owner
    /// read the words and where they go before the ten seconds began, so
    /// none of it is worked out again on the way.
    public struct Sending: Codable, Equatable, Sendable {
        /// The receipt's id, which the device chose: also the key the
        /// post goes out under.
        public var receipt: String
        public var target: ReplyTarget
        public var text: String
        /// When Send was pressed.
        public var since: Date
        /// The newest message the owner had been shown where the reply
        /// goes when Send was pressed, by its id at the provider: the ask
        /// itself where nothing was said since. It is what every read
        /// after the press is held against, and nothing a later read
        /// shows moves it, so a message the owner never saw before
        /// pressing always takes the send back.
        public var shown: String?
        /// Zero: when the ten seconds ended. The post starts within
        /// `TodayApp.runLimit` of it or not at all.
        public var zero: Date?
        /// When the read at the moment of sending answered. The post
        /// starts within `TodayApp.postWindow` of it or not at all.
        public var readAt: Date?

        public init(receipt: String, target: ReplyTarget, text: String, since: Date, shown: String? = nil) {
            self.receipt = receipt
            self.target = target
            self.text = text
            self.since = since
            self.shown = shown
        }
    }

    /// How far a send has come, in the order it goes: ten seconds, the
    /// receipt kept, the thread read, the message posted. Nothing slow
    /// stands between the read and the post.
    public enum Phase: Codable, Equatable, Sendable {
        /// The field is the owner's: nothing is on its way.
        case writing
        /// Send was pressed: ten seconds, which the same button stops.
        case counting(Sending)
        /// Zero: the receipt was handed to the outbox, as these entries
        /// once they are known, and nothing more happens until the
        /// repository holds it.
        case keeping(Sending, entries: [UUID])
        /// The repository holds the receipt: the thread is read once
        /// more, and the message goes at once if nothing is new.
        case reading(Sending)
        /// The message is with the provider.
        case posting(Sending)

        /// The send this phase is of.
        public var sending: Sending? {
            switch self {
            case .writing: nil
            case let .counting(sending), let .keeping(sending, _), let .reading(sending), let .posting(sending): sending
            }
        }

        /// The send of a phase in which nothing has gone out yet, so it
        /// can still be taken back.
        public var withdrawable: Sending? {
            switch self {
            case .writing, .posting: nil
            case let .counting(sending), let .keeping(sending, _), let .reading(sending): sending
            }
        }
    }

    /// Why a look for a reply that may have gone could not say, where no
    /// other look will say more.
    public enum Undecided: String, Codable, Hashable, Sendable {
        /// The read left older messages out, and the reply would be among
        /// them. A look takes the newest the provider gives at once, so
        /// once more than that follow, every look says the same.
        case partly
        /// The owner wrote there since, and the reply cannot be told from
        /// that by its words (`unmatched`).
        case cannotTell
        /// The message the thread hangs under is no longer there (the
        /// provider's `thread_not_found`): the thread cannot be read, and
        /// is not read again.
        case gone
    }

    /// What is typed.
    public var text = ""
    /// Where the reply goes, as it stood when the row was opened: what
    /// the thread is read by. Nil where it cannot be sent from here.
    public var target: ReplyTarget?
    /// The ask's own id in its conversation: what was said since is what
    /// came after it.
    public var after: String?
    /// What the owner was shown where the reply goes: where it reads to (its
    /// newest message, or the ask itself), and what was said since the ask.
    public var shown: [ThreadMessage] = []
    /// The thread was read live at least once since the row opened.
    public var readAt: Date?
    /// The read took the newest messages and left older ones out.
    public var more = false
    public var reading = false
    /// Why the thread could not be read, said in place.
    public var readProblem: String?
    public var phase: Phase = .writing
    /// Why the last send did not go: withdrawn, or refused before it left.
    public var notice: String?
    /// When Send was last pressed and its ten seconds began. It stays
    /// once that send has ended, beside the notice that says why it did
    /// not go: what the screen says of the sends wherever the owner is
    /// (`SendLine`) is in the order they began.
    public var began: Date?
    /// A reply that may have gone is being looked for in the thread.
    public var checking = false
    /// When the thread was last read for one, whole and late enough, and
    /// did not hold it: what "It did not go" rests on.
    public var notFoundAt: Date?
    /// Why the last look says nothing: it failed, it could not see the
    /// whole thread, or the reply cannot be told by its words.
    public var checkProblem: String?
    /// The receipt the four around it are about. A look for another one
    /// says nothing of this one.
    public var checkFor: String?
    /// From when a look that does not find the reply counts: before it
    /// the post may still be running, and the message not there yet.
    public var settlesFrom: Date?
    /// The last look did not find it, and came before `settlesFrom`: it
    /// says nothing yet, and the thread is read again later.
    public var early = false
    /// The last look could not say, and no other look will (`Undecided`).
    public var undecided: Undecided?
    /// The owner's own messages after the one the reply went after that
    /// the last look could not tell from it, the oldest first.
    public var unmatched: [ThreadMessage] = []
    /// When the owner last opened the thread from the row while the
    /// receipt in `checkFor` was in doubt: what their own word about it
    /// rests on, where no look can settle it.
    public var openedAt: Date?
    /// Which of the other answers under the field is picked, above their
    /// Save. Nothing is written by a pick.
    public var answer: ReplyAnswer?

    public init() {}

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        text = try container.decodeIfPresent(String.self, forKey: .text) ?? ""
        target = try container.decodeIfPresent(ReplyTarget.self, forKey: .target)
        after = try container.decodeIfPresent(String.self, forKey: .after)
        shown = try container.decodeIfPresent([ThreadMessage].self, forKey: .shown) ?? []
        readAt = try container.decodeIfPresent(Date.self, forKey: .readAt)
        more = try container.decodeIfPresent(Bool.self, forKey: .more) ?? false
        reading = try container.decodeIfPresent(Bool.self, forKey: .reading) ?? false
        readProblem = try container.decodeIfPresent(String.self, forKey: .readProblem)
        phase = try container.decodeIfPresent(Phase.self, forKey: .phase) ?? .writing
        notice = try container.decodeIfPresent(String.self, forKey: .notice)
        began = try container.decodeIfPresent(Date.self, forKey: .began)
        checking = try container.decodeIfPresent(Bool.self, forKey: .checking) ?? false
        notFoundAt = try container.decodeIfPresent(Date.self, forKey: .notFoundAt)
        checkProblem = try container.decodeIfPresent(String.self, forKey: .checkProblem)
        checkFor = try container.decodeIfPresent(String.self, forKey: .checkFor)
        settlesFrom = try container.decodeIfPresent(Date.self, forKey: .settlesFrom)
        early = try container.decodeIfPresent(Bool.self, forKey: .early) ?? false
        undecided = try container.decodeIfPresent(Undecided.self, forKey: .undecided)
        unmatched = try container.decodeIfPresent([ThreadMessage].self, forKey: .unmatched) ?? []
        openedAt = try container.decodeIfPresent(Date.self, forKey: .openedAt)
        answer = try container.decodeIfPresent(ReplyAnswer.self, forKey: .answer)
    }

    /// The look is for this receipt from here on: what a look for another
    /// one found is forgotten.
    mutating func looks(for receipt: String) {
        guard checkFor != receipt else { return }
        checkFor = receipt
        checking = false
        notFoundAt = nil
        checkProblem = nil
        settlesFrom = nil
        early = false
        undecided = nil
        unmatched = []
        openedAt = nil
    }

    /// Whether the owner's own word may settle a reply that may have gone
    /// ("It went", "It did not go"), which is only where all of this holds:
    /// - no look can settle it: its thread cannot be read from here, or
    ///   the last look could not say and no other will (`undecided`);
    /// - no look is on its way, and none came too soon to say anything;
    /// - the owner opened the thread from the row, for this receipt, no
    ///   earlier than a look that does not find the reply would count: a
    ///   look of theirs made before the reply could have arrived says as
    ///   little as one of the app's;
    /// - the receipt is `unknown`. One still `sending` may be another
    ///   device's, going out now.
    /// - Parameter reads: the receipt's thread can be read from its provider.
    public func ownWord(for receipt: Receipt, reads: Bool) -> Bool {
        guard receipt.state == .unknown, checkFor == receipt.id, !checking, !early else { return false }
        guard !reads || undecided != nil else { return false }
        guard let openedAt, let settlesFrom else { return false }
        return openedAt >= settlesFrom
    }

    /// Whether anything of it is worth keeping.
    var isEmpty: Bool { self == ReplyDraft() }

    /// The newest message the owner was shown, by its id: what a read at
    /// the moment of sending is held against.
    var newest: String? { shown.map(\.ts).max(by: ReplyDraft.older) }

    /// Whether one message id is older than another: both are seconds with
    /// a fraction, compared as numbers so "9.5" is before "10.1".
    static func older(_ a: String, _ b: String) -> Bool {
        switch (Decimal(string: a, locale: Locale(identifier: "en_US_POSIX")), Decimal(string: b, locale: Locale(identifier: "en_US_POSIX"))) {
        case let (x?, y?): x < y
        default: a < b
        }
    }
}

/// What the root keeps for proposal 111, beside its other state.
public struct StartsState: Codable, Equatable, Sendable {
    /// Where the owner went from the app, and when.
    public struct Opened: Codable, Equatable, Sendable {
        public var task: String
        public var at: Date

        public init(task: String, at: Date) {
            self.task = task
            self.at = at
        }
    }

    /// Where a reply to each record goes, by the record's path: read once
    /// each and kept on the device.
    public var places: [String: ReplyPlace] = [:]
    /// The records read that take no reply, and the ones whose read
    /// failed, which are asked for again when the app comes back.
    public var placesNone: Set<String> = []
    public var placesFailed: Set<String> = []
    /// The records being read for their place now: one batch at a time.
    public var placesAsking: [String] = []
    /// The reply on each task, by the task's id.
    public var replies: [String: ReplyDraft] = [:]
    /// The providers whose live read of a thread is not there, as a call
    /// found since the app opened.
    public var noLiveRead: Set<String> = []
    /// The place opened last from this device.
    public var opened: Opened?
    /// What the device kept was read: a draft typed since is saved.
    public var keptRead = false
    /// The receipts found still `sending` when the app opened were marked
    /// as in doubt.
    public var doubted = false
    /// The receipts this device's own sends went out under and that it
    /// has not seen settled: kept on the device, so that at the next
    /// launch it marks as in doubt the sends it left on their way and no
    /// other device's.
    public var sends: Set<String> = []
    /// What a write of a receipt's standing wanted, by the receipt's id,
    /// where the server refused it because the record had moved since:
    /// weighed again against the record once that is read, never forced.
    public var settling: [String: JSONObject] = [:]
    /// The most this device has asked each receipt to say since the app
    /// opened, by the receipt's id: what it handed to the outbox, and what
    /// it asked to be handed that is not laid over the record yet. A write
    /// that would say less is never made (`TodayApp.settle`), so nothing
    /// this device queues lowers what it already queued.
    public var said: [String: Receipt.State] = [:]
    /// When this device first saw each receipt still `sending` that no
    /// send of this run goes out under, by its own clock and by the
    /// receipt's id. A send nobody has heard of for `TodayApp.sendingAge`
    /// from then is marked as in doubt. The receipt's own time is not read
    /// for it: that is its sender's clock, which may be minutes off this
    /// one's. Kept on the device, so the time does not begin again with
    /// every launch.
    public var sendingSeen: [String: Date] = [:]
    /// The receipts of sends this run took back after zero and before
    /// anything went, each with why. Their records are settled as not
    /// sent; until that write is laid over, they are no reply that may
    /// have gone, since this run knows they did not.
    public var withdrawn: [String: String] = [:]

    public init() {}

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        places = try container.decodeIfPresent([String: ReplyPlace].self, forKey: .places) ?? [:]
        placesNone = try container.decodeIfPresent(Set<String>.self, forKey: .placesNone) ?? []
        placesFailed = try container.decodeIfPresent(Set<String>.self, forKey: .placesFailed) ?? []
        placesAsking = try container.decodeIfPresent([String].self, forKey: .placesAsking) ?? []
        replies = try container.decodeIfPresent([String: ReplyDraft].self, forKey: .replies) ?? [:]
        noLiveRead = try container.decodeIfPresent(Set<String>.self, forKey: .noLiveRead) ?? []
        opened = try container.decodeIfPresent(Opened.self, forKey: .opened)
        keptRead = try container.decodeIfPresent(Bool.self, forKey: .keptRead) ?? false
        doubted = try container.decodeIfPresent(Bool.self, forKey: .doubted) ?? false
        withdrawn = try container.decodeIfPresent([String: String].self, forKey: .withdrawn) ?? [:]
        sends = try container.decodeIfPresent(Set<String>.self, forKey: .sends) ?? []
        settling = try container.decodeIfPresent([String: JSONObject].self, forKey: .settling) ?? [:]
        sendingSeen = try container.decodeIfPresent([String: Date].self, forKey: .sendingSeen) ?? [:]
        said = try container.decodeIfPresent([String: Receipt.State].self, forKey: .said) ?? [:]
    }

    /// The receipts this run knows the standing of, whatever their record
    /// says for the moment: a send of this run goes out under it, or this
    /// run took its send back. One of these found `sending` is not in
    /// doubt, and no other is known.
    var inFlight: Set<String> { Set(replies.values.compactMap(\.phase.sending?.receipt)).union(withdrawn.keys) }
}

/// What the device keeps of it across launches (`today-starts.json` in the
/// repository's folder): where replies go, what was typed and not sent,
/// and the receipts of this device's own sends that it has not seen
/// settled. A send that was counting down when the app closed is not
/// kept: it never went.
public struct StartsKept: Codable, Equatable, Sendable {
    /// How a place is read. Places kept under another number were worked
    /// out by other rules (a conversation of unknown kind was a channel),
    /// and are read again rather than answered by.
    public static let reading = 2

    public var reading: Int
    public var places: [String: ReplyPlace]
    /// What is typed on each task, by its id.
    public var drafts: [String: String]
    /// The receipts of this device's own sends not seen settled, by id.
    public var sends: [String]
    /// When this device first saw each receipt still on its way that is
    /// not a send of its own run, by the receipt's id
    /// (`StartsState.sendingSeen`).
    public var seen: [String: Date]

    public init(places: [String: ReplyPlace] = [:], drafts: [String: String] = [:], sends: [String] = [], seen: [String: Date] = [:]) {
        reading = StartsKept.reading
        self.places = places
        self.drafts = drafts
        self.sends = sends
        self.seen = seen
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        let read = try container.decodeIfPresent(Int.self, forKey: .reading) ?? 1
        reading = StartsKept.reading
        places = read == StartsKept.reading ? try container.decodeIfPresent([String: ReplyPlace].self, forKey: .places) ?? [:] : [:]
        drafts = try container.decodeIfPresent([String: String].self, forKey: .drafts) ?? [:]
        sends = try container.decodeIfPresent([String].self, forKey: .sends) ?? []
        seen = try container.decodeIfPresent([String: Date].self, forKey: .seen) ?? [:]
    }

    init(_ state: StartsState) {
        reading = StartsKept.reading
        places = state.places
        drafts = state.replies.compactMapValues { $0.text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? nil : $0.text }
        sends = state.sends.sorted()
        seen = state.sendingSeen
    }
}

/// What the day gains for proposal 111, as the engine reads it: the
/// sessions and receipts the repository holds, what the owner corrected
/// and opened, and what the root keeps of the replies.
public struct Starts: Sendable {
    public var sessions: [AgentSession] = []
    public var receipts: [Receipt] = []
    /// The owner's own word on who each task is with, by the task's path:
    /// the newest of the task's corrections that say "waiting on someone"
    /// or "give it to me" (`OwnWord`).
    public var words: [String: OwnWord] = [:]
    /// When the owner last said a task offered as done is still open, by
    /// the task's path; `.distantFuture` while the write is on its way.
    public var stillOpen: [String: Date] = [:]
    /// When the owner last opened each record's place, by the record's path.
    public var viewed: [String: Date] = [:]
    /// The mark of each return point the device holds, by the return
    /// point's own id: a note is never written over.
    public var marks: [String: String] = [:]
    public var places: [String: ReplyPlace] = [:]
    public var replies: [String: ReplyDraft] = [:]
    /// The receipts this run knows the standing of (`StartsState.inFlight`).
    public var inFlight: Set<String> = []
    public var noLiveRead: Set<String> = []
    public var opened: StartsState.Opened?
    /// False while the device says it is offline.
    public var online = true

    public init() {}

    /// One record of a linked read: the kinds this part reads, and the
    /// parts of two others that the day's own decoding leaves out.
    mutating func take(_ record: Record) {
        switch record.kind {
        case TodayKinds.session:
            if let item = AgentSession(record) { sessions.append(item) }
        case TodayKinds.receipt:
            if let item = Receipt(record) { receipts.append(item) }
        case TodayKinds.correction:
            guard let subject = record["subject"]?.referencePath else { break }
            if record["reason"]?.text == Correction.stillOpen {
                // One still on its way has no stamp, and is the newest there is.
                let at = record.createdDate == .distantPast ? Date.distantFuture : record.createdDate
                stillOpen[subject] = max(stillOpen[subject] ?? .distantPast, at)
            }
            guard let word = OwnWord(record) else { break }
            // The newest stands, and nothing older is read.
            if words[subject].map({ ($0.at, $0.id) < (word.at, word.id) }) ?? true { words[subject] = word }
        case TodayKinds.returnpoint:
            let mark = record["mark"]?.text ?? "note"
            marks[record.id] = mark
            guard mark == "viewed", let path = record["record"]?.referencePath else { break }
            let at = record["at"]?.text.flatMap(Timestamp.parse) ?? record.updatedDate
            viewed[path] = max(viewed[path] ?? .distantPast, at)
        default: break
        }
    }

    /// What the root keeps, and whether the device is online.
    mutating func take(_ state: StartsState, link: LinkSnapshot?) {
        places = state.places
        replies = state.replies
        inFlight = state.inFlight
        noLiveRead = state.noLiveRead
        opened = state.opened
        online = link?.online != false
    }

    /// The receipts of one task, the newest last.
    public func receipts(of task: String) -> [Receipt] { receipts.filter { $0.task == task }.sorted { ($0.at, $0.id) < ($1.at, $1.id) } }
}

public extension Correction {
    /// The owner took a task back from whoever had it (`reason`, today 8).
    static let withMe = "withme"
}

/// The owner's own word on who a task is with: one `today/correction`
/// whose reason is `waiting` (the owner is waiting on the person its
/// `text` names, since it was written) or `withme` (the owner has it
/// back). Of a task's such corrections the newest stands. It is the only
/// thing that puts a task with a person: what a check reads of the thread
/// is a suggestion (`Advice.holder`).
public struct OwnWord: Equatable, Sendable {
    /// The correction's id.
    public var id: String
    /// The person the owner is waiting on, as the owner chose them; nil
    /// where the word is "give it to me".
    public var waitingOn: String?
    /// When it was said: the record's own stamp. `.distantFuture` while
    /// the write is on its way, which is the newest there is.
    public var at: Date

    public init(id: String, waitingOn: String?, at: Date) {
        self.id = id
        self.waitingOn = waitingOn
        self.at = at
    }

    /// Nil for a correction that says neither, and for a `waiting` one
    /// that names nobody.
    init?(_ record: Record) {
        guard record.kind == TodayKinds.correction else { return nil }
        switch record["reason"]?.text {
        case Correction.waiting?:
            guard let name = record["text"]?.text.flatMap(Advice.kept) else { return nil }
            waitingOn = name
        case Correction.withMe?:
            waitingOn = nil
        default:
            return nil
        }
        id = record.id
        at = record.createdDate == .distantPast ? .distantFuture : record.createdDate
    }
}
