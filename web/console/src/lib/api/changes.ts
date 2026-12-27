/** The cross-collection change feed (`GET /api/v1/changes`), read
 * four ways:
 *
 * - **History**: newest-first pages addressed by `before=<seq>`. The changelog
 *   is seq-addressed, so the feed pages older by cursor rather than by an
 *   offset jump.
 * - **Runs**: the same pages summarized (`runs=1`, decision 0126), where
 *   `first` counts runs and each run is read to its end, so "You added 60
 *   tasks" is exact from one read. A server that predates it refuses the
 *   parameter; the read then falls back to rows, once for the page's life.
 * - **Time seek**: the wire has no time-range parameter, but seq order is time
 *   order, so "history until T" is a binary search over the seq axis — a dozen
 *   one-row probes finding the newest row at or before T.
 * - **Live tail**: `watch=1`, chunked HTTP ndjson: one
 *   `{"bookmark":N,"generation":"…"}` line, then one JSON row per committed
 *   change, `{}` heartbeats while idle. A resume hands back the pair: a seq
 *   is a position in ONE history generation, and the server refuses a cursor
 *   from a generation it does not hold (a restore of an older repository
 *   directory) instead of skipping the writes in between.
 *
 * Server-side facets (parseChangeFilter): `kinds`, `actors`, `ops`, their
 * `exclude…` twins, `recordId`+`recordKind`, `q` — history, runs and watch
 * honor the same set. Time is
 * NOT on the wire: it rides the seek above. A `kind` is a reference
 * (`<authority>/<name>`); its `/` percent-encodes as `%2F` in the query. */

import {
  infiniteQueryOptions,
  queryOptions,
  type QueryClient,
} from "@tanstack/react-query"

import {
  nothingSaved,
  recoverOrFail,
  startOverWhenRefused,
  type ResumingReader,
} from "./compacted"
import { rootPath, envelopeError, request } from "./http"
import { sessionRequest, sessionExpired } from "./session"
import {
  ApiError,
  type ChangePage,
  type ChangeRow,
  type ChangeRunPage,
  type ProblemDetail,
} from "./types"

// ── filter ──────────────────────────────────────────────────────────────────

/** The wire's own facet vocabulary — every field here is server-side. */
export interface ChangeFeedFilter {
  /** Kind references, each `<authority>/<package>/<name>` in full. */
  kinds?: string[]
  actors?: string[]
  ops?: string[]
  /** Kind references left out, each in full: what everyday History does not
   * show (the internal kinds) is left out server-side, so runs stay whole
   * across it and a page is full of what is shown. */
  excludeKinds?: string[]
  excludeOps?: string[]
  /** Scope to one record's audit trail. An id is NOT unique
   * , so `recordId` REQUIRES `recordKind` — either alone is a bad_request. */
  recordId?: string
  recordKind?: string
  /** Case-insensitive substring over kind, actor, record id, payload text. */
  q?: string
  /** Ask for each affected record's before and after property values
   * (`values=1`, decision 0135). It narrows nothing. A server that predates
   * it refuses the parameter; the read then retries without it and the rows
   * carry names alone. */
  values?: boolean
}

/** Whether this server takes `values=1`. Learned from the first refusal and
 * kept for the page's life: the server does not change under a tab. */
let valuesSupported = true

/** An older server's refusal of the parameter it does not know. */
function refusedValues(err: unknown): boolean {
  return (
    err instanceof ApiError &&
    err.status === 400 &&
    err.message.includes("values")
  )
}

/** Forget what an earlier refusal taught (tests). */
export function resetValuesSupport() {
  valuesSupported = true
}

export function changesSearch(filter: ChangeFeedFilter = {}): URLSearchParams {
  const params = new URLSearchParams()
  for (const k of filter.kinds ?? []) params.append("kinds", k)
  for (const a of filter.actors ?? []) params.append("actors", a)
  for (const o of filter.ops ?? []) params.append("ops", o)
  for (const k of filter.excludeKinds ?? []) params.append("excludeKinds", k)
  for (const o of filter.excludeOps ?? []) params.append("excludeOps", o)
  // recordId and recordKind travel together or not at all (the server rejects
  // either alone); only emit the pair when both are present.
  if (filter.recordId && filter.recordKind) {
    params.set("recordId", filter.recordId)
    params.set("recordKind", filter.recordKind)
  }
  if (filter.q) params.set("q", filter.q)
  if (filter.values && valuesSupported) params.set("values", "1")
  return params
}

