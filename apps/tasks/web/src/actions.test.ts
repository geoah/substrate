import { SubstrateClient } from "@substrate/client"
import {
  MemoryStorage,
  Outbox,
  RecordWrites,
  steadyConnectivity,
  type RepositoryStorage,
} from "@substrate/local"
import type { Writes } from "@substrate/react"
import { FakeSubstrate, until } from "@substrate/testing"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { makeActions, pendingOf, type TaskDraft } from "./actions"
import type { Declaration, Envelope } from "./sources"
import { buildModel } from "./state"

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
const ownTasks = cases["../../contract/own-tasks.json"]
const task = "substrate.reamde.dev/tasks/task"
const t7 = `${task}/t7`

let fake: FakeSubstrate
let storage: RepositoryStorage
let outboxes: Outbox[]

beforeEach(() => {
  fake = new FakeSubstrate()
  vi.stubGlobal("fetch", fake.fetch)
  storage = new MemoryStorage()
  outboxes = []
})

afterEach(async () => {
  for (const o of outboxes) await o.close()
  vi.unstubAllGlobals()
})

/** The kit's outbox over the fake, as the app opens it. */
function outbox(): Outbox {
  const o = new Outbox({
    client: new SubstrateClient(fake.origin, "tok"),
    storage,
    connectivity: steadyConnectivity,
    backoff: [5],
  })
  outboxes.push(o)
  return o
}

/** The kit's writes onto an outbox, as `useWrites` makes them. */
function writesOn(o: Outbox): Writes {
  const keep = async (
    make: () => ReturnType<typeof RecordWrites.edit>,
    id: string
  ) => {
    await o.write(make())
    return { kept: true as const, id, shown: undefined }
  }
  return {
    create: (kind, id, props) =>
      keep(() => RecordWrites.create(kind, id, props), id),
    change: (kind, id, props) =>
      keep(() => RecordWrites.change(kind, id, props), id),
    edit: (kind, id, props, seen, opts) =>
      keep(() => RecordWrites.edit(kind, id, props, seen, opts?.hold), id),
    remove: (kind, id) => keep(() => RecordWrites.delete(kind, id), id),
  }
}

function actionsOn(
  c: Case,
  o: Outbox,
  over: {
    refuse?: (title: string, why: string) => void
    window?: number
    /** Takes a change to the app's own lists, by its record's id. */
    list?: (id: string, fields: Record<string, unknown>) => void
  } = {}
) {
  const model = buildModel({
    declarations: c.declarations,
    records: c.records,
    grant: c.grant,
    now: new Date(c.now),
    timeZone: c.timeZone,
    listed: true,
  })
  const typed = {
    create: () =>
      Promise.resolve({ kept: true as const, id: "", shown: undefined }),
    change: () =>
      Promise.resolve({ kept: true as const, id: "", shown: undefined }),
    edit: () =>
      Promise.resolve({ kept: true as const, id: "", shown: undefined }),
    remove: () =>
      Promise.resolve({ kept: true as const, id: "", shown: undefined }),
  }
  return makeActions({
    model,
    tasks: typed,
    lists: {
      ...typed,
      change: (id, fields) => {
        over.list?.(id, { ...fields })
        return typed.change()
      },
    },
    writes: writesOn(o),
    decisions: {
      pending: () => pendingOf(o.getSnapshot().entries),
      withdraw: (id) => o.withdraw(id),
      parked: () =>
        new Set(o.getSnapshot().parked.map((e) => `${e.kind}/${e.recordID}`)),
    },
    keep: (w) => o.write(w).then(() => true),
    refuse: over.refuse ?? (() => {}),
    undoWindow: over.window ?? 80,
  })
}

const tick = (ms: number) => new Promise((r) => setTimeout(r, ms))

