/** The page that shows a proposed change over the chat it was asked on, while
 * the address names its approval: `?review=<id>`. A chat has one, whatever
 * its cards do: the page stays as it was left when the call ends and its
 * card moves to the call's row, and it opens for a call whose row is not
 * loaded or belongs to a sub-agent. */

import { memo, useEffect, useRef, useState } from "react"
import { useQuery } from "@tanstack/react-query"

import { ApprovalDecision } from "@/components/agent/approval-decision"
import { WorkspaceChangePage } from "@/components/agent/workspace-diff-viewer"
import {
  useProposedChange,
  useReviewAddress,
} from "@/hooks/use-proposed-change"
import { APPROVAL_NAME, approvalViewOf } from "@/lib/api/approvals"
import { CORE_AUTHORITY, LLM_PACKAGE_NAME } from "@/lib/api/http"
import { recordQueryOptions } from "@/lib/api/records"

function Review({
  id,
  open,
  onClose,
}: {
  id: string
  open: boolean
  onClose: () => void
}) {
  const record = useQuery(
    recordQueryOptions(CORE_AUTHORITY, LLM_PACKAGE_NAME, APPROVAL_NAME, id)
  )
  const view = record.data && approvalViewOf(record.data)
  const change = useProposedChange(view)
  if (!view || !change) return null
  return (
    <WorkspaceChangePage change={change} open={open} onClose={onClose}>
      {view.state === "pending" && (
        <ApprovalDecision view={view} change={change} onDecided={onClose} />
      )}
    </WorkspaceChangePage>
  )
}

export const ApprovalReview = memo(function ApprovalReview() {
  const [id, setId] = useReviewAddress()
  // Opened here, the page is one step ahead of the chat in the history, and
  // closing goes back to it. One that a link opened has no such step.
  const [linked, setLinked] = useState(Boolean(id))
  if (linked && !id) setLinked(false)
  // The last one shown, which is still drawn while the page fades out.
  const [last, setLast] = useState(id)
  if (id && id !== last) setLast(id)

  const shown = useRef<string | null>(null)
  useEffect(() => {
    shown.current = id
    return () => {
      shown.current = null
    }
  }, [id])

  function close(from: string) {
    // Back may have closed it while a decision was on its way, and another
    // may be open by now. A second step back would leave the chat, or close
    // the one being read.
    if (shown.current !== from) return
    shown.current = null
    if (linked) void setId(null, { history: "replace" })
    else window.history.back()
  }

  if (!last) return null
  return (
    <Review
      key={last}
      id={last}
      open={Boolean(id)}
      onClose={() => close(last)}
    />
  )
})