/** Stable queryKey shape: sorted lists, nulls for absent fields. */
function filterKey(filter: ChangeFeedFilter) {
  return {
    kinds: filter.kinds?.slice().sort() ?? null,
    actors: filter.actors?.slice().sort() ?? null,
    ops: filter.ops?.slice().sort() ?? null,
    excludeKinds: filter.excludeKinds?.slice().sort() ?? null,
    excludeOps: filter.excludeOps?.slice().sort() ?? null,
    recordId: filter.recordId ?? null,
    recordKind: filter.recordKind ?? null,
    q: filter.q ?? null,
    values: filter.values ?? false,
  }
}

// ── history pages ───────────────────────────────────────────────────────────

export const CHANGELOG_PAGE = 200

export async function fetchChangesPage(opts: {
  /** Rows strictly below this seq; absent/0 = from the head. */
  before?: number
  /** The history generation `before` was read under (the previous page's).
   * A `before` above 0 without it is refused by the server. */
  generation?: string
  first?: number
  filter?: ChangeFeedFilter
  signal?: AbortSignal
}): Promise<ChangePage> {
  const params = changesSearch(opts.filter)
  params.set("first", String(opts.first ?? CHANGELOG_PAGE))
  if (opts.before && opts.before > 0) {
    params.set("before", String(opts.before))
    if (opts.generation) params.set("generation", opts.generation)
  }
  // The page is the wire shape itself: the cursor is the CONTINUATION (the
  // oldest seq on the page, the next `before`), and it advances past
  // scope-filtered rows, so a short page is NOT the end; the walk continues
  // while a cursor comes back and stops when it is omitted.
  try {
    return await request<ChangePage>(
      "GET",
      `${rootPath("changes")}?${params}`,
      undefined,
      { signal: opts.signal }
    )
  } catch (err) {
    if (!params.has("values") || !refusedValues(err)) throw err
    valuesSupported = false
    return fetchChangesPage(opts)
  }
}

export interface ChangesFeedOpts {
  first?: number
  /** History until this instant: the first page reads below the time seek's
   * answer (`seekQueryOptions`) instead of from the head. */
  untilMs?: number
  /** Stop paging once a page reaches rows older than this instant — the
   * client half of the time range the wire cannot express. */
  sinceMs?: number
}

/** A history page's position: the `before` to read under and the history
 * generation it belongs to, which every continuation resends. */
export interface HistoryPosition {
  before: number
  generation?: string
}

export function changesInfiniteOptions(
  filter: ChangeFeedFilter = {},
  opts: ChangesFeedOpts = {}
) {
  const first = opts.first ?? CHANGELOG_PAGE
  const { untilMs } = opts
  const start: HistoryPosition = { before: 0 }
  return infiniteQueryOptions({
    queryKey: [
      "changes",
      "feed",
      filterKey(filter),
      {
        first,
        untilMs: untilMs ?? null,
        sinceMs: opts.sinceMs ?? null,
      },
    ],
    queryFn: ({ pageParam, signal, client }) =>
      pageParam.before > 0
        ? fetchChangesPage({
            before: pageParam.before,
            generation: pageParam.generation,
            first,
            filter,
            signal,
          })
        : untilMs === undefined
          ? fetchChangesPage({ first, filter, signal })
          : fetchPageUntil(client, untilMs, { first, filter, signal }),
    initialPageParam: start,
    getNextPageParam: (last): HistoryPosition | undefined => {
      // The server cursor is the continuation (it advances past scope-filtered
      // rows); its absence — not a short page — is the feed's beginning.
      if (last.cursor === undefined) return undefined
      // A page that crossed the range's floor is the last one worth reading.
      const oldest = last.changes[last.changes.length - 1]
      if (
        opts.sinceMs !== undefined &&
        oldest &&
        Date.parse(oldest.ts) < opts.sinceMs
      ) {
        return undefined
      }
      return { before: last.cursor, generation: last.generation }
    },
  })
}

/** The first page of history until an instant, read below the time seek's
 * answer. The answer is cached without expiry, so it is a position the
 * console kept: a page refused `compacted` drops it, never to send it again,
 * and the read seeks again under the walk's allowance
 * (`startOverWhenRefused`), keyed by the instant and the filter. */
function fetchPageUntil(
  client: QueryClient,
  untilMs: number,
  page: { first: number; filter: ChangeFeedFilter; signal: AbortSignal }
): Promise<ChangePage> {
  return startOverWhenRefused(
    {
      key: `page until ${untilMs} ${JSON.stringify(filterKey(page.filter))}`,
      drop: () =>
        client.removeQueries({
          queryKey: seekQueryOptions(untilMs).queryKey,
          exact: true,
        }),
    },
    async (resuming) => {
      const at = await client.fetchQuery(seekQueryOptions(untilMs))
      resuming()
      return fetchChangesPage({
        before: at.before,
        generation: at.generation,
        ...page,
      })
    }
  )
}

// ── run summaries ───────────────────────────────────────────────────────────

