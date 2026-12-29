/** The conversation itself: your messages as bubbles on the right, the
 * agent's turns on the left under its mark — what it did as compact tool
 * lines, what it suggested as cards, what it said as text — and a caret on
 * the turn still arriving. Everything here renders `TurnView`s, so the live
 * run and the reloaded thread are one render path.
 *
 * Consecutive assistant turns are ONE reply to the reader: a loop that reads,
 * then suggests, then answers is three turns on the wire and one message on
 * screen. Within a turn, its tool calls sit above its text, because one
 * completion produces both and the text is what follows the calls; the
 * model's thinking, when it shows any, sits above both, folded. */

import { memo } from "react"
import { replaceEqualDeep } from "@tanstack/react-query"
import {
  CheckCircle2Icon,
  CheckIcon,
  ChevronRightIcon,
  ClockIcon,
  FastForwardIcon,
  FoldVerticalIcon,
  GitPullRequestIcon,
  WrenchIcon,
  XCircleIcon,
} from "lucide-react"

import { ExternalLink } from "@/components/external-link"
import { AgentMark } from "@/components/agent/agent-mark"
import { ChangesList } from "@/components/agent/changes"
import { PictureGallery } from "@/components/media/picture"
import { MessageText } from "@/components/agent/message-text"
import { Reasoning } from "@/components/agent/reasoning"
import { ToolCallCard } from "@/components/agent/tool-call"
import { TriggerContext } from "@/components/agent/trigger-context"
import { CopyButton } from "@/components/identity/copy-button"
import { IdText } from "@/components/identity/id-text"
import { RecordRef } from "@/components/identity/record-ref"
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible"
import { useTechnicalDetails } from "@/hooks/use-console-preferences"
import {
  agentName,
  quotedAction,
  resolveTool,
  scheduledIdOf,
} from "@/lib/agent-chat"
import { HOST_FUNCTIONS, HOST_FUNCTION_WRITE } from "@/lib/agent-grants"
import { thinkingLabel } from "@/lib/thinking-time"
import {
  approvalIdOf,
  approvalNoticeOf,
  decisionNoticeOf,
  deliveryNoticeOf,
  interactionIdOf,
  interactionNoticeOf,
  jobNoticeOf,
  nextRunNoticeOf,
  requestIdOf,
  scheduleNoticeOf,
  scheduleWords,
  type CompactionView,
  type JobNotice,
  type ToolCallView,
  type TurnView,
} from "@/lib/api/transcript"
import type { SubstrateRecord } from "@/lib/api/types"
import { splitRecordPath } from "@/lib/record-path"
import { backgroundRun, withoutWrapper } from "@/lib/sandbox"
import { toolResult } from "@/lib/tool-views"
import { toolName } from "@/lib/tools"
import { nextRunWords } from "@/lib/turn-outcome"
import { watchNoticeOf, type WatchNotice } from "@/lib/watch-notice"
import { cn } from "@/lib/utils"
import { ReplySources } from "@/components/agent/reply-sources"
import { useSandboxCall } from "@/components/agent/sandbox-calls"

/** A row of the transcript is drawn again when something it was given has
 * changed, not when the reply below it grows. The rows are folded anew by
 * every read, so turns that are other objects are compared by what they
 * hold; `replaceEqualDeep` answers its first argument when the two are
 * equal. What a row reads for itself (a context, a query, the
 * technical-details setting) draws it again on its own. */
function sameProps<P extends object>(before: P, after: P): boolean {
  return replaceEqualDeep(before, after) === before
}

/** What ran in the background: a sub-agent by its name, any other call by what
 * it reads as where that is known, else by the callable behind the name the
 * model saw. */
function jobName(
  ended: JobNotice,
  agent?: SubstrateRecord,
  action?: string
): string {
  const resolved = resolveTool(agent, ended.name, ended.callable)
  if (resolved.subagent) return agentName(resolved.subagent)
  if (action) return quotedAction(action)
  return toolName(resolved.function ?? ended.name) || "A tool"
}

