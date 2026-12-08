/** Wire shapes for the substrate REST surface (`/api/v1`). Timestamps are
 * RFC 3339 strings.
 *
 * A record's identity is the pair **(kind, id)**: an id is unique only within
 * its kind, so nothing here addresses a record by bare id. A KIND is a
 * reference, `<authority>/<package>/<name>` in full: the wire carries no bare
 * `<name>` (records 0098, 0101). There is NO tenant and NO group: one user
 * owns one repository, and authorities replace the old group concept. */

/** The closed set of codes the server answers with, in `error.code`. Clients
 * switch on it. errorcodes.golden.json is the server's list, and
 * errorcodes.golden.test.ts holds this union to it. */
export type ServerErrorCode =
  | "auth"
  | "bad_request"
  | "compacted"
  | "conflict"
  | "forbidden"
  | "function_failed"
  | "guard"
  | "internal"
  | "lossy"
  | "not_found"
  | "parked"
  | "rate_limited"
  | "totp_required"
  | "unavailable"
  | "validation"

/** The codes the console makes up itself, for a failure that arrived without
 * one of the server's: `network` where nothing answered, and `unsupported`
 * for a 501, which is an older server's answer to a verb it does not
 * implement. No server writes either into an envelope. */
export type ClientErrorCode = "network" | "unsupported"

/** What an `ApiError` carries: the server's code where the envelope had one,
 * else the console's own. */
export type ErrorCode = ServerErrorCode | ClientErrorCode

/** The closed set of `reason`s that narrow an error code for a client that
 * acts on the case. `observed_rederiving` rides an `unavailable` (503): the
 * aggregate read selects an observed index the server is re-deriving.
 * `key_refused` rides an `unavailable` (503) too: the vendor refused the key
 * a model call carried, and the message names the vendor and the card to add
 * a working key on. `quota` rides a `guard` (403): the repository's allowance
 * from the operator for the UTC day is used up, and the message names the
 * site and when it resets. `stale_revision` rides a `validation` (422): the
 * write's `revision` is below the stored one, so a newer write landed first
 * and this one never will. `in_doubt` rides an `internal` (500) or an
 * `unavailable` (503): the write may have landed, because the server lost the
 * database's answer to its commit or a step after it failed.
 * `first_attempt_running` and `first_attempt_landed` ride a `conflict` (409)
 * on a request repeated under an Idempotency-Key: this request did not run,
 * and the first attempt either has not answered yet or landed with an
 * outcome too large to keep, whose record the message names. `set_aside`
 * rides an `unavailable` (503): the server found the repository damaged when
 * it started and serves it again only after its operator repairs it and
 * restarts the server. `repository_required` rides a `conflict` (409) on a
 * sign-in: the person opens several repositories and named none, and the
 * refusal lists them in `repositories` (decision 0274). `not_permitted` rides
 * a `forbidden` (403): no rule of the roles the person holds allows it, where
 * an app's scope refusal carries no reason (decision 0276). `thread_busy` and
 * `nothing_to_continue` ride a `conflict` (409) on a chat message or a
 * continue: a turn is running on the thread, or its last turn finished and
 * there is nothing to take up (decision 0312). `message_id_taken` rides a
 * `conflict` (409) on a chat message: its `messageId` names a record that is
 * not this message, so it goes again under a new id. An agent run names why
 * it was refused or failed (decision 0315): `turn_cap` on a `conflict`,
 * `spend_cap` on a `guard`, `provider_key_missing` on a `validation`, and a
 * provider's failure of an agent call, named for the cause its thread
 * settled with (`provider_rate_limited`, `provider_billing`,
 * `provider_overloaded`, `provider_unavailable` and `model_unavailable` on
 * `unavailable`; `context_too_long` and `provider_rejected` on
 * `validation`). */
export type ErrorReason =
  | "observed_rederiving"
  | "key_refused"
  | "quota"
  | "stale_revision"
  | "in_doubt"
  | "first_attempt_running"
  | "first_attempt_landed"
  | "set_aside"
  | "repository_required"
  | "not_permitted"
  | "thread_busy"
  | "nothing_to_continue"
  | "message_id_taken"
  | "turn_cap"
  | "spend_cap"
  | "provider_key_missing"
  | "provider_rate_limited"
  | "provider_billing"
  | "provider_overloaded"
  | "provider_unavailable"
  | "provider_rejected"
  | "model_unavailable"
  | "context_too_long"
  | "no_relay"
  | "push_off"

/** One validation problem, split into the input it concerns and the message.
 * The server derives it from the `problems` string list (`props.name: required`
 * becomes `{path: "props.name", message: "required"}`), so a form maps a
 * problem to a field without parsing prose. `problems` stays beside it. */
export interface ProblemDetail {
  path: string
  message: string
}

/** The refusal inside the REST error envelope (`substrate.ErrorPayload`,
 * served as `{error: ErrorPayload}`). `head` and `generation` ride a
 * `compacted` refusal only: the changelog head and history generation to
 * re-list from and resume at. `reason` narrows the code where a client acts
 * on the case; a reason the console does not know is read as its code. */
export interface ErrorPayload {
  code: ServerErrorCode
  reason?: ErrorReason
  message: string
  problems?: string[]
  problemDetails?: ProblemDetail[]
  head?: number
  generation?: string
  /** The repositories a person may open, on a sign-in refused with
   * `repository_required`: one of them goes in the request's `repository`. */
  repositories?: RepositoryChoice[]
}

/** The body every refused request answers with (`substrate.ErrorEnvelope`):
 * the refusal under `error`, and nothing beside it. */
export interface ErrorEnvelope {
  error: ErrorPayload
}

/** The one error shape every call rejects with: the REST envelope's
 * `{code, message, problems, problemDetails}` plus the HTTP status that
 * carried it. */
export class ApiError extends Error {
  code: ErrorCode
  status: number
  problems: string[]
  problemDetails: ProblemDetail[]
  retryAfter?: number
  reason?: ErrorReason
  /** The repositories to pick from, on a sign-in refused with
   * `repository_required`. */
  repositories?: RepositoryChoice[]

  constructor(
    code: ErrorCode,
    message: string,
    status: number,
    problems: string[] = [],
    problemDetails: ProblemDetail[] = [],
    retryAfter?: number,
    reason?: ErrorReason,
    repositories?: RepositoryChoice[]
  ) {
    super(message)
    this.name = "ApiError"
    this.code = code
    this.status = status
    this.problems = problems
    this.problemDetails = problemDetails
    this.retryAfter = retryAfter
    this.reason = reason
    this.repositories = repositories
  }
}

/** One record as every read serves it (`substrate.Record`). Everything authored
 * lives in `properties` (title/state included); `marks` arrives only on a
 * single-record read.
 *
 * NAME NOTE: the server calls this `Record`; TypeScript already owns that name
 * for its `Record<K, V>` utility type, and shadowing it here would poison every
 * `Record<string, unknown>` in the console. `SubstrateRecord` is the same thing
 * with the collision avoided. */
export interface SubstrateRecord {
  id: string
  /** The record's kind reference. */
  kind: string
  /** Present only when the id the read was addressed by was not the canonical
   * one (the record came back through a merge trail). */
  canonicalId?: string
  properties: Record<string, unknown>
  labels: Record<string, unknown>
  annotations?: Record<string, unknown>
  /** The edit counter a write asserts with `ifVersion`. */
  version: number
  /** The version of the kind declaration the record's data was last written
   * under (the kind's own pin, else its package's). Absent when the record has
   * not been written since the stamp existed. Server-set. */
  kindVersion?: number
  createdAt: string
  updatedAt: string
  deletedAt?: string
  finalizers?: string[]
  /** The ids this record used to live under, left by merges and server-set. */
  formerIds?: string[]
  /** Each property's mark (decision 0284). */
  marks?: Record<string, PropertyMark>
  /** The source records whose mapping-owned subject slot points at this one,
   * ordered by kind then id. Arrives only on a single-record read, and is
   * ABSENT — never an empty array — on a kind no recordmapping targets, so
   * "nothing maps onto this kind" and "nothing has linked yet" read the
   * same way they do on the server (decision 0088). */
  linkedFrom?: LinkedRecord[]
  /** What remains of erasing the record's history, on a permanent delete's
   * reply alone (decision 0304). */
  erasure?: Erasure
  /** Set on an occurrence a window read COMPUTED from a series' rule rather
   * than read from a stored row: the series' kind, the id `<seriesId>_<slot>`,
   * the series' properties with the slot in its temporal columns and
   * `recurrenceOf`/`originalAt` filled, version 0. Writing the envelope back at
   * its id materializes it as an override. */
  computed?: boolean
}

/** Where erasing one record's history stands (decision 0304). */
export interface Erasure {
  kind: string
  id: string
  live: boolean
  pending: boolean
  since?: string
  waits?: ErasureWait[]
  held?: string
  /** The line that does not verify the erasure is held on. */
  damaged?: number
  /** Every other record the permanent delete purged with this one, by path. */
  purged?: string[]
  /** How many records it owned the delete tombstoned for the sweep: deleted
   * with it, each keeping its own history unless the server forgets old
   * deletions. */
  tombstoned?: number
  /** Each record whose copy of a value the erasure leaves, and why. */
  kept?: ErasureKept[]
}

/** A record whose copy of a value an erasure leaves, by path, and why. */
export interface ErasureKept {
  record: string
  why: string
}

/** An enabled trigger an erasure waits for. */
export interface ErasureWait {
  trigger: string
  cursor: number
  since: string
}

/** One inbound mapping-owned link (`substrate.LinkedRecord`): a source record
 * whose synthesised subject slot points at the record being read, and the
 * recordmapping that owns that slot. `ref` is the source's record path and
 * `kind` the same kind said on its own, because grouping by it is what a
 * reader does with the list. */
export interface LinkedRecord {
  ref: string
  kind: string
  /** The source record's display title; absent where it has none. */
  title?: string
  /** The subject slot on the source kind, which the mapping named. */
  property: string
  /** The recordmapping's identity, `<authority>/<package>/<name>`. */
  mapping: string
}

/** The one reserved key of a reference value. Every reference is SERVED as an
 * object holding the referent's `"<kind>/<id>"` path under `ref`, with each
 * declared link property beside it, whether or not the declaration declares any
 * (`internal/engine/validate.go`, decision 0044). The bare path string is
 * accepted on WRITE as shorthand and normalized by the server; nothing serves
 * it. */
export const REFERENCE_KEY = "ref"

/** Read one reference value as its path plus whatever link data rides with it.
 * `undefined` for a value that is neither shape. A reader renders that raw
 * rather than inventing a pointer.
 *
 * It reads BOTH shapes and keeps doing so: the object is what the server
 * serves, and the string arm covers an authored document being checked before
 * it is sent, plus any row written before the one-shape rule landed. */
export function readReference(
  value: unknown
): { path: string; properties: Record<string, unknown> } | undefined {
  if (typeof value === "string") {
    return value ? { path: value, properties: {} } : undefined
  }
  if (!value || typeof value !== "object" || Array.isArray(value)) {
    return undefined
  }
  const held = value as Record<string, unknown>
  const path = held[REFERENCE_KEY]
  if (typeof path !== "string" || !path) return undefined
  const properties: Record<string, unknown> = {}
  for (const [key, held_] of Object.entries(held)) {
    if (key !== REFERENCE_KEY) properties[key] = held_
  }
  return { path, properties }
}

/** One record, linked the way a stored reference links it
 * (`substrate.RecordLink`). */
export interface RecordLink {
  ref: string
}

/** One property's mark (`substrate.PropertyMark`, decision 0284): whether
 * sync leaves the value alone, and where it came from. Every field is
 * omitted at its zero value. */