/** Whether this server takes `runs=1`. Learned from the first refusal and
 * kept for the page's life, as `values` is. */
let runsSupported = true

function refusedRuns(err: unknown): boolean {
  return (
    err instanceof ApiError &&
    err.status === 400 &&
    err.message.includes('"runs"')
  )
}

/** Forget what an earlier refusal taught (tests). */
export function resetRunsSupport() {
  runsSupported = true
}

/** One page of History: run summaries from a server that makes them, else
 * the rows they would summarize, which the client folds itself. */
export type HistoryPage =
  | (ChangeRunPage & { changes?: undefined })
  | (ChangePage & { runs?: undefined })

/** Runs a History page asks for, and the rows it reads in their place from
 * a server without runs. */
export const HISTORY_RUNS = 30
export const HISTORY_ROWS = 100

export async function fetchHistoryPage(opts: {
  before?: number
  generation?: string
  /** Runs on the page. */
  first?: number
  /** Rows on the page, where the server makes no runs. */
  rows?: number
  filter?: ChangeFeedFilter
  signal?: AbortSignal
}): Promise<HistoryPage> {
  if (runsSupported) {
    // Runs carry no values: a run's rows are read on their own when a
    // sentence needs them (runRowsQueryOptions).
    const params = changesSearch({ ...opts.filter, values: false })
    params.set("runs", "1")
    params.set("first", String(opts.first ?? HISTORY_RUNS))
    if (opts.before && opts.before > 0) {
      params.set("before", String(opts.before))
      if (opts.generation) params.set("generation", opts.generation)
    }
    try {
      return await request<ChangeRunPage>(
        "GET",
        `${rootPath("changes")}?${params}`,
        undefined,
        { signal: opts.signal }
      )
    } catch (err) {
      if (!refusedRuns(err)) throw err
      runsSupported = false
    }
  }
  return fetchChangesPage({
    before: opts.before,
    generation: opts.generation,
    first: opts.rows ?? HISTORY_ROWS,
    filter: opts.filter,
    signal: opts.signal,
  })
}

export function historyInfiniteOptions(
  filter: ChangeFeedFilter = {},
  opts: { first?: number; rows?: number } = {}
) {
  const first = opts.first ?? HISTORY_RUNS
  const rows = opts.rows ?? HISTORY_ROWS
  const start: HistoryPosition = { before: 0 }
  return infiniteQueryOptions({
    queryKey: ["changes", "history", filterKey(filter), { first, rows }],
    queryFn: ({ pageParam, signal }) =>
      fetchHistoryPage({
        before: pageParam.before > 0 ? pageParam.before : undefined,
        generation: pageParam.generation,
        first,
        rows,
        filter,
        signal,
      }),
    initialPageParam: start,
    // The cursor is the oldest run's first row (or the page's oldest row):
    // its absence is the feed's beginning.
    getNextPageParam: (last): HistoryPosition | undefined =>
      last.cursor === undefined
        ? undefined
        : { before: last.cursor, generation: last.generation },
  })
}

/** What a run's rows are read by: the run itself, the page's filter and
 * generation, and whether the sentence wants values. */
export interface RunSource {
  actor: string
  kind: string
  /** The one record the run touched. */
  recordId?: string
  newestSeq: number
  oldestSeq: number
  count: number
  generation: string
  filter: ChangeFeedFilter
  values: boolean
}

/** The most rows one run's sentence reads. A longer run says the names its
 * newest rows touched. */
export const RUN_ROWS = 100

/** A run's own rows, newest first, read under the page's filter narrowed to
 * the run's actor, kind and record: within the run's seq range those are the
 * run's rows and nothing else. Immutable once read. With no run (a sentence
 * whose rows are all in hand), it reads nothing. */
export function runRowsQueryOptions(run: RunSource | undefined) {
  const filter: ChangeFeedFilter | undefined = run && {
    ...run.filter,
    actors: [run.actor],
    kinds: [run.kind],
    // The run's own kind is not one the page left out.
    excludeKinds: undefined,
    // Values are said for one record's run alone: a run over many says
    // names, and each record's values cost the server a walk.
    values: run.values && Boolean(run.recordId),
    ...(run.recordId ? { recordId: run.recordId, recordKind: run.kind } : {}),
  }
  return queryOptions({
    queryKey: [
      "changes",
      "run",
      filter ? filterKey(filter) : null,
      run?.newestSeq ?? null,
      run?.oldestSeq ?? null,
      run?.generation ?? null,
    ],
    queryFn: async ({ signal }): Promise<ChangeRow[]> => {
      if (!run || !filter) return []
      const page = await fetchChangesPage({
        before: run.newestSeq + 1,
        generation: run.generation,
        first: Math.min(run.count, RUN_ROWS),
        filter,
        signal,
      })
      return page.changes.filter((r) => r.seq >= run.oldestSeq)
    },
    enabled: Boolean(run),
    staleTime: Infinity,
  })
}