describe("a decision", () => {
  it("is an edit on the version seen, held in the outbox through its window", async () => {
    fake.seed(task, "t7", { name: "Reply", status: "proposed" })
    const o = outbox()
    const actions = actionsOn(ownTasks, o, { window: 5000 })
    actions.act(t7, "accept", { edits: { priority: "high" } })
    await until(() => o.getSnapshot().waiting === 1)
    expect(o.getSnapshot().entries).toMatchObject([
      {
        method: "PATCH",
        kind: task,
        recordID: "t7",
        properties: { status: "open", priority: "high" },
        baseVersion: 1,
        guarded: false,
        tag: "accept",
      },
    ])
    expect(o.getSnapshot().entries[0].holdUntil).toBeGreaterThan(Date.now())
    expect(pendingOf(o.getSnapshot().entries).get(t7)?.action).toBe("accept")
    // A second press in the window is no second decision.
    actions.act(t7, "accept")
    await tick(20)
    expect(o.getSnapshot().waiting).toBe(1)
    expect(fake.writes()).toEqual([])
  })

  it("parks as a conflict when another device moved the record, never writing over it", async () => {
    fake.seed(task, "t7", { name: "Reply", status: "proposed" })
    // Another device dismissed it meanwhile: the record is at version 2.
    fake.change(task, "t7", { status: "abandoned" })
    const o = outbox()
    const actions = actionsOn(ownTasks, o)
    actions.act(t7, "accept")
    await until(() => o.getSnapshot().parked.length === 1, 2000, "the park")
    const patch = fake.requests.filter((r) => r.method === "PATCH")
    expect(patch).toHaveLength(1)
    expect(patch[0].body).toEqual({
      properties: { status: "open" },
      ifVersion: 1,
    })
    expect(o.getSnapshot().parked[0]).toMatchObject({ conflict: true })
    expect(fake.live(task, "t7")?.properties.status).toBe("abandoned")
    // It is not sent again on its own.
    await o.flush()
    expect(fake.requests.filter((r) => r.method === "PATCH")).toHaveLength(1)
  })

  it("writes nothing when undone within its window", async () => {
    fake.seed(task, "t7", { name: "Reply", status: "proposed" })
    const o = outbox()
    const actions = actionsOn(ownTasks, o, { window: 150 })
    actions.act(t7, "accept")
    await until(() => o.getSnapshot().waiting === 1)
    expect(await actions.undo(t7)).toBe(true)
    expect(o.getSnapshot().waiting).toBe(0)
    await tick(300)
    expect(fake.writes()).toEqual([])
  })

  it("writes once when its window passes", async () => {
    fake.seed(task, "t7", { name: "Reply", status: "proposed" })
    const o = outbox()
    const actions = actionsOn(ownTasks, o, { window: 60 })
    actions.act(t7, "dismiss")
    await until(() => fake.writes().length === 1, 2000, "the window")
    await tick(100)
    expect(fake.writes()).toEqual([`PATCH ${t7}`])
    expect(fake.live(task, "t7")?.properties.status).toBe("abandoned")
  })

  it("outlives a reload before its window closes, and is sent once at its moment", async () => {
    fake.seed(task, "t7", { name: "Reply", status: "proposed" })
    const first = outbox()
    actionsOn(ownTasks, first, { window: 200 }).act(t7, "accept")
    await until(() => first.getSnapshot().waiting === 1)
    await first.close()
    const second = outbox()
    await second.ready
    expect(pendingOf(second.getSnapshot().entries).get(t7)?.action).toBe(
      "accept"
    )
    expect(fake.writes()).toEqual([])
    await until(() => fake.writes().length === 1, 2000, "the moment")
    await tick(100)
    expect(fake.writes()).toEqual([`PATCH ${t7}`])
  })

  it("is sent at once by a reload after its window closed", async () => {
    fake.seed(task, "t7", { name: "Reply", status: "proposed" })
    const first = outbox()
    actionsOn(ownTasks, first, { window: 30 }).act(t7, "accept")
    await until(() => first.getSnapshot().waiting === 1)
    await first.close()
    await tick(60)
    const second = outbox()
    await second.ready
    expect(pendingOf(second.getSnapshot().entries).size).toBe(0)
    await until(() => fake.writes().length === 1, 2000, "the send")
    await tick(50)
    expect(fake.writes()).toEqual([`PATCH ${t7}`])
  })

  it("asks which value where the move has several", async () => {
    const o = outbox()
    const c = cases["../../contract/two-destinations.json"]
    const { choosingStore } = await import("./actions")
    actionsOn(c, o).act("ada.example.com/flow/ticket/k1", "accept")
    expect(choosingStore.get()?.choices).toEqual(["backlog", "active"])
    choosingStore.set(undefined)
    expect(o.getSnapshot().waiting).toBe(0)
  })
})

