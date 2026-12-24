// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"

import { crumbsFor } from "@/components/app-shell"
import { discoveryQueryOptions } from "@/lib/api/discovery"
import { clearSession, saveSession } from "@/lib/api/session"
import {
  AGENT_KIND,
  ENVIRONMENT_KIND,
  GRANT_KIND,
  LLM_PACKAGE,
  MCP_SERVER_KIND,
} from "@/lib/core-kinds"
import { router } from "@/router"

vi.mock("@/components/site/shell-or-landing", async () => ({
  ShellOrLanding: (await import("@tanstack/react-router")).Outlet,
}))
vi.mock("@/hooks/use-live-records", () => ({ useLiveRecords: vi.fn() }))

afterEach(() => {
  cleanup()
  clearSession()
  vi.unstubAllGlobals()
})

const path = "/sandboxes/environments/builds/access"
const agent = "substrate.reamde.dev/assistant/moss"
const worker = MCP_SERVER_KIND + "/builds"
const pool = LLM_PACKAGE + "/environmentprovider"
const repo = LLM_PACKAGE + "/coderepository"
const checkout = { repository: "team/code", base: "trunk", directory: "pkg" }

const row = (
  kind: string,
  id: string,
  properties: Record<string, unknown>
) => ({ kind, id, properties, version: 7 })
async function open({
  rev = 18,
  runtime = "agentsubstrate",
  missing = false,
  githubAccount = true,
  stale = false,
} = {}) {
  await saveSession("secret", "ada.example.com", "token-1")
  const writes: { path: string; method: string; body: unknown }[] = []
  const reads: string[] = []
  vi.stubGlobal(
    "fetch",
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), "https://example.test")
      if (init?.method && init.method !== "GET") {
        writes.push({
          path: url.pathname,
          method: init.method,
          body: init.body ? JSON.parse(String(init.body)) : null,
        })
        return Response.json(row(GRANT_KIND, "grant", {}))
      }
      const { kinds, referencing } = JSON.parse(
        url.searchParams.get("filter") ?? "{}"
      ) as { kinds: string[]; referencing?: { property: string; ref: string } }
      const kind = kinds[0]
      reads.push(kind)
      if (kind === ENVIRONMENT_KIND)
        return Response.json({
          records: [
            row(kind, "builds", {
              ...checkout,
              enabled: true,
              lifecycle: "ondemand",
              label: "Work",
              runtime,
              provider: { ref: worker },
              environmentProvider: { ref: pool + "/lab" },
              codeRepository: { ref: repo + "/code" },
              ...(githubAccount ? { githubAccount: "linked-account" } : {}),
            }),
          ],
          included: {
            [pool + "/lab"]: row(pool, "lab", {
              label: "Private VM",
              runtime,
              enabled: true,
              connections: [{ ref: worker }],
            }),
            [repo + "/code"]: row(repo, "code", checkout),
            [worker]: row(MCP_SERVER_KIND, "builds", {
              label: "Build host",
              enabled: true,
              status: "connected",
              preset: missing ? "custom" : "sandbox",
              grantBinding: "private-binding",
              authToken: "hidden-token",
              url: "https://private.test/?private-key",
              policy: { mode: "readwrite", deniedTools: ["run_script"] },
              discoveredTools: [
                "workspace_open",
                "workspace_diff",
                "workspace_publish",
                "workspace_ci",
                "workspace_take",
                "run_script",
              ].map((name) => ({ name })),
            }),
          },
        })
      if (kind === GRANT_KIND)
        expect(referencing).toEqual({ property: "provider", ref: worker })
      if (!url.searchParams.get("after"))
        return Response.json({ records: [], cursor: "next-page" })
      return Response.json({
        records:
          kind === AGENT_KIND
            ? [row(kind, agent, {})]
            : [
                row(GRANT_KIND, "grant", {
                  provider: { ref: worker },
                  agent: { ref: AGENT_KIND + "/" + agent },
                  tools: [
                    "workspace_open",
                    "workspace_diff",
                    "workspace_publish",
                  ],
                  binding: stale ? "previous" : "private-binding",
                }),
              ],
      })
    }
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  client.setQueryData(discoveryQueryOptions.queryKey, {
    features: [{ name: "agents", stability: "experimental", revision: rev }],
  })
  const app = createRouter({
    routeTree: router.routeTree,
    InnerWrap: router.options.InnerWrap,
    history: createMemoryHistory({ initialEntries: [path] }),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={app} />
    </QueryClientProvider>
  )
  return { writes, reads }
}