// ── the time seek ───────────────────────────────────────────────────────────

/** The newest row at or below a seq, or undefined past the feed's floor. */
export type SeekProbe = (maxSeq: number) => Promise<ChangeRow | undefined>

/** The `before` value whose page holds only rows at or before `targetMs`:
 * binary search over seq positions (seq order is commit order is time order).
 * Returns 0 when the whole feed qualifies — read from the head. */
export async function seekBoundary(
  probe: SeekProbe,
  head: ChangeRow | undefined,
  targetMs: number
): Promise<number> {
  if (!head) return 0
  if (Date.parse(head.ts) <= targetMs) return 0
  // Invariant: rows at or below lo are ≤ target (vacuous at 0), the row at hi
  // is above it. probe(mid) sees the newest row ≤ mid, so gc gaps are safe.
  let lo = 0
  let hi = head.seq
  while (hi - lo > 1) {
    const mid = lo + Math.floor((hi - lo) / 2)
    const row = await probe(mid)
    if (!row || Date.parse(row.ts) <= targetMs) lo = mid
    else hi = mid
  }
  return lo + 1
}

/** Immutable answer: history never moves under a fixed instant. The answer
 * carries the generation the probes ran under, so the pages that follow it
 * resume in the same history. */
export function seekQueryOptions(untilMs: number) {
  return queryOptions({
    queryKey: ["changes", "seek", untilMs],
    // The probes resume the head page's generation: a restore while they
    // run refuses one, and the seek starts over from a fresh head.
    queryFn: ({ signal }): Promise<HistoryPosition> =>
      // The head page is the run's own: nothing outlives a refused one.
      startOverWhenRefused(
        { key: `seek ${untilMs}`, drop: nothingSaved },
        async (resuming) => {
          const headPage = await fetchChangesPage({ first: 1, signal })
          const generation = headPage.generation
          resuming()
          const one = async (before: number) =>
            (await fetchChangesPage({ before, generation, first: 1, signal }))
              .changes[0]
          const before = await seekBoundary(
            async (maxSeq) => one(maxSeq + 1),
            headPage.changes[0],
            untilMs
          )
          return { before, generation }
        }
      ),
    staleTime: Infinity,
  })
}

// ── the live tail ───────────────────────────────────────────────────────────

/** `compacted` = the resume cursor no longer addresses this changelog (it fell
 * below the retention horizon, or the history was replaced and its generation
 * is not the server's); the client must re-list from a fresh head. `stopped`
 * = a terminal error frame (or a non-retriable open failure) ended the
 * stream, with no silent reconnect loop; so does a `compacted` within a
 * minute of the start of the reader's last recovery (RULE W, compacted.ts). */
export type WatchStatus =
  "connecting" | "live" | "retrying" | "compacted" | "stopped" | "off"

/** The problem object the substrate carries in a REST envelope AND the watch
 * terminal error frame. */
export interface WatchError {
  code: string
  message: string
  problems?: string[]
  problemDetails?: ProblemDetail[]
}

export interface WatchLine {
  row?: ChangeRow
  bookmark?: number
  /** The history generation the bookmark's seq belongs to; a resume sends
   * both back. */
  generation?: string
  /** The reserved terminal error control frame — a mid-stream failure travels
   * as this one problem object rather than a silent EOF. */
  error?: WatchError
}

/** One ndjson line: a line WITH a `seq` is a change row;
 * a line WITHOUT is a CONTROL frame keyed by its field: `bookmark` opens
 * (with `generation` beside it), `{}` is the idle heartbeat, `error` is the
 * terminal failure. Blank lines, heartbeats and garbage read as nothing. */
export function parseWatchLine(line: string): WatchLine | null {
  const trimmed = line.trim()
  if (!trimmed) return null
  let parsed: unknown
  try {
    parsed = JSON.parse(trimmed)
  } catch {
    return null
  }
  if (typeof parsed !== "object" || parsed === null) return null
  const obj = parsed as Record<string, unknown>
  if (typeof obj.seq === "number" && typeof obj.ts === "string") {
    return { row: parsed as ChangeRow }
  }
  if (typeof obj.bookmark === "number") {
    return {
      bookmark: obj.bookmark,
      generation:
        typeof obj.generation === "string" ? obj.generation : undefined,
    }
  }
  if (obj.error && typeof obj.error === "object") {
    const e = obj.error as Record<string, unknown>
    return {
      error: {
        code: typeof e.code === "string" ? e.code : "internal",
        message: typeof e.message === "string" ? e.message : "stream failed",
        problems: Array.isArray(e.problems)
          ? e.problems.filter((p) => typeof p === "string")
          : undefined,
        problemDetails: Array.isArray(e.problemDetails)
          ? (e.problemDetails.filter(
              (p) => typeof p === "object" && p !== null
            ) as ProblemDetail[])
          : undefined,
      },
    }
  }
  return null
}

