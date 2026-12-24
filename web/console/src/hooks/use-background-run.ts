/** Whether a check or a command that went on in the background still runs,
 * from the watch that hears its end. */

import { useQuery } from "@tanstack/react-query"

import { CORE_AUTHORITY, LLM_PACKAGE_NAME } from "@/lib/api/http"
import { recordQueryOptions } from "@/lib/api/records"
import { watchWaits, type BackgroundRun } from "@/lib/sandbox"

export type BackgroundState =
  | "waits"
  | "runs"
  /** It never ran, or nobody knows how it ended. */
  | "failed"
  | "canceled"
  | "ended"
  /** Nothing watches it, so nobody here knows. */
  | "unwatched"

export function useBackgroundRun(
  run: BackgroundRun | undefined
): BackgroundState | undefined {
  const id = run?.watch ?? ""
  const watch = useQuery({
    ...recordQueryOptions(CORE_AUTHORITY, LLM_PACKAGE_NAME, "watch", id),
    // An ended one is never read again: nothing about it changes.
    enabled: ({ state: { data } }) =>
      !!id && (!data || data.properties.state === "active"),
  })
  if (!run) return undefined
  if (!id) return "unwatched"
  // Until it is read, what the call itself said.
  if (watch.isPending) return run.waits ? "waits" : "runs"
  if (!watch.data) return "ended"
  const { state, attempts } = watch.data.properties
  switch (state) {
    case "active":
      // The summary knows of the line only once the engine has asked.
      return watchWaits(watch.data) || (!attempts && run.waits)
        ? "waits"
        : "runs"
    case "completed":
      return "ended"
    case "canceled":
      return "canceled"
    default:
      return "failed"
  }
}
