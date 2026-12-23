/** Where a chat shows the calls that wait for its owner. A call's own row can
 * be far up, with the agent's reply under it, so an approval that is still
 * open is shown after the transcript, where the chat opens, and goes back to
 * its row once the call has ended. */

import { createContext, useContext, useMemo, useState } from "react"

/** The approvals this chat shows after its transcript while they are open. */
export const ApprovalsBelowContext = createContext<ReadonlySet<string>>(
  new Set()
)

export function useShownBelow(id: string): boolean {
  return useContext(ApprovalsBelowContext).has(id)
}

/** The same ids are the same set, so a reply that streams in draws no card
 * again. */
function useIdSet(ids: Iterable<string>): ReadonlySet<string> {
  const key = [...new Set(ids)].join(" ")
  return useMemo(() => new Set(key ? key.split(" ") : []), [key])
}

/** `below` holds every approval that can be open: the ones read as open, whose
 * rows may not be loaded or belong to a sub-agent, and the ones the turns
 * name, which that read may not hold yet. Each card knows whether it is.
 *
 * `kept` holds the ones that were open during the run that is still going and
 * that no turn names: they have no row to go back to until its rows are read,
 * so their cards stay, whatever became of the call. */
export function useApprovalsBelow({
  open,
  named,
  busy,
}: {
  open: string[]
  named: string[]
  busy: boolean
}) {
  const [asked, setAsked] = useState<string[]>([])
  const fresh = busy ? open.filter((id) => !asked.includes(id)) : []
  if (fresh.length) setAsked([...asked, ...fresh])
  else if (!busy && asked.length) setAsked([])
  return {
    below: useIdSet([...open, ...named]),
    kept: useIdSet(busy ? asked.filter((id) => !named.includes(id)) : []),
  }
}
