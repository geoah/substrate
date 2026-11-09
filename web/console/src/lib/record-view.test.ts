/** Record views without React: a recordview record read into blocks, the
 * sections the console cannot draw kept as problems, the window a view
 * binds on a record by its properties' names, and the reads its chart and
 * spans blocks make. The suite runs in Europe/Athens. */

import { describe, expect, it } from "vitest"

import type { ListParams } from "@/lib/api/records"
import type { KindInfo, SubstrateRecord } from "@/lib/api/types"
import { METRIC_TRAIT, OBSERVED_TRAIT } from "@/lib/core-kinds"
import { propSpecsByName } from "@/lib/record-schema"
import { isoWithOffset, type TimeRange } from "@/lib/observations-time"
import {
  amountOf,
  bandOf,
  baselineOf,
  scaleBaseline,
  baselineReducer,
  boundOf,
  breakdownItems,
  calendarGrid,
  cellFraction,
  chartMeasured,
  chartReads,
  CHART_SUMMARIES_PAGES,
  MAX_SUMMARY_LINES,
  chartSummaries,
  fetchChartSummaries,
  summaryBuckets,
  summarySeries,
  summaryValueIn,
  changeSinceWords,
  deltaWords,
  collapsedBy,
  foldedBy,
  partialItem,
  partialWindow,
  rowsInDays,
  RECORD_VIEW_KIND,
  recordViewOf,
  recordViewsParams,
  sequenceOf,
  spanRows,
  spansListParams,
  spansOf,
  spansTotalsRead,
  statsReads,
  namesNothing,
  tableIdentityColumn,
  tableParams,
  tileHistoryParams,
  toneColor,
  toneText,
  toneSoft,
  trendAnchor,
  trendRead,
  valueAt,
  viaShownBy,
  viewNeedsWindow,
  readsWindow,
  requestHands,
  viewTimelineSearch,
  viewsOf,
  type Band,
  type Block,
  type BreakdownBlock,
  type Bound,
  type ChartBlock,
  type ConversationBlock,
  type SpansBlock,
  type StatsBlock,
  type TableBlock,
  type TrendBlock,
} from "@/lib/record-view"
import type { MetricInfo } from "@/lib/observations"
import {
  AUTHORITY,
  GARMIN,
  KINDS,
  METRIC,
  MIA,
  OBSERVATION,
} from "@/lib/observations.test-fixtures"
import { NONE_TOKEN } from "@/lib/observations"
import { SHIPPED_UNITS } from "@/lib/unit-graph.test-fixtures"

const WORKOUT: KindInfo = {
  identity: `${AUTHORITY}/fitness/session`,
  name: "session",
  authority: AUTHORITY,
  package: "fitness",
  version: 1,
  source: "installed",
  description: "",
  definition: { authority: AUTHORITY, package: "fitness" },
}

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
    createdAt: "2026-10-11T07:00:00Z",
    updatedAt: "2026-10-11T07:00:00Z",
  }
}

const WINDOW = { start: "begins", end: "ends", about: "who", source: "by" }

// A view names each metric by a reference to its record, as the engine
// stores one.
const PULSE = `${METRIC}/body/pulse`
const STAGE = `${METRIC}/body/stage`

function view(properties: Record<string, unknown>, id = "fitness/session") {
  return record(RECORD_VIEW_KIND, id, {
    appliesTo: { ref: `substrate.reamde.dev/core/kind/${WORKOUT.identity}` },
    ...properties,
  })
}

const HEART_CHART = {
  label: "Heart rate",
  metrics: [{ ref: PULSE }],
  reducers: [
    { reducer: "avg", label: "Average" },
    { reducer: "min" },
    { reducer: "max" },
  ],
}

const SESSION = record(WORKOUT.identity, "s1", {
  begins: "2026-10-11T05:25:00Z",
  ends: "2026-10-11T06:59:00Z",
  by: { ref: GARMIN },
})

describe("a record view read into blocks", () => {
  it("reads every block type, defaults filled", () => {
    const v = recordViewOf(
      view({
        name: "During this session",
        intro: "What was measured.",
        window: WINDOW,
        fold: ["distance", "distance", "pace"],
        collapsed: ["raw", "raw"],
        sections: [
          { heading: { text: "Effort", note: "how hard" } },
          { text: { text: "Read **this** first." } },
          {
            properties: {
              label: "At a glance",
              list: [{ property: "distance", label: "Distance" }],
            },
          },
          { related: { property: "route" } },
          {
            related: {
              // Stored as a reference to the kind's declaration.
              kind: {
                ref: `substrate.reamde.dev/core/kind/${AUTHORITY}/fitness/lap`,
              },
              via: "session",
              show: "count",
            },
          },
          { chart: HEART_CHART },
          {
            chart: {
              metrics: [{ ref: PULSE }],
              bucket: "whole",
              unit: "min",
              sources: "priority",
              reducers: [
                { reducer: "durationIn", low: 95, high: 114, label: "Easy" },
                { reducer: "percentile", rank: 0.9 },
              ],
            },
          },
          { spans: { metric: { ref: STAGE }, codes: [{ code: "deep" }] } },
        ],
      })
    )
    expect(v).toMatchObject({
      id: "fitness/session",
      name: "During this session",
      intro: "What was measured.",
      window: WINDOW,
    })
    expect(v.sections.map((s) => ("block" in s ? s.block.type : s))).toEqual([
      "heading",
      "text",
      "properties",
      "related",
      "related",
      "chart",
      "chart",
      "spans",
    ])
    const [, , , outgoing, incoming, line, whole, spans] = v.sections.map(
      (s) => ("block" in s ? s.block : undefined)
    )
    expect(outgoing).toEqual({
      type: "related",
      label: undefined,
      property: "route",
      show: "list",
      limit: 10,
    })
    expect(incoming).toMatchObject({
      kind: `${AUTHORITY}/fitness/lap`,
      show: "count",
      via: "session",
    })
    expect(line).toMatchObject({
      bucket: "auto",
      sources: "prefer",
      reducers: [
        { reducer: "avg", key: "avg", label: "Average" },
        { reducer: "min", key: "min" },
        { reducer: "max", key: "max" },
      ],
    })
    expect((whole as ChartBlock).reducers).toEqual([
      {
        reducer: { durationIn: [95, 114] },
        key: "durationIn:95,114",
        label: "Easy",
      },
      { reducer: { percentile: 0.9 }, key: "percentile:0.9" },
    ])
    expect(spans).toMatchObject({ totals: true, sources: "only" })
    expect(foldedBy([v])).toEqual(["distance", "pace"])
    expect(collapsedBy([v])).toEqual(["raw"])
    expect(collapsedBy([recordViewOf(view({}))])).toEqual([])
  })

  it("keeps a section it cannot draw as the reason why", () => {
    const v = recordViewOf(
      view({
        sections: [
          {},
          { gauge: { text: "x" } },
          { heading: { text: "A" }, text: { text: "B" } },
          {
            chart: {
              metrics: [{ ref: PULSE }],
              reducers: [{ reducer: "median" }],
            },
          },
          {
            chart: {
              metrics: [{ ref: PULSE }],
              reducers: [{ reducer: "durationIn" }],
            },
          },
          {
            chart: {
              metrics: [{ ref: PULSE }],
              reducers: [{ reducer: "durationIn", low: 133, high: 114 }],
            },
          },
          {
            chart: {
              metrics: [{ ref: PULSE }],
              reducers: [{ reducer: "percentile" }],
            },
          },
          {
            chart: {
              metrics: [{ ref: PULSE }],
              bucket: "fortnight",
              reducers: [{ reducer: "avg" }],
            },
          },
          { related: { show: "list" } },
          // A bare id names no metric kind, and two may hold it.
          {
            chart: { metrics: ["body/pulse"], reducers: [{ reducer: "avg" }] },
          },
          { spans: { metric: "body/stage" } },
          { heading: { text: "Kept" } },
        ],
      })
    )
    expect(
      v.sections.map((s) => ("problem" in s ? s.problem : "drawn"))
    ).toEqual([
      "This section holds no block.",
      "This section holds a block this console does not draw: gauge.",
      "This section holds 2 blocks (heading, text); a section holds one.",
      "This chart names a reducer this console does not read: median.",
      "A durationIn reducer needs a low and a high bound.",
      "A durationIn reducer's low bound must be under its high one: 133 to 114.",
      "A percentile reducer needs a rank.",
      "This chart's bucket is fortnight.",
      "This related block names neither one outgoing reference property nor a kind and the property on it that points here.",
      "This chart names a metric by body/pulse, which is no metric record's path: a view names each metric by a reference to its record.",
      "This spans block names a metric by body/stage, which is no metric record's path: a view names each metric by a reference to its record.",
      "drawn",
    ])
  })

  it("orders a kind's views by id and asks for them by the kind's declaration", () => {
    expect(viewsOf([view({}, "b"), view({}, "a")]).map((v) => v.id)).toEqual([
      "a",
      "b",
    ])
    expect(recordViewsParams(WORKOUT.identity)).toEqual({
      kinds: [RECORD_VIEW_KIND],
      first: 20,
      filter: {
        properties: {
          appliesTo: {
            eq: `substrate.reamde.dev/core/kind/${WORKOUT.identity}`,
          },
        },
      },
    })
  })
})

describe("the window a view binds on a record", () => {
  const v = recordViewOf(view({ window: WINDOW }))

  it("reads the record's own properties by the names the view gives", () => {
    expect(boundOf(v, SESSION, KINDS)).toMatchObject({
      window: {
        start: Date.parse("2026-10-11T05:25:00Z"),
        end: Date.parse("2026-10-11T06:59:00Z"),
      },
      about: undefined,
      source: GARMIN,
    })
  })

  it("binds no window without one, or an end after the start, and nothing without an observed kind", () => {
    expect(
      boundOf(recordViewOf(view({})), SESSION, KINDS)?.window
    ).toBeUndefined()
    const backwards = record(WORKOUT.identity, "s2", {
      begins: "2026-10-11T06:59:00Z",
      ends: "2026-10-11T05:25:00Z",
    })
    expect(boundOf(v, backwards, KINDS)).toMatchObject({ open: false })
    expect(boundOf(v, backwards, KINDS)?.window).toBeUndefined()
    expect(boundOf(v, SESSION, [WORKOUT])).toBeUndefined()
  })
})