export interface PropertyMark {
  /** Sync leaves the value alone. Stored when the value was written: a
   * person's, an app's, a function's and an agent's direct write pins. */
  pinned?: boolean
  /** The actor record that wrote the value directly; absent on a value sync
   * wrote. */
  setBy?: RecordLink
  /** The actor record `setBy` acted for, where it acted for one. */
  onBehalfOf?: RecordLink
  /** The source records whose offers back the value. */
  derivedFrom?: RecordLink[]
  /** When the value was set. */
  setAt?: string
  alternatives?: PropertyAlternative[]
}

/** What one live source record offers where it differs from the stored
 * value (`substrate.PropertyAlternative`). */
export interface PropertyAlternative {
  /** The source record the offer is read from; absent only where the read's
   * grant hides that record's kind. */
  derivedFrom?: RecordLink
  value: unknown
  /** The source record's last change. */
  updatedAt: string
}

/** The pin and release body (`substrate.MarkInput`). */
export interface MarkInput {
  properties: string[]
  ifVersion?: number
}

/** The create/upsert write body (`substrate.PutInput`). `kind` is the full
 * kind reference, and it is what `POST /api/v1/records` reads to place the
 * record; on a PUT at a record path the URL has already said it. `id` is the
 * writer's own choice, refused on the POST (a chosen id is a PUT). */
export interface PutInput {
  kind?: string
  id?: string
  properties?: Record<string, unknown>
  labels?: Record<string, unknown>
  annotations?: Record<string, unknown>
  ifVersion?: number
}

/** One keyset page of a records list (`substrate.Page`). `cursor` is the
 * OPAQUE continuation token — store it and resend it VERBATIM as `after=` for
 * the next page; it is omitted once the walk is exhausted. `head` is the
 * changelog head seq at the page's snapshot and `generation` the history
 * generation it belongs to (open `records?watch=1&from={head}&generation=
 * {generation}` for a gapless handoff). The server has NO offset. */
export interface Page<T = SubstrateRecord> {
  records: T[]
  cursor?: string
  head: number
  generation: string
  /** The referents `expand=` asked for, keyed by record path
   * (`<kind>/<id>`), each once however many rows point at it. A dangling
   * pointer has no entry. */
  included?: Record<string, SubstrateRecord>
  /** On a `filter.referencing` read: for each record on the page, keyed by
   * its record path, every site at which it points at a target. */
  matches?: Record<string, ReferenceSite[]>
  /** On a window read (`at` bounded on both ends): each series the expansion
   * could not read, named; the page stands without it. */
  problems?: OccurrenceProblem[]
  /** The size of the whole filtered set, when the read asked `count=1`;
   * absent otherwise, and from a server that predates the parameter. */
  count?: number
}

/** A ranked read's answer (`substrate.RankedPage`, `GET /records?q=`): the
 * records in rank order, each one's per-arm scores keyed by record path, and
 * how many (record, property) pairs the semantic index still has to embed. No
 * cursor, head or generation: a ranking has no keyset and opens no snapshot. */
export interface RankedPage {
  records: SubstrateRecord[]
  scores: Record<string, Scores>
  pending: number
  /** The lexical arm stopped short of ranking every match by BM25F (a
   * bounded read of a common query's matches, or its time budget, before the
   * relaxed top-up or while scoring); `note` says which and how to narrow the
   * query. Absent when the ranking is whole. */
  capped?: boolean
  note?: string
}

/** One hit's raw per-arm scores (`substrate.Scores`): the BM25F sum for the
 * lexical arm (unbounded), or ts_rank in (0, 1) when the page is capped
 * because scoring ran out of the search budget; cosine similarity for the
 * semantic one; absent where an arm did not rank. */
export interface Scores {
  lexical?: number
  semantic?: number
}

/** The envelope every OPERATIONAL list answers with — tokens, the catalog,
 * trigger and bundle status, parked deliveries, trait implementors. `items`
 * holds the whole set today; `cursor` is reserved so keyset pagination lands
 * as a filled field, not a reshaped body (decision 0036). The record, history
 * lists keep their own `Page`. */
export interface OperationalList<T> {
  items: T[]
  cursor?: string
}

/** One enabled trigger's stance on one change row; omitted entirely when the
 * trigger cannot fire on the row. `trigger` is the trigger record's id,
 * `callable` what it invokes; `error` rides along on `parked` only. */
export interface ChangeTrigger {
  trigger: string
  callable: string
  state: "pending" | "processed" | "parked"
  error?: string
}

/** One record a change moved (`substrate.AffectedRecord`, decision 0061).
 * `version` is what the record reached in this entry, absent on a purge and
 * on an entry written before the effects recorded one; `deleted` is true when
 * the entry tombstoned or purged it. A client keeping a copy fetches the
 * record, or drops it when `deleted`. */
export interface AffectedRecord {
  kind: string
  id: string
  version?: number
  deleted?: boolean
  /** The record's state entry: the entry stands for the record's earlier
   * entries, which a compaction replaced, and their values are not kept
   * (decision 0296). Since the changefeed's revision 2. */
  state?: boolean
  /** What the entry did to each property, before and after, in name order.
   * Only on a read that asked (`values=1`, decision 0135) from a server that
   * knows it; absent otherwise, so its absence is never "nothing changed". */
  properties?: PropertyChange[]
}

/** One property an entry moved (`substrate.PropertyChange`). `before` is
 * absent where the record held no value, `after` where the entry cleared it;
 * a sensitive property reads `<redacted>` on both sides. `beforeUnknown`
 * marks a before the server could not derive, which is not "there was none".
 * `renamedFrom` is the old name where the entry moved the value to `name`
 * under a declaration's rename (decision 0114); `before` is then the value
 * the old name held, and the old name has no entry of its own. */
export interface PropertyChange {
  name: string
  renamedFrom?: string
  before?: unknown
  after?: unknown
  beforeUnknown?: boolean
}

/** One changelog entry as the server serializes it (`substrate.Change`). */
export interface Change {
  seq: number
  ts: string
  /** The id of the `substrate.reamde.dev/core/actor` record that wrote the
   * entry (decision 0270). */
  actor: string
  /** The id of the actor record the write acted for: the person behind an
   * app's write, or behind installed code a person's request started. */
  onBehalfOf?: string
  /** The id of the token record the write stood behind: a person's or an
   * app's. Only the owner's reads carry it. */
  token?: string
  op: string
  recordId: string
  /** The changed record's kind reference. */
  kind: string
  payload?: Record<string, unknown>
  /** The public change event: every record the entry moved, the addressed
   * one included, a merge's loser and a collection's purges beside it. */
  affected?: AffectedRecord[]
  /** The entry's chain hash, hex: a receipt checkable against the operator's
   * `repository verify` output. Absent only on an entry written before the
   * chain existed and not yet backfilled. */
  hash?: string
}

/** One series a window read could not expand (a rule too dense, an unknown
 * timezone, an anchorless rule), named on the page's `problems`; the rest of
 * the page stands. */
export interface OccurrenceProblem {
  kind: string
  id: string
  message: string
}

/** One reducer of the aggregate read: a bare name, or an object naming one
 * reducer with its argument (`{percentile: 0.05}`, `{durationIn: [95, 114]}`,
 * `{timeInState: ["open"]}`). A value's `reducer` is spelled as the request
 * spelled it. */
export type AggregateReducer =
  | string
  | { percentile: number }
  | { durationIn: number[] }
  | { timeInState: string[] }

/** Where an aggregate reads from: raw points, vendor `summary` points, or
 * raw where a bucket is covered and the summary otherwise. */
export type AggregateFrom = "raw" | "summaries" | "prefer-raw"

/** A stream key a result may be grouped by; `statistic` on a read from
 * summaries only. */
export type AggregateGroupKey =
  "source" | "about" | "code" | "metric" | "channel" | "statistic"

/** The `aggregate` parameter of `GET /records` (`substrate.Aggregate`,
 * decision 0161). Exactly one of `metric`, `metrics` and `property`, except
 * the latest read (`latest: true`), which may name none. */
export interface Aggregate {
  metric?: AggregateMetric
  /** Up to 16 metrics read over one range, bucket, groupBy and sources
   * policy, each with its own unit, reducers, from and statistic; every row
   * names its metric in `group.metric`. */
  metrics?: AggregateMetricRead[]
  property?: AggregateProperty
  /** Each group's newest point instead of buckets: no range, bucket or
   * reducers. */
  latest?: boolean
  /** `raw` by default. */
  from?: AggregateFrom
  range?: AggregateRange
  bucket?: AggregateBucket
  groupBy?: AggregateGroupKey[]
  reducers?: AggregateReducer[]
  sources?: AggregateSources
  /** A unit of the linear component of the metric's unit (or the
   * property's). */
  unit?: string
  /** The unit `durationIn` and `timeInState` answer their times in. */
  durationUnit?: string
  /** An ISO 8601 duration capping a gauge's hold. */
  maxGap?: string
  /** `zero`: a bucket a series holds no row in answers zero. */
  fill?: string
  rolling?: AggregateRolling
  budget?: AggregateBudget
}

export interface AggregateMetric {
  ref: string
}

/** One metric of a several-metric read. `unit` defaults to the metric
 * record's, `durationUnit`, `reducers` and `from` to the read's; `statistic`
 * names the one summary statistic its summaries are read at. */
export interface AggregateMetricRead {
  ref: string
  unit?: string
  durationUnit?: string
  reducers?: AggregateReducer[]
  from?: AggregateFrom
  statistic?: string
}

export interface AggregateProperty {
  name: string
  /** The datetime property placing a record in time; `at` by default. */
  anchor?: string
  /** The declared int property holding each record's UTC offset in minutes
   * at its anchor, which the recorded-local calendar places it by. */
  utcOffset?: string
  /** Declared string, enum or reference properties to group the records
   * by, each row naming its values in `group.properties`. */
  groupBy?: string[]
  /** Chooses among records several sources wrote of one thing. */
  sources?: AggregateRecordSources
}

/** The records' source policy: `separate` (every record, the default) or
 * `priority`, which drops a record whose `[at, endsAt)` overlaps a record of
 * a higher-ranked source, the `match` properties equal. `property` names
 * the records' declared property holding their source, and `order` ranks
 * its values, first highest. */
export interface AggregateRecordSources {
  policy?: string
  order?: string[]
  property?: string
  match?: string[]
}

/** The half-open range [gte, lt), RFC 3339 instants. */
export interface AggregateRange {
  gte: string
  lt: string
  /** `gte` and `lt` name whole recorded-local dates (dates, or midnights
   * whose date is read as written): a day's row is in range where the date
   * its own UTC offset names is. A recorded-local day read's only. */
  recordedLocal?: boolean
}

/** One of the four time modes: `every` (+ `origin`), `calendar` with a
 * `timezone`, `calendar` alone (the recorded-local calendar), or `records`. */
export interface AggregateBucket {
  every?: string
  origin?: string
  /** `hour`, `day`, `week` or `month`. */
  calendar?: string
  timezone?: string
  /** The zone the recorded-local calendar places a value written without a
   * UTC offset by; without it such a value is refused. */
  fallbackTimezone?: string
  weekStart?: string
  /** Where a value with a span lands: `start` or `end`, the bucket its last
   * instant lies in, so a night lands on the day it ends. Absent, the
   * metric's `bucketPlace` decides. */
  place?: string
  records?: AggregateRecords
}

export interface AggregateRecords {
  filter: RecordFilter
  /** Keeps one source's record where several sources' records overlap. */
  sources?: AggregateRecordSources
  /** The properties a row's start and end are written at. */
  utcOffsets?: AggregateRecordOffsets
}

/** The records' declared int properties holding their UTC offset in minutes
 * where they start and end (`end` is `start`'s where absent); a record
 * holding none is written at the range's offset. */
export interface AggregateRecordOffsets {
  start: string
  end?: string
}

/** `separate` (the default), or `priority` with `order`. */
export interface AggregateSources {
  policy?: string
  order?: string[]
}

/** A window of `buckets` buckets ending at the row's own (`through`
 * `current`, the default) or at the one before it (`previous`). */