/** News of a pull request the conversation follows, or of work in its
 * sandbox's background, as one quiet line. */
function WatchTurn({ notice }: { notice: WatchNotice }) {
  const { tone, before, after, pull } = notice
  const Icon =
    tone === "ok"
      ? CheckCircle2Icon
      : tone === "bad"
        ? XCircleIcon
        : GitPullRequestIcon
  const name = pull && `PR #${pull.number}`
  return (
    <div
      data-slot="watch"
      className="flex items-start justify-center gap-1.5 text-[12.5px] text-muted-foreground"
    >
      <Icon
        className={cn(
          "mt-0.5 size-3.5 shrink-0",
          tone === "ok" ? "text-ok" : "text-faint"
        )}
      />
      <span>
        {before}
        {pull?.url ? (
          <ExternalLink
            href={pull.url}
            className="font-medium text-primary-text hover:underline"
          >
            {name}
          </ExternalLink>
        ) : (
          name
        )}
        {after}
      </span>
    </div>
  )
}

/** The substrate's own turn: a decision, an answer or a background job's end
 * as one quiet line, or — for a system row this reader cannot decode — the
 * raw content, so nothing in a thread is ever silently dropped. */
const SystemTurn = memo(function SystemTurn({
  turn,
  agentId,
  agent,
  action: said,
}: {
  turn: TurnView
  agentId?: string
  agent?: SubstrateRecord
  /** What the call that the turn is about would do, as its line says. */
  action?: string
}) {
  const [technical] = useTechnicalDetails()
  const sandboxCall = useSandboxCall()
  const nextRun = nextRunNoticeOf(turn)
  if (nextRun)
    return (
      <div
        data-slot="next-run"
        className="flex items-start justify-center gap-1.5 text-[12.5px] text-muted-foreground"
      >
        <FastForwardIcon className="mt-0.5 size-3.5 shrink-0 text-faint" />
        <span>
          {nextRunWords(nextRun, agentId ? agentName(agentId) : "The agent")}
        </span>
      </div>
    )
  const watch = watchNoticeOf(turn)
  if (watch) return <WatchTurn notice={watch} />
  const schedule = scheduleNoticeOf(turn)
  if (schedule)
    return (
      <div
        data-slot="schedule"
        className="flex items-start justify-center gap-1.5 text-[12.5px] text-muted-foreground"
      >
        <ClockIcon className="mt-0.5 size-3.5 shrink-0 text-faint" />
        <span className="[overflow-wrap:anywhere]">
          {scheduleWords(schedule)}
        </span>
      </div>
    )
  const notice = decisionNoticeOf(turn)
  const interaction = interactionNoticeOf(turn)
  const ended = jobNoticeOf(turn)
  const approval = approvalNoticeOf(turn)
  const target = notice?.target ? splitRecordPath(notice.target) : undefined
  const action =
    said ?? sandboxCall((approval ?? ended)?.callable).sandbox?.action
  const approvedTool = action
    ? quotedAction(action)
    : approval && (toolName(approval.tool) || approval.tool)
  const positive = approval
    ? approval.decision === "approved" && approval.ok !== false
    : interaction
      ? interaction.event === "interactionAnswered"
      : ended
        ? ended.ok
        : notice?.decision === "accepted"
  const Icon = positive ? CheckCircle2Icon : XCircleIcon
  return (
    <div className="flex flex-col items-center gap-1.5 text-[12.5px] text-muted-foreground">
      {interaction || notice || ended || approval ? (
        <div className="flex flex-wrap items-center justify-center gap-1.5">
          <Icon
            className={positive ? "size-3.5 text-ok" : "size-3.5 text-faint"}
          />
          {approval ? (
            <span className="[overflow-wrap:anywhere]">
              {approval.decision === "denied"
                ? `You declined ${approvedTool}${approval.said ? ":" : ""}`
                : approval.ok === false
                  ? `You approved ${approvedTool}, but it didn’t work${approval.error ? `: ${withoutWrapper(approval.error)}` : ""}`
                  : `You approved ${approvedTool}, and it ${approval.background ? "went on in the background" : "ran"}`}
            </span>
          ) : ended ? (
            <span>
              {jobName(ended, agent, action)}{" "}
              {ended.ok
                ? "finished in the background"
                : "didn’t finish in the background"}
            </span>
          ) : interaction ? (
            <span>
              You{" "}
              {interaction.event === "interactionAnswered"
                ? "answered its questions"
                : "dismissed its questions"}
              {interaction.answers &&
                `: ${interaction.answers.map((a) => a.selected.join(", ")).join("; ")}`}
            </span>
          ) : notice ? (
            <>
              <span>
                You{" "}
                {notice.decision === "accepted"
                  ? notice.deleted
                    ? "applied the deletion of"
                    : "applied the change to"
                  : "dismissed the change to"}
              </span>
              {target ? (
                <RecordRef kind={target.kind} id={target.id} />
              ) : (
                <span>a record</span>
              )}
              {notice.adjusted && <span>with your edits</span>}
              {technical && notice.version !== undefined && (
                <span className="text-[11.5px] text-faint">
                  v{notice.version}
                </span>
              )}
            </>
          ) : null}
        </div>
      ) : (
        <p className="max-w-[85%] font-mono text-xs [overflow-wrap:anywhere] whitespace-pre-wrap">
          {turn.content}
        </p>
      )}
      {approval?.said && (
        <p className="max-w-[85%] text-[13px] [overflow-wrap:anywhere] whitespace-pre-wrap text-foreground">
          {approval.said}
        </p>
      )}
      {technical && turn.changes && turn.changes.length > 0 && (
        <ChangesList changes={turn.changes} />
      )}
    </div>
  )
}, sameProps)

