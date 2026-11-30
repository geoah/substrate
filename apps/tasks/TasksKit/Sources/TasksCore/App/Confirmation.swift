import SubstrateCore

/// A question the owner answers before something is given up.
public enum Confirmation: Bridged, Hashable, Sendable {
    /// Deleting a list and, with it, the tasks it holds and every step
    /// under them; the lists inside it move up.
    case deleteList(id: String)
    /// Deleting a task with steps, by its path: the server deletes every
    /// step under it, at any depth, wherever it sits.
    case deleteTask(path: String)
}
