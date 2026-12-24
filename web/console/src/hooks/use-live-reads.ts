import type { QueryKey } from "@tanstack/react-query"

import { useLiveRecords, type LiveFrom } from "@/hooks/use-live-records"
import { earliestRead } from "@/hooks/use-thread-marks"

/** useLiveRecords for a page made of several reads. The watch opens once each
 * of them has answered, from the oldest: opened sooner it would start at the
 * server's head, and a change made after a read and before that would never
 * be heard. */
export function useLiveReads(
  kinds: string[],
  invalidate: QueryKey[],
  reads: readonly { data?: LiveFrom; isPending: boolean }[]
) {
  useLiveRecords(
    reads.some((read) => read.isPending) ? [] : kinds,
    invalidate,
    undefined,
    earliestRead(...reads.map((read) => read.data))
  )
}
