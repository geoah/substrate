import Foundation

// The island's three tabs and its Moss page, as values (proposal 112):
// what each draws, made by the engine (`Engine/IslandEngine.swift`). A view
// reads these and sends `TodayCommand`s; it decides nothing.

// MARK: - Projects

/// Which tab a project's count is said for.
public enum IslandProjectTab: String, Codable, Hashable, Sendable {
    case tasks, updates
}

/// One project as the Tasks and Updates tabs' filter sees it.
public struct IslandProjectOption: Codable, Identifiable, Equatable, Sendable {
    /// The list's id, or `TodayKinds.unfiled`.
    public var id: String
    /// Its own name, without the projects above it: "EU AI Act compliance".
    public var name: String
    public var tile: Tile?
    /// It is flagged: one of the owner's priorities.
    public var important: Bool
    /// How the count is said for the tab asked: "3 open", "2 new".
    public var counted: String
    /// Its flag, where it has one.
    public var flag: Flag?
    /// Its open tasks, not counting the suggested ones.
    public var openCount: Int
    /// The suggested tasks listed in it, with the ones the owner put off:
    /// with `openCount`, how many rows the page of every open task has for it.
    public var suggestedCount: Int
    /// Its open tasks the owner is waiting on someone for.
    public var waitingCount: Int
    /// What is new in its updates.
    public var unreadUpdatesCount: Int
    /// Not closed.
    public var active: Bool
    /// Its page.
    public var opens: TodayRoute?
    /// The parent project's id, where nested.
    public var parentID: String?
    /// Ancestor breadcrumb ("Reflection › Security"), nil for root projects.
    public var path: String?
    /// Nesting depth in `IslandPresentation.projectTree` (0 at root).
    public var depth: Int

    public init(
        id: String, name: String, tile: Tile? = nil, important: Bool = false, counted: String = "", flag: Flag? = nil, openCount: Int = 0,
        suggestedCount: Int = 0, waitingCount: Int = 0, unreadUpdatesCount: Int = 0, active: Bool = true, opens: TodayRoute? = nil,
        parentID: String? = nil, path: String? = nil, depth: Int = 0
    ) {
        self.id = id
        self.name = name
        self.tile = tile
        self.important = important
        self.counted = counted
        self.flag = flag
        self.openCount = openCount
        self.suggestedCount = suggestedCount
        self.waitingCount = waitingCount
        self.unreadUpdatesCount = unreadUpdatesCount
        self.active = active
        self.opens = opens
        self.parentID = parentID
        self.path = path
        self.depth = depth
    }

    public init(from decoder: any Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        id = try values.decode(String.self, forKey: .id)
        name = try values.decode(String.self, forKey: .name)
        tile = try values.decodeIfPresent(Tile.self, forKey: .tile)
        important = try values.decodeIfPresent(Bool.self, forKey: .important) ?? false
        counted = try values.decodeIfPresent(String.self, forKey: .counted) ?? ""
        flag = try values.decodeIfPresent(Flag.self, forKey: .flag)
        openCount = try values.decodeIfPresent(Int.self, forKey: .openCount) ?? 0
        suggestedCount = try values.decodeIfPresent(Int.self, forKey: .suggestedCount) ?? 0
        waitingCount = try values.decodeIfPresent(Int.self, forKey: .waitingCount) ?? 0
        unreadUpdatesCount = try values.decodeIfPresent(Int.self, forKey: .unreadUpdatesCount) ?? 0
        active = try values.decodeIfPresent(Bool.self, forKey: .active) ?? true
        opens = try values.decodeIfPresent(TodayRoute.self, forKey: .opens)
        parentID = try values.decodeIfPresent(String.self, forKey: .parentID)
        path = try values.decodeIfPresent(String.self, forKey: .path)
        depth = try values.decodeIfPresent(Int.self, forKey: .depth) ?? 0
    }

    /// The id a project goes by in a filter: the tasks' "no project" is the updates' "unfiled".
    public static func key(_ id: String) -> String { id == OpenTasksPage.noProject ? TodayKinds.unfiled : id }

    /// "Reflection › Security › EU AI Act compliance" as its own name.
    public static func short(_ name: String) -> String {
        name.components(separatedBy: " › ").last ?? name
    }

    /// The projects the two pages and the agents' activity name, in the order
    /// the tasks page lists them, then the updates' that it does not, then
    /// the ones only an agent run names. Counts are said for `tab`.
    public static func options(tasks: OpenTasksPage, updates: UpdatesPage, tab: IslandProjectTab, feed: IslandUpdateFeed? = nil) -> [Self] {
        var options: [Self] = []
        var seen: Set<String> = []
        let rows = updates.groups.flatMap(\.rows)
        for group in tasks.everything {
            let id = key(group.id)
            guard seen.insert(id).inserted else { continue }
            let suggested = group.rows.filter(\.suggested).count
            options.append(
                Self(
                    id: id, name: short(group.name), tile: group.tile, important: group.stripe.flag != nil,
                    counted: tab == .tasks ? "\(group.rows.count) open" : "Nothing new", flag: group.stripe.flag,
                    openCount: group.rows.count - suggested, suggestedCount: suggested, active: group.pill == nil,
                    opens: group.opens ?? (id == TodayKinds.unfiled ? nil : .project(id))))
        }
        let indices = Dictionary(uniqueKeysWithValues: options.indices.map { (options[$0].id, $0) })
        for row in rows {
            let id = key(row.id)
            let count = (row.items + row.earlier).filter { !$0.read }.count
            let line = count == 0 ? "Nothing new" : "\(count) new"
            if let index = indices[id] {
                options[index].unreadUpdatesCount = count
                if tab == .updates { options[index].counted = line }
            } else if seen.insert(id).inserted {
                options.append(
                    Self(
                        id: id, name: short(row.name), tile: row.tile, important: row.stripe.flag != nil, counted: tab == .tasks ? "0 open" : line,
                        flag: row.stripe.flag, unreadUpdatesCount: count, opens: row.open?.opens ?? (id == TodayKinds.unfiled ? nil : .project(id))))
            }
        }
        for group in feed?.groups ?? [] {
            let count = group.entries.reduce(0) { $0 + $1.runs.count }
            guard count > 0 else { continue }
            let activity = count == 1 ? "1 agent update" : "\(count) agent updates"
            if let index = options.firstIndex(where: { $0.id == group.id }) {
                // Said with a comma where it was said with a middot: no inline stat list is joined by one.
                if tab == .updates { options[index].counted = options[index].counted == "Nothing new" ? activity : options[index].counted + ", " + activity }
            } else {
                options.append(
                    Self(
                        id: group.id, name: short(group.name), tile: group.tile, important: group.important, counted: tab == .updates ? activity : "0 open",
                        opens: group.id == TodayKinds.unfiled ? nil : .project(group.id)))
            }
        }
        return options
    }
}

