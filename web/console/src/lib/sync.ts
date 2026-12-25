/** The Connections page's pure half: what the core `sync` trait says about a
 * record, how a provider's accounts fold into one row, which of a kind's
 * triggers are the on-request ones, and the health a row's dot shows. No
 * fetching here; the components read these off the records and statuses
 * `lib/api/sync.ts` returns. */

import type {
  BundleStatus,
  InputStatus,
  KindInfo,
  SubstrateRecord,
  SyncProgress,
  SyncState,
  SyncStatus,
  SyncStream,
  TriggerStatus,
} from "@/lib/api/types"
import { providerInfo } from "@/lib/actor-identity"
import { serverNow, splitKind } from "@/lib/api/http"
import { SYNC_TRAIT } from "@/lib/core-kinds"
import { declaredProperties, kindPackage } from "@/lib/definition"
import { kindHasTrait } from "@/lib/traits"

/** The trait's five words, in the order a legend lists them. */
export const SYNC_STATES: readonly SyncState[] = [
  "never",
  "running",
  "ok",
  "erroring",
  "throttled",
]

/** Narrow the wire's string to the trait's set; anything else (a body that
 * wrote its own word) renders as the neutral `never`-styled chip with the
 * raw word shown. */
export function syncStateOf(raw: unknown): SyncState {
  return typeof raw === "string" &&
    (SYNC_STATES as readonly string[]).includes(raw)
    ? (raw as SyncState)
    : "never"
}

/** The trait's properties as one record carries them, read leniently: a row
 * written before its kind bound the trait, or by a body that mis-shaped
 * `syncProgress`, still reads with what it has. */
export interface SyncFields {
  state: SyncState
  /** The wire's raw word, shown when it is not one of the five. */
  rawState?: string
  message?: string
  paused: boolean
  lastSyncedAt?: string
  lastSyncStartedAt?: string
  lastSyncDurationMs?: number
  requestedAt?: string
  requestedAck?: string
  progress?: SyncProgress
  error?: string
  errorAt?: string
  streams: Record<string, SyncStream>
}

function str(v: unknown): string | undefined {
  return typeof v === "string" && v ? v : undefined
}

function num(v: unknown): number | undefined {
  if (typeof v === "number" && Number.isFinite(v)) return v
  if (typeof v === "string" && v.trim() && !Number.isNaN(Number(v)))
    return Number(v)
  return undefined
}

function progressOf(v: unknown): SyncProgress | undefined {
  if (typeof v !== "object" || v === null || Array.isArray(v)) return undefined
  const o = v as Record<string, unknown>
  return {
    phase: str(o.phase),
    done: num(o.done) ?? 0,
    total: num(o.total) ?? 0,
    pending: num(o.pending) ?? 0,
  }
}

function streamsOf(v: unknown): Record<string, SyncStream> {
  if (typeof v !== "object" || v === null || Array.isArray(v)) return {}
  const out: Record<string, SyncStream> = {}
  for (const [name, raw] of Object.entries(v as Record<string, unknown>)) {
    const o =
      typeof raw === "object" && raw !== null
        ? (raw as Record<string, unknown>)
        : {}
    out[name] = {
      cursor: o.cursor,
      lastAt: str(o.lastAt),
      pending: num(o.pending) ?? 0,
      state: str(o.state),
      message: str(o.message),
      requestedAck: str(o.requestedAck),
    }
  }
  return out
}

/** The trait off a RECORD's properties. */
export function syncFieldsOf(properties: Record<string, unknown>): SyncFields {
  const raw = str(properties.syncState)
  const state = syncStateOf(raw)
  return {
    state,
    rawState: raw && raw !== state ? raw : undefined,
    message: str(properties.syncMessage),
    paused: properties.syncPaused === true,
    lastSyncedAt: str(properties.lastSyncedAt),
    lastSyncStartedAt: str(properties.lastSyncStartedAt),
    lastSyncDurationMs: num(properties.lastSyncDurationMs),
    requestedAt: str(properties.syncRequestedAt),
    requestedAck: str(properties.syncRequestedAck),
    progress: progressOf(properties.syncProgress),
    error: str(properties.syncError),
    errorAt: str(properties.syncErrorAt),
    streams: streamsOf(properties.syncStreams),
  }
}

/** A record's parked runs as `sync/status` counts them, with the newest one's
 * error and when it parked. */
export interface SyncParked {
  count: number
  error?: string
  at?: string
}

