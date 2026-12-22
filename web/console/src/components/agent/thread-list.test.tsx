// @vitest-environment jsdom
/** The chats column: a single New chat button, optional compact agent
 * filter when multiple primary agents exist, scannable two-line chat rows,
 * plus Automated runs and All agents directory tucked behind the options menu. */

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
  within,
} from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { ConsolePreferencesContext } from "@/hooks/use-console-preferences"
import type { ChatRow } from "@/lib/agent-chat"
import type { SubstrateRecord } from "@/lib/api/types"
import { DEFAULT_SETTINGS } from "@/lib/console-preferences"
import { ThreadList } from "./thread-list"
import { CHAT_PAGE, visibleChats } from "./visible-chats"

function record(id: string, properties: Record<string, unknown> = {}) {
  return {
    id,
    kind: "substrate.reamde.dev/core/agent",
    properties,
    labels: {},
    version: 1,
    createdAt: "2026-09-20T10:00:00Z",
    updatedAt: "2026-09-20T10:00:00Z",
  } as unknown as SubstrateRecord
}

const HELPER = "ada.example.com/llm/helper"
const NOTES = "ada.example.com/notes/notekeeper"
const JUDGE = "ada.example.com/llm/judge"
const EDITOR = "ada.example.com/llm/editor"

function row(i: number, agentId: string, title = `Chat ${i}`): ChatRow {
  const at = new Date(Date.UTC(2026, 8, 20, 12, 0, 0) - i * 3600_000)
  return {
    thread: {
      ...record(`t${i}`, { startedAt: at.toISOString() }),
      kind: "substrate.reamde.dev/llm/thread",
      updatedAt: at.toISOString(),
    },
    title,
    agentId,
  }
}

// 30 chats with the helper, 3 with the note keeper, newest first.
const rows = [
  ...Array.from({ length: 30 }, (_, i) => row(i, HELPER)),
  row(40, NOTES, "Weekly notes"),
  row(41, NOTES, "Groceries"),
  row(42, NOTES, "Trip ideas"),
]

describe("visibleChats", () => {
  it("cuts at the limit and says how many it hid", () => {
    const v = visibleChats(rows, { agent: "", query: "", limit: CHAT_PAGE })
    expect(v.chats).toHaveLength(CHAT_PAGE)
    expect(v.chats[0].thread.id).toBe("t0")
    expect(v.matched).toBe(33)
    expect(v.more).toBe(13)
  })

  it("narrows to one agent's chats, then to the search", () => {
    const one = visibleChats(rows, { agent: NOTES, query: "", limit: 20 })
    expect(one.chats.map((r) => r.title)).toEqual([
      "Weekly notes",
      "Groceries",
      "Trip ideas",
    ])
    expect(one.more).toBe(0)
    const found = visibleChats(rows, {
      agent: NOTES,
      query: " TRIP ",
      limit: 20,
    })
    expect(found.chats.map((r) => r.title)).toEqual(["Trip ideas"])
    expect(
      visibleChats(rows, { agent: HELPER, query: "trip", limit: 20 }).matched
    ).toBe(0)
  })
})

function renderList(props: Partial<Parameters<typeof ThreadList>[0]> = {}) {
  const onAgent = vi.fn()
  const onNewChat = vi.fn()
  const onSelect = vi.fn()
  const rootRoute = createRootRoute({
    component: () => (
      <ThreadList
        rows={rows}
        loading={false}
        agents={[
          record(HELPER),
          record(NOTES),
          record(EDITOR, { purpose: "supporting" }),
          record(JUDGE, { hiddenFromChat: true, purpose: "internal" }),
        ]}
        selected=""
        agent=""
        onAgent={onAgent}
        onSelect={onSelect}
        onNewChat={onNewChat}
        {...props}
      />
    ),
  })
  const routeTree = rootRoute.addChildren([
    createRoute({
      getParentRoute: () => rootRoute,
      path: "/agents/$id",
      component: () => null,
    }),
    createRoute({
      getParentRoute: () => rootRoute,
      path: "/data/$authority/$pkg/$name/$id",
      component: () => null,
    }),
  ])
  const router = createRouter({
    routeTree,
    history: createMemoryHistory({ initialEntries: ["/"] }),
  })
  render(
    <RouterProvider
      router={
        router as unknown as Parameters<typeof RouterProvider>[0]["router"]
      }
    />
  )
  return { onAgent, onNewChat, onSelect }
}

