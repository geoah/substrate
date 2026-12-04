import Foundation
import SubstrateCore

// Who has a task (proposal 111), as pure functions of the day: the owner, a
// person the owner said they are waiting on, or an agent session; the ways
// a thing comes back to the owner; and the page of what is not with them
// now.
//
// A task is with a person by the owner's own word and never by a reading:
// the newest of the task's corrections that say "waiting on someone" or
// "give it to me" (`OwnWord`). What a check reads of the thread, that the
// owner asked someone or that someone took it, is a suggestion the owner
// may take, and moves nothing by itself: no check over free text is safe
// to take a task the owner owes off their list.

/// The person the owner is waiting on for a task, by the owner's own word.
public struct PersonHold: Equatable, Sendable {
    /// As the owner chose them: the name the word was written with.
    public var name: String
    /// Since when: when the owner said so.
    public var since: Date

    public init(name: String, since: Date) {
        self.name = name
        self.since = since
    }
}

/// Who a check reads the owner as waiting on for a task: a suggestion, and
/// never a state.
public struct HoldSuggestion: Equatable, Sendable {
    public var name: String
    /// The line the reading rests on, word for word, who wrote it (the
    /// owner, asking; or the person, taking it) and when.
    public var quote: String?
    public var why: Advice.HolderWhy?
    public var at: Date?
    /// The path of the record that line is from.
    public var from: String?

    public init(name: String, quote: String? = nil, why: Advice.HolderWhy? = nil, at: Date? = nil, from: String? = nil) {
        self.name = name
        self.quote = quote
        self.why = why
        self.at = at
        self.from = from
    }
}

/// Who has a task.
public enum TaskHolder: Equatable, Sendable {
    case owner
    /// The owner said they are waiting on this person for it.
    case person(PersonHold)
    /// An agent session works on its place, or waits on the owner about it.
    case session(AgentSession)

    public var isOwner: Bool { self == .owner }
}

public extension DayEngine {
    /// After this long with nothing said, a task the owner is waiting on
    /// someone for is theirs to chase: it is back in Next (rule 8).
    static let quietAfter: TimeInterval = 3 * 86400

    /// What "Give it to me" writes as the correction's words.
    static let withMeWords = "Give it to me"

    /// What "Waiting on…" says while the owner waits on nobody for a task
    /// and nobody is suggested: a line that opens a list of choices says
    /// what it stands at, also where that is nothing yet.
    static let waitingOnNobody = "Nobody"

    /// Whether the repository can keep "Give it to me": its corrections
    /// take `withme` as a reason.
    var keepsWithMe: Bool { keepsCorrections && day.discovery.correctionWithMe == true }

    /// Whether the repository can keep "Waiting on…": its corrections take
    /// `waiting` as a reason, and `withme`, so what is put with someone
    /// can always be taken back.
    var keepsWaiting: Bool { keepsWithMe && day.discovery.correctionWaiting == true }

    // MARK: What a check says of a task

    /// The advice that holds for a task as it stands. A suggestion's is
    /// its advice. An open task's is the advice of a check that read it as
    /// an open task (`Advice.checkedOpen`): what a check left while it was
    /// a suggestion rests on grounds an open task does not take, and is
    /// not read again, whatever it says.
    func advice(_ task: TaskItem) -> Advice? {
        guard let advice = day.advice[task.id] else { return nil }
        return task.isProposed || advice.checkedOpen ? advice : nil
    }

    // MARK: Who has a task

    /// The person the owner is waiting on for an open task: the newest of
    /// the owner's own words about it, where that says so. Since when is
    /// when the owner said it; one still on its way to the server was said
    /// now.
    func personHold(_ task: TaskItem) -> PersonHold? {
        guard task.isOpen, let word = day.starts.words[task.path], let name = word.waitingOn else { return nil }
        return PersonHold(name: name, since: min(word.at, now))
    }

    /// Who the check reads the owner as waiting on for an open task, where
    /// it reads anyone: offered first where the owner chooses, and nothing
    /// more.
    func holdSuggestion(_ task: TaskItem) -> HoldSuggestion? {
        guard task.isOpen, let advice = advice(task), advice.holder == .person, let name = advice.holderName else { return nil }
        return HoldSuggestion(name: name, quote: advice.holderQuote, why: advice.holderWhy, at: advice.holderSince, from: advice.holderFrom)
    }

