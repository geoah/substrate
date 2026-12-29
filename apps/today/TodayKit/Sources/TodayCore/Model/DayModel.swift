import Foundation
import SubstrateCore

// The records the pane is drawn from, as values the engine reads. Each is
// decoded tolerantly: a property of an unexpected shape reads as absent.

/// Who set the priority a task has now. Absent reads as the owner.
public enum SetBy: String, Codable, Sendable {
    case owner, assistant, automation, api
}

/// A project: a `tasks/list`.
public struct ListItem: Equatable, Sendable {
    public var id: String
    public var name: String
    public var flag: Flag?
    public var active: Bool
    public var summary: String?
    /// The list's id this one sits under (`parent`, tasks 6): a project
    /// inside a project. As written: `DayEngine.lists` says where it is
    /// drawn.
    public var parent: String?
    public var version: Int

    public var path: String { "\(TodayKinds.list)/\(id)" }

    init?(_ record: Record) {
        guard record.kind == TodayKinds.list else { return nil }
        id = record.id
        name = record["name"]?.text ?? "Untitled list"
        flag = record["priority"]?.text.flatMap(Flag.init(rawValue:))
        active = (record["status"]?.text ?? "active") == "active"
        summary = record["description"]?.text
        parent = record["parent"]?.referenceID
        version = record.version
    }
}

/// A task or a suggested task: a `tasks/task`.
public struct TaskItem: Equatable, Sendable {
    public enum Status: String, Sendable {
        case proposed, open, done, abandoned
    }

    public var id: String
    public var name: String
    public var details: String?
    /// The list's id.
    public var list: String?
    /// The task's id this one is a step of (`parent`, tasks 6). As written:
    /// `DayEngine.steps` says where it is drawn.
    public var parent: String?
    /// Where it stands among the tasks with its parent (`position`, a
    /// decimal written as a string): a step's order.
    public var position: Decimal?
    public var dueDay: CivilDay?
    public var dueAt: Date?
    /// High, Medium or Low; nil for none, and for urgent (see `urgent`).
    public var flag: Flag?
    public var urgent: Bool
    public var status: Status
    public var completedAt: Date?
    /// The path of the record it was made from.
    public var origin: String?
    /// External URL for the task's primary artifact or page, when any.
    public var url: String?
    /// Mirrored artifact record paths attached to the task (tasks v7+).
    public var artifacts: [String]
    /// When what it was made from was said or happened (`originAt`, tasks
    /// 5). Absent on a record written before that was kept: then only when
    /// the record itself was written is known.
    public var originAt: Date?
    /// The contacts' paths.
    public var people: [String]
    public var notBefore: Date?
    /// When a closed task was last put back (`putBackAt`, tasks 9).
    public var putBackAt: Date?
    public var deferrals: Int
    public var setBy: SetBy
    public var reason: String?
    /// The flag urgent replaced.
    public var was: Flag?
    public var checkedAt: Date?
    public var heldAt: Date?
    public var heldReason: String?
    public var createdAt: Date
    public var updatedAt: Date
    public var version: Int

    public var path: String { "\(TodayKinds.task)/\(id)" }
    public var isOpen: Bool { status == .open }
    public var isProposed: Bool { status == .proposed }

    init?(_ record: Record) {
        guard record.kind == TodayKinds.task else { return nil }
        id = record.id
        name = record["name"]?.text ?? "Untitled task"
        details = record["description"]?.text
        list = record["list"]?.referenceID
        parent = record["parent"]?.referenceID
        position = record["position"]?.decimal ?? record["position"]?.text.flatMap { Decimal(string: $0, locale: Locale(identifier: "en_US_POSIX")) }
        dueDay = record["dueDay"]?.text.flatMap(CivilDay.init)
        dueAt = record["dueAt"]?.text.flatMap(Timestamp.parse)
        let priority = record["priority"]?.text ?? "none"
        urgent = priority == "urgent"
        flag = Flag(rawValue: priority)
        status = record["status"]?.text.flatMap(Status.init(rawValue:)) ?? .open
        completedAt = record["completedAt"]?.text.flatMap(Timestamp.parse)
        origin = record["origin"]?.referencePath
        url = record["url"]?.text
        artifacts = (record["artifacts"]?.array ?? []).compactMap(\.referencePath)
        originAt = record["originAt"]?.text.flatMap(Timestamp.parse)
        people = (record["people"]?.array ?? []).compactMap(\.referencePath)
        notBefore = record["notBefore"]?.text.flatMap(Timestamp.parse)
        putBackAt = record["putBackAt"]?.text.flatMap(Timestamp.parse)
        deferrals = record["deferrals"]?.int ?? 0
        setBy = record["prioritySetBy"]?.text.flatMap(SetBy.init(rawValue:)) ?? .owner
        reason = record["priorityReason"]?.text
        was = record["priorityWas"]?.text.flatMap(Flag.init(rawValue:))
        checkedAt = record["urgentCheckedAt"]?.text.flatMap(Timestamp.parse)
        heldAt = record["urgentHeldAt"]?.text.flatMap(Timestamp.parse)
        heldReason = record["urgentHeldReason"]?.text
        createdAt = record.createdDate
        updatedAt = record.updatedDate
        version = record.version
    }

    /// The flag drawn and ordered by: its own, or while urgent the one it had.
    public var shownFlag: Flag? { urgent ? was : flag }
}

/// The assistant's answer to a suggested task: a `today/advice`.
public struct Advice: Equatable, Sendable {
    /// What a check of the suggestion against its source found (today 5).
    public enum Verdict: String, Sendable {
        /// It is the owner's and still open.
        case show
        /// The check could not tell whose it is, or whether it was done.
        case unsure
        /// An open task already is this.
        case merge
        /// A record shows it done.
        case settled
        /// Not the owner's, or nothing to act on.
        case drop

        /// The answer a verdict stands for, for an advice that names none.
        var answer: SuggestedAnswer {
            switch self {
            case .show, .unsure: .task
            case .settled: .done
            case .merge, .drop: .dismiss
            }
        }
    }

    public var task: String
    public var answer: SuggestedAnswer
    public var reason: String?
    public var objection: String?
    public var objectedAt: Date?
    /// Absent on an advice written before today 5: `answer` then says it.
    public var verdict: Verdict?
    /// For `merge`: the id of the task it is the same as.
    public var mergeInto: String?
    /// The sentence that makes it the owner's, word for word, and the path
    /// of the record it is from.
    public var quote: String?
    public var quoteFrom: String?
    /// The path of the record that shows what the reason says.
    public var evidence: String?
    /// Who is waiting and since when: "Ana Lima, since Monday 23 November".
    public var waiting: String?
    public var checkedAt: Date?
    /// When anything was last said where the task was made, as the check
    /// read it: its thread's newest message, or else when it was said
    /// (today 7). A suggestion nobody answers is gone `quietDays` after,
    /// where age ends it at all (`staysHoweverOld`).
    public var quietSince: Date?
    /// Why a check could not tell: the suggestion's pull request is still
    /// open, not all of it could be read, or what was read does not tell
    /// (`undecided`), the one doubt age ends a suggestion on. A check from
    /// before today 22 says none.
    public var unsureWhy: String?
    /// When age ended the suggestion. It stays where it is put back, and
    /// age does not end it twice (today 22).
    public var fadedAt: Date?

    /// Whether the check, or age itself, keeps the suggestion from being
    /// ended by age, as the `fade` function reads it.
    public var staysHoweverOld: Bool { verdict == .show || (verdict == .unsure && unsureWhy != "undecided") || fadedAt != nil }

    init?(_ record: Record) {
        guard record.kind == TodayKinds.advice else { return nil }
        let verdict = record["verdict"]?.text.flatMap(Verdict.init(rawValue:))
        guard let answer = record["answer"]?.text.flatMap(SuggestedAnswer.init(rawValue:)) ?? verdict?.answer, SuggestedAnswer.advised.contains(answer)
        else { return nil }
        task = record["task"]?.referenceID ?? record.id
        self.answer = answer
        self.verdict = verdict
        answered = record["answer"]?.text.map { !$0.isEmpty } ?? false
        reason = record["reason"]?.text
        objection = record["objection"]?.text
        objectedAt = record["objectedAt"]?.text.flatMap(Timestamp.parse)
        mergeInto = record["mergeInto"]?.referenceID
        quote = record["quote"]?.text.flatMap(Self.kept)
        quoteFrom = record["quoteFrom"]?.referencePath
        evidence = record["evidence"]?.referencePath
        waiting = record["waiting"]?.text.flatMap(Self.kept)
        checkedAt = record["checkedAt"]?.text.flatMap(Timestamp.parse)
        quietSince = record["quietSince"]?.text.flatMap(Timestamp.parse)
        unsureWhy = record["unsureWhy"]?.text
        fadedAt = record["fadedAt"]?.text.flatMap(Timestamp.parse)
        takeStart(record)
    }

    /// A text with something in it.
    static func kept(_ text: String) -> String? {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? nil : trimmed
    }

    /// Whether the assistant would drop the suggestion: it is a task
    /// already, it is done, or it is not the owner's. An advice with no
    /// verdict says so by answering "done" or "dismiss".
    public var drops: Bool {
        switch verdict {
        case .show?, .unsure?: false
        case .merge?, .settled?, .drop?: true
        case nil: answer != .task
        }
    }

    /// The check could not tell whose the suggestion is or whether it was
    /// done: its answer is no advice, and no option is marked as one.
    public var unsure: Bool { verdict == .unsure }

    // Where the task starts and who has it (today 8, proposal 111), read
    // by `takeStart` in Model/AdviceStart.swift. All optional: an advice
    // written before today 8 holds none of them.

    /// The first real step, as the checker judged it.
    public var step: Step?
    /// For `answer`: the one question the owner is being asked.
    public var question: String?
    /// Up to three passages the checker found, each with its record.
    public var facts: [Fact] = []
    /// Who asked, as the message the task was made from names them, and
    /// when that message was said. Written by code.
    public var asker: String?
    public var askedAt: Date?
    /// Who the check reads the owner as waiting on (`holder`, `holderName`,
    /// `holderWhy`, `holderSince`, `holderQuote`, `holderFrom`): only ever
    /// a suggestion. No task leaves Next because of them: a task is with
    /// someone by the owner's own word alone (`DayEngine.personHold`).
    public var holder: Holder?
    /// The person, since when, and the line the reading rests on: its
    /// words and its record's path.
    public var holderName: String?
    public var holderSince: Date?
    public var holderQuote: String?
    public var holderFrom: String?
    /// Which of two shapes that line is: the owner's own, asking the
    /// person, or the person's, saying they are on it.
    public var holderWhy: HolderWhy?
    /// What the task was when it was checked (`checkedAs`). Absent on an
    /// advice written before the package said so.
    public var checkedAs: CheckedAs?
    /// Whether its record carries an `answer`, which is a suggestion's: a
    /// check of an open task writes none.
    public var answered = false

    /// Whether it is a check of the task as an open one: it says so
    /// (`checkedAs: open`), or, written before the package said, it
    /// carries no `answer`. Anything else on an open task is advice from
    /// when it was a suggestion, on grounds an open task does not take
    /// (someone else's message, a meeting made since), and is not read.
    public var checkedOpen: Bool {
        if let checkedAs { return checkedAs == .open }
        return !answered
    }
}

/// What the owner said was wrong with something suggested, or what to do
/// instead: a `today/correction`. The app writes one under "Bad suggestion" and
/// "Not mine" on a suggested task, and under "Not related" on what a
/// meeting's dossier links; whoever suggests things reads them later.
public struct Correction: Equatable, Sendable {
    /// What a correction says without words (`reason`, today 5).
    public static let notRelated = "notrelated"
    public static let notMine = "notmine"
    /// The owner is waiting on someone for a task (`reason`, today 8):
    /// `text` is the person's name and `createdAt` since when.
    public static let waiting = "waiting"
    /// A task offered as done is still open, by the owner's word (`reason`,
    /// today 5): the check that found it done is not believed again.
    public static let stillOpen = "stillopen"
    /// Something else the owner said of a suggestion, in the option's own
    /// words where they typed none (`reason`, today 5): "Bad suggestion".
    public static let other = "other"

    public var id: String
    /// The path of the record corrected.
    public var subject: String
    public var text: String
    /// `notrelated`, `notmine`, `done`, `stillopen` or `other`; absent on
    /// one written before today 5, and on the owner's own words.
    public var reason: String?
    /// The id of the dossier link it is about, for `notrelated`.
    public var link: String?
    /// `.distantPast` while the write is still on its way: the newest there is.
    public var createdAt: Date

    init?(_ record: Record) {
        guard record.kind == TodayKinds.correction, let subject = record["subject"]?.referencePath, let text = record["text"]?.text else { return nil }
        id = record.id
        self.subject = subject
        self.text = text
        reason = record["reason"]?.text
        link = record["link"]?.text
        createdAt = record.createdDate
    }

    /// Whether it is the owner's own words about a suggestion, which the
    /// assistant then acts on: one that only names a reason is not.
    var isWords: Bool { reason == nil || reason == Correction.other }

