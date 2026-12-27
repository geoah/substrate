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
import type { SubstrateRecord, TriggerStatus } from "@/lib/api/types"
import { DEFAULT_SETTINGS } from "@/lib/console-preferences"
import {
  KIND_KIND,
  SCHEDULED_ACTION_KIND,
  TRIGGER_KIND,
} from "@/lib/core-kinds"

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

const FEEDS = "samples.substrate.reamde.dev/feeds"
/** What a package runs on a schedule. */
const job = (id: string, properties: Record<string, unknown>) =>
  row(TRIGGER_KIND, id, {
    enabled: true,
    source: { schedule: { recurrence: "FREQ=HOURLY", timezone: "UTC" } },
    ...properties,
  })
const news = () =>
  job("news", {
    label: "Fetch the news",
    callable: { ref: `substrate.reamde.dev/core/function/${FEEDS}/fetch` },
    source: {
      schedule: { recurrence: "FREQ=HOURLY;BYMINUTE=5,20,35,50" },
    },
    arguments: { limit: 20 },
  })
const digest = () =>
  job("digest", {
    label: "Write the garden digest",
    callable: { ref: `substrate.reamde.dev/core/agent/${GARDENER}` },
    enabled: false,
  })
const jobStatusOf = (
  id: string,
  more: Partial<TriggerStatus> = {}
): TriggerStatus =>
  ({ id, health: "ok", inFlight: 0, ...more }) as TriggerStatus

interface Sent {
  id: string
  body: unknown
}

let store: SubstrateRecord[]
let triggers: SubstrateRecord[]
let statuses: TriggerStatus[]
let sent: Sent[]
let reads: URL[]
/** The status a change is refused with. */
let refuses: number | undefined
/** The status the reads of a list fail with. */
let broken: { active?: number; ended?: number; jobs?: number }
/** Every page of the list says that more follow. */
let endless: boolean
/** What the reads of either list, and the changes, wait for. */
let slow: {
  active?: Promise<void>
  ended?: Promise<void>
  change?: Promise<void>
}
let urls: string[]

beforeEach(() => {
  vi.useFakeTimers({ toFake: ["Date"], now: NOW })
  store = [due(), sensors(), ferry(), trains()]
  triggers = []
  statuses = []
  sent = []
  reads = []
  urls = []
  refuses = undefined
  broken = {}
  endless = false
  slow = {}
  vi.stubGlobal(
    "fetch",
    async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
      const url = new URL(String(input), "https://example.test")
      if (init?.method === "PATCH") {
        const id = url.pathname.split("/").at(-1) ?? ""
        const body = JSON.parse(String(init.body)) as {
          properties: Record<string, unknown>
        }
        sent.push({ id, body })
        await slow.change
        if (refuses)
          return Response.json(
            { error: { code: "conflict", message: "somebody was faster" } },
            { status: refuses }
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
        return Response.json(store.find((held) => held.id === id))
      }
      return answer(url)
    }
  )
})

