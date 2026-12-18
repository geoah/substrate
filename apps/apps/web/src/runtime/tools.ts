import {
  SubstrateClient,
  SubstrateError,
  type RecordPage,
  type SubstrateRecord,
  type WatchCursor,
} from "@substrate/client"
import {
  PAGE_MAX,
  expandNames,
  firstParam,
  nameListParam,
  orderByParam,
  streamWhereToFilter,
  whereToFilter,
  writeProperties,
} from "./arguments"
import {
  ToolRefusal,
  declarationOf,
  type KindDeclaration,
} from "./declarations"
import {
  rangeCondition,
  rangeFor,
  rangeInstants,
  rangeInstantsInZone,
  rangeUtcInstants,
  todayIso,
} from "./ranges"
import { toRow, withNumbers, type Row } from "./rows"

/** What the renderer calls a program's `Query` and `Mutation` tools with:
 * each takes one object and answers JSON. */
export type ToolProvider = Record<
  string,
  (args: Record<string, unknown>) => Promise<unknown>
>

/** The six tools a program reaches records through, by name. */
export const TOOL_NAMES = [
  "list_records",
  "get_record",
  "aggregate_records",
  "create_record",
  "update_record",
  "delete_record",
] as const

export type ToolName = (typeof TOOL_NAMES)[number]

/** What `list_records` answers: the rows, and the size of the whole
 * filtered set whatever `first` cut the rows to. With a `range`, the days
 * it meant (`YYYY-MM-DD`, both included). */
export interface RecordList {
  rows: Row[]
  count: number
  from?: string
  to?: string
}

/** What `aggregate_records` answers: one numeric row per `(bucket, group)`
 * with `start`, `end`, `date` (`YYYY-MM-DD`), `count`, group keys, and one
 * numeric column per reducer (`sum`, `avg`, `count`, `min`, `max`, ...). */
export interface AggregateRows {
  rows: Record<string, unknown>[]
  unit?: string
  from?: string
  to?: string
}

/** What a provider's tools did, as the renderer's refresh hears it: a kind
 * a program read (and the change feed's position as of that read), or a
 * kind a program wrote. */
export type ToolEvent =
  | { type: "read"; kinds: string[]; cursor?: WatchCursor }
  | { type: "wrote"; kind: string }

/** The side of a provider the renderer reads: the client its tools call,
 * the kinds they have read, and what they do as they do it. */
export interface ToolActivity {
  readonly client: SubstrateClient
  kinds(): string[]
  subscribe(listener: (event: ToolEvent) => void): () => void
  /** Whether `url` appeared verbatim in any record loaded or written through
   * this tool provider, preventing model-invented remote image URLs from
   * exfiltrating repository data through the image proxy. */
  hasImageUrl(url: string): boolean
}

const ACTIVITY = Symbol("substrate-apps.tool-activity")

/** The activity of a provider `createToolProvider` made, or undefined for
 * any other: the renderer refreshes a program only over tools it can
 * hear. */
export function toolActivity(
  provider: ToolProvider | null | undefined
): ToolActivity | undefined {
  return provider
    ? (provider as { [ACTIVITY]?: ToolActivity })[ACTIVITY]
    : undefined
}

/** A refusal in the server's own words: the problems it lists, else its
 * message. A `Mutation`'s `error` holds this text. */
function serverWords(e: unknown): Error {
  if (e instanceof SubstrateError) {
    const words = e.problems.length ? e.problems.join("; ") : e.message
    return new Error(words || `The server refused it (${e.status}).`)
  }
  return e instanceof Error ? e : new Error(String(e))
}

function args(input: unknown): Record<string, unknown> {
  return input && typeof input === "object" && !Array.isArray(input)
    ? (input as Record<string, unknown>)
    : {}
}

function idOf(value: unknown, tool: string): string {
  if (typeof value === "string" && value !== "") return value
  throw new Error(`${tool} needs the record's id.`)
}

/** The six tools under the owner's token. Every tool refuses, before
 * sending anything, a kind the repository does not declare and an
 * `internal` kind; a call the server refuses rejects with the server's own
 * words. */
