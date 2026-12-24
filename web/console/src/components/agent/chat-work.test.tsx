// @vitest-environment jsdom
/** The line above the message box says where the agent's plan and sandbox
 * stand, and opens to all of it. It starts folded, on a phone always, and a
 * chat with neither has no line. */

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
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { LLM_PACKAGE, TASK_KIND } from "@/lib/core-kinds"
import { ChatWork } from "./chat-work"

vi.mock("@tanstack/react-router", () => ({
  Link: ({ to, children }: { to: string; children: ReactNode }) => (
    <a href={to}>{children}</a>
  ),
}))

type Row = { id: string; properties: Record<string, unknown> }

/** What each read answers, by what it asks for. */
let rows: { plans: Row[]; tasks: Row[]; watches: Row[]; environments: Row[] }
const fetchMock = vi.fn<typeof fetch>()

const asked = (input: RequestInfo | URL) =>
  JSON.parse(
    new URL(String(input), "https://example.test").searchParams.get("filter") ??
      "{}"
  )

beforeEach(() => {
  rows = { plans: [], tasks: [], watches: [], environments: [] }
  fetchMock.mockImplementation(async (input, init) => {
    if (init?.method === "PATCH") return Response.json({ id: "w1", version: 6 })
    const filter = asked(input)
    const kind: string = filter.kinds?.[0] ?? ""
    const records = kind.endsWith("/watch")
      ? rows.watches
      : kind.endsWith("/environment")
        ? rows.environments
        : filter.properties?.operation?.eq === "plan"
          ? rows.plans
          : rows.tasks
    return Response.json({
      records: records.map((r) => ({
        kind,
        version: 5,
        labels: {},
        createdAt: "2026-12-16T00:00:00Z",
        updatedAt: "2026-12-16T00:00:00Z",
        ...r,
      })),
      head: 1,
      included: {},
    })
  })
  vi.stubGlobal("fetch", fetchMock)
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  fetchMock.mockReset()
  localStorage.clear()
})