/** The parked runs off a `sync/status` row; undefined without a row, so a
 * renderer shows nothing rather than a zero it never read. */
export function syncParkedOf(
  s: Pick<SyncStatus, "parked" | "lastParkedError" | "lastParkedAt"> | undefined
): SyncParked | undefined {
  if (!s) return undefined
  return { count: s.parked, error: s.lastParkedError, at: s.lastParkedAt }
}

/** Whether the owner's last request has been served: no request is served
 * (nothing is owed), and an ack at or after the request is too. */
export function requestServed(
  f: Pick<SyncFields, "requestedAt" | "requestedAck">
): boolean {
  if (!f.requestedAt) return true
  if (!f.requestedAck) return false
  return Date.parse(f.requestedAck) >= Date.parse(f.requestedAt)
}

/** How long the console waits for a requested run to start before it shows
 * the failure again (decision 0179). The dispatcher passes within seconds
 * and every shipped on-request trigger fires on the request's own change,
 * so a start later than this is a trigger that will not run (disabled,
 * missing, capped) or a backlog, and the owner should see it. */
export const REQUEST_WAIT_MS = 15 * 60_000

type RequestFields = Pick<
  SyncFields,
  "paused" | "requestedAt" | "requestedAck" | "lastSyncStartedAt"
>

/** The instant of a request no run has started or answered yet, else
 * undefined: not paused, a readable request, and no start or ack at or after
 * it. */
function requestWaiting(f: RequestFields): number | undefined {
  if (f.paused || !f.requestedAt) return undefined
  const requested = Date.parse(f.requestedAt)
  if (Number.isNaN(requested)) return undefined
  for (const other of [f.lastSyncStartedAt, f.requestedAck]) {
    if (!other) continue
    const at = Date.parse(other)
    if (Number.isNaN(at) || at >= requested) return undefined
  }
  return requested
}

/** Whether the owner's last request is still waiting for its run: it is
 * newer than the last run's start and than its acknowledgement, and younger
 * than REQUEST_WAIT_MS. Sync now stamps a request, and so does a reconnect
 * of an account that synced before. While it waits, a stored failure
 * describes the run before the request; once the run starts, the dispatcher
 * stamps a newer `lastSyncStartedAt` and the run's own outcome is what
 * shows. The wait is bounded: past it, with no start and no ack, the request
 * reads as not started (requestUnstarted) and the failure shows again. A
 * paused account runs nothing, so its request waits for nothing. An
 * unreadable instant answers false, so a failure stays shown when nothing
 * proves it old. `now` defaults to the server's clock as the console last
 * read it, a lower bound, so a browser clock running ahead cannot end the
 * wait early. */
export function requestPending(
  f: RequestFields,
  now: number = serverNow().getTime()
): boolean {
  const requested = requestWaiting(f)
  return requested !== undefined && now - requested < REQUEST_WAIT_MS
}

/** Whether the owner's last request has waited REQUEST_WAIT_MS or longer
 * with no run started and no ack: the trigger that answers it is not
 * running, or is far behind. The same instants as requestPending, which is
 * false exactly when this is true for a waiting request. */
export function requestUnstarted(
  f: RequestFields,
  now: number = serverNow().getTime()
): boolean {
  const requested = requestWaiting(f)
  return requested !== undefined && now - requested >= REQUEST_WAIT_MS
}

/** Whether the stored error still describes the sync: always while the state
 * is `erroring`, otherwise only when it is newer than the last finished run.
 * An error the engine did not clear (a scheduled run settles through the
 * body alone) is resolved once a later run finished. A missing or unreadable
 * instant keeps the error shown, since nothing proves it old. */
export function syncErrorIsCurrent(
  f: Pick<SyncFields, "state" | "error" | "errorAt" | "lastSyncedAt">
): boolean {
  if (!f.error) return false
  if (f.state === "erroring") return true
  if (!f.errorAt || !f.lastSyncedAt) return true
  const errorAt = Date.parse(f.errorAt)
  const syncedAt = Date.parse(f.lastSyncedAt)
  if (Number.isNaN(errorAt) || Number.isNaN(syncedAt)) return true
  return errorAt > syncedAt
}

// ── health ───────────────────────────────────────────────────────────────────

export type Health = "healthy" | "attention" | "broken" | "idle"

