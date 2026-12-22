/** The words of the screens over every collection, as the contract writes
 * them once for every platform (apps/tasks/contract/README.md, Words):
 * TasksPresenter says the same. A count of one takes the singular. */

const count = (n: number, one: string, many: string) =>
  n === 1 ? `1 ${one}` : `${n} ${many}`

export const words = {
  queueRow: {
    title: (n: number) => count(n, "suggestion", "suggestions"),
    detail: "Tasks waiting for you to accept or dismiss",
  },
  noDateRow: {
    title: "No date",
    detail: "Open tasks with no due date",
  },
  queue: {
    title: "Suggestions",
    detail: "Accept one to put it on your list, or dismiss it.",
    select: "Select",
    emptyTitle: "No suggestions",
    emptyMessage: "Suggested tasks show here until you accept or dismiss them.",
  },
  suggestionRow: {
    meta: (collection: string, written: string) => `${collection} · ${written}`,
    dismiss: "Dismiss",
    accept: "Accept",
  },
  suggestion: {
    heading: (collection: string, written: string) =>
      `Suggestion in ${collection} · written ${written}`,
    details: "Details",
    collection: "Collection",
    dismiss: "Dismiss",
    accept: "Accept",
  },
  chooser: {
    accept: "Accept as",
    dismiss: "Dismiss as",
    complete: "Done as",
    wontDo: "Won't do as",
    reopen: "Reopen as",
    cancel: "Cancel",
  },
  select: {
    select: "Select",
    picked: (n: number) => `${n} selected`,
    accept: "Accept",
    dismiss: "Dismiss",
    cancel: "Cancel",
  },
  undo: {
    accept: "Accepted",
    dismiss: "Dismissed",
    complete: "Done",
    wontDo: "Won't do",
    action: "Undo",
  },
  lists: {
    /** The group kinds' plural labels, lower case, joined. */
    search: (plurals: string[]) => `Search ${joined(plurals.map(lower))}`,
    pinned: "Pinned",
    none: (reference: string) => `No ${lower(reference)}`,
    noneDetail: (reference: string) => `Tasks with no ${lower(reference)}`,
    missing: "Missing",
    missingDetail: (reference: string) =>
      `Tasks whose ${lower(reference)} is gone or out of reach`,
    more: (n: number) => `${n} more with nothing open`,
    /** The section of the collections that are on and group by nothing. */
    ungrouped: "Collections",
  },
  group: {
    kind: (label: string, status?: string) =>
      status ? `${label} · ${status}` : label,
    open: (n: number) => `${n} open`,
    todo: "To Do",
    /** A task's group while its kind waits on the owner's approval. */
    outOfReach: "Out of reach",
    done: "Done",
    pin: "Pin",
    unpin: "Unpin",
  },
  settings: {
    collections: "Collections",
    on: (n: number) => `${n} on`,
  },
  collections: {
    title: "Collections",
    detail:
      "Every collection of yours with a done state. Turn one on to see its tasks here; Substrate Tasks then asks to change them.",
    showFrom: "Show tasks from",
    open: (n: number) => `${n} open`,
    suggested: (n: number) => `${n} suggested`,
    groupedBy: (reference: string) => `grouped by ${lower(reference)}`,
    viewOnly: "View only",
    footer:
      "Turning a collection off only hides it here. Its tasks stay where they are.",
    saveTo: "Save new tasks to",
    newTasks: "New tasks",
  },
  collection: {
    groupBy: "Group by",
    nothing: "Nothing",
    nothingDetail: "One list of every task",
    states: "How its states read",
    proposed: "Suggestion",
    open: "Open",
    done: "Done",
    dropped: "Dropped",
    fields: "Fields the app shows",
    title: "Title",
    due: "Due",
    dueDay: "Due day",
    priority: "Priority",
    order: "Order",
    none: "None",
  },
  /** Steps under tasks and lists inside lists. */
  nesting: {
    /** What joins a task's or a list's name to what it is inside. */
    path: (names: readonly string[]) => names.join(" › "),
    context: (parent: string) => `in ${parent}`,
    steps: (closed: number, of: number) => `${closed} of ${of}`,
    hideSteps: "Hide steps",
    showSteps: "Show steps",
    addStep: "Add Step",
    indent: "Indent Task",
    outdent: "Outdent Task",
    parent: "Parent",
    none: "None",
    hideLists: "Hide lists inside",
    showLists: "Show lists inside",
    newListInside: "New List Inside…",
    inside: "Inside",
    topLevel: "Top Level",
  },
  /** The question that names a new list, or renames one. */
  naming: {
    newTitle: "New List",
    renameTitle: "Rename List",
    field: "Name",
    message: "A task list's name, such as Groceries or Home.",
    inside: (list: string) => `It goes inside “${list}”.`,
    add: "Add",
    rename: "Rename",
    cancel: "Cancel",
  },
  deleteList: {
    title: (name: string) => `Delete ${name ? `“${name}”` : "this list"}?`,
    tasks: (n: number, steps: number) =>
      n === 0
        ? "The list has no tasks."
        : n === 1
          ? "Its 1 task is deleted with it."
          : steps === 0
            ? `Its ${n} tasks are deleted with it.`
            : `Its ${n} tasks, ${count(steps, "step", "steps")} among them, are deleted with it.`,
    lists: (n: number, parent?: string) =>
      `${n === 1 ? "Its 1 list moves" : `Its ${n} lists move`} ${
        parent === undefined ? "to the top level" : `up to “${parent}”`
      }.`,
    confirm: (n: number) =>
      n === 0
        ? "Delete List"
        : n === 1
          ? "Delete List and 1 Task"
          : `Delete List and ${n} Tasks`,
    cancel: "Cancel",
    /** A delete not made, and why: a list inside it has a change of its own
     * the server refused. */
    refused: (name: string) =>
      `${name ? `“${name}”` : "The list"} was not deleted`,
    held: (inside: string) =>
      `a change to ${inside ? `“${inside}”` : "a list inside it"} waits on you in Settings.`,
  },
  deleteTask: {
    title: (name: string, n: number) => {
      const task = name ? `“${name}”` : "this task"
      return n === 1
        ? `Delete ${task} and its step?`
        : `Delete ${task} and its ${n} steps?`
    },
    message: (n: number) =>
      n === 1
        ? "Its 1 step is deleted with it."
        : `Its ${n} steps are deleted with it, wherever they are.`,
    confirm: (n: number) =>
      n === 1 ? "Delete Task and 1 Step" : `Delete Task and ${n} Steps`,
    cancel: "Cancel",
  },
  /** A view-only collection's suggestion row, in place of its decisions. */
  viewOnly: "View only",
  /** A new task "Save new tasks to" cannot take, before the reason. */
  create: {
    refused: "Can't add a task",
  },
  /** A row whose decision the server refused, waiting in Settings. */
  notSaved: "Not saved",
  notSavedDetail:
    "It changed elsewhere since you saw it, or your server refused it. Settings has what to do.",
  approval: {
    ask: (collection: string) =>
      `Substrate Tasks needs your approval to change your ${collection}.`,
    approve: "Approve",
    refused: (collection: string) =>
      `Not approved. ${collection} stays view only.`,
    readAsk: (groupKindPlural: string) =>
      `Substrate Tasks needs your approval to read your ${groupKindPlural}.`,
    readRefused: (collection: string) =>
      `Not approved. ${collection} stays ungrouped.`,
  },
} as const

function lower(text: string): string {
  return text.toLowerCase()
}

/** "lists", "lists and projects", "lists, projects and areas". */
function joined(parts: string[]): string {
  if (parts.length <= 1) return parts[0] ?? ""
  return `${parts.slice(0, -1).join(", ")} and ${parts.at(-1)}`
}