export interface WatchHandle {
  stop(): void
}

const RETRY_DELAY_MS = 3_000

/** How long a hidden page keeps its stream. Showing it again costs one
 * request, so this only spares a quick look at another tab. A browser keeps
 * six connections to an HTTP/1.1 server for all its tabs together, and a
 * stream holds one for as long as it is open. */
export const HIDDEN_GRACE_MS = 5_000

/** How old a stream's position may be when a reader of other kinds joins.
 * The stream opens again from that position, and the server replays the new
 * kinds from there too, so an older one is read again first. */
const FRESH_MS = 10_000

interface WatchOptions {
  /** Resume above this seq; absent = the server starts at the head. */
  from?: number
  /** The history generation `from` was read under (a list page's or a
   * history page's `generation`, or an earlier bookmark's). A `from` above 0
   * without it is refused by the server. */
  generation?: string
  filter?: ChangeFeedFilter
  onRow: (row: ChangeRow) => void
  onStatus?: (status: WatchStatus, detail?: string) => void
  /** Who resumes this watch's position, under RULE W (compacted.ts): the
   * key of its allowance (what it follows, which a watch opened again for
   * its recovery keeps), what it drops at a refusal and how it shows the
   * failure. */
  reader: ResumingReader
  /** The recovery, on a `compacted` that starts one: the caller reads again
   * what it shows and opens a watch at the head. */
  onCompacted: () => void
}

/** One watch on a stream. */
interface StreamReader {
  opts: WatchOptions
  /** The kinds it asked for, where that is its whole filter: such a reader
   * shares a stream, and any other has one of its own. */
  kinds?: ReadonlySet<string>
  stream: ChangeStream
  /** Every row at or below this seq was told, or is not this reader's to
   * hear. Absent until the server names the head the reader starts at. */
  seen?: number
  /** A connection opened with this reader on it. */
  joined?: boolean
  /** Its caller stopped it. */
  stopped?: boolean
  status?: WatchStatus
}

/** The stream the page's readers share. */
let shared: ChangeStream | undefined

/** The open streams, and whether the page has been hidden past the grace. */
const streams = new Set<ChangeStream>()
let away = false
let awayTimer: ReturnType<typeof setTimeout> | undefined

function visibilityChanged() {
  clearTimeout(awayTimer)
  if (document.hidden) {
    awayTimer = setTimeout(() => {
      away = true
      for (const stream of streams) stream.rest()
    }, HIDDEN_GRACE_MS)
    return
  }
  away = false
  for (const stream of streams) stream.wake()
}

function track(stream: ChangeStream) {
  if (!streams.size && typeof document !== "undefined") {
    // A page that opened hidden gets no grace: nobody has looked at it.
    away = document.hidden
    document.addEventListener("visibilitychange", visibilityChanged)
  }
  streams.add(stream)
}

function untrack(stream: ChangeStream) {
  streams.delete(stream)
  if (shared === stream) shared = undefined
  if (streams.size || typeof document === "undefined") return
  clearTimeout(awayTimer)
  document.removeEventListener("visibilitychange", visibilityChanged)
}

/** The kinds several readers asked for, each once. */
function unionOf(readers: readonly StreamReader[]): string[] {
  return [...new Set(readers.flatMap((r) => [...(r.kinds ?? [])]))].sort()
}

/** Opens one connection to the feed. */
function openWatch(opts: {
  from?: number
  generation?: string
  filter?: ChangeFeedFilter
  token: string | null
  signal: AbortSignal
}): Promise<Response> {
  const params = changesSearch(opts.filter)
  params.set("watch", "1")
  if (opts.from !== undefined) {
    params.set("from", String(opts.from))
    if (opts.generation !== undefined) params.set("generation", opts.generation)
  }
  const headers: Record<string, string> = { Accept: "application/x-ndjson" }
  if (opts.token) headers.Authorization = `Bearer ${opts.token}`
  return fetch(`${rootPath("changes")}?${params}`, {
    headers,
    signal: opts.signal,
  })
}

/** One connection to the feed and the readers it serves. Each reader keeps
 * its own position (`seen`), and a connection opens at the lowest of them:
 * a reader ahead of it drops the rows it is past, so readers that join from
 * different positions miss nothing and hear nothing twice. */
