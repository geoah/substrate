import Foundation
import SubstrateCore
import SubstrateLocal

/// The writes a task's, a group's or a setting's change makes, through the
/// kit's `RecordWrites` with the codec's properties.
struct TaskWrites {
    let writes: RecordWrites

    init(mint: @escaping () -> UUID) {
        writes = RecordWrites(mint: mint)
    }

    func newID() -> String { writes.newID() }

    func create(_ task: TaskItem, in collection: TaskCollection) -> LocalWrite {
        writes.create(task.kind, task.recordID, properties: TasksCodec.create(task, in: collection))
    }

    func create(_ list: TaskGroup) -> LocalWrite {
        writes.create(list.kind, list.recordID, properties: TasksCodec.create(list))
    }

    func change(_ task: TaskItem, to next: TaskItem, in collection: TaskCollection) -> LocalWrite {
        writes.change(task.kind, task.recordID, properties: TasksCodec.patch(from: task, to: next, in: collection), version: task.version)
    }

    func change(_ list: TaskGroup, to next: TaskGroup) -> LocalWrite {
        writes.change(list.kind, list.recordID, properties: TasksCodec.patch(from: list, to: next), version: list.version)
    }

    /// A decision's patch, pinned to the version the owner saw: a record
    /// another device moved meanwhile (dismissed what this one accepts) is a
    /// conflict the outbox parks for the owner, never written over.
    func decide(_ task: TaskItem, properties: JSONObject) -> LocalWrite {
        writes.edit(task.kind, task.recordID, properties: properties, seen: task.version)
    }

    /// The owner's edit in the editor: on the version they saw.
    func edit(_ task: TaskItem, to next: TaskItem, in collection: TaskCollection) -> LocalWrite {
        writes.edit(task.kind, task.recordID, properties: TasksCodec.patch(from: task, to: next, in: collection), seen: task.version)
    }

    /// A change of the tree as the outbox takes it, in order. A delete
    /// replaces its record's writes still waiting, so an edit of the record
    /// made before it is never sent, nor left to hold anything back. A
    /// delete that other writes lead to (a list's, after the lists inside
    /// it move up) goes in its record's batch with them, after them: the
    /// outbox sends a batch in order and holds the rest behind a write it
    /// refused, so the delete never lands while a list still names it. A
    /// replacing write queues its first entry alone, so the first of them
    /// replaces the batch and the rest follow in a second write.
    func tree(_ planned: [TreeWrite]) -> [LocalWrite] {
        var entries: [OutboxEntry] = []
        for write in planned {
            switch write.op {
            case .create: entries += writes.create(write.kind, write.id, properties: write.properties).entries
            case .patch: entries += writes.change(write.kind, write.id, properties: write.properties, version: write.version).entries
            case .delete:
                let delete = writes.delete(write.kind, write.id, version: write.version)
                guard !entries.isEmpty, let batch = delete.replacing else { return [delete] }
                for index in entries.indices { entries[index].batch = batch }
                entries += delete.entries
                return [LocalWrite(entries: [entries[0]], replacing: batch), LocalWrite(entries: Array(entries.dropFirst()))]
            }
        }
        return entries.isEmpty ? [] : [LocalWrite(entries: entries)]
    }

    func delete(_ kind: String, _ id: String, version: Int?) -> LocalWrite {
        writes.delete(kind, id, version: version)
    }

    /// A settings record's change under its derived id. A record the device
    /// has not read is created first, a PUT with `ifVersion: 0` carrying
    /// what a create needs, and the change follows in its batch: a device
    /// that lost the race to create it has its create read as landed, and
    /// its change then goes onto the winner.
    func setting(_ kind: String, _ id: String, held version: Int?, created: JSONObject, change: JSONObject) -> LocalWrite {
        guard !change.isEmpty else { return LocalWrite(entries: []) }
        if let version { return writes.change(kind, id, properties: change, version: version) }
        let create = writes.create(kind, id, properties: created)
        let patch = writes.change(kind, id, properties: change, version: nil)
        return LocalWrite(entries: create.entries + patch.entries)
    }
}