export interface AggregateRolling {
  buckets: number
  reducers?: AggregateReducer[]
  through?: string
}

export interface AggregateBudget {
  maxBuckets?: number
  maxSamples?: number
  maxGroups?: number
}

/** The `downsample` parameter: `points` columns, each first, last, min and
 * max (M4). Refused beside `reducers`, `rolling` and `fill`. */
export interface Downsample {
  points: number
}

/** The one answer of an aggregate read (`substrate.AggregateResult`). */
export interface AggregateResult {
  metric?: string
  property?: string
  /** Absent on a several-metric read, whose `units` names each metric's. */
  unit?: string
  /** A several-metric read's unit of each metric, by its record path. */
  units?: Record<string, string>
  bucket?: AggregateBucket
  /** Absent on a several-metric read whose metrics read from different
   * points. */
  from?: string
  /** False when a value came from a float reduction or a rounded unit
   * conversion. */
  exact: boolean
  rows: AggregateRow[]
  /** Every source that fed a row, by record path; `""` stands for a stream
   * that names no source. */
  sources?: string[]
  head: AggregateHead
}

/** The changelog position and history generation the read was served at. */
export interface AggregateHead {
  changelog: number
  generation: string
}

/** One bucket of one group. `start` and `end` carry their own offsets. */
export interface AggregateRow {
  start: string
  end: string
  /** `gauge`, `amount`, `counter` or `summary`; absent on a property read. */
  form?: string
  group?: AggregateGroup
  /** The matched record, in the records time mode only. */
  record?: AggregateRecord
  /** `raw` or `summaries`: which served the row. */
  from?: string
  /** The sources that fed the row, by record path; `""` stands for a stream
   * that names no source. */
  sources?: string[]
  /** An ISO 8601 duration. */
  coverage?: string
  /** Null where the row holds no value: the server writes an empty list as
   * null (a coded state that held no time). */
  values: AggregateValue[] | null
  count: number
  /** On the latest read, the instant of the group's earliest point. */
  first?: string
  /** In the recorded-local calendar, the points among `count` written
   * without a UTC offset and placed by `bucket.fallbackTimezone`. */
  offsetless?: number
  /** In the records mode, the amounts among `count` the window cut, each
   * counted by the part of its span inside it. */
  prorated?: number
  /** The values among `count` written with a comparator (`<0.01`): every
   * reducer that needs their number answers null for the row. */
  bounded?: number
  /** A row `fill` made. */
  synthetic?: boolean
  /** The records time mode: windows may overlap, so sums do not add up. */
  nonAdditive?: boolean
}

/** A row's group: a record path for `source`, `about` and `metric`, the
 * code for `code`, the summaries' statistic for
 * `statistic`, a money property's currency, and on a property read each
 * `property.groupBy` property's value (absent where the records hold none). */
export interface AggregateGroup {
  source?: string
  about?: string
  code?: string
  metric?: string
  channel?: string
  statistic?: string
  currency?: string
  properties?: Record<string, string>
}

export interface AggregateRecord {
  ref: string
  version: number
}

/** One reducer's answer. `value` is a decimal string, or null: no answer (a
 * reducer over a censored value included), or a coded `first`/`last`, whose
 * answer is `code`. */
export interface AggregateValue {
  reducer: AggregateReducer
  value: string | null
  /** `<`, `<=`, `>=` or `>`: the true number lies beyond `value` (a
   * censored first, last or latest value, or a min or max one decides). */
  comparator?: string
  /** Absent for `count`. */
  unit?: string
  /** The code a coded `first` or `last` answers, or the state a
   * `timeInState` value is the time of. */
  code?: string
  /** On a downsample, the instant a column's `first`, `last`, `min` or
   * `max` was taken at (of equal extremes, the earliest). A `min` or `max`
   * served from rollup rows leaves it out where finding it would pass
   * `maxSamples`. */
  at?: string
  /** A rolling value: `of` rolled over `rolling` buckets, `n` of which held
   * a value. */
  rolling?: number
  of?: AggregateReducer
  n?: number
}

/** One row of the cross-collection change feed. The payload's `properties` key
 * names what moved without its values, and `affected` names the records the
 * write moved with the version each reached; the write's stored replay
 * effects never reach the wire (decision 0061). */
export interface ChangeRow extends Change {
  triggers?: ChangeTrigger[]
}

/** One history page of the feed, newest first. `cursor` is the CONTINUATION —
 * the oldest seq on the page, handed back as the next `before`; absent when
 * the walk is exhausted. `head` and `generation` are the watch handoff, as on
 * a list page. */
export interface ChangePage {
  changes: ChangeRow[]
  cursor?: number
  head: number
  generation: string
  /** The oldest seq a watch may resume from: a compaction forgot a deletion
   * at it, and a `from` below it is answered `410 compacted` (decision
   * 0300). Absent where nothing was forgotten. Since the changefeed's
   * revision 3. */
  horizon?: number
}

/** Consecutive rows of the filtered feed that share an actor, a kind and a
 * verb (`substrate.ChangeRun`, decision 0126). A run is whole: a page never
 * ends inside one, so `count` is exact. `verb` is `create`, `restore` or
 * `update` for a put (a patch is an `update`) and the op otherwise.
 * `recordId` is set when the run touched one record. */
export interface ChangeRun {
  actor: string
  kind: string
  verb: string
  count: number
  records: number
  recordId?: string
  newestSeq: number
  oldestSeq: number
  newestTs: string
  oldestTs: string
  /** The id of the token behind a person's or an app's run, and its name
   * (its app's claimed name, else its label), which tell apart two assistants
   * on one device and the person's own sign-ins. Only the owner's reads carry
   * them (decisions 0230 and 0270). */
  token?: string
  tokenName?: string
}

/** The `runs=1` history page (`substrate.ChangeRunPage`): `first` counts
 * runs, and `cursor` is the oldest run's `oldestSeq` when rows lie below. */
export interface ChangeRunPage {
  runs: ChangeRun[]
  cursor?: number
  head: number
  generation: string
}

/** One predicate of the filter grammar (`substrate.Cond`). The console writes
 * eq/in/contains/prefix; the rest of the grammar rides along for completeness. */
export interface Cond {
  eq?: unknown
  in?: unknown[]
  prefix?: string
  gt?: unknown
  gte?: unknown
  lt?: unknown
  lte?: unknown
  contains?: unknown
  exists?: boolean
  /** A full-text match over ONE text property's own words, in the search
   * grammar (`words`, `"a phrase"`, `-excluded`, `a OR b`, `prefix*`). Only
   * string-family and prose properties, the title, the body and labels take
   * it. */
  match?: string
}

/** The filter grammar (`substrate.Filter`, `?filter=` as URL-encoded JSON on
 * `GET /records`). `kinds` names the kinds a list reads — one for a
 * collection, several for a cross-kind read, none for every kind; the tail
 * admits `kinds` alone and the ranked read `kinds` and `purposes`.
 * `implements` and `purposes` intersect with it;
 * `deleted` absent means live records only; `orphaned` picks the mapping
 * targets the engine marked (sources all gone, nothing above the machine
 * tier holding a property); `ambiguous` picks the mapping sources a probe
 * with several candidates left unlinked; `referencing` is the reverse read,
 * and `referencedBy` narrows a list by the records of another kind that
 * point at each row (a list alone takes it).
 * A state property filters through `properties` like any other. */
export interface RecordFilter {
  /** Words against the record's whole search index (every text the kind
   * indexes), in the search grammar: a PREDICATE, so it composes with every
   * other arm and the sort, and says nothing about rank — `?q=` ranks. */
  search?: string
  kinds?: string[]
  implements?: string
  /** The kinds declaring one of these purposes, an undeclared purpose
   * reading as `primary`. */
  purposes?: ("primary" | "supporting" | "internal")[]
  ids?: string[]
  properties?: Record<string, Cond>
  labels?: Record<string, Cond>
  deleted?: boolean
  orphaned?: boolean
  ambiguous?: boolean
  referencing?: Referencing
  referencedBy?: ReferencedBy
}

/** A list narrowed by the records that point at each row
 * (`substrate.ReferencedBy`, from revision 9 of `records`): the live records
 * of `kind` whose single reference `property` holds the listed record and
 * that meet every condition in `properties`, which are conditions on the
 * pointing record (`me` included). `exists` absent or true keeps a record at
 * least one of them points at; false keeps a record none points at. It is
 * how the chat list leaves out the threads its reader archived: the fact is
 * on their mark of the thread, not on the thread. */
export interface ReferencedBy {
  kind: string
  property: string
  properties?: Record<string, Cond>
  exists?: boolean
}

/** The targets of a reverse read (`substrate.Referencing`): the records
 * holding a reference AT `ref`, a record path (`<kind>/<id>`), or at any of
 * `refs` (at most 256 paths, one read). Exactly one of the two is set.
 * `property` narrows to one reference property of the pointing records.
 * The page is the DISTINCT pointing records, a record pointing at two
 * targets once; `Page.matches` says from which sites each one points. */
export interface Referencing {
  ref?: string
  refs?: string[]
  property?: string
}

/** One place a record points at a referencing target
 * (`substrate.ReferenceSite`): the declared property, and the dotted address
 * of a NESTED site (`tools.fields.callable`), absent for a kind's own
 * property. */
export interface ReferenceSite {
  property: string
  path?: string
}

/** One admitted value of an enum property, as the substrate serves it in a
 * property's `values` (declaration order). `value` is the raw wire value a
 * write submits; `label` is the authored display name — ALWAYS present, but an
 * EMPTY string means "no authored label, humanize the value". */
export interface EnumValue {
  value: string
  label: string
  /** The add-and-deprecate marker: still admitted and still held by records
   * that carry it, never offered by a picker. */
  deprecated?: boolean
}

/** Parse a property's raw `values` (the enum admitted set) into `EnumValue[]`.
 * The wire shape is `[{value, label}]`; a bare string element is tolerated and
 * read as a value with no authored label. Non-string values are dropped. */
export function parseEnumValues(raw: unknown): EnumValue[] | undefined {
  if (!Array.isArray(raw)) return undefined
  const out: EnumValue[] = []
  for (const item of raw) {
    if (typeof item === "string") {
      out.push({ value: item, label: "" })
      continue
    }
    if (item && typeof item === "object") {
      const rec = item as Record<string, unknown>
      if (typeof rec.value === "string") {
        out.push({
          value: rec.value,
          label: typeof rec.label === "string" ? rec.label : "",
          ...(rec.deprecated === true ? { deprecated: true } : {}),
        })
      }
    }
  }
  return out.length ? out : undefined
}

/** A blob's manifest (`substrate.BlobInfo`): what `PUT /blobs` answers and
 * what a `blobref` property reads back as. The bytes are never here. `name`
 * and `mediaType` are what the first uploader said, not facts about the
 * bytes. */
export interface BlobInfo {
  digest: string
  size: number
  name?: string
  mediaType?: string
  status: "pending" | "stored" | "failed"
}

/** The TXT record that proves a repository's name (decision 0208): what
 * `POST /repository/domain` answers. `name` is `_substrate.<repository>` and
 * `record` the value, carrying this server's origin and the one-time
 * `proof`. */
export interface DomainProof {
  name: string
  record: string
  proof: string
  /** When the name was last verified; absent while it never was. */
  verifiedAt?: string
}

/** One check of the repository's `_substrate` record:
 * `POST /repository/domain/verify`. A failed check carries the `reason` the
 * owner acts on, and an earlier `verifiedAt` stands. */
export interface DomainCheck {
  verified: boolean
  verifiedAt?: string
  reason?: string
}

/** A publish: `POST /api/v1/packages/publish`. `package` is one of the
 * repository's own, in `~`; `authority` is the domain it is published under.
 * Without `confirm` the answer is the plan and nothing changes. */
export interface PublishInput {
  package: string
  authority: string
  confirm?: boolean
}