describe("the reads over the window", () => {
  const v = recordViewOf(
    view({
      window: WINDOW,
      sections: [
        { chart: HEART_CHART },
        {
          chart: {
            metrics: [{ ref: PULSE }],
            bucket: "whole",
            unit: "min",
            reducers: [{ reducer: "durationIn", low: 95, high: 114 }],
          },
        },
        { spans: { metric: { ref: STAGE } } },
      ],
    })
  )
  const bound = boundOf(v, SESSION, KINDS)!
  const [line, whole, spans] = v.sections.map((s) =>
    "block" in s ? s.block : undefined
  ) as [ChartBlock, ChartBlock, SpansBlock]

  it("reads a line over the window, the record's source first", () => {
    const read = chartReads(bound, line, bound.window!, "Europe/Athens")
      .reads[0]
    expect(read.filter).toEqual({
      implements: "substrate.reamde.dev/core/observed",
      properties: { about: { exists: false } },
    })
    expect(read.aggregate).toEqual({
      metrics: [{ ref: PULSE, reducers: ["avg", "min", "max"], from: "raw" }],
      range: {
        gte: isoWithOffset(Date.parse("2026-10-11T05:25:00Z")),
        lt: isoWithOffset(Date.parse("2026-10-11T06:59:00Z")),
      },
      // 94 minutes, read by the minute.
      bucket: { every: "PT1M" },
      sources: { policy: "priority", order: [GARMIN] },
    })
  })

  it("reads a whole bucket as one row in the view's unit, about who the record names", () => {
    const about: Bound = { ...bound, about: MIA }
    const read = chartReads(about, whole, bound.window!, "UTC").reads[0]
    expect(read.filter?.properties).toEqual({ about: { eq: MIA } })
    expect(read.aggregate.bucket).toBeUndefined()
    expect(read.aggregate.reducers).toBeUndefined()
    expect(read.aggregate.metrics).toEqual([
      {
        ref: PULSE,
        reducers: [{ durationIn: [95, 114] }],
        from: "raw",
        durationUnit: "min",
      },
    ])
  })

  it("reads the owner's observations where the view binds no about", () => {
    const own = recordViewOf(
      view({ window: { start: "begins", end: "ends", source: "by" } })
    )
    const b = boundOf(
      own,
      { ...SESSION, properties: { ...SESSION.properties, who: { ref: MIA } } },
      KINDS
    )!
    expect(b.about).toBeUndefined()
    expect(chartReads(b, whole, b.window!, "UTC").reads[0].filter).toEqual({
      implements: "substrate.reamde.dev/core/observed",
      properties: { about: { exists: false } },
    })
  })

  it("reads spans from the record's own source alone, by code", () => {
    expect(spansTotalsRead(bound, spans)).toMatchObject({
      filter: {
        properties: { about: { exists: false }, source: { eq: GARMIN } },
      },
      aggregate: {
        metric: { ref: STAGE },
        groupBy: ["code"],
        reducers: ["sum"],
        unit: "min",
      },
    })
    expect(spansTotalsRead(bound, spans).aggregate.sources).toBeUndefined()
    // A record naming no source takes one source's spans, by priority.
    expect(
      spansTotalsRead({ ...bound, source: undefined }, spans).aggregate.sources
    ).toEqual({ policy: "priority" })
    expect(spansListParams(bound, spans)).toMatchObject({
      orderBy: "at:asc",
      filter: {
        properties: {
          metric: { eq: STAGE },
          source: { eq: GARMIN },
          at: {
            gte: "2026-10-11T05:25:00.000Z",
            lt: "2026-10-11T06:59:00.000Z",
          },
        },
      },
    })
  })

  // Before the views named their metrics in full, every view read its ids
  // under one repository-wide metric kind, so a new observed kind pinned to
  // another metric kind redirected every view to that kind's records.
  it("reads the metric the view names, whatever other metric kinds the repository holds", () => {
    const other = `${AUTHORITY}/aardvark/metric`
    const aardvark = (name: string, definition: Record<string, unknown>) => ({
      ...WORKOUT,
      identity: `${AUTHORITY}/aardvark/${name}`,
      name,
      package: "aardvark",
      definition: { authority: AUTHORITY, package: "aardvark", ...definition },
    })
    const kinds: KindInfo[] = [
      aardvark("metric", { traits: [METRIC_TRAIT] }),
      aardvark("reading", {
        traits: [`${OBSERVED_TRAIT}(single)`],
        properties: { metric: { type: "reference", kind: other } },
      }),
      ...KINDS,
    ]
    const b = boundOf(v, SESSION, kinds)!
    expect(
      chartReads(b, line, b.window!, "UTC").reads[0].aggregate.metrics?.map(
        (m) => m.ref
      )
    ).toEqual([PULSE])
    expect(spansTotalsRead(b, spans).aggregate.metric).toEqual({ ref: STAGE })
  })

  it("opens the timeline over the window with every line and spans metric", () => {
    expect(viewTimelineSearch(bound, v)).toEqual({
      metric: `${PULSE},${STAGE}`,
      // The owner's, as the record names nobody: never everyone's.
      about: NONE_TOKEN,
      range: "custom",
      start: "2026-10-11T05:25:00.000Z",
      end: "2026-10-11T06:59:00.000Z",
    })
  })
})

describe("a coded metric's spans", () => {
  const span = (code: string, at: string, endsAt: string) =>
    record(OBSERVATION, `${code}/${at}`, {
      code,
      at,
      endsAt,
    })

  it("draws a sequence where the spans follow one another, rows in the view's order", () => {
    const spans = spansOf([
      span("light", "2026-10-06T23:20:00+03:00", "2026-10-07T00:05:00+03:00"),
      span("awake", "2026-10-06T23:10:00+03:00", "2026-10-06T23:20:00+03:00"),
      span("deep", "2026-10-07T00:05:00+03:00", "2026-10-07T01:00:00+03:00"),
      span("rem", "2026-10-07T01:00:00+03:00", "2026-10-07T01:30:00+03:00"),
      span("odd", "2026-10-07T01:30:00+03:00", "2026-10-07T01:40:00+03:00"),
      { ...span("rem", "", ""), properties: { code: "rem" } },
    ])
    expect(spans.map((s) => s.code)).toEqual([
      "awake",
      "light",
      "deep",
      "rem",
      "odd",
    ])
    expect(sequenceOf(spans)).toHaveLength(5)
    // The view's order, then a code it does not list.
    expect(
      spanRows(spans, ["awake", "in_bed", "rem", "light", "deep"])
    ).toEqual(["awake", "rem", "light", "deep", "odd"])
  })

  it("draws none where each span covers the whole window", () => {
    const whole = ["awake", "light"].map((code) =>
      span(code, "2026-10-06T23:10:00+03:00", "2026-10-07T06:20:00+03:00")
    )
    expect(sequenceOf(spansOf(whole))).toBeUndefined()
  })
})

// ── the blocks of version 2 ────────────────────────────────────────────────

const STEPS = `${METRIC}/body/steps`
const ROOM = record(`${AUTHORITY}/home/room`, "kitchen", { name: "Kitchen" })

function sections(...raw: Record<string, unknown>[]) {
  return recordViewOf(view({ window: WINDOW, sections: raw })).sections
}

function blockIn(raw: Record<string, unknown>): Block {
  const [s] = sections(raw)
  if (!("block" in s)) throw new Error(s.problem)
  return s.block
}

function problemIn(raw: Record<string, unknown>): string {
  const [s] = sections(raw)
  if ("block" in s) throw new Error(`admitted ${s.block.type}`)
  return s.problem
}

