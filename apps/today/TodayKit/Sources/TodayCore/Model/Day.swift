import Foundation
import SubstrateCore

/// What the owner has picked above a Save and not saved: nothing here has
/// taken effect.
public struct Drafts: Codable, Equatable, Sendable {
    /// The pick for each suggested task, by its id.
    public var suggested: [String: SuggestedAnswer] = [:]
    /// What each page's list is narrowed to (`Filters`). No draft of an
    /// answer: a choice that writes nothing, kept while the app is open.
    public var filters = Filters()
    /// The plan page's draft; nil while it shows what the assistant suggests.
    public var plan: PlanDraft?
    /// Where each unfinished thing goes, on the wrap.
    public var carry: [String: String] = [:]
    /// The flag each task is ordered by while its flag list is open: the
    /// one it had when the list was opened. Emptied when the list closes.
    public var held: [String: Flag] = [:]
    /// The tasks whose held flag was none.
    public var heldNone: Set<String> = []

    public init() {}

    /// What an earlier build kept decodes: a part it did not have is empty.
    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        suggested = try values.decodeIfPresent([String: SuggestedAnswer].self, forKey: .suggested) ?? [:]
        filters = try values.decodeIfPresent(Filters.self, forKey: .filters) ?? Filters()
        plan = try values.decodeIfPresent(PlanDraft.self, forKey: .plan)
        carry = try values.decodeIfPresent([String: String].self, forKey: .carry) ?? [:]
        held = try values.decodeIfPresent([String: Flag].self, forKey: .held) ?? [:]
        heldNone = try values.decodeIfPresent(Set<String>.self, forKey: .heldNone) ?? []
    }
}

public struct PlanDraft: Codable, Equatable, Sendable {
    public var picked: [String: Bool] = [:]
    public var flags: [String: Flag] = [:]
    public var overlaps: [String: String] = [:]
    public var sends: [String: Bool] = [:]
    /// Where each task yesterday left goes, by its id: `today`, `tomorrow`
    /// or `drop`. None is chosen for the owner.
    public var left: [String: String] = [:]

    public init() {}

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        picked = try values.decodeIfPresent([String: Bool].self, forKey: .picked) ?? [:]
        flags = try values.decodeIfPresent([String: Flag].self, forKey: .flags) ?? [:]
        overlaps = try values.decodeIfPresent([String: String].self, forKey: .overlaps) ?? [:]
        sends = try values.decodeIfPresent([String: Bool].self, forKey: .sends) ?? [:]
        left = try values.decodeIfPresent([String: String].self, forKey: .left) ?? [:]
    }
}

/// What the device keeps of the day that no record holds: when the owner
/// first looked, where the night started, when the suggested tasks were
/// saved, and what the owner chose on something urgent. Kept in the
/// repository's folder, so it is there after a relaunch, and started
/// afresh each day.
public struct DayNotes: Codable, Equatable, Sendable {
    public var day: CivilDay
    /// The owner's last look of the day before: where the night starts.
    public var nightFrom: Date?
    /// The first look of the day: where the night ends.
    public var wokeAt: Date?
    /// The latest look: what the next day's night starts from.
    public var lastLook: Date?
    public var suggestedSavedAt: Date?
    /// How the suggested tasks were saved: made tasks, already done, dismissed.
    public var suggestedSaved: [Int] = [0, 0, 0]
    /// The suggested tasks answered "Done" today: finished, but not
    /// something done today. Optional, so the notes an earlier build kept
    /// still read.
    public var suggestedDone: Set<String>?
    /// The suggested tasks ticked done from their row today, which answers
    /// them "Already done": each is a row of what is done, whose filled
    /// tick takes it back, and was never a task of the owner's, so a
    /// widget counts it neither as done nor as left. Opened again, it is a
    /// task. Optional, as above.
    public var suggestedTicked: Set<String>?
    /// When each task was marked done here today, by its id: the server
    /// stamps `completedAt` only once the write reaches it, and the task is
    /// a row of what is done from the moment it is marked. Optional, as above.
    public var doneAt: [String: Date]?
    /// Urgent things the owner took now, and the ones left where they are.
    public var urgentTaken: [String: Date] = [:]
    public var urgentLeft: [String: Date] = [:]
    /// The tasks typed into the field today.
    public var added: [String] = []
    /// Each thing yesterday left that was answered, and the option chosen.
    public var yesterday: [String: String] = [:]
    public var yesterdayAt: [String: Date] = [:]
    /// The night's decisions, by project.
    public var night: [String: String] = [:]
    /// Messages sent from the pane, by id, and when.
    public var sent: [String: Date] = [:]
    /// The answers saved on the wrap.
    public var carried: [String: String] = [:]

