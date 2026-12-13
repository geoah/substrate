import Foundation
import SubstrateCore

/// One agent session the owner opened: a `today/session` (today 8). A
/// reader that runs where the owner's agent host runs writes it; the app
/// only reads it. Decoded tolerantly, as every record is: a state this
/// build does not know reads as running, which hides nothing and brings
/// nothing back.
public struct AgentSession: Codable, Equatable, Sendable, Identifiable {
    public enum State: String, Codable, Hashable, Sendable {
        /// It works, and needs nobody.
        case running
        /// It asked the owner something and waits for the answer.
        case waiting
        case finished
        case failed
    }

    /// The host's name and the session's id there.
    public var id: String
    public var name: String
    /// What runs it, and the machine it runs on.
    public var tool: String?
    public var host: String?
    public var project: String?
    /// The project (`tasks/list`) ID explicitly linked to this session (`today` 10).
    public var list: String?
    /// The task explicitly named by the session writer, when present.
    public var taskPath: String?
    public var state: State
    public var startedAt: Date?
    /// When anything last happened in it: the record's own `at`, which is
    /// where its kind binds the point in time (the design's `activeAt`).
    public var activeAt: Date?
    /// When the owner last opened it at its host.
    public var visitedAt: Date?
    /// When the owner put it away at its host. A session that has one is
    /// never shown: not in Next, not on the page of what is not with the
    /// owner, and it holds no task.
    public var settledAt: Date?
    /// The end of its last answer.
    public var lastLine: String?
    /// What it asked, while it waits.
    public var question: String?
    /// Optional explicit T3 thread identifier (`~/t3/send`).
    public var threadID: String?
    /// Its own page at the host.
    public var url: String?
    /// The places it works on: a pull request, an issue, a thread.
    public var links: [String]

    public var path: String { "\(TodayKinds.session)/\(id)" }

    init?(_ record: Record) {
        guard record.kind == TodayKinds.session else { return nil }
        id = record.id
        name = record["name"]?.text.flatMap(Advice.kept) ?? record.title.flatMap(Advice.kept) ?? "Untitled session"
        tool = record["tool"]?.text.flatMap(Advice.kept)
        host = record["host"]?.text.flatMap(Advice.kept)
        project = record["project"]?.text.flatMap(Advice.kept)
        list = record["list"]?.referenceID
        if let path = record["task"]?.referencePath, RecordReference(path: path)?.kind == TodayKinds.task {
            taskPath = path
        }
        state = record["state"]?.text.flatMap(State.init(rawValue:)) ?? .running
        startedAt = record["startedAt"]?.text.flatMap(Timestamp.parse)
        activeAt = record["at"]?.text.flatMap(Timestamp.parse) ?? record["activeAt"]?.text.flatMap(Timestamp.parse)
        visitedAt = record["visitedAt"]?.text.flatMap(Timestamp.parse)
        settledAt = record["settledAt"]?.text.flatMap(Timestamp.parse)
        lastLine = record["lastLine"]?.text.flatMap(Advice.kept)
        question = record["question"]?.text.flatMap(Advice.kept)
        threadID =
            record["threadID"]?.text.flatMap(Advice.kept)
            ?? record["threadId"]?.text.flatMap(Advice.kept)
            ?? record["thread_id"]?.text.flatMap(Advice.kept)
            ?? record["thread"]?.text.flatMap(Advice.kept)
        url = record["url"]?.text.flatMap(AgentSession.address)
        // A writer may send one address where the kind takes several.
        links = (record["links"]?.array ?? [record["links"]].compactMap { $0 }).compactMap { $0.text ?? $0["url"]?.text }.compactMap(AgentSession.address)
    }