    /// Whether it was written after `date`: one not yet sent always was.
    func isAfter(_ date: Date) -> Bool { createdAt == .distantPast || createdAt >= date }
}

/// Something that repeats and is ticked: a record of a kind that binds
/// `routines/series`.
public struct SeriesItem: Equatable, Sendable {
    public var kind: String
    public var id: String
    public var name: String
    public var window: String
    public var active: Bool
    public var group: String?
    /// "1 capsule", "2 tablets": only a dose has one.
    public var dose: String?
    public var isDose: Bool
    /// The medication a dose is of, by path.
    public var medication: String?

    public var path: String { "\(kind)/\(id)" }

    init(_ record: Record) {
        kind = record.kind
        id = record.id
        name = record["name"]?.text ?? record.title ?? "Untitled routine"
        window = record["window"]?.text ?? "exact"
        active = (record["status"]?.text ?? "active") == "active"
        group = record["group"]?.text
        medication = record["medication"]?.referencePath
        isDose = record["medication"] != nil || record["doseAmount"] != nil
        if let amount = record["doseAmount"]?.decimal { dose = Words.amount(amount, record["doseUnit"]?.text) }
    }
}

/// One of the assistant's standing instructions: an `llm/instruction` that
/// names the assistant the app talks to.
public struct Instruction: Equatable, Sendable {
    public var id: String
    public var text: String
    public var active: Bool
    /// Who wrote it: `owner`, `agent` or `import` (shipped with a package).
    public var source: String
    public var createdAt: Date
    public var version: Int

    init?(_ record: Record) {
        guard record.kind == TodayKinds.instruction, let text = record["text"]?.text else { return nil }
        guard record["agent"]?.referencePath?.hasSuffix("/" + TodayKinds.assistant) == true else { return nil }
        id = record.id
        self.text = text
        active = record["active"]?.bool ?? true
        source = record["source"]?.text ?? "owner"
        createdAt = record.createdDate
        version = record.version
    }
}

/// One occurrence of a series, as the window read computes it: its id is
/// `<series id>_<slot>`, the id its log takes.
public struct Occurrence: Equatable, Sendable {
    public var id: String
    public var series: String
    public var slot: Date

    /// From a window read's row: the series' kind, an id that ends in the
    /// slot, and the slot under `at`.
    init?(_ record: Record) {
        guard let cut = record.id.lastIndex(of: "_") else { return nil }
        let stamp = String(record.id[record.id.index(after: cut)...])
        guard let slot = record["at"]?.text.flatMap(Timestamp.parse) ?? Occurrence.slot(stamp) else { return nil }
        id = record.id
        series = "\(record.kind)/\(record.id[..<cut])"
        self.slot = slot
    }

    init(id: String, series: String, slot: Date) {
        self.id = id
        self.series = series
        self.slot = slot
    }

    /// "20261119T073000Z" as an instant.
    static func slot(_ stamp: String) -> Date? {
        guard stamp.count == 16, stamp.hasSuffix("Z") else { return nil }
        let s = Array(stamp)
        let text = "\(String(s[0 ..< 4]))-\(String(s[4 ..< 6]))-\(String(s[6 ..< 8]))T\(String(s[9 ..< 11])):\(String(s[11 ..< 13])):\(String(s[13 ..< 15]))Z"
        return Timestamp.parse(text)
    }

    /// The slot as the id's suffix: UTC `YYYYMMDDTHHMMSSZ`.
    static func stamp(_ slot: Date) -> String {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "UTC")!
        let p = calendar.dateComponents([.year, .month, .day, .hour, .minute, .second], from: slot)
        return String(format: "%04d%02d%02dT%02d%02d%02dZ", p.year ?? 0, p.month ?? 0, p.day ?? 0, p.hour ?? 0, p.minute ?? 0, p.second ?? 0)
    }
}

/// A `routines/routinelog`: what answered one occurrence.
public struct LogItem: Equatable, Sendable {
    public var id: String
    public var done: Bool
    public var at: Date
    public var scheduledAt: Date?
    public var version: Int

    init?(_ record: Record) {
        guard record.kind == TodayKinds.log else { return nil }
        id = record.id
        done = (record["status"]?.text ?? "done") == "done"
        at = record["at"]?.text.flatMap(Timestamp.parse) ?? record.updatedDate
        scheduledAt = record["scheduledAt"]?.text.flatMap(Timestamp.parse)
        version = record.version
    }
}

/// A meeting: one occurrence of a calendar's event.
public struct Meeting: Equatable, Sendable {
    public struct Person: Equatable, Sendable {
        public var name: String
        public var email: String?
        /// A contact's path, where the attendee is a reference to one.
        public var contact: String?
    }

    public var id: String
    public var kind: String
    public var title: String
    public var start: Date
    public var end: Date
    public var people: [Person]
    public var place: String?
    public var join: String?
    /// The event's own page in its calendar.
    public var page: String?
    public var external = false
    public var count: Int
    /// The ids of the same event as other calendars hold it, and of a
    /// "Busy" block that only shadows it: a page, a dossier or a choice
    /// kept under one of them is this meeting's.
    public var also: [String] = []

    public var path: String { "\(kind)/\(id)" }

    /// Nil for what is not a meeting to go to: a cancelled or declined
    /// event, a day-long one, a working location, focus time, time out of
    /// office.
    init?(_ record: Record) {
        guard let start = (record["at"]?.text ?? record["startDate"]?.text).flatMap(Timestamp.parse) else { return nil }
        let end = (record["endsAt"]?.text ?? record["endDate"]?.text).flatMap(Timestamp.parse) ?? start
        guard end > start, end.timeIntervalSince(start) < 20 * 3600 else { return nil }
        if record["isAllDay"]?.bool == true { return nil }
        if record["status"]?.text == "cancelled" || record["status"]?.text == "canceled" { return nil }
        if let type = record["eventType"]?.text, type != "default" { return nil }
        let attendees = record["attendees"]?.array ?? []
        /// The owner's own entry, in either provider's words.
        func isSelf(_ value: JSONValue) -> Bool { value["self"]?.bool == true || value["isCurrentUser"]?.bool == true }
        func answer(_ value: JSONValue) -> String? { value["responseStatus"]?.text ?? value["participantStatus"]?.text }
        if attendees.contains(where: { isSelf($0) && answer($0) == "declined" }) { return nil }
        id = record.id
        kind = record.kind
        title = record.title ?? record["eventTitle"]?.text ?? "Untitled event"
        self.start = start
        self.end = end
        /// An Apple attendee's address is the `mailto:` of its url.
        func address(_ value: JSONValue) -> String? {
            if let email = value["value"]?.text ?? value["email"]?.text { return email }
            guard let url = value["url"]?.text, url.lowercased().hasPrefix("mailto:") else { return nil }
            let email = String(url.dropFirst("mailto:".count))
            return email.isEmpty ? nil : email
        }
        func isResource(_ value: JSONValue) -> Bool {
            if value["resource"]?.bool == true { return true }
            let type = value["participantType"]?.text
            return type == "room" || type == "resource"
        }
        people = attendees.filter { !isSelf($0) && !isResource($0) }.compactMap { value in
            if let path = value.referencePath, RecordReference(path: path) != nil { return Person(name: "", email: nil, contact: path) }
            let email = address(value)
            // An attendee with no name written out is named by the handle of the address.
            let written = Words.personName(name: value["displayName"]?.text ?? value["name"]?.text, given: nil, family: nil, title: nil, nickname: nil)
            guard let name = written ?? email.map(Words.handleName) else { return nil }
            return Person(name: name, email: email, contact: value["contact"]?.referencePath)
        }
        func domain(_ email: String?) -> String? {
            guard let email, let separator = email.lastIndex(of: "@") else { return nil }
            let domain = email[email.index(after: separator)...].lowercased()
            return domain.isEmpty ? nil : domain
        }
        let owner = attendees.first { isSelf($0) }
        if let ownerDomain = domain(owner.flatMap(address)) {
            external = people.compactMap { domain($0.email) }.contains { $0 != ownerDomain }
        }
        count = attendees.count
        join = record["hangoutLink"]?.text ?? record["url"]?.text
        page = record["htmlLink"]?.text
        place = record["location"]?.text ?? (record["hangoutLink"]?.text != nil ? "Google Meet" : nil)
    }

    /// Whether an event is the owner's: it is on a calendar of their own.
    /// An account syncs every calendar it can see, a colleague's and a
    /// shared one among them, and an event there is not the owner's to go
    /// to. An event that names no calendar is drawn; one whose calendar is
    /// not among the records read is not.
    static func isOwn(_ event: Record, calendars: [String: Record], accountAddresses: [String: String]) -> Bool {
        guard let path = event["calendar"]?.referencePath else { return true }
        guard let calendar = calendars[path] else { return false }
        return isOwn(calendar: calendar, accountAddresses: accountAddresses)
    }

    /// Whether a calendar is the owner's own, by what its record says, in
    /// the Google provider's words: never one they hid (`hidden`); the
    /// account's own (`primary`); or a second calendar the account owns
    /// (`accessRole` is `owner` and its `dataOwner` matches the connected account). Another
    /// person's calendar the owner may read or even edit is neither. A
    /// calendar that states no `accessRole` (another provider's) is the
    /// owner's unless it is one they subscribed to (`isSubscribed`).
    static func isOwn(calendar: Record, accountAddresses: [String: String] = [:]) -> Bool {
        if calendar["hidden"]?.bool == true { return false }
        if calendar["primary"]?.bool == true { return true }
        if let role = calendar["accessRole"]?.text {
            guard role == "owner", let account = calendar["account"]?.referencePath, let owner = calendar["dataOwner"]?.referencePath else { return false }
            return accountAddresses[account] == owner
        }
        return calendar["isSubscribed"]?.bool != true
    }

    /// A title as it is compared: without case or surrounding space.
    var titleKey: String { title.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() }

    /// What a calendar writes in place of an event it may not show.
    var isBusyBlock: Bool { titleKey == "busy" }

    /// One event synced from two accounts is one meeting. Events with the
    /// same start, the same end and the same title are merged into the
    /// first by id, with every attendee of each; and an event titled only
    /// "Busy" at the time of a named one is that one's shadow, and is left
    /// out. The order is by start, then id.
    static func merged(_ meetings: [Meeting]) -> [Meeting] {
        var out: [Meeting] = []
        for meeting in meetings.sorted(by: { ($0.start, $0.id) < ($1.start, $1.id) }) {
            if let index = out.firstIndex(where: { $0.start == meeting.start && $0.end == meeting.end && $0.titleKey == meeting.titleKey }) {
                out[index].take(meeting)
            } else {
                out.append(meeting)
            }
        }
        for shadow in out where shadow.isBusyBlock {
            guard let named = out.firstIndex(where: { $0.start == shadow.start && $0.end == shadow.end && !$0.isBusyBlock }) else { continue }
            out[named].also += [shadow.id] + shadow.also
            out.removeAll { $0.id == shadow.id }
        }
        return out
    }

    /// The same event from another calendar: its attendees join this
    /// one's, and where it is and how to join are kept from whichever has
    /// them.
    mutating func take(_ other: Meeting) {
        // The owner's own entry, and attendees with no name, are counted and not listed.
        let unlisted = max(count - people.count, other.count - other.people.count, 0)
        for person in other.people {
            let known = people.contains { mine in
                if let contact = person.contact, contact == mine.contact { return true }
                if let email = person.email?.lowercased(), email == mine.email?.lowercased() { return true }
                return !person.name.isEmpty && person.name.caseInsensitiveCompare(mine.name) == .orderedSame
            }
            if !known { people.append(person) }
        }
        count = max(count, other.count, people.count + unlisted)
        place = place ?? other.place
        join = join ?? other.join
        also += [other.id] + other.also
    }
}

/// What happened to one project since the owner last looked: a `today/digest`.
public struct Digest: Equatable, Sendable {
    public struct Item: Equatable, Sendable {
        public var at: Date
        public var text: String
        public var sources: [String]
        public var people: [String]
    }

    /// The list's id, or `unfiled`.
    public var key: String
    public var since: Date?
    public var until: Date?
    public var line: String?
    public var items: [Item]
    public var needsOwner: Bool
    public var needsOwnerReason: String?

    init?(_ record: Record) {
        guard record.kind == TodayKinds.digest else { return nil }
        key = record["project"]?.referenceID ?? record.id
        since = record["since"]?.text.flatMap(Timestamp.parse)
        until = record["until"]?.text.flatMap(Timestamp.parse)
        line = record["line"]?.text
        items = (record["items"]?.array ?? []).compactMap { value in
            guard let at = value["at"]?.text.flatMap(Timestamp.parse), let text = value["text"]?.text else { return nil }
            return Item(
                at: at, text: text, sources: (value["sources"]?.array ?? []).compactMap(\.referencePath),
                people: (value["people"]?.array ?? []).compactMap(\.referencePath))
        }.sorted { $0.at > $1.at }
        needsOwner = record["needsOwner"]?.bool ?? false
        needsOwnerReason = record["needsOwnerReason"]?.text
    }
}

/// The day's plan: a `today/plan`, one a day.
public struct PlanRecord: Equatable, Sendable {
    public struct Overlap: Equatable, Sendable {
        public var events: [String]
        public var chosen: String?
        public var at: Date?
    }

