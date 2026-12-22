/** Steps and lists inside lists as trees (apps/tasks/contract/README.md,
 * "Nesting"), over any record: TasksKit's `TaskTree` is the same. */

/** A record as a tree draws it: how deep it sits, the record it is drawn
 * under (undefined at the top), whether anything is drawn under it, and
 * whether that is shown. */
export interface TreeEntry<T> {
  item: T
  depth: number
  under?: string
  /** Records are drawn under it in this tree. */
  hasChildren: boolean
  /** What is under it is shown: false where the owner hid it. */
  expanded: boolean
}

/** A record's place before loops are broken: its path, its id within its
 * kind (what a loop is broken by), and the path its parent reading names. */
export interface Node {
  path: string
  id: string
  parent?: string
}

/** What each node is drawn under, by path. A parent is kept only where
 * `accepts` says it is a live record of the same kind (and not the node
 * itself); where parents loop, the node of the lowest id in the loop has
 * none, compared as strings, so every record is drawn once. */
export function parentsOf(
  nodes: Iterable<Node>,
  accepts: (node: Node, parent: string) => boolean
): Map<string, string> {
  const parent = new Map<string, string>()
  const ids = new Map<string, string>()
  for (const n of nodes) {
    ids.set(n.path, n.id)
    if (n.parent && n.parent !== n.path && accepts(n, n.parent))
      parent.set(n.path, n.parent)
  }
  const key = (path: string) => ids.get(path) ?? path
  // Each walk up from a node not yet seen: one that comes back to a node of
  // the same walk is a loop, broken at its lowest id.
  const seen = new Map<string, boolean>()
  for (const start of [...parent.keys()].sort(compare)) {
    if (seen.has(start)) continue
    const walk: string[] = []
    let at: string | undefined = start
    while (at !== undefined && !seen.has(at)) {
      seen.set(at, false)
      walk.push(at)
      at = parent.get(at)
    }
    if (at !== undefined && seen.get(at) === false) {
      const loop = walk.slice(walk.indexOf(at))
      const lowest = loop.reduce((a, b) =>
        compare(key(a), key(b)) < 0 || (key(a) === key(b) && compare(a, b) < 0)
          ? a
          : b
      )
      parent.delete(lowest)
    }
    for (const w of walk) seen.set(w, true)
  }
  return parent
}

/** What `path` is drawn under, nearest first. */
export function ancestorsOf(
  parents: ReadonlyMap<string, string>,
  path: string
): string[] {
  const out: string[] = []
  for (let at = parents.get(path); at !== undefined; at = parents.get(at)) {
    if (out.includes(at)) break
    out.push(at)
  }
  return out
}

/** Whether `path` is `ancestor` or drawn somewhere under it. */
export function isWithin(
  parents: ReadonlyMap<string, string>,
  path: string,
  ancestor: string
): boolean {
  return path === ancestor || ancestorsOf(parents, path).includes(ancestor)
}

/** `items` as a tree: each under its parent where its parent is one of
 * them, else at the top; siblings in `sort`'s order; depth first; what is
 * under a record in `collapsed` left out. */
export function forest<T>(
  items: readonly T[],
  opts: {
    path: (item: T) => string
    parent: (item: T) => string | undefined
    sort: (items: T[]) => T[]
    collapsed?: ReadonlySet<string>
  }
): TreeEntry<T>[] {
  const present = new Set(items.map(opts.path))
  const under = new Map<string, T[]>()
  const top: T[] = []
  for (const item of items) {
    const up = opts.parent(item)
    if (up !== undefined && present.has(up)) {
      const siblings = under.get(up) ?? []
      siblings.push(item)
      under.set(up, siblings)
    } else top.push(item)
  }
  const out: TreeEntry<T>[] = []
  const walk = (siblings: T[], depth: number, from?: string) => {
    for (const item of opts.sort(siblings)) {
      const key = opts.path(item)
      const children = under.get(key) ?? []
      const expanded = !opts.collapsed?.has(key)
      out.push({
        item,
        depth,
        under: from,
        hasChildren: children.length > 0,
        expanded,
      })
      if (expanded) walk(children, depth + 1, key)
    }
  }
  walk(top, 0)
  return out
}

function compare(a: string, b: string): number {
  return a < b ? -1 : a > b ? 1 : 0
}
