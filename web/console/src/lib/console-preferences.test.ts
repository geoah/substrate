import { QueryClient } from "@tanstack/react-query"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { ApiError } from "@/lib/api/types"
import type { KindInfo } from "@/lib/api/types"
import {
  DEFAULT_SETTINGS,
  applyConsoleAction,
  consolePreferencesOptions,
  declaredSettings,
  preferencesOf,
  readLocalSettings,
  saveConsoleAction,
} from "./console-preferences"
import { request } from "@/lib/api/http"

vi.mock("@/lib/api/http", async (original) => ({
  ...(await original<typeof import("@/lib/api/http")>()),
  request: vi.fn(),
}))
const wire = vi.mocked(request)
beforeEach(() => wire.mockReset())

describe("console preferences", () => {
  it("preserves unrelated state when starring, ordering, and collapsing", () => {
    let prefs = preferencesOf()
    prefs = applyConsoleAction(prefs, {
      type: "favorite",
      key: "example.com/tasks/task",
      starred: true,
    })
    prefs = applyConsoleAction(prefs, {
      type: "favorite",
      key: "example.com/people/person",
      starred: true,
    })
    prefs = applyConsoleAction(prefs, {
      type: "move",
      key: "example.com/people/person",
      direction: -1,
    })
    prefs = applyConsoleAction(prefs, {
      type: "collapse",
      key: "example.com/tasks",
      collapsed: true,
    })
    expect(prefs).toEqual({
      favorites: ["example.com/people/person", "example.com/tasks/task"],
      collapsed: ["example.com/tasks"],
      sidebarOpen: true,
      views: [],
      ...DEFAULT_SETTINGS,
    })
    prefs = applyConsoleAction(prefs, {
      type: "move",
      key: "example.com/people/person",
      direction: -1,
    })
    expect(prefs.favorites[0]).toBe("example.com/people/person")
  })

  it("creates the first preference record with a version precondition", async () => {
    wire
      .mockResolvedValueOnce({ records: [] })
      .mockResolvedValueOnce({ version: 1 })
    await saveConsoleAction({
      type: "collapse",
      key: "example.com",
      collapsed: true,
    })
    expect(wire).toHaveBeenLastCalledWith(
      "PUT",
      "/api/v1/substrate.reamde.dev/core/consolepreference/navigation",
      {
        properties: {
          collapsed: ["example.com"],
          favorites: [],
        },
        ifVersion: 0,
      }
    )
  })

  it("retries a conflict against fresh state without losing another browser's edit", async () => {
    wire
      .mockResolvedValueOnce({ records: [{ version: 1, properties: {} }] })
      .mockRejectedValueOnce(new ApiError("conflict", "changed", 409))
      .mockResolvedValueOnce({
        version: 2,
        properties: { favorites: ["example.com/tasks/task"] },
      })
      .mockResolvedValueOnce({ version: 3 })
    await saveConsoleAction({
      type: "collapse",
      key: "example.com",
      collapsed: true,
    })
    expect(wire).toHaveBeenLastCalledWith("PUT", expect.any(String), {
      properties: {
        collapsed: ["example.com"],
        favorites: ["example.com/tasks/task"],
      },
      ifVersion: 2,
    })
  })

  it("asks for a list, so that no saved preference is not an error", async () => {
    wire.mockResolvedValueOnce({ records: [] })
    const read = () =>
      new QueryClient().fetchQuery({
        ...consolePreferencesOptions(),
        retry: false,
      })
    expect(await read()).toBeNull()
    const [method, path] = wire.mock.calls[0]
    const url = new URL(path, "https://example.test")
    expect(method).toBe("GET")
    expect(url.pathname).toBe("/api/v1/records")
    expect(JSON.parse(url.searchParams.get("filter")!)).toEqual({
      kinds: ["substrate.reamde.dev/core/consolepreference"],
      ids: ["navigation"],
    })
    // A repository without the kind has no preferences either.
    wire.mockRejectedValueOnce(new ApiError("validation", "no such kind", 422))
    expect(await read()).toBeNull()
  })

  it("does not overwrite preferences when the read fails", async () => {
    wire.mockRejectedValueOnce(new ApiError("internal", "unavailable", 503))
    await expect(
      saveConsoleAction({ type: "collapse", key: "a", collapsed: true })
    ).rejects.toThrow("unavailable")
    expect(wire).toHaveBeenCalledTimes(1)
  })
})

/** The stored preference kind, declaring the navigation properties plus
 * whichever display settings this repository's version carries. */
