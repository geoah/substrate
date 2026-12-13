import Foundation

// Unified record taxonomy, contextual actions, related records, and
// background agent run presentations shared across Timeline, Tasks, Updates,
// and the Updates feed.

/// The semantic kind of any record surfaced in Today, so every tab can
/// render consistent glyphs, badges, expanded layouts, and contextual actions.
public enum RecordKind: String, Codable, Hashable, Sendable, CaseIterable {
    case calendarEvent
    /// A meeting's transcript or notes: what a task taken on in a meeting came from.
    case meeting
    case task
    case suggestedTask
    case episode
    case summary
    case slack
    case email
    case githubPR
    case githubIssue
    case linearIssue
    case notionPage
    case googleDoc
    case routine
    case agentRun
    case record

    public var label: String {
        switch self {
        case .calendarEvent: "Calendar"
        case .meeting: "Meeting"
        case .task: "Task"
        case .suggestedTask: "Suggested"
        case .episode: "Episode"
        case .summary: "Summary"
        case .slack: "Slack"
        case .email: "Email"
        case .githubPR: "GitHub PR"
        case .githubIssue: "GitHub Issue"
        case .linearIssue: "Linear"
        case .notionPage: "Notion"
        case .googleDoc: "Google Doc"
        case .routine: "Routine"
        case .agentRun: "Agent"
        case .record: "Record"
        }
    }

    public var symbol: String {
        switch self {
        case .calendarEvent: "calendar"
        case .meeting: "person.2.wave.2"
        case .task: "checkmark.circle"
        case .suggestedTask: "sparkles"
        case .episode: "book.pages"
        case .summary: "text.alignleft"
        case .slack: "bubble.left.and.bubble.right"
        case .email: "envelope"
        case .githubPR: "arrow.triangle.pull"
        case .githubIssue: "exclamationmark.circle"
        case .linearIssue: "diamond"
        case .notionPage: "doc.text"
        case .googleDoc: "doc.richtext"
        case .routine: "repeat"
        case .agentRun: "cpu"
        case .record: "doc"
        }
    }

    public var tone: Pill.Kind {
        switch self {
        case .suggestedTask, .agentRun: .suggested
        case .githubPR, .githubIssue, .linearIssue: .caution
        default: .neutral
        }
    }

    /// Deterministically classify a record from its Substrate path, source
    /// label, links, or text.
    public static func classify(
        path: String? = nil, source: String? = nil, links: [SourceLink] = [], text: String? = nil
    ) -> RecordKind {
        let p = (path ?? "").lowercased()
        let s = (source ?? "").lowercased()
        let urls = links.map { $0.url.lowercased() }
        let titles = links.map { $0.title.lowercased() }

        if p.contains("/github/pullrequest") || urls.contains(where: { $0.contains("github.com") && $0.contains("/pull/") }) {
            return .githubPR
        }
        if p.contains("/github/issue") || urls.contains(where: { $0.contains("github.com") && $0.contains("/issues/") }) {
            return .githubIssue
        }
        if p.contains("/slack/") || p.contains("/slacklive/") || s.contains("slack") || titles.contains("slack")
            || urls.contains(where: { $0.contains("slack.com") })
        {
            return .slack
        }
        if p.contains("/google/gmail") || s.contains("gmail") || s.contains("email") || s.contains("mail") || titles.contains("gmail")
            || urls.contains(where: { $0.contains("mail.google.com") })
        {
            return .email
        }
        if p.contains("/linear/") || s.contains("linear") || titles.contains("linear") || urls.contains(where: { $0.contains("linear.app") }) {
            return .linearIssue
        }
        if p.contains("/notion/") || s.contains("notion") || titles.contains("notion") || urls.contains(where: { $0.contains("notion.so") }) {
            return .notionPage
        }
        if p.contains("/google/drivefile") || s.contains("google doc") || s.contains("google drive")
            || urls.contains(where: { $0.contains("docs.google.com") || $0.contains("drive.google.com") })
        {
            return .googleDoc
        }
        if p.contains("/google/calendarevent") || p.contains("/apple/event") || urls.contains(where: { $0.contains("calendar.google.com") }) {
            return .calendarEvent
        }
        if p.contains("/transcript") || s.contains("transcript") {
            return .meeting
        }
        if p.contains("/episode") || s.contains("episode") {
            return .episode
        }
        if p.contains("/tasks/task") {
            return .task
        }
        if p.contains("/routines/routine") {
            return .routine
        }
        if let t = text?.lowercased(), t.contains("pull request") || t.contains("pr #") || t.contains("review pr") {
            return .githubPR
        }
        return .summary
    }
}

