import Foundation
import SubstrateCore

/// A system turn's proposal decision (internal/engine/agentdecision.go).
struct DecisionNotice: Hashable, Sendable {
    var requestID: String
    var accepted: Bool
    var op: String
    var target: String?
    /// The values the owner applied in place of the agent's, when they
    /// changed them.
    var adjustedValues: [String: JSONValue]?

    var adjusted: Bool { adjustedValues != nil }
}

/// A system turn's interaction resolution.
struct InteractionNotice: Hashable, Sendable {
    struct Answer: Hashable, Sendable {
        var question: String
        var selected: [String]
    }

    var interactionID: String
    var answered: Bool
    var answers: [Answer]
}

/// A system turn a background job's end wrote (internal/engine/agentjobs.go):
/// the call it ends, by id and by the name the model saw, and what it
/// answered.
struct JobNotice: Hashable, Sendable {
    var callID: String
    var name: String
    var callable: String?
    var ok: Bool
    var output: String?
}

/// A system turn an approval's end wrote (internal/engine/approvals.go):
/// the owner's decision, and for an approved call whether it worked.
struct ApprovalNotice: Hashable, Sendable {
    var approvalID: String
    var approved: Bool
    var tool: String
    var agent: String?
    /// Nil for a declined call, which never ran.
    var ok: Bool?
    var error: String?
    /// What the person who declined it says to the agent.
    var said: String?
}

/// The system turn a chat's work goes on from by itself, once its run ended
/// before the work did (internal/engine/agentnextrun.go). The turn's `next`
/// is the server's words to the model and is never drawn.
struct NextRunNotice: Hashable, Sendable {
    /// The cause the run before settled with.
    var reason: String
    /// The steps of the plan that were neither done nor skipped.
    var openSteps: Int
}

/// A triggered thread's opening message: the delivery envelope a trigger
/// wrote as its first user turn.
struct DeliveryNotice: Hashable, Sendable {
    var op: String
    var kind: String
    var id: String
    var title: String?
}

private func envelope(_ turn: Turn, role: Turn.Role) -> [String: JSONValue]? {
    guard turn.role == role, turn.content.trimmingCharacters(in: .whitespaces).hasPrefix("{") else { return nil }
    return JSONValue.parse(turn.content)?.object
}

func decisionNotice(_ turn: Turn) -> DecisionNotice? {
    guard let env = envelope(turn, role: .system), env["event"]?.string == "proposalDecision" else { return nil }
    let decision = env["decision"]?.string
    guard decision == "accepted" || decision == "rejected",
        let request = env["request"]?.string, let id = request.split(separator: "/").last.map(String.init)
    else { return nil }
    return DecisionNotice(
        requestID: id, accepted: decision == "accepted", op: env["op"]?.text ?? "patch",
        target: env["target"]?.text, adjustedValues: env["adjustedDiff"]?["properties"]?.object)
}

func interactionNotice(_ turn: Turn) -> InteractionNotice? {
    guard let env = envelope(turn, role: .system) else { return nil }
    let event = env["event"]?.string
    guard event == "interactionAnswered" || event == "interactionDismissed",
        let path = env["interaction"]?.string, let id = path.split(separator: "/").last.map(String.init)
    else { return nil }
    let answers = (env["answers"]?.array ?? []).compactMap { item -> InteractionNotice.Answer? in
        guard let q = item["question"]?.text else { return nil }
        return InteractionNotice.Answer(question: q, selected: item["selected"]?.array?.compactMap(\.string) ?? [])
    }
    return InteractionNotice(interactionID: id, answered: event == "interactionAnswered", answers: answers)
}

func jobNotice(_ turn: Turn) -> JobNotice? {
    guard let env = envelope(turn, role: .system), env["event"]?.string == "toolCompleted",
        let callID = env["toolCallId"]?.text, let ok = env["ok"]?.bool
    else { return nil }
    return JobNotice(callID: callID, name: env["name"]?.text ?? "", callable: env["callable"]?.text, ok: ok, output: env["output"]?.string)
}