describe("the blocks of version 2 read into blocks", () => {
  it("reads every new block, defaults filled", () => {
    expect(
      blockIn({
        stats: {
          items: [{ metric: { ref: PULSE } }, { property: "scores.rest" }],
        },
      })
    ).toEqual({
      type: "stats",
      label: undefined,
      baseline: 0,
      sources: "prefer",
      bands: [],
      empty: "say",
      items: [
        {
          metric: PULSE,
          reducer: "last",
          key: "last",
          from: "raw",
          better: "none",
          show: "number",
        },
        {
          property: "scores.rest",
          reducer: "last",
          key: "last",
          from: "raw",
          better: "none",
          show: "number",
        },
      ],
    })
    expect(
      blockIn({
        trend: { items: [{ metric: { ref: PULSE }, reducer: "avg" }] },
      })
    ).toMatchObject({
      type: "trend",
      span: 30,
      bucket: "day",
      rolling: 0,
      sources: "prefer",
      bands: [],
      empty: "say",
      items: [{ metric: PULSE, reducer: "avg", show: "auto", from: "raw" }],
    })
    expect(
      blockIn({
        table: {
          kind: { ref: `substrate.reamde.dev/core/kind/${WORKOUT.identity}` },
          via: "plan",
          limit: 500,
        },
      })
    ).toEqual({
      type: "table",
      label: undefined,
      kind: WORKOUT.identity,
      via: "plan",
      sharing: [],
      inWindow: false,
      columns: [],
      orderBy: "at:desc",
      limit: 100,
      chart: false,
      show: "rows",
      empty: "say",
    })
    expect(
      blockIn({
        lanes: {
          rows: [
            { kind: WORKOUT.identity, spanTitle: "sport" },
            { metric: { ref: STAGE } },
          ],
        },
      })
    ).toEqual({
      type: "lanes",
      label: undefined,
      sources: "only",
      rows: [
        { kind: WORKOUT.identity, spanTitle: "sport", limit: 100 },
        { metric: STAGE, limit: 100 },
      ],
    })
    expect(
      blockIn({ breakdown: { items: [{ property: "deep" }], total: "inBed" } })
    ).toEqual({
      type: "breakdown",
      label: undefined,
      keys: [],
      items: [{ property: "deep" }],
      total: "inBed",
    })
    expect(
      blockIn({
        chart: {
          ...HEART_CHART,
          from: "summaries",
          statistic: "vendor",
          channel: "none",
          bands: [{ low: 50, high: 60, tone: "good", label: "Calm" }],
        },
      })
    ).toMatchObject({
      from: "summaries",
      statistic: "vendor",
      channel: "none",
      bands: [{ low: 50, high: 60, tone: "good", label: "Calm" }],
    })
  })

  it("reads a timeInState item's code into its reducer, and keeps a coded sum bare", () => {
    const b = blockIn({
      stats: {
        items: [
          { metric: { ref: STAGE }, reducer: "timeInState", code: "rem" },
          { metric: { ref: STAGE }, reducer: "sum", code: "deep" },
        ],
      },
    }) as StatsBlock
    expect(b.items.map((i) => [i.reducer, i.key, i.code])).toEqual([
      [{ timeInState: ["rem"] }, "timeInState:rem", "rem"],
      ["sum", "sum", "deep"],
    ])
  })

  it("keeps each rule the grammar cannot state as a problem naming it", () => {
    expect(
      problemIn({
        stats: { items: [{ metric: { ref: PULSE }, property: "rest" }] },
      })
    ).toContain("names exactly one")
    expect(
      problemIn({
        table: { kind: WORKOUT.identity, via: "plan", sameAs: "metric" },
      })
    ).toContain("a table names exactly one")
    expect(
      problemIn({
        breakdown: { property: "zones", items: [{ property: "deep" }] },
      })
    ).toContain("both a property and items")
    expect(problemIn({ breakdown: { label: "x" } })).toContain(
      "neither a property nor items"
    )
    expect(
      problemIn({
        stats: { items: [{ metric: { ref: STAGE }, reducer: "timeInState" }] },
      })
    ).toBe("A timeInState reducer needs a code.")
    expect(
      problemIn({ trend: { span: 1, items: [{ metric: { ref: PULSE } }] } })
    ).toContain("span")
    expect(
      problemIn({
        chart: { ...HEART_CHART, from: "cooked" },
      })
    ).toContain("from is raw, summaries or prefer-raw")
    expect(
      problemIn({
        stats: { items: [{ metric: { ref: PULSE }, from: "cooked" }] },
      })
    ).toContain("cooked")
    expect(
      problemIn({
        stats: {
          bands: [{ tone: "great" }],
          items: [{ metric: { ref: PULSE } }],
        },
      })
    ).toContain("tone is great")
    expect(
      problemIn({ stats: { items: [{ metric: "body/pulse" }] } })
    ).toContain("no metric record's path")
    expect(
      problemIn({
        stats: { items: [{ metric: { ref: PULSE }, reducer: "mode" }] },
      })
    ).toContain("does not read: mode")
    expect(
      problemIn({
        stats: { items: [{ metric: { ref: PULSE }, reducer: "percentile" }] },
      })
    ).toBe("A percentile reducer needs a rank.")
    expect(
      problemIn({
        lanes: { rows: [{ kind: WORKOUT.identity, metric: { ref: STAGE } }] },
      })
    ).toContain("both a kind and a metric")
    expect(
      problemIn({
        trend: {
          items: [
            { metric: { ref: PULSE } },
            { metric: { ref: PULSE }, from: "summaries" },
          ],
        },
      })
    ).toContain("twice")
    expect(problemIn({ stats: { label: "Nothing" } })).toBe(
      "This stats block names no item."
    )
    expect(
      problemIn({
        stats: { empty: "fade", items: [{ metric: { ref: PULSE } }] },
      })
    ).toBe("This stats block's empty is fade.")
    expect(
      problemIn({
        trend: { empty: "fade", items: [{ metric: { ref: PULSE } }] },
      })
    ).toBe("This trend block's empty is fade.")
  })

  it("reads a table's sharing list, and sameAs as its older spelling of one name", () => {
    const kind = WORKOUT.identity
    expect(
      blockIn({ table: { kind, sharing: ["metric", "channel", "metric"] } })
    ).toMatchObject({ sharing: ["metric", "channel"] })
    expect(blockIn({ table: { kind, sameAs: "metric" } })).toMatchObject({
      sharing: ["metric"],
    })
    expect(
      problemIn({ table: { kind, sameAs: "metric", sharing: ["channel"] } })
    ).toBe(
      "This table names both sharing and its older spelling sameAs; it names one."
    )
    expect(
      problemIn({ table: { kind, via: "plan", sharing: ["metric"] } })
    ).toBe(
      "This table names 2 of via, sharing, inWindow and property; a table names exactly one."
    )
    expect(
      problemIn({ table: { kind, property: "instance", inWindow: true } })
    ).toBe(
      "This table names 2 of via, sharing, inWindow and property; a table names exactly one."
    )
  })

  it("reads a table's show, rows where absent", () => {
    const kind = WORKOUT.identity
    expect(blockIn({ table: { kind, via: "plan" } })).toMatchObject({
      show: "rows",
    })
    expect(
      blockIn({ table: { kind, via: "plan", show: "tiles" } })
    ).toMatchObject({ show: "tiles" })
    expect(problemIn({ table: { kind, via: "plan", show: "cards" } })).toBe(
      "This table's show is cards."
    )
  })

  it("reads a chart's empty, say where absent", () => {
    const chart = { metrics: [{ ref: PULSE }], reducers: [{ reducer: "avg" }] }
    expect(blockIn({ chart: { ...chart, empty: "hide" } })).toMatchObject({
      empty: "hide",
    })
    expect(blockIn({ chart })).toMatchObject({ empty: "say" })
    expect(problemIn({ chart: { ...chart, empty: "fade" } })).toBe(
      "This chart's empty is fade."
    )
  })

  it("says whether a chart's answer holds a value of a metric", () => {
    const line = blockIn({
      chart: {
        metrics: [{ ref: PULSE }, { ref: STAGE }],
        reducers: [{ reducer: "count" }, { reducer: "avg" }],
      },
    }) as ChartBlock
    const row = (metric: string, values: Record<string, string | null>) => ({
      start: "2026-10-11T05:00:00Z",
      end: "2026-10-11T06:00:00Z",
      count: 1,
      group: { metric },
      values: Object.entries(values).map(([reducer, value]) => ({
        reducer,
        value,
      })),
    })
    const answer = {
      rows: [row(PULSE, { count: "3", avg: "61" }), row(STAGE, { avg: null })],
    } as unknown as Parameters<typeof chartMeasured>[2]
    // A line draws avg, its first reducer in the metric's own unit.
    expect(chartMeasured(line, PULSE, answer)).toBe(true)
    expect(chartMeasured(line, STAGE, answer)).toBe(false)
    expect(chartMeasured(line, PULSE, undefined)).toBe(false)
    // A whole chart counts any of its reducers.
    const whole = { ...line, bucket: "whole" as const }
    const counted = {
      rows: [row(STAGE, { count: "0", avg: null })],
    } as unknown as Parameters<typeof chartMeasured>[2]
    expect(chartMeasured(whole, STAGE, counted)).toBe(true)
  })

  it("reads a stats or trend block's empty, say where absent", () => {
    const item = { metric: { ref: PULSE } }
    expect(blockIn({ stats: { empty: "hide", items: [item] } })).toMatchObject({
      empty: "hide",
    })
    expect(blockIn({ trend: { empty: "hide", items: [item] } })).toMatchObject({
      empty: "hide",
    })
    expect(blockIn({ trend: { items: [item] } })).toMatchObject({
      empty: "say",
    })
  })

  it("names a window broken as written", () => {
    expect(
      recordViewOf(view({ window: { start: "begins", last: "P1D" } }))
        .windowProblem
    ).toContain("both last and start")
    expect(
      recordViewOf(view({ window: { about: "who", aboutSelf: true } }))
        .windowProblem
    ).toContain("both about and aboutSelf")
    expect(recordViewOf(view({ window: WINDOW })).windowProblem).toBeUndefined()
  })

  it("says which blocks read the window", () => {
    const [stats, props, table, inWindow] = sections(
      { stats: { items: [{ metric: { ref: PULSE } }] } },
      { stats: { items: [{ property: "rest" }] } },
      { table: { kind: WORKOUT.identity, via: "plan" } },
      { table: { kind: WORKOUT.identity, inWindow: true } }
    ).map((s) => ("block" in s ? s.block : undefined)) as Block[]
    expect([stats, props, table, inWindow].map(readsWindow)).toEqual([
      true,
      false,
      false,
      true,
    ])
    expect(
      viewNeedsWindow(recordViewOf(view({ window: { about: "who" } })))
    ).toBe(false)
    expect(
      viewNeedsWindow(recordViewOf(view({ window: { last: "P7D" } })))
    ).toBe(true)
  })
})

describe("the blocks of version 7 read into blocks", () => {
  const MESSAGE = "ada.example.com/chat/message"
  const ACTION = "ada.example.com/chat/action"
  const declaration = (kind: string) => ({
    ref: `substrate.reamde.dev/core/kind/${kind}`,
  })
  const compose = {
    kind: declaration(ACTION),
    via: "chat",
    verb: "action",
    send: "send",
    react: "react",
    markRead: "markread",
    text: "text",
    target: "target",
    reaction: "reactionKey",
    state: "state",
    cancel: "cancelRequestedAt",
    cancelIn: ["queued"],
    retryIn: ["failed", "uncertain"],
  }

  it("reads a conversation and its composer, the names the view gives", () => {
    const block = blockIn({
      conversation: {
        kind: declaration(MESSAGE),
        via: "chat",
        time: "sentAt",
        sender: "sender",
        mine: "fromOwner",
        text: "text",
        attachments: declaration("ada.example.com/chat/attachment"),
        attachmentVia: "message",
        attachmentFile: "file",
        compose,
      },
    }) as ConversationBlock
    expect(block).toMatchObject({
      type: "conversation",
      kind: MESSAGE,
      via: "chat",
      time: "sentAt",
      sender: "sender",
      mine: "fromOwner",
      attachments: "ada.example.com/chat/attachment",
      attachmentVia: "message",
      limit: 50,
      compose: {
        kind: ACTION,
        send: "send",
        markRead: "markread",
        cancelIn: ["queued"],
        retryIn: ["failed", "uncertain"],
      },
    })
    expect(block).not.toHaveProperty("replyTo")
    expect(
      blockIn({
        conversation: {
          kind: declaration(MESSAGE),
          via: "chat",
          time: "sentAt",
          limit: 999,
        },
      })
    ).toMatchObject({ limit: 200 })
  })

  it("says which rule a conversation breaks", () => {
    const base = { kind: declaration(MESSAGE), via: "chat", time: "sentAt" }
    expect(problemIn({ conversation: { via: "chat" } })).toBe(
      "This conversation names no kind, time."
    )
    expect(
      problemIn({
        conversation: { ...base, attachments: declaration(MESSAGE) },
      })
    ).toBe(
      "This conversation names attachments without attachmentVia; it names both or neither."
    )
    expect(
      problemIn({
        conversation: { ...base, compose: { ...compose, verb: undefined } },
      })
    ).toBe("This conversation's composer names no verb.")
    expect(
      problemIn({
        conversation: {
          ...base,
          compose: {
            kind: declaration(ACTION),
            via: "chat",
            verb: "action",
          },
        },
      })
    ).toBe(
      "This conversation's composer offers nothing: it names none of send, react and markRead."
    )
    expect(
      problemIn({
        conversation: { ...base, compose: { ...compose, text: undefined } },
      })
    ).toBe(
      "This conversation's composer offers send and names no text property to write it in."
    )
    expect(
      problemIn({
        conversation: {
          ...base,
          compose: { ...compose, peerKnown: "isContact" },
        },
      })
    ).toBe(
      "This conversation's composer names peerKnown without the peer it is read from."
    )
  })

  it("reads a request block, and refuses one missing its label or property", () => {
    expect(
      blockIn({
        request: {
          label: "Unlink this account",
          property: "unlinkRequestedAt",
          confirm: "The bridge signs it out.",
        },
      })
    ).toEqual({
      type: "request",
      label: "Unlink this account",
      property: "unlinkRequestedAt",
      confirm: "The bridge signs it out.",
    })
    expect(problemIn({ request: { property: "unlinkRequestedAt" } })).toBe(
      "This request block names no label."
    )
    expect(problemIn({ request: { label: "Unlink" } })).toBe(
      "This request block names no property."
    )
  })

  it("names the properties its request blocks stamp, once each", () => {
    const request = (property: string) => ({
      request: { label: "Ask", property },
    })
    const views = viewsOf([
      view({
        sections: [request("unlinkRequestedAt"), { heading: { text: "x" } }],
      }),
      view({ sections: [request("unlinkRequestedAt"), request("resyncAt")] }),
    ])
    expect(requestHands(views)).toEqual(["unlinkRequestedAt", "resyncAt"])
  })

  it("reads none of the new blocks as reading the window", () => {
    expect(
      readsWindow(
        blockIn({
          conversation: {
            kind: declaration(MESSAGE),
            via: "chat",
            time: "sentAt",
          },
        })
      )
    ).toBe(false)
    expect(
      readsWindow(blockIn({ request: { label: "Ask", property: "askedAt" } }))
    ).toBe(false)
  })
})

describe("the window of version 2", () => {
  const NOW = Date.parse("2026-10-11T12:00:00Z")

  it("reads an open record with no end up to now, so far", () => {
    const v = recordViewOf(
      view({ window: { start: "begins", end: "ends", open: true } })
    )
    const running = record(WORKOUT.identity, "s3", {
      begins: "2026-10-11T05:25:00Z",
    })
    expect(boundOf(v, running, KINDS, NOW)).toMatchObject({
      window: { start: Date.parse("2026-10-11T05:25:00Z"), end: NOW },
      open: true,
    })
    // An end the record holds closes it.
    expect(boundOf(v, SESSION, KINDS, NOW)).toMatchObject({
      window: { end: Date.parse("2026-10-11T06:59:00Z") },
      open: false,
    })
  })

  it("gives a record with no window of its own the last of time, about itself", () => {
    const v = recordViewOf(view({ window: { last: "P1D", aboutSelf: true } }))
    expect(boundOf(v, ROOM, KINDS, NOW)).toEqual({
      window: { start: NOW - 86_400_000, end: NOW },
      open: true,
      lastWindow: true,
      about: `${AUTHORITY}/home/room/kitchen`,
      source: undefined,
      observed: expect.any(Array),
    })
  })

  it("names the record itself as the source under sourceSelf", () => {
    const v = recordViewOf(view({ window: { last: "PT6H", sourceSelf: true } }))
    expect(boundOf(v, ROOM, KINDS, NOW)?.source).toBe(
      `${AUTHORITY}/home/room/kitchen`
    )
  })

  it("binds who a record is about with no window where the view names about alone", () => {
    const v = recordViewOf(view({ window: { about: "who" } }))
    const report = record(WORKOUT.identity, "r1", { who: { ref: MIA } })
    const b = boundOf(v, report, KINDS, NOW)!
    expect(b.window).toBeUndefined()
    expect(b.about).toBe(MIA)
    expect(viewTimelineSearch(b, v)).toBeUndefined()
  })
})

