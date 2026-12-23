// @vitest-environment jsdom
import type { AnchorHTMLAttributes, ReactNode } from "react"
import {
  onlineManager,
  QueryClient,
  QueryClientProvider,
} from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import { NuqsTestingAdapter, type UrlUpdateEvent } from "nuqs/adapters/testing"
import { afterEach, beforeEach, expect, it, vi } from "vitest"

import { ScheduledPage } from "./scheduled"
import { Toaster } from "@/components/ui/toast"
import {
  ConsolePreferencesContext,
  type ConsolePreferencesContextValue,
} from "@/hooks/use-console-preferences"
import { useLiveRecords } from "@/hooks/use-live-records"
import type { SubstrateRecord } from "@/lib/api/types"
import { DEFAULT_SETTINGS } from "@/lib/console-preferences"
import { KIND_KIND, SCHEDULED_ACTION_KIND } from "@/lib/core-kinds"

vi.mock("@/hooks/use-live-records", () => ({ useLiveRecords: vi.fn() }))
vi.mock("@tanstack/react-router", () => ({
  Link: ({
    to,
    params,
    search,
    children,
    ...rest
  }: {
    to: string
    params?: Record<string, string>
    search?: Record<string, string>
    children?: ReactNode
  } & AnchorHTMLAttributes<HTMLAnchorElement>) => {
    const path = to.replace(/\$(\w+)/g, (_, key: string) => params?.[key] ?? "")
    const query = search ? `?${new URLSearchParams(search).toString()}` : ""
    return (
      <a href={path + query} {...rest}>
        {children}
      </a>
    )
  },
}))

// A Wednesday noon in Athens, the suite's zone.
const NOW = Date.parse("2026-12-23T10:00:00Z")
const ago = (hours: number) => new Date(NOW - hours * 3_600_000).toISOString()

const MOSS = "substrate.reamde.dev/assistant/moss"
const GARDENER = "samples.substrate.reamde.dev/garden/gardener"
const TASK = "samples.substrate.reamde.dev/tasks/task"
const THREAD = "substrate.reamde.dev/llm/thread"

const row = (
  kind: string,
  id: string,
  properties: Record<string, unknown>
): SubstrateRecord => ({
  id,
  kind,
  version: 4,
  labels: {},
  createdAt: ago(48),
  updatedAt: ago(1),
  properties,
})

function schedule(id: string, properties: Record<string, unknown>) {
  return row(SCHEDULED_ACTION_KIND, id, {
    state: "scheduled",
    enabled: true,
    notifyPolicy: "onfailure",
    runs: 0,
    createdByAgent: { ref: `substrate.reamde.dev/core/agent/${MOSS}` },
    originThread: { ref: `${THREAD}/chat1` },
    ...properties,
  })
}

const due = () =>
  schedule("due", {
    label: "Say what is due",
    runAt: "2026-12-24T07:00:00Z",
    recurrence: { rrule: "FREQ=DAILY", timezone: "Europe/Athens", maxRuns: 20 },
    runs: 3,
    lastRunAt: ago(3),
    lastOutcome: "done",
    lastThread: { ref: `${THREAD}/run1` },
    notifyPolicy: "always",
    action: { followup: { agent: MOSS, prompt: "What is due?\nBe brief." } },
  })
const sensors = () =>
  schedule("sensors", {
    label: "Check the sensors",
    runAt: "2026-12-23T10:09:00Z",
    recurrence: { rrule: "FREQ=HOURLY", timezone: "UTC" },
    createdByAgent: { ref: `substrate.reamde.dev/core/agent/${GARDENER}` },
    originThread: { ref: `${THREAD}/chat2` },
    lastRunAt: ago(1),
    lastOutcome: "followup_overbudget",
    lastError: "the model reached its limit",
    action: { followup: { agent: GARDENER, prompt: "Read the sensors." } },
  })
const ferry = () =>
  schedule("ferry", {
    label: "Close the ferry task",
    runAt: "2026-12-26T12:30:00Z",
    subject: { ref: `${TASK}/ferry` },
    stopWhen: { subjectClosed: true },
    action: {
      patch: {
        target: `${TASK}/ferry`,
        op: "patch",
        diff: { properties: { note: "Tickets are in." } },
      },
    },
  })