/** What a compaction cost and covered, in sentences, for technical mode. */
function compactionSentences(c: CompactionView): string[] {
  const out: string[] = []
  if (c.covered !== undefined)
    out.push(
      `It stands in for ${c.covered.toLocaleString()} ${c.covered === 1 ? "message" : "messages"}.`
    )
  if (c.tokensBefore !== undefined)
    out.push(
      `The conversation had reached ${c.tokensBefore.toLocaleString()} tokens.`
    )
  const used =
    c.promptTokens !== undefined || c.completionTokens !== undefined
      ? (c.promptTokens ?? 0) + (c.completionTokens ?? 0)
      : undefined
  if (c.model && used !== undefined)
    out.push(
      `${c.model} wrote the summary with ${used.toLocaleString()} tokens.`
    )
  else if (c.model) out.push(`${c.model} wrote the summary.`)
  else if (used !== undefined)
    out.push(`Writing the summary took ${used.toLocaleString()} tokens.`)
  return out
}

/** The engine's fold of older turns: one quiet line where it happened. The
 * turns it covers stay above it as they were; the summary the model reads in
 * their place opens under the line, folded until asked for. A live
 * `compacted` event has no text yet, so it shows the line alone until the
 * stored row replaces it. */
const SummaryTurn = memo(function SummaryTurn({ turn }: { turn: TurnView }) {
  const [technical] = useTechnicalDetails()
  const facts = turn.compaction ?? {}
  const sentences = technical ? compactionSentences(facts) : []
  const expandable = turn.content.trim() !== ""
  const line = (
    <>
      <FoldVerticalIcon className="size-3.5 shrink-0 text-faint" />
      <span>Earlier conversation compacted</span>
    </>
  )
  return (
    <Collapsible
      data-slot="compaction"
      className="group/summary flex flex-col items-center gap-1.5 text-[12.5px] text-muted-foreground"
    >
      {expandable ? (
        <CollapsibleTrigger className="flex cursor-pointer items-center gap-1.5 hover:text-foreground">
          {line}
          <ChevronRightIcon className="size-3.5 shrink-0 text-faint transition-transform group-data-open/summary:rotate-90" />
        </CollapsibleTrigger>
      ) : (
        <div className="flex items-center gap-1.5">{line}</div>
      )}
      {sentences.length > 0 && (
        <p className="max-w-[85%] text-center text-[11.5px] text-faint">
          {sentences.join(" ")}
        </p>
      )}
      {technical && facts.from && facts.through && (
        <p className="flex max-w-[85%] flex-wrap items-center justify-center gap-1 text-[11.5px] text-faint">
          <span>Covers</span>
          <IdText value={facts.from} />
          <span>through</span>
          <IdText value={facts.through} />
        </p>
      )}
      {expandable && (
        <CollapsibleContent className="w-full max-w-[680px]">
          <div className="rounded-lg border bg-panel px-3.5 py-2.5 text-left text-sm leading-relaxed text-foreground">
            <MessageText text={turn.content} />
          </div>
        </CollapsibleContent>
      )}
    </Collapsible>
  )
}, sameProps)