describe("the reads of version 2", () => {
  const v = recordViewOf(view({ window: WINDOW }))
  const bound = boundOf(v, SESSION, KINDS)!
  const athens = "Europe/Athens"

  it("reads every metric of a chart in one read, each entry with its own reducers, points and unit", () => {
    const chart = blockIn({
      chart: {
        metrics: [{ ref: PULSE }, { ref: STEPS }],
        reducers: [{ reducer: "avg" }, { reducer: "max" }],
        bucket: "hour",
        from: "summaries",
        statistic: "vendor",
        unit: "/min",
        channel: "none",
      },
    }) as ChartBlock
    expect(chartReads(bound, chart, bound.window!, athens).reads).toEqual([
      {
        filter: {
          implements: OBSERVED_TRAIT,
          properties: { about: { exists: false }, channel: { exists: false } },
        },
        aggregate: {
          metrics: [
            {
              ref: PULSE,
              reducers: ["avg", "max"],
              from: "summaries",
              statistic: "vendor",
              unit: "/min",
            },
            {
              ref: STEPS,
              reducers: ["avg", "max"],
              from: "summaries",
              statistic: "vendor",
              unit: "/min",
            },
          ],
          range: {
            gte: "2026-10-11T08:25:00+03:00",
            lt: "2026-10-11T09:59:00+03:00",
          },
          bucket: { calendar: "hour", timezone: athens },
          sources: { policy: "priority", order: [GARMIN] },
        },
      },
    ])
    const kept = { ...chart, channel: "wrist" }
    expect(
      chartReads(bound, kept, bound.window!, athens).reads[0].filter?.properties
        ?.channel
    ).toEqual({ eq: "wrist" })
  })

  // A read names at most 16 metrics, and the server holds its series times
  // buckets to the budget together: a chart that drew one read per metric
  // must not be refused whole for its count.
  it("splits a chart past 16 metrics into reads of 16, and raises a read's budget past the default", () => {
    const refs = Array.from({ length: 17 }, (_, i) => `${METRIC}/body/m${i}`)
    const chart = (n: number, bucket: string) =>
      blockIn({
        chart: {
          metrics: refs.slice(0, n).map((ref) => ({ ref })),
          reducers: [{ reducer: "avg" }],
          bucket,
        },
      }) as ChartBlock
    const many = chartReads(bound, chart(17, "auto"), bound.window!, athens)
    expect(many.reads.map((r) => r.aggregate.metrics?.length)).toEqual([16, 1])
    expect(many.readOf).toEqual([...Array(16).fill(0), 1])
    // 94 minutes by the minute is about 95 buckets a metric: 16 make 1,520.
    expect(many.reads[0].aggregate.budget).toEqual({ maxBuckets: 10000 })
    expect(many.reads[1].aggregate.budget).toBeUndefined()
    const few = chartReads(bound, chart(3, "auto"), bound.window!, athens)
    expect(few.reads).toHaveLength(1)
    expect(few.reads[0].aggregate.budget).toBeUndefined()
    const week: TimeRange = {
      start: Date.parse("2026-10-04T00:00:00Z"),
      end: Date.parse("2026-10-11T00:00:00Z"),
    }
    // Nine metrics by the hour over a week: 9 times 169 is 1,521.
    const hourly = chartReads(bound, chart(9, "hour"), week, athens)
    expect(hourly.reads).toHaveLength(1)
    expect(hourly.reads[0].aggregate.budget).toEqual({ maxBuckets: 10000 })
    // A day by the minute is 1,441 buckets a metric: six fit the cap.
    const day: TimeRange = { start: week.start, end: week.start + 86_400_000 }
    const minutes = chartReads(bound, chart(13, "minute"), day, athens)
    expect(minutes.reads.map((r) => r.aggregate.metrics?.length)).toEqual([
      6, 6, 1,
    ])
  })

  it("refuses a statistic on a raw read", () => {
    expect(
      problemIn({
        chart: {
          metrics: [{ ref: PULSE }],
          reducers: [{ reducer: "avg" }],
          statistic: "vendor",
        },
      })
    ).toBe(
      "This chart keeps the statistic vendor and reads from raw; a statistic narrows a metric's summaries, so read from summaries or prefer-raw."
    )
    expect(
      problemIn({
        stats: { items: [{ metric: { ref: PULSE }, statistic: "avg" }] },
      })
    ).toContain("keeps the statistic avg and reads from raw")
    expect(
      blockIn({
        stats: {
          items: [
            { metric: { ref: PULSE }, from: "prefer-raw", statistic: "avg" },
          ],
        },
      })
    ).toMatchObject({ type: "stats" })
  })

  const stats = (items: Record<string, unknown>[], baseline = 30) =>
    blockIn({ stats: { baseline, items } }) as StatsBlock

  it("reads three metrics in one value read and one baseline read over the 30 local days before the window's day", () => {
    const block = stats([
      { metric: { ref: PULSE }, from: "summaries", statistic: "vendor" },
      { metric: { ref: STEPS }, reducer: "sum" },
      { metric: { ref: STAGE }, reducer: "count" },
      { property: "rest" },
    ])
    const reads = statsReads(bound, block, athens)
    expect(reads.itemRead).toEqual([0, 0, 0, -1])
    expect(reads.value).toHaveLength(1)
    expect(reads.value[0].aggregate).toEqual({
      metrics: [
        {
          ref: PULSE,
          reducers: ["last"],
          from: "summaries",
          statistic: "vendor",
        },
        { ref: STEPS, reducers: ["sum"], from: "raw" },
        { ref: STAGE, reducers: ["count"], from: "raw" },
      ],
      range: {
        gte: "2026-10-11T08:25:00+03:00",
        lt: "2026-10-11T09:59:00+03:00",
      },
      sources: { policy: "priority", order: [GARMIN] },
    })
    expect(reads.baseline).toHaveLength(1)
    expect(reads.baseline[0].aggregate).toMatchObject({
      metrics: reads.value[0].aggregate.metrics,
      range: {
        gte: "2026-09-11T00:00:00+03:00",
        lt: "2026-10-11T00:00:00+03:00",
      },
      bucket: { calendar: "day", timezone: athens },
    })
    expect(
      statsReads(bound, { ...block, baseline: 0 }, athens).baseline
    ).toEqual([])
  })

  it("issues no baseline read over a record's own open window, and one over a last window", () => {
    const block = stats([{ metric: { ref: PULSE }, reducer: "avg" }])
    const running: Bound = { ...bound, open: true }
    expect(partialWindow(running)).toBe(true)
    expect(statsReads(running, block, athens).value).toHaveLength(1)
    expect(statsReads(running, block, athens).baseline).toEqual([])
    const last: Bound = { ...bound, open: true, lastWindow: true }
    expect(partialWindow(last)).toBe(false)
    expect(statsReads(last, block, athens).baseline).toHaveLength(1)
  })

  it("compares a night's summary placed by its end over an open window, and says a growing value so far", () => {
    const ends = new Map<string, MetricInfo>([
      [STAGE, { id: "body/stage", path: STAGE, bucketPlace: "end" }],
    ])
    const block = stats([
      { metric: { ref: PULSE }, reducer: "avg" },
      { metric: { ref: STAGE }, reducer: "count" },
    ])
    const running: Bound = { ...bound, open: true }
    expect(partialItem(running, undefined)).toBe(true)
    expect(partialItem(running, ends.get(STAGE))).toBe(false)
    const reads = statsReads(running, block, athens, ends)
    expect(reads.itemRead).toEqual([0, 0])
    expect(reads.baseline).toHaveLength(1)
    expect(reads.itemBaseline).toEqual([-1, 0])
    expect(reads.itemDays[0]).toBeUndefined()
  })

  it("ends a night's baseline on the day the night ends, whether it starts at 23:50 or 00:20", () => {
    const ends = new Map<string, MetricInfo>([
      [STAGE, { id: "body/stage", path: STAGE, bucketPlace: "end" }],
    ])
    const block = stats(
      [
        { metric: { ref: PULSE }, reducer: "avg" },
        { metric: { ref: STAGE }, reducer: "count" },
      ],
      7
    )
    const night = (start: string, end: string): Bound => ({
      ...bound,
      window: { start: Date.parse(start), end: Date.parse(end) },
    })
    const iso = (t?: number) => (t === undefined ? undefined : isoWithOffset(t))
    // From 23:50 on the 9th: the night lands on the 10th, so the night
    // that woke on the 9th is among the days it compares with.
    const late = statsReads(
      night("2026-10-09T23:50:00+03:00", "2026-10-10T07:00:00+03:00"),
      block,
      athens,
      ends
    )
    expect(late.itemDays.map((d) => iso(d?.end))).toEqual([
      "2026-10-09T00:00:00+03:00",
      "2026-10-10T00:00:00+03:00",
    ])
    expect(late.itemDays.map((d) => iso(d?.start))).toEqual([
      "2026-10-02T00:00:00+03:00",
      "2026-10-03T00:00:00+03:00",
    ])
    // One read covers both items' days.
    expect(late.baseline).toHaveLength(1)
    expect(late.baseline[0].aggregate.range).toEqual({
      gte: "2026-10-02T00:00:00+03:00",
      lt: "2026-10-10T00:00:00+03:00",
    })
    // From 00:20 on the 10th: both land on the 10th.
    const early = statsReads(
      night("2026-10-10T00:20:00+03:00", "2026-10-10T07:00:00+03:00"),
      block,
      athens,
      ends
    )
    expect(early.itemDays.map((d) => iso(d?.end))).toEqual([
      "2026-10-10T00:00:00+03:00",
      "2026-10-10T00:00:00+03:00",
    ])
    // A cycle opening with a 23:50 night and running past the next
    // midnight compares the night with the days before the 10th, never
    // with the night itself.
    const cycle = statsReads(
      night("2026-10-09T23:50:00+03:00", "2026-10-11T00:20:00+03:00"),
      block,
      athens,
      ends
    )
    expect(iso(cycle.itemDays[1]?.end)).toBe("2026-10-10T00:00:00+03:00")
  })

  it("keeps the rows of a baseline that lie in an item's days", () => {
    const row = (start: string, end: string) => ({ start, end })
    const rows = [
      row("2026-10-08T00:00:00+03:00", "2026-10-09T00:00:00+03:00"),
      row("2026-10-09T00:00:00+03:00", "2026-10-10T00:00:00+03:00"),
    ]
    const days = {
      start: Date.parse("2026-10-09T00:00:00+03:00"),
      end: Date.parse("2026-10-10T00:00:00+03:00"),
    }
    expect(rowsInDays(rows, days)).toEqual([rows[1]])
    expect(rowsInDays(rows, undefined)).toEqual(rows)
  })

  it("splits a metric read two ways into two reads, and shares an entry read alike", () => {
    const twice = statsReads(
      bound,
      stats([
        { metric: { ref: PULSE }, from: "summaries", statistic: "avg" },
        { metric: { ref: PULSE }, from: "summaries", statistic: "max" },
        { metric: { ref: STEPS }, reducer: "sum" },
      ]),
      athens
    )
    expect(twice.itemRead).toEqual([0, 1, 0])
    expect(
      twice.value.map((r) => r.aggregate.metrics?.map((m) => m.ref))
    ).toEqual([[PULSE, STEPS], [PULSE]])
    expect(twice.baseline).toHaveLength(2)
    const alike = statsReads(
      bound,
      stats([
        { metric: { ref: PULSE }, reducer: "avg" },
        { metric: { ref: PULSE }, reducer: "max" },
      ]),
      athens
    )
    expect(alike.itemRead).toEqual([0, 0])
    expect(alike.value[0].aggregate.metrics).toEqual([
      { ref: PULSE, reducers: ["avg", "max"], from: "raw" },
    ])
  })

  it("reads a time in a state with the plain items, ungrouped, a time unit as the times' unit", () => {
    const reads = statsReads(
      bound,
      stats([
        { metric: { ref: PULSE } },
        {
          metric: { ref: STAGE },
          reducer: "timeInState",
          code: "rem",
          unit: "h",
        },
      ]),
      athens
    )
    // Grouped by code, the server answers no row for a state a bucket held
    // none of: a week the door stayed shut would read as not measured, and
    // its baseline would skip every day without the state.
    expect(reads.itemRead).toEqual([0, 0])
    expect(reads.value).toHaveLength(1)
    expect(reads.value[0].aggregate.metrics?.[1]).toEqual({
      ref: STAGE,
      reducers: [{ timeInState: ["rem"] }],
      from: "raw",
      durationUnit: "h",
    })
    expect(reads.value[0].aggregate.groupBy).toBeUndefined()
    expect(reads.baseline[0].aggregate.groupBy).toBeUndefined()
  })

  it("reads any other coded item in a read of its own, grouped by code", () => {
    const reads = statsReads(
      bound,
      stats(
        [
          { metric: { ref: PULSE } },
          { metric: { ref: STAGE }, reducer: "sum", code: "rem" },
        ],
        0
      ),
      athens
    )
    expect(reads.itemRead).toEqual([0, 1])
    expect(reads.value[1].aggregate).toMatchObject({
      metrics: [{ ref: STAGE, reducers: ["sum"] }],
      groupBy: ["code"],
    })
    expect(reads.value[0].aggregate.groupBy).toBeUndefined()
  })

  // The server holds a read's series times buckets to its budget together.
  it("raises a baseline read's budget where its days pass the default", () => {
    const four = [PULSE, STEPS, STAGE, `${METRIC}/body/mass`].map((ref) => ({
      metric: { ref },
    }))
    const year = statsReads(bound, stats(four, 365), athens)
    expect(year.baseline[0].aggregate.budget).toEqual({ maxBuckets: 1464 })
    expect(
      statsReads(bound, stats(four, 30), athens).baseline[0].aggregate.budget
    ).toBeUndefined()
    const coded = statsReads(
      bound,
      stats([{ metric: { ref: STAGE }, reducer: "sum", code: "rem" }], 365),
      athens,
      new Map([
        [
          STAGE,
          {
            id: "stage",
            path: STAGE,
            codeSet: ["awake", "light", "deep", "rem"],
          },
        ],
      ])
    )
    expect(coded.baseline[0].aggregate.budget).toEqual({ maxBuckets: 1464 })
  })

  it("reads the metric a record's reference names", () => {
    const result = record(WORKOUT.identity, "r2", {
      begins: "2026-10-11T05:25:00Z",
      ends: "2026-10-11T06:59:00Z",
      measures: { ref: PULSE },
    })
    const reads = statsReads(
      boundOf(v, result, KINDS)!,
      stats([{ metricProperty: "measures" }], 0),
      athens,
      new Map(),
      result
    )
    expect(reads.value[0].aggregate.metrics?.[0].ref).toBe(PULSE)
  })

  // A gauge's last reading of a day is one arbitrary instant (a room's
  // light at midnight), so its baseline is the day's average; an amount
  // keeps its sum a day, and a gauge's lowest and highest stay so.
  it("reads a gauge's first or last against each day's average, and any other reducer as the item reads it", () => {
    const infos = new Map<string, MetricInfo>([
      [PULSE, { id: "pulse", path: PULSE, form: "gauge" }],
      [STEPS, { id: "steps", path: STEPS, form: "amount" }],
      [
        STAGE,
        {
          id: "stage",
          path: STAGE,
          form: "gauge",
          codeSet: ["awake", "light", "deep", "rem"],
        },
      ],
    ])
    const reads = statsReads(
      bound,
      stats([
        { metric: { ref: PULSE } },
        { metric: { ref: PULSE }, reducer: "first" },
        { metric: { ref: PULSE }, reducer: "max" },
        { metric: { ref: PULSE }, reducer: "min" },
        { metric: { ref: STEPS }, reducer: "sum" },
        { metric: { ref: STEPS }, reducer: "last" },
      ]),
      athens,
      infos
    )
    expect(reads.value[0].aggregate.metrics).toEqual([
      { ref: PULSE, reducers: ["last", "first", "max", "min"], from: "raw" },
      { ref: STEPS, reducers: ["sum", "last"], from: "raw" },
    ])
    expect(reads.baseline[0].aggregate.metrics).toEqual([
      { ref: PULSE, reducers: ["avg", "max", "min"], from: "raw" },
      { ref: STEPS, reducers: ["sum", "last"], from: "raw" },
    ])
    expect(baselineReducer("last", infos.get(PULSE))).toBe("avg")
    expect(baselineReducer("first", infos.get(PULSE))).toBe("avg")
    expect(baselineReducer("max", infos.get(PULSE))).toBe("max")
    expect(baselineReducer({ percentile: 0.9 }, infos.get(PULSE))).toEqual({
      percentile: 0.9,
    })
    expect(baselineReducer("last", infos.get(STEPS))).toBe("last")
    // A category, and a metric whose form is not known, keep the reducer.
    expect(baselineReducer("last", infos.get(STAGE))).toBe("last")
    expect(baselineReducer("last", undefined)).toBe("last")
  })

  it("reads nothing without a window", () => {
    const b: Bound = { ...bound, window: undefined }
    expect(statsReads(b, stats([{ metric: { ref: PULSE } }]), athens)).toEqual({
      value: [],
      baseline: [],
      itemRead: [-1],
      itemBaseline: [-1],
      itemDays: [undefined],
    })
  })

  it("reads a trend over span buckets ending with the record's, the rolling average through the bucket before", () => {
    const block = blockIn({
      trend: {
        span: 30,
        rolling: 7,
        items: [
          { metric: { ref: PULSE }, from: "summaries", statistic: "vendor" },
          { metric: { ref: STEPS }, reducer: "sum" },
        ],
      },
    }) as TrendBlock
    expect(trendRead(bound, block, athens)).toEqual({
      filter: {
        implements: OBSERVED_TRAIT,
        properties: { about: { exists: false } },
      },
      aggregate: {
        metrics: [
          {
            ref: PULSE,
            reducers: ["last"],
            from: "summaries",
            statistic: "vendor",
          },
          { ref: STEPS, reducers: ["sum"], from: "raw" },
        ],
        range: {
          gte: "2026-09-12T00:00:00+03:00",
          lt: "2026-10-12T00:00:00+03:00",
        },
        bucket: { calendar: "day", timezone: athens },
        rolling: { buckets: 7, reducers: ["avg"], through: "previous" },
        sources: { policy: "priority", order: [GARMIN] },
      },
    })
    // Past the default budget, the read asks for the buckets it needs.
    const long = {
      ...block,
      span: 400,
      items: [...block.items, ...block.items],
    }
    expect(trendRead(bound, long, athens)?.aggregate.budget).toBeUndefined()
    const wide = blockIn({
      trend: {
        span: 400,
        items: [
          { metric: { ref: PULSE } },
          { metric: { ref: STEPS } },
          { metric: { ref: STAGE } },
          { metric: { ref: `${METRIC}/body/weight` } },
        ],
      },
    }) as TrendBlock
    expect(trendRead(bound, wide, athens)?.aggregate.budget).toEqual({
      maxBuckets: 1600,
    })
  })

  it("anchors a trend at the window's end for a last window and for a metric placing a span at its end", () => {
    const night: Bound = {
      ...bound,
      window: {
        start: Date.parse("2026-10-10T20:30:00Z"),
        end: Date.parse("2026-10-11T04:00:00Z"),
      },
    }
    expect(trendAnchor(night)).toBe(night.window!.start)
    expect(trendAnchor(night, "end")).toBe(night.window!.end - 1)
    expect(trendAnchor({ ...night, lastWindow: true })).toBe(
      night.window!.end - 1
    )
    const block = blockIn({
      trend: { span: 7, items: [{ metric: { ref: STAGE }, reducer: "sum" }] },
    }) as TrendBlock
    const ends = new Map<string, MetricInfo>([
      [STAGE, { id: "body/stage", path: STAGE, bucketPlace: "end" }],
    ])
    // The night starts on the 10th (23:30 local) and ends on the 11th.
    expect(trendRead(night, block, athens)?.aggregate.range).toEqual({
      gte: "2026-10-04T00:00:00+03:00",
      lt: "2026-10-11T00:00:00+03:00",
    })
    expect(trendRead(night, block, athens, ends)?.aggregate.range).toEqual({
      gte: "2026-10-05T00:00:00+03:00",
      lt: "2026-10-12T00:00:00+03:00",
    })
    // WHOOP's nights at 23:50 and at 00:20 each anchor on the day they end
    // where the metric places by its end.
    const late: Bound = {
      ...bound,
      window: {
        start: Date.parse("2026-10-09T23:50:00+03:00"),
        end: Date.parse("2026-10-10T07:30:00+03:00"),
      },
    }
    const early: Bound = {
      ...bound,
      window: {
        start: Date.parse("2026-10-11T00:20:00+03:00"),
        end: Date.parse("2026-10-11T08:00:00+03:00"),
      },
    }
    expect(trendRead(late, block, athens, ends)?.aggregate.range?.lt).toBe(
      "2026-10-11T00:00:00+03:00"
    )
    expect(trendRead(early, block, athens, ends)?.aggregate.range?.lt).toBe(
      "2026-10-12T00:00:00+03:00"
    )
    // A stats baseline is plain days: the server applies the metric's place.
    const tiles = blockIn({
      stats: { baseline: 7, items: [{ metric: { ref: STAGE } }] },
    }) as StatsBlock
    expect(
      statsReads(late, tiles, athens, ends).baseline[0].aggregate.bucket
    ).toEqual({ calendar: "day", timezone: athens })
  })

  it("lays out a strip's whole calendar, a day across the change of offset 25 hours", () => {
    const days = calendarGrid(
      {
        start: Date.parse("2026-10-22T10:00:00+03:00"),
        end: Date.parse("2026-10-28T00:00:00+02:00"),
      },
      "day"
    )
    expect(days.map((d) => d.startIso)).toEqual([
      "2026-10-22T00:00:00+03:00",
      "2026-10-23T00:00:00+03:00",
      "2026-10-24T00:00:00+03:00",
      "2026-10-25T00:00:00+03:00",
      "2026-10-26T00:00:00+02:00",
      "2026-10-27T00:00:00+02:00",
    ])
    expect((days[3].end - days[3].start) / 3_600_000).toBe(25)
    expect(days.every((d) => d.rows.length === 0)).toBe(true)
    const weeks = calendarGrid(
      {
        start: Date.parse("2026-10-14T12:00:00+03:00"),
        end: Date.parse("2026-11-03T00:00:00+02:00"),
      },
      "week"
    )
    expect(weeks.map((w) => w.startIso)).toEqual([
      "2026-10-12T00:00:00+03:00",
      "2026-10-19T00:00:00+03:00",
      "2026-10-26T00:00:00+02:00",
      "2026-11-02T00:00:00+02:00",
    ])
    const months = calendarGrid(
      {
        start: Date.parse("2026-01-15T00:00:00+02:00"),
        end: Date.parse("2026-03-01T00:00:00+02:00"),
      },
      "month"
    )
    expect(months.map((m) => m.startIso)).toEqual([
      "2026-01-01T00:00:00+02:00",
      "2026-02-01T00:00:00+02:00",
    ])
  })

  const table = (raw: Record<string, unknown>) =>
    blockIn({ table: { kind: WORKOUT.identity, ...raw } }) as TableBlock
  const withAbout: KindInfo = {
    ...WORKOUT,
    definition: {
      ...WORKOUT.definition,
      properties: { about: { type: "reference" } },
    },
  }

  it("lists the records pointing here, sharing a value, or starting in the window", () => {
    expect(tableParams(bound, table({ via: "plan" }), SESSION)).toEqual({
      kinds: [WORKOUT.identity],
      first: 25,
      orderBy: "at:desc",
      filter: {
        properties: { plan: { eq: `${WORKOUT.identity}/s1` } },
      },
    })
    expect(
      tableParams(bound, table({ sameAs: "by", orderBy: "at:asc" }), SESSION)
    ).toMatchObject({
      orderBy: "at:asc",
      filter: { properties: { by: { eq: GARMIN } } },
    })
    // Every listed property narrows: one the record holds to its value, one
    // it does not to the records that hold none either.
    const trunk = record(WORKOUT.identity, "s2", {
      metric: { ref: PULSE },
      channel: "trunk",
    })
    expect(
      tableParams(bound, table({ sharing: ["metric", "channel"] }), trunk)
    ).toMatchObject({
      filter: {
        properties: { metric: { eq: PULSE }, channel: { eq: "trunk" } },
      },
    })
    const blood = record(WORKOUT.identity, "s3", { metric: { ref: PULSE } })
    expect(
      tableParams(bound, table({ sharing: ["metric", "channel"] }), blood)
    ).toMatchObject({
      filter: {
        properties: { metric: { eq: PULSE }, channel: { exists: false } },
      },
    })
    expect(
      tableParams(bound, table({ sharing: ["lab", "channel"] }), SESSION)
    ).toEqual({
      problem:
        "This table lists the records sharing this record's lab and channel, and this record holds none of them.",
    })
    expect(tableParams(bound, table({ sameAs: "lab" }), SESSION)).toEqual({
      problem:
        "This table lists the records sharing this record's lab, and this record holds none.",
    })
    expect(
      tableParams(bound, table({ inWindow: true }), SESSION)
    ).toMatchObject({
      filter: {
        properties: {
          at: {
            gte: "2026-10-11T05:25:00.000Z",
            lt: "2026-10-11T06:59:00.000Z",
          },
        },
      },
    })
    expect(
      tableParams(undefined, table({ inWindow: true }), SESSION)
    ).toHaveProperty("problem")
  })

  it("lists the records an outgoing reference names, by id inside the listed kind", () => {
    const account = record("ada.example.com/chat/account", "a1", {
      instance: { ref: `${WORKOUT.identity}/s1` },
      others: [
        { ref: `${WORKOUT.identity}/s2` },
        { ref: "ada.example.com/chat/user/u1" },
        { ref: `${WORKOUT.identity}/s2` },
      ],
    })
    const params = tableParams(bound, table({ property: "instance" }), account)
    expect(params).toEqual({
      kinds: [WORKOUT.identity],
      first: 25,
      orderBy: "updatedAt:desc",
      filter: { ids: ["s1"] },
    })
    expect(
      tableParams(bound, table({ property: "others" }), account)
    ).toMatchObject({ filter: { ids: ["s2"] } })
    // A reference holding nothing reads nothing, never the whole kind.
    const none = tableParams(bound, table({ property: "missing" }), account)
    expect(none).toMatchObject({ filter: { ids: [] } })
    expect(namesNothing(none as ListParams)).toBe(true)
    expect(namesNothing(params as ListParams)).toBe(false)
    expect(table({ property: "instance", orderBy: "at:asc" }).orderBy).toBe(
      "at:asc"
    )
  })

  it("narrows a table by who it is about only where the listed kind declares about", () => {
    expect(
      tableParams(bound, table({ via: "plan" }), SESSION, WORKOUT)
    ).not.toHaveProperty("filter.properties.about")
    expect(
      tableParams(bound, table({ via: "plan" }), SESSION, withAbout)
    ).toHaveProperty("filter.properties.about", { exists: false })
    expect(
      tableParams(
        { ...bound, about: MIA },
        table({ via: "plan" }),
        SESSION,
        withAbout
      )
    ).toHaveProperty("filter.properties.about", { eq: MIA })
  })

  it("breaks a keyed map of durations into bars, listed keys first, each a share of the total", () => {
    const workout = record(WORKOUT.identity, "w1", {
      duration: "PT1H",
      zones: { zone1: "PT10M", zone2: "PT20M", odd: "fast" },
    })
    const block = blockIn({
      breakdown: {
        property: "zones",
        keys: [{ key: "zone2", label: "Zone 2" }],
        total: "duration",
      },
    }) as BreakdownBlock
    expect(breakdownItems(SHIPPED_UNITS, block, workout)).toEqual({
      items: [
        {
          key: "zone2",
          name: "Zone 2",
          amount: 1_200_000,
          text: "20m",
          share: 1 / 3,
        },
        {
          key: "zone1",
          name: "zone1",
          amount: 600_000,
          text: "10m",
          share: 1 / 6,
        },
      ],
      skipped: ["odd"],
    })
  })

  // A decimal property travels as a string.
  it("reads a decimal string as a number", () => {
    expect(amountOf(SHIPPED_UNITS, "11.9")).toEqual({
      amount: 11.9,
      text: "11.9",
    })
    expect(amountOf(SHIPPED_UNITS, "-2")).toMatchObject({ amount: -2 })
    expect(amountOf(SHIPPED_UNITS, "PT20M")).toEqual({
      amount: 1_200_000,
      text: "20m",
    })
    expect(amountOf(SHIPPED_UNITS, "high")).toBeUndefined()
  })

  it("breaks quantity properties into bars, each a share of their sum", () => {
    const body = record(WORKOUT.identity, "b1", {
      fat: { value: "20", unit: "kg" },
      lean: { value: "60", unit: "kg" },
    })
    const block = blockIn({
      breakdown: {
        items: [{ property: "fat", label: "Fat" }, { property: "lean" }],
      },
    }) as BreakdownBlock
    const { items, skipped } = breakdownItems(SHIPPED_UNITS, block, body)
    expect(skipped).toEqual([])
    expect(items.map((i) => [i.name, i.amount, i.share])).toEqual([
      ["Fat", 20, 0.25],
      ["lean", 60, 0.75],
    ])
    expect(items[0].text).toContain("20")
    expect(items[0].text).toContain("kg")
  })

  it("reads a dotted path into a keyed map", () => {
    const sleep = record(WORKOUT.identity, "n1", {
      scores: { consistency: 81 },
    })
    expect(valueAt(sleep, "scores.consistency")).toBe(81)
    expect(valueAt(sleep, "scores.missing")).toBeUndefined()
    expect(valueAt(sleep, "nothing.here")).toBeUndefined()
  })

  it("finds a value's band, an absent bound open, a metric's band for that metric alone", () => {
    const bands: Band[] = [
      { metric: STEPS, high: 1000, tone: "poor", label: "Idle" },
      { high: 34, tone: "poor", label: "Red" },
      { low: 34, high: 67, tone: "fair", label: "Yellow" },
      { low: 67, tone: "good", label: "Green" },
    ]
    expect(bandOf(10, bands, PULSE)?.label).toBe("Red")
    expect(bandOf(10, bands, STEPS)?.label).toBe("Idle")
    expect(bandOf(34, bands, PULSE)?.label).toBe("Yellow")
    expect(bandOf(500, bands, PULSE)?.label).toBe("Green")
    expect(bandOf(5, [{ metric: STEPS, tone: "good" }], PULSE)).toBeUndefined()
  })

  it("says a change against the average, toned by which direction is better", () => {
    expect(deltaWords(SHIPPED_UNITS, 65, 61, "higher", "ms", 0, 30)).toEqual({
      text: "+4 ms (+7%) vs the 30-day average of 61 ms",
      tone: "good",
    })
    expect(deltaWords(SHIPPED_UNITS, 65, 61, "lower", "ms").tone).toBe("poor")
    expect(deltaWords(SHIPPED_UNITS, 57, 61, "lower", "ms").text).toBe(
      "-4 ms (-7%) vs the average of 61 ms"
    )
    expect(deltaWords(SHIPPED_UNITS, 57, 61, "lower").tone).toBe("good")
    expect(deltaWords(SHIPPED_UNITS, 65, 61, "none").tone).toBe("none")
    expect(deltaWords(SHIPPED_UNITS, 61, 61, "higher").tone).toBe("none")
  })

  // A relative change of a percentage reads as a second percentage.
  it("says a change of a value in percent in points, with no relative part", () => {
    expect(deltaWords(SHIPPED_UNITS, 54, 45, "higher", "%", 0, 10)).toEqual({
      text: "+9 points vs the 10-day average of 45 %",
      tone: "good",
    })
    expect(deltaWords(SHIPPED_UNITS, 41, 42, "none", "%").text).toBe(
      "-1 point vs the average of 42 %"
    )
    expect(deltaWords(SHIPPED_UNITS, 42.25, 42, "none", "%", 1).text).toBe(
      "+0.3 points vs the average of 42 %"
    )
  })

  // A float or decimal declares no display precision; a cell shows two
  // fraction digits at most.
  it("shows a fractional property in a table cell to two fraction digits at most", () => {
    expect(cellFraction("float", 8.3985)).toBe("8.4")
    expect(cellFraction("float", 8.3949)).toBe("8.39")
    expect(cellFraction("float", 12)).toBe("12")
    expect(cellFraction("float", 2.5)).toBe("2.5")
    expect(cellFraction("float", -0.004)).toBe("0")
    expect(cellFraction("float", 12345.678)).toBe("12,345.68")
    expect(cellFraction("decimal", "19.999")).toBe("20")
    expect(cellFraction("decimal", "72.40")).toBe("72.40")
    expect(cellFraction("int", 8)).toBeUndefined()
    expect(cellFraction("string", "8.3985")).toBeUndefined()
    expect(cellFraction("float", "n/a")).toBeUndefined()
  })

  it("takes a baseline's average, lowest and highest of the days that held a value", () => {
    const day = (value: string | null) => ({
      start: "2026-10-01T00:00:00+03:00",
      end: "2026-10-02T00:00:00+03:00",
      values: [{ reducer: "avg", value }],
      count: 1,
    })
    expect(
      baselineOf([day("60"), day("70"), day(null), day("50")], "avg")
    ).toEqual({
      avg: 60,
      low: 50,
      high: 70,
      days: 3,
    })
    expect(baselineOf([day(null)], "avg")).toBeUndefined()
  })

  it("colours a tone with the status tokens", () => {
    expect(toneColor("good")).toBe("var(--ok)")
    expect(toneColor("fair")).toBe("var(--warning)")
    expect(toneColor("poor")).toBe("var(--destructive)")
    expect(toneColor("none")).toBe("var(--faint)")
    // A toneless word is text: the faint mark token is too light for it.
    expect(toneText("none")).toBe("var(--faint-text)")
    expect(toneText("poor")).toBe("var(--destructive)")
    expect(toneSoft("poor")).toBe("var(--bad-soft)")
    expect(toneSoft("none")).toBe("var(--hover)")
  })

  it("opens the timeline with the metrics the stats and trends read", () => {
    const withTiles = recordViewOf(
      view({
        window: WINDOW,
        sections: [
          { stats: { items: [{ metric: { ref: STEPS } }, { property: "x" }] } },
          { trend: { items: [{ metric: { ref: PULSE } }] } },
        ],
      })
    )
    expect(viewTimelineSearch(bound, withTiles)?.metric).toBe(
      `${STEPS},${PULSE}`
    )
  })
})

