import Foundation
import SubstrateCore

/// How a chat turn that ended before it finished is marked in the list
/// (the console's `unfinishedTurn`, web/console/src/lib/agent-runs.ts). What
/// the chat itself says of it is its failure card (`FailurePresenter`).
public enum UnfinishedTurn {
    public enum Tone: String, Codable, Hashable, Sendable {
        /// A stop somebody asked for.
        case quiet
        /// A turn something else cut short: a restart, a limit.
        case warn
        /// A failure.
        case bad
    }
}

/// The reason the loop settles a turn the server's shutdown ended with
/// (`reasonShutdown` in internal/engine/agentloop.go).
let shutdownReason = "stopped: the server shut down during the turn"

/// A thread's `reason` as its first line: the loop's own words, before any
/// trace beneath them.
func reasonLine(_ reason: String?) -> String? {
    let line = reason?.split(separator: "\n", omittingEmptySubsequences: false).first?.trimmingCharacters(in: .whitespacesAndNewlines)
    return line?.isEmpty == false ? line : nil
}

/// How a thread's last turn ended when it didn't finish, as the tone its
/// notice and its mark take; nil for one still running or one that finished.
func unfinishedTone(status: String, reason: String?) -> UnfinishedTurn.Tone? {
    switch status {
    case "stopped": reasonLine(reason) == shutdownReason ? .warn : .quiet
    case "overbudget": .warn
    case "error": .bad
    default: nil
    }
}

/// An overbudget run's reason, in words (`deadlineReason` and the two budget
/// reasons in internal/engine/agentloop.go).
func limitWords(_ reason: String) -> String {
    if reason.hasPrefix("deadline exceeded") { return "It ran out of time." }
    if let turns = budget(reason, "max turns reached") { return "It used all \(turns) of its turns." }
    if let calls = budget(reason, "max tool calls reached") { return "It used all \(calls) of its tool calls." }
    return reason.isEmpty ? "It reached a limit." : "It reached a limit: \(reason)"
}

/// What ended a run whose work goes on by itself, and that it does: words
/// that hold while the next run is awaited and once it is history.
func nextRunWords(_ notice: NextRunNotice, name: String) -> String {
    let why =
        switch notice.reason {
        case "turn_limit", "tool_call_limit", "deadline": "This run reached its limit."
        case "shutdown", "interrupted": "The server restarted during this run."
        case "provider_rate_limited", "provider_overloaded", "provider_unavailable": "The provider had trouble during this run."
        default: "This run ended before the work did."
        }
    let left = notice.openSteps > 0 ? " with \(notice.openSteps) \(notice.openSteps == 1 ? "step" : "steps") left" : ""
    return "\(why) \(name) goes on by itself\(left)."
}

/// How long past the moment a next run is due a chat still counts on it. The
/// server looks for work to start every two minutes, and a restart takes a
/// few. A run that has not started by then may never (a spend cap refused
/// it), so the chat offers to continue, which the server takes either way.
let nextRunGrace: TimeInterval = 5 * 60

/// Until when a settled chat's next run is awaited: a row that run starts
/// from was written once the thread had settled, and the run is due when the
/// wait its provider asked for is over. Nil for a thread a person stopped, and
/// for one that settled again since. `turns` are the stored ones, in order.
func nextRunAwaited(_ thread: ChatThread?, turns: [Turn]) -> Date? {
    guard let thread, !thread.running, thread.status != "stopped" || thread.record["cause"]?.string == "shutdown",
        let settled = thread.record["finishedAt"]?.string.flatMap(Timestamp.parse)
    else { return nil }
    // Others may follow that row: a job's end, an approval's outcome.
    let told = turns.reversed().prefix { turn in
        turn.role == .system && turn.row != nil && turn.createdAt.map { $0 >= settled } == true
    }
    guard told.contains(where: { nextRunNotice($0) != nil }) else { return nil }
    return settled + TimeInterval(thread.record["retryAfter"]?.int ?? 0) + nextRunGrace
}

/// The number in a budget reason the loop words as `<words> (<n>)`.
private func budget(_ reason: String, _ words: String) -> String? {
    let head = "\(words) ("
    guard reason.hasPrefix(head), reason.hasSuffix(")") else { return nil }
    let n = reason.dropFirst(head.count).dropLast()
    return !n.isEmpty && n.allSatisfy({ $0.isASCII && $0.isNumber }) ? String(n) : nil
}
