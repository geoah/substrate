/** The conversation column: the header, the thread's messages, and the
 * composer. A thread IS a run, and the transcript IS records — `llm/thread`
 * and `llm/message` rows the loop writes as it goes — so this reads them back
 * and nothing shown while streaming is lost on reload.
 *
 * TWO SOURCES, ONE RENDER PATH. The persisted rows are the truth; the live
 * ndjson stream is an overlay on top of them, folded into the same `TurnView`
 * shape (lib/api/transcript.ts). The overlay exists because the records query
 * is deliberately NOT read mid-run — a partial read would double every turn
 * the stream is already showing.
 *
 * The handover is the delicate part. When a run settles the rows are marked
 * stale and the query re-enables; the overlay is dropped only once that fetch
 * has LANDED, watched through the query itself. Awaiting the invalidation
 * instead does not work — `invalidateQueries` will not refetch a disabled
 * query, so the await returns before the rows it is waiting for exist, and the
 * conversation blinks back to its pre-run state for a round trip.
 *
 * The parent keys this component by conversation, and keeps the key when a
 * new chat's run mints its thread — remounting then would drop the stream.
 *
 * A turn runs on the server whether or not this page stays (decision 0169).
 * Opening a thread whose record says `running` attaches to it once the stored
 * rows are read: the replay's events the rows already hold are dropped by
 * their `turn`, and the rest feed the same overlay a send does. Stop ends
 * the turn on the server, and the stream's own `done` settles the overlay.
 *
 * A send is never dropped without a word (#1038). While a send cannot go,
 * the text stays in the composer and the composer says why. A handover whose
 * re-read does not land within RELOAD_WAIT_MS is given up on like one that
 * failed. A send the server refuses comes back with the server's words.
 *
 * Every send carries an id of its own (`messageId`, decision 0312), so a
 * send whose connection failed, or that a gateway answered instead of the
 * server, is sent again as it was: the server runs a message it already
 * holds no second time, and answers with the turn it started. That is the
 * one thing this page sends again on its own, and only under the same id.
 * Going on after a turn that stopped, ran out of budget or failed is the
 * thread's `continue`, which writes no message.
 *
 * A message can be sent while a turn runs (decision 0318), on a server that
 * takes one. It is its own request, beside the stream the page already
 * reads: once the server has named the thread the message is stored, and
 * that second stream is closed. The message waits at the bottom of the
 * conversation, marked, until the turn's stream says the model was handed
 * it; a turn that ends first is followed to the turn the message starts. */

import {
  useEffect,
  useEffectEvent,
  useId,
  useMemo,
  useRef,
  useState,
  type ComponentProps,
  type ReactNode,
} from "react"
import { useQuery, useQueryClient, type QueryKey } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import {
  ArrowDownIcon,
  CircleAlertIcon,
  CirclePauseIcon,
  KeyRoundIcon,
  TriangleAlertIcon,
} from "lucide-react"

import { reviewOption } from "@/components/agent/review-options"
import { OpenApprovals } from "@/components/agent/approval-card"
import { ApprovalReview } from "@/components/agent/approval-review"
import {
  ApprovalsBelowContext,
  useApprovalsBelow,
} from "@/components/agent/approvals-below"
import { ChatWork } from "@/components/agent/chat-work"
import { HandoffDialog } from "@/components/agent/handoff-dialog"
import { AddKeyButton } from "@/components/agent/model-key-link"
import {
  QuestionReplyContext,
  type QuestionReply,
} from "@/components/agent/question-reply"
import { Composer } from "@/components/agent/composer"
import { DesktopSessions } from "@/components/agent/desktop-sessions"
import { SandboxIdsContext } from "@/components/agent/sandbox-calls"
import {
  ThreadHeading,
  type ThreadHeadingExternal,
} from "@/components/agent/thread-heading"
import { ContextChips, Transcript } from "@/components/agent/transcript"
import { Button } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { Spinner } from "@/components/ui/spinner"
import { useLiveRecords } from "@/hooks/use-live-records"
import { useModelKeys } from "@/hooks/use-model-keys"
import { useNow } from "@/hooks/use-now"
import {
  allowanceFields,
  allowanceReset,
  allowanceWords,
  isSpendCap,
  type AllowanceLimit,
} from "@/lib/allowance"
import {
  agentName,
  callToolLine,
  chatCapable,
  examplePrompts,
  isExternalAgent,
  isReplayed,
  newestReplyTurn,
  persistedTurns,
  providerName,
  resolveTool,
  threadSubject,
} from "@/lib/agent-chat"
import {
  callStillWorks,
  nextRunAhead,
  nextRunComing,
  pausedLimit,
  threadWaitLeft,
  unfinishedTurn,
  type UnfinishedTurn,
} from "@/lib/agent-runs"
import {
  cutReplyOutcome,
  hasUnansweredMessage,
  pausedOutcome,
  turnOutcome,
  unansweredOutcome,
  unreadMessageNote,
  waitLeft,
} from "@/lib/turn-outcome"
import {
  agentBridgesQueryOptions,
  agentTargetsQueryOptions,
  attachThread,
  CHAT_AUTONOMY_REVISION,
  CHAT_EFFORT_REVISION,
  CHAT_MODEL_SWITCH_REVISION,
  CHAT_SESSION_CONFIG_REVISION,
  AGENT_SANDBOX_REVISION,
  DESKTOP_STOP_REVISION,
  EXTERNAL_AGENT_REVISION,
  continueThread,
  environmentsQueryOptions,
  SANDBOX_CATALOG_REVISION,
  fetchEarlierThreadMessages,
  grantsQueryOptions,
  agentOverrideQueryOptions,
  heldAgentOverride,
  llmModelsQueryOptions,
  MESSAGE_DURING_RUN_REVISION,
  newMessageId,
  OWN_MESSAGE_ID_REVISION,
  REPLY_IN_WORDS_REVISION,
  stopThread,
  STREAM_POSITIONS_REVISION,
  streamChat,
  THREAD_LISTS_KEY,
  TurnFailedError,
  threadMessagesQueryOptions,
  transcriptOrder,
  WORKSPACE_WATCH_REVISION,
  type AgentEvent,
  type AgentResult,
  type ChatHandle,
  type ChatRequest,
  voiceCapabilitiesQueryOptions,
} from "@/lib/api/agents"
import { APPROVAL_NAME, openApprovalsQueryOptions } from "@/lib/api/approvals"
import { isTransportFailure } from "@/lib/api/retry"
import { releaseHeldBlobs } from "@/lib/api/blobs"
import { discoveryQueryOptions, hasFeature } from "@/lib/api/discovery"
import { CORE_AUTHORITY, LLM_PACKAGE, LLM_PACKAGE_NAME } from "@/lib/api/http"
import { recordsQueryOptions } from "@/lib/api/records"
import {
  approvalIdOf,
  dropQueued,
  EMPTY_OVERLAY,
  hasWaiting,
  heldBy,
  liveBeyond,
  liveCalls,
  pushCompacted,
  pushDelta,
  pushQueued,
  pushReasoning,
  pushToolStart,
  queuedIds,
  settleMentions,
  settleTool,
  takeQueued,
  transcriptOf,
  type LiveOverlay,
  type Placement,
  type TurnView,
} from "@/lib/api/transcript"
import { useDraft, type Draft } from "@/lib/draft"
import { environmentMoved, sandboxCall } from "@/lib/sandbox"
import { sandboxChoice } from "@/lib/sandbox-catalog"
import { ApiError, type SubstrateRecord } from "@/lib/api/types"
import {
  APPROVAL_KIND,
  ENVIRONMENT_KIND,
  GRANT_KIND,
  MCP_SERVER_KIND,
  TASK_KIND,
  WATCH_KIND,
} from "@/lib/core-kinds"
import {
  agentRuns,
  chooseRunsOn,
  modelAvailable,
  modelFacts,
  modelTitle,
  rowName,
  threadModelRecord,
  threadRuns,
} from "@/lib/llm-models"
import { splitRecordPath } from "@/lib/record-path"
import { refId } from "@/lib/tools"
import { cn } from "@/lib/utils"
import {
  chooseVoiceModel,
  voiceModelId,
  voiceModelOptions,
} from "@/lib/voice-models"
import {
  SubstrateClient,
  VoiceClient,
  visibleVoiceWork,
  INITIAL_VOICE_SNAPSHOT,
  type VoiceClientSnapshot,
} from "@substrate/client"
import { sessionRequest } from "@/lib/api/session"
import { CopyButton } from "@/components/identity/copy-button"
import {
  addUnsent,
  CONTINUE_MESSAGE,
  keepUnsent,
  moveUnsent,
  RESEND_DELAYS_MS,
  refusalWords,
  setUnsent,
  unsentKey,
  useUnsent,
  type SentRequest,
  type Unsent,
} from "@/lib/unsent-messages"

/** How long the transcript re-read after a turn may take before the composer
 * is released anyway. The read is one page of rows; past this it is stuck
 * (a request the network or a relay never answers), and a send must not wait
 * on it forever. */
export const RELOAD_WAIT_MS = 15_000

/** The callout for an agent whose provider row has no key: the run would be
 * refused at dispatch, so the page says why before anybody types. */
function KeylessCallout({ provider }: { provider: string }) {
  return (
    <Callout
      tone="warn"
      role="note"
      className="flex flex-col gap-2 rounded-xl sm:flex-row sm:items-center sm:justify-between"
    >
      <div className="flex min-w-0 items-start gap-2.5 sm:items-center">
        <KeyRoundIcon className="mt-0.5 size-4 shrink-0 text-warning sm:mt-0" />
        <div className="flex min-w-0 flex-col gap-0.5">
          <span className="font-medium">
            This agent can’t answer yet: add an API key for{" "}
            {providerName(provider)}
          </span>
          <span className="text-muted-foreground">
            Add one on its card under Providers.
          </span>
        </div>
      </div>
      <div className="shrink-0 self-start sm:self-center">
        <AddKeyButton providerId={provider} />
      </div>
    </Callout>
  )
}

const UNFINISHED_TONES: Record<
  UnfinishedTurn["tone"],
  { box: string; icon: ReactNode }
> = {
  bad: {
    box: "border-destructive/30 bg-bad-soft",
    icon: <CircleAlertIcon className="size-4 shrink-0 text-destructive" />,
  },
  warn: {
    box: "border-warning/30 bg-warn-soft",
    icon: <TriangleAlertIcon className="size-4 shrink-0 text-warning" />,
  },
  quiet: {
    box: "bg-background",
    icon: <CirclePauseIcon className="size-4 shrink-0 text-faint" />,
  },
}

/** A failure a stream reported before the thread's record caught up: the
 * server's words, and the cause where the turn itself failed. */
interface TurnFailure extends AllowanceLimit {
  message: string
  cause?: string
  retryAfter?: number
  /** When the stream reported it: what the provider's wait counts from
   * until the thread's record says when the run settled. */
  at: number
}

/** Null for a turn whose work goes on by itself: its next run takes up what
 * failed. */
function failureOf(err: Error): TurnFailure | null {
  if (err instanceof TurnFailedError && err.continues) return null
  return err instanceof TurnFailedError
    ? {
        message: err.message,
        cause: err.turnCause,
        ...allowanceFields(err),
        ...(err.retryAfter ? { retryAfter: err.retryAfter } : {}),
        at: Date.now(),
      }
    : { message: err.message, at: Date.now() }
}

/** A chat whose last turn ended before it finished, or that waits at a spend
 * limit to go on: one sentence, at most one note, at most one button, and the
 * server's own words under Details. The words
 * and the button are chosen in `lib/turn-outcome.ts`, by the run's cause;
 * this draws them. A button that continues the thread sends no message. */
function UnfinishedNote({
  turn,
  agentId,
  onContinue,
  blocked,
}: {
  turn: UnfinishedTurn
  /** The chat's agent, for the buttons that open it or a new chat with it. */
  agentId?: string
  onContinue: () => void
  /** Why the thread can't be continued now, as the composer says it. */
  blocked?: string
}) {
  const tone = UNFINISHED_TONES[turn.tone]
  const why = useId()
  const { action } = turn
  return (
    <div
      className={cn(
        "flex flex-col gap-1.5 rounded-lg border px-3.5 py-2.5 text-[13px]",
        tone.box
      )}
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        {tone.icon}
        {/* The live region is the words alone: one holding the button would
            be read out whole on every change. */}
        <div role="status" className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="font-medium">{turn.title}</span>
          {turn.detail && (
            <span className="[overflow-wrap:anywhere] text-muted-foreground">
              {turn.detail}
            </span>
          )}
        </div>
        <div className="flex flex-col items-end gap-1">
          {action?.kind === "continue" && (
            // Held, not disabled: a disabled button takes no focus, so a
            // keyboard or a screen reader would never learn why it waits.
            <Button
              size="sm"
              variant="outline"
              onClick={() => !blocked && onContinue()}
              aria-disabled={blocked ? true : undefined}
              aria-describedby={blocked ? why : undefined}
              className={cn(blocked && "cursor-default opacity-50")}
            >
              {action.label}
            </Button>
          )}
          {action?.kind === "provider" && (
            <Button
              size="sm"
              variant="outline"
              render={
                <Link to="/providers" search={{ model: action.provider }}>
                  {action.label}
                </Link>
              }
            />
          )}
          {action?.kind === "agent" && agentId && (
            <Button
              size="sm"
              variant="outline"
              render={
                <Link to="/agents/$id" params={{ id: agentId }}>
                  {action.label}
                </Link>
              }
            />
          )}
          {action?.kind === "settings" && (
            <Button
              size="sm"
              variant="outline"
              render={<Link to="/settings">{action.label}</Link>}
            />
          )}
          {action?.kind === "new-chat" && agentId && (
            <Button
              size="sm"
              variant="outline"
              render={
                <Link to="/agents" search={{ agent: agentId }}>
                  {action.label}
                </Link>
              }
            />
          )}
          {blocked && action?.kind === "continue" && (
            <span id={why} className="text-[11.5px] text-muted-foreground">
              {blocked}
            </span>
          )}
        </div>
      </div>
      {turn.said && (
        <details className="text-[12.5px] text-muted-foreground">
          <summary className="cursor-pointer select-none">Details</summary>
          <p className="mt-1 [overflow-wrap:anywhere] whitespace-pre-wrap">
            The server said: {turn.said}
          </p>
        </details>
      )}
    </div>
  )
}