    public struct Send: Equatable, Sendable {
        public var id: String
        public var to: String?
        public var toName: String?
        public var text: String
        public var ticked: Bool
        public var sentAt: Date?
    }

    public struct Move: Equatable, Sendable {
        public var task: String
        public var to: String
    }

    public var id: String
    public var day: CivilDay?
    /// The paths of what was ticked: the assistant's picks while
    /// `savedAt` is absent, the owner's once it is set.
    public var picked: [String]
    public var overlaps: [Overlap]
    public var sends: [Send]
    public var moves: [Move]
    public var savedAt: Date?
    public var wrapSavedAt: Date?
    public var preparedAt: Date?
    public var version: Int

    init?(_ record: Record) {
        guard record.kind == TodayKinds.plan else { return nil }
        id = record.id
        day = record["day"]?.text.flatMap(CivilDay.init)
        picked = (record["picked"]?.array ?? []).compactMap(\.referencePath)
        overlaps = (record["overlaps"]?.array ?? []).map { value in
            Overlap(
                events: (value["events"]?.array ?? []).compactMap(\.referencePath), chosen: value["chosen"]?.referencePath,
                at: value["at"]?.text.flatMap(Timestamp.parse))
        }
        sends = (record["sends"]?.array ?? []).enumerated().compactMap { index, value in
            guard let text = value["text"]?.text else { return nil }
            return Send(
                id: value["id"]?.text ?? "send\(index)", to: value["to"]?.referencePath, toName: value["toName"]?.text, text: text,
                ticked: value["ticked"]?.bool ?? false, sentAt: value["sentAt"]?.text.flatMap(Timestamp.parse))
        }
        moves = (record["moves"]?.array ?? []).compactMap { value in
            guard let task = value["task"]?.referencePath, let to = value["to"]?.text else { return nil }
            return Move(task: task, to: to)
        }
        savedAt = record["savedAt"]?.text.flatMap(Timestamp.parse)
        wrapSavedAt = record["wrapSavedAt"]?.text.flatMap(Timestamp.parse)
        preparedAt = record["preparedAt"]?.text.flatMap(Timestamp.parse)
        version = record.version
    }

    /// The plan record's id for a day: `d<YYYYMMDD>`.
    static func id(_ day: CivilDay) -> String { String(format: "d%04d%02d%02d", day.year, day.month, day.day) }
}

/// The owner's settings for the app: the one `today/preference`.
public struct Preference: Equatable, Sendable {
    public var exists = false
    public var timezone: String?
    public var lastActiveAt: Date?
    public var nightReadAt: Date?
    /// Seconds an urgent mark nobody checked waits before it interrupts.
    public var urgentWait: TimeInterval = 120
    /// When the assistant prepares the morning, as "HH:MM" in `timezone`.
    public var prepareAt = "06:30"
    /// Whether the assistant prepares at all: the morning, the advice on
    /// a suggested task, the check of an urgent mark.
    public var assistantPrepares = true
    /// After how many days with nothing new an unanswered suggestion is
    /// gone; 0 for never (today 22).
    public var quietDays = 7
    public var version = 0

    init() {}

    init?(_ record: Record) {
        guard record.kind == TodayKinds.preference else { return nil }
        exists = true
        timezone = record["timezone"]?.text
        lastActiveAt = record["lastActiveAt"]?.text.flatMap(Timestamp.parse)
        nightReadAt = record["nightReadAt"]?.text.flatMap(Timestamp.parse)
        if let wait = record["urgentWait"]?.text.flatMap(ISODuration.parse) { urgentWait = TimeInterval(max(0, wait)) }
        if let at = record["prepareAt"]?.text, !at.isEmpty { prepareAt = at }
        assistantPrepares = record["assistantPrepares"]?.bool ?? true
        if let days = record["quietDays"]?.int, days >= 0 { quietDays = days }
        version = record.version
        recipe = record["recipe"]?.text?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
    }

    /// What the owner adds to every brief for an agent session (`recipe`,
    /// today 8); empty for nothing.
    public var recipe = ""

}

/// What the assistant suggests on a record that exists: an open
/// `core/recordpatchrequest` that sets `priority` or `list`.
public struct Suggestion: Equatable, Sendable {
    public var id: String
    /// The target's path.
    public var target: String
    public var closingStatus: String?
    public var flag: Flag?
    /// A list's id.
    public var list: String?
    public var reason: String?
    public var version: Int
    public var targetVersion: Int?
    public var properties: JSONObject

    init?(_ record: Record) {
        guard record.kind == TodayKinds.patchRequest, (record["decision"]?.text ?? "proposed") == "proposed" else { return nil }
        guard (record["op"]?.text ?? "patch") == "patch", let target = record["target"]?.referencePath else { return nil }
        let diff = record["diff"]?["properties"]
        flag = diff?["priority"]?.text.flatMap(Flag.init(rawValue:))
        list = diff?["list"]?.referenceID
        // The close button displays a single state change. A request that also
        // changes other fields must be reviewed in the full conversation.
        let status = diff?["status"]?.text
        if record["diff"]?.object?.count == 1, diff?.object?.count == 1, status == "done" || status == "abandoned" {
            closingStatus = status
        }
        guard flag != nil || list != nil || closingStatus != nil else { return nil }
        id = record.id
        self.target = target
        reason = record["rationale"]?.text
        version = record.version
        targetVersion = record["targetVersion"]?.int
        properties = diff?.objectValue ?? JSONObject()
    }
}

/// What belongs on a meeting: a `today/dossier` (docs/relevance.md). The
/// app joins nothing to a meeting itself: what is drawn on one is what its
/// dossier holds, each link with the reason it is there.
public struct Dossier: Equatable, Sendable {
    /// One record that bears on the meeting, checked against its source.
    public struct Link: Equatable, Sendable {
        /// Stable for the same meeting, record and relation: what "Not
        /// related" names.
        public var id: String
        /// `arranged`, `previous`, `subject` or `task`.
        public var relation: String
        /// What the pill says: "Arranged here".
        public var label: String
        /// The path of the record quoted, and of its thread's opener where
        /// it is one message of a thread.
        public var record: String?
        public var thread: String?
        /// "Direct messages with Ana Lima", "#launch, 8 messages".
        public var title: String?
        /// When its newest part was said.
        public var at: Date?
        /// The line that proves the relation, word for word. None for a task.
        public var quote: String?
        /// One sentence to the owner: what it is and why it bears on the meeting.
        public var why: String?
        /// The source's own page, where the record has one.
        public var url: String?
        /// A guess from timing or wording.
        public var inferred: Bool

        static let labels = ["arranged": "Arranged here", "previous": "Previous occurrence", "subject": "Same subject", "task": "Your task"]

        init?(_ value: JSONValue) {
            guard let id = value["id"]?.text, !id.isEmpty else { return nil }
            self.id = id
            relation = value["relation"]?.text ?? ""
            label = value["label"]?.text.flatMap(Advice.kept) ?? Link.labels[relation] ?? "Related"
            record = value["record"]?.referencePath
            thread = value["thread"]?.referencePath
            title = value["title"]?.text.flatMap(Advice.kept)
            at = value["at"]?.text.flatMap(Timestamp.parse)
            quote = value["quote"]?.text.flatMap(Advice.kept)
            why = value["why"]?.text.flatMap(Advice.kept)
            url = value["url"]?.text.flatMap(Advice.kept)
            inferred = value["inferred"]?.bool ?? false
        }

        /// The task it names, by id, where it is a task's link.
        var task: String? {
            guard let record, let reference = RecordReference(path: record), reference.kind == TodayKinds.task else { return nil }
            return reference.recordID
        }
    }

    /// Something the invitation itself links: an attachment, or an
    /// address in its description.
    public struct Invite: Equatable, Sendable {
        public var title: String
        public var url: String
    }

    /// One thing to raise, and the id of the link it rests on.
    public struct Raise: Equatable, Sendable {
        public var text: String
        public var link: String?
    }

    public var id: String
    public var purpose: String?
    /// The id of the link the purpose rests on (today 7); none where it
    /// rests on the invitation's own words.
    public var purposeFrom: String?
    public var raise: [String]
    public var raiseFrom: [Raise]
    /// At most three, the best first.
    public var links: [Link]
    public var invite: [Invite]
    /// For a meeting with one other person: the ids of the open and
    /// suggested tasks that name them, the newest first.
    public var between: [String]
    /// The ids of tasks that share a person with the meeting and nothing
    /// else, and how many there are in all.
    public var held: [String]
    public var heldCount: Int
    /// When it was checked against its sources. A dossier without it was
    /// written before today 5, and is not drawn.
    public var checkedAt: Date?
    public var checkedThrough: Date?
    /// The meeting's end: past it, it is not drawn as a brief.
    public var validUntil: Date?

    public var path: String { "\(TodayKinds.dossier)/\(id)" }

    init?(_ record: Record) {
        guard record.kind == TodayKinds.dossier else { return nil }
        id = record.id
        purpose = record["purpose"]?.text.flatMap(Advice.kept)
        purposeFrom = record["purposeFrom"]?.text
        raise = (record["raise"]?.array ?? []).compactMap(\.text)
        raiseFrom = (record["raiseFrom"]?.array ?? []).compactMap { value in value["text"]?.text.map { Raise(text: $0, link: value["link"]?.text) } }
        links = (record["links"]?.array ?? []).compactMap(Link.init)
        invite = (record["invite"]?.array ?? []).compactMap { value in
            guard let url = value["url"]?.text, let address = URL(string: url), address.scheme?.lowercased().hasPrefix("http") == true else { return nil }
            return Invite(title: value["title"]?.text.flatMap(Advice.kept) ?? SourcePages.name(of: address), url: url)
        }
        between = (record["between"]?.array ?? []).compactMap(\.referenceID)
        held = (record["held"]?.array ?? []).compactMap(\.referenceID)
        // A writer that keeps only the count says it in `held` itself.
        heldCount = max(record["heldCount"]?.int ?? record["held"]?.int ?? 0, held.count)
        checkedAt = record["checkedAt"]?.text.flatMap(Timestamp.parse)
        checkedThrough = record["checkedThrough"]?.text.flatMap(Timestamp.parse)
        validUntil = record["validUntil"]?.text.flatMap(Timestamp.parse)
    }

    /// Whether it is drawn at `now`: it was checked, and its meeting has
    /// not ended.
    func stands(at now: Date) -> Bool { checkedAt != nil && (validUntil.map { $0 > now } ?? true) }
}

/// Where the owner left something: a `today/returnpoint`.
public struct ReturnPoint: Equatable, Sendable {
    public var record: String
    public var text: String
    public var at: Date

    init?(_ record: Record) {
        guard record.kind == TodayKinds.returnpoint, (record["mark"]?.text ?? "note") == "note", let text = record["text"]?.text else { return nil }
        self.record = record["record"]?.referencePath ?? record.id
        self.text = text
        at = record["at"]?.text.flatMap(Timestamp.parse) ?? record.updatedDate
    }
}

/// A source that has not synced, as the server's sync status said.
public struct StaleSource: Codable, Equatable, Sendable {
    public var name: String
    public var since: Date?

    public init(name: String, since: Date? = nil) {
        self.name = name
        self.since = since
    }

    /// The words (lowercased) a sync status, state, health or token status
    /// takes when the source is not syncing.
    static let broken: Set<String> = ["failed", "error", "erroring", "failing", "throttled", "refused", "stopped", "unreachable", "stale"]
}

/// A tool call that waits for the owner: an `llm/approval`. What the owner
/// reads is what runs, so its arguments are kept as they came.
public struct ApprovalItem: Equatable, Sendable, Identifiable {
    public var id: String
    /// The conversation's thread (id), where the call was asked.
    public var thread: String?
    /// The agent's path (`.../core/agent/<id>` or the assistant's kind path).
    public var agent: String?
    /// The function's path the call would run.
    public var function: String?
    /// The name the agent called it by.
    public var tool: String
    public var arguments: JSONValue?
    /// The kinds the call may write.
    public var writes: [String]
    /// `pending`, `approved`, `denied`, then the engine's own.
    public var state: String
    public var createdAt: Date
    public var version: Int

    public var needsPersonalReview: Bool
    public var path: String { "\(TodayKinds.approval)/\(id)" }
    public var isPending: Bool { state == "pending" }

    init?(_ record: Record) {
        guard record.kind == TodayKinds.approval, let tool = record["tool"]?.text, !tool.isEmpty else { return nil }
        id = record.id
        self.tool = tool
        needsPersonalReview = SandboxReview.required(record)
        thread = record["thread"]?.referenceID
        agent = record["agent"]?.referencePath
        function = record["function"]?.referencePath
        arguments = record["arguments"]
        writes = (record["writes"]?.array ?? [record["writes"]].compactMap { $0 }).compactMap(\.text)
        state = record["state"]?.text ?? "pending"
        createdAt = record.createdDate
        version = record.version
    }
}

