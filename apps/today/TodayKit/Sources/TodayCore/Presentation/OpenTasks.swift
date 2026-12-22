import Foundation

/// Work horizon bucket for grouping and scannable urgency badges.
public enum Horizon: String, Codable, CaseIterable, Hashable, Sendable {
    case today
    case thisWeek
    case later

    public var title: String {
        switch self {
        case .today: "Today"
        case .thisWeek: "This week"
        case .later: "Later"
        }
    }

    public var sortOrder: Int {
        switch self {
        case .today: 0
        case .thisWeek: 1
        case .later: 2
        }
    }
}

/// Compact inline cue badge rendered beside a task row (PR checks, T3 session host/state,
/// scheduled actions, or Slack reply status).
public struct InlineBadge: Codable, Equatable, Hashable, Sendable, Identifiable {
    public enum Kind: String, Codable, Hashable, Sendable {
        case pr
        case session
        case scheduled
        case slack
        case info
    }

    public enum Tone: String, Codable, Hashable, Sendable {
        case neutral
        case ok
        case warning
        case attention
    }

    public var id: String
    public var kind: Kind
    public var label: String
    public var detail: String?
    public var tone: Tone
    public var url: String?

    public init(id: String, kind: Kind, label: String, detail: String? = nil, tone: Tone = .neutral, url: String? = nil) {
        self.id = id
        self.kind = kind
        self.label = label
        self.detail = detail
        self.tone = tone
        self.url = url
    }
}

/// Every open task, as a page: grouped by project, the flagged projects
/// first in flag order, then the others by name, then what is on no
/// project, then the closed projects that still hold one. A project's
/// suggested tasks that wait for an answer stand after its open ones, each
/// a task's row with the assistant's mark; what the assistant would drop
/// is on the suggested tasks' page alone. Narrowed as every page is: a
/// filter that opens in place as one list, and a field that narrows the
/// tasks as it is typed in. What is typed is the view's, and
/// `shown(typed:)` answers it. Over its field stand the ways to the two
/// lists the day does not draw (`lines`): what is not with the owner now,
/// and the suggested tasks.
public struct OpenTasksPage: Codable, Equatable, Sendable {
    /// One open task, or one suggested: its tick, its name, and one line
    /// of why or when, where there is either. A tap on its words opens its
    /// page.
    public struct Row: Codable, Equatable, Hashable, Sendable, Identifiable {
        /// The task's id.
        public var id: String
        public var title: String
        /// Why it matters now, in the words Next says it in ("Was due Mon 30
        /// Nov"), else when it comes ("Due Thu 3 Dec", "Comes back Thu 3
        /// Dec"), else nothing.
        public var line: String?
        /// The task it is a step of, where that task is closed and the
        /// step stands by itself: "In Renew the passport".
        public var context: String?
        /// The urgent pill, on something marked urgent.
        public var pill: Pill?
        public var stripe: Stripe
        /// Empty: it finishes the task, after the countdown every tick has.
        /// A suggested task's answers it "Done".
        public var tick: ButtonPresentation
        public var opens: TodayRoute
        /// It is a suggested task: the assistant's mark leads its line,
        /// where a task's has none.
        public var suggested: Bool
        /// A suggested task the owner put off to a time that has not come:
        /// it is listed, and is not asked about before then.
        public var putOff: Bool
        /// A suggested task that waits for an answer now, which is what a
        /// count or a list of suggestions holds.
        public var asked: Bool { suggested && !putOff }
        /// What a long press on it offers, as a row of the day's does
        /// (`Row.menu`).
        public var menu: [ButtonPresentation]
        /// Classified origin record kind (GitHub PR, Slack, Email, Linear, etc.).
        public var closure: TaskClosureProposal?
        public var originKind: RecordKind? = nil
        /// Short details preview shown when expanded inline.
        public var details: String? = nil
        /// External source links for this task.
        public var links: [SourceLink] = []
        /// Related records (source record, sub-steps) shown when expanded inline.
        public var related: [RelatedRecord] = []
        /// Contextual action buttons for this task.
        public var actions: [RecordAction] = []
        /// Open subtasks attached directly to this row for inline expansion.
        public var steps: [OpenTasksPage.Row] = []
        /// Inline task nesting disclosure metadata (`key: "task:<id>"`, `under: [...]`).
        public var nesting: Nesting = .none
        /// Horizon classification (`today | thisWeek | later`).
        public var horizon: Horizon? = nil
        /// Inline badges (PR state, T3 session, scheduled action, Slack cue).
        public var badges: [InlineBadge] = []

