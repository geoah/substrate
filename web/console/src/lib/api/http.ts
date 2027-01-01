/** The fetch envelope: every call to the substrate goes through `request`,
 * carries the session bearer and the actor-attribution header, and rejects
 * with `ApiError` shaped from the REST error envelope
 * (`{error: {code, message, problems}}`). A 401 on an authenticated call drops
 * the session (see session.ts).
 *
 * There is NO repository segment anywhere — the token implies the repository —
 * and no tenant. A collection path IS the kind reference split into segments:
 * `/{authority}/{package}/{kind}`, three segments, and the last of them is the
 * kind name. */

import { CORE_AUTHORITY, CORE_PACKAGE_NAME } from "@/lib/core-kinds"

import { sessionRequest, sessionExpired } from "./session"
import { ApiError, type ErrorCode, type ErrorEnvelope } from "./types"

export const API_BASE = "/api/v1"

// The seeded packages are declared in lib/core-kinds.ts; these names stay
// importable from here, where every collection path is built.
export {
  CORE_AUTHORITY,
  CORE_PACKAGE,
  CORE_PACKAGE_NAME,
  LLM_PACKAGE,
  LLM_PACKAGE_NAME,
} from "@/lib/core-kinds"

type Method = "GET" | "POST" | "PUT" | "PATCH" | "DELETE"

export interface RequestOpts {
  /** Skip the stored bearer (the door: login, register, password, totp). A 401
   * on an anonymous call never drops the session — there was no session at
   * stake. */
  anonymous?: boolean
  /** Carry this token instead of the stored one (login verification). */
  token?: string
  /** Reuse only for a retry of the exact same write. */
  idempotencyKey?: string
  signal?: AbortSignal
}

function fallbackCode(status: number): ErrorCode {
  switch (status) {
    case 400:
      return "bad_request"
    case 401:
      return "auth"
    case 403:
      return "forbidden"
    case 404:
      return "not_found"
    case 409:
      return "conflict"
    case 410:
      return "compacted"
    case 422:
      return "validation"
    case 429:
      return "rate_limited"
    case 500:
      return "internal"
    case 501:
      return "unsupported"
    case 503:
      return "unavailable"
    default:
      return "network"
  }
}

/** The words for a refusal that means the SERVER predates the route: an
 * older substrate answers a path it has never heard of with 404, a method it
 * does not route with 405, and a verb it does not implement with 501. Only for
 * a route that names no record — on a record's own path a 404 is the record.
 * `what` completes "can't … yet". Undefined for any other refusal, whose own
 * message is the one to show. */
export function olderServerMessage(
  error: unknown,
  what: string
): string | undefined {
  if (!(error instanceof ApiError)) return undefined
  if (error.status !== 404 && error.status !== 405 && error.status !== 501)
    return undefined
  return `This substrate runs an older version that can’t ${what} yet. Update it, then try again.`
}

/** The kinds of refusal the server names before its sentence. The error's
 * code says the same. */
const KIND_OF_REFUSAL =
  /^substrate: (?:validation failed|operation not allowed here|forbidden): (?=\S)/

/** The sentence of a refusal, without the server's own word for its kind. One
 * that is only the list of `problems` is those, each as it is. */
export function serverSentence(
  message: string,
  problems: readonly string[] = []
): string {
  const said = message.replace(KIND_OF_REFUSAL, "")
  return problems.length && said === `[${problems.join(" ")}]`
    ? problems.join("; ")
    : said
}

export function envelopeError(
  status: number,
  body: unknown,
  retryAfter?: number
): ApiError {
  const err = (body as Partial<ErrorEnvelope> | undefined)?.error
  const code = err?.code ?? fallbackCode(status)
  const message = err?.message
    ? serverSentence(err.message, err.problems)
    : `request failed (${status})`
  return new ApiError(
    code,
    message,
    status,
    err?.problems ?? [],
    err?.problemDetails ?? [],
    retryAfter,
    err?.reason,
    err?.repositories,
    err
  )
}

// The server's clock as the console last read it: the `Date` header of the
// newest response against the browser's clock when it arrived. The header is
// whole seconds and was written before the response travelled, so the
// instant serverNow derives from it is never later than the server's own.
let serverOffsetMs: number | undefined

// Who reads serverNow on a timer and must read it again when the offset
// moves (useNow): the first response, or a clock that jumped, would
// otherwise leave them on the browser's clock until their next tick.
const serverClockListeners = new Set<() => void>()

/** Call `fn` whenever the learned offset first arrives or moves by a second
 * or more; returns the unsubscribe. Each response's header shifts the offset
 * by under a second of travel and rounding, which no reader needs. */
export function onServerClock(fn: () => void): () => void {
  serverClockListeners.add(fn)
  return () => serverClockListeners.delete(fn)
}

/** Learn the server's clock from one response's `Date` header. */
export function noteServerDate(header: string | null, receivedAt = Date.now()) {
  if (!header) return
  const at = Date.parse(header)
  if (Number.isNaN(at)) return
  const before = serverOffsetMs
  serverOffsetMs = at - receivedAt
  if (before === undefined || Math.abs(serverOffsetMs - before) >= 1000) {
    for (const fn of serverClockListeners) fn()
  }
}

