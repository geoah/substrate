// @vitest-environment jsdom
import type { ReactNode } from "react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { WorkspaceStatusBar } from "./workspace-status-bar"

vi.mock("@tanstack/react-router", () => ({
  Link: ({ to, children }: { to: string; children: ReactNode }) => (
    <a href={to}>{children}</a>
  ),
}))

const fetchMock = vi.fn<typeof fetch>()
beforeEach(() => vi.stubGlobal("fetch", fetchMock))
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  fetchMock.mockReset()
})

function renderBar(props: {
  thread: string
  environmentId?: string
  watchesEnabled?: boolean
  manageWorkspace?: boolean
}) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <WorkspaceStatusBar {...props} />
    </QueryClientProvider>
  )
}

describe("WorkspaceStatusBar", () => {
  it("stays hidden when the thread has no workspace task or active watch", async () => {
    fetchMock.mockImplementation(async () =>
      Response.json({ records: [], head: 1, included: {} })
    )
    const { container } = renderBar({ thread: "t1", watchesEnabled: true })
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
    expect(
      container.querySelector('[data-slot="workspace-status-bar"]')
    ).toBeNull()
  })

  it("shows pinned environment, task phase, PR link, active watch summary, and cancels watch", async () => {
    fetchMock.mockImplementation(async (input, init) => {
      const url = new URL(String(input), "https://example.test")
      if (init?.method === "PATCH") {
        return Response.json({ id: "w1", version: 6 })
      }
      const filterParam = url.searchParams.get("filter") ?? "{}"
      const kinds: string[] = JSON.parse(filterParam).kinds ?? []
      const kind = kinds[0] ?? ""
      if (kind.endsWith("/task")) {
        return Response.json({
          records: [
            {
              id: "task1",
              kind,
              version: 1,
              properties: {
                phase: "checking",
                revision: 3,
                workspace: { ref: "substrate.reamde.dev/llm/workspace/ws1" },
              },
              labels: {},
              createdAt: "2026-12-16T00:00:00Z",
              updatedAt: "2026-12-16T00:00:00Z",
            },
          ],
          head: 1,
        })
      }
      if (kind.endsWith("/watch")) {
        return Response.json({
          records: [
            {
              id: "w1",
              kind,
              version: 5,
              properties: {
                kind: "githubci",
                state: "active",
                repository: "acme/widgets",
                base: "main",
                prNumber: 42,
                prUrl: "https://github.com/acme/widgets/pull/42",
                lastSummary: "1/2 checks passing",
              },
              labels: {},
              createdAt: "2026-12-16T00:00:00Z",
              updatedAt: "2026-12-16T00:00:00Z",
            },
          ],
          head: 1,
        })
      }
      if (kind.endsWith("/environment")) {
        return Response.json({
          records: [
            {
              id: "env1",
              kind,
              version: 1,
              properties: { repository: "acme/widgets", base: "main" },
              labels: {},
              createdAt: "2026-12-16T00:00:00Z",
              updatedAt: "2026-12-16T00:00:00Z",
            },
          ],
          head: 1,
        })
      }
      return Response.json({ records: [], head: 1 })
    })

    renderBar({
      thread: "t1",
      environmentId: "env1",
      watchesEnabled: true,
    })

    expect(
      await screen.findByText("https://github.com/acme/widgets.git")
    ).toBeTruthy()
    expect(screen.getByText("Branch main")).toBeTruthy()
    expect(screen.getByText("Checking")).toBeTruthy()
    expect(screen.getByText("rev 3")).toBeTruthy()
    expect(
      screen.getByRole("link", { name: /PR #42/ }).getAttribute("href")
    ).toBe("https://github.com/acme/widgets/pull/42")
    expect(screen.getByText("Following the pull request")).toBeTruthy()
    expect(screen.getByText("1/2 checks passing")).toBeTruthy()
    expect(
      screen.getByRole("link", { name: "Sandboxes" }).getAttribute("href")
    ).toBe("/sandboxes")

    fireEvent.click(screen.getByRole("button", { name: "Stop following" }))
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

  // A draft that follows up on its pull request can be ended while the pull
  // request is followed. One whose command runs cannot.
  it.each([
    ["githubci", "Following the pull request", true],
    ["sandboxexec", "Workspace command running", false],
  ])("a %s watch and the end of the sandbox", async (watch, said, offered) => {
    const record = (kind: string, properties: Record<string, unknown>) => ({
      id: "r1",
      kind,
      version: 1,
      properties,
      labels: {},
      createdAt: "2026-12-16T00:00:00Z",
      updatedAt: "2026-12-16T00:00:00Z",
    })
    fetchMock.mockImplementation(async (input) => {
      const url = new URL(String(input), "https://example.test")
      const filter = JSON.parse(url.searchParams.get("filter") ?? "{}")
      const kind: string = filter.kinds?.[0] ?? ""
      const records = kind.endsWith("/task")
        ? [
            record(kind, {
              operation: "workspace_open",
              phase: "verified",
              revision: 4,
              expiresAt: new Date(Date.now() + 3_600_000).toISOString(),
              workspace: { ref: "substrate.reamde.dev/llm/workspace/ws1" },
            }),
          ]
        : kind.endsWith("/watch")
          ? [record(kind, { kind: watch, state: "active", prNumber: 42 })]
          : []
      return Response.json({ records, head: 1, included: {} })
    })
    renderBar({ thread: "t1", watchesEnabled: true, manageWorkspace: true })
    expect(await screen.findByText(said)).toBeTruthy()
    expect(screen.getByText(/^Expires /)).toBeTruthy()
    expect(Boolean(screen.queryByRole("button", { name: "End sandbox" }))).toBe(
      offered
    )
  })
})
