/** A call an agent wants to make that waits for the owner (decision record
 * 0254), in the conversation it was asked on: which agent asks, what would
 * run and with exactly what, and Approve or Decline while it waits. After
 * the decision it shows where the call ended: running, done, didn't work, or
 * declined. Approving is one CAS'd patch; the engine runs exactly the stored
 * call, never anything this card sends.
 *
 * The arguments are MODEL-AUTHORED and render as plain untrusted text. */

import { useQuery, useQueryClient } from "@tanstack/react-query"
import { useState } from "react"
import { ShieldQuestionIcon } from "lucide-react"

import { ExternalLink } from "@/components/external-link"
import { useShownBelow } from "@/components/agent/approvals-below"
import { ResolvedBy } from "@/components/agent/resolved-by"
import { WorkspaceDiffViewer } from "@/components/agent/workspace-diff-viewer"
import { CopyButton } from "@/components/identity/copy-button"
import { Pill } from "@/components/identity/pill"
import { StateBadge } from "@/components/identity/state-badge"
import { StageTag } from "@/components/nav/stage-tag"
import { Button } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { Spinner } from "@/components/ui/spinner"
import { useLiveRecords } from "@/hooks/use-live-records"
import {
  agentWord,
  APPROVAL_NAME,
  approvalViewOf,
  decideApproval,
  isOpenApproval,
  type ApprovalState,
  type ApprovalView,
} from "@/lib/api/approvals"
import {
  CORE_AUTHORITY,
  CORE_PACKAGE_NAME,
  LLM_PACKAGE_NAME,
} from "@/lib/api/http"
import { recordQueryOptions } from "@/lib/api/records"
import { sandboxAction } from "@/lib/sandbox"
import { refId } from "@/lib/tools"
import { APPROVAL_KIND } from "@/lib/core-kinds"
import {
  parsePublishedPullRequest,
  parseWorkspaceReview,
} from "@/lib/workspace-diff"

const CARD =
  "flex flex-col gap-2.5 rounded-surface border border-border-strong bg-background px-3.5 py-3 text-sm"

const HEADINGS: Record<ApprovalState, string> = {
  pending: "Waiting for your approval",
  approved: "Approved, starting",
  running: "Approved, running",
  done: "Approved and done",
  failed: "Approved, but it didn’t work",
  denied: "Declined",
}

/** The first sentence of a function's description: what the call does. */
function firstSentence(text: string): string {
  const cut = text.search(/\.(\s|$)/)
  return (cut > 0 ? text.slice(0, cut + 1) : text).trim()
}

/** The account a call names, without the digest that pins it. */
function accountName(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined
  return value.replace(/ \([0-9a-f]{64}\)$/, "") || undefined
}

/** Check the engine's sandbox stamp and remote operation. Other MCP
 * servers may offer a tool with the same name and different behaviour. */
