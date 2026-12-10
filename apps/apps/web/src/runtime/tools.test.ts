import { SubstrateClient } from "@substrate/client"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
// eslint-disable-next-line no-restricted-imports -- apps-web does not depend on @substrate/testing, and adding it would change the lockfile
import { FakeSubstrate } from "../../../../kit/web/testing/src/index"
import { KIND_KIND } from "./declarations"
import { createToolProvider, toolActivity, type ToolEvent } from "./tools"

const BOOK = "~/scratch/book"
const SHELF = "~/scratch/shelf"

let fake: FakeSubstrate
let client: SubstrateClient

function declare(
  kind: string,
  properties: Record<string, unknown>,
  purpose?: string
) {
  fake.seed(KIND_KIND, kind, { properties, ...(purpose ? { purpose } : {}) })
}

function lastRecordsQuery() {
  const r = fake.requests.filter((q) => q.path === "/api/v1/records").at(-1)
  if (!r) throw new Error("no records read")
  return {
    filter: JSON.parse(r.query.get("filter") ?? "{}"),
    first: r.query.get("first"),
    orderBy: r.query.get("orderBy"),
    expand: r.query.get("expand"),
    count: r.query.get("count"),
  }
}

/** The next records read answers this page, as the server would. */
function answerList(page: Record<string, unknown>) {
  fake.fail({ method: "GET", path: /^\/api\/v1\/records$/ }, 200, page)
}

beforeEach(() => {
  fake = new FakeSubstrate()
  vi.stubGlobal("fetch", fake.fetch)
  // A fresh client per test: declarations are kept per client.
  client = new SubstrateClient(fake.origin, "tok")
  declare(BOOK, {
    name: { type: "string", required: true },
    notes: { type: "text" },
    pages: { type: "int" },
    rating: { type: "float" },
    owned: { type: "bool" },
    status: { type: "enum", values: ["reading", "done", "later"] },
    shelf: { type: "reference", kind: SHELF },
    tags: { type: "reference", kind: SHELF, repeated: true },
  })
  declare(SHELF, { name: { type: "string" } })
})
afterEach(() => {
  vi.unstubAllGlobals()
})

const shelfRecord = {
  id: "s1",
  kind: SHELF,
  properties: { name: "Fiction", title: "Fiction" },
  version: 1,
  createdAt: "2026-11-01T10:00:00Z",
  updatedAt: "2026-11-01T10:00:00Z",
}
const bookRecord = {
  id: "b1",
  kind: BOOK,
  properties: {
    name: "Piranesi",
    title: "Piranesi",
    pages: 272,
    status: "done",
    shelf: { ref: `${SHELF}/s1` },
  },
  version: 3,
  createdAt: "2026-11-01T10:00:00Z",
  updatedAt: "2026-11-02T10:00:00Z",
}