    /// The session that has a task: one that runs or waits on the owner
    /// and names the task's place among its links, the page of what the
    /// task was made from or a pull request its description names. The
    /// one that did something last, where several do. Never one the owner
    /// put away.
    func session(holding task: TaskItem) -> AgentSession? {
        let keys = placeKeys(task)
        guard !keys.isEmpty else { return nil }
        return day.starts.sessions.filter { session in session.holds && session.links.contains { DayEngine.placeKey($0).map(keys.contains) ?? false } }
            .max { ($0.lastActive ?? .distantPast, $0.id) < ($1.lastActive ?? .distantPast, $1.id) }
    }

    /// Who has a task: a person the owner said they are waiting on, else a
    /// session that works on it, else the owner.
    func holder(of task: TaskItem) -> TaskHolder {
        if let hold = personHold(task) { return .person(hold) }
        if let session = session(holding: task) { return .session(session) }
        return .owner
    }

    /// Who has a task, as its row says it where that is not the owner:
    /// "Waiting on Dana since Thu 3 Dec", "In a session: Fix the flaky test".
    func holderLine(_ task: TaskItem) -> String? {
        switch holder(of: task) {
        case .owner: nil
        case let .person(hold): "Waiting on \(DayEngine.short(hold.name)) since \(dated(hold.since))"
        case let .session(session): "In a session: \(session.name)"
        }
    }

    // MARK: The ways back

    /// What was said where a task was made after the owner said they are
    /// waiting on someone for it, as its row says it: who wrote and when
    /// where a record says who ("Dana wrote Thu 3 Dec"), else that
    /// something was ("Something new was said Thu 3 Dec"). Nil while
    /// nothing was.
    ///
    /// Who wrote is said only where code read it off a message: the newest
    /// message of the thread as the row's own live read showed it, else
    /// the last message of the thread as the check found it (`holderName`
    /// with `holderSince`, which `advise` reads off that message, for one
    /// who wrote that they are on it; the owner's own, for one that asks).
    /// A check's sentence (`reason`) is a model's words and names nobody
    /// here.
    func news(_ task: TaskItem) -> String? {
        guard let hold = personHold(task) else { return nil }
        let advice = advice(task)
        // The thread as it was read live for this row, where it was: each message with who wrote it.
        if let last = day.starts.replies[task.id]?.shown.last(where: { $0.at > hold.since }) {
            return "\(last.mine ? "You" : DayEngine.short(last.name)) wrote \(dated(last.at))"
        }
        guard let said = advice?.quietSince, said > hold.since, said <= now else { return nil }
        if advice?.holder == .person, let at = advice?.holderSince, at > hold.since, at == said || advice?.quietSince == nil {
            if advice?.holderWhy == .taken, let name = advice?.holderName { return "\(DayEngine.short(name)) wrote \(dated(at))" }
            if advice?.holderWhy == .asked { return "You wrote \(dated(at))" }
        }
        return "Something new was said \(dated(said))"
    }

    /// When the news of such a task came: the moment its row names
    /// (`news`), which is since when its thread waits on the owner. Nil
    /// where nothing was said since the owner put it away.
    func newsAt(_ task: TaskItem) -> Date? {
        guard let hold = personHold(task) else { return nil }
        if let last = day.starts.replies[task.id]?.shown.last(where: { $0.at > hold.since }) { return last.at }
        guard let said = advice(task)?.quietSince, said > hold.since, said <= now else { return nil }
        return said
    }

    /// Rule 8: the person the owner is waiting on has said nothing for
    /// three days since the owner said so. "No answer from Dana since Mon
    /// 30 Nov".
    func quiet(_ task: TaskItem) -> String? {
        guard let hold = personHold(task), news(task) == nil, now.timeIntervalSince(hold.since) >= DayEngine.quietAfter else { return nil }
        return "No answer from \(DayEngine.short(hold.name)) since \(dated(hold.since))"
    }

    /// Why a task the owner is waiting on someone for is back with them,
    /// as its row of Next says it: something was said in its thread since,
    /// or three quiet days passed. Nil while it is away, and for a task
    /// the owner is waiting on nobody for.
    func back(_ task: TaskItem) -> String? { news(task) ?? quiet(task) }

    /// Whether a task is not with the owner now: someone else has it, and
    /// nothing has brought it back. A task the owner is waiting on someone
    /// for is back once anything was said in its thread or three quiet
    /// days passed; one a session holds comes back as the session's own
    /// row (rule 4), so the task stays away while the session has it.
    func away(_ task: TaskItem) -> Bool {
        switch holder(of: task) {
        case .owner: false
        case .person: back(task) == nil
        case .session: true
        }
    }

