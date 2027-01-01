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
  const client = new QueryClient()
  const guide = (model?: string, localKinds = local) => (
    <QueryClientProvider client={client}>
      <Build
        step={step}
        local={localKinds}
        kinds={localKinds}
        model={model}
        addRecord={addRecord}
      />
    </QueryClientProvider>
  )
  const { rerender } = render(guide(model))
  return {
    api,
    writes,
    addRecord,
    refresh: (model?: string, kinds?: KindInfo[]) =>
      rerender(guide(model, kinds)),
  }
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe("Building from Getting started", () => {
  it("lets a learner customize and apply the list function before setting up Moss", async () => {
    const { writes } = open({ step: "intermediate" })
    click(/Build a list cleaner/)
    fireEvent.click(screen.getByLabelText("Sort alphabetically"))
    fireEvent.change(screen.getByLabelText(/Keep lines containing/), {
      target: { value: "lime" },
    })
    click("Review changes")
    const apply = await screen.findByRole("button", { name: "Apply" })
    expect(screen.getByText(/lime/)).toBeTruthy()
    expect(writes).toHaveLength(0)
    apply.focus()
    fireEvent.click(apply)
    expect(await screen.findByText(/Your function is ready/)).toBe(
      document.activeElement
    )
    expect(writes).toHaveLength(1)
    expect(JSON.stringify(writes)).toContain("lime")
  })

  it("offers starter examples before AI setup and applies exactly the reviewed declarations, without the example", async () => {
    const { writes, addRecord } = open()
    for (const r of recipes.filter((r) => r.action === "collection"))
      expect(screen.getByText(r.title)).toBeTruthy()
    expect(screen.queryByText("Kinds")).toBeNull()
    click(/Create a kind for places/)
    expect(screen.getByText("White Tower")).toBeTruthy()
    fireEvent.click(screen.getByRole("tab", { name: /YAML/ }))
    const yaml = await screen.findByText(/kind: substrate.*package/)
    const docs = parseAllDocuments(yaml.textContent).map((d) => d.toJS())
    await screen.findByText("substratectl apply -f recipe.yaml")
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

  it("names what each lesson teaches before opening it and on the focused heading", () => {
    open({ step: "beginner" })
    for (const [name, topics] of [
      ["Create a kind for places", ["Kinds", "Records"]],
      ["Connect Gmail", ["Providers", "Records"]],
      ["Give Moss web search", ["Providers", "Agents", "Functions"]],
      ["Link visits to saved places", ["Kinds", "References"]],
      ["Create a writing coach", ["Agents", "Models", "Budgets"]],
      ["Save snapshots of a field", ["Triggers", "Functions", "Records"]],
    ] as const) {
      const row = within(screen.getByRole("button", { name }))
      for (const topic of topics) expect(row.getByText(topic)).toBeTruthy()
    }
    click("Link visits to saved places")
    expect(
      screen.getByRole("heading", {
        name: "Link visits to saved places",
        description: "Kinds, References",
      })
    ).toBe(document.activeElement)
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
      click(/Save snapshots of a field/)
      expect(
        screen.getByRole("heading", { name: "Save snapshots of a field" })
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
    fireEvent.click(
      screen.getByRole("button", {
        name: "Create a kind for places",
        description: /Collection ready.*Kinds, Records/,
      })
    )
    expect(screen.getByText("Open Places")).toBeTruthy()
    expect(screen.getByText("Add a record")).toBeTruthy()
    expect(screen.getByText("Try it yourself")).toBeTruthy()
    expect(screen.queryByText("Review changes")).toBeNull()
    expect(writes).toEqual([])
  })

  it("does not silently link visits to an unrelated first collection", () => {
    const kind = {
      ...place,
      name: "book",
      identity: "~/shelf/book",
      package: "shelf",
    }
    const { writes } = open({ step: "intermediate", local: [kind] })
    click(/Link visits to saved places/)
    expect(screen.getByText("Create Places")).toBeTruthy()
    expect(
      screen
        .getByRole("button", { name: "Review changes" })
        .hasAttribute("disabled")
    ).toBe(true)
    click("Create Places")
    expect(screen.getByText("White Tower")).toBeTruthy()
    expect(writes).toEqual([])
  })

  it("links to Places even if its package was renamed", async () => {
    const { writes } = open({
      step: "intermediate",
      local: [{ ...place, package: "weekends", identity: "~/weekends/place" }],
    })
    click(/Link visits to saved places/)
    click("Review changes")
    fireEvent.click(screen.getByRole("tab", { name: /YAML/ }))
    const yaml = await screen.findByText(/kind: substrate.*package/)
    expect(yaml.textContent).toContain("~/weekends/place")
    expect(yaml.textContent).not.toContain("~/trips/place")
    expect(writes).toEqual([])
  })

  it("offers a snapshot trigger without Google or a model", async () => {
    open({ step: "advanced", local: [place] })
    click(/Save snapshots of a field/)
    expect(screen.queryByText("Text to match")).toBeNull()
    click("Review changes")
    await screen.findByRole("button", { name: "Apply and enable" })
    expect(screen.getByText(/Rapid edits/)).toBeTruthy()
  })

  it("keeps the reviewed coach model and normalized budget when Moss changes", async () => {
    const { refresh, writes } = open({ step: "intermediate", model: "first" })
    click(/Create a writing coach/)
    fireEvent.change(screen.getByLabelText("Daily budget (USD)"), {
      target: { value: "$2.5" },
    })
    click("Review changes")
    await screen.findByRole("button", { name: "Apply" })
    refresh("second")
    expect(screen.getByText("first")).toBeTruthy()
    expect(screen.getByText(/US\$2\.50 daily budget/)).toBeTruthy()
    click("Apply")
    await screen.findByText("Start a chat")
    expect(writes[0].documents[1]).toMatchObject({
      data: {
        runsOn: [{ ref: "substrate.reamde.dev/llm/model/first" }],
        budgets: { spendCentsPerDay: 250 },
      },
    })
  })

  it("preserves a snapshot preview when the list of source fields refreshes", async () => {
    const { refresh } = open({ step: "advanced", local: [place] })
    click(/Save snapshots of a field/)
    click("Review changes")
    await screen.findByRole("button", { name: "Apply and enable" })
    refresh(undefined, [])
    expect(screen.getByText(/Rapid edits/)).toBeTruthy()
    click("Edit details")
    expect(screen.getByText(/collection with a text field first/)).toBeTruthy()
  })

  it("offers the prerequisite for a missing reference", () => {
    const { writes } = open({ step: "intermediate" })
    click(/Link visits to saved places/)
    click("Create a kind for places")
    expect(screen.getByText("White Tower")).toBeTruthy()
    expect(writes).toEqual([])
  })

  it("won’t merge into an existing package even when the local registry is stale", async () => {
    const { writes } = open({ existing: true })
    click(/Create a kind for places/)
    await screen.findByRole("button", { name: "Apply" })
    click("Apply")
    expect((await screen.findByRole("alert")).textContent).toContain(
      "already exists"
    )
    fireEvent.click(screen.getByRole("tab", { name: /YAML/ }))
    expect(screen.queryByText("substratectl apply -f recipe.yaml")).toBeNull()
    expect(screen.queryByText(/use the CLI/)).toBeNull()
    expect(writes).toEqual([])
  })

  it.each([
    { lossy: true },
    { discardsEdits: true },
    { work: 2 },
    { blockers: ["In use"] },
  ])("refuses a plan that affects existing data (%j)", async (preview) => {
    const { writes } = open({ preview })
    click(/Create a kind for places/)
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