/** A message of the person's. One sent while a turn runs waits to be read
 * (decision 0318): it is drawn lighter, with the word under it, until the
 * agent has been handed it, and then it is a message like any other. */
const UserTurn = memo(function UserTurn({ turn }: { turn: TurnView }) {
  const waiting = turn.queued === "waiting"
  const bubble = (
    <div
      data-slot="user-message"
      data-queued={waiting ? "" : undefined}
      className={cn(
        "max-w-[85%] self-end rounded-2xl rounded-br-md border border-border/90 bg-secondary px-4 py-2.5 text-[14.5px] leading-relaxed [overflow-wrap:anywhere] whitespace-pre-wrap shadow-[0_1px_1px_rgba(0,0,0,0.02)] sm:max-w-[75%]",
        // Its width is the column's that holds it and its mark.
        waiting &&
          "max-w-full border-dashed border-border-strong bg-transparent text-muted-foreground"
      )}
    >
      {turn.images?.length ? (
        <div className="mb-2 w-80 max-w-full">
          <PictureGallery
            pictures={turn.images.map((digest, i) => ({
              digest,
              alt: `Attachment ${i + 1}`,
            }))}
          />
        </div>
      ) : null}
      {turn.content}
    </div>
  )
  if (!turn.contextRecords?.length && !waiting) return bubble
  return (
    <div
      className={cn(
        "flex flex-col items-end gap-1.5 self-end",
        waiting && "max-w-[70%]"
      )}
    >
      {turn.contextRecords?.length ? (
        <ContextChips records={turn.contextRecords} />
      ) : null}
      {bubble}
      {waiting && (
        <span
          data-slot="queued-mark"
          className="text-[11.5px] text-muted-foreground"
        >
          Queued
        </span>
      )}
    </div>
  )
}, sameProps)

/** The records a message is about, as chips above it: the turn context's
 * records, never its rendered text. */
export function ContextChips({
  records,
  label = "About",
  className,
}: {
  records: { kind: string; id: string }[]
  label?: string
  className?: string
}) {
  return (
    <div
      data-slot="context-records"
      className={cn(
        "flex max-w-[70%] flex-wrap items-center justify-end gap-1.5 text-[12px] text-muted-foreground",
        className
      )}
    >
      <span>{label}</span>
      {records.map((r) => (
        <RecordRef
          key={`${r.kind}/${r.id}`}
          kind={r.kind}
          id={r.id}
          variant="chip"
        />
      ))}
    </div>
  )
}