describe("scaleBaseline", () => {
  const daily = { avg: 900, low: 300, high: 2400, days: 23 }
  const day = 86_400_000
  const week = { start: 0, end: 7 * day }

  it("compares a week of time in a state with seven average days", () => {
    expect(scaleBaseline(daily, "timeInState", week, true)).toEqual({
      avg: 6300,
      low: 2100,
      high: 16800,
      days: 23,
      span: 7,
    })
  })

  it("scales a sum and a time in a range, never an average", () => {
    expect(scaleBaseline(daily, "sum", week, true).span).toBe(7)
    expect(
      scaleBaseline(daily, { durationIn: [95, 114] }, week, true).span
    ).toBe(7)
    expect(scaleBaseline(daily, "avg", week, true)).toEqual({
      ...daily,
      span: 1,
    })
  })

  it("never scales a record's own window, an open one included", () => {
    expect(scaleBaseline(daily, "sum", { start: 0, end: 13 * day })).toEqual({
      ...daily,
      span: 1,
    })
  })

  it("keeps the daily figures for a window of a day or less", () => {
    expect(scaleBaseline(daily, "sum", { start: 0, end: day }, true)).toEqual({
      ...daily,
      span: 1,
    })
    expect(
      scaleBaseline(daily, "sum", { start: 0, end: 8 * 3_600_000 }).span
    ).toBe(1)
    expect(scaleBaseline(daily, "sum")).toEqual({ ...daily, span: 1 })
  })
})