// MARK: - Updates

/// One thing in the Updates feed: a digest's item, an agent run's, or a
/// record a source delivered, with the project it belongs to and when.
public struct IslandUpdateEntry: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    public var item: UpdateItem
    /// The agent runs on it, the one running or the latest first.
    public var runs: [AgentRunPresentation]
    /// The project's id (its list's), or `TodayKinds.unfiled`.
    public var projectID: String
    /// Nil where it is on no project.
    public var projectName: String?
    public var projectTile: Tile?
    /// New to the owner: not read, or an agent is running on it.
    public var isUnread: Bool
    public var originKind: RecordKind?
    public var title: String
    /// What it is and where it came from, in words: "Slack, #api-reliability".
    public var subtitle: String?
    /// When it happened, or when an agent last worked on it.
    public var at: Date

    public var origin: AgentRunOrigin? { runs.first?.origin }

    /// Strips whitespace/trailing dots and removes redundant prefixes when `source`
    /// repeats `kindLabel` (e.g. `"Slack"` beside `"Slack"`, or `"Slack, #api"` -> `"#api"`).
    public static func sourceDetail(kindLabel: String, source: String?) -> String? {
        guard let raw = source else { return nil }
        let clean =
            raw
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .trimmingCharacters(in: CharacterSet(charactersIn: "."))
            .trimmingCharacters(in: .whitespacesAndNewlines)
        guard !clean.isEmpty else { return nil }
        let lowerClean = clean.lowercased()
        let lowerKind = kindLabel.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !lowerKind.isEmpty else { return clean }
        if lowerClean == lowerKind || lowerKind.hasPrefix(lowerClean) {
            return nil
        }
        let commaPrefix = lowerKind + ","
        if lowerClean.hasPrefix(commaPrefix) {
            let trimmed = String(clean.dropFirst(commaPrefix.count)).trimmingCharacters(in: .whitespacesAndNewlines)
            return trimmed.isEmpty ? nil : trimmed
        }
        return clean
    }

    public init(
        id: String, item: UpdateItem, runs: [AgentRunPresentation] = [], projectID: String = TodayKinds.unfiled, projectName: String? = nil,
        projectTile: Tile? = nil
    ) {
        self.id = id
        self.item = item
        self.runs = runs
        self.projectID = projectID
        self.projectName = projectName
        self.projectTile = projectTile
        isUnread = !item.read || runs.contains(where: \.isRunning)
        originKind = item.recordKind
        title = item.text
        let detail = Self.sourceDetail(kindLabel: item.recordKind.label, source: item.source)
        subtitle = [item.recordKind.label, detail].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: ", ")
        at = ([item.at].compactMap { $0 } + runs.map(\.at)).max() ?? .distantPast
    }

    /// Whether an agent is running on it now.
    public var isRunning: Bool { runs.contains(where: \.isRunning) }
}

/// One project's entries in the Updates feed.
public struct IslandUpdateGroup: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    public var name: String
    public var tile: Tile?
    public var important: Bool
    public var gotIt: ButtonPresentation?
    public var entries: [IslandUpdateEntry]

    public init(
        id: String, name: String, tile: Tile? = nil, important: Bool = false, gotIt: ButtonPresentation? = nil, entries: [IslandUpdateEntry] = []
    ) {
        self.id = id
        self.name = name
        self.tile = tile
        self.important = important
        self.gotIt = gotIt
        self.entries = entries
    }

    /// How many of its entries are new.
    public var unreadCount: Int { entries.filter(\.isUnread).count }
}

/// A source appears once per project. Its running or most recent
/// investigation brings it to the top, including when there is no digest for
/// that project. The same entries are also listed in time order, newest
/// first, new ones apart from earlier ones, each with its project's badge
/// (`newEntries`, `earlierEntries`).
public struct IslandUpdateFeed: Codable, Equatable, Sendable {
    public typealias Entry = IslandUpdateEntry
    public typealias Group = IslandUpdateGroup

    /// By project.
    public var groups: [IslandUpdateGroup]
    /// What the sources delivered lately that no digest names, on no project.
    public var recent: [IslandUpdateEntry] = []

    public init() { groups = [] }