describe("a new task", () => {
  const errand = "ada.example.com/home/errand"
  const edges = cases["../../contract/edges.json"]
  /** The edges case with new tasks saved to its errands. */
  const toErrands: Case = {
    ...edges,
    records: [
      ...edges.records,
      {
        kind: "substrate.reamde.dev/tasks/preference",
        id: "p",
        version: 1,
        createdAt: edges.now,
        properties: { newTasks: errand },
      },
    ],
  }
  const draft: TaskDraft = {
    name: "Post the parcel",
    notes: "",
    link: "",
    dueKind: "none",
    priority: "high",
  }

  it("goes from quick add to the collection Save new tasks to names, through its readings", async () => {
    const o = outbox()
    actionsOn(toErrands, o).quickAdd("Post the parcel")
    await until(() => fake.writes().length === 1, 2000, "the create")
    expect(fake.writes()[0]).toMatch(new RegExp(`^PUT ${errand}/`))
    expect(fake.requests.at(-1)?.body).toEqual({
      properties: { name: "Post the parcel" },
      ifVersion: 0,
    })
  })

  it("goes from the editor there too", async () => {
    const o = outbox()
    const kept = await actionsOn(toErrands, o).save(undefined, draft, () => {})
    expect(kept).toBe(true)
    expect(o.getSnapshot().entries).toMatchObject([
      {
        method: "PUT",
        kind: errand,
        properties: { name: "Post the parcel", priority: "high" },
      },
    ])
  })

  it("is refused, with the reason, where the collection cannot take it", async () => {
    const second = cases["../../contract/second-collection.json"]
    const toChores: Case = {
      ...second,
      records: [
        ...second.records,
        {
          kind: "substrate.reamde.dev/tasks/preference",
          id: "p",
          version: 1,
          createdAt: second.now,
          properties: { newTasks: "ada.example.com/work/chore" },
        },
      ],
    }
    const o = outbox()
    const said: string[] = []
    const actions = actionsOn(toChores, o, {
      refuse: (title, why) => said.push(`${title}: ${why}`),
    })
    actions.quickAdd("Mow the lawn")
    let editor: string | undefined
    const kept = await actions.save(
      undefined,
      draft,
      (why, title) => (editor = `${title}: ${why}`)
    )
    expect(kept).toBe(false)
    const words =
      "Can't add a task: Chores has no title Substrate Tasks writes."
    expect(said).toEqual([words])
    expect(editor).toBe(words)
    expect(o.getSnapshot().waiting).toBe(0)
  })
})