/** Now by the server's clock, from the newest `Date` header the console read;
 * the browser's own clock until one arrives. It is a lower bound: a request
 * stamped with it is never dated after the server's instant, so a value the
 * server compares with its own stamps cannot lead them because the browser's
 * clock runs ahead. */
export function serverNow(): Date {
  return new Date(Date.now() + (serverOffsetMs ?? 0))
}

/** Forget the learned clock (tests). */
export function resetServerClock() {
  serverOffsetMs = undefined
}

export async function request<T>(
  method: Method,
  path: string,
  body?: unknown,
  opts: RequestOpts = {}
): Promise<T> {
  const headers: Record<string, string> = {
    Accept: "application/json",
  }
  if (body !== undefined) headers["Content-Type"] = "application/json"
  if (opts.idempotencyKey) headers["Idempotency-Key"] = opts.idempotencyKey
  const session = sessionRequest(opts.signal)
  const token = opts.token ?? (opts.anonymous ? null : session.token)
  session.check()
  if (token) headers.Authorization = `Bearer ${token}`

  let res: Response
  let text: string
  try {
    res = await fetch(path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      signal: session.signal,
    })
    session.check()
    text = await res.text()
  } catch (cause) {
    session.check()
    throw new ApiError(
      "network",
      (cause as Error).message || "network error",
      0
    )
  }

  session.check()
  noteServerDate(res.headers?.get("Date") ?? null)
  let parsed: unknown
  if (text) {
    try {
      parsed = JSON.parse(text)
    } catch {
      parsed = undefined
    }
  }

  if (!res.ok) {
    const retryHeader = res.headers.get("Retry-After")
    const err = envelopeError(
      res.status,
      parsed,
      retryHeader ? Number(retryHeader) || undefined : undefined
    )
    if (res.status === 401 && session.token && !opts.anonymous && !opts.token)
      sessionExpired()
    throw err
  }
  return parsed as T
}

// ── the kind-reference grammar ──────────────────────────────────────────────

/** One path segment: `encodeURIComponent` turns the `/` inside a declaration
 * record's id into `%2F`, which the API decodes exactly once (`pathParam`). */
export const seg = encodeURIComponent

/** The authority of the repository's own packages (decision record 0259):
 * what it declares and the samples it copies sit under `~`, whatever the
 * repository is called, and the server answers `~` for them everywhere. It
 * is the one authority without a dot, and a record id may open with `~/`.
 * The repository's full name is another spelling of it on input only; its
 * actor texts still carry the name
 * (`agent:<repository>:<package>:<agent>`). */
export const LOCAL_AUTHORITY = "~"

/** A kind reference split into its three parts. A stored kind is always
 * authority- and package-qualified (decisions 0042, 0047); the empty answer
 * only ever comes back for a bare shorthand name, which mirrors the server's
 * `SplitKindRef`. */
export function splitKind(ref: string): {
  authority: string
  pkg: string
  name: string
} {
  const first = ref.indexOf("/")
  if (first < 0) return { authority: "", pkg: "", name: ref }
  const second = ref.indexOf("/", first + 1)
  if (second < 0) return { authority: "", pkg: "", name: ref }
  return {
    authority: ref.slice(0, first),
    pkg: ref.slice(first + 1, second),
    name: ref.slice(second + 1),
  }
}

/** A kind reference from its parts — the inverse of `splitKind`. */
export function joinKind(authority: string, pkg: string, name: string): string {
  return authority ? `${authority}/${pkg}/${name}` : name
}

/** The package's own path prefix: the authority and the package, each its own
 * segment. */
function packagePath(authority: string, pkg: string): string {
  return `${API_BASE}/${seg(authority)}/${seg(pkg)}`
}

/** The collection path of a declared kind: the authority, the package and the
 * collection segment are three path segments, and every kind carries all three
 * (decisions 0042, 0047). The collection segment IS the kind's NAME (decision
 * 0033), so everything after `/api/v1/` is the kind reference and a record's
 * path is the value a `reference` property stores. */
export function collectionPath(
  authority: string,
  pkg: string,
  name: string
): string {
  return `${packagePath(authority, pkg)}/${seg(name)}`
}

/** The core package's own collections, addressed the same way (the segment
 * is the kind name). */
export function corePath(name: string, id?: string): string {
  const base = collectionPath(CORE_AUTHORITY, CORE_PACKAGE_NAME, name)
  return id === undefined ? base : `${base}/${seg(id)}`
}

/** A repository-wide endpoint that names no kind: `/api/v1/{segments}`. The
 * changefeed, the records route, the vocabulary apply, the blob store, the
 * catalog, the merge/split and the OAuth doors live at the version root, out of the kind
 * namespace, so nothing needs a separator to sit beside a collection (decision
 * 0033). */
export function rootPath(...segments: string[]): string {
  return `${API_BASE}/${segments.map(seg).join("/")}`
}
