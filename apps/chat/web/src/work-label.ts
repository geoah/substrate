import { toolLine } from "@substrate/chat"
import type { VoiceWork } from "@substrate/client"

/** What the agent is doing now: its own summary, or the call's line. */
export function workLabel(work: VoiceWork): string {
  return "summary" in work
    ? work.summary
    : toolLine({ ...work, name: work.tool }).doing
}
