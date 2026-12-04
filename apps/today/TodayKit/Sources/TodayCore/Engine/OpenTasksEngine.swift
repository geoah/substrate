import Foundation
import SubstrateCore

// Every open task: the page, the door on Next's head that opens it, and
// the lines at the page's head that open the two lists the day does not
// draw.

extension DayEngine {
    /// Said in place of the groups when a filter lists none.
    static let openEmpty: [OpenTasksFilter: String] = [
        .all: "No task is open.", .waiting: "No open task has someone waiting.", .suggested: "No suggested task waits for an answer.",
        .flagged: "No open task is on a flagged project.", .none: "Every open task is on a project.",
        .closed: "No open task is on a closed project.",
    ]

    /// Every open task that stands by itself: all of them but the steps of
    /// a task that is itself open, which stand under that task on its page.
    /// A step whose task is closed stands by itself, so nothing open is
    /// out of reach.
    var openTasks: [TaskItem] {
        day.tasks.filter { task in task.isOpen && parent(of: task)?.isOpen != true }
    }

    /// The tasks the page of every open task lists: the open ones, and the
    /// suggested ones that wait for an answer, which the owner works
    /// through as tasks. What the assistant would drop is not among them:
    /// it is on the suggested tasks' page, in its last group.
    var listedTasks: [TaskItem] { openTasks + toAnswer }

    /// A filter's choices as its list offers them: one that holds nothing
    /// is not listed ("Closed projects, 0"), since choosing it would show
    /// nothing. The one that is chosen stays, whatever it holds.
    static func choices(_ rows: [OptionRow]) -> [OptionRow] { rows.filter { $0.selected || $0.count != "0" } }