/// An attention rule: a `today/rule`, which says what the assistant holds
/// back, raises or skips.
public struct RuleItem: Equatable, Sendable, Identifiable {
    public var id: String
    public var text: String
    /// `source`, `person`, `channel`, `kind` or `sender`.
    public var scope: String
    public var match: String?
    /// `hold`, `raise`, `briefing`, `skip`, `include` or `urgent`.
    public var effect: String
    public var enabled: Bool
    public var version: Int

    public var path: String { "\(TodayKinds.rule)/\(id)" }

    init?(_ record: Record) {
        guard record.kind == TodayKinds.rule else { return nil }
        id = record.id
        match = record["match"]?.text
        scope = record["scope"]?.text ?? "source"
        effect = record["effect"]?.text ?? "hold"
        text = record["text"]?.text ?? [effect, match].compactMap { $0 }.joined(separator: " ")
        enabled = record["enabled"]?.bool ?? true
        version = record.version
    }
}

/// A fact the assistant remembers: an `llm/memory`.
public struct MemoryItem: Equatable, Sendable, Identifiable {
    public var id: String
    public var text: String
    public var active: Bool
    /// `owner`, `agent` or `import`.
    public var source: String
    public var version: Int

    public var path: String { "\(TodayKinds.memory)/\(id)" }

    init?(_ record: Record) {
        guard record.kind == TodayKinds.memory, let text = record["text"]?.text else { return nil }
        id = record.id
        self.text = text
        active = record["active"]?.bool ?? true
        source = record["source"]?.text ?? "owner"
        version = record.version
    }
}

/// A contact, as much of it as a badge and a name need.
public struct Person: Equatable, Sendable {
    public var path: String
    public var name: String
    /// The given name, where the contact has one.
    public var given: String?

    public var id: String { path }
    /// How the person is named inside a sentence: the given name, else the
    /// first word of the name.
    public var short: String { given ?? name.split(separator: " ").first.map(String.init) ?? name }
    public var badge: Badge { Badge(initials: Words.initials(name, last: true), hue: Words.hue(path)) }

    public init(path: String, name: String, given: String? = nil) {
        self.path = path
        self.name = name
        self.given = given
    }

    /// A `core/contact`. Its `name` is absent on some and a handle in
    /// lower case on others, and its given name can be a handle or an
    /// address too, so each is worked out (`Words.personName`).
    init(_ record: Record) {
        path = "\(record.kind)/\(record.id)"
        let given = record["givenName"]?.text?.trimmingCharacters(in: .whitespacesAndNewlines)
        self.given = given?.isEmpty == false ? given.map(Words.written) : nil
        name =
            Words.personName(
                name: record["name"]?.text ?? record["displayName"]?.text, given: record["givenName"]?.text, family: record["familyName"]?.text,
                title: record["title"]?.text, nickname: record["nickname"]?.text) ?? "Someone"
    }
}

/// A grounded semantic relationship from the personal knowledge graph (`mneme.rxtx.dev/memory/relation`).
public struct MemoryRelation: Equatable, Sendable, Identifiable {
    public var id: String
    public var subject: String
    public var predicate: String
    public var object: String
    public var confidence: Int
    public var rationale: String
    public var sources: [String]
    public var status: String
    public var source: String

    public var isActive: Bool { status == "active" }

    public var predicateLabel: String {
        switch predicate {
        case "owns": "Owns"
        case "workson": "Works on"
        case "belongsto": "Belongs to"
        case "blockedby": "Blocked by"
        case "supersedes": "Supersedes"
        case "relatedto": "Related to"
        case "prefers": "Prefers"
        case "delegatesto": "Delegates to"
        default: predicate.capitalized
        }
    }

    public var sourceLabel: String {
        switch source {
        case "owner": "You"
        case "editfeedback": "Your edit"
        case "reflection": "Reflection"
        case "hygiene": "Hygiene"
        case "backfill": "Synced link"
        default: source.capitalized
        }
    }

    init?(_ record: Record) {
        guard record.kind == TodayKinds.memoryRelation,
            let subject = record["subject"]?.referencePath,
            let predicate = record["predicate"]?.text,
            let object = record["object"]?.referencePath
        else { return nil }
        id = record.id
        self.subject = subject
        self.predicate = predicate
        self.object = object
        confidence = record["confidence"]?.int ?? 70
        rationale = record["rationale"]?.text ?? ""
        sources = (record["sources"]?.array ?? []).compactMap(\.referencePath)
        status = record["status"]?.text ?? "active"
        source = record["source"]?.text ?? "reflection"
    }
}

/// One structured, human-approved action drafted on a preparation brief (`proposedActions` item).
public struct PrepAction: Codable, Equatable, Hashable, Sendable, Identifiable {
    public var id: String
    public var kind: String
    public var label: String
    public var callable: String
    public var summary: String
    public var payload: JSONObject

    public init(id: String, kind: String, label: String, callable: String, summary: String = "", payload: JSONObject = [:]) {
        self.id = id
        self.kind = kind
        self.label = label
        self.callable = callable
        self.summary = summary
        self.payload = payload
    }

    init?(_ value: JSONValue, index: Int) {
        guard let callable = value["callable"]?.text, !callable.isEmpty else { return nil }
        let kind = value["kind"]?.text ?? ""
        self.id = value["id"]?.text.flatMap { $0.isEmpty ? nil : $0 } ?? (kind.isEmpty ? "action-\(index)" : kind)
        self.kind = kind
        self.label = value["label"]?.text.flatMap { $0.isEmpty ? nil : $0 } ?? (callable.split(separator: "/").last.map(String.init) ?? "Run")
        self.callable = callable
        self.summary = value["summary"]?.text ?? ""
        self.payload = value["payload"]?.objectValue ?? JSONObject()
    }
}

/// Chief of Staff preparation brief and draft actions for a task (`mneme.rxtx.dev/assistant/prep`).
public struct PrepBrief: Codable, Equatable, Sendable, Identifiable {
    public enum Status: String, Codable, Hashable, Sendable {
        case requested
        case ready
        case approved
        case dismissed
        case failed
    }

    public var id: String
    public var kind: String
    public var task: String
    public var status: Status
    public var mode: String
    public var summary: String
    public var riskLevel: String
    public var confidence: Int?
    public var missingChecks: [String]
    public var sources: [String]
    public var actions: [PrepAction]
    public var preparedAt: Date?
    public var decidedAt: Date?
    public var error: String?
    public var version: Int

    public init?(_ record: Record) {
        guard TodayKinds.prepBriefCandidates.contains(record.kind),
            let task = record["task"]?.referencePath
        else { return nil }
        id = record.id
        kind = record.kind
        self.task = task
        status = record["status"]?.text.flatMap(Status.init(rawValue:)) ?? .requested
        mode = record["mode"]?.text ?? "ondemand"
        summary = record["summary"]?.text ?? ""
        riskLevel = record["riskLevel"]?.text ?? "low"
        confidence = record["confidence"]?.int
        missingChecks = (record["missingChecks"]?.array ?? []).compactMap(\.text)
        sources = (record["sources"]?.array ?? []).compactMap(\.referencePath)
        actions = (record["proposedActions"]?.array ?? []).enumerated().compactMap { PrepAction($0.element, index: $0.offset) }
        preparedAt = record["preparedAt"]?.text.flatMap(Timestamp.parse)
        decidedAt = record["decidedAt"]?.text.flatMap(Timestamp.parse)
        error = record["error"]?.text
        version = record.version
    }
}

/// One resolved function call step in a Chief of Staff preparation action execution.
public struct PrepExecutionStep: Codable, Equatable, Hashable, Sendable {
    public var actionID: String
    public var label: String
    public var callable: String
    public var payload: JSONObject
    public var idempotencyKey: String

    public init(actionID: String, label: String, callable: String, payload: JSONObject, idempotencyKey: String) {
        self.actionID = actionID
        self.label = label
        self.callable = callable
        self.payload = payload
        self.idempotencyKey = idempotencyKey
    }
}

/// Device-local countdown / execution state for one task's Chief of Staff prep actions.
public struct PrepRunDraft: Codable, Equatable, Sendable {
    public enum Phase: Codable, Equatable, Sendable {
        case counting(until: Date)
        case executing
        case failed(String)
    }

    public var runID: String
    public var prepID: String
    public var prepKind: String
    public var prepVersion: Int
    public var taskID: String
    public var actionID: String?
    public var phase: Phase
    public var steps: [PrepExecutionStep]
    public var edits: [String: JSONObject]

    public init(
        runID: String, prepID: String, prepKind: String, prepVersion: Int, taskID: String, actionID: String? = nil,
        phase: Phase, steps: [PrepExecutionStep], edits: [String: JSONObject] = [:]
    ) {
        self.runID = runID
        self.prepID = prepID
        self.prepKind = prepKind
        self.prepVersion = prepVersion
        self.taskID = taskID
        self.actionID = actionID
        self.phase = phase
        self.steps = steps
        self.edits = edits
    }
}

private func pickValue(_ object: JSONValue, _ keys: [String]) -> JSONValue? {
    for key in keys {
        if let value = object[key], value != .null { return value }
    }
    return nil
}

private func pickValue(_ record: Record, _ keys: String...) -> JSONValue? {
    for key in keys {
        if let value = record[key], value != .null { return value }
    }
    return nil
}

/// Chief of Staff living project brief (`mneme.rxtx.dev/assistant/projectbrief`, etc.).
public struct ProjectBrief: Codable, Equatable, Hashable, Sendable, Identifiable {
    public enum Status: String, Codable, Hashable, Sendable {
        case ready
        case requested
        case error

        public init(from decoder: any Decoder) throws {
            let container = try decoder.singleValueContainer()
            let raw = (try? container.decode(String.self)) ?? "ready"
            self = Self.parse(raw)
        }

        static func parse(_ raw: String?) -> Status {
            switch raw?.lowercased() {
            case "requested", "pending", "running": .requested
            case "error", "failed": .error
            default: .ready
            }
        }
    }

    /// Normalized `stateBand` classification handling both substrate enum values
    /// (`ontrack`, `needsyou`, `blocked`, `quiet`) and underscore spellings (`on_track`, `needs_you`).
    public enum Band: String, Codable, Hashable, Sendable {
        case onTrack
        case needsYou
        case blocked
        case quiet
        case custom

        public init(_ raw: String) {
            let normalized = raw.lowercased().filter(\.isLetter)
            switch normalized {
            case "ontrack": self = .onTrack
            case "needsyou": self = .needsYou
            case "blocked": self = .blocked
            case "quiet": self = .quiet
            default: self = .custom
            }
        }
    }

    public static func normalizedBand(_ raw: String?) -> Band? {
        guard let trimmed = raw?.trimmingCharacters(in: .whitespacesAndNewlines), !trimmed.isEmpty else { return nil }
        return Band(trimmed)
    }

    public static func bandDisplayLabel(_ raw: String?) -> String? {
        guard let trimmed = raw?.trimmingCharacters(in: .whitespacesAndNewlines), !trimmed.isEmpty else { return nil }
        switch Band(trimmed) {
        case .onTrack: return "On track"
        case .needsYou: return "Needs you"
        case .blocked: return "Blocked"
        case .quiet: return "Quiet"
        case .custom:
            let spaced = trimmed.replacingOccurrences(of: "_", with: " ")
            return spaced.prefix(1).uppercased() + spaced.dropFirst()
        }
    }

    public struct Citation: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var index: Int
        public var title: String
        public var kind: String?
        public var path: String?
        public var url: String?

        public var id: String { "\(index):\(path ?? url ?? title)" }

        public init(index: Int, title: String, kind: String? = nil, path: String? = nil, url: String? = nil) {
            self.index = index
            self.title = title
            self.kind = kind
            self.path = path
            self.url = url
        }

        public init(from decoder: any Decoder) throws {
            let container = try decoder.container(keyedBy: CodingKeys.self)
            index = try container.decodeIfPresent(Int.self, forKey: .index) ?? 0
            title = try container.decodeIfPresent(String.self, forKey: .title) ?? ""
            kind = try container.decodeIfPresent(String.self, forKey: .kind)
            path = try container.decodeIfPresent(String.self, forKey: .path)
            url = try container.decodeIfPresent(String.self, forKey: .url)
        }

