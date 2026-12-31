/** When a token was last used, in words. The server notes one use a day at
 * most, so a use inside the last day is said as that and no finer. */

import type { TokenInfo } from "@/lib/api/types"
import { relativeTime, shortDate, shortDateTime } from "@/lib/format"

const DAY = 24 * 60 * 60 * 1000

/** "Never" only where the server recorded the token's uses from its mint: one
 * from before that may have been used earlier, so it says since when nothing
 * used it. A server that records no uses sends neither instant. */
export function lastUsedWords(
  t: TokenInfo,
  now = Date.now()
): { text: string; title?: string } {
  if (t.lastUsedAt) {
    return {
      text:
        now - Date.parse(t.lastUsedAt) < DAY
          ? "In the last day"
          : relativeTime(t.lastUsedAt, now),
      title: `Noted ${shortDateTime(t.lastUsedAt)}, once a day at most`,
    }
  }
  if (!t.usesRecordedFrom) return { text: "Unknown" }
  if (Date.parse(t.usesRecordedFrom) <= Date.parse(t.createdAt)) {
    return { text: "Never" }
  }
  return {
    text: `Not since ${shortDate(t.usesRecordedFrom)}`,
    title: "Uses before this day were not recorded",
  }
}
