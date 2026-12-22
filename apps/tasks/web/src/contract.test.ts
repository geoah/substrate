import { describe, expect, it } from "vitest"
import { createFields, stepDraft } from "./actions"
import { writeTask } from "./model"
import {
  closing,
  deletingList,
  moving,
  movingList,
  newList,
  stepping,
  type TreeWrite,
} from "./moves"
import { ownDeclarations } from "./package"
import {
  actionNames,
  byOwnerOrder,
  command,
  readSources,
  stepsOf,
  type ActionName,
  type Declaration,
  type Envelope,
  type Sources,
} from "./sources"
import { buildModel } from "./state"
import { forest } from "./tree"

/** Every case in apps/tasks/contract, run as TasksKit's tests run them: the
 * model built from the case's input, compared with what it expects and
 * with each command's writes. */

interface Case {
  name: string
  now: string
  timeZone: string
  grant: string[]
  declarations: Declaration[]
  records: Envelope[]
  expect: {
    collections: unknown[]
    items: Record<string, unknown>
    needsYou: unknown
    suggestions: string[]
    groups: unknown[]
    pins?: string[]
    nesting?: {
      readings: unknown[]
      parents: Record<string, string>
      lists: unknown[]
      steps: Record<string, [number, number]>
    }
  }
  commands: {
    do: Partial<Record<ActionName, string>> & {
      to?: string | null
      edits?: Record<string, unknown>
      addStep?: string
      name?: string
      id?: string
      move?: string
      setParent?: string
      createList?: string
      inside?: string | null
      moveList?: string
      under?: string | null
      deleteList?: string
    }
    writes: unknown[]
    choices?: string[]
  }[]
}

const cases = Object.entries(
  import.meta.glob<Case>("../../contract/*.json", {
    eager: true,
    import: "default",
  })
).map(([file, c]) => [file.split("/").at(-1)!, c] as const)

