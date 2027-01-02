/** One dispatched tool call, as one compact line: what the agent did in
 * words, and whether it worked. Opening it says what came back: the records a
 * read found, the records a write changed, a sub-agent's reply and what its
 * chain wrote, a function's output, why a call failed. A call with nothing more to say than its check
 * mark does not open. Technical mode names the callable in full, in the actor
 * spelling the rows are stamped with, and adds the request and the response
 * verbatim.
 *
 * Changes link directly to their records below the line, and a schedule to
 * the page of all of them. A read of one record keeps the link in the
 * details. Several results show as chips.
 *
 * A live card and the same card replayed off the records are one component:
 * `ToolCallView` (lib/api/transcript.ts) is filled from the stream while the
 * run is in flight and from the `llm/message` rows afterwards. What the
 * reader has to act on renders under the line too, open or not: a suggested
 * change and a batch of questions. */

import { memo, useState } from "react"
import { approvalLineForm, toolIcon, type ToolIcon } from "@substrate/chat"
import { useQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import {
  BotIcon,
  CalendarClockIcon,
  CheckIcon,
  ChevronRightIcon,
  CircleAlertIcon,
  ClockIcon,
  DatabaseIcon,
  FileTextIcon,
  GlobeIcon,
  HourglassIcon,
  ListChecksIcon,
  MessageSquareIcon,
  PencilIcon,
  TerminalIcon,
  ToolCaseIcon,
  WrenchIcon,
  XIcon,
  type LucideIcon,
} from "lucide-react"

import { ApprovalCard } from "@/components/agent/approval-card"
import { ChangesList } from "@/components/agent/changes"
import { InteractionCard } from "@/components/agent/interaction-card"
import { MessageText } from "@/components/agent/message-text"
import { ProposalCards } from "@/components/agent/proposal-card"
import { useSandboxCall } from "@/components/agent/sandbox-calls"
import { ChangeChips, RecordChips } from "@/components/agent/tool-records"
import { ToolResultView } from "@/components/agent/tool-views"
import { CodeBlock } from "@/components/code-block"
import { IdText } from "@/components/identity/id-text"
import { KindPath } from "@/components/identity/kind-ref"
import { RecordRef } from "@/components/identity/record-ref"
import { Spinner } from "@/components/ui/spinner"
import { useTechnicalDetails } from "@/hooks/use-console-preferences"
import {
  useBackgroundRun,
  type BackgroundState,
} from "@/hooks/use-background-run"
import { useHasQueryClient } from "@/hooks/use-has-query-client"
import {
  agentName,
  callableOf,
  callToolLine,
  callWords,
  quotedAction,
  resolveTool,
  scheduledIdOf,
  toolDetails,
  toolSubject,
  wroteParts,
  wroteSentence,
  type ResolvedTool,
  type ToolDetail,
  type ToolSubject,
} from "@/lib/agent-chat"
import {
  approvalMoves,
  approvalQueryOptions,
  approvalViewOf,
  isOpenApproval,
  type ApprovalState,
  subagentApprovalsQueryOptions,
  type ApprovalView,
} from "@/lib/api/approvals"
import { kindsQueryOptions } from "@/lib/api/kinds"
import { kindByIdentity } from "@/lib/definition"
import { recordTitleQueryOptions } from "@/lib/reference-titles"
import {
  approvalIdOf,
  interactionIdOf,
  requestIdsOf,
  type ToolCallView,
} from "@/lib/api/transcript"
import type { SubstrateRecord } from "@/lib/api/types"
import { prettyJSON } from "@/lib/code"
import { HOST_FUNCTIONS } from "@/lib/agent-grants"
import {
  backgroundRun,
  inBackground,
  sandboxAction,
  type BackgroundRun,
  withoutWrapper,
} from "@/lib/sandbox"
import { toolResult } from "@/lib/tool-views"
import { toolName } from "@/lib/tools"
import { cn } from "@/lib/utils"

const TOOL_ICONS: Record<ToolIcon, LucideIcon> = {
  web: GlobeIcon,
  records: DatabaseIcon,
  write: PencilIcon,
  command: TerminalIcon,
  files: FileTextIcon,
  agent: BotIcon,
  plan: ListChecksIcon,
  tools: ToolCaseIcon,
  message: MessageSquareIcon,
  time: ClockIcon,
  tool: WrenchIcon,
}

function Payload({ label, raw }: { label: string; raw: string }) {
  const { text, json } = prettyJSON(raw)
  const [page, setPage] = useState(0)
  const size = 4096
  const pages = text.length > size ? Array.from(text) : []
  const count = Math.ceil(pages.length / size)
  const current = Math.min(page, Math.max(0, count - 1))
  return (
    <div className="flex flex-col gap-1">
      <span className="text-[11.5px] font-medium text-faint">{label}</span>
      {count > 1 ? (
        <>
          <div className="flex items-center gap-3 text-xs">
            <button
              type="button"
              disabled={!current}
              className="disabled:opacity-50"
              onClick={() => setPage(current - 1)}
            >
              Previous page
            </button>
            <span aria-live="polite">
              {current + 1} of {count}
            </span>
            <button
              type="button"
              disabled={current + 1 === count}
              className="disabled:opacity-50"
              onClick={() => setPage(current + 1)}
            >
              Next page
            </button>
          </div>
          <pre className="max-h-72 overflow-auto rounded-md bg-background p-2 font-mono text-xs [overflow-wrap:anywhere] whitespace-pre-wrap">
            {pages.slice(current * size, (current + 1) * size).join("")}
          </pre>
        </>
      ) : text ? (
        json ? (
          <CodeBlock source={text} lang="json" />
        ) : (
          // Not JSON: a tool returns whatever it returns, and tinting a stack
          // trace as if it had parsed would be a lie about the payload.
          <pre className="overflow-x-auto rounded-md bg-background p-2 font-mono text-xs [overflow-wrap:anywhere] whitespace-pre-wrap">
            {text}
          </pre>
        )
      ) : (
        <span className="text-xs text-faint">Nothing</span>
      )}
    </div>
  )
}

/** The link into a sub-agent's own thread. */
function ConversationLink({ thread }: { thread: string }) {
  return (
    <Link
      to="/agents"
      search={{ thread }}
      className="text-[12px] text-faint underline-offset-2 hover:underline"
    >
      Open its conversation
    </Link>
  )
}

/** What a sub-agent's chain wrote, as one sentence: "Wrote 3 records across
 * task, note". The kinds are words; technical mode names each by its full
 * reference. The entries themselves are in the child thread, which the line
 * links. */
function WroteLine({
  detail,
}: {
  detail: Extract<ToolDetail, { type: "wrote" }>
}) {
  const [technical] = useTechnicalDetails()
  const { records, kinds, moreKinds, thread } = detail
  const parts = wroteParts(records, kinds, moreKinds)
  return (
    <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
      {technical ? (
        <span className="min-w-0 [overflow-wrap:anywhere]">
          {parts.lead}
          {parts.kinds.map((kind, i) => (
            <span key={kind}>
              {i === 0 ? " " : ", "}
              <KindPath reference={kind} />
            </span>
          ))}
          {parts.tail}
        </span>
      ) : (
        <span className="min-w-0 [overflow-wrap:anywhere]">
          {wroteSentence(records, kinds, moreKinds)}
        </span>
      )}
      {thread && <ConversationLink thread={thread} />}
    </span>
  )
}

/** What came back, for a reader who does not read JSON. */
function Detail({ detail }: { detail: ToolDetail }) {
  switch (detail.type) {
    case "failed":
      return (
        <span>It didn’t work{detail.reason ? `: ${detail.reason}` : "."}</span>
      )
    case "found":
      if (detail.total === 0) return <span>Nothing matched.</span>
      return (
        <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <span>Found</span>
          {detail.records.map((r) => (
            <RecordRef key={`${r.kind}/${r.id}`} kind={r.kind} id={r.id} />
          ))}
          {detail.total > detail.records.length && (
            <span>and {detail.total - detail.records.length} more</span>
          )}
        </span>
      )
    case "changed":
      return <ChangesList changes={detail.changes} />
    case "wrote":
      return <WroteLine detail={detail} />
    case "reply":
      return (
        <div className="flex flex-col gap-1">
          <span className="flex flex-wrap items-center gap-x-2">
            <span>{agentName(detail.agent)} replied</span>
            {detail.thread && <ConversationLink thread={detail.thread} />}
          </span>
          <div className="text-foreground">
            <MessageText text={detail.text} />
          </div>
        </div>
      )
    case "output":
      return <Payload label="What it returned" raw={detail.raw} />
  }
}

/** Memoized: the reply under a call grows many times a second. */
export const ToolCallCard = memo(function ToolCallCard({
  call,
  agent,
}: {
  call: ToolCallView
  /** The agent that made the call, whose `tools:` say what the name means. */
  agent?: SubstrateRecord
}) {
  const { sandboxed, sandbox } = useSandboxCall()(call.callable)
  const resolved = {
    ...resolveTool(agent, call.name, call.callable),
    sandbox,
  }
  const subject = toolSubject(call, resolved)
  const client = useHasQueryClient()
  // Held here: the card below switches component when its answer lands
  // untitled, and a card the reader opened stays open across the switch.
  const [open, setOpen] = useState(false)
  // The line names the one record the call worked on; an answer that did
  // not carry its heading (an edit, a delete) has it read, as a mark does.
  if (subject && !subject.title && client) {
    return (
      <TitledToolCall
        call={call}
        resolved={resolved}
        subject={subject}
        open={open}
        onOpen={setOpen}
      />
    )
  }
  if (approvalIdOf(call) && client) {
    return (
      <HeldCall
        id={approvalIdOf(call) ?? ""}
        call={call}
        resolved={resolved}
        open={open}
        onOpen={setOpen}
      />
    )
  }
  if (call.child && client) {
    return (
      <BackgroundSubagentCall
        call={call}
        resolved={resolved}
        child={call.child}
        open={open}
        onOpen={setOpen}
      />
    )
  }
  const run = sandboxed ? backgroundRun(call.output) : undefined
  if (run && client) {
    return (
      <BackgroundCommand
        call={call}
        resolved={resolved}
        run={run}
        open={open}
        onOpen={setOpen}
      />
    )
  }
  return (
    <ToolCall call={call} resolved={resolved} open={open} onOpen={setOpen} />
  )
})

/** A call that answered while its work went on: whether that still runs or
 * waits. */
interface Background {
  goesOn: boolean
  waits: boolean
}

/** A check or a command that its sandbox goes on with after it answered the
 * call. The line says so until the watch hears its end. */
function BackgroundCommand({
  run,
  ...rest
}: {
  call: ToolCallView
  resolved: ResolvedTool
  run: BackgroundRun
  open: boolean
  onOpen: (open: boolean) => void
}) {
  const { call } = rest
  const state = useBackgroundRun(run)
  return (
    <ToolCall
      {...rest}
      background={wentOn(state)}
      call={
        state === "failed" || state === "canceled"
          ? { ...call, job: state }
          : call
      }
    />
  )
}

/** Whether a call's work went on after it answered, and whether it still
 * does. */
function wentOn(state: BackgroundState | undefined): Background | undefined {
  const goesOn = state === "waits" || state === "runs"
  return goesOn || state === "unwatched"
    ? { goesOn, waits: state === "waits" }
    : undefined
}

/** A call that was held for the owner's approval, which says where it is now
 * (decision record 0254). */
function HeldCall({
  id,
  ...rest
}: {
  id: string
  call: ToolCallView
  resolved: ResolvedTool
  open: boolean
  onOpen: (open: boolean) => void
}) {
  const record = useQuery({
    ...approvalQueryOptions(id),
    enabled: approvalMoves,
  })
  const view = record.data && approvalViewOf(record.data)
  const run = useBackgroundRun(
    view?.state === "done" && view.mcp?.sandbox
      ? backgroundRun(view.output)
      : undefined
  )
  const ended = run === "failed" || run === "canceled"
  return (
    <ToolCall
      {...rest}
      approvalState={ended ? "failed" : view?.state}
      background={wentOn(run)}
    />
  )
}

function TitledToolCall({
  subject,
  ...rest
}: {
  call: ToolCallView
  resolved: ResolvedTool
  subject: ToolSubject
  open: boolean
  onOpen: (open: boolean) => void
}) {
  const kinds = useQuery(kindsQueryOptions)
  // A kind the repository never declared refuses the batched read.
  const known = Boolean(kindByIdentity(kinds.data ?? [], subject.kind))
  const title = useQuery({
    ...recordTitleQueryOptions(subject.kind, subject.id),
    enabled: known,
  })
  return <ToolCall {...rest} title={title.data ?? undefined} />
}

/** A sub-agent's call that goes on in the background. What the sub-agent asks
 * the owner is asked on this conversation, but the answer goes into its own,
 * so the call says that it waits, and what was decided. */
function BackgroundSubagentCall({
  child,
  ...rest
}: {
  call: ToolCallView
  resolved: ResolvedTool
  child: NonNullable<ToolCallView["child"]>
  open: boolean
  onOpen: (open: boolean) => void
}) {
  const { thread, from, to } = child
  const approvals = useQuery(subagentApprovalsQueryOptions(thread))
  const asked = (approvals.data?.records ?? [])
    .filter(
      ({ createdAt }) =>
        (!from || Date.parse(createdAt) >= Date.parse(from)) &&
        (!to || Date.parse(createdAt) <= Date.parse(to))
    )
    .map(approvalViewOf)
    .reverse()
  return (
    <ToolCall
      {...rest}
      waits={asked.some((a) => a.state === "pending")}
      decided={asked.filter((a) => !isOpenApproval(a.state))}
    />
  )
}

/** A call the owner decided, in the words of the line that a call of the
 * conversation's own agent leaves in it. */
function DecidedLine({ approval }: { approval: ApprovalView }) {
  const ok = approval.state === "done"
  const Icon = ok ? CheckIcon : XIcon
  const action =
    approval.line?.action ??
    (approval.mcp?.sandbox && sandboxAction(approval.mcp.tool))
  const tool = action
    ? quotedAction(action)
    : toolName(approval.tool) || approval.tool
  return (
    <span className="flex items-start gap-1.5 pl-1 text-[12.5px] text-muted-foreground">
      <Icon
        aria-hidden
        className={cn(
          "mt-0.5 size-3.5 shrink-0",
          ok ? "text-ok" : "text-faint"
        )}
      />
      <span className="min-w-0 [overflow-wrap:anywhere]">
        {approval.state === "denied"
          ? `You declined ${tool}${approval.reason ? `: ${approval.reason}` : ""}`
          : ok
            ? `You approved ${tool}, and it ran`
            : `You approved ${tool}, but it didn’t work${approval.error ? `: ${withoutWrapper(approval.error)}` : ""}`}
      </span>
    </span>
  )
}

function ToolCall({
  call,
  resolved,
  title,
  waits,
  decided,
  background,
  approvalState = "pending",
  open,
  onOpen,
}: {
  call: ToolCallView
  resolved: ResolvedTool
  /** The heading of the one record the call worked on, read for it. */
  title?: string
  /** Its sub-agent asked for something the owner has not decided. */
  waits?: boolean
  /** What its sub-agent asked for and the owner decided. */
  decided?: ApprovalView[]
  background?: Background
  /** Where the approval that held it is, once that is read. */
  approvalState?: ApprovalState
  open: boolean
  onOpen: (open: boolean) => void
}) {
  const [technical] = useTechnicalDetails()
  const [showRaw, setShowRaw] = useState(false)
  // A background job still working reads as a running call: its handle is
  // not its result.
  const working = call.job === "working"
  // A call held for the owner's approval did not run: its card says what
  // would, and where it ended once decided (decision record 0254).
  const approval = approvalIdOf(call)
  const approved =
    Boolean(approval) && approvalLineForm(approvalState) === "doing"
  const running =
    call.ok === undefined || working || background?.goesOn || approved
  const failed =
    call.ok === false || call.job === "failed" || call.job === "canceled"
  const written = callToolLine(call, resolved)
  const toolLine = background
    ? inBackground(written, background.waits)
    : written
  const summary = background?.goesOn
    ? toolLine.doing
    : callWords(call, toolLine, resolved, title, approvalState)
  const Icon = TOOL_ICONS[toolIcon(toolLine)]
  // A propose lands a row somebody has to decide: the change is NOT applied
  // until then, so the call carries the suggestion itself.
  const proposed = requestIdsOf(call)
  // An ask's interaction renders as the form card, the same live-state rule.
  const asked = interactionIdOf(call)
  // A function whose result has a shape the console knows draws it under
  // the line, so its payload is not shown again as raw output. The host
  // functions and sub-agents have details of their own.
  const known =
    resolved.function && !HOST_FUNCTIONS.includes(resolved.function)
      ? toolResult(call)
      : undefined
  // What it scheduled is on the page of everything that is, linked below.
  const scheduled = scheduledIdOf(call, resolved)
  // The request and the interaction render as their own cards, so their
  // stamps are not listed again.
  const all = toolDetails(
    call,
    resolved,
    [...proposed, asked, approval, scheduled].filter((id): id is string =>
      Boolean(id)
    )
  ).filter((detail) => !(known && detail.type === "output"))
  // Keep a direct link even for a single change. The summary is a
  // disclosure button, so the links belong beside it, outside the button.
  const inline = all.filter(
    (detail) =>
      (detail.type === "found" && detail.records.length > 1) ||
      (detail.type === "changed" && !technical)
  )
  const details = all.filter((detail) => !inline.includes(detail))
  // A failed call that LANDED a request was not a failure: the policy held
  // the write for review, and the line says so instead of crying red.
  const held = failed && proposed.length > 0
  const opens =
    technical || details.length > 0 || inline.some((d) => d.type === "changed")
  const callable = technical ? callableOf(call, resolved) : ""
  const rawCallable = callableOf(call, resolved)
  const hasRaw = Boolean(
    rawCallable || call.arguments || call.output !== undefined
  )

  const line = (
    <div className="flex min-w-0 flex-col gap-0.5">
      <div className="flex min-w-0 items-center gap-2">
        {working && waits ? (
          <HourglassIcon
            aria-hidden="true"
            className="size-3.5 shrink-0 text-warning"
          />
        ) : running ? (
          <Spinner
            aria-hidden="true"
            className="size-3.5 shrink-0 motion-reduce:animate-none"
          />
        ) : (
          <Icon
            aria-hidden="true"
            data-icon={toolIcon(toolLine)}
            className="size-3.5 shrink-0 text-faint"
          />
        )}
        <span
          role={running ? "status" : undefined}
          className="min-w-0 [overflow-wrap:anywhere]"
        >
          {summary}
          {working &&
            (waits ? (
              <span className="block text-warning">Waiting for you</span>
            ) : (
              <span className="block text-faint">
                Working in the background
              </span>
            ))}
        </span>
        {running ? null : held ? (
          <span className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap text-warning">
            <HourglassIcon className="size-3.5" />
            Waiting for you
          </span>
        ) : approval && approvalState === "pending" ? (
          <span className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap">
            <HourglassIcon className="size-3.5" />
            Asked for your approval
          </span>
        ) : approval && approvalState === "denied" ? (
          <span className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap">
            <XIcon className="size-3.5" />
            Declined
          </span>
        ) : failed || (approval && approvalState === "failed") ? (
          <span className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap text-destructive">
            <CircleAlertIcon className="size-3.5" />
            {call.job === "canceled" ? "Canceled" : "Didn’t work"}
          </span>
        ) : (
          <CheckIcon aria-label="Done" className="size-3.5 shrink-0 text-ok" />
        )}
        {opens && (
          <ChevronRightIcon
            className={cn(
              "size-3 shrink-0 text-faint transition-transform",
              open && "rotate-90"
            )}
          />
        )}
      </div>
      {technical && callable && (
        <span className="block max-w-full pl-5.5 font-mono text-[11.5px] [overflow-wrap:anywhere] text-faint">
          {callable}
        </span>
      )}
    </div>
  )
  const lineClass =
    "inline-flex max-w-full flex-col self-start rounded-lg border bg-background px-2.5 py-1 text-left text-[12.5px] text-muted-foreground"

  return (
    <div className="flex min-w-0 flex-col gap-2">
      {opens ? (
        <button
          type="button"
          aria-expanded={open}
          onClick={() => onOpen(!open)}
          className={cn(lineClass, "cursor-pointer hover:bg-hover")}
        >
          {line}
        </button>
      ) : (
        <div className={lineClass}>{line}</div>
      )}
      {open && opens && (
        <div className="flex flex-col gap-2 rounded-lg border bg-panel px-3 py-2 text-[12.5px] text-muted-foreground">
          {details.map((detail, i) =>
            (technical || showRaw) &&
            detail.type === "output" &&
            detail.raw === call.output ? null : (
              <Detail key={`${detail.type}:${i}`} detail={detail} />
            )
          )}
          {!technical && hasRaw && (
            <button
              type="button"
              aria-expanded={showRaw}
              onClick={() => setShowRaw((v) => !v)}
              className="cursor-pointer self-start text-[12px] text-faint underline-offset-2 hover:text-foreground hover:underline"
            >
              {showRaw ? "Hide raw details" : "Show raw details"}
            </button>
          )}
          {(technical || showRaw) && (
            <>
              {rawCallable && (
                <div className="flex flex-col gap-0.5">
                  <span className="text-[11.5px] font-medium text-faint">
                    Callable
                  </span>
                  <IdText value={rawCallable} copy />
                </div>
              )}
              <Payload label="Request" raw={call.arguments} />
              {running && call.output === undefined ? (
                <span className="flex items-center gap-1.5 text-xs">
                  <Spinner className="size-3" />
                  Waiting for the result
                </span>
              ) : (
                <Payload label="Response" raw={call.output ?? ""} />
              )}
            </>
          )}
        </div>
      )}
      {decided?.map((a) => (
        <DecidedLine key={a.id} approval={a} />
      ))}
      {known && (
        <div className="pl-1">
          <ToolResultView result={known} />
        </div>
      )}
      {inline.map((detail, i) =>
        detail.type === "found" ? (
          <RecordChips
            key={`found:${i}`}
            records={detail.records}
            total={detail.total}
            label="Records found"
          />
        ) : detail.type === "changed" ? (
          <ChangeChips key={`changed:${i}`} changes={detail.changes} />
        ) : null
      )}
      {scheduled && (
        <Link
          to="/scheduled"
          className="hit-area flex items-center gap-1.5 self-start rounded-sm pl-1 text-[12.5px] text-primary-text outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring/50"
        >
          <CalendarClockIcon aria-hidden className="size-3.5" />
          See what is scheduled
        </Link>
      )}
      {proposed.length > 0 && <ProposalCards ids={proposed} />}
      {asked && <InteractionCard id={asked} />}
      {approval && <ApprovalCard id={approval} />}
    </div>
  )
}