        init?(_ value: JSONValue, fallbackIndex: Int) {
            let path = pickValue(value, ["path", "record", "ref"])?.referencePath ?? pickValue(value, ["path", "record", "ref"])?.text ?? value.referencePath
            let url = pickValue(value, ["url", "href", "link"])?.text
            let title = pickValue(value, ["title", "label", "name"])?.text ?? path ?? url
            guard let title, !title.isEmpty else { return nil }
            index = pickValue(value, ["index", "idx", "n"])?.int ?? fallbackIndex
            self.title = title
            kind = pickValue(value, ["kind", "type"])?.text
            self.path = path
            self.url = url
        }
    }

    public struct LinkedPR: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var number: Int?
        public var repo: String?
        public var title: String
        public var url: String?
        public var state: String?
        public var checks: String?
        public var reviewState: String?
        public var author: String?
        public var path: String?

        public var id: String { path ?? url ?? "\(repo ?? "")#\(number ?? 0):\(title)" }

        public init(
            number: Int? = nil, repo: String? = nil, title: String, url: String? = nil, state: String? = nil,
            checks: String? = nil, reviewState: String? = nil, author: String? = nil, path: String? = nil
        ) {
            self.number = number
            self.repo = repo
            self.title = title
            self.url = url
            self.state = state
            self.checks = checks
            self.reviewState = reviewState
            self.author = author
            self.path = path
        }

        public init(from decoder: any Decoder) throws {
            let container = try decoder.container(keyedBy: CodingKeys.self)
            number = try container.decodeIfPresent(Int.self, forKey: .number)
            repo = try container.decodeIfPresent(String.self, forKey: .repo)
            title = try container.decodeIfPresent(String.self, forKey: .title) ?? "Pull request"
            url = try container.decodeIfPresent(String.self, forKey: .url)
            state = try container.decodeIfPresent(String.self, forKey: .state)
            checks = try container.decodeIfPresent(String.self, forKey: .checks)
            reviewState = try container.decodeIfPresent(String.self, forKey: .reviewState)
            author = try container.decodeIfPresent(String.self, forKey: .author)
            path = try container.decodeIfPresent(String.self, forKey: .path)
        }

        init?(_ value: JSONValue) {
            let number = pickValue(value, ["number", "prNumber", "pr_number"])?.int
            let repo = pickValue(value, ["repo", "repository"])?.text
            let url = pickValue(value, ["url", "htmlUrl", "html_url"])?.text
            let path = pickValue(value, ["path", "record", "ref"])?.referencePath ?? pickValue(value, ["path", "record", "ref"])?.text ?? value.referencePath
            let title = pickValue(value, ["title", "name"])?.text ?? (number.map { "#\($0)" }) ?? path ?? url
            guard let title, !title.isEmpty else { return nil }
            self.number = number
            self.repo = repo
            self.title = title
            self.url = url
            state = pickValue(value, ["state", "status"])?.text
            checks = pickValue(value, ["checks", "ci", "checksState", "checks_state"])?.text
            reviewState = pickValue(value, ["reviewState", "review_state", "review"])?.text
            author = pickValue(value, ["author", "user"])?.text
            self.path = path
        }
    }

    public struct LinkedThread: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var title: String
        public var channel: String?
        public var author: String?
        public var summary: String?
        public var waitingOnMe: Bool
        public var updatedAt: Date?
        public var url: String?
        public var path: String?

        public init(
            id: String = UUID().uuidString, title: String, channel: String? = nil, author: String? = nil,
            summary: String? = nil, waitingOnMe: Bool = false, updatedAt: Date? = nil, url: String? = nil, path: String? = nil
        ) {
            self.id = id
            self.title = title
            self.channel = channel
            self.author = author
            self.summary = summary
            self.waitingOnMe = waitingOnMe
            self.updatedAt = updatedAt
            self.url = url
            self.path = path
        }

        public init(from decoder: any Decoder) throws {
            let container = try decoder.container(keyedBy: CodingKeys.self)
            let path = try container.decodeIfPresent(String.self, forKey: .path)
            let url = try container.decodeIfPresent(String.self, forKey: .url)
            let title = try container.decodeIfPresent(String.self, forKey: .title) ?? "Thread"
            self.path = path
            self.url = url
            self.title = title
            id = try container.decodeIfPresent(String.self, forKey: .id) ?? path ?? url ?? title
            channel = try container.decodeIfPresent(String.self, forKey: .channel)
            author = try container.decodeIfPresent(String.self, forKey: .author)
            summary = try container.decodeIfPresent(String.self, forKey: .summary)
            waitingOnMe = try container.decodeIfPresent(Bool.self, forKey: .waitingOnMe) ?? false
            updatedAt = try container.decodeIfPresent(Date.self, forKey: .updatedAt)
        }

        init?(_ value: JSONValue, index: Int) {
            let path = pickValue(value, ["path", "record", "ref"])?.referencePath ?? pickValue(value, ["path", "record", "ref"])?.text ?? value.referencePath
            let url = pickValue(value, ["url", "permalink"])?.text
            let channel = pickValue(value, ["channel", "room", "place"])?.text
            let title = pickValue(value, ["title", "subject", "label", "name"])?.text ?? channel ?? path ?? url
            guard let title, !title.isEmpty else { return nil }
            self.id = pickValue(value, ["id"])?.text ?? path ?? url ?? "thread-\(index)"
            self.title = title
            self.channel = channel
            author = pickValue(value, ["author", "from", "sender"])?.text
            summary = pickValue(value, ["summary", "snippet", "preview", "lastMessage", "last_message", "text"])?.text
            waitingOnMe = pickValue(value, ["waitingOnMe", "waiting_on_me", "waiting", "needsReply", "needs_reply"])?.bool ?? false
            updatedAt = pickValue(value, ["updatedAt", "updated_at", "at"])?.text.flatMap(Timestamp.parse)
            self.url = url
            self.path = path
        }
    }

    public struct LinkedSessionRef: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var title: String
        public var tool: String?
        public var host: String?
        public var state: String?
        public var threadID: String?
        public var lastLine: String?
        public var activeAt: Date?
        public var url: String?
        public var path: String?

        public init(
            id: String = UUID().uuidString, title: String, tool: String? = nil, host: String? = nil, state: String? = nil,
            threadID: String? = nil, lastLine: String? = nil, activeAt: Date? = nil, url: String? = nil, path: String? = nil
        ) {
            self.id = id
            self.title = title
            self.tool = tool
            self.host = host
            self.state = state
            self.threadID = threadID
            self.lastLine = lastLine
            self.activeAt = activeAt
            self.url = url
            self.path = path
        }

        public init(from decoder: any Decoder) throws {
            let container = try decoder.container(keyedBy: CodingKeys.self)
            let path = try container.decodeIfPresent(String.self, forKey: .path)
            let url = try container.decodeIfPresent(String.self, forKey: .url)
            let title = try container.decodeIfPresent(String.self, forKey: .title) ?? "Session"
            self.path = path
            self.url = url
            self.title = title
            id = try container.decodeIfPresent(String.self, forKey: .id) ?? path ?? url ?? title
            tool = try container.decodeIfPresent(String.self, forKey: .tool)
            host = try container.decodeIfPresent(String.self, forKey: .host)
            state = try container.decodeIfPresent(String.self, forKey: .state)
            threadID = try container.decodeIfPresent(String.self, forKey: .threadID)
            lastLine = try container.decodeIfPresent(String.self, forKey: .lastLine)
            activeAt = try container.decodeIfPresent(Date.self, forKey: .activeAt)
        }

        init?(_ value: JSONValue, index: Int) {
            let path = pickValue(value, ["path", "record", "ref"])?.referencePath ?? pickValue(value, ["path", "record", "ref"])?.text ?? value.referencePath
            let url = pickValue(value, ["url"])?.text
            let threadID = pickValue(value, ["threadID", "threadId", "thread_id", "thread"])?.text
            let rawTitle = pickValue(value, ["title", "name", "label"])?.text
            let title = rawTitle ?? threadID ?? path ?? url
            guard let title, !title.isEmpty else { return nil }
            id = pickValue(value, ["id"])?.text ?? path ?? threadID ?? "session-\(index)"
            self.title = title
            tool = pickValue(value, ["tool"])?.text
            host = pickValue(value, ["host"])?.text
            state = pickValue(value, ["state", "status"])?.text
            self.threadID = threadID
            lastLine = pickValue(value, ["lastLine", "last_line", "summary"])?.text
            activeAt = pickValue(value, ["activeAt", "active_at", "updatedAt", "updated_at"])?.text.flatMap(Timestamp.parse)
            self.url = url
            self.path = path
        }
    }

    public struct LinkedMeetingRef: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var title: String
        public var start: Date?
        public var end: Date?
        public var attendees: [String]
        public var url: String?
        public var path: String?

        public init(
            id: String = UUID().uuidString, title: String, start: Date? = nil, end: Date? = nil,
            attendees: [String] = [], url: String? = nil, path: String? = nil
        ) {
            self.id = id
            self.title = title
            self.start = start
            self.end = end
            self.attendees = attendees
            self.url = url
            self.path = path
        }

        public init(from decoder: any Decoder) throws {
            let container = try decoder.container(keyedBy: CodingKeys.self)
            let path = try container.decodeIfPresent(String.self, forKey: .path)
            let url = try container.decodeIfPresent(String.self, forKey: .url)
            let title = try container.decodeIfPresent(String.self, forKey: .title) ?? "Meeting"
            self.path = path
            self.url = url
            self.title = title
            id = try container.decodeIfPresent(String.self, forKey: .id) ?? path ?? url ?? title
            start = try container.decodeIfPresent(Date.self, forKey: .start)
            end = try container.decodeIfPresent(Date.self, forKey: .end)
            attendees = try container.decodeIfPresent([String].self, forKey: .attendees) ?? []
        }

        init?(_ value: JSONValue, index: Int) {
            let path = pickValue(value, ["path", "record", "ref"])?.referencePath ?? pickValue(value, ["path", "record", "ref"])?.text ?? value.referencePath
            let url = pickValue(value, ["url"])?.text
            let title = pickValue(value, ["title", "summary", "name"])?.text ?? path ?? url
            guard let title, !title.isEmpty else { return nil }
            id = pickValue(value, ["id"])?.text ?? path ?? "meeting-\(index)"
            self.title = title
            start = pickValue(value, ["start", "startAt", "start_at"])?.text.flatMap(Timestamp.parse)
            end = pickValue(value, ["end", "endAt", "end_at"])?.text.flatMap(Timestamp.parse)
            attendees = (value["attendees"]?.array ?? []).compactMap { $0["name"]?.text ?? $0["email"]?.text ?? $0.text }
            self.url = url
            self.path = path
        }
    }

    public struct LinkedDoc: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var title: String
        public var kind: String?
        public var subtitle: String?
        public var url: String?
        public var path: String?

        public init(
            id: String = UUID().uuidString, title: String, kind: String? = nil,
            subtitle: String? = nil, url: String? = nil, path: String? = nil
        ) {
            self.id = id
            self.title = title
            self.kind = kind
            self.subtitle = subtitle
            self.url = url
            self.path = path
        }

        public init(from decoder: any Decoder) throws {
            let container = try decoder.container(keyedBy: CodingKeys.self)
            let path = try container.decodeIfPresent(String.self, forKey: .path)
            let url = try container.decodeIfPresent(String.self, forKey: .url)
            let title = try container.decodeIfPresent(String.self, forKey: .title) ?? "Document"
            self.path = path
            self.url = url
            self.title = title
            id = try container.decodeIfPresent(String.self, forKey: .id) ?? path ?? url ?? title
            kind = try container.decodeIfPresent(String.self, forKey: .kind)
            subtitle = try container.decodeIfPresent(String.self, forKey: .subtitle)
        }

        init?(_ value: JSONValue, index: Int) {
            let path = pickValue(value, ["path", "record", "ref"])?.referencePath ?? pickValue(value, ["path", "record", "ref"])?.text ?? value.referencePath
            let url = pickValue(value, ["url"])?.text
            let title = pickValue(value, ["title", "name", "label"])?.text ?? path ?? url
            guard let title, !title.isEmpty else { return nil }
            id = pickValue(value, ["id"])?.text ?? path ?? url ?? "doc-\(index)"
            self.title = title
            kind = pickValue(value, ["kind", "type"])?.text
            subtitle = pickValue(value, ["subtitle", "summary", "description"])?.text
            self.url = url
            self.path = path
        }
    }

    public struct CalendarClash: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var title: String
        public var withTitle: String
        public var start: Date?
        public var end: Date?
        public var path: String?
        public var withPath: String?

        public var id: String { "\(title)|\(withTitle)|\(start?.timeIntervalSince1970 ?? 0)" }

        public init(title: String, withTitle: String, start: Date? = nil, end: Date? = nil, path: String? = nil, withPath: String? = nil) {
            self.title = title
            self.withTitle = withTitle
            self.start = start
            self.end = end
            self.path = path
            self.withPath = withPath
        }

        public init(from decoder: any Decoder) throws {
            let container = try decoder.container(keyedBy: CodingKeys.self)
            title = try container.decodeIfPresent(String.self, forKey: .title) ?? ""
            withTitle = try container.decodeIfPresent(String.self, forKey: .withTitle) ?? ""
            start = try container.decodeIfPresent(Date.self, forKey: .start)
            end = try container.decodeIfPresent(Date.self, forKey: .end)
            path = try container.decodeIfPresent(String.self, forKey: .path)
            withPath = try container.decodeIfPresent(String.self, forKey: .withPath)
        }

        init?(_ value: JSONValue) {
            let title = pickValue(value, ["title", "firstTitle", "first_title"])?.text
            let withTitle = pickValue(value, ["withTitle", "with_title", "otherTitle", "other_title", "secondTitle", "second_title"])?.text
            guard let title, !title.isEmpty, let withTitle, !withTitle.isEmpty else { return nil }
            self.title = title
            self.withTitle = withTitle
            start = pickValue(value, ["start", "startAt", "start_at"])?.text.flatMap(Timestamp.parse)
            end = pickValue(value, ["end", "endAt", "end_at"])?.text.flatMap(Timestamp.parse)
            path = pickValue(value, ["path"])?.referencePath ?? pickValue(value, ["path"])?.text
            withPath = pickValue(value, ["withPath", "with_path"])?.referencePath ?? pickValue(value, ["withPath", "with_path"])?.text
        }
    }

    public var id: String
    public var kind: String
    public var version: Int
    public var project: String?
    public var status: Status
    public var stateWord: String?
    public var stateBand: String?
    public var summary: String?
    public var nextMove: String?
    public var updatedAt: Date?
    public var citations: [Citation]
    public var openPRs: [LinkedPR]
    public var activeThreads: [LinkedThread]
    public var sessions: [LinkedSessionRef]
    public var upcomingMeetings: [LinkedMeetingRef]
    public var keyDocs: [LinkedDoc]
    public var clashes: [CalendarClash]
    public var sources: [String]

    public var isEmergent: Bool { id.lowercased() == "emergent" }

    public init(
        id: String,
        kind: String = TodayKinds.projectBriefCandidates[0],
        version: Int = 1,
        project: String? = nil,
        status: Status = .ready,
        stateWord: String? = nil,
        stateBand: String? = nil,
        summary: String? = nil,
        nextMove: String? = nil,
        updatedAt: Date? = nil,
        citations: [Citation] = [],
        openPRs: [LinkedPR] = [],
        activeThreads: [LinkedThread] = [],
        sessions: [LinkedSessionRef] = [],
        upcomingMeetings: [LinkedMeetingRef] = [],
        keyDocs: [LinkedDoc] = [],
        clashes: [CalendarClash] = [],
        sources: [String] = []
    ) {
        self.id = id
        self.kind = kind
        self.version = version
        self.project = project
        self.status = status
        self.stateWord = stateWord
        self.stateBand = stateBand
        self.summary = summary
        self.nextMove = nextMove
        self.updatedAt = updatedAt
        self.citations = citations
        self.openPRs = openPRs
        self.activeThreads = activeThreads
        self.sessions = sessions
        self.upcomingMeetings = upcomingMeetings
        self.keyDocs = keyDocs
        self.clashes = clashes
        self.sources = sources
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decodeIfPresent(String.self, forKey: .id) ?? ""
        kind = try container.decodeIfPresent(String.self, forKey: .kind) ?? TodayKinds.projectBriefCandidates[0]
        version = try container.decodeIfPresent(Int.self, forKey: .version) ?? 1
        project = try container.decodeIfPresent(String.self, forKey: .project)
        status = try container.decodeIfPresent(Status.self, forKey: .status) ?? .ready
        stateWord = try container.decodeIfPresent(String.self, forKey: .stateWord)
        stateBand = try container.decodeIfPresent(String.self, forKey: .stateBand)
        summary = try container.decodeIfPresent(String.self, forKey: .summary)
        nextMove = try container.decodeIfPresent(String.self, forKey: .nextMove)
        updatedAt = try container.decodeIfPresent(Date.self, forKey: .updatedAt)
        citations = try container.decodeIfPresent([Citation].self, forKey: .citations) ?? []
        openPRs = try container.decodeIfPresent([LinkedPR].self, forKey: .openPRs) ?? []
        activeThreads = try container.decodeIfPresent([LinkedThread].self, forKey: .activeThreads) ?? []
        sessions = try container.decodeIfPresent([LinkedSessionRef].self, forKey: .sessions) ?? []
        upcomingMeetings = try container.decodeIfPresent([LinkedMeetingRef].self, forKey: .upcomingMeetings) ?? []
        keyDocs = try container.decodeIfPresent([LinkedDoc].self, forKey: .keyDocs) ?? []
        clashes = try container.decodeIfPresent([CalendarClash].self, forKey: .clashes) ?? []
        sources = try container.decodeIfPresent([String].self, forKey: .sources) ?? []
    }

    public init?(_ record: Record) {
        guard record.deletedAt == nil,
            TodayKinds.projectBriefCandidates.contains(record.kind) || record.kind.hasSuffix("/projectbrief"),
            !record.id.isEmpty
        else { return nil }
        id = record.id
        kind = record.kind
        version = record.version
        project = pickValue(record, "project", "list")?.referencePath ?? pickValue(record, "project", "list")?.text
        status = Status.parse(pickValue(record, "status")?.text)
        stateWord = pickValue(record, "stateWord", "state_word")?.text
        stateBand = pickValue(record, "stateBand", "state_band")?.text
        summary = pickValue(record, "summary")?.text
        nextMove = pickValue(record, "nextMove", "next_move")?.text
        updatedAt = pickValue(record, "updatedAt", "updated_at")?.text.flatMap(Timestamp.parse) ?? record.updatedDate
        citations = (pickValue(record, "citations")?.array ?? []).enumerated().compactMap { Citation($0.element, fallbackIndex: $0.offset + 1) }
        openPRs = (pickValue(record, "openPRs", "open_prs", "prs")?.array ?? []).compactMap(LinkedPR.init)
        activeThreads = (pickValue(record, "activeThreads", "active_threads", "threads")?.array ?? []).enumerated().compactMap {
            LinkedThread($0.element, index: $0.offset)
        }
        sessions = (pickValue(record, "sessions")?.array ?? []).enumerated().compactMap { LinkedSessionRef($0.element, index: $0.offset) }
        upcomingMeetings = (pickValue(record, "upcomingMeetings", "upcoming_meetings", "meetings")?.array ?? []).enumerated().compactMap {
            LinkedMeetingRef($0.element, index: $0.offset)
        }
        keyDocs = (pickValue(record, "keyDocs", "key_docs", "docs")?.array ?? []).enumerated().compactMap { LinkedDoc($0.element, index: $0.offset) }
        clashes = (pickValue(record, "clashes", "calendarClashes", "calendar_clashes")?.array ?? []).compactMap(CalendarClash.init)
        sources = (pickValue(record, "sources")?.array ?? []).compactMap {
            $0.referencePath ?? $0.text ?? pickValue($0, ["path", "ref", "url"])?.referencePath ?? pickValue($0, ["path", "ref", "url"])?.text
        }
    }
}