    public init(day: CivilDay) {
        self.day = day
    }
}

/// One exchange with the assistant, as the root keeps it.
public struct Exchange: Codable, Equatable, Sendable, Identifiable {
    /// Also the id its message is sent under, so a send is never run twice.
    public var id: String
    public var subject: MossSubject
    /// The conversation it belongs to (`MossSubject.scope(on:)`), fixed
    /// when it is asked: a question sent before midnight stays in that
    /// day's conversation.
    public var scope: String
    public var question: String
    public var text: String
    public var state: AnswerCard.State
    public var thread: String?
    public var at: Date
    /// Which Substrate agent is running this exchange (defaults to Moss).
    public var agent: String = TodayKinds.assistant
    /// Human-readable agent name ("Moss", "Architect", "Librarian", "Secretary").
    public var agentName: String = "Moss"
    public var origin: AgentRunOrigin?
    /// Target record title for a run in Updates.
    public var title: String = ""
    public var stoppedByOwner: Bool?
    /// Action label that started this run ("Prep 1:1", "Review PR", etc.).
    public var actionTitle: String = ""
    /// The tool calls the run made, as the stream reported them.
    public var steps: [AgentRunStep] = []

    public init(
        id: String, subject: MossSubject, scope: String = "", question: String, text: String = "", state: AnswerCard.State = .waiting,
        thread: String? = nil, at: Date, agent: String = TodayKinds.assistant, agentName: String = "Moss", title: String = "",
        actionTitle: String = ""
    ) {
        self.id = id
        self.subject = subject
        self.scope = scope
        self.question = question
        self.text = text
        self.state = state
        self.thread = thread
        self.at = at
        self.agent = agent
        self.agentName = agentName
        self.title = title
        self.actionTitle = actionTitle
    }

    public init(from decoder: any Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(String.self, forKey: .id)
        subject = try container.decode(MossSubject.self, forKey: .subject)
        scope = try container.decodeIfPresent(String.self, forKey: .scope) ?? ""
        question = try container.decode(String.self, forKey: .question)
        text = try container.decodeIfPresent(String.self, forKey: .text) ?? ""
        state = try container.decode(AnswerCard.State.self, forKey: .state)
        thread = try container.decodeIfPresent(String.self, forKey: .thread)
        at = try container.decode(Date.self, forKey: .at)
        agent = try container.decodeIfPresent(String.self, forKey: .agent) ?? TodayKinds.assistant
        agentName = try container.decodeIfPresent(String.self, forKey: .agentName) ?? "Moss"
        title = try container.decodeIfPresent(String.self, forKey: .title) ?? ""
        origin = try container.decodeIfPresent(AgentRunOrigin.self, forKey: .origin)
        stoppedByOwner = try container.decodeIfPresent(Bool.self, forKey: .stoppedByOwner)
        actionTitle = try container.decodeIfPresent(String.self, forKey: .actionTitle) ?? ""
        steps = try container.decodeIfPresent([AgentRunStep].self, forKey: .steps) ?? []
    }
}

/// The assistant's thread a conversation is kept in, and when it was last
/// asked in.
public struct MossThread: Codable, Equatable, Sendable {
    public var thread: String
    public var at: Date

    public init(thread: String, at: Date) {
        self.thread = thread
        self.at = at
    }
}

/// What the device keeps of the conversations with the assistant: each
/// conversation's thread, by its scope, and the exchanges a box shows.
public struct MossKept: Codable, Equatable, Sendable {
    public var threads: [String: MossThread]
    public var exchanges: [Exchange]

    public init(threads: [String: MossThread] = [:], exchanges: [Exchange] = []) {
        self.threads = threads
        self.exchanges = exchanges
    }

