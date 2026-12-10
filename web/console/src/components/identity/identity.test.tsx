// @vitest-environment jsdom
/** The identity marks' promises: a record is never a bare id, "You" is a
 * person on a disc and never a letter, and technical mode is what puts a full
 * kind reference beside a label. */

import type { ReactNode } from "react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router"
import { cleanup, render, screen, waitFor } from "@testing-library/react"
import { afterEach, describe, expect, it, vi, beforeEach } from "vitest"
import { seedActors } from "@/lib/actors.test-fixtures"

import { ActorRef } from "./actor-ref"
import { KindCard, KindRef } from "./kind-ref"
import { RecordCard, RecordRef } from "./record-ref"
import { ReferenceValue } from "./reference-value"
import { StateBadge } from "./state-badge"
import {
  ConsolePreferencesContext,
  type ConsolePreferencesContextValue,
} from "@/hooks/use-console-preferences"
import { kindsQueryOptions } from "@/lib/api/kinds"
import { recordQueryOptions } from "@/lib/api/records"
import type { KindInfo, SubstrateRecord } from "@/lib/api/types"
import { DEFAULT_SETTINGS } from "@/lib/console-preferences"
import { packageRows, packagesQueryOptions } from "@/lib/packages"
import { recordTitleQueryOptions } from "@/lib/reference-titles"

beforeEach(() => seedActors())

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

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

/** Renders `ui` under a real router (Link builds its href from the route
 * tree), optionally a QueryClient, and a technical-mode switch. */