afterEach(() => {
  cleanup()
  onlineManager.setOnline(true)
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

async function answer(url: URL): Promise<Response> {
  const filter = JSON.parse(url.searchParams.get("filter") ?? "{}") as {
    kinds?: string[]
    ids?: string[]
    properties?: { state?: { in?: string[] } }
  }
  const kind = filter.kinds?.[0] ?? url.searchParams.get("kind")
  if (kind === SCHEDULED_ACTION_KIND) {
    reads.push(url)
    const states = filter.properties?.state?.in ?? []
    const list = states.includes("running") ? "active" : "ended"
    await slow[list]
    const status = broken[list]
    if (status) return new Response("no", { status })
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
  if (url.pathname.endsWith("/trigger/status"))
    return Response.json({ items: statuses })
  if (/\/core\/(function|agent)\//.test(url.pathname))
    return Response.json(
      row("substrate.reamde.dev/core/function", "it", {
        description: "Reads what is new.",
      })
    )
  if (kind === TRIGGER_KIND)
    return broken.jobs
      ? new Response("no", { status: broken.jobs })
      : Response.json({ records: triggers, head: 1 })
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
  expect(reads.map((url) => url.searchParams.get("expand"))).toEqual([
    "originThread",
    "originThread",
  ])
  expect(vi.mocked(useLiveRecords)).toHaveBeenCalledWith(
    [SCHEDULED_ACTION_KIND],
    [["records", [SCHEDULED_ACTION_KIND]]]
  )
})

it("says just now of a run its clock has not come to yet", async () => {
  const ran = due()
  ran.properties = { ...ran.properties, lastRunAt: ago(-0.005) }
  store = [ran]
  show()
  const held = await rowOf(/Say what is due/)
  held.getByText("just now")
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
  // It did not run then, and the chat on its record is an earlier run's.
  asked.getByText("Last checked")
  asked.getByText("3h ago")
  expect(asked.queryByRole("link", { name: "Last run" })).toBeNull()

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

it("keeps those without a chat under one heading", async () => {
  const gone = (id: string) => {
    const held = { ...due(), id }
    held.properties.originThread = { ref: `${THREAD}/${id}` }
    return held
  }
  store = [due(), gone("chat8"), gone("chat9"), { ...due(), id: "alone" }]
  delete store[3].properties.originThread
  show("?group=chat")
  const without = (
    await screen.findByRole("heading", { name: /Without a chat/ })
  ).closest("section")
  if (!without) throw new Error("no group")
  expect(within(without).getAllByRole("listitem")).toHaveLength(3)
  screen.getByRole("heading", { name: /Winter trip/ })
  expect(screen.getAllByRole("heading", { level: 2 })).toHaveLength(2)
})

it("says that the chat it comes from is deleted, and links none", async () => {
  const held = due()
  held.properties.originThread = { ref: `${THREAD}/chat9` }
  store = [held]
  show()
  const row = await unfold(/Say what is due/)
  row.getByText("a deleted chat")
  expect(row.getAllByRole("link").map((link) => link.textContent)).toEqual([
    "Last run",
  ])
  // Nobody is left to tell.
  expect(row.queryByText("Reports")).toBeNull()
  // The words are the row's, not a title to find it by.
  fireEvent.change(screen.getByRole("searchbox"), {
    target: { value: "deleted" },
  })
  await screen.findByText("Nothing here matches.")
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

it("offers the agents of the list it shows, whatever else narrows it", async () => {
  const theirs = trains()
  theirs.properties.createdByAgent = {
    ref: `substrate.reamde.dev/core/agent/${GARDENER}`,
  }
  store = [due(), theirs]
  show("?repeats=once")
  await screen.findByText("Nothing here matches.")
  fireEvent.click(screen.getByRole("button", { name: /^Filter/ }))
  await screen.findByRole("menuitemradio", { name: "Moss" })
  expect(screen.queryByRole("menuitemradio", { name: "Gardener" })).toBeNull()
  cleanup()
  show("?show=all")
  await rowOf(/Look for trains/)
  fireEvent.click(screen.getByRole("button", { name: /^Filter/ }))
  await screen.findByRole("menuitemradio", { name: "Gardener" })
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

it("shows the ended ones when asked for them, and older ones on asking", async () => {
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
  expect(screen.queryByRole("button", { name: "Show older" })).toBeNull()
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
  const reach = async (button: string, first: string) => {
    fireEvent.click(await screen.findByRole("button", { name: button }))
    await waitFor(() =>
      expect(reads.at(-1)?.searchParams.get("first")).toBe(first)
    )
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: /Loading/ })).toBeNull()
    )
  }
  for (const first of ["100", "200", "400"]) await reach("Show older", first)
  broken.ended = 500
  await reach("Show older", "500")
  await screen.findByText("Couldn’t load older ones.")
  expect(screen.queryByText(/^Only the last/)).toBeNull()
  broken.ended = undefined
  await reach("Try again", "500")
  await screen.findByText("Only the last 500 that ended are listed.")
  expect(screen.queryByRole("button", { name: "Show older" })).toBeNull()
})

it("keeps what it lists where older ones cannot be read", async () => {
  store = Array.from({ length: 60 }, (_, i) => ({
    ...trains(),
    id: `old${i}`,
    updatedAt: ago(i + 1),
  }))
  show("?show=ended")
  await waitFor(() => expect(rows()).toHaveLength(50))
  broken.ended = 500
  fireEvent.click(screen.getByRole("button", { name: "Show older" }))
  expect((await screen.findByRole("alert")).textContent).toBe(
    "Couldn’t load older ones."
  )
  expect(rows()).toHaveLength(50)
  expect(screen.queryByRole("button", { name: "Show older" })).toBeNull()

  broken.ended = undefined
  let answered = () => {}
  slow.ended = new Promise((resolve) => (answered = resolve))
  fireEvent.click(screen.getByRole("button", { name: "Try again" }))
  await screen.findByRole("button", { name: /Loading/ })
  expect(rows()).toHaveLength(50)
  answered()
  await waitFor(() => expect(rows()).toHaveLength(60))
  expect(screen.queryByRole("alert")).toBeNull()
})

it("keeps the way to the others where one list does not load", async () => {
  broken.ended = 500
  show()
  await rowOf(/Say what is due/)
  // Nothing of it is missing from what is shown.
  expect(screen.queryByRole("alert")).toBeNull()
  fireEvent.click(screen.getByRole("radio", { name: "Ended" }))
  await screen.findByText("Couldn’t load what is scheduled.")
  expect(rows()).toHaveLength(0)
  fireEvent.click(screen.getByRole("radio", { name: "Active" }))
  await waitFor(() => expect(rows()).toHaveLength(3))
})

it("waits for the list it shows, not for the other", async () => {
  endless = true
  broken.active = 500
  show("?show=ended")
  await rowOf(/Look for trains/)
  await waitFor(() => expect(reads).toHaveLength(2))
  expect(screen.queryByRole("alert")).toBeNull()
  screen.getByRole("button", { name: "Show older" })
  // All of them it cannot show, so it offers no more of the half it has.
  fireEvent.click(screen.getByRole("radio", { name: "All" }))
  await screen.findByText("Couldn’t load what is scheduled.")
  expect(rows()).toHaveLength(0)
  expect(screen.queryByRole("button", { name: "Show older" })).toBeNull()
})

it("does not say that nothing ever was before it knows", async () => {
  store = []
  const known: Record<string, () => void> = {}
  slow.active = new Promise((resolve) => (known.active = resolve))
  slow.ended = new Promise((resolve) => (known.ended = resolve))
  show("?show=ended")
  known.ended()
  await waitFor(() => expect(reads).toHaveLength(2))
  await new Promise((resolve) => setTimeout(resolve, 20))
  expect(screen.queryByText("Nothing is scheduled yet")).toBeNull()
  known.active()
  await screen.findByText("Nothing is scheduled yet")
})

it("pauses one and lets it go on", async () => {
  show()
  const held = await unfold(/Say what is due/)
  const button = held.getByRole<HTMLButtonElement>("button", { name: "Pause" })
  let paused = () => {}
  slow.change = new Promise((resolve) => (paused = resolve))
  fireEvent.click(button)
  // It waits without letting go of the focus, and takes no second press.
  await waitFor(() => expect(button.ariaDisabled).toBe("true"))
  expect(button.disabled).toBe(false)
  fireEvent.click(button)
  paused()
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
  slow.active = new Promise((resolve) => (listed = resolve))
  slow.ended = slow.active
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

it("lists one that was just stopped once, whichever list is read first", async () => {
  show("?show=all")
  const held = await unfold(/Say what is due/)
  await rowOf(/Look for trains/)
  let listed = () => {}
  slow.active = new Promise((resolve) => (listed = resolve))
  fireEvent.click(held.getByRole("button", { name: "Stop for good" }))
  const dialog = within(await screen.findByRole("dialog"))
  fireEvent.click(dialog.getByRole("button", { name: "Stop for good" }))
  await held.findByText("Stopped")
  expect(held.queryByRole("button", { name: "Pause" })).toBeNull()
  expect(rows()).toHaveLength(4)
  listed()
  await waitFor(() => expect(reads).toHaveLength(4))
  expect(rows()).toHaveLength(4)
})

it("says at once that nothing is left when the last one is stopped", async () => {
  store = [due(), trains()]
  show()
  const held = await unfold(/Say what is due/)
  await waitFor(() => expect(reads).toHaveLength(2))
  slow.ended = new Promise(() => {})
  fireEvent.click(held.getByRole("button", { name: "Stop for good" }))
  const dialog = within(await screen.findByRole("dialog"))
  fireEvent.click(dialog.getByRole("button", { name: "Stop for good" }))
  await screen.findByText("Nothing is scheduled right now.")
  screen.getByRole("searchbox")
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

it("pauses one that runs after that run, and says what a stop leaves", async () => {
  const running = due()
  running.properties = {
    ...running.properties,
    state: "running",
    runAt: ago(1),
  }
  store = [running]
  show()
  const held = await unfold(/Say what is due/)
  held.getByText("Running")
  held.getByText(/^Every day at \d\d:\d\d$/)
  fireEvent.click(held.getByRole("button", { name: "Pause" }))
  await held.findByRole("button", { name: "Resume" })
  held.getByText("Running")
  held.getByText(/^Every day at \d\d:\d\d, paused after this run$/)
  // The time it runs for has passed, which is no reason to run it again.
  expect(held.queryByText(/^Its time has passed/)).toBeNull()
  fireEvent.click(held.getByRole("button", { name: "Stop for good" }))
  await screen.findByText(/The run under way still finishes\./)
})

it("does not offer to pause one that runs once and is at it", async () => {
  const running = ferry()
  running.properties = { ...running.properties, state: "running" }
  store = [running]
  show()
  const held = await unfold(/Close the ferry task/)
  held.getByText("Running")
  held.getByRole("button", { name: "Stop for good" })
  expect(held.queryByRole("button", { name: "Pause" })).toBeNull()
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
  let known = () => {}
  slow.ended = new Promise((resolve) => (known = resolve))
  show()
  await waitFor(() => expect(reads).toHaveLength(2))
  await new Promise((resolve) => setTimeout(resolve, 20))
  expect(screen.queryByText("Nothing is scheduled yet")).toBeNull()
  known()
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
  broken = { active: 500, ended: 500 }
  show()
  const said = within(await screen.findByRole("alert"))
  said.getByText("Couldn’t load what is scheduled.")
  broken = {}
  fireEvent.click(said.getByRole("button", { name: "Try again" }))
  await rowOf(/Say what is due/)
})

/** The titles under each heading of the list. */
const sections = () =>
  screen
    .queryAllByRole("region")
    .filter((held) => held.tagName === "SECTION")
    .map((held) => [
      within(held).getByRole("heading").textContent,
      within(held)
        .queryAllByRole("listitem")
        .map((li) => within(li).getAllByRole("button")[0].textContent),
    ])

it("lists what packages run in a section of its own", async () => {
  triggers = [
    digest(),
    news(),
    // It runs when a record changes, not on a schedule.
    job("onrecord", {
      label: "On a change",
      callable: { ref: `substrate.reamde.dev/core/function/${FEEDS}/fetch` },
      source: { record: { kinds: [TASK] } },
    }),
  ]
  statuses = [
    jobStatusOf("news", { lastFire: ago(0.2), nextFire: ago(-0.2) }),
    jobStatusOf("digest"),
  ]
  show("?sort=name")
  await rowOf(/Fetch the news/)
  expect(sections()).toEqual([
    [
      "Agents",
      [
        "Check the sensorsLast run failedEvery hour, next in 9m",
        "Close the ferry taskOnce, on Saturday at 14:30",
        "Say what is dueEvery day at 09:00, next tomorrow",
      ],
    ],
    [
      "Packages",
      [
        "Fetch the newsEvery 15 minutes, next in 12m",
        "Write the garden digestOffEvery hour",
      ],
    ],
  ])
  const held = await unfold(/Fetch the news/)
  held.getByText("Feeds")
  held.getByText("Last run 12m ago")
  expect(
    (await held.findByRole("link", { name: "Fetch" })).getAttribute("href")
  ).toBe(`/tools/${FEEDS}/fetch`)
  await held.findByText("Reads what is new.")
  // Its rule and its record are for those who asked for the details.
  expect(held.queryByText("Rule")).toBeNull()
  const theirs = await unfold(/Write the garden digest/)
  expect(
    (await theirs.findByRole("link", { name: "Gardener" })).getAttribute("href")
  ).toBe(`/agents/${GARDENER}`)
  expect(vi.mocked(useLiveRecords)).toHaveBeenCalledWith(
    [TRIGGER_KIND],
    [
      ["records", [TRIGGER_KIND]],
      ["triggers", "status"],
    ]
  )
})

it("gives a job’s rule and what it hands the tool in the technical view", async () => {
  triggers = [news()]
  show("", true)
  const held = await unfold(/Fetch the news/)
  await held.findByText(/BYMINUTE=5,20,35,50/)
  held.getByText("limit: 20")
})

it("says why a job fails, and why one waits", async () => {
  triggers = [news(), { ...digest(), id: "held" }]
  triggers[1].properties.enabled = true
  statuses = [
    jobStatusOf("news", {
      health: "degraded",
      lastParkedError: "the feed did not answer",
    }),
    jobStatusOf("held", { held: "agent" }),
  ]
  show()
  const failing = await rowOf(/Fetch the news/)
  failing.getByText("Failing")
  failing.getByText("the feed did not answer")
  const waiting = await rowOf(/Write the garden digest/)
  waiting.getByText("Waiting")
  cleanup()
  show("?trouble=true")
  await rowOf(/Fetch the news/)
  expect(sections()).toEqual([
    ["Agents", [expect.stringMatching(/^Check the sensors/)]],
    ["Packages", [expect.stringMatching(/^Fetch the news/)]],
  ])
})

it("narrows to what packages run, and to one package", async () => {
  triggers = [news(), digest()]
  show()
  await rowOf(/Fetch the news/)
  await pick(/^Filter/, "Packages")
  await waitFor(() => expect(rows()).toHaveLength(2))
  expect(urls.at(-1)).toBe("?from=packages")
  fireEvent.click(screen.getByRole("menuitemradio", { name: "Feeds" }))
  await waitFor(() => expect(rows()).toHaveLength(1))
  expect(urls.at(-1)).toBe(`?from=packages&package=${FEEDS}`)
  // The agents cannot be one of the package's.
  fireEvent.click(screen.getByRole("menuitemradio", { name: "Agents" }))
  await waitFor(() => expect(rows()).toHaveLength(3))
  expect(urls.at(-1)).toBe("?from=agents")
})

it("groups by agent and by package at once", async () => {
  triggers = [news(), digest()]
  show("?group=agent")
  await rowOf(/Fetch the news/)
  expect(sections().map(([title]) => title)).toEqual([
    "Gardener",
    "Moss",
    "Feeds",
    "Garden",
  ])
})

it("offers no package where none runs anything", async () => {
  show()
  await rowOf(/Say what is due/)
  expect(sections()).toEqual([])
  fireEvent.click(screen.getByRole("button", { name: /^Filter/ }))
  await screen.findByRole("menuitemradio", { name: "Moss" })
  expect(screen.queryByRole("menuitemradio", { name: "Packages" })).toBeNull()
})

it("lists the packages’ while no agent put anything off", async () => {
  store = []
  triggers = [news()]
  show()
  await rowOf(/Fetch the news/)
  within(screen.getByRole("region", { name: /Agents/ })).getByText(
    "Nothing is scheduled yet"
  )
  // A search that finds none of an agent's says nothing of them.
  fireEvent.change(screen.getByRole("searchbox"), {
    target: { value: "feeds" },
  })
  await waitFor(() =>
    expect(screen.queryByText("Nothing is scheduled yet")).toBeNull()
  )
  expect(rows()).toHaveLength(1)
})

it("leaves packages out of what ended", async () => {
  triggers = [news()]
  show("?show=ended")
  await rowOf(/Look for trains/)
  expect(rows()).toHaveLength(1)
  expect(sections()).toEqual([])
})

it("keeps the agents’ where the packages’ do not load", async () => {
  broken = { jobs: 500 }
  triggers = [news()]
  show()
  await rowOf(/Say what is due/)
  const said = within(await screen.findByRole("alert"))
  broken = {}
  fireEvent.click(said.getByRole("button", { name: "Try again" }))
  await rowOf(/Fetch the news/)
  expect(rows()).toHaveLength(4)
})