    public init(page: UpdatesPage, runs: [AgentRunPresentation], recent: [IslandUpdateEntry] = []) {
        let rows = page.groups.flatMap(\.rows)
        var order = rows.map(\.id)
        var groups = Dictionary(
            uniqueKeysWithValues: rows.map { row in
                (
                    row.id,
                    IslandUpdateGroup(
                        id: row.id, name: row.name, tile: row.tile, important: row.stripe.flag != nil, gotIt: row.gotIt,
                        entries: (row.items + row.earlier).map {
                            IslandUpdateEntry(id: $0.id, item: $0, projectID: row.id, projectName: row.name, projectTile: row.tile)
                        })
                )
            })
        let locations = rows.reduce(into: [String: String]()) { map, row in
            for item in row.items + row.earlier { map[item.id] = row.id }
        }
        let sorted = runs.sorted {
            if $0.isRunning != $1.isRunning { return $0.isRunning }
            return $0.at == $1.at ? $0.id < $1.id : $0.at > $1.at
        }
        var ranks: [String: Int] = [:]
        // Appending a run to an entry recomputes what is derived from it.
        func attach(_ run: AgentRunPresentation, project: String, at index: Int) {
            guard var entry = groups[project]?.entries[index] else { return }
            entry = IslandUpdateEntry(
                id: entry.id, item: entry.item, runs: entry.runs + [run], projectID: entry.projectID, projectName: entry.projectName,
                projectTile: entry.projectTile)
            groups[project]?.entries[index] = entry
        }
        for (rank, run) in sorted.enumerated() {
            let origin = run.origin
            if case let .update(id) = run.subject, let project = locations[id],
                let index = groups[project]?.entries.firstIndex(where: { $0.id == id }),
                let item = groups[project]?.entries[index].item,
                origin == nil || (origin?.path == item.recordPath && (item.recordPath != nil || origin?.title == item.text))
            {
                attach(run, project: project, at: index)
                if ranks[id] == nil { ranks[id] = rank }
                continue
            }
            let project = origin?.projectID ?? TodayKinds.unfiled
            if groups[project] == nil {
                order.append(project)
                groups[project] = IslandUpdateGroup(id: project, name: origin?.projectName ?? "On no project", important: origin?.important ?? false)
            }
            // The conversation scope includes the record type; a task and an
            // occurrence can have the same record ID.
            let suffix = ":run:" + run.id
            let subject = run.scope.hasSuffix(suffix) ? String(run.scope.dropLast(suffix.count)) : run.scope
            var key = "agent:" + (subject.isEmpty ? run.id : subject)
            if case .update = run.subject, let origin { key += ":" + (origin.path ?? origin.title) }
            if let index = groups[project]?.entries.firstIndex(where: { $0.id == key }) {
                attach(run, project: project, at: index)
            } else {
                let item = UpdateItem(
                    id: key, time: run.at.formatted(date: .abbreviated, time: .shortened), text: origin?.title ?? run.title, source: origin?.source, read: true,
                    links: origin?.links ?? [], recordPath: origin?.path, recordKind: origin?.kind ?? .record, at: run.at)
                let group = groups[project]
                groups[project]?.entries.append(
                    IslandUpdateEntry(id: key, item: item, runs: [run], projectID: project, projectName: group?.name, projectTile: group?.tile))
                ranks[key] = rank
            }
        }
        self.groups = order.compactMap { key in
            guard var group = groups[key] else { return nil }
            group.entries = group.entries.sorted { (ranks[$0.id] ?? Int.max) < (ranks[$1.id] ?? Int.max) }
            return group
        }
        // A record a digest or a run already names is not listed twice.
        var known: Set<String> = []
        for entry in self.groups.flatMap(\.entries) {
            if let path = entry.item.recordPath { known.insert(path) }
            for run in entry.runs { if let path = run.origin?.path { known.insert(path) } }
        }
        self.recent = recent.filter { entry in entry.item.recordPath.map { !known.contains($0) } ?? true }
    }

    /// Every entry, newest first.
    public var entries: [IslandUpdateEntry] {
        (groups.flatMap(\.entries) + recent).sorted { ($0.at, $1.id) > ($1.at, $0.id) }
    }

    /// What is new or has an agent running on it, newest first.
    public var newEntries: [IslandUpdateEntry] { entries.filter(\.isUnread) }

    /// What was read, newest first.
    public var earlierEntries: [IslandUpdateEntry] { entries.filter { !$0.isUnread } }
}

// MARK: - Approvals

/// One thing that waits for the owner's yes or no: a tool call an agent
/// wants to make, or a change the assistant suggests on a record that exists.
public enum ApprovalPresentation: Codable, Equatable, Sendable, Identifiable {
    case toolCall(
        id: String, version: Int, tool: String, callable: String?, agentName: String, argumentsSummary: String?, writes: [String],
        createdAt: Date, approve: ButtonPresentation, deny: ButtonPresentation)
    case patch(
        id: String, version: Int, targetPath: String, targetTitle: String, summary: String, rationale: String?, isClosure: Bool,
        accept: ButtonPresentation, reject: ButtonPresentation)

    public var id: String {
        switch self {
        case let .toolCall(id, _, _, _, _, _, _, _, _, _): "approval:" + id
        case let .patch(id, _, _, _, _, _, _, _, _): "patch:" + id
        }
    }

    /// What it asks, in a few words.
    public var title: String {
        switch self {
        case let .toolCall(_, _, tool, _, agentName, _, _, _, _, _): "\(agentName) wants to run \(tool)"
        case let .patch(_, _, _, targetTitle, summary, _, _, _, _): "\(summary): \(targetTitle)"
        }
    }

    /// The button that says yes, and the one that says no.
    public var yes: ButtonPresentation {
        switch self {
        case let .toolCall(_, _, _, _, _, _, _, _, approve, _): approve
        case let .patch(_, _, _, _, _, _, _, accept, _): accept
        }
    }

    public var no: ButtonPresentation {
        switch self {
        case let .toolCall(_, _, _, _, _, _, _, _, _, deny): deny
        case let .patch(_, _, _, _, _, _, _, _, reject): reject
        }
    }
}

// MARK: - Rules and memory