/// Calendar event subtype detected from attendees, title, and domain signals.
public enum MeetingSubtype: String, Codable, Hashable, Sendable {
    case oneOnOne
    case interview
    case external
    case standup
    case focus
    case team

    public var label: String {
        switch self {
        case .oneOnOne: "1:1"
        case .interview: "Interview"
        case .external: "External"
        case .standup: "Standup"
        case .focus: "Focus"
        case .team: "Meeting"
        }
    }

    public var symbol: String {
        switch self {
        case .oneOnOne: "person.2"
        case .interview: "person.text.rectangle"
        case .external: "globe"
        case .standup: "figure.stand"
        case .focus: "moon.stars"
        case .team: "person.3"
        }
    }

    public static func classify(title: String, attendeeCount: Int, external: Bool) -> MeetingSubtype {
        let lower = title.lowercased()
        if lower.contains("interview") || lower.contains("debrief") || lower.contains("hiring") || lower.contains("candidate")
            || lower.contains("screen")
        {
            return .interview
        }
        if lower.contains("standup") || lower.contains("stand-up") || lower.contains("daily sync") || lower.contains("check-in") {
            return .standup
        }
        if attendeeCount == 0 || lower.contains("focus") || lower.contains("block") || lower.contains("hold") {
            return .focus
        }
        if external {
            return .external
        }
        if attendeeCount == 1 || lower.contains("1:1") || lower.contains("1-1") || lower.contains(" / ") || lower.contains(" <> ") {
            return .oneOnOne
        }
        return .team
    }
}

/// What a contextual action button on a record card does.
public enum RecordActionKind: Codable, Hashable, Sendable {
    case command(TodayCommand)
    /// Opens the interactive Moss chat drawer scoped to this record.
    case askMoss(ChatDoor)

}

/// A pending, evidence-based change on one task. Deciding it settles the server request.
public struct TaskClosureProposal: Codable, Equatable, Hashable, Sendable {
    public var reason: String?
    public var accept: ButtonPresentation
    public var reject: ButtonPresentation
}

/// One uniform capsule button on a record card's action bar.
public struct RecordAction: Codable, Hashable, Sendable, Identifiable {
    public var id: String
    public var title: String
    public var symbol: String
    public var kind: RecordActionKind

    public init(
        id: String, title: String, symbol: String, kind: RecordActionKind
    ) {
        self.id = id
        self.title = title
        self.symbol = symbol
        self.kind = kind
    }
}

/// A compact, typed related record shown inside an expanded card (e.g., open
/// tasks with a meeting attendee, recent Slack/PR updates on the same topic).
public struct RelatedRecord: Codable, Hashable, Sendable, Identifiable {
    public var id: String
    public var kind: RecordKind
    public var title: String
    public var subtitle: String?
    public var opens: TodayRoute?
    public var url: String?

    public init(
        id: String, kind: RecordKind, title: String, subtitle: String? = nil, opens: TodayRoute? = nil,
        url: String? = nil
    ) {
        self.id = id
        self.kind = kind
        self.title = title
        self.subtitle = subtitle
        self.opens = opens
        self.url = url
    }
}

/// The record the owner acted on, kept with the exchange so that a finished
/// run still has context after its digest or calendar occurrence rolls away.
public struct AgentRunOrigin: Codable, Equatable, Sendable {
    public var title: String
    public var kind: RecordKind
    public var path: String?
    public var detail: String?
    public var source: String?
    public var links: [SourceLink] = []
    public var opens: TodayRoute?
    public var projectID: String = TodayKinds.unfiled
    public var projectName = "On no project"
    public var important = false
}