    /// The most exchanges kept, and how long one about a thing is kept.
    static let limit = 60
    static let age: TimeInterval = 30 * 86400
    /// How long a thing's thread is kept after it was last asked in.
    static let threadAge: TimeInterval = 120 * 86400

    /// What is still worth keeping at `now`: today's conversation about
    /// the day and no earlier day's, the recent exchanges about things,
    /// and a thing's thread for as long as it is likely to be asked in.
    /// An exchange that was being answered when it was kept is closed
    /// where it stood.
    func recent(at now: Date, today: CivilDay) -> MossKept {
        let day = MossSubject.day.scope(on: today)
        var out = MossKept()
        out.threads = threads.filter { scope, kept in
            scope.hasPrefix("day:") ? scope == day : now.timeIntervalSince(kept.at) < Self.threadAge
        }
        out.exchanges = exchanges.filter { $0.subject == .day ? $0.scope == day : now.timeIntervalSince($0.at) < Self.age }.suffix(Self.limit).map {
            var exchange = $0
            if exchange.state == .waiting || exchange.state == .writing {
                exchange.state = .done
                if exchange.text.isEmpty { exchange.text = Self.interrupted }
            }
            return exchange
        }
        return out
    }

    static let interrupted = "The app closed before this was answered. The answer may be in Chat, under Moss."
    /// Said on a question whose answer comes with the one asked after it.
    static let superseded = "You asked again before this was answered. Moss answers both below."
}

/// Everything the engine reads, as one value: the records, the instant, the
/// calendar in the owner's time zone, the drafts and the day's notes. The
/// engine is a pure function of it.
public struct Day: Sendable {
    public var now: Date { didSet { bounds = Bounds(now, calendar) } }
    public var calendar: Calendar { didSet { bounds = Bounds(now, calendar) } }
    /// Where yesterday, today and tomorrow start, worked out once for the
    /// instant: the engine asks for them hundreds of times a pane, and the
    /// calendar is slow to answer.
    private var bounds: Bounds
    public var lists: [ListItem] = []
    public var tasks: [TaskItem] = []
    public var advice: [String: Advice] = [:]
    /// The owner's latest words about each record, by the record's path.
    public var corrections: [String: Correction] = [:]
    /// The links of each dossier the owner said are not related, by the
    /// dossier's path: the ids its corrections name.
    public var unrelated: [String: Set<String>] = [:]
    public var series: [String: SeriesItem] = [:]
    /// Each medication's strength in words ("200 mg"), by its path, where
    /// its record gives one.
    public var strengths: [String: String] = [:]
    /// The assistant's standing instructions, oldest first: the order it
    /// reads them in.
    public var instructions: [Instruction] = []
    /// The tool calls waiting for the owner, oldest first.
    public var approvals: [ApprovalItem] = []
    /// The attention rules, and what the assistant remembers, by their id.
    public var rules: [RuleItem] = []
    public var memories: [MemoryItem] = []
    /// Active knowledge-graph relations (`mneme.rxtx.dev/memory/relation`), confidence descending.
    public var relations: [MemoryRelation] = []
    /// Chief of Staff preparation briefs (`mneme.rxtx.dev/assistant/prep`), keyed by task path.
    public var preps: [String: PrepBrief] = [:]
    /// Chief of Staff living project briefs (`mneme.rxtx.dev/assistant/projectbrief`), keyed by brief id (`listID` or `"emergent"`).
    public var projectBriefs: [String: ProjectBrief] = [:]
    /// Chief of Staff contextual attachments (`mneme.rxtx.dev/assistant/attachment`).
    public var attachments: [ContextAttachment] = []
    /// Chief of Staff automation playbooks (`mneme.rxtx.dev/assistant/playbook`).
    public var playbooks: [Playbook] = []
    /// Active UI execution/countdown state for prep actions, keyed by task id.
    public var prepRuns: [String: PrepRunDraft] = [:]
    /// Scheduled patch / follow-up actions (`substrate.reamde.dev/core/scheduledaction`).
    public var scheduledActions: [ScheduledActionItem] = []
    /// What the connected sources delivered in the last three days, newest first.
    public var recentSources: [Record] = []
    public var occurrences: [Occurrence] = []
    public var logs: [String: LogItem] = [:]
    public var meetings: [Meeting] = []
    public var digests: [Digest] = []
    /// Each project's review mark, by the list's id or `unfiled`.
    public var marks: [String: Date] = [:]
    public var plan: PlanRecord?
    public var preference = Preference()
    public var suggestions: [Suggestion] = []
    public var dossiers: [String: Dossier] = [:]
    public var returns: [String: ReturnPoint] = [:]
    public var people: [String: Person] = [:]
    public var stale: [StaleSource] = []
    public var drafts = Drafts()
    public var notes: DayNotes
    public var exchanges: [Exchange] = []
    /// The thread each conversation with the assistant is in, by its scope.
    public var threads: [String: MossThread] = [:]
    /// Persisted chat thread metadata (`llm/thread`), keyed by thread id.
    public var chatThreads: [String: ChatThreadSummary] = [:]
    public var sandboxResults: [String: SandboxResult] = [:]
    /// False once the assistant could not be reached and until it answers.
    public var reachable = true
    /// Whether the records the day is drawn from were read: false while
    /// the device has not handed over what it kept, and through a first
    /// read of the repository, when what it kept may be nothing. Until
    /// then a thing with no log is not known to be open, and is not drawn
    /// as if it were.
    public var read = true
    /// Whether the day's meetings were read: false where the repository
    /// holds a calendar and no read of it that covers today has answered,
    /// from the server or from what the device kept. Until then the clock
    /// is not known to be empty, and says it is being read.
    public var meetingsRead = true
    /// The records' versions, for the writes: by `kind/id`.
    public var versions: [String: Int] = [:]
    /// Whether the repository holds each part: a part it lacks stays empty.
    public var discovery = Discovery()
    var evidenceRepository: String?
    var evidenceFiles: [String: [EvidenceFile]] = [:]
    /// The server the records are on: a record's own page is in its console.
    public var server: URL?
    /// The page at its source of each record read for one, by its path.
    public var sources: [String: SourcePage] = [:]
    /// Where each thing starts and who has it (proposal 111): sessions,
    /// receipts, replies and what the owner opened (Model/Starts.swift).
    public var starts = Starts()