/// An attention rule, as the Moss page lists it.
public struct RulePresentation: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    public var text: String
    /// "Source", "Person", "Channel", "Kind", "Sender".
    public var scope: String
    public var match: String?
    /// "Hold", "Raise", "Briefing", "Skip", "Include", "Urgent".
    public var effect: String
    public var enabled: Bool
    /// Turns it on or off.
    public var toggle: ButtonPresentation

    public init(id: String, text: String, scope: String, match: String?, effect: String, enabled: Bool, toggle: ButtonPresentation) {
        self.id = id
        self.text = text
        self.scope = scope
        self.match = match
        self.effect = effect
        self.enabled = enabled
        self.toggle = toggle
    }
}

/// A fact the assistant remembers, as the Moss page lists it.
public struct MemoryPresentation: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    public var text: String
    public var active: Bool
    /// "You", "Moss" or "Imported".
    public var source: String
    public var toggle: ButtonPresentation

    public init(id: String, text: String, active: Bool, source: String, toggle: ButtonPresentation) {
        self.id = id
        self.text = text
        self.active = active
        self.source = source
        self.toggle = toggle
    }
}

// MARK: - The tabs

/// What kind of item sits in Needs You, so every row carries an explicit icon and label.
public enum IslandNeedsYouKind: String, Codable, Hashable, Sendable {
    case toolApproval
    case proposedChange
    case suggestedTask
    case waitingSession
    case failedSession
    case urgentTask
    case actionTask

    public var symbol: String {
        switch self {
        case .toolApproval: "hand.raised.fill"
        case .proposedChange: "wand.and.stars"
        case .suggestedTask: "sparkles"
        case .waitingSession: "terminal.fill"
        case .failedSession: "exclamationmark.triangle.fill"
        case .urgentTask: "flame.fill"
        case .actionTask: "checkmark.circle"
        }
    }

    public var label: String {
        switch self {
        case .toolApproval: "Approval"
        case .proposedChange: "Suggestion"
        case .suggestedTask: "Suggested task"
        case .waitingSession: "Waiting session"
        case .failedSession: "Failed session"
        case .urgentTask: "Urgent task"
        case .actionTask: "Task"
        }
    }
}

/// Where tapping a Needs You row navigates: a standard route, an approval detail, or an agent session.
public enum IslandNeedsYouTarget: Codable, Equatable, Sendable {
    case route(TodayRoute)
    case approval(ApprovalPresentation)
    case session(AgentSession)
}

/// One unified row in Needs You: typed icon, title, actionable subtitle, source record path, target and uniform actions.
public struct IslandNeedsYouItem: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    public var kind: IslandNeedsYouKind
    public var recordSymbol: String? = nil
    public var originKind: RecordKind? = nil
    public var flag: Flag? = nil
    public var isUrgent: Bool = false
    public var isSuggested: Bool = false
    public var title: String
    public var subtitle: String
    public var recordPath: String?
    public var projectName: String?
    public var project: ProjectChip?
    public var target: IslandNeedsYouTarget
    public var primaryAction: ButtonPresentation?
    public var secondaryAction: ButtonPresentation?
    public var suggestedChanges: [ApprovalPresentation] = []
    public var originURL: String? = nil
    public var nestedItems: [IslandNeedsYouItem] = []

    public init(
        id: String, kind: IslandNeedsYouKind, recordSymbol: String? = nil, originKind: RecordKind? = nil, flag: Flag? = nil,
        isUrgent: Bool = false, isSuggested: Bool = false, title: String, subtitle: String, recordPath: String? = nil,
        projectName: String? = nil, project: ProjectChip? = nil, target: IslandNeedsYouTarget, primaryAction: ButtonPresentation? = nil,
        secondaryAction: ButtonPresentation? = nil, suggestedChanges: [ApprovalPresentation] = [], originURL: String? = nil,
        nestedItems: [IslandNeedsYouItem] = []
    ) {
        self.id = id
        self.kind = kind
        self.recordSymbol = recordSymbol
        self.originKind = originKind
        self.flag = flag
        self.isUrgent = isUrgent
        self.isSuggested = isSuggested
        self.title = title
        self.subtitle = subtitle
        self.recordPath = recordPath
        self.projectName = projectName
        self.project = project
        self.target = target
        self.primaryAction = primaryAction
        self.secondaryAction = secondaryAction
        self.suggestedChanges = suggestedChanges
        self.originURL = originURL
        self.nestedItems = nestedItems
    }

    public init(from decoder: any Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        id = try values.decode(String.self, forKey: .id)
        kind = try values.decode(IslandNeedsYouKind.self, forKey: .kind)
        recordSymbol = try values.decodeIfPresent(String.self, forKey: .recordSymbol)
        originKind = try values.decodeIfPresent(RecordKind.self, forKey: .originKind)
        flag = try values.decodeIfPresent(Flag.self, forKey: .flag)
        isUrgent = try values.decodeIfPresent(Bool.self, forKey: .isUrgent) ?? false
        isSuggested = try values.decodeIfPresent(Bool.self, forKey: .isSuggested) ?? false
        title = try values.decode(String.self, forKey: .title)
        subtitle = try values.decode(String.self, forKey: .subtitle)
        recordPath = try values.decodeIfPresent(String.self, forKey: .recordPath)
        projectName = try values.decodeIfPresent(String.self, forKey: .projectName)
        project = try values.decodeIfPresent(ProjectChip.self, forKey: .project)
        target = try values.decode(IslandNeedsYouTarget.self, forKey: .target)
        primaryAction = try values.decodeIfPresent(ButtonPresentation.self, forKey: .primaryAction)
        secondaryAction = try values.decodeIfPresent(ButtonPresentation.self, forKey: .secondaryAction)
        suggestedChanges = try values.decodeIfPresent([ApprovalPresentation].self, forKey: .suggestedChanges) ?? []
        originURL = try values.decodeIfPresent(String.self, forKey: .originURL)
        nestedItems = try values.decodeIfPresent([IslandNeedsYouItem].self, forKey: .nestedItems) ?? []
    }
}