/** Whether the account's last run failed: the trait's `erroring`, or, on a
 * record that carries no trait state, a legacy free-text `syncStatus` that
 * begins with `erroring`, so a bundle that has not bound the trait yet still
 * reads honestly. Where the trait's state is present it wins: the legacy
 * string is rewritten only when a run ends, so it still holds the last
 * failure while a requested run is `running`, and a bundle files a rate limit
 * as `throttled` beside an `erroring: rate limited` string. */
export function syncFailing(
  sync: Pick<SyncFields, "state">,
  legacySyncStatus?: string
): boolean {
  if (sync.state === "erroring") return true
  return (
    sync.state === "never" && Boolean(legacySyncStatus?.startsWith("erroring"))
  )
}

/** The one dot a Connection row wears, from the token and the sync together:
 * a dead grant or a failing sync (syncFailing) is broken; a pending grant, a
 * paused sync or a throttled one (waiting on its provider) is attention; a
 * connected account whose sync is fine is healthy; an account that never
 * synced is idle. A failing account
 * whose sync request waits for its run (requestPending) is being checked
 * again, and reads as a running one does, until the wait runs out. */
export function healthOf(
  tokenStatus: string | undefined,
  sync: SyncFields,
  legacySyncStatus?: string,
  now?: number
): Health {
  if (tokenStatus === "erroring") return "broken"
  if (syncFailing(sync, legacySyncStatus) && !requestPending(sync, now)) {
    return "broken"
  }
  if (tokenStatus && tokenStatus !== "connected") return "attention"
  if (sync.paused || sync.state === "throttled") return "attention"
  if (sync.state === "never" && !legacySyncStatus) {
    return tokenStatus === "connected" ? "idle" : "attention"
  }
  return "healthy"
}

// ── the account rows ─────────────────────────────────────────────────────────

/** The read surface of one account record: what the table and the detail
 * render, folded once off the record and the kind registry. */
export interface AccountView {
  record: SubstrateRecord
  kind: KindInfo | undefined
  /** The bundle id, `<authority>/<package>`: the provider the account is of. */
  provider: string
  /** `email`, else `displayName`, else the rendered title, else the login,
   * else "your <Provider> account": never the record id, which is a
   * string of characters nobody recognises (#1298). */
  label: string
  tokenStatus?: string
  /** Why the OAuth facility last failed to refresh the token (`tokenError`),
   * and when (`tokenErrorAt`); absent while the sign-in works. */
  tokenError?: string
  tokenErrorAt?: string
  /** What its sign-in may do. An entry with commas may be a provider's whole
   * answer (GitHub joins its scopes with them) or one scope: it is here as it
   * is and in its parts. */
  grantedScopes: string[]
  syncFrequency?: string
  backfillDepth?: string
  /** The legacy free-text rollup, shown in full while a bundle still writes
   * it. */
  legacySyncStatus?: string
  /** The kind binds the core `sync` trait, so the trait's actions apply. */
  syncable: boolean
  sync: SyncFields
  health: Health
}

export { kindHasTrait }

export function accountViewOf(
  record: SubstrateRecord,
  kinds: KindInfo[]
): AccountView {
  const kind = kinds.find((k) => k.identity === record.kind)
  const p = record.properties ?? {}
  const { authority, pkg } = splitKind(record.kind)
  const sync = syncFieldsOf(p)
  const tokenStatus = str(p.tokenStatus)
  const legacy = str(p.syncStatus)
  const scopes = Array.isArray(p.grantedScopes)
    ? (p.grantedScopes as unknown[])
        .filter((s): s is string => typeof s === "string")
        .flatMap((s) => (s.includes(",") ? [s, ...s.split(",")] : [s]))
    : []
  return {
    record,
    kind,
    provider: `${authority}/${pkg}`,
    label:
      str(p.email) ??
      str(p.displayName) ??
      str(p.title) ??
      str(p.login) ??
      str(p.userId) ??
      `your ${providerInfo(pkg).name} account`,
    tokenStatus,
    tokenError: str(p.tokenError),
    tokenErrorAt: str(p.tokenErrorAt),
    grantedScopes: scopes,
    syncFrequency: str(p.syncFrequency),
    backfillDepth: str(p.backfillDepth),
    legacySyncStatus: legacy,
    syncable: kindHasTrait(kind, SYNC_TRAIT),
    sync,
    health: healthOf(tokenStatus, sync, legacy),
  }
}