class ChangeStream {
  private readonly session = sessionRequest()
  private readonly readers = new Set<StreamReader>()
  private generation?: string
  /** When the position was last the head, near enough. */
  private freshAt = 0
  private conn?: {
    ctrl: AbortController
    kinds: ReadonlySet<string>
    /** Every row above this seq is still to come; absent until the bookmark
     * of a connection opened at the head. */
    at?: number
    live: boolean
    /** A reader it does not serve joined before the bookmark came. */
    outgrown?: boolean
  }
  private endPause?: () => void

  constructor() {
    track(this)
    void this.run()
  }

  active(): boolean {
    return this.session.active()
  }

  /** Whether a watch may join: a stream reads one history, its readers' or,
   * once they have left, the one its connection was opened in. */
  admits(opts: WatchOptions): boolean {
    return (
      this.active() &&
      (opts.from === undefined ||
        opts.generation === this.generation ||
        (this.conn?.at === undefined &&
          ![...this.readers].some((r) => r.seen !== undefined)))
    )
  }

  join(reader: StreamReader, generation?: string) {
    if (reader.seen !== undefined) {
      if (![...this.readers].some((r) => r.seen !== undefined))
        this.freshAt = Date.now()
      this.generation = generation
    }
    reader.stream = this
    this.readers.add(reader)
    const { conn } = this
    if (!conn || conn.ctrl.signal.aborted) {
      this.wake()
      return
    }
    const covered =
      [...(reader.kinds ?? [])].every((k) => conn.kinds.has(k)) &&
      (reader.seen === undefined ||
        (conn.at !== undefined && reader.seen >= conn.at))
    if (!covered) {
      // Until the bookmark names it, the position its readers start at is
      // the server's alone, and another connection would start them later.
      if (conn.at === undefined) conn.outgrown = true
      else conn.ctrl.abort()
      return
    }
    if (!conn.live) return
    // A caller may still be opening its watch, as it is when a stream opens.
    queueMicrotask(() => {
      if (this.conn === conn && this.readers.has(reader)) this.opened(reader)
    })
  }

  leave(reader: StreamReader) {
    this.readers.delete(reader)
    if (this.readers.size) return
    this.conn?.ctrl.abort()
    this.wake()
  }

  /** Ends the wait before the next connection. */
  wake() {
    this.endPause?.()
  }

  /** Closes the connection of a page nobody is looking at, once every
   * reader has a position to resume from. */
  rest() {
    if (this.resting()) this.conn?.ctrl.abort()
  }

  private resting(): boolean {
    return away && [...this.readers].every((r) => r.seen !== undefined)
  }

  private pause(ms?: number): Promise<void> {
    return new Promise((resolve) => {
      const timer = ms === undefined ? undefined : setTimeout(resolve, ms)
      this.endPause = () => {
        clearTimeout(timer)
        resolve()
      }
    })
  }

  private tell(status: WatchStatus, detail?: string) {
    for (const reader of [...this.readers])
      if (this.readers.has(reader)) say(reader, status, detail)
  }

  /** A connection serves the reader from here on. */
  private opened(reader: StreamReader) {
    reader.joined = true
    reader.seen ??= this.conn?.at
    if (reader.status !== "live") say(reader, "live")
  }

  private async run() {
    // Readers mounted together are served by the first connection.
    await Promise.resolve()
    let dropped = false
    while (this.readers.size && this.active()) {
      if (this.resting()) {
        await this.pause()
        continue
      }
      if (dropped) this.tell("retrying")
      if (!this.readers.size || !this.active()) break
      dropped = false
      const ctrl = new AbortController()
      try {
        // A stopped stream ends here whether or not the transport honours
        // the abort: the readers that join next must not wait for it.
        dropped = await Promise.race([this.connect(ctrl), stopped(ctrl.signal)])
      } catch (cause) {
        if (!this.active()) break
        if (!ctrl.signal.aborted) {
          dropped = true
          this.tell("retrying", (cause as Error).message || "stream failed")
        }
      } finally {
        // A stream left before its end holds its connection until aborted.
        ctrl.abort()
        this.conn = undefined
      }
      if (dropped && this.readers.size && this.active())
        await this.pause(RETRY_DELAY_MS)
    }
    untrack(this)
  }

