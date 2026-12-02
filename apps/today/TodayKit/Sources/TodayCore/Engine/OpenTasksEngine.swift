import Foundation
import SubstrateCore

// Every open task: the page, the line in the day that opens it, and how
// many are open on a project, which a priority's line says.

extension DayEngine {
    /// What the page of open tasks may be narrowed to. One is chosen, and
    /// the choice takes effect at once.
    enum OpenFilter: String, CaseIterable {
        case all, waiting, flagged, none, closed

        var name: String {
            switch self {
            case .all: "All"
            case .waiting: "Someone is waiting"
            case .flagged: "Flagged projects"
            case .none: "No project"
            case .closed: "Closed projects"
            }
        }

        /// What choosing it shows, said under its name.
        var line: String {
            switch self {
            case .all: "Every open task, by project."
            case .waiting: "The ones a check found someone waiting on you for."
            case .flagged: "The ones on a project you flagged."
            case .none: "The ones on no project."
            case .closed: "The ones on a project that is closed."
            }
        }

        /// Said in place of the groups when it leaves none.
        var empty: String {
            switch self {
            case .all: "No task is open."
            case .waiting: "No open task has someone waiting."
            case .flagged: "No open task is on a flagged project."
            case .none: "Every open task is on a project."
            case .closed: "No open task is on a closed project."
            }
        }
    }

    /// Every open task that stands by itself: all of them but the steps of
    /// a task that is itself open, which stand under that task on its page.
    /// A step whose task is closed stands by itself, so nothing open is
    /// out of reach.
    var openTasks: [TaskItem] {
        day.tasks.filter { task in task.isOpen && parent(of: task)?.isOpen != true }
    }

    /// How many tasks are open on each project's own list, by the list's
    /// id: what a priority's line says, and what the page lists under it.
    var openCounts: [String: Int] {
        var out: [String: Int] = [:]
        for task in openTasks {
            if let list = task.list { out[list, default: 0] += 1 }
        }
        return out
    }

    func passes(_ task: TaskItem, _ filter: OpenFilter, with facts: NextFacts) -> Bool {
        switch filter {
        case .all: true
        case .waiting: says(.waiting, of: task, with: facts) != nil
        case .flagged: task.list.map(facts.flagged.contains) == true
        case .none: day.list(task.list) == nil
        case .closed: day.list(task.list).map { !$0.active } == true
        }
    }

    /// A task's one line on the page: when it comes back, where it was
    /// moved to later; else why it matters now, in the words Next says it
    /// in; else the day it is due; else nothing. Always a real date.
    func openLine(_ task: TaskItem, with facts: NextFacts) -> String? {
        if let moved = task.notBefore, moved > now { return isToday(moved) ? "From \(clock(moved)) today" : "Comes back \(dated(moved))" }
        if let found = nextReason(task, with: facts) { return found.reason }
        if let at = task.dueAt { return "Due \(dated(at))" }
        if let due = task.dueDay { return "Due \(dated(due.start(in: calendar, hour: 12)))" }
        return nil
    }

    func openRow(_ task: TaskItem, with facts: NextFacts) -> OpenTasksPage.Row {
        OpenTasksPage.Row(
            id: task.id, title: task.name, line: openLine(task, with: facts), context: stepContext(task), pill: task.urgent ? .urgent : nil,
            stripe: stripe(task), tick: ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done(task.id)))
    }

    /// The filter the page stands at: the owner's choice, else all.
    var openFilter: OpenFilter { day.drafts.openTasks.flatMap(OpenFilter.init(rawValue:)) ?? .all }

    var openTasksPage: OpenTasksPage {
        let facts = nextFacts
        let filter = openFilter
        let shown = openTasks.filter { passes($0, filter, with: facts) }
        // Within a project: what a rule of Next names first, in Next's order, then the rest by flag and the most recent.
        func order(_ task: TaskItem) -> (Int, Int, Int, Int, Double, String) {
            if let found = nextReason(task, with: facts) {
                let key = nextOrder(NextEntry(task: task, rule: found.rule, reason: found.reason), with: facts)
                return (0, key.0, key.1, key.3, key.4, key.5)
            }
            return (1, 0, 0, rank(orderFlag(task)), -heard(task).timeIntervalSince1970, task.id)
        }
        var byList: [String: [TaskItem]] = [:]
        var loose: [TaskItem] = []
        for task in shown {
            if let list = day.list(task.list) { byList[list.id, default: []].append(task) } else { loose.append(task) }
        }
        func rows(_ tasks: [TaskItem]) -> [OpenTasksPage.Row] { tasks.sorted { order($0) < order($1) }.map { openRow($0, with: facts) } }
        func group(_ list: ListItem) -> OpenTasksPage.Group {
            OpenTasksPage.Group(
                id: list.id, tile: tile(list), name: pathName(list), stripe: Stripe(list.active ? list.flag : nil),
                pill: list.active ? nil : Pill(.neutral, "Closed"), opens: .project(list.id), rows: rows(byList[list.id] ?? []))
        }
        // The others by the name they are drawn under, which is their path: a project stands with the ones inside it.
        func named(_ lists: [ListItem]) -> [ListItem] {
            lists.map { (pathName($0).lowercased(), $0) }.sorted { ($0.0, $0.1.id) < ($1.0, $1.1.id) }.map(\.1)
        }
        let flagged = priorities.filter { byList[$0.id] != nil }
        let others = named(day.lists.filter { list in list.active && list.flag == nil && byList[list.id] != nil })
        let closed = named(day.lists.filter { list in !list.active && byList[list.id] != nil })
        var groups = (flagged + others).map(group)
        if !loose.isEmpty { groups.append(OpenTasksPage.Group(id: OpenTasksPage.noProject, tile: nil, name: "On no project", rows: rows(loose))) }
        groups += closed.map(group)
        let options = OpenFilter.allCases.map { option in
            OptionRow(id: option.rawValue, name: option.name, line: option.line, selected: option == filter, command: .showOpenTasks(option.rawValue))
        }
        return OpenTasksPage(
            filter: Door(id: "filter", label: "Showing", value: "\(filter.name), \(shown.count)", options: OptionList(.round, options)),
            groups: groups, empty: shown.isEmpty ? filter.empty : nil)
    }

    /// "All open tasks, 80": one line under Next, which opens their page.
    /// Nil where none is open.
    var openTasksLine: DayLine? {
        let count = openTasks.count
        return count == 0 ? nil : DayLine(id: "opentasks", glyph: .task, title: "All open tasks, \(count)", opens: .page(.openTasks))
    }
}