    func passes(_ task: TaskItem, _ filter: OpenTasksFilter, with facts: NextFacts) -> Bool {
        switch filter {
        case .all: true
        case .waiting: says(.waiting, of: task, with: facts) != nil
        case .suggested: task.isProposed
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
    /// - Parameter standing: what Next's rows say, by the task's id
    ///   (`nextStanding`): a task whose step has the stronger reason says
    ///   the step's here too, as its row of Next does.
    func openLine(_ task: TaskItem, with facts: NextFacts, standing: [String: NextEntry] = [:]) -> String? {
        if away(task), let holder = holderLine(task) { return holder }
        if let back = comesBack(task) { return back }
        // One that Next would hold for its flag alone has no reason to say: its stripe says it.
        let found = standing[task.id].map { (rule: $0.rule, reason: $0.reason) } ?? nextReason(task, with: facts)
        if let reason = found?.reason { return reason }
        return dueWords(task)
    }

    /// Every thing a rule puts in Next as its row would say it, by the
    /// task's id, before Next's limits: a step and its task as one
    /// (`merged`). What the page of every open task reads, so a task says
    /// one reason there and in Next.
    func nextStanding(with facts: NextFacts) -> [String: NextEntry] {
        Dictionary(merged(nextCandidates(with: facts)).map { ($0.task.id, $0) }, uniquingKeysWith: { first, _ in first })
    }

    /// One row of the page. A suggested task's is a task's row with the
    /// assistant's mark: its line says who asked or who waits, as its row
    /// on the suggested tasks' page does, its tick answers it "Already
    /// done", and a long press offers the rest.
    func openRow(_ task: TaskItem, with facts: NextFacts, standing: [String: NextEntry] = [:]) -> OpenTasksPage.Row {
        let tick =
            task.isProposed
            ? suggestedTick(task) : ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done(task.id))
        let enriched = taskEnrichment(task)
        return OpenTasksPage.Row(
            id: task.id, title: task.name, line: task.isProposed ? askedLine(task).line : openLine(task, with: facts, standing: standing),
            context: stepContext(task), pill: task.urgent ? .urgent : nil, stripe: stripe(task), tick: tick, suggested: task.isProposed,
            closure: closureProposal(for: task),
            menu: rowMenu(task), originKind: enriched.originKind, details: task.details, links: day.links(for: task.origin),
            related: enriched.related, actions: enriched.actions)
    }

    /// The filter of the page, as the device holds it: every open task
    /// until another is chosen.
    var openFilter: OpenTasksFilter { day.drafts.filters.openTasks ?? .all }

    /// Open tasks in their groups: the flagged projects first in flag
    /// order, then the others by the name they are drawn under, then what
    /// is on no project, then the closed projects that still hold one. A
    /// project's suggested tasks stand after its open ones.
    func openGroups(_ tasks: [TaskItem], with facts: NextFacts, standing given: [String: NextEntry]? = nil) -> [OpenTasksPage.Group] {
        let standing = given ?? nextStanding(with: facts)
        // Within a project: the open tasks before the suggested ones; of each, what a rule of Next names first,
        // in Next's order, then the rest by flag and the most recent.
        func order(_ task: TaskItem) -> (Int, Int, Int, Int, Double, String) {
            if let found = standing[task.id].map({ (rule: $0.rule, reason: $0.reason) }) ?? nextReason(task, with: facts) {
                let key = nextOrder(NextEntry(task: task, rule: found.rule, reason: found.reason), with: facts)
                return (0, key.0, key.1, key.3, key.4, key.5)
            }
            return (1, 0, 0, rank(orderFlag(task)), -heard(task).timeIntervalSince1970, task.id)
        }
        func before(_ one: TaskItem, _ other: TaskItem) -> Bool {
            one.isProposed == other.isProposed ? order(one) < order(other) : !one.isProposed
        }
        var byList: [String: [TaskItem]] = [:]
        var loose: [TaskItem] = []
        for task in tasks {
            if let list = day.list(task.list) { byList[list.id, default: []].append(task) } else { loose.append(task) }
        }
        func rows(_ tasks: [TaskItem]) -> [OpenTasksPage.Row] { tasks.sorted(by: before).map { openRow($0, with: facts, standing: standing) } }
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
        let open = listedTasks
        var listed: [OpenTasksFilter: [TaskItem]] = [:]
        for filter in OpenTasksFilter.allCases { listed[filter] = open.filter { passes($0, filter, with: facts) } }
        let rows = DayEngine.choices(
            OpenTasksFilter.allCases.map { filter in
                OptionRow(
                    id: filter.rawValue, name: filter.name, selected: filter == chosen, count: String(listed[filter]?.count ?? 0),
                    command: .filter(.openTasks(filter)))
            })
        let standing = nextStanding(with: facts)
        let everything = openGroups(open, with: facts, standing: standing)
        let shown = listed[chosen] ?? []
        return OpenTasksPage(
            lines: openTasksLines, filter: Door(id: "show", label: "Show", value: chosen.name, options: OptionList(.round, rows)),
            groups: chosen == .all ? everything : openGroups(shown, with: facts, standing: standing), everything: everything,
            empty: shown.isEmpty ? DayEngine.openEmpty[chosen] : nil)
    }

    /// "All tasks, 80": the door on Next's head, which opens the page of
    /// every open task. Next lists seven at most, and its head says how
    /// many there are in all: it counts what the page lists, the open
    /// tasks and the suggested ones that wait for an answer.
    ///
    /// The page is also the way to what is not with the owner and to the
    /// suggested tasks (`openTasksLines`), so the door is there while the
    /// page holds either, with no count where no task is listed: "All
    /// tasks". Nothing the day stopped drawing is out of reach for want
    /// of an open task. Nil where the page would hold nothing.
    var openTasksDoor: ButtonPresentation? {
        let count = listedTasks.count
        guard count > 0 || !openTasksLines.isEmpty else { return nil }
        return ButtonPresentation(count > 0 ? Words.counted(DayEngine.allTasks, count) : DayEngine.allTasks, role: .quiet, opens: .openTasks)
    }

    /// The door's words before its count.
    static let allTasks = "All tasks"

    /// The first lines of the page of every open task, over its field:
    /// what is not with the owner now, then the suggested tasks, each
    /// only where it has something, and each opening its own page. They
    /// are lists the owner looks up from the list of every task, and no
    /// things of the day.
    var openTasksLines: [DayLine] { [notWithYouLine, suggestedLine].compactMap { $0 } }

    /// "Suggested tasks, 4": the line at the head of the page of every
    /// open task that opens the suggested tasks' page. It counts the ones
    /// to answer. What the assistant would drop is not counted: it is on
    /// that page all the same, in its last group, and where nothing else
    /// waits the line says so, "Moss would drop 3 suggestions". Nil where
    /// none waits.
    var suggestedLine: DayLine? {
        let (waiting, dropping) = (toAnswer.count, wouldDrop.count)
        guard waiting + dropping > 0 else { return nil }
        let title = waiting > 0 ? Words.counted("Suggested tasks", waiting) : "Moss would drop \(dropping) \(dropping == 1 ? "suggestion" : "suggestions")"
        return DayLine(id: "suggested", glyph: .moss, title: title, hint: DayEngine.suggestedHint, opens: .page(.suggested))
    }

    /// What a tap on that line does, as a screen reader says it: the eye
    /// has the line's arrow and the page's own Save for it.
    static let suggestedHint = "They open as a page, one row each. Nothing changes until you save."
}