    public init(now: Date, calendar: Calendar) {
        self.now = now
        self.calendar = calendar
        bounds = Bounds(now, calendar)
        notes = DayNotes(day: CivilDay(now, in: calendar))
    }

    private struct Bounds: Sendable {
        var yesterday: Date
        var today: Date
        var tomorrow: Date

        init(_ now: Date, _ calendar: Calendar) {
            today = calendar.startOfDay(for: now)
            tomorrow = calendar.date(byAdding: .day, value: 1, to: today) ?? today.addingTimeInterval(86400)
            yesterday = calendar.date(byAdding: .day, value: -1, to: today) ?? today.addingTimeInterval(-86400)
        }
    }

    public var today: CivilDay { CivilDay(now, in: calendar) }
    public var startOfToday: Date { bounds.today }
    public var startOfTomorrow: Date { bounds.tomorrow }
    public var startOfYesterday: Date { bounds.yesterday }

    public func list(_ id: String?) -> ListItem? { id.flatMap { id in lists.first { $0.id == id } } }
    public func task(_ id: String) -> TaskItem? { tasks.first { $0.id == id } }
    public func person(_ path: String) -> Person? { people[path] }

    /// The buttons that open what something was made from: its page at the
    /// source, once that is read, and the record itself.
    public func links(for path: String?) -> [SourceLink] {
        SourcePages.links(for: path, page: path.flatMap { sources[$0] }, server: server)
    }

    /// Where something written from a record came from, as a line says it
    /// (`SourcePages.label`): the place at once, and what it is inside the
    /// place once the record's page is read.
    public func source(of path: String?) -> String? {
        SourcePages.label(for: path, page: path.flatMap { sources[$0] })
    }

    /// A meeting by its id or record path, or by the id/path another calendar gave it.
    public func meeting(_ id: String) -> Meeting? {
        let targetID = RecordReference(path: id)?.recordID ?? id
        if let direct = meetings.first(where: { $0.id == targetID || $0.path == id }) {
            return direct
        }
        return meetings.first { meeting in
            meeting.also.contains { alt in
                alt == id || alt == targetID || RecordReference(path: alt)?.recordID == targetID
            }
        }
    }