const trains = () =>
  schedule("trains", {
    label: "Look for trains",
    state: "canceled",
    enabled: false,
    runAt: ago(20),
    action: { followup: { agent: MOSS, prompt: "Look for trains." } },
  })

interface Sent {
  id: string
  body: unknown
}

let store: SubstrateRecord[]
let sent: Sent[]
let reads: URL[]
/** The status a change is refused with. */
let refuses: number | undefined
/** The status every read of the list fails with. */
let broken: number | undefined
/** Every page of the list says that more follow. */
let endless: boolean
/** What every read of the list waits for. */
let slow: Promise<void> | undefined
let urls: string[]

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"], now: NOW })
  store = [due(), sensors(), ferry(), trains()]
  sent = []
  reads = []
  urls = []
  refuses = undefined
  broken = undefined
  endless = false
  slow = undefined
  vi.stubGlobal(
    "fetch",
    (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
      const url = new URL(String(input), "https://example.test")
      if (init?.method === "PATCH") {
        const id = url.pathname.split("/").at(-1) ?? ""
        const body = JSON.parse(String(init.body)) as {
          properties: Record<string, unknown>
        }
        sent.push({ id, body })
        if (refuses)
          return Promise.resolve(
            Response.json(
              { error: { code: "conflict", message: "somebody was faster" } },
              { status: refuses }
            )
          )
        store = store.map((held) =>
          held.id === id
            ? {
                ...held,
                version: held.version + 1,
                properties: { ...held.properties, ...body.properties },
              }
            : held
        )
        return Promise.resolve(
          Response.json(store.find((held) => held.id === id))
        )
      }
      return (slow ?? Promise.resolve()).then(() => answer(url))
    }
  )
})