func approvalNotice(_ turn: Turn) -> ApprovalNotice? {
    guard let env = envelope(turn, role: .system), env["event"]?.string == "approvalDecided" else { return nil }
    let decision = env["decision"]?.string
    guard decision == "approved" || decision == "denied",
        let path = env["approval"]?.string, let id = path.split(separator: "/").last.map(String.init), !id.isEmpty
    else { return nil }
    return ApprovalNotice(
        approvalID: id, approved: decision == "approved", tool: env["tool"]?.text ?? "", agent: env["agent"]?.text,
        ok: env["ok"]?.bool, error: env["error"]?.text, said: decision == "denied" ? env["ownerSaid"]?.text : nil)
}

/// A system turn a scheduled action wrote (internal/engine/scheduledactions.go):
/// a follow-up that went back to this chat, with what it asked for, or the end
/// of a scheduled run. The console draws the same line
/// (web/console/src/lib/api/transcript.ts).
struct ScheduleNotice: Hashable, Sendable {
    var followup: Bool
    var label: String
    var prompt: String?
    /// For a run's end: whether it worked.
    var ok: Bool?
    var error: String?
}

func scheduleNotice(_ turn: Turn) -> ScheduleNotice? {
    guard let env = envelope(turn, role: .system), let event = env["event"]?.string,
        event == "scheduledFollowup" || event == "scheduledActionCompleted"
    else { return nil }
    return ScheduleNotice(
        followup: event == "scheduledFollowup", label: env["label"]?.text ?? "", prompt: env["prompt"]?.text,
        ok: env["ok"]?.bool, error: env["error"]?.text)
}

/// The line for a schedule's turn: the schedule by its label, and for a
/// follow-up what it asked for.
func scheduleWords(_ notice: ScheduleNotice) -> String {
    let name = notice.label.isEmpty ? "A schedule" : "\u{201C}\(notice.label)\u{201D}"
    if notice.followup {
        return notice.prompt.map { "\(name) came back to this chat: \($0)" } ?? "\(name) came back to this chat"
    }
    if notice.ok == false { return "\(name) didn\u{2019}t finish" + (notice.error.map { ": \($0)" } ?? "") }
    return "\(name) finished"
}

func nextRunNotice(_ turn: Turn) -> NextRunNotice? {
    guard let env = envelope(turn, role: .system), env["event"]?.string == "workContinued" else { return nil }
    return NextRunNotice(reason: env["reason"]?.text ?? "", openSteps: env["openSteps"]?.int ?? 0)
}

/// The line for news of something the chat waits for: a pull request it
/// follows to its merge, or a check or command that ran in its sandbox's
/// background (internal/engine/agentpullwatch.go and agentwatches.go, the
/// console's web/console/src/lib/watch-notice.ts). The turn's `next` is the
/// server's words to the model and is never drawn.
func watchWords(_ turn: Turn) -> String? {
    guard let env = envelope(turn, role: .system), let event = env["event"]?.string else { return nil }
    switch event {
    case "workspaceWatchEvent", "workspaceWatchCompleted", "workspaceWatchCanceled", "workspaceWatchExpired":
        return env["kind"]?.string == "githubci" ? pullWords(env, expired: event == "workspaceWatchExpired") : sandboxWords(env, event: event)
    default: return nil
    }
}

private func pullWords(_ env: [String: JSONValue], expired: Bool) -> String {
    let number = env["prNumber"]?.int ?? 0
    let pull = number > 0 ? "PR #\(number)" : "the pull request"
    if expired { return "Stopped following \(pull)" }
    let total = env["total"]?.int ?? 0
    switch env["reason"]?.string {
    case "ci_passed": return total == 1 ? "The check passed on \(pull)" : "All \(total) checks passed on \(pull)"
    case "ci_failed":
        let running = (env["pending"]?.int ?? 0) > 0 ? " while others still run" : ""
        return "\(env["failing"]?.int ?? 0) of \(total) \(total == 1 ? "check" : "checks") failed on \(pull)\(running)"
    case "review_activity": return "New review activity on \(pull)"
    case "pr_conflict": return "\(pull.capitalizedFirst) conflicts with its base branch"
    case "pr_merged": return "\(pull.capitalizedFirst) was merged"
    case "pr_closed": return "\(pull.capitalizedFirst) was closed without being merged"
    case "poll_failed", "access_lost": return "Stopped following \(pull), which could not be read"
    // Written before a pull request was followed past a move of its base.
    case "base_changed": return "The base branch moved on under \(pull)"
    default: return "News on \(pull)"
    }
}

