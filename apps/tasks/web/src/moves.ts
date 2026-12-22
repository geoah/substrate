import { positionAfter, positionBetween } from "@substrate/client"
import { RecordWrites, type LocalWrite } from "@substrate/local"
import {
  byOwnerOrder,
  cascadeOf,
  cascades,
  descendantsOf,
  groupOrder,
  ownListKind,
  referenceValue,
  type ActionName,
  type Envelope,
  type GroupValue,
  type Item,
  type PatchWrite,
  type Sources,
} from "./sources"
import { isWithin } from "./tree"

/** The writes that move a task among tasks and lists, or a list among
 * lists (apps/tasks/contract/README.md, "Commands"): each record's own
 * patch of what moved, never a write of what did not, in the order they
 * must land. TasksKit's `TaskMoves` is the same. */

export interface CreateWrite {
  op: "create"
  path: string
  kind: string
  id: string
  properties: Record<string, unknown>
}

export interface DeleteWrite {
  op: "delete"
  path: string
  kind: string
  id: string
  ifVersion: number
}

export type TreeWrite = CreateWrite | PatchWrite | DeleteWrite

/** A change of the tree as the outbox takes it: one write, kept whole or
 * not at all, sent in order. A delete that other writes lead to (a list's,
 * after the lists inside it move up) goes in its record's batch with them:
 * the outbox holds the rest of a batch behind a write it refused, so the
 * delete never lands while a list still names it. It replaces its record's
 * writes still waiting, as every delete does. */
export function treeWrite(planned: readonly TreeWrite[]): LocalWrite {
  const made = planned.map((w) =>
    w.op === "create"
      ? RecordWrites.create(w.kind, w.id, w.properties)
      : w.op === "patch"
        ? RecordWrites.change(w.kind, w.id, w.properties)
        : RecordWrites.delete(w.kind, w.id)
  )
  const entries = made.flatMap((w) => w.entries)
  const replacing = made.find((w) => w.replacing)?.replacing
  return replacing
    ? { entries: entries.map((e) => ({ ...e, batch: replacing })), replacing }
    : { entries }
}

function patch(
  i: { path: string; kind: string; id: string; version: number },
  properties: Record<string, unknown>
): PatchWrite {
  return {
    op: "patch",
    path: i.path,
    kind: i.kind,
    id: i.id,
    ifVersion: i.version,
    properties,
  }
}

/** A group as a reference writes it: its path, or null for none; a group
 * gone cannot be written. */
function written(group: GroupValue): string | null | undefined {
  if (group === "none") return null
  if (group === null || group === "missing") return undefined
  return group
}

/** Whether a task drawn in `drawn` is at the top of `group` (null: none). */
function inGroup(drawn: GroupValue, group: string | null): boolean {
  return group === null
    ? drawn === "none" || drawn === "missing" || drawn === null
    : drawn === group
}

/** The positions of a collection's tasks under `parent`, or with none at
 * the top of `group` (null: in none). */
export function positionsUnder(
  sources: Sources,
  kind: string,
  group: string | null,
  parent: string | undefined
): (string | undefined)[] {
  const out: (string | undefined)[] = []
  for (const i of sources.items.values()) {
    if (i.kind !== kind || sources.parents.get(i.path) !== parent) continue
    if (parent === undefined && !inGroup(i.group, group)) continue
    out.push(i.order)
  }
  return out
}

/** What closing a task does to the open steps under it, at any depth, in
 * the tree's order: each moves to the same standing, done or dropped, on
 * the same value where its own move offers it, else on its one value; one
 * with several and not that one is left as it is, as is a suggestion. A
 * decision that closes nothing moves none. */
export function closing(
  sources: Sources,
  action: ActionName,
  path: string,
  value: string
): PatchWrite[] {
  const own: ActionName | undefined =
    action === "complete"
      ? "complete"
      : action === "wontDo" || action === "dismiss"
        ? "wontDo"
        : undefined
  if (!own) return []
  return descendantsOf(sources, path).flatMap((step) => {
    if (step.standing !== "open") return []
    const values = step.actions[own]
    const chosen = values.includes(value)
      ? value
      : values.length === 1
        ? values[0]
        : undefined
    if (chosen === undefined) return []
    return [patch(step, { [step.collection.status.property]: chosen })]
  })
}

