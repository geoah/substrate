// @vitest-environment jsdom
/** The card and the review page of an agent's request say before Apply what
 * it costs, and after it where the owner puts that right. */
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router"
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { afterEach, beforeEach, expect, it, vi } from "vitest"

import { ProposalCard } from "@/components/agent/proposal-card"
import { clearSession, saveSession } from "@/lib/api/session"
import {
  CODE_REPOSITORY_KIND,
  ENVIRONMENT_KIND,
  ENVIRONMENT_PROVIDER_KIND,
} from "@/lib/core-kinds"
import { router } from "@/router"

vi.mock("@/hooks/use-live-records", () => ({ useLiveRecords: vi.fn() }))
vi.mock("@/components/site/shell-or-landing", async () => ({
  ShellOrLanding: (await import("@tanstack/react-router")).Outlet,
}))

const COST =
  "If you apply this, no command runs in Shop until you save its variables again."
const machine = `${ENVIRONMENT_PROVIDER_KIND}/build`
const row = (
  kind: string,
  id: string,
  properties: Record<string, unknown>
) => ({
  kind,
  id,
  version: 1,
  labels: {},
  createdAt: "2030-01-01T10:00:00Z",
  updatedAt: "2030-01-01T10:00:00Z",
  properties,
})
let request: ReturnType<typeof row>
let environment: ReturnType<typeof row>

beforeEach(async () => {
  await saveSession("secret", "ada.example.com", "token-1")
  request = row("substrate.reamde.dev/core/recordpatchrequest", "cr-1", {
    op: "patch",
    decision: "proposed",
    target: { ref: `${CODE_REPOSITORY_KIND}/shop-code` },
    diff: { properties: { setupCommand: "make all" } },
  })
  environment = row(ENVIRONMENT_KIND, "shop", {
    label: "Shop",
    environmentProvider: { ref: machine },
    codeRepository: { ref: `${CODE_REPOSITORY_KIND}/shop-code` },
    variables: [
      {
        name: "API_KEY",
        from: { ref: "substrate.reamde.dev/core/secret/shop-key" },
      },
    ],
  })
  vi.stubGlobal(
    "fetch",
    async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), "https://example.test")
      const path = decodeURIComponent(url.pathname)
      if (path.endsWith("/recordpatchrequest/cr-1")) {
        if (init?.method === "PATCH") {
          request.properties.decision = "accepted"
          environment.properties.needs = ["variables"]
        }
        return Response.json(request)
      }
      if (path.endsWith("/coderepository/shop-code"))
        return Response.json(
          row(CODE_REPOSITORY_KIND, "shop-code", { setupCommand: "make" })
        )
      const kinds =
        JSON.parse(url.searchParams.get("filter") ?? "{}").kinds ?? []
      if (kinds.includes("substrate.reamde.dev/core/kind"))
        return Response.json({
          kinds: [
            {
              identity: CODE_REPOSITORY_KIND,
              name: "coderepository",
              authority: "substrate.reamde.dev",
              package: "llm",
              version: 1,
              source: "seeded",
              description: "",
              definition: {
                properties: { setupCommand: { type: "string" } },
              },
            },
          ],
        })
      if (kinds.includes(ENVIRONMENT_KIND))
        return Response.json({
          records: [environment],
          included: {
            [machine]: row(ENVIRONMENT_PROVIDER_KIND, "build", {
              connect: "agent",
            }),
          },
        })
      return Response.json({ records: [], head: 1 })
    }
  )
})
afterEach(() => {
  cleanup()
  clearSession()
  vi.unstubAllGlobals()
})

function show(path: string, component?: () => React.JSX.Element) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const history = createMemoryHistory({ initialEntries: [path] })
  const mounted = createRouter({
    routeTree: router.routeTree,
    history,
    ...(component && { InnerWrap: component }),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={mounted} />
    </QueryClientProvider>
  )
}

it("says on the card what applying costs, and then leads to the environment", async () => {
  show("/", () => <ProposalCard id="cr-1" />)
  await screen.findByText(COST)
  await act(async () =>
    fireEvent.click(screen.getByRole("button", { name: "Apply" }))
  )
  const link = await screen.findByRole("link", { name: "Open Shop" })
  expect(link.getAttribute("href")).toBe("/sandboxes/environments/shop")
  expect(screen.queryByText(COST)).toBeNull()
})

it("says nothing where the environment holds no secret", async () => {
  environment.properties.variables = [{ name: "MODE", value: "test" }]
  show("/", () => <ProposalCard id="cr-1" />)
  await screen.findByRole("button", { name: "Apply" })
  await screen.findByText("make all")
  await act(() => new Promise((resolve) => setTimeout(resolve, 50)))
  expect(screen.queryByText(/no command runs/i)).toBeNull()
})

it("says it on the review page, unless the owner leaves the command out", async () => {
  show("/change-requests/cr-1")
  await screen.findByText(COST)
  fireEvent.click(screen.getByRole("button", { name: /^Leave out/ }))
  await waitFor(() => expect(screen.queryByText(COST)).toBeNull())
})