    // MARK: Sessions

    /// The sessions the app shows: every one the owner did not put away
    /// at its host.
    internal var sessions: [AgentSession] { day.starts.sessions.filter { !$0.putAway } }

    /// Rule 4: the sessions that asked the owner something, or ended with
    /// nobody looking since, the one that did something last first.
    internal var sessionsNeeding: [AgentSession] {
        sessions.filter(\.needsOwner).sorted { ($0.lastActive ?? .distantPast, $0.id) > ($1.lastActive ?? .distantPast, $1.id) }
    }

    /// Sessions that genuinely block on the owner (`waiting`, or unseen
    /// `failed`), newest activity first.
    internal var sessionsBlocking: [AgentSession] {
        sessions.filter(\.blocksOwner).sorted { ($0.lastActive ?? .distantPast, $0.id) > ($1.lastActive ?? .distantPast, $1.id) }
    }

    /// Running sessions (`state == .running`, not settled), newest activity first.
    internal var sessionsRunning: [AgentSession] {
        sessions.filter(\.isRunning).sorted { ($0.lastActive ?? .distantPast, $0.id) > ($1.lastActive ?? .distantPast, $1.id) }
    }

    /// Resolves the project chip for an agent session:
    /// 1. Explicit `list` reference (`suggested: false`)
    /// 2. Linked held task's project (`suggested: false`)
    /// 3. Deterministic match from `session.project` against active projects (`suggested: true`)
    internal func sessionProject(_ session: AgentSession) -> ProjectChip? {
        if let id = session.list, let explicit = chip(id, suggested: false) { return explicit }
        if let taskList = tasks(of: session).first(where: { $0.list != nil })?.list, let linked = chip(taskList, suggested: false) {
            return linked
        }
        guard let project = session.project?.trimmingCharacters(in: .whitespacesAndNewlines),
            !project.isEmpty
        else { return nil }
        let raw = project.lowercased()
        guard raw != "no project" else { return nil }
        let slug = raw.split(separator: "/").last.map(String.init) ?? raw
        let activeLists = day.lists.filter(\.active)

        if let exact = activeLists.first(where: { list in
            let name = list.name.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
            return name == raw || name == slug
        }) {
            return chip(exact.id, suggested: true)
        }

        if let mentioned = activeLists.first(where: { list in
            guard let summary = list.summary?.lowercased(), !summary.isEmpty else { return false }
            if summary.contains(raw) { return true }
            guard slug.count >= 4 else { return false }
            let pattern = "(?<![a-z0-9])" + NSRegularExpression.escapedPattern(for: slug) + "(?![a-z0-9])"
            return summary.range(of: pattern, options: .regularExpression) != nil
        }) {
            return chip(mentioned.id, suggested: true)
        }

        return nil
    }

    /// The same as rows, each saying why it is back: "Asked you something
    /// Tue 1 Dec 12:29", "Finished Tue 1 Dec 23:08".
    var sessionsBack: [SessionRow] { sessionsNeeding.map(sessionRow) }

    /// How long after a running session last did anything it is said to
    /// be quiet: its record still says it runs, and nothing shows it does.
    static let sessionQuietAfter: TimeInterval = 30 * 60

    /// What a session's row says first: why it is here, and only what its
    /// record holds. A session that ended says when it last did anything,
    /// which is when it ended. One that runs says when it was last active,
    /// "Running, last active Wed 2 Dec 22:01", never since when: its
    /// record holds when the session was made, which is not when the run
    /// in progress began. One whose last activity is more than thirty
    /// minutes old is not said to run: "Quiet since Wed 2 Dec 22:01".
    func sessionLine(_ session: AgentSession) -> String {
        func at(_ date: Date?) -> String { date.map { " " + dateTime($0) } ?? "" }
        switch session.state {
        case .waiting: return "Asked you something" + at(session.lastActive)
        case .finished: return "Finished" + at(session.lastActive)
        case .failed: return "Failed" + at(session.lastActive)
        case .running:
            guard let last = session.lastActive else { return "Running" }
            return now.timeIntervalSince(last) > DayEngine.sessionQuietAfter ? "Quiet since \(dateTime(last))" : "Running, last active \(dateTime(last))"
        }
    }

