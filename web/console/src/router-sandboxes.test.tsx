// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  createMemoryHistory,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router"
import { cleanup, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { crumbsFor } from "@/components/app-shell"
import { discoveryQueryOptions } from "@/lib/api/discovery"
import { clearSession, saveSession } from "@/lib/api/session"
import { router } from "@/router"

vi.mock("@/components/site/shell-or-landing", async () => ({
  ShellOrLanding: (await import("@tanstack/react-router")).Outlet,
}))

vi.mock("@/pages/sandbox-catalog", () => ({
  SandboxCatalogPage: (props: unknown) => (
    <output>{JSON.stringify(props)}</output>
  ),
}))

afterEach(() => {
  cleanup()
  clearSession()
})

async function open(path: string, revision = 17) {
  await saveSession("secret", "ada.example.com", "token-1")
  const client = new QueryClient()
  client.setQueryData(discoveryQueryOptions.queryKey, {
    features: [{ name: "agents", stability: "experimental", revision }],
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
  return app
}

it.each([
  ["repositories", "new", "Add repository"],
  ["repositories", "edit", "Edit repository"],
  ["machines", "new", "Add machine"],
  ["machines", "edit", "Edit machine"],
  ["environments", "new", "Add environment"],
  ["environments", "edit", "Edit environment"],
])(
  "opens %s %s directly and links back to its list",
  async (section, action, label) => {
    // A record named ‘new’ still has an unambiguous edit URL.
    const id = action === "new" ? undefined : "new"
    const parent = "/sandboxes/" + section
    const path = parent + (id ? "/" + id : "") + "/" + action
    await open(path)
    expect(JSON.parse((await screen.findByRole("status")).textContent)).toEqual(
      { section, action, id }
    )
    const crumbs = crumbsFor(path)
    expect(crumbs.at(-2)?.to).toBe(parent)
    expect(crumbs.at(-1)).toEqual({ label })
  }
)

it("keeps catalog forms behind server discovery even on a direct visit", async () => {
  await open("/sandboxes/environments/worker/edit", 1)
  expect(
    await screen.findByText(/doesn’t support sandbox activity/)
  ).toBeTruthy()
  expect(screen.queryByRole("status")).toBeNull()
})

it.each([
  ["/sandboxes/credentials", "/secrets"],
  ["/sandboxes/providers", "/sandboxes/machines"],
  ["/sandboxes/providers/new", "/sandboxes/machines/new"],
  [
    "/sandboxes/credentials/worker/token",
    "/sandboxes/environments/worker#repository-access",
  ],
  [
    "/sandboxes/credentials/worker/remove",
    "/sandboxes/environments/worker#repository-access",
  ],
])("leads from %s to %s", async (from, to) => {
  const app = await open(from)
  await waitFor(() => expect(app.state.location.href).toBe(to))
})