describe("list_records", () => {
  it("asks for the kind, 100 rows and the count, and answers flat rows", async () => {
    const tools = createToolProvider(client)
    answerList({ records: [bookRecord], count: 7, head: 9, generation: "g1" })
    const out = await tools.list_records({ kind: BOOK })
    expect(lastRecordsQuery()).toEqual({
      filter: { kinds: [BOOK] },
      first: "100",
      orderBy: null,
      expand: null,
      count: "1",
    })
    expect(out).toEqual({
      rows: [
        {
          id: "b1",
          kind: BOOK,
          ref: `${BOOK}/b1`,
          title: "Piranesi",
          version: 3,
          createdAt: "2026-11-01T10:00:00Z",
          updatedAt: "2026-11-02T10:00:00Z",
          name: "Piranesi",
          pages: 272,
          status: "done",
          shelf: { ref: `${SHELF}/s1` },
        },
      ],
      count: 7,
    })
  })

  it("maps every where condition onto the filter grammar", async () => {
    const tools = createToolProvider(client)
    answerList({ records: [] })
    await tools.list_records({
      kind: BOOK,
      where: {
        status: "done",
        name: { prefix: "Pi" },
        notes: { match: "tide*" },
        tags: { contains: `${SHELF}/s1` },
        pages: { gte: 100, lt: "400" },
        rating: { gt: 3, lte: 5 },
        title: { eq: "Piranesi" },
        owned: "true",
        shelf: { exists: true },
      },
    })
    expect(lastRecordsQuery().filter).toEqual({
      kinds: [BOOK],
      properties: {
        status: { eq: "done" },
        name: { prefix: "Pi" },
        notes: { match: "tide*" },
        tags: { contains: `${SHELF}/s1` },
        pages: { gte: 100, lt: 400 },
        rating: { gt: 3, lte: 5 },
        title: { eq: "Piranesi" },
        owned: { eq: true },
        shelf: { exists: true },
      },
    })
  })

  it("takes in as a list, a bare list as in, and a reference as a row, {ref} or path", async () => {
    const tools = createToolProvider(client)
    const shelfRow = { id: "s1", kind: SHELF, ref: `${SHELF}/s1`, title: "F" }
    answerList({ records: [] })
    await tools.list_records({
      kind: BOOK,
      where: {
        status: ["done", "later"],
        pages: { in: ["100", 200] },
        shelf: shelfRow,
        tags: { in: [{ ref: `${SHELF}/s2` }, `${SHELF}/s3`] },
      },
    })
    expect(lastRecordsQuery().filter.properties).toEqual({
      status: { in: ["done", "later"] },
      pages: { in: [100, 200] },
      shelf: { eq: `${SHELF}/s1` },
      tags: { in: [`${SHELF}/s2`, `${SHELF}/s3`] },
    })
  })

  it("drops an entry nobody has set, so an empty filter shows everything", async () => {
    const tools = createToolProvider(client)
    answerList({ records: [] })
    await tools.list_records({
      kind: BOOK,
      where: {
        status: null,
        name: "",
        tags: [],
        pages: { in: [] },
        notes: { match: "" },
        rating: { gt: null, lt: "" },
      },
      search: "  ",
      orderBy: "",
      expand: [],
    })
    expect(lastRecordsQuery()).toMatchObject({
      filter: { kinds: [BOOK] },
      orderBy: null,
      expand: null,
    })
  })

  it("sends search, orderBy, first and expand", async () => {
    const tools = createToolProvider(client)
    answerList({ records: [] })
    await tools.list_records({
      kind: BOOK,
      search: "tides",
      orderBy: ["status", "pages:desc", { property: "title", desc: true }],
      first: 20,
      expand: "shelf",
    })
    expect(lastRecordsQuery()).toEqual({
      filter: { kinds: [BOOK], search: "tides" },
      first: "20",
      orderBy: "status,pages:desc,title:desc",
      expand: "shelf",
      count: "1",
    })
    answerList({ records: [] })
    await tools.list_records({ kind: BOOK, first: 5000, orderBy: "rating" })
    expect(lastRecordsQuery()).toMatchObject({
      first: "500",
      orderBy: "rating",
    })
  })

  it("answers an expanded reference as its record's row, and any other as {ref}", async () => {
    const tools = createToolProvider(client)
    const second = {
      ...bookRecord,
      id: "b2",
      properties: { name: "Gone", shelf: { ref: `${SHELF}/missing` } },
    }
    answerList({
      records: [bookRecord, second],
      included: { [`${SHELF}/s1`]: shelfRecord },
      count: 2,
    })
    const out = (await tools.list_records({
      kind: BOOK,
      expand: ["shelf"],
    })) as { rows: Record<string, unknown>[] }
    expect(lastRecordsQuery().expand).toBe("shelf")
    expect(out.rows[0].shelf).toEqual({
      id: "s1",
      kind: SHELF,
      ref: `${SHELF}/s1`,
      title: "Fiction",
      version: 1,
      createdAt: "2026-11-01T10:00:00Z",
      updatedAt: "2026-11-01T10:00:00Z",
      name: "Fiction",
    })
    expect(out.rows[1].shelf).toEqual({ ref: `${SHELF}/missing` })
  })

  it("counts the rows it got when the server gives no count", async () => {
    const tools = createToolProvider(client)
    answerList({ records: [bookRecord] })
    expect(await tools.list_records({ kind: BOOK })).toMatchObject({
      count: 1,
    })
  })

  it("refuses a property the kind does not declare, after reading the declaration again", async () => {
    const tools = createToolProvider(client)
    await expect(
      tools.list_records({ kind: BOOK, where: { colour: "red" } })
    ).rejects.toThrow(/declares no property colour\. It has .*name.*pages/)
    await expect(
      tools.list_records({ kind: BOOK, orderBy: "colour:desc" })
    ).rejects.toThrow(/declares no property colour/)
    // The first call reads the declaration and reads it again; the second
    // reads it again once more.
    const declarationReads = fake.requests.filter((r) =>
      r.path.startsWith("/api/v1/substrate.reamde.dev/core/kind/")
    )
    expect(declarationReads.length).toBe(3)
    expect(fake.requests.some((r) => r.path === "/api/v1/records")).toBe(false)
  })

  it("finds a property the builder added since the declaration was kept", async () => {
    const tools = createToolProvider(client)
    answerList({ records: [] })
    await tools.list_records({ kind: BOOK })
    declare(BOOK, { name: { type: "string" }, colour: { type: "string" } })
    answerList({ records: [] })
    await tools.list_records({ kind: BOOK, where: { colour: "red" } })
    expect(lastRecordsQuery().filter.properties).toEqual({
      colour: { eq: "red" },
    })
  })

  it("refuses a malformed condition before sending it", async () => {
    const tools = createToolProvider(client)
    await expect(
      tools.list_records({ kind: BOOK, where: { pages: { gt: "lots" } } })
    ).rejects.toThrow('pages takes a number, not "lots".')
    await expect(
      tools.list_records({ kind: BOOK, where: { pages: { above: 3 } } })
    ).rejects.toThrow(/above is not an operator/)
    await expect(
      tools.list_records({ kind: BOOK, orderBy: "pages:sideways" })
    ).rejects.toThrow(/orderBy/)
    expect(fake.requests.some((r) => r.path === "/api/v1/records")).toBe(false)
  })

  it("rejects with the server's own words", async () => {
    const tools = createToolProvider(client)
    fake.fail({ method: "GET", path: /^\/api\/v1\/records$/ }, 422, {
      error: {
        code: "validation",
        message:
          'substrate: validation failed: expand: "name" is not a reference property of the kinds this list admits; expandable: shelf',
      },
    })
    await expect(
      tools.list_records({ kind: BOOK, expand: "name" })
    ).rejects.toThrow(
      'substrate: validation failed: expand: "name" is not a reference property of the kinds this list admits; expandable: shelf'
    )
  })
})

