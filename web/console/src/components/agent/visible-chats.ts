import type { ChatRow } from "@/lib/agent-chat"
import { threadWaiting } from "@/lib/thread-marks"

/** How many chats show before "Show more", and how many each press adds. */
export const CHAT_PAGE = 20

/** The chats the column shows: narrowed to `agent` when picked, else
 * filtered to `primaryAgents` (plus waiting threads and `keepIds`), matching
 * the search, newest first, cut at `limit`. `more` is how many the cut hid. */
export function visibleChats(
  rows: ChatRow[],
  {
    agent,
    query,
    limit,
    primaryAgents,
    keepIds,
  }: {
    agent: string
    query: string
    limit: number
    primaryAgents?: ReadonlySet<string>
    keepIds?: ReadonlySet<string>
  }
): { chats: ChatRow[]; matched: number; more: number } {
  const needle = query.trim().toLowerCase()
  const matched = rows.filter((r) => {
    if (agent) {
      if (r.agentId !== agent) return false
    } else if (primaryAgents && primaryAgents.size > 0) {
      const isPrimary = r.agentId !== undefined && primaryAgents.has(r.agentId)
      const isKept = Boolean(keepIds?.has(r.thread.id))
      if (!isPrimary && !isKept && threadWaiting(r.thread) === 0) return false
    }
    if (needle && !r.title.toLowerCase().includes(needle)) return false
    return true
  })
  return {
    chats: matched.slice(0, limit),
    matched: matched.length,
    more: Math.max(0, matched.length - limit),
  }
}
