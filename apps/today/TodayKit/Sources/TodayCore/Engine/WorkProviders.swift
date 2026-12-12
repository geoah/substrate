import Foundation
import SubstrateCore

/// Providers decide which destinations are valid for this task. The UI edits
/// a draft or confirms an exact destination. Neither operation completes work.
protocol TaskWorkProvider {
    func offers(for task: TaskItem, context: TaskInlineContext, day: Day) -> [WorkOffer]
}

public struct WorkOffer: Codable, Equatable, Hashable, Sendable, Identifiable {
    public enum Destination: Codable, Equatable, Hashable, Sendable {
        case conversation(ChatDoor)
        case session(project: String)
    }

    public let task: String
    public let version: Int
    public let cardVersion: Int?
    public let label: String
    public let destination: Destination
    public let prompt: String
    public var id: String {
        switch destination {
        case let .conversation(door): return door.scope
        case let .session(project): return "\(task):session:\(project)"
        }
    }
}

struct MnemeProvider: TaskWorkProvider {
    func offers(for task: TaskItem, context: TaskInlineContext, day: Day) -> [WorkOffer] {
        guard day.discovery.investigator == true else { return [] }
        let card = context.attachments.first(where: { $0.id == "work-" + task.id && $0.target == task.path && $0.phase == .live })
        let scope = "investigate:" + task.id
        var door = ChatDoor(
            scope: scope, agent: TodayKinds.investigator, thread: day.threads[scope]?.thread, name: "Mneme · " + task.name,
            sends: true, about: [task.path] + (card.map { [$0.path] } ?? []))
        door.appendsDraft = true
        let question = "Check \(task.path) version \(task.version). What changed, what is still missing, and who needs to act next? Cite the original sources."
        return [
            .init(
                task: task.id, version: task.version, cardVersion: card?.version, label: "Investigate with Mneme", destination: .conversation(door),
                prompt: question)
        ]
    }
}

struct T3Provider: TaskWorkProvider {
    static func routing(thread: String, sessions: [AgentSession], arguments: Set<String>) -> JSONObject? {
        let matches = sessions.filter { $0.resolvedThreadID == thread }
        let environments = Set(matches.compactMap(\.t3Environment))
        guard !environments.isEmpty else { return [:] }
        guard environments.count == 1, let environment = environments.first, arguments.contains("environmentId"),
            matches.allSatisfy({ $0.t3Environment == environment })
        else { return nil }
        return ["environmentId": .string(environment)]
    }

    func offers(for task: TaskItem, context: TaskInlineContext, day: Day) -> [WorkOffer] {
        guard context.agentBrief != nil, let tool = day.discovery.actionFunctions?[TodayKinds.t3Start], tool.approval == "required",
            let project = tool.arguments.first(where: { $0.name == "project" && $0.type == "enum" }),
            tool.arguments.contains(where: { $0.name == "task" }),
            tool.arguments.contains(where: { $0.name == "prompt" })
        else { return [] }
        let card = context.attachments.first { $0.id == "work-" + task.id && $0.target == task.path && $0.phase == .live }
        let goal = card?.sections.first { $0.id == "work-next" }?.body ?? task.details ?? ""
        let brief = [task.name, goal, "Report back with evidence. Ask before making external changes."].filter { !$0.isEmpty }.joined(separator: "\n\n")
        return Set(project.enumValues).sorted().compactMap { name in
            guard name.range(of: #"^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$"#, options: .regularExpression) != nil else { return nil }
            return WorkOffer(
                task: task.id, version: task.version, cardVersion: card?.version, label: "T3 · " + name,
                destination: .session(project: name), prompt: brief)
        }
    }
}

extension DayEngine {
    func offers(for task: TaskItem, context: TaskInlineContext) -> [WorkOffer] {
        guard day.reachable, task.isOpen || task.isProposed, closureRequest(for: task) == nil,
            context.badge != "Resolved", (task.notBefore ?? .distantPast) <= now
        else { return [] }
        let providers: [any TaskWorkProvider] = [MnemeProvider(), T3Provider()]
        return providers.flatMap { $0.offers(for: task, context: context, day: day) }
    }
}

public struct WorkDelivery: Codable, Equatable, Sendable {
    let dispatch: String
    let version: Int
    public let label: String
    public var queued: Bool
}
