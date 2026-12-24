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
import { useSandboxPlace } from "@/hooks/use-sandbox-place"
import { decideApproval, type ApprovalView } from "@/lib/api/approvals"
import type { SandboxPlace } from "@/lib/sandbox-catalog"
import { refId } from "@/lib/tools"
import { publishWords, type ProposedChange } from "@/lib/workspace-diff"

/** Check the engine's sandbox stamp and remote operation. Other MCP
 * servers may offer a tool with the same name and different behaviour. */
function wordsFor(
  view: ApprovalView,
  change: ProposedChange | null,
  place: SandboxPlace | undefined
): { button?: string; note?: string } | undefined {
  if (!view.mcp?.sandbox) return undefined
  const bare = place?.bare
    ? ` It runs directly on ${place.bare}: nothing contains it, and it can do whatever the machine’s user can do.`
    : ""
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
      return { button: publishWords(change?.updates).button }
    case "workspace_exec":
      return {
        button: "Run command",
        note:
          (view.rawArguments?.keep === true
            ? "Runs exactly this command and takes the files it changes into the draft, which then needs a new check."
            : "Runs exactly this command. Files it changes don’t become part of the draft.") +
          bare,
      }
    case "workspace_check":
      return bare
        ? { note: `Runs the repository’s check over the draft.${bare}` }
        : undefined
  }
  return undefined
}

export function ApprovalDecision({
  view,
  change,
  onDecided,
}: {
  view: ApprovalView
  /** What the call would publish, if that is what it does. */
  change: ProposedChange | null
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
  const place = useSandboxPlace(
    view.mcp?.sandbox ? refId(view.mcp.server) : undefined
  )
  const words = wordsFor(view, change, place)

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
