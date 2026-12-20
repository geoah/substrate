import { useState } from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"

import { Button } from "@/components/ui/button"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import { closeWorkspace } from "@/lib/api/agents"
import type { SubstrateRecord } from "@/lib/api/types"
import { shortDateTime } from "@/lib/format"

const idle = new Set([
  "opened",
  "edited",
  "checked",
  "verified",
  "failed",
  "interrupted",
  "check interrupted",
  "check failed",
  "base changed",
  "completed",
])

export function WorkspaceLease({
  draft,
  canEnd,
}: {
  draft: SubstrateRecord
  canEnd: boolean
}) {
  const client = useQueryClient()
  // Freeze the confirmation on the exact task version the owner saw.
  const [review, setReview] = useState<SubstrateRecord>()
  const end = useMutation({
    mutationFn: async (task: SubstrateRecord) => {
      const result = await closeWorkspace(task.id, task.version)
      if (!result.discarded)
        throw new Error("The worker did not confirm cleanup.")
    },
    onSuccess: () => setReview(undefined),
    onSettled: () => client.invalidateQueries({ queryKey: ["records"] }),
  })
  const p = draft.properties
  const stale =
    review && (review.id !== draft.id || review.version !== draft.version)
  return (
    <div className="flex flex-wrap items-center gap-2 text-xs">
      {typeof p.expiresAt === "string" && (
        <span className="text-muted-foreground">
          Expires {shortDateTime(p.expiresAt)}
        </span>
      )}
      {canEnd &&
        typeof p.phase === "string" &&
        idle.has(p.phase) &&
        typeof p.revision === "number" &&
        p.revision > 0 && (
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              end.reset()
              setReview(draft)
            }}
          >
            End sandbox
          </Button>
        )}
      {review && (
        <ConfirmDialog
          title="End this sandbox?"
          consequence="This permanently discards the private checkout and any unpublished edits. The chat and saved results remain."
          confirm="Discard workspace"
          destructive
          pending={end.isPending}
          disabled={stale}
          error={
            stale
              ? "The workspace changed. Close this dialog and review the latest revision."
              : end.error?.message
          }
          onClose={() => setReview(undefined)}
          onConfirm={() => end.mutate(review)}
        >
          <p className="text-sm [overflow-wrap:anywhere]">
            {typeof review.properties.goal === "string"
              ? review.properties.goal
              : "Working copy"}{" "}
            · Revision {String(review.properties.revision)}
          </p>
        </ConfirmDialog>
      )}
    </div>
  )
}
