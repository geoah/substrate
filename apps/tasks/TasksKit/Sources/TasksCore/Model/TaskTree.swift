import Foundation
import SubstrateCore

/// A record as a tree draws it: how deep it sits, the record it is drawn
/// under (nil at the top), whether anything is drawn under it, and whether
/// that is shown.
public struct TreeEntry<Item> {
    public var item: Item
    public var depth: Int
    public var under: String?
    /// Records are drawn under it in this tree.
    public var hasChildren: Bool
    /// What is under it is shown: false where the owner hid it.
    public var expanded: Bool
}

/// Steps and lists inside lists (apps/tasks/contract/README.md, "Nesting"):
/// each task and each group is drawn under its parent, a parent that is gone
/// or of another kind reads as none, and where parents loop the record of
/// the lowest id in the loop is drawn at the top, so every record is drawn
/// once.
public extension TasksModel {
    /// What each of `tasks` and `groups` is drawn under, by path.
    static func parents(tasks: [String: TaskItem], groups: [String: TaskGroup]) -> [String: String] {
        var parent: [String: String] = [:]
        var ids: [String: String] = [:]
        for task in tasks.values {
            ids[task.id] = task.recordID
            if let up = task.parent, up != task.id, tasks[up]?.kind == task.kind { parent[task.id] = up }
        }
        for group in groups.values {
            ids[group.id] = group.recordID
            if let up = group.parent, up != group.id, groups[up]?.kind == group.kind { parent[group.id] = up }
        }
        // Each walk up from a record not yet seen: one that comes back to a
        // record of the same walk is a loop, broken at its lowest id.
        var seen: [String: Bool] = [:]
        for start in parent.keys.sorted() where seen[start] == nil {
            var walk: [String] = []
            var node: String? = start
            while let at = node, seen[at] == nil {
                seen[at] = false
                walk.append(at)
                node = parent[at]
            }
            if let at = node, seen[at] == false, let from = walk.firstIndex(of: at) {
                let lowest = walk[from...].min { (ids[$0] ?? $0, $0) < (ids[$1] ?? $1, $1) }
                if let lowest { parent[lowest] = nil }
            }
            for at in walk { seen[at] = true }
        }
        return parent
    }

    /// What `path` is drawn under, nearest first.
    func ancestors(of path: String) -> [String] {
        var out: [String] = []
        var at = parents[path]
        while let up = at, !out.contains(up) {
            out.append(up)
            at = parents[up]
        }
        return out
    }

    /// The names from the top down to `path`, a task's or a group's:
    /// "Work", "Launch" for a list inside Work.
    func trail(of path: String) -> [String] {
        ([path] + ancestors(of: path)).reversed().map { at in
            let name = tasks[at]?.name ?? groups[at]?.name ?? ""
            return name.isEmpty ? (tasks[at] != nil ? "Untitled task" : "Untitled") : name
        }
    }

    /// How deep `path` is drawn: 0 at the top.
    func depth(of path: String) -> Int { ancestors(of: path).count }

    /// Whether `path` is `ancestor` or drawn somewhere under it.
    func isWithin(_ path: String, _ ancestor: String) -> Bool {
        path == ancestor || ancestors(of: path).contains(ancestor)
    }

    /// Every task drawn under `path`, at any depth, as the tree draws them:
    /// depth first, each one's steps in the owner's order.
    func descendants(of path: String) -> [TaskItem] {
        let steps = TaskOrder.manual.sorted((children[path] ?? []).compactMap { tasks[$0] }, in: calendar)
        return steps.flatMap { [$0] + descendants(of: $0.id) }
    }

    /// Every task deleting a list of the app's own takes with it: the tasks
    /// whose own reference names it, and every task the server's cascade
    /// reaches from them. A list's parent does not cascade, so no list goes
    /// with it, nor the tasks of the lists inside it.
    func deletedWith(list path: String) -> [TaskItem] {
        let own = tasks.values.filter { $0.kind == TasksKinds.task && ($0.heldGroup ?? $0.group) == .record(path) }
        return own + cascade(from: own.map(\.id))
    }

    /// Every task the server's cascade reaches when `path` is deleted.
    func cascade(of path: String) -> [TaskItem] { cascade(from: [path]) }

    /// Every task the server's cascade reaches when `paths` are deleted: the
    /// tasks whose own parent reference names one and cascades, and theirs,
    /// at any depth, by what each record holds rather than by the tree
    /// drawn, so a loop the tree breaks is followed too, and each task once
    /// and none of `paths`. A parent reference that does not cascade takes
    /// nothing.
    func cascade(from paths: [String]) -> [TaskItem] {
        let cascades = Set(enabled.filter(\.cascades).map(\.kind))
        var under: [String: [TaskItem]] = [:]
        for task in tasks.values where cascades.contains(task.kind) {
            if let up = task.parent { under[up, default: []].append(task) }
        }
        var seen = Set(paths)
        var waiting = paths
        var out: [TaskItem] = []
        while let at = waiting.popLast() {
            for step in under[at] ?? [] where seen.insert(step.id).inserted {
                out.append(step)
                waiting.append(step.id)
            }
        }
        return out
    }

    /// A task's steps that count, the suggestions under it aside: how many
    /// are done or dropped, and how many there are. Nil where it has none.
    func steps(of path: String) -> (closed: Int, of: Int)? {
        let steps = (children[path] ?? []).compactMap { tasks[$0] }.filter { !$0.isSuggestion }
        guard !steps.isEmpty else { return nil }
        return (steps.filter(\.isClosed).count, steps.count)
    }

    /// `items` as a tree: each under its parent where its parent is one of
    /// them, else at the top; siblings in `order`; what is under a record in
    /// `collapsed` left out.
    func taskTree(_ items: [TaskItem], order: TaskOrder, collapsed: Set<String> = []) -> [TreeEntry<TaskItem>] {
        Self.forest(items, id: \.id, parent: { parents[$0.id] }, collapsed: collapsed) { order.sorted($0, in: calendar) }
    }

    /// `groups` of `kind` as a tree, siblings in the kind's order.
    func groupTree(_ groups: [TaskGroup], of kind: String, collapsed: Set<String> = []) -> [TreeEntry<TaskGroup>] {
        Self.forest(groups, id: \.id, parent: { parents[$0.id] }, collapsed: collapsed) { ordered($0, of: kind) }
    }

    static func forest<Item>(
        _ items: [Item], id: (Item) -> String, parent: (Item) -> String?, collapsed: Set<String>, sort: ([Item]) -> [Item]
    ) -> [TreeEntry<Item>] {
        let present = Set(items.map(id))
        var under: [String: [Item]] = [:]
        var top: [Item] = []
        for item in items {
            if let up = parent(item), present.contains(up) { under[up, default: []].append(item) } else { top.append(item) }
        }
        var out: [TreeEntry<Item>] = []
        func walk(_ siblings: [Item], depth: Int, from: String?) {
            for item in sort(siblings) {
                let key = id(item)
                let steps = under[key] ?? []
                let expanded = !collapsed.contains(key)
                out.append(TreeEntry(item: item, depth: depth, under: from, hasChildren: !steps.isEmpty, expanded: expanded))
                if expanded { walk(steps, depth: depth + 1, from: key) }
            }
        }
        walk(top, depth: 0, from: nil)
        return out
    }
}