describe("list_records, for a dashboard", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"] })
    vi.setSystemTime(new Date(2026, 10, 22, 12))
    declare(BOOK, {
      name: { type: "string", required: true },
      finished: { type: "date" },
      price: { type: "money" },
      cost: { type: "decimal" },
      weight: { type: "quantity" },
      read: { type: "duration" },
    })
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it("turns a range into a filter on the property that dates a record, and says the days it meant", async () => {
    const tools = createToolProvider(client)
    const out = (await tools.list_records({
      kind: BOOK,
      date: "finished",
      range: "30d",
      where: { name: "Piranesi" },
    })) as { from: string; to: string }
    expect(lastRecordsQuery().filter.properties).toEqual({
      name: { eq: "Piranesi" },
      finished: { gte: "2026-10-24", lte: "2026-11-22" },
    })
    expect(out.from).toBe("2026-10-24")
    expect(out.to).toBe("2026-11-22")

    await tools.list_records({
      kind: BOOK,
      date: "finished",
      range: "30d",
      period: "previous",
    })
    expect(lastRecordsQuery().filter.properties).toEqual({
      finished: { gte: "2026-09-24", lte: "2026-10-23" },
    })
  })

  it("reads everything for all, and for a filter nobody set", async () => {
    const tools = createToolProvider(client)
    for (const range of ["all", "", null]) {
      const out = await tools.list_records({
        kind: BOOK,
        date: "finished",
        range,
      })
      expect(lastRecordsQuery().filter).toEqual({ kinds: [BOOK] })
      expect(out).not.toHaveProperty("from")
    }
  })

  it("refuses a range with no date, a date that is none, and a where on the same property", async () => {
    const tools = createToolProvider(client)
    const before = fake.requests.length
    await expect(
      tools.list_records({ kind: BOOK, range: "30d" })
    ).rejects.toThrow(/needs date/)
    await expect(
      tools.list_records({ kind: BOOK, range: "30d", date: "name" })
    ).rejects.toThrow(/name is string/)
    await expect(
      tools.list_records({
        kind: BOOK,
        range: "30d",
        date: "finished",
        where: { finished: { gte: "2026-01-01" } },
      })
    ).rejects.toThrow(/both filter finished/)
    await expect(
      tools.list_records({ kind: BOOK, range: "soon", date: "finished" })
    ).rejects.toThrow(/range takes/)
    expect(
      fake.requests.filter((q) => q.path === "/api/v1/records").length
    ).toBe(0)
    expect(fake.requests.length).toBeGreaterThanOrEqual(before)
  })

  it("reads a longer first page by page, from where the last ended", async () => {
    const page = (n: number, from: number) =>
      Array.from({ length: n }, (_, i) => ({
        ...bookRecord,
        id: `b${from + i}`,
      }))
    answerList({ records: page(500, 0), cursor: "after-500", count: 730 })
    answerList({ records: page(230, 500) })
    const tools = createToolProvider(client)
    const out = (await tools.list_records({ kind: BOOK, first: 5000 })) as {
      rows: { id: string }[]
      count: number
    }
    expect(out.rows).toHaveLength(730)
    expect(out.rows.at(-1)?.id).toBe("b729")
    expect(out.count).toBe(730)
    const reads = fake.requests.filter((q) => q.path === "/api/v1/records")
    expect(reads.map((r) => r.query.get("first"))).toEqual(["500", "500"])
    expect(reads.map((r) => r.query.get("after"))).toEqual([null, "after-500"])
    expect(reads.map((r) => r.query.get("count"))).toEqual(["1", null])
  })

  it("stops at first, and caps it at 5000", async () => {
    answerList({ records: [bookRecord], cursor: "more" })
    const tools = createToolProvider(client)
    const out = (await tools.list_records({ kind: BOOK, first: 1 })) as {
      rows: unknown[]
    }
    expect(out.rows).toHaveLength(1)
    expect(lastRecordsQuery().first).toBe("1")
    await tools.list_records({ kind: BOOK, first: 90000 })
    expect(lastRecordsQuery().first).toBe("500")
  })

  it("writes a decimal as its digits, whatever a program computed", async () => {
    const tools = createToolProvider(client)
    fake.fail({ method: "POST", path: /^\/api\/v1\/records$/ }, 201, {
      ...bookRecord,
      id: "new",
    })
    await tools.create_record({
      kind: BOOK,
      properties: { name: "Piranesi", cost: 12.5 },
    })
    const sent = fake.requests.filter((q) => q.method === "POST").at(-1)
    expect((sent?.body as { properties: unknown }).properties).toEqual({
      name: "Piranesi",
      cost: "12.5",
    })
    await tools.list_records({ kind: BOOK, where: { cost: { gte: 10 } } })
    expect(lastRecordsQuery().filter.properties).toEqual({
      cost: { gte: "10" },
    })
  })

  it("adds a plain number beside a decimal, money, quantity and duration", async () => {
    answerList({
      records: [
        {
          ...bookRecord,
          properties: {
            name: "Piranesi",
            price: { amount: 1999, currency: "EUR" },
            cost: "12.50",
            weight: { value: "0.4", unit: "kg" },
            read: "PT7H30M",
          },
        },
        {
          ...bookRecord,
          id: "b2",
          properties: {
            name: "Stoner",
            price: { amount: 1200, currency: "JPY" },
            read: "P1DT30S",
          },
        },
      ],
    })
    const tools = createToolProvider(client)
    const out = (await tools.list_records({ kind: BOOK })) as {
      rows: Record<string, unknown>[]
    }
    expect(out.rows[0]).toMatchObject({
      price: { amount: 1999, currency: "EUR" },
      priceNumber: 19.99,
      cost: "12.50",
      costNumber: 12.5,
      weightNumber: 0.4,
      read: "PT7H30M",
      readNumber: 27000,
    })
    expect(out.rows[1]).toMatchObject({ priceNumber: 1200, readNumber: 86430 })
    expect(out.rows[1]).not.toHaveProperty("costNumber")
    expect(out.rows[1]).not.toHaveProperty("weightNumber")
  })
})