describe("a table's tiles", () => {
  const RESULT = "example.com/lab/result"
  const LDL = "example.com/observations/metric/lab/ldl"
  const HDL = "example.com/observations/metric/lab/hdl"
  const at = (id: string, metric: string, when: string): SubstrateRecord => ({
    id,
    kind: RESULT,
    properties: { metric: { ref: metric }, at: when },
    labels: {},
    version: 1,
    createdAt: when,
    updatedAt: when,
  })
  const table = {
    kinds: [RESULT],
    first: 25,
    orderBy: "at:asc",
    filter: {
      properties: {
        report: { eq: "example.com/lab/report/march" },
        about: { exists: false },
      },
    },
  }

  it("reads the earlier results of the listed metrics, newest first, about the same subject", () => {
    expect(
      tileHistoryParams(table, [
        at("a", LDL, "2026-03-02T08:00:00Z"),
        at("b", HDL, "2026-03-02T07:30:00Z"),
        at("c", LDL, "2026-03-02T08:00:00Z"),
      ])
    ).toEqual({
      kinds: [RESULT],
      first: 100,
      orderBy: "at:desc",
      filter: {
        properties: {
          metric: { in: [HDL, LDL] },
          at: { lt: "2026-03-02T07:30:00.000Z" },
          about: { exists: false },
        },
      },
    })
  })

  it("reads nothing where no result names a metric and a time", () => {
    expect(tileHistoryParams(table, [])).toBeUndefined()
    expect(
      tileHistoryParams(table, [
        { ...at("a", LDL, "2026-03-02T08:00:00Z"), properties: {} },
      ])
    ).toBeUndefined()
  })

  it("says a change since the previous result with its relative part, and a percent's in points", () => {
    const then = new Date(2025, 9, 15, 9, 0).getTime()
    expect(changeSinceWords(SHIPPED_UNITS, 4.13, 3.9, then, "mmol/L")).toBe(
      "+0.23 mmol/L (+6%) since Oct 15, 2025"
    )
    expect(changeSinceWords(SHIPPED_UNITS, 3.5, 3.9, then, "mmol/L")).toBe(
      "-0.4 mmol/L (-10%) since Oct 15, 2025"
    )
    expect(changeSinceWords(SHIPPED_UNITS, 4.26, 5.26, then, "%")).toBe(
      "-1 point since Oct 15, 2025"
    )
    expect(changeSinceWords(SHIPPED_UNITS, 3.9, 3.9, then, "mmol/L")).toBe(
      "No change since Oct 15, 2025"
    )
  })
})