/** What a publish does, stated before it runs and answered after.
 * `published` is the package's name for good; `kinds` the kinds that move
 * under it; `packages` the repository's other packages whose declarations
 * follow; `records` how many records move; `references` how many records
 * elsewhere have a reference repointed. `blockers` refuse it now, empty
 * where nothing does. `texts` are the declarations whose author's text (an
 * agent's prompt) names the package in `~` and is left as written. The
 * proof half: the TXT `record` to publish at `name`, the document it
 * names, and whether DNS says so yet (`proven`, and the `reason` while it
 * does not). `release` is the first release, once the publish ran. */
export interface PublishPlan {
  package: string
  published: string
  kinds: string[]
  packages: string[]
  records: number
  references: number
  blockers: string[]
  texts: string[]
  name: string
  record: string
  documentURL: string
  proven: boolean
  reason?: string
  release?: Release
}

/** The next release of a package this repository publishes:
 * `POST /api/v1/packages/release`. Without `confirm` the answer is what it
 * would write. */
export interface ReleaseInput {
  package: string
  confirm?: boolean
}

/** A package's next release, stated before it is written and answered
 * after: the `version` it takes and the `previous` one, the SHA-256 of the
 * closure it serves, the `declarations` the closure holds as record paths,
 * and the `blockers` that refuse it now, empty where nothing does.
 * `release` is the release, once written. */
export interface ReleasePlan {
  package: string
  version: number
  previous: number
  sha256: string
  declarations: string[]
  blockers: string[]
  release?: Release
}

/** One version of a package this repository publishes: the SHA-256 of its
 * closure, the dialect its declarations need where they state one, and when
 * it was released. */
export interface Release {
  package: string
  version: number
  sha256: string
  dialect?: number
  releasedAt: string
}

/** `GET /api/v1/packages/releases`: every release of every package the
 * repository publishes, oldest version first within a package. */
export interface Releases {
  items: Release[]
}

/** The deployer's site, discovery's optional `site` object: absent where the
 * server has no `SUBSTRATE_SITE_DIR`. `logo`, `icon` and `landing` are
 * server-relative URLs under `/site/`; `icon` is the browser tab's icon, the
 * logo standing in where it is absent; `landing` is an HTML fragment the
 * console renders at `/` for a signed-out visitor. */
export interface SiteInfo {
  name: string
  tagline?: string
  logo?: string
  icon?: string
  landing?: string
}

/** Where a slot's key comes from now (`substrate.Source*`): a key the
 * person wrote always wins over the operator's. */
export type OperatorDefaultSource = "operator" | "own" | "none"

/** Whether a slot works, apart from where its key comes from
 * (`substrate.Readiness*`). `ready` means the key resolves, not that a call
 * succeeded. */
export type OperatorDefaultReadiness =
  | "ready"
  | "not-set-up"
  | "needs-connect"
  | "reconnect-needed"
  | "failing"
  | "install-failed"

/** `GET /api/v1/operator/defaults` (`substrate.OperatorDefaults`): every
 * slot the repository spends a key through, and the operator's allowance for
 * today. `operator` is absent on a deployment with no operator defaults
 * file. */
export interface OperatorDefaults {
  operator?: OperatorInfo
  items: OperatorDefault[]
}

/** GET /api/v1/push/key: the asking token's public key, and the relay the
 * server sends its pushes to. The console takes no pushes; the shape is
 * mirrored so the wire guard holds it for the apps that do. */
export interface PushKey {
  publicKey: string
  relay: string
}

/** GET /api/v1/push/badge: the asking token's unread count. */
export interface PushBadge {
  badge: number
}

/** GET /api/v1/push/events/{eventId}: what a push's event id names. A
 * reply, a failure and a request carry their item; a request says whether
 * the token may decide it now; a read says which alerts it takes back. */
export interface PushEventInfo {
  event: "reply" | "failed" | "request" | "read"
  thread: string
  item?: PushItem
  actions?: boolean
  covers?: PushCovers
}

/** The exact record a push is about, at its version. */
export interface PushItem {
  kind: string
  id: string
  version: number
}

/** The fingerprints of the event ids of the alerts a read takes back. */
export interface PushCovers {
  alerts: string[]
}

/** The operator as the person sees it: the site's name and today's
 * allowance. */
export interface OperatorInfo {
  name?: string
  allowance?: OperatorAllowance
}

/** What the operator pays for this repository in one UTC calendar day. */
export interface OperatorAllowance {
  centsPerDay: number
  usedCents: number
  /** RFC 3339; the end of the UTC day. */
  resetsAt: string
  bySlot?: OperatorSpend[]
}

/** One slot's share of a day's operator-paid spend. */
export interface OperatorSpend {
  slot: string
  cents: number
}

/** One slot and where it stands. `id` is stable across reads:
 * `llm/<row id>`, `embeddings`, `oauth/<package>`, `function/<package>`. */
export interface OperatorDefault {
  id: string
  slot: "llm" | "embeddings" | "oauth" | "function"
  label: string
  /** An llm/provider record path or a package id. */
  target?: string
  source: OperatorDefaultSource
  /** The operator serves this slot, whatever the source: removing your own
   * key falls back to the operator's. */
  operatorOffers: boolean
  readiness: OperatorDefaultReadiness
  message?: string
  /** The operator's own words about this slot. */
  notice?: string
  /** The models an operator-served llm slot allows. */
  models?: string[]
}

/** What a client calls one record of a kind and what it calls the
 * collection, as the kind's `label:` declares them. */
export interface KindLabel {
  singular: string
  plural: string
}

/** How long one kind's history is kept past each record's latest state
 * (decision 0282), from `GET /api/v1/retention`: each value is `all`, `none`
 * or an ISO 8601 duration. `declared` is the kind's own key else its
 * package's, absent where neither states one; `override` and `overrideId`
 * are the repository's `core/retention` record, absent where none stands;
 * `effective` is the one that applies. */
export interface KindRetention {
  kind: string
  declared?: string
  override?: string
  overrideId?: string
  effective: string
}

/** One kind whose history an upgrade would keep for less time
 * (substrate.RetentionChange): its effective retention before and after,
 * each `all`, `none` or an ISO 8601 duration. */
export interface RetentionChange {
  kind: string
  from: string
  to: string
}

/** KindInfo — the projection of one declared kind (iface.go). Replaces v0
 * `TypeInfo`: `authority` is what published the kind (empty for a
 * repository-local one), `package` is the package's own word beside it, and
 * `identity` is the kind REFERENCE `<authority>/<package>/<name>`, always in
 * full (records 0098, 0101). There is no `sourceYAML` on the wire (record
 * 61) — the parsed `definition` IS the document. */
export interface KindInfo {
  /** The kind REFERENCE, `<authority>/<package>/<name>` in full; the wire
   * carries no bare `<name>` (records 0098, 0101). */
  identity: string
  name: string
  /** Who publishes the kind; empty for a repository-local one. */
  authority: string
  /** The package's own word ("core", "tasks"): the middle segment of the
   * identity, carried beside the authority so the console groups by one and
   * then the other without splitting the reference itself. */
  package: string
  /** The declaration's incremental version, server-maintained: every accepted
   * change to the declaration bumps it. 0 means no version is stored. */
  version: number
  /** `builtin` for the seeded vocabulary, `published` for a provider's kinds
   * (only an install or an upgrade writes those declarations), `installed` for
   * everything the repository declared or imported. */
  source: string
  /** What the kind is for, as its declaration says it — a sentence or two,
   * read above the collection. Empty when the declaration carries none. */
  description: string
  /** The kind's declared display label (decision 0117); absent when the
   * declaration carries none, and the console names the kind from `name`. */
  label?: KindLabel
  /** The reconciled declaration — the `data` of the `substrate.reamde.dev/core/kind`
   * manifest that declares it (`authority`, `package`, `names`,
   * `properties`, …), key order lost to jsonb. */
  definition: Record<string, unknown>
  /** The control class of a control kind (`triggers`, `policies`,
   * `providers`, `settings`, `applets`, `declarations`, `actors`, `roles`),
   * or `sign-in` for sign-in material; absent for every other kind. */
  control?: string
}

/** One token record's metadata — never the hash, never the secret. A token
 * without `scopes` has FULL ACCESS to its repository; sessions ARE these
 * records. A token an app received through the authorization flow carries the
 * scopes the owner approved and the app it was minted for (decision 0194). */
export interface TokenInfo {
  id: string
  label: string
  createdAt: string
  /** Absent = the token lives until it is deleted. */
  expiresAt?: string
  /** Absent on a full-access token, never empty otherwise. */
  scopes?: string[]
  /** The app's client id URL, on a token minted for an app. */
  clientId?: string
  /** The name the app claimed when the owner approved it, or the name its
   * verified publisher gives it. */
  clientName?: string
  /** The authority the approval verified as the app's publisher (decision
   * 0209). */
  appAuthority?: string
  /** A file this server reads (`SUBSTRATE_INSECURE_AUTHORITY_DOCS`), not the
   * authority's DNS, vouched for `appAuthority`. */
  appAuthorityFromFile?: boolean
  /** The approval sent the access to a program on the owner's device. */
  appLocal?: boolean
  /** The floor each of the app build's package details asks for, by
   * package id (decision 0213). */
  appPackages?: Record<string, number>
  /** The app build's own version. */
  appSoftwareVersion?: string
  /** When the app's build last checked in. */
  appCheckedAt?: string
  /** Add-ons the owner approved that wait for their provider (decision
   * 0216). */
  appAddons?: AppAddon[]
  /** The grant holds a scope a later decision retired (`declare:`), so the
   * token no longer authenticates and is only revoked. */
  retired?: boolean
  /** The id of the identity of the person the token acts for (decision
   * 0274); absent on a token no person stands behind. */
  identity?: string
}

/** One add-on an approval left waiting for the provider it extends. */
export interface AppAddon {
  package: string
  version: number
  addonFor: string
}

/** One parked app authorization request as the approval page reads it
 * (`GET /api/v1/authorizations/{id}`, `substrate.AuthorizationRequest`). */
export interface AuthorizationRequest {
  id: string
  app: AuthorizationApp
  redirect: AuthorizationRedirectTo
  /** The repository authority the token would open. */
  repository: string
  scopes: AuthorizationScope[]
  /** The lifetimes the owner may pick, in days; 0 is until revoked. */
  lifetimeDays: number[]
  defaultLifetimeDays: number
  /** When the parked request lapses unanswered. */
  expiresAt: string
  /** The app's `authorization_details` as it wrote them (RFC 9396); empty
   * when it asked for scopes alone. */
  details: AuthorizationDetail[]
  /** What approving would set up, one row per detail in the request's
   * order. A pending request's rows are planned at every read; while a set
   * up runs, and after one stopped, they are the rows the approval was
   * checked against, each carrying its `progress`. */
  setup: AuthorizationSetup[]
  /** Digests `setup`; an approval of a request with setup names it, and the
   * server refuses with 409 when its own plan has moved since. Absent when
   * there is no setup. */
  planHash?: string
  /** The newest token this repository holds for the same client id; never
   * present for a local app, whose client id nothing verifies. */
  previous?: AuthorizationPrevious
  state: AuthorizationState
  /** Why the last set up stopped; the request is pending again. */
  failure?: AuthorizationFailure
  /** Where the page goes once a set up finished: the app's redirect URI
   * carrying the code. An approved request is answered once, and is gone
   * after. */
  next?: string
}

/** The states a parked request moves through. */
export type AuthorizationState = "pending" | "setting-up" | "approved"

/** What approving would do to one setup row. `none` is in place already;
 * `unknown` answers a check for a row the token cannot see. A row that
 * cannot run keeps its action and carries `blocked`. */
export type SetupAction =
  "install" | "upgrade" | "create" | "enable" | "none" | "unknown" | "wait"