    public init(from decoder: any Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        id = try values.decode(String.self, forKey: .id)
        name = try values.decode(String.self, forKey: .name)
        tool = try values.decodeIfPresent(String.self, forKey: .tool)
        host = try values.decodeIfPresent(String.self, forKey: .host)
        project = try values.decodeIfPresent(String.self, forKey: .project)
        list = try values.decodeIfPresent(String.self, forKey: .list)
        taskPath = try values.decodeIfPresent(String.self, forKey: .taskPath)
        state = try values.decodeIfPresent(State.self, forKey: .state) ?? .running
        startedAt = try values.decodeIfPresent(Date.self, forKey: .startedAt)
        activeAt = try values.decodeIfPresent(Date.self, forKey: .activeAt)
        visitedAt = try values.decodeIfPresent(Date.self, forKey: .visitedAt)
        settledAt = try values.decodeIfPresent(Date.self, forKey: .settledAt)
        lastLine = try values.decodeIfPresent(String.self, forKey: .lastLine)
        question = try values.decodeIfPresent(String.self, forKey: .question)
        threadID = try values.decodeIfPresent(String.self, forKey: .threadID)
        url = try values.decodeIfPresent(String.self, forKey: .url)
        links = try values.decodeIfPresent([String].self, forKey: .links) ?? []
    }

    /// Whether the session is actively running and not put away.
    public var isRunning: Bool { !putAway && state == .running }

    private var t3Link: (environment: String, thread: String)? {
        guard let url, let link = URL(string: url), link.scheme == "https", link.host == "app.t3.codes", link.user == nil,
            link.port == nil
        else { return nil }
        let parts = link.path.split(separator: "/")
        guard parts.count == 3, parts[0] == "threads", UUID(uuidString: String(parts[1])) != nil else { return nil }
        return (String(parts[1]), String(parts[2]))
    }

    /// An opaque thread id is meaningful only in its provider.
    public var isT3Session: Bool {
        if let tool { return ["t3", "t3 code", "t3code"].contains(tool.lowercased()) }
        return t3Link != nil
    }

    var t3Environment: String? { t3Link?.environment }

    public var resolvedThreadID: String? {
        guard isT3Session else { return nil }
        let linked = t3Link?.thread
        if let threadID, let linked, linked != threadID { return nil }
        guard let target = threadID ?? linked, !target.isEmpty, target.utf8.count <= 512,
            !target.contains("/"), target.rangeOfCharacter(from: .whitespacesAndNewlines) == nil
        else { return nil }
        return target
    }

    /// A web address, as written; nil for anything else.
    static func address(_ text: String) -> String? {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let url = URL(string: trimmed), let scheme = url.scheme?.lowercased(), scheme == "https" || scheme == "http", url.host != nil else { return nil }
        return trimmed
    }

    /// When it last did anything, as far as its record says.
    public var lastActive: Date? { activeAt ?? startedAt }

    /// Whether the owner put it away at its host: it is then shown nowhere.
    public var putAway: Bool { settledAt != nil }

    /// Whether it still has what it works on: it runs, or it waits on the
    /// owner. One that finished or failed has handed it back, and so has
    /// one the owner put away.
    public var holds: Bool { !putAway && (state == .running || state == .waiting) }

    /// Whether the owner has not looked at it since it last did anything.
    public var unseen: Bool {
        guard let visited = visitedAt else { return true }
        return (lastActive ?? .distantPast) > visited
    }

    /// Whether it needs the owner: it asked something, or it ended and
    /// nobody looked since. Never one the owner put away.
    public var needsOwner: Bool {
        guard !putAway else { return false }
        return switch state {
        case .running: false
        case .waiting: true
        case .finished, .failed: unseen
        }
    }

    /// Whether this session genuinely blocks on the owner: it explicitly
    /// asked a question (`waiting`), or it failed and has not been seen or
    /// settled yet. Completed (`finished`) sessions belong in updates, never
    /// as blockers in Needs You.
    public var blocksOwner: Bool {
        guard !putAway else { return false }
        return switch state {
        case .waiting: true
        case .failed: unseen
        case .running, .finished: false
        }
    }
}
