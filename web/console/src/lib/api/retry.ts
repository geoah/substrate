/** When a read the server refused is asked again, and after how long: the
 * one policy every console query follows (`main.tsx`). Transport trouble
 * gets three retries. A rate limit earns two more attempts, as does a `503 unavailable`,
 * which the server answers while its aggregate slots are busy and always
 * with a Retry-After. One narrowed to `observed_rederiving` is not asked
 * again: the re-derivation takes minutes, and the page says so with a
 * button to read again. Nor is one narrowed to `key_refused`: the vendor
 * answers the same until someone writes a working key. Nor one narrowed to
 * `set_aside`: the repository serves again only after a repair and a
 * restart. Nor is one whose
 * Retry-After is longer than
 * `MAX_WAIT_S`: a refusal only a restart lifts names 30 seconds, and a
 * page that sat loading for a minute before saying so would hide it.
 * Every other refusal is definitive. */

import type { Query, QueryClient } from "@tanstack/react-query"
import { ApiError } from "@/lib/api/types"

/** Attempts after the first. */
const RETRIES = 2

/** The longest Retry-After, in seconds, a read waits out on its own. The
 * server names a second for its busy slots. */
const MAX_WAIT_S = 5

/** react-query's own backoff: a second, two, four, up to thirty. */
const MAX_BACKOFF_MS = 30_000

/** Whether a query that failed `failureCount` times is asked again. */
export function retryRead(failureCount: number, error: unknown): boolean {
  if (error instanceof ApiError) {
    const transient =
      error.code === "network" ||
      error.code === "rate_limited" ||
      (error.code === "unavailable" &&
        error.reason !== "observed_rederiving" &&
        error.reason !== "key_refused" &&
        error.reason !== "set_aside")
    if (!transient) return false
    if (error.retryAfter && error.retryAfter > MAX_WAIT_S) return false
  }
  return failureCount < (isTransportFailure(error) ? 3 : RETRIES)
}

/** How long before the next attempt: the Retry-After the server named, in
 * milliseconds, else react-query's backoff. */
export function retryDelay(attempt: number, error: unknown): number {
  if (error instanceof ApiError && error.retryAfter && error.retryAfter > 0) {
    return error.retryAfter * 1000
  }
  return Math.min(1000 * 2 ** attempt, MAX_BACKOFF_MS)
}

/** Safari may suspend a fetch while a tab is hidden and reject it only
 * after the page comes back. Retry the affected active reads even if their
 * last good data is still fresh. A failed mutation never enters this cache. */
export function resumeReads(client: QueryClient) {
  const cache = client.getQueryCache()
  const interrupted = (query: Query) =>
    query.options.retry !== false &&
    query.state.fetchStatus === "idle" &&
    isTransportFailure(query.state.error)
  let timer: ReturnType<typeof setTimeout> | undefined
  function schedule() {
    if (timer !== undefined || document.hidden || !navigator.onLine) return
    timer = setTimeout(() => {
      timer = undefined
      resume()
    }, 30_000)
  }
  function resume() {
    clearTimeout(timer)
    timer = undefined
    if (document.hidden || !navigator.onLine) return
    void client.refetchQueries(
      { type: "active", predicate: interrupted },
      { cancelRefetch: false }
    )
  }
  const unsubscribe = cache.subscribe((event) => {
    if (
      event.type === "updated" &&
      event.action.type === "error" &&
      event.query.options.retry !== false &&
      isTransportFailure(event.action.error)
    )
      schedule()
  })
  window.addEventListener("online", resume)
  window.addEventListener("pageshow", resume)
  document.addEventListener("visibilitychange", resume)
  return () => {
    unsubscribe()
    clearTimeout(timer)
    window.removeEventListener("online", resume)
    window.removeEventListener("pageshow", resume)
    document.removeEventListener("visibilitychange", resume)
  }
}

export function isTransportFailure(error: unknown) {
  return error instanceof ApiError
    ? error.code === "network"
    : error instanceof TypeError &&
        /load failed|failed to fetch|fetch failed|networkerror/i.test(
          error.message
        )
}
