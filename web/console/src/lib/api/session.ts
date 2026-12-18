/** One token record is one sign-in. The browser writes its secret and
 * metadata together. A document never picks up a different sign-in from
 * storage: even a callback already queued by an editor belongs to the
 * document that opened it. The Apple shell supplies its own frozen session. */

import {
  shellSession as givenSession,
  renamed as shellRenamed,
  signedOut,
  type ShellSession,
} from "@/lib/shell"

import { openSession, sealSession } from "./session-storage"
import { ApiError } from "./types"

const SESSION_KEY = "substrate.session"
const LEGACY_KEYS = [
  "substrate.token",
  "substrate.repository",
  "substrate.tokenid",
  "substrate.identity",
] as const

// A token is minted once, so its record id is a non-secret generation that
// survives reload and rename. The names alone can be reassigned.
const VIEW_PREFIX = "substrate.sessionView."

function forgetViews(tokenId?: string) {
  try {
    const prefix = tokenId ? VIEW_PREFIX + tokenId + "." : undefined
    for (let i = localStorage.length - 1; i >= 0; i--) {
      const key = localStorage.key(i)
      if (
        key &&
        (key.startsWith("substrate.browse.") ||
          key.startsWith("substrate.table.") ||
          key === "substrate.console.views" ||
          (prefix && key.startsWith(prefix)))
      )
        localStorage.removeItem(key)
    }
  } catch {
    // Private browsing may deny storage.
  }
}

export function sessionViewKey(name: string): string {
  const id = getTokenId()
  if (!id && pinned !== undefined) throw new Error("No active sign-in")
  return VIEW_PREFIX + (id ?? "anonymous") + "." + name
}

// A synchronous comparison with the sealed value fences work against
// other tabs even before a storage event arrives. A different value is
// opened only by a new document, never adopted by the current one.
function slot(): string | null | undefined {
  try {
    return localStorage.getItem(SESSION_KEY)
  } catch {
    return undefined
  }
}

let browser: { value: ReturnType<typeof slot>; session: ShellSession } | null =
  null

function stored(): ShellSession | null {
  const value = slot()
  if (browser && browser.value === value) return browser.session
  if (value != null) return null
  try {
    // A console predating the single write, including the Apple app's
    // one-time retirement of a password sign-in.
    const secret = localStorage.getItem("substrate.token")
    if (!secret) return null
    return {
      secret,
      repository: localStorage.getItem("substrate.repository") ?? "",
      tokenId: localStorage.getItem("substrate.tokenid") ?? "",
      identity: localStorage.getItem("substrate.identity") ?? undefined,
    }
  } catch {
    return null
  }
}

function same(a: ShellSession | null, b: ShellSession | null) {
  return (
    a?.secret === b?.secret &&
    a?.repository === b?.repository &&
    a?.identity === b?.identity &&
    a?.tokenId === b?.tokenId
  )
}

/** Finish restoring or upgrading the password sign-in before starting
 * the router. Missing storage cannot cost an existing sign-in: remove
 * the old keys only after the replacement is committed. */
export async function restoreSession(): Promise<void> {
  for (;;) {
    const value = slot()
    if (value != null) {
      const session = await openSession(value)
      if (slot() !== value) continue
      browser = session ? { value, session } : null
      return
    }
    const legacy = stored()
    if (!legacy || appHoldsSession()) return
    const sealed = await sealSession(legacy)
    if (slot() !== value || !same(legacy, stored())) continue
    if (sealed) {
      try {
        localStorage.setItem(SESSION_KEY, sealed)
        browser = { value: sealed, session: legacy }
        dropLegacy()
      } catch {
        // The old session remains readable if the write failed.
      }
    }
    return
  }
}

let endedSecret: string | null = null
let renamedTo: { secret: string; repository: string } | null = null

function read(): ShellSession | null {
  const given = givenSession()
  if (!given) return stored()
  if (given.secret === endedSecret) return null
  return renamedTo?.secret === given.secret
    ? { ...given, repository: renamedTo.repository }
    : given
}

export function appHoldsSession(): boolean {
  return givenSession() !== undefined
}

export interface Logout {
  revocation: Promise<boolean>
  loginHint?: string
}

type Change = "local" | "renamed" | "external" | "ended" | Logout
let sessionChangedHandler: ((change: Change) => void) | null = null
let unauthorizedHandler: (() => void) | null = null
let pinned: ShellSession | null | undefined
let pinnedSlot: ReturnType<typeof slot>
let lifetime = new AbortController()

function changed(change: Change, next: ShellSession | null) {
  const previous = lifetime
  // A mounted browser document that lost its token has no next generation.
  // Its only remaining work is the explicit revoke and leaving the page.
  pinned = sessionChangedHandler ? next : undefined
  pinnedSlot = slot()
  if (pinned !== null || appHoldsSession()) lifetime = new AbortController()
  previous.abort()
  sessionChangedHandler?.(change)
}

// Storage events can be delayed until after a submit or a response. Read
// the slot synchronously too. Once superseded, this document stays closed
// even while navigation is pending or the browser has gone offline.
function current(): ShellSession | null {
  if (lifetime.signal.aborted) return null
  const session = read()
  if (
    !appHoldsSession() &&
    pinned !== undefined &&
    (pinnedSlot !== slot() || !same(pinned, session))
  ) {
    changed("external", null)
    return null
  }
  return session
}