function isRoutineToolCall(
  call: ToolCallView,
  agent?: SubstrateRecord
): boolean {
  if (call.ok !== true || (call.job && call.job !== "completed")) return false
  if (requestIdOf(call) || interactionIdOf(call) || approvalIdOf(call))
    return false
  // A stored call carries its change stamps even for a bundle function.
  // During streaming, a host write can arrive before the stamps do.
  if (call.changes?.length || call.subagentWrites?.records) return false
  // It answered, and its work may still run.
  if (backgroundRun(call.output)) return false
  const resolved = resolveTool(agent, call.name, call.callable)
  if (resolved.function === HOST_FUNCTION_WRITE) return false
  if (scheduledIdOf(call, resolved)) return false
  if (
    resolved.function &&
    !HOST_FUNCTIONS.includes(resolved.function) &&
    toolResult(call)
  ) {
    return false
  }
  return true
}

interface RoutineStep {
  key: string
  reasoning?: string
  reasoningMillis?: number
  reasoningStartedAt?: number
  thinking?: boolean
  tools: ToolCallView[]
}

type ReplyBlock =
  | { kind: "steps"; key: string; steps: RoutineStep[] }
  | { kind: "reasoning"; key: string; turn: TurnView }
  | { kind: "tools"; key: string; turn: TurnView }
  | { kind: "text"; key: string; turn: TurnView }

/** Collapses adjacent routine-tool assistant turns across turn boundaries
 * into one expandable step summary in everyday mode while leaving single-tool
 * calls, failures, active runs, and user-facing interactions inline. */
function segmentAgentTurns(
  turns: TurnView[],
  agent: SubstrateRecord | undefined,
  technical: boolean
): ReplyBlock[] {
  const blocks: ReplyBlock[] = []
  let buffer: RoutineStep[] = []

  const flush = () => {
    if (buffer.length === 0) return
    const totalTools = buffer.reduce((sum, s) => sum + s.tools.length, 0)
    if (!technical && totalTools >= 2) {
      blocks.push({
        kind: "steps",
        key: `steps:${buffer[0].key}`,
        steps: buffer,
      })
    } else {
      for (const step of buffer) {
        if (step.reasoning || step.thinking) {
          blocks.push({
            kind: "reasoning",
            key: `reasoning:${step.key}`,
            turn: {
              key: step.key,
              role: "assistant",
              content: "",
              tools: [],
              reasoning: step.reasoning,
              reasoningMillis: step.reasoningMillis,
              reasoningStartedAt: step.reasoningStartedAt,
              thinking: step.thinking,
            },
          })
        }
        blocks.push({
          kind: "tools",
          key: `tools:${step.key}`,
          turn: {
            key: step.key,
            role: "assistant",
            content: "",
            tools: step.tools,
          },
        })
      }
    }
    buffer = []
  }

  for (const turn of turns) {
    const routineOnly =
      !technical &&
      turn.tools.length > 0 &&
      turn.tools.every((call) => isRoutineToolCall(call, agent))
    if (routineOnly) {
      buffer.push({
        key: turn.key,
        reasoning: turn.reasoning,
        reasoningMillis: turn.reasoningMillis,
        reasoningStartedAt: turn.reasoningStartedAt,
        thinking: turn.thinking,
        tools: turn.tools,
      })
    } else {
      flush()
      if (turn.reasoning || turn.thinking) {
        blocks.push({ kind: "reasoning", key: `reasoning:${turn.key}`, turn })
      }
      if (turn.tools.length > 0) {
        blocks.push({ kind: "tools", key: `tools:${turn.key}`, turn })
      }
    }
    if (turn.content) {
      flush()
      blocks.push({ kind: "text", key: `text:${turn.key}`, turn })
    }
  }
  flush()
  return blocks
}