function preferenceKind(...settings: string[]): KindInfo {
  const properties: Record<string, unknown> = {
    collapsed: { type: "string", repeated: true },
    favorites: { type: "string", repeated: true },
    sidebarOpen: { type: "bool" },
  }
  for (const s of settings) properties[s] = { type: "string" }
  return {
    identity: "substrate.reamde.dev/core/consolepreference",
    name: "consolepreference",
    authority: "substrate.reamde.dev",
    package: "core",
    version: settings.length ? 2 : 1,
    source: "builtin",
    description: "",
    definition: { properties },
  }
}

describe("display settings", () => {
  const store = new Map<string, string>()
  beforeEach(() => {
    store.clear()
    vi.stubGlobal("localStorage", {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => void store.set(k, v),
      removeItem: (k: string) => void store.delete(k),
    })
  })

  it("reads the record first, then this browser, then the default", () => {
    const record = {
      id: "navigation",
      kind: "substrate.reamde.dev/core/consolepreference",
      version: 3,
      properties: { recordWidth: "narrow", density: "sideways" },
    } as never
    const prefs = preferencesOf(record, {
      recordWidth: "full",
      density: "compact",
      technicalDetails: true,
    })
    expect(prefs.recordWidth).toBe("narrow")
    // an invalid stored value is no value
    expect(prefs.density).toBe("compact")
    expect(prefs.technicalDetails).toBe(true)
    expect(prefs.tableWidth).toBe("full")
    expect(prefs.theme).toBe("system")
  })

  it("knows which settings the stored kind declares", () => {
    expect(declaredSettings([preferenceKind()])).toEqual(new Set())
    expect(
      declaredSettings([preferenceKind("technicalDetails", "theme")])
    ).toEqual(new Set(["technicalDetails", "theme"]))
    expect(declaredSettings([])).toEqual(new Set())
  })

  it("keeps an undeclared setting in this browser and never writes it", async () => {
    const saved = await saveConsoleAction(
      { type: "set", key: "technicalDetails", value: true },
      declaredSettings([preferenceKind()])
    )
    expect(saved).toBeNull()
    expect(wire).not.toHaveBeenCalled()
    expect(store.get("substrate.console.technicalDetails")).toBe("true")
  })

  it("writes a declared setting to the record, and only declared ones", async () => {
    store.set("substrate.console.density", '"compact"')
    wire
      .mockResolvedValueOnce({
        records: [{ version: 4, properties: { favorites: ["a"] } }],
      })
      .mockResolvedValueOnce({ version: 5 })
    await saveConsoleAction(
      { type: "set", key: "recordWidth", value: "narrow" },
      declaredSettings([preferenceKind("recordWidth")])
    )
    expect(wire).toHaveBeenLastCalledWith("PUT", expect.any(String), {
      properties: {
        collapsed: [],
        favorites: ["a"],
        recordWidth: "narrow",
      },
      ifVersion: 4,
    })
    expect(store.get("substrate.console.recordWidth")).toBe("narrow")
  })

  it("keeps the theme under the key the theme provider has always used", async () => {
    store.set("theme", "dark")
    expect(preferencesOf(null, readLocalSettings()).theme).toBe("dark")
    await saveConsoleAction(
      { type: "set", key: "theme", value: "light" },
      new Set()
    )
    expect(store.get("theme")).toBe("light")
  })

  it("keeps the sidebar in this browser and never writes it to the record", async () => {
    const saved = await saveConsoleAction(
      { type: "sidebar", open: false },
      declaredSettings([preferenceKind("technicalDetails")])
    )
    expect(saved).toBeNull()
    expect(wire).not.toHaveBeenCalled()
    expect(readLocalSettings().sidebarOpen).toBe(false)
    expect(preferencesOf(null, readLocalSettings()).sidebarOpen).toBe(false)
  })

  it("ignores a sidebar state an older console stored on the record", () => {
    const record = {
      id: "navigation",
      kind: "substrate.reamde.dev/core/consolepreference",
      version: 2,
      properties: { sidebarOpen: false },
    } as never
    expect(preferencesOf(record).sidebarOpen).toBe(true)
    expect(preferencesOf(record, { sidebarOpen: false }).sidebarOpen).toBe(
      false
    )
  })

  it("ignores a value outside the setting's range", () => {
    const prefs = preferencesOf()
    expect(
      applyConsoleAction(prefs, {
        type: "set",
        key: "density",
        value: "roomy" as never,
      })
    ).toBe(prefs)
  })
})

