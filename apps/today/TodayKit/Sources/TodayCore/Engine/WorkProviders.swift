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
    public var threadTitle: String?
    public var suggestedRepository: Bool?
    public var routingLabel: String?
    var environmentID: String?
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

/// Only show the worker's own result for the current task phase. Never complete a Today task.
public struct SandboxResult: Codable, Equatable, Sendable {
    let label: String
    let preview: String?

    init?(run: Record, artifact: Record?) {
        guard run.kind == TodayKinds.agentTask, run.deletedAt == nil else { return nil }
        let phase = run["phase"]?.text
        let workspace = run["agent"]?.referencePath == TodayKinds.workspaceAgent
        if workspace {
            guard run["operation"]?.text == "workspace_open" else { return nil }
            // The server can retain a previous check after an edit or close.
            switch phase {
            case "opened", "edited", "closed":
                label = phase == "closed" ? "Draft discarded" : (phase == "opened" ? "Draft opened" : "Changes awaiting checks")
                preview = nil
                return
            case "checked", "failed": break
            default: return nil
            }
        } else {
            guard run["agent"]?.referencePath == TodayKinds.sandboxAgent, run["operation"]?.text == "run_script" else { return nil }
        }
        guard let artifact, artifact["operation"]?.text == (workspace ? "workspace_check" : "run_script"),
            artifact.kind == TodayKinds.artifact, artifact.deletedAt == nil,
            run["result"]?.referencePath == "\(TodayKinds.artifact)/\(artifact.id)",
            artifact["task"]?.referencePath == "\(TodayKinds.agentTask)/\(run.id)"
        else { return nil }
        let partial = artifact["truncated"]?.bool == false ? "" : " · Partial output"
        if workspace {
            if phase == "failed" {
                label = "Checks failed" + partial
            } else if artifact["exitCode"]?.int == 0 {
                label = "Checks passed" + partial
            } else {
                label = "Check outcome unknown"
            }
            preview = artifact["output"]?.text.map { String($0.suffix(300)) }
        } else {
            if let exit = artifact["exitCode"]?.int, phase == (exit == 0 ? "completed" : "failed") {
                label = (exit == 0 ? "Script exited 0" : "Script failed · exit \(exit)") + partial
            } else {
                label = "Script outcome unknown"
            }
            preview = artifact["output"]?.text.map { String($0.prefix(300)) }
        }
    }
}

/// One private chat per task. Only an owner-sent message can request work.
enum SandboxProvider: String, TaskWorkProvider, CaseIterable {
    case script = "sandbox"
    case workspace

    var agentID: String { self == .script ? TodayKinds.sandbox : TodayKinds.workspace }
    var agentPath: String { self == .script ? TodayKinds.sandboxAgent : TodayKinds.workspaceAgent }
    var tools: Set<String> {
        switch self {
        case .script: ["run_script", "sandbox_info"]
        case .workspace:
            [
                "workspace_status", "workspace_open", "workspace_read", "workspace_edit",
                "workspace_checkpoint", "workspace_check", "workspace_diff", "workspace_close",
            ]
        }
    }

    func enabled(_ discovery: Discovery) -> Bool {
        self == .script ? discovery.sandbox == true : discovery.workspaceTarget?.isEmpty == false
    }