    /// The open tasks a session has, in the day's order of tasks.
    func tasks(of session: AgentSession) -> [TaskItem] {
        let keys = Set(session.links.compactMap(DayEngine.placeKey))
        guard !keys.isEmpty, session.holds else { return [] }
        return day.tasks.filter { $0.isOpen && !placeKeys($0).isDisjoint(with: keys) }
    }

    func sessionRow(_ session: AgentSession) -> SessionRow {
        // What runs it and where, once: "Claude Code on studio". The folder it works in is not said: its name
        // reads as a word of the sentence ("in app"), and a session named for its folder said it twice.
        let place = [session.tool, session.host].compactMap { $0 }.joined(separator: " on ")
        return SessionRow(
            id: session.id, title: session.name, line: sessionLine(session), place: place.isEmpty ? nil : place,
            question: session.state == .waiting ? session.question : nil, last: session.lastLine, needsYou: session.needsOwner,
            // A task named as the session is, is the session's own row: it is not said under it a second time.
            tasks: tasks(of: session).filter { $0.name != session.name }.map { SessionRow.Held(id: $0.id, title: $0.name) },
            open: session.url.map { ButtonPresentation("Open the session", glyph: .link, role: session.needsOwner ? .primary : .secondary, url: $0) },
            step: session.url.map(FirstStep.open(session:)))
    }

    // MARK: Waiting on…

    /// The people a task may be waiting on, each by name, never the owner:
    /// who the check suggests, first; who the owner is waiting on now; who
    /// asked; and everyone who wrote in the thread its reply shows. Each
    /// name is exactly as a record has it: the advice's, which the server
    /// wrote and will know again, before the live read's, and never one
    /// the owner typed. A person is named once, by the first of them.
    internal func waitingPeople(_ task: TaskItem) -> [String] {
        var names: [String] = []
        func add(_ name: String?) {
            guard let name, !name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
            if !names.contains(where: { DayEngine.sameName($0, name) }) { names.append(name) }
        }
        add(holdSuggestion(task)?.name)
        add(personHold(task)?.name)
        add(advice(task)?.asker)
        for message in day.starts.replies[task.id]?.shown ?? [] where !message.mine { add(message.name) }
        return names
    }

    /// Whether two written names are one person's: the same without case,
    /// or one the first word of the other.
    internal static func sameName(_ a: String, _ b: String) -> Bool {
        let (x, y) = (a.lowercased(), b.lowercased())
        return x == y || x == short(y).lowercased() || y == short(x).lowercased()
    }

    /// Who has an open task and the way to change it, as its opened row
    /// and its page draw it:
    /// - while the owner is waiting on someone, the line that says so
    ///   ("Waiting on Dana since Thu 3 Dec") and "Give it to me";
    /// - while a session has it, the line that says so;
    /// - "Waiting on…", one list of people, where there is anyone to
    ///   offer and the repository keeps the word. Who the check suggests
    ///   is first, with the Suggested pill and the line the reading rests
    ///   on. A tap takes effect at once, so nobody is chosen for the
    ///   owner: the one row drawn filled is who the owner chose.
    /// Nil where none of them is.
    func holding(_ task: TaskItem) -> Holding? {
        guard task.isOpen else { return nil }
        let hold = personHold(task)
        let line: String? = holderLine(task)
        let give =
            hold != nil && keepsWithMe ? ButtonPresentation(DayEngine.withMeWords, role: .quiet, command: .start(.giveToMe(task: task.id))) : nil
        var door: Door?
        let people = waitingPeople(task)
        if keepsWaiting, !people.isEmpty {
            let suggestion = holdSuggestion(task)
            let rows = people.map { name -> OptionRow in
                let chosen = hold.map { DayEngine.sameName($0.name, name) } ?? false
                let suggested = !chosen && (suggestion.map { DayEngine.sameName($0.name, name) } ?? false)
                var said: String?
                if suggested, let suggestion {
                    // Who wrote the line the suggestion rests on, and when.
                    let who: String? =
                        switch suggestion.why {
                        case .asked?: "You wrote"
                        case .taken?: "\(DayEngine.short(suggestion.name)) wrote"
                        case nil: suggestion.at == nil ? nil : "Said"
                        }
                    said = [who, suggestion.at.map(dateTime)].compactMap { $0 }.joined(separator: " ")
                    if said?.isEmpty == true { said = nil }
                    if said != nil, suggestion.quote != nil { said? += ":" }
                }
                return OptionRow(
                    id: name, name: name, line: said, selected: chosen, suggested: suggested,
                    quote: suggested ? suggestion?.quote.map { DayEngine.quoted(Words.unmarked($0)) } : nil,
                    command: .start(.waitOn(task: task.id, name: name)))
            }
            // The closed line says who: who the owner chose; else who is suggested, with the pill, as a project's
            // does, so nothing claims it is so; else that it is nobody, in the words a value is said in.
            let offered = hold == nil ? suggestion.flatMap { suggestion in people.first { DayEngine.sameName($0, suggestion.name) } } : nil
            door = Door(
                id: "waiting", label: "Waiting on\u{2026}", value: (hold?.name ?? offered).map(DayEngine.short) ?? DayEngine.waitingOnNobody,
                pills: offered == nil ? [] : [.suggested],
                options: OptionList(.round, rows),
                notes: ["It leaves Next, and comes back when anything is said in its thread or after three quiet days."])
        }
        guard line != nil || door != nil else { return nil }
        return Holding(line: line, give: give, door: door)
    }