/// One tool call of an agent run, as the stream reported it: what ran, with
/// what, how it ended and what it answered, each said briefly.
public struct AgentRunStep: Codable, Equatable, Hashable, Sendable, Identifiable {
    /// The call's id: pairs its start with its end.
    public var id: String
    /// The name the agent called it by.
    public var tool: String
    /// The identity behind the name, in the actor's spelling, where known.
    public var callable: String?
    /// The arguments as `key: value` pairs, cut.
    public var argsSummary: String?
    /// Nil while it runs.
    public var ok: Bool?
    public var outputPreview: String?
    public var startedAt: Date?
    public var finishedAt: Date?

    public var isRunning: Bool { ok == nil }

    public init(
        id: String, tool: String, callable: String? = nil, argsSummary: String? = nil, ok: Bool? = nil, outputPreview: String? = nil,
        startedAt: Date? = nil, finishedAt: Date? = nil
    ) {
        self.id = id
        self.tool = tool
        self.callable = callable
        self.argsSummary = argsSummary
        self.ok = ok
        self.outputPreview = outputPreview
        self.startedAt = startedAt
        self.finishedAt = finishedAt
    }

    /// How long it took, once it ended and both instants are known.
    public var duration: TimeInterval? {
        guard let startedAt, let finishedAt else { return nil }
        return max(0, finishedAt.timeIntervalSince(startedAt))
    }
}

/// One background run on an originating record in Updates.
public struct AgentRunPresentation: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    public var agent: String
    public var agentName: String
    public var title: String
    public var actionTitle: String
    public var scope: String
    public var subject: MossSubject
    public var origin: AgentRunOrigin?
    public var closure: TaskClosureProposal?
    public var stoppedByOwner: Bool?
    public var state: AnswerCard.State
    public var text: String
    public var thread: String?
    public var at: Date
    public var stop: ButtonPresentation?
    public var close: ButtonPresentation?
    public var chat: ChatDoor?
    /// The tool calls the run made, in the order they began.
    public var steps: [AgentRunStep] = []

    public var isRunning: Bool { state == .waiting || state == .writing }

    public var statusLabel: String {
        if stoppedByOwner == true { return "Stopped" }
        return switch state {
        case .waiting: "Starting…"
        case .writing: "Running…"
        case .done: "Ready"
        case .failed: "Failed"
        }
    }

    public init(
        id: String, agent: String, agentName: String, title: String, actionTitle: String, scope: String, subject: MossSubject,
        state: AnswerCard.State, text: String, thread: String? = nil, at: Date, stop: ButtonPresentation? = nil,
        close: ButtonPresentation? = nil, chat: ChatDoor? = nil
    ) {
        self.id = id
        self.agent = agent
        self.agentName = agentName
        self.title = title
        self.actionTitle = actionTitle
        self.scope = scope
        self.subject = subject
        self.state = state
        self.text = text
        self.thread = thread
        self.at = at
        self.stop = stop
        self.close = close
        self.chat = chat
    }

    /// What an earlier build kept holds no steps.
    public init(from decoder: any Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        id = try values.decode(String.self, forKey: .id)
        agent = try values.decode(String.self, forKey: .agent)
        agentName = try values.decode(String.self, forKey: .agentName)
        title = try values.decode(String.self, forKey: .title)
        actionTitle = try values.decode(String.self, forKey: .actionTitle)
        scope = try values.decode(String.self, forKey: .scope)
        subject = try values.decode(MossSubject.self, forKey: .subject)
        origin = try values.decodeIfPresent(AgentRunOrigin.self, forKey: .origin)
        closure = try values.decodeIfPresent(TaskClosureProposal.self, forKey: .closure)
        stoppedByOwner = try values.decodeIfPresent(Bool.self, forKey: .stoppedByOwner)
        state = try values.decode(AnswerCard.State.self, forKey: .state)
        text = try values.decode(String.self, forKey: .text)
        thread = try values.decodeIfPresent(String.self, forKey: .thread)
        at = try values.decode(Date.self, forKey: .at)
        stop = try values.decodeIfPresent(ButtonPresentation.self, forKey: .stop)
        close = try values.decodeIfPresent(ButtonPresentation.self, forKey: .close)
        chat = try values.decodeIfPresent(ChatDoor.self, forKey: .chat)
        steps = try values.decodeIfPresent([AgentRunStep].self, forKey: .steps) ?? []
    }
}
