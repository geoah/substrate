/** Where you write to the agent: a growing text box, the agent it goes to
 * (chosen on a new chat, fixed on an existing one, since a thread keeps its
 * agent), the send button, and a stop button while a turn runs. Enter sends;
 * Shift+Enter starts a new line.
 *
 * While a turn runs on a server that takes a message meanwhile (`queues`),
 * the box stays usable and Send sits beside Stop: what is sent is read by
 * the agent at its next step. On an older server Stop takes Send's place.
 *
 * An agent with live voice adds a Chat and Voice switch. Voice changes only
 * what the box offers: the voice models, and a microphone beside Send.
 * Nothing listens until it is pressed. A message sent first starts the call
 * with the microphone off, and the live model answers it aloud. During the
 * call the switch's place says how the call goes and mutes it, Stop ends it,
 * and what is typed is sent into it.
 *
 * Typing, a running turn, Voice and a call share one layout: agent, model
 * and Advanced on the left; the switch, Stop and one main button on the
 * right. Who answers, on which model and with which settings is said here
 * and nowhere else on the page. What cannot change any more stays as plain
 * text. */

import { useEffect, useRef, useState } from "react"
import {
  chatEfforts as EFFORTS,
  ChatOptionsHelp,
  StopButton,
} from "@substrate/chat"
import type { VoicePhase } from "@substrate/client"
import {
  ArrowUpIcon,
  AudioLinesIcon,
  BellIcon,
  BellOffIcon,
  ChevronDownIcon,
  CpuIcon,
  MicIcon,
  MicOffIcon,
  PlusIcon,
  ShieldCheckIcon,
  SparklesIcon,
  SquareIcon,
  TerminalIcon,
  SlidersHorizontalIcon,
  MessageSquareIcon,
  GaugeIcon,
  InfoIcon,
} from "lucide-react"