  /** Opens a connection and reads it to its end. True: the connection was
   * lost, and the next waits; false: the stream ended it, to open another at
   * once or none. */
  private async connect(ctrl: AbortController): Promise<boolean> {
    const own = [...this.readers].find((r) => !r.kinds)
    const kinds = unionOf([...this.readers])
    this.conn = {
      ctrl,
      kinds: new Set(kinds),
      at: this.lowest(),
      live: false,
    }
    const { conn } = this
    const { token, signal } = sessionRequest(ctrl.signal)
    await this.catchUp(signal)
    if (signal.aborted) return false
    const from = this.lowest()
    conn.at = from
    const filter = own ? own.opts.filter : { kinds }
    const res = await openWatch({
      from,
      generation: this.generation,
      filter,
      token,
      signal,
    })
    if (!this.active() || signal.aborted) return false
    if (res.status === 401) {
      this.signedOut()
      return false
    }
    if (!res.ok || !res.body) {
      const err = envelopeError(res.status, await parseBody(res))
      if (!this.active() || signal.aborted) return false
      // An unresumable cursor is refused before the stream opens (a 410, not
      // a frame). Re-listing is the only recovery: no reconnect in a loop.
      if (res.status === 410) {
        this.refused(err)
        return false
      }
      if (filter?.values && valuesSupported && refusedValues(err)) {
        // An older server: reopen at once, names alone.
        valuesSupported = false
        return false
      }
      throw err
    }
    conn.live = true
    for (const reader of [...this.readers])
      if (this.readers.has(reader)) this.opened(reader)
    this.rest()

    const reader = res.body.getReader()
    const decoder = new TextDecoder()
    let buffer = ""
    for (;;) {
      if (!this.active() || signal.aborted) return false
      const { done, value } = await reader.read()
      if (!this.active() || signal.aborted) return false
      // The server ended a healthy stream: reconnect from the position.
      if (done) return true
      buffer += decoder.decode(value, { stream: true })
      let nl = buffer.indexOf("\n")
      for (; nl >= 0; nl = buffer.indexOf("\n")) {
        const line = parseWatchLine(buffer.slice(0, nl))
        buffer = buffer.slice(nl + 1)
        if (line) this.read(line)
        // The rest of the buffer comes again on the next connection.
        if (!this.active() || signal.aborted) return false
      }
    }
  }

  private read(line: WatchLine) {
    const { conn } = this
    if (!conn) return
    if (line.error) {
      // The reserved terminal frame: a silent reconnect would hammer a
      // stream the server just closed.
      this.failed(line.error)
      return
    }
    if (line.bookmark !== undefined) {
      // The bookmark names the generation every later reconnect resumes
      // under; the seq is taken only when none was supplied.
      const joined = this.generation
      if (line.generation !== undefined) this.generation = line.generation
      // A connection opened at the head sent no generation, so the server
      // did not check the positions of the readers that joined it since.
      const lost =
        conn.at === undefined &&
        joined !== undefined &&
        joined !== this.generation
          ? [...this.readers].filter((r) => r.seen !== undefined)
          : []
      if (conn.at === undefined) {
        conn.at = line.bookmark
        this.freshAt = Date.now()
      }
      for (const reader of this.readers) reader.seen ??= conn.at
      if (lost.length)
        this.refused(
          new ApiError("compacted", "The server's history was replaced.", 410),
          lost
        )
      if (conn.outgrown) conn.ctrl.abort()
      this.rest()
    }
    const { row } = line
    if (!row) return
    conn.at = row.seq
    this.freshAt = Date.now()
    let wanted = false
    for (const reader of [...this.readers]) {
      if (!this.readers.has(reader)) continue
      const wants = !reader.kinds || reader.kinds.has(row.kind)
      wanted ||= wants
      if (reader.seen !== undefined && row.seq <= reader.seen) continue
      reader.seen = row.seq
      if (wants) reader.opts.onRow(row)
      if (!this.active()) return
    }
    // The kind of a reader that left: open again without it.
    if (!wanted) conn.ctrl.abort()
  }

  /** The position the next connection opens at: the lowest of the readers',
   * or none, the server's head. */
  private lowest(): number | undefined {
    const seen = [...this.readers].flatMap((r) => r.seen ?? [])
    return seen.length ? Math.min(...seen) : undefined
  }

  /** Before a reader of other kinds joins a stream that has been idle: the
   * newest row of the kinds followed so far, with the head it was read at.
   * Where that row was told already, every reader is at that head, and the
   * server replays nothing for the kinds that join. */
  private async catchUp(signal: AbortSignal) {
    const readers = [...this.readers]
    const joined = readers.filter((r) => r.joined)
    if (
      !joined.length ||
      joined.length === readers.length ||
      Date.now() - this.freshAt < FRESH_MS
    )
      return
    try {
      const page = await fetchChangesPage({
        first: 1,
        filter: { kinds: unionOf(joined) },
        signal,
      })
      const newest = page.changes[0]?.seq
      if (signal.aborted) return
      if (page.generation !== this.generation) return
      if (newest === undefined && page.cursor !== undefined) return
      for (const reader of joined)
        if (reader.seen === undefined || (newest ?? 0) > reader.seen) return
      for (const reader of joined)
        reader.seen = Math.max(reader.seen ?? 0, page.head)
      this.freshAt = Date.now()
    } catch {
      // The older position stands, and the server replays more from it.
    }
  }

