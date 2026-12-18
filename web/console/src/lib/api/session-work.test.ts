// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"

import { readLocalSettings, saveConsoleAction } from "@/lib/console-preferences"
import { loadBrowsePrefs, saveBrowsePrefs } from "@/lib/filters"
import { loadTablePrefs, saveTablePrefs } from "@/lib/table-prefs"

import * as sessionStorage from "./session-storage"
import { logout } from "./auth"
import { fetchBlob, putBlob } from "./blobs"
import { downloadExport } from "./export"
import { request } from "./http"
import { putRecord } from "./records"
import {
  clearSession,
  getToken,
  saveSession,
  setRepository,
  setSessionChangedHandler,
  setUnauthorizedHandler,
} from "./session"

const fetcher = vi.fn<typeof fetch>()
const expired = vi.fn()

beforeEach(async () => {
  vi.stubGlobal("fetch", fetcher)
  await saveSession("first", "notes.example.com", "t1", "ada.example.com")
  setUnauthorizedHandler(expired)
})

afterEach(() => {
  setSessionChangedHandler(null)
  setUnauthorizedHandler(null)
  localStorage.clear()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  vi.resetAllMocks()
})

function anotherTabSignsIn() {
  localStorage.setItem("substrate.session", "tab.second")
}

it("never overwrites another tab when encryption finishes late", async () => {
  const changed = vi.fn()
  setSessionChangedHandler(changed)
  let resolve!: (value: string) => void
  const sealed = new Promise<string>((done) => {
    resolve = done
  })
  vi.spyOn(sessionStorage, "sealSession").mockReturnValueOnce(sealed)
  const pending = setRepository("renamed.example.com")
  anotherTabSignsIn()
  resolve("v1.stale")
  await pending
  expect(changed).toHaveBeenCalledExactlyOnceWith("external")
  expect(localStorage.getItem("substrate.session")).toBe("tab.second")
  expect(getToken()).toBeNull()
})

it("leaves a signed-out page when another tab creates a sealed sign-in", () => {
  clearSession()
  const changed = vi.fn()
  setSessionChangedHandler(changed)
  localStorage.setItem("substrate.session", "v1.other")
  window.dispatchEvent(new Event("storage"))
  expect(changed).toHaveBeenCalledExactlyOnceWith("external")
  expect(getToken()).toBeNull()
})

it("keeps local views across a rename and removes them on sign-out", async () => {
  const filter = ["state~eq~open"]
  saveBrowsePrefs("~/tasks", "task", { filter })
  saveTablePrefs("tasks", { hidden: ["status"] })
  const view = { id: "v", name: "Open", collection: "~/tasks/task", filter }
  await saveConsoleAction({ type: "view", view })
  await setRepository("renamed.example.com")
  expect(loadBrowsePrefs("~/tasks", "task")).toEqual({ filter })
  expect(readLocalSettings().views).toEqual([view])
  expect(loadTablePrefs("tasks")).toEqual({ hidden: ["status"] })
  fetcher.mockResolvedValue(new Response(null, { status: 204 }))
  await logout()
  expect(localStorage.length).toBe(0)
  await saveSession("second", "notes.example.com", "t2")
  expect(loadBrowsePrefs("~/tasks", "task")).toBeNull()
  expect(loadTablePrefs("tasks")).toBeNull()
  expect(readLocalSettings().views).toBeUndefined()
})

it("discards old unowned views without resetting appearance", () => {
  localStorage.setItem("substrate.browse.~/tasks/task", "{}")
  localStorage.setItem("substrate.table.tasks", "{}")
  localStorage.setItem("substrate.console.views", "[]")
  localStorage.setItem("theme", "dark")
  setSessionChangedHandler(vi.fn())
  expect(Object.keys(localStorage).sort()).toEqual([
    "substrate.session",
    "theme",
  ])
})

it.each(["storage", "pageshow", "focus"])("retires the tab on %s", (event) => {
  const changed = vi.fn()
  setSessionChangedHandler(changed)
  anotherTabSignsIn()
  window.dispatchEvent(new Event(event))
  expect(changed).toHaveBeenCalledExactlyOnceWith("external")
  expect(getToken()).toBeNull()
  clearSession()
  expect(localStorage.getItem("substrate.session")).toContain("second")
})

it("blocks a pending editor and new writes before the storage event arrives", async () => {
  const changed = vi.fn()
  setSessionChangedHandler(changed)
  const pending = putRecord("~", "tasks", "task", "one", { properties: {} })
  anotherTabSignsIn()
  await expect(pending).rejects.toMatchObject({ code: "auth" })
  await expect(request("DELETE", "/tokens/one")).rejects.toMatchObject({
    code: "auth",
  })
  expect(changed).toHaveBeenCalledExactlyOnceWith("external")
  expect(fetcher).not.toHaveBeenCalled()
})

describe.each([
  ["JSON", () => request("GET", "/identity")],
  ["blob read", () => fetchBlob("file")],
  ["blob write", () => putBlob("text")],
  ["export", () => downloadExport()],
] as const)("%s", (_name, send) => {
  it.each([200, 401])(
    "discards a late %i even if the transport ignores abort",
    async (status) => {
      fetcher.mockResolvedValue(Response.json({ size: 4 }, { status }))
      const pending = send()
      const signal = fetcher.mock.calls[0][1]?.signal
      clearSession()
      await saveSession("second", "notes.example.com", "t2")
      expect(signal?.aborted).toBe(true)
      await expect(pending).rejects.toMatchObject({ code: "auth" })
      expect(getToken()).toBe("second")
      expect(expired).not.toHaveBeenCalled()
    }
  )
})

it("checks the session again after consuming the response body", async () => {
  const response = Response.json({})
  const read = vi.spyOn(response, "text").mockImplementation(async () => {
    anotherTabSignsIn()
    return "{}"
  })
  fetcher.mockResolvedValue(response)
  setSessionChangedHandler(vi.fn())
  await expect(request("GET", "/identity")).rejects.toMatchObject({
    code: "auth",
  })
  expect(read).toHaveBeenCalledOnce()
})