afterEach(() => {
  cleanup()
  onlineManager.setOnline(true)
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

function answer(url: URL): Response {
  const filter = JSON.parse(url.searchParams.get("filter") ?? "{}") as {
    kinds?: string[]
    ids?: string[]
    properties?: { state?: { in?: string[] } }
  }
  const kind = filter.kinds?.[0] ?? url.searchParams.get("kind")
  if (kind === SCHEDULED_ACTION_KIND) {
    reads.push(url)
    if (broken) return new Response("no", { status: broken })
    const states = filter.properties?.state?.in ?? []
    const records = store.filter((held) =>
      states.includes(String(held.properties.state))
    )
    const first = Number(url.searchParams.get("first"))
    return Response.json({
      records: records.slice(0, first),
      cursor: endless || records.length > first ? "more" : undefined,
      head: 1,
      included: {
        [`${THREAD}/chat1`]: row(THREAD, "chat1", {
          subject: "Winter trip",
          mode: "chat",
        }),
        [`${THREAD}/chat2`]: row(THREAD, "chat2", { mode: "record" }),
      },
    })
  }
  if (kind === KIND_KIND)
    return Response.json({
      records: [
        row(KIND_KIND, TASK, {
          authority: "samples.substrate.reamde.dev",
          package: "tasks",
          names: { singular: "task", plural: "tasks" },
          displayTemplate: "{title}",
          properties: {
            title: { type: "string" },
            note: { type: "text", displayName: "Remark" },
          },
        }),
      ],
      head: 1,
    })
  if (kind === TASK)
    return Response.json({
      records: [row(TASK, "ferry", { title: "Book the ferry" })],
      head: 1,
    })
  return Response.json({ records: [], items: [], head: 1 })
}

function show(search = "", technical = false) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const preferences: ConsolePreferencesContextValue = {
    preferences: {
      collapsed: [],
      favorites: [],
      sidebarOpen: true,
      views: [],
      ...DEFAULT_SETTINGS,
      technicalDetails: technical,
    },
    busy: false,
    change: () => {},
    set: () => {},
  }
  render(
    <NuqsTestingAdapter
      hasMemory
      searchParams={search}
      onUrlUpdate={(update: UrlUpdateEvent) => urls.push(update.queryString)}
    >
      <QueryClientProvider client={client}>
        <ConsolePreferencesContext.Provider value={preferences}>
          <ScheduledPage />
          <Toaster />
        </ConsolePreferencesContext.Provider>
      </QueryClientProvider>
    </NuqsTestingAdapter>
  )
  return client
}

const rows = () => screen.queryAllByRole("listitem")
const titles = () =>
  rows().map((held) => within(held).getAllByRole("button")[0].textContent)
const rowOf = async (title: RegExp) => {
  const head = await screen.findByRole("button", { name: title })
  const held = head.closest("li")
  if (!held) throw new Error("no row")
  return within(held)
}
async function unfold(title: RegExp) {
  const held = await rowOf(title)
  fireEvent.click(held.getByRole("button", { name: title }))
  return held
}
/** Opens one of the list's menus and picks an entry of it. */
async function pick(menu: RegExp, entry: string, role = "menuitemradio") {
  fireEvent.click(screen.getByRole("button", { name: menu }))
  fireEvent.click(await screen.findByRole(role, { name: entry }))
}

it("lists what is to come: when it runs, whose it is and how it last went", async () => {
  show()
  expect(screen.queryByText("Nothing is scheduled yet")).toBeNull()
  const held = await rowOf(/Say what is due/)
  held.getByText("Every day at 09:00, next tomorrow")
  held.getByText("Moss")
  expect(
    held.getByRole("link", { name: "Winter trip" }).getAttribute("href")
  ).toBe("/agents?thread=chat1")
  expect(
    held.getByRole("link", { name: "Last run" }).getAttribute("href")
  ).toBe("/agents?thread=run1")
  held.getByText("3h ago")
  // A run that did its work leaves nothing to say.
  expect(held.queryByText(/limit|failed|Done/i)).toBeNull()

  const failing = await rowOf(/Check the sensors/)
  failing.getByText("Last run failed")
  failing.getByText("The agent reached its limit before it was done")
  // Its chat is one nobody wrote in, and its last run left no chat.
  failing.getByRole("link", { name: "Automated run" })
  expect(failing.queryByRole("link", { name: "Last run" })).toBeNull()

  // The next one first, and nothing that has ended.
  expect(titles()).toEqual([
    "Check the sensorsLast run failedEvery hour, next in 9m",
    "Say what is dueEvery day at 09:00, next tomorrow",
    "Close the ferry taskOnce, on Saturday at 14:30",
  ])
  expect(reads).toHaveLength(1)
  expect(reads[0].searchParams.get("expand")).toBe("originThread")
  expect(vi.mocked(useLiveRecords)).toHaveBeenCalledWith(
    [SCHEDULED_ACTION_KIND],
    [["records", [SCHEDULED_ACTION_KIND]]]
  )
})

it("unfolds to the request it makes, what ends it and what its chat is told", async () => {
  show()
  const held = await unfold(/Say what is due/)
  held.getByText("Asks Moss")
  expect(held.getByText(/What is due\?/).textContent).toBe(
    "What is due?\nBe brief."
  )
  held.getByText("After 20 runs, 3 so far")
  held.getByText("Its chat is told after every run")
  expect(held.queryByText("Rule")).toBeNull()
})

it("shows the record a change is made to, and what it writes there", async () => {
  show()
  const held = await unfold(/Close the ferry task/)
  held.getByText("Changes")
  await held.findByText("Book the ferry")
  await held.findByText("Remark")
  held.getByText("Tickets are in.")
  held.getByText("When its record is closed")
  // The record it is about is the one it changes, so it is named once.
  expect(held.queryByText("About")).toBeNull()
})

it("says what it is about, what it deletes and why it was skipped", async () => {
  const about = due()
  about.properties = {
    ...about.properties,
    subject: { ref: `${TASK}/ferry` },
    lastOutcome: "preconditionUnmet",
    lastError: "status is done",
  }
  const removes = ferry()
  removes.properties = {
    ...removes.properties,
    action: { patch: { target: `${TASK}/ferry`, op: "delete" } },
  }
  store = [about, removes]
  show()
  const asked = await unfold(/Say what is due/)
  asked.getByText("About")
  await asked.findByText("Book the ferry")
  asked.getByText("Why it was skipped")
  asked.getByText("status is done")
  expect(asked.queryByText("What went wrong")).toBeNull()

  const gone = await unfold(/Close the ferry task/)
  gone.getByText("Deletes")
  await gone.findByText("Book the ferry")
})

it("gives the rule and the error behind the words", async () => {
  show("", true)
  const held = await unfold(/Check the sensors/)
  held.getByText("What went wrong")
  held.getByText("the model reached its limit")
  held.getByText("FREQ=HOURLY UTC")
})

it("groups by chat and by agent, and keeps it in the address", async () => {
  show()
  await rowOf(/Say what is due/)
  await pick(/^Group/, "Chat")
  const trip = (
    await screen.findByRole("heading", { name: /Winter trip/ })
  ).closest("section")
  if (!trip) throw new Error("no group")
  expect(within(trip).getAllByRole("listitem")).toHaveLength(2)
  within(trip).getByText("2")
  // The heading says the chat, so the rows do not say it again.
  expect(
    within(trip).getAllByRole("link", { name: "Winter trip" })
  ).toHaveLength(1)
  expect(urls.at(-1)).toBe("?group=chat")

  await pick(/^By chat/, "Agent")
  const garden = (
    await screen.findByRole("heading", { name: /Gardener/ })
  ).closest("section")
  if (!garden) throw new Error("no group")
  expect(within(garden).getAllByText("Gardener")).toHaveLength(1)
  within(garden).getByText("In")
  expect(urls.at(-1)).toBe("?group=agent")
})

it("keeps one that comes from no chat under a heading of its own", async () => {
  store = [due(), { ...due(), id: "alone" }]
  delete store[1].properties.originThread
  show("?group=chat")
  await screen.findByRole("heading", { name: /Not from a chat/ })
  screen.getByRole("heading", { name: /Winter trip/ })
})

it("sorts by what its menu says, and keeps it in the address", async () => {
  show()
  await rowOf(/Say what is due/)
  await pick(/^Sorted by next run/, "Name")
  await screen.findByRole("button", { name: "Sorted by name" })
  expect(titles()[1]).toMatch(/^Close the ferry task/)
  expect(urls.at(-1)).toBe("?sort=name")
})

it("narrows by words, rhythm, agent and trouble, and says when nothing matches", async () => {
  show()
  await rowOf(/Say what is due/)
  const find = screen.getByRole("searchbox", { name: "Find in the list" })
  fireEvent.change(find, { target: { value: "ferry" } })
  await waitFor(() => expect(rows()).toHaveLength(1))
  fireEvent.change(find, { target: { value: "" } })
  await waitFor(() => expect(rows()).toHaveLength(3))

  await pick(/^Filter/, "Repeating")
  await waitFor(() => expect(rows()).toHaveLength(2))
  fireEvent.click(screen.getByRole("menuitemradio", { name: "Moss" }))
  await waitFor(() => expect(rows()).toHaveLength(1))
  fireEvent.click(
    screen.getByRole("menuitemcheckbox", { name: "Only with trouble" })
  )
  await screen.findByText("Nothing here matches.")
  expect(urls.at(-1)).toBe(`?repeats=repeating&agent=${MOSS}&trouble=true`)
  // The open menu hides its own button from a screen reader.
  screen.getByRole("button", { name: "Filter, on: 3", hidden: true })
  fireEvent.click(screen.getByRole("menuitem", { name: "Clear filters" }))
  await waitFor(() => expect(rows()).toHaveLength(3))
})

it("leads back from words that find nothing", async () => {
  show("?q=nothing+like+it&repeats=once")
  await screen.findByText("Nothing here matches.")
  fireEvent.click(screen.getByRole("button", { name: "Clear filters" }))
  await waitFor(() => expect(rows()).toHaveLength(3))
  fireEvent.change(screen.getByRole("searchbox"), {
    target: { value: "nothing like it" },
  })
  await screen.findByText("Nothing here matches.")
})

it("opens on the view its address names", async () => {
  show("?show=all&sort=name")
  await rowOf(/Look for trains/)
  expect(
    titles().map((held) => held?.split(/Every|Once|Last|Stopped/)[0])
  ).toEqual([
    "Check the sensors",
    "Close the ferry task",
    "Look for trains",
    "Say what is due",
  ])
  screen.getByRole("button", { name: /Sorted by name/ })
})

it("says of an ended one what it did, not what would come", async () => {
  const over = due()
  over.properties = { ...over.properties, state: "done", enabled: false }
  store = [over]
  show("?show=ended")
  const held = await unfold(/Say what is due/)
  held.getByText("Asks Moss")
  held.getByText("Scheduled")
  expect(held.queryByText("Ends")).toBeNull()
  expect(held.queryByText("Reports")).toBeNull()
  screen.getByRole("button", { name: "Sorted by last ended" })
})

it("reads the ended ones when asked for them, and older ones on asking", async () => {
  store = [
    due(),
    ...Array.from({ length: 60 }, (_, i) => ({
      ...trains(),
      id: `old${i}`,
      updatedAt: ago(i + 1),
    })),
  ]
  show()
  await rowOf(/Say what is due/)
  expect(reads).toHaveLength(1)
  fireEvent.click(screen.getByRole("radio", { name: "Ended" }))
  await waitFor(() => expect(rows()).toHaveLength(50))
  within(rows()[0]).getByText("Stopped")
  within(rows()[0]).getByText("Once, 1h ago")
  // Nothing more can be done to one that ended.
  fireEvent.click(within(rows()[0]).getAllByRole("button")[0])
  within(rows()[0]).getByText("Look for trains.")
  expect(
    within(rows()[0]).queryByRole("button", { name: /^(Stop for good|Pause)$/ })
  ).toBeNull()

  fireEvent.click(screen.getByRole("button", { name: "Show older" }))
  await waitFor(() => expect(rows()).toHaveLength(60))
  expect(screen.queryByRole("button", { name: "Show older" })).toBeNull()
  expect(
    reads.map((url) => [
      url.searchParams.get("first"),
      url.searchParams.get("orderBy"),
    ])
  ).toEqual([
    ["200", "updatedAt:desc"],
    ["50", "updatedAt:desc"],
    ["100", "updatedAt:desc"],
  ])
})

it("says where the ended ones stop being read", async () => {
  endless = true
  show("?show=ended")
  await rowOf(/Look for trains/)
  for (const first of ["100", "200", "400", "500"]) {
    fireEvent.click(await screen.findByRole("button", { name: "Show older" }))
    await waitFor(() =>
      expect(reads.at(-1)?.searchParams.get("first")).toBe(first)
    )
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: /Loading/ })).toBeNull()
    )
  }
  await screen.findByText("Only the last 500 that ended are listed.")
  expect(screen.queryByRole("button", { name: "Show older" })).toBeNull()
})