        public init(
            id: String, title: String, line: String? = nil, context: String? = nil, pill: Pill? = nil, stripe: Stripe = .none,
            tick: ButtonPresentation, suggested: Bool = false, putOff: Bool = false, closure: TaskClosureProposal? = nil,
            menu: [ButtonPresentation] = [], originKind: RecordKind? = nil,
            details: String? = nil, links: [SourceLink] = [], related: [RelatedRecord] = [], actions: [RecordAction] = [],
            steps: [OpenTasksPage.Row] = [], nesting: Nesting = .none, horizon: Horizon? = nil, badges: [InlineBadge] = []
        ) {
            self.id = id
            self.title = title
            self.line = line
            self.context = context
            self.pill = pill
            self.stripe = stripe
            self.tick = tick
            opens = .task(id)
            self.suggested = suggested
            self.putOff = putOff
            self.closure = closure
            self.menu = menu
            self.originKind = originKind
            self.details = details
            self.links = links
            self.related = related
            self.actions = actions
            self.steps = steps
            self.nesting = nesting
            self.horizon = horizon
            self.badges = badges
        }

        public init(from decoder: any Decoder) throws {
            let values = try decoder.container(keyedBy: CodingKeys.self)
            id = try values.decode(String.self, forKey: .id)
            title = try values.decode(String.self, forKey: .title)
            line = try values.decodeIfPresent(String.self, forKey: .line)
            context = try values.decodeIfPresent(String.self, forKey: .context)
            pill = try values.decodeIfPresent(Pill.self, forKey: .pill)
            stripe = try values.decodeIfPresent(Stripe.self, forKey: .stripe) ?? .none
            tick = try values.decode(ButtonPresentation.self, forKey: .tick)
            opens = try values.decodeIfPresent(TodayRoute.self, forKey: .opens) ?? .task(id)
            suggested = try values.decodeIfPresent(Bool.self, forKey: .suggested) ?? false
            putOff = try values.decodeIfPresent(Bool.self, forKey: .putOff) ?? false
            closure = try values.decodeIfPresent(TaskClosureProposal.self, forKey: .closure)
            menu = try values.decodeIfPresent([ButtonPresentation].self, forKey: .menu) ?? []
            originKind = try values.decodeIfPresent(RecordKind.self, forKey: .originKind)
            details = try values.decodeIfPresent(String.self, forKey: .details)
            links = try values.decodeIfPresent([SourceLink].self, forKey: .links) ?? []
            related = try values.decodeIfPresent([RelatedRecord].self, forKey: .related) ?? []
            actions = try values.decodeIfPresent([RecordAction].self, forKey: .actions) ?? []
            steps = try values.decodeIfPresent([OpenTasksPage.Row].self, forKey: .steps) ?? []
            nesting = try values.decodeIfPresent(Nesting.self, forKey: .nesting) ?? .none
            horizon = try values.decodeIfPresent(Horizon.self, forKey: .horizon)
            badges = try values.decodeIfPresent([InlineBadge].self, forKey: .badges) ?? []
        }

        /// What a suggested (`proposed`) task's row ends with: the way to
        /// dismiss it, and the tick every task has. It is not accepted
        /// first: a suggestion can be done as it stands.
        public static func suggestedButtons(taskID: String, title: String) -> (dismiss: ButtonPresentation, done: ButtonPresentation) {
            (
                dismiss: ButtonPresentation(
                    "Won't do", iconOnly: true, role: .quiet, command: .row(task: taskID, .wontDo),
                    said: DayEngine.said("Won't do", of: title)),
                done: ButtonPresentation(
                    "Done", glyph: .done, iconOnly: true, role: .secondary, command: .done(taskID), said: DayEngine.said("Done", of: title))
            )
        }
    }

    /// One project's open tasks under its head, which opens the project.
    public struct Group: Codable, Equatable, Hashable, Sendable, Identifiable {
        /// The list's id, or `none`.
        public var id: String
        public var tile: Tile?
        /// The project with the projects it is inside: "Home › Kitchen
        /// renovation". "On no project" for the tasks with none.
        public var name: String
        /// Project name without ancestor prefix ("Security"), when available.
        public var shortName: String? = nil
        /// Muted parent breadcrumb excluding self ("Reflection › Platform"), when nested.
        public var path: String? = nil
        public var stripe: Stripe
        /// "Closed", on a project that is closed and still holds open tasks.
        public var pill: Pill?
        public var opens: TodayRoute?
        public var rows: [Row]
        /// Nested project tree metadata & Chief of Staff brief snapshot.
        public var parentID: String? = nil
        public var depth: Int = 0
        public var briefSummary: String? = nil
        public var stateBand: String? = nil
        public var stateWord: String? = nil
        public var openPRCount: Int = 0
        public var sessionCount: Int = 0
        public var todayCount: Int = 0

