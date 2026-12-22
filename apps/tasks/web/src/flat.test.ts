import { describe, expect, it } from "vitest"
import { makeActions } from "./actions"
import { deleteListQuestion, presentList, presentLists } from "./present"
import type { Declaration, Envelope } from "./sources"
import { buildModel, type Settings } from "./state"

/** Tasks and lists with no parent: what a repository holds whose owner
 * never made a step or a list inside a list. Every value here is what the
 * app drew and wrote before it knew of either, so nesting changes nothing
 * for them but what a test below names. */

interface Case {
  now: string
  timeZone: string
  grant: string[]
  declarations: Declaration[]
  records: Envelope[]
}

const flat = import.meta.glob<Case>("../../contract/own-tasks.json", {
  eager: true,
  import: "default",
})["../../contract/own-tasks.json"]
const taskKind = "substrate.reamde.dev/tasks/task"
const listKind = "substrate.reamde.dev/tasks/list"
const task = (id: string) => `${taskKind}/${id}`
const list = (id: string) => `${listKind}/${id}`
const now = new Date(flat.now)

const model = buildModel({
  declarations: flat.declarations,
  records: flat.records,
  grant: flat.grant,
  now,
  timeZone: flat.timeZone,
  listed: true,
})
const settings: Settings = {
  remind: false,
  remindHour: 9,
  order: "manual",
  showCompleted: true,
}
const view = (selection: Parameters<typeof presentList>[0]) =>
  presentList(selection, model, settings, undefined, new Map(), now)

/** The app's writes, noted instead of sent. */
function noted() {
  const log: unknown[] = []
  const kept = { kept: true as const, id: "", shown: undefined }
  const on = (kind: string) => ({
    create: (fields: unknown) => (log.push(["create", kind, fields]), kept),
    change: (id: string, fields: unknown) => (
      log.push(["change", `${kind}/${id}`, fields]),
      kept
    ),
    edit: (id: string, fields: unknown) => (
      log.push(["edit", `${kind}/${id}`, fields]),
      kept
    ),
    remove: (id: string) => (log.push(["remove", `${kind}/${id}`]), kept),
  })
  const actions = makeActions({
    model,
    tasks: on(taskKind) as never,
    lists: on(listKind) as never,
    writes: {
      create: (k: string, _id: string, p: unknown) =>
        Promise.resolve(on(k).create(p)),
      change: (k: string, id: string, p: unknown) =>
        Promise.resolve(on(k).change(id, p)),
      edit: (k: string, id: string, p: unknown) =>
        Promise.resolve(on(k).edit(id, p)),
      remove: (k: string, id: string) => Promise.resolve(on(k).remove(id)),
    },
    keep: (w) => {
      for (const e of w.entries)
        log.push([e.method, `${e.kind}/${e.recordID}`, e.properties ?? null])
      return Promise.resolve(true)
    },
    decisions: {
      pending: () => new Map(),
      withdraw: () => Promise.resolve(true),
      parked: () => new Set(),
    },
    refuse: (title, why) => log.push([title, why]),
  })
  return { log, actions }
}

