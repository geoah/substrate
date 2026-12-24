/** The tool review that new chats with an agent start with. Only one on Auto
 * uses what the owner allowed without asking. */

import { useQuery } from "@tanstack/react-query"

import {
  agentOverrideQueryOptions,
  heldAgentOverride,
  saveAgentOverride,
} from "@/lib/api/agents"

export function useAgentReview(agentId: string) {
  const override = useQuery(agentOverrideQueryOptions(agentId))
  const held = heldAgentOverride(override.data ?? [], agentId)
  const review = held?.properties.autonomy
  return {
    loaded: override.isSuccess,
    auto: review === "auto",
    /** The owner chose to be asked more than usual. */
    strict: review === "ask" || review === "read",
    startOnAuto: () => saveAgentOverride(agentId, held, { autonomy: "auto" }),
  }
}
