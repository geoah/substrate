/** Approve or decline one waiting call, in the words of what it would do. The
 * card and the page that shows its change both offer this, so what is being
 * sent and what was refused belong to the call, not to either of them: the
 * page may be closed before the answer is there. */

import {
  useMutation,
  useMutationState,
  useQueryClient,
} from "@tanstack/react-query"

import { Button } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { Spinner } from "@/components/ui/spinner"
import { decideApproval, type ApprovalView } from "@/lib/api/approvals"

/** Check the engine's sandbox stamp and remote operation. Other MCP
 * servers may offer a tool with the same name and different behaviour. */
function wordsFor(
  view: ApprovalView,
  updates: boolean
): { button: string; note?: string } | undefined {
  if (!view.mcp?.sandbox) return undefined
  switch (view.mcp.tool) {
    case "desktop_start":
      return {
        button: "Start desktop",
        note: "The agent can observe this app. Each click, keystroke or typed message needs your approval in chat. You can stop the desktop at any time.",
      }
    case "desktop_action":
      return {
        button: "Approve action",
        note: "Approve only this action in the displayed session. Check the target and exact input. Never approve typing passwords or secrets.",
      }
    case "workspace_publish":
      return { button: updates ? "Update pull request" : "Open pull request" }
    case "workspace_exec":
      return {
        button: "Run command",
        note:
          view.rawArguments?.keep === true
            ? "Runs the exact command below inside the sandbox and takes the files it changes into the draft, which then needs a new check."
            : "Runs the exact command below inside the sandbox working copy without changing check verification.",
      }
  }
  return undefined
}

export function ApprovalDecision({
  view,
  updates = false,
  onDecided,
}: {
  view: ApprovalView
  /** The publication goes to a pull request that is already open. */
  updates?: boolean
  /** The decision went through. */
  onDecided?: () => void
}) {
  const client = useQueryClient()
  const mutationKey = ["decideApproval", view.id]
  const { mutate } = useMutation({
    mutationKey,
    // Without a network it fails here and now, never sent later by itself.
    networkMode: "always",
    mutationFn: (approve: boolean) => decideApproval(view, approve),
    onSuccess: async () => {
      onDecided?.()
      await client.invalidateQueries()
      // The call runs and the agent answers after this returns: two more
      // sweeps catch them without polling forever.
      setTimeout(() => void client.invalidateQueries(), 3000)
      setTimeout(() => void client.invalidateQueries(), 8000)
    },
    onError: () => void client.invalidateQueries(),
  })
  const sent = useMutationState({
    filters: { mutationKey },
    select: ({ state }) => state,
  }).at(-1)
  const sending = sent?.status === "pending"
  const words = wordsFor(view, updates)

  return (
    <>
      {words?.note && (
        <Callout tone="warn" size="compact">
          {words.note}
        </Callout>
      )}
      {sent?.status === "error" && (
        <p role="alert" className="text-[12.5px] text-destructive">
          That didn’t go through: {sent.error?.message}
        </p>
      )}
      <div className="flex flex-wrap items-center gap-1.5">
        <Button size="sm" disabled={sending} onClick={() => mutate(true)}>
          {sending && sent.variables === true && <Spinner className="size-3" />}
          {words?.button ?? "Approve"}
        </Button>
        <Button
          size="sm"
          variant="ghost"
          disabled={sending}
          onClick={() => mutate(false)}
        >
          {sending && sent.variables === false && (
            <Spinner className="size-3" />
          )}
          Decline
        </Button>
      </div>
    </>
  )
}