describe("the kind guard", () => {
  it("refuses an internal kind and an undeclared one before sending anything", async () => {
    declare("~/apps/app", { name: { type: "string" } }, "internal")
    const tools = createToolProvider(client)
    for (const tool of [
      "list_records",
      "get_record",
      "create_record",
      "update_record",
      "delete_record",
    ]) {
      await expect(
        tools[tool]({ kind: "~/apps/app", id: "a1", properties: {} })
      ).rejects.toThrow(
        "~/apps/app is internal to the substrate, and a built app never reads or writes it."
      )
      await expect(
        tools[tool]({ kind: "~/nope/thing", id: "a1", properties: {} })
      ).rejects.toThrow("~/nope/thing is not a kind this repository declares.")
    }
    expect(
      fake.requests.filter((r) => !r.path.includes("/core/kind/"))
    ).toEqual([])
  })

  it("leaves an expanded record of an internal kind behind, as {ref}", async () => {
    const THREAD = "substrate.reamde.dev/llm/thread"
    declare(THREAD, { subject: { type: "string" } }, "internal")
    answerList({
      records: [
        {
          ...bookRecord,
          properties: {
            ...bookRecord.properties,
            thread: { ref: `${THREAD}/t1` },
          },
        },
      ],
      included: {
        [`${SHELF}/s1`]: shelfRecord,
        [`${THREAD}/t1`]: {
          id: "t1",
          kind: THREAD,
          properties: { subject: "private" },
          version: 1,
        },
      },
    })
    const tools = createToolProvider(client)
    const list = (await tools.list_records({
      kind: BOOK,
      expand: ["shelf", "thread"],
    })) as { rows: Record<string, unknown>[] }
    expect(list.rows[0].shelf).toMatchObject({ id: "s1", name: "Fiction" })
    expect(list.rows[0].thread).toEqual({ ref: `${THREAD}/t1` })
  })

  it("refuses a kind not named in full", async () => {
    const tools = createToolProvider(client)
    await expect(tools.list_records({ kind: "book" })).rejects.toThrow(
      "book is not a kind named in full"
    )
    await expect(tools.list_records({})).rejects.toThrow(
      "list_records needs a kind"
    )
    expect(fake.requests).toEqual([])
  })

  it("keeps a declaration for the client's life, and reads a missing one again", async () => {
    const tools = createToolProvider(client)
    await expect(tools.list_records({ kind: "~/later/thing" })).rejects.toThrow(
      /not a kind this repository declares/
    )
    declare("~/later/thing", { name: { type: "string" } })
    answerList({ records: [] })
    await tools.list_records({ kind: "~/later/thing" })
    answerList({ records: [] })
    await createToolProvider(client).list_records({ kind: "~/later/thing" })
    const reads = fake.requests.filter((r) =>
      r.path.endsWith("/core/kind/~%2Flater%2Fthing")
    )
    expect(reads.length).toBe(2)
  })
})