/// One overlapping pair of meetings in today's schedule.
public struct IslandCalendarClash: Codable, Equatable, Hashable, Sendable, Identifiable {
    public var id: String
    public var firstID: String
    public var firstTitle: String
    public var secondID: String
    public var secondTitle: String
    public var time: String
    public var start: Date
    public var end: Date

    public init(
        id: String, firstID: String, firstTitle: String, secondID: String, secondTitle: String,
        time: String, start: Date, end: Date
    ) {
        self.id = id
        self.firstID = firstID
        self.firstTitle = firstTitle
        self.secondID = secondID
        self.secondTitle = secondTitle
        self.time = time
        self.start = start
        self.end = end
    }
}

/// Existing conversation or coding thread linked to a task or meeting (Moss, T3 Code, etc.),
/// rendered as a compact nested child row showing its summary or latest reply.
public struct LinkedAgentThread: Codable, Equatable, Hashable, Sendable, Identifiable {
    public enum Provider: String, Codable, Hashable, Sendable {
        case moss, t3, sandbox, workspace, other

        public var symbol: String {
            switch self {
            case .moss: "sparkles"
            case .t3: "terminal"
            case .sandbox: "shippingbox"
            case .workspace: "chevron.left.forwardslash.chevron.right"
            case .other: "bubble.left.and.bubble.right"
            }
        }

        public var label: String {
            switch self {
            case .moss: "Moss"
            case .t3: "T3"
            case .sandbox: "Sandbox"
            case .workspace: "Patch"
            case .other: "Thread"
            }
        }
    }

    public var id: String
    public var provider: Provider
    public var title: String
    public var preview: String?
    public var status: String?
    public var updatedAt: Date?
    public var chatDoor: ChatDoor?
    public var url: String?

    public init(
        id: String, provider: Provider, title: String, preview: String? = nil,
        status: String? = nil, updatedAt: Date? = nil, chatDoor: ChatDoor? = nil, url: String? = nil
    ) {
        self.id = id
        self.provider = provider
        self.title = title
        self.preview = preview
        self.status = status
        self.updatedAt = updatedAt
        self.chatDoor = chatDoor
        self.url = url
    }
}

/// Inline pre/post-meeting context merged from `today/dossier` and `mneme.rxtx.dev/assistant/attachment` records.
public struct MeetingInlineContext: Codable, Equatable, Sendable, Identifiable {
    public var id: String
    public var badge: String?
    public var badgeTone: InlineBadge.Tone = .neutral
    public var summary: String?
    public var links: [ContextAttachment.Link] = []
    public var sections: [ContextAttachment.Section] = []
    public var actions: [ContextAttachment.Action] = []
    public var attachments: [ContextAttachment] = []
    public var dossierID: String?
    public var conversations: [LinkedAgentThread] = []

    public init(
        id: String,
        badge: String? = nil,
        badgeTone: InlineBadge.Tone = .neutral,
        summary: String? = nil,
        links: [ContextAttachment.Link] = [],
        sections: [ContextAttachment.Section] = [],
        actions: [ContextAttachment.Action] = [],
        attachments: [ContextAttachment] = [],
        dossierID: String? = nil,
        conversations: [LinkedAgentThread] = []
    ) {
        self.id = id
        self.badge = badge
        self.badgeTone = badgeTone
        self.summary = summary
        self.links = links
        self.sections = sections
        self.actions = actions
        self.attachments = attachments
        self.dossierID = dossierID
        self.conversations = conversations
    }

    public init(from decoder: any Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        id = try values.decode(String.self, forKey: .id)
        badge = try values.decodeIfPresent(String.self, forKey: .badge)
        badgeTone = try values.decodeIfPresent(InlineBadge.Tone.self, forKey: .badgeTone) ?? .neutral
        summary = try values.decodeIfPresent(String.self, forKey: .summary)
        links = try values.decodeIfPresent([ContextAttachment.Link].self, forKey: .links) ?? []
        sections = try values.decodeIfPresent([ContextAttachment.Section].self, forKey: .sections) ?? []
        actions = try values.decodeIfPresent([ContextAttachment.Action].self, forKey: .actions) ?? []
        attachments = try values.decodeIfPresent([ContextAttachment].self, forKey: .attachments) ?? []
        dossierID = try values.decodeIfPresent(String.self, forKey: .dossierID)
        conversations = try values.decodeIfPresent([LinkedAgentThread].self, forKey: .conversations) ?? []
    }
}

/// Inline task context merged from `today/session`s, `PrepBrief`, `mneme.rxtx.dev/assistant/attachment`s,
/// origin/artifact links, and smart default executable actions.
public struct TaskInlineContext: Codable, Equatable, Sendable, Identifiable {
    public static let mossThreadTitle = "Moss thread"

    /// Only the generic task conversation moves into the thread controls. Keep
    /// specific actions (for example, a prepared reply) with their own prompts.
    public static func isMossThreadAction(_ action: ContextAttachment.Action) -> Bool {
        guard action.kind == .mnemechat, action.id != "work-reply", action.id != "work-evidence" else { return false }
        let label = action.displayLabel
        return label == Self.mossThreadTitle || label == "Ask Moss"
    }

    public var mossThreadAction: ContextAttachment.Action? {
        actions.first(where: Self.isMossThreadAction)
    }

    public var threadOffers: [WorkOffer] {
        offers.filter {
            if case .session = $0.destination { return true }
            return false
        }
    }

    public var t3ThreadTitle: String { sessions.contains(where: \.isT3Session) ? "New T3 thread" : "T3 thread" }

