import Foundation
import SubstrateCore

// Who has a task (proposal 111), as pure functions of the day: the owner, a
// person the owner asked, or an agent session; the two ways a thing comes
// back to the owner; and the page of what is not with them now.

/// The person the owner is waiting on for a task.
public struct PersonHold: Equatable, Sendable {
    /// As the thread names them.
    public var name: String
    /// When the owner asked them.
    public var since: Date
    /// The owner's asking message, word for word, and its record's path.
    public var quote: String?
    public var from: String?

    public init(name: String, since: Date, quote: String? = nil, from: String? = nil) {
        self.name = name
        self.since = since
        self.quote = quote
        self.from = from
    }
}

/// Who has a task.
public enum TaskHolder: Equatable, Sendable {
    case owner
    /// The owner asked a named person for it, who has not answered.
    case person(PersonHold)
    /// An agent session works on its place, or waits on the owner about it.
    case session(AgentSession)

    public var isOwner: Bool { self == .owner }
}

public extension DayEngine {
    /// After this long with no answer, a task the owner is waiting on
    /// someone for is theirs to chase: it is back in Next (rule 8).
    static let quietAfter: TimeInterval = 3 * 86400

    /// What "Give it to me" writes as the correction's words.
    static let withMeWords = "Give it to me"

    /// Whether the repository can keep "Give it to me": its corrections
    /// take `withme` as a reason.
    var keepsWithMe: Bool { keepsCorrections && day.discovery.correctionWithMe == true }

    // MARK: Who has a task

    /// The person the owner is waiting on for a task: what the checked
    /// advice holds, unless the owner took the task back after they asked.
    /// An asking dated after now is no hold: it would never be three days
    /// quiet, and no "Give it to me" would ever be later than it, so the
    /// task would be with someone else for good.
    func personHold(_ task: TaskItem) -> PersonHold? {
        guard let advice = day.advice[task.id], advice.holder == .person, let name = advice.holderName, let since = advice.holderSince else { return nil }
        guard since <= now else { return nil }
        if let took = day.starts.withMe[task.path], took > min(since, now) { return nil }
        return PersonHold(name: name, since: since, quote: advice.holderQuote, from: advice.holderFrom)
    }

    /// The session that has a task: one that runs or waits on the owner
    /// and names the task's place among its links, the page of what the
    /// task was made from or a pull request its description names. The
    /// one that did something last, where several do.
    func session(holding task: TaskItem) -> AgentSession? {
        let keys = placeKeys(task)
        guard !keys.isEmpty else { return nil }
        return day.starts.sessions.filter { session in session.holds && session.links.contains { DayEngine.placeKey($0).map(keys.contains) ?? false } }
            .max { ($0.lastActive ?? .distantPast, $0.id) < ($1.lastActive ?? .distantPast, $1.id) }
    }

    /// Who has a task: a person the owner asked, else a session that works
    /// on it, else the owner.
    func holder(of task: TaskItem) -> TaskHolder {
        if let hold = personHold(task) { return .person(hold) }
        if let session = session(holding: task) { return .session(session) }
        return .owner
    }

    /// Who has a task, as its row says it where that is not the owner:
    /// "With Andrei since Mon 30 Nov", "In a session: Fix the flaky test".
    func holderLine(_ task: TaskItem) -> String? {
        switch holder(of: task) {
        case .owner: nil
        case let .person(hold): "With \(DayEngine.short(hold.name)) since \(Words.shortDate(hold.since, calendar))"
        case let .session(session): "In a session: \(session.name)"
        }
    }

    // MARK: The two ways back

    /// Rule 8: the person the owner is waiting on has been quiet for three
    /// days since they were asked. "No answer from Andrei since Mon 30 Nov".
    func quiet(_ task: TaskItem) -> String? {
        guard let hold = personHold(task), now.timeIntervalSince(hold.since) >= DayEngine.quietAfter else { return nil }
        return "No answer from \(DayEngine.short(hold.name)) since \(Words.shortDate(hold.since, calendar))"
    }

    /// Whether a task is not with the owner now: someone else has it, and
    /// nothing has brought it back. A task a quiet person holds is back by
    /// rule 8; one a session holds comes back as the session's own row
    /// (rule 4), so the task stays away while the session has it.
    func away(_ task: TaskItem) -> Bool {
        switch holder(of: task) {
        case .owner: false
        case .person: quiet(task) == nil
        case .session: true
        }
    }

