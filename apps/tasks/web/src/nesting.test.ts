import { describe, expect, it } from "vitest"
import { parentChoices } from "./actions"
import {
  deleteListQuestion,
  deleteTaskQuestion,
  listChoices,
  presentList,
  presentLists,
  taskPath,
} from "./present"
import type { Declaration, Envelope } from "./sources"
import { buildModel, collapsedStore, setExpanded, type Settings } from "./state"
import { words } from "./words"

interface Case {
  now: string
  timeZone: string
  grant: string[]
  declarations: Declaration[]
  records: Envelope[]
}

const cases = import.meta.glob<Case>("../../contract/*.json", {
  eager: true,
  import: "default",
})
const nesting = cases["../../contract/nesting.json"]
const task = (id: string) => `substrate.reamde.dev/tasks/task/${id}`
const list = (id: string) => `substrate.reamde.dev/tasks/list/${id}`

const settings: Settings = {
  remind: false,
  remindHour: 9,
  order: "manual",
  showCompleted: false,
}

const model = buildModel({
  declarations: nesting.declarations,
  records: nesting.records,
  grant: nesting.grant,
  now: new Date(nesting.now),
  timeZone: nesting.timeZone,
  listed: true,
})
const now = new Date(nesting.now)

function view(
  selection: Parameters<typeof presentList>[0],
  collapsed: ReadonlySet<string> = new Set(),
  over: Partial<Settings> = {}
) {
  return presentList(
    selection,
    model,
    { ...settings, ...over },
    undefined,
    new Map(),
    now,
    collapsed
  )
}

describe("a list's steps", () => {
  it("draws each under its task, indented a step per depth", () => {
    const v = view({ kind: "list", id: list("l2") })
    expect(
      v.open.map((r) => [r.task.id, r.depth, r.indent, r.disclosure])
    ).toEqual([
      [task("t1"), 0, 0, "Hide steps"],
      [task("t2"), 1, 1, undefined],
      [task("t4"), 1, 1, "Hide steps"],
      [task("t5"), 2, 2, undefined],
    ])
    // Shown under it, a task's steps say nothing of how far they are, and
    // a step drawn under its task names none.
    expect(v.open.map((r) => [r.steps, r.context])).toEqual([
      [undefined, undefined],
      [undefined, undefined],
      [undefined, undefined],
      [undefined, undefined],
    ])
    expect(v.count).toBe(4)
    expect(v.summary.headline).toBe("4 open")
  })

  it("hides them under a task the owner closed, and says how far they are", () => {
    const v = view({ kind: "list", id: list("l2") }, new Set([task("t1")]))
    expect(v.open.map((r) => r.task.id)).toEqual([task("t1")])
    expect(v.open[0]).toMatchObject({
      expanded: false,
      disclosure: "Show steps",
      steps: "1 of 3",
    })
    expect(v.open[0].spoken).toBe("Plan the launch, 1 of 3 steps done")
    // What is hidden still counts.
    expect(v.count).toBe(4)
  })

  it("offers Add Step, Indent beside the sibling above, and Outdent for a step", () => {
    const v = view({ kind: "list", id: list("l2") })
    const actions = (id: string) =>
      v.open
        .find((r) => r.task.id === task(id))!
        .stepActions.map((a) => [a.label, a.above])
    expect(actions("t1")).toEqual([["Add Step", undefined]])
    expect(actions("t2")).toEqual([
      ["Add Step", undefined],
      ["Outdent Task", undefined],
    ])
    expect(actions("t4")).toEqual([
      ["Add Step", undefined],
      ["Indent Task", task("t2")],
      ["Outdent Task", undefined],
    ])
  })

  it("draws a closed step whose task is open at the top, naming its task", () => {
    const v = view({ kind: "list", id: list("l2") }, new Set(), {
      showCompleted: true,
    })
    expect(v.closed.map((r) => [r.task.id, r.depth, r.context])).toEqual([
      [task("t3"), 0, "in Plan the launch"],
    ])
  })

  it("draws a step on its own where the column is no list, naming its task", () => {
    const v = view({ kind: "noDate" })
    const of = (id: string) => v.open.find((r) => r.task.id === task(id))!
    expect(v.open.every((r) => r.depth === 0)).toBe(true)
    expect(of("t2").context).toBe("in Plan the launch")
    expect(of("t5").context).toBe("in Call the caterer")
    expect(of("t1")).toMatchObject({ context: undefined, steps: "1 of 3" })
    expect(of("t2").spoken).toMatch(/^Write the brief, in Plan the launch/)
    expect(of("t4").stepActions.map((a) => a.action)).toEqual(["addStep"])
  })
})

