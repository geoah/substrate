import { QueryClient } from "@tanstack/react-query"
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  expectTypeOf,
  it,
  vi,
} from "vitest"

import {
  countRecords,
  glanceCount,
  glanceCountQueryOptions,
  GLANCE_ROWS,
  createRecord,
  fetchRecordsPage,
  recordIdSegment,
  recordCountQueryOptions,
  referenceTitlesQueryOptions,
  formatCount,
  groupReferencing,
  listPath,
  patchRecord,
  referencingRows,
  searchQueryOptions,
  type ReferencingRow,
} from "./records"
import type { Page, RankedPage, SelectedRecord, SubstrateRecord } from "./types"

it("keeps selected records out of full record caches", () => {
  expectTypeOf<SelectedRecord>().not.toExtend<SubstrateRecord>()
  expectTypeOf<Page<SelectedRecord>>().not.toExtend<Page>()
  expectTypeOf<RankedPage<SelectedRecord>>().not.toExtend<RankedPage>()
})

describe("listPath", () => {
  it("carries first, the opaque cursor verbatim, the kind inside the filter, and orderBy", () => {
    // The server's own keyset token — a JSON blob, base64url — resent as-is.
    const cursor = "eyJrIjpbIjIwMjYtMDgtMDYiXSwiaWQiOiJhYmMifQ"
    const path = listPath({
      authority: "samples.substrate.reamde.dev",
      package: "people",
      name: "person",
      first: 50,
      after: cursor,
      filter: { properties: { prominence: { eq: "known" } } },
      orderBy: "updatedAt:desc",
    })
    const url = new URL(path, "http://x")
    // One route for every list; the kind rides in the filter, not the path.
    expect(url.pathname).toBe("/api/v1/records")
    expect(url.searchParams.get("first")).toBe("50")
    expect(url.searchParams.get("after")).toBe(cursor)
    expect(JSON.parse(url.searchParams.get("filter")!)).toEqual({
      kinds: ["samples.substrate.reamde.dev/people/person"],
      properties: { prominence: { eq: "known" } },
    })
    expect(url.searchParams.get("orderBy")).toBe("updatedAt:desc")
    // `withEdges` is gone with the edges it asked for: a pointer at another
    // record is a property, and every read already carries the properties.
    expect(url.searchParams.has("withEdges")).toBe(false)
  })

  it("names a collection's kind as its one filter.kinds entry", () => {
    const url = new URL(
      listPath({
        authority: "samples.substrate.reamde.dev",
        package: "tasks",
        name: "task",
      }),
      "http://x"
    )
    expect(url.pathname).toBe("/api/v1/records")
    expect(JSON.parse(url.searchParams.get("filter")!)).toEqual({
      kinds: ["samples.substrate.reamde.dev/tasks/task"],
    })
  })

  it("lists several kinds at once, or every kind with none", () => {
    const two = new URL(
      listPath({
        kinds: [
          "substrate.reamde.dev/core/setting",
          "substrate.reamde.dev/core/secret",
        ],
        first: 500,
      }),
      "http://x"
    )
    expect(JSON.parse(two.searchParams.get("filter")!)).toEqual({
      kinds: [
        "substrate.reamde.dev/core/setting",
        "substrate.reamde.dev/core/secret",
      ],
    })
    // No kind and nothing else to narrow by: no filter at all.
    const all = new URL(listPath({ kinds: [], first: 25 }), "http://x")
    expect(all.searchParams.has("filter")).toBe(false)
    // An implements arm alone is a legal cross-kind read.
    const trait = new URL(
      listPath({
        kinds: [],
        filter: { implements: "x.dev/core/accountconfig" },
      }),
      "http://x"
    )
    expect(JSON.parse(trait.searchParams.get("filter")!)).toEqual({
      implements: "x.dev/core/accountconfig",
    })
  })

  it("omits what is not asked: no cursor at page one, no empty arms, and expand only when named", () => {
    const url = new URL(
      listPath({
        authority: "g",
        package: "k",
        name: "p",
        first: 25,
        filter: { properties: {}, labels: {} },
      }),
      "http://x"
    )
    expect(url.searchParams.has("after")).toBe(false)
    expect(JSON.parse(url.searchParams.get("filter")!)).toEqual({
      kinds: ["g/k/p"],
    })
    expect(url.searchParams.has("expand")).toBe(false)
    expect(url.searchParams.has("withEdges")).toBe(false)
    const expanded = new URL(
      listPath({ authority: "g", package: "k", name: "p", expand: ["a", "b"] }),
      "http://x"
    )
    expect(expanded.searchParams.get("expand")).toBe("a,b")
  })
})