/** accountViewOf over every account, with a label two accounts share told
 * apart by number in record order ("your Google account (2)"): the label is
 * how the accounts table, a problem and a confirmation name one account. */
export function accountViewsOf(
  records: SubstrateRecord[],
  kinds: KindInfo[]
): AccountView[] {
  const views = records.map((r) => accountViewOf(r, kinds))
  const seen = new Map<string, number>()
  for (const v of views) {
    const key = `${v.provider} ${v.label}`
    const n = (seen.get(key) ?? 0) + 1
    seen.set(key, n)
    if (n > 1) v.label = `${v.label} (${n})`
  }
  return views
}

/** The trait's two OWNER hands, by name: `syncRequestedAt` is Sync now and
 * `syncPaused` is Pause, and the sync panel's buttons are their controls. An
 * account form on a kind binding the trait leaves them out for that reason.
 * This is the contract of the trait `SYNC_TRAIT` names (the panel patches
 * the same two names), not a list of a provider's property names. */
export const SYNC_OWNER_HANDS: readonly string[] = [
  "syncRequestedAt",
  "syncPaused",
]

/** The property an account kind declares when its account is paired with a
 * device, as HomeKit's and Matter's are: `now` on it has the device forget the
 * account. Only the account's own key can ask for that, and the key goes with
 * the account, so it is asked before the account is deleted. The account
 * menu's Unpair is its control, and the account form leaves it out. */
export const UNPAIR = "unpair"

/** Whether an account of this kind is paired with a device. */
export function canUnpair(kind: KindInfo | undefined): boolean {
  return Boolean(
    kind && declaredProperties(kind).some((p) => p.name === UNPAIR)
  )
}

/** The `oauth2` trait's two contracted properties, in the order a person
 * copies them off the provider's client page: what a credentials form puts
 * first, ahead of whatever else the bundle's client kind declares. */
export const OAUTH2_CLIENT_PROPERTIES: readonly string[] = [
  "clientId",
  "clientSecret",
]

/** Where a provider's app is made, where "with <Provider>" would misname it:
 * Google's clients live in its Cloud console, not in Google. */
const APP_HOME: Readonly<Record<string, string>> = {
  google: "in Google Cloud",
}

/** "in Google Cloud", else "with <Provider>": where a person goes to make
 * the app a provider signs in through. */
export function appHome(kind: KindInfo, providerName: string): string {
  return APP_HOME[splitKind(kind.identity).pkg] ?? `with ${providerName}`
}

/** The help under each credentials control, in the console's words: where
 * the client ID comes from, and what happens to a secret. The declarations'
 * own descriptions are developer notes, which technical mode shows instead. */
export function credentialHelp(
  kind: KindInfo,
  providerName: string,
  oauth: boolean
): Record<string, string> {
  const where = appHome(kind, providerName)
  const declared = (kind.definition.properties ?? {}) as Record<
    string,
    { type?: string } | undefined
  >
  const out: Record<string, string> = {}
  for (const [name, p] of Object.entries(declared)) {
    if (p?.type === "secret") out[name] = "Saved once and never shown again."
  }
  if (oauth && declared.clientId)
    out.clientId = `From the app you created ${where}.`
  return out
}

/** A failure a sync body or the OAuth facility wrote: its first line is the
 * owner's sentence, and what follows is the provider's or the library's own
 * text, shown folded (docs/bundles.md, "How a failure is worded"). */
export function splitFailure(text: string): {
  line: string
  technical: string
} {
  const i = text.indexOf("\n")
  if (i < 0) return { line: text.trim(), technical: "" }
  return { line: text.slice(0, i).trim(), technical: text.slice(i + 1).trim() }
}

/** An account's label where it opens a sentence: a plain name ("work")
 * takes a capital, an address or handle stays exactly as it is written. */
export function labelAtStart(label: string): string {
  if (!label || /[@./:]/.test(label)) return label
  return label[0].toUpperCase() + label.slice(1)
}

// ── the providers list ───────────────────────────────────────────────────────