import { useChatImages } from "./chat-images"
import { AgentMark } from "@/components/agent/agent-mark"
import { ReviewChoices } from "@/components/agent/review-choices"
import { reviewOption } from "@/components/agent/review-options"
import { Button, buttonVariants } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import {
  Popover,
  PopoverTrigger,
  PopoverContent,
  PopoverTitle,
} from "@/components/ui/popover"
import {
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from "@/components/ui/tooltip"
import { Spinner } from "@/components/ui/spinner"
import { agentName } from "@/lib/agent-chat"
import type { ChatRequest } from "@/lib/api/agents"
import type { VoiceModelOption } from "@/lib/voice-models"
import { cn } from "@/lib/utils"

const MAX_HEIGHT = 200

/** One size for every choice in the row, picked or settled, so nothing moves
 * when a chat starts and a menu becomes plain text. */
const CHOICE = cn(
  buttonVariants({ variant: "ghost", size: "sm" }),
  "min-w-0 gap-1.5 px-2"
)
const SETTLED =
  "inline-flex h-7 min-w-0 items-center gap-1.5 px-2 text-[0.8rem] font-medium [&>svg]:size-3.5 [&>svg]:shrink-0"

/** One row under Advanced. */
const SETTING = cn(
  buttonVariants({ variant: "ghost", size: "sm" }),
  "h-9 w-full justify-start gap-2 text-[13px]"
)

/** The Chat and Voice switch, and the call that stands in its place. */
const PILL =
  "inline-flex shrink-0 items-center gap-0.5 rounded-full border bg-muted/50 p-0.5"
const PILL_PART =
  "inline-flex h-7 items-center justify-center gap-1.5 rounded-full px-2.5 text-xs font-medium [@media(pointer:coarse)]:min-h-9"
const PILL_BUTTON = cn(
  PILL_PART,
  "cursor-pointer transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-default disabled:opacity-50"
)
const PILL_ON = "bg-background text-foreground shadow-sm ring-1 ring-border"
const PILL_OFF =
  "text-muted-foreground hover:bg-primary/10 hover:text-primary-text"

function ReviewMenu({
  choice,
  disabled,
  onPick,
}: {
  disabled: boolean
  choice: ChatRequest["autonomy"]
  onPick: (choice: ChatRequest["autonomy"]) => void
}) {
  // No choice is the agent's own, before it was read.
  const selected = choice && reviewOption(choice)
  const label = selected ? selected.label : "Agent’s setting"
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={`Tool review for this chat, ${label}`}
        disabled={disabled}
        className={SETTING}
      >
        <ShieldCheckIcon className="text-muted-foreground" />
        Tool review
        <span className="ml-auto max-w-32 truncate font-normal text-muted-foreground">
          {label}
        </span>
        <ChevronDownIcon className="text-muted-foreground" />
      </DropdownMenuTrigger>
      <DropdownMenuContent side="top" align="end" className="w-64">
        <ReviewChoices
          title="Tool review for this chat"
          note="Applies when you send your next message."
          value={selected?.value}
          onPick={onPick}
        />
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function EffortMenu({
  effort,
  disabled,
  onPick,
}: {
  disabled: boolean
  effort: ChatRequest["effort"]
  onPick: (value: ChatRequest["effort"]) => void
}) {
  const choice = EFFORTS.find((e) => e.value === effort) ?? EFFORTS[0]
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={`${choice.label} effort for this message`}
        disabled={disabled}
        className={SETTING}
      >
        <GaugeIcon className="text-muted-foreground" />
        Task effort
        <span className="ml-auto max-w-32 truncate font-normal text-muted-foreground">
          {choice.label}
        </span>
        <ChevronDownIcon className="text-muted-foreground" />
      </DropdownMenuTrigger>
      <DropdownMenuContent side="top" align="end" className="w-64">
        <DropdownMenuRadioGroup
          value={choice.value}
          onValueChange={(value) => {
            const next = EFFORTS.find((e) => e.value === value)
            onPick(next?.value === "default" ? undefined : next?.value)
          }}
        >
          <DropdownMenuLabel>Effort for this message</DropdownMenuLabel>
          {EFFORTS.map(({ value, label, hint }) => (
            <DropdownMenuRadioItem key={value} value={value} className="py-1.5">
              <span>
                {label}
                <span className="block text-xs text-muted-foreground">
                  {hint}
                </span>
              </span>
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

const REASONING_LEVELS = [
  { value: "default", label: "Agent default" },
  { value: "none", label: "None" },
  { value: "minimal", label: "Minimal" },
  { value: "low", label: "Low" },
  { value: "medium", label: "Medium" },
  { value: "high", label: "High" },
  { value: "xhigh", label: "Extra high" },
  { value: "max", label: "Max" },
] as const

/** The model that answers, typed or spoken: one menu for both. */
function ModelMenu({
  name,
  heading,
  label,
  value,
  options,
  onPick,
}: {
  /** What a screen reader hears before the choice. */
  name: string
  heading: string
  label: string
  value: string
  options: Array<{
    id: string
    label: string
    detail: string
    available: boolean
  }>
  onPick: (id: string) => void
}) {
  const chosen = options.find((m) => m.id === value)
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={`${name}, ${chosen?.label ?? "none"}`}
        title={chosen ? `${chosen.label}. ${chosen.detail}` : undefined}
        className={CHOICE}
      >
        <CpuIcon />
        <span className="max-w-40 truncate">{label}</span>
        <ChevronDownIcon className="text-faint" />
      </DropdownMenuTrigger>
      <DropdownMenuContent side="top" align="start" className="max-h-72 w-64">
        <DropdownMenuRadioGroup value={value} onValueChange={onPick}>
          <DropdownMenuLabel>{heading}</DropdownMenuLabel>
          {options.map((m) => (
            <DropdownMenuRadioItem
              closeOnClick
              key={m.id}
              value={m.id}
              disabled={!m.available}
              className="py-1.5"
            >
              <span className="min-w-0">
                <span className="block [overflow-wrap:anywhere]">
                  {m.label}
                </span>
                <span className="block text-xs text-muted-foreground">
                  {m.detail}
                </span>
              </span>
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function ReasoningMenu({
  value,
  disabled,
  onPick,
}: {
  disabled: boolean
  value?: string
  onPick: (value: string | undefined) => void
}) {
  const chosen =
    REASONING_LEVELS.find((l) => l.value === value) ?? REASONING_LEVELS[0]
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={`Reasoning effort for this session, ${chosen.label}`}
        disabled={disabled}
        className={SETTING}
      >
        <SparklesIcon className="text-muted-foreground" />
        Reasoning
        <span className="ml-auto max-w-32 truncate font-normal text-muted-foreground">
          {chosen.label}
        </span>
        <ChevronDownIcon className="text-muted-foreground" />
      </DropdownMenuTrigger>
      <DropdownMenuContent side="top" align="end" className="w-52">
        <DropdownMenuRadioGroup
          value={chosen.value}
          onValueChange={(next) => {
            const found = REASONING_LEVELS.find((l) => l.value === next)
            onPick(found?.value === "default" ? undefined : found?.value)
          }}
        >
          <DropdownMenuLabel>Reasoning effort</DropdownMenuLabel>
          {REASONING_LEVELS.map((level) => (
            <DropdownMenuRadioItem
              key={level.value}
              value={level.value}
              className="py-1"
            >
              {level.label}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function EnvironmentMenu({
  environment,
  environments,
  canDisableSandbox,
  agentChooses,
  disabled,
  onPick,
}: {
  disabled: boolean
  environment?: string
  environments: Array<{ id: string; label: string; detail?: string }>
  canDisableSandbox: boolean
  agentChooses: boolean
  onPick: (id: string | undefined) => void
}) {
  const chosen = environments.find((e) => e.id === environment)
  const label =
    environment === "@none"
      ? "No sandbox"
      : environment
        ? (chosen?.label ?? "Unavailable")
        : agentChooses
          ? "Agent chooses"
          : "Any granted"
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={`Environment for this session, ${label}`}
        disabled={disabled}
        className={SETTING}
      >
        <TerminalIcon className="text-muted-foreground" />
        Environment
        <span className="ml-auto max-w-32 truncate font-normal text-muted-foreground">
          {label}
        </span>
        <ChevronDownIcon className="text-muted-foreground" />
      </DropdownMenuTrigger>
      <DropdownMenuContent side="top" align="end" className="max-h-72 w-64">
        <DropdownMenuRadioGroup
          value={environment ?? "@any"}
          onValueChange={(value) =>
            onPick(
              value === "@none" && canDisableSandbox
                ? "@none"
                : environments.find((env) => env.id === value)?.id
            )
          }
        >
          <DropdownMenuLabel>Sandbox environment</DropdownMenuLabel>
          {canDisableSandbox && (
            <DropdownMenuRadioItem
              closeOnClick
              value="@none"
              className="py-1.5"
            >
              <span>
                No sandbox
                <span className="block text-xs text-muted-foreground">
                  Keep workspace tools out of this chat
                </span>
              </span>
            </DropdownMenuRadioItem>
          )}
          <DropdownMenuRadioItem closeOnClick value="@any" className="py-1.5">
            <span>
              {agentChooses ? "Agent chooses" : "Any granted"}
              <span className="block text-xs text-muted-foreground">
                {agentChooses
                  ? "It opens a granted sandbox when a request needs one"
                  : "Allow granted sandboxes that don’t require a selection"}
              </span>
            </span>
          </DropdownMenuRadioItem>
          {environments.map((env) => (
            <DropdownMenuRadioItem
              closeOnClick
              key={env.id}
              value={env.id}
              className="py-1.5"
            >
              <span className="min-w-0">
                <span className="block truncate">{env.label}</span>
                {env.detail && (
                  <span className="block text-xs [overflow-wrap:anywhere] whitespace-normal text-muted-foreground">
                    {env.detail}
                  </span>
                )}
              </span>
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** What the composer needs to offer live voice, and to run a call. */
export interface ComposerVoice {
  /** Voice is chosen over Chat. Choosing it starts nothing. */
  selected: boolean
  onSelect: (voice: boolean) => void
  models: readonly VoiceModelOption[]
  model?: VoiceModelOption
  onPickModel: (id: string) => void
  onStart: () => void
  /** Why Voice cannot be chosen now, where the reason is this message. */
  unavailable?: string
  /** The call in progress, from the moment it connects. */
  call?: {
    phase: VoicePhase
    muted: boolean
    /** The text in the box started the call and goes with it, so it cannot
     * change until the call takes it. */
    opening?: boolean
    /** Samples how loud the call is now, 0 to 1. */
    readLevel?: () => number
    onStop: () => void
    onMuteToggle: () => void
    onInterrupt: () => void
    /** Set where the agent may speak up by itself. */
    speech?: { on: boolean; onToggle: () => void }
  }
}

const LEVEL_BARS = [0.55, 1, 0.75, 0.4]

/** Four bars that move with the sound of the call, so a dead microphone
 * shows. The words beside them carry the state. */
function VoiceLevel({
  active,
  read,
}: {
  active: boolean
  read?: () => number
}) {
  const [level, setLevel] = useState(0)
  // Read through a ref: the caller's function is new on every render.
  const readRef = useRef(read)
  useEffect(() => {
    readRef.current = read
  }, [read])
  useEffect(() => {
    if (!active) return
    const tick = setInterval(() => setLevel(readRef.current?.() ?? 0), 80)
    return () => clearInterval(tick)
  }, [active])
  return (
    <span aria-hidden="true" className="inline-flex h-3.5 items-center gap-0.5">
      {LEVEL_BARS.map((weight) => (
        <span
          key={weight}
          className={cn(
            "h-full w-[3px] rounded-full transition-transform duration-100 motion-reduce:transition-none",
            active ? "bg-primary" : "bg-muted-foreground/50"
          )}
          style={{
            transform: `scaleY(${Math.max(0.2, active ? Math.min(1, level * weight * 1.4) : 0.2).toFixed(2)})`,
          }}
        />
      ))}
    </span>
  )
}

const PHASE_WORDS: Partial<Record<VoicePhase, string>> = {
  connecting: "Connecting…",
  speaking: "Speaking",
  thinking: "Thinking",
  approval: "Waiting for you",
  working: "Working",
}

function ChatMode({
  voice,
  disabled,
  unavailable,
  onSelect,
}: {
  voice: boolean
  unavailable?: string
  /** Voice cannot be chosen now; Chat always can. */
  disabled: boolean
  onSelect: (voice: boolean) => void
}) {
  return (
    <div
      role="group"
      aria-label="Conversation mode"
      title={unavailable}
      className={PILL}
    >
      {[false, true].map((mode) => {
        const selected = mode === voice
        return (
          <Tooltip key={String(mode)}>
            <TooltipTrigger
              delay={250}
              render={
                <button
                  type="button"
                  aria-pressed={selected}
                  disabled={mode && !voice && disabled}
                  onClick={() => {
                    if (!selected || !mode) onSelect(mode)
                  }}
                  className={cn(PILL_BUTTON, selected ? PILL_ON : PILL_OFF)}
                />
              }
            >
              {mode ? (
                <AudioLinesIcon className="size-3.5" />
              ) : (
                <MessageSquareIcon className="size-3.5" />
              )}
              {mode ? "Voice" : "Chat"}
            </TooltipTrigger>
            <TooltipContent>
              {mode ? "Talk or type, and hear the answer" : "Type messages"}
            </TooltipContent>
          </Tooltip>
        )
      })}
    </div>
  )
}

/** The call, where the switch was: how it goes, what would cut the agent
 * off, and the microphone. */
function CallPill({
  call,
  onStopWork,
  stopping,
}: {
  call: NonNullable<ComposerVoice["call"]>
  /** Ends the work the call asked for, not the call. */
  onStopWork?: () => void
  stopping: boolean
}) {
  return (
    <div role="group" aria-label="Voice call" className={PILL}>
      <span className={cn(PILL_PART, PILL_ON)}>
        <VoiceLevel
          active={
            call.phase === "speaking" ||
            (call.phase !== "connecting" && !call.muted)
          }
          read={call.readLevel}
        />
        <span role="status">
          {PHASE_WORDS[call.phase] ?? (call.muted ? "Muted" : "Listening")}
        </span>
      </span>
      {call.phase === "speaking" ? (
        <button
          type="button"
          onClick={call.onInterrupt}
          className={cn(PILL_BUTTON, PILL_OFF)}
        >
          Interrupt
        </button>
      ) : (
        onStopWork && (
          <button
            type="button"
            disabled={stopping}
            onClick={onStopWork}
            className={cn(PILL_BUTTON, PILL_OFF)}
          >
            {stopping ? "Stopping…" : "Stop working"}
          </button>
        )
      )}
      <button
        type="button"
        aria-label={call.muted ? "Unmute" : "Mute"}
        title={call.muted ? "Unmute the microphone" : "Mute the microphone"}
        onClick={call.onMuteToggle}
        className={cn(
          PILL_BUTTON,
          "px-2",
          call.muted
            ? "bg-bad-soft text-destructive hover:bg-destructive hover:text-destructive-foreground"
            : PILL_OFF
        )}
      >
        {call.muted ? (
          <MicOffIcon className="size-3.5" />
        ) : (
          <MicIcon className="size-3.5" />
        )}
      </button>
    </div>
  )
}

export function Composer({
  value,
  onChange,
  images = [],
  onImages,
  onSend,
  effort,
  onPickEffort,
  autonomy,
  onPickAutonomy,
  model,
  models,
  onPickModel,
  runsOn,
  modelHasDefault = true,
  reasoningEffort,
  onPickReasoningEffort,
  settled = [],
  environment,
  environments,
  onPickEnvironment,
  canDisableSandbox = false,
  agentChoosesSandbox = false,
  agentId,
  agents,
  secondaryAgents,
  onPickAgent,
  onCreateAgent,
  onHandoff,
  busy,
  blockedReason,
  blockedForGood = false,
  disabled,
  onStop,
  stopping = false,
  /** Whether a running turn accepts queued messages mid-turn. */
  queues = false,
  /** Puts the cursor in the box each time it changes to a new number: a
   * card asked for the next message. */
  focusOn = 0,
  voice,
  variant = "docked",
}: {
  value: string
  onChange: (value: string) => void
  images?: string[]
  onImages?: (images: string[]) => void
  onSend: () => void
  autonomy?: ChatRequest["autonomy"]
  onPickAutonomy?: (value: ChatRequest["autonomy"]) => void
  effort?: ChatRequest["effort"]
  onPickEffort?: (value: ChatRequest["effort"]) => void
  model?: string
  models?: Array<{
    id: string
    label: string
    providerLabel: string
    available?: boolean
  }>
  onPickModel?: (value: string | undefined) => void
  /** The model that answers where none is chosen here: the agent's own in a
   * new chat, the chat's in an open one. */
  runsOn?: string
  /** A new chat may leave the model to the agent; an open one has no way back
   * to no choice. */
  modelHasDefault?: boolean
  /** What this chat was started with and keeps, said under Advanced. */
  settled?: Array<{ label: string; value: string }>
  reasoningEffort?: string
  onPickReasoningEffort?: (value: string | undefined) => void
  environment?: string
  environments?: Array<{ id: string; label: string; detail?: string }>
  onPickEnvironment?: (value: string | undefined) => void
  canDisableSandbox?: boolean
  /** Whether the agent opens a sandbox where the person names none. */
  agentChoosesSandbox?: boolean
  agentId?: string
  /** Primary agents a new chat may go to; absent on an existing thread. */
  agents?: string[]
  /** Supporting agents offered under "Other agents" in the picker. */
  secondaryAgents?: string[]
  onPickAgent?: (agent: string) => void
  onCreateAgent?: () => void
  /** Goes on with another agent, on an open chat, whose agent is fixed. */
  onHandoff?: () => void
  /** A run is in flight. */
  busy: boolean
  /** Why a send cannot go right now, shown beside the button while the
   * text stays in the box. Nothing is sent later on its own. */
  blockedReason?: string
  /** Nothing the page waits for ends that. */
  blockedForGood?: boolean
  /** Sending cannot work at all (no agent, no key). */
  disabled?: boolean
  /** Stops the running turn, or work about to go on in a next run; set
   * while there is one. Send stays beside it unless `busy`. */
  onStop?: () => void
  /** A stop was asked for and the turn has not settled yet. */
  stopping?: boolean
  /** A turn runs and a message sent now joins it: Send stays beside Stop. */
  queues?: boolean
  /** Puts the cursor in the box each time it changes to a new number: a
   * card asked for the next message. */
  focusOn?: number
  /** Live voice, where the agent has it. */
  voice?: ComposerVoice
  /** `landing` renders a spacious centered card without outer viewport chrome. */
  variant?: "docked" | "landing"
}) {
  const ref = useRef<HTMLTextAreaElement>(null)

  useEffect(() => {
    if (focusOn > 0) ref.current?.focus()
  }, [focusOn])

  // Grows with what is written, up to a cap past which it scrolls.
  useEffect(() => {
    const el = ref.current
    if (!el) return
    el.style.height = "auto"
    el.style.height = `${Math.min(el.scrollHeight, MAX_HEIGHT)}px`
  }, [value])

  const name = agentId ? agentName(agentId) : "an agent"
  const call = voice?.call
  // Voice is chosen and no call runs: the microphone or a message starts one.
  const voiceReady = Boolean(voice?.selected) && !call
  const attachments = useChatImages(
    images,
    !disabled && !voice?.selected ? onImages : undefined
  )
  const canSend =
    !attachments.uploading &&
    // A message into a running turn needs no call.
    (!voiceReady || queues || Boolean(voice?.model)) &&
    (call ? call.phase !== "connecting" : !busy && !blockedReason) &&
    !disabled &&
    (value.trim().length > 0 || images.length > 0)

  // A call takes the chat's environment and none of the other settings, and
  // a running turn keeps what it started with. The rows stay where they are.
  const running = busy || queues
  const chatFixed = Boolean(voice?.selected) || running
  const environmentFixed = Boolean(call) || running
  const fixedNote = voice?.selected
    ? "These apply to typed chat, not to a voice call."
    : running
      ? "These can change when the reply is done."
      : undefined
  const advanced =
    onPickEnvironment ||
    settled.length > 0 ||
    onPickReasoningEffort ||
    onPickAutonomy ||
    onPickEffort ||
    call?.speech
  const customized = Boolean(
    environment ||
    (!voice?.selected &&
      (reasoningEffort || effort || (autonomy && autonomy !== "default")))
  )
  const chosenModel = models?.find((m) => m.id === model)
  // The choice itself is folded away under Advanced settings.
  const chosenEnvironment =
    onPickEnvironment && environments?.find((e) => e.id === environment)
  const settledModel = call ? voice?.model?.label : runsOn
  const canPickAgent = Boolean(
    agents &&
    onPickAgent &&
    (agents.length + (secondaryAgents?.length ?? 0) > 1 || onCreateAgent)
  )

  return (
    <div
      className={cn(
        variant === "landing"
          ? "w-full"
          : "px-3.5 pt-2 pb-[max(1rem,env(safe-area-inset-bottom))] sm:px-4 md:px-6"
      )}
    >
      <div
        className={cn(
          "@container flex flex-col gap-2 rounded-2xl border border-border-strong bg-background transition-shadow focus-within:border-ring/60 focus-within:ring-2 focus-within:ring-ring/15",
          variant === "landing"
            ? "px-4 py-3 shadow-card"
            : "px-3.5 py-2.5 shadow-[0_1px_3px_rgba(0,0,0,0.04)]"
        )}
      >
        {attachments.previews}
        <textarea
          onPaste={(e) => {
            const files = Array.from(e.clipboardData.files).filter((f) =>
              f.type.startsWith("image/")
            )
            if (onImages && !voice?.selected && files.length) {
              e.preventDefault()
              void attachments.add(files)
            }
          }}
          ref={ref}
          value={value}
          rows={variant === "landing" ? 2 : 1}
          onChange={(e) => onChange(e.target.value)}
          onKeyDown={(e) => {
            // A composition in progress (an IME) owns its own Enter.
            if (e.key !== "Enter" || e.shiftKey || e.nativeEvent.isComposing)
              return
            e.preventDefault()
            if (canSend) onSend()
          }}
          placeholder={
            !call && queues
              ? `Add to what ${name} is working on…`
              : voice?.selected
                ? `Talk to ${name}, or type a message…`
                : `Ask ${name} anything about your data…`
          }
          aria-label={`Message ${name}`}
          disabled={disabled}
          readOnly={call?.opening}
          className={cn(
            call?.opening && "text-muted-foreground",
            "resize-none bg-transparent text-base leading-relaxed outline-none placeholder:text-faint disabled:cursor-not-allowed md:text-[14.5px]",
            variant === "landing" ? "min-h-[44px]" : "min-h-[22px]"
          )}
        />
        {/* Out by a choice's own padding, so its text lines up with the box's. */}
        <div className="-ml-2 flex flex-wrap items-center gap-x-1 gap-y-2 text-xs text-muted-foreground">
          {!call && canPickAgent && agents && onPickAgent ? (
            <DropdownMenu>
              <DropdownMenuTrigger className={cn(CHOICE, "text-foreground")}>
                {agentId && <AgentMark id={agentId} size="xs" />}
                <span className="max-w-36 truncate">
                  {agentId ? agentName(agentId) : "Choose an agent"}
                </span>
                <ChevronDownIcon className="text-faint" />
              </DropdownMenuTrigger>
              <DropdownMenuContent align="start" side="top">
                {agents.map((id) => (
                  <DropdownMenuItem key={id} onClick={() => onPickAgent(id)}>
                    <AgentMark id={id} size="xs" />
                    {agentName(id)}
                  </DropdownMenuItem>
                ))}
                {secondaryAgents && secondaryAgents.length > 0 && (
                  <>
                    <DropdownMenuSeparator />
                    <DropdownMenuGroup>
                      <DropdownMenuLabel className="text-[11.5px] font-normal text-faint">
                        Other agents
                      </DropdownMenuLabel>
                      {secondaryAgents.map((id) => (
                        <DropdownMenuItem
                          key={id}
                          onClick={() => onPickAgent(id)}
                        >
                          <AgentMark id={id} size="xs" />
                          {agentName(id)}
                        </DropdownMenuItem>
                      ))}
                    </DropdownMenuGroup>
                  </>
                )}
                {onCreateAgent && (
                  <>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem onClick={onCreateAgent}>
                      <PlusIcon /> New agent…
                    </DropdownMenuItem>
                  </>
                )}
              </DropdownMenuContent>
            </DropdownMenu>
          ) : agentId && onHandoff && !call ? (
            <button
              type="button"
              aria-label={`${name}, continue with another agent`}
              title="Continue with another agent"
              className={cn(CHOICE, "text-foreground")}
              onClick={onHandoff}
            >
              <AgentMark id={agentId} size="xs" />
              <span className="max-w-36 truncate">{name}</span>
              <ChevronDownIcon className="text-faint" />
            </button>
          ) : agentId ? (
            <span className={cn(SETTLED, "text-foreground")}>
              <AgentMark id={agentId} size="xs" />
              <span className="[overflow-wrap:anywhere]">{name}</span>
            </span>
          ) : null}
          {voiceReady && voice && voice.models.length > 0 ? (
            <ModelMenu
              name="Voice model for this chat"
              heading="Voice model for this chat"
              label={voice.model?.label ?? "Voice model"}
              value={voice.model?.id ?? ""}
              options={voice.models.map((m) => ({
                id: m.id,
                label: m.label,
                detail: `${m.providerLabel}${
                  !m.available
                    ? " · not set up"
                    : m.agentDefault
                      ? " · agent’s default"
                      : ""
                }`,
                available: m.available,
              }))}
              onPick={voice.onPickModel}
            />
          ) : !call && onPickModel && models?.length && !running ? (
            <ModelMenu
              name="Model for this session"
              heading="Model for this chat"
              label={chosenModel?.label ?? runsOn ?? "Model"}
              value={chosenModel?.id ?? (modelHasDefault ? "default" : "")}
              options={[
                ...(modelHasDefault
                  ? [
                      {
                        id: "default",
                        label: "Agent default",
                        detail: "Use the agent’s configured model order",
                        available: true,
                      },
                    ]
                  : []),
                ...models.map((m) => ({
                  id: m.id,
                  label: m.label,
                  detail: `${m.providerLabel}${m.available === false ? " · no key" : ""}`,
                  available: m.available !== false,
                })),
              ]}
              onPick={(id) => onPickModel(id === "default" ? undefined : id)}
            />
          ) : (
            settledModel && (
              <span className={SETTLED}>
                <CpuIcon />
                <span className="[overflow-wrap:anywhere]">{settledModel}</span>
              </span>
            )
          )}
          {chosenEnvironment && (
            <span className={SETTLED}>
              <TerminalIcon />
              <span className="[overflow-wrap:anywhere]">
                {chosenEnvironment.label}
              </span>
            </span>
          )}
          {advanced && (
            <Popover>
              <PopoverTrigger
                render={
                  <Button
                    variant="ghost"
                    size="sm"
                    aria-label="Advanced settings"
                    title="Advanced settings"
                    className={CHOICE}
                  />
                }
              >
                <SlidersHorizontalIcon />
                <span className="hidden @[28rem]:inline">Advanced</span>
                {customized && (
                  <span
                    className="size-1.5 rounded-full bg-primary"
                    aria-label="Custom settings"
                  />
                )}
              </PopoverTrigger>
              <PopoverContent
                side="top"
                align="start"
                sideOffset={8}
                className="w-80 gap-0.5 rounded-xl p-2"
              >
                <PopoverTitle className="px-2.5 py-1.5 text-xs text-muted-foreground">
                  Advanced settings
                </PopoverTitle>
                {onPickReasoningEffort && (
                  <ReasoningMenu
                    disabled={chatFixed}
                    value={reasoningEffort}
                    onPick={onPickReasoningEffort}
                  />
                )}
                {onPickEffort && (
                  <EffortMenu
                    disabled={chatFixed}
                    effort={effort}
                    onPick={onPickEffort}
                  />
                )}
                {(onPickAutonomy || onPickEnvironment) &&
                  (onPickEffort || onPickReasoningEffort) && (
                    <div className="mx-2 my-1 border-t" />
                  )}
                {onPickAutonomy && (
                  <ReviewMenu
                    disabled={chatFixed}
                    choice={autonomy}
                    onPick={onPickAutonomy}
                  />
                )}
                {onPickEnvironment && (
                  <EnvironmentMenu
                    disabled={environmentFixed}
                    environment={environment}
                    environments={environments ?? []}
                    canDisableSandbox={canDisableSandbox}
                    agentChooses={
                      agentChoosesSandbox && Boolean(environments?.length)
                    }
                    onPick={onPickEnvironment}
                  />
                )}
                {call?.speech && (
                  <button
                    type="button"
                    aria-pressed={call.speech.on}
                    className={SETTING}
                    onClick={call.speech.onToggle}
                  >
                    {call.speech.on ? (
                      <BellIcon className="text-muted-foreground" />
                    ) : (
                      <BellOffIcon className="text-muted-foreground" />
                    )}
                    Speak background updates
                    <span className="ml-auto font-normal text-muted-foreground">
                      {call.speech.on ? "On" : "Off"}
                    </span>
                  </button>
                )}
                {settled.length > 0 && (
                  <dl
                    aria-label="Set when this chat started"
                    className="flex flex-col gap-1.5 px-2.5 py-1.5 text-[13px]"
                  >
                    {settled.map(({ label, value }) => (
                      <div key={label} className="flex justify-between gap-3">
                        <dt className="font-medium">{label}</dt>
                        <dd className="min-w-0 text-right [overflow-wrap:anywhere] text-muted-foreground">
                          {value}
                        </dd>
                      </div>
                    ))}
                  </dl>
                )}
                {fixedNote &&
                  (onPickReasoningEffort ||
                    onPickEffort ||
                    onPickAutonomy ||
                    onPickEnvironment) && (
                    <p className="px-2.5 py-1.5 text-xs text-muted-foreground">
                      {fixedNote}
                    </p>
                  )}
              </PopoverContent>
            </Popover>
          )}
          {advanced && (
            <Popover>
              <PopoverTrigger
                render={
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label="About chat options"
                  />
                }
              >
                <InfoIcon />
              </PopoverTrigger>
              <PopoverContent
                side="top"
                className="max-h-[70dvh] w-80 overflow-y-auto text-sm"
              >
                <PopoverTitle>Chat options</PopoverTitle>
                <ChatOptionsHelp className="[&_dd]:text-muted-foreground [&_dt]:mt-1.5 [&_h4]:mt-3 [&_h4]:font-semibold" />
              </PopoverContent>
            </Popover>
          )}
          <div
            className={cn(
              "ml-auto flex max-w-full flex-wrap items-center justify-end gap-1.5",
              voice && "@max-[28rem]:w-full @max-[28rem]:pl-2"
            )}
          >
            {!call && blockedReason && (
              <span role="status" className="text-muted-foreground">
                {blockedReason}
              </span>
            )}
            {call ? (
              <CallPill call={call} onStopWork={onStop} stopping={stopping} />
            ) : (
              voice && (
                <ChatMode
                  voice={voice.selected}
                  unavailable={voice.unavailable}
                  disabled={
                    !agentId ||
                    Boolean(blockedReason) ||
                    images.length > 0 ||
                    attachments.uploading ||
                    running ||
                    Boolean(voice.unavailable)
                  }
                  onSelect={(next) => {
                    voice.onSelect(next)
                    if (!next) ref.current?.focus()
                  }}
                />
              )
            )}
            <div className="ml-auto flex items-center gap-1.5">
              {attachments.picker}
              {call ? (
                <Button
                  size="icon-sm"
                  variant="destructive"
                  aria-label="Stop"
                  title="End the voice call"
                  onClick={call.onStop}
                  className="rounded-xl"
                >
                  <SquareIcon />
                </Button>
              ) : (
                onStop && (
                  <StopButton
                    onStop={onStop}
                    stopping={stopping}
                    className={cn(
                      buttonVariants({
                        size: "icon-sm",
                        variant: busy ? "default" : "outline",
                      }),
                      "rounded-xl"
                    )}
                    busyIcon={<Spinner className="size-3.5" />}
                  >
                    <SquareIcon />
                  </StopButton>
                )
              )}
              {voiceReady && voice && (
                <Button
                  size="icon-sm"
                  variant={value.trim() ? "outline" : "default"}
                  aria-label="Start"
                  title="Start talking"
                  disabled={
                    !agentId ||
                    !voice.model ||
                    Boolean(blockedReason) ||
                    running
                  }
                  onClick={voice.onStart}
                  className="rounded-xl"
                >
                  <MicIcon />
                </Button>
              )}
              {(!onStop || !busy || call) && (
                <Button
                  size="icon-sm"
                  aria-label="Send"
                  disabled={!canSend}
                  onClick={onSend}
                  className="rounded-xl"
                >
                  {!call && (busy || (blockedReason && !blockedForGood)) ? (
                    <Spinner className="size-3.5" />
                  ) : (
                    <ArrowUpIcon />
                  )}
                </Button>
              )}
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