/** Why a setup row cannot run (`substrate.Block*`). */
export type SetupBlockReason =
  | "no-model"
  | "needs-setting"
  | "server-update"
  | "not-shipped"
  | "sample"
  | "quarantined"
  | "declared-by-owner"
  | "upgrade-needs-review"
  | "not-requested"
  | "account-deleted"
  | "not-published"
  | "reaches-past-scopes"
  | "unsupported"

/** One setup row's state while a set up runs, and after one stopped. */
export type SetupProgress = "waiting" | "running" | "done" | "failed"

/** The detail types an authorization request may carry. */
export type AuthorizationDetailType = "package" | "account" | "webhook"

/** The app asking. `host` is the one fact its client id URL proves; `name` and
 * `uri` are what its own document claims, never present for a local app. */
export interface AuthorizationApp {
  clientId: string
  host: string
  /** A client id on a loopback address: an app on the owner's own computer,
   * which nothing can verify. */
  local: boolean
  name?: string
  uri?: string
  /** The claimed `uri` is on another host than the client id. */
  uriHostDiffers?: boolean
  /** The name the app's changes read under, the publisher its actor record
   * names: its authority for a verified app, `local` for one whose access
   * goes to this device, its client id's host otherwise (decisions 0209 and
   * 0270). */
  appearsAs: string
  /** The app's publisher is confirmed by its authority's `_substrate`
   * record and document, and the access goes to that authority. */
  verified: boolean
  publisher: AuthorizationPublisher
}

/** What the server read about who publishes an app. `authority` is the
 * verified one or the one the app claims; `name` and `appName` are the
 * authority document's; `unconfirmed` is why the app is not verified, absent
 * when it is or claims no publisher. `record`, `documentUrl` and `listed` are
 * the technical details. */
export interface AuthorizationPublisher {
  authority?: string
  name?: string
  appName?: string
  unconfirmed?: string
  record?: string
  documentUrl?: string
  listed: boolean
  /** A file this server was configured to read stood in for the
   * authority's DNS record and document. */
  fromFile?: boolean
}

/** Where the code goes on approval. */
export interface AuthorizationRedirectTo {
  uri: string
  host: string
  /** The access goes to a loopback address, a program on the owner's own
   * computer that nothing verifies is the app. Any other redirect is on the
   * app's own origin. */
  loopback?: boolean
}

/** One requested scope, resolved against the repository: `scope` is the
 * canonical spelling an approval names and a token stores, `requested` how
 * the app wrote it (they differ where it named the repository's own kinds by
 * the repository's full name, which `scope` folds into `~`, decision record
 * 0259). */
export interface AuthorizationScope {
  scope: string
  requested: string
  /** `read` and `write` name kinds; `agents` and `decide` name agents
   * (decision 0195); `full` is everything, with no pattern, and asked for
   * alone (decision 0204), and so is `mcp`, an assistant's access at the
   * MCP address (decision 0230). A request never asks for `webhook`. */
  verb: ScopeVerb
  write: boolean
  pattern: string
  /** The pattern covers more than one kind or agent, and so ones added
   * later. */
  glob: boolean
  /** The kinds a read or write scope reaches today, and the ones a package
   * the request sets up would add; empty when it reaches none yet, and for
   * an agents or decide scope. */
  kinds: AuthorizationKind[]
  /** The agent rows an agents or decide scope matches today, so the page
   * names each and says what it may read and change; empty for a read or
   * write scope. */
  agents: SubstrateRecord[]
  /** The functions a call scope matches today, each with the reach a call
   * of it is held to (decision 0219); empty for every other verb. */
  functions: AuthorizationCallFunction[]
  /** The previous token's scopes already cover this one (write covers read,
   * a wider pattern a narrower one), so the page folds it under what was
   * allowed before. */
  allowed?: boolean
}

/** What one scope of an app's token does with its pattern. `webhook` names
 * one trigger, and only an approved `webhook` detail puts it on a token.
 * `call` runs the matching functions where the token's reads and writes
 * cover their reach (decision 0219). `full` is only ever requested:
 * approving it mints a token without scopes (decision 0204). `mcp` is asked
 * for alone like `full`, and its token stores `["mcp"]` and works at the
 * MCP address alone (decision 0230). */
export type ScopeVerb =
  "read" | "write" | "agents" | "decide" | "call" | "webhook" | "full" | "mcp"

/** One function a `call:` scope matches today: its id and description, the
 * kinds (or globs) it and what it calls read and write, and whether the
 * request's read and write scopes cover that reach, which a call is held
 * to. `uncovered` names what they do not, `read <kind>` or `write <kind>`. */
export interface AuthorizationCallFunction {
  identity: string
  description?: string
  reads: string[]
  writes: string[]
  covered: boolean
  uncovered?: string[]
}

/** One kind a scope reaches today, or one a package the request sets up
 * would add (`added`). `purpose` is absent for a primary kind. */
export interface AuthorizationKind {
  identity: string
  label?: KindLabel
  purpose?: string
  added?: boolean
}

/** One entry of an app's `authorization_details`: a package at a version or
 * later, an account it delivers under, or a webhook it delivers to. Which
 * fields a type carries is fixed by the type; the token response answers the
 * same shape, with `url` where a webhook takes deliveries. */
export interface AuthorizationDetail {
  type: AuthorizationDetailType
  package?: string
  version?: number
  kind?: string
  id?: string
  properties?: Record<string, unknown>
  trigger?: string
  url?: string
}

/** One detail as approving would set it up. Exactly one of `package`,
 * `account` and `webhook` is present, by `type`. `blocked` is present when
 * the row cannot run, and then approving is refused. `progress` is present
 * while a set up runs and after one stopped. */
export interface AuthorizationSetup {
  type: AuthorizationDetailType
  action: SetupAction
  blocked?: AuthorizationBlock
  progress?: SetupProgress
  package?: AuthorizationPackage
  account?: AuthorizationAccount
  webhook?: AuthorizationWebhookPlan
}

/** Why a setup row cannot run: the reason a client branches on, the server's
 * one sentence for it, shown in both views, and the console path where the
 * owner can resolve it, absent when only a newer server or the app can. */
export interface AuthorizationBlock {
  reason: SetupBlockReason
  problem: string
  fix?: string
}

/** A package row's facts. `held` is the catalog release the repository
 * holds, absent when none; `shipped` the version approving would install,
 * what this server's catalog ships or the newest a publisher's document
 * lists at the floor or later, absent when neither offers one; `required`
 * the floor the app asks for. A client names a package from its `id`. */
export interface AuthorizationPackage {
  oauthHosts?: string[]
  providerInputs?: AuthorizationProviderInput[]
  addonFor?: string
  settings?: AuthorizationSetting[]
  id: string
  description?: string
  keptBy?: CatalogKeeper
  required: number
  held?: number
  shipped?: number
  /** The requirement chain an install brings first, each with its own
   * facts, in the order they land. `kinds`, `functions` and `triggers` are
   * this package's own. */
  requires?: AuthorizationPackageStep[]
  kinds?: AuthorizationKind[]
  functions?: AuthorizationFunction[]
  triggers?: AuthorizationTrigger[]
  /** Every kind this package's own code reads or writes, held to the scopes
   * left checked (decision 0215). */
  reach?: AuthorizationReach[]
  /** Present for a package an authority document publishes rather than
   * this server's catalog ships (decision 0212). */
  publisher?: AuthorizationPackagePublisher
}

/** Where a document-published package comes from: its publisher's
 * authority, the document's name for it, the document listing it, and
 * whether a file this server reads stood in for the authority's DNS. */
export interface AuthorizationPackagePublisher {
  authority: string
  name?: string
  documentUrl: string
  fromFile?: boolean
  /** The SHA-256 of the closure the row would install. */
  digest?: string
  /** The authority the publisher's document says it moved to (decision
   * record 0293): shown, never followed. */
  movedTo?: string
}

/** One package a requested one requires, with what it brings of its own.
 * `blocked` is present when it cannot be installed or upgraded, which blocks
 * the row that requires it. `publisher` is present for a requirement an
 * authority document publishes, as on the row. */
export interface AuthorizationPackageStep {
  oauthHosts?: string[]
  id: string
  description?: string
  action: SetupAction
  blocked?: AuthorizationBlock
  held?: number
  shipped?: number
  kinds?: AuthorizationKind[]
  functions?: AuthorizationFunction[]
  triggers?: AuthorizationTrigger[]
  publisher?: AuthorizationPackagePublisher
  reach?: AuthorizationReach[]
}

/** Code a package ships: the kinds it may read and write, and the hosts its
 * `permissions.network` declares, none for a body denied every socket. */
export interface AuthorizationFunction {
  id: string
  reads?: string[]
  writes?: string[]
  network?: string[]
}

/** One kind, or one glob over kinds, a package's code reads or writes once
 * installed (decision 0215): what reaches it, whether a scope left checked
 * covers it, and the scope that would (`full` where no scope can). */
export interface AuthorizationReach {
  pattern: string
  write?: boolean
  by: AuthorizationReachBy[]
  covered?: boolean
  scope: string
}

/** One piece of code that reaches a kind: a `function`, `agent`, `trigger`
 * or `recordmapping` of the package, by its id. */
export interface AuthorizationReachBy {
  type: "function" | "agent" | "trigger" | "recordmapping"
  id: string
}

/** A trigger a package ships; an enabled record or schedule trigger runs on
 * its own once installed. */
export interface AuthorizationTrigger {
  id: string
  callable?: string
  webhook?: boolean
  enabled: boolean
}

/** An account row: the record approving creates once. */
export interface AuthorizationAccount {
  kind: string
  label?: KindLabel
  id: string
  properties?: Record<string, unknown>
}

/** A webhook row: the trigger approving turns on, and the package its
 * callable belongs to. The key is never shown or shared; the app delivers
 * with its own token. A check answers `trigger` and `package` alone. */
export interface AuthorizationWebhookPlan {
  trigger: string
  package?: string
  enabled?: boolean
  keyed?: boolean
  /** The token the app holds already delivers to this trigger, by the same
   * coverage as a scope row's `allowed`. */
  allowed?: boolean
}

/** The newest token the repository holds for the requesting client id. */
export interface AuthorizationPrevious {
  approvedAt: string
  /** Absent when it lasts until revoked. */
  expiresAt?: string
  scopes: string[]
}

/** Why a set up stopped, in the owner's words: `row` is the row it stopped
 * at, by its index in `setup`, absent when it stopped before or after every
 * row. */
export interface AuthorizationFailure {
  row?: number
  message: string
}

/** `POST /api/v1/authorizations/check`'s body: the request an app would
 * send now, its `scope`, its `authorization_details` as `details` and its
 * `software_version` as `softwareVersion`, which the check records on the
 * calling token with the floors of the package details (decision 0213). */
export interface AuthorizationCheck {
  scope: string
  details: AuthorizationDetail[]
  softwareVersion?: string
}

/** Whether a token still has what its app needs: the requested scopes it
 * lacks, each detail's action (`unknown` where the token cannot see it) and
 * when the token ends. */
export interface AuthorizationCheckResult {
  scopes: AuthorizationCheckScopes
  setup: AuthorizationSetup[]
  expiresAt?: string
}

/** The requested scopes, resolved, that the token does not hold. */
export interface AuthorizationCheckScopes {
  missing: string[]
}

/** The approval body: the checked subset of the request's resolved scopes,
 * at least one, one of the offered lifetimes (0 for until revoked), and the
 * request's `planHash` as the page read it when it has setup. */
export interface AuthorizationSetting {
  id: string
  description?: string
  secret: boolean
  required: boolean
}
export interface AuthorizationSettingValue {
  id: string
  secret: boolean
  value: string
}
export interface AddonInstallResult {
  package: string
  tokenId: string
  state: string
  problem?: string
}
export interface AuthorizationApproval {
  providerChoices?: AuthorizationProviderChoice[]
  addons?: string[]
  settings?: AuthorizationSettingValue[]
  scopes: string[]
  lifetimeDays: number
  planHash?: string
}