    /// What belongs on a meeting, kept under any of its ids: a dossier
    /// that was checked against its sources (today 5) for a meeting that
    /// has not ended. One written before that, or one whose meeting is
    /// over, is no dossier: the meeting is its time, people and link.
    public func dossier(_ meeting: Meeting) -> Dossier? {
        let held = dossiers[meeting.id] ?? meeting.also.lazy.compactMap { dossiers[$0] }.first
        return held.flatMap { $0.stands(at: now) ? $0 : nil }
    }

    /// The records of a linked read, decoded into the day.
    public mutating func take(_ records: some Sequence<Record>) {
        for record in records {
            versions["\(record.kind)/\(record.id)"] = record.version
            starts.take(record)
            switch record.kind {
            case TodayKinds.list: if let item = ListItem(record) { lists.append(item) }
            case TodayKinds.evidenceFile:
                if let file = EvidenceFile(record) { evidenceFiles[file.task, default: []].append(file) }
            case TodayKinds.task: if let item = TaskItem(record) { tasks.append(item) }
            case TodayKinds.advice:
                guard let item = Advice(record) else { break }
                advice[item.task] = item
            case TodayKinds.correction:
                guard let item = Correction(record) else { break }
                if item.reason == Correction.notRelated, let link = item.link {
                    unrelated[item.subject, default: []].insert(link)
                } else if item.isWords, corrections[item.subject].map({ item.isAfter($0.createdAt) }) ?? true {
                    // The latest stands: one still on its way is the newest there is.
                    corrections[item.subject] = item
                }
            case TodayKinds.log: if let item = LogItem(record) { logs[item.id] = item }
            case TodayKinds.medication:
                if let amount = record["strengthAmount"]?.decimal {
                    strengths["\(record.kind)/\(record.id)"] = Words.amount(amount, record["strengthUnit"]?.text)
                }
            case TodayKinds.instruction: if let item = Instruction(record) { instructions.append(item) }
            case TodayKinds.approval: if let item = ApprovalItem(record) { approvals.append(item) }
            case TodayKinds.rule: if let item = RuleItem(record) { rules.append(item) }
            case TodayKinds.memory: if let item = MemoryItem(record) { memories.append(item) }
            case TodayKinds.memoryRelation: if let item = MemoryRelation(record), item.isActive { relations.append(item) }
            case let kind where TodayKinds.prepBriefCandidates.contains(kind):
                if let item = PrepBrief(record) {
                    if let existing = preps[item.task] {
                        let existingDate = existing.decidedAt ?? existing.preparedAt ?? .distantPast
                        let nextDate = item.decidedAt ?? item.preparedAt ?? .distantPast
                        if nextDate >= existingDate && item.version >= existing.version {
                            preps[item.task] = item
                        }
                    } else {
                        preps[item.task] = item
                    }
                }
            case let kind where TodayKinds.projectBriefCandidates.contains(kind) || kind == discovery.projectBriefKind:
                if let item = ProjectBrief(record) {
                    if let existing = projectBriefs[item.id] {
                        let existingDate = existing.updatedAt ?? .distantPast
                        let nextDate = item.updatedAt ?? .distantPast
                        if nextDate >= existingDate && item.version >= existing.version {
                            projectBriefs[item.id] = item
                        }
                    } else {
                        projectBriefs[item.id] = item
                    }
                }
            case let kind where TodayKinds.attachmentCandidates.contains(kind) || kind == discovery.attachmentKind:
                if let item = ContextAttachment(record) {
                    if let idx = attachments.firstIndex(where: { $0.id == item.id }) {
                        let existingDate = attachments[idx].updatedAt ?? .distantPast
                        let nextDate = item.updatedAt ?? .distantPast
                        if item.version >= attachments[idx].version && nextDate >= existingDate {
                            attachments[idx] = item
                        }
                    } else {
                        attachments.append(item)
                    }
                }
            case let kind where TodayKinds.playbookCandidates.contains(kind) || kind == discovery.playbookKind:
                if let item = Playbook(record) {
                    if let idx = playbooks.firstIndex(where: { $0.id == item.id }) {
                        if item.version >= playbooks[idx].version {
                            playbooks[idx] = item
                        }
                    } else {
                        playbooks.append(item)
                    }
                }
            case TodayKinds.scheduledAction:
                if let item = ScheduledActionItem(record) {
                    if let idx = scheduledActions.firstIndex(where: { $0.id == item.id }) {
                        if item.version >= scheduledActions[idx].version {
                            scheduledActions[idx] = item
                        }
                    } else {
                        scheduledActions.append(item)
                    }
                }
            case TodayKinds.digest: if let item = Digest(record) { digests.append(item) }
            case TodayKinds.reviewmark:
                if let through = record["through"]?.text.flatMap(Timestamp.parse) { marks[record["project"]?.referenceID ?? record.id] = through }
            case TodayKinds.plan:
                if let item = PlanRecord(record), item.id == PlanRecord.id(today) { plan = item }
            case TodayKinds.preference: if record.id == TodayKinds.preferenceID, let item = Preference(record) { preference = item }
            case TodayKinds.dossier: if let item = Dossier(record) { dossiers[item.id] = item }
            case TodayKinds.returnpoint: if let item = ReturnPoint(record) { returns[item.record] = item }
            case TodayKinds.patchRequest: if let item = Suggestion(record) { suggestions.append(item) }
            case TodayKinds.contact:
                let person = Person(record)
                people[person.path] = person
            default:
                if discovery.series.contains(record.kind) {
                    let item = SeriesItem(record)
                    series[item.path] = item
                }
            }
        }
        lists.sort { ($0.name.lowercased(), $0.id) < ($1.name.lowercased(), $1.id) }
        tasks.sort { ($0.createdAt, $0.id) < ($1.createdAt, $1.id) }
        digests.sort { $0.key < $1.key }
        suggestions.sort { $0.id < $1.id }
        instructions.sort { ($0.createdAt, $0.id) < ($1.createdAt, $1.id) }
        approvals.sort { ($0.createdAt, $0.id) < ($1.createdAt, $1.id) }
        rules.sort { ($0.text.lowercased(), $0.id) < ($1.text.lowercased(), $1.id) }
        memories.sort { ($0.text.lowercased(), $0.id) < ($1.text.lowercased(), $1.id) }
        relations.sort {
            if $0.confidence != $1.confidence { return $0.confidence > $1.confidence }
            return $0.id < $1.id
        }
        scheduledActions.sort { ($0.runAt, $0.id) < ($1.runAt, $1.id) }
        attachments.sort {
            let lhsDate = $0.scheduledFor ?? $0.updatedAt ?? .distantPast
            let rhsDate = $1.scheduledFor ?? $1.updatedAt ?? .distantPast
            return (lhsDate, $0.id) < (rhsDate, $1.id)
        }
        playbooks.sort { ($0.title.lowercased(), $0.id) < ($1.title.lowercased(), $1.id) }
    }