function checkStorage() {
  if (!appHoldsSession()) current()
}

/** Pin the sign-in before mounting the router. A restored tab may have
 * been frozen the entire time another tab was signing in. */
export function setSessionChangedHandler(
  handler: ((change: Change) => void) | null
): void {
  sessionChangedHandler = handler
  pinned = handler ? read() : undefined
  pinnedSlot = slot()
  if (!handler && lifetime.signal.aborted) lifetime = new AbortController()
  if (typeof window === "undefined") return
  if (handler) {
    forgetViews()
    window.addEventListener("storage", checkStorage)
    window.addEventListener("pageshow", checkStorage)
    window.addEventListener("focus", checkStorage)
    document.addEventListener("visibilitychange", checkStorage)
  } else {
    window.removeEventListener("storage", checkStorage)
    window.removeEventListener("pageshow", checkStorage)
    window.removeEventListener("focus", checkStorage)
    document.removeEventListener("visibilitychange", checkStorage)
  }
}

export function getToken(): string | null {
  return current()?.secret ?? null
}

export function getRepository(): string | null {
  return current()?.repository || null
}

export function getIdentityName(): string | null {
  const session = current()
  return session?.identity || session?.repository || null
}

export function getTokenId(): string | null {
  return current()?.tokenId || null
}

export function hasSession(): boolean {
  return getToken() !== null
}

/** Capture before the first await. Abort frees the transport. Rechecking
 * also covers buffered bodies and transports that do not honour abort. */
export function sessionRequest(signal?: AbortSignal) {
  const token = getToken()
  const generation = lifetime.signal
  const bound = signal
    ? typeof AbortSignal.any === "function"
      ? AbortSignal.any([signal, generation])
      : signal
    : generation
  const active = () =>
    token === getToken() && !generation.aborted && !bound.aborted
  return {
    token,
    signal: bound,
    active,
    check() {
      signal?.throwIfAborted?.()
      if (!active()) throw new ApiError("auth", "The sign-in changed.", 401)
    },
  }
}

function dropLegacy() {
  for (const key of LEGACY_KEYS) localStorage.removeItem(key)
}

export function setToken(token: string): void {
  void saveSession(token, "", "")
}

function remember(session: ShellSession, sealed: string | null) {
  // On an insecure origin or with storage blocked the sign-in is confined
  // to this page. An opaque marker still ends stale tabs when possible.
  const value =
    sealed ?? "tab." + crypto.getRandomValues(new Uint32Array(4)).join(".")
  try {
    localStorage.setItem(SESSION_KEY, value)
    browser = { value, session }
    dropLegacy()
  } catch {
    dropStored()
    browser = { value: slot(), session }
  }
}

export async function saveSession(
  secret: string,
  repository: string,
  tokenId: string,
  identity?: string
): Promise<void> {
  const previous = current()
  if (lifetime.signal.aborted) return
  const session = { secret, repository, tokenId, identity }
  const generation = lifetime.signal
  const pending = sealSession(session)
  const sealed = pending && (await pending)
  if (!same(previous, current()) || generation.aborted) return
  remember(session, sealed)
  forgetViews(previous?.tokenId)
  if (previous?.tokenId && sessionChangedHandler) changed("external", null)
  else changed("local", session)
}

export async function setRepository(repository: string): Promise<void> {
  const session = current()
  if (!session) return
  const next = {
    ...session,
    repository,
    identity: session.identity ?? session.repository,
  }
  if (appHoldsSession()) {
    renamedTo = { secret: session.secret, repository }
    shellRenamed(session.tokenId, repository)
  } else {
    const generation = lifetime.signal
    const pending = sealSession(next)
    const sealed = pending && (await pending)
    if (!same(session, current()) || generation.aborted) return
    remember(next, sealed)
  }
  changed("renamed", appHoldsSession() ? read() : next)
}

export function clearSession(logout?: Logout): void {
  const session = current()
  if (lifetime.signal.aborted) return
  if (appHoldsSession()) {
    if (session) {
      endedSecret = session.secret
      signedOut(session.tokenId)
    }
  } else dropStored()
  forgetViews(session?.tokenId)
  changed(logout ?? "ended", null)
}

function dropStored(): void {
  browser = null
  try {
    dropLegacy()
    localStorage.removeItem(SESSION_KEY)
  } catch {
    // Storage disabled.
  }
}

/** An Apple app may still have the page's earlier password sign-in to
 * retire. A failed revoke leaves it for the next start. */
export async function retireStoredSession(
  fetcher: typeof fetch = fetch
): Promise<void> {
  const shell = givenSession()
  if (!shell) return
  const session = stored()
  if (!session) return
  const { secret, tokenId } = session
  if (secret !== shell.secret) {
    if (!tokenId) return
    try {
      const res = await fetcher(`/tokens/${encodeURIComponent(tokenId)}`, {
        method: "DELETE",
        headers: { Authorization: `Bearer ${secret}` },
      })
      if (!res.ok && res.status !== 401 && res.status !== 404) return
    } catch {
      return
    }
  }
  if (same(session, stored())) dropStored()
}

export function setUnauthorizedHandler(handler: (() => void) | null): void {
  unauthorizedHandler = handler
}

export function sessionExpired(): void {
  if (!hasSession()) return
  clearSession()
  unauthorizedHandler?.()
}