  private signedOut() {
    this.conn?.ctrl.abort()
    const readers = [...this.readers]
    this.readers.clear()
    sessionExpired()
    for (const reader of readers) say(reader, "off", "session expired")
  }

  /** The readers at the position the connection stands at. */
  private standing(): StreamReader[] {
    const at = this.conn?.at
    return [...this.readers].filter(
      (r) => at === undefined || (r.seen !== undefined && r.seen <= at)
    )
  }

  /** The server cannot resume the position the connection stood at. The
   * readers at it are refused, each under its own RULE W; one ahead of it
   * opens again from its own. */
  private refused(
    refusal: ApiError,
    refused: readonly StreamReader[] = this.standing()
  ) {
    // Closed first: a reader opens its next watch from inside the refusal,
    // and must not join the connection that was refused.
    this.conn?.ctrl.abort()
    for (const reader of refused) this.readers.delete(reader)
    for (const reader of refused) {
      if (!this.active()) return
      if (!reader.stopped) compacted(reader, refusal)
    }
  }

  private failed(error: WatchError) {
    if (error.code === "compacted") {
      this.refused(
        new ApiError(
          "compacted",
          error.message,
          410,
          error.problems,
          error.problemDetails
        )
      )
      return
    }
    // The stream's token ended (revoked, or a sign out everywhere): the
    // session is over, as on a 401.
    if (error.code === "auth") {
      this.signedOut()
      return
    }
    this.conn?.ctrl.abort()
    const readers = [...this.readers]
    this.readers.clear()
    if (readers.length === 1 || error.code !== "validation") {
      for (const reader of readers)
        if (!reader.stopped) say(reader, "stopped", error.message)
      return
    }
    // One reader named a kind the server does not have: each asks again
    // alone, and only that one stops.
    for (const reader of readers)
      new ChangeStream().join(reader, this.generation)
  }
}

/** False once `signal` aborts. */
function stopped(signal: AbortSignal): Promise<false> {
  return new Promise((resolve) => {
    signal.addEventListener("abort", () => resolve(false), { once: true })
  })
}

function say(reader: StreamReader, status: WatchStatus, detail?: string) {
  reader.status = status
  reader.opts.onStatus?.(status, detail)
}

/** RULE W: a `compacted` within a minute of the start of the reader's last
 * recovery, by this watch or an earlier one under its key, is the failure,
 * reported as `stopped` with the server's words, never another re-list, so
 * a server that keeps refusing cannot drive a loop. One later than that is
 * a new recovery, whatever the stream delivered between. */
function compacted({ opts }: StreamReader, refusal: ApiError) {
  if (!recoverOrFail(opts.reader, refusal)) {
    opts.onStatus?.("stopped", refusal.message)
    return
  }
  opts.onStatus?.("compacted", refusal.message)
  opts.onCompacted()
}

/** The tail: follows `watch=1` (same facets as history), reports rows and
 * the connection's state, and reconnects from the last seen seq when the
 * server or a proxy drops the stream: no gap, rows arrive exactly once per
 * seq. `request` cannot carry it (the body never ends); this reads the
 * stream.
 *
 * Every watch filtered by kinds alone shares one connection, which asks for
 * all their kinds; one with another filter has its own. A page hidden for
 * `HIDDEN_GRACE_MS` closes its connections and resumes when it is shown, so
 * a row waits until then: nothing that must happen while the page is hidden
 * may hang on a watch.
 *
 * Two terminal signals stop a watch instead of reconnecting silently:
 * - HTTP 410 `compacted`: the resume cursor no longer addresses this
 *   changelog (below the retention horizon, above the head, or from a history
 *   generation the server does not hold).
 * - a terminal error control frame — a mid-stream failure sent as a problem
 *   object. The status flips to `stopped` with the problem's message. */
export function watchChanges(opts: WatchOptions): WatchHandle {
  const { kinds, ...rest } = opts.filter ?? {}
  const sharable =
    kinds?.length && Object.values(rest).every((value) => value === undefined)
  let stream: ChangeStream
  if (sharable && shared?.admits(opts)) stream = shared
  else {
    stream = new ChangeStream()
    if (sharable && !shared?.active()) shared = stream
  }
  const reader: StreamReader = {
    opts,
    kinds: sharable ? new Set(kinds) : undefined,
    stream,
    seen: opts.from,
  }
  stream.join(reader, opts.generation)
  say(reader, "connecting")
  return {
    stop: () => {
      reader.stopped = true
      reader.stream.leave(reader)
      opts.onStatus?.("off")
    },
  }
}

/** Parse a non-streaming error body without throwing — the envelope may be a
 * problem object or, from a proxy, plain text. */
async function parseBody(res: Response): Promise<unknown> {
  try {
    const text = await res.text()
    return text ? JSON.parse(text) : undefined
  } catch {
    return undefined
  }
}
