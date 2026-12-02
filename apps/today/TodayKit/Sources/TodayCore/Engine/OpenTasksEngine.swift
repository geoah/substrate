import Foundation
import SubstrateCore

// Every open task: the page, the line in the day that opens it, and how
// many are open on a project, which a priority's line says.

extension DayEngine {
    /// Said in place of the groups when a filter lists none.
    static let openEmpty: [OpenTasksFilter: String] = [
        .all: "No task is open.", .waiting: "No open task has someone waiting.", .flagged: "No open task is on a flagged project.",
        .none: "Every open task is on a project.", .closed: "No open task is on a closed project.",
    ]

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

    func passes(_ task: TaskItem, _ filter: OpenTasksFilter, with facts: NextFacts) -> Bool {
        switch filter {
        case .all: true
        case .waiting: says(.waiting, of: task, with: facts) != nil
        case .flagged: task.list.map(facts.flagged.contains) == true
        case .none: day.list(task.list) == nil
        case .closed: day.list(task.list).map { !$0.active } == true
        }
    }

    /// A task's one line on the page: who has it, where that is not the
    /// owner ("Waiting on Dana since Thu 3 Dec", "In a session: Fix the
    /// flaky upload test"); else when it comes back, where it was moved to
    /// later; else why it matters now, in the words Next says it in, which
    /// for one that came back from someone says so; else the day it is
    /// due; else nothing. Always a real date.
    func openLine(_ task: TaskItem, with facts: NextFacts) -> String? {
        if away(task), let holder = holderLine(task) { return holder }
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

    /// The filter of the page, as the device holds it: every open task
    /// until another is chosen.
    var openFilter: OpenTasksFilter { day.drafts.filters.openTasks ?? .all }

    /// Open tasks in their groups: the flagged projects first in flag
    /// order, then the others by the name they are drawn under, then what
    /// is on no project, then the closed projects that still hold one.
    func openGroups(_ tasks: [TaskItem], with facts: NextFacts) -> [OpenTasksPage.Group] {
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
        for task in tasks {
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
        return groups + closed.map(group)
    }

    var openTasksPage: OpenTasksPage {
        let facts = nextFacts
        let chosen = openFilter
        let open = openTasks
        var listed: [OpenTasksFilter: [TaskItem]] = [:]
        for filter in OpenTasksFilter.allCases { listed[filter] = open.filter { passes($0, filter, with: facts) } }
        let rows = OpenTasksFilter.allCases.map { filter in
            OptionRow(
                id: filter.rawValue, name: filter.name, selected: filter == chosen, count: String(listed[filter]?.count ?? 0),
                command: .filter(.openTasks(filter)))
        }
        let everything = openGroups(open, with: facts)
        let shown = listed[chosen] ?? []
        return OpenTasksPage(
            filter: Door(id: "show", label: "Show", value: chosen.name, options: OptionList(.round, rows)),
            groups: chosen == .all ? everything : openGroups(shown, with: facts), everything: everything,
            empty: shown.isEmpty ? DayEngine.openEmpty[chosen] : nil)
    }

    /// "All open tasks, 80": one line under Next, which opens their page.
    /// Nil where none is open.
    var openTasksLine: DayLine? {
        let count = openTasks.count
        return count == 0 ? nil : DayLine(id: "opentasks", glyph: .task, title: "All open tasks, \(count)", opens: .page(.openTasks))
    }
}
