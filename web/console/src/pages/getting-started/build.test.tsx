// @vitest-environment jsdom
import type { ReactNode } from "react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"
import { parseAllDocuments } from "yaml"

import type { KindInfo } from "@/lib/api/types"
import { KIND_KIND, PACKAGE_KIND } from "@/lib/core-kinds"
import { Build } from "./build"
import { recipes } from "./recipes"

vi.mock("@tanstack/react-router", async (load) => ({
  ...(await load<typeof import("@tanstack/react-router")>()),
  useBlocker: () => ({ status: "idle" }),
  Link: ({ children }: { children: ReactNode }) => <a>{children}</a>,
}))

const missing = () =>
  Response.json(
    { error: { code: "not_found", message: "Missing" } },
    { status: 404 }
  )
const click = (name: string | RegExp) =>
  fireEvent.click(screen.getByRole("button", { name }))

function open({
  existing = false,
  local = [],
  preview = {},
  step,
  model,
}: {
  step?: string
  existing?: boolean
  local?: KindInfo[]
  preview?: object
  model?: string
} = {}) {
  const writes: Array<{ documents: unknown[] }> = []
  const addRecord = vi.fn()
  let chats = 0
  const api = vi.fn(async (path: string, init: RequestInit) => {
    if (init.method === "GET")
      return existing ? Response.json({ id: "~/trips" }) : missing()
    if (path.endsWith("/plan")) return Response.json(preview)
    if (path.endsWith("/chat")) {
      const reply = JSON.stringify(
        chats++ === 0
          ? {
              summary: "A walk has a name and a date.",
              questions: [
                "How long are the walks?",
                "Should we include equipment?",
              ],
            }
          : {
              package: "trails",
              name: "hike",
              description: "A favorite hike.",
              fields: [{ name: "name", type: "string", example: "Ridge walk" }],
            }
      )
      return new Response(
        JSON.stringify({
          kind: "done",
          result: { status: "ok", thread: "t-1", reply },
        }) + "\n"
      )
    }
    writes.push(JSON.parse(String(init.body)))
    return Response.json({ records: [] })
  })
  vi.stubGlobal("fetch", api)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Build
        step={step}
        local={local}
        kinds={local}
        model={model}
        addRecord={addRecord}
      />
    </QueryClientProvider>
  )
  return { api, writes, addRecord }
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe("Building from Getting started", () => {
  it("offers starter examples before AI setup and applies exactly the reviewed declarations, without the example", async () => {
    const { writes, addRecord } = open()
    for (const r of recipes.filter((r) => r.action === "collection"))
      expect(screen.getByText(r.title)).toBeTruthy()
    click(/Save places to visit/)
    expect(screen.getByText("White Tower")).toBeTruthy()
    fireEvent.click(screen.getByRole("tab", { name: /YAML/ }))
    const yaml = await screen.findByText(/kind: substrate.*package/)
    const docs = parseAllDocuments(yaml.textContent).map((d) => d.toJS())
    expect(screen.getByText("substratectl apply -f recipe.yaml")).toBeTruthy()
    expect(writes).toEqual([])
    await screen.findByRole("button", { name: "Apply" })
    click("Apply")
    await screen.findByText("Open Places")
    expect(writes).toEqual([{ documents: docs }])
    expect(docs.map((d) => d.kind)).toEqual([PACKAGE_KIND, KIND_KIND])
    expect(JSON.stringify(writes)).not.toContain("White Tower")
    click("Add a record")
    expect(addRecord).toHaveBeenCalledWith(
      expect.objectContaining({ resultKind: "~/trips/place" })
    )
  })

  it.each(["beginner", "intermediate", "advanced"])(
    "shows every lesson in its own section from the %s shortcut",
    (step) => {
      open({ step })
      for (const name of ["Beginner", "Intermediate", "Advanced"]) {
        const section = within(screen.getByRole("region", { name }))
        const lessons = recipes.filter((r) => r.level === name && r.lesson)
        expect(lessons.length).toBeGreaterThanOrEqual(2)
        expect(section.getAllByRole("button")).toHaveLength(lessons.length)
        for (const lesson of lessons) {
          expect(lesson.practice).toBeTruthy()
          expect(section.getByText(lesson.title)).toBe(
            screen.getByText(lesson.title)
          )
        }
      }
      click(/Track changes to a field/)
      expect(
        screen.getByRole("heading", { name: "Track changes to a field" })
      ).toBeTruthy()
      expect(screen.getByText("Try it yourself")).toBeTruthy()
    }
  )

  const place: KindInfo = {
    name: "place",
    identity: "~/trips/place",
    authority: "~",
    package: "trips",
    version: 1,
    source: "installed",
    description: "Places",
    definition: { properties: { name: { type: "string" } } },
  }

  it("reuses the starter collection on the first lesson without another apply", () => {
    const { writes } = open({ step: "beginner", local: [place] })
    click(/Save places to visit/)
    expect(screen.getByText("Open Places")).toBeTruthy()
    expect(screen.getByText("Add a record")).toBeTruthy()
    expect(screen.getByText("Try it yourself")).toBeTruthy()
    expect(screen.queryByText("Review changes")).toBeNull()
    expect(writes).toEqual([])
  })

  it("links to Places even if its package was renamed", async () => {
    const { writes } = open({
      step: "intermediate",
      local: [{ ...place, package: "weekends", identity: "~/weekends/place" }],
    })
    click(/Link visits to places/)
    click("Review changes")
    fireEvent.click(screen.getByRole("tab", { name: /YAML/ }))
    const yaml = await screen.findByText(/kind: substrate.*package/)
    expect(yaml.textContent).toContain("~/weekends/place")
    expect(yaml.textContent).not.toContain("~/trips/place")
    expect(writes).toEqual([])
  })

  it("offers a snapshot trigger without Google or a model", async () => {
    open({ step: "advanced", local: [place] })
    click(/Track changes to a field/)
    expect(screen.queryByText("Text to match")).toBeNull()
    click("Review changes")
    await screen.findByRole("button", { name: "Apply and enable" })
    expect(screen.getByText(/Rapid edits/)).toBeTruthy()
  })

  it("offers the prerequisite for a missing reference", () => {
    const { writes } = open({ step: "intermediate" })
    click(/Link visits to places/)
    click("Save places to visit")
    expect(screen.getByText("White Tower")).toBeTruthy()
    expect(writes).toEqual([])
  })

  it("won’t merge into an existing package even when the local registry is stale", async () => {
    const { writes } = open({ existing: true })
    click(/Save places to visit/)
    await screen.findByRole("button", { name: "Apply" })
    click("Apply")
    expect((await screen.findByRole("alert")).textContent).toContain(
      "already exists"
    )
    expect(writes).toEqual([])
  })

  it.each([
    { lossy: true },
    { discardsEdits: true },
    { work: 2 },
    { blockers: ["In use"] },
  ])("refuses a plan that affects existing data (%j)", async (preview) => {
    const { writes } = open({ preview })
    click(/Save places to visit/)
    await screen.findByRole("button", { name: "Apply" })
    click("Apply")
    await screen.findByRole("alert")
    expect(writes).toEqual([])
  })

  it("turns the agent’s checked response into a preview that still needs Apply", async () => {
    const { api, writes } = open({ model: "chat", step: "collection" })
    fireEvent.change(await screen.findByRole("textbox"), {
      target: { value: "Remember my hikes" },
    })
    click("Plan with Moss")
    await screen.findByText("How long are the walks?")
    click("Let Moss choose")
    await screen.findByText("Ridge walk")
    expect(
      api.mock.calls.filter(([path]) => path.endsWith("/chat"))
    ).toHaveLength(2)
    expect(writes).toEqual([])
    await screen.findByRole("button", { name: "Apply" })
    click("Apply")
    await waitFor(() => expect(writes.length).toBe(1))
    expect(writes[0].documents[1]).toMatchObject({
      metadata: { id: "~/trails/hike" },
    })
  })
})