describe("recordIdSegment", () => {
  it("percent-encodes a `/` so a slash-bearing id is one segment (%2F)", () => {
    // A declaration record's id IS a kind reference; the API decodes once.
    expect(recordIdSegment("a/b")).toBe("a%2Fb")
    expect(recordIdSegment("samples.substrate.reamde.dev/people/person")).toBe(
      "samples.substrate.reamde.dev%2Fpeople%2Fperson"
    )
  })

  it("is encodeURIComponent — the v1 server decodes the segment exactly once", () => {
    expect(recordIdSegment("gcal-alice@example.com")).toBe(
      "gcal-alice%40example.com"
    )
    expect(recordIdSegment("a?b#c")).toBe("a%3Fb%23c")
    expect(recordIdSegment("a b")).toBe("a%20b")
  })

  it("percent-escapes multibyte characters byte-wise", () => {
    expect(recordIdSegment("aé")).toBe("a%C3%A9")
  })
})

describe("record writes (integrations flow)", () => {
  const fetchMock = vi.fn<typeof fetch>()
  beforeEach(() => vi.stubGlobal("fetch", fetchMock))
  afterEach(() => {
    vi.unstubAllGlobals()
    fetchMock.mockReset()
  })

  it("createRecord POSTs to the records route with the kind in the body, no id (the substrate mints one)", async () => {
    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ id: "abc", properties: {} }), {
        status: 201,
      })
    )
    await createRecord("providers.substrate.reamde.dev", "google", "accounts", {
      properties: {
        email: "alice@example.com",
        enabledContacts: true,
        syncFrequency: "daily",
      },
    })
    const [url, init] = fetchMock.mock.calls[0]
    expect(String(url)).toBe("/api/v1/records")
    expect(init?.method).toBe("POST")
    expect(JSON.parse(String(init?.body))).toEqual({
      kind: "providers.substrate.reamde.dev/google/accounts",
      properties: {
        email: "alice@example.com",
        enabledContacts: true,
        syncFrequency: "daily",
      },
    })
  })

  it("createRecord with a chosen id PUTs at the record path, since the POST refuses an id", async () => {
    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ id: "chosen", properties: {} }), {
        status: 201,
      })
    )
    await createRecord("providers.substrate.reamde.dev", "google", "accounts", {
      id: "chosen",
      properties: { email: "alice@example.com" },
    })
    const [url, init] = fetchMock.mock.calls[0]
    expect(String(url)).toBe(
      "/api/v1/providers.substrate.reamde.dev/google/accounts/chosen"
    )
    expect(init?.method).toBe("PUT")
    expect(JSON.parse(String(init?.body))).toEqual({
      properties: { email: "alice@example.com" },
    })
  })

  it("patchRecord PATCHes the addressed record's properties", async () => {
    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ id: "abc", properties: {} }), {
        status: 200,
      })
    )
    await patchRecord(
      "providers.substrate.reamde.dev",
      "google",
      "accounts",
      "abc",
      {
        properties: { syncFrequency: "hourly" },
      }
    )
    const [url, init] = fetchMock.mock.calls[0]
    expect(String(url)).toBe(
      "/api/v1/providers.substrate.reamde.dev/google/accounts/abc"
    )
    expect(init?.method).toBe("PATCH")
    expect(JSON.parse(String(init?.body))).toEqual({
      properties: { syncFrequency: "hourly" },
    })
  })
})