function plan(properties: Record<string, unknown> = {}, id = "outing"): Row {
  return {
    id,
    properties: {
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

function show(props: Partial<Parameters<typeof ChatWork>[0]> = {}) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const view = (more: Partial<Parameters<typeof ChatWork>[0]> = {}) => (
    <QueryClientProvider client={client}>
      <ChatWork thread="t1" paused={false} {...props} {...more} />
    </QueryClientProvider>
  )
  const { rerender, container } = render(view())
  return {
    container,
    again: (more: Partial<Parameters<typeof ChatWork>[0]>) =>
      rerender(view(more)),
    refresh: () => client.invalidateQueries(),
  }
}

/** The line itself comes before anything it opens to. */
const line = async () => (await screen.findAllByRole("button"))[0]
const panel = () => screen.queryByRole("region", { name: "Plans and sandbox" })

describe("ChatWork", () => {
  it("says on one line where the plan stands, and opens to all of it", async () => {
    rows.plans = [plan()]
    show()
    const button = await screen.findByRole("button", {
      name: /Choose lunch\s*In progress\s*1 of 4 done/,
    })
    expect(button.getAttribute("aria-expanded")).toBe("false")
    expect(panel()).toBeNull()
    expect(fetchMock.mock.calls.map(([input]) => asked(input))).toContainEqual({
      kinds: [TASK_KIND],
      referencing: { property: "thread", ref: `${LLM_PACKAGE}/thread/t1` },
      properties: { operation: { eq: "plan" } },
    })

    fireEvent.click(button)
    expect(button.getAttribute("aria-expanded")).toBe("true")
    expect(button.textContent).toBe("Plan")
    for (const value of [
      "Plan a day out",
      "1 of 4 done",
      "Evidence: Leaves at noon",
      "Owner: Researcher",
      "Waiting",
      "Forecast due tomorrow",
      "Pending",
    ])
      expect(within(panel()!).getByText(value)).toBeTruthy()

    fireEvent.click(button)
    expect(panel()).toBeNull()
  })

  it("follows the plan and folds it once it is finished, skipped steps not counted as done", async () => {
    rows.plans = [plan()]
    const { refresh, again } = show()
    fireEvent.click(await line())
    again({ paused: true })
    expect(
      within(panel()!).getByRole("button", { name: /Paused/ })
    ).toBeTruthy()
    again({ paused: false })

    rows.plans = [
      plan({
        phase: "blocked",
        steps: [{ label: "Book", status: "blocked", detail: "Needs a budget" }],
      }),
    ]
    await refresh()
    expect(await screen.findByText("Needs a budget")).toBeTruthy()
    // Folded and opened again by hand, it still folds once it is finished.
    const byHand = screen.getByRole("button", { name: /Blocked/ })
    fireEvent.click(byHand)
    expect(byHand.getAttribute("aria-expanded")).toBe("false")
    fireEvent.click(byHand)
    expect(byHand.getAttribute("aria-expanded")).toBe("true")

    rows.plans = [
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
    // The line of a finished plan names its goal: no step is left.
    fireEvent.click(screen.getByRole("button", { name: "Plan" }))
    expect(
      screen.getByRole("button", { name: /^Plan a day out\s*Completed/ })
    ).toBeTruthy()
  })

  it("stays open where the person left it so on a wide screen, and never on a phone", async () => {
    rows.plans = [plan()]
    show()
    fireEvent.click(await line())
    expect(panel()).toBeTruthy()
    cleanup()
    show()
    await line()
    expect(panel()).toBeTruthy()

    cleanup()
    vi.stubGlobal("innerWidth", 390)
    show()
    fireEvent.click(await line())
    expect(panel()).toBeTruthy()
    cleanup()
    show()
    expect((await line()).getAttribute("aria-expanded")).toBe("false")
    // Folding it on the phone says nothing about the wide screen.
    fireEvent.click(await line())
    fireEvent.click(await line())
    cleanup()
    vi.stubGlobal("innerWidth", 1440)
    show()
    fireEvent.click(await line())
    cleanup()
    show()
    expect((await line()).getAttribute("aria-expanded")).toBe("false")
  })

  it("shows parallel plans, the latest closed one, and untrusted text literally", async () => {
    rows.plans = [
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
    ]
    show()
    const button = await screen.findByRole("button", {
      name: /<b>Search<\/b>.*Waiting.*0 of 1 done, 1 more plan/,
    })
    fireEvent.click(button)
    expect(button.textContent).toBe("Plans")
    const open = within(panel()!)
    expect(open.getAllByRole("button")).toHaveLength(3)
    expect(open.queryByText("Older trip")).toBeNull()
    expect(open.getByText("<b>Search</b>")).toBeTruthy()
    const closed = open.getByRole("button", { name: /Old trip.*Cancelled/ })
    fireEvent.click(closed)
    expect(closed.closest("section")?.textContent).not.toContain("In progress")
  })

  it("shows nothing for a chat with neither, and nothing of the last chat's", async () => {
    const { container, again, refresh } = show({ watchesEnabled: true })
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(3))
    expect(container.textContent).toBe("")

    rows.plans = [plan()]
    await refresh()
    await line()
    fetchMock.mockImplementation(() => new Promise(() => {}))
    again({ thread: "t2" })
    expect(container.textContent).toBe("")
  })

  it("names the sandbox's repository, revision and pull request, and stops following it", async () => {
    rows.tasks = [
      {
        id: "task1",
        properties: {
          phase: "checking",
          revision: 3,
          workspace: { ref: `${LLM_PACKAGE}/workspace/ws1` },
        },
      },
    ]
    rows.watches = [
      {
        id: "w1",
        properties: {
          kind: "githubci",
          state: "active",
          repository: "acme/widgets",
          base: "main",
          prNumber: 42,
          prUrl: "https://github.com/acme/widgets/pull/42",
          lastSummary: "1/2 checks passing",
        },
      },
    ]
    rows.environments = [
      { id: "env1", properties: { repository: "acme/widgets", base: "main" } },
    ]
    show({ environmentId: "env1", watchesEnabled: true })
    fireEvent.click(
      await screen.findByRole("button", { name: /^Sandbox\s*Checking/ })
    )
    const open = within(panel()!)
    for (const value of [
      "https://github.com/acme/widgets.git",
      "Branch main",
      "Checking",
      "rev 3",
      "Following the pull request",
      "1/2 checks passing",
    ])
      expect(open.getByText(value)).toBeTruthy()
    expect(
      open.getByRole("link", { name: /PR #42/ }).getAttribute("href")
    ).toBe("https://github.com/acme/widgets/pull/42")
    expect(
      open.getByRole("link", { name: "Sandboxes" }).getAttribute("href")
    ).toBe("/sandboxes")

    fireEvent.click(open.getByRole("button", { name: "Stop following" }))
    await waitFor(() =>
      expect(
        fetchMock.mock.calls.some(([, init]) => init?.method === "PATCH")
      ).toBe(true)
    )
    const [patchURL, patchInit] = fetchMock.mock.calls.find(
      ([, init]) => init?.method === "PATCH"
    )!
    expect(String(patchURL)).toContain("/substrate.reamde.dev/llm/watch/w1")
    expect(JSON.parse(String(patchInit?.body))).toEqual({
      properties: { cancelRequested: true },
      ifVersion: 5,
    })
  })

  const draft = (phase = "verified"): Row => ({
    id: "task1",
    properties: {
      operation: "workspace_open",
      phase,
      revision: 4,
      expiresAt: new Date(Date.now() + 3_600_000).toISOString(),
      workspace: { ref: `${LLM_PACKAGE}/workspace/ws1` },
    },
  })
  const watch = (kind: string, more: Record<string, unknown> = {}): Row => ({
    id: "w1",
    properties: { kind, state: "active", prNumber: 42, ...more },
  })

  // A draft that follows up on its pull request can be ended while the pull
  // request is followed. One whose command runs cannot.
  it.each([
    ["githubci", "Checks passed", "Following the pull request", true],
    ["sandboxexec", "Running", "Workspace command running", false],
    [
      "sandboxexec",
      "Waiting in line",
      "Workspace command waiting in line",
      false,
    ],
  ])(
    "a %s watch on the line and at the end of the sandbox: %s",
    async (kind, short, said, offered) => {
      rows.plans = [plan()]
      rows.tasks = [draft()]
      rows.watches = [watch(kind, { lastSummary: `${short} (poll 2)` })]
      show({ watchesEnabled: true, manageWorkspace: true })
      // One line for both, the sandbox's standing at its end.
      const button = await screen.findByRole("button", {
        name: new RegExp(`Choose lunch.*${short}`),
      })
      fireEvent.click(button)
      expect(button.textContent).toBe("Plan and sandbox")
      const open = within(panel()!)
      expect(open.getByText("Plan a day out")).toBeTruthy()
      expect(open.getByText(said)).toBeTruthy()
      expect(open.getByText(/^Expires /)).toBeTruthy()
      expect(Boolean(open.queryByRole("button", { name: "End sandbox" }))).toBe(
        offered
      )
    }
  )

  it("keeps for a phone's narrow line what has stopped, what runs and what gets no answer", async () => {
    /** The line's pills, by whether a phone leaves them out. */
    const pills = (words: string) =>
      waitFor(async () => {
        const shown = (await line()).querySelectorAll('[data-slot="pill"]')
        expect(
          Array.from(shown, (pill) =>
            /max-sm:(hidden|sr-only)/.test(pill.className)
              ? `(${pill.textContent})`
              : pill.textContent
          ).join(", ")
        ).toBe(words)
      })
    rows.plans = [plan()]
    rows.tasks = [draft()]
    const { again, refresh } = show({ watchesEnabled: true })
    await pills("(In progress), (Checks passed)")
    again({ watchesEnabled: true, paused: true })
    await pills("Paused, (Checks passed)")
    again({ watchesEnabled: true })

    rows.plans = [plan({ phase: "blocked" })]
    rows.watches = [watch("sandboxexec")]
    await refresh()
    await pills("Blocked, Running")

    rows.plans = [plan()]
    rows.watches = [
      watch("githubci", {
        failures: 3,
        failingSince: new Date(Date.now() - 600_000).toISOString(),
      }),
    ]
    await refresh()
    await pills("(In progress), Having trouble")

    // Without a plan the sandbox has the line for itself.
    rows.plans = []
    rows.watches = []
    await refresh()
    await pills("Checks passed")
    // A pull request that is followed needs no sandbox.
    rows.tasks = []
    rows.watches = [watch("githubci")]
    await refresh()
    await pills("Following the pull request")
  })

  it("announces where the work stands, and nothing when it is opened", async () => {
    rows.plans = [plan()]
    const { refresh } = show()
    const button = await line()
    const said = screen.getByRole("status")
    expect(said.closest("button")).toBeNull()
    expect(said.textContent).toBe("Choose lunch: In progress, 1 of 4 done")
    fireEvent.click(button)
    expect(said.textContent).toBe("Choose lunch: In progress, 1 of 4 done")

    rows.plans = [
      plan({ phase: "completed", steps: [{ label: "Book", status: "done" }] }),
    ]
    await refresh()
    await waitFor(() =>
      expect(said.textContent).toBe("Plan a day out: Completed, 1 of 1 done")
    )
    // The sandbox beside a plan is said while something runs in it.
    rows.plans = [plan()]
    rows.tasks = [draft()]
    await refresh()
    await waitFor(() =>
      expect(said.textContent).toBe("Choose lunch: In progress, 1 of 4 done")
    )
    rows.tasks = [draft("checking")]
    await refresh()
    await waitFor(() =>
      expect(said.textContent).toBe(
        "Choose lunch: In progress, 1 of 4 done. Sandbox: Checking"
      )
    )
    rows.plans = []
    await refresh()
    await waitFor(() => expect(said.textContent).toBe("Sandbox: Checking"))
  })
})
