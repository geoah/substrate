import { afterEach, expect, it, vi } from "vitest"
import { FUNCTION_KIND, KIND_KIND } from "@/lib/core-kinds"
import { applyPlan, checkPlan } from "./apply-plan"
import { automationPlan } from "./automations"

afterEach(() => vi.unstubAllGlobals())

it("explains a deleted trigger name when resuming a lesson", async () => {
  const plan = automationPlan({
    sourceKind: "~/trips/place",
    property: "city",
    keyword: "Paris",
    packageName: "holidays",
  })
  vi.stubGlobal("fetch", async () =>
    Response.json({ deletedAt: "2027-01-01T12:00:00Z" })
  )
  await expect(checkPlan(plan, true)).rejects.toThrow(
    "holidays-followup was deleted. Choose a new package name"
  )
})

it.each([
  { resume: false, changed: false },
  { resume: false, changed: true },
  { resume: true, changed: false },
  { resume: true, changed: true },
])(
  "verifies all saved declarations before enabling a trigger (resume $resume, changed $changed)",
  async ({ resume, changed }) => {
    const plan = automationPlan({
      sourceKind: "~/trips/place",
      property: "city",
      keyword: "Paris",
      packageName: "holidays",
    })
    let committed = resume
    const installed = vi.fn()
    let batches = 0
    let triggers = 0
    vi.stubGlobal("fetch", async (path: string, init: RequestInit) => {
      if (init.method === "GET") {
        const doc = plan.declarations.find((d) =>
          decodeURIComponent(path).endsWith(`/${d.kind}/${d.metadata.id}`)
        )
        if (!committed || !doc)
          return Response.json(
            { error: { code: "not_found", message: "Missing" } },
            { status: 404 }
          )
        const properties: Record<string, unknown> = {
          ...doc.data,
          title: "Projected title",
          version: 1,
        }
        if (doc.kind === FUNCTION_KIND) {
          properties.permissions = {
            writes: [{ ref: `${KIND_KIND}/${plan.resultKind}` }],
          }
          if (changed) properties.source = "different"
        }
        return Response.json({
          kind: doc.kind,
          id: doc.metadata.id,
          version: 1,
          properties,
        })
      }
      if (path.endsWith("/apply")) {
        batches++
        committed = true
        throw new Error("Response lost")
      }
      if (init.method === "PUT") triggers++
      return Response.json({})
    })
    const result = applyPlan(plan, false, installed, resume)
    if (changed)
      await expect(result).rejects.toThrow(resume ? /differs/ : /Response lost/)
    else await expect(result).resolves.toBeUndefined()
    expect(installed).toHaveBeenCalledTimes(changed ? 0 : 1)
    expect(triggers).toBe(changed ? 0 : 1)
    expect(batches).toBe(resume ? 0 : 1)
  }
)

it("retries only the create-only trigger after a partial install", async () => {
  const plan = automationPlan({
    sourceKind: "~/trips/place",
    property: "city",
    keyword: "Paris",
    packageName: "holidays",
  })
  const writes: string[] = []
  let fail = true
  const installed = vi.fn()
  vi.stubGlobal("fetch", async (path: string, init: RequestInit) => {
    if (init.method === "GET")
      return Response.json(
        { error: { code: "not_found", message: "Missing" } },
        { status: 404 }
      )
    writes.push(decodeURIComponent(path))
    if (init.method === "PUT") {
      expect(installed).toHaveBeenCalledTimes(1)
      expect(JSON.parse(String(init.body))).toEqual({
        ifVersion: 0,
        properties: plan.trigger.data.properties,
      })
      if (fail)
        return Response.json(
          { error: { code: "internal", message: "Please retry" } },
          { status: 500 }
        )
    }
    return Response.json({})
  })
  await expect(applyPlan(plan, false, installed)).rejects.toThrow(
    "Please retry"
  )
  fail = false
  await applyPlan(plan, true, installed)
  expect(writes).toEqual([
    "/api/v1/vocabulary/plan",
    "/api/v1/vocabulary/apply",
    "/api/v1/substrate.reamde.dev/core/trigger/holidays-followup",
    "/api/v1/substrate.reamde.dev/core/trigger/holidays-followup",
  ])
})

it("accepts a lost trigger response only if the same trigger is active", async () => {
  const plan = automationPlan({
    sourceKind: "~/trips/place",
    property: "city",
    keyword: "Paris",
    packageName: "holidays",
  })
  const intended = plan.trigger.data.properties
  const properties = { ...intended, callable: { ref: intended.callable } }
  vi.stubGlobal("fetch", async (_: string, init: RequestInit) => {
    if (init.method === "GET") return Response.json({ properties })
    throw new Error("Disconnected")
  })
  await expect(applyPlan(plan, true, vi.fn())).resolves.toBeUndefined()
  properties.enabled = false
  await expect(applyPlan(plan, true, vi.fn())).rejects.toThrow("Disconnected")
  properties.enabled = true
  properties.callable.ref += "other"
  await expect(applyPlan(plan, true, vi.fn())).rejects.toThrow("Disconnected")
})