    /// Rule 4: the sessions that asked the owner something, or ended with
    /// nobody looking since, the one that did something last first. Each
    /// says why it is back: "Asked you something Tue 12:29", "Finished Tue
    /// 23:08".
    var sessionsBack: [SessionRow] {
        day.starts.sessions.filter(\.needsOwner).sorted { ($0.lastActive ?? .distantPast, $0.id) > ($1.lastActive ?? .distantPast, $1.id) }.map(sessionRow)
    }

    /// What a session's row says first: why it is here.
    func sessionLine(_ session: AgentSession) -> String {
        func at(_ date: Date?) -> String { date.map { " " + dayTime($0) } ?? "" }
        return switch session.state {
        case .waiting: "Asked you something" + at(session.activeAt)
        case .finished: "Finished" + at(session.settledAt ?? session.activeAt)
        case .failed: "Failed" + at(session.settledAt ?? session.activeAt)
        case .running: session.startedAt.map { "Running since " + dayTime($0) } ?? "Running"
        }
    }

    /// The open tasks a session has, in the day's order of tasks.
    func tasks(of session: AgentSession) -> [TaskItem] {
        let keys = Set(session.links.compactMap(DayEngine.placeKey))
        guard !keys.isEmpty else { return [] }
        return day.tasks.filter { $0.isOpen && !placeKeys($0).isDisjoint(with: keys) }
    }

    func sessionRow(_ session: AgentSession) -> SessionRow {
        var place = [session.tool, session.host].compactMap { $0 }.joined(separator: " on ")
        if let project = session.project { place += place.isEmpty ? "In \(project)" : ", in \(project)" }
        return SessionRow(
            id: session.id, title: session.name, line: sessionLine(session), place: place.isEmpty ? nil : place,
            question: session.state == .waiting ? session.question : nil, last: session.lastLine, needsYou: session.needsOwner,
            tasks: tasks(of: session).map { SessionRow.Held(id: $0.id, title: $0.name) },
            open: session.url.map { ButtonPresentation("Open the session", role: session.needsOwner ? .primary : .secondary, url: $0) })
    }

    // MARK: Not with you now

    /// The open tasks the owner is waiting on someone for, and that have
    /// not come back: the longest wait first.
    internal var waitingOnSomeone: [(task: TaskItem, hold: PersonHold)] {
        day.tasks.compactMap { task -> (task: TaskItem, hold: PersonHold)? in
            guard task.isOpen, let hold = personHold(task), quiet(task) == nil else { return nil }
            return (task, hold)
        }.sorted { ($0.hold.since, $0.task.id) < ($1.hold.since, $1.task.id) }
    }

    func waitingRow(_ task: TaskItem, _ hold: PersonHold) -> WaitingRow {
        let advice = day.advice[task.id]
        // Who is waiting on the owner for it, where that is another person than the one asked.
        var waiting: String?
        if let asker = advice?.asker, asker.caseInsensitiveCompare(hold.name) != .orderedSame {
            waiting = "\(DayEngine.short(asker)) is waiting on you for it."
        } else if advice?.asker == nil, let said = advice?.waiting {
            waiting = "Waiting on you: \(Words.dot(said))"
        }
        return WaitingRow(
            id: task.id, title: task.name, stripe: stripe(task),
            line: "\(DayEngine.short(hold.name)), since \(Words.shortDate(hold.since, calendar))", quote: hold.quote,
            links: day.links(for: hold.from ?? task.origin, placeSaid: false), waiting: waiting,
            give: keepsWithMe ? ButtonPresentation("Give it to me", role: .quiet, command: .start(.giveToMe(task: task.id))) : nil)
    }

    /// The page behind "Not with you now": what the owner is waiting on
    /// someone for, and what a running session has. A session that asked
    /// something or ended is in Next, not here.
    var notWithYou: NotWithYouPage {
        let waiting = waitingOnSomeone.map { waitingRow($0.task, $0.hold) }
        let sessions = day.starts.sessions.filter { $0.state == .running }
            .sorted { ($0.lastActive ?? .distantPast, $0.id) > ($1.lastActive ?? .distantPast, $1.id) }.map(sessionRow)
        return NotWithYouPage(
            note: "Each comes back by itself: a session when it asks you something or finishes, a person after three quiet days.",
            waiting: waiting, sessions: sessions, empty: waiting.isEmpty && sessions.isEmpty ? "Nothing is with anyone else." : nil)
    }

    /// The one line under Next: "Not with you now, 6". Nil with nothing there.
    var notWithYouLine: String? {
        let count = notWithYou.count
        return count == 0 ? nil : "Not with you now, \(count)"
    }
}