describe("lists inside lists", () => {
  it("draws each list with open tasks under the list it is inside", () => {
    const section = presentLists(model).sections[0]
    expect(
      section.rows.map((r) => [r.title, r.depth, r.open, r.disclosure])
    ).toEqual([
      ["Work", 0, 0, "Hide lists inside"],
      ["Launch", 1, 4, undefined],
      ["Home", 0, 5, undefined],
      ["Loop A", 0, 0, "Hide lists inside"],
      ["Loop B", 1, 1, undefined],
      ["No list", 0, 0, undefined],
    ])
    // The quiet ones, each named with the lists it is inside.
    expect(section.more.map((r) => r.title)).toEqual([
      "Work › Launch › Launch week",
      "Work › Archive",
      "Orphan",
    ])
    expect(section.moreTitle).toBe("3 more with nothing open")
  })

  it("hides what is inside a list the owner closed", () => {
    const rows = presentLists(model, "", new Set([list("l1")])).sections[0].rows
    expect(rows.map((r) => [r.title, r.expanded, r.disclosure])).toEqual([
      ["Work", false, "Show lists inside"],
      ["Home", undefined, undefined],
      ["Loop A", true, "Hide lists inside"],
      ["Loop B", undefined, undefined],
      ["No list", undefined, undefined],
    ])
  })

  it("finds every list on a search, each by its path", () => {
    const rows = presentLists(model, "launch").sections[0].rows
    expect(rows.map((r) => [r.title, r.depth])).toEqual([
      ["Work › Launch", 0],
      ["Work › Launch › Launch week", 0],
    ])
  })

  it("names a list inside another on its page, and offers where it may move", () => {
    const v = view({ kind: "list", id: list("l2") })
    expect(v.context).toBe("in Work")
    expect(v.newListInside).toBe("New List Inside…")
    expect(v.inside).toEqual({
      label: "Inside",
      selected: list("l1"),
      options: [
        { id: "", title: "Top Level" },
        { id: list("l1"), title: "Work" },
        { id: list("l4"), title: "Work › Archive" },
        { id: list("l3"), title: "Home" },
        { id: list("l5"), title: "Loop A" },
        { id: list("l6"), title: "Loop A › Loop B" },
        { id: list("l7"), title: "Orphan" },
      ],
    })
    expect(view({ kind: "list", id: list("l1") }).context).toBeUndefined()
  })

  it("names every list a choice offers by its path, as their tree draws them", () => {
    expect(listChoices(model).map((o) => o.title)).toEqual([
      "Work",
      "Work › Launch",
      "Work › Launch › Launch week",
      "Work › Archive",
      "Home",
      "Loop A",
      "Loop A › Loop B",
      "Orphan",
    ])
  })
})

describe("the editor's Parent", () => {
  it("offers the open tasks of the list chosen, never the task or a step under it", () => {
    const t2 = model.task(task("t2"))!
    expect(
      parentChoices(model, t2.kind, list("l2"), t2).map((t) =>
        taskPath(model, t.id)
      )
    ).toEqual([
      "Plan the launch",
      "Plan the launch › Call the caterer",
      "Plan the launch › Call the caterer › Compare menus",
    ])
    const t1 = model.task(task("t1"))!
    expect(parentChoices(model, t1.kind, list("l2"), t1)).toEqual([])
  })
})