    /// Active knowledge-graph relations touching `path` as subject or object.
    public func activeRelations(for path: String) -> [MemoryRelation] {
        relations.filter { $0.subject == path || $0.object == path }
    }

    /// Chief of Staff living project brief for a list ID.
    public func projectBrief(for listID: String) -> ProjectBrief? {
        if let direct = projectBriefs[listID] { return direct }
        return projectBriefs.values.first { brief in
            guard let project = brief.project else { return false }
            return project == listID || RecordReference(path: project)?.recordID == listID
        }
    }

    /// Chief of Staff emergent brief (`id == "emergent"`) for unfiled fires.
    public var emergentProjectBrief: ProjectBrief? {
        projectBriefs["emergent"] ?? projectBriefs.values.first(where: \.isEmergent)
    }

    /// Scheduled actions targeting a subject path (e.g. `substrate.reamde.dev/tasks/task/<id>`).
    public func scheduledActions(for subjectPath: String) -> [ScheduledActionItem] {
        let subjectID = RecordReference(path: subjectPath)?.recordID ?? subjectPath
        return scheduledActions.filter { action in
            guard let subject = action.subject, !subject.isEmpty else { return false }
            if subject == subjectPath { return true }
            if let refID = RecordReference(path: subject)?.recordID, refID == subjectID, subjectPath.hasSuffix("/\(subjectID)") { return true }
            return subject == subjectID
        }
    }

