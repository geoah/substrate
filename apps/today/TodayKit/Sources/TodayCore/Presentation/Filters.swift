import Foundation

// What a page's list is narrowed to, and what is saved from a page of
// answers. A filter is a choice like any other: one line that says what is
// shown (a `Door`), which opens in place to one list of round rows, each
// with how many it holds. Choosing writes nothing: the device keeps the
// choice while the app is open, and the suggested tasks' for one visit of
// their page.

/// Which projects the list of projects shows.
public enum ProjectsFilter: String, Codable, Hashable, Sendable, CaseIterable {
    /// The ones with something pressing: something urgent, something due
    /// or overdue, or someone waiting.
    case needs
    /// The ones with a task open.
    case open
    /// The ones the owner flagged, wherever they stand in the tree.
    case flagged
    /// Every open project, as a tree.
    case all
    /// The closed ones that still hold open tasks or suggestions.
    case closed

    /// The option's name.
    public var name: String {
        switch self {
        case .needs: "Needs you"
        case .open: "With open tasks"
        case .flagged: "Flagged"
        case .all: "All"
        case .closed: "Closed with open work"
        }
    }
}

/// Which of a project's tasks its page lists.
public enum TasksFilter: String, Codable, Hashable, Sendable, CaseIterable {
    case open, done, all

    /// The option's name.
    public var name: String {
        switch self {
        case .open: "Open"
        case .done: "Done"
        case .all: "All"
        }
    }
}

/// Which open tasks the page of all of them lists.
public enum OpenTasksFilter: String, Codable, Hashable, Sendable, CaseIterable {
    /// Every open task, and every suggested one that waits for an answer.
    case all
    /// The ones a check found someone waiting on the owner for.
    case waiting
    /// The suggested tasks alone.
    case suggested
    /// The ones on a project the owner flagged.
    case flagged
    /// The ones on no project.
    case none
    /// The ones on a project that is closed.
    case closed

    /// The option's name.
    public var name: String {
        switch self {
        case .all: "All"
        case .waiting: "Someone is waiting"
        case .suggested: "Suggested"
        case .flagged: "Flagged projects"
        case .none: "No project"
        case .closed: "Closed projects"
        }
    }
}

/// One choice of a filter, as its row sends it.
public enum PageFilter: Codable, Hashable, Sendable {
    /// The suggested tasks of one project: a list's id, `none` for what is
    /// on no project, nil for all of them. Chosen on their page.
    case suggested(project: String?)
    /// The suggested tasks of one project, as that project's page asks for
    /// them in opening their page: narrowed to it for the visit that
    /// follows.
    case suggestedFrom(project: String)
    case projects(ProjectsFilter)
    /// A project's tasks, by the list's id.
    case tasks(project: String, TasksFilter)
    case openTasks(OpenTasksFilter)
}

/// The filters as the device holds them while the app is open. A filter
/// nobody chose is its page's first: every suggestion, the projects that
/// need the owner, a project's open tasks, every open task.
public struct Filters: Codable, Equatable, Sendable {
    /// The project the suggested tasks are narrowed to: a list's id, or
    /// `none` for what is on no project. It lasts one visit: each time
    /// their page comes onto the screen it lists every project again, so
    /// what the day counts is what the page opens on. The one visit a
    /// project's page opens is narrowed to that project (`arriving`).
    public var suggested: String?
    /// A project's page narrowed the suggested tasks and is opening their
    /// page: its arrival keeps the narrowing.
    public var arriving = false
    public var projects: ProjectsFilter?
    /// By the list's id.
    public var tasks: [String: TasksFilter] = [:]
    public var openTasks: OpenTasksFilter?

    public init() {}

    public init(from decoder: Decoder) throws {
        let values = try decoder.container(keyedBy: CodingKeys.self)
        suggested = try values.decodeIfPresent(String.self, forKey: .suggested)
        arriving = try values.decodeIfPresent(Bool.self, forKey: .arriving) ?? false
        projects = try values.decodeIfPresent(ProjectsFilter.self, forKey: .projects)
        tasks = try values.decodeIfPresent([String: TasksFilter].self, forKey: .tasks) ?? [:]
        openTasks = try values.decodeIfPresent(OpenTasksFilter.self, forKey: .openTasks)
    }

    /// The filter a choice leaves.
    public mutating func take(_ choice: PageFilter) {
        switch choice {
        case let .suggested(project): (suggested, arriving) = (project, false)
        case let .suggestedFrom(project): (suggested, arriving) = (project, true)
        case let .projects(filter): projects = filter
        case let .tasks(project, filter): tasks[project] = filter == .open ? nil : filter
        case let .openTasks(filter): openTasks = filter == .flagged ? nil : filter
        }
    }

    /// The suggested tasks' page came onto the screen: narrowed where a
    /// project's page just asked for it, and else every project again.
    public mutating func arrive() {
        if arriving { arriving = false } else { suggested = nil }
    }
}

/// The bar fixed at the bottom of a page whose answers are saved together:
/// one line that says what the save will do, and the one button that does
/// it, which says how many answers it writes. Nothing above it takes
/// effect until it is pressed, and it writes exactly what was chosen.
public struct SaveBar: Codable, Equatable, Hashable, Sendable {
    /// "12 are kept as tasks and 1 is closed as done." Nil while nothing
    /// is chosen: how to choose is said in the page, once, and the bar is
    /// its button alone.
    public var line: String?
    /// "Save 13 answers". Not enabled while nothing is chosen.
    public var save: ButtonPresentation

    public init(line: String? = nil, save: ButtonPresentation) {
        self.line = line
        self.save = save
    }
}

/// The field over a list that narrows it as it is typed in. What is typed
/// is the view's; the page says which of its lines match
/// (`ProjectsPage.shown(typed:)`, `OpenTasksPage.shown(typed:)`), and looks
/// through everything it can reach, whatever its filter: "none matches" is
/// then true of all of it.
public struct SearchField: Codable, Equatable, Hashable, Sendable {
    /// "Search projects", "Search open tasks".
    public var placeholder: String
    /// "No project is called that.", where nothing matches what is typed.
    public var none: String

    public init(placeholder: String, none: String) {
        self.placeholder = placeholder
        self.none = none
    }

    /// Whether a name holds everything typed: each word of it, in any
    /// order, without case or accents.
    public static func matches(_ name: String, typed: String) -> Bool {
        let words = typed.split(whereSeparator: \.isWhitespace)
        return words.allSatisfy { name.range(of: $0, options: [.caseInsensitive, .diacriticInsensitive]) != nil }
    }
}