/// Scheduled patch or follow-up action (`substrate.reamde.dev/core/scheduledaction`).
public struct ScheduledActionItem: Codable, Equatable, Hashable, Sendable, Identifiable {
    public enum State: String, Codable, Hashable, Sendable {
        case scheduled
        case running
        case done
        case skipped
        case failed
        case canceled

        public init(from decoder: any Decoder) throws {
            let container = try decoder.singleValueContainer()
            let raw = (try? container.decode(String.self)) ?? "scheduled"
            self = Self.parse(raw)
        }

        static func parse(_ raw: String?) -> State {
            switch raw?.lowercased() {
            case "running": .running
            case "done", "completed", "succeeded": .done
            case "skipped": .skipped
            case "failed", "error": .failed
            case "canceled", "cancelled": .canceled
            default: .scheduled
            }
        }
    }

    public var id: String
    public var version: Int
    public var label: String
    public var state: State
    public var enabled: Bool
    public var runAt: Date
    public var rrule: String?
    public var subject: String?
    public var actionKind: String
    public var actionSummary: String?

    public var isScheduledOrRunning: Bool { state == .scheduled || state == .running }

    public init(
        id: String,
        version: Int = 1,
        label: String,
        state: State = .scheduled,
        enabled: Bool = true,
        runAt: Date,
        rrule: String? = nil,
        subject: String? = nil,
        actionKind: String = "patch",
        actionSummary: String? = nil
    ) {
        self.id = id
        self.version = version
        self.label = label
        self.state = state
        self.enabled = enabled
        self.runAt = runAt
        self.rrule = rrule
        self.subject = subject
        self.actionKind = actionKind
        self.actionSummary = actionSummary
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decodeIfPresent(String.self, forKey: .id) ?? ""
        version = try container.decodeIfPresent(Int.self, forKey: .version) ?? 1
        label = try container.decodeIfPresent(String.self, forKey: .label) ?? "Scheduled action"
        state = try container.decodeIfPresent(State.self, forKey: .state) ?? .scheduled
        enabled = try container.decodeIfPresent(Bool.self, forKey: .enabled) ?? true
        runAt = try container.decodeIfPresent(Date.self, forKey: .runAt) ?? .distantFuture
        rrule = try container.decodeIfPresent(String.self, forKey: .rrule)
        subject = try container.decodeIfPresent(String.self, forKey: .subject)
        actionKind = try container.decodeIfPresent(String.self, forKey: .actionKind) ?? "patch"
        actionSummary = try container.decodeIfPresent(String.self, forKey: .actionSummary)
    }

    public init?(_ record: Record) {
        guard record.deletedAt == nil, record.kind == TodayKinds.scheduledAction, !record.id.isEmpty else { return nil }
        let rawRunAt = pickValue(record, "runAt", "run_at", "nextRunAt", "next_run_at", "at")?.text.flatMap(Timestamp.parse)
        let rawLabel = pickValue(record, "label", "title", "name")?.text
        let rawState = pickValue(record, "state", "status")?.text
        guard rawRunAt != nil || rawLabel != nil || rawState != nil else { return nil }
        id = record.id
        version = record.version
        label = rawLabel.flatMap { $0.isEmpty ? nil : $0 } ?? "Scheduled action"
        state = State.parse(rawState)
        enabled = pickValue(record, "enabled")?.bool ?? true
        runAt = rawRunAt ?? record.updatedDate
        let recurrenceObj = record["recurrence"]?.object
        rrule =
            recurrenceObj?["rrule"]?.text.flatMap { $0.isEmpty ? nil : $0 }
            ?? pickValue(record, "rrule", "recurrence")?.text.flatMap { $0.isEmpty ? nil : $0 }
        let actionObj = record["action"]?.object
        let patchObj = actionObj?["patch"]?.object
        let followupObj = actionObj?["followup"]?.object
        let patchTarget = patchObj?["target"]?.referencePath ?? patchObj?["target"]?.text
        subject =
            pickValue(record, "subject", "target", "task")?.referencePath
            ?? pickValue(record, "subject", "target", "task")?.text
            ?? patchTarget
        let explicitKind = pickValue(record, "actionKind", "action_kind", "kind")?.text?.lowercased()
        let hasFollowup = followupObj != nil || pickValue(record, "prompt", "followup", "message") != nil
        if let explicitKind, !explicitKind.isEmpty {
            actionKind = explicitKind == "follow_up" || explicitKind == "message" ? "followup" : explicitKind
        } else {
            actionKind = hasFollowup ? "followup" : "patch"
        }
        let patchProps =
            patchObj?["properties"]?.object
            ?? patchObj
            ?? pickValue(record, "patch", "properties", "set")?.object
        let followupPrompt =
            followupObj?["prompt"]?.text
            ?? pickValue(record, "prompt", "message")?.text
        let followupFunction = followupObj?["function"]?.referencePath ?? followupObj?["function"]?.text
        let followupAgent = followupObj?["agent"]?.referencePath ?? followupObj?["agent"]?.text
        if let explicitSummary = pickValue(record, "actionSummary", "action_summary", "summary")?.text, !explicitSummary.isEmpty {
            actionSummary = explicitSummary
        } else if let prompt = followupPrompt, !prompt.isEmpty {
            actionSummary = String(prompt.prefix(120))
        } else if let followupFunction, !followupFunction.isEmpty {
            actionSummary = "Run \(followupFunction.split(separator: "/").last.map(String.init) ?? followupFunction)"
        } else if let followupAgent, !followupAgent.isEmpty {
            actionSummary = "Ask \(followupAgent.split(separator: "/").last.map(String.init) ?? followupAgent)"
        } else if let patchProps, !patchProps.isEmpty {
            let ignoredKeys: Set<String> = ["op", "target", "ifVersion", "precondition"]
            let displayKeys = patchProps.keys.filter { !ignoredKeys.contains($0) }.sorted()
            if displayKeys.isEmpty {
                actionSummary = patchObj?["op"]?.text.map { $0.capitalized }
            } else {
                actionSummary = displayKeys.map { key in
                    let value = patchProps[key]?.text ?? patchProps[key]?.bool.map { $0 ? "true" : "false" } ?? patchProps[key]?.int.map(String.init) ?? ""
                    return value.isEmpty ? key : "\(key.capitalized) -> \(value)"
                }.joined(separator: ", ")
            }
        } else {
            actionSummary = nil
        }
    }
}

/// Request envelope for invoking `~/t3/start` or `~/t3/send`.
public struct T3Dispatch: Codable, Equatable, Sendable {
    public var workVersion: Int?
    public var id: String
    public var callable: String
    public var input: JSONObject
    public var fallbackInput: JSONObject?
    public var idempotencyKey: String
    public var label: String
    public var taskID: String?
    public var listID: String?

    public init(
        id: String, callable: String, input: JSONObject, fallbackInput: JSONObject? = nil,
        idempotencyKey: String, label: String, taskID: String? = nil, listID: String? = nil
    ) {
        self.id = id
        self.callable = callable
        self.input = input
        self.fallbackInput = fallbackInput
        self.idempotencyKey = idempotencyKey
        self.label = label
        self.taskID = taskID
        self.listID = listID
    }