/** A refusal before a turn opened, or when starting live voice. The
 * composer already offers the retry, and no thread may exist to continue. */
function AllowanceNote({
  limit,
  provider,
  agentId,
  name,
}: {
  limit: AllowanceLimit
  provider?: string
  agentId?: string
  name: string
}) {
  const { title, detail, retry } = allowanceWords(limit, useNow(60_000), name)
  return (
    <>
      <p className="font-medium">{title}</p>
      <p>{detail}</p>
      {!retry && (
        <div>
          {isSpendCap(limit) ? (
            <Button
              size="sm"
              variant="outline"
              render={
                limit.limitKind === "agent_cap" && agentId ? (
                  <Link to="/agents/$id" params={{ id: agentId }}>
                    Change the cap
                  </Link>
                ) : (
                  <Link to="/settings">Change the cap</Link>
                )
              }
            />
          ) : provider ? (
            <AddKeyButton providerId={provider} />
          ) : (
            <Button
              size="sm"
              variant="outline"
              render={<Link to="/providers">Add your own key</Link>}
            />
          )}
        </div>
      )}
    </>
  )
}

const MOVED =
  "The environment of this chat was changed after the chat began, so this chat can’t go on. Start a new chat."

/** What became of a send that started no turn. */
function OutcomeNote({
  outcome,
  agentId,
  name,
  onDiscard,
  onSendAgain,
  blocked,
}: {
  outcome: Unsent
  /** The chat's agent, and its name, for a cap that refused the message. */
  agentId?: string
  name: string
  onDiscard: () => void
  /** Sends an unanswered message once more, under the id it was sent with. */
  onSendAgain?: () => void
  /** Why it can't be sent now, as the composer says it. */
  blocked?: string
}) {
  const { kind, reason, message, restored, allowance } = outcome
  const moved = kind === "refused" && environmentMoved(reason)
  const lead =
    kind === "refused"
      ? `Your message wasn’t sent. ${restored ? "It was put back in the box below, and a copy is here." : "A copy is here."}`
      : onSendAgain
        ? "The server didn’t answer, so your message may not have arrived. Sending it again is safe: it cannot be sent twice."
        : "The server didn’t answer, so your message may not have arrived. Look for it in the chat, or for a new chat in the chat list, before sending it again. It is below, to copy."
  return (
    <Callout
      tone={kind === "refused" && !allowance ? "bad" : "warn"}
      role="alert"
      className="flex flex-col gap-1.5"
    >
      {allowance && (
        <AllowanceNote
          limit={allowance}
          provider={allowance.provider}
          agentId={agentId}
          name={name}
        />
      )}
      <p>{lead}</p>
      {!allowance && (
        <p className="text-muted-foreground">
          {moved
            ? MOVED
            : `${kind === "refused" ? "The server said: " : "What failed: "}${reason}`}
        </p>
      )}
      {/* Always the saved copy: the composer may have been cleared since
          (switching chats clears it). */}
      <div className="flex items-start gap-2">
        <p className="min-w-0 flex-1 rounded-md border bg-background px-2.5 py-1.5 whitespace-pre-wrap text-foreground">
          {message}
        </p>
        <CopyButton value={message} label="Copy your message" />
      </div>
      <div className="flex flex-wrap gap-2">
        {onSendAgain && (
          <Button
            size="sm"
            onClick={() => !blocked && onSendAgain()}
            aria-disabled={blocked ? true : undefined}
            className={cn(blocked && "cursor-default opacity-50")}
          >
            Send again
          </Button>
        )}
        {moved && agentId && (
          <Button
            size="sm"
            render={
              <Link to="/agents" search={{ agent: agentId }}>
                Start a new chat
              </Link>
            }
          />
        )}
        <Button size="sm" variant="outline" onClick={onDiscard}>
          Dismiss
        </Button>
      </div>
    </Callout>
  )
}

/** As soon as a call has its own transcript card it no longer needs a
 * provisional line. A handoff summary describes its whole group. */
function VoiceActivity({
  work,
  turns,
  agent,
  sandboxIds,
}: {
  work: VoiceClientSnapshot["work"]
  turns: TurnView[]
  agent?: SubstrateRecord
  sandboxIds: ReadonlySet<string>
}) {
  if (!work.length) return null
  const shown = new Set(turns.flatMap((t) => t.tools.map((c) => c.id)))
  const labels = new Map<string, number>()
  for (const w of visibleVoiceWork(work, shown)) {
    const label =
      "summary" in w
        ? w.summary
        : callToolLine(
            { ...w, name: w.tool },
            {
              ...resolveTool(agent, w.tool, w.callable),
              sandbox: sandboxCall(w.callable, sandboxIds),
            }
          ).doing
    labels.set(label, (labels.get(label) ?? 0) + 1)
  }
  if (!labels.size) return null
  return (
    <div
      role="status"
      className="flex min-w-0 flex-col gap-1 text-sm text-muted-foreground"
    >
      {[...labels].map(([label, count]) => (
        <div key={label} className="flex items-center gap-2">
          <Spinner
            aria-hidden="true"
            className="size-3.5 shrink-0 motion-reduce:animate-none"
          />
          <span className="min-w-0 [overflow-wrap:anywhere]">
            {label}
            {count > 1 ? ` (${count} in progress)` : ""}
          </span>
        </div>
      ))}
    </div>
  )
}

/** The words of a call that no stored row holds yet, after the rows and in the
 * order they were said, so speech renders through the standard Transcript
 * component without doubling once its llm/message rows arrive. */
function withProvisionalVoiceTurns(
  baseTurns: TurnView[],
  voiceActive: boolean,
  { transcript, phase }: VoiceClientSnapshot
): {
  turns: TurnView[]
  voiceLiveKey?: string
} {
  if (!voiceActive) return { turns: baseTurns }
  const ids = new Set(baseTurns.map((turn) => turn.key))
  const named = new Set(transcript.map((t) => t.messageId))
  // A row can be read before the call says which one it is.
  const unnamed = baseTurns.slice(-4).filter((turn) => !named.has(turn.key))
  const said = transcript
    .filter((t) => t.role !== "system" && t.text.trim())
    .map((t) => {
      const known = t.messageId !== undefined && ids.has(t.messageId)
      const stored =
        known ||
        ((t.role === "assistant" || !t.messageId) &&
          unnamed.some(
            (turn) =>
              turn.role === t.role && turn.content.trim() === t.text.trim()
          ))
      return { ...t, known, stored }
    })
  // What came before the newest row known by its id is stored too, on a page
  // that may not be read. The same words alone do not say that.
  const from = said.findLastIndex((t) => t.known)
  const open = said.filter((t, i) => !t.stored && (i > from || !t.final))
  const turns = [
    ...baseTurns,
    ...open.map((t) => ({
      key: `voice-${t.id}`,
      role: t.role as "user" | "assistant",
      content: `${t.text.trim()}${t.interrupted ? " (interrupted)" : ""}`,
      tools: [],
    })),
  ]
  const last = said.at(-1)
  if (last?.role === "assistant" && !last.stored && !last.final)
    return { turns, voiceLiveKey: `voice-${last.id}` }
  if (phase !== "thinking" || last?.role === "assistant") return { turns }
  const voiceLiveKey = "voice-thinking"
  turns.push({ key: voiceLiveKey, role: "assistant", content: "", tools: [] })
  return { turns, voiceLiveKey }
}

/** The composer over the draft: the one part of the conversation that a
 * keystroke draws. */
function DraftComposer({
  draft,
  ...rest
}: Omit<ComponentProps<typeof Composer>, "value" | "onChange"> & {
  draft: Draft
}) {
  return <Composer value={useDraft(draft)} onChange={draft.set} {...rest} />
}

