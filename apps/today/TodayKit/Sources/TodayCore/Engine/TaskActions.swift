import Foundation
import SubstrateCore

/// A review is bound to the exact change the user saw. Never pick a PR from surrounding links.
public struct TaskReview: Codable, Equatable, Hashable, Sendable, Identifiable {
    public let task: String
    public let version: Int
    public let repository: String
    public let number: Int
    public let head: String
    public let record: String
    public var id: String { "\(task)/\(version)/\(repository)/\(number)/\(head)" }
    public var display: String { "\(repository) #\(number)" }

    init?(task: TaskItem, card: ContextAttachment) {
        guard task.isOpen || task.isProposed, card.target == task.path, card.id == "work-" + task.id,
            card.phase == .live, card.status == .ready, card.badge == "Ready",
            card.actions.filter({ $0.id == "work-diff" }).count == 1,
            let action = card.actions.first(where: { $0.id == "work-diff" }), action.kind == .openurl,
            action.payload?["taskVersion"]?.int == task.version,
            let path = action.payload?["pullRequest"]?.text,
            path.hasPrefix("providers.substrate.reamde.dev/github/pullrequest/"),
            let sha = action.payload?["head"]?.text, sha.range(of: "^[0-9a-f]{40}$", options: .regularExpression) != nil,
            let url = action.url,
            url.range(of: #"^https://github\.com/[A-Za-z0-9_-]+/[A-Za-z0-9_][A-Za-z0-9_.-]*/pull/[1-9][0-9]*/files$"#, options: .regularExpression) != nil,
            card.links.contains(where: { $0.kind == .pr && $0.record == path && $0.subtitle == "Open" && $0.url == String(url.dropLast(6)) })
        else { return nil }
        let parts = url.split(separator: "/")
        guard parts.count == 7, let pr = Int(parts[5]) else { return nil }
        self.task = task.id
        version = task.version
        repository = parts[2 ... 3].joined(separator: "/")
        number = pr
        head = sha
        record = path
    }

    /// Check the fresh taskcontext preview immediately before calling GitHub.
    func matches(_ preview: JSONValue) -> Bool {
        guard preview["target"]?.text == TodayKinds.task + "/" + task, preview["badge"]?.text == "Ready",
            preview["status"]?.text == "ready", preview["phase"]?.text == "live",
            let diffs = preview["actions"]?.array?.filter({ $0["id"]?.text == "work-diff" }), diffs.count == 1,
            let diff = diffs.first, diff["kind"]?.text == "openurl",
            diff["url"]?.text == "https://github.com/\(repository)/pull/\(number)/files",
            diff["payload"]?["taskVersion"]?.int == version,
            diff["payload"]?["pullRequest"]?.text == record, diff["payload"]?["head"]?.text == head
        else { return false }
        return true
    }

    func submission(approve: Bool, body: String) -> JSONObject? {
        let trimmed = body.trimmingCharacters(in: .whitespacesAndNewlines)
        guard approve || !trimmed.isEmpty else { return nil }
        return [
            "repository": .string(repository), "number": .number(Decimal(number)), "event": .string(approve ? "approve" : "comment"), "body": .string(trimmed),
        ]
    }
}

public enum ReviewState: Codable, Equatable, Sendable {
    case posting
    case submitted
    case failed(String)
}

public struct DeploymentDecision: Codable, Equatable, Hashable, Sendable, Identifiable {
    public let id: String
    public let version: Int
    public let task: String
    public let environment: String
    public let revision: String
    public let service: String
    public let function: String
}

extension DayEngine {
    func reviewTarget(_ task: TaskItem) -> TaskReview? {
        guard day.reachable, closureRequest(for: task) == nil,
            day.discovery.actionFunctions?[TodayKinds.githubSubmitReview]?.approval == "required",
            day.discovery.actionFunctions?[TodayKinds.githubRefresh] != nil, day.discovery.actionFunctions?["mneme.rxtx.dev/assistant/taskcontext"] != nil,
            let card = workCard(task, in: attachments(forTarget: task.path))
        else { return nil }
        return TaskReview(task: task, card: card)
    }

    func deployments(for task: TaskItem) -> [DeploymentDecision] {
        guard !day.approvals.isEmpty, day.reachable, task.isOpen, closureRequest(for: task) == nil else { return [] }
        return day.approvals.compactMap { approval in
            guard approval.isPending, let fn = approval.function?.removingPercentEncoding,
                let id = fn.split(separator: "/").last, id == "approvedeployment",
                let args = approval.arguments, args["task"]?.referencePath == task.path || args["task"]?.text == task.path,
                args["taskVersion"]?.int == task.version,
                let parts = args.objectValue, Set(parts.keys) == ["task", "taskVersion", "service", "environment", "revision"],
                let service = parts["service"]?.text, let environment = parts["environment"]?.text,
                let revision = parts["revision"]?.text,
                [service, environment, revision].allSatisfy({ $0.range(of: #"^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,127}$"#, options: .regularExpression) != nil })
            else { return nil }
            let callable = String(fn.dropFirst(fn.hasPrefix(TodayKinds.function + "/") ? TodayKinds.function.count + 1 : 0))
            guard day.discovery.actionFunctions?[callable]?.approval == "required" else { return nil }
            return DeploymentDecision(
                id: approval.id, version: approval.version, task: task.id, environment: environment, revision: revision, service: service, function: callable)
        }
    }
}