        public init(
            id: String, tile: Tile?, name: String, shortName: String? = nil, path: String? = nil,
            stripe: Stripe = .none, pill: Pill? = nil, opens: TodayRoute? = nil, rows: [Row],
            parentID: String? = nil, depth: Int = 0, briefSummary: String? = nil, stateBand: String? = nil, stateWord: String? = nil,
            openPRCount: Int = 0, sessionCount: Int = 0, todayCount: Int = 0
        ) {
            self.id = id
            self.tile = tile
            self.name = name
            self.shortName = shortName
            self.path = path
            self.stripe = stripe
            self.pill = pill
            self.opens = opens
            self.rows = rows
            self.parentID = parentID
            self.depth = depth
            self.briefSummary = briefSummary
            self.stateBand = stateBand
            self.stateWord = stateWord
            self.openPRCount = openPRCount
            self.sessionCount = sessionCount
            self.todayCount = todayCount
        }

        public init(from decoder: any Decoder) throws {
            let values = try decoder.container(keyedBy: CodingKeys.self)
            id = try values.decode(String.self, forKey: .id)
            tile = try values.decodeIfPresent(Tile.self, forKey: .tile)
            name = try values.decode(String.self, forKey: .name)
            shortName = try values.decodeIfPresent(String.self, forKey: .shortName)
            path = try values.decodeIfPresent(String.self, forKey: .path)
            stripe = try values.decodeIfPresent(Stripe.self, forKey: .stripe) ?? .none
            pill = try values.decodeIfPresent(Pill.self, forKey: .pill)
            opens = try values.decodeIfPresent(TodayRoute.self, forKey: .opens)
            rows = try values.decodeIfPresent([Row].self, forKey: .rows) ?? []
            parentID = try values.decodeIfPresent(String.self, forKey: .parentID)
            depth = try values.decodeIfPresent(Int.self, forKey: .depth) ?? 0
            briefSummary = try values.decodeIfPresent(String.self, forKey: .briefSummary)
            stateBand = try values.decodeIfPresent(String.self, forKey: .stateBand)
            stateWord = try values.decodeIfPresent(String.self, forKey: .stateWord)
            openPRCount = try values.decodeIfPresent(Int.self, forKey: .openPRCount) ?? 0
            sessionCount = try values.decodeIfPresent(Int.self, forKey: .sessionCount) ?? 0
            todayCount = try values.decodeIfPresent(Int.self, forKey: .todayCount) ?? 0
        }
    }

    /// "All open tasks".
    public var title: String
    /// The page's first lines, over its field, each a line that stands
    /// for a page of its own and opens it: "Not with you now, 2" (what
    /// the owner waits on someone for, and what a session has) and
    /// "Suggested tasks, 4" (the ones to answer; "Moss would drop 3
    /// suggestions" where only such wait). In that order, each only where
    /// it has something. They stood under Next in the day: the day draws
    /// neither, and the door on Next's head leads here.
    public var lines: [DayLine]
    /// "Show": All, Someone is waiting, Suggested, Flagged projects, No
    /// project, Closed projects, each with how many it lists. It opens in
    /// place, and a choice takes effect at once.
    public var filter: Door
    /// The field that narrows the tasks as it is typed in.
    public var search: SearchField
    /// The groups the filter lists, in their order.
    public var groups: [Group]
    /// Every open task in its group, whatever the filter: what the search
    /// looks through.
    public var everything: [Group]
    /// Said in place of the groups when the filter lists none: "No task
    /// is open.", "No open task has someone waiting."
    public var empty: String?

    public init(
        title: String = "All open tasks", lines: [DayLine] = [], filter: Door,
        search: SearchField = SearchField(placeholder: "Search open tasks", none: "No open task matches."), groups: [Group],
        everything: [Group]? = nil, empty: String? = nil
    ) {
        self.title = title
        self.lines = lines
        self.filter = filter
        self.search = search
        self.groups = groups
        self.everything = everything ?? groups
        self.empty = empty
    }

    /// The groups drawn for what is typed in the search field: the
    /// filter's own while nothing is typed, else, of every open task
    /// whatever the filter, the rows whose name holds each word typed, and
    /// every row of a project whose own name holds them. A group left with
    /// no row is not drawn.
    public func shown(typed: String) -> [Group] {
        let typed = typed.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !typed.isEmpty else { return groups }
        return everything.compactMap { group in
            if group.id != Self.noProject, SearchField.matches(group.name, typed: typed) { return group }
            var kept = group
            kept.rows = group.rows.filter { row in
                SearchField.matches(row.title, typed: typed)
                    || row.steps.contains { SearchField.matches($0.title, typed: typed) }
            }
            return kept.rows.isEmpty ? nil : kept
        }
    }

    /// The id of the group of tasks on no project.
    public static let noProject = "none"
}
