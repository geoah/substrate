import Foundation
import SubstrateCore

// A project inside a project, and a task's steps (tasks 6): where each is
// drawn, what it is called where it is drawn on its own, and how many of a
// task's steps are done.

extension DayEngine {
    // MARK: The trees

    /// The open projects, each under the nearest open project above it: a
    /// closed project is not drawn, and what is inside it stands where it
    /// would.
    static func projects(_ all: [ListItem], lists: Tree) -> Tree {
        let open = all.filter(\.active).sorted {
            ($0.flag?.rank ?? 3, $0.name.lowercased(), $0.id) < ($1.flag?.rank ?? 3, $1.name.lowercased(), $1.id)
        }
        let active = Set(open.map(\.id))
        return Tree(open.map { list in (list.id, lists.ancestors(of: list.id).first(where: active.contains)) })
    }

    /// Every task under the one it is a step of. Steps stand in their
    /// `position`, the ones with none after, then in the order they were
    /// made.
    static func steps(_ tasks: [TaskItem]) -> Tree {
        let ordered = tasks.sorted { a, b in
            switch (a.position, b.position) {
            case let (x?, y?) where x != y: return x < y
            case (.some, nil): return true
            case (nil, .some): return false
            default: return (a.createdAt, a.id) < (b.createdAt, b.id)
            }
        }
        return Tree(ordered.map { ($0.id, $0.parent) })
    }

    // MARK: Projects

    /// A project's name with the projects it is inside: "Home › Kitchen".
    func pathName(_ list: ListItem) -> String {
        (lists.ancestors(of: list.id).reversed().compactMap { day.list($0)?.name } + [list.name]).joined(separator: " › ")
    }

    /// The project a project is inside, said in full: "In Home", "In Home
    /// › Kitchen". Nil for a project at the top.
    func within(_ list: ListItem) -> String? {
        day.list(lists.parents[list.id]).map { "In " + pathName($0) }
    }

    /// The fold of the projects inside one, where it has any drawn: "2"
    /// and its chevron at the end of its line.
    func projectsInside(_ list: ListItem) -> Disclosure? {
        let inside = projects.children[list.id]?.count ?? 0
        guard inside > 0 else { return nil }
        return Disclosure(
            key: "project:" + list.id, count: Words.things(inside, "project") + " inside", show: "Show projects inside",
            hide: "Hide projects inside", short: String(inside))
    }

    /// A project and every project inside it, as lines of a tree, under
    /// `top`, the project the list starts under (nil for the top). A
    /// project inside another is a compact line; `compact` makes the first
    /// one compact too, as a project's page draws the projects inside it.
    func projectBranch(_ list: ListItem, under top: String? = nil, facts: ProjectFacts, compact: Bool = false) -> [ProjectLine] {
        projects.branch(list.id).compactMap { id, depth in
            guard let item = day.list(id) else { return nil }
            let above = projects.ancestors(of: id)
            let under = top.map { top in Array(above.prefix { $0 != top }) } ?? above
            return projectLine(
                item, nesting: Nesting(under: under.reversed().map { "project:" + $0 }, disclosure: projectsInside(item)),
                compact: compact || depth > 0, facts: facts)
        }
    }

    // MARK: Steps

    /// The task a task is a step of, where it is among the records.
    func parent(of task: TaskItem) -> TaskItem? { steps.parents[task.id].flatMap(day.task) }

    func isStep(_ task: TaskItem) -> Bool { steps.parents[task.id] != nil }

    /// What a step drawn on its own says of the task it is a step of: "In
    /// Triage the Vigil findings".
    func stepContext(_ task: TaskItem) -> String? { parent(of: task).map { "In " + $0.name } }

    /// A task's steps as they are drawn: open or done. A step dropped, or
    /// only suggested, is not one, and nor is what is under it.
    func stepsOf(_ task: TaskItem) -> [TaskItem] {
        (steps.children[task.id] ?? []).compactMap(day.task).filter { $0.isOpen || $0.status == .done }
    }

    /// A task and every step under it, each with how far under the task
    /// it is.
    func stepBranch(_ task: TaskItem) -> [(task: TaskItem, depth: Int)] {
        var out: [(task: TaskItem, depth: Int)] = []
        func walk(_ task: TaskItem, _ depth: Int) {
            out.append((task, depth))
            for step in stepsOf(task) { walk(step, depth + 1) }
        }
        walk(task, 0)
        return out
    }

