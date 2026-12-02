import Foundation

/// Every open task, as a page: grouped by project, the flagged projects
/// first in flag order, then the others by name, then what is on no
/// project, then the closed projects that still hold one. A filter opens in
/// place as one list, and a field over the groups narrows them as it is
/// typed in: what is typed is the view's, and `shown(matching:)` answers it.
public struct OpenTasksPage: Codable, Equatable, Sendable {
    /// One open task: its tick, its name, and one line of why or when,
    /// where there is either. A tap on its words opens its page.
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
        public var tick: ButtonPresentation
        public var opens: TodayRoute

        public init(
            id: String, title: String, line: String? = nil, context: String? = nil, pill: Pill? = nil, stripe: Stripe = .none, tick: ButtonPresentation
        ) {
            self.id = id
            self.title = title
            self.line = line
            self.context = context
            self.pill = pill
            self.stripe = stripe
            self.tick = tick
            opens = .task(id)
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
    /// The filter, as a line that opens its list in place: "Showing", what
    /// is shown and how many ("All, 80"), and its options, one of them
    /// selected. A choice takes effect at once.
    public var filter: Door
    /// "Search open tasks": the field's words while it is empty.
    public var search: String
    /// "Clear": what the button that empties the field is called.
    public var clear: String
    /// The groups the filter leaves, in their order.
    public var groups: [Group]
    /// Said in place of the groups when the filter leaves none: "No task
    /// is open.", "No open task has someone waiting."
    public var empty: String?
    /// Said in place of the groups when what is typed matches none.
    public var noMatch: String

    public init(
        title: String = "All open tasks", filter: Door, search: String = "Search open tasks", clear: String = "Clear", groups: [Group],
        empty: String? = nil, noMatch: String = "No open task matches."
    ) {
        self.title = title
        self.filter = filter
        self.search = search
        self.clear = clear
        self.groups = groups
        self.empty = empty
        self.noMatch = noMatch
    }

    /// The groups as they are drawn while `typed` stands in the field: the
    /// rows whose name holds every word typed, in any order and whatever
    /// its case or accents, and every row of a project whose own name
    /// holds them. A group left with no row is not drawn. Nothing typed
    /// leaves them as they are.
    public func shown(matching typed: String) -> [Group] {
        let words = typed.split(whereSeparator: \.isWhitespace).map(String.init)
        guard !words.isEmpty else { return groups }
        func holds(_ text: String) -> Bool {
            words.allSatisfy { text.range(of: $0, options: [.caseInsensitive, .diacriticInsensitive]) != nil }
        }
        return groups.compactMap { group in
            if group.id != Self.noProject, holds(group.name) { return group }
            var kept = group
            kept.rows = group.rows.filter { holds($0.title) }
            return kept.rows.isEmpty ? nil : kept
        }
    }

    /// The id of the group of tasks on no project.
    public static let noProject = "none"
}