    /// A passage in quotation marks of its own.
    internal static func quoted(_ text: String) -> String {
        "\u{201C}" + text.trimmingCharacters(in: CharacterSet(charactersIn: "\"\u{201C}\u{201D}").union(.whitespacesAndNewlines)) + "\u{201D}"
    }

    // MARK: Not with you now

    /// The open tasks the owner is waiting on someone for, and that have
    /// not come back: the longest wait first.
    internal var waitingOnSomeone: [(task: TaskItem, hold: PersonHold)] {
        day.tasks.compactMap { task -> (task: TaskItem, hold: PersonHold)? in
            guard task.isOpen, let hold = personHold(task), back(task) == nil else { return nil }
            return (task, hold)
        }.sorted { ($0.hold.since, $0.task.id) < ($1.hold.since, $1.task.id) }
    }

    func waitingRow(_ task: TaskItem, _ hold: PersonHold) -> WaitingRow {
        // Who waits on the owner for it, where that is another person than the one waited on: who asked, and
        // when where the advice says, else who the check says is waiting, each in the words a row of Next says.
        var waiting: String?
        let held = DayEngine.short(hold.name)
        if let asking = asking(task) {
            if !DayEngine.sameName(asking.who, held) { waiting = asking.at.map { "\(asking.who) asked \(dateTime($0))" } ?? "\(asking.who) is waiting" }
        } else if !waiters(task).contains(where: { DayEngine.sameName($0, held) }) {
            waiting = waitingWords(task)
        }
        // The owner waits on someone: "Waiting on Andrei since Wed 18 Nov", as the task's own row and card say it.
        // It is a task's row: its project, its tick and its menu, as on every list.
        return WaitingRow(
            id: task.id, title: task.name, stripe: stripe(task), project: rowProject(task),
            line: "Waiting on \(held) since \(dated(hold.since))", waiting: waiting,
            give: keepsWithMe
                ? ButtonPresentation(
                    DayEngine.withMeWords, role: .quiet, command: .start(.giveToMe(task: task.id)),
                    said: DayEngine.said(DayEngine.withMeWords, of: task.name)) : nil,
            tick: ButtonPresentation(DayEngine.doneWords, glyph: .done, iconOnly: true, role: .secondary, command: .done(task.id)),
            menu: rowMenu(task))
    }

    /// The page behind "Not with you now": what the owner is waiting on
    /// someone for, and what a running session has. A session that asked
    /// something or ended is in Next, not here, and one the owner put
    /// away is nowhere.
    var notWithYou: NotWithYouPage {
        let waiting = waitingOnSomeone.map { waitingRow($0.task, $0.hold) }
        let running = sessions.filter { $0.state == .running }
            .sorted { ($0.lastActive ?? .distantPast, $0.id) > ($1.lastActive ?? .distantPast, $1.id) }.map(sessionRow)
        return NotWithYouPage(waiting: waiting, sessions: running, empty: waiting.isEmpty && running.isEmpty ? "Nothing is with anyone else." : nil)
    }

    /// "Not with you now, 6": the line at the head of the page of every
    /// open task that opens that page. Nil with nothing there.
    var notWithYouLine: DayLine? {
        let count = notWithYou.count
        return count == 0 ? nil : DayLine(id: "notwithyou", glyph: .away, title: Words.counted("Not with you now", count), opens: .page(.notWithYou))
    }
}