describe("steps and lists inside lists", () => {
  const nesting = cases["../../contract/nesting.json"]
  const step = (id: string) => `${task}/${id}`
  const list = (id: string) => `substrate.reamde.dev/tasks/list/${id}`
  const seedAll = () => {
    for (const r of nesting.records) fake.seed(r.kind, r.id, r.properties)
  }

  it("closes a task's open steps with it, held through its window, and one Undo takes them all back", async () => {
    seedAll()
    const o = outbox()
    const actions = actionsOn(nesting, o, { window: 5000 })
    actions.complete(step("t1"))
    await until(() => o.getSnapshot().waiting === 4)
    expect(
      o.getSnapshot().entries.map((e) => [e.recordID, e.properties, e.tag])
    ).toEqual([
      ["t1", { status: "done" }, "complete"],
      ["t2", { status: "done" }, `complete ${step("t1")}`],
      ["t4", { status: "done" }, `complete ${step("t1")}`],
      ["t5", { status: "done" }, `complete ${step("t1")}`],
    ])
    const pending = pendingOf(o.getSnapshot().entries)
    expect(pending.get(step("t4"))).toMatchObject({
      action: "complete",
      under: step("t1"),
    })
    expect(await actions.undo(step("t1"))).toBe(true)
    await until(() => o.getSnapshot().waiting === 0)
    expect(fake.writes()).toEqual([])
  })

  it("moves the lists inside a list up before it goes, in that order", async () => {
    seedAll()
    const o = outbox()
    const actions = actionsOn(nesting, o)
    const { deletingListStore } = await import("./state")
    actions.deleteList(list("l1"))
    expect(deletingListStore.get()).toBe(list("l1"))
    actions.confirmDeleteList(true)
    await until(() => fake.writes().length === 3, 2000, "the writes")
    expect(fake.writes()).toEqual([
      `PATCH ${list("l2")}`,
      `PATCH ${list("l4")}`,
      `DELETE ${list("l1")}`,
    ])
    expect(
      fake.live(list("l2").split("/").slice(0, 3).join("/"), "l2")?.properties
        .parent
    ).toBeUndefined()
  })

  it("keeps the task and its steps in one write, so an Undo at once takes them all back", async () => {
    seedAll()
    const o = outbox()
    const kept = vi.spyOn(o, "write")
    const actions = actionsOn(nesting, o, { window: 5000 })
    actions.complete(step("t1"))
    await until(() => o.getSnapshot().waiting > 0)
    expect(o.getSnapshot().waiting).toBe(4)
    expect(kept).toHaveBeenCalledTimes(1)
    expect(await actions.undo(step("t1"))).toBe(true)
    await until(() => o.getSnapshot().waiting === 0)
    expect(fake.writes()).toEqual([])
  })

  it("keeps a list while the move of a list inside it is refused", async () => {
    seedAll()
    fake.fail({ method: "PATCH", path: /list\/l2$/ }, 422, {
      error: { code: "invalid", message: "Not this." },
    })
    const o = outbox()
    const actions = actionsOn(nesting, o)
    actions.deleteList(list("l1"))
    actions.confirmDeleteList(true)
    await until(() => o.getSnapshot().parked.length === 1, 2000, "the refusal")
    await tick(50)
    expect(fake.writes()).not.toContain(`DELETE ${list("l1")}`)
    expect(o.getSnapshot().entries.map((e) => e.method)).toContain("DELETE")

    // Asked again while that waits on the owner, it says so and writes
    // nothing.
    const said: string[] = []
    const again = actionsOn(nesting, o, {
      refuse: (title, why) => said.push(`${title}: ${why}`),
    })
    const before = o.getSnapshot().entries.length
    again.deleteList(list("l1"))
    again.confirmDeleteList(true)
    expect(said).toEqual([
      "“Work” was not deleted: a change to “Launch” waits on you in Settings.",
    ])
    expect(o.getSnapshot().entries).toHaveLength(before)
  })

  it("puts a list dragged past quiet ones no row draws right by the one it was dropped at", () => {
    const flat: Case = {
      ...ownTasks,
      records: ["a", "b", "c", "d"].map((id, i) => ({
        kind: "substrate.reamde.dev/tasks/list",
        id,
        version: 1,
        createdAt: ownTasks.now,
        properties: { name: id, position: String(i + 1) },
      })),
    }
    // b and c are quiet, so the rows are a and d: d dropped first goes
    // before a, and a dropped last goes after d.
    const moved: unknown[] = []
    const actions = actionsOn(flat, outbox(), {
      list: (id, fields) => moved.push([id, fields]),
    })
    actions.reorderList(list("d"), 0, [list("a"), list("d")])
    actions.reorderList(list("a"), 1, [list("a"), list("d")])
    expect(moved).toEqual([
      ["d", { position: "0" }],
      ["a", { position: "5" }],
    ])
  })

  it("makes a task a step of the one above it, and takes a step out after its task", async () => {
    seedAll()
    const o = outbox()
    const actions = actionsOn(nesting, o)
    await actions.indent(step("t4"), step("t2"))
    await actions.outdent(step("t5"))
    await until(() => fake.writes().length === 3, 2000, "the patches")
    expect(
      fake.requests
        .filter((r) => r.method === "PATCH")
        .map((r) => [
          r.path.split("/").at(-1),
          (r.body as { properties: unknown }).properties,
        ])
    ).toEqual([
      ["t4", { list: list("l2"), parent: step("t2"), position: "1" }],
      ["t5", { list: list("l2") }],
      ["t5", { list: list("l2"), parent: step("t1"), position: "3.5" }],
    ])
  })

  it("asks before a task with steps goes, then deletes it alone", async () => {
    seedAll()
    const o = outbox()
    const actions = actionsOn(nesting, o)
    const { deletingTaskStore } = await import("./state")
    actions.deleteTask(step("t7"))
    actions.deleteTask(step("t1"))
    expect(deletingTaskStore.get()).toBe(step("t1"))
    actions.confirmDeleteTask()
    expect(deletingTaskStore.get()).toBeUndefined()
    await until(() => fake.writes().length === 2, 2000, "the deletes")
    expect(fake.writes()).toEqual([
      `DELETE ${step("t7")}`,
      `DELETE ${step("t1")}`,
    ])
  })

  it("creates a new step after its parent's last, in its parent's list", async () => {
    const o = outbox()
    const { stepDraft } = await import("./actions")
    const m = buildModel({
      declarations: nesting.declarations,
      records: nesting.records,
      grant: nesting.grant,
      now: new Date(nesting.now),
      timeZone: nesting.timeZone,
      listed: true,
    })
    const created: Record<string, unknown>[] = []
    const typed = {
      create: (fields: Record<string, unknown>) => {
        created.push(fields)
        return Promise.resolve({
          kept: true as const,
          id: "",
          shown: undefined,
        })
      },
      change: () =>
        Promise.resolve({ kept: true as const, id: "", shown: undefined }),
      edit: () =>
        Promise.resolve({ kept: true as const, id: "", shown: undefined }),
      remove: () =>
        Promise.resolve({ kept: true as const, id: "", shown: undefined }),
    }
    const actions = makeActions({
      model: m,
      tasks: typed as never,
      lists: typed as never,
      writes: writesOn(o),
      decisions: {
        pending: () => pendingOf(o.getSnapshot().entries),
        withdraw: (id) => o.withdraw(id),
        parked: () =>
          new Set(o.getSnapshot().parked.map((e) => `${e.kind}/${e.recordID}`)),
      },
      keep: (w) => o.write(w).then(() => true),
      refuse: () => {},
    })
    const draft = { ...stepDraft(m, step("t1")), name: "Print the badges" }
    expect(await actions.save(undefined, draft, () => {})).toBe(true)
    expect(created).toEqual([
      expect.objectContaining({
        name: "Print the badges",
        list: list("l2"),
        parent: step("t1"),
        position: "5",
      }),
    ])
    // A parent deleted meanwhile is no parent: a task of its own instead.
    created.length = 0
    const gone = { ...draft, parent: step("t99") }
    expect(await actions.save(undefined, gone, () => {})).toBe(true)
    expect(created[0]).toMatchObject({ parent: undefined, position: "2" })
  })
})