    public var id: String
    public var sessions: [AgentSession] = []
    public var prep: PrepBrief?
    public var attachments: [ContextAttachment] = []
    public var links: [ContextAttachment.Link] = []
    public var sections: [ContextAttachment.Section] = []
    public var actions: [ContextAttachment.Action] = []
    public var summary: String?
    public var badge: String?
    public var delivery: WorkDelivery?
    public var offers: [WorkOffer] = []
    public var evidenceTarget: EvidenceTarget?
    public var evidenceFiles: [EvidenceFile] = []
    public var evidenceStatus: EvidenceStatus?
    /// Only pull requests with a current open state and a direct task link.
    public var openPullRequests: [ContextAttachment.Link] = []
    public var review: TaskReview?
    public var reviewState: ReviewState?
    public var deploymentDecisions: [DeploymentDecision] = []
    public var agentBrief: String?
    public var conversations: [LinkedAgentThread] = []

    public init(
        id: String,
        sessions: [AgentSession] = [],
        prep: PrepBrief? = nil,
        attachments: [ContextAttachment] = [],
        links: [ContextAttachment.Link] = [],
        sections: [ContextAttachment.Section] = [],
        actions: [ContextAttachment.Action] = [],
        summary: String? = nil,
        badge: String? = nil,
        agentBrief: String? = nil,
        conversations: [LinkedAgentThread] = []
    ) {
        self.id = id
        self.sessions = sessions
        self.prep = prep
        self.attachments = attachments
        self.links = links
        self.sections = sections
        self.actions = actions
        self.summary = summary
        self.badge = badge
        self.agentBrief = agentBrief
        self.conversations = conversations
    }

    public init(from decoder: any Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        id = try values.decode(String.self, forKey: .id)
        sessions = try values.decodeIfPresent([AgentSession].self, forKey: .sessions) ?? []
        prep = try values.decodeIfPresent(PrepBrief.self, forKey: .prep)
        attachments = try values.decodeIfPresent([ContextAttachment].self, forKey: .attachments) ?? []
        links = try values.decodeIfPresent([ContextAttachment.Link].self, forKey: .links) ?? []
        sections = try values.decodeIfPresent([ContextAttachment.Section].self, forKey: .sections) ?? []
        actions = try values.decodeIfPresent([ContextAttachment.Action].self, forKey: .actions) ?? []
        summary = try values.decodeIfPresent(String.self, forKey: .summary)
        badge = try values.decodeIfPresent(String.self, forKey: .badge)
        delivery = try values.decodeIfPresent(WorkDelivery.self, forKey: .delivery)
        offers = try values.decodeIfPresent([WorkOffer].self, forKey: .offers) ?? []
        openPullRequests = try values.decodeIfPresent([ContextAttachment.Link].self, forKey: .openPullRequests) ?? []
        review = try values.decodeIfPresent(TaskReview.self, forKey: .review)
        evidenceTarget = try values.decodeIfPresent(EvidenceTarget.self, forKey: .evidenceTarget)
        evidenceFiles = try values.decodeIfPresent([EvidenceFile].self, forKey: .evidenceFiles) ?? []
        evidenceStatus = try values.decodeIfPresent(EvidenceStatus.self, forKey: .evidenceStatus)
        reviewState = try values.decodeIfPresent(ReviewState.self, forKey: .reviewState)
        deploymentDecisions = try values.decodeIfPresent([DeploymentDecision].self, forKey: .deploymentDecisions) ?? []
        agentBrief = try values.decodeIfPresent(String.self, forKey: .agentBrief)
        conversations = try values.decodeIfPresent([LinkedAgentThread].self, forKey: .conversations) ?? []
    }
}

/// The Now tab: what needs the owner, the next things to do, and the day.
public struct IslandNowPresentation: Codable, Equatable, Sendable {
    /// Unified rows for the single-list Needs You section.
    public var needsYou: [IslandNeedsYouItem] = []
    /// Tool calls and proposed record changes that wait for a yes or no, the oldest first.
    public var approvals: [ApprovalPresentation] = []
    /// Agent sessions that block on the owner (`waiting`, or unseen `failed`).
    public var sessions: [AgentSession] = []
    /// Agent sessions currently running (`state == .running`, unsettled).
    public var runningSessions: [AgentSession] = []
    /// Background agent runs currently waiting or writing.
    public var runningRuns: [AgentRunPresentation] = []
    /// Open tasks marked urgent.
    public var urgentTasks: [OpenTasksPage.Row] = []
    /// The first of what Next says to work on.
    public var topNext: [NextRow] = []
    /// The day in time order: meetings, routines and the line that says now.
    public var timeline: [PaneItem] = []
    /// Overlapping pairs of today's meetings.
    public var calendarClashes: [IslandCalendarClash] = []
    /// Emergent unfiled fires brief (`projectBrief` with `id == "emergent"`), deprecated on Now (surfaced in Updates).
    public var emergentBrief: ProjectBrief? = nil
    /// Upcoming scheduled actions across the workspace (`core/scheduledaction`).
    public var upcomingScheduledActions: [ScheduledActionItem] = []
    /// Queued/waiting/running contextual attachments in the automation queue.
    public var queuedAttachments: [ContextAttachment] = []
    /// Day-level digest / Morning brief attachments (`phase == .digest`, `target == nil`) for today.
    public var dayBriefs: [ContextAttachment] = []
    /// Total suggested (`proposed`) tasks currently waiting across Today & Tasks.
    public var totalSuggestedCount: Int = 0

    public init() {}

