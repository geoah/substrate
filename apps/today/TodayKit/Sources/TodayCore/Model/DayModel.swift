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
    /// (today 7). A suggestion nobody answers is gone seven days after.
    public var quietSince: Date?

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

    /// Whether the assistant's answer starts selected above a Save: only
    /// where it would keep the suggestion as a task. What it would drop is
    /// marked and never selected, so a wrong verdict closes nothing the
    /// owner did not choose to close; and where it is not sure it has no
    /// answer to select.
    public var preselects: Bool { !drops && !unsure }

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

    public var path: String { "\(TodayKinds.approval)/\(id)" }
    public var isPending: Bool { state == "pending" }

    init?(_ record: Record) {
        guard record.kind == TodayKinds.approval, let tool = record["tool"]?.text, !tool.isEmpty else { return nil }
        id = record.id
        self.tool = tool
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

/// Chief of Staff preparation brief and draft actions for a task (`~/prep/prep`).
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
    public var edits: [String: String]
    public var reviewEvent: String?

    public init(
        runID: String, prepID: String, prepKind: String, prepVersion: Int, taskID: String, actionID: String? = nil,
        phase: Phase, steps: [PrepExecutionStep], edits: [String: String] = [:], reviewEvent: String? = nil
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
        self.reviewEvent = reviewEvent
    }
}