afterEach(cleanup)

/** Opens a chat row's menu and picks one of its actions. */
async function pick(list: HTMLElement, title: string, action: string) {
  fireEvent.click(
    within(list).getByRole("button", { name: `Actions: ${title}` })
  )
  fireEvent.click(await screen.findByRole("menuitem", { name: action }))
}

describe("ThreadList", () => {
  it("marks an unread chat and offers Mark as read on it, Mark as unread on the others", async () => {
    const fresh = row(0, HELPER, "New reply")
    const seen = row(1, HELPER, "Old news")
    const onMarkUnread = vi.fn()
    const onMarkRead = vi.fn()
    renderList({
      rows: [fresh, seen],
      unread: new Set([fresh.thread.id]),
      onMarkUnread,
      onMarkRead,
    })
    const chats = await screen.findByRole("navigation", { name: "Chats" })
    const unread = within(chats).getByRole("button", {
      name: /^Unread:\s*New reply/,
    })
    expect(unread.dataset.unread).toBe("true")
    expect(
      within(chats).getByRole("button", { name: /^Old news/ }).dataset.unread
    ).toBeUndefined()

    await pick(chats, "New reply", "Mark as read")
    expect(onMarkRead).toHaveBeenCalledWith(fresh.thread.id)
    await pick(chats, "Old news", "Mark as unread")
    expect(onMarkUnread).toHaveBeenCalledWith(seen.thread.id)
  })

  it("offers no menu where the server keeps no marks", async () => {
    renderList({ rows: [row(0, HELPER, "A chat")] })
    const chats = await screen.findByRole("navigation", { name: "Chats" })
    expect(within(chats).queryByRole("button", { name: /^Actions/ })).toBeNull()
    expect(screen.queryByRole("button", { name: /Archived/ })).toBeNull()
  })

  it("pins and archives from a row's menu, and says which way each goes", async () => {
    const plain = row(0, HELPER, "Plain")
    const kept = row(1, HELPER, "Kept")
    const onPin = vi.fn()
    const onArchive = vi.fn()
    renderList({
      rows: [plain, kept],
      pinned: new Set([kept.thread.id]),
      onPin,
      onArchive,
    })
    const chats = await screen.findByRole("navigation", { name: "Chats" })
    await pick(chats, "Plain", "Pin")
    expect(onPin).toHaveBeenLastCalledWith(plain.thread.id, true)
    await pick(chats, "Kept", "Unpin")
    expect(onPin).toHaveBeenLastCalledWith(kept.thread.id, false)
    await pick(chats, "Plain", "Archive")
    expect(onArchive).toHaveBeenLastCalledWith(plain.thread.id, true)
  })

  it("puts pinned chats in a section of their own above the rest, however old", async () => {
    // The oldest of the helper's thirty chats: past the first page.
    const old = rows[29]
    renderList({ pinned: new Set([old.thread.id]), onPin: vi.fn() })
    const chats = await screen.findByRole("navigation", { name: "Chats" })
    const section = within(chats).getByRole("region", { name: "Pinned" })
    expect(
      within(section)
        .getAllByRole("button", { name: /^Chat \d+/ })
        .map((b) => b.textContent)
    ).toEqual([expect.stringContaining("Chat 29")])
    // Above the day groups, and not listed a second time among them.
    const days = within(chats).getByText("Earlier")
    expect(
      section.compareDocumentPosition(days) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()
    expect(
      within(chats).getAllByRole("button", { name: /^Chat \d+/ })
    ).toHaveLength(CHAT_PAGE + 1)
    fireEvent.click(within(chats).getByRole("button", { name: /Show more/ }))
    expect(
      within(chats).getAllByRole("button", { name: /^Chat 29/ })
    ).toHaveLength(1)
    // The search and the agent narrowing reach the pinned chats too.
    fireEvent.change(screen.getByRole("textbox", { name: "Search chats" }), {
      target: { value: "weekly" },
    })
    expect(within(chats).queryByRole("region", { name: "Pinned" })).toBeNull()
  })

  it("leaves an archived chat out of the list, unless it waits on you", async () => {
    const away = row(0, HELPER, "Put away")
    const asks = row(1, HELPER, "Put away and asking")
    asks.thread.properties.waitingOnPerson = 1
    const here = row(2, HELPER, "Still here")
    const both = row(3, HELPER, "Pinned and put away")
    renderList({
      rows: [away, asks, here, both],
      archived: new Set([away.thread.id, asks.thread.id, both.thread.id]),
      pinned: new Set([both.thread.id]),
      onPin: vi.fn(),
      onArchive: vi.fn(),
      onView: vi.fn(),
    })
    const chats = await screen.findByRole("navigation", { name: "Chats" })
    expect(
      within(chats)
        .getAllByRole("button")
        .filter((b) => !b.getAttribute("aria-label"))
        .map((b) => b.textContent)
    ).toEqual([
      expect.stringContaining("Put away and asking"),
      expect.stringContaining("Still here"),
    ])
    // It says why it is here, and the archive wins over the pin.
    const asking = within(chats).getByRole("button", {
      name: /^Put away and asking/,
    })
    expect(asking.textContent).toContain("Waiting on you")
    expect(asking.textContent).toContain("Archived")
    expect(within(chats).queryByRole("region", { name: "Pinned" })).toBeNull()
    // The agent filter dropdown shows the narrowed count when opened.
    fireEvent.click(
      screen.getByRole("button", { name: "Filter chats by agent" })
    )
    expect(
      (await screen.findByRole("menuitem", { name: /Primary agents/ }))
        .textContent
    ).toContain("2")
    await pick(chats, "Put away and asking", "Unarchive")
  })

  it("lists the archived chats in the Archived view, where one is unarchived", async () => {
    const away = row(0, HELPER, "Put away")
    const here = row(1, HELPER, "Still here")
    const both = row(2, HELPER, "Pinned and put away")
    const onArchive = vi.fn()
    const onView = vi.fn()
    const props = {
      rows: [away, here, both],
      archived: new Set([away.thread.id, both.thread.id]),
      pinned: new Set([both.thread.id]),
      onPin: vi.fn(),
      onArchive,
      onView,
    }
    renderList(props)
    await screen.findByRole("navigation", { name: "Chats" })
    fireEvent.click(screen.getByRole("button", { name: "Archived" }))
    expect(onView).toHaveBeenLastCalledWith("archived")
    cleanup()

    renderList({ ...props, view: "archived" })
    const archived = await screen.findByRole("navigation", {
      name: "Archived chats",
    })
    expect(screen.getByRole("heading").textContent).toBe("Archived chats")
    expect(
      within(archived)
        .getAllByRole("button")
        .filter((b) => !b.getAttribute("aria-label"))
        .map((b) => b.textContent)
    ).toEqual([
      expect.stringContaining("Put away"),
      expect.stringContaining("Pinned and put away"),
    ])
    // A pinned one keeps its pin for when it comes back, and says so.
    expect(
      within(archived).getByRole("button", { name: /^Pinned:\s*Pinned and/ })
    ).toBeTruthy()
    expect(screen.queryByRole("button", { name: "New chat" })).toBeNull()
    await pick(archived, "Put away", "Unarchive")
    expect(onArchive).toHaveBeenLastCalledWith(away.thread.id, false)
    fireEvent.click(screen.getByRole("button", { name: "Back to chats" }))
    expect(onView).toHaveBeenLastCalledWith("chats")
  })

  it("says so when nothing is archived", async () => {
    renderList({
      rows: [row(0, HELPER, "Still here")],
      onArchive: vi.fn(),
      onView: vi.fn(),
      view: "archived",
    })
    const archived = await screen.findByRole("navigation", {
      name: "Archived chats",
    })
    expect(archived.textContent).toContain("No archived chats.")
  })

  it("says a chat waits on you while a question, a change or a call waits in it", async () => {
    const waiting = row(0, HELPER, "Needs an answer")
    waiting.thread.properties.waitingOnPerson = 2
    const quiet = row(1, HELPER, "Nothing pending")
    quiet.thread.properties.waitingOnPerson = 0
    renderList({ rows: [waiting, quiet] })
    const chats = await screen.findByRole("navigation", { name: "Chats" })
    expect(
      within(chats).getByRole("button", { name: /Needs an answer/ }).textContent
    ).toContain("Waiting on you")
    expect(
      within(chats).getByRole("button", { name: /Nothing pending/ }).textContent
    ).not.toContain("Waiting on you")
  })

  it("marks a chat whose turn is still running", async () => {
    const running = row(0, HELPER, "Busy chat")
    running.thread.properties.status = "running"
    const done = row(1, HELPER, "Quiet chat")
    done.thread.properties.status = "ok"
    renderList({ rows: [running, done] })
    const chats = await screen.findByRole("navigation", { name: "Chats" })
    expect(
      within(chats).getByRole("button", { name: /Busy chat/ }).textContent
    ).toContain("Working")
    expect(
      within(chats).getByRole("button", { name: /Quiet chat/ }).textContent
    ).not.toContain("Working")
  })

  it("marks a chat whose last turn didn't finish, by how it ended", async () => {
    const ended = (
      i: number,
      title: string,
      status: string,
      reason?: string
    ) => {
      const r = row(i, HELPER, title)
      r.thread.properties.status = status
      if (reason) r.thread.properties.reason = reason
      return r
    }
    const paused = ended(5, "At the cap", "overbudget", "max turns reached (8)")
    paused.thread.properties.paused = { limitKind: "agent_cap", reason: "cap" }
    renderList({
      rows: [
        ended(
          0,
          "Cut by a restart",
          "stopped",
          "stopped: the server shut down during the turn"
        ),
        ended(1, "Stopped by me", "stopped", "stopped by api"),
        ended(2, "Out of turns", "overbudget", "max turns reached (8)"),
        ended(3, "Broke", "error", "llm: overloaded"),
        ended(4, "Fine", "ok"),
        paused,
      ],
    })
    const chats = await screen.findByRole("navigation", { name: "Chats" })
    const text = (name: RegExp) =>
      within(chats).getByRole("button", { name }).textContent
    expect(text(/Cut by a restart/)).toContain("Didn’t finish")
    expect(text(/Stopped by me/)).toContain("Stopped")
    expect(text(/Out of turns/)).toContain("Didn’t finish")
    expect(text(/Broke/)).toContain("Failed")
    expect(text(/At the cap/)).toContain("Paused")
    expect(text(/At the cap/)).not.toContain("Didn’t finish")
    const fine = text(/Fine/)
    for (const words of ["Didn’t finish", "Stopped", "Failed", "Working"]) {
      expect(fine).not.toContain(words)
    }
  })

  it("keeps a pinned chat with a supporting agent in Pinned", async () => {
    const primary = row(0, HELPER, "Primary chat")
    const support = row(1, EDITOR, "Pinned supporting chat")
    renderList({
      rows: [primary, support],
      pinned: new Set([support.thread.id]),
      onPin: vi.fn(),
    })
    const chats = await screen.findByRole("navigation", { name: "Chats" })
    const section = within(chats).getByRole("region", { name: "Pinned" })
    expect(
      within(section).getAllByRole("button", { name: /Pinned supporting chat/ })
        .length
    ).toBeGreaterThan(0)
  })

  it("leaves an archived run out of the Automated view", async () => {
    const run = row(0, HELPER, "Scheduled run")
    const archivedRun = row(1, HELPER, "Archived run")
    renderList({
      rows: [run, archivedRun],
      view: "automated",
      archived: new Set([archivedRun.thread.id]),
      onArchive: vi.fn(),
    })
    const chats = await screen.findByRole("navigation", {
      name: "Automated runs",
    })
    expect(
      within(chats).getAllByRole("button", { name: /Scheduled run/ }).length
    ).toBeGreaterThan(0)
    expect(
      within(chats).queryByRole("button", { name: /Archived run/ })
    ).toBeNull()
  })

  it("filters out supporting and internal agent chats by default unless waiting, selected, or explicitly picked", async () => {
    const primary = row(0, HELPER, "Primary chat")
    const support = row(1, EDITOR, "Supporting quiet chat")
    const supportWaiting = row(2, EDITOR, "Supporting waiting chat")
    supportWaiting.thread.properties.waitingOnPerson = 1
    renderList({ rows: [primary, support, supportWaiting] })
    const chats = await screen.findByRole("navigation", { name: "Chats" })
    expect(
      within(chats).getByRole("button", { name: /Primary chat/ })
    ).toBeTruthy()
    expect(
      within(chats).getByRole("button", { name: /Supporting waiting chat/ })
    ).toBeTruthy()
    expect(
      within(chats).queryByRole("button", { name: /Supporting quiet chat/ })
    ).toBeNull()

    cleanup()
    renderList({ rows: [primary, support], agent: EDITOR })
    const narrowed = await screen.findByRole("navigation", { name: "Chats" })
    expect(
      within(narrowed).getByRole("button", { name: /Supporting quiet chat/ })
    ).toBeTruthy()
    expect(
      within(narrowed).queryByRole("button", { name: /Primary chat/ })
    ).toBeNull()
  })

  it("omits a stacked Agents sidebar nav and uses a compact Primary agents filter when multiple primary agents exist", async () => {
    renderList()
    expect(screen.queryByRole("navigation", { name: "Agents" })).toBeNull()
    const filter = await screen.findByRole("button", {
      name: "Filter chats by agent",
    })
    expect(filter.textContent).toContain("Primary agents")
    fireEvent.click(filter)
    expect(
      await screen.findByRole("menuitem", { name: /Primary agents/ })
    ).toBeTruthy()
    expect(
      (await screen.findByRole("menuitem", { name: /Helper/ })).textContent
    ).toContain("30")
  })

  it("hides the agent filter when only one primary agent exists and none is selected", async () => {
    renderList({ agents: [record(HELPER)], rows: [row(0, HELPER, "Solo")] })
    await screen.findByRole("navigation", { name: "Chats" })
    expect(
      screen.queryByRole("button", { name: "Filter chats by agent" })
    ).toBeNull()
  })

  it("shows the most recent chats and more on request", async () => {
    renderList()
    const chats = await screen.findByRole("navigation", { name: "Chats" })
    expect(
      within(chats).getAllByRole("button", { name: /^Chat \d+/ })
    ).toHaveLength(CHAT_PAGE)
    fireEvent.click(within(chats).getByRole("button", { name: /Show more/ }))
    expect(
      within(chats).getAllByRole("button", { name: /^Chat \d+/ })
    ).toHaveLength(30)
    expect(
      within(chats).queryByRole("button", { name: /Show more/ })
    ).toBeNull()
  })

  it("narrows to the picked agent, resets to all, and starts its chats", async () => {
    const { onAgent, onNewChat } = renderList({ agent: NOTES })
    fireEvent.click(
      await screen.findByRole("button", { name: "Filter chats by agent" })
    )
    fireEvent.click(await screen.findByRole("menuitem", { name: /Helper/ }))
    expect(onAgent).toHaveBeenLastCalledWith(HELPER)

    expect(screen.getByRole("heading").textContent).toBe(
      "Chats with Notekeeper"
    )
    const chats = screen.getByRole("navigation", { name: "Chats" })
    expect(
      within(chats)
        .getAllByRole("button")
        .map((b) => b.textContent)
        .filter((t) => !t?.startsWith("Show"))
    ).toHaveLength(3)

    fireEvent.click(screen.getByRole("button", { name: /New chat/ }))
    expect(onNewChat).toHaveBeenLastCalledWith(NOTES)
    fireEvent.click(
      screen.getByRole("button", { name: "Show primary agents’ chats" })
    )
    expect(onAgent).toHaveBeenLastCalledWith("")
  })

  it("opens Add agents and All agents from the chat options menu", async () => {
    const onAddAgents = vi.fn()
    renderList({ onAddAgents })
    fireEvent.click(await screen.findByRole("button", { name: "Chat options" }))
    fireEvent.click(await screen.findByRole("menuitem", { name: "Add agents" }))
    expect(onAddAgents).toHaveBeenCalledOnce()

    fireEvent.click(screen.getByRole("button", { name: "Chat options" }))
    fireEvent.click(await screen.findByRole("menuitem", { name: /All agents/ }))
    const dialog = await screen.findByRole("dialog")
    expect(within(dialog).getByRole("button", { name: /Helper/ })).toBeTruthy()
    const editor = within(dialog).getByRole("button", { name: /Editor/ })
    expect(within(editor).getByText("supporting")).toBeTruthy()
    expect(within(dialog).getByText("Runs on its own")).toBeTruthy()
    expect(
      within(dialog).getByRole("link", { name: /Judge/ }).getAttribute("href")
    ).toBe(`/agents/${encodeURIComponent(JUDGE)}`)

    fireEvent.change(
      within(dialog).getByRole("textbox", { name: "Search agents" }),
      { target: { value: "editor" } }
    )
    expect(within(dialog).queryByRole("button", { name: /Helper/ })).toBeNull()
    expect(within(dialog).getByRole("button", { name: /Editor/ })).toBeTruthy()
  })

  it("switches to Automated runs from the options menu", async () => {
    const onView = vi.fn()
    renderList({ onView })
    fireEvent.click(await screen.findByRole("button", { name: "Chat options" }))
    fireEvent.click(
      await screen.findByRole("menuitem", { name: "Automated runs" })
    )
    expect(onView).toHaveBeenLastCalledWith("automated")

    cleanup()
    renderList({ view: "automated", onView })
    expect(
      await screen.findByRole("navigation", { name: "Automated runs" })
    ).toBeTruthy()
    expect(screen.getByRole("heading").textContent).toBe("Automated runs")
    expect(screen.queryByRole("button", { name: "New chat" })).toBeNull()
  })

  it("keeps chat rows scannable in two lines without reply previews or tally clutter", async () => {
    renderTechnical()
    const chats = await screen.findByRole("navigation", { name: "Chats" })
    const chat = within(chats).getByRole("button", { name: /Costed/ })
    expect(chat.textContent).not.toContain("2 turns")
    expect(chat.textContent).not.toContain("1,500 tokens")
    expect(chat.textContent).not.toContain("$0.0042")
  })

  it("never dates a chat in the future", async () => {
    const ahead = new Date(Date.now() + 8 * 3600_000).toISOString()
    renderList({
      rows: [
        {
          thread: {
            ...record("tf", { startedAt: ahead }),
            kind: "substrate.reamde.dev/llm/thread",
            updatedAt: ahead,
          },
          title: "Skewed",
          agentId: HELPER,
        },
      ],
    })
    const chats = await screen.findByRole("navigation", { name: "Chats" })
    const chat = within(chats).getByRole("button", { name: /Skewed/ })
    expect(chat.textContent).toContain("just now")
    expect(chat.textContent).not.toMatch(/in \d/)
  })
})

describe("ThreadList sheet spacing", () => {
  it("reserves top-right space for the sheet close button when inSheet is true", async () => {
    renderTechnical(true)
    const heading = await screen.findByRole("heading", { name: "Chats" })
    expect(heading.parentElement?.className).toContain("pr-9")
  })

  it("omits the sheet close clearance when inSheet is omitted", async () => {
    renderTechnical()
    const heading = await screen.findByRole("heading", { name: "Chats" })
    expect(heading.parentElement?.className).not.toContain("pr-9")
  })

  it("keeps the thread list root clipped and the nav scroller flex-contained", async () => {
    renderTechnical()
    const nav = await screen.findByRole("navigation", { name: "Chats" })
    const root = nav.parentElement as HTMLElement
    const controls = root.firstElementChild as HTMLElement

    expect(Array.from(root.classList)).toEqual(
      expect.arrayContaining([
        "flex",
        "h-full",
        "min-h-0",
        "flex-1",
        "flex-col",
        "overflow-hidden",
      ])
    )
    expect(controls.classList.contains("shrink-0")).toBe(true)
    expect(Array.from(nav.classList)).toEqual(
      expect.arrayContaining([
        "min-h-0",
        "flex-1",
        "overflow-y-auto",
        "overscroll-contain",
      ])
    )
  })
})

function renderTechnical(inSheet?: boolean) {
  const rootRoute = createRootRoute({
    component: () => (
      <ConsolePreferencesContext.Provider
        value={{
          preferences: {
            collapsed: [],
            favorites: [],
            sidebarOpen: true,
            ...DEFAULT_SETTINGS,
            technicalDetails: true,
          },
          busy: false,
          change: () => {},
          set: () => {},
        }}
      >
        <ThreadList
          rows={[
            {
              thread: {
                ...record("tc", {
                  startedAt: "2026-09-20T10:00:00Z",
                  status: "ok",
                  turns: 2,
                  totalTokens: 1500,
                  costUSD: 0.0042,
                }),
                kind: "substrate.reamde.dev/llm/thread",
              },
              title: "Costed",
              agentId: HELPER,
            },
          ]}
          loading={false}
          agents={[record(HELPER)]}
          selected=""
          agent=""
          onAgent={() => {}}
          onSelect={() => {}}
          onNewChat={() => {}}
          inSheet={inSheet}
        />
      </ConsolePreferencesContext.Provider>
    ),
  })
  const router = createRouter({
    routeTree: rootRoute,
    history: createMemoryHistory({ initialEntries: ["/"] }),
  })
  render(
    <RouterProvider
      router={
        router as unknown as Parameters<typeof RouterProvider>[0]["router"]
      }
    />
  )
}
