/** The change a waiting or ended call proposes, and the page that shows it. */

import { useMemo } from "react"
import { useQuery } from "@tanstack/react-query"
import { parseAsString, useQueryState } from "nuqs"

import {
  earlierPullRequestQueryOptions,
  type ApprovalView,
} from "@/lib/api/approvals"
import { proposedChange, type ProposedChange } from "@/lib/workspace-diff"

/** Null for any other call. Only the engine's stamp makes it a sandbox's:
 * another server may offer a tool of the same name. The change keeps its
 * identity while the record moves, so a page of it is not drawn anew. */
export function useProposedChange(
  view: ApprovalView | undefined
): ProposedChange | null {
  const args =
    view?.mcp?.sandbox && view.mcp.tool === "workspace_publish"
      ? view.rawArguments
      : undefined
  const change = useMemo(() => (args ? proposedChange(args) : null), [args])
  const named = change?.updates
  const pending = view?.state === "pending"
  const earlier = useQuery({
    ...earlierPullRequestQueryOptions(view),
    // It is read for a decision, and not again for a call that has ended.
    enabled: Boolean(change) && !named && pending,
  })
  const updates =
    named ??
    // Nearly every publication opens one, so that is said until it is known.
    (pending && !earlier.isError ? (earlier.data ?? null) : earlier.data)
  return useMemo(() => change && { ...change, updates }, [change, updates])
}

/** The approval whose change is under review, as the address names it:
 * `?review=<id>`. Back closes the review, and a link opens it. */
export function useReviewAddress() {
  return useQueryState("review", parseAsString.withOptions({ history: "push" }))
}