describe("the Tasks contract", () => {
  it("has its cases", () => {
    expect(cases.length).toBeGreaterThanOrEqual(4)
  })

  describe.each(cases)("%s", (_, c) => {
    const model = () =>
      readSources({
        declarations: c.declarations,
        records: c.records,
        grant: c.grant,
        now: new Date(c.now),
        timeZone: c.timeZone,
      })

    it(`reads its collections: ${c.name}`, () => {
      expect(
        model().collections.map((x) => ({
          kind: x.kind,
          enabled: x.enabled,
          viewOnly: x.viewOnly,
          creatable: x.creatable,
          title: x.title,
          due: x.due,
          dueDay: x.dueDay,
          priority: x.priority,
          order: x.order,
          group: x.group,
        }))
      ).toEqual(c.expect.collections)
    })

    it("reads every item's standing, actions, group and band", () => {
      const items = model().items
      const got: Record<string, unknown> = {}
      for (const [path, i] of items)
        got[path] = {
          standing: i.standing,
          ...i.actions,
          group: i.group,
          band: i.band,
        }
      expect(got).toEqual(c.expect.items)
    })

    it("bands Needs you and queues the suggestions", () => {
      const m = model()
      expect(m.needsYou).toEqual(c.expect.needsYou)
      expect(m.suggestions).toEqual(c.expect.suggestions)
    })

    it("sections the groups and shows the pins", () => {
      const m = model()
      expect(
        m.groups.map((g) => ({
          collection: g.collection,
          kind: g.kind,
          rows: g.rows,
        }))
      ).toEqual(c.expect.groups)
      if (c.expect.pins) expect(m.pins).toEqual(c.expect.pins)
    })

    it("draws steps and lists inside lists as trees", () => {
      const want = c.expect.nesting
      if (!want) return
      const m = model()
      expect(
        m.collections.map((x) => ({
          collection: x.kind,
          parent: x.parent,
          groups: x.group ? (m.groupParents.get(x.group.kind) ?? null) : null,
        }))
      ).toEqual(want.readings)
      expect(Object.fromEntries(m.parents)).toEqual(want.parents)
      const lists = m.groups.flatMap((g) =>
        g.rows.map((r) => {
          const open = [...m.items.values()].filter(
            (i) =>
              i.kind === g.collection &&
              i.standing === "open" &&
              i.group === r.group
          )
          return {
            collection: g.collection,
            group: r.group,
            open: forest(open, {
              path: (i) => i.path,
              parent: (i) => m.parents.get(i.path),
              sort: (is) => is.sort(byOwnerOrder),
            }).map((e) => [e.item.path, e.depth]),
          }
        })
      )
      expect(lists).toEqual(want.lists)
      const steps: Record<string, [number, number]> = {}
      for (const path of m.items.keys()) {
        const s = stepsOf(m, path)
        if (s) steps[path] = [s.closed, s.of]
      }
      expect(steps).toEqual(want.steps)
    })

    it.each(c.commands.map((cmd, i) => [i, cmd] as const))(
      "command %i writes what it says",
      (_, cmd) => {
        const m = model()
        const action = actionNames.find((a) => cmd.do[a] !== undefined)
        if (!action) {
          expect(tree(cmd.do, m).map(wire)).toEqual(cmd.writes)
          return
        }
        const path = cmd.do[action]!
        const result = command(m.items.get(path), {
          action,
          path,
          to: cmd.do.to ?? undefined,
          edits: cmd.do.edits,
        })
        const writes =
          result.type === "write"
            ? [
                result.write,
                // Closing a task closes its open steps in the same pass.
                ...closing(m, action, path, result.value),
              ].map(wire)
            : []
        expect(writes).toEqual(cmd.writes)
        expect(result.type === "choose" ? result.choices : undefined).toEqual(
          cmd.choices
        )
      }
    )

    /** The writes of a command that moves a record in the tree, through
     * what the app writes it with: a new step through the editor as the app
     * seeds it, under the id the case names. */
    function tree(d: Case["commands"][number]["do"], m: Sources): TreeWrite[] {
      if (d.addStep) {
        const app = buildModel({
          declarations: c.declarations,
          records: c.records,
          grant: c.grant,
          now: new Date(c.now),
          timeZone: c.timeZone,
          listed: true,
        })
        const draft = { ...stepDraft(app, d.addStep), name: d.name! }
        const properties = Object.fromEntries(
          Object.entries(writeTask(createFields(app, draft))).filter(
            ([, v]) => v !== null
          )
        )
        const kind = d.addStep.split("/").slice(0, 3).join("/")
        return [
          {
            op: "create",
            path: `${kind}/${d.id}`,
            kind,
            id: d.id!,
            properties,
          },
        ]
      }
      if (d.move) return moving(m, d.move, d.to ?? null)
      if (d.setParent) return stepping(m, d.setParent, d.to ?? null)
      if (d.createList)
        return [newList(m, d.createList, d.id!, d.inside ?? null)]
      if (d.moveList) return movingList(m, d.moveList, d.under ?? null)
      if (d.deleteList) return deletingList(m, d.deleteList)
      throw new Error(`an unknown command: ${JSON.stringify(d)}`)
    }
  })
})

/** A write as a case says it. */
function wire(w: TreeWrite) {
  switch (w.op) {
    case "create":
      return { op: w.op, path: w.path, properties: w.properties }
    case "patch":
      return {
        op: w.op,
        path: w.path,
        ifVersion: w.ifVersion,
        properties: w.properties,
      }
    case "delete":
      return { op: w.op, path: w.path, ifVersion: w.ifVersion }
  }
}

describe("the app's own declarations", () => {
  it("are the package's, as the contract's cases carry them", () => {
    const own = cases
      .find(([file]) => file === "own-tasks.json")![1]
      .declarations.filter((d) =>
        d.identity.startsWith("substrate.reamde.dev/tasks/")
      )
    expect(ownDeclarations).toEqual(own)
  })
})
