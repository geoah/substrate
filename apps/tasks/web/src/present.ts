import { kindStatus, standing } from "@substrate/client"
import type { Pending, Reschedule } from "./actions"
import {
  bandTitle,
  bands,
  civilDay,
  dayTitle,
  dayWords,
  dueWords,
  inSelection,
  isOpen,
  lateWords,
  listTitle,
  notesPreview,
  priorityWords,
  sortTasks,
  statusWords,
  taskTitle,
  type Band,
  type Priority,
  type Selection,
  type TaskItem,
  type TaskList,
  type Tone,
} from "./model"
import { deletedWithList, deletedWithTask, listsInside } from "./moves"
import {
  groupOrder,
  kindLabel,
  nameWords,
  ownListKind,
  ownTaskKind,
  propertyLabel,
  stepsOf,
  type Collection,
  type GroupSection,
} from "./sources"
import type { Settings, TasksModel } from "./state"
import { ancestorsOf, forest, isWithin, type TreeEntry } from "./tree"
import { words } from "./words"

/** The deepest a row is indented: one deeper is drawn at this indent, so a
 * deep tree still fits a phone. */
export const maxIndent = 3

/** What a task's row and page offer to move it among tasks. */
export type StepAction = "addStep" | "indent" | "outdent"

/** Whether a task offers Add Step, Indent and Outdent: open, of a
 * writable collection with a parent reading; Add Step also needs the
 * collection to take new tasks. */
export function stepsOffered(t: TaskItem, adding = true): boolean {
  const c = t.item.collection
  return isOpen(t) && !c.viewOnly && !!c.parent && (!adding || c.creatable)
}

/** Whether the app's own lists may sit inside one another: their kind, as
 * the server declares it, has a parent reading. */
export function listsNest(model: TasksModel): boolean {
  return !!model.sources.groupParents.get(ownListKind)
}

/** A group's name with the groups it is inside: "Work › Launch". */
export function groupPath(model: TasksModel, path: string): string {
  return words.nesting.path(
    [...ancestorsOf(model.sources.parents, path)]
      .reverse()
      .concat(path)
      .map((p) => {
        const l = model.list(p)
        return l ? listTitle(l) : words.lists.missing
      })
  )
}

/** A task's name with the tasks it is a step of: "Plan the launch › Call
 * the caterer". */
export function taskPath(model: TasksModel, path: string): string {
  return words.nesting.path(
    [...ancestorsOf(model.sources.parents, path)]
      .reverse()
      .concat(path)
      .map((p) => taskTitle(model.task(p) ?? { name: "" }))
  )
}

/** A kind's groups as their tree draws them, siblings in the kind's
 * order, what is under a group in `collapsed` left out. */
export function groupTree(
  model: TasksModel,
  kind: string,
  paths: readonly string[],
  collapsed?: ReadonlySet<string>
): TreeEntry<string>[] {
  const order = groupOrder(
    model.declaration(kind)?.definition,
    model.sources.held
  )
  return forest(paths, {
    path: (p) => p,
    parent: (p) => model.sources.parents.get(p),
    sort: (ps) => ps.sort(order),
    collapsed,
  })
}

/** The app's own lists as their tree draws them, each named with the lists
 * it is inside: the choices of a list. */
export function listChoices(
  model: TasksModel,
  kind = ownListKind
): { id: string; title: string }[] {
  const paths = [...model.groups.keys()].filter((p) => p.startsWith(`${kind}/`))
  return groupTree(model, kind, paths).map((e) => ({
    id: e.item,
    title: groupPath(model, e.item),
  }))
}

/** The words TasksPresenter writes for each screen, from the same state:
 * the screens draw these and decide nothing. */

