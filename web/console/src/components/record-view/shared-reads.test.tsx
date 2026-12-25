// @vitest-environment jsdom
/** Blocks of one view that read alike share one aggregate read
 * (`readTogether`), and still draw, hide and fail each by its own metrics. */

import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react"
import type { ReactNode } from "react"
import { afterEach, describe, expect, it, vi } from "vitest"

import type { Aggregate, AggregateRow, SubstrateRecord } from "@/lib/api/types"
import { KINDS, METRIC, METRICS } from "@/lib/observations.test-fixtures"
import { RECORD_VIEW_KIND, recordViewOf } from "@/lib/record-view"

vi.mock("@tanstack/react-router", () => ({
  Link: ({ children }: { children: ReactNode }) => <a>{children}</a>,
}))

import { RecordViews } from "./record-views"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const ROOM = "samples.substrate.reamde.dev/home/room"
const PULSE = `${METRIC}/health/heart_rate`
const STEPS = `${METRIC}/health/steps`
const ENERGY = `${METRIC}/health/energy_expended`
const START = "2026-10-11T05:00:00Z"
const END = "2026-10-11T06:00:00Z"

function record(
  kind: string,
  id: string,
  properties: Record<string, unknown>
): SubstrateRecord {
  return {
    id,
    kind,
    properties,
    labels: {},
    version: 1,
    createdAt: END,
    updatedAt: END,
  }
}

function chart(metric: string, reducer = "avg") {
  return {
    chart: {
      metrics: [{ ref: metric }],
      reducers: [{ reducer }],
      empty: "hide",
    },
  }
}

function stats(metric: string, label: string) {
  return {
    stats: { items: [{ metric: { ref: metric }, label }], empty: "hide" },
  }
}

/** Mounts one view of `sections` over a repository that holds one value of
 * each metric in `held`, and that refuses a read naming a metric in
 * `refused`; the aggregate reads it asked for. */
function mount(
  sections: unknown[],
  held: Record<string, string>,
  refused: string[] = []
): Aggregate[] {
  const reads: Aggregate[] = []
  const ok = (body: unknown, status = 200) =>
    new Response(JSON.stringify(body), { status })
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL) => {
      const url = new URL(String(input), "http://test")
      if (url.pathname !== "/api/v1/records") {
        const metric = METRICS.find((m) =>
          url.pathname.endsWith(`/${encodeURIComponent(m.id)}`)
        )
        return Promise.resolve(ok(metric))
      }
      const raw = url.searchParams.get("aggregate")
      if (!raw) {
        return Promise.resolve(ok({ records: [], head: 1, generation: "g" }))
      }
      const read = JSON.parse(raw) as Aggregate
      reads.push(read)
      const at = (read.metrics ?? []).findIndex((m) => refused.includes(m.ref))
      if (at >= 0) {
        const why = `aggregate.metrics[${at}].reducers: this metric admits no avg`
        return Promise.resolve(
          ok({ error: { code: "invalid", message: why, problems: [why] } }, 422)
        )
      }
      const rows = (read.metrics ?? []).flatMap((m): AggregateRow[] =>
        held[m.ref]
          ? [
              {
                start: START,
                end: END,
                group: { metric: m.ref },
                values: (m.reducers ?? []).map((reducer) => ({
                  reducer,
                  value: held[m.ref],
                  unit: "",
                })),
                count: 1,
                bounded: 0,
                synthetic: false,
              },
            ]
          : []
      )
      return Promise.resolve(
        ok({
          unit: "",
          from: "raw",
          exact: false,
          rows,
          head: { changelog: 1, generation: "g" },
        })
      )
    })
  )
  const view = recordViewOf(
    record(RECORD_VIEW_KIND, "home/room", {
      appliesTo: { ref: `substrate.reamde.dev/core/kind/${ROOM}` },
      name: "Readings",
      window: { start: "begins", end: "ends", aboutSelf: true },
      sections,
    })
  )
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <RecordViews
        views={[view]}
        record={record(ROOM, "bedroom", { begins: START, ends: END })}
        kinds={KINDS}
      />
    </QueryClientProvider>
  )
  return reads
}

const named = (read: Aggregate) => (read.metrics ?? []).map((m) => m.ref)

describe("blocks that read alike", () => {
  it("draws two charts from one read, and leaves out the third, whose metric holds nothing", async () => {
    const reads = mount([chart(PULSE), chart(STEPS), chart(ENERGY)], {
      [PULSE]: "61",
      [ENERGY]: "12",
    })
    const section = await screen.findByRole("region", { name: "Readings" })
    await within(section).findByRole("group", { name: "Heart rate" })
    await within(section).findByRole("group", { name: "Energy expended" })
    await waitFor(() =>
      expect(within(section).queryByRole("group", { name: "Steps" })).toBe(null)
    )
    expect(reads.map(named)).toEqual([[PULSE, STEPS, ENERGY]])
  })

  it("draws the tiles of two blocks from one read, and leaves out the empty one", async () => {
    const reads = mount(
      [stats(PULSE, "Pulse"), stats(STEPS, "Walked"), stats(ENERGY, "Burned")],
      { [PULSE]: "61", [ENERGY]: "12" }
    )
    await screen.findByText("Pulse")
    await screen.findByText("Burned")
    expect(screen.queryByText("Walked")).toBe(null)
    expect(reads.map(named)).toEqual([[PULSE, STEPS, ENERGY]])
  })

  it("reads apart what asks for something else", async () => {
    const reads = mount([chart(PULSE), chart(ENERGY, "sum")], {
      [PULSE]: "61",
      [ENERGY]: "12",
    })
    await screen.findByRole("group", { name: "Heart rate" })
    await screen.findByRole("group", { name: "Energy expended" })
    expect(reads.map(named).sort()).toEqual([[ENERGY], [PULSE]])
  })

  it("draws a chart whose neighbour's metric the server refuses, and says why at the neighbour alone", async () => {
    const reads = mount(
      [chart(PULSE), chart(STEPS)],
      { [PULSE]: "61", [STEPS]: "900" },
      [STEPS]
    )
    const steps = await screen.findByRole("group", { name: "Steps" })
    await within(steps).findByText(/this metric admits no avg/)
    const pulse = await screen.findByRole("group", { name: "Heart rate" })
    await waitFor(() =>
      expect(pulse.querySelector("[aria-roledescription=chart]")).toBeTruthy()
    )
    expect(screen.getAllByText(/this metric admits no avg/)).toHaveLength(1)
    expect(reads.map(named)).toEqual([[PULSE, STEPS], [PULSE], [STEPS]])
  })
})