/** A task moved to another group (null: none): its group set, out of its
 * parent where it had one, after the last task at the top of the group;
 * each step under it moved to the group too where its own differs. */
export function moving(
  sources: Sources,
  path: string,
  to: string | null
): PatchWrite[] {
  const item = sources.items.get(path)
  const c = item?.collection
  if (!item || !c || c.viewOnly || !c.group) return []
  if (to !== null && sources.held.get(to)?.kind !== c.group.kind) return []
  const link = to ?? "none"
  if (item.group === link) return []
  const props: Record<string, unknown> = {}
  if (item.heldGroup !== link) props[c.group.property] = to
  if (c.parent && item.parentRef !== undefined) props[c.parent] = null
  if (c.order) {
    const position = positionAfter(
      positionsUnder(sources, c.kind, to, undefined)
    )
    if (position !== item.order) props[c.order] = position
  }
  return [
    patch(item, props),
    ...descendantsOf(sources, path)
      .filter((step) => step.heldGroup !== link)
      .map((step) => patch(step, { [c.group!.property]: to })),
  ].filter((w) => Object.keys(w.properties).length > 0)
}

/** A task made a step of `parent`, or with null a task of its own at the
 * top of the group it is drawn in: its parent set, after the last of its
 * new siblings, in its parent's group, each step under it moved there too
 * where its own group differs. Nothing where `parent` is the task or under
 * it, is of another kind, or the collection has no parent reading; a
 * parent that was gone is only cleared, its place kept. With `after`, one
 * of its new siblings, it goes right after that one (an outdent, after the
 * task it left). */
export function stepping(
  sources: Sources,
  path: string,
  parent: string | null,
  after?: string
): PatchWrite[] {
  const item = sources.items.get(path)
  const c = item?.collection
  if (!item || !c || c.viewOnly || !c.parent) return []
  const target = parent ?? undefined
  let group = item.group
  if (target !== undefined) {
    const up = sources.items.get(target)
    if (!up || up.kind !== item.kind || isWithin(sources.parents, target, path))
      return []
    group = up.group
  }
  const drawn = sources.parents.get(path)
  if (drawn === target && !(target === undefined && item.parentRef)) return []
  const props: Record<string, unknown> = {}
  const value = written(group)
  if (c.group && value !== undefined && item.heldGroup !== group)
    props[c.group.property] = value
  if (item.parentRef !== target) props[c.parent] = parent
  if (c.order && drawn !== target) {
    const anchor = after ? sources.items.get(after) : undefined
    let position: string
    if (anchor) {
      const siblings = [...sources.items.values()]
        .filter(
          (i) =>
            i.kind === item.kind &&
            i.path !== path &&
            sources.parents.get(i.path) === target &&
            i.group === group
        )
        .sort(byOwnerOrder)
      const at = siblings.findIndex((i) => i.path === after)
      position = positionBetween(anchor.order, siblings[at + 1]?.order)
    } else
      position = positionAfter(
        positionsUnder(sources, item.kind, value ?? null, target)
      )
    if (position !== item.order) props[c.order] = position
  }
  return [
    patch(item, props),
    ...(c.group && value !== undefined
      ? descendantsOf(sources, path)
          .filter((step) => step.heldGroup !== group)
          .map((step) => patch(step, { [c.group!.property]: value }))
      : []),
  ].filter((w) => Object.keys(w.properties).length > 0)
}

/** Out of the task it is a step of, right after it. */
export function outdenting(sources: Sources, path: string): PatchWrite[] {
  const parent = sources.parents.get(path)
  if (parent === undefined) return []
  return stepping(sources, path, sources.parents.get(parent) ?? null, parent)
}

/** The app's own lists, as held: each with its parent reference as
 * written and its place in the tree. */
function ownLists(sources: Sources): Envelope[] {
  return [...sources.held.values()].filter((r) => r.kind === ownListKind)
}

