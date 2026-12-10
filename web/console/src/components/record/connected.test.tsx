// @vitest-environment jsdom
/** "Connected to": the fan-in grouped by the kind and property it points
 * through, headed in everyday words ("Tasks with this as their Assignee"),
 * carrying a done count where the kind has a done state, folded after ten
 * rows, and without the mapping slots a provider's copies point through. */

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

vi.mock("@tanstack/react-router", () => ({
  Link: ({ children, ...rest }: { children?: ReactNode }) => (
    <a href="#" {...rest}>
      {children}
    </a>
  ),
}))

const PERSON = "ada.example.com/people/person"
const TASK = "ada.example.com/tasks/task"
const CONTACT = "providers.substrate.reamde.dev/google/contact"

const tasks = Array.from({ length: 12 }, (_, i) => ({
  id: `t${i}`,
  kind: TASK,
  properties: { title: `Task ${i}`, status: i < 3 ? "done" : "open" },
  labels: {},
  version: 1,
  createdAt: "",
  updatedAt: "",
}))

// `refuse`: how many continuations the server answers `410 compacted`.
const paging = vi.hoisted(() => ({ more: false, refuse: 0 }))

vi.mock("@/lib/api/http", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/api/http")>()
  const { ApiError } = await import("@/lib/api/types")
  return {
    ...actual,
    request: vi.fn((_method: string, path: string) => {
      if (path.includes("after=") && paging.refuse > 0) {
        paging.refuse--
        return Promise.reject(
          new ApiError("compacted", "list again from the first page", 410)
        )
      }
      if (decodeURIComponent(path).includes("referencing")) {
        const contact = {
          id: "c1",
          kind: CONTACT,
          properties: { title: "Grace (Google)" },
          labels: {},
          version: 1,
          createdAt: "",
          updatedAt: "",
        }
        return Promise.resolve({
          records: [...tasks, contact],
          matches: {
            ...Object.fromEntries(
              tasks.map((t) => [`${TASK}/${t.id}`, [{ property: "assignee" }]])
            ),
            [`${CONTACT}/c1`]: [{ property: "person" }],
          },
          head: 1,
          generation: "g",
          ...(paging.more ? { cursor: "next" } : {}),
        })
      }
      return Promise.resolve({ records: [], head: 1, generation: "g" })
    }),
  }
})

import { ConnectedSection } from "./connected"
import { countWords } from "./record-model"
import { forgetRecoveries, restartRefusedWalks } from "@/lib/api/compacted"
import { request } from "@/lib/api/http"
import {
  ConsolePreferencesContext,
  type ConsolePreferencesContextValue,
} from "@/hooks/use-console-preferences"
import type { KindInfo, SubstrateRecord } from "@/lib/api/types"
import { DEFAULT_SETTINGS } from "@/lib/console-preferences"

const kind = (identity: string, properties: Record<string, unknown>) => {
  const [authority, pkg, name] = identity.split("/")
  return {
    identity,
    name,
    authority,
    package: pkg,
    version: 1,
    source: "installed",
    description: "",
    definition: { properties },
  } satisfies KindInfo
}
const task = kind(TASK, {
  status: { type: "state", states: ["open", "done"], initial: "open" },
  assignee: { type: "reference", kind: PERSON, displayName: "Assignee" },
})
const person = kind(PERSON, {})

const grace: SubstrateRecord = {
  id: "grace",
  kind: PERSON,
  properties: { title: "Grace" },
  labels: {},
  version: 1,
  createdAt: "",
  updatedAt: "",
  linkedFrom: [
    {
      ref: `${CONTACT}/c1`,
      kind: CONTACT,
      property: "person",
      mapping: "ada.example.com/people/googlecontactperson",
    },
  ],
}

function preferences(
  technicalDetails: boolean
): ConsolePreferencesContextValue {
  return {
    preferences: {
      collapsed: [],
      favorites: [],
      sidebarOpen: true,
      ...DEFAULT_SETTINGS,
      technicalDetails,
    },
    busy: false,
    change: () => {},
    set: () => {},
  }
}

function renderSection(
  technical = false,
  elsewhere?: {
    slots: readonly { kind: string; property: string }[]
    where: string
  }
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  client.setQueryData(["registry", "kinds"], [task, person])
  restartRefusedWalks(client)
  return render(
    <ConsolePreferencesContext.Provider value={preferences(technical)}>
      <QueryClientProvider client={client}>
        <ConnectedSection
          record={grace}
          kind={person}
          kinds={[task, person]}
          elsewhere={elsewhere}
        />
      </QueryClientProvider>
    </ConsolePreferencesContext.Provider>
  )
}

afterEach(() => {
  cleanup()
  paging.more = false
  paging.refuse = 0
  vi.mocked(request).mockClear()
  forgetRecoveries()
})

