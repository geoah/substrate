/** Where a chat shows the calls that wait for its owner. A call's own row can
 * be far up, with the agent's reply under it, so an approval that is still
 * open is shown after the transcript, where the chat opens, and goes back to
 * its row once the call has ended. */

import { createContext, useContext } from "react"

/** The approvals this chat shows after its transcript while they are open. */
export const ApprovalsBelowContext = createContext<ReadonlySet<string>>(
  new Set()
)

export function useShownBelow(id: string): boolean {
  return useContext(ApprovalsBelowContext).has(id)
}
