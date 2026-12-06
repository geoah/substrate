import Foundation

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

        public init(
            id: String, title: String, line: String? = nil, context: String? = nil, pill: Pill? = nil, stripe: Stripe = .none,
            tick: ButtonPresentation, suggested: Bool = false, closure: TaskClosureProposal? = nil, menu: [ButtonPresentation] = [],
            originKind: RecordKind? = nil,
            details: String? = nil, links: [SourceLink] = [], related: [RelatedRecord] = [], actions: [RecordAction] = []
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
            self.closure = closure
            self.menu = menu
            self.originKind = originKind
            self.details = details
            self.links = links
            self.related = related
            self.actions = actions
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
        public var stripe: Stripe
        /// "Closed", on a project that is closed and still holds open tasks.
        public var pill: Pill?
        public var opens: TodayRoute?
        public var rows: [Row]

        public init(id: String, tile: Tile?, name: String, stripe: Stripe = .none, pill: Pill? = nil, opens: TodayRoute? = nil, rows: [Row]) {
            self.id = id
            self.tile = tile
            self.name = name
            self.stripe = stripe
            self.pill = pill
            self.opens = opens
            self.rows = rows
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
            kept.rows = group.rows.filter { SearchField.matches($0.title, typed: typed) }
            return kept.rows.isEmpty ? nil : kept
        }
    }

    /// The id of the group of tasks on no project.
    public static let noProject = "none"
}
