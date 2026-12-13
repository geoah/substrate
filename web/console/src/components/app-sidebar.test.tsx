// @vitest-environment jsdom
/** The sidebar's collection groups: one per package, one per provider, and
 * Substrate; provider and Substrate groups start folded;
 * favorites and folds persist on the console preference record.
 *
 * The group components are rendered on their own rather than through
 * `AppSidebar`: the whole sidebar pulls the kind registry, the repository and
 * the bundle statuses over the network, and none of them says anything about
 * a group's shape. The router is a real one, because `Link` builds its href
 * from the route tree. */

import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import {
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vitest"

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import type { ReactNode } from "react"
import { NuqsTestingAdapter } from "nuqs/adapters/testing"

import type { KindInfo } from "@/lib/api/types"
import { saveSession } from "@/lib/api/session"
import { kindsQueryOptions } from "@/lib/api/kinds"
import { AllDataPage } from "@/pages/all-data"
import { collectionGroups } from "@/lib/collections"
import { useSidebarPeek } from "./app-shell"
import {
  AppSidebar,
  CollectionGroupNav,
  Favorites,
  ProviderCount,
} from "./app-sidebar"
import { ConsolePreferencesProvider } from "./console-preferences"
import { SidebarProvider, SidebarTrigger } from "./ui/sidebar"

function kind(identity: string, purpose?: string): KindInfo {
  const [authority, pkg, name] = identity.split("/")
  return {
    identity,
    name,
    authority,
    package: pkg,
    version: 1,
    source: "installed",
    description: "",
    definition: { properties: {}, ...(purpose && { purpose }) },
  }
}

const [people, tasks, google] = collectionGroups([
  kind("~/tasks/task"),
  kind("~/tasks/project"),
  kind("~/tasks/tasklog", "supporting"),
  kind("~/people/person"),
  kind("providers.substrate.reamde.dev/google/contact"),
])

let storedPreferences: Record<string, unknown> = {}

beforeEach(() => {
  storedPreferences = {}
  localStorage.clear()
  vi.stubGlobal(
    "fetch",
    vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === "PUT")
        storedPreferences = JSON.parse(String(init.body)).properties
      return new Response(
        JSON.stringify({
          id: "navigation",
          kind: "substrate.reamde.dev/core/consolepreference",
          version: 1,
          properties: storedPreferences,
        }),
        { status: 200 }
      )
    })
  )
})

function renderGroups() {
  return renderTree(
    <>
      <Favorites />
      <CollectionGroupNav group={people} />
      <CollectionGroupNav group={tasks} />
      <CollectionGroupNav group={google} />
    </>
  )
}

function renderTree(tree: ReactNode, kinds?: KindInfo[]) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  if (kinds) client.setQueryData(kindsQueryOptions.queryKey, kinds)
  const rootRoute = createRootRoute({
    component: () => (
      <QueryClientProvider client={client}>
        <ConsolePreferencesProvider everyday>{tree}</ConsolePreferencesProvider>
      </QueryClientProvider>
    ),
  })
  // The paths the links spell have to exist, or the router has no href to
  // build. Their components are never reached: the memory history stays at the
  // root, which renders the groups under test.
  const routeTree = rootRoute.addChildren(
    [
      "/data",
      "/agents",
      "/tools",
      "/providers",
      "/history",
      "/settings",
      "/settings/sessions",
      "/settings/apps",
      "/settings/assistants",
      "/settings/developer",
      "/login",
      "/data/$authority",
      "/data/$authority/$pkg",
      "/data/$authority/$pkg/$name",
    ].map((path) =>
      createRoute({
        getParentRoute: () => rootRoute,
        path,
        component: () => null,
      })
    )
  )
  const router = createRouter({
    routeTree,
    history: createMemoryHistory({ initialEntries: ["/"] }),
  })
  // The app registers ITS router type globally, so `RouterProvider` asks for
  // that one router; this test tree is a different router of the same shape.
  return render(
    <RouterProvider
      router={
        router as unknown as Parameters<typeof RouterProvider>[0]["router"]
      }
    />
  )
}