export interface ProviderView {
  /** The bundle id, `<authority>/<package>`. */
  id: string
  name: string
  status: BundleStatus | undefined
  /** The account kind, when the closure declares one. */
  accountKind: KindInfo | undefined
  /** The client kind wearing `oauth2`, or the token-config kind the bundle's
   * input names, when there is one. */
  configKind: KindInfo | undefined
  /** The one config record the input resolved to, by id, when it did. */
  configRecord?: string
  /** Credentials present: no `oauth-client` or input setup item stands. */
  configured: boolean
  /** The client input wears `oauth2`: connecting is the host's consent flow,
   * and an account is not connected until the owner approves it there. A
   * token provider (a pasted key on its config) has no such step. */
  oauth: boolean
  setupSteps: number
  accounts: AccountView[]
  /** Accounts by `tokenStatus`; an account carrying none counts under
   * `unset`. */
  byTokenStatus: Record<string, number>
}

/** The input a provider's credentials live on: the client wearing `oauth2`
 * when there is one, else the bundle's first input (a token provider's
 * config). */
export function providerConfigInput(
  status: Pick<BundleStatus, "inputs">,
  kinds: KindInfo[]
): InputStatus | undefined {
  const client = status.inputs?.find((i) => {
    const k = kinds.find((x) => x.identity === i.kind)
    return Boolean(k && kindHasTrait(k, "oauth2"))
  })
  return client ?? status.inputs?.[0]
}

/** Credentials present: no `oauth-client` setup item stands, and the config
 * input resolves. One rule for an OAuth client and a pasted token alike, so
 * the Connections card and the Registry's accounts section agree on whether
 * an account can be created ready to go. */
export function providerConfigured(
  status: Pick<BundleStatus, "inputs" | "setup">,
  kinds: KindInfo[]
): boolean {
  const configInput = providerConfigInput(status, kinds)
  const setup = status.setup ?? []
  return (
    !setup.some((s) => s.code === "oauth-client") &&
    !setup.some(
      (s) =>
        configInput &&
        s.input === configInput.name &&
        ["missing", "ambiguous", "dangling"].includes(s.code)
    )
  )
}

/** Fold the installed bundles and the account records into one row per
 * provider: every bundle whose closure declares an `accountconfig` kind, plus
 * every bundle the catalog calls a provider, whether or not it has accounts
 * yet. Bundles that are neither (a vocabulary sample) are not connections. */
export function providerViews(
  statuses: BundleStatus[],
  providerIds: Set<string>,
  kinds: KindInfo[],
  accounts: AccountView[]
): ProviderView[] {
  const accountKinds = kinds.filter((k) => kindHasTrait(k, "accountconfig"))
  const ids = new Set<string>()
  for (const k of accountKinds) ids.add(kindPackage(k))
  for (const id of providerIds) ids.add(id)
  for (const a of accounts) ids.add(a.provider)
  const out: ProviderView[] = []
  for (const id of ids) {
    const status = statuses.find((b) => b.id === id)
    if (!status) continue
    const accountKind = accountKinds.find((k) => kindPackage(k) === id)
    const clientInput = status.inputs?.find((i) => {
      const k = kinds.find((x) => x.identity === i.kind)
      return Boolean(k && kindHasTrait(k, "oauth2"))
    })
    const configInput = clientInput ?? status.inputs?.[0]
    const configKind = configInput
      ? kinds.find((k) => k.identity === configInput.kind)
      : undefined
    const setup = status.setup ?? []
    const configured = providerConfigured(status, kinds)
    const mine = accounts.filter((a) => a.provider === id)
    const byTokenStatus: Record<string, number> = {}
    for (const a of mine) {
      const key = a.tokenStatus ?? "not connected"
      byTokenStatus[key] = (byTokenStatus[key] ?? 0) + 1
    }
    out.push({
      id,
      name: status.name || id.slice(id.indexOf("/") + 1),
      status,
      accountKind,
      configKind,
      configRecord: configInput?.record || undefined,
      configured,
      oauth: Boolean(clientInput),
      setupSteps: setup.length,
      accounts: mine,
      byTokenStatus,
    })
  }
  return out.sort((a, b) => a.name.localeCompare(b.name))
}

// ── the next step ────────────────────────────────────────────────────────────

/** Where a provider stands on the way to a syncing account, so the card can
 * say what to do next in one sentence: enable the bundle, set the
 * credentials, add an account, connect the one that is not, or nothing.
 * `none` is a catalog provider whose closure declares no account kind: there
 * is nothing to add, and the card must not offer it. */
export type ProviderStep =
  "install" | "credentials" | "account" | "connect" | "ready" | "none"

export interface ProviderNextStep {
  step: ProviderStep
  /** The account the `connect` step is about. */
  account?: AccountView
}