export interface RowView {
  task: TaskItem
  title: string
  pending: boolean
  /** The decision in its window, where one is. */
  decision?: Pending
  /** What the round mark does: "Mark as Done", "Reopen", "Undo". */
  toggle: string
  /** Whether the mark does anything: a view-only collection's does not. */
  toggles: boolean
  due?: { text: string; tone: Tone }
  priority?: Priority
  /** Another collection's priority, in words, and whether it presses. */
  priorityLabel?: { text: string; pressing: boolean }
  /** The group it is in, where the column mixes groups. */
  listName?: string
  /** Its collection, where more than one is on. */
  collection?: string
  band?: Band
  /** Where it can be moved to from its row, where it waits on a day. */
  reschedule?: { title: string; options: { label: string; how: Reschedule }[] }
  /** Won't Do, where it waits on a decision. */
  decides: boolean
  /** A suggestion's row: when it was written, its Dismiss and Accept where
   * its collection is writable, and View only where it is not. */
  suggestion?: {
    written: string
    dismiss: boolean
    accept: boolean
    viewOnly: boolean
  }
  notes?: string
  /** The row read aloud: "Buy milk, due Today, priority High". */
  spoken: string
  /** How deep it is drawn in its list: 0 at the top, a step one deeper.
   * Always 0 where the column is no list. */
  depth: number
  /** How many steps in it is drawn: its depth, up to `maxIndent`. */
  indent: number
  /** Steps are drawn under it here: true shown, false hidden; undefined
   * where none are. */
  expanded?: boolean
  /** "Hide steps", "Show steps": what its disclosure does. */
  disclosure?: string
  /** "2 of 5": how many of its steps are done or dropped, whether they are
   * shown under it or not. */
  steps?: string
  /** "in Plan the trip": the task it is a step of, on a line of its own,
   * where that task is not drawn above it. */
  context?: string
  /** Add Step, Indent Task and Outdent Task, where each is offered;
   * Indent names the sibling drawn above it. */
  stepActions: { action: StepAction; label: string; above?: string }[]
}

/** A group's name for a row, a heading or a menu: the record's title, "No
 * list" for none, "Missing" for one gone. */
export function groupName(model: TasksModel, t: TaskItem): string | undefined {
  const g = t.item.group
  const c = t.item.collection
  if (c.waitingGroup) return words.group.outOfReach
  if (g === null || !c.group) return undefined
  if (g === "none")
    return words.lists.none(
      propertyLabel(c.declaration.definition, c.group.property)
    )
  if (g === "missing") return words.lists.missing
  const l = model.list(g)
  return l ? listTitle(l) : words.lists.missing
}

/** When a record was written, as a row says it ("2h ago", "yesterday",
 * "Fri", "3 Nov") and as a page says it ("2 hours ago"). */
export function writtenWords(at: string, now: Date, long = false): string {
  const t = new Date(at)
  const minutes = Math.round((now.getTime() - t.getTime()) / 60_000)
  if (minutes < 1) return "just now"
  if (minutes < 60)
    return long
      ? minutes === 1
        ? "1 minute ago"
        : `${minutes} minutes ago`
      : `${minutes}m ago`
  const days = Math.round(
    (new Date(civilDay(now)).getTime() - new Date(civilDay(t)).getTime()) /
      86_400_000
  )
  if (days < 1) {
    const hours = Math.floor(minutes / 60)
    return long
      ? hours === 1
        ? "1 hour ago"
        : `${hours} hours ago`
      : `${hours}h ago`
  }
  if (days === 1) return "yesterday"
  if (days < 7)
    return new Intl.DateTimeFormat(undefined, {
      weekday: long ? "long" : "short",
    }).format(t)
  return new Intl.DateTimeFormat(undefined, {
    day: "numeric",
    month: "short",
    year: t.getFullYear() === now.getFullYear() ? undefined : "numeric",
  }).format(t)
}

