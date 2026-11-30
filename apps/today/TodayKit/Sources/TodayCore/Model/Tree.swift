import Foundation

/// Records of one kind that sit under one another (`parent`, tasks 6): a
/// project's projects, a task's steps. Read as the package says a reader
/// must: a parent that is not among the records reads as none, and a cycle
/// (two devices' moves crossing) is broken at its lowest id, which stands
/// at the top with the rest under it. So every record has one place.
public struct Tree: Equatable, Sendable {
    /// Each record's parent where it has one, as drawn.
    public private(set) var parents: [String: String] = [:]
    /// Each record's children, in the order the records were given.
    public private(set) var children: [String: [String]] = [:]
    /// The records with no parent, in the order they were given.
    public private(set) var roots: [String] = []

    /// - Parameter items: every record's id and the parent it names, in the
    ///   order siblings are drawn in.
    public init(_ items: [(id: String, parent: String?)]) {
        let known = Set(items.map(\.id))
        var parent: [String: String] = [:]
        for item in items {
            guard let named = item.parent, named != item.id, known.contains(named) else { continue }
            parent[item.id] = named
        }
        // A walk up from each record finds any cycle on its way; the cycle's lowest id loses its parent.
        var settled: Set<String> = []
        for item in items where !settled.contains(item.id) {
            var path: [String] = []
            var seen: [String: Int] = [:]
            var current: String? = item.id
            while let id = current, !settled.contains(id) {
                if let start = seen[id] {
                    if let lowest = path[start...].min() { parent[lowest] = nil }
                    break
                }
                seen[id] = path.count
                path.append(id)
                current = parent[id]
            }
            settled.formUnion(path)
        }
        parents = parent
        for item in items {
            if let up = parent[item.id] { children[up, default: []].append(item.id) } else { roots.append(item.id) }
        }
    }

    /// The records above one, the nearest first.
    public func ancestors(of id: String) -> [String] {
        var out: [String] = []
        var current = parents[id]
        while let up = current, !out.contains(up) {
            out.append(up)
            current = parents[up]
        }
        return out
    }

    /// Every record under one, each followed by its own, in order.
    public func descendants(of id: String) -> [String] {
        var out: [String] = []
        func walk(_ id: String) {
            for child in children[id] ?? [] {
                out.append(child)
                walk(child)
            }
        }
        walk(id)
        return out
    }

    /// One record and everything under it, each with how far under the
    /// first it is (0 for the first): the order a tree is drawn in.
    public func branch(_ id: String) -> [(id: String, depth: Int)] {
        var out: [(id: String, depth: Int)] = []
        func walk(_ id: String, _ depth: Int) {
            out.append((id, depth))
            for child in children[id] ?? [] { walk(child, depth + 1) }
        }
        walk(id, 0)
        return out
    }
}