export function providerNextStep(p: ProviderView): ProviderNextStep {
  if (!p.status?.installed || !p.status.enabled) return { step: "install" }
  if (p.configKind && !p.configured) return { step: "credentials" }
  if (p.accounts.length === 0) {
    return { step: p.accountKind ? "account" : "none" }
  }
  if (p.oauth) {
    const pending = p.accounts.find((a) => a.tokenStatus !== "connected")
    if (pending) return { step: "connect", account: pending }
  }
  return { step: "ready" }
}

// ── triggers on a kind ───────────────────────────────────────────────────────

/** The record-source glob grammar, mirrored from the server: `*`,
 * `<authority>/*`, `<authority>/<package>/*`, or the exact reference. */
export function kindGlobMatches(pattern: string, kind: string): boolean {
  if (pattern === "*") return true
  if (pattern.endsWith("/*")) return kind.startsWith(pattern.slice(0, -1))
  return pattern === kind
}

/** One trigger record's source, as the Connections page reads it. */
export interface TriggerSource {
  id: string
  kinds: string[]
  ops: string[]
  when: string
  enabled: boolean
}

export function triggerSourceOf(
  record: SubstrateRecord
): TriggerSource | undefined {
  const p = record.properties ?? {}
  const source = p.source as Record<string, unknown> | undefined
  const rec = source?.record as Record<string, unknown> | undefined
  if (!rec) return undefined
  const kinds = Array.isArray(rec.kinds)
    ? (rec.kinds as unknown[]).filter((k): k is string => typeof k === "string")
    : []
  const ops = Array.isArray(rec.ops)
    ? (rec.ops as unknown[]).filter((o): o is string => typeof o === "string")
    : []
  return {
    id: record.id,
    kinds,
    ops,
    when: typeof rec.when === "string" ? rec.when : "",
    enabled: p.enabled !== false,
  }
}

/** The record triggers whose source names this kind. */
export function triggersOnKind(
  triggers: SubstrateRecord[],
  kind: string
): TriggerSource[] {
  const out: TriggerSource[] = []
  for (const t of triggers) {
    const src = triggerSourceOf(t)
    if (src && src.kinds.some((pat) => kindGlobMatches(pat, kind)))
      out.push(src)
  }
  return out
}

/** The on-request triggers: the record triggers on the kind whose guard
 * reads the trait's request property, or whose id says so the way the
 * shipped bundles name them. These are what Sync now wakes after the stamp. */
export function requestTriggers(sources: TriggerSource[]): TriggerSource[] {
  return sources.filter(
    (s) =>
      s.enabled &&
      (s.when.includes("syncRequestedAt") || /-on-(request|demand)$/.test(s.id))
  )
}

/** The trigger statuses for a kind, off the whole list and the trigger
 * records: the status carries no source, so the records say which apply. */
export function statusesOnKind(
  statuses: TriggerStatus[],
  sources: TriggerSource[]
): TriggerStatus[] {
  const ids = new Set(sources.map((s) => s.id))
  return statuses.filter((s) => ids.has(s.id))
}

/** Sum a kind's triggers into the two numbers a row shows. */
export function triggerTotals(statuses: TriggerStatus[]): {
  parked: number
  lag: number
} {
  return statuses.reduce(
    (acc, s) => ({
      parked: acc.parked + s.parked,
      lag: acc.lag + (s.lag ?? 0),
    }),
    { parked: 0, lag: 0 }
  )
}

/** A count of `{key: n}` as `n key` fragments, largest first. */
export function countPhrase(counts: Record<string, number>): string {
  return Object.entries(counts)
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
    .map(([k, n]) => `${n} ${k}`)
    .join(", ")
}

/** A duration in milliseconds as a short human figure. */
export function durationText(ms: number | undefined): string {
  if (ms === undefined) return ""
  if (ms < 1000) return `${ms} ms`
  if (ms < 60_000) return `${(ms / 1000).toFixed(ms < 10_000 ? 1 : 0)} s`
  return `${Math.round(ms / 60_000)} min`
}

/** A cursor rendered as what it is — nothing, a count, or "set" — never its
 * bytes: a cursor is connector-private. */
export function cursorText(cursor: unknown): string {
  if (cursor === undefined || cursor === null || cursor === "") return "—"
  if (Array.isArray(cursor)) return `${cursor.length.toLocaleString()} entries`
  if (typeof cursor === "object")
    return `${Object.keys(cursor).length.toLocaleString()} keys`
  return "set"
}