async function href(name: string): Promise<string | null> {
  return (await screen.findByRole("link", { name })).getAttribute("href")
}

async function press(label: string | RegExp) {
  const button = await screen.findByRole("button", { name: label })
  await waitFor(() =>
    expect((button as HTMLButtonElement).disabled).toBe(false)
  )
  fireEvent.click(button)
}

beforeAll(() => {
  // `SidebarProvider` asks whether the viewport is a phone; jsdom implements no
  // media queries, and a desktop answer is the one this tree is about.
  window.matchMedia = (media: string) =>
    ({
      media,
      matches: false,
      onchange: null,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
      dispatchEvent: () => false,
    }) as MediaQueryList
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe("everyday groups", () => {
  it("opens Substrate independently of the internal kinds preference in All data", async () => {
    const kinds = [
      kind("substrate.reamde.dev/llm/model"),
      kind("substrate.reamde.dev/llm/provider"),
      kind("substrate.reamde.dev/core/agent"),
      kind("substrate.reamde.dev/core/function"),
      kind("substrate.reamde.dev/core/contact"),
      kind("substrate.reamde.dev/llm/instruction"),
      kind("substrate.reamde.dev/llm/memory"),
      {
        ...kind("substrate.reamde.dev/core/consolepreference"),
        definition: { properties: { showInternalKinds: { type: "bool" } } },
      },
    ]
    renderTree(
      <>
        <SidebarProvider>
          <AppSidebar onSearch={() => {}} />
        </SidebarProvider>
        <NuqsTestingAdapter>
          <AllDataPage />
        </NuqsTestingAdapter>
      </>,
      kinds
    )
    const toggle = await screen.findByRole<HTMLButtonElement>("switch", {
      name: "Show internal kinds",
    })
    await waitFor(() => expect(toggle.disabled).toBe(false))
    const nav = within(screen.getByRole("navigation", { name: "Data" }))
    const substrate = nav.getByRole("button", { name: /^Substrate/ })
    expect(substrate.getAttribute("aria-expanded")).toBe("false")
    expect(screen.queryByText("Models")).toBeNull()
    await press(/^Substrate/)
    await waitFor(() =>
      expect(storedPreferences.collapsed).toEqual(["group:system:open"])
    )
    expect(substrate.getAttribute("aria-expanded")).toBe("true")
    expect(storedPreferences.showInternalKinds).toBeFalsy()
    for (const [label, path] of [
      ["Agents", "core/agent"],
      ["Functions", "core/function"],
      ["Models", "llm/model"],
      ["Providers", "llm/provider"],
    ]) {
      expect(nav.getByRole("link", { name: label }).getAttribute("href")).toBe(
        `/data/substrate.reamde.dev/${path}`
      )
    }
    for (const [label, group] of [
      ["Contacts", "group:package:substrate.reamde.dev/core/contact"],
      ["Instructions", "group:package:substrate.reamde.dev/llm"],
      ["Memories", "group:package:substrate.reamde.dev/llm"],
    ]) {
      expect(
        nav
          .getByRole("link", { name: label })
          .closest("[data-group]")
          ?.getAttribute("data-group")
      ).toBe(group)
    }
    const input = screen.getByRole("textbox", { name: "Filter collections" })
    fireEvent.change(input, { target: { value: "llm/model" } })
    fireEvent.keyDown(input, { key: "Enter" })
    expect(
      await screen.findByText("1 matching internal kind is hidden.")
    ).toBeTruthy()
    fireEvent.click(toggle)
    await waitFor(() => expect(storedPreferences.showInternalKinds).toBe(true))
    const table = within(screen.getByRole("table"))
    expect(table.getByText("Models")).toBeTruthy()
    expect(table.queryByText("Providers")).toBeNull()
    expect(screen.getByRole("table").textContent).toContain(
      "substrate.reamde.dev/llm/model"
    )
    fireEvent.click(toggle)
    await waitFor(() => expect(storedPreferences.showInternalKinds).toBe(false))
    expect(nav.getByRole("link", { name: "Models" })).toBeTruthy()
    await press(/^Substrate/)
    expect(substrate.getAttribute("aria-expanded")).toBe("false")
    expect(screen.queryByText("Models")).toBeNull()
  })

  it("heads each package's primary collections with the package", async () => {
    renderGroups()
    expect(await href("Tasks")).toBe("/data/~/tasks/task")
    expect(
      [...document.querySelectorAll("[data-slot=collection-group]")].map((g) =>
        g.getAttribute("data-group")
      )
    ).toEqual([
      "group:package:~/people",
      "group:package:~/tasks",
      "group:provider:google",
    ])
    expect(screen.getByRole("button", { name: "Tasks" })).toBeTruthy()
    expect(await href("People")).toBe("/data/~/people/person")
    expect(screen.queryByRole("link", { name: "Task logs" })).toBeNull()
  })

  it("starts a provider's group folded and remembers opening it", async () => {
    renderGroups()
    await screen.findByRole("link", { name: "Tasks" })
    expect(screen.queryByRole("link", { name: "Contacts" })).toBeNull()
    await press(/^From Google/)
    expect(await href("Contacts")).toBe(
      "/data/providers.substrate.reamde.dev/google/contact"
    )
    await waitFor(() =>
      expect(storedPreferences.collapsed).toEqual([
        "group:provider:google:open",
      ])
    )
  })

  it("restores a folded group and reordered favorites in a new session", async () => {
    const first = renderGroups()
    const task = "~/tasks/task"
    const person = "~/people/person"
    await press("Star Tasks")
    await waitFor(() => expect(storedPreferences.favorites).toEqual([task]))
    await press("Star People")
    await waitFor(() =>
      expect(storedPreferences.favorites).toEqual([task, person])
    )
    await press("Move People up")
    await waitFor(() =>
      expect(storedPreferences.favorites).toEqual([person, task])
    )
    await press(/^Tasks/)
    await waitFor(() =>
      expect(storedPreferences.collapsed).toEqual(["group:package:~/tasks"])
    )
    first.unmount()
    renderGroups()
    await waitFor(() =>
      expect(
        screen.getByRole<HTMLButtonElement>("button", {
          name: "Move People up",
        }).disabled
      ).toBe(true)
    )
    // The folded group lists nothing; the favorite still reaches its kind.
    expect(screen.queryByRole("link", { name: "Projects" })).toBeNull()
    expect(await href("Tasks")).toBe("/data/~/tasks/task")
  })

  it("never shows a raw reference as a row's name or tooltip", async () => {
    renderGroups()
    const tasks = await screen.findByRole("link", { name: "Tasks" })
    expect(tasks.getAttribute("title") ?? "").not.toContain("~/")
  })
})

describe("the sidebar navigation structure", () => {
  beforeEach(() => {
    saveSession("secret", "ada.example.com", "token-1")
  })

  it("groups places, Data (with All data first), and Manage in the footer without a technical switch", async () => {
    renderTree(
      <SidebarProvider>
        <AppSidebar onSearch={() => {}} />
      </SidebarProvider>
    )
    const places = await screen.findByRole("navigation", { name: "Places" })
    expect(within(places).getByRole("link", { name: "Home" })).toBeTruthy()
    expect(within(places).getByRole("link", { name: /Agents/ })).toBeTruthy()
    expect(within(places).queryByRole("link", { name: "All data" })).toBeNull()

    const dataNav = screen.getByRole("navigation", { name: "Data" })
    expect(
      within(dataNav)
        .getByRole("link", { name: "All data" })
        .getAttribute("href")
    ).toBe("/data")

    const manage = screen.getByRole("navigation", { name: "Manage" })
    expect(
      within(manage)
        .getByRole("link", { name: /Providers/ })
        .getAttribute("href")
    ).toBe("/providers")
    expect(
      within(manage).getByRole("link", { name: "Tools" }).getAttribute("href")
    ).toBe("/tools")
    expect(
      within(manage).getByRole("link", { name: "History" }).getAttribute("href")
    ).toBe("/history")
    expect(
      within(manage)
        .getByRole("link", { name: "Settings" })
        .getAttribute("href")
    ).toBe("/settings")
    expect(
      screen.queryByRole("switch", { name: "Show technical details" })
    ).toBeNull()

    fireEvent.click(
      within(manage).getByRole("button", { name: "Toggle settings sections" })
    )
    expect(
      within(manage).getByRole("link", { name: "General" }).getAttribute("href")
    ).toBe("/settings")
    expect(
      within(manage)
        .getByRole("link", { name: "Sessions" })
        .getAttribute("href")
    ).toBe("/settings/sessions")
    expect(
      within(manage).getByRole("link", { name: "Apps" }).getAttribute("href")
    ).toBe("/settings/apps")
    expect(
      within(manage)
        .getByRole("link", { name: "AI assistants" })
        .getAttribute("href")
    ).toBe("/settings/assistants")
    expect(
      within(manage)
        .getByRole("link", { name: "Developer" })
        .getAttribute("href")
    ).toBe("/settings/developer")
  })
})

describe("the repository", () => {
  beforeEach(() => {
    saveSession("secret", "ada.example.com", "token-1")
  })

  it("names the repository once and opens a clean account menu without duplicate settings or technical toggle", async () => {
    renderTree(
      <SidebarProvider>
        <AppSidebar onSearch={() => {}} />
      </SidebarProvider>
    )
    const trigger = await screen.findByRole("button", {
      name: "ada.example.com: account menu",
    })
    expect(screen.getAllByText("ada.example.com")).toHaveLength(1)

    fireEvent.click(trigger)
    expect(await screen.findByText("Appearance")).toBeTruthy()
    for (const theme of ["System", "Light", "Dark"])
      expect(
        screen.getByRole("menuitemradio", { name: new RegExp(theme) })
      ).toBeTruthy()
    expect(screen.getByRole("menuitem", { name: /Sign out/ })).toBeTruthy()
    expect(
      screen.queryByRole("menuitem", { name: /Account and settings/ })
    ).toBeNull()
    expect(
      screen.queryByRole("menuitemcheckbox", { name: /Technical details/ })
    ).toBeNull()
  })
})

describe("signing out from the account menu", () => {
  beforeEach(() => {
    saveSession("secret", "ada.example.com", "token-1")
  })

  it("asks first, in the same words as Settings, and cancelling keeps the session", async () => {
    renderTree(
      <SidebarProvider>
        <AppSidebar onSearch={() => {}} />
      </SidebarProvider>
    )
    fireEvent.click(
      await screen.findByRole("button", {
        name: "ada.example.com: account menu",
      })
    )
    fireEvent.click(await screen.findByRole("menuitem", { name: /Sign out/ }))
    const dialog = await screen.findByRole("dialog")
    expect(dialog.textContent).toContain("Sign out?")
    expect(dialog.textContent).toContain(
      "This browser will need your password again."
    )
    const deletes = () =>
      vi
        .mocked(fetch)
        .mock.calls.filter(([, init]) => init?.method === "DELETE")
    expect(deletes()).toHaveLength(0)
    fireEvent.click(within(dialog).getByRole("button", { name: "Cancel" }))
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
    expect(deletes()).toHaveLength(0)
  })

  it("signs out once confirmed", async () => {
    renderTree(
      <SidebarProvider>
        <AppSidebar onSearch={() => {}} />
      </SidebarProvider>
    )
    fireEvent.click(
      await screen.findByRole("button", {
        name: "ada.example.com: account menu",
      })
    )
    fireEvent.click(await screen.findByRole("menuitem", { name: /Sign out/ }))
    const dialog = await screen.findByRole("dialog")
    fireEvent.click(within(dialog).getByRole("button", { name: "Sign out" }))
    await waitFor(() =>
      expect(
        vi
          .mocked(fetch)
          .mock.calls.some(
            ([url, init]) =>
              String(url).endsWith("/tokens/token-1") &&
              init?.method === "DELETE"
          )
      ).toBe(true)
    )
  })
})

/** The collapsed sidebar and the shell's peek, as the shell wires them. */
function PeekHarness() {
  const peek = useSidebarPeek()
  return (
    <>
      {peek.collapsed && (
        <div
          data-testid="edge"
          onMouseEnter={peek.show}
          onMouseLeave={peek.hide}
        />
      )}
      <AppSidebar onSearch={() => {}} peek={peek} />
      <SidebarTrigger
        onMouseEnter={peek.show}
        onMouseLeave={peek.hide}
        onClick={peek.reset}
      />
    </>
  )
}

describe("a collapsed sidebar", () => {
  beforeEach(() => {
    saveSession("secret", "ada.example.com", "token-1")
    localStorage.setItem("substrate.console.sidebarOpen", "false")
  })

  const sidebar = () =>
    document.querySelector("[data-slot=sidebar-container]") as HTMLElement

  it("peeks while the pointer is on the left edge, and tucks away after it leaves", async () => {
    renderTree(<PeekHarness />)
    const edge = await screen.findByTestId("edge")
    expect(sidebar().dataset.peek).toBeUndefined()
    fireEvent.mouseEnter(edge)
    expect(sidebar().dataset.peek).toBe("true")
    fireEvent.mouseLeave(edge)
    fireEvent.mouseEnter(sidebar())
    fireEvent.mouseLeave(sidebar())
    await waitFor(() => expect(sidebar().dataset.peek).toBeUndefined())
  })

  it("peeks from the toggle, and a click opens it for good", async () => {
    renderTree(<PeekHarness />)
    const toggle = await screen.findByRole("button", { name: "Toggle Sidebar" })
    fireEvent.mouseEnter(toggle)
    expect(sidebar().dataset.peek).toBe("true")
    fireEvent.click(toggle)
    await waitFor(() => expect(screen.queryByTestId("edge")).toBeNull())
    expect(sidebar().dataset.peek).toBeUndefined()
    expect(localStorage.getItem("substrate.console.sidebarOpen")).toBe("true")
  })

  it("does not peek an open sidebar that its toggle is closing", async () => {
    localStorage.setItem("substrate.console.sidebarOpen", "true")
    renderTree(<PeekHarness />)
    const toggle = await screen.findByRole("button", { name: "Toggle Sidebar" })
    fireEvent.mouseEnter(toggle)
    fireEvent.click(toggle)
    await screen.findByTestId("edge")
    expect(sidebar().dataset.peek).toBeUndefined()
  })
})

/** The count beside Providers is what that page shows as set up: the
 * installed provider packages and the AI models whose key resolves. */
describe("the Providers count", () => {
  it("adds the AI models with a key to the installed providers", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string) => {
        const url = String(input)
        if (url === "/api/v1/substrate.reamde.dev/core/bundle/status")
          return Response.json({
            items: [
              {
                id: "providers.substrate.reamde.dev/google",
                name: "google",
                authority: "providers.substrate.reamde.dev",
                package: "google",
                installed: true,
                enabled: true,
                accounts: 1,
                functions: 0,
                kinds: 0,
                liveRecords: 0,
                provider: true,
              },
            ],
          })
        if (url.startsWith("/api/v1/records"))
          return Response.json({
            records: [
              {
                id: "openai",
                kind: "substrate.reamde.dev/llm/provider",
                version: 1,
                properties: { apiKey: "••••" },
              },
              {
                id: "gemini",
                kind: "substrate.reamde.dev/llm/provider",
                version: 1,
                properties: {},
              },
            ],
          })
        return Response.json({ features: [] })
      })
    )
    renderTree(<ProviderCount />)
    expect(await screen.findByText("2")).toBeTruthy()
  })
})