describe("countRecords (the server's count)", () => {
  const fetchMock = vi.fn<typeof fetch>()
  beforeEach(() => vi.stubGlobal("fetch", fetchMock))
  afterEach(() => {
    vi.unstubAllGlobals()
    fetchMock.mockReset()
  })

  it("asks for count=1 over one row and answers the server's number", async () => {
    fetchMock.mockResolvedValue(
      new Response(JSON.stringify({ records: [{ id: "a" }], count: 1284 }), {
        status: 200,
      })
    )
    expect(
      await countRecords("g.dev", "k", "things", {
        properties: { status: { eq: "open" } },
      })
    ).toEqual({ value: 1284, capped: false })
    expect(fetchMock).toHaveBeenCalledTimes(1)
    const url = new URL(String(fetchMock.mock.calls[0][0]), "http://x")
    expect(url.searchParams.get("count")).toBe("1")
    expect(url.searchParams.get("first")).toBe("1")
    expect(JSON.parse(url.searchParams.get("filter") ?? "")).toEqual({
      properties: { status: { eq: "open" } },
      kinds: ["g.dev/k/things"],
    })
  })

  it("answers a zero count without probing", async () => {
    fetchMock.mockResolvedValue(
      new Response(JSON.stringify({ records: [], count: 0 }), { status: 200 })
    )
    expect(await countRecords("g.dev", "k", "things", undefined)).toEqual({
      value: 0,
      capped: false,
    })
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it("probes when an older server refuses count by name", async () => {
    const size = 37
    fetchMock.mockImplementation(async (input) => {
      const url = new URL(String(input), "http://x")
      if (url.searchParams.has("count"))
        return new Response(
          JSON.stringify({
            error: { code: "bad_request", message: "count" },
          }),
          { status: 400 }
        )
      const offset = Number(url.searchParams.get("offset") ?? 0)
      const records = offset < size ? [{ id: String(offset) }] : []
      return new Response(JSON.stringify({ records }), { status: 200 })
    })
    expect(await countRecords("g.dev", "k", "things", undefined)).toEqual({
      value: size,
      capped: false,
    })
  })

  it("does not fall back past a failure of the read itself", async () => {
    fetchMock.mockResolvedValue(
      new Response(
        JSON.stringify({ error: { code: "not_found", message: "unknown" } }),
        { status: 404 }
      )
    )
    await expect(
      countRecords("g.dev", "k", "things", undefined)
    ).rejects.toMatchObject({ status: 404 })
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})

describe("countRecords (one-row offset probes, a server without count)", () => {
  const fetchMock = vi.fn<typeof fetch>()
  beforeEach(() => vi.stubGlobal("fetch", fetchMock))
  afterEach(() => {
    vi.unstubAllGlobals()
    fetchMock.mockReset()
  })

  function collection(size: number) {
    fetchMock.mockImplementation(async (input) => {
      const url = new URL(String(input), "http://x")
      const offset = Number(url.searchParams.get("offset") ?? 0)
      const records = offset < size ? [{ id: String(offset) }] : []
      return new Response(JSON.stringify({ records }), { status: 200 })
    })
  }

  it.each([0, 1, 2, 7, 500, 620, 1284, 10000])(
    "counts a collection of %i rows exactly, one row per read",
    async (size) => {
      collection(size)
      expect(await countRecords("g.dev", "k", "things", undefined)).toEqual({
        value: size,
        capped: false,
      })
      for (const [input] of fetchMock.mock.calls) {
        expect(String(input)).toContain("first=1")
        expect(String(input)).not.toContain("after=")
      }
      // The count request's own row stands in for the probe at offset 0.
      const zeroes = fetchMock.mock.calls.filter(
        ([input]) =>
          !new URL(String(input), "http://x").searchParams.has("offset")
      )
      expect(zeroes).toHaveLength(1)
      // A bracket of doubling probes plus a bisection: never a full read.
      expect(fetchMock.mock.calls.length).toBeLessThan(40)
    }
  )

  it("caps a collection past the probe ceiling", async () => {
    collection(Number.MAX_SAFE_INTEGER)
    const count = await countRecords("g.dev", "k", "things", undefined)
    expect(count).toEqual({ value: 1 << 17, capped: true })
  })

  it("falls back to the keyset walk when the server refuses an offset", async () => {
    fetchMock.mockImplementation(async (input) => {
      const url = new URL(String(input), "http://x")
      if (
        url.searchParams.has("offset") ||
        url.searchParams.get("first") === "1"
      )
        return new Response(
          JSON.stringify({ code: "invalid", message: "offset is refused" }),
          { status: 422 }
        )
      return new Response(
        JSON.stringify({
          records: Array.from({ length: 7 }, (_, i) => ({ id: String(i) })),
        }),
        { status: 200 }
      )
    })
    expect(await countRecords("g.dev", "k", "things", undefined)).toEqual({
      value: 7,
      capped: false,
    })
  })
})

describe("glanceCount (Home's collection sizes)", () => {
  const fetchMock = vi.fn<typeof fetch>()
  beforeEach(() => vi.stubGlobal("fetch", fetchMock))
  afterEach(() => {
    vi.unstubAllGlobals()
    fetchMock.mockReset()
  })

  function olderServer(size: number) {
    fetchMock.mockImplementation(async (input) => {
      const url = new URL(String(input), "http://x")
      if (url.searchParams.has("count"))
        return new Response(
          JSON.stringify({
            error: { code: "bad_request", message: 'unknown "count"' },
          }),
          { status: 400 }
        )
      const first = Number(url.searchParams.get("first"))
      const records = Array.from({ length: Math.min(first, size) }, (_, i) => ({
        id: String(i),
      }))
      return new Response(
        JSON.stringify({ records, cursor: size > first ? "next" : undefined }),
        { status: 200 }
      )
    })
  }

  it("answers the server's count from one read", async () => {
    fetchMock.mockResolvedValue(
      new Response(JSON.stringify({ records: [{ id: "a" }], count: 1284 }), {
        status: 200,
      })
    )
    expect(await glanceCount("g.dev", "k", "things")).toEqual({
      value: 1284,
      capped: false,
    })
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it("fires at most one probe against a server without count, and says many past it", async () => {
    olderServer(10000)
    const count = await glanceCount("g.dev", "k", "things")
    expect(count).toEqual({ value: GLANCE_ROWS, capped: true, many: true })
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(formatCount(count)).toBe("many")
  })

  it("says a small collection exactly from that one probe", async () => {
    olderServer(12)
    expect(await glanceCount("g.dev", "k", "things")).toEqual({
      value: 12,
      capped: false,
    })
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })
})

describe("glanceCountQueryOptions (reusing an exact count)", () => {
  const fetchMock = vi.fn<typeof fetch>()
  beforeEach(() => {
    vi.stubGlobal("fetch", fetchMock)
    fetchMock.mockImplementation(
      async () =>
        new Response(JSON.stringify({ records: [{ id: "a" }], count: 9 }), {
          status: 200,
        })
    )
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    fetchMock.mockReset()
    vi.useRealTimers()
  })

  const exact = recordCountQueryOptions("g.dev", "k", "things").queryKey
  const glance = () => glanceCountQueryOptions("g.dev", "k", "things")

  it("reuses a fresh exact count without a request", async () => {
    const client = new QueryClient()
    client.setQueryData(exact, { value: 3, capped: false })
    expect(await client.fetchQuery(glance())).toEqual({
      value: 3,
      capped: false,
    })
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it("counts again when the exact count was invalidated", async () => {
    const client = new QueryClient()
    client.setQueryData(exact, { value: 3, capped: false })
    // A write invalidates the exact key without refetching it: the sidebar's
    // observer is disabled, so the stale entry stays in the cache.
    await client.invalidateQueries({ queryKey: exact, refetchType: "none" })
    expect(await client.fetchQuery(glance())).toEqual({
      value: 9,
      capped: false,
    })
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it("counts again when the exact count is past its stale time", async () => {
    vi.useFakeTimers({ toFake: ["Date"] })
    const client = new QueryClient()
    client.setQueryData(exact, { value: 3, capped: false })
    vi.setSystemTime(Date.now() + 61_000)
    expect(await client.fetchQuery(glance())).toEqual({
      value: 9,
      capped: false,
    })
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})

describe("formatCount", () => {
  it("renders an exact size plainly and a capped one with a trailing +", () => {
    expect(formatCount({ value: 1234, capped: false })).toBe("1,234")
    expect(formatCount({ value: 10000, capped: true })).toBe("10,000+")
  })
})

describe("referencingRows", () => {
  const rec = (kind: string, id: string): SubstrateRecord => ({
    id,
    kind,
    properties: {},
    labels: {},
    version: 1,
    createdAt: "",
    updatedAt: "",
  })

  it("joins each record with every site matches lists for it", () => {
    const page: Page = {
      records: [rec("g.dev/k/pr", "1"), rec("g.dev/k/pr", "2")],
      head: 9,
      generation: "g",
      matches: {
        "g.dev/k/pr/1": [{ property: "author" }, { property: "reviewer" }],
        "g.dev/k/pr/2": [{ property: "steps", path: "steps.owner" }],
      },
    }
    expect(
      referencingRows(page).map((r) => [r.record.id, r.property, r.path])
    ).toEqual([
      ["1", "author", undefined],
      ["1", "reviewer", undefined],
      ["2", "steps", "steps.owner"],
    ])
  })

  it("keeps a record the page carries with no match entry", () => {
    const page: Page = {
      records: [rec("g.dev/k/pr", "1")],
      head: 1,
      generation: "g",
    }
    expect(referencingRows(page)).toHaveLength(1)
  })
})

describe("groupReferencing", () => {
  const row = (property: string, kind: string, id: string): ReferencingRow => ({
    property,
    record: {
      id,
      kind,
      properties: {},
      labels: {},
      version: 1,
      createdAt: "",
      updatedAt: "",
    },
  })

  it("folds rows into property × kind buckets, kind then property", () => {
    const groups = groupReferencing([
      row("author", "providers.substrate.reamde.dev/github/pr", "1"),
      row("author", "providers.substrate.reamde.dev/github/pr", "2"),
      row("author", "providers.substrate.reamde.dev/github/issue", "3"),
      row("subject", "providers.substrate.reamde.dev/google/contact", "4"),
    ])
    expect(groups.map((g) => [g.property, g.kind, g.rows.length])).toEqual([
      ["author", "providers.substrate.reamde.dev/github/issue", 1],
      ["author", "providers.substrate.reamde.dev/github/pr", 2],
      ["subject", "providers.substrate.reamde.dev/google/contact", 1],
    ])
  })

  it("collects a bucket whatever order the page interleaves it in", () => {
    // One source record's two properties come back adjacent (two rows of one
    // record) and the two sources of one property do not. An adjacency fold
    // would emit `author` twice.
    const groups = groupReferencing([
      row("author", "providers.substrate.reamde.dev/github/pr", "1"),
      row("reviewer", "providers.substrate.reamde.dev/github/pr", "1"),
      row("author", "providers.substrate.reamde.dev/github/pr", "2"),
      row("reviewer", "providers.substrate.reamde.dev/github/pr", "2"),
    ])
    expect(groups.map((g) => [g.property, g.rows.length])).toEqual([
      ["author", 2],
      ["reviewer", 2],
    ])
  })

  it("keeps buckets whole across page concatenation", () => {
    const pageOne = [
      row("author", "providers.substrate.reamde.dev/github/pr", "1"),
    ]
    const pageTwo = [
      row("author", "providers.substrate.reamde.dev/github/pr", "2"),
    ]
    const groups = groupReferencing([...pageOne, ...pageTwo])
    expect(groups).toHaveLength(1)
    expect(groups[0].rows).toHaveLength(2)
  })
})

// ── the expansion, and what happens when the server refuses it ─────────────

describe("expanding a page's references", () => {
  it("names the reference properties on `expand`, comma-separated", () => {
    const url = new URL(
      listPath({
        authority: "ada.example.com",
        package: "tasks",
        name: "task",
        first: 50,
        expand: ["assignee", "project"],
      }),
      "http://x"
    )
    expect(url.searchParams.get("expand")).toBe("assignee,project")
  })

  it("sends no `expand` at all when the kind declares no reference", () => {
    const url = new URL(
      listPath({
        authority: "ada.example.com",
        package: "tasks",
        name: "task",
        expand: [],
      }),
      "http://x"
    )
    expect(url.searchParams.has("expand")).toBe(false)
  })

  describe("the read that degrades", () => {
    const fetchMock = vi.fn<typeof fetch>()
    beforeEach(() => vi.stubGlobal("fetch", fetchMock))
    afterEach(() => {
      vi.unstubAllGlobals()
      fetchMock.mockReset()
    })

    const page = { records: [], head: 1, generation: "g" }
    const params = {
      authority: "ada.example.com",
      package: "tasks",
      name: "task",
      first: 50,
      expand: ["assignee"],
    }

    // A page whose expansion would load more referents than the server's cap
    // is `422 validation`. The rows are the page; the titles are a sidecar —
    // so the read gives up the sidecar, never the rows.
    it("re-reads without the expansion when the server refuses it", async () => {
      fetchMock.mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            error: { code: "validation", message: "expanding would load 600" },
          }),
          { status: 422 }
        )
      )
      fetchMock.mockResolvedValueOnce(new Response(JSON.stringify(page)))
      await expect(fetchRecordsPage(params)).resolves.toEqual(page)
      expect(fetchMock).toHaveBeenCalledTimes(2)
      expect(
        new URL(
          String(fetchMock.mock.calls[0][0]),
          "http://x"
        ).searchParams.get("expand")
      ).toBe("assignee")
      expect(
        new URL(
          String(fetchMock.mock.calls[1][0]),
          "http://x"
        ).searchParams.has("expand")
      ).toBe(false)
    })

    it("gives up only the expansion: a second refusal is the reader's", async () => {
      fetchMock.mockResolvedValue(
        new Response(
          JSON.stringify({ error: { code: "validation", message: "no" } }),
          { status: 422 }
        )
      )
      await expect(fetchRecordsPage(params)).rejects.toThrow()
      expect(fetchMock).toHaveBeenCalledTimes(2)
    })

    it("never retries a read that asked for no expansion", async () => {
      fetchMock.mockResolvedValueOnce(
        new Response(
          JSON.stringify({ error: { code: "validation", message: "no" } }),
          { status: 422 }
        )
      )
      await expect(
        fetchRecordsPage({ ...params, expand: [] })
      ).rejects.toThrow()
      expect(fetchMock).toHaveBeenCalledTimes(1)
    })

    it("does not swallow a failure that is not the expansion's", async () => {
      fetchMock.mockResolvedValueOnce(
        new Response(
          JSON.stringify({ error: { code: "not_found", message: "no kind" } }),
          { status: 404 }
        )
      )
      await expect(fetchRecordsPage(params)).rejects.toThrow("no kind")
      expect(fetchMock).toHaveBeenCalledTimes(1)
    })
  })
})

describe("the batched title read a record page makes", () => {
  it("asks one list read: the kinds, and filter.ids over their ids", () => {
    const options = referenceTitlesQueryOptions({
      kinds: ["ada.example.com/people/person", "ada.example.com/tasks/project"],
      ids: ["p1", "kq3v"],
    })
    expect(options.enabled).toBe(true)
    const url = new URL(
      listPath({
        kinds: [
          "ada.example.com/people/person",
          "ada.example.com/tasks/project",
        ],
        first: 500,
        filter: { ids: ["p1", "kq3v"] },
      }),
      "http://x"
    )
    expect(url.pathname).toBe("/api/v1/records")
    expect(JSON.parse(url.searchParams.get("filter")!)).toEqual({
      kinds: ["ada.example.com/people/person", "ada.example.com/tasks/project"],
      ids: ["p1", "kq3v"],
    })
  })

  it("asks nothing when nothing resolvable was pointed at", () => {
    expect(referenceTitlesQueryOptions({ kinds: [], ids: [] }).enabled).toBe(
      false
    )
  })
})

describe("searchQueryOptions", () => {
  const fetchMock = vi.fn<typeof fetch>()
  beforeEach(() => vi.stubGlobal("fetch", fetchMock))
  afterEach(() => {
    vi.unstubAllGlobals()
    fetchMock.mockReset()
  })
  const ranked = () =>
    new Response(JSON.stringify({ records: [], scores: {}, pending: 0 }))

  async function searchURL(
    opts: Parameters<typeof searchQueryOptions>[1]
  ): Promise<URL> {
    fetchMock.mockResolvedValueOnce(ranked())
    const options = searchQueryOptions("ada*", opts)
    await options.queryFn!({
      signal: new AbortController().signal,
    } as never)
    return new URL(String(fetchMock.mock.calls[0][0]), "http://x")
  }

  it("sends the kinds and the purposes in one filter", async () => {
    const url = await searchURL({
      kinds: ["samples.substrate.reamde.dev/people/person"],
      purposes: ["primary", "supporting"],
    })
    expect(url.searchParams.get("q")).toBe("ada*")
    expect(JSON.parse(url.searchParams.get("filter")!)).toEqual({
      kinds: ["samples.substrate.reamde.dev/people/person"],
      purposes: ["primary", "supporting"],
    })
  })

  it("sends no filter when nothing narrows", async () => {
    const url = await searchURL({})
    expect(url.searchParams.has("filter")).toBe(false)
  })

  it("keys the cache on the purposes", () => {
    const a = searchQueryOptions("ada", { purposes: ["primary"] }).queryKey
    const b = searchQueryOptions("ada", {}).queryKey
    expect(a).not.toEqual(b)
  })
})
