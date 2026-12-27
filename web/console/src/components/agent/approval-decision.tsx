import { ApprovalActions } from "@substrate/chat"
/** Approve or decline one waiting call, in the words of what it would do. A
 * decline may say what should change, which the agent reads as a message. The
 * card and the page that shows its change both offer this, so what is being
 * sent and what was refused belong to the call, not to either of them: the
 * page may be closed before the answer is there. */

import { useId, useState } from "react"
import {
  useMutation,
  useMutationState,
  useQueryClient,
} from "@tanstack/react-query"

import { Button } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { Field, FieldError, FieldLabel } from "@/components/ui/field"
import { Spinner } from "@/components/ui/spinner"
import { Textarea } from "@/components/ui/textarea"
import { useSandboxPlace } from "@/hooks/use-sandbox-place"
import {
  decideApproval,
  type ApprovalAnswer,
  type ApprovalView,
} from "@/lib/api/approvals"
import {
  DECLINE_WORDS_MAX,
  setDeclineWords,
  useDeclineWords,
} from "@/lib/decline-words"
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

function reveal(form: HTMLFormElement | null) {
  form?.scrollIntoView({ block: "nearest" })
}

/** The field that a press on Decline opens, in the place of the buttons, so
 * that nothing typed in it can go with a yes. */
function DeclineForm({
  approval,
  sending,
  declining,
  onDecline,
  onCancel,
}: {
  approval: string
  /** A decision is on its way, and whether it is this one. */
  sending: boolean
  declining: boolean
  onDecline: (reason: string) => void
  onCancel: () => void
}) {
  const id = useId()
  const words = useDeclineWords(approval)
  const over = [...words.trim()].length > DECLINE_WORDS_MAX
  const refused = sending || over

  return (
    <form
      ref={reveal}
      className="flex flex-col gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        if (!refused) onDecline(words)
      }}
      onKeyDown={(e) => {
        // The keys that end a composition belong to it.
        if (e.nativeEvent.isComposing) return
        if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
          e.preventDefault()
          e.currentTarget.requestSubmit()
        } else if (e.key === "Escape") {
          // The page around it stays open.
          e.preventDefault()
          e.stopPropagation()
          if (!sending) onCancel()
        }
      }}
    >
      <Field data-invalid={over || undefined}>
        <FieldLabel htmlFor={id}>What should change? (optional)</FieldLabel>
        <Textarea
          id={id}
          autoFocus
          className="max-h-40"
          value={words}
          // Not disabled: that would take the focus out of the field, and a
          // decline that fails goes on in it.
          readOnly={sending}
          aria-invalid={over || undefined}
          aria-describedby={over ? `${id}-over` : undefined}
          onChange={(e) => setDeclineWords(approval, e.target.value)}
        />
        {over && (
          <FieldError id={`${id}-over`}>
            Keep it to {DECLINE_WORDS_MAX.toLocaleString("en-GB")} characters.
          </FieldError>
        )}
      </Field>
      <div className="flex flex-wrap items-center gap-1.5">
        <Button type="submit" size="sm" disabled={refused}>
          {declining && <Spinner className="size-3" />}
          Decline
        </Button>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={sending}
          onClick={onCancel}
        >
          Cancel
        </Button>
      </div>
    </form>
  )
}

export function ApprovalDecision({
  view,
  change,
  onDecided,
  showDetails,
  expanded,
}: {
  showDetails?: () => void
  expanded?: boolean
  view: ApprovalView
  /** What the call would publish, if that is what it does. */
  change: ProposedChange | null
  /** The decision went through. */
  onDecided?: () => void
}) {
  const client = useQueryClient()
  // Undefined until Decline was pressed, so that the button takes the focus
  // back from the field and never takes it when the card appears.
  const [declineOpen, setDeclineOpen] = useState<boolean>()
  const mutationKey = ["decideApproval", view.id]
  const { mutate } = useMutation({
    mutationKey,
    // Without a network it fails here and now, never sent later by itself.
    networkMode: "always",
    mutationFn: (answer: ApprovalAnswer) => decideApproval(view, answer),
    onSuccess: async () => {
      setDeclineWords(view.id, "")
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
  const answer = sending
    ? (sent.variables as ApprovalAnswer | undefined)
    : undefined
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
      {declineOpen ? (
        <DeclineForm
          approval={view.id}
          sending={sending}
          declining={answer?.approve === false}
          onDecline={(reason) => mutate({ approve: false, reason })}
          onCancel={() => setDeclineOpen(false)}
        />
      ) : (
        <div className="flex flex-wrap items-center gap-1.5">
          <ApprovalActions
            details={showDetails}
            deny={() => setDeclineOpen(true)}
            approve={() => mutate({ approve: true })}
            disabled={sending}
            denyLabel="Decline"
            approveLabel={words?.button}
            render={({ id, label, disabled, run }) => (
              <Button
                size="sm"
                variant={id === "approve" ? "default" : "ghost"}
                className={id === "deny" ? "text-destructive" : undefined}
                aria-expanded={id === "details" ? expanded : undefined}
                autoFocus={id === "deny" && declineOpen === false}
                disabled={disabled}
                onClick={run}
              >
                {id !== "details" && answer?.approve === (id === "approve") && (
                  <Spinner className="size-3" />
                )}
                {label}
              </Button>
            )}
          />
        </div>
      )}
    </>
  )
}