/** One agent reply: the run of assistant turns between two of yours. */
const AgentReply = memo(function AgentReply({
  turns,
  agentId,
  agent,
  liveKey,
}: {
  turns: TurnView[]
  agentId?: string
  agent?: SubstrateRecord
  /** The turn still arriving, where it is one of these. */
  liveKey?: string
}) {
  const [technical] = useTechnicalDetails()
  const streaming = turns.some((t) => t.key === liveKey)
  const replyText = turns
    .map((t) => t.content.trim())
    .filter(Boolean)
    .join("\n\n")
  const blocks = segmentAgentTurns(turns, agent, technical)
  return (
    <div
      data-slot="agent-message"
      className="group/reply grid max-w-[740px] grid-cols-[26px_minmax(0,1fr)] gap-2.5 leading-relaxed"
    >
      <span className="mt-0.5">
        {agentId && <AgentMark id={agentId} size="md" />}
      </span>
      <div className="flex min-w-0 flex-col gap-2.5">
        {blocks.map((block) => {
          if (block.kind === "steps") {
            const totalTools = block.steps.reduce(
              (sum, s) => sum + s.tools.length,
              0
            )
            const hasReasoning = block.steps.some((s) => Boolean(s.reasoning))
            const totalMillis = block.steps.reduce(
              (sum, s) => sum + (s.reasoningMillis ?? 0),
              0
            )
            return (
              <Collapsible
                key={block.key}
                className="group/steps flex min-w-0 flex-col gap-1.5"
              >
                <CollapsibleTrigger className="-ml-1.5 inline-flex max-w-full cursor-pointer items-center gap-1.5 self-start rounded-md px-1.5 py-1 text-left text-[12.5px] text-muted-foreground transition-colors hover:bg-hover hover:text-foreground">
                  <WrenchIcon className="size-3.5 shrink-0 text-faint" />
                  <span className="truncate">
                    {hasReasoning
                      ? `${thinkingLabel({ reasoningMillis: totalMillis > 0 ? totalMillis : undefined }, 0)} · Checked ${totalTools} steps`
                      : `Checked ${totalTools} steps`}
                  </span>
                  <CheckIcon
                    aria-label="Done"
                    className="size-3.5 shrink-0 text-ok"
                  />
                  <ChevronRightIcon className="size-3 shrink-0 text-faint transition-transform group-data-open/steps:rotate-90" />
                </CollapsibleTrigger>
                <CollapsibleContent className="mt-1 flex min-w-0 flex-col gap-2 border-l-2 border-border pl-3">
                  {block.steps.map((step) => (
                    <div key={step.key} className="flex min-w-0 flex-col gap-2">
                      {step.reasoning && (
                        <Reasoning
                          turn={{
                            key: step.key,
                            role: "assistant",
                            content: "",
                            tools: [],
                            reasoning: step.reasoning,
                            reasoningMillis: step.reasoningMillis,
                            reasoningStartedAt: step.reasoningStartedAt,
                            thinking: step.thinking,
                          }}
                        />
                      )}
                      {step.tools.map((call, i) => (
                        <ToolCallCard
                          key={call.id || `${step.key}:${i}`}
                          call={call}
                          agent={agent}
                        />
                      ))}
                    </div>
                  ))}
                </CollapsibleContent>
              </Collapsible>
            )
          }
          if (block.kind === "reasoning") {
            return <Reasoning key={block.key} turn={block.turn} />
          }
          if (block.kind === "tools") {
            return (
              <div key={block.key} className="flex min-w-0 flex-col gap-2.5">
                {block.turn.tools.map((call, i) => (
                  <ToolCallCard
                    key={call.id || `${block.turn.key}:${i}`}
                    call={call}
                    agent={agent}
                  />
                ))}
              </div>
            )
          }
          return (
            <div key={block.key}>
              {block.turn.content && (
                <MessageText
                  text={block.turn.content}
                  mentions={block.turn.mentions}
                  streaming={block.turn.key === liveKey}
                />
              )}
              {block.turn.content && block.turn.key !== liveKey && (
                <ReplySources text={block.turn.content} />
              )}
              {block.turn.key === liveKey && (
                <span
                  aria-label="Still writing"
                  className="ml-0.5 inline-block h-3.5 w-1 animate-pulse bg-current align-middle"
                />
              )}
            </div>
          )
        })}
        {streaming && !turns.some((t) => t.key === liveKey && t.content) && (
          <div>
            <span
              aria-label="Still writing"
              className="ml-0.5 inline-block h-3.5 w-1 animate-pulse bg-current align-middle"
            />
          </div>
        )}
        {replyText && !streaming && (
          <div className="flex items-center gap-1 opacity-0 transition-opacity group-hover/reply:opacity-100 focus-within:opacity-100 [@media(hover:none)]:opacity-70">
            <CopyButton value={replyText} label="Copy reply" />
          </div>
        )}
      </div>
    </div>
  )
}, sameProps)