/** What an approval or a denial answers: the app's redirect URI carrying the
 * code or the refusal, for the page to navigate to. An approval whose set up
 * runs in the background answers `202` with no redirect and `state`
 * `setting-up` instead. */
export interface AuthorizationAnswer {
  redirect?: string
  state?: AuthorizationState
  /** The rows a set up starts with, each waiting, on a 202. */
  setup?: AuthorizationSetup[]
}

/** What a credential change answers (`POST /password`, `POST /totp`): the
 * identity the factors proved. No token is minted; the caller signs in
 * again. */
/** What a rename answers (`POST /repository/rename`, decision 0287): the
 * repository's id, which no rename moves, its name now, and each former name
 * it still answers to and holds against everyone else, until when. */
export interface RepositoryNames {
  id: string
  name: string
  formerNames: FormerName[]
}

/** One name a repository had before a rename, and when it stops resolving to
 * it and is free for anyone. */
export interface FormerName {
  name: string
  until: string
}

export interface SessionCredential {
  identity: string
  /** How many tokens a sign out everywhere ended, where the request asked
   * for one (decision 0272). */
  signedOut?: number
}

/** A mint (login, registration or `POST /tokens`): the record, plus the secret
 * shown ONCE. The secret is `substrate_tok_<hex>`. */
export interface MintedToken {
  token: TokenInfo
  secret: string
  /** The repository the token opens, by the name it has now: login and
   * registration answer it, a `POST /tokens` mint omits it. */
  repository?: string
  /** The name of the person the token acts for, as the door resolved it:
   * login and registration echo it (decision 0274). */
  identity?: string
}

/** A person, as `GET /identity` reads the one a token acts for (decision
 * 0274): the name they sign in with, whether their sign-in asks for a code,
 * and the repositories they may open. It holds no data of its own. */
export interface IdentityInfo {
  id: string
  name: string
  secondFactor: boolean
  repositories: RepositoryChoice[]
}

/** One repository a person may open: the id that keys its storage and the
 * name that is its authority. */
export interface RepositoryChoice {
  id: string
  name: string
  /** The roles the person holds there, on their own read of themselves. */
  roles?: string[]
}

/** What an OAuth start answers: the provider consent URL to open. */
export interface OAuthStarted {
  url: string
}

/** What a public webhook door answers with `202`: the fire id the delivery
 * runs under. The callable's output is never a response. */
export interface WebhookAccepted {
  fire: string
}

/** One trigger's delivery bookkeeping, computed on read
 * (`substrate.TriggerStatus`): its cursor and the changelog head for a
 * record source, the last fire for a schedule, and the parked and pending
 * counts every source carries. `…/trigger/status` lists one per trigger. */
export interface TriggerStatus {
  id: string
  /** `record` | `schedule` | `webhook`. */
  kind: string
  callable: string
  enabled: boolean
  /** The record source's acknowledged seq; absent (0) before the first
   * delivery and on the other two sources. */
  cursor?: number
  head: number
  /** `head - cursor` for a record source; absent at zero. */
  lag?: number
  /** The newest schedule occurrence delivered or parked past. */
  lastFire?: string
  /** A webhook trigger's public path, relative to the server root. */
  webhookPath?: string
  /** Deliveries the trigger gave up on, `inFlight` rows excluded. */
  parked: number
  /** Accepted webhook requests whose fire has not settled; on a schedule
   * trigger, the due occurrences no dispatcher pass has reached yet. */
  pending: number
  /** Rows the server is delivering right now: an agent run's claim or a
   * retry by hand, listed under `…/parked` with `running` set; on a record
   * trigger, also the deliveries a pass or a wake is running; on a
   * schedule trigger, also the due occurrence the dispatcher is running. */
  inFlight: number
  /** When a dispatcher pass last reached a record or schedule trigger, and
   * when a delivery of it last settled (ran, skipped or parked past), a
   * hand retry's included. Kept in the server's memory, not stored: a
   * restart clears both, and a webhook trigger carries neither. */
  lastPassAt?: string
  lastDeliveredAt?: string
  /** The newest parked delivery's error, its first line cut at 500 bytes,
   * and when it parked; both absent while `parked` is 0. */
  lastParkedError?: string
  lastParkedAt?: string
  /** Why the dispatcher holds this agent trigger's deliveries: the spend cap
   * reached and the spend so far. Nothing is claimed or parked while held;
   * the next pass after the spend falls under the cap, or the cap is raised,
   * delivers. Absent while not held. */
  held?: string
  /** Names a trigger the dispatcher cannot run: an unparseable row or a
   * callable that no longer resolves. */
  error?: string
  /** `failing` while the trigger's `trigger.failing/<id>` alert is open:
   * every delivery since its newest ok run parked, for longer than the
   * server's window. `ok` otherwise; the next ok delivery clears it. */
  health: string
  /** The open failing alert's firstSeenAt, the oldest of those parks;
   * absent while `health` is `ok`. */
  failingSince?: string
  /** When the trigger's newest ok run finished, dispatched or retried by
   * hand; absent when it never delivered. */
  lastOkAt?: string
}

/** One parked delivery (`substrate.TriggerFailure`): what the trigger gave up
 * on after its retries. Its `id` is the seq of the changelog entry that
 * parked it, and the handle `…/parked/{id}/retry` takes. */
export interface TriggerFailure {
  id: number
  trigger: string
  /** The delivered changelog seq, for a record source; absent when `fireId`
   * is set. */
  seq?: number
  /** The fire id, for a schedule occurrence or a webhook wake. */
  fireId?: string
  recordId?: string
  attempts: number
  lastError: string
  parkedAt: string
  /** The sync stream the trigger's current callable declares (a function's
   * `stream`), the one the sync status marks erroring for this park; absent
   * when the callable declares none. */
  stream?: string
  /** The server is delivering this row now; a retry answers conflict. */
  running?: boolean
  /** A webhook delivery the door accepted that is still filing: not a
   * failure yet, and not to be sent again. */
  pending?: boolean
}

/** The words a `sync`-trait record's `syncState` carries. A plain string on
 * the record, not a state machine (decision 0085): the dispatcher and the
 * sync function both write it and no move between the five is illegal. */
export type SyncState = "never" | "running" | "ok" | "erroring" | "throttled"

/** One `sync`-trait record's synchronization as `GET /api/v1/sync/status`
 * lists it (`substrate.SyncStatus`): the trait's properties read off the
 * record, the OAuth facility's sign-in beside them, joined with the status
 * of every record trigger whose source names the record's kind. */
export interface SyncStatus {
  kind: string
  id: string
  /** The record's rendered title, the account's own name. */
  title?: string
  /** `syncState`, or `never` when the record carries none. A string on the
   * wire; the console narrows it to `SyncState` where it renders. */
  state: string
  message?: string
  paused: boolean
  /** The OAuth facility's `tokenStatus` on the same record (`connected`,
   * `erroring`, or a bundle's seeded `pending`), absent on a kind that
   * carries none. `tokenError` is the last refresh failure, a sentence saying
   * what to do with the provider's answer on the lines after it, and
   * `tokenErrorAt` when that reason first appeared, absent while the sign-in
   * works. A 4xx refusal needs a reconnect; a 5xx clears on its own. */
  tokenStatus?: string
  tokenError?: string
  tokenErrorAt?: string
  lastSyncedAt?: string
  lastSyncStartedAt?: string
  lastSyncDurationMs?: number
  /** The request pair: the owner stamps `requestedAt`, the sync answers with
   * `requestedAck` equal to it once the requested run finished. */
  requestedAt?: string
  requestedAck?: string
  progress?: SyncProgress
  error?: string
  errorAt?: string
  /** The per-stream slice a multi-stream provider reports, by stream name. */
  streams?: Record<string, SyncStream>
  /** The parked deliveries of this record's sync: those on its kind's record
   * triggers that name THIS record, plus those no record owns (a schedule
   * fire, a webhook wake) on a trigger firing one of the same callables. A
   * trigger's own `parked` counts every record's. */
  parked: number
  /** The newest of those parked deliveries' error, its first line cut at 500
   * bytes, and when it parked; both absent while `parked` is 0. */
  lastParkedError?: string
  lastParkedAt?: string
  /** `failing` when any trigger whose parks `parked` counts is failing;
   * `failingSince` is the oldest of theirs, `lastOkAt` the newest. */
  health: string
  failingSince?: string
  lastOkAt?: string
  /** The record triggers on the kind; a schedule trigger firing the same
   * callable is not tied to a kind and is not here, though its parks count
   * in `parked`. */
  triggers: TriggerStatus[]
}

/** The trait's `syncProgress` object (`substrate.SyncProgress`): a bounded
 * drain's phase and counts. */
export interface SyncProgress {
  phase?: string
  done: number
  total: number
  pending: number
}

/** One entry of the trait's `syncStreams` map (`substrate.SyncStream`). */
export interface SyncStream {
  /** Whatever shape the provider keeps as its cursor. */
  cursor?: unknown
  lastAt?: string
  pending: number
  state?: string
  message?: string
  requestedAck?: string
}

/** What a trigger replay answers: the seq the cursor was reset to. */
export interface TriggerReplayed {
  from: number
}

/** What a trigger run, wake and retry answer alike: how many deliveries the
 * verb ran. Zero is an answer, not an error. */
export interface TriggerRan {
  ran: number
}

/** What a function call answers: the body's output, verbatim (`null`
 * included), and how many effects it applied. */
export interface FunctionCalled {
  output: unknown
  effects: number
}

/** The TOTP enrollment a registration or a re-enrollment hands back: the seed
 * the caller holds until it proves one code, and the URI an authenticator
 * reads. Nothing is written until the code comes back. */
export interface TOTPEnrollment {
  totpSecret: string
  otpauthUri: string
}

/** What installing a bundle lands, by kind — the detail preview before
 * installing. Every member is a RECORD: kinds, functions and agents are records
 * of the core meta-kinds, and `records` are the data rows the same install
 * writes beside them. */
export interface BundleClosure {
  /** Every list is always written, and each is `null` rather than `[]` when
   * the closure has none of that member: the catalog appends to a Go slice
   * it never allocates. Read them with `?? []`. */
  kinds: string[] | null
  /** Each kind's declared description, keyed by identity — what the closure's
   * kinds ARE before an install has put them in the registry. Absent for a
   * kind that declares none, and from an older server whole. */
  kindDescriptions?: Record<string, string>
  /** Each kind's declared `purpose` (decision record 0133), keyed the same
   * way. Absent for a kind that declares none, which reads as primary, and
   * from an older server whole. */
  kindPurposes?: Record<string, string>
  /** The contracts the closure declares, and what each one is. A package can
   * ship traits and nothing else, so these are the whole of what it adds. */
  traits: string[] | null
  traitDescriptions?: Record<string, string>
  functions: string[] | null
  functionDescriptions?: Record<string, string>
  agents: string[] | null
  agentDescriptions?: Record<string, string>
  /** Record mappings (source-kind → subject-kind projections). */
  mappings: string[] | null
  /** The core `trigger` records the closure ships, and the function or agent
   * each one invokes. Also in `records`, which carries every data record;
   * these are apart because the deliveries are what make a bundle run
   * without anybody pressing anything. */
  triggers: string[] | null
  triggerCallables?: Record<string, string>
  /** The DATA records the install writes after the declarations land — an
   * extension's triggers, the llm example's keyless provider rows. Ordinary
   * records afterward, and often the ones the reader has to go and edit. */
  records: ShippedRecord[] | null
}

/** One data record a bundle ships. A data record is addressed by its KIND and
 * its id together, so both travel. */
export interface ShippedRecord {
  kind: string
  id: string
}

/** One declared input as the catalog previews it, verbatim from the bundle
 * manifest: the kind whose records satisfy it, whether its record is injected
 * into function invocations, and its declared purpose. */
export interface CatalogInput {
  /** Full identity of the kind whose records satisfy the input. */
  kind: string
  /** Only value: "functions", meaning the resolved record rides function
   * invocations. Absent means facility-read only. */
  inject?: string
  description?: string
}

