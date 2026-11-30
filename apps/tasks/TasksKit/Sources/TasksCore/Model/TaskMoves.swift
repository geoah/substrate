import Foundation
import SubstrateCore

/// One write a change of the tree makes (apps/tasks/contract/README.md,
/// "Commands"): a create at an id the device chose, a patch on the version
/// the app read, or a delete.
public struct TreeWrite: Equatable, Sendable {
    public enum Op: String, Sendable {
        case create
        case patch
        case delete
    }

    public var op: Op
    public var kind: String
    public var id: String
    public var version: Int?
    public var properties: JSONObject

    public var path: String { RecordReference(kind: kind, id: id).path }
}

/// The writes that move a task among tasks and lists, or a list among
/// lists: each record's own patch, never a write of what did not move.
public extension TasksModel {
    /// A task moved to another group (nil: none): its group set, out of its
    /// parent where it had one, after the last task at the top of the
    /// group; each step under it moved to the group too, one patch each.
    func moving(_ path: String, to group: String?) -> [TreeWrite] {
        guard let task = tasks[path], let collection = collection(task.kind), collection.writable, let reading = collection.group else {
            return []
        }
        if let group, groups[group]?.kind != reading.kind { return [] }
        let link = group.map(TaskGroupLink.record) ?? TaskGroupLink.none
        guard task.group != link else { return [] }
        var next = task
        next.group = link
        next.parent = nil
        if collection.order != nil { next.position = Position.between(lastPosition(of: collection, in: group, under: nil), nil) }
        return [patch(task, to: next, in: collection)]
            + descendants(of: path).map { step in
                var moved = step
                moved.group = link
                return patch(step, to: moved, in: collection)
            }.filter { !$0.properties.isEmpty }
    }

    /// A task made a step of `parent`, or with nil a task of its own at the
    /// top of the group it is drawn in: its parent set, after the last of
    /// its new siblings, in its parent's group, with each step under it
    /// moved there too where its group differs. Nothing where `parent` is the
    /// task or a step under it, is of another kind, or the collection has
    /// no parent reading. With `after`, one of its new siblings, it goes
    /// right after that one instead (an outdent, after the task it left).
    func stepping(_ path: String, under parent: String?, after: String? = nil) -> [TreeWrite] {
        guard let task = tasks[path], let collection = collection(task.kind), collection.writable, collection.parent != nil else {
            return []
        }
        if let parent {
            guard let up = tasks[parent], up.kind == task.kind, !isWithin(parent, path) else { return [] }
        }
        guard parents[path] != parent || (parent == nil && task.parent != nil) else { return [] }
        let group = parent.flatMap { tasks[$0]?.group } ?? task.group
        let groupPath: String? = if case let .record(at)? = group { at } else { nil }
        var next = task
        next.parent = parent
        next.group = group
        // A parent that was gone is only cleared: drawn at the top already,
        // the task keeps its place.
        if collection.order != nil, parents[path] != parent {
            if let after, let anchor = tasks[after] {
                let siblings = TaskOrder.manual.sorted(
                    tasks.values.filter { $0.kind == task.kind && $0.id != path && parents[$0.id] == parent && $0.group == group }, in: calendar)
                let nextSibling = siblings.drop { $0.id != after }.dropFirst().first
                next.position = Position.between(anchor.position, nextSibling?.position)
            } else {
                next.position = Position.between(lastPosition(of: collection, in: groupPath, under: parent), nil)
            }
        }
        return [patch(task, to: next, in: collection)]
            + descendants(of: path).map { step in
                var moved = step
                moved.group = group
                return patch(step, to: moved, in: collection)
            }.filter { !$0.properties.isEmpty }
    }

    /// A new list of the app's own, at an id the device chose, after the
    /// last of the lists inside `parent` (nil: at the top).
    func newList(named name: String, id: String, inside parent: String?) -> TaskGroup {
        TaskGroup(recordID: id, name: name, parent: parent, position: Position.between(lastListPosition(under: parent), nil))
    }

    /// A list of the app's own moved under another (nil: to the top), after
    /// the last list there. Nothing where `parent` is the list or a list
    /// inside it.
    func movingList(_ path: String, under parent: String?) -> [TreeWrite] {
        guard let list = groups[path], list.kind == TasksKinds.list else { return [] }
        if let parent {
            guard groups[parent]?.kind == list.kind, !isWithin(parent, path) else { return [] }
        }
        guard parents[path] != parent || (parent == nil && list.parent != nil) else { return [] }
        var next = list
        next.parent = parent
        if parents[path] != parent { next.position = Position.between(lastListPosition(under: parent), nil) }
        return [TreeWrite(op: .patch, kind: list.kind, id: list.recordID, version: list.version, properties: TasksCodec.patch(from: list, to: next))]
    }

    /// Deleting a list of the app's own: every list that names it as its
    /// parent moved up to its own parent (nil: to the top) first, one patch
    /// each, in their order, then the delete. A list's parent does not
    /// cascade, so nothing under it goes with it but its own tasks.
    func deletingList(_ path: String) -> [TreeWrite] {
        guard let list = groups[path], list.kind == TasksKinds.list else { return [] }
        let up = parents[path]
        let inside = ordered(groups.values.filter { $0.kind == list.kind && $0.parent == path }, of: list.kind)
        return inside.map { child in
            var next = child
            next.parent = up == child.id ? nil : up
            return TreeWrite(op: .patch, kind: child.kind, id: child.recordID, version: child.version, properties: TasksCodec.patch(from: child, to: next))
        } + [TreeWrite(op: .delete, kind: list.kind, id: list.recordID, version: list.version, properties: [:])]
    }

    /// The highest position among a collection's tasks drawn at the top of
    /// `group` (nil: none), or among `parent`'s steps.
    func lastPosition(of collection: TaskCollection, in group: String?, under parent: String?) -> Decimal? {
        tasks.values.filter { task in
            guard task.kind == collection.kind, parents[task.id] == parent else { return false }
            if parent != nil { return true }
            let at: String? = if case let .record(path)? = task.group { path } else { nil }
            return at == group
        }.compactMap(\.position).max()
    }

    /// The highest position among the app's own lists under `parent` (nil:
    /// at the top).
    func lastListPosition(under parent: String?) -> Decimal? {
        groups.values.filter { $0.kind == TasksKinds.list && parents[$0.id] == parent }.compactMap(\.position).max()
    }

    /// A task's patch from what its record holds to `next`: its group is
    /// written where its own reference names another than `next`'s, so a
    /// step whose list differs from its parent's is written into the list
    /// it is drawn in, and one that already names it is not written again.
    private func patch(_ task: TaskItem, to next: TaskItem, in collection: TaskCollection) -> TreeWrite {
        var held = task
        if let own = task.heldGroup { held.group = own }
        return TreeWrite(
            op: .patch, kind: task.kind, id: task.recordID, version: task.version, properties: TasksCodec.patch(from: held, to: next, in: collection))
    }
}