export function row(
  task: TaskItem,
  opts: {
    now: Date
    pending?: Pending
    model?: TasksModel
    /** The column mixes groups: each row names its own. */
    mixed?: boolean
    band?: Band
    /** Where a list's tree places it; elsewhere it is drawn on its own,
     * its parent named as its context. */
    entry?: TreeEntry<TaskItem>
    /** Its sibling drawn above it in the tree, which Indent makes it a
     * step of. */
    above?: TaskItem
  }
): RowView {
  const { now, band, model, entry } = opts
  const decision = opts.pending
  const pending = decision !== undefined
  const today = civilDay(now)
  let due = task.due ? dueWords(task.due, now) : undefined
  // On Needs you a late task says how late, not when it was due: the day
  // is in the decision its row offers.
  if (band === "lateOrUrgent" && task.due && due?.tone === "overdue")
    due = { text: lateWords(task.due, now), tone: "overdue" }
  const priority =
    task.own && task.priority !== "none" ? task.priority : undefined
  const priorityLabel =
    !task.own && task.priorityLabel
      ? { text: task.priorityLabel, pressing: task.pressing }
      : undefined
  const listName = opts.mixed && model ? groupName(model, task) : undefined
  const collection =
    model && model.sources.enabled.length > 1
      ? task.item.collection.label.plural
      : undefined
  const title = taskTitle(task)
  const spoken = [title]
  const writable = !task.item.collection.viewOnly
  const proposed = task.status === "proposed"
  if (decision) spoken.push(`${words.undo[decision.action]}, tap to undo`)
  else if (task.status !== "open") spoken.push(statusWords[task.status])
  if (due)
    spoken.push(
      due.tone === "overdue" && band === "lateOrUrgent"
        ? due.text
        : `due ${due.text}`
    )
  if (priority) spoken.push(`priority ${priorityWords[priority]}`)
  if (priorityLabel) spoken.push(`priority ${priorityLabel.text}`)
  if (listName) spoken.push(`in ${listName}`)
  if (collection) spoken.push(collection)
  if (task.description) spoken.push("has notes")
  const deciding = band === "lateOrUrgent" && !pending && writable
  const done = decision?.action === "complete"
  // Its place among tasks: how deep its list draws it, its disclosure, how
  // far its steps are, and what it is a step of where that is not drawn
  // above it.
  const depth = entry?.depth ?? 0
  const expanded = entry?.hasChildren ? entry.expanded : undefined
  const counted = model && stepsOf(model.sources, task.id)
  const steps = counted
    ? words.nesting.steps(counted.closed, counted.of)
    : undefined
  const context =
    model && task.parent && entry?.under !== task.parent
      ? words.nesting.context(
          taskTitle(model.task(task.parent) ?? { name: "" })
        )
      : undefined
  if (context) spoken.splice(1, 0, context)
  if (steps) spoken.push(`${steps} steps done`)
  const stepActions: RowView["stepActions"] = []
  if (!pending && stepsOffered(task, false)) {
    if (task.item.collection.creatable)
      stepActions.push({ action: "addStep", label: words.nesting.addStep })
    if (entry && opts.above && opts.above.kind === task.kind)
      stepActions.push({
        action: "indent",
        label: words.nesting.indent,
        above: opts.above.id,
      })
    if (entry && task.parent)
      stepActions.push({ action: "outdent", label: words.nesting.outdent })
  }
  return {
    depth,
    indent: Math.min(depth, maxIndent),
    expanded,
    disclosure:
      expanded === undefined
        ? undefined
        : expanded
          ? words.nesting.hideSteps
          : words.nesting.showSteps,
    steps,
    context,
    stepActions,
    task,
    title,
    pending,
    decision,
    toggle: done ? "Undo" : isOpen(task) ? "Mark as Done" : "Reopen",
    toggles:
      done ||
      (isOpen(task)
        ? task.item.actions.complete.length > 0
        : task.item.actions.reopen.length > 0),
    due,
    priority,
    priorityLabel,
    listName,
    collection,
    band,
    reschedule:
      deciding &&
      (task.own || task.item.collection.due || task.item.collection.dueDay)
        ? reschedule(task, today)
        : undefined,
    decides: deciding && task.item.actions.wontDo.length > 0,
    suggestion: proposed
      ? {
          written: writtenWords(task.item.createdAt, now),
          dismiss: task.item.actions.dismiss.length > 0,
          accept: task.item.actions.accept.length > 0,
          viewOnly: task.item.collection.viewOnly,
        }
      : undefined,
    notes: task.description ? notesPreview(task.description) : undefined,
    spoken: spoken.join(", "),
  }
}

/** The days to move a task that waits on one to: today where it is late,
 * tomorrow, a week on, or a day picked. */
function reschedule(task: TaskItem, today: string): RowView["reschedule"] {
  const options: { label: string; how: Reschedule }[] = []
  if (!task.due || task.due.day !== today)
    options.push({ label: "Today", how: "today" })
  options.push({ label: "Tomorrow", how: "tomorrow" })
  const week = new Date()
  week.setDate(week.getDate() + 7)
  options.push({ label: dayWords(civilDay(week), today), how: "nextWeek" })
  options.push({ label: "Pick a Day…", how: "pickDay" })
  return { title: task.due ? "Move" : "Pick a Day", options }
}

/** The queue row on Needs you and a group: how many suggestions wait. */
export interface QueueRow {
  title: string
  detail: string
  count: number
}