export function Conversation({
  agentId,
  agent,
  thread,
  threadRecord,
  title,
  leading,
  onThread,
  draft,
  pickable,
  secondaryPickable,
  allAgents,
  onPickAgent,
  onCreateAgent,
  keylessProvider,
  autoSend = false,
  onAutoSent,
  context,
  onContextDone,
  handoffFrom,
  startEnvironment,
  onHandoffDone,
  onHandoffToAgent,
  onSpoke,
  actions,
}: {
  /** The agent this conversation is with; undefined while none is known. */
  agentId?: string
  agent?: SubstrateRecord
  /** The thread being read; empty for a new chat. */
  thread: string
  threadRecord?: SubstrateRecord
  title: string
  /** Optional leading mobile control rendered before the avatar. */
  leading?: ReactNode
  /** A new chat's run named its thread. */
  onThread: (thread: string) => void
  /** What is typed in the composer. Only the composer follows it: this
   * component reads it when a message is sent, and draws nothing from it. */
  draft: Draft
  /** Primary agents a NEW chat may go to; an existing thread keeps its own. */
  pickable?: string[]
  /** Supporting agents offered under "Other agents" on a new chat. */
  secondaryPickable?: string[]
  /** All chat-capable agents available for handoff targets. */
  allAgents?: SubstrateRecord[]
  onPickAgent?: (agent: string) => void
  onCreateAgent?: () => void
  /** The provider row id, when the agent's provider has no key. */
  keylessProvider?: string
  /** Send the draft as soon as the conversation opens, once: another page
   * handed the question over to be asked, not only written down. */
  autoSend?: boolean
  /** The hand-over was used (sent, or held for a missing key). */
  onAutoSent?: () => void
  /** The record paths the next message is about ("Ask about this" on a
   * record page): shown above the composer and sent with that message. */
  context?: string[]
  /** The context was sent, or the person removed it. */
  onContextDone?: () => void
  /** Source thread id when continuing with another agent. */
  handoffFrom?: string
  /** The environment a new chat begins with. The person can choose another. */
  startEnvironment?: string
  /** Clears the pending handoff banner once sent or removed. */
  onHandoffDone?: () => void
  /** Opens a new chat handing off the current thread to another agent. */
  onHandoffToAgent?: (targetAgent: string, fromThread: string) => void
  /** The person sent a message into this chat, or asked it to go on. */
  onSpoke?: () => void
  /** The header's buttons. */
  actions?: ReactNode
}) {
  const client = useQueryClient()
  const [live, setLive] = useState<LiveOverlay>(EMPTY_OVERLAY)
  // The calls the stream has settled, kept the same object while they are the
  // same calls, so that a piece of text folds none of the stored rows again.
  const [settledCalls, setSettledCalls] = useState(() =>
    liveCalls(EMPTY_OVERLAY)
  )
  const [streaming, setStreaming] = useState(false)
  const [error, setError] = useState<TurnFailure | null>(null)
  // The unanswered send this page is sending again, as its entry in the
  // unsent store, or 0. The entry is written as soon as a send goes
  // unanswered, so leaving the chat mid-wait keeps the message and its id.
  const [resendingId, setResendingId] = useState(0)
  const resending = resendingId !== 0
  // What the server takes: a console bundled in an app meets servers from
  // before a message could name its id and a thread could be continued.
  // Until the server has said, the page speaks to the one it was built
  // with; an older one refuses the unknown field and nothing is sent.
  const discovery = useQuery(discoveryQueryOptions)
  const ownIds =
    !discovery.data ||
    hasFeature(discovery.data, "agents", OWN_MESSAGE_ID_REVISION)
  // The clock a provider's wait is shown against.
  const [now, setNow] = useState(() => Date.now())
  // Whether the server's streams say where each piece of text belongs, and
  // stream a resumed run. Then what is shown is kept across an attach and
  // the replay is written over it; otherwise an attach starts over.
  const positions =
    !discovery.data ||
    hasFeature(discovery.data, "agents", STREAM_POSITIONS_REVISION)
  // Whether the server takes a message sent while a turn runs: then the
  // composer stays usable beside Stop, and what is sent joins the turn.
  const steers =
    !discovery.data ||
    hasFeature(discovery.data, "agents", MESSAGE_DURING_RUN_REVISION)
  // Whether the server takes a message that names the question it answers:
  // then a question's card offers to be answered in a message. The answer
  // is written with the message's own id, so it needs those too. Unlike the
  // rest, this waits for the server to have said: it is a button the page
  // can do without, and an older server refuses the field.
  const repliesInWords =
    ownIds &&
    Boolean(discovery.data) &&
    hasFeature(discovery.data, "agents", REPLY_IN_WORDS_REVISION)
  const canSetEffort = hasFeature(
    discovery.data,
    "agents",
    CHAT_EFFORT_REVISION
  )
  const canSetAutonomy = hasFeature(
    discovery.data,
    "agents",
    CHAT_AUTONOMY_REVISION
  )
  const canConfigureSession = hasFeature(
    discovery.data,
    "agents",
    CHAT_SESSION_CONFIG_REVISION
  )
  const modelsQuery = useQuery(llmModelsQueryOptions(canConfigureSession))
  const keys = useModelKeys(canConfigureSession)
  const hasCatalog = hasFeature(
    discovery.data,
    "agents",
    SANDBOX_CATALOG_REVISION
  )
  const environmentsQuery = useQuery(
    environmentsQueryOptions(canConfigureSession, hasCatalog)
  )
  const grantsQuery = useQuery(
    grantsQueryOptions(undefined, canConfigureSession)
  )
  const mcpServersQuery = useQuery({
    ...recordsQueryOptions({
      kinds: [MCP_SERVER_KIND],
      filter: { properties: { preset: { eq: "sandbox" } } },
      first: 100,
    }),
    enabled: canConfigureSession,
  })
  const canDisableSandbox = hasFeature(discovery.data, "agents", 16)
  const agentChoosesSandbox = hasFeature(
    discovery.data,
    "agents",
    AGENT_SANDBOX_REVISION
  )
  const [reviewChange, setReviewChange] = useState<ChatRequest["autonomy"]>()
  const [effort, setEffort] = useState<ChatRequest["effort"]>()
  const [sessionModel, setSessionModel] = useState<string>()
  const [sessionReasoningChange, setSessionReasoningChange] = useState<string>()
  const savedReasoning =
    typeof threadRecord?.properties.reasoningEffort === "string"
      ? threadRecord.properties.reasoningEffort
      : undefined
  const sessionReasoning = sessionReasoningChange ?? savedReasoning
  const [sessionEnvironment, setSessionEnvironment] = useState(startEnvironment)
  const externalMode = isExternalAgent(agent)
  const hasExternalAgents = hasFeature(
    discovery.data,
    "agents",
    EXTERNAL_AGENT_REVISION
  )
  const externalBridgesQuery = useQuery(
    agentBridgesQueryOptions(externalMode && hasExternalAgents)
  )
  const externalTargetsQuery = useQuery(
    agentTargetsQueryOptions(externalMode && hasExternalAgents)
  )
  const [externalTarget, setExternalTarget] = useState<string>()
  const [externalModel, setExternalModel] = useState<string>()
  const [externalSessionMode, setExternalSessionMode] = useState<string>()
  const externalBridgeRecords = useMemo(
    () => externalBridgesQuery.data?.records ?? [],
    [externalBridgesQuery.data]
  )
  const externalTargetRecords = useMemo(
    () => externalTargetsQuery.data?.records ?? [],
    [externalTargetsQuery.data]
  )
  const externalTargetOptions = useMemo(
    () =>
      externalTargetRecords
        .filter(
          (r) =>
            refId(r.properties.agent) === agentId &&
            r.properties.enabled === true &&
            r.properties.available === true
        )
        .map((r) => ({
          id: r.id,
          label:
            typeof r.properties.label === "string" ? r.properties.label : r.id,
          detail:
            typeof r.properties.environmentLabel === "string"
              ? r.properties.environmentLabel
              : undefined,
        })),
    [externalTargetRecords, agentId]
  )
  const selectedExternalTarget =
    externalTarget && externalTargetOptions.some((t) => t.id === externalTarget)
      ? externalTarget
      : externalTargetOptions.length === 1
        ? externalTargetOptions[0].id
        : undefined
  const selectedExternalTargetRecord = useMemo(
    () => externalTargetRecords.find((r) => r.id === selectedExternalTarget),
    [externalTargetRecords, selectedExternalTarget]
  )
  const selectedExternalBridgeRecord = useMemo(() => {
    const bid = selectedExternalTargetRecord
      ? refId(selectedExternalTargetRecord.properties.bridge)
      : undefined
    if (bid) return externalBridgeRecords.find((b) => b.id === bid)
    return externalBridgeRecords.find(
      (b) =>
        refId(b.properties.agent) === agentId && b.properties.enabled === true
    )
  }, [externalBridgeRecords, selectedExternalTargetRecord, agentId])
  const externalModels = useMemo(() => {
    const raw = selectedExternalBridgeRecord?.properties.models
    if (!Array.isArray(raw)) return []
    return raw.flatMap((m) => {
      if (!m || typeof m !== "object") return []
      const item = m as Record<string, unknown>
      if (typeof item.id !== "string") return []
      return [
        {
          id: item.id,
          label: typeof item.label === "string" ? item.label : item.id,
          providerLabel:
            typeof item.providerLabel === "string"
              ? item.providerLabel
              : typeof item.provider === "string"
                ? item.provider
                : "",
          available: true,
        },
      ]
    })
  }, [selectedExternalBridgeRecord])
  const externalModes = useMemo(() => {
    const raw =
      selectedExternalTargetRecord?.properties.modes ??
      selectedExternalBridgeRecord?.properties.modes
    if (!Array.isArray(raw)) return []
    return raw.flatMap((m) => {
      if (!m || typeof m !== "object") return []
      const item = m as Record<string, unknown>
      if (typeof item.id !== "string") return []
      return [
        {
          id: item.id,
          label: typeof item.label === "string" ? item.label : item.id,
        },
      ]
    })
  }, [selectedExternalTargetRecord, selectedExternalBridgeRecord])
  const headingExternal = useMemo<ThreadHeadingExternal | undefined>(() => {
    if (!externalMode || !threadRecord) return undefined
    const ext = threadRecord.properties.external as
      | { branch?: string; url?: string; waiting?: { label?: string } }
      | undefined
    const tgtId = refId(threadRecord.properties.target)
    const tgt = externalTargetRecords.find((r) => r.id === tgtId)
    const brId = refId(threadRecord.properties.bridge)
    const br = externalBridgeRecords.find((r) => r.id === brId)
    const environmentLabel =
      typeof tgt?.properties.environmentLabel === "string"
        ? tgt.properties.environmentLabel
        : undefined
    const harness =
      typeof br?.properties.harness === "string"
        ? br.properties.harness
        : undefined
    if (!ext && !environmentLabel && !harness) return undefined
    return {
      environmentLabel,
      branch: typeof ext?.branch === "string" ? ext.branch : undefined,
      waitingLabel:
        typeof ext?.waiting?.label === "string" ? ext.waiting.label : undefined,
      url: typeof ext?.url === "string" ? ext.url : undefined,
      harness,
    }
  }, [externalMode, threadRecord, externalTargetRecords, externalBridgeRecords])
  const [handoffOpen, setHandoffOpen] = useState(false)
  // The question the next message answers in the person's own words, and
  // what it asked; `composerFocus` moves the cursor to the composer.
  const [replying, setReplying] = useState<{
    id: string
    prompt: string
  } | null>(null)
  const [composerFocus, setComposerFocus] = useState(0)
  const questionReply = useMemo<QuestionReply | null>(
    () =>
      repliesInWords
        ? {
            replyingTo: replying?.id,
            begin: (id, prompt) => {
              setReplying({ id, prompt })
              // A call cannot take an answer to a question.
              setVoiceChosen(false)
              setComposerFocus((n) => n + 1)
            },
            cancel: () => setReplying(null),
          }
        : null,
    [repliesInWords, replying]
  )
  // A continue the server refused, in the server's words.
  const [goOnError, setGoOnError] = useState<ApiError | null>(null)
  // The settle whose re-read outlived RELOAD_WAIT_MS.
  const [slowFor, setSlowFor] = useState(0)
  // A turn no client can stream holds the thread (a triggered run): the page
  // says so and re-reads the thread as it changes, instead of waiting.
  const [background, setBackground] = useState(false)
  const [stopping, setStopping] = useState(false)
  // The thread this conversation's own run minted, which the URL learns a
  // moment later; reading it from here keeps the run's next turn on it.
  const [minted, setMinted] = useState("")
  const current = thread || minted

  const agentOverrides = useQuery({
    ...agentOverrideQueryOptions(),
    enabled: canConfigureSession,
  })
  // A new chat shows the review its agent starts with, which the server
  // applies to a first message that names none. Until that is read, or when it
  // cannot be, the chat names none itself.
  const startingReviewKnown = agentOverrides.isSuccess || !agentChoosesSandbox
  const review =
    reviewChange ??
    (current || startingReviewKnown
      ? reviewOption(
          (current
            ? threadRecord
            : heldAgentOverride(agentOverrides.data ?? [], agentId)
          )?.properties.autonomy
        ).value
      : undefined)
  const sessionRunCtx = useMemo(
    () => ({
      models: modelsQuery.data?.records,
      overrides: agentOverrides.data,
      rows: keys.rows,
      keyOf: keys.keyOf,
      resolves: keys.resolves,
    }),
    [
      modelsQuery.data?.records,
      agentOverrides.data,
      keys.rows,
      keys.keyOf,
      keys.resolves,
    ]
  )
  const modelOptions = useMemo(() => {
    if (!canConfigureSession) return []
    return (modelsQuery.data?.records ?? [])
      .filter((r) => !r.deletedAt && r.properties.live !== true)
      .map((r) => {
        const facts = modelFacts(r)
        const avail = modelAvailable(facts.row, facts.model, sessionRunCtx)
        return {
          id: r.id,
          label: facts.label || facts.model,
          providerLabel: rowName(keys.rows, facts.row),
          available: avail.available,
        }
      })
  }, [canConfigureSession, modelsQuery.data?.records, sessionRunCtx, keys.rows])

  // An open chat's model is chosen only where the server takes another one.
  const canSwitchModel = hasFeature(
    discovery.data,
    "agents",
    CHAT_MODEL_SWITCH_REVISION
  )
  const canPickModel = canConfigureSession && (!current || canSwitchModel)

  // The model record an open chat runs on, where there is one.
  const keptModel = useMemo(
    () =>
      current && threadRecord
        ? threadModelRecord(threadRecord, modelsQuery.data?.records)
        : undefined,
    [current, threadRecord, modelsQuery.data?.records]
  )

  // The model that answers here: the one an open chat runs on, or the one a
  // new chat's agent runs on.
  const runsOn = useMemo(() => {
    if (!canConfigureSession) return undefined
    const text = (key: string) => {
      const value = threadRecord?.properties[key]
      return typeof value === "string" && value ? value : undefined
    }
    const facts = (modelsQuery.data?.records ?? []).map(modelFacts)
    if (current) {
      const found = facts.find((f) => f.id === keptModel)
      return found ? modelTitle(found) : (keptModel ?? text("model"))
    }
    const own = agent && agentRuns(agent, sessionRunCtx)
    const found = facts.find((f) => f.row === own?.row && f.model === own.model)
    return own?.label ?? (found ? modelTitle(found) : own?.model)
  }, [
    canConfigureSession,
    current,
    threadRecord,
    modelsQuery.data?.records,
    agent,
    sessionRunCtx,
    keptModel,
  ])

  // A provider or repository update changes the expanded environments even
  // when no environment row changes. Keep the new-chat picker up to date.
  const sandboxKinds =
    !current && hasCatalog
      ? [
          ENVIRONMENT_KIND,
          MCP_SERVER_KIND,
          GRANT_KIND,
          `${LLM_PACKAGE}/environmentprovider`,
          `${LLM_PACKAGE}/coderepository`,
        ]
      : []
  useLiveRecords(
    sandboxKinds,
    [ENVIRONMENT_KIND, MCP_SERVER_KIND, GRANT_KIND].map((kind) => [
      "records",
      [kind],
    ])
  )
  const environmentOptions = useMemo(() => {
    if (!canConfigureSession || !agentId) return []
    const servers = new Map(
      (mcpServersQuery.data?.records ?? []).map((s) => [s.id, s])
    )
    const grants = grantsQuery.data?.records ?? []
    const model = sessionModel
      ? chooseRunsOn([sessionModel], sessionRunCtx).entries[0]?.facts
      : agent && agentRuns(agent, sessionRunCtx)
    return (environmentsQuery.data?.records ?? []).flatMap((env) => {
      const choice = sandboxChoice(
        env,
        environmentsQuery.data?.included,
        servers.get(env.id),
        grants,
        agentId,
        model
      )
      return choice ? [choice] : []
    })
  }, [
    canConfigureSession,
    agentId,
    agent,
    sessionModel,
    sessionRunCtx,
    mcpServersQuery.data?.records,
    grantsQuery.data?.records,
    environmentsQuery.data,
  ])
  const environmentRecords = environmentsQuery.data?.records
  const sandboxIds = useMemo(
    () => new Set((environmentRecords ?? []).map((env) => env.id)),
    [environmentRecords]
  )
  const missingEnvironment =
    !current &&
    !(
      environmentsQuery.isPending ||
      grantsQuery.isPending ||
      mcpServersQuery.isPending
    ) &&
    sessionEnvironment &&
    sessionEnvironment !== "@none" &&
    !environmentOptions.some((e) => e.id === sessionEnvironment)

  const effectiveKeylessProvider = useMemo(() => {
    if (externalMode) return undefined
    if (sessionModel && canPickModel) {
      if (chooseRunsOn([sessionModel], sessionRunCtx).canStart === true) {
        return undefined
      }
    }
    return keylessProvider
  }, [externalMode, sessionModel, canPickModel, sessionRunCtx, keylessProvider])
  const voiceSupported =
    Boolean(discovery.data) && hasFeature(discovery.data, "voice")
  const agentVoiceConfigured =
    typeof agent?.properties.voice === "object" &&
    agent.properties.voice !== null
  const voiceCapabilities = useQuery({
    ...voiceCapabilitiesQueryOptions(),
    enabled: voiceSupported && agentVoiceConfigured,
  })
  const voiceCap = voiceCapabilities.data?.agents.find(
    (a) => a.agent === agentId
  )
  const voiceOptions = useMemo(
    () =>
      voiceModelOptions(
        voiceCapabilities.data,
        voiceCap,
        modelsQuery.data?.records
      ),
    [voiceCapabilities.data, voiceCap, modelsQuery.data?.records]
  )
  const voiceAvailable =
    voiceSupported &&
    agentVoiceConfigured &&
    (voiceCapabilities.data
      ? voiceOptions.some((o) => o.available)
      : !voiceCapabilities.isError)
  // Choosing Voice only changes what the composer offers: a call starts when
  // its Start button is pressed, and the page stays on this chat.
  const [voiceChosen, setVoiceChosen] = useState(false)
  const [voicePick, setVoicePick] = useState<string>()
  const spokenWith = (key: "liveProvider" | "liveModel") => {
    const value = threadRecord?.properties[key]
    return typeof value === "string" ? value : ""
  }
  const spokenModel = spokenWith("liveModel")
    ? voiceModelId(spokenWith("liveProvider"), spokenWith("liveModel"))
    : undefined
  const voiceChoice = chooseVoiceModel(voiceOptions, [voicePick, spokenModel])
  const [voiceSnap, setVoiceSnap] = useState<VoiceClientSnapshot>(
    INITIAL_VOICE_SNAPSHOT
  )
  const voiceActive = voiceSnap.phase !== "idle" && voiceSnap.phase !== "error"
  // A call takes none of what the page says goes with the next message, so
  // that message is a typed one.
  const voiceUnavailable =
    context?.length || (!current && handoffFrom) || (replying && repliesInWords)
      ? "Voice cannot take what goes with this message. Send it in Chat, or remove it first."
      : undefined
  const inVoice =
    voiceActive || (voiceChosen && voiceAvailable && !voiceUnavailable)
  const voiceClientRef = useRef<VoiceClient | null>(null)
  const voiceThreadRef = useRef("")
  const onThreadRef = useRef(onThread)
  onThreadRef.current = onThread

  // Sends that started no turn: refused by the server, or of unknown
  // delivery, which reads differently from an agent that could not answer.
  // Held outside this component (lib/unsent-messages.ts), which the page
  // remounts on every switch, so coming back still shows them.
  const unsentAt = unsentKey(current, agentId)
  const outcomes = useUnsent(unsentAt)
  const unsentAtRef = useRef(unsentAt)
  useEffect(() => {
    // A new chat's entries move to its thread once the thread is named.
    if (unsentAtRef.current !== unsentAt) {
      moveUnsent(unsentAtRef.current, unsentAt)
      unsentAtRef.current = unsentAt
    }
  }, [unsentAt])
  const handleRef = useRef<ChatHandle | null>(null)
  // The result the stream in flight ended its turn with, read when the
  // stream closes: a state would not have landed by then.
  const resultRef = useRef<AgentResult | null>(null)
  // Whether the page is still this conversation's: a message sent while a
  // turn ran is answered on a request of its own, which may outlive it.
  const aliveRef = useRef(true)
  useEffect(() => {
    aliveRef.current = true
    return () => {
      aliveRef.current = false
    }
  }, [])
  // Messages sent while a turn ran, each waiting to go again.
  const queueTimersRef = useRef(new Set<ReturnType<typeof setTimeout>>())
  // The overlay as the stream has it, which `live` follows (`update`).
  const liveRef = useRef<LiveOverlay>(EMPTY_OVERLAY)
  const frameRef = useRef(0)
  const seqRef = useRef(0)
  const scrollRef = useRef<HTMLDivElement>(null)
  // Every run gets a number, and a callback carrying a stale one is ignored:
  // aborting a stream does not un-queue what it already delivered.
  const runRef = useRef(0)
  // When the last run settled, or 0 when none is waiting to be handed over.
  // The handover is DERIVED from it against the query's own `dataUpdatedAt`.
  const [settledAt, setSettledAt] = useState(0)
  // The thread the in-flight run is writing to, once one is known: a new
  // chat's run that fails before its thread event has no rows to hand over to.
  const runThreadRef = useRef("")
  // The draft as of the last render, read by a failure that restores what
  // was sent only when nothing new has been typed since.
  const [images, setImages] = useState<string[]>([])
  const draftImages = useRef<string[]>([])
  useEffect(() => {
    draftImages.current = images
  }, [images])
  useEffect(
    () => () => {
      releaseHeldBlobs({ images: draftImages.current })
    },
    []
  )

  // The stored transcript. Held still while the run streams: a mid-run read
  // returns rows the overlay is already showing, and the two would double.
  const messages = useQuery({
    ...threadMessagesQueryOptions(current),
    enabled: Boolean(current) && !streaming,
  })

  // Drops a transcript read still in flight. A read started before a turn
  // settled carries none of that turn's rows, so its late answer must not
  // count as the handover (it would hide the turn) nor land mid-run (it would
  // double the overlay). A query with no rows yet also reuses a pending read
  // on refetch, so a retry cancels first.
  function dropReads(of = current) {
    if (!of) return Promise.resolve()
    return client.cancelQueries({
      queryKey: threadMessagesQueryOptions(of).queryKey,
    })
  }

  // A re-attach waiting out its backoff.
  const retryRef = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  // An unanswered send waiting to go again.
  const resendRef = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  // The last failure an attach saw, shown if the turn turns out to have
  // ended on it.
  const lastErrorRef = useRef<TurnFailure | null>(null)
  useEffect(
    () => () => {
      handleRef.current?.stop()
      cancelAnimationFrame(frameRef.current)
      frameRef.current = 0
      clearTimeout(retryRef.current)
      // A send waiting to go again must not go from a chat that was left.
      clearTimeout(resendRef.current)
      const waits = queueTimersRef.current
      for (const timer of waits) clearTimeout(timer)
      waits.clear()
      void voiceClientRef.current?.stop()
      voiceClientRef.current = null
    },
    []
  )
  useEffect(() => {
    if (
      voiceActive &&
      thread &&
      voiceThreadRef.current &&
      thread !== voiceThreadRef.current
    ) {
      void voiceClientRef.current?.stop()
      voiceClientRef.current = null
      setVoiceSnap(INITIAL_VOICE_SNAPSHOT)
    }
  }, [thread, voiceActive])

  // The calls that wait for the owner, a sub-agent's among them (decision
  // record 0254). The feed re-reads them as approvals come and go.
  const approvals = useQuery({
    ...openApprovalsQueryOptions(current ?? ""),
    enabled: Boolean(current),
  })
  const openApprovals = (approvals.data?.records ?? []).filter(
    (r) => r.kind === APPROVAL_KIND
  )
  const waitsForApproval = openApprovals.some(
    (r) => r.properties.state === "pending"
  )
  // The same watch hears the thread itself: a run an answer, an approval, a
  // decision or a background job resumes claims the thread, and the page
  // attaches to it as it would to a turn it sent; a turn running elsewhere
  // (a triggered run) settles and the page reads it.
  // Invalidate the thread record, lists, approvals and this thread's
  // messages rather than every message query across the app: a turn that
  // settles through a path this page did not drive must still be read.
  const watchesEnabled = hasFeature(
    discovery.data,
    "agents",
    WORKSPACE_WATCH_REVISION
  )
  const pinnedEnvId = refId(threadRecord?.properties.environment) ?? ""
  const liveInvalidate = useMemo<QueryKey[]>(() => {
    if (!current) return []
    return [
      ["records", [APPROVAL_KIND]],
      ["record", CORE_AUTHORITY, LLM_PACKAGE_NAME, APPROVAL_NAME],
      ["records", [TASK_KIND]],
      ...(watchesEnabled
        ? [
            ["records", [WATCH_KIND]],
            // The line of a call in the background reads its own watch.
            ["record", CORE_AUTHORITY, LLM_PACKAGE_NAME, "watch"],
          ]
        : []),
      [...THREAD_LISTS_KEY],
      ["record", CORE_AUTHORITY, LLM_PACKAGE_NAME, "thread", current],
      threadMessagesQueryOptions(current).queryKey,
    ]
  }, [current, watchesEnabled])
  useLiveRecords(
    current
      ? [
          APPROVAL_KIND,
          `${LLM_PACKAGE}/thread`,
          TASK_KIND,
          ...(watchesEnabled ? [WATCH_KIND] : []),
          ...(voiceActive ? [`${LLM_PACKAGE}/message`] : []),
        ]
      : [],
    liveInvalidate
  )
  const [earlier, setEarlier] = useState<{
    forThread: string
    records: SubstrateRecord[]
    cursor?: string
    loaded: boolean
    // The oldest row of the newest window the older pages were read after.
    // Once a refetched window no longer holds it, new turns have pushed rows
    // out of the window that no older page holds, so the older pages are
    // dropped rather than shown with a hole in the middle.
    anchor?: string
  }>({ forThread: "", records: [], loaded: false })
  const [loadingEarlier, setLoadingEarlier] = useState(false)
  const currentEarlier =
    earlier.forThread === current &&
    (!earlier.loaded ||
      (messages.data?.records ?? []).some((r) => r.id === earlier.anchor))
      ? earlier
      : undefined
  const earlierCursor = currentEarlier?.loaded
    ? currentEarlier.cursor
    : messages.data?.cursor
  const stored = useMemo(() => {
    const newest = messages.data?.records ?? []
    const older = currentEarlier?.records ?? []
    if (older.length === 0) return newest
    const seen = new Set(newest.map((r) => r.id))
    return [...newest, ...older.filter((r) => !seen.has(r.id))]
  }, [messages.data?.records, currentEarlier])

  async function loadEarlier() {
    if (!current || !earlierCursor || loadingEarlier) return
    const targetThread = current
    const afterCursor = earlierCursor
    const anchor = currentEarlier?.loaded
      ? currentEarlier.anchor
      : messages.data?.records?.at(-1)?.id
    const el = scrollRef.current
    const prevHeight = el?.scrollHeight ?? 0
    const wasStuck = stickRef.current
    setLoadingEarlier(true)
    try {
      const { page, restarted } = await fetchEarlierThreadMessages(
        targetThread,
        afterCursor,
        () =>
          setEarlier({ forThread: targetThread, records: [], loaded: false })
      )
      if (restarted) {
        client.setQueryData(
          threadMessagesQueryOptions(targetThread).queryKey,
          page
        )
        setEarlier({ forThread: targetThread, records: [], loaded: false })
        return
      }
      setEarlier((prev) => {
        const base =
          prev.forThread === targetThread && prev.loaded ? prev.records : []
        const seen = new Set(base.map((r) => r.id))
        const nextRecords = [
          ...base,
          ...(page.records ?? []).filter((r) => !seen.has(r.id)),
        ]
        return {
          forThread: targetThread,
          records: nextRecords,
          cursor: page.cursor || undefined,
          loaded: true,
          anchor,
        }
      })
      if (!wasStuck && el && typeof requestAnimationFrame === "function") {
        requestAnimationFrame(() => {
          el.scrollTop += el.scrollHeight - prevHeight
        })
      }
    } catch (err) {
      console.error("chat: failed to load earlier messages", err)
    } finally {
      setLoadingEarlier(false)
    }
  }
  const handedOver = settledAt > 0 && messages.dataUpdatedAt >= settledAt
  // A message sent while the turn runs is shown by the overlay, where the
  // run read it: its stored row, read early by an attach, would show it
  // above the reply that was streaming when it was sent.
  const steered = handedOver ? "" : [...queuedIds(live)].join(" ")
  const rows = useMemo(() => {
    if (!steered) return stored
    const ids = new Set(steered.split(" "))
    return stored.filter((r) => !ids.has(r.id))
  }, [stored, steered])
  // The read after a run failed for good: no handover will come on its own.
  // The overlay stays (it is the only view of the run), the composer is
  // released, and a retry that lands completes the handover.
  const reloadErrored =
    settledAt > 0 &&
    !handedOver &&
    messages.isError &&
    messages.errorUpdatedAt >= settledAt
  // A read that never comes back is treated like one that failed: the
  // composer is released and the page says so, with a retry.
  const reloadSlow = settledAt > 0 && !handedOver && slowFor === settledAt
  const reloadFailed = reloadErrored || reloadSlow
  const reconnecting = isTransportFailure(
    messages.failureReason ?? messages.error
  )
  useEffect(() => {
    if (!settledAt || handedOver || reloadErrored) return
    const timer = setTimeout(() => {
      console.warn(
        `chat: the transcript re-read after a turn did not come back in ${RELOAD_WAIT_MS / 1000} s`
      )
      setSlowFor(settledAt)
    }, RELOAD_WAIT_MS)
    return () => clearTimeout(timer)
  }, [settledAt, handedOver, reloadErrored])
  // The rows are the truth for whatever they hold, and the overlay is drawn
  // past them: both read the same rows here, so a row that lands and the
  // live turn it replaces change in one render.
  const held = useMemo(() => heldBy(rows), [rows])
  const shownLive = useMemo(
    () => (positions ? liveBeyond(live, rows, held) : live.turns),
    [positions, live, rows, held]
  )
  // A call the rows declare has its one card there; the stream's result for
  // it, where its result row is not read yet, is shown on that card.
  const streamed = !handedOver && positions ? settledCalls : undefined
  const storedTurns = useMemo(
    () => transcriptOf(transcriptOrder(rows), streamed),
    [rows, streamed]
  )
  const baseTurns = useMemo(
    () => (handedOver ? storedTurns : [...storedTurns, ...shownLive]),
    [handedOver, storedTurns, shownLive]
  )
  const voiceMerged = withProvisionalVoiceTurns(
    baseTurns,
    voiceActive,
    voiceSnap
  )
  const turns = voiceMerged.turns
  // A run that has settled but whose rows have not arrived is still busy: a
  // send in that window would push onto an overlay the refetch is about to
  // duplicate.
  const busy = streaming || (settledAt > 0 && !handedOver && !reloadFailed)
  const approvalCards = useApprovalsBelow({
    open: openApprovals.map((r) => r.id),
    named: useMemo(
      () => turns.flatMap((t) => t.tools.flatMap((c) => approvalIdOf(c) ?? [])),
      [turns]
    ),
    busy,
  })
  const moved = outcomes.some(
    (o) => o.kind === "refused" && environmentMoved(o.reason)
  )
  // Why a turn cannot be started now: a send that opens one, a continue, a
  // message sent again.
  const turnBlocked = resending
    ? "Sending your last message again"
    : busy
      ? "Waiting for the previous turn to finish"
      : missingEnvironment
        ? "Environment unavailable. Choose another in Advanced settings."
        : moved
          ? "This chat’s environment was changed. Start a new chat."
          : undefined
  // A message sent while a turn streams joins it, once the turn's thread is
  // known and unless a stop is on its way.
  const canQueue =
    steers && streaming && Boolean(current) && !stopping && !resending
  const blockedReason = canQueue ? undefined : turnBlocked
  const waitingCount = streaming
    ? live.turns.filter((t) => t.queued === "waiting").length
    : 0
  const liveKey =
    voiceMerged.voiceLiveKey ??
    (streaming
      ? [...shownLive].reverse().find((t) => t.role === "assistant")?.key
      : undefined)

  async function stopVoice() {
    await voiceClientRef.current?.stop()
    voiceClientRef.current = null
    voiceThreadRef.current = ""
    setVoiceSnap(INITIAL_VOICE_SNAPSHOT)
  }

  async function startVoice() {
    if (!agentId || !voiceChoice || voiceActive) return
    const session = sessionRequest()
    await voiceClientRef.current?.stop()
    if (!session.active()) return
    voiceThreadRef.current = current
    const vc = new VoiceClient({
      client: new SubstrateClient(
        window.location.origin,
        session.token ?? undefined
      ),
      agent: agentId,
      threadId: current || undefined,
      // Without it the server goes on with today's voice chat.
      newThread: !current,
      // The agent's own model is the server's to resolve.
      ...(!voiceChoice.agentDefault && {
        provider: voiceChoice.provider,
        model: voiceChoice.model,
      }),
      environment:
        !current && canDisableSandbox ? sessionEnvironment : undefined,
      onThreadChanged: (id) => {
        if (voiceClientRef.current !== vc) return
        void client.invalidateQueries({
          queryKey: threadMessagesQueryOptions(id).queryKey,
        })
      },
      onStateChange: (next) => {
        if (voiceClientRef.current !== vc) return
        setVoiceSnap(next)
        if (next.threadId && next.threadId !== voiceThreadRef.current) {
          voiceThreadRef.current = next.threadId
          if (!current) {
            setMinted(next.threadId)
            onThreadRef.current(next.threadId)
          }
          void client.invalidateQueries({ queryKey: THREAD_LISTS_KEY })
        }
      },
    })
    voiceClientRef.current = vc
    try {
      await vc.start()
    } catch {
      // Error surfaced via voiceSnap.error.
    }
  }

  // The view follows the bottom of the conversation — as turns arrive and as
  // cards below them finish loading — until the reader scrolls up, and
  // picks it up again once they scroll back down.
  const stickRef = useRef(true)
  const [scrolledUp, setScrolledUp] = useState(false)
  // State, not a ref: the landing view and the docked transcript each mount
  // their own content element, and the observer must move to the one shown.
  const [content, setContent] = useState<HTMLDivElement | null>(null)
  useEffect(() => {
    const el = scrollRef.current
    if (!el || !content || typeof ResizeObserver === "undefined") return
    let top = el.scrollTop
    const onScroll = () => {
      const distanceFromBottom =
        el.scrollHeight - (el.scrollTop + el.clientHeight)
      // The view's own scroll reports here too, a frame late, and a fast
      // reply has grown past it by then. Only a move up is the reader's.
      if (distanceFromBottom <= 48) stickRef.current = true
      else if (el.scrollTop < top) stickRef.current = false
      top = el.scrollTop
      setScrolledUp(!stickRef.current && distanceFromBottom > 160)
    }
    const follow = new ResizeObserver(() => {
      // What arrived may be out of view without the reader having scrolled.
      if (!stickRef.current) return onScroll()
      el.scrollTop = el.scrollHeight
      top = el.scrollTop
    })
    el.addEventListener("scroll", onScroll, { passive: true })
    follow.observe(content)
    follow.observe(el)
    return () => {
      el.removeEventListener("scroll", onScroll)
      follow.disconnect()
    }
  }, [content])

  function show() {
    cancelAnimationFrame(frameRef.current)
    frameRef.current = 0
    const next = liveRef.current
    setLive(next)
    setSettledCalls((had) => {
      const now = liveCalls(next)
      const same =
        now.size === had.size &&
        [...now].every(([id, call]) => had.get(id) === call)
      return same ? had : now
    })
  }

  function update(next: LiveOverlay) {
    liveRef.current = next
    show()
  }

  // A piece of text or of thinking: a fast reply brings several between two
  // frames, and they are drawn once, in the next one. A hidden page has no
  // frames, so there it is drawn at once.
  function updateText(next: LiveOverlay) {
    liveRef.current = next
    if (document.hidden) return show()
    frameRef.current ||= requestAnimationFrame(show)
  }

  // Where a streamed piece belongs, from a server that says.
  function whereOf(ev: AgentEvent): Placement {
    return positions ? { turn: ev.turn, at: ev.at } : {}
  }

  function onEvent(ev: AgentEvent, run: number) {
    if (run !== runRef.current) return
    switch (ev.kind) {
      case "thread":
        // A minted thread names itself on the first event; putting it in the
        // URL now keeps the address linkable even if the run is abandoned.
        if (ev.thread) runThreadRef.current = ev.thread
        if (ev.thread && ev.thread !== current) {
          setMinted(ev.thread)
          onThread(ev.thread)
          // The server commits the thread, running, and the message that
          // opened it before this event, so the chat lists show it now
          // rather than at the settle.
          void client.invalidateQueries({ queryKey: THREAD_LISTS_KEY })
        }
        break
      case "reasoning":
        if (ev.text)
          updateText(
            pushReasoning(
              liveRef.current,
              ev.text,
              seqRef.current++,
              undefined,
              whereOf(ev)
            )
          )
        break
      case "delta":
        if (ev.text)
          updateText(
            pushDelta(liveRef.current, ev.text, seqRef.current++, whereOf(ev))
          )
        break
      case "toolStarted":
        update(
          pushToolStart(
            liveRef.current,
            {
              id: ev.id ?? "",
              name: ev.tool ?? "tool",
              ...(ev.callable ? { callable: ev.callable } : {}),
              arguments: ev.args ?? "",
              ...(ev.line ? { line: ev.line } : {}),
              ...(positions && ev.turn !== undefined ? { turn: ev.turn } : {}),
            },
            seqRef.current++
          )
        )
        break
      case "toolFinished":
        update(
          settleTool(
            liveRef.current,
            {
              id: ev.id ?? "",
              name: ev.tool ?? "tool",
              ...(ev.callable ? { callable: ev.callable } : {}),
              arguments: ev.args ?? "",
              ...(ev.line ? { line: ev.line } : {}),
              ...(positions && ev.turn !== undefined ? { turn: ev.turn } : {}),
            },
            ev.output ?? "",
            ev.ok ?? true,
            seqRef.current++,
            ev.job
          )
        )
        break
      case "compacted":
        update(
          pushCompacted(
            liveRef.current,
            { tokensBefore: ev.tokensBefore, covered: ev.covered },
            seqRef.current++
          )
        )
        break
      case "messageQueued":
        // A message sent while the turn runs is stored: this page's own,
        // which now learns its ordinal, or one sent from another window.
        if (ev.id)
          update(
            pushQueued(
              liveRef.current,
              {
                id: ev.id,
                content: ev.text ?? "",
                images: ev.images,
                turn: ev.turn,
              },
              seqRef.current++
            )
          )
        break
      case "messageTaken":
        if (ev.id) update(takeQueued(liveRef.current, ev.id))
        break
      case "done":
        if (ev.result) {
          resultRef.current = ev.result
          if (
            ev.result.status === "error" &&
            ev.result.cause === "allowance_spent"
          ) {
            setError({
              cause: ev.result.cause,
              message: ev.result.reason ?? "",
              ...allowanceFields(ev.result),
              at: Date.now(),
            })
          }
          update(settleMentions(liveRef.current, ev.result.mentions))
        }
        break
    }
  }

  // The hand-over sends once, the first time the conversation can.
  const autoSent = useRef(false)
  const handOver = useEffectEvent(() => {
    onAutoSent?.()
    send()
  })
  useEffect(() => {
    if (!autoSend || autoSent.current || !agentId) return
    autoSent.current = true
    handOver()
  }, [autoSend, agentId])

  // Both endings hand over the same way: the rows the loop wrote are the
  // truth, so they are marked stale and swapped in once they land. An error
  // ends a run too — leaving the overlay up beside a refetched transcript
  // would double every turn it had shown.
  function settleRun(run: number) {
    if (run !== runRef.current) return
    void dropReads(runThreadRef.current || current)
    setSettledAt(Date.now())
    setStreaming(false)
    setStopping(false)
    void client.invalidateQueries({ queryKey: ["records"] })
    // A turn's effects land as ROWS, so the surfaces counting them are
    // stale too. Coarse on purpose: the run reports a tally, not which
    // collections moved.
    void client.invalidateQueries({ queryKey: ["records-count"] })
  }

  // A turn's stream ended with its `done`. A message the turn never read
  // starts the next turn itself where the turn ended on its own, and work
  // that goes on by itself starts its next run, so the page follows it there
  // rather than hand over in between; with nothing running by then, the
  // attach says so and the rows are read.
  function finishRun(run: number) {
    if (run !== runRef.current) return
    const { status, continues } = resultRef.current ?? {}
    const thread = runThreadRef.current || current
    const answersNext =
      hasWaiting(liveRef.current) &&
      (status === "ok" || status === "overbudget")
    if (thread && (answersNext || continues)) {
      resultRef.current = null
      setStopping(false)
      return reattach(run, thread, 0)
    }
    settleRun(run)
  }

  // The turn running on the thread, attached once per running stretch.
  // Each attach reads the stored rows afresh and freezes them, so the
  // replay's events those rows already hold are dropped by their `turn`.
  const threadRunning = threadRecord?.properties.status === "running"
  const [attachedFor, setAttachedFor] = useState("")
  // The attach to open, decided while rendering or by a stream that ended
  // without its `done`; the effect below opens it.
  const [pending, setPending] = useState<{
    thread: string
    attempt: number
    /** The first attach to a run, not one that follows a dropped stream. */
    fresh?: boolean
  } | null>(null)
  if (!threadRunning && attachedFor) setAttachedFor("")
  if (!threadRunning && background) setBackground(false)
  if (current && threadRunning && !busy && attachedFor !== current) {
    setAttachedFor(current)
    setPending({ thread: current, attempt: 0, fresh: true })
    setError(null)
    setSettledAt(0)
    setStreaming(true)
  }

  // A refusal the same request would meet again: a 4xx other than a
  // conflict or a rate limit, which can clear on their own.
  function permanent(err: Error): boolean {
    return (
      err instanceof ApiError &&
      err.status >= 400 &&
      err.status < 500 &&
      err.status !== 409 &&
      err.status !== 429
    )
  }

  // A stream that ended without `done` (a dropped connection, a stream
  // that fell behind, a server restart) is not the turn's end: attach again,
  // backing off, until the server says the turn settled.
  function reattach(run: number, thread: string, attempt: number) {
    if (run !== runRef.current) return
    clearTimeout(retryRef.current)
    const delay = attempt === 0 ? 0 : Math.min(1000 * 2 ** (attempt - 1), 15000)
    retryRef.current = setTimeout(() => {
      if (run === runRef.current) setPending({ thread, attempt })
    }, delay)
  }

  const openAttach = useEffectEvent(
    ({
      thread,
      attempt,
      fresh,
    }: {
      thread: string
      attempt: number
      fresh?: boolean
    }) => {
      runThreadRef.current = thread
      const run = ++runRef.current
      void messages.refetch().then((read) => {
        if (run !== runRef.current) return
        if (read.isError) return reattach(run, thread, attempt + 1)
        const held = persistedTurns(read.data?.records ?? [])
        // A reply past a message's ordinal read it: the rows show such a
        // message where it belongs, and its replayed events add nothing.
        const replied = newestReplyTurn(read.data?.records ?? [])
        resultRef.current = null
        // With positions the overlay stays: the replay is written over it in
        // place, and what the rows just read hold is left to them where the
        // turns are drawn (`liveBeyond`). Without them a replayed piece
        // could only be appended, so the overlay starts over.
        // A first attach to a run starts clean either way: what the overlay
        // holds then is an earlier run's, which the rows have taken over.
        if (!positions || fresh) update(EMPTY_OVERLAY)
        let idle = ""
        let done = false
        let lagged = false
        handleRef.current = attachThread({
          thread,
          onEvent: (ev) => {
            if (run !== runRef.current) return
            if (ev.kind === "idle") {
              idle = ev.status || "unknown"
              if (ev.status !== "running" && lastErrorRef.current)
                setError(lastErrorRef.current)
              return
            }
            if (ev.kind === "done") {
              done = true
              lastErrorRef.current = null
            }
            // This reader fell behind the turn: the turn runs on.
            if (ev.kind === "lagged") lagged = true
            if (isReplayed(ev, held)) return
            if (
              ev.kind === "messageQueued" &&
              ev.turn !== undefined &&
              ev.turn < replied
            )
              return
            onEvent(ev, run)
          },
          onError: (err) => {
            if (run !== runRef.current) return
            if (permanent(err)) {
              // Attaching again would meet the same answer (a deleted
              // thread): say so and release the composer.
              setError(failureOf(err))
              return settleRun(run)
            }
            lastErrorRef.current = failureOf(err)
            // A turn that failed has settled: the thread says so at once.
            reattach(
              run,
              thread,
              err instanceof TurnFailedError ? 0 : attempt + 1
            )
          },
          onDone: () => {
            if (run !== runRef.current) return
            if (done) return finishRun(run)
            if (!idle) return reattach(run, thread, lagged ? 0 : attempt + 1)
            settleIdle(run, idle)
          },
        })
      })
    }
  )
  useEffect(() => {
    if (pending) openAttach(pending)
  }, [pending])

  function stop() {
    // Between two runs of work that goes on by itself nothing streams, so no
    // `done` answers the stop: its own answer does, and the rows are read.
    const between = !streaming
    const thread = between ? current : runThreadRef.current || current
    if (!thread || stopping) return
    setStopping(true)
    stopThread(thread)
      .then(() => {
        if (!between) return
        setStopping(false)
        for (const queryKey of liveInvalidate)
          void client.invalidateQueries({ queryKey })
      })
      .catch((err: Error) => {
        setStopping(false)
        // The turn settled on its own first: its stream's `done` is the
        // answer, and there is nothing to say about the stop.
        if (err instanceof ApiError && err.status === 409) return
        setError(failureOf(err))
      })
  }

  // Puts a message that started no turn back in the composer, unless
  // something was typed there since: then the notice shows it instead, so
  // neither is lost. Answers whether it went back.
  function giveBack(
    message: string,
    sentEffort?: ChatRequest["effort"],
    attached?: string[]
  ): boolean {
    if (draft.get().trim() || draftImages.current.length) return false
    setImages(attached ?? [])
    draft.set(message)
    setEffort(sentEffort)
    return true
  }

  function refusedAllowance(
    err: ApiError,
    model?: string
  ): Unsent["allowance"] {
    if (isSpendCap(err)) return allowanceFields(err)
    if (err.reason !== "quota") return undefined
    const provider = model
      ? chooseRunsOn([model], sessionRunCtx).chosen?.facts?.row
      : typeof threadRecord?.properties.provider === "string"
        ? threadRecord.properties.provider
        : agent && threadRuns(agent, threadRecord, current, sessionRunCtx).row
    return { ...allowanceFields(err), provider }
  }

  // What a stream's `idle` line means for the page: no chat turn runs on the
  // thread. `running` there is a run no client can stream, shown as working
  // in the background; any other status is a turn that already settled, and
  // the stored rows are read. An attach answers it, and so does a send or a
  // continue the server had already taken.
  function settleIdle(run: number, status: string) {
    if (run !== runRef.current) return
    if (status === "running") {
      setBackground(true)
      update(EMPTY_OVERLAY)
      setStreaming(false)
      setStopping(false)
      void client.invalidateQueries({ queryKey: ["records"] })
      return
    }
    settleRun(run)
  }

  // The server holds a message that answered a question in words: the
  // composer goes back to an ordinary message, and the question's card is
  // read again, since the message resolved it. A refusal before this kept
  // the choice for the retry.
  function answeredInWords(question: string) {
    setReplying((cur) => (cur?.id === question ? null : cur))
    void client.invalidateQueries({ queryKey: ["record"] })
    void client.invalidateQueries({ queryKey: ["records"] })
  }

  // Sends `text`, or sends an unanswered message once more as the request it
  // went out as (`again`), which cannot send it twice. Where the server
  // takes no message id, a send goes without one and is never sent again.
  function send(text = draft.get(), again?: SentRequest) {
    const attached = again
      ? again.images
      : text === draft.get() && images.length
        ? images
        : undefined
    const message = text.trim()
    const to = again?.agent ?? agentId
    if (!message && !attached?.length) return
    // What a card sends during a call goes into it. Nothing is typed there.
    if (voiceActive && !again) {
      if (voiceClientRef.current?.sendText(message)) {
        onSpoke?.()
        if (text === draft.get()) draft.set("")
      }
      return
    }
    if (!to || effectiveKeylessProvider) return
    stickRef.current = true
    setScrolledUp(false)
    if (typeof requestAnimationFrame === "function") {
      requestAnimationFrame(() => {
        if (scrollRef.current) {
          scrollRef.current.scrollTop = scrollRef.current.scrollHeight
        }
      })
    }
    // While a turn runs, what is typed joins it; a message sent again is a
    // turn of its own and waits like one.
    if (!again && canQueue) {
      onSpoke?.()
      return queueSend(message, attached)
    }
    // `blockedReason` says why on the composer, and the text stays there.
    if (turnBlocked) return
    if (!again) onSpoke?.()
    // A message sent again leaves what is being typed alone.
    if (!again && text === draft.get()) {
      draft.set("")
      setImages([])
    }
    const messageId = again?.messageId ?? (ownIds ? newMessageId() : undefined)
    // Spend the choice on one message. Every retry, even after leaving the
    // thread, uses that message's choice and leaves a new draft alone.
    const sentAutonomy = again
      ? again.autonomy
      : !externalMode && canSetAutonomy
        ? reviewChange
        : undefined
    const sentEffort = again
      ? again.effort
      : !externalMode && canSetEffort
        ? effort
        : undefined
    if (!again) setEffort(undefined)
    const sentModel = again
      ? again.model
      : !externalMode && canPickModel
        ? sessionModel
        : undefined
    const sentReasoning = again
      ? again.reasoningEffort
      : !externalMode && canConfigureSession
        ? sessionReasoningChange
        : undefined
    const sentEnvironment = again
      ? again.environment
      : !externalMode && !current && canConfigureSession
        ? sessionEnvironment
        : undefined
    const rawExternal = again
      ? again.external
      : externalMode && !current
        ? {
            ...(selectedExternalTarget && { target: selectedExternalTarget }),
            ...(externalModel && { model: externalModel }),
            ...(externalSessionMode && { mode: externalSessionMode }),
          }
        : undefined
    const sentExternal =
      rawExternal && Object.keys(rawExternal).length > 0
        ? rawExternal
        : undefined
    const sentAccounts = externalMode ? undefined : again?.accounts
    const sentHandoffFrom = again
      ? again.handoffFrom
      : !externalMode && !current && canConfigureSession
        ? handoffFrom
        : undefined
    const sentContext = again
      ? again.context
      : context?.length
        ? context
        : undefined
    // The thread the request names: a message sent again goes where it went,
    // whatever chat the page shows now.
    const sentTo = again ? again.thread : current
    // The question the message answers, which only a message with an id of
    // its own, into the question's thread, can.
    const sentReply = again
      ? again.repliesTo
      : repliesInWords && messageId && sentTo
        ? replying?.id
        : undefined
    const about = (sentContext ?? []).flatMap((p) => {
      const parts = splitRecordPath(p)
      return parts ? [parts] : []
    })

    void dropReads()
    setError(null)
    setGoOnError(null)
    // An outcome stays until its message is sent again or dismissed. One
    // whose message went back into the composer is that composer's now.
    keepUnsent(unsentAt, (o) => o.message !== message)
    resultRef.current = null
    seqRef.current++
    // The previous run's overlay is the persisted transcript's job now —
    // unless its read failed, when the overlay is still the only view of it.
    const kept = reloadFailed ? liveRef.current.turns : []
    const settledBefore = settledAt
    setSettledAt(0)
    const sent: LiveOverlay = {
      turns: [
        ...kept,
        {
          key: `live-u${seqRef.current}`,
          role: "user",
          content: message,
          images: attached,
          tools: [],
          ...(messageId ? { sentId: messageId } : {}),
          ...(about.length ? { contextRecords: about } : {}),
        },
      ],
      closed: false,
    }
    update(sent)
    setStreaming(true)
    runThreadRef.current = sentTo
    // This page's own run is not attached to again.
    setAttachedFor(current)
    const run = ++runRef.current
    const sentKey = unsentAt
    // The message's entry in the unsent store, once it has gone unanswered.
    let entry = 0
    const forget = () => {
      if (entry) setUnsent(sentKey, entry, null)
      entry = 0
      setResendingId(0)
    }

    // One request, and the same one again each time it goes unanswered: the
    // same thread, the same text, the same id.
    const post = (attempt: number) => {
      // Whether this request's stream named its thread: before that, a
      // failure is a refusal (the person's running turns, a running turn, a
      // spend cap) and nothing ran, so the message comes back. A run that
      // named one and ended without `done` is still running on the server:
      // it is attached to again.
      let done = false
      let named = false
      let idle = ""
      // `unanswered` is why nothing says whether the message arrived: the
      // connection failed before the server confirmed anything.
      const end = (unanswered?: string) => {
        if (run !== runRef.current) return
        if (named && idle) return settleIdle(run, idle)
        if (named && done) return finishRun(run)
        if (named) return reattach(run, runThreadRef.current, 0)
        if (unanswered !== undefined && !entry) {
          // Kept outside the page from the first lost answer, with the
          // request it went out as: a chat that is left while the message
          // waits to go again still has it, and its id, on return.
          entry = addUnsent(sentKey, {
            kind: "unanswered",
            reason: unanswered,
            message,
            restored: false,
            ...(messageId && {
              request: {
                agent: to,
                thread: sentTo,
                messageId,
                images: attached,
                effort: sentEffort,
                autonomy: sentAutonomy,
                ...(sentModel && { model: sentModel }),
                ...(sentReasoning && { reasoningEffort: sentReasoning }),
                ...(sentEnvironment && { environment: sentEnvironment }),
                ...(sentExternal && { external: sentExternal }),
                ...(sentAccounts?.length && { accounts: sentAccounts }),
                ...(sentHandoffFrom && { handoffFrom: sentHandoffFrom }),
                ...(sentContext && { context: sentContext }),
                ...(sentReply && { repliesTo: sentReply }),
              },
            }),
          })
        }
        if (
          unanswered !== undefined &&
          messageId &&
          attempt < RESEND_DELAYS_MS.length
        ) {
          // The message keeps its place on the page while it goes again.
          console.warn("chat: the send went unanswered, sending it again", {
            thread: sentTo,
            attempt: attempt + 1,
            reason: unanswered,
          })
          setResendingId(entry)
          clearTimeout(resendRef.current)
          resendRef.current = setTimeout(() => {
            if (run !== runRef.current) return
            post(attempt + 1)
          }, RESEND_DELAYS_MS[attempt])
          return
        }
        // No turn showed, so the previous turn's handover (and its failed or
        // slow re-read, with its retry) is where the page was.
        update({ ...EMPTY_OVERLAY, turns: kept })
        setSettledAt(settledBefore)
        setStreaming(false)
        setStopping(false)
        setResendingId(0)
        if (unanswered !== undefined) {
          console.error("chat: the send went unanswered", {
            thread: sentTo,
            reason: unanswered,
          })
          // The message may have arrived all the same: the thread's rows
          // and the chat lists are read again.
          void client.invalidateQueries({ queryKey: ["records"] })
        }
      }

      handleRef.current = streamChat({
        agent: to,
        thread: sentTo || undefined,
        message,
        messageId,
        images: externalMode ? undefined : attached,
        effort: sentEffort,
        autonomy: sentAutonomy,
        model: sentModel,
        reasoningEffort: sentReasoning,
        environment: sentEnvironment,
        external: sentExternal,
        accounts: sentAccounts,
        handoffFrom: sentHandoffFrom,
        context: sentContext,
        repliesTo: sentReply,
        onEvent: (ev) => {
          if (run !== runRef.current) return
          if (ev.kind === "thread" && ev.thread) {
            named = true
            if (attached) releaseHeldBlobs({ images: attached })
            // Future turns inherit the stored choice, even if another
            // client changes it before the next message.
            if (sentAutonomy && !again) setReviewChange(undefined)
            if (sentModel && !again) setSessionModel(undefined)
            if (sentReasoning && !again) setSessionReasoningChange(undefined)
            if (sentHandoffFrom && !again) onHandoffDone?.()
            // The server holds the message: nothing is left to send again.
            forget()
            setAttachedFor(ev.thread)
            // The turn holds its context now; a refusal before this kept it
            // for the retry.
            if (sentContext && !again) onContextDone?.()
            if (sentReply) answeredInWords(sentReply)
          }
          // The server already held the message and its turn has settled.
          if (ev.kind === "idle") {
            idle = ev.status || "unknown"
            return
          }
          if (ev.kind === "done") done = true
          onEvent(ev, run)
        },
        onError: (err) => {
          if (run !== runRef.current) return
          if (named) {
            lastErrorRef.current = failureOf(err)
            return end()
          }
          // Only a 4xx with the server's envelope says nothing ran. A 5xx
          // can come after the user message was stored (a shutdown between
          // the thread's claim and the turn's start answers 503), and a
          // failure after the 200 came after admission: both go again.
          if (!(
            err instanceof ApiError &&
            err.status >= 400 &&
            err.status < 500
          )) {
            return end(err.message)
          }
          // The server's own refusal. What the owner needs to tell a refusal
          // from a relay failure: the status, the code and the server's words.
          console.error("chat: send refused before the turn started", {
            status: err.status,
            code: err.code,
            message: err.message,
          })
          forget()
          end()
          addUnsent(sentKey, {
            kind: "refused",
            reason: refusalWords(err),
            allowance: refusedAllowance(err, sentModel),
            message,
            restored: giveBack(message, sentEffort, attached),
          })
        },
        onDone: () => {
          // A stream that closed before a single event: the turn may have
          // started all the same.
          if (!named && !done) {
            return end("the connection closed before the server said anything")
          }
          end()
        },
      })
    }
    post(0)
  }

  // Sends a message into the turn that is running. The request is the same
  // chat send: the server stores the message at once and answers with that
  // turn's stream, which this page already reads, so the request is done
  // once it names the thread. The message waits at the bottom, marked, until
  // the page's own stream says the model was handed it.
  //
  // A refusal (an older server, a run that is no chat turn) takes the
  // message out and puts it back in the composer. An answer that was lost
  // is sent again under the same id, which cannot send it twice.
  function queueSend(message: string, attached?: string[]) {
    const thread = runThreadRef.current || current
    if (!agentId || !thread) return
    draft.set("")
    setImages([])
    const to = agentId
    const messageId = newMessageId()
    const sentContext = context?.length ? context : undefined
    const sentReply = repliesInWords ? replying?.id : undefined
    const about = (sentContext ?? []).flatMap((p) => {
      const parts = splitRecordPath(p)
      return parts ? [parts] : []
    })
    update(
      pushQueued(
        liveRef.current,
        {
          id: messageId,
          content: message,
          contextRecords: about,
          images: attached,
        },
        seqRef.current++
      )
    )
    const sentKey = unsentAt
    const post = (attempt: number) => {
      let named = false
      const lost = (reason: string) => {
        if (named || !aliveRef.current) return
        if (attempt < RESEND_DELAYS_MS.length) {
          console.warn("chat: a message sent mid-turn went unanswered", {
            thread,
            attempt: attempt + 1,
            reason,
          })
          const timer = setTimeout(() => {
            queueTimersRef.current.delete(timer)
            post(attempt + 1)
          }, RESEND_DELAYS_MS[attempt])
          queueTimersRef.current.add(timer)
          return
        }
        update(dropQueued(liveRef.current, messageId))
        addUnsent(sentKey, {
          kind: "unanswered",
          reason,
          message,
          restored: false,
          request: {
            agent: to,
            thread,
            messageId,
            images: attached,
            ...(sentContext && { context: sentContext }),
            ...(sentReply && { repliesTo: sentReply }),
          },
        })
      }
      const handle = streamChat({
        agent: to,
        thread,
        message,
        messageId,
        images: attached,
        context: sentContext,
        repliesTo: sentReply,
        onEvent: (ev) => {
          if (named || ev.kind !== "thread") return
          // The server holds the message. Its turn's stream is the one the
          // page reads already, so this one has said all it had to.
          named = true
          handle.stop()
          if (attached) releaseHeldBlobs({ images: attached })
          if (aliveRef.current && sentContext) onContextDone?.()
          if (aliveRef.current && sentReply) answeredInWords(sentReply)
        },
        onError: (err) => {
          if (named || !aliveRef.current) return
          if (
            err instanceof ApiError &&
            err.status >= 400 &&
            err.status < 500
          ) {
            console.error("chat: a message sent mid-turn was refused", {
              status: err.status,
              code: err.code,
              message: err.message,
            })
            update(dropQueued(liveRef.current, messageId))
            addUnsent(sentKey, {
              kind: "refused",
              reason: err.message,
              allowance: refusedAllowance(err),
              message,
              restored: giveBack(message, undefined, attached),
            })
            return
          }
          lost(err.message)
        },
        onDone: () =>
          lost("the connection closed before the server said anything"),
      })
    }
    post(0)
  }

  // Goes on with a thread whose last turn stopped, ran out of budget or
  // failed (Continue, Try again): the thread's `continue`, which runs a turn
  // on the stored rows and writes no message.
  function goOn() {
    const thread = current
    // A continue names no model, so an unsent choice does not open it.
    if (!thread || turnBlocked || keylessProvider) return
    // A server with no `continue` route goes on only when written to.
    if (!ownIds) return send(CONTINUE_MESSAGE)
    onSpoke?.()
    void dropReads()
    setError(null)
    setGoOnError(null)
    resultRef.current = null
    const kept = reloadFailed ? liveRef.current.turns : []
    const settledBefore = settledAt
    setSettledAt(0)
    update({ turns: kept, closed: false })
    setStreaming(true)
    runThreadRef.current = thread
    setAttachedFor(thread)
    const run = ++runRef.current
    let done = false
    let named = false
    handleRef.current = continueThread({
      thread,
      onEvent: (ev) => {
        if (run !== runRef.current) return
        if (ev.kind === "thread") named = true
        if (ev.kind === "done") done = true
        onEvent(ev, run)
      },
      onError: (err) => {
        if (run !== runRef.current) return
        lastErrorRef.current = failureOf(err)
        const refused =
          !named &&
          err instanceof ApiError &&
          err.status >= 400 &&
          err.status < 500
        // A turn is running on the thread (another window's, or this
        // request's own first copy), or the answer was lost: the thread
        // says which, and an attach reads it.
        if (!refused || err.reason === "thread_busy") {
          return reattach(run, thread, 0)
        }
        update({ ...EMPTY_OVERLAY, turns: kept })
        setSettledAt(settledBefore)
        setStreaming(false)
        setStopping(false)
        // The thread moved on since the page read it: read it again.
        void client.invalidateQueries({ queryKey: ["records"] })
        if (err.reason !== "nothing_to_continue") setGoOnError(err)
      },
      onDone: () => {
        if (run !== runRef.current) return
        if (named && done) return finishRun(run)
        reattach(run, thread, 0)
      },
    })
  }

  const loading = messages.isPending && messages.isFetching
  const empty = turns.length === 0 && !streaming && !messages.isFetching
  const description =
    typeof agent?.properties.description === "string"
      ? agent.properties.description
      : ""
  const name = agentId ? agentName(agentId) : "an agent"
  // A provider's wait counts down. A daily limit needs a single wake-up
  // at the reset so an open chat can offer Try again.
  const refusedLimit = goOnError && refusedAllowance(goOnError)
  // The thread as its last run left it: nothing works on it now.
  const settledThread =
    current && !busy && !threadRunning && !background ? threadRecord : null
  const waitsAt = settledThread ? pausedLimit(settledThread) : undefined
  const paused = waitsAt && pausedOutcome(waitsAt, name, now)
  const reset = allowanceReset(
    waitsAt?.retryAt ??
      refusedLimit?.retryAt ??
      error?.retryAt ??
      threadRecord?.properties.retryAt
  )
  const waiting =
    (threadRecord ? threadWaitLeft(threadRecord, now) : undefined) ??
    (error?.retryAfter
      ? waitLeft({ status: "error", ...error, finishedAt: error.at }, now)
      : undefined)
  // Every stored row, the ones the overlay stands in for included.
  const everyRow = useMemo(() => transcriptOrder(stored), [stored])
  // Work that goes on by itself in a run that has not started: nobody has to
  // continue it, and it can still be stopped.
  const nextRun =
    settledThread && !paused
      ? nextRunAhead(settledThread, everyRow, now)
      : undefined
  const giveUpAt = nextRun?.until
  useEffect(() => {
    const wake = [reset, giveUpAt].filter(
      (at): at is number => at !== undefined && at > now
    )
    if (waiting === undefined && wake.length === 0) return
    const delay =
      waiting === undefined
        ? Math.min(Math.min(...wake) - Date.now(), 86_400_000)
        : 1000
    const timer = setTimeout(() => setNow(Date.now()), delay)
    return () => clearTimeout(timer)
  }, [waiting, now, reset, giveUpAt])
  // The thread's last turn, when it ended before it finished. Read off the
  // stored thread, so a reload says it too, and only once nothing runs.
  const unfinished =
    settledThread && !nextRun
      ? unfinishedTurn(settledThread, name, now)
      : undefined

  // A failure the stream reported with its cause reads the same way before
  // the thread's record catches up: one place chooses the words.
  const reported =
    error?.cause && !busy && !nextRun
      ? turnOutcome(
          {
            status: "error",
            cause: error.cause,
            reason: error.message,
            retryAfter: error.retryAfter,
            ...allowanceFields(error),
            finishedAt: error.at,
            provider:
              typeof threadRecord?.properties.provider === "string"
                ? threadRecord.properties.provider
                : undefined,
          },
          name,
          now
        )
      : undefined
  // A reply the model's limit cut settles fine, so the thread says nothing:
  // its row does, and going on from it is a continue like any other.
  const cut =
    settledThread?.properties.status === "ok"
      ? (cutReplyOutcome(
          everyRow,
          typeof settledThread.properties.provider === "string"
            ? settledThread.properties.provider
            : undefined
        ) ?? (voiceActive ? undefined : unansweredOutcome(everyRow, name)))
      : undefined
  // A turn that was stopped, failed or ran out of room may have left a
  // message unread, one sent while it ran: the note says so, and that going
  // on reads it.
  const ended =
    paused ??
    (refusedLimit && !busy
      ? turnOutcome(
          { status: "error", cause: "allowance_spent", ...refusedLimit },
          name,
          now
        )
      : (unfinished ?? reported))
  const outcome =
    ended && !ended.detail && !busy && hasUnansweredMessage(everyRow)
      ? { ...ended, detail: unreadMessageNote(ended.action) }
      : (ended ?? cut)
  const isLanding = !current && turns.length === 0 && !streaming && !loading

  const keylessBanner = effectiveKeylessProvider && (
    <KeylessCallout provider={effectiveKeylessProvider} />
  )
  const handoffBanner = !current && handoffFrom && (
    <div className="flex items-center justify-between gap-2 text-[13px] text-muted-foreground">
      <span>
        Continuing from{" "}
        <Link
          to="/agents"
          search={{ thread: handoffFrom }}
          className="font-medium text-foreground hover:underline"
        >
          previous chat
        </Link>
        .
      </span>
      <Button size="sm" variant="ghost" onClick={() => onHandoffDone?.()}>
        Remove
      </Button>
    </div>
  )
  const contextBanner = context && context.length > 0 && (
    <div className="flex items-center justify-between gap-2">
      <ContextChips
        records={context.flatMap((p) => {
          const parts = splitRecordPath(p)
          return parts ? [parts] : []
        })}
        label="Asking about"
        className="max-w-none justify-start"
      />
      <Button size="sm" variant="ghost" onClick={() => onContextDone?.()}>
        Remove
      </Button>
    </div>
  )
  const replyingBanner = replying && repliesInWords && (
    <div
      className="flex items-start justify-between gap-2"
      data-slot="replying-to-question"
    >
      <p className="min-w-0 text-[13px] [overflow-wrap:anywhere]">
        <span className="text-muted-foreground">
          Answering in your own words:
        </span>{" "}
        {replying.prompt}
      </p>
      <Button size="sm" variant="ghost" onClick={() => setReplying(null)}>
        Cancel
      </Button>
    </div>
  )
  const startedFrom = refId(threadRecord?.properties.handedOffFrom) ?? ""
  // What an open chat keeps from its start, in words.
  const pinnedAccounts = Array.isArray(threadRecord?.properties.accounts)
    ? threadRecord.properties.accounts.filter((x) => typeof x === "string")
        .length
    : 0
  const pinnedEnvLabel = environmentsQuery.data?.records.find(
    (r) => r.id === pinnedEnvId
  )?.properties.label
  const settled = [
    ...(threadRecord?.properties.sandboxDisabled === true
      ? [{ label: "Environment", value: "No sandbox" }]
      : pinnedEnvId
        ? [
            {
              label: "Environment",
              value:
                typeof pinnedEnvLabel === "string" && pinnedEnvLabel
                  ? pinnedEnvLabel
                  : pinnedEnvId,
            },
          ]
        : []),
    ...(pinnedAccounts
      ? [{ label: "Accounts it may use", value: String(pinnedAccounts) }]
      : []),
  ]
  // A helper works for the chat that called it, and the chat API refuses
  // to talk to it: its page has nothing to write in.
  const helperThread = Boolean(current && agent && !chatCapable(agent))
  const composerNode = helperThread ? (
    <p className="px-3.5 py-3 text-[13px] text-muted-foreground sm:px-4 md:px-6">
      {name} works for another chat and takes no messages here. Write to the
      chat that called it.
    </p>
  ) : (
    <DraftComposer
      variant={isLanding ? "landing" : "docked"}
      draft={draft}
      focusOn={composerFocus}
      images={images}
      onImages={
        !externalMode && hasFeature(discovery.data, "agents", 24)
          ? setImages
          : undefined
      }
      onSend={() => send()}
      autonomy={review}
      onPickAutonomy={
        !externalMode && canSetAutonomy ? setReviewChange : undefined
      }
      effort={effort}
      onPickEffort={!externalMode && canSetEffort ? setEffort : undefined}
      model={sessionModel ?? (canPickModel ? keptModel : undefined)}
      models={modelOptions}
      onPickModel={
        !externalMode && canPickModel
          ? // Choosing what the chat already runs on is no change.
            (id) => setSessionModel(id === keptModel ? undefined : id)
          : undefined
      }
      modelHasDefault={!current}
      runsOn={runsOn}
      settled={settled}
      reasoningEffort={sessionReasoning}
      onPickReasoningEffort={
        !externalMode && canConfigureSession
          ? setSessionReasoningChange
          : undefined
      }
      environment={sessionEnvironment}
      environments={environmentOptions}
      onPickEnvironment={
        !externalMode && !current && canConfigureSession
          ? setSessionEnvironment
          : undefined
      }
      canDisableSandbox={canDisableSandbox}
      agentChoosesSandbox={agentChoosesSandbox}
      externalMode={externalMode}
      externalTargets={externalTargetOptions}
      externalTarget={selectedExternalTarget}
      onPickExternalTarget={
        externalMode && !current ? setExternalTarget : undefined
      }
      externalModels={externalModels}
      externalModel={externalModel}
      onPickExternalModel={
        externalMode && !current ? setExternalModel : undefined
      }
      externalModes={externalModes}
      externalSessionMode={externalSessionMode}
      onPickExternalMode={
        externalMode && !current ? setExternalSessionMode : undefined
      }
      onStop={
        streaming || nextRun || paused || callStillWorks(turns)
          ? stop
          : undefined
      }
      stopping={stopping}
      agentId={agentId}
      agents={current ? undefined : pickable}
      secondaryAgents={current ? undefined : secondaryPickable}
      onPickAgent={current ? undefined : onPickAgent}
      onCreateAgent={current ? undefined : onCreateAgent}
      onHandoff={
        !externalMode &&
        canConfigureSession &&
        current &&
        allAgents?.length &&
        onHandoffToAgent
          ? () => setHandoffOpen(true)
          : undefined
      }
      busy={busy && !canQueue}
      queues={canQueue}
      blockedReason={voiceActive ? undefined : blockedReason}
      blockedForGood={
        !busy && !resending && Boolean(moved || missingEnvironment)
      }
      disabled={!agentId || (!inVoice && Boolean(effectiveKeylessProvider))}
      voice={
        !externalMode && (voiceAvailable || voiceActive)
          ? {
              selected: inVoice,
              onSelect: (next) => {
                setVoiceChosen(next)
                if (next) return
                if (voiceActive) void stopVoice()
                // An error of the last call goes with the mode it was in.
                else setVoiceSnap(INITIAL_VOICE_SNAPSHOT)
              },
              models: voiceOptions,
              model: voiceChoice,
              onPickModel: setVoicePick,
              onStart: () => void startVoice(),
              unavailable: voiceUnavailable,
              call: voiceActive
                ? {
                    phase: voiceSnap.phase,
                    muted: voiceSnap.muted,
                    readLevel: () =>
                      voiceClientRef.current?.getSnapshot().audioLevel ?? 0,
                    onStop: () => void stopVoice(),
                    onMuteToggle: () =>
                      voiceClientRef.current?.setMuted(!voiceSnap.muted),
                    onInterrupt: () => voiceClientRef.current?.bargeIn(),
                    speech: voiceSnap.proactive
                      ? {
                          on: voiceSnap.proactiveSpeech,
                          onToggle: () =>
                            voiceClientRef.current?.setProactiveSpeech(
                              !voiceSnap.proactiveSpeech
                            ),
                        }
                      : undefined,
                  }
                : undefined,
            }
          : undefined
      }
    />
  )
  const sendFailureNotes = (
    <>
      {error && !outcome && !nextRun && (
        <Callout tone="bad">
          {name} couldn’t answer: {error.message}
        </Callout>
      )}
      {voiceActive && voiceSnap.notice && (
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          <span
            role="status"
            className="min-w-0 flex-1 [overflow-wrap:anywhere]"
          >
            {voiceSnap.notice}
          </span>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => voiceClientRef.current?.dismissNotice()}
          >
            Dismiss
          </Button>
        </div>
      )}
      {voiceSnap.phase === "error" &&
        (voiceSnap.errorReason === "quota" || isSpendCap(voiceSnap) ? (
          <Callout tone="warn" role="alert" className="flex flex-col gap-1.5">
            <AllowanceNote
              limit={voiceSnap}
              provider={voiceSnap.provider ?? voiceCap?.provider}
              agentId={agentId}
              name={name}
            />
          </Callout>
        ) : (
          voiceSnap.error && <Callout tone="bad">{voiceSnap.error}</Callout>
        ))}
      {resending && (
        <p role="status" className="text-sm text-muted-foreground">
          The server didn’t answer. Sending your message again…
        </p>
      )}
      {outcomes
        .filter((o) => o.id !== resendingId)
        .map((o) => (
          <OutcomeNote
            key={o.id}
            outcome={o}
            agentId={agentId}
            name={name}
            onDiscard={() => setUnsent(unsentAt, o.id, null)}
            onSendAgain={
              o.request ? () => send(o.message, o.request) : undefined
            }
            blocked={
              turnBlocked ??
              (effectiveKeylessProvider ? "Add an API key first" : undefined)
            }
          />
        ))}
    </>
  )

  return (
    // What is typed into a call answers no question, so the card offers its
    // choices alone meanwhile.
    <QuestionReplyContext.Provider value={voiceActive ? null : questionReply}>
      <div className="flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
        {/* The header names the chat. Who answers it, on which model and with
         * which settings, is the composer's to say. */}
        <header className="flex h-12 min-w-0 shrink-0 items-center gap-2 overflow-hidden border-b border-border/60 px-3 sm:gap-2.5 sm:px-5">
          {leading}
          <div className="min-w-0 flex-1">
            <ThreadHeading
              title={title}
              subject={threadSubject(threadRecord)}
              thread={current}
              external={headingExternal}
            />
          </div>
          <div className="flex shrink-0 items-center gap-1">
            {startedFrom && (
              <Link
                to="/agents"
                search={{ thread: startedFrom }}
                className="hidden px-1 text-xs text-muted-foreground hover:underline md:inline"
              >
                From previous chat
              </Link>
            )}
            {actions}
          </div>
        </header>

        <div className="relative flex min-h-0 flex-1 flex-col overflow-hidden">
          <div
            ref={scrollRef}
            className="min-h-0 flex-1 overflow-y-auto overscroll-contain"
          >
            {isLanding ? (
              <div
                ref={setContent}
                className="flex min-h-full w-full flex-col justify-center gap-5 px-4 py-8 sm:px-6"
              >
                {agentId ? (
                  <>
                    {description && (
                      <p className="max-w-[54ch] text-[14.5px] leading-relaxed text-muted-foreground">
                        {description}
                      </p>
                    )}
                    {keylessBanner}
                    {handoffBanner}
                    {contextBanner}
                    {replyingBanner}
                    {sendFailureNotes}
                    {composerNode}
                    {examplePrompts(agent).length > 0 && (
                      <div className="flex flex-wrap gap-2">
                        {examplePrompts(agent).map((prompt) => (
                          <button
                            key={prompt}
                            type="button"
                            disabled={voiceActive}
                            onClick={() => {
                              setVoiceChosen(false)
                              draft.set(prompt)
                              setComposerFocus((n) => n + 1)
                            }}
                            className="cursor-pointer rounded-xl border border-border bg-panel/60 px-3.5 py-2 text-left text-[13px] text-foreground/85 transition-colors hover:border-border-strong hover:bg-hover hover:text-foreground"
                          >
                            {prompt}
                          </button>
                        ))}
                      </div>
                    )}
                  </>
                ) : (
                  <p className="text-sm text-muted-foreground">
                    There is no agent to chat with yet. Add a package that ships
                    one from Providers.
                  </p>
                )}
              </div>
            ) : (
              <div
                ref={setContent}
                className="mx-auto flex w-full max-w-[720px] flex-col gap-5 px-4 pt-5 pb-6 sm:px-6"
              >
                {loading && (
                  <p className="text-sm text-muted-foreground">
                    Loading the messages…
                  </p>
                )}
                {empty && current && (
                  <p className="text-sm text-muted-foreground">
                    {voiceActive
                      ? "Say something, or type a message below."
                      : "This chat has no messages yet."}
                  </p>
                )}
                {earlierCursor && !loading && (
                  <div className="flex justify-center">
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={loadingEarlier}
                      onClick={() => void loadEarlier()}
                    >
                      {loadingEarlier && <Spinner />}
                      {loadingEarlier
                        ? "Loading earlier messages…"
                        : "Load earlier messages"}
                    </Button>
                  </div>
                )}
                <ApprovalsBelowContext.Provider value={approvalCards.below}>
                  <SandboxIdsContext.Provider value={sandboxIds}>
                    <Transcript
                      turns={turns}
                      liveKey={liveKey}
                      agentId={agentId}
                      agent={agent}
                    />
                  </SandboxIdsContext.Provider>
                </ApprovalsBelowContext.Provider>
                {waitingCount > 0 && (
                  <p
                    role="status"
                    className="max-w-[70%] self-end text-right text-[12.5px] text-muted-foreground"
                  >
                    {waitingCount === 1
                      ? `${name} reads your message at its next step. If you stop it first, the message stays here and is read when you continue.`
                      : `${name} reads your ${waitingCount} messages at its next step. If you stop it first, they stay here and are read when you continue.`}
                  </p>
                )}
                <OpenApprovals
                  ids={approvalCards.below}
                  kept={approvalCards.kept}
                />
                {background && (
                  <p role="status" className="text-sm text-muted-foreground">
                    {name} is working on this chat in the background. Its answer
                    shows here when it finishes.
                  </p>
                )}
                {nextRun && (
                  <p role="status" className="text-sm text-muted-foreground">
                    {nextRunComing(nextRun, now)}
                  </p>
                )}
                {outcome && (
                  <UnfinishedNote
                    turn={outcome}
                    agentId={agentId}
                    onContinue={goOn}
                    blocked={
                      turnBlocked ??
                      (keylessProvider ? "Add an API key first" : undefined)
                    }
                  />
                )}
                {voiceActive && (
                  <VoiceActivity
                    work={voiceSnap.work}
                    turns={turns}
                    agent={agent}
                    sandboxIds={sandboxIds}
                  />
                )}
                {goOnError && !refusedLimit && outcome && (
                  <Callout tone="bad">
                    That didn’t start.{" "}
                    {environmentMoved(goOnError.message)
                      ? MOVED
                      : `The server said: ${goOnError.message}`}
                  </Callout>
                )}
                {sendFailureNotes}
                {reloadFailed && (
                  <Callout
                    tone={reconnecting ? "neutral" : "bad"}
                    className="flex flex-wrap items-center gap-x-3 gap-y-1"
                  >
                    <span>
                      {reconnecting
                        ? "Reconnecting. Your answer is still here."
                        : reloadErrored
                          ? messages.error?.message
                          : `The conversation has not come back after ${RELOAD_WAIT_MS / 1000} seconds.`}
                    </span>
                    <Button
                      size="sm"
                      variant="outline"
                      // A read that is stuck is still "fetching": a retry replaces it.
                      disabled={messages.isFetching && !reloadSlow}
                      onClick={() =>
                        void dropReads().then(() => messages.refetch())
                      }
                    >
                      Try again
                    </Button>
                  </Callout>
                )}
              </div>
            )}
          </div>
          {!isLanding && scrolledUp && (
            <button
              type="button"
              aria-label={waitsForApproval ? undefined : "Jump to latest"}
              onClick={() => {
                const el = scrollRef.current
                if (!el) return
                stickRef.current = true
                setScrolledUp(false)
                el.scrollTo({ top: el.scrollHeight, behavior: "smooth" })
              }}
              className="absolute bottom-3 left-1/2 z-10 inline-flex -translate-x-1/2 cursor-pointer items-center gap-1.5 rounded-full border border-border-strong bg-background px-3 py-1 text-xs font-medium whitespace-nowrap text-foreground shadow-card transition-colors hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none [@media(pointer:coarse)]:min-h-9"
            >
              <ArrowDownIcon className="size-3.5" />
              <span>
                {waitsForApproval ? "Waiting for your approval" : "Latest"}
              </span>
            </button>
          )}
        </div>

        {!isLanding && (
          <footer className="shrink-0 bg-background pt-1">
            <div className="w-full">
              {current &&
                hasFeature(discovery.data, "agents", DESKTOP_STOP_REVISION) && (
                  <DesktopSessions thread={current} />
                )}
              {current &&
                !moved &&
                hasFeature(
                  discovery.data,
                  "agents",
                  CHAT_AUTONOMY_REVISION
                ) && (
                  <ChatWork
                    key={current}
                    thread={current}
                    paused={Boolean(ended)}
                    manageWorkspace={
                      hasCatalog &&
                      Boolean(threadRecord?.properties.environmentBinding) &&
                      threadRecord?.properties.status !== "running"
                    }
                    environmentId={pinnedEnvId || undefined}
                    watchesEnabled={watchesEnabled}
                  />
                )}
              {keylessBanner && (
                <div className="px-3.5 pt-2 sm:px-4 md:px-6">
                  {keylessBanner}
                </div>
              )}
              {handoffBanner && (
                <div className="px-3.5 pt-2 sm:px-4 md:px-6">
                  {handoffBanner}
                </div>
              )}
              {contextBanner && (
                <div className="px-3.5 pt-2 sm:px-4 md:px-6">
                  {contextBanner}
                </div>
              )}
              {replyingBanner && (
                <div className="px-3.5 pt-2 sm:px-4 md:px-6">
                  {replyingBanner}
                </div>
              )}
              {composerNode}
            </div>
          </footer>
        )}
      </div>
      {current && allAgents && allAgents.length > 0 && onHandoffToAgent && (
        <HandoffDialog
          open={handoffOpen}
          onOpenChange={setHandoffOpen}
          sourceThreadId={current}
          sourceTitle={title}
          currentAgentId={agentId}
          agents={allAgents}
          onConfirm={(target) => onHandoffToAgent(target, current)}
        />
      )}
      <ApprovalReview />
    </QuestionReplyContext.Provider>
  )
}