it("pauses one and lets it go on", async () => {
  show()
  const held = await unfold(/Say what is due/)
  fireEvent.click(held.getByRole("button", { name: "Pause" }))
  fireEvent.click(await held.findByRole("button", { name: "Resume" }))
  await held.findByRole("button", { name: "Pause" })
  expect(sent).toEqual([
    { id: "due", body: { properties: { enabled: false }, ifVersion: 4 } },
    { id: "due", body: { properties: { enabled: true }, ifVersion: 5 } },
  ])
})

it("says that an overdue one runs as soon as it goes on", async () => {
  const late = due()
  late.properties = { ...late.properties, enabled: false, runAt: ago(3) }
  const held = due()
  held.id = "held"
  held.properties = { ...held.properties, label: "Wait", enabled: false }
  store = [late, held]
  show()
  const overdue = await unfold(/Say what is due/)
  overdue.getByText("Paused")
  overdue.getByText("Its time has passed, so it runs as soon as you resume it.")
  const waiting = await unfold(/Wait/)
  waiting.getByRole("button", { name: "Resume" })
  expect(waiting.queryByText(/Its time has passed/)).toBeNull()
})

it("stops one for good only once that is confirmed", async () => {
  show()
  const held = await unfold(/Say what is due/)
  fireEvent.click(held.getByRole("button", { name: "Stop for good" }))
  const dialog = within(await screen.findByRole("dialog"))
  dialog.getByText("Stop “Say what is due” for good?")
  expect(dialog.queryByText(/The run under way/)).toBeNull()
  fireEvent.click(dialog.getByRole("button", { name: "Cancel" }))
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
  expect(sent).toEqual([])

  fireEvent.click(held.getByRole("button", { name: "Stop for good" }))
  const again = within(await screen.findByRole("dialog"))
  let listed = () => {}
  slow = new Promise((resolve) => (listed = resolve))
  fireEvent.click(again.getByRole("button", { name: "Stop for good" }))
  await screen.findByText("“Say what is due” is stopped.")
  // The question goes with the answer, whenever the list is read again.
  await waitFor(() =>
    expect(screen.queryByRole("dialog", { name: /for good/ })).toBeNull()
  )
  expect(rows()).toHaveLength(3)
  listed()
  await waitFor(() => expect(rows()).toHaveLength(2))
  expect(sent).toEqual([
    {
      id: "due",
      body: {
        properties: { state: "canceled", enabled: false },
        ifVersion: 4,
      },
    },
  ])
})