    /// "2 of 5 steps": how many of a task's own steps are done.
    func stepsCount(_ task: TaskItem) -> String? {
        let all = stepsOf(task)
        guard !all.isEmpty else { return nil }
        return "\(all.filter { $0.status == .done }.count) of \(all.count) \(all.count == 1 ? "step" : "steps")"
    }

    /// The fold of a task's steps, where it has any.
    func stepsFold(_ task: TaskItem) -> Disclosure? {
        stepsCount(task).map { Disclosure(key: "task:" + task.id, count: $0, show: "Show steps", hide: "Hide steps") }
    }

    /// The keys of the folds a step is drawn under, from `top` down to the
    /// step's own task.
    func stepKeys(_ task: TaskItem, under top: TaskItem) -> [String] {
        let above = steps.ancestors(of: task.id)
        guard let end = above.firstIndex(of: top.id) else { return [] }
        return above[...end].reversed().map { "task:" + $0 }
    }

    /// A task's steps where the task is drawn: in the day, in its card and
    /// on its page. Nil for a task with none.
    func stepList(_ task: TaskItem) -> Steps? {
        guard let fold = stepsFold(task) else { return nil }
        let items = stepBranch(task).dropFirst().map { step, _ in
            let done = step.status == .done
            // A step's line is only what dates it or flags it; a done one is crossed out, which says enough.
            return Step(
                id: step.id, title: step.name, line: done ? nil : reason(step), done: done,
                tick: done
                    ? ButtonPresentation("Open again", glyph: .done, iconOnly: true, role: .primary, command: .reopen(step.id))
                    : ButtonPresentation("Done", glyph: .done, iconOnly: true, role: .secondary, command: .done(step.id)),
                nesting: Nesting(under: stepKeys(step, under: task), disclosure: stepsFold(step)))
        }
        return Steps(disclosure: fold, items: Array(items))
    }

    /// "Done at 11:52.", or the day it was done.
    func doneLine(_ task: TaskItem) -> String {
        task.completedAt.map { "Done \(isToday($0) ? "at \(clock($0))" : Words.when($0, now: now, calendar))." } ?? "Done."
    }

    /// A task with its steps under it, as lines of a list on a page. A
    /// step's line says only what dates it or flags it.
    func taskBranch(_ task: TaskItem) -> [TaskLine] {
        stepBranch(task).map { step, depth in
            var line = taskLine(step)
            line.context = nil
            line.nesting = Nesting(under: depth == 0 ? [] : stepKeys(step, under: task), disclosure: stepsFold(step))
            if depth > 0, !dated(step) { line.line = nil }
            return line
        }
    }

    /// Whether a task has a date or a flag of its own to say: due, moved
    /// later, or flagged.
    func dated(_ task: TaskItem) -> Bool {
        guard task.isOpen else { return false }
        return task.dueDay != nil || task.dueAt != nil || (task.notBefore.map { $0 > now } ?? false) || task.shownFlag != nil || task.urgent
    }

    // MARK: What a write reaches

    /// Every task under one by the `parent` each names, at every depth,
    /// the deepest first: what a write to the task reaches. It follows the
    /// stored references with a visited set, not the tree drawn, so a cycle
    /// the tree breaks at its lowest id is reached whole from any task in
    /// it: closing either of two tasks that name each other closes both.
    func reached(_ task: TaskItem) -> [TaskItem] {
        var children: [String: [TaskItem]] = [:]
        for item in day.tasks {
            if let parent = item.parent { children[parent, default: []].append(item) }
        }
        var visited: Set<String> = [task.id]
        var out: [TaskItem] = []
        func walk(_ id: String) {
            for child in children[id] ?? [] where visited.insert(child.id).inserted {
                walk(child.id)
                out.append(child)
            }
        }
        walk(task.id)
        return out
    }

    /// What a task's steps hold that is still open, at every depth, by the
    /// stored references: what closing the task closes with it. A suggested
    /// step is left as it is.
    func openSteps(_ task: TaskItem) -> [TaskItem] { reached(task).filter(\.isOpen) }
}