/** One declaration a bundle upgrade would move (substrate.BundleUpgradeChange). */
export interface BundleUpgradeChange {
  /** The declaration's manifest kind: "package", "kind", "function", ... */
  kind: string
  /** The declaration's record id. */
  id: string
  /** The stored version; absent (0 is omitted on the wire) when this
   * repository lacks the declaration. */
  from?: number
  /** The shipped version; absent when the closure stopped shipping the
   * declaration and the upgrade prunes it. */
  to?: number
}

/** The record rewrites a declaration change performs on the live records
 * (substrate.ConversionPlan, decision 0067), counted by the server: an upgrade
 * preview carries one flattened, and so does the apply preview. Counts only,
 * never record ids. */
export interface ConversionPlan {
  /** Each rewrite touching at least one live record, kind then step order. */
  steps?: ConversionStep[]
  /** The sum of the steps' record counts: an upper bound on the changelog
   * entries the transaction appends. Above the deployment's ceiling the
   * server refuses the plan and says so in `blockers`. */
  work: number
  /** The plan removes values from the fold (a `null` step, or a remap onto a
   * value some live record already holds). A lossy plan runs only with
   * a ConversionConfirm naming `planHash` and `changelogSeq`; the console
   * asks before it sends one. The old values stay in the changelog. */
  lossy: boolean
  /** A hash over the steps and their counts, the records they rewrite and the
   * declarations they convert; absent when nothing is planned. */
  planHash?: string
  /** The changelog head the plan was counted at. It dates the preview; a
   * write elsewhere moves it without invalidating a confirmation. */
  changelogSeq?: number
}

/** One record rewrite a declaration change performs (substrate.ConversionStep). */
export interface ConversionStep {
  step: "move" | "rename" | "backfill" | "enter" | "remap" | "null"
  kind: string
  /** The property written, under its candidate name. */
  property: string
  /** A rename's old property name, or a remap's old value. */
  from?: string
  /** A rename's new property name, a remap's new value, or the initial state
   * an `enter` step puts the records in. */
  to?: string
  /** The live records the step rewrites. */
  records: number
  /** The step removes values from the fold: every null, and a remap whose
   * target some live record already holds. */
  lossy?: boolean
}

/** Consent to a lossy plan (substrate.ConversionConfirm), bound to the preview
 * it was read from: the server refuses it when the plan it recounts hashes
 * differently, because a record the plan rewrites or a declaration it converts
 * was written since, or when `changelogSeq` is past the head; both answer
 * `409 conflict`, and the way through is a fresh preview. */
export interface ConversionConfirm {
  planHash: string
  changelogSeq: number
}

/** What taking a bundle's shipped closure again would do here
 * (substrate.BundleUpgrade): the version motion, the guard lines the server
 * would refuse on, and the conversion plan it would run. The upgrade verb IS
 * the door's verb (install for a provider, import for a sample); this is its
 * preview. */
export interface BundleCodeChange {
  kind: string
  id: string
  diff: string
}

export interface BundleUpgrade extends ConversionPlan {
  /** The connected app builds still asking for the version held (decision
   * 0214); each is a blocker too. */
  holders?: BundleUpgradeHolder[]
  /** The publisher's changes need the owner's review before the upgrade is
   * taken (decision 0220): a change that is not additive, code whose reach
   * grows, or a held version the document no longer lists. */
  reviewRequired?: boolean
  codeChanges?: BundleCodeChange[]
  /** Every kind whose history the upgrade would keep for less time, by its
   * effective retention (decision 0282): never a safe addition, so a
   * published package's refresh leaves it to the owner. */
  retentionShortens?: RetentionChange[]
  /** The version the preview is of and the digest its publisher listed
   * for it, on a document-published package: what an install sends back
   * as `expect`, so what lands is what was reviewed. */
  candidateVersion?: number
  candidateDigest?: string
  available: boolean
  /** Stored and shipped versions of the bundle's owned package; absent
   * (0 is omitted on the wire) where none is stored. */
  from?: number
  to?: number
  changes?: BundleUpgradeChange[]
  /** The re-import replaces a sample copy edited since it was imported
   * (decision record 0070), so the edits go with it. Like `lossy`, it runs
   * only with a ConversionConfirm naming `planHash` and `changelogSeq`, and
   * the server keeps the preview on the entry for it even when nothing
   * shipped moved (`available` false). */
  discardsEdits?: boolean
  /** The refuse-breakage guard lines the import would refuse on, with live
   * row counts, and a plan above the work ceiling. Non-empty means the
   * upgrade is BLOCKED: the console shows the lines and offers no button,
   * because the server refuses it anyway. A preview the server could not run
   * at all carries one fixed line ("the upgrade preview failed; see the
   * server log") and no motion. */
  blockers?: string[]
}

/** The optional body of `POST /api/v1/catalog/{id}/add` (api
 * catalogAddRequest): the consent a lossy or edit-replacing plan needs
 * (decision 0067), and, for a document-published package, the version and
 * digest the owner reviewed, answered 409 when the publisher listed another
 * version since. */
export interface BundleInstallRequest {
  confirm?: ConversionConfirm
  expect?: { version: number; digest: string }
}

/** The preview of one vocabulary apply (substrate.VocabularyPlan), from
 * `POST /api/v1/vocabulary/plan`: the guard lines and the conversion plan. */
export interface VocabularyPlan extends ConversionPlan {
  blockers?: string[]
  /** The batch claims an origin and replaces a copy edited since its stamp
   * (BundleUpgrade.discardsEdits). */
  discardsEdits?: boolean
}

/** One package the binary ships and seeds (core), and what this binary's boot
 * upgrade would do to it here (substrate.ShippedUpgrade), the same `upgrade`
 * shape a catalog entry carries. `GET /api/v1/vocabulary/upgrade` lists one
 * per shipped package; `blockers` non-empty means the boot upgrade was refused
 * and the stored declarations stand. */
export interface ShippedUpgrade {
  package: string
  upgrade: BundleUpgrade
}

/** Who keeps a catalog package once it is added (decision record 0258): a
 * PUBLISHED package is kept by its `publisher` and lands under the authority
 * that publishes it; a SAMPLE is kept by the `repository`, copied into its
 * local namespace `~` and the repository's to edit afterwards. It says
 * nothing about what the package is for: `provider`, `brings` and `addonFor`
 * say that. */
export type CatalogKeeper = "publisher" | "repository"

/** What taking a closure gives a reader, read from its declarations
 * (substrate.Brings*, decision record 0238): an account to connect, tools
 * for agents, collections (primary kinds), metric records, agents. */
export type CatalogBrings =
  "account" | "tools" | "collections" | "metrics" | "agents"

/** One bundle from the catalog embedded in the binary
 * (substrate.CatalogBundle). Held field-for-field by the wire golden, so
 * `installed` and `upgrade`, which the API adds around it, live on
 * CatalogItem instead. */
export interface CatalogBundle {
  publisher?: AuthorizationPackagePublisher
  oauthHosts?: string[]
  /** The bundle's id — the PACKAGE identity it owns
   * (`providers.substrate.reamde.dev/google`), matching BundleStatus.id once
   * installed. A SAMPLE lands in the local namespace (`~/<package>`), so its
   * stored bundle id is not this one. */
  id: string
  /** The owned package's own word ("google"). */
  name: string
  /** The authority the closure is published under. For a sample that is the
   * placeholder the tree authors under, never where it lands. */
  authority: string
  /** The owned package's own word, the same word as `name`: the console groups
   * the catalog by authority, then by package. */
  package: string
  description: string
  /** The owned package's incremental declaration version. Adding a sample
   * records it as the copy's `originVersion`. */
  version: number
  /** Who keeps the package once it is added, and so where adding it lands. */
  keptBy: CatalogKeeper
  /** Whether it connects the substrate to an outside service: what the
   * Providers page lists. Every closure the binary ships among its providers
   * (Apple's devices push, so its closure declares no account), and any
   * other published closure that brings an account. */
  provider?: boolean
  /** What taking it gives you, in a fixed order. */
  brings?: CatalogBrings[]
  /** The provider this package extends: it is listed on that provider's
   * page, never as a provider of its own. */
  addonFor?: string
  /** The declared inputs, input name keyed. A bundle with no needs omits it. */
  inputs?: Record<string, CatalogInput>
  /** The PACKAGES this closure declares against — the vocabulary its
   * mappings, references and trigger subscriptions point at. Admission REFUSES the
   * import while one of them is absent from the repository, naming what to
   * import first, so the console shows them before the button is pressed. */
  requires?: string[]
  /** The floor under a required package (decision record 0070): the least
   * version of it this closure declares against, by package identity. A
   * package with no entry is satisfied by any version. Admission refuses
   * while the repository holds it below the floor, so the console reads it
   * against the held bundle's `version` before the button is pressed. */
  requiresAtLeast?: Record<string, number>
  /** The mappings this closure declares onto its OWN kinds from another
   * package's, each with the state it has in this repository. A sample ships
   * one per provider it knows and the import keeps only the ones whose
   * provider is here, so this is what says which projections an import will
   * and will not deliver. Absent for every provider: a provider declares no
   * mapping at all. */
  suggestedMappings?: SuggestedMapping[]
  /** The HELD copy's provenance in this repository, copied from its
   * BundleStatus per request: the shipped id it was imported from, the
   * shipped version it was taken at, and whether its declarations have moved
   * since. Absent while the repository does not hold the bundle, on a
   * provider, and on a copy imported before the stamp existed. */
  origin?: string
  originVersion?: number
  modified?: boolean
  closure: BundleClosure
}

/** One mapping a SAMPLE ships onto a kind of its own from a PROVIDER's mirror
 * kind (substrate.SuggestedMapping, decision record 0049). It is conditional:
 * a mapping naming a kind this repository does not have, or one that does not
 * fit the version it does have, is refused by admission, so the door drops it
 * and reports the state below instead. */
export interface SuggestedMapping {
  /** The mapping declaration's id AS THIS REPOSITORY HOLDS IT: moved into
   * `~`, because that is the record `state` is read from. */
  id: string
  /** The source kind: a provider mirror the declaring package does not own. */
  from: string
  /** The subject kind, always one the declaring package owns, moved into `~`
   * with the id. */
  to: string
  /** The PROVIDER package `from` lives in: what has to be installed. */
  package: string
  state: SuggestedMappingState
  /** Why a `blocked` mapping does not resolve, in the loader's words. Absent
   * in every other state. */
  problems?: string[]
}

/** What a suggested mapping is doing here. The state is the MAPPING RECORD's,
 * never the provider's alone: installing a provider lands mirrors and no
 * mapping, so "GitHub is here" and "GitHub identities reach my people" are two
 * different answers.
 *
 * - `landed`: the declaration is in this repository and the projection runs.
 * - `ready`: the provider is here and the mapping fits it, but the declaration
 *   is not. Importing the sample AGAIN lands it, and that re-import replaces
 *   the package (decision record 0048).
 * - `waiting`: the provider package is absent, so the door dropped the
 *   mapping. Install the provider, then import again.
 * - `blocked`: the provider is here but older than the mapping needs, so it
 *   would not resolve. Upgrade the provider; `problems` says what did not fit.
 */
export type SuggestedMappingState = "landed" | "ready" | "waiting" | "blocked"

/** One catalog entry as the API serves it (substrate.CatalogItem): the
 * shipped bundle plus whether THIS repository has it and, for an installed
 * provider whose closure moved, what re-installing would do. Held by the wire
 * golden with the bundle's keys promoted. */
export interface CatalogItem extends CatalogBundle {
  installed: boolean
  /** Present on an installed bundle whose shipped closure moved past the
   * stored one (what taking it again would change, or why it is blocked), on
   * one whose preview could not run (one fixed blocker line, no motion), and
   * on a sample copy edited since it was imported (`discardsEdits`, so the
   * re-import can be confirmed). A sample is previewed only through the
   * origin stamp its import left (decision record 0070). */
  upgrade?: BundleUpgrade
}

