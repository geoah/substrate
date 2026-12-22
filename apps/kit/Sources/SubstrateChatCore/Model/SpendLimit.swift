import Foundation
import SubstrateCore
import SubstrateScreens

/// The daily spend limit a run met, as the server names it on a refusal and
/// on the thread whose next run it holds: which limit it is, and when it
/// lets a run start.
struct SpendLimit: Codable, Hashable, Sendable {
    /// The limits a person sets, and ends by changing them.
    enum Cap: String, CaseIterable, Sendable {
        /// Over the runs one agent starts.
        case agent = "agent_cap"
        /// Over every agent's runs.
        case repository = "repository_cap"
        /// The one over every agent's runs, where the setting holds no
        /// amount: it holds them all until somebody corrects it.
        case unreadable = "cap_unreadable"
    }

    /// The limits of what the operator pays for, each for a UTC day.
    private static let allowances: Set<String> = ["repository_spend", "shared_spend", "shared_requests", "shared_tokens"]

    /// The server's `limitKind`, as it spelled it.
    var kind: String
    /// Nil where waiting ends nothing: a cap of 0, or a limit with no reset.
    var retryAt: Date?

    init(kind: String, retryAt: Date? = nil) {
        self.kind = kind
        self.retryAt = retryAt
    }

    /// Nil where the server named no limit: an older one, or a refusal for
    /// another reason.
    init?(_ kind: String?, retryAt: String?) {
        guard let kind, !kind.isEmpty else { return nil }
        self.init(kind: kind, retryAt: retryAt.flatMap(Timestamp.parse))
    }

    var cap: Cap? { Cap(rawValue: kind) }

    /// What a refused request says of the cap, and when it can go; nil for a
    /// limit that is no cap.
    func refused(_ agent: String, clock: Clock?) -> (sentence: String, note: String)? {
        guard let cap else { return nil }
        guard cap != .unreadable else { return (Self.holds(cap, agent), "Your agents can run again once you correct it.") }
        let they = cap == .agent ? "It" : "They"
        let note =
            if let retryAt, let clock, retryAt <= clock.now {
                "\(they) can run again now."
            } else if let retryAt, let clock {
                "\(they) can run again from \(clock.words(retryAt)), or as soon as you raise the cap."
            } else {
                "\(they) can run again once you raise the cap."
            }
        return (Self.holds(cap, agent), note)
    }

    /// Why a chat waits at the limit, and when it goes on by itself. The
    /// server looks for what it may start every two minutes.
    func paused(_ agent: String, clock: Clock) -> String {
        let soon = "\(agent) goes on by itself within a few minutes."
        if let retryAt, retryAt <= clock.now { return soon }
        let at = retryAt.map { "around \(clock.words($0))" }
        if let cap {
            let changed = "a few minutes after you \(cap == .unreadable ? "correct it" : "raise the cap")"
            return "\(Self.holds(cap, agent)) \(agent) goes on by itself \(at.map { "\($0), or \(changed)" } ?? changed)."
        }
        switch kind {
        case "concurrent":
            return "Too many requests are using the shared keys at once. \(soon)"
        case "paused":
            return "The operator has paused use of the shared keys. \(agent) goes on by itself once the operator resumes access."
        case _ where Self.allowances.contains(kind):
            return "Today's allowance is used up. \(agent) goes on by itself \(at ?? "once it resets")."
        default:
            return "The server's allowance couldn't cover the next run. \(agent) goes on by itself once it can."
        }
    }

    private static func holds(_ cap: Cap, _ agent: String) -> String {
        switch cap {
        case .agent: "\(agent) has reached its daily spend cap."
        case .repository: "Your agents have reached the daily spend cap."
        case .unreadable: "The daily spend cap can't be read."
        }
    }

    /// What the words of a moment ahead are said by.
    struct Clock: Sendable {
        var now: Date
        var calendar: Calendar
        var locale: Locale

        /// The moment, while it is to come: what it is said in changes then.
        func ahead(_ instant: Date?) -> Date? { instant.flatMap { $0 > now ? $0 : nil } }

        /// "5:00 PM", "8:00 AM tomorrow", "8:00 AM on Thu, Dec 24".
        func words(_ instant: Date) -> String {
            let time = DueWords.time(instant, calendar: calendar, locale: locale)
            let today = CivilDay(now, in: calendar)
            let day = CivilDay(instant, in: calendar)
            if day == today { return time }
            if day == today.adding(days: 1, in: calendar) { return "\(time) tomorrow" }
            return "\(time) on \(DueWords.dayWords(day, today: today, calendar: calendar, locale: locale))"
        }
    }
}