function renderWith(
  ui: ReactNode,
  {
    technical = false,
    client,
  }: { technical?: boolean; client?: QueryClient } = {}
) {
  const tree = (
    <ConsolePreferencesContext.Provider value={preferences(technical)}>
      {ui}
    </ConsolePreferencesContext.Provider>
  )
  const rootRoute = createRootRoute({
    component: () =>
      client ? (
        <QueryClientProvider client={client}>{tree}</QueryClientProvider>
      ) : (
        tree
      ),
  })
  const routeTree = rootRoute.addChildren(
    [
      "/data/$authority/$pkg/$name",
      "/data/$authority/$pkg/$name/$id",
      "/actors/$actorId",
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
  return render(
    <RouterProvider
      router={
        router as unknown as Parameters<typeof RouterProvider>[0]["router"]
      }
    />
  )
}

const PERSON = "samples.substrate.reamde.dev/people/person"

describe("RecordRef", () => {
  it("shows the title it is given and links the record", async () => {
    renderWith(<RecordRef kind={PERSON} id="grace" title="Grace Hopper" />)
    const link = await screen.findByRole("link", { name: /Grace Hopper/ })
    expect(link.getAttribute("href")).toBe(
      "/data/samples.substrate.reamde.dev/people/person/grace"
    )
  })

  it("never shows a bare id: an untitled record is named by its kind", async () => {
    renderWith(<RecordRef kind={PERSON} id="kq3v9x2m41pf" />)
    const link = await screen.findByRole("link")
    expect(link.textContent).toBe("Untitled person")
    expect(link.textContent).not.toContain("kq3v9x2m41pf")
  })

  it("reads the title when only the reference is known", async () => {
    const fetch = vi.fn(async (url: string) => {
      const u = decodeURIComponent(String(url))
      if (u.includes("substrate.reamde.dev/core/kind")) {
        return Response.json({
          records: [
            {
              id: PERSON,
              kind: "substrate.reamde.dev/core/kind",
              properties: { names: { singular: "person" } },
            },
          ],
        })
      }
      return Response.json({
        records: [
          { id: "grace", kind: PERSON, properties: { title: "Grace Hopper" } },
        ],
      })
    })
    vi.stubGlobal("fetch", fetch)
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    renderWith(<RecordRef kind={PERSON} id="grace" />, { client })
    await waitFor(() =>
      expect(screen.getByRole("link").textContent).toBe("Grace Hopper")
    )
  })
})

describe("ReferenceValue", () => {
  it("draws a stored reference as its referent, never the {ref} shape", async () => {
    renderWith(
      <ReferenceValue value={{ ref: `${PERSON}/grace` }} title="Grace Hopper" />
    )
    const link = await screen.findByRole("link", { name: /Grace Hopper/ })
    expect(link.getAttribute("href")).toBe(
      "/data/samples.substrate.reamde.dev/people/person/grace"
    )
    expect(document.body.textContent).not.toContain("ref")
  })

  it("keeps the link data a reference carries beside it", async () => {
    renderWith(
      <ReferenceValue
        value={{ ref: `${PERSON}/grace`, role: "Reviewer" }}
        title="Grace Hopper"
      />
    )
    await screen.findByRole("link", { name: /Grace Hopper/ })
    expect(screen.getByText("Role: Reviewer")).toBeTruthy()
  })

  it("reads a value that is not a reference as it is", async () => {
    renderWith(<ReferenceValue value="not a pointer" />)
    expect(await screen.findByText("not a pointer")).toBeTruthy()
    expect(screen.queryByRole("link")).toBeNull()
  })

  // A grant entry is a reference pinned at core's kind kind, so the stored
  // `substrate.reamde.dev/core/kind/*` is the grant `*`: every kind but the
  // auth ones, and no record at all.
  it("draws a grant's glob as the pattern and what it grants, never a record", async () => {
    renderWith(
      <ReferenceValue value={{ ref: "substrate.reamde.dev/core/kind/*" }} />
    )
    const pattern = await screen.findByText(
      "Every kind, except the token, credential and secret kinds"
    )
    expect(pattern.closest("[data-slot=kind-pattern]")?.textContent).toContain(
      "*"
    )
    expect(document.body.textContent).not.toContain("Untitled")
    expect(screen.queryByRole("link")).toBeNull()
  })

  it("names the package or the authority a narrower glob covers", async () => {
    renderWith(
      <ul>
        <li>
          <ReferenceValue value="substrate.reamde.dev/core/kind/samples.substrate.reamde.dev/tasks/*" />
        </li>
        <li>
          <ReferenceValue value="substrate.reamde.dev/core/kind/providers.substrate.reamde.dev/*" />
        </li>
        <li>
          <ReferenceValue value="substrate.reamde.dev/core/kind/substrate.reamde.dev/core/*" />
        </li>
      </ul>
    )
    expect(
      await screen.findByText(
        "Every kind in the package samples.substrate.reamde.dev/tasks"
      )
    ).toBeTruthy()
    expect(
      screen.getByText("Every kind published by providers.substrate.reamde.dev")
    ).toBeTruthy()
    expect(
      screen.getByText(
        "Every kind in the package substrate.reamde.dev/core, except the token, credential and secret kinds"
      )
    ).toBeTruthy()
    expect(document.body.textContent).not.toContain("Untitled")
    expect(screen.queryByRole("link")).toBeNull()
  })

  it("draws a reference at one kind as that kind's full reference", async () => {
    renderWith(
      <ReferenceValue value="substrate.reamde.dev/core/kind/samples.substrate.reamde.dev/tasks/task" />
    )
    const link = await screen.findByRole("link")
    expect(link.getAttribute("href")).toBe(
      "/data/samples.substrate.reamde.dev/tasks/task"
    )
    expect(link.textContent).toBe("samples.substrate.reamde.dev/tasks/task")
    expect(document.body.textContent).not.toContain("Untitled")
  })
})

describe("ActorRef", () => {
  it("names the person You, on a person disc, not a letter", async () => {
    renderWith(<ActorRef actor="act-person" />)
    const link = await screen.findByRole("link")
    expect(link.textContent).toBe("You")
    expect(link.getAttribute("href")).toBe("/actors/act-person")
    const mark = link.querySelector("[data-slot=actor-mark]")
    expect(mark?.getAttribute("data-actor")).toBe("you")
    expect(mark?.querySelector("svg")).not.toBeNull()
  })

  it("shows the raw actor inline only in technical mode", async () => {
    renderWith(<ActorRef actor="act-agent-llm-substrate" />)
    expect((await screen.findByRole("link")).textContent).toBe("Substrateagent")
    cleanup()
    renderWith(<ActorRef actor="act-agent-llm-substrate" />, {
      technical: true,
    })
    expect((await screen.findByRole("link")).textContent).toContain(
      "act-agent-llm-substrate"
    )
  })

  it("marks a provider's function with the provider's badge", async () => {
    renderWith(<ActorRef actor="act-fn-google-synccontacts" />)
    const link = await screen.findByRole("link")
    expect(link.textContent).toBe("GGoogle Contacts sync")
    expect(link.querySelector("[data-slot=provider-badge]")).not.toBeNull()
  })

  it("reads the console token as You in everyday mode and console in technical mode", async () => {
    renderWith(<ActorRef actor="act-person" name="console" />)
    const everyday = await screen.findByRole("link")
    expect(everyday.textContent).toBe("You")
    cleanup()
    renderWith(<ActorRef actor="act-person" name="console" />, {
      technical: true,
    })
    const tech = await screen.findByRole("link")
    expect(tech.textContent).toContain("console")
    cleanup()
    renderWith(<ActorRef actor="act-person" name="console" inlineId={false} />)
    expect((await screen.findByRole("link")).textContent).toBe("You")
  })

  it("keeps named app token labels in everyday mode", async () => {
    renderWith(<ActorRef actor="act-local-app" name="Claude Code" />)
    const link = await screen.findByRole("link")
    expect(link.textContent).toBe("Claude Code")
  })
})

describe("KindRef", () => {
  it("labels a kind by its display plural, and links its collection", async () => {
    renderWith(<KindRef kind={PERSON} />)
    const link = await screen.findByRole("link")
    expect(link.textContent).toBe("People")
    expect(link.getAttribute("href")).toBe(
      "/data/samples.substrate.reamde.dev/people/person"
    )
  })

  it("adds the full reference in technical mode", async () => {
    renderWith(<KindRef kind={PERSON} />, { technical: true })
    expect((await screen.findByRole("link")).textContent).toBe(
      `People${PERSON}`
    )
  })

  it("shows the full reference in reference mode", async () => {
    renderWith(<KindRef kind={PERSON} mode="reference" />)
    expect((await screen.findByRole("link")).textContent).toBe(PERSON)
  })
})

const ORG = "samples.substrate.reamde.dev/people/organization"

function kindInfo(identity: string, definition: Record<string, unknown>) {
  const [authority, pkg, name] = identity.split("/")
  return {
    identity,
    name,
    authority,
    package: pkg,
    version: 1,
    source: "installed",
    description: "",
    definition: { names: { singular: name }, ...definition },
  } satisfies KindInfo
}

/** A client holding the registry, one person and their organization's
 * title, so the cards read without a network. */
function seeded(): QueryClient {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  client.setQueryData(kindsQueryOptions.queryKey, [
    kindInfo(PERSON, {
      properties: {
        name: { type: "string" },
        memberOf: {
          type: "reference",
          kind: ORG,
          displayName: "Works at",
        },
      },
      displayTemplate: "{name}",
    }),
    kindInfo(ORG, { properties: { name: { type: "string" } } }),
  ])
  client.setQueryData(
    recordQueryOptions(
      "samples.substrate.reamde.dev",
      "people",
      "person",
      "linus"
    ).queryKey,
    {
      kind: PERSON,
      id: "linus",
      properties: {
        name: "Linus Pauling",
        memberOf: { ref: `${ORG}/globex` },
      },
    } as unknown as SubstrateRecord
  )
  client.setQueryData(recordTitleQueryOptions(ORG, "globex").queryKey, "Globex")
  return client
}

describe("RecordCard", () => {
  it("names each value by its declared label and a reference by its title", async () => {
    renderWith(<RecordCard kind={PERSON} id="linus" />, { client: seeded() })
    expect(await screen.findByText("Works at")).toBeTruthy()
    expect(screen.getByText("Globex")).toBeTruthy()
    expect(screen.queryByText("memberOf")).toBeNull()
    expect(screen.queryByText("globex")).toBeNull()
    expect(
      screen.getByRole("button", { name: "Copy the reference" })
    ).toBeTruthy()
  })

  it("adds each property's key in technical mode", async () => {
    renderWith(<RecordCard kind={PERSON} id="linus" />, {
      client: seeded(),
      technical: true,
    })
    expect(await screen.findByText("Works at")).toBeTruthy()
    expect(screen.getByText("memberOf")).toBeTruthy()
  })
})

describe("KindCard", () => {
  it("says an agent's collection is made by that agent", async () => {
    const client = seeded()
    client.setQueryData(
      packagesQueryOptions.queryKey,
      packageRows({
        records: [
          {
            kind: "substrate.reamde.dev/core/package",
            id: "samples.substrate.reamde.dev/people",
            properties: {
              declaredBy: {
                ref: "substrate.reamde.dev/core/actor/act-agent-llm-notekeeper",
              },
            },
          } as unknown as SubstrateRecord,
        ],
      })
    )
    renderWith(<KindCard kind={PERSON} />, { client })
    expect(await screen.findByText("Made by Notekeeper")).toBeTruthy()
  })

  it("says a collection with no agent behind it is yours", async () => {
    const client = seeded()
    client.setQueryData(
      packagesQueryOptions.queryKey,
      packageRows({ records: [] })
    )
    renderWith(<KindCard kind={PERSON} />, { client })
    expect(await screen.findByText("Yours")).toBeTruthy()
  })
})

describe("StateBadge", () => {
  it("says a state in plain words, and the stored value in technical mode", async () => {
    renderWith(<StateBadge value="proposed" />)
    expect(
      (await screen.findByText("Suggested"))
        .closest("[data-tone]")
        ?.getAttribute("data-tone")
    ).toBe("pending")
    expect(screen.queryByText("proposed")).toBeNull()
    cleanup()
    renderWith(<StateBadge value="proposed" />, { technical: true })
    expect(await screen.findByText("proposed")).not.toBeNull()
  })
})