    /// Pure deterministic FNV-1a 128-bit key derived from invocation inputs.
    public static func deterministicKey(
        callable: String, primary: String, secondary: String?, tertiary: String?, prompt: String
    ) -> String {
        let joined = [callable, primary, secondary ?? "", tertiary ?? "", prompt].joined(separator: "\u{1f}")
        func fnv1a64(_ bytes: some Sequence<UInt8>, seed: UInt64) -> UInt64 {
            var hash: UInt64 = seed
            for byte in bytes {
                hash ^= UInt64(byte)
                hash = hash &* 1_099_511_628_211
            }
            return hash
        }
        let utf8 = Array(joined.utf8)
        let h1 = fnv1a64(utf8, seed: 14_695_981_039_346_656_037)
        let h2 = fnv1a64(utf8.reversed(), seed: 0x9E37_79B9_7F4A_7C15)
        let p1 = String(h1, radix: 16)
        let p2 = String(h2, radix: 16)
        return "t3-\(p1)-\(p2)"
    }
}

/// Chief of Staff contextual attachment (`mneme.rxtx.dev/assistant/attachment`).
public struct ContextAttachment: Codable, Equatable, Hashable, Sendable, Identifiable {
    public enum Phase: String, Codable, Hashable, Sendable, CaseIterable {
        case pre, post, live, brief, digest

        public static func parse(_ raw: String?) -> Phase {
            switch raw?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
            case "pre": .pre
            case "post": .post
            case "live": .live
            case "brief": .brief
            case "digest": .digest
            default: .brief
            }
        }
    }

    public enum Status: String, Codable, Hashable, Sendable, CaseIterable {
        case queued, requested, running, ready, waiting, skipped, error

        public static func parse(_ raw: String?) -> Status {
            switch raw?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
            case "queued": .queued
            case "requested": .requested
            case "running": .running
            case "ready": .ready
            case "waiting": .waiting
            case "skipped": .skipped
            case "error": .error
            default: .ready
            }
        }
    }

    public struct Link: Codable, Equatable, Hashable, Sendable, Identifiable {
        public enum Kind: String, Codable, Hashable, Sendable, CaseIterable {
            case ashby, linkedin, guide, transcript, briefing, pr, thread, session, doc, email, other

            public static func parse(_ raw: String?) -> Kind {
                let normalized = raw?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
                return Kind(rawValue: normalized) ?? .other
            }

            public var symbol: String {
                switch self {
                case .ashby: "person.badge.shield.checkmark"
                case .linkedin: "person.crop.square"
                case .guide: "book.closed"
                case .transcript: "waveform.and.mic"
                case .briefing: "sparkles"
                case .pr: "arrow.triangle.pull"
                case .thread: "bubble.left.and.bubble.right"
                case .session: "terminal"
                case .doc: "doc.text"
                case .email: "envelope"
                case .other: "link"
                }
            }
        }

        public var id: String
        public var label: String
        public var kind: Kind
        public var url: String?
        public var record: String?
        public var subtitle: String?

        public init(id: String, label: String, kind: Kind = .other, url: String? = nil, record: String? = nil, subtitle: String? = nil) {
            self.id = id
            self.label = label
            self.kind = kind
            self.url = url
            self.record = record
            self.subtitle = subtitle
        }

        public init(from decoder: any Decoder) throws {
            let values = try decoder.container(keyedBy: CodingKeys.self)
            id = try values.decodeIfPresent(String.self, forKey: .id) ?? UUID().uuidString.lowercased()
            label = try values.decodeIfPresent(String.self, forKey: .label) ?? "Link"
            let rawKind = try? values.decodeIfPresent(String.self, forKey: .kind)
            kind = Kind.parse(rawKind)
            url = try values.decodeIfPresent(String.self, forKey: .url)
            record = try values.decodeIfPresent(String.self, forKey: .record)
            subtitle = try values.decodeIfPresent(String.self, forKey: .subtitle)
        }

        init?(_ value: JSONValue, index: Int) {
            let label = pickValue(value, ["label", "title", "name"])?.text ?? ""
            let url = pickValue(value, ["url", "href"])?.text
            let record = pickValue(value, ["record", "path", "ref"])?.referencePath ?? pickValue(value, ["record", "path", "ref"])?.text
            guard !label.isEmpty || !(url ?? "").isEmpty || !(record ?? "").isEmpty else { return nil }
            self.id = pickValue(value, ["id"])?.text ?? "link-\(index)"
            self.label = label.isEmpty ? (url ?? record ?? "Link") : label
            self.kind = Kind.parse(pickValue(value, ["kind", "type"])?.text)
            self.url = url
            self.record = record
            self.subtitle = pickValue(value, ["subtitle", "detail"])?.text
        }
    }

    public struct Section: Codable, Equatable, Hashable, Sendable, Identifiable {
        public var id: String
        public var title: String
        public var body: String
        public var copyable: Bool
        public var defaultOpen: Bool

        public init(id: String, title: String, body: String, copyable: Bool = false, defaultOpen: Bool = false) {
            self.id = id
            self.title = title
            self.body = body
            self.copyable = copyable
            self.defaultOpen = defaultOpen
        }

        public init(from decoder: any Decoder) throws {
            let values = try decoder.container(keyedBy: CodingKeys.self)
            id = try values.decodeIfPresent(String.self, forKey: .id) ?? UUID().uuidString.lowercased()
            title = try values.decodeIfPresent(String.self, forKey: .title) ?? "Section"
            body = try values.decodeIfPresent(String.self, forKey: .body) ?? ""
            copyable = try values.decodeIfPresent(Bool.self, forKey: .copyable) ?? false
            defaultOpen = try values.decodeIfPresent(Bool.self, forKey: .defaultOpen) ?? false
        }

        init?(_ value: JSONValue, index: Int) {
            let title = pickValue(value, ["title", "heading", "name"])?.text ?? ""
            let body = pickValue(value, ["body", "content", "markdown", "text"])?.text ?? ""
            guard !title.isEmpty || !body.isEmpty else { return nil }
            self.id = pickValue(value, ["id"])?.text ?? "section-\(index)"
            self.title = title.isEmpty ? "Notes" : title
            self.body = body
            self.copyable = pickValue(value, ["copyable"])?.bool ?? false
            self.defaultOpen = pickValue(value, ["defaultOpen", "default_open", "open"])?.bool ?? false
        }
    }

    public struct Action: Codable, Equatable, Hashable, Sendable, Identifiable {
        public enum Kind: String, Codable, Hashable, Sendable, CaseIterable {
            case t3start, t3send, mnemechat, draftreply, copytext, openurl, callfunction

            public static func parse(_ raw: String?) -> Kind {
                let normalized = raw?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? ""
                return Kind(rawValue: normalized) ?? .openurl
            }

            public var symbol: String {
                switch self {
                case .t3start, .t3send: "terminal"
                case .mnemechat: "sparkles"
                case .draftreply: "square.and.pencil"
                case .copytext: "doc.on.doc"
                case .openurl: "arrow.up.right"
                case .callfunction: "play.circle"
                }
            }
        }

        public var id: String
        public var kind: Kind
        public var label: String
        public var summary: String?
        public var url: String?
        public var callable: String?
        public var prompt: String?
        public var copyText: String?
        public var payload: JSONObject?
        public var requiresApproval: Bool

        /// Normalizes legacy assistant naming ("Ask Mneme" -> "Ask Moss").
        public static func normalizeLabel(_ raw: String) -> String {
            let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
            if trimmed.caseInsensitiveCompare("Ask Mneme") == .orderedSame { return "Ask Moss" }
            if trimmed.range(of: #"^Ask\s+Mneme\b"#, options: [.regularExpression, .caseInsensitive]) != nil {
                return trimmed.replacingOccurrences(
                    of: "Mneme",
                    with: "Moss",
                    options: .caseInsensitive,
                    range: trimmed.startIndex ..< trimmed.index(trimmed.startIndex, offsetBy: min(trimmed.count, 12))
                )
            }
            return trimmed.isEmpty ? raw : trimmed
        }

        /// Formats a user-facing button/link label, enriching bare `"Open PR #1234"`
        /// labels with a truncated PR title from `titleHint` or `summary`.
        public func displayLabel(titleHint: String? = nil) -> String {
            let base = Self.normalizeLabel(label)
            guard kind == .openurl else { return base }
            return Self.formatPRLabel(base: base, url: url, titleHint: titleHint ?? summary)
        }

        public var displayLabel: String {
            displayLabel(titleHint: nil)
        }

        public static func formatPRLabel(base: String, url: String?, titleHint: String?) -> String {
            let trimmedBase = base.trimmingCharacters(in: .whitespacesAndNewlines)
            let isBarePR: Bool =
                trimmedBase.range(of: #"^(?:open\s+)?pr(?:\s+#?\d+)?$"#, options: [.regularExpression, .caseInsensitive]) != nil
            guard isBarePR else { return trimmedBase }

            var numberPart: String?
            if let range = trimmedBase.range(of: #"#\d+"#, options: .regularExpression) {
                numberPart = String(trimmedBase[range])
            } else if let url, let match = url.range(of: #"/pull/(\d+)"#, options: .regularExpression) {
                let digits = url[match].replacingOccurrences(of: "/pull/", with: "")
                if !digits.isEmpty { numberPart = "#\(digits)" }
            }

            let rawHint = titleHint?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
            var cleanedHint = rawHint
            if let numberPart {
                let prefixPattern = #"^(?:open\s+)?pr\s*"# + NSRegularExpression.escapedPattern(for: numberPart) + #"\s*[:\-–—]?\s*"#
                cleanedHint = cleanedHint.replacingOccurrences(of: prefixPattern, with: "", options: [.regularExpression, .caseInsensitive])
            }
            cleanedHint = cleanedHint.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !cleanedHint.isEmpty, cleanedHint.caseInsensitiveCompare(trimmedBase) != .orderedSame else {
                if let numberPart { return "PR \(numberPart)" }
                return trimmedBase
            }
            let maxTitleLength = 34
            let truncated =
                cleanedHint.count > maxTitleLength
                ? String(cleanedHint.prefix(maxTitleLength)).trimmingCharacters(in: .whitespacesAndNewlines) + "\u{2026}"
                : cleanedHint
            if let numberPart {
                return "PR \(numberPart): \(truncated)"
            }
            return "PR: \(truncated)"
        }

        public init(
            id: String, kind: Kind, label: String, summary: String? = nil, url: String? = nil, callable: String? = nil,
            prompt: String? = nil, copyText: String? = nil, payload: JSONObject? = nil, requiresApproval: Bool = false
        ) {
            self.id = id
            self.kind = kind
            self.label = Self.normalizeLabel(label)
            self.summary = summary
            self.url = url
            self.callable = callable
            self.prompt = prompt
            self.copyText = copyText
            self.payload = payload
            self.requiresApproval = requiresApproval
        }

        public init(from decoder: any Decoder) throws {
            let values = try decoder.container(keyedBy: CodingKeys.self)
            id = try values.decodeIfPresent(String.self, forKey: .id) ?? UUID().uuidString.lowercased()
            let rawKind = try? values.decodeIfPresent(String.self, forKey: .kind)
            kind = Kind.parse(rawKind)
            label = Self.normalizeLabel(try values.decodeIfPresent(String.self, forKey: .label) ?? "Run")
            summary = try values.decodeIfPresent(String.self, forKey: .summary)
            url = try values.decodeIfPresent(String.self, forKey: .url)
            callable = try values.decodeIfPresent(String.self, forKey: .callable)
            prompt = try values.decodeIfPresent(String.self, forKey: .prompt)
            copyText = try values.decodeIfPresent(String.self, forKey: .copyText)
            payload = try values.decodeIfPresent(JSONObject.self, forKey: .payload)
            requiresApproval = try values.decodeIfPresent(Bool.self, forKey: .requiresApproval) ?? false
        }

        init?(_ value: JSONValue, index: Int) {
            let label = pickValue(value, ["label", "title", "name"])?.text ?? ""
            guard !label.isEmpty else { return nil }
            self.id = pickValue(value, ["id"])?.text ?? "action-\(index)"
            self.kind = Kind.parse(pickValue(value, ["kind", "type"])?.text)
            self.label = Self.normalizeLabel(label)
            self.summary = pickValue(value, ["summary", "description"])?.text
            self.url = pickValue(value, ["url", "href"])?.text
            self.callable = pickValue(value, ["callable", "function"])?.referencePath ?? pickValue(value, ["callable", "function"])?.text
            self.prompt = pickValue(value, ["prompt", "message"])?.text
            self.copyText = pickValue(value, ["copyText", "copy_text", "text"])?.text
            self.payload = pickValue(value, ["payload", "input", "arguments"])?.objectValue
            self.requiresApproval = pickValue(value, ["requiresApproval", "requires_approval"])?.bool ?? false
        }
    }

    public var id: String
    public var kind: String
    public var version: Int
    public var target: String?
    public var targetSlot: Date?
    /// Timing explicitly requested in the source. The owner’s due date is independent.
    public var requestedDay: CivilDay?
    public var playbook: String?
    public var phase: Phase
    public var status: Status
    public var scheduledFor: Date?
    public var badge: String?
    public var title: String
    public var summary: String?
    public var links: [Link]
    public var sections: [Section]
    public var actions: [Action]
    public var sources: [String]
    public var citations: [ProjectBrief.Citation]
    public var updatedAt: Date?
    public var error: String?

    public var path: String { "\(kind)/\(id)" }

    public init(
        id: String,
        kind: String = TodayKinds.attachmentCandidates[0],
        version: Int = 1,
        target: String? = nil,
        targetSlot: Date? = nil,
        requestedDay: CivilDay? = nil,
        playbook: String? = nil,
        phase: Phase = .pre,
        status: Status = .ready,
        scheduledFor: Date? = nil,
        badge: String? = nil,
        title: String,
        summary: String? = nil,
        links: [Link] = [],
        sections: [Section] = [],
        actions: [Action] = [],
        sources: [String] = [],
        citations: [ProjectBrief.Citation] = [],
        updatedAt: Date? = nil,
        error: String? = nil
    ) {
        self.id = id
        self.kind = kind
        self.version = version
        self.target = target
        self.targetSlot = targetSlot
        self.requestedDay = requestedDay
        self.playbook = playbook
        self.phase = phase
        self.status = status
        self.scheduledFor = scheduledFor
        self.badge = badge
        self.title = title
        self.summary = summary
        self.links = links
        self.sections = sections
        self.actions = actions
        self.sources = sources
        self.citations = citations
        self.updatedAt = updatedAt
        self.error = error
    }

    public init(from decoder: any Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        id = try values.decodeIfPresent(String.self, forKey: .id) ?? ""
        kind = try values.decodeIfPresent(String.self, forKey: .kind) ?? TodayKinds.attachmentCandidates[0]
        version = try values.decodeIfPresent(Int.self, forKey: .version) ?? 1
        target = try values.decodeIfPresent(String.self, forKey: .target)
        targetSlot = try values.decodeIfPresent(Date.self, forKey: .targetSlot)
        requestedDay = try values.decodeIfPresent(CivilDay.self, forKey: .requestedDay)
        playbook = try values.decodeIfPresent(String.self, forKey: .playbook)
        let rawPhase = try? values.decodeIfPresent(String.self, forKey: .phase)
        phase = Phase.parse(rawPhase)
        let rawStatus = try? values.decodeIfPresent(String.self, forKey: .status)
        status = Status.parse(rawStatus)
        scheduledFor = try values.decodeIfPresent(Date.self, forKey: .scheduledFor)
        badge = try values.decodeIfPresent(String.self, forKey: .badge)
        title = try values.decodeIfPresent(String.self, forKey: .title) ?? ""
        summary = try values.decodeIfPresent(String.self, forKey: .summary)
        links = try values.decodeIfPresent([Link].self, forKey: .links) ?? []
        sections = try values.decodeIfPresent([Section].self, forKey: .sections) ?? []
        actions = try values.decodeIfPresent([Action].self, forKey: .actions) ?? []
        sources = try values.decodeIfPresent([String].self, forKey: .sources) ?? []
        citations = try values.decodeIfPresent([ProjectBrief.Citation].self, forKey: .citations) ?? []
        updatedAt = try values.decodeIfPresent(Date.self, forKey: .updatedAt)
        error = try values.decodeIfPresent(String.self, forKey: .error)
    }

    public init?(_ record: Record) {
        guard record.deletedAt == nil,
            TodayKinds.attachmentCandidates.contains(record.kind) || record.kind.hasSuffix("/attachment"),
            !record.id.isEmpty
        else { return nil }
        id = record.id
        kind = record.kind
        version = record.version
        let targetVal = pickValue(record, "target")
        target = targetVal?.referencePath ?? targetVal?.text ?? targetVal?["ref"]?.referencePath ?? targetVal?["ref"]?.text
        targetSlot = pickValue(record, "targetSlot", "target_slot")?.text.flatMap(Timestamp.parse)
        requestedDay = pickValue(record, "requestedDay")?.text.flatMap(CivilDay.init)
        let playbookVal = pickValue(record, "playbook")
        playbook = playbookVal?.referencePath ?? playbookVal?.text ?? playbookVal?["ref"]?.referencePath ?? playbookVal?["ref"]?.text
        phase = Phase.parse(pickValue(record, "phase")?.text)
        status = Status.parse(pickValue(record, "status")?.text)
        scheduledFor = pickValue(record, "scheduledFor", "scheduled_for")?.text.flatMap(Timestamp.parse)
        badge = pickValue(record, "badge")?.text
        title = pickValue(record, "title", "name")?.text ?? record.title ?? "Context"
        summary = pickValue(record, "summary")?.text
        links = (pickValue(record, "links")?.array ?? []).enumerated().compactMap { Link($0.element, index: $0.offset) }
        sections = (pickValue(record, "sections")?.array ?? []).enumerated().compactMap { Section($0.element, index: $0.offset) }
        actions = (pickValue(record, "actions")?.array ?? []).enumerated().compactMap { Action($0.element, index: $0.offset) }
        sources = (pickValue(record, "sources")?.array ?? []).compactMap {
            $0.referencePath ?? $0.text ?? pickValue($0, ["path", "ref"])?.referencePath ?? pickValue($0, ["path", "ref"])?.text
        }
        citations = (pickValue(record, "citations")?.array ?? []).enumerated().compactMap {
            ProjectBrief.Citation($0.element, fallbackIndex: $0.offset + 1)
        }
        updatedAt = pickValue(record, "updatedAt", "updated_at")?.text.flatMap(Timestamp.parse) ?? record.updatedDate
        error = pickValue(record, "error")?.text
    }

    public var isActionableQueue: Bool { status == .queued || status == .requested || status == .running || status == .waiting }
}