describe("aggregate_records", () => {
  const EXPENSE = "~/scratch/expense"
  const OBS = "substrate.reamde.dev/observations/observation"

  it("queries server-side property rollups, normalizes numeric values, and records the cursor", async () => {
    fake.seed(KIND_KIND, EXPENSE, {
      properties: {
        amount: { type: "decimal" },
        category: { type: "string" },
        spentAt: { type: "datetime" },
      },
    })
    let seenUrl: URL | undefined
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const req = input instanceof Request ? input : new Request(input, init)
        const url = new URL(req.url)
        if (
          url.pathname === "/api/v1/records" &&
          url.searchParams.has("aggregate")
        ) {
          seenUrl = url
          return new Response(
            JSON.stringify({
              unit: "EUR",
              rows: [
                {
                  start: "2026-10-01T00:00:00Z",
                  end: "2026-11-01T00:00:00Z",
                  count: 2,
                  group: { properties: { category: "food" } },
                  values: [
                    { reducer: "sum", value: "42.50" },
                    { reducer: "avg", value: null },
                    { reducer: "count", value: "2" },
                  ],
                },
              ],
              head: { changelog: 91, generation: "gen-1" },
            }),
            { status: 200, headers: { "content-type": "application/json" } }
          )
        }
        return fake.fetch(input, init)
      }
    )

    const tools = createToolProvider(client)
    const events: unknown[] = []
    toolActivity(tools)!.subscribe((e) => events.push(e))
    const result = (await tools.aggregate_records({
      kind: EXPENSE,
      property: "amount",
      anchor: "spentAt",
      groupBy: ["category"],
      reducers: ["sum", "avg", "count"],
      bucket: "month",
      timezone: "UTC",
      where: { category: "food" },
      range: "30d",
    })) as { rows: Record<string, unknown>[]; unit?: string; from?: string }

    expect(seenUrl).toBeDefined()
    const agg = JSON.parse(seenUrl!.searchParams.get("aggregate")!) as Record<
      string,
      unknown
    >
    const filter = JSON.parse(seenUrl!.searchParams.get("filter")!) as Record<
      string,
      unknown
    >
    expect(agg).toMatchObject({
      property: { name: "amount", anchor: "spentAt", groupBy: ["category"] },
      reducers: ["sum", "avg", "count"],
      bucket: { calendar: "month", timezone: "UTC" },
    })
    expect((agg.range as { gte: string; lt: string }).gte).toMatch(
      /^\d{4}-\d{2}-\d{2}T00:00:00/
    )
    expect(filter).toEqual({
      kinds: [EXPENSE],
      properties: { category: { eq: "food" } },
    })
    expect(result.unit).toBe("EUR")
    expect(result.from).toMatch(/^\d{4}-\d{2}-\d{2}$/)
    expect(result.rows).toEqual([
      {
        start: "2026-10-01T00:00:00Z",
        end: "2026-11-01T00:00:00Z",
        date: "2026-10-01",
        count: 2,
        category: "food",
        sum: 42.5,
        avg: null,
      },
    ])
    expect(events).toEqual([
      {
        type: "read",
        kinds: [EXPENSE],
        cursor: { seq: 91, generation: "gen-1" },
      },
    ])
  })

  it("expands short metric names and groups by stream keys", async () => {
    fake.seed(KIND_KIND, OBS, {
      properties: { recordedAt: { type: "datetime" } },
    })
    let seenUrl: URL | undefined
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const req = input instanceof Request ? input : new Request(input, init)
        const url = new URL(req.url)
        if (
          url.pathname === "/api/v1/records" &&
          url.searchParams.has("aggregate")
        ) {
          seenUrl = url
          return new Response(
            JSON.stringify({
              unit: "bpm",
              rows: [
                {
                  start: "2026-10-10T00:00:00Z",
                  end: "2026-10-11T00:00:00Z",
                  count: 14,
                  group: {
                    source: "providers.substrate.reamde.dev/whoop/account/1",
                  },
                  values: [{ reducer: { percentile: 0.95 }, value: "74" }],
                },
              ],
            }),
            { status: 200, headers: { "content-type": "application/json" } }
          )
        }
        return fake.fetch(input, init)
      }
    )

    const tools = createToolProvider(client)
    const result = (await tools.aggregate_records({
      metric: "health/heart_rate",
      reducers: [{ percentile: 0.95 }],
      bucket: "day",
      timezone: "UTC",
      groupBy: ["source"],
      where: { channel: "resting" },
      range: "7d",
    })) as { rows: Record<string, unknown>[]; unit?: string }

    const agg = JSON.parse(seenUrl!.searchParams.get("aggregate")!) as Record<
      string,
      unknown
    >
    const filter = JSON.parse(seenUrl!.searchParams.get("filter")!) as Record<
      string,
      unknown
    >
    expect(agg).toMatchObject({
      metric: {
        ref: "substrate.reamde.dev/observations/metric/health/heart_rate",
      },
      groupBy: ["source"],
      reducers: [{ percentile: 0.95 }],
      bucket: { calendar: "day", timezone: "UTC" },
    })
    expect(filter).toEqual({ properties: { channel: { eq: "resting" } } })
    expect(result.unit).toBe("bpm")
    expect(result.rows[0]).toMatchObject({
      date: "2026-10-10",
      count: 14,
      source: "providers.substrate.reamde.dev/whoop/account/1",
      p95: 74,
    })
  })

  it('short-circuits "all" + "previous" without calling the server, and enforces declaration guards', async () => {
    fake.seed(KIND_KIND, EXPENSE, {
      properties: { amount: { type: "decimal" } },
    })
    const tools = createToolProvider(client)
    const empty = await tools.aggregate_records({
      kind: EXPENSE,
      property: "amount",
      range: "all",
      period: "previous",
    })
    expect(empty).toEqual({ rows: [] })
    expect(
      fake.requests.filter((r) => r.path === "/api/v1/records")
    ).toHaveLength(0)

    await expect(tools.aggregate_records({ kind: EXPENSE })).rejects.toThrow(
      /needs property.*or metric/
    )
    await expect(
      tools.aggregate_records({
        kind: EXPENSE,
        property: "amount",
        metric: "health/heart_rate",
      })
    ).rejects.toThrow(/not both/)
    await expect(
      tools.aggregate_records({ kind: EXPENSE, property: "missing" })
    ).rejects.toThrow(/declares no property missing/)
  })

  it("supports built-in anchors, date UTC anchoring, all-range guards, 4-segment metric checks, and safe row flattening", async () => {
    const EXPENSE_AT = "~/scratch/datedexpense"
    fake.seed(KIND_KIND, EXPENSE_AT, {
      properties: {
        spentAt: { type: "date" },
        amount: { type: "decimal" },
        count: { type: "string" },
      },
    })
    fake.seed(KIND_KIND, "~/secret/token", {
      purpose: "internal",
      properties: { name: { type: "string" } },
    })
    const seen: Record<string, unknown>[] = []
    vi.stubGlobal(
      "fetch",
      async (input: RequestInfo | URL, init?: RequestInit) => {
        const req = input instanceof Request ? input : new Request(input, init)
        const url = new URL(req.url)
        if (
          url.pathname === "/api/v1/records" &&
          url.searchParams.has("aggregate")
        ) {
          seen.push(JSON.parse(url.searchParams.get("aggregate")!))
          return new Response(
            JSON.stringify({
              rows: [
                {
                  start: "2026-10-10T00:00:00Z",
                  end: "2026-10-11T00:00:00Z",
                  count: 3,
                  group: {
                    properties: { count: "group-count", tag: "coffee" },
                  },
                  values: [
                    { reducer: { percentile: 0.995 }, value: "42.5" },
                    { reducer: { durationIn: [10, 20] }, value: "5" },
                    { reducer: { durationIn: [20, 30] }, value: "8" },
                    { reducer: "min", value: "0.01", comparator: "<" },
                  ],
                },
              ],
            }),
            { status: 200, headers: { "content-type": "application/json" } }
          )
        }
        return fake.fetch(input, init)
      }
    )

    const tools = createToolProvider(client)
    const builtIn = (await tools.aggregate_records({
      kind: EXPENSE_AT,
      property: "amount",
      anchor: "createdAt",
      reducers: [
        { percentile: 0.995 },
        { durationIn: [10, 20] },
        { durationIn: [20, 30] },
        "min",
      ],
      groupBy: ["count"],
      range: "all",
    })) as { rows: Record<string, unknown>[] }

    expect(seen[0]).toMatchObject({
      property: { name: "amount", anchor: "createdAt", groupBy: ["count"] },
      range: { gte: "0001-01-01T00:00:00Z", lt: "9999-12-31T23:59:59Z" },
    })
    expect(builtIn.rows[0]).toMatchObject({
      count: 3,
      tag: "coffee",
      p99_5: 42.5,
      durationIn: 5,
      durationIn_20_30: 8,
      min: 0.01,
      min_comparator: "<",
    })

    // date-typed anchor without calendar bucket uses UTC midnight range bounds.
    await tools.aggregate_records({
      kind: EXPENSE_AT,
      property: "amount",
      anchor: "spentAt",
      range: "2026-10-01..2026-10-07",
    })
    expect(seen[1]).toMatchObject({
      range: { gte: "2026-10-01T00:00:00Z", lt: "2026-10-08T00:00:00Z" },
    })

    // range "all" permits calendar month but refuses day buckets before hitting 1440 cap.
    await tools.aggregate_records({
      kind: EXPENSE_AT,
      property: "amount",
      bucket: "month",
      range: "all",
    })
    await expect(
      tools.aggregate_records({
        kind: EXPENSE_AT,
        property: "amount",
        bucket: "day",
        range: "all",
      })
    ).rejects.toThrow(/cannot use range "all" with bucket/)

    // 4-segment internal metric kind and Object.prototype keys are refused.
    await expect(
      tools.aggregate_records({ metric: "~/secret/token/m1" })
    ).rejects.toThrow(/internal/)
    await expect(
      tools.aggregate_records({ kind: EXPENSE_AT, property: "toString" })
    ).rejects.toThrow(/declares no property toString/)
    await expect(
      tools.aggregate_records({
        kind: EXPENSE_AT,
        property: "amount",
        where: { constructor: "x" },
      })
    ).rejects.toThrow(/declares no property constructor/)
    fake.seed(KIND_KIND, OBS, {
      properties: { recordedAt: { type: "datetime" } },
    })
    await expect(
      tools.aggregate_records({
        metric: "health/heart_rate",
        where: { source: { eq: { nested: "bad" } } },
      })
    ).rejects.toThrow(/takes a string, number, boolean/)
  })

  it("reads negative ISO durations and skips blank quantity strings in withNumbers", async () => {
    const READING = "~/scratch/reading"
    fake.seed(KIND_KIND, READING, {
      properties: {
        name: { type: "string" },
        delta: { type: "duration" },
        weight: { type: "quantity" },
      },
    })
    fake.seed(READING, "r1", {
      name: "Offset",
      delta: "-PT15M",
      weight: { value: "  ", unit: "kg" },
    })
    const tools = createToolProvider(client)
    const row = (await tools.get_record({ kind: READING, id: "r1" })) as Record<
      string,
      unknown
    >
    expect(row.deltaNumber).toBe(-900)
    expect(row).not.toHaveProperty("weightNumber")
  })
})

