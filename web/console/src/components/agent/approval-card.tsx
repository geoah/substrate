/** A call an agent wants to make that waits for the owner (decision record
 * 0254), in the conversation it was asked on: which agent asks, what would
 * run and with exactly what, and Approve or Decline while it waits. After
 * the decision it shows where the call ended: running, done, didn't work, or
 * declined. Approving is one CAS'd patch; the engine runs exactly the stored
 * call, never anything this card sends.
 *
 * The page that shows a card hears its approval move, and mounts the one
 * `ApprovalReview` a proposed change opens on.
 *
 * The arguments are MODEL-AUTHORED and render as plain untrusted text. */

import { memo, useState } from "react"
import { useQuery } from "@tanstack/react-query"
import { ShieldQuestionIcon } from "lucide-react"

import { ExternalLink } from "@/components/external-link"
import { ApprovalDecision } from "@/components/agent/approval-decision"
import { useShownBelow } from "@/components/agent/approvals-below"
import { ResolvedBy } from "@/components/agent/resolved-by"
import { WorkspaceChange } from "@/components/agent/workspace-diff-viewer"
import { CopyButton } from "@/components/identity/copy-button"
import { Pill } from "@/components/identity/pill"
import { StateBadge } from "@/components/identity/state-badge"
import { StageTag } from "@/components/nav/stage-tag"
import { Spinner } from "@/components/ui/spinner"
import {
  useBackgroundRun,
  type BackgroundState,
} from "@/hooks/use-background-run"
import {
  useProposedChange,
  useReviewAddress,
} from "@/hooks/use-proposed-change"
import { useSandboxPlace } from "@/hooks/use-sandbox-place"
import { callToolLine } from "@/lib/agent-chat"
import { HOST_FUNCTION_QUERY } from "@/lib/agent-grants"
import {
  agentWord,
  APPROVAL_NAME,
  approvalViewOf,
  isOpenApproval,
  variablesSentence,
  type ApprovalState,
} from "@/lib/api/approvals"
import {
  CORE_AUTHORITY,
  CORE_PACKAGE_NAME,
  LLM_PACKAGE_NAME,
} from "@/lib/api/http"
import { recordQueryOptions } from "@/lib/api/records"
import { lowerFirst } from "@/lib/kind-names"
import { backgroundRun, sandboxAction } from "@/lib/sandbox"
import { refId } from "@/lib/tools"
import { parsePublishedPullRequest, publishWords } from "@/lib/workspace-diff"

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

/** A call that is done, while its work went on in the background. */
const BACKGROUND_HEADINGS: Partial<Record<BackgroundState, string>> = {
  waits: "Approved, waiting in line",
  runs: "Approved, running in the background",
  unwatched: "Approved, went on in the background",
  failed: HEADINGS.failed,
  canceled: "Approved, then canceled",
}

/** The sandbox calls that are approved for their exact input. */
const EXACT_TOOLS = [
  "desktop_start",
  "desktop_action",
  "workspace_exec",
  "workspace_publish",
]

/** The first sentence of a function's description: what the call does. */
function firstSentence(text: string): string {
  const cut = text.search(/\.(\s|$)/)
  return (cut > 0 ? text.slice(0, cut + 1) : text).trim()
}