    /// Contextual attachments targeting a record path (`~/tasks/task/<id>`, `~/tasks/list/<id>`, etc.).
    public func attachments(forTarget path: String) -> [ContextAttachment] {
        let targetID = RecordReference(path: path)?.recordID ?? path
        return attachments.filter { attachment in
            guard let target = attachment.target, !target.isEmpty else { return false }
            if target == path { return true }
            if let refID = RecordReference(path: target)?.recordID, refID == targetID, path.hasSuffix("/\(targetID)") { return true }
            return target == targetID
        }
    }

    /// Contextual attachments targeting a calendar meeting, matching exact path, `also` alternates,
    /// recurring series root IDs, and optional `targetSlot` occurrence start time.
    public func attachments(for meeting: Meeting) -> [ContextAttachment] {
        var exactPaths: Set<String> = [meeting.path]
        var candidateIDs: Set<String> = [meeting.id]
        for alt in meeting.also {
            if alt.contains("/") {
                exactPaths.insert(alt)
                if let refID = RecordReference(path: alt)?.recordID { candidateIDs.insert(refID) }
            } else {
                exactPaths.insert("\(meeting.kind)/\(alt)")
                candidateIDs.insert(alt)
            }
        }
        return attachments.filter { attachment in
            guard let target = attachment.target, !target.isEmpty else { return false }
            if let slot = attachment.targetSlot, abs(slot.timeIntervalSince(meeting.start)) >= 60 {
                return false
            }
            if exactPaths.contains(target) || candidateIDs.contains(target) {
                return true
            }
            guard let refID = RecordReference(path: target)?.recordID, !refID.isEmpty else { return false }
            if candidateIDs.contains(refID) { return true }
            // Google/Apple recurring occurrence IDs frequently take `<seriesID>_<timestamp>`.
            return candidateIDs.contains { id in
                id.hasPrefix(refID + "_") || refID.hasPrefix(id + "_")
            }
        }
    }

    /// Contextual attachments that are queued/requested/running/waiting in the automation queue.
    public var queuedAttachments: [ContextAttachment] {
        attachments.filter(\.isActionableQueue)
    }

    /// Day-level digest attachments (`phase == .digest` or `att-day-*` with no `target`) for `date`,
    /// excluding skipped and still-queued items (queued briefs remain in `queuedAttachments`).
    public func dayBriefAttachments(on date: Date, calendar: Calendar) -> [ContextAttachment] {
        var utcCalendar = Calendar(identifier: .gregorian)
        if let utc = TimeZone(secondsFromGMT: 0) {
            utcCalendar.timeZone = utc
        }
        func dayAttachmentID(in cal: Calendar) -> String {
            let parts = cal.dateComponents([.year, .month, .day], from: date)
            return String(format: "att-day-%04d%02d%02d", parts.year ?? 0, parts.month ?? 0, parts.day ?? 0)
        }
        let expectedLocalID = dayAttachmentID(in: calendar)
        let expectedUTCID = dayAttachmentID(in: utcCalendar)
        let statusRank: [ContextAttachment.Status: Int] = [
            .ready: 0, .running: 1, .requested: 2, .waiting: 3, .error: 4,
        ]
        return attachments.filter { attachment in
            guard attachment.target == nil || attachment.target?.isEmpty == true else { return false }
            guard attachment.phase == .digest || attachment.id.hasPrefix("att-day-") else { return false }
            guard attachment.status != .skipped && attachment.status != .queued else { return false }
            if let slot = attachment.targetSlot {
                return calendar.isDate(slot, inSameDayAs: date) || utcCalendar.isDate(slot, inSameDayAs: date)
            }
            if attachment.id.hasPrefix("att-day-") {
                return attachment.id == expectedLocalID || attachment.id == expectedUTCID
            }
            if let updated = attachment.updatedAt {
                return calendar.isDate(updated, inSameDayAs: date)
            }
            return false
        }.sorted { lhs, rhs in
            let lRank = (statusRank[lhs.status] ?? 9, -(lhs.updatedAt?.timeIntervalSince1970 ?? 0), lhs.id)
            let rRank = (statusRank[rhs.status] ?? 9, -(rhs.updatedAt?.timeIntervalSince1970 ?? 0), rhs.id)
            return lRank < rRank
        }
    }
}