/** How an input's record was chosen: an explicit bound reference, the record named
 * `default`, or the sole live record of the kind. */
export type InputVia = "bound" | "default" | "sole"

/** One declared input's resolution (substrate.InputStatus), in declaration
 * order on the status. `record`/`via` are empty while unresolved, a
 * first-class state the status surfaces as a setup item, never tie-broken. */
export interface InputStatus {
  /** The input's declared name, also the reference property the bind verb
   * writes. */
  name: string
  /** Full identity of the kind whose records satisfy the input. */
  kind: string
  description?: string
  /** The resolved record's id; empty while unresolved. */
  record?: string
  via?: InputVia
}

/** The stable setup-item reasons: missing/ambiguous/dangling are an input's
 * own resolution problems; oauth-client is a resolved client record without
 * clientId/clientSecret; provider is an agent's llm/provider row absent or
 * keyless (kind substrate.reamde.dev/llm/provider); setting is a required
 * `setting` or `secret` record of the bundle's whose value is empty (decision
 * record 0076). */
export type SetupCode =
  "missing" | "ambiguous" | "dangling" | "oauth-client" | "provider" | "setting"

/** One thing standing between a bundle and a runtime path it ships
 * (substrate.SetupItem). Problems only: an empty setup list means ready. */
export interface SetupItem {
  code: SetupCode
  /** The unresolved input's name, when the item is an input's. */
  input?: string
  /** The kind whose record would clear the item. */
  kind?: string
  /** The existing record to fix, when one exists. */
  record?: string
  /** One sentence naming the fix. */
  message: string
}

/** One account toggle of an OAuth bundle (substrate.BundleFeature, decision
 * record 0255): the scopes turning it on asks the provider for, and whether
 * they read the provider (`read`, a thing the account brings in) or let the
 * bundle's tools change it (`write`, a thing the owner's agents may do). */
export interface BundleFeature {
  toggle: string
  scopes: string[]
  access: string
}

/** One installed bundle's computed status — stored nowhere, recomputed per
 * read (substrate.BundleStatus). */
export interface BundleStatus {
  /** The bundle's id — the PACKAGE it is named for
   * ("acme.example.com/reader"). */
  id: string
  name: string
  authority: string
  /** The owned package's own word, the same word as `name`. */
  package: string
  /** False only for a quarantined bundle surfaced from its stored rows; an
   * uninstalled bundle has no status at all (uninstall tears its rows down). */
  installed: boolean
  /** The owned package's stored version: what a closure's `requiresAtLeast`
   * floor is compared against (decision record 0070). Absent (0 is omitted on
   * the wire) for a quarantined bundle read off its rows. */
  version?: number
  /** False when disabled: execution is stopped. */
  enabled: boolean
  /** Each declared input's resolution, name order. Omitted when the bundle
   * declares none. */
  inputs?: InputStatus[]
  /** What stands between the bundle and every runtime path it ships. Omitted
   * when ready; lifecycle is separate from setup. */
  setup?: SetupItem[]
  /** The account toggles an OAuth bundle's consent is built from, toggle
   * order. Omitted on a bundle with no `oauth2` block. */
  features?: BundleFeature[]
  accounts: number
  functions: number
  kinds: number
  /** Live data rows across the owned package — what a purge would tombstone. */
  liveRecords: number
  quarantined?: boolean
  /** The admission error that quarantined the bundle. */
  quarantineReason?: string
  /** The shipped bundle id an imported SAMPLE was copied from
   * (`samples.substrate.reamde.dev/tasks`). Absent on a provider, on a
   * hand-applied closure, and on a sample imported before the stamp existed. */
  origin?: string
  /** The shipped package version the copy was taken at. */
  originVersion?: number
  /** True when the copy's declarations no longer match what the import
   * landed: something edited, added or removed since. */
  modified?: boolean
  /** The shipped package version the last PROVIDER install took. The upgrade
   * preview measures the next shipped closure from it, not from `version`,
   * which the API moves to stored+1 on every change and so may sit above the
   * shipped line. Absent on a sample, on a hand-applied closure and on a
   * provider installed before the stamp existed. */
  shippedVersion?: number
  /** What the package is for (decision record 0238), joined in by the API:
   * the catalog's answer where the binary ships it, else whether its stored
   * declarations bring an account. The counts beside Providers read these
   * rather than the catalog. */
  provider?: boolean
  addonFor?: string
}

/** What an uninstall answers. The bundle has no status afterwards, so the
 * reply is the fact alone. */
export interface BundleUninstalled {
  uninstalled: boolean
}

/** What a purge answers: how many live data rows it tombstoned. */
export interface BundlePurged {
  purged: number
}

/** `GET /api/v1/units` (`substrate.UnitTable`): the repository's unit graph
 * at one revision. */
export interface UnitTable {
  /** The repository's unit records (decision 0186). */
  units: RepositoryUnit[]
  /** The repository's conversion records. */
  conversions: RepositoryConversion[]
  /** The counter every write of a unit or conversion record moves; a client
   * caches the graph by it. */
  revision: number
  /** The shipped records the repository's last seed skipped, each with why. */
  unseeded: UnseededRecord[]
}

/** One unit record of the repository's graph (`substrate.RepositoryUnit`):
 * root = value x factor + offset. Two units sharing a root convert exactly. */
export interface RepositoryUnit {
  /** What a stored quantity carries. */
  id: string
  name: string
  /** What a title prints after a value, empty for `1`. */
  symbol: string
  /** The UCUM spelling, for interchange. */
  code?: string
  aliases: string[]
  /** `level` or `powerlevel`, absent for a ratio unit. */
  scale?: string
  /** One full circle in the unit, absent where it is not circular. */
  turn?: string
  /** The smallest id of the unit's linear component. */
  root: string
  /** The exact factor to the root. */
  factor: string
  /** The exact offset to the root, absent where zero. */
  offset?: string
}

/** One conversion record (`substrate.RepositoryConversion`): linear (`factor`,
 * `offset`) or an expression (`expr`, `inverse`). */
export interface RepositoryConversion {
  id: string
  from: string
  to: string
  factor?: string
  offset?: string
  expr?: string
  inverse?: string
}

/** A shipped unit or conversion record the seed did not write
 * (`substrate.UnseededRecord`), because it contradicts the repository's own
 * graph. */
export interface UnseededRecord {
  kind: string
  id: string
  reason: string
}

/** `GET /api/v1/units/convert` (`substrate.UnitConversion`): one value
 * converted exactly. */
export interface UnitConversion {
  /** Every digit where the result has a finite decimal expansion, else 20
   * significant digits. */
  value: string
  unit: string
  /** False where `value` was rounded. */
  exact: boolean
}

export interface BundleUpgradeHolder {
  clientName: string
  clientId: string
  softwareVersion?: string
  checkedAt?: string
  floor: number
}
export interface AuthorizationProviderInput {
  package: string
  input: string
  agents: AuthorizationProviderAgent[]
  options: AuthorizationProviderOption[]
  selected?: string
}
export interface AuthorizationProviderAgent {
  agent: string
  models: string[]
  spendCentsPerDay: number
}
export interface AuthorizationProviderOption {
  id: string
  label: string
  models: Record<string, string>
}
export interface AuthorizationProviderChoice {
  package: string
  input: string
  provider: string
}

// ── applets (internal/substrate/applets.go) ───────────────────────────────────────

/** What a renderer holds between frames: the screen it shows, the screen's
 * params, and the data model's `/ui`, which its inputs write. The server
 * keeps none of it. */
export interface AppletState {
  screen: string
  params?: Record<string, unknown>
  ui?: Record<string, unknown>
}

/** What the renderer draws now. A frame for the same screen of the same applet
 * version updates the data model alone, so an input keeps its focus. */
export interface AppletShown {
  screen: string
  version: number
  /** Which record the screen is about: the server enters a screen again,
   * running its init, when these differ from the state's. */
  params?: Record<string, unknown>
}

/** `POST …/applets/applet/{id}/render`. No state is the applet's start: its first
 * screen and its declared initial `/ui`. */
export interface AppletRenderInput {
  state?: AppletState
  shown?: AppletShown
}

/** A button's A2UI `event` as the renderer resolved it at the tap. */
export interface AppletAction {
  name: string
  context?: Record<string, unknown>
  sourceComponentId?: string
  /** The event's `userMessage`, resolved at the tap: what the owner did, in
   * words. */
  userMessage?: string
}

/** `POST …/applets/applet/{id}/act`. `confirmed` answers the question a step's
 * `confirm` asked: until it is true, such an action runs nothing. */
export interface AppletActInput {
  state: AppletState
  shown?: AppletShown
  action: AppletAction
  confirmed?: boolean
}

/** One answer of the applet runtime: the A2UI messages that bring the renderer
 * to `state`, and what the host does around them. */
export interface AppletFrame {
  applet: AppletHeader
  state: AppletState
  shown: AppletShown
  messages: A2UIMessage[]
  /** A line to show once, from an action's `notify` step. */
  notice?: string
  /** The question an action waits on: nothing ran. */
  confirm?: string
  /** The answer that runs the action ("Delete", "Save"). */
  confirmLabel?: string
  /** The action deletes: its answer is drawn as a destructive one. */
  confirmDanger?: boolean
}

/** The applet, and what keeps its screen current: the kinds its sources read
 * and the `/ui` paths whose edits re-render it. */
export interface AppletHeader {
  id: string
  name: string
  /** What draws the applet's screens; a frame is the a2ui runtime's. */
  runtime: string
  description?: string
  icon?: string
  version: number
  title: string
  /** The screen the applet opens on: the way home when another fails. */
  start: string
  watch?: string[]
  refreshOn?: string[]
  /** The actions that delete a record: their buttons are drawn as
   * destructive ones. */
  destructive?: string[]
}

/** One A2UI v1.0 agent-to-renderer message: exactly one body is set. */
export interface A2UIMessage {
  version: string
  createSurface?: A2UICreateSurface
  updateComponents?: A2UIUpdateComponents
  updateDataModel?: A2UIUpdateDataModel
  deleteSurface?: A2UIDeleteSurface
}

export interface A2UICreateSurface {
  surfaceId: string
  catalogId: string
  components: Record<string, unknown>[]
  dataModel: Record<string, unknown>
}

export interface A2UIUpdateComponents {
  surfaceId: string
  components: Record<string, unknown>[]
}

/** A null `value` removes the key at `path`. */
export interface A2UIUpdateDataModel {
  surfaceId: string
  path: string
  value: unknown
}

export interface A2UIDeleteSurface {
  surfaceId: string
}

export interface MCPPresetSecretHeader {
  name: string
  label: string
  description?: string
}

export interface MCPPresetPolicy {
  mode: string
  trustReadOnlyHint: boolean
  allowedTools?: string[]
  deniedTools?: string[]
  timeoutSeconds: number
}

export interface MCPPreset {
  id: string
  label: string
  description: string
  docsURL?: string
  transport: string
  defaultURL?: string
  toolPrefix?: string
  authType: string
  authScopes?: string[]
  secretHeaders?: MCPPresetSecretHeader[]
  defaultPolicy: MCPPresetPolicy
}

export interface MCPOAuthStart {
  authorizeURL: string
}

export interface MCPServerInfo {
  name?: string
  version?: string
  protocolVersion?: string
}

export interface MCPDiscoveredTool {
  name: string
  description?: string
  inputSchema?: Record<string, unknown>
  readOnlyHint?: boolean
  destructiveHint?: boolean
  idempotentHint?: boolean
  openWorldHint?: boolean
}

export interface MCPServerRefresh {
  id: string
  status: string
  discoveredAt?: string
  serverInfo?: MCPServerInfo
  toolCount: number
  lastError?: string
  tools?: MCPDiscoveredTool[]
}