export const ApprovalCard = memo(function ApprovalCard({
  id,
  below,
}: {
  id: string
  /** Shown after the transcript: until the call has ended, or in every state
   * for one that has no row to go back to yet. */
  below?: "open" | "always"
}) {
  const [expanded, setExpanded] = useState(false)
  const shownBelow = useShownBelow(id) && !below
  const record = useQuery({
    ...recordQueryOptions(CORE_AUTHORITY, LLM_PACKAGE_NAME, APPROVAL_NAME, id),
    // An ended call is never read again: nothing about it changes.
    enabled: ({ state: { data } }) =>
      !data || isOpenApproval(approvalViewOf(data).state),
  })
  const view = record.data && approvalViewOf(record.data)
  const change = useProposedChange(view)
  const [, openReview] = useReviewAddress()
  const background = useBackgroundRun(
    view?.state === "done" && view.mcp?.sandbox
      ? backgroundRun(view.output)
      : undefined
  )
  const place = useSandboxPlace(
    view?.state === "pending" && view.mcp?.sandbox
      ? refId(view.mcp.server)
      : undefined
  )
  // Approving in a chat that was stopped runs the one call, and nothing
  // goes on after it.
  const thread = useQuery({
    ...recordQueryOptions(
      CORE_AUTHORITY,
      LLM_PACKAGE_NAME,
      "thread",
      view?.thread ?? ""
    ),
    enabled: view?.state === "pending" && Boolean(view.thread),
  })
  const stopped =
    view?.state === "pending" && thread.data?.properties?.status === "stopped"
  const fn = useQuery({
    ...recordQueryOptions(
      CORE_AUTHORITY,
      CORE_PACKAGE_NAME,
      "function",
      view?.function ?? ""
    ),
    enabled: Boolean(view?.function),
  })

  if (record.isPending) {
    if (below || shownBelow) return null
    return (
      <div className={CARD}>
        <span className="flex items-center gap-1.5 text-muted-foreground">
          <Spinner className="size-3" />
          Loading what it wants to do…
        </span>
      </div>
    )
  }
  if (!view) return null
  if (isOpenApproval(view.state) ? shownBelow : below === "open") return null

  const pending = view.state === "pending"
  const publishes =
    view.mcp?.sandbox === true && view.mcp.tool === "workspace_publish"
  const action = publishes
    ? publishWords(change?.updates).action
    : view.mcp?.sandbox
      ? (view.line?.action ?? sandboxAction(view.mcp.tool))
      : undefined
  const description =
    typeof fn.data?.properties.description === "string"
      ? firstSentence(fn.data.properties.description)
      : ""

  const rawArgs = view.rawArguments
  const query =
    !view.mcp &&
    (view.function === HOST_FUNCTION_QUERY ||
      (!view.function && view.tool === "query"))
  const publishedPR =
    publishes && view.state === "done"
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
  const exact =
    Boolean(view.mcp?.sandbox) && EXACT_TOOLS.includes(view.mcp?.tool ?? "")
  // The change shows a pull request's title, text and files. What is left of
  // the call pins the draft, so it waits under the details.
  const pinsDraft = (name: string) => ["task", "revision"].includes(name)
  const draftArgs = view.arguments.filter((a) =>
    change
      ? !["review", "title", "body"].includes(a.name)
      : action && pinsDraft(a.name)
  )
  const shownArgs = change
    ? []
    : view.arguments.filter((a) => !(action && pinsDraft(a.name)))

  const argumentsList = shownArgs.length > 0 && (
    <dl className="grid grid-cols-[minmax(5rem,max-content)_minmax(0,1fr)] gap-x-3 gap-y-1.5 rounded-lg bg-panel px-3 py-2 text-[13px]">
      {shownArgs.map((a) => (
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
              (exact || ["script", "review", "command"].includes(a.name)) ? (
              <code className="font-mono whitespace-pre-wrap">
                {exact &&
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
  const variables = variablesSentence(view.mcp)
  const failure = view.state === "failed" && view.error && (
    <p className="text-[12.5px] [overflow-wrap:anywhere] text-destructive">
      {view.error}
    </p>
  )

  return (
    <div className={CARD} data-slot="approval-card" data-state={view.state}>
      <div className="flex flex-wrap items-center gap-2 font-medium">
        <ShieldQuestionIcon className="size-4 shrink-0 text-faint" />
        <span>
          {(background && BACKGROUND_HEADINGS[background]) ??
            HEADINGS[view.state]}
        </span>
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
        {/* Done is the call. The heading says where its work stands. */}
        {!pending && (!background || background === "ended") && (
          <StateBadge value={view.state} className="ml-auto text-[12.5px]" />
        )}
      </div>
      {stopped && (
        <p className="text-[13px] text-muted-foreground">
          This chat was stopped. Approving runs this one call, and nobody goes
          on after it.
        </p>
      )}
      {!pending && record.data && (
        <ResolvedBy
          label={view.state === "denied" ? "Declined by" : "Approved by"}
          kind="approval"
          record={record.data}
        />
      )}
      <div className="flex flex-col gap-0.5 text-[13px]">
        {query ? (
          <span>
            {
              callToolLine(
                {
                  name: view.tool,
                  arguments: JSON.stringify(rawArgs ?? {}),
                  line: view.line,
                },
                { function: HOST_FUNCTION_QUERY }
              ).action
            }
          </span>
        ) : action && view.mcp ? (
          <>
            <span>
              {agentWord(view.agent)} {pending ? "wants" : "asked"} to{" "}
              {lowerFirst(action)}.
            </span>
            <span className="[overflow-wrap:anywhere] text-muted-foreground">
              Sandbox <StageTag stage="alpha" />
              <span className="sr-only"> (alpha)</span>
              {pending && ` · ${place?.words ?? refId(view.mcp.server)}`}
            </span>
            {pending &&
              place?.repository &&
              view.rawArguments?.repository === undefined && (
                <span className="[overflow-wrap:anywhere] text-muted-foreground">
                  {place.repository}
                </span>
              )}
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
              {!pending && variables && (
                <p className="[overflow-wrap:anywhere]">{variables}</p>
              )}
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
        {description && !query && (
          <span className="[overflow-wrap:anywhere] text-muted-foreground">
            {description}
          </span>
        )}
      </div>
      {change && (
        <WorkspaceChange
          change={change}
          decided={!pending}
          onOpen={() => void openReview(view.id)}
        />
      )}
      {(!action || pending) &&
        (!query || !pending || expanded) &&
        argumentsList}
      {(!action || pending) && variables && (
        <p className="text-[13px] [overflow-wrap:anywhere]">{variables}</p>
      )}
      {!action && failure}
      {pending && (
        <ApprovalDecision
          view={view}
          change={change}
          showDetails={query ? () => setExpanded(!expanded) : undefined}
          expanded={expanded}
        />
      )}
    </div>
  )
})

/** The cards a chat shows after its transcript: the open calls of `ids`, its
 * own and the ones a sub-agent asked on it, and every one of `kept`. */
export const OpenApprovals = memo(function OpenApprovals({
  ids,
  kept,
}: {
  ids: ReadonlySet<string>
  kept?: ReadonlySet<string>
}) {
  const all = new Set([...ids, ...(kept ?? [])])
  if (all.size === 0) return null
  return (
    <section
      aria-label="Approvals"
      className="flex flex-col gap-2 empty:hidden"
    >
      {Array.from(all, (id) => (
        <ApprovalCard
          key={id}
          id={id}
          below={kept?.has(id) ? "always" : "open"}
        />
      ))}
    </section>
  )
})
