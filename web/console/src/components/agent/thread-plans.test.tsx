// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { LLM_PACKAGE, TASK_KIND } from "@/lib/core-kinds"
import { ThreadPlans } from "./thread-plans"

const fetchMock = vi.fn<typeof fetch>()
beforeEach(() => vi.stubGlobal("fetch", fetchMock))
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  fetchMock.mockReset()
})

function plan(properties: Record<string, unknown> = {}, id = "outing") {
  return {
    id,
    kind: TASK_KIND,
    properties: {
      name: "trip",
      thread: { ref: `${LLM_PACKAGE}/thread/t1` },
      operation: "plan",
      phase: "active",
      goal: "Plan a day out",
      steps: [
        { label: "Check trains", status: "done", evidence: "Leaves at noon" },
        { label: "Choose lunch", status: "working", owner: "Researcher" },
        {
          label: "Check the weather",
          status: "waiting",
          detail: "Forecast due tomorrow",
        },
        { label: "Pack", status: "pending" },
      ],
      ...properties,
    },
  }
}

function show() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const view = (thread: string, paused = false) => (
    <QueryClientProvider client={client}>
      <ThreadPlans thread={thread} paused={paused} />
    </QueryClientProvider>
  )
  const { rerender, container } = render(view("t1"))
  return {
    container,
    switchTo: (id: string, paused = false) => rerender(view(id, paused)),
    refresh: () =>
      client.invalidateQueries({ queryKey: ["records", [TASK_KIND]] }),
  }
}

describe("ThreadPlans", () => {
  it("follows the live task query and folds completed work without counting skipped steps as done", async () => {
    let rows = [plan()]
    fetchMock.mockImplementation(async () =>
      Response.json({ records: rows, head: 1 })
    )
    const { refresh, switchTo } = show()
    const button = await screen.findByRole("button", { name: /Plan a day out/ })
    expect(button.getAttribute("aria-expanded")).toBe("true")
    const url = new URL(
      String(fetchMock.mock.calls[0][0]),
      "https://example.test"
    )
    expect(JSON.parse(url.searchParams.get("filter")!)).toEqual({
      kinds: [TASK_KIND],
      referencing: { property: "thread", ref: `${LLM_PACKAGE}/thread/t1` },
      properties: { operation: { eq: "plan" } },
    })
    for (const value of [
      "1 of 4 done",
      "Evidence: Leaves at noon",
      "Owner: Researcher",
      "Waiting",
      "Forecast due tomorrow",
      "Pending",
    ])
      expect(screen.getByText(value)).toBeTruthy()
    switchTo("t1", true)
    expect(screen.getByRole("button", { name: /Paused/ })).toBeTruthy()
    switchTo("t1")
    rows = [
      plan({
        phase: "blocked",
        steps: [
          {
            label: "Choose lunch",
            status: "blocked",
            detail: "Need dietary requirements",
          },
        ],
      }),
    ]
    await refresh()
    expect(await screen.findByText("Need dietary requirements")).toBeTruthy()
    expect(screen.getByRole("button", { name: /Blocked/ })).toBeTruthy()
    rows = [
      plan({
        phase: "completed",
        steps: [
          { label: "Check trains", status: "done" },
          { label: "Choose lunch", status: "skipped", detail: "Packed lunch" },
        ],
      }),
    ]
    await refresh()
    const completed = await screen.findByRole("button", {
      name: /Completed.*1 of 2 done, 1 skipped/,
    })
    expect(completed.getAttribute("aria-expanded")).toBe("false")
    fireEvent.click(completed)
    expect(screen.getByRole("list").textContent).toContain("Packed lunch")
    expect(screen.getByText("Skipped")).toBeTruthy()
  })

  it("keeps only valid conversation plans and clears previous data while switching threads", async () => {
    fetchMock
      .mockResolvedValueOnce(
        Response.json({
          records: [
            plan(),
            plan({ operation: "threadtask", goal: "Checkpoint" }),
            plan({ operation: "check", goal: "Workspace" }),
            plan({
              thread: { ref: `${LLM_PACKAGE}/thread/t2` },
              goal: "Somebody else's trip",
            }),
            plan({ goal: "Malformed", steps: [{ status: "surprise" }] }),
            { ...plan({ goal: "Personal" }), kind: "example.com/tasks/task" },
            { ...plan({ goal: "Deleted" }), deletedAt: "2026-01-01T00:00:00Z" },
          ],
        })
      )
      .mockImplementationOnce(() => new Promise(() => {}))
    const { switchTo, container } = show()
    await screen.findByText("Plan a day out")
    expect(screen.getAllByRole("button")).toHaveLength(1)
    switchTo("t2")
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
    expect(container.textContent).toBe("")
  })

  it("shows parallel active plans, the most recent closed plan, and untrusted text literally", async () => {
    fetchMock.mockResolvedValueOnce(
      Response.json({
        records: [
          plan({ phase: "cancelled", goal: "Old trip" }, "closed"),
          plan({ phase: "completed", goal: "Older trip" }, "older"),
          plan(
            {
              goal: "Watch fares",
              steps: [{ label: "<b>Search</b>", status: "waiting" }],
            },
            "fares"
          ),
          plan(),
        ],
      })
    )
    show()
    const closed = await screen.findByRole("button", {
      name: /Old trip.*Cancelled/,
    })
    expect(screen.getAllByRole("button")).toHaveLength(3)
    expect(screen.queryByText("Older trip")).toBeNull()
    expect(
      screen.getByRole("button", { name: /Watch fares.*Waiting/ })
    ).toBeTruthy()
    expect(screen.getByText("<b>Search</b>")).toBeTruthy()
    fireEvent.click(closed)
    expect(closed.closest("section")?.textContent).not.toContain("In progress")
  })
})