export interface ListView {
  selection: Selection
  title: string
  summary: { headline: string; detail?: string; overdue?: string }
  /** How many open tasks it holds, those under a hidden task among them. */
  count: number
  /** "in Work › Launch": the groups a group is inside, where it is inside
   * one. */
  context?: string
  /** "New List Inside…", on a list of the app's own. */
  newListInside?: string
  /** Where a list of the app's own sits: "Inside", with "Top Level" and
   * each list it may move under, never itself or a list inside it. */
  inside?: {
    label: string
    selected: string
    options: { id: string; title: string }[]
  }
  /** Needs you's chips, All first, then the pins; empty elsewhere. */
  chips: {
    id: string
    title: string
    count?: number
    selection?: Selection
    selected: boolean
  }[]
  /** The bands Needs you's rows fall in, those with rows alone. */
  bands: { band: Band; title: string; count: number }[]
  clear?: string
  /** The suggestions waiting, on Needs you and a group, where any do. */
  queue?: QueueRow
  /** Needs you's one counted row of the open tasks with no date. */
  noDate?: QueueRow
  open: RowView[]
  openTitle: string
  closed: RowView[]
  closedTitle: string
  showsClosed: boolean
  toggleClosed: string
  quickAdd?: string
  newTask: string
  reorders: boolean
  orderNote?: string
  empty?: { title: string; message: string }
  /** The list's own: Rename List…, Delete List…. */
  list?: TaskList
  /** A group's kind and status, and whether it is pinned. */
  group?: { kind: string; reference: string; pinned: boolean }
  /** The queue's Select, where it lists suggestions. */
  selects: boolean
}

function queueRow(n: number): QueueRow | undefined {
  return n > 0
    ? {
        title: words.queueRow.title(n),
        detail: words.queueRow.detail,
        count: n,
      }
    : undefined
}

/** A group record's status in words, where its kind binds `lifecycle`, the
 * app knows its declaration, and the status says something: not where it
 * stands open, as every list at work does ("Active"). */
function groupStatus(model: TasksModel, path: string): string | undefined {
  const declaration = model.declaration(path.split("/").slice(0, 3).join("/"))
  const status = declaration ? kindStatus(declaration.definition) : undefined
  const value =
    status && model.sources.held.get(path)?.properties[status.property]
  return status &&
    typeof value === "string" &&
    value &&
    standing(status, value) !== "open"
    ? nameWords(value)
    : undefined
}

/** A group record's kind in words, with its status where it says
 * something. */
export function groupKind(model: TasksModel, path: string): string {
  const kind = path.split("/").slice(0, 3).join("/")
  return words.group.kind(
    kindLabel(kind, model.declaration(kind)).singular,
    groupStatus(model, path)
  )
}