export function createToolProvider(client: SubstrateClient): ToolProvider {
  const read = new Set<string>()
  const imageUrls = new Set<string>()
  const recordImageUrls = (r: SubstrateRecord) => {
    collectImageUrls(r.properties, imageUrls)
  }
  const listeners = new Set<(event: ToolEvent) => void>()
  const emit = (event: ToolEvent) => {
    if (event.type === "read") for (const k of event.kinds) read.add(k)
    for (const l of [...listeners]) l(event)
  }

  /** The declaration, read again once when the kept one lacks a property
   * the call names: the builder may have just added it. */
  async function withDeclaration<T>(
    kind: unknown,
    tool: string,
    shape: (d: KindDeclaration) => T | { unknown: string }
  ): Promise<{ declaration: KindDeclaration; value: T }> {
    let declaration = await declarationOf(client, kind, tool)
    let value = shape(declaration)
    if (isUnknown(value)) {
      declaration = await declarationOf(client, kind, tool, { fresh: true })
      value = shape(declaration)
      if (isUnknown(value)) {
        const names = [...Object.keys(declaration.properties), "title"].sort()
        throw new Error(
          `${declaration.kind} declares no property ${value.unknown}. It has ${names.join(", ")}.`
        )
      }
    }
    return { declaration, value }
  }

  /** The records an `expand` brought along that a built app may read. One
   * of an internal or undeclared kind is left behind, so its reference
   * stays `{ref}`: `expand` is no way past the guard. */
  async function readable(
    included: Record<string, SubstrateRecord>,
    tool: string
  ): Promise<{
    records: Record<string, SubstrateRecord>
    declarations: Map<string, KindDeclaration>
  }> {
    const declarations = new Map<string, KindDeclaration>()
    const disallowed = new Set<string>()
    const out: Record<string, SubstrateRecord> = {}
    for (const [ref, record] of Object.entries(included)) {
      if (disallowed.has(record.kind)) continue
      if (!declarations.has(record.kind)) {
        try {
          declarations.set(
            record.kind,
            await declarationOf(client, record.kind, tool)
          )
        } catch (e: unknown) {
          if (e instanceof ToolRefusal) {
            disallowed.add(record.kind)
            continue
          }
          throw e
        }
      }
      out[ref] = record
    }
    return { records: out, declarations }
  }

  async function list(input: Record<string, unknown>): Promise<RecordList> {
    const spanOrEmpty = rangeFor(input.range, input.period, new Date())
    if (spanOrEmpty === "empty") {
      await withDeclaration(input.kind, "list_records", (d) => {
        const where = whereToFilter(input.where, d)
        if ("unknown" in where) return where
        const order = orderByParam(input.orderBy, d)
        if ("unknown" in order) return order
        return {}
      })
      return { rows: [], count: 0 }
    }
    const days = spanOrEmpty
    const { declaration, value: shaped } = await withDeclaration(
      input.kind,
      "list_records",
      (d) => {
        const where = whereToFilter(input.where, d)
        if ("unknown" in where) return where
        const order = orderByParam(input.orderBy, d)
        if ("unknown" in order) return order
        const properties = where.properties
        if (days) {
          const dated = rangeCondition(input.date, days, d)
          if ("unknown" in dated) return dated
          if (Object.hasOwn(properties, dated.name))
            throw new ToolRefusal(
              `where and range both filter ${dated.name}: use one of them.`
            )
          properties[dated.name] = dated.condition
        }
        return { properties, orderBy: order.orderBy }
      }
    )
    const kind = declaration.kind
    const filter: Record<string, unknown> = { kinds: [kind] }
    if (Object.keys(shaped.properties).length)
      filter.properties = shaped.properties
    const search = typeof input.search === "string" ? input.search.trim() : ""
    if (search) filter.search = search
    const expand = expandNames(input.expand)
    const wanted = firstParam(input.first)
    type Page = RecordPage & {
      count?: number
      cursor?: string
      included?: Record<string, SubstrateRecord>
    }
    const records: SubstrateRecord[] = []
    const included: Record<string, SubstrateRecord> = {}
    let count: number | undefined
    let head: WatchCursor | undefined
    let after: string | undefined
    // A page holds 500 rows at most, so a longer read is several, each
    // from where the last ended.
    for (;;) {
      const page: Page = await client.json<Page>("GET", "api/v1/records", {
        query: {
          filter: JSON.stringify(filter),
          first: String(Math.min(wanted - records.length, PAGE_MAX)),
          orderBy: shaped.orderBy,
          expand: expand.length ? expand.join(",") : undefined,
          count: after ? undefined : "1",
          after,
        },
      })
      records.push(...(page.records ?? []))
      Object.assign(included, page.included ?? {})
      if (after === undefined) {
        count = typeof page.count === "number" ? page.count : undefined
        if (typeof page.head === "number" && page.generation)
          head = { seq: page.head, generation: page.generation }
      }
      after = page.cursor || undefined
      if (!after || records.length >= wanted || !page.records?.length) break
    }
    const allowed = await readable(included, "list_records")
    for (const r of records) recordImageUrls(r)
    for (const r of Object.values(allowed.records)) recordImageUrls(r)
    emit({
      type: "read",
      kinds: [kind, ...kindsOf(allowed.records)],
      cursor: head,
    })
    const expanded = new Set(expand)
    const propertiesOf = (k: string) => allowed.declarations.get(k)?.properties
    return {
      rows: records.map((r) =>
        withNumbers(
          toRow(r, expanded, allowed.records, propertiesOf),
          declaration.properties
        )
      ),
      count: count ?? records.length,
      ...(days ? { from: days.from, to: days.to } : {}),
    }
  }

  async function get(input: Record<string, unknown>): Promise<Row | null> {
    const declaration = await declarationOf(client, input.kind, "get_record")
    const kind = declaration.kind
    // A detail nobody has picked yet asks for no record.
    if (input.id === null || input.id === undefined || input.id === "")
      return null
    const id = idOf(input.id, "get_record")
    const expand = expandNames(input.expand)
    if (!expand.length) {
      const record = await client.record(kind, id)
      if (record) recordImageUrls(record)
      emit({ type: "read", kinds: [kind] })
      return record ? withNumbers(toRow(record), declaration.properties) : null
    }
    // A single-record read does not expand; a list narrowed to the one id
    // does.
    const page = await client.json<
      RecordPage & { included?: Record<string, SubstrateRecord> }
    >("GET", "api/v1/records", {
      query: {
        filter: JSON.stringify({ kinds: [kind], ids: [id] }),
        first: "1",
        expand: expand.join(","),
      },
    })
    const included = await readable(page.included ?? {}, "get_record")
    const record = page.records?.[0]
    if (record) recordImageUrls(record)
    for (const r of Object.values(included.records)) recordImageUrls(r)
    emit({ type: "read", kinds: [kind, ...kindsOf(included.records)] })
    const propertiesOf = (k: string) => included.declarations.get(k)?.properties
    return record
      ? withNumbers(
          toRow(record, new Set(expand), included.records, propertiesOf),
          declaration.properties
        )
      : null
  }

  async function declarationForWrite(
    kind: unknown,
    properties: unknown,
    tool: string
  ): Promise<KindDeclaration> {
    const declaration = await declarationOf(client, kind, tool)
    if (
      properties &&
      typeof properties === "object" &&
      !Array.isArray(properties) &&
      Object.keys(properties).some(
        (k) => !Object.hasOwn(declaration.properties, k)
      )
    ) {
      return declarationOf(client, kind, tool, { fresh: true })
    }
    return declaration
  }

  async function create(input: Record<string, unknown>): Promise<Row> {
    const declaration = await declarationForWrite(
      input.kind,
      input.properties,
      "create_record"
    )
    const properties = writeProperties(input.properties, declaration, "create")
    const record = await client.json<SubstrateRecord>(
      "POST",
      "api/v1/records",
      {
        body: { kind: declaration.kind, properties },
      }
    )
    recordImageUrls(record)
    emit({ type: "wrote", kind: declaration.kind })
    return withNumbers(toRow(record), declaration.properties)
  }

  async function update(input: Record<string, unknown>): Promise<Row> {
    const declaration = await declarationForWrite(
      input.kind,
      input.properties,
      "update_record"
    )
    const id = idOf(input.id, "update_record")
    const properties = writeProperties(input.properties, declaration, "update")
    const record = await client.patch(declaration.kind, id, properties)
    recordImageUrls(record)
    emit({ type: "wrote", kind: declaration.kind })
    return withNumbers(toRow(record), declaration.properties)
  }

  async function remove(
    input: Record<string, unknown>
  ): Promise<{ deleted: true }> {
    const declaration = await declarationOf(client, input.kind, "delete_record")
    const id = idOf(input.id, "delete_record")
    await client.delete(declaration.kind, id)
    emit({ type: "wrote", kind: declaration.kind })
    return { deleted: true }
  }

  async function aggregate(
    input: Record<string, unknown>
  ): Promise<AggregateRows> {
    const property =
      typeof input.property === "string" ? input.property.trim() : ""
    const metric = typeof input.metric === "string" ? input.metric.trim() : ""
    if (!property && !metric)
      throw new ToolRefusal(
        "aggregate_records needs property (on a collection) or metric (on observations)."
      )
    if (property && metric)
      throw new ToolRefusal(
        "aggregate_records takes property or metric, not both."
      )

    const now = new Date()
    const spanOrEmpty = rangeFor(input.range, input.period, now)
    const bucket = parseBucket(input.bucket, input.timezone)
    const reducers = parseReducers(input.reducers)
    const groupBy = nameListParam(
      input.groupBy,
      "groupBy takes a property name or a list of them."
    )
    const unit =
      typeof input.unit === "string" && input.unit.trim()
        ? input.unit.trim()
        : undefined
    let fill: string | undefined
    if (input.fill !== undefined && input.fill !== null && input.fill !== "") {
      if (input.fill !== "zero")
        throw new ToolRefusal(
          'fill takes "zero", not ' + JSON.stringify(input.fill) + "."
        )
      fill = "zero"
    }

    const rawAnchor =
      input.anchor !== undefined && input.anchor !== null && input.anchor !== ""
        ? input.anchor
        : input.date
    const anchor =
      typeof rawAnchor === "string" && rawAnchor.trim()
        ? rawAnchor.trim()
        : undefined
    if (
      rawAnchor !== undefined &&
      rawAnchor !== null &&
      rawAnchor !== "" &&
      !anchor
    ) {
      throw new ToolRefusal("anchor takes a date or datetime property name.")
    }

    let watchedKind: string
    let anchorIsDate = false
    const agg: Record<string, unknown> = { reducers }
    const filter: Record<string, unknown> = {}

    if (property) {
      const shaped = await withDeclaration(
        input.kind,
        "aggregate_records",
        (d) => {
          if (!Object.hasOwn(d.properties, property))
            return { unknown: property }
          if (anchor && !BUILTIN_ANCHORS.has(anchor)) {
            if (!Object.hasOwn(d.properties, anchor)) return { unknown: anchor }
            const anchorType = d.properties[anchor].type
            if (anchorType !== "date" && anchorType !== "datetime")
              throw new ToolRefusal(
                `anchor takes a date or datetime property, and ${anchor} is ${anchorType}.`
              )
          }
          for (const g of groupBy) {
            if (!Object.hasOwn(d.properties, g)) return { unknown: g }
          }
          const where = whereToFilter(input.where, d)
          if ("unknown" in where) return where
          return { properties: where.properties }
        }
      )
      if (spanOrEmpty === "empty") return { rows: [] }
      watchedKind = shaped.declaration.kind
      anchorIsDate =
        !!anchor &&
        !BUILTIN_ANCHORS.has(anchor) &&
        shaped.declaration.properties[anchor]?.type === "date"
      filter.kinds = [watchedKind]
      if (Object.keys(shaped.value.properties).length)
        filter.properties = shaped.value.properties
      const propBody: Record<string, unknown> = { name: property }
      if (anchor) propBody.anchor = anchor
      if (groupBy.length) propBody.groupBy = groupBy
      agg.property = propBody
    } else {
      const rawMetricParts = metric.split("/")
      if (rawMetricParts.length >= 4) {
        const metricKind = rawMetricParts.slice(0, 3).join("/")
        await declarationOf(client, metricKind, "aggregate_records")
      } else if (
        rawMetricParts.length !== 2 ||
        rawMetricParts.some((s) => !s)
      ) {
        throw new ToolRefusal(
          `metric "${metric}" is not a metric reference (<package>/<name> or <authority>/<package>/<kind>/<id>).`
        )
      }
      const hasKind =
        input.kind !== undefined && input.kind !== null && input.kind !== ""
      const kindArg = hasKind
        ? input.kind
        : "substrate.reamde.dev/observations/observation"
      const declaration = await declarationOf(
        client,
        kindArg,
        "aggregate_records"
      )
      const streamProperties = streamWhereToFilter(input.where)
      if (spanOrEmpty === "empty") return { rows: [] }
      watchedKind = declaration.kind
      if (hasKind) filter.kinds = [watchedKind]
      if (Object.keys(streamProperties).length)
        filter.properties = streamProperties
      const metricRef =
        rawMetricParts.length === 2
          ? `substrate.reamde.dev/observations/metric/${metric}`
          : metric
      agg.metric = { ref: metricRef }
      if (groupBy.length) agg.groupBy = groupBy
    }

    const days = spanOrEmpty
    if (days) {
      if (anchorIsDate && (!bucket || !("calendar" in bucket))) {
        agg.range = rangeUtcInstants(days)
      } else if (
        bucket &&
        "calendar" in bucket &&
        typeof bucket.timezone === "string"
      ) {
        agg.range = rangeInstantsInZone(days, bucket.timezone)
      } else {
        agg.range = rangeInstants(days)
      }
    } else if (bucket) {
      const calendar =
        "calendar" in bucket && typeof bucket.calendar === "string"
          ? bucket.calendar
          : undefined
      if (calendar !== "month") {
        throw new ToolRefusal(
          `aggregate_records cannot use range "all" with bucket ${JSON.stringify(input.bucket)}: pick a bounded range (such as "30d", "90d", or "12m") or bucket by "month".`
        )
      }
      const today = todayIso(now)
      const tomorrow = rangeInstants({ from: today, to: today }).lt
      agg.range = { gte: "1970-01-01T00:00:00Z", lt: tomorrow }
    } else {
      agg.range = { gte: "0001-01-01T00:00:00Z", lt: "9999-12-31T23:59:59Z" }
    }
    if (bucket) agg.bucket = bucket
    if (unit) agg.unit = unit
    if (fill) agg.fill = fill

    interface WireAggregateResponse {
      unit?: string
      rows?: {
        start: string
        end: string
        count: number
        group?: {
          source?: string
          about?: string
          code?: string
          metric?: string
          channel?: string
          statistic?: string
          currency?: string
          properties?: Record<string, string>
        }
        values?: {
          reducer: string | Record<string, unknown>
          value: string | null
          code?: string
          comparator?: string
        }[]
      }[]
      head?: { changelog?: number; generation?: string }
    }

    const res = await client.json<WireAggregateResponse>(
      "GET",
      "api/v1/records",
      {
        query: {
          aggregate: JSON.stringify(agg),
          filter: Object.keys(filter).length
            ? JSON.stringify(filter)
            : undefined,
        },
      }
    )

    const cursor: WatchCursor | undefined =
      typeof res.head?.changelog === "number" && res.head.generation
        ? { seq: res.head.changelog, generation: res.head.generation }
        : undefined
    emit({ type: "read", kinds: [watchedKind], cursor })

    const rows: Record<string, unknown>[] = (res.rows ?? []).map((r) => {
      const out: Record<string, unknown> = {
        start: r.start,
        end: r.end,
        date: typeof r.start === "string" ? r.start.slice(0, 10) : "",
        count: r.count,
      }
      if (r.group) {
        if (r.group.properties) {
          for (const [k, val] of Object.entries(r.group.properties)) {
            if (!RESERVED_ROW_KEYS.has(k)) out[k] = val
          }
        }
        for (const k of [
          "source",
          "about",
          "code",
          "metric",
          "channel",
          "statistic",
          "currency",
        ] as const) {
          if (r.group[k] !== undefined) out[k] = r.group[k]
        }
      }
      const usedKeys = new Set<string>()
      for (const v of r.values ?? []) {
        const key = reducerKey(v.reducer, usedKeys)
        usedKeys.add(key)
        if (v.value !== null && v.value !== undefined) {
          const n = Number(v.value)
          out[key] = Number.isNaN(n) ? v.value : n
        } else if (v.code !== undefined) {
          out[key] = v.code
        } else {
          out[key] = null
        }
        if (v.comparator) out[`${key}_comparator`] = v.comparator
      }
      return out
    })

    return {
      rows,
      ...(res.unit ? { unit: res.unit } : {}),
      ...(days ? { from: days.from, to: days.to } : {}),
    }
  }

  const wrap =
    <T>(run: (input: Record<string, unknown>) => Promise<T>) =>
    async (input: Record<string, unknown>): Promise<T> => {
      try {
        return await run(args(input))
      } catch (e) {
        throw serverWords(e)
      }
    }

  const provider: ToolProvider = {
    list_records: wrap(list),
    get_record: wrap(get),
    aggregate_records: wrap(aggregate),
    create_record: wrap(create),
    update_record: wrap(update),
    delete_record: wrap(remove),
  }
  const activity: ToolActivity = {
    client,
    kinds: () => [...read],
    subscribe(listener) {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
    hasImageUrl: (url) => imageUrls.has(url.trim()),
  }
  // A symbol key: the renderer lists a function map's tools by its string
  // keys, and this is no tool.
  Object.defineProperty(provider, ACTIVITY, { value: activity })
  return provider
}

const BUILTIN_ANCHORS = new Set([
  "at",
  "endsAt",
  "dueAt",
  "createdAt",
  "updatedAt",
])

const RESERVED_ROW_KEYS = new Set([
  "start",
  "end",
  "date",
  "count",
  "source",
  "about",
  "code",
  "metric",
  "channel",
  "statistic",
  "currency",
  "__proto__",
  "constructor",
  "prototype",
])

function isUnknown(value: unknown): value is { unknown: string } {
  return (
    !!value &&
    typeof value === "object" &&
    typeof (value as { unknown?: unknown }).unknown === "string"
  )
}

function kindsOf(included: Record<string, SubstrateRecord>): string[] {
  return [...new Set(Object.values(included).map((r) => r.kind))]
}

function collectImageUrls(value: unknown, into: Set<string>, depth = 0): void {
  if (depth > 8 || value == null) return
  if (typeof value === "string") {
    const trimmed = value.trim()
    if (/^https:\/\//i.test(trimmed)) into.add(trimmed)
    return
  }
  if (Array.isArray(value)) {
    for (const item of value) collectImageUrls(item, into, depth + 1)
    return
  }
  if (typeof value === "object") {
    for (const v of Object.values(value as Record<string, unknown>)) {
      collectImageUrls(v, into, depth + 1)
    }
  }
}

const CALENDAR_BUCKETS = new Set(["hour", "day", "week", "month"])

function localTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC"
  } catch {
    return "UTC"
  }
}