function positionOf(r: Envelope): string | undefined {
  const v = r.properties.position
  return typeof v === "string" && v !== ""
    ? v
    : typeof v === "number" && Number.isFinite(v)
      ? String(v)
      : undefined
}

/** The positions of the app's own lists inside `parent` (undefined: at
 * the top). */
function listPositionsUnder(sources: Sources, parent: string | undefined) {
  return ownLists(sources)
    .filter((r) => sources.parents.get(`${r.kind}/${r.id}`) === parent)
    .map(positionOf)
}

/** A new list of the app's own at an id the device chose, after the last
 * of the lists inside `inside` (null: at the top). */
export function newList(
  sources: Sources,
  name: string,
  id: string,
  inside: string | null
): CreateWrite {
  const properties: Record<string, unknown> = {
    name,
    position: positionAfter(listPositionsUnder(sources, inside ?? undefined)),
  }
  if (inside) properties.parent = inside
  return {
    op: "create",
    path: `${ownListKind}/${id}`,
    kind: ownListKind,
    id,
    properties,
  }
}

/** A list of the app's own moved under another (null: to the top), after
 * the last list there. Nothing where `under` is the list or inside it. */
export function movingList(
  sources: Sources,
  path: string,
  under: string | null
): PatchWrite[] {
  const r = sources.held.get(path)
  if (!r || r.kind !== ownListKind) return []
  const target = under ?? undefined
  if (target !== undefined) {
    if (sources.held.get(target)?.kind !== ownListKind) return []
    if (isWithin(sources.parents, target, path)) return []
  }
  const drawn = sources.parents.get(path)
  const held = referenceValue(r.properties.parent)
  if (drawn === target && !(target === undefined && held)) return []
  const props: Record<string, unknown> = {}
  if (held !== target) props.parent = under
  if (drawn !== target) {
    const position = positionAfter(listPositionsUnder(sources, target))
    if (position !== positionOf(r)) props.position = position
  }
  return Object.keys(props).length
    ? [patch({ path, kind: r.kind, id: r.id, version: r.version }, props)]
    : []
}

/** The lists whose parent reference names `path`, in the lists' order. */
export function listsInside(sources: Sources, path: string): Envelope[] {
  const order = groupOrder(
    sources.declarations.get(ownListKind)?.definition,
    sources.held
  )
  return ownLists(sources)
    .filter((r) => referenceValue(r.properties.parent) === path)
    .sort((a, b) => order(`${a.kind}/${a.id}`, `${b.kind}/${b.id}`))
}

/** Deleting a list of the app's own: every list that names it as its
 * parent moved up to its own parent (null: to the top) first, one patch
 * each, in their order, then the delete. A list's parent does not
 * cascade, so nothing under it goes with it but its own tasks. */
export function deletingList(sources: Sources, path: string): TreeWrite[] {
  const r = sources.held.get(path)
  if (!r || r.kind !== ownListKind) return []
  const up = sources.parents.get(path)
  return [
    ...listsInside(sources, path).map((child) => {
      const at = `${child.kind}/${child.id}`
      return patch(
        { path: at, kind: child.kind, id: child.id, version: child.version },
        { parent: up === undefined || up === at ? null : up }
      )
    }),
    { op: "delete", path, kind: r.kind, id: r.id, ifVersion: r.version },
  ]
}

/** The steps the server deletes with a task, wherever each sits; none where
 * the kind's parent reference does not cascade, and those steps stay, drawn
 * at the top. */
export function deletedWithTask(sources: Sources, path: string): Item[] {
  return cascadeOf(sources.items, [path])
}

/** Every task deleting a list of the app's own takes with it: the tasks
 * whose own reference names it, and every step the cascade reaches from
 * them. A list's parent does not cascade, so no list goes with it, nor the
 * tasks of the lists inside it. */
export function deletedWithList(sources: Sources, path: string): Item[] {
  const own = [...sources.items.values()].filter(
    (i) =>
      i.heldGroup === path &&
      cascades(i.collection, i.collection.group?.property)
  )
  return [
    ...own,
    ...cascadeOf(
      sources.items,
      own.map((i) => i.path)
    ),
  ]
}