    func connection(_ agent: Record) -> String? {
        guard agent.deletedAt == nil, agent.id == agentID,
            agent["provider"]?.referencePath == "\(TodayKinds.authority)/llm/provider/reflection",
            agent["model"]?.text == "Beam-1.0-501B-A23B",
            agent["hiddenFromChat"]?.bool != true,
            agent["subagents"]?.array?.isEmpty != false,
            agent["permissions"]?["writes"] == nil,
            let reads = agent["permissions"]?["reads"]?["kinds"]?.array,
            Set(reads.compactMap(\.referencePath)) == ["\(TodayKinds.kind)/\(TodayKinds.task)", "\(TodayKinds.kind)/mneme.rxtx.dev/assistant/attachment"],
            agent["tools"]?.array?.count == 1,
            agent["tools"]?.array?.first?["function"]?.referencePath == "\(TodayKinds.function)/\(TodayKinds.authority)/core/query",
            let sources = agent["toolsFrom"]?.array, sources.count == 1, let source = sources.first,
            let id = source["mcp"]?.text, id.range(of: #"^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$"#, options: .regularExpression) != nil,
            let selected = source["tools"]?.array, selected.count == tools.count, Set(selected.compactMap(\.text)) == tools
        else { return nil }
        return id
    }

    func connected(_ server: Record) -> Bool {
        guard server.deletedAt == nil, server["preset"]?.text == "sandbox", server["enabled"]?.bool == true,
            server["status"]?.text == "connected", server["policy"]?["mode"]?.text == "readwrite",
            let discovered = server["discoveredTools"]?.array, tools.isSubset(of: Set(discovered.compactMap { $0["name"]?.text }))
        else { return false }
        let denied = server["policy"]?["deniedTools"]?.array?.compactMap(\.text) ?? []
        let allowed = server["policy"]?["allowedTools"]?.array?.compactMap(\.text) ?? []
        return !denied.contains { pattern in tools.contains { fnmatch(pattern, $0, 0) == 0 } }
            && (allowed.isEmpty || tools.allSatisfy { name in allowed.contains { fnmatch($0, name, 0) == 0 } })
    }

    func granted(_ server: Record, _ environment: Record, _ grants: [Record]) -> Bool {
        let provider = "\(TodayKinds.mcpServer)/\(server.id)"
        guard environment.deletedAt == nil, environment.id == server.id, environment["enabled"]?.bool == true,
            environment["lifecycle"]?.text == "ondemand", environment["provider"]?.referencePath == provider,
            let binding = server["grantBinding"]?.text, !binding.isEmpty, grants.count == 1,
            let grant = grants.first, grant.deletedAt == nil, grant["binding"]?.text == binding,
            grant["provider"]?.referencePath == provider, grant["agent"]?.referencePath == agentPath,
            let granted = grant["tools"]?.array
        else { return false }
        if self == .workspace {
            guard server["requireGrant"]?.bool == true, granted.count == tools.count,
                grant["automatic"] == nil || grant["automatic"]?.array?.isEmpty == true
            else { return false }
        }
        return tools.isSubset(of: Set(granted.compactMap(\.text)))
    }

    func door(for task: TaskItem, context: TaskInlineContext, day: Day) -> ChatDoor? {
        let scope = "\(rawValue):\(task.id)"
        let id = day.threads[scope]?.thread
        if let id, let summary = day.chatThreads[id], summary.agent != agentPath { return nil }
        let card = context.attachments.first {
            $0.id == "work-" + task.id && $0.target == task.path && $0.phase == .live && $0.path.hasPrefix("mneme.rxtx.dev/assistant/attachment/")
        }
        let name = self == .script ? "Sandbox" : "Patch"
        return ChatDoor(
            scope: scope, agent: agentID, thread: id, name: "\(name) · " + task.name,
            sends: day.reachable && enabled(day.discovery), about: [task.path] + (card.map { [$0.path] } ?? []))
    }

    func offers(for task: TaskItem, context: TaskInlineContext, day: Day) -> [WorkOffer] {
        guard task.version > 0, let door = self.door(for: task, context: context, day: day), door.sends else { return [] }
        if self == .workspace {
            guard let target = day.discovery.workspaceTarget, !target.isEmpty else { return [] }
            let brief = """
                \(target)
                Read \(task.path) version \(task.version). Confirm the task fits this directory, then request review to open a private draft.
                Implement the smallest change that meets the task, request the configured tests and show me the diff and results. Leave the task unchanged. Do not publish.
                """
            return [
                .init(
                    task: task.id, version: task.version, cardVersion: nil,
                    label: door.thread == nil ? "Draft a patch" : "Open patch",
                    destination: .conversation(door), prompt: brief, routingLabel: target)
            ]
        }
        let prompt =
            "For \(task.path) version \(task.version), prepare the part of this task you can verify offline. Show the result and checks. Ask me to review the script before it runs."
        return [
            WorkOffer(
                task: task.id, version: task.version, cardVersion: nil,
                label: door.thread == nil ? "Work in sandbox" : "Open sandbox", destination: .conversation(door), prompt: prompt)
        ]
    }
}

struct T3Route: Codable, Equatable, Sendable {
    let roots: [String]
    let repositories: [String]
    let preferred: String?
    let label: String
    let environmentID: String

