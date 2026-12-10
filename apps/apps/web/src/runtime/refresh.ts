import { follow, type WatchCursor } from "@substrate/client"
import { useEffect } from "react"
import { toolActivity, type ToolProvider } from "./tools"

/** How long a change from the feed waits for the ones behind it, so a
 * burst of writes refetches once. */
export const FEED_SETTLE_MS = 250

/** The earlier of two positions in one history; a position in another
 * history (a restore between them) is no position, so the feed opens at
 * the live head. */
function earlier(
  a: WatchCursor | null,
  b: WatchCursor | undefined
): WatchCursor | null {
  if (!b) return a
  if (!a) return b
  if (a.generation && b.generation && a.generation !== b.generation) return null
  return a.seq <= b.seq ? a : b
}

/** Runs `refresh` whenever a record of a kind the provider's tools have
 * read changes, anywhere: at once after the program's own write, and
 * shortly after a change the change feed carries. Follows the feed over
 * exactly the kinds read so far, from the position of the read that added
 * each, so a change between a read and the feed opening is not missed.
 * A provider `createToolProvider` did not make is never refreshed. */
export function useLiveRefresh(
  provider: ToolProvider | null | undefined,
  refresh: () => void,
  settleMs = FEED_SETTLE_MS
): void {
  useEffect(() => {
    const activity = toolActivity(provider)
    if (!activity) return
    let stop: AbortController | undefined
    let followed = ""
    let cursor: WatchCursor | null = null
    let timer: ReturnType<typeof setTimeout> | undefined
    const schedule = (delay: number) => {
      clearTimeout(timer)
      timer = setTimeout(refresh, delay)
    }
    const open = (from: WatchCursor | null) => {
      const kinds = activity.kinds().sort()
      const key = kinds.join("\n")
      if (!kinds.length || key === followed) return
      followed = key
      stop?.abort()
      const mine = (stop = new AbortController())
      cursor = from
      follow(
        activity.client,
        kinds,
        from,
        (e) => {
          if (mine.signal.aborted) return
          switch (e.type) {
            case "opened":
              cursor = e.cursor
              break
            case "row":
              cursor = {
                seq: e.row.seq,
                generation: cursor?.generation ?? "",
              }
              schedule(settleMs)
              break
            case "relist":
              // The history moved under the feed: read everything again and
              // follow from the live head.
              followed = ""
              schedule(0)
              open(null)
              break
          }
        },
        mine.signal
      )
    }
    const unsubscribe = activity.subscribe((e) => {
      if (e.type === "wrote") schedule(0)
      else open(earlier(cursor, e.cursor))
    })
    open(null)
    return () => {
      unsubscribe()
      stop?.abort()
      clearTimeout(timer)
    }
  }, [provider, refresh, settleMs])
}