describe("get_record", () => {
  it("answers the row, null for a missing record, and asks nothing without an id", async () => {
    fake.seed(BOOK, "b1", { name: "Piranesi", pages: 272 })
    const tools = createToolProvider(client)
    expect(await tools.get_record({ kind: BOOK, id: "b1" })).toMatchObject({
      id: "b1",
      ref: `${BOOK}/b1`,
      name: "Piranesi",
      pages: 272,
    })
    expect(await tools.get_record({ kind: BOOK, id: "nope" })).toBeNull()
    const before = fake.requests.length
    expect(await tools.get_record({ kind: BOOK, id: null })).toBeNull()
    expect(fake.requests.length).toBe(before)
  })

  it("expands through a list narrowed to the one id", async () => {
    const tools = createToolProvider(client)
    answerList({
      records: [bookRecord],
      included: { [`${SHELF}/s1`]: shelfRecord },
    })
    const row = (await tools.get_record({
      kind: BOOK,
      id: "b1",
      expand: "shelf",
    })) as Record<string, unknown>
    expect(lastRecordsQuery()).toMatchObject({
      filter: { kinds: [BOOK], ids: ["b1"] },
      first: "1",
      expand: "shelf",
    })
    expect(row.shelf).toMatchObject({ id: "s1", name: "Fiction" })
  })
})