/// Persisted Moss chat thread summary (`substrate.reamde.dev/llm/thread`) for cross-device linking.
public struct ChatThreadSummary: Codable, Equatable, Hashable, Sendable, Identifiable {
    public var id: String
    public var agent: String?
    public var subject: String
    public var lastReply: String?
    public var status: String
    public var updatedAt: Date?
    public var waitingOnPerson: Int

    public init(
        id: String, agent: String? = nil, subject: String, lastReply: String? = nil,
        status: String = "ok", updatedAt: Date? = nil, waitingOnPerson: Int = 0
    ) {
        self.id = id
        self.agent = agent
        self.subject = subject
        self.lastReply = lastReply
        self.status = status
        self.updatedAt = updatedAt
        self.waitingOnPerson = waitingOnPerson
    }

    public init?(_ record: Record) {
        guard record.deletedAt == nil, record.kind == TodayKinds.thread, !record.id.isEmpty else { return nil }
        id = record.id
        agent = record["agent"]?.referencePath ?? record["agent"]?.text
        subject = record["subject"]?.text ?? record.title ?? "Chat with Moss"
        lastReply = record["lastReply"]?.text
        status = record["status"]?.text ?? "ok"
        updatedAt = record["finishedAt"]?.text.flatMap(Timestamp.parse) ?? record.updatedDate
        waitingOnPerson = record["waitingOnPerson"]?.int ?? 0
    }
}

/// Chief of Staff automation playbook (`mneme.rxtx.dev/assistant/playbook`).
public struct Playbook: Codable, Equatable, Hashable, Sendable, Identifiable {
    public enum Autonomy: String, Codable, Hashable, Sendable, CaseIterable {
        case prepare, propose, auto

        public static func parse(_ raw: String?) -> Autonomy {
            switch raw?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
            case "propose": .propose
            case "auto": .auto
            default: .prepare
            }
        }

        public var label: String {
            switch self {
            case .prepare: "Prepare"
            case .propose: "Propose"
            case .auto: "Auto"
            }
        }
    }

    public enum TriggerKind: String, Codable, Hashable, Sendable, CaseIterable {
        case calendar, record, schedule

        public static func parse(_ raw: String?) -> TriggerKind {
            switch raw?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
            case "record": .record
            case "schedule": .schedule
            default: .calendar
            }
        }

        public var label: String {
            switch self {
            case .calendar: "Calendar"
            case .record: "Record"
            case .schedule: "Schedule"
            }
        }
    }

    public enum AttachesTo: String, Codable, Hashable, Sendable, CaseIterable {
        case event, task, project, day

        public static func parse(_ raw: String?) -> AttachesTo {
            switch raw?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() {
            case "task": .task
            case "project": .project
            case "day": .day
            default: .event
            }
        }
    }

    public var id: String
    public var kind: String
    public var version: Int
    public var title: String
    public var enabled: Bool
    public var autonomy: Autonomy
    public var instructions: String
    public var triggerKind: TriggerKind
    public var matcher: JSONValue?
    public var tools: [String]
    public var attachesTo: AttachesTo
    public var model: String?
    public var lastRunAt: Date?
    public var lastRunSummary: String?
    public var runCount: Int

    public var path: String { "\(kind)/\(id)" }

    public var matcherSummary: String? {
        guard let matcher else { return nil }
        if let text = matcher.text, !text.isEmpty { return text }
        guard let obj = matcher.object, !obj.isEmpty else { return nil }
        return obj.keys.sorted().compactMap { key -> String? in
            let val = obj[key]
            if let s = val?.text, !s.isEmpty { return "\(key): \(s)" }
            if let b = val?.bool { return "\(key): \(b ? "true" : "false")" }
            if let i = val?.int { return "\(key): \(i)" }
            if let arr = val?.array, !arr.isEmpty {
                let items = arr.compactMap { $0.text }.joined(separator: ", ")
                return items.isEmpty ? nil : "\(key): \(items)"
            }
            return nil
        }.joined(separator: " · ")
    }

    public init(
        id: String,
        kind: String = TodayKinds.playbookCandidates[0],
        version: Int = 1,
        title: String,
        enabled: Bool = true,
        autonomy: Autonomy = .prepare,
        instructions: String = "",
        triggerKind: TriggerKind = .calendar,
        matcher: JSONValue? = nil,
        tools: [String] = [],
        attachesTo: AttachesTo = .event,
        model: String? = nil,
        lastRunAt: Date? = nil,
        lastRunSummary: String? = nil,
        runCount: Int = 0
    ) {
        self.id = id
        self.kind = kind
        self.version = version
        self.title = title
        self.enabled = enabled
        self.autonomy = autonomy
        self.instructions = instructions
        self.triggerKind = triggerKind
        self.matcher = matcher
        self.tools = tools
        self.attachesTo = attachesTo
        self.model = model
        self.lastRunAt = lastRunAt
        self.lastRunSummary = lastRunSummary
        self.runCount = runCount
    }

    public init(from decoder: any Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        id = try values.decodeIfPresent(String.self, forKey: .id) ?? ""
        kind = try values.decodeIfPresent(String.self, forKey: .kind) ?? TodayKinds.playbookCandidates[0]
        version = try values.decodeIfPresent(Int.self, forKey: .version) ?? 1
        title = try values.decodeIfPresent(String.self, forKey: .title) ?? "Untitled playbook"
        enabled = try values.decodeIfPresent(Bool.self, forKey: .enabled) ?? true
        let rawAutonomy = try? values.decodeIfPresent(String.self, forKey: .autonomy)
        autonomy = Autonomy.parse(rawAutonomy)
        instructions = try values.decodeIfPresent(String.self, forKey: .instructions) ?? ""
        let rawTrigger = try? values.decodeIfPresent(String.self, forKey: .triggerKind)
        triggerKind = TriggerKind.parse(rawTrigger)
        matcher = try values.decodeIfPresent(JSONValue.self, forKey: .matcher)
        tools = try values.decodeIfPresent([String].self, forKey: .tools) ?? []
        let rawAttaches = try? values.decodeIfPresent(String.self, forKey: .attachesTo)
        attachesTo = AttachesTo.parse(rawAttaches)
        model = try values.decodeIfPresent(String.self, forKey: .model)
        lastRunAt = try values.decodeIfPresent(Date.self, forKey: .lastRunAt)
        lastRunSummary = try values.decodeIfPresent(String.self, forKey: .lastRunSummary)
        runCount = try values.decodeIfPresent(Int.self, forKey: .runCount) ?? 0
    }

    public init?(_ record: Record) {
        guard record.deletedAt == nil,
            TodayKinds.playbookCandidates.contains(record.kind) || record.kind.hasSuffix("/playbook"),
            !record.id.isEmpty
        else { return nil }
        id = record.id
        kind = record.kind
        version = record.version
        title = pickValue(record, "title", "name")?.text ?? record.title ?? "Untitled playbook"
        enabled = pickValue(record, "enabled")?.bool ?? true
        autonomy = Autonomy.parse(pickValue(record, "autonomy")?.text)
        instructions = pickValue(record, "instructions")?.text ?? ""
        triggerKind = TriggerKind.parse(pickValue(record, "triggerKind", "trigger_kind")?.text)
        matcher = pickValue(record, "matcher")
        tools = (pickValue(record, "tools")?.array ?? []).compactMap(\.text)
        attachesTo = AttachesTo.parse(pickValue(record, "attachesTo", "attaches_to")?.text)
        model = pickValue(record, "model")?.text
        lastRunAt = pickValue(record, "lastRunAt", "last_run_at")?.text.flatMap(Timestamp.parse)
        lastRunSummary = pickValue(record, "lastRunSummary", "last_run_summary")?.text
        runCount = pickValue(record, "runCount", "run_count")?.int ?? 0
    }
}