it("says what was refused, and changes nothing", async () => {
  refuses = 409
  show()
  const held = await unfold(/Say what is due/)
  fireEvent.click(held.getByRole("button", { name: "Pause" }))
  expect((await held.findByRole("alert")).textContent).toContain(
    "somebody was faster"
  )
  held.getByRole("button", { name: "Pause" })

  fireEvent.click(held.getByRole("button", { name: "Stop for good" }))
  const dialog = within(await screen.findByRole("dialog"))
  // The question starts afresh, without what the pause was told.
  expect(dialog.queryByRole("alert")).toBeNull()
  fireEvent.click(dialog.getByRole("button", { name: "Stop for good" }))
  expect((await dialog.findByRole("alert")).textContent).toContain(
    "somebody was faster"
  )
  // The row behind the question does not say it too.
  expect(screen.getAllByText(/somebody was faster/)).toHaveLength(1)
  // Closing the question leaves the list as it was, and nothing said twice.
  fireEvent.click(dialog.getByRole("button", { name: "Cancel" }))
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
  expect(screen.queryByRole("alert")).toBeNull()
  expect(rows()).toHaveLength(3)
})

it("says at once that a change cannot be sent without a connection", async () => {
  show()
  const held = await unfold(/Say what is due/)
  onlineManager.setOnline(false)
  vi.stubGlobal("fetch", () => Promise.reject(new TypeError("no network")))
  fireEvent.click(held.getByRole("button", { name: "Pause" }))
  expect((await held.findByRole("alert")).textContent).toMatch(
    /^That didn’t go through: /
  )
})

