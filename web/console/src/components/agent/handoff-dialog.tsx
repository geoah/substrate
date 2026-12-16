import { useState } from "react"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { agentName, agentPurpose } from "@/lib/agent-chat"
import type { SubstrateRecord } from "@/lib/api/types"

export function HandoffDialog({
  open,
  onOpenChange,
  sourceThreadId,
  sourceTitle,
  currentAgentId,
  agents,
  onConfirm,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  sourceThreadId: string
  sourceTitle: string
  currentAgentId?: string
  agents: SubstrateRecord[]
  onConfirm: (targetAgentId: string) => void
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      {open && (
        <HandoffForm
          key={`${sourceThreadId}/${currentAgentId ?? ""}`}
          sourceTitle={sourceTitle}
          currentAgentId={currentAgentId}
          agents={agents}
          onClose={() => onOpenChange(false)}
          onConfirm={onConfirm}
        />
      )}
    </Dialog>
  )
}

function HandoffForm({
  sourceTitle,
  currentAgentId,
  agents,
  onClose,
  onConfirm,
}: {
  sourceTitle: string
  currentAgentId?: string
  agents: SubstrateRecord[]
  onClose: () => void
  onConfirm: (targetAgentId: string) => void
}) {
  const defaultTarget =
    agents.find((a) => a.id !== currentAgentId && agentPurpose(a) === "primary")
      ?.id ??
    agents.find((a) => a.id !== currentAgentId)?.id ??
    currentAgentId ??
    agents[0]?.id ??
    ""

  const [target, setTarget] = useState(defaultTarget)
  const chosen = agents.find((a) => a.id === target)

  return (
    <DialogContent className="sm:max-w-md">
      <DialogHeader>
        <DialogTitle>Continue with another agent</DialogTitle>
        <DialogDescription>
          Start a new thread seeded with recent messages and task state from “
          {sourceTitle}”.
        </DialogDescription>
      </DialogHeader>
      <form
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault()
          if (!target) return
          onClose()
          onConfirm(target)
        }}
      >
        <label className="block space-y-1 text-sm">
          <span>Target agent</span>
          <select
            aria-label="Target agent"
            className="w-full rounded-md border bg-background px-2 py-1.5 text-base sm:text-sm"
            value={target}
            onChange={(event) => setTarget(event.target.value)}
          >
            {agents.map((a) => (
              <option key={a.id} value={a.id}>
                {agentName(a.id)}
                {agentPurpose(a) !== "primary" ? " (supporting)" : ""}
                {a.id === currentAgentId ? " (current)" : ""}
              </option>
            ))}
          </select>
        </label>
        <p className="text-[13px] text-muted-foreground">
          You can pick the model, sandbox environment, and allowed accounts for
          the new session before sending your first message.
        </p>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" disabled={!target}>
            Continue with {chosen ? agentName(chosen.id) : "agent"}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  )
}