it.each(["agentsubstrate", "docker"])(
  "reviews %s grants and publishing requirements without sharing credentials",
  async (runtime) => {
    const { writes, reads } = await open({ runtime })
    expect(crumbsFor(path).slice(-2)).toEqual([
      { label: "Environments", to: "/sandboxes/environments" },
      { label: "Agent access" },
    ])
    await screen.findByText(/GitHub account is linked/)
    await screen.findByText("Access granted to Moss")
    expect(
      screen.getByText(
        /https:\/\/github\.com\/team\/code\.git · Branch trunk · Folder pkg/
      )
    ).toBeTruthy()
    expect(reads.filter((k) => k === GRANT_KIND)).toHaveLength(2)
    fireEvent.change(screen.getByLabelText("Agent for connection"), {
      target: { value: agent },
    })
    expect(
      screen.getByLabelText<HTMLInputElement>("Run a script").disabled
    ).toBe(true)
    expect(
      screen.getByLabelText<HTMLInputElement>("Open a pull request").checked
    ).toBe(true)
    expect(
      screen.queryByLabelText("Allow in Auto – Open a pull request")
    ).toBeNull()
    expect(document.body.innerHTML).not.toMatch(
      /hidden-|private-|private\.test/
    )
    expect(writes).toEqual([])
    fireEvent.click(screen.getByLabelText("Check pull request status"))
    // A tool that a newer worker brought is there to add.
    fireEvent.click(screen.getByLabelText("Take a helper’s changes"))
    fireEvent.click(screen.getByRole("button", { name: "Save grant" }))
    await waitFor(() =>
      expect(writes).toEqual([
        {
          method: "PATCH",
          path: "/api/v1/" + GRANT_KIND + "/grant",
          body: {
            ifVersion: 7,
            properties: {
              binding: "private-binding",
              tools: [
                "workspace_open",
                "workspace_diff",
                "workspace_publish",
                "workspace_ci",
                "workspace_take",
              ],
              automatic: [],
            },
          },
        },
      ])
    )
  }
)

it("hides controls for a different connection type", async () => {
  const { reads, writes } = await open({ missing: true })
  await screen.findByText(/Couldn’t load this environment/)
  expect(reads).toEqual([ENVIRONMENT_KIND])
  expect(screen.queryByLabelText("Agent for connection")).toBeNull()
  expect(writes).toEqual([])
})

it("requires catalog support even for a direct visit", async () => {
  const { reads } = await open({ rev: 1 })
  await screen.findByText(/doesn’t support sandbox activity/)
  expect(reads).toEqual([])
})

it("allows revoking stale grants when publishing is not configured", async () => {
  const { writes } = await open({ githubAccount: false, stale: true })
  await screen.findByText(/No GitHub account is selected/)
  await screen.findByText(/Access is blocked for Moss/)
  fireEvent.change(screen.getByLabelText("Agent for connection"), {
    target: { value: agent },
  })
  expect(document.body.innerHTML).not.toMatch(/linked-account|acting for Ada/)
  fireEvent.click(screen.getByRole("button", { name: "Revoke access" }))
  await waitFor(() =>
    expect(writes).toEqual([
      {
        method: "DELETE",
        path: "/api/v1/" + GRANT_KIND + "/grant",
        body: null,
      },
    ])
  )
})