describe("deleting", () => {
  it("counts every task a list's cascade reaches, and says where its lists go", () => {
    expect(deleteListQuestion(model, model.list(list("l2"))!)).toEqual({
      title: "Delete “Launch”?",
      message:
        "Its 6 tasks, 5 steps among them, are deleted with it. Its 1 list moves up to “Work”.",
      confirm: "Delete List and 6 Tasks",
      cancel: "Cancel",
    })
    expect(deleteListQuestion(model, model.list(list("l1"))!)).toMatchObject({
      message: "The list has no tasks. Its 2 lists move to the top level.",
      confirm: "Delete List",
    })
    expect(deleteListQuestion(model, model.list(list("l3"))!).message).toBe(
      "Its 7 tasks, 3 steps among them, are deleted with it."
    )
  })

  it("asks before a task with steps goes, and not before one without", () => {
    expect(deleteTaskQuestion(model, model.task(task("t1"))!)).toEqual({
      title: "Delete “Plan the launch” and its 5 steps?",
      message: "Its 5 steps are deleted with it, wherever they are.",
      confirm: "Delete Task and 5 Steps",
      cancel: "Cancel",
    })
    expect(deleteTaskQuestion(model, model.task(task("t4"))!)).toEqual({
      title: "Delete “Call the caterer” and its step?",
      message: "Its 1 step is deleted with it.",
      confirm: "Delete Task and 1 Step",
      cancel: "Cancel",
    })
    expect(deleteTaskQuestion(model, model.task(task("t7"))!)).toBeUndefined()
  })
})

describe("what the owner hid", () => {
  it("is kept on this device", () => {
    setExpanded(task("t1"), false)
    expect(collapsedStore.get().has(task("t1"))).toBe(true)
    expect(
      JSON.parse(localStorage.getItem("substrate.tasks.collapsed")!)
    ).toEqual([task("t1")])
    setExpanded(task("t1"), true)
    expect(collapsedStore.get().has(task("t1"))).toBe(false)
    expect(localStorage.getItem("substrate.tasks.collapsed")).toBe("[]")
  })
})

describe("the contract's words for nesting", () => {
  it("says steps and lists inside lists", () => {
    expect(words.nesting.path(["Work", "Launch"])).toBe("Work › Launch")
    expect(words.nesting.context("Plan the trip")).toBe("in Plan the trip")
    expect(words.nesting.steps(2, 5)).toBe("2 of 5")
    expect([
      words.nesting.hideSteps,
      words.nesting.showSteps,
      words.nesting.addStep,
      words.nesting.indent,
      words.nesting.outdent,
      words.nesting.parent,
      words.nesting.none,
      words.nesting.hideLists,
      words.nesting.showLists,
      words.nesting.newListInside,
      words.nesting.inside,
      words.nesting.topLevel,
    ]).toEqual([
      "Hide steps",
      "Show steps",
      "Add Step",
      "Indent Task",
      "Outdent Task",
      "Parent",
      "None",
      "Hide lists inside",
      "Show lists inside",
      "New List Inside…",
      "Inside",
      "Top Level",
    ])
    expect(words.deleteList.tasks(4, 1)).toBe(
      "Its 4 tasks, 1 step among them, are deleted with it."
    )
    expect(words.deleteList.lists(2, "Work")).toBe(
      "Its 2 lists move up to “Work”."
    )
    expect(words.deleteList.lists(1)).toBe("Its 1 list moves to the top level.")
    expect(words.naming).toMatchObject({
      newTitle: "New List",
      renameTitle: "Rename List",
      field: "Name",
      message: "A task list's name, such as Groceries or Home.",
      add: "Add",
      rename: "Rename",
      cancel: "Cancel",
    })
    expect(words.naming.inside("Work")).toBe("It goes inside “Work”.")
  })
})