describe("ConnectedSection", () => {
  it("groups by kind and property, in everyday words, without the mapping slot", async () => {
    renderSection()
    await screen.findByText("Tasks")
    const groups = document.querySelectorAll("[data-slot=connected-group]")
    expect(groups).toHaveLength(1)
    expect(groups[0].textContent).toContain("with this as their Assignee")
    expect(groups[0].textContent).toContain("3 of 12 done")
    expect(document.body.textContent).not.toContain("Grace (Google)")
  })

  it("shows ten rows, then all of them on asking", async () => {
    renderSection()
    await screen.findByText("Tasks")
    expect(screen.getAllByRole("link", { name: /Task \d+/ })).toHaveLength(10)
    fireEvent.click(screen.getByRole("button", { name: "Show all 12" }))
    expect(screen.getAllByRole("link", { name: /Task \d+/ })).toHaveLength(12)
  })

  it("names the kind reference and the property key in technical mode", async () => {
    renderSection(true)
    const group = await screen.findByText(/records point here through their/)
    expect(group.closest("[data-slot=connected-group]")?.textContent).toContain(
      "assignee"
    )
  })

  it("keeps every row to one line: the title truncates, the state and date never wrap", async () => {
    renderSection()
    await screen.findAllByRole("link", { name: /Task \d+/ })
    const row = document.querySelector("[data-slot=connected-row]")!
    expect(row.className).not.toMatch(/flex-wrap/)
    const [title, meta] = [...row.children] as HTMLElement[]
    expect(title.className).toMatch(/min-w-0/)
    expect(title.className).toMatch(/flex-1/)
    expect(meta.className).toMatch(/shrink-0/)
    expect(meta.className).toMatch(/whitespace-nowrap/)
    expect(within(meta).getByText(/Open|Done/)).toBeTruthy()
  })

  it("reads the fan-in without asking the server to count it", async () => {
    renderSection()
    await screen.findByText("Tasks")
    const reads = vi
      .mocked(request)
      .mock.calls.map(([, path]) => new URL(path, "http://console.test"))
      .filter((url) => url.searchParams.get("filter")?.includes("referencing"))
    expect(reads.length).toBeGreaterThan(0)
    for (const url of reads) expect(url.searchParams.has("count")).toBe(false)
  })

  it("starts over from the first page when the server can no longer resume it, and shows no error", async () => {
    paging.more = true
    paging.refuse = 1
    renderSection()
    expect(await screen.findByText("3 of the first 12 done")).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Load more" }))
    await waitFor(() => expect(paging.refuse).toBe(0))
    // The fresh first page in place of the old one, never beside it.
    expect(await screen.findByText("3 of the first 12 done")).toBeTruthy()
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Load more" })).toBeTruthy()
    )
    expect(screen.queryByRole("alert")).toBeNull()
    const afters = vi
      .mocked(request)
      .mock.calls.map(([, path]) => new URL(path, "http://console.test"))
      .filter((url) => url.searchParams.get("filter")?.includes("referencing"))
      .map((url) => url.searchParams.get("after"))
    expect(afters).toEqual([null, "next", null])
  })

  it("says what points here didn't load when Load more is refused again within the minute, on another mount too", async () => {
    paging.more = true
    paging.refuse = 2
    const first = renderSection()
    expect(await screen.findByText("3 of the first 12 done")).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Load more" }))
    await waitFor(() => expect(paging.refuse).toBe(1))
    // Started over: the fresh first page, and no error.
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Load more" })).toBeTruthy()
    )
    first.unmount()
    renderSection()
    expect(await screen.findByText("3 of the first 12 done")).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Load more" }))
    expect(
      await screen.findByText(
        /What points here didn’t load: list again from the first page/
      )
    ).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Load more" })).toBeNull()
  })

  it("says a count that did not reach the end in words", async () => {
    expect(countWords(28, true)).toBe("28 or more")
    expect(countWords(28, false)).toBe("28")
    paging.more = true
    renderSection()
    expect(await screen.findByText("3 of the first 12 done")).toBeTruthy()
  })

  it("folds incoming groups already listed by a view above and expands them on click", async () => {
    renderSection(false, {
      slots: [{ kind: TASK, property: "assignee" }],
      where: "Person overview",
    })
    const fold = await waitFor(() => {
      const btn = document.querySelector<HTMLButtonElement>(
        "[data-slot=connected-elsewhere]"
      )
      expect(btn).not.toBeNull()
      return btn!
    })
    expect(fold.getAttribute("aria-expanded")).toBe("false")
    expect(fold.textContent).toContain("12 shown under Person overview")
    expect(fold.textContent).toContain("Tasks")
    expect(document.body.textContent).not.toContain(
      "Nothing else points to this yet."
    )
    expect(
      document.querySelectorAll("[data-slot=connected-group]")
    ).toHaveLength(0)
    fireEvent.click(fold)
    expect(fold.getAttribute("aria-expanded")).toBe("true")
    expect(
      document.querySelectorAll("[data-slot=connected-group]")
    ).toHaveLength(1)
    expect(screen.getAllByRole("link", { name: /Task \d+/ })).toHaveLength(10)
  })
})