function parseBucket(
  bucket: unknown,
  timezone: unknown
): Record<string, unknown> | undefined {
  if (bucket === undefined || bucket === null || bucket === "") return undefined
  if (typeof bucket !== "string")
    throw new ToolRefusal(
      'bucket takes "hour", "day", "week", "month", or an ISO 8601 duration such as "PT15M".'
    )
  const trimmed = bucket.trim()
  if (CALENDAR_BUCKETS.has(trimmed)) {
    const tz =
      typeof timezone === "string" && timezone.trim()
        ? timezone.trim()
        : localTimezone()
    return { calendar: trimmed, timezone: tz }
  }
  if (trimmed.startsWith("P")) return { every: trimmed }
  throw new ToolRefusal(
    `bucket takes "hour", "day", "week", "month", or an ISO 8601 duration, not "${bucket}".`
  )
}

function parseReducers(reducers: unknown): unknown[] {
  if (reducers === undefined || reducers === null || reducers === "")
    return ["count"]
  if (typeof reducers === "string") {
    const list = nameListParam(
      reducers,
      'reducers takes a list of reducer names such as ["count", "sum", "avg"].'
    )
    return list.length ? list : ["count"]
  }
  if (!Array.isArray(reducers))
    throw new ToolRefusal(
      'reducers takes a reducer name or list such as ["sum", "count"].'
    )
  const out = reducers.filter((r) => r !== null && r !== undefined && r !== "")
  return out.length ? out : ["count"]
}