describe("saved views", () => {
  const store = new Map<string, string>()
  beforeEach(() => {
    store.clear()
    vi.stubGlobal("localStorage", {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => void store.set(k, v),
      removeItem: (k: string) => void store.delete(k),
    })
  })
  const open = {
    id: "v1",
    collection: "example.com/tasks/task",
    name: "Open",
    filter: ["status~eq~open"],
  }

  it("adds a view, replaces it by id and forgets it", () => {
    let prefs = applyConsoleAction(preferencesOf(), {
      type: "view",
      view: open,
    })
    expect(prefs.views).toEqual([open])
    prefs = applyConsoleAction(prefs, {
      type: "view",
      view: { ...open, name: "Still open" },
    })
    expect(prefs.views?.map((v) => v.name)).toEqual(["Still open"])
    prefs = applyConsoleAction(prefs, { type: "forget-view", id: "v1" })
    expect(prefs.views).toEqual([])
  })

  it("writes the views to the record once the stored kind declares them", async () => {
    wire
      .mockResolvedValueOnce({
        records: [{ version: 7, properties: { favorites: ["a"] } }],
      })
      .mockResolvedValueOnce({ version: 8 })
    await saveConsoleAction(
      { type: "view", view: open },
      declaredSettings([preferenceKind("views")])
    )
    expect(wire).toHaveBeenLastCalledWith("PUT", expect.any(String), {
      properties: { collapsed: [], favorites: ["a"], views: [open] },
      ifVersion: 7,
    })
  })

  it("keeps the views in this browser where the stored kind predates them", async () => {
    const saved = await saveConsoleAction(
      { type: "view", view: open },
      declaredSettings([preferenceKind("technicalDetails")])
    )
    expect(saved).toBeNull()
    expect(wire).not.toHaveBeenCalled()
    expect(preferencesOf(null, readLocalSettings()).views).toEqual([open])
    await saveConsoleAction({ type: "forget-view", id: "v1" }, new Set())
    expect(preferencesOf(null, readLocalSettings()).views).toEqual([])
  })

  it("reads the record's views over this browser's", () => {
    const record = {
      id: "navigation",
      kind: "substrate.reamde.dev/core/consolepreference",
      version: 3,
      properties: { views: [{ ...open, name: "Mine" }, { id: "broken" }] },
    } as never
    expect(
      preferencesOf(record, { views: [open] }).views?.map((v) => v.name)
    ).toEqual(["Mine"])
    expect(preferencesOf(null, { views: [open] }).views).toEqual([open])
  })
})

describe("the Providers welcome", () => {
  const store = new Map<string, string>()
  beforeEach(() => {
    store.clear()
    vi.stubGlobal("localStorage", {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => void store.set(k, v),
      removeItem: (k: string) => void store.delete(k),
    })
  })

  it("is dismissed by its action", () => {
    expect(preferencesOf().welcomeDismissed).toBeUndefined()
    const prefs = applyConsoleAction(preferencesOf(), {
      type: "welcome",
      dismissed: true,
    })
    expect(prefs.welcomeDismissed).toBe(true)
  })

  it("knows the stored kind declares it from version 5", () => {
    expect(declaredSettings([preferenceKind("welcomeDismissed")])).toEqual(
      new Set(["welcomeDismissed"])
    )
  })

  it("is written to the record once the stored kind declares it", async () => {
    wire
      .mockResolvedValueOnce({
        records: [{ version: 4, properties: { favorites: ["a"] } }],
      })
      .mockResolvedValueOnce({ version: 5 })
    await saveConsoleAction(
      { type: "welcome", dismissed: true },
      declaredSettings([preferenceKind("welcomeDismissed")])
    )
    expect(wire).toHaveBeenLastCalledWith("PUT", expect.any(String), {
      properties: { collapsed: [], favorites: ["a"], welcomeDismissed: true },
      ifVersion: 4,
    })
  })

  it("stays in this browser where the stored kind predates it", async () => {
    const declared = declaredSettings([preferenceKind("technicalDetails")])
    expect(
      await saveConsoleAction({ type: "welcome", dismissed: true }, declared)
    ).toBeNull()
    expect(wire).not.toHaveBeenCalled()
    expect(preferencesOf(null, readLocalSettings()).welcomeDismissed).toBe(true)
  })

  it("reads the record's over this browser's", () => {
    const record = {
      id: "navigation",
      kind: "substrate.reamde.dev/core/consolepreference",
      version: 5,
      properties: { welcomeDismissed: false },
    } as never
    expect(
      preferencesOf(record, { welcomeDismissed: true }).welcomeDismissed
    ).toBe(false)
  })
})