describe("the writes", () => {
  it("create_record posts the kind and properties, a reference as its path, and answers the row", async () => {
    const tools = createToolProvider(client)
    fake.fail({ method: "POST", path: /^\/api\/v1\/records$/ }, 201, {
      ...bookRecord,
      id: "new",
    })
    const row = await tools.create_record({
      kind: BOOK,
      properties: {
        name: "Piranesi",
        pages: "272",
        owned: "false",
        status: "",
        notes: "",
        rating: null,
        shelf: { id: "s1", ref: `${SHELF}/s1`, title: "Fiction" },
        tags: [{ ref: `${SHELF}/s2` }],
      },
    })
    const sent = fake.requests.at(-1)!
    expect(sent.method).toBe("POST")
    expect(sent.body).toEqual({
      kind: BOOK,
      properties: {
        name: "Piranesi",
        pages: 272,
        owned: false,
        notes: "",
        shelf: `${SHELF}/s1`,
        tags: [`${SHELF}/s2`],
      },
    })
    expect(row).toMatchObject({ id: "new", ref: `${BOOK}/new` })
  })

  it("update_record is a patch, and clears what was emptied", async () => {
    fake.seed(BOOK, "b1", { name: "Piranesi", pages: 272, status: "done" })
    const tools = createToolProvider(client)
    const row = await tools.update_record({
      kind: BOOK,
      id: "b1",
      properties: { pages: "", status: "reading", notes: "" },
    })
    const sent = fake.requests.at(-1)!
    expect(sent.method).toBe("PATCH")
    expect(sent.path).toBe("/api/v1/~/scratch/book/b1")
    expect(sent.body).toEqual({
      properties: { pages: null, status: "reading", notes: "" },
    })
    expect(row).toMatchObject({
      id: "b1",
      name: "Piranesi",
      status: "reading",
      version: 2,
    })
    expect(row).not.toHaveProperty("pages")
  })

  it("delete_record deletes and answers {deleted: true}", async () => {
    fake.seed(BOOK, "b1", { name: "Piranesi" })
    const tools = createToolProvider(client)
    expect(await tools.delete_record({ kind: BOOK, id: "b1" })).toEqual({
      deleted: true,
    })
    expect(fake.live(BOOK, "b1")).toBeUndefined()
    await expect(tools.delete_record({ kind: BOOK })).rejects.toThrow(
      "delete_record needs the record's id."
    )
  })

  it("rejects a refused write with the server's own words", async () => {
    const tools = createToolProvider(client)
    fake.fail({ method: "POST", path: /^\/api\/v1\/records$/ }, 422, {
      error: {
        code: "validation",
        message:
          "substrate: validation failed: [props.status: expected one of reading, done, later]",
        problems: ["props.status: expected one of reading, done, later"],
      },
    })
    await expect(
      tools.create_record({
        kind: BOOK,
        properties: { name: "X", status: "bad" },
      })
    ).rejects.toThrow("props.status: expected one of reading, done, later")
  })

  it("tells the renderer what it read and wrote", async () => {
    const tools = createToolProvider(client)
    const heard: ToolEvent[] = []
    toolActivity(tools)!.subscribe((e) => heard.push(e))
    answerList({
      records: [bookRecord],
      included: { [`${SHELF}/s1`]: shelfRecord },
      head: 12,
      generation: "g1",
    })
    await tools.list_records({ kind: BOOK, expand: "shelf" })
    fake.seed(BOOK, "b1", { name: "Piranesi" })
    await tools.update_record({ kind: BOOK, id: "b1", properties: {} })
    expect(heard).toEqual([
      {
        type: "read",
        kinds: [BOOK, SHELF],
        cursor: { seq: 12, generation: "g1" },
      },
      { type: "wrote", kind: BOOK },
    ])
    expect(toolActivity(tools)!.kinds()).toEqual([BOOK, SHELF])
    expect(Object.keys(tools)).toEqual([
      "list_records",
      "get_record",
      "aggregate_records",
      "create_record",
      "update_record",
      "delete_record",
    ])
  })

  it("adds *Number fields on create_record, update_record, and expanded targets", async () => {
    declare(BOOK, {
      name: { type: "string", required: true },
      price: { type: "money" },
      shelf: { type: "reference", kind: SHELF },
    })
    declare(SHELF, {
      name: { type: "string" },
      budget: { type: "money" },
    })
    const tools = createToolProvider(client)
    fake.fail({ method: "POST", path: /^\/api\/v1\/records$/ }, 201, {
      ...bookRecord,
      id: "created",
      properties: {
        name: "Dune",
        price: { amount: 2499, currency: "USD" },
      },
    })
    const created = await tools.create_record({
      kind: BOOK,
      properties: { name: "Dune" },
    })
    expect(created).toMatchObject({ priceNumber: 24.99 })

    fake.seed(BOOK, "b1", {
      name: "Dune",
      price: { amount: 1500, currency: "USD" },
    })
    const updated = await tools.update_record({
      kind: BOOK,
      id: "b1",
      properties: { name: "Dune Messiah" },
    })
    expect(updated).toMatchObject({ priceNumber: 15 })

    answerList({
      records: [bookRecord],
      included: {
        [`${SHELF}/s1`]: {
          ...shelfRecord,
          properties: {
            name: "Sci-Fi",
            budget: { amount: 5000, currency: "USD" },
          },
        },
      },
    })
    const listed = (await tools.list_records({
      kind: BOOK,
      expand: ["shelf"],
    })) as { rows: { shelf?: Record<string, unknown> }[] }
    expect(listed.rows[0].shelf).toMatchObject({ budgetNumber: 50 })
  })

  it("refreshes a cached declaration on write when a new property appears, and resolves custom propertytypes", async () => {
    fake.seed("substrate.reamde.dev/core/propertytype", "~/scratch/rating_pt", {
      base: "decimal",
    })
    const tools = createToolProvider(client)
    answerList({ records: [] })
    await tools.list_records({ kind: BOOK })

    declare(BOOK, {
      name: { type: "string", required: true },
      score: { type: "rating_pt" },
    })
    fake.fail({ method: "POST", path: /^\/api\/v1\/records$/ }, 201, {
      ...bookRecord,
      id: "b2",
      properties: { name: "Dune", score: "4.5" },
    })
    const row = await tools.create_record({
      kind: BOOK,
      properties: { name: "Dune", score: 4.5 },
    })
    const sent = fake.requests.filter((q) => q.method === "POST").at(-1)
    expect((sent?.body as { properties: unknown }).properties).toEqual({
      name: "Dune",
      score: "4.5",
    })
    expect(row).toMatchObject({ score: "4.5", scoreNumber: 4.5 })
  })

  it("returns empty without querying records for range all + period previous", async () => {
    const tools = createToolProvider(client)
    const before = fake.requests.filter(
      (r) => r.path === "/api/v1/records"
    ).length
    const out = await tools.list_records({
      kind: BOOK,
      date: "finished",
      range: "all",
      period: "previous",
    })
    expect(out).toEqual({ rows: [], count: 0 })
    const after = fake.requests.filter(
      (r) => r.path === "/api/v1/records"
    ).length
    expect(after).toBe(before)
  })
})