export function presentList(
  selection: Selection,
  model: TasksModel,
  settings: Settings,
  filter: Selection | undefined,
  pending: ReadonlyMap<string, Pending>,
  now: Date,
  collapsed: ReadonlySet<string> = new Set()
): ListView {
  if (selection.kind === "needs") return needsYou(model, filter, pending, now)
  if (selection.kind === "suggestions" || selection.kind === "noDate")
    return queue(selection, model, pending, now)
  const order = settings.order
  const showsClosed = settings.showCompleted
  const tasks = model.tasks.filter((t) => inSelection(t, selection))
  // A list draws its tasks as a tree, each section its own: a step under
  // its task where that is in the same section, else at the top.
  const drawn = (ts: TaskItem[], sort: (ts: TaskItem[]) => TaskItem[]) =>
    forest(ts, {
      path: (t) => t.id,
      parent: (t) => t.parent,
      sort,
      collapsed,
    })
  const latest = (ts: TaskItem[]) =>
    ts.sort(
      (a, b) =>
        (b.completedAt?.getTime() ?? 0) - (a.completedAt?.getTime() ?? 0) ||
        (b.id > a.id ? 1 : -1)
    )
  const openTasks = tasks.filter(isOpen)
  const open = drawn(openTasks, (ts) => sortTasks(ts, order))
  const closed = drawn(
    tasks.filter((t) => !isOpen(t)),
    latest
  )
  const collection =
    selection.kind === "list"
      ? undefined
      : model.collection(selection.collection)
  const list = selection.kind === "list" ? model.list(selection.id) : undefined
  const title = selectionTitle(selection, model)
  const rows = (entries: TreeEntry<TaskItem>[]) =>
    entries.map((entry, at) =>
      row(entry.item, {
        now,
        pending: pending.get(entry.item.id),
        model,
        entry,
        above: entries
          .slice(0, at)
          .findLast((e) => e.under === entry.under && e.depth === entry.depth)
          ?.item,
      })
    )
  const openRows = rows(open)
  const late = openRows.filter((r) => r.due?.tone === "overdue").length
  const own = list && model.lists.some((l) => l.id === list.id)
  const nests = own && listsNest(model)
  const parent =
    selection.kind === "list"
      ? model.sources.parents.get(selection.id)
      : undefined
  const suggested = model.tasks.filter(
    (t) =>
      t.status === "proposed" &&
      selection.kind === "list" &&
      t.item.group === selection.id
  ).length
  const ownCollection =
    selection.kind === "list" ? !!own : selection.collection === ownTaskKind
  const inbox = selection.kind === "inbox"
  return {
    selection,
    title,
    summary:
      selection.kind === "list"
        ? {
            headline: words.group.open(openTasks.length),
            detail: groupKind(model, selection.id),
          }
        : {
            headline: openTasks.length
              ? `${openTasks.length} to do`
              : "All done",
            overdue: late ? `${late} overdue` : undefined,
          },
    count: openTasks.length,
    context: parent
      ? words.nesting.context(groupPath(model, parent))
      : undefined,
    newListInside: nests ? words.nesting.newListInside : undefined,
    inside:
      nests && selection.kind === "list"
        ? {
            label: words.nesting.inside,
            selected: parent ?? "",
            options: [
              { id: "", title: words.nesting.topLevel },
              ...listChoices(model).filter(
                (o) => !isWithin(model.sources.parents, o.id, selection.id)
              ),
            ],
          }
        : undefined,
    chips: [],
    bands: [],
    queue: queueRow(suggested),
    open: openRows,
    openTitle: words.group.todo,
    closed: showsClosed ? rows(closed) : [],
    closedTitle: words.group.done,
    showsClosed,
    toggleClosed: showsClosed ? "Hide Completed" : "Show Completed",
    quickAdd: ownCollection
      ? inbox
        ? "Add a task"
        : `Add a task to ${title}`
      : undefined,
    newTask: "New Task",
    reorders:
      order === "manual" && ownCollection && selection.kind !== "missing",
    orderNote: order === "due" ? "Sorted by due date" : undefined,
    empty: openTasks.length
      ? undefined
      : inbox && collection
        ? {
            title: "No tasks",
            message: ownCollection
              ? "Tasks in no list show here. Tap + to add one."
              : `${collection.label.plural} in no group show here.`,
          }
        : {
            title: "No open tasks",
            message: ownCollection ? "Tap + to add a task." : "",
          },
    list: own ? list : undefined,
    group:
      selection.kind === "list"
        ? {
            kind: groupKind(model, selection.id),
            reference: selection.id.split("/").slice(0, 3).join("/"),
            pinned: model.sources.pins.includes(selection.id),
          }
        : undefined,
    selects: false,
  }
}

/** The suggestion queue, newest first, or the open tasks with no date,
 * the most urgent first. */
function queue(
  selection: Selection,
  model: TasksModel,
  pending: ReadonlyMap<string, Pending>,
  now: Date
): ListView {
  const suggestions = selection.kind === "suggestions"
  const paths = suggestions ? model.sources.suggestions : model.sources.noDate
  const open = paths
    .map((p) => model.task(p))
    .filter((t): t is TaskItem => !!t)
    .map((t) => row(t, { now, pending: pending.get(t.id), model, mixed: true }))
  return {
    selection,
    title: suggestions ? words.queue.title : words.noDateRow.title,
    summary: {
      headline: "",
      detail: suggestions ? words.queue.detail : words.noDateRow.detail,
    },
    count: open.length,
    chips: [],
    bands: [],
    open,
    openTitle: words.group.todo,
    closed: [],
    closedTitle: words.group.done,
    showsClosed: false,
    toggleClosed: "Show Completed",
    newTask: "New Task",
    reorders: false,
    empty: open.length
      ? undefined
      : suggestions
        ? { title: words.queue.emptyTitle, message: words.queue.emptyMessage }
        : { title: "All clear", message: "Every open task has a date." },
    selects:
      suggestions &&
      open.some((r) => r.suggestion?.accept || r.suggestion?.dismiss),
  }
}