it("does not offer to pause one that runs, and says what a stop leaves", async () => {
  const running = due()
  running.properties = { ...running.properties, state: "running" }
  store = [running]
  show()
  const held = await unfold(/Say what is due/)
  held.getByText("Running")
  held.getByText("Every day at 09:00")
  expect(held.queryByRole("button", { name: "Pause" })).toBeNull()
  fireEvent.click(held.getByRole("button", { name: "Stop for good" }))
  await screen.findByText(/The run under way still finishes\./)
})

it("links the request a rule made of its change", async () => {
  const gated = ferry()
  gated.properties = {
    ...gated.properties,
    state: "done",
    lastOutcome: "gated:cr1",
    lastRunAt: ago(2),
  }
  store = [gated]
  show("?show=ended")
  const held = await rowOf(/Close the ferry task/)
  held.getByText(/Suggested a change for you to decide/)
  expect(
    held.getByRole("link", { name: "Review it" }).getAttribute("href")
  ).toBe("/change-requests/cr1")
})

it("says how something gets here while nothing ever was", async () => {
  store = []
  show()
  await screen.findByText("Nothing is scheduled yet")
  expect(
    screen.getByRole("link", { name: "Ask an agent" }).getAttribute("href")
  ).toBe("/agents")
  expect(screen.queryByRole("searchbox")).toBeNull()
})

it("offers the ended ones once nothing is to come", async () => {
  store = [trains()]
  endless = true
  show()
  await screen.findByText("Nothing is scheduled right now.")
  // They were read only to know that there are any.
  expect(screen.queryByRole("button", { name: "Show older" })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Show ended ones" }))
  await rowOf(/Look for trains/)
  expect(urls.at(-1)).toBe("?show=ended")
})

it("says that nothing has ended yet", async () => {
  store = [due()]
  show("?show=ended")
  await screen.findByText("Nothing has ended yet.")
})

it("offers to read again what did not load", async () => {
  broken = 500
  show()
  const said = within(await screen.findByRole("alert"))
  said.getByText("Couldn’t load what is scheduled.")
  broken = undefined
  fireEvent.click(said.getByRole("button", { name: "Try again" }))
  await rowOf(/Say what is due/)
})