describe("tasks and lists with no parent", () => {
  it("have none in the case these tests read", () => {
    expect(flat.records.filter((r) => "parent" in r.properties)).toEqual([])
  })

  it("draw the rows, words and order they always had", () => {
    const spoken = (s: Parameters<typeof presentList>[0]) =>
      view(s).open.map((r) => r.spoken)
    expect(spoken({ kind: "needs" })).toEqual([
      "Pay rent, 4 days late, priority Urgent, in Home",
      "Call the plumber, Late since 8:00 AM, priority High, in Home",
      "Renew the passport, priority Urgent, in No list",
      "Book the dentist, due Tomorrow, in Home",
      "Renew the insurance, due Mon, Nov 30, in Groceries",
    ])
    expect(spoken({ kind: "noDate" })).toEqual([
      "Replace the shower head, in Home",
      "Pick up the parcel, in Missing",
    ])
    expect(spoken({ kind: "list", id: list("l1") })).toEqual([
      "Pay rent, due Overdue: Thu, Nov 5, priority Urgent",
      "Call the plumber, due Overdue: Today, 8:00 AM, priority High",
      "Replace the shower head",
      "Book the dentist, due Tomorrow",
    ])
    const groceries = view({ kind: "list", id: list("l2") })
    expect(groceries.closed.map((r) => r.spoken)).toEqual([
      "Water the plants, Done",
    ])
    expect(groceries.summary).toEqual({
      headline: "1 open",
      detail: "Task list · Done",
    })
  })

  it("draw no step, indent, disclosure or parent", () => {
    for (const s of [
      { kind: "needs" },
      { kind: "noDate" },
      { kind: "list", id: list("l1") },
      { kind: "list", id: list("l2") },
    ] as const) {
      const v = view(s)
      expect(v.context).toBeUndefined()
      for (const r of [...v.open, ...v.closed]) {
        expect([r.depth, r.indent]).toEqual([0, 0])
        expect([r.steps, r.context, r.disclosure]).toEqual([
          undefined,
          undefined,
          undefined,
        ])
      }
    }
  })

  it("draw the lists as before, without the status of one that is open", () => {
    const [section] = presentLists(model).sections
    expect(section.rows.map((r) => [r.title, r.detail, r.open])).toEqual([
      ["Home", "Task list", 4],
      ["Groceries", "Task list · Done", 1],
      ["No list", "Tasks with no list", 1],
      ["Missing", "Tasks whose list is gone or out of reach", 1],
    ])
    expect(section.rows.every((r) => r.depth === 0 && !r.disclosure)).toBe(true)
    expect(section.more).toEqual([])
  })

  it("ask the same before a list goes", () => {
    expect(deleteListQuestion(model, model.list(list("l1"))!)).toEqual({
      title: "Delete “Home”?",
      message: "Its 4 tasks are deleted with it.",
      confirm: "Delete List and 4 Tasks",
      cancel: "Cancel",
    })
  })

  it("ask the same of an empty list, one with one task and one with no name", () => {
    const ask = (name: string, tasks: number) => {
      const m = buildModel({
        declarations: flat.declarations,
        records: [
          { ...flat.records.find((r) => r.id === "l1")!, properties: { name } },
          ...flat.records.filter((r) => r.kind === taskKind).slice(0, tasks),
        ],
        grant: flat.grant,
        now,
        timeZone: flat.timeZone,
        listed: true,
      })
      return deleteListQuestion(m, m.list(list("l1"))!)
    }
    expect(ask("Home", 0)).toMatchObject({
      title: "Delete “Home”?",
      message: "The list has no tasks.",
      confirm: "Delete List",
    })
    expect(ask("Home", 1)).toMatchObject({
      message: "Its 1 task is deleted with it.",
      confirm: "Delete List and 1 Task",
    })
    expect(ask("", 0).title).toBe("Delete this list?")
  })

  it("write what they always wrote, and nothing beside it", async () => {
    const { log, actions } = noted()
    actions.act(task("t1"), "complete")
    await Promise.resolve()
    void actions.move(task("t1"), list("l2"))
    void actions.move(task("t1"), list("l1"))
    actions.deleteTask(task("t1"))
    actions.reorderList(list("l1"), 1, [list("l1"), list("l2")])
    actions.deleteList(list("l1"))
    actions.confirmDeleteList(true)
    await new Promise((r) => setTimeout(r, 0))
    expect(log).toHaveLength(5)
    expect(log).toEqual(
      expect.arrayContaining([
        [
          expect.stringMatching(/^(edit|PATCH)$/),
          task("t1"),
          { status: "done" },
        ],
        ["PATCH", task("t1"), { list: list("l2"), position: "2" }],
        ["remove", task("t1")],
        ["change", list("l1"), { position: "3" }],
        ["DELETE", list("l1"), null],
      ])
    )
  })
})