/** Every open task across the collections in its band: what is late or
 * urgent, with the decisions on its row; what is coming this week; the
 * rest dated under Later; the undated in one counted row. The queue row
 * leads, and the chips narrow it to one pinned group. */
function needsYou(
  model: TasksModel,
  filter: Selection | undefined,
  pending: ReadonlyMap<string, Pending>,
  now: Date
): ListView {
  const { needsYou: n } = model.sources
  const narrowed = (t: TaskItem) =>
    !filter || (filter.kind === "list" && t.item.group === filter.id)
  const ranked = bands.flatMap((band) =>
    (band === "lateOrUrgent"
      ? n.lateOrUrgent
      : band === "comingUp"
        ? n.comingUp
        : n.later
    )
      .map((p) => model.task(p))
      .filter((t): t is TaskItem => !!t && narrowed(t))
      .map((task) => ({ task, band }))
  )
  const rows = ranked.map(({ task, band }) =>
    row(task, { now, pending: pending.get(task.id), model, mixed: true, band })
  )
  const headings = bands
    .map((band) => ({
      band,
      title: bandTitle[band],
      count: ranked.filter((r) => r.band === band).length,
    }))
    .filter((b) => b.count > 0)
  const openIn = (path: string) =>
    model.tasks.filter((t) => isOpen(t) && t.item.group === path).length
  const chips: ListView["chips"] = [
    { id: "all", title: "All", selected: !filter },
    ...model.sources.pins.map((path) => ({
      id: path,
      title: model.list(path)?.name || path,
      count: openIn(path),
      selection: { kind: "list" as const, id: path },
      selected: filter?.kind === "list" && filter.id === path,
    })),
  ]
  const noDate = model.tasks.filter(
    (t) => t.item.band === "noDate" && narrowed(t)
  ).length
  const suggestions = model.tasks.filter(
    (t) => t.status === "proposed" && narrowed(t)
  ).length
  const needing = headings[0]?.band === "lateOrUrgent"
  const narrowedTo =
    filter?.kind === "list" && model.lists.some((l) => l.id === filter.id)
      ? model.list(filter.id)?.name
      : undefined
  const anything = rows.length > 0 || noDate > 0 || suggestions > 0
  return {
    selection: { kind: "needs" },
    title: "Needs you",
    summary: {
      headline: needing ? `${headings[0].count} need you` : "Nothing needs you",
      detail: dayTitle(now),
    },
    count: rows.length,
    chips: chips.length > 1 ? chips : [],
    bands: headings,
    clear: anything && !needing ? "Nothing needs you right now." : undefined,
    queue: queueRow(suggestions),
    noDate: noDate
      ? {
          title: words.noDateRow.title,
          detail: words.noDateRow.detail,
          count: noDate,
        }
      : undefined,
    open: rows,
    openTitle: words.group.todo,
    closed: [],
    closedTitle: words.group.done,
    showsClosed: false,
    toggleClosed: "Show Completed",
    quickAdd: narrowedTo
      ? `Add a task for today to ${narrowedTo}`
      : "Add a task for today",
    newTask: "New Task",
    reorders: false,
    empty: anything
      ? undefined
      : !filter
        ? {
            title: "All clear",
            message: "Nothing is open. Tap + to add a task.",
          }
        : {
            title: "All clear",
            message: "Nothing is open here. Choose All to see every list.",
          },
    selects: false,
  }
}

/** A selection's title: Needs you, the queue, No date, a group's name,
 * "No list" or "Missing" for a collection, or a collection's own name
 * where it groups by nothing. */
export function selectionTitle(s: Selection, model: TasksModel): string {
  switch (s.kind) {
    case "needs":
      return "Needs you"
    case "suggestions":
      return words.queue.title
    case "noDate":
      return words.noDateRow.title
    case "list": {
      const l = model.list(s.id)
      return l ? listTitle(l) : words.lists.missing
    }
    case "missing":
      return words.lists.missing
    case "inbox": {
      const c = model.collection(s.collection)
      if (!c) return words.lists.none("list")
      return c.group
        ? words.lists.none(
            propertyLabel(c.declaration.definition, c.group.property)
          )
        : c.label.plural
    }
  }
}

/** The App menu's badge: how many open tasks are late or urgent. */
export function needsYouBadge(model: TasksModel): number {
  return model.sources.needsYou.badge
}