    public init(from decoder: any Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        needsYou = try values.decodeIfPresent([IslandNeedsYouItem].self, forKey: .needsYou) ?? []
        approvals = try values.decodeIfPresent([ApprovalPresentation].self, forKey: .approvals) ?? []
        sessions = try values.decodeIfPresent([AgentSession].self, forKey: .sessions) ?? []
        runningSessions = try values.decodeIfPresent([AgentSession].self, forKey: .runningSessions) ?? []
        runningRuns = try values.decodeIfPresent([AgentRunPresentation].self, forKey: .runningRuns) ?? []
        urgentTasks = try values.decodeIfPresent([OpenTasksPage.Row].self, forKey: .urgentTasks) ?? []
        topNext = try values.decodeIfPresent([NextRow].self, forKey: .topNext) ?? []
        timeline = try values.decodeIfPresent([PaneItem].self, forKey: .timeline) ?? []
        calendarClashes = try values.decodeIfPresent([IslandCalendarClash].self, forKey: .calendarClashes) ?? []
        emergentBrief = try values.decodeIfPresent(ProjectBrief.self, forKey: .emergentBrief)
        upcomingScheduledActions = try values.decodeIfPresent([ScheduledActionItem].self, forKey: .upcomingScheduledActions) ?? []
        queuedAttachments = try values.decodeIfPresent([ContextAttachment].self, forKey: .queuedAttachments) ?? []
        dayBriefs = try values.decodeIfPresent([ContextAttachment].self, forKey: .dayBriefs) ?? []
        totalSuggestedCount = try values.decodeIfPresent(Int.self, forKey: .totalSuggestedCount) ?? 0
    }
}

/// The Moss page: what waits for a decision, what agents are doing, and what
/// the assistant holds as rules and memory. External coding sessions live on
/// `IslandPresentation.sessions`, and `pendingCount` counts pending Moss
/// approvals only.
public struct IslandMossPresentation: Codable, Equatable, Sendable {
    /// What needs the owner's answer from Moss (pending approvals & suggested changes).
    public var pendingCount = 0
    public var approvals: [ApprovalPresentation] = []
    public var runs: [AgentRunPresentation] = []
    /// Deprecated: external coding sessions live on `IslandPresentation.sessions`.
    public var sessions: [AgentSession] = []
    public var rules: [RulePresentation] = []
    public var memories: [MemoryPresentation] = []

    public init() {}

    public init(from decoder: any Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        pendingCount = try values.decodeIfPresent(Int.self, forKey: .pendingCount) ?? 0
        approvals = try values.decodeIfPresent([ApprovalPresentation].self, forKey: .approvals) ?? []
        runs = try values.decodeIfPresent([AgentRunPresentation].self, forKey: .runs) ?? []
        sessions = try values.decodeIfPresent([AgentSession].self, forKey: .sessions) ?? []
        rules = try values.decodeIfPresent([RulePresentation].self, forKey: .rules) ?? []
        memories = try values.decodeIfPresent([MemoryPresentation].self, forKey: .memories) ?? []
    }
}

/// One thing the command palette (⌘K) can jump to.
public struct IslandCommandItem: Codable, Equatable, Hashable, Sendable, Identifiable {
    public enum Kind: String, Codable, Hashable, Sendable {
        case task, meeting, project, update, approval, session
    }

    public var id: String
    public var kind: Kind
    public var title: String
    public var subtitle: String?
    /// The page it opens in the app.
    public var route: TodayRoute?
    /// The address it opens outside the app.
    public var url: String?
    public var projectID: String?

    public init(
        id: String, kind: Kind, title: String, subtitle: String? = nil, route: TodayRoute? = nil, url: String? = nil, projectID: String? = nil
    ) {
        self.id = id
        self.kind = kind
        self.title = title
        self.subtitle = subtitle
        self.route = route
        self.url = url
        self.projectID = projectID
    }
}

/// Everything the island draws beside the day's own pane: its Now tab, the
/// Tasks and Updates tabs' projects and feed, the Moss page and the command
/// palette's items.
public struct IslandPresentation: Codable, Equatable, Sendable {
    public var now = IslandNowPresentation()
    public var moss = IslandMossPresentation()
    /// The Updates feed, by project and in time order.
    public var updates = IslandUpdateFeed()
    /// The projects, with their counts said for each tab.
    public var taskProjects: [IslandProjectOption] = []
    public var updateProjects: [IslandProjectOption] = []
    /// Active projects in nested DFS tree order (followed by Unlinked and closed projects).
    public var projectTree: [IslandProjectOption] = []
    /// Active projects with updates or flags in nested DFS tree order (followed by Unlinked and closed projects with updates).
    public var updateProjectTree: [IslandProjectOption] = []
    /// Every active project in nested DFS tree order, including projects with no open tasks yet.
    public var activeProjectTree: [IslandProjectOption] = []
    /// What ⌘K searches and jumps to.
    public var commands: [IslandCommandItem] = []
    /// The ids of what the page of every open task lists, the open tasks and
    /// the suggested ones, which can still be finished whatever tab ticks it.
    public var openTaskIDs: [String] = []
    /// The ids of every suggested (`proposed`) task the owner has not
    /// answered, which can still be finished too: also one they put off and
    /// one the assistant would drop, so it is no count of what waits.
    public var proposedTaskIDs: [String] = []
    /// Every unsettled external coding session (`today/session`), newest active first.
    public var sessions: [AgentSession] = []
    /// Resolved project chip for each agent session (`session.id` -> `ProjectChip`).
    public var sessionProjects: [String: ProjectChip] = [:]
    /// Held open tasks linked to each agent session (`session.id` -> `[TaskLine]`).
    public var sessionTasks: [String: [TaskLine]] = [:]
    /// All active `tasks/list` projects in tree order, for linking sessions & records.
    public var activeProjects: [ProjectChip] = []
    /// Whether `today/session` accepts an explicit `list` reference.
    public var canSetSessionProject = false
    /// Pending proposed changes grouped by target task ID (`task.id` -> `[ApprovalPresentation]`).
    public var taskSuggestions: [String: [ApprovalPresentation]] = [:]
    /// Pending scheduled actions grouped by target task ID (`task.id` -> `[ScheduledActionItem]`).
    public var scheduledActionsByTask: [String: [ScheduledActionItem]] = [:]
    /// Living project briefs keyed by brief ID (`list.id` or `"emergent"`).
    public var projectBriefs: [String: ProjectBrief] = [:]
    /// Inline meeting contexts keyed by meeting ID.
    public var meetingContexts: [String: MeetingInlineContext] = [:]
    /// Inline task contexts keyed by task ID.
    public var taskContexts: [String: TaskInlineContext] = [:]
    /// All decoded contextual attachments (`mneme.rxtx.dev/assistant/attachment`).
    public var attachments: [ContextAttachment] = []
    /// All automation playbooks (`mneme.rxtx.dev/assistant/playbook`).
    public var playbooks: [Playbook] = []
    /// Whether `~/t3/start` is available on the server.
    public var canStartT3 = false
    /// Whether `~/t3/send` is available on the server.
    public var canSendT3 = false
    /// Precomputed Tasks tab page (avoids main-thread recomputation during SwiftUI body evaluation).
    public var tasksPage: OpenTasksPage? = nil
    /// Precomputed Updates tab page (avoids main-thread recomputation during SwiftUI body evaluation).
    public var updatesPage: UpdatesPage? = nil
    /// Precomputed open/running waiting task IDs (avoids building `NotWithYouPage` on the main thread).
    public var waitingTaskIDs: Set<String> = []
    /// Whether any active project has a pending priority suggestion (avoids building `PrioritiesPage` on the main thread).
    public var hasPrioritySuggestions = false
    /// True until the initial repository read completes.
    public var isLoading = false
    /// True while initial records, discovery, or windows are still being read from the server.
    public var isSyncing = false