    init?(_ value: JSONValue) {
        guard let roots = value["roots"]?.array, roots.allSatisfy({ $0.text?.isEmpty == false }),
            let names = value["repositories"]?.array, !names.isEmpty,
            let label = value["label"]?.text, let id = value["environmentId"]?.text, UUID(uuidString: id) != nil
        else { return nil }
        self.roots = roots.compactMap(\.text)
        repositories = names.compactMap(\.text)
        preferred = value["preferred"]?.text
        self.label = label
        environmentID = id
    }

    static func resolve(_ routes: [Self], task: TaskItem, day: Day) -> Self? {
        var current = task.list
        var seen = Set<String>()
        while let id = current {
            guard seen.insert(id).inserted else { return nil }
            if let match = routes.first(where: { $0.roots.contains(id) }) { return match }
            guard let list = day.list(id) else { return nil }
            current = list.parent
        }
        return routes.first { $0.roots.isEmpty }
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
        guard let tool = day.discovery.actionFunctions?[TodayKinds.t3Start], tool.approval == "required",
            let project = tool.arguments.first(where: { $0.name == "project" && $0.type == "enum" }),
            tool.arguments.contains(where: { $0.name == "task" }),
            tool.arguments.contains(where: { $0.name == "prompt" })
        else { return [] }
        let card = context.attachments.first { $0.id == "work-" + task.id && $0.target == task.path && $0.phase == .live }
        let next = card?.status == .ready && card?.badge == "Ready" ? card?.sections.first { $0.id == "work-next" }?.body : nil
        let goal = next ?? task.details ?? ""
        let projectName = day.list(task.list)?.name
        let route = day.discovery.t3Routes.flatMap { T3Route.resolve($0, task: task, day: day) }
        guard day.discovery.t3Routes == nil || (route != nil && tool.arguments.contains { $0.name == "environmentId" }) else { return [] }
        let names = Set(project.enumValues).intersection(route?.repositories ?? project.enumValues)
        let matches = names.filter { $0.lowercased() == projectName?.lowercased() }
        let preferred = matches.count == 1 ? matches.first : route?.preferred
        let brief = [task.name, goal, "Report back with evidence. Ask before making external changes."].filter { !$0.isEmpty }.joined(separator: "\n\n")
        return names.sorted().compactMap { name in
            guard name.range(of: #"^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$"#, options: .regularExpression) != nil else { return nil }
            return WorkOffer(
                task: task.id, version: task.version, cardVersion: card?.version, label: "T3 · " + name,
                destination: .session(project: name), prompt: brief,
                threadTitle: (projectName ?? name) + ": " + task.name,
                suggestedRepository: preferred == name, routingLabel: route?.label, environmentID: route?.environmentID)
        }
    }
}

extension DayEngine {
    func offers(for task: TaskItem, context: TaskInlineContext) -> [WorkOffer] {
        guard day.reachable, task.isOpen || task.isProposed else { return [] }
        // Manual launches remain available even when proactive suggestions are suppressed.
        let sessions = T3Provider().offers(for: task, context: context, day: day)
        guard closureRequest(for: task) == nil,
            context.badge != "Resolved", (task.notBefore ?? .distantPast) <= now
        else { return sessions }
        let workers = SandboxProvider.allCases.flatMap { $0.offers(for: task, context: context, day: day) }
        return MnemeProvider().offers(for: task, context: context, day: day) + workers + sessions
    }
}

public struct WorkDelivery: Codable, Equatable, Sendable {
    public let dispatch: String
    let version: Int
    public let label: String
    public var queued: Bool
}