describe("summaries a chart draws where its line has no value", () => {
  const RING = "a.example.com/observations/source/ring"
  const WATCH = "a.example.com/observations/source/watch"
  const HRV = "a.example.com/observations/metric/health/hrv_rmssd"
  function obs(props: Record<string, unknown>): SubstrateRecord {
    return {
      id: String(Math.random()),
      kind: "a.example.com/observations/observation",
      properties: props,
      labels: {},
      version: 1,
      createdAt: "2026-10-11T07:00:00Z",
      updatedAt: "2026-10-11T07:00:00Z",
    }
  }
  function sourceRecord(path: string, rank?: number): SubstrateRecord {
    return {
      ...obs(rank ? { priorities: { [HRV]: rank } } : {}),
      id: path.slice(path.lastIndexOf("/") + 1),
      kind: path.slice(0, path.lastIndexOf("/")),
    }
  }
  const night = {
    at: "2026-10-10T23:00:00Z",
    endsAt: "2026-10-11T07:00:00Z",
    value: { value: "62", unit: "ms" },
    statistic: "vendor",
  }

  it("keeps the record's own source under prefer, and the sources' priorities otherwise", () => {
    const records = [
      obs({ ...night, source: { ref: WATCH } }),
      obs({ ...night, source: { ref: RING } }),
      // No span, no summary.
      obs({ at: night.at, value: night.value, source: { ref: RING } }),
    ]
    const included = {
      [WATCH]: sourceRecord(WATCH, 1),
      [RING]: sourceRecord(RING, 2),
    }
    const sources = (policy: "prefer" | "priority" | "only") =>
      chartSummaries({ records, included }, { source: RING }, policy, HRV).map(
        (s) => s.source
      )
    expect(sources("prefer")).toEqual([RING])
    // The watch ranks first for HRV, whatever source the record names.
    expect(sources("priority")).toEqual([WATCH])
    // The read under `only` holds the record's own source's alone.
    expect(sources("only")).toEqual([RING])
  })

  it("draws a lower-ranked source's summary over a span no better one covers", () => {
    const records = [
      obs({ ...night, source: { ref: WATCH } }),
      obs({
        ...night,
        at: "2026-10-11T07:00:00Z",
        endsAt: "2026-10-11T08:00:00Z",
        source: { ref: RING },
      }),
    ]
    const included = {
      [WATCH]: sourceRecord(WATCH, 1),
      [RING]: sourceRecord(RING),
    }
    expect(
      chartSummaries({ records, included }, {}, "priority", HRV).map(
        (s) => s.source
      )
    ).toEqual([WATCH, RING])
  })

  const at = (h: string) => `2026-10-11T${h}:00Z`
  const spans = (out: ReturnType<typeof chartSummaries>) =>
    out.map((s) => [
      s.source?.slice(s.source.lastIndexOf("/") + 1),
      new Date(s.start).toISOString().slice(11, 16),
      new Date(s.end).toISOString().slice(11, 16),
    ])

  it("draws a later source's summary around a better one inside it", () => {
    const records = [
      obs({
        ...night,
        at: at("01:00"),
        endsAt: at("07:00"),
        source: { ref: RING },
      }),
      obs({
        ...night,
        at: at("02:00"),
        endsAt: at("03:00"),
        source: { ref: WATCH },
      }),
    ]
    const included = {
      [WATCH]: sourceRecord(WATCH, 1),
      [RING]: sourceRecord(RING, 2),
    }
    const out = chartSummaries({ records, included }, {}, "priority", HRV)
    expect(spans(out)).toEqual([
      ["ring", "01:00", "02:00"],
      ["watch", "02:00", "03:00"],
      ["ring", "03:00", "07:00"],
    ])
    // Each piece still names the summary's own span.
    expect(out[2].span).toEqual({
      start: Date.parse(at("01:00")),
      end: Date.parse(at("07:00")),
    })
  })

  it("breaks a tie between sources as the server does, by their paths", () => {
    const A = "a.example.com/observations/source/a-band"
    const Z = "a.example.com/observations/source/z-band"
    const records = [
      obs({ ...night, source: { ref: Z } }),
      obs({ ...night, source: { ref: A } }),
    ]
    // Neither ranked, then both ranked first: one line either way.
    const unranked: Record<string, SubstrateRecord> = {}
    for (const included of [
      unranked,
      { [A]: sourceRecord(A, 1), [Z]: sourceRecord(Z, 1) },
    ]) {
      expect(
        chartSummaries({ records, included }, {}, "priority", HRV).map(
          (s) => s.source
        )
      ).toEqual([A])
    }
    // Under prefer every source but the record's own ties, whatever its
    // priorities: the server ranks by the order alone there.
    expect(
      chartSummaries(
        {
          records,
          included: { [A]: sourceRecord(A, 2), [Z]: sourceRecord(Z, 1) },
        },
        { source: RING },
        "prefer",
        HRV
      ).map((s) => s.source)
    ).toEqual([A])
  })

  it("converts a temperature difference without the offset", () => {
    // `delta` is the observation's own property, beside its value.
    const [kept] = chartSummaries(
      {
        records: [
          obs({
            ...night,
            value: { value: "1", unit: "Cel" },
            delta: true,
            source: { ref: RING },
          }),
        ],
      },
      {},
      "prefer",
      HRV
    )
    expect(kept.delta).toBe(true)
    expect(summaryValueIn(kept, "degF", SHIPPED_UNITS)).toBeCloseTo(1.8)
  })

  it("keeps a bound a bound, never a value a stroke draws", () => {
    const [kept] = chartSummaries(
      {
        records: [
          obs({
            ...night,
            value: { value: "0.5", unit: "ms", comparator: "<" },
            source: { ref: RING },
          }),
        ],
      },
      {},
      "prefer",
      HRV
    )
    expect(kept.comparator).toBe("<")
    expect(summaryValueIn(kept, "ms", SHIPPED_UNITS)).toBeUndefined()
  })

  it("ranks by priorities under prefer and only where the record names no source", () => {
    const A = "a.example.com/observations/source/a-band"
    const Z = "a.example.com/observations/source/z-band"
    const records = [
      obs({ ...night, source: { ref: A } }),
      obs({ ...night, source: { ref: Z } }),
    ]
    const included = { [A]: sourceRecord(A, 2), [Z]: sourceRecord(Z, 1) }
    for (const policy of ["prefer", "only"] as const) {
      expect(
        chartSummaries({ records, included }, {}, policy, HRV).map(
          (s) => s.source
        )
      ).toEqual([Z])
    }
  })

  it("resumes, after a better source, the summary of the same source that started last", () => {
    const records = [
      obs({
        ...night,
        at: at("00:00"),
        endsAt: at("10:00"),
        value: { value: "50", unit: "ms" },
        source: { ref: RING },
      }),
      obs({
        ...night,
        at: at("02:00"),
        endsAt: at("08:00"),
        value: { value: "70", unit: "ms" },
        source: { ref: RING },
      }),
      obs({
        ...night,
        at: at("04:00"),
        endsAt: at("06:00"),
        value: { value: "60", unit: "ms" },
        source: { ref: WATCH },
      }),
    ]
    const included = {
      [WATCH]: sourceRecord(WATCH, 1),
      [RING]: sourceRecord(RING, 2),
    }
    const out = chartSummaries({ records, included }, {}, "priority", HRV)
    expect(
      out.map((s) => [new Date(s.start).toISOString().slice(11, 16), s.value])
    ).toEqual([
      ["00:00", "50"],
      ["02:00", "70"],
      ["04:00", "60"],
      ["06:00", "70"],
      ["08:00", "50"],
    ])
  })

  it("cuts a thousand overlapping summaries into a bounded number of pieces", () => {
    // 500 long summaries from the ring, each interrupted by an hour of the
    // watch's, ranked first.
    const base = Date.parse("2026-01-01T00:00:00Z")
    const h = 3_600_000
    const records = [
      ...Array.from({ length: 500 }, (_, i) =>
        obs({
          ...night,
          at: new Date(base + i * h).toISOString(),
          endsAt: new Date(base + (i + 500) * h).toISOString(),
          source: { ref: RING },
        })
      ),
      ...Array.from({ length: 500 }, (_, i) =>
        obs({
          ...night,
          at: new Date(base + (2 * i + 1) * h).toISOString(),
          endsAt: new Date(base + (2 * i + 1.5) * h).toISOString(),
          source: { ref: WATCH },
        })
      ),
    ]
    const included = {
      [WATCH]: sourceRecord(WATCH, 1),
      [RING]: sourceRecord(RING, 2),
    }
    const out = chartSummaries({ records, included }, {}, "priority", HRV)
    // One piece per cut at most, for one statistic.
    expect(out.length).toBeLessThanOrEqual(4 * 1000)
    const window: TimeRange = { start: base, end: base + 1000 * h }
    const buckets = summaryBuckets(window, out)
    const { lines } = summarySeries(out, buckets, (s) => Number(s.value))
    expect(lines).toHaveLength(2)
  })

  it("draws a summary that began before a zoomed window from the window's start", () => {
    const [summary] = chartSummaries(
      {
        records: [
          obs({
            ...night,
            at: at("00:00"),
            endsAt: at("07:00"),
            source: { ref: RING },
          }),
        ],
      },
      {},
      "prefer",
      HRV
    )
    // Zoomed into 02:00 to 03:00 of the night.
    const zoomed: TimeRange = {
      start: Date.parse(at("02:00")),
      end: Date.parse(at("03:00")),
    }
    const buckets = summaryBuckets(zoomed, [summary])
    const {
      lines: [line],
    } = summarySeries([summary], buckets, (s) => Number(s.value))
    expect(line.points.map((p) => p.value)).toEqual([62])
    // Its words keep the summary's own span.
    expect(line.held[0]?.span.start).toBe(Date.parse(at("00:00")))
  })

  it("draws at most a few lines from a thousand sources, and counts the rest", () => {
    const base = Date.parse("2026-01-01T00:00:00Z")
    const h = 3_600_000
    const records = Array.from({ length: 1000 }, (_, i) =>
      obs({
        ...night,
        at: new Date(base + i * h).toISOString(),
        endsAt: new Date(base + (i + 1) * h).toISOString(),
        source: { ref: `a.example.com/observations/source/s${i}` },
      })
    )
    const out = chartSummaries({ records }, {}, "priority", HRV)
    const window: TimeRange = { start: base, end: base + 1000 * h }
    const buckets = summaryBuckets(window, out)
    const { lines, omitted } = summarySeries(out, buckets, (s) =>
      Number(s.value)
    )
    expect(lines).toHaveLength(MAX_SUMMARY_LINES)
    expect(omitted).toBe(1000 - MAX_SUMMARY_LINES)
    expect(lines.reduce((n, l) => n + l.points.length, 0)).toBeLessThanOrEqual(
      MAX_SUMMARY_LINES * buckets.length
    )
  })

  it("holds each summary level across exactly its span, with nothing across a gap", () => {
    const window: TimeRange = {
      start: Date.parse("2026-10-10T21:30:00Z"),
      end: Date.parse("2026-10-11T00:30:00Z"),
    }
    const summaries = chartSummaries(
      {
        records: [
          obs({
            ...night,
            at: "2026-10-10T22:00:00Z",
            endsAt: "2026-10-10T22:45:00Z",
            value: { value: "50", unit: "ms" },
            source: { ref: RING },
          }),
          obs({
            ...night,
            at: "2026-10-10T23:15:00Z",
            endsAt: "2026-10-11T00:00:00Z",
            value: { value: "70", unit: "ms" },
            source: { ref: RING },
          }),
        ],
      },
      {},
      "prefer",
      HRV
    )
    const buckets = summaryBuckets(window, summaries)
    expect(buckets.map((b) => new Date(b.start).toISOString())).toEqual([
      "2026-10-10T21:30:00.000Z",
      "2026-10-10T22:00:00.000Z",
      "2026-10-10T22:45:00.000Z",
      "2026-10-10T23:15:00.000Z",
      "2026-10-11T00:00:00.000Z",
    ])
    const {
      lines: [line],
    } = summarySeries(summaries, buckets, (s) => Number(s.value))
    expect(line.points.map((p) => p.value)).toEqual([null, 50, null, 70, null])
    expect(line.statistic).toBe("vendor")
  })

  it("follows the read's pages to its budget, and says where more follow", async () => {
    const page = (n: number, cursor?: string) => ({
      records: [obs({ ...night, n })],
      head: 1,
      generation: "g",
      ...(cursor ? { cursor } : {}),
    })
    const asked: (string | undefined)[] = []
    const two = await fetchChartSummaries({}, (p) => {
      asked.push(p.after)
      return Promise.resolve(p.after ? page(2) : page(1, "c1"))
    })
    expect(asked).toEqual([undefined, "c1"])
    expect(two.records).toHaveLength(2)
    expect(two.truncated).toBe(false)
    const endless = await fetchChartSummaries({}, () =>
      Promise.resolve(page(0, "more"))
    )
    expect(endless.records).toHaveLength(CHART_SUMMARIES_PAGES)
    expect(endless.truncated).toBe(true)
  })
})