function reviewFor(
  view: ApprovalView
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
      return { button: "Open pull request" }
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

function ApprovalDecision({
  review,
  deciding,
  error,
  decide,
}: {
  review: ReturnType<typeof reviewFor>
  deciding: "approve" | "decline" | null
  error: string | null
  decide: (approve: boolean) => Promise<void>
}) {
  return (
    <>
      {review?.note && (
        <Callout tone="warn" size="compact">
          {review.note}
        </Callout>
      )}
      {error && (
        <p role="alert" className="text-[12.5px] text-destructive">
          That didn’t go through: {error}
        </p>
      )}
      <div className="flex flex-wrap items-center gap-1.5">
        <Button
          size="sm"
          disabled={deciding !== null}
          onClick={() => {
            void decide(true)
          }}
        >
          {deciding === "approve" && <Spinner className="size-3" />}
          {review?.button ?? "Approve"}
        </Button>
        <Button
          size="sm"
          variant="ghost"
          disabled={deciding !== null}
          onClick={() => void decide(false)}
        >
          {deciding === "decline" && <Spinner className="size-3" />}
          Decline
        </Button>
      </div>
    </>
  )
}

export function ApprovalCard({
  id,
  onlyOpen = false,
}: {
  id: string
  /** Shown after the transcript: only until the call has ended. */
  onlyOpen?: boolean
}) {
  const client = useQueryClient()
  const shownBelow = useShownBelow(id) && !onlyOpen
  const record = useQuery(
    recordQueryOptions(CORE_AUTHORITY, LLM_PACKAGE_NAME, APPROVAL_NAME, id)
  )
  const view = record.data ? approvalViewOf(record.data) : undefined
  const fn = useQuery({
    ...recordQueryOptions(
      CORE_AUTHORITY,
      CORE_PACKAGE_NAME,
      "function",
      view?.function ?? ""
    ),
    enabled: Boolean(view?.function),
  })
  const [deciding, setDeciding] = useState<"approve" | "decline" | null>(null)
  const [error, setError] = useState<string | null>(null)
  // While an approved call runs, the record moves without the owner: the
  // change feed re-reads it until it ends.
  const moving = view?.state === "approved" || view?.state === "running"
  useLiveRecords(moving ? [APPROVAL_KIND] : [], [["record"], ["records"]])

  async function decide(approve: boolean, done?: () => void) {
    if (!view) return
    setDeciding(approve ? "approve" : "decline")
    setError(null)
    try {
      await decideApproval(view, approve)
      done?.()
      await client.invalidateQueries()
      // The call runs and the agent answers after this returns: two more
      // sweeps catch them without polling forever.
      setTimeout(() => void client.invalidateQueries(), 3000)
      setTimeout(() => void client.invalidateQueries(), 8000)
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
      void client.invalidateQueries()
    } finally {
      setDeciding(null)
    }
  }

  if (record.isPending) {
    if (onlyOpen || shownBelow) return null
    return (
      <div className={CARD}>
        <span className="flex items-center gap-1.5 text-muted-foreground">
          <Spinner className="size-3" />
          Loading what it wants to do…
        </span>
      </div>
    )
  }
  if (record.isError || !view) return null
  if (isOpenApproval(view.state) ? shownBelow : onlyOpen) return null

  const pending = view.state === "pending"
  const review = reviewFor(view)
  const action = view.mcp?.sandbox ? sandboxAction(view.mcp.tool) : undefined
  const description =
    typeof fn.data?.properties.description === "string"
      ? firstSentence(fn.data.properties.description)
      : ""

  const rawArgs = view.rawArguments
  const rawReviewText =
    view.mcp?.sandbox &&
    view.mcp.tool === "workspace_publish" &&
    typeof rawArgs?.review === "string"
      ? rawArgs.review
      : ""
  const parsedReview = rawReviewText
    ? parseWorkspaceReview(rawReviewText)
    : null
  const prTitle =
    typeof rawArgs?.title === "string" && rawArgs.title
      ? rawArgs.title
      : undefined
  const prBody =
    typeof rawArgs?.body === "string" && rawArgs.body ? rawArgs.body : undefined
  const publishedPR =
    view.mcp?.sandbox &&
    view.mcp.tool === "workspace_publish" &&
    view.state === "done"
      ? parsePublishedPullRequest(view.output)
      : null
  const isBackgroundSandboxCall =
    Boolean(view.mcp?.sandbox) &&
    ["workspace_exec", "workspace_check", "workspace_run"].includes(
      view.mcp?.tool ?? ""
    ) &&
    rawArgs?.background === true
  const isCopyableCommandTool =
    Boolean(view.mcp?.sandbox) &&
    ["workspace_exec", "workspace_check", "workspace_run"].includes(
      view.mcp?.tool ?? ""
    )
  // The review shows a pull request's title, text and change. What is left
  // of the call pins the draft, so it waits under the details.
  const draftArgs = parsedReview
    ? view.arguments.filter((a) =>
        ["task", "revision", "githubAccount"].includes(a.name)
      )
    : []

  const decision = pending
    ? (done?: () => void) => (
        <ApprovalDecision
          review={review}
          deciding={deciding}
          error={error}
          decide={(approve) => decide(approve, done)}
        />
      )
    : undefined

  const change = parsedReview && (
    <WorkspaceDiffViewer
      id={view.id}
      review={parsedReview}
      rawReview={rawReviewText}
      title={prTitle}
      body={prBody}
      account={accountName(rawArgs?.githubAccount)}
      decision={decision}
    />
  )
  const argumentsList = !parsedReview && view.arguments.length > 0 && (
    <dl className="grid grid-cols-[minmax(5rem,max-content)_minmax(0,1fr)] gap-x-3 gap-y-1.5 rounded-lg bg-panel px-3 py-2 text-[13px]">
      {view.arguments.map((a) => (
        <div key={a.name} className="contents">
          <dt className="text-muted-foreground">{a.label}</dt>
          <dd className="max-h-64 min-w-0 overflow-y-auto [overflow-wrap:anywhere] whitespace-pre-wrap">
            {isCopyableCommandTool && ["command", "script"].includes(a.name) ? (
              <div className="flex items-start justify-between gap-2 rounded bg-background/70 p-2">
                <code className="min-w-0 flex-1 font-mono whitespace-pre-wrap">
                  {a.value}
                </code>
                <CopyButton
                  value={a.value}
                  label={`Copy ${a.label.toLowerCase()}`}
                />
              </div>
            ) : view.mcp &&
              (review || ["script", "review", "command"].includes(a.name)) ? (
              <code className="font-mono whitespace-pre-wrap">
                {review &&
                view.mcp.tool === "desktop_action" &&
                ["text", "label"].includes(a.name)
                  ? JSON.stringify(a.value)
                  : a.value}
              </code>
            ) : (
              a.value
            )}
          </dd>
        </div>
      ))}
    </dl>
  )
  const failure = view.state === "failed" && view.error && (
    <p className="text-[12.5px] [overflow-wrap:anywhere] text-destructive">
      {view.error}
    </p>
  )

  return (
    <div className={CARD} data-slot="approval-card" data-state={view.state}>
      <div className="flex flex-wrap items-center gap-2 font-medium">
        <ShieldQuestionIcon className="size-4 shrink-0 text-faint" />
        <span>{HEADINGS[view.state]}</span>
        {isBackgroundSandboxCall && (
          <Pill tone="neutral" dot={false}>
            Background
          </Pill>
        )}
        {publishedPR && (
          <ExternalLink
            href={publishedPR.url}
            className="text-xs font-medium text-primary-text hover:underline"
          >
            PR #{publishedPR.number}
          </ExternalLink>
        )}
        {!pending && (
          <StateBadge value={view.state} className="ml-auto text-[12.5px]" />
        )}
      </div>
      {!pending && record.data && (
        <ResolvedBy
          label={view.state === "denied" ? "Declined by" : "Approved by"}
          kind="approval"
          record={record.data}
        />
      )}
      <div className="flex flex-col gap-0.5 text-[13px]">
        {action && view.mcp ? (
          <>
            <span>
              {agentWord(view.agent)} {pending ? "wants" : "asked"} to{" "}
              {action.toLowerCase()}.
            </span>
            <span className="[overflow-wrap:anywhere] text-muted-foreground">
              Sandbox <StageTag stage="alpha" />
              <span className="sr-only"> (alpha)</span>
              {pending && ` · ${refId(view.mcp.server)}`}
            </span>
            <details className="text-muted-foreground">
              <summary className="cursor-pointer">Developer details</summary>
              <code className="[overflow-wrap:anywhere]">
                {view.mcp.server} · {view.mcp.tool}
              </code>
              {draftArgs.map((a) => (
                <p key={a.name} className="[overflow-wrap:anywhere]">
                  {a.label} <code>{a.value}</code>
                </p>
              ))}
              {!pending && argumentsList}
              {failure}
            </details>
          </>
        ) : (
          <>
            <span>
              {agentWord(view.agent)} {pending ? "wants" : "asked"} to run{" "}
              <span className="font-mono text-[12.5px] [overflow-wrap:anywhere]">
                {view.mcp?.tool ?? view.tool}
              </span>
            </span>
            {view.mcp && (
              <span className="text-muted-foreground">
                MCP server{" "}
                <code className="text-[12.5px] [overflow-wrap:anywhere]">
                  {view.mcp.server}
                </code>
              </span>
            )}
          </>
        )}
        {description && (
          <span className="[overflow-wrap:anywhere] text-muted-foreground">
            {description}
          </span>
        )}
      </div>
      {change}
      {(!action || pending) && argumentsList}
      {!action && failure}
      {decision?.()}
    </div>
  )
}

/** The open approvals among `ids`, after the transcript: the calls of this
 * conversation and the ones a sub-agent asked on it, whose own rows are in
 * the sub-agent's thread. */
export function OpenApprovals({ ids }: { ids: Iterable<string> }) {
  const cards = Array.from(ids, (id) => (
    <ApprovalCard key={id} id={id} onlyOpen />
  ))
  if (cards.length === 0) return null
  return (
    <section
      aria-label="Approvals"
      className="flex flex-col gap-2 empty:hidden"
    >
      {cards}
    </section>
  )
}