/** A sidebar row's open count, and how it is read aloud. */
export function openCount(model: TasksModel, s: Selection) {
  const open =
    s.kind === "needs"
      ? model.sources.needsYou.badge
      : s.kind === "suggestions"
        ? model.sources.suggestions.length
        : s.kind === "noDate"
          ? model.sources.noDate.length
          : model.tasks.filter((t) => isOpen(t) && inSelection(t, s)).length
  const noun = s.kind === "suggestions" ? "suggestion" : "open task"
  return { open, words: open === 1 ? `1 ${noun}` : `${open} ${noun}s` }
}

/** A group's row in Lists: drawn in its tree where `entry` places it,
 * else on its own, named with the groups it is inside. */
export interface GroupRowView {
  selection: Selection
  title: string
  detail?: string
  /** Its own open tasks: what is inside it counts there. */
  open: number
  pinned: boolean
  own: boolean
  /** How deep its tree draws it: 0 at the top. */
  depth: number
  /** How many steps in it is drawn: its depth, up to `maxIndent`. */
  indent: number
  /** Groups are drawn inside it: true shown, false hidden; undefined where
   * none are. */
  expanded?: boolean
  /** "Hide lists inside", "Show lists inside". */
  disclosure?: string
  /** The group it is drawn under, by path: a drag moves a row among the
   * rows that share it. */
  parent?: string
}

/** One section of Lists: a group kind, headed by its plural label with its
 * full reference under it, the trees holding open tasks, each collection's
 * none and missing rows, and how many more hold nothing open. */
export interface ListsSection {
  kind: string
  title: string
  reference: string
  /** Each top-level group holding open tasks, itself or in a group inside
   * it, with every group inside it under it whatever they hold; then none
   * and missing. A search's rows are every group it finds, each named with
   * the groups it is inside. */
  rows: GroupRowView[]
  /** The top-level groups with nothing open in them or anywhere inside
   * them, each as its tree draws it, behind "N more with nothing open" (N
   * counting every group there, hidden or not). */
  more: GroupRowView[]
  moreTitle?: string
  /** How many groups of the kind there are, hidden or not. */
  total: number
}