describe("tableIdentityColumn and viaShownBy", () => {
  const kindWith = (
    identity: string,
    definition: Record<string, unknown>
  ): KindInfo => {
    const [authority, pkg, name] = identity.split("/")
    return {
      identity,
      name,
      authority,
      package: pkg,
      version: 1,
      source: "installed",
      description: "",
      definition,
    }
  }

  const FLIGHT = kindWith("example.com/trips/flight", {
    displayTemplate: "{name}",
    properties: {
      name: { type: "string" },
      optionRole: { type: "enum", values: ["primary", "backup"] },
      bookingStatus: { type: "string" },
    },
  })

  const MULTI = kindWith("example.com/trips/segment", {
    displayTemplate: "{flightNumber}: {name}",
    properties: {
      flightNumber: { type: "string" },
      name: { type: "string" },
      carrier: { type: "string" },
    },
  })

  const RESULT = kindWith("example.com/lab/result", {
    traits: [`${OBSERVED_TRAIT}(single)`],
    properties: {
      metric: { type: "reference" },
      value: { type: "quantity" },
      specimen: { type: "string" },
    },
  })

  it("picks title, the template property, or an identity/handle string column", () => {
    expect(
      tableIdentityColumn(
        ["name", "optionRole", "bookingStatus"],
        FLIGHT,
        propSpecsByName(FLIGHT)
      )
    ).toBe("name")

    expect(
      tableIdentityColumn(["title", "name"], FLIGHT, propSpecsByName(FLIGHT))
    ).toBe("title")

    // Multi-slot template prefers the identity-named property among template parts.
    expect(
      tableIdentityColumn(
        ["carrier", "flightNumber", "name"],
        MULTI,
        propSpecsByName(MULTI)
      )
    ).toBe("name")

    // Non-identity string column (specimen) and observed trait columns are not identity columns.
    expect(
      tableIdentityColumn(
        ["metric", "value", "specimen"],
        RESULT,
        propSpecsByName(RESULT)
      )
    ).toBeUndefined()

    // Falls back to handle fields when no template or identity name is listed.
    const HANDLED = kindWith("example.com/app/item", {
      properties: {
        code: { type: "string" },
        notes: { type: "string" },
      },
    })
    expect(
      tableIdentityColumn(["notes", "code"], HANDLED, propSpecsByName(HANDLED))
    ).toBe("code")
  })

  it("collects incoming via slots shown by list-mode related and table blocks for installed kinds", () => {
    const viewWith = (
      id: string,
      name: string | undefined,
      sections: unknown[]
    ) =>
      recordViewOf({
        id,
        kind: RECORD_VIEW_KIND,
        properties: { ...(name ? { name } : {}), sections },
        labels: {},
        version: 1,
        createdAt: "",
        updatedAt: "",
      })

    const v1 = viewWith("v1", "Trip overview", [
      {
        table: {
          kind: { ref: `substrate.reamde.dev/core/kind/${FLIGHT.identity}` },
          via: "trip",
        },
      },
      {
        related: {
          kind: { ref: `substrate.reamde.dev/core/kind/${MULTI.identity}` },
          via: "trip",
          show: "list",
        },
      },
      {
        related: {
          kind: { ref: `substrate.reamde.dev/core/kind/${RESULT.identity}` },
          via: "trip",
          show: "count",
        },
      },
      {
        table: {
          kind: "substrate.reamde.dev/core/kind/example.com/trips/missing",
          via: "trip",
        },
      },
      {
        table: {
          kind: { ref: `substrate.reamde.dev/core/kind/${MULTI.identity}` },
          via: "parent",
          chart: true,
        },
      },
    ])

    expect(viaShownBy([v1], [FLIGHT, MULTI, RESULT])).toEqual({
      slots: [
        { kind: FLIGHT.identity, property: "trip" },
        { kind: MULTI.identity, property: "trip" },
      ],
      where: "Trip overview",
    })

    const unnamed = viewWith("v2", undefined, [
      {
        table: {
          kind: { ref: `substrate.reamde.dev/core/kind/${FLIGHT.identity}` },
          via: "trip",
        },
      },
    ])
    expect(viaShownBy([unnamed], [FLIGHT])).toEqual({
      slots: [{ kind: FLIGHT.identity, property: "trip" }],
      where: "the view above",
    })

    expect(viaShownBy([], [FLIGHT])).toBeUndefined()
  })
})