function reducerKey(reducer: unknown, usedKeys: ReadonlySet<string>): string {
  let base = "value"
  if (typeof reducer === "string") {
    base = reducer
  } else if (reducer && typeof reducer === "object") {
    const obj = reducer as Record<string, unknown>
    if (Object.hasOwn(obj, "percentile")) {
      const p = Number(obj.percentile)
      if (!Number.isNaN(p)) {
        const pct = Number((p * 100).toFixed(4))
        base = `p${String(pct).replace(".", "_")}`
      }
    } else if (
      Object.hasOwn(obj, "durationIn") &&
      Array.isArray(obj.durationIn)
    ) {
      base = !usedKeys.has("durationIn")
        ? "durationIn"
        : `durationIn_${obj.durationIn.map((x) => String(x).replace(".", "_")).join("_")}`
    } else if (
      Object.hasOwn(obj, "timeInState") &&
      Array.isArray(obj.timeInState)
    ) {
      base = !usedKeys.has("timeInState")
        ? "timeInState"
        : `timeInState_${obj.timeInState.map(String).join("_")}`
    } else {
      const first = Object.keys(obj)[0]
      if (first) base = first
    }
  }
  if (!usedKeys.has(base)) return base
  let i = 2
  while (usedKeys.has(`${base}_${i}`)) i++
  return `${base}_${i}`
}