    public init() {}

    public init(from decoder: any Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        now = try values.decodeIfPresent(IslandNowPresentation.self, forKey: .now) ?? IslandNowPresentation()
        moss = try values.decodeIfPresent(IslandMossPresentation.self, forKey: .moss) ?? IslandMossPresentation()
        updates = try values.decodeIfPresent(IslandUpdateFeed.self, forKey: .updates) ?? IslandUpdateFeed()
        taskProjects = try values.decodeIfPresent([IslandProjectOption].self, forKey: .taskProjects) ?? []
        updateProjects = try values.decodeIfPresent([IslandProjectOption].self, forKey: .updateProjects) ?? []
        projectTree = try values.decodeIfPresent([IslandProjectOption].self, forKey: .projectTree) ?? []
        updateProjectTree = try values.decodeIfPresent([IslandProjectOption].self, forKey: .updateProjectTree) ?? []
        activeProjectTree = try values.decodeIfPresent([IslandProjectOption].self, forKey: .activeProjectTree) ?? []
        commands = try values.decodeIfPresent([IslandCommandItem].self, forKey: .commands) ?? []
        openTaskIDs = try values.decodeIfPresent([String].self, forKey: .openTaskIDs) ?? []
        proposedTaskIDs = try values.decodeIfPresent([String].self, forKey: .proposedTaskIDs) ?? []
        sessions = try values.decodeIfPresent([AgentSession].self, forKey: .sessions) ?? []
        sessionProjects = try values.decodeIfPresent([String: ProjectChip].self, forKey: .sessionProjects) ?? [:]
        sessionTasks = try values.decodeIfPresent([String: [TaskLine]].self, forKey: .sessionTasks) ?? [:]
        activeProjects = try values.decodeIfPresent([ProjectChip].self, forKey: .activeProjects) ?? []
        canSetSessionProject = try values.decodeIfPresent(Bool.self, forKey: .canSetSessionProject) ?? false
        taskSuggestions = try values.decodeIfPresent([String: [ApprovalPresentation]].self, forKey: .taskSuggestions) ?? [:]
        scheduledActionsByTask = try values.decodeIfPresent([String: [ScheduledActionItem]].self, forKey: .scheduledActionsByTask) ?? [:]
        projectBriefs = try values.decodeIfPresent([String: ProjectBrief].self, forKey: .projectBriefs) ?? [:]
        meetingContexts = try values.decodeIfPresent([String: MeetingInlineContext].self, forKey: .meetingContexts) ?? [:]
        taskContexts = try values.decodeIfPresent([String: TaskInlineContext].self, forKey: .taskContexts) ?? [:]
        attachments = try values.decodeIfPresent([ContextAttachment].self, forKey: .attachments) ?? []
        playbooks = try values.decodeIfPresent([Playbook].self, forKey: .playbooks) ?? []
        canStartT3 = try values.decodeIfPresent(Bool.self, forKey: .canStartT3) ?? false
        canSendT3 = try values.decodeIfPresent(Bool.self, forKey: .canSendT3) ?? false
        tasksPage = try values.decodeIfPresent(OpenTasksPage.self, forKey: .tasksPage)
        updatesPage = try values.decodeIfPresent(UpdatesPage.self, forKey: .updatesPage)
        waitingTaskIDs = try values.decodeIfPresent(Set<String>.self, forKey: .waitingTaskIDs) ?? []
        hasPrioritySuggestions = try values.decodeIfPresent(Bool.self, forKey: .hasPrioritySuggestions) ?? false
        isLoading = try values.decodeIfPresent(Bool.self, forKey: .isLoading) ?? false
        isSyncing = try values.decodeIfPresent(Bool.self, forKey: .isSyncing) ?? false
    }

    /// The projects for a tab.
    public func projects(for tab: IslandProjectTab) -> [IslandProjectOption] { tab == .tasks ? taskProjects : updateProjects }
}