export function presentLists(
  model: TasksModel,
  query = "",
  collapsed: ReadonlySet<string> = new Set()
): {
  search: string
  pinned: GroupRowView[]
  sections: ListsSection[]
  /** Collections that group by nothing: one list of each's every task. */
  ungrouped: {
    selection: Selection
    title: string
    reference: string
    open: number
  }[]
} {
  const q = query.trim().toLowerCase()
  const matches = (title: string) => !q || title.toLowerCase().includes(q)
  const byKind = new Map<string, GroupSection[]>()
  for (const g of model.sources.groups) {
    const list = byKind.get(g.kind) ?? []
    list.push(g)
    byKind.set(g.kind, list)
  }
  const pins = new Set(model.sources.pins)
  const ownLists = new Set(model.lists.map((l) => l.id))
  const groupRow = (
    path: string,
    open: number,
    at?: TreeEntry<string>
  ): GroupRowView => {
    const expanded = at?.hasChildren ? at.expanded : undefined
    const l = model.list(path)
    return {
      selection: { kind: "list", id: path },
      title: at ? (l ? listTitle(l) : path) : groupPath(model, path),
      detail: groupKind(model, path),
      open,
      pinned: pins.has(path),
      own: ownLists.has(path),
      depth: at?.depth ?? 0,
      indent: Math.min(at?.depth ?? 0, maxIndent),
      expanded,
      disclosure:
        expanded === undefined
          ? undefined
          : expanded
            ? words.nesting.hideLists
            : words.nesting.showLists,
      parent: at?.under,
    }
  }
  const sections: ListsSection[] = []
  for (const [kind, groups] of byKind) {
    const label = kindLabel(kind, model.declaration(kind))
    const open = new Map<string, number>()
    for (const g of groups)
      for (const r of g.rows)
        open.set(r.group, (open.get(r.group) ?? 0) + r.open)
    const openOf = (path: string) => open.get(path) ?? 0
    const all = [...model.groups.keys()].filter((p) => p.startsWith(`${kind}/`))
    // A group inside another stays in its tree, the one place it is drawn
    // by its own name: a tree with anything open is drawn whole, and the
    // rest wait behind "more", each a tree too.
    const rootOf = (path: string) =>
      ancestorsOf(model.sources.parents, path).at(-1) ?? path
    const busy = new Set(all.filter((p) => openOf(p) > 0).map(rootOf))
    const quiet = all.filter((p) => !busy.has(rootOf(p)))
    const tree = (paths: string[]) =>
      groupTree(model, kind, paths, collapsed).map((e) =>
        groupRow(e.item, openOf(e.item), e)
      )
    // A search finds every group of the kind, hidden or not, each named
    // with the groups it is inside.
    const rows: GroupRowView[] = q
      ? groupTree(model, kind, all)
          .map((e) => groupRow(e.item, openOf(e.item)))
          .filter((r) => matches(r.title))
      : tree(all.filter((p) => busy.has(rootOf(p))))
    for (const g of groups) {
      const c = model.collection(g.collection)!
      const reference = propertyLabel(c.declaration.definition, g.property)
      const none = g.rows.find((r) => r.group === "none")
      const missing = g.rows.find((r) => r.group === "missing")
      const noneTitle = words.lists.none(reference)
      const loose = { pinned: false, own: false, depth: 0, indent: 0 }
      if ((none || g.collection === ownTaskKind) && matches(noneTitle))
        rows.push({
          ...loose,
          selection: { kind: "inbox", collection: g.collection },
          title: noneTitle,
          detail: words.lists.noneDetail(reference),
          open: none?.open ?? 0,
        })
      if (missing && matches(words.lists.missing))
        rows.push({
          ...loose,
          selection: { kind: "missing", collection: g.collection },
          title: words.lists.missing,
          detail: words.lists.missingDetail(reference),
          open: missing.open,
        })
    }
    const more = q ? [] : tree(quiet)
    if (!rows.length && !more.length && q) continue
    sections.push({
      kind,
      title: label.plural,
      reference: kind,
      rows,
      more,
      moreTitle: more.length ? words.lists.more(quiet.length) : undefined,
      total: all.length,
    })
  }
  const pinned = model.sources.pins
    .filter((path) => model.list(path))
    .map((path) =>
      groupRow(
        path,
        model.tasks.filter((t) => isOpen(t) && t.item.group === path).length
      )
    )
    .filter((r) => matches(r.title))
    .map((r) => ({ ...r, pinned: true }))
  const ungrouped = model.sources.enabled
    .filter((c: Collection) => !c.group && matches(c.label.plural))
    .map((c) => ({
      selection: { kind: "inbox" as const, collection: c.kind },
      title: c.label.plural,
      reference: c.kind,
      open: model.tasks.filter((t) => t.kind === c.kind && isOpen(t)).length,
    }))
  const plurals = [...byKind.keys()].map(
    (k) => kindLabel(k, model.declaration(k)).plural
  )
  return {
    search: words.lists.search(plurals.length ? plurals : ["Lists"]),
    pinned,
    sections,
    ungrouped,
  }
}

/** The question before a list is deleted, naming what goes with it: every
 * task the server's cascade reaches, the steps under its tasks among them
 * wherever they sit, and where the lists inside it move. No promise of a
 * restore: the server's next sweep, within minutes, purges the list and
 * the tasks it owns. */
export function deleteListQuestion(model: TasksModel, list: TaskList) {
  const gone = deletedWithList(model.sources, list.id)
  const steps = gone.filter((i) => i.parentRef !== undefined).length
  const inside = listsInside(model.sources, list.id).length
  const up = model.sources.parents.get(list.id)
  const message = [words.deleteList.tasks(gone.length, steps)]
  if (inside)
    message.push(
      words.deleteList.lists(
        inside,
        up ? listTitle(model.list(up) ?? { name: "" }) : undefined
      )
    )
  return {
    title: words.deleteList.title(list.name),
    message: message.join(" "),
    confirm: words.deleteList.confirm(gone.length),
    cancel: words.deleteList.cancel,
  }
}

/** The question before a task with steps is deleted: the server deletes
 * every step under it, wherever it sits. None for a task without. */
export function deleteTaskQuestion(model: TasksModel, task: TaskItem) {
  const n = deletedWithTask(model.sources, task.id).length
  if (!n) return undefined
  return {
    title: words.deleteTask.title(task.name, n),
    message: words.deleteTask.message(n),
    confirm: words.deleteTask.confirm(n),
    cancel: words.deleteTask.cancel,
  }
}