const TriggerTurn = memo(function TriggerTurn({ turn }: { turn: TurnView }) {
  return <TriggerContext turn={turn} notice={deliveryNoticeOf(turn)!} />
}, sameProps)

type Group =
  | { type: "user"; turn: TurnView }
  | { type: "system"; turn: TurnView }
  | { type: "summary"; turn: TurnView }
  | { type: "trigger"; turn: TurnView }
  | { type: "agent"; key: string; turns: TurnView[] }

function groupTurns(turns: TurnView[]): Group[] {
  const out: Group[] = []
  turns.forEach((turn, i) => {
    // A triggered thread opens with a delivery envelope as its first user
    // turn; only the FIRST is read that way — a later user message that
    // happens to be JSON is a message somebody sent.
    if (i === 0 && turn.role === "user" && deliveryNoticeOf(turn)) {
      out.push({ type: "trigger", turn })
      return
    }
    if (turn.role === "user") {
      out.push({ type: "user", turn })
      return
    }
    if (turn.role === "system") {
      out.push({ type: "system", turn })
      return
    }
    if (turn.role === "summary") {
      out.push({ type: "summary", turn })
      return
    }
    const last = out[out.length - 1]
    if (last?.type === "agent") last.turns.push(turn)
    else out.push({ type: "agent", key: turn.key, turns: [turn] })
  })
  return out
}

export const Transcript = memo(function Transcript({
  turns,
  liveKey,
  agentId,
  agent,
}: {
  turns: TurnView[]
  /** The turn still arriving, by key — never "the last one", which between a
   * send and the first delta is the PREVIOUS run's settled answer. */
  liveKey?: string
  /** The agent's record id, for its mark. */
  agentId?: string
  /** The agent's record, whose `tools:` say what each call's name means. */
  agent?: SubstrateRecord
}) {
  const calls = turns.flatMap((t) => t.tools)
  const actionOf = (turn: TurnView) => {
    const callId = jobNoticeOf(turn)?.callId
    const approvalId = approvalNoticeOf(turn)?.approvalId
    if (!callId && !approvalId) return undefined
    return calls.find((c) =>
      callId ? c.id === callId : approvalIdOf(c) === approvalId
    )?.line?.action
  }
  return (
    <>
      {groupTurns(turns).map((group) => {
        switch (group.type) {
          case "trigger":
            return <TriggerTurn key={group.turn.key} turn={group.turn} />
          case "user":
            return <UserTurn key={group.turn.key} turn={group.turn} />
          case "system":
            return (
              <SystemTurn
                key={group.turn.key}
                turn={group.turn}
                agentId={agentId}
                agent={agent}
                action={actionOf(group.turn)}
              />
            )
          case "summary":
            return <SummaryTurn key={group.turn.key} turn={group.turn} />
          default:
            return (
              <AgentReply
                key={group.key}
                turns={group.turns}
                agentId={agentId}
                agent={agent}
                liveKey={
                  group.turns.some((t) => t.key === liveKey)
                    ? liveKey
                    : undefined
                }
              />
            )
        }
      })}
    </>
  )
})