private func sandboxWords(_ env: [String: JSONValue], event: String) -> String {
    let command = env["kind"]?.string == "sandboxexec"
    let what = command ? "The background command" : "The background check"
    switch event {
    case "workspaceWatchCanceled": return "\(what) was canceled"
    case "workspaceWatchExpired": return "\(what) did not report back in time"
    default: break
    }
    if env["error"]?.text != nil { return "\(what) was lost: the sandbox did not answer" }
    guard let code = env["exitCode"]?.int else { return "\(what) was interrupted" }
    if code != 0 { return "\(what) failed with exit code \(code)" }
    return command ? "\(what) finished" : "\(what) passed"
}

func deliveryNotice(_ turn: Turn) -> DeliveryNotice? {
    guard let env = envelope(turn, role: .user), let change = env["change"]?.object,
        let record = env["record"]?.object,
        let op = change["op"]?.text, change["kind"]?.text != nil, change["id"]?.text != nil,
        let kind = record["kind"]?.text, let id = record["id"]?.text
    else { return nil }
    let props = record["properties"]?.object ?? [:]
    return DeliveryNotice(op: op, kind: kind, id: id, title: props["title"]?.text ?? props["name"]?.text)
}

// MARK: Cards a call landed

/// A minted record id: a UUIDv7 as 26 lowercase Crockford base32 characters
/// (decision 0228), or the twelve lowercase base32 characters ids were minted
/// as before it.
func isMintedID(_ s: String) -> Bool {
    if s.count == 26, let first = s.first, ("0" ... "7").contains(first) {
        let crockford = Set("0123456789abcdefghjkmnpqrstvwxyz")
        return s.allSatisfy { crockford.contains($0) }
    }
    return s.count == 12 && s.allSatisfy { ("a" ... "z").contains($0) || ("2" ... "7").contains($0) }
}

/// The change requests a settled call landed, in the order it named them:
/// from the engine's stamps where the row carries them, else (a live card, an
/// older row) from the payload, checked strictly, because the NAME is an
/// alias and not provenance. A failed call landed them when the owner's
/// policy held its writes for review, one for each write.
func requestIDs(of call: ToolCall) -> [String] {
    let stamped = (call.changes ?? []).filter { $0.kind == Kinds.request && $0.op == "put" }.map(\.id)
    if !stamped.isEmpty { return once(stamped) }
    if call.ok == false { return once(heldRequestIDs(toolFailure(call.output))) }
    guard call.ok == true else { return [] }
    if let callable = call.callable {
        guard callable == "\(Kinds.function)/\(HostFunction.propose)" else { return [] }
    } else if call.name != "propose" {
        return []
    }
    guard let object = JSONValue.parse(call.output)?.object, object.count == 1,
        let id = object["id"]?.string, isMintedID(id)
    else { return [] }
    return [id]
}

private func once(_ ids: [String]) -> [String] {
    var seen: Set<String> = []
    return ids.filter { seen.insert($0).inserted }
}

/// The requests a held write's refusal names (policy.go `heldForReview`): a
/// live card's only word of them, since the stream carries no stamps. Each
/// path is read as the engine reads it back, and its id must be one it minted.
private func heldRequestIDs(_ failure: String?) -> [String] {
    guard let failure else { return [] }
    let allowed = Set("._~:@/-")
    let prefix = "\(Kinds.request)/"
    return failure.components(separatedBy: "held for review as ").dropFirst().compactMap { said in
        let path = said.prefix { ($0.isASCII && ($0.isLetter || $0.isNumber)) || allowed.contains($0) }
        guard path.hasPrefix(prefix) else { return nil }
        let id = String(path.dropFirst(prefix.count))
        return isMintedID(id) ? id : nil
    }
}

/// The interaction a settled `ask` landed, from the engine's stamp.
func interactionID(of call: ToolCall) -> String? {
    call.changes?.first {
        ($0.kind == Kinds.interaction || $0.kind == Kinds.interactionBeforeMove) && $0.op == "put"
    }?.id
}

/// The approval a call landed in place of running, from the engine's stamp.
func approvalID(of call: ToolCall) -> String? {
    call.changes?.first { $0.kind == Kinds.approval && $0.op == "put" }?.id
}
