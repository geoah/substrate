/** Where you write to the agent: a growing text box, the agent it goes to
 * (chosen on a new chat, fixed on an existing one, since a thread keeps its
 * agent), the send button, and a stop button while a turn runs. Enter sends;
 * Shift+Enter starts a new line.
 *
 * While a turn runs on a server that takes a message meanwhile (`queues`),
 * the box stays usable and Send sits beside Stop: what is sent is read by
 * the agent at its next step. On an older server Stop takes Send's place.
 *
 * An agent with live voice adds a Chat and Voice switch. In Voice a line that
 * says how the call goes takes the place of the text box, and the microphone
 * takes the place of Send. It starts the call and ends it. Nothing listens
 * until it is pressed, and nothing is typed into a call.
 *
 * Typing, a running turn, Voice and a call share one layout: the switch first,
 * then agent, model and Advanced, and one main button last. The switch and the
 * main button never move, whatever else changes. Who answers, on which model
 * and with which settings is said here and nowhere else on the page. What
 * cannot change now is dimmed, and what never can is plain text. */

import { useEffect, useRef, useState } from "react"
import {
  chatEfforts as EFFORTS,
  ChatOptionsHelp,
  ChatMode,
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
  XIcon,
  MessageSquareIcon,
  GaugeIcon,
  InfoIcon,
} from "lucide-react"

import { ComposerFrame } from "./chat-surface"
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

/** The Chat and Voice switch. A narrow box has room for its icons alone. */
const PILL =
  "inline-flex shrink-0 items-center gap-0.5 rounded-full border bg-muted/50 p-0.5"
const PILL_BUTTON =
  "inline-flex h-7 cursor-pointer items-center justify-center gap-1.5 rounded-full px-2.5 text-xs font-medium transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-default disabled:opacity-50 @max-[40rem]:[&>span]:hidden [@media(pointer:coarse)]:min-h-10 [@media(pointer:coarse)]:min-w-10"
/** Every button at the end of the row. */
const ACTION = "rounded-xl [@media(pointer:coarse)]:size-10"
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
  disabled,
  onPick,
}: {
  disabled?: boolean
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
        disabled={disabled}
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

function callWords(name: string, call: NonNullable<ComposerVoice["call"]>) {
  switch (call.phase) {
    case "connecting":
      return ["Connecting…", "Allow the microphone if asked."]
    case "speaking":
      return [`${name} is speaking`, "Speak to interrupt."]
    case "thinking":
      return [`${name} is thinking`]
    case "approval":
      return [`${name} needs a decision`, "Aloud or on its card."]
    case "working":
      return [`${name} is working`]
    default:
      return call.muted ? ["Muted"] : [`${name} is listening`]
  }
}

/** What Voice is doing, in the place of the text box and as tall as one. */
function VoiceLine({
  name,
  call,
  hold,
  className,
}: {
  name: string
  call?: ComposerVoice["call"]
  /** Why no call can start now. */
  hold?: string
  className?: string
}) {
  const [state, detail] = call
    ? callWords(name, call)
    : [`Talk to ${name}`, hold ?? "Press the microphone to start."]
  return (
    <div
      role="group"
      aria-label="Voice call"
      className={cn(
        "flex min-w-0 items-start gap-2.5 text-base leading-relaxed md:text-[14.5px]",
        className
      )}
    >
      <span className="flex h-[1lh] shrink-0 items-center">
        {call && !(call.muted && call.phase === "listening") ? (
          <VoiceLevel
            active={
              call.phase === "speaking" ||
              (call.phase !== "connecting" && !call.muted)
            }
            read={call.readLevel}
          />
        ) : (
          <MicOffIcon
            className={cn(
              "size-4 text-muted-foreground",
              call && "text-destructive"
            )}
          />
        )}
      </span>
      <span role="status" className="flex min-w-0 gap-2">
        <span className="shrink-0 font-medium">{state}</span>
        {detail && (
          <span
            title={detail}
            className="min-w-0 truncate text-muted-foreground"
          >
            {detail}
          </span>
        )}
      </span>
    </div>
  )
}

/** The buttons of Voice, where Chat has its own. The first stops what the
 * agent says, or the work the call asked for, but never the call. */
function VoiceActions({
  voice,
  onStopWork,
  stopping,
  hold,
}: {
  voice: ComposerVoice
  onStopWork?: () => void
  stopping: boolean
  hold: boolean
}) {
  const { call, onStart } = voice
  const speaking = call?.phase === "speaking"
  const stopsWork = !speaking && onStopWork
  const cut = stopsWork
    ? stopping
      ? "Stopping…"
      : "Stop working"
    : "Interrupt"
  const connecting = call?.phase === "connecting"
  const main = !call ? "Start talking" : connecting ? "Cancel" : "End voice"
  return (
    <>
      {call && (
        <>
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label={cut}
            title={cut}
            disabled={!speaking && (!stopsWork || stopping)}
            onClick={stopsWork || call.onInterrupt}
            className={ACTION}
          >
            <SquareIcon className="fill-current" />
          </Button>
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label="Mute"
            aria-pressed={call.muted}
            title={call.muted ? "Unmute the microphone" : "Mute the microphone"}
            disabled={connecting}
            onClick={call.onMuteToggle}
            className={cn(ACTION, call.muted && "text-destructive")}
          >
            {call.muted ? <MicOffIcon /> : <MicIcon />}
          </Button>
        </>
      )}
      <Button
        size="icon-sm"
        variant={call ? "destructive" : "default"}
        aria-label={main}
        title={main}
        disabled={!call && hold}
        onClick={call ? call.onStop : onStart}
        className={ACTION}
      >
        {call ? <XIcon /> : <MicIcon />}
      </Button>
    </>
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
  externalMode = false,
  externalTargets,
  externalTarget,
  onPickExternalTarget,
  externalModels,
  externalModel,
  onPickExternalModel,
  externalModes,
  externalSessionMode,
  onPickExternalMode,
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
  /** When true, render external target/model/mode pickers and hide native controls. */
  externalMode?: boolean
  externalTargets?: Array<{ id: string; label: string; detail?: string }>
  externalTarget?: string
  onPickExternalTarget?: (value: string | undefined) => void
  externalModels?: Array<{
    id: string
    label: string
    providerLabel: string
    available?: boolean
  }>
  externalModel?: string
  onPickExternalModel?: (value: string | undefined) => void
  externalModes?: Array<{ id: string; label: string }>
  externalSessionMode?: string
  onPickExternalMode?: (value: string | undefined) => void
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
  }, [value, voice?.selected])

  const name = agentId ? agentName(agentId) : "an agent"
  const spoken = voice?.selected ? voice : undefined
  const call = spoken?.call
  // The box is back a render after Chat was chosen.
  const typesNext = useRef(false)
  useEffect(() => {
    if (spoken || !typesNext.current) return
    typesNext.current = false
    ref.current?.focus()
  }, [spoken])
  const attachments = useChatImages(
    images,
    !disabled && !spoken ? onImages : undefined
  )
  const canSend =
    !attachments.uploading &&
    !busy &&
    !blockedReason &&
    !disabled &&
    (value.trim().length > 0 || images.length > 0)

  // A running turn keeps what it started with. The rows stay where they are.
  const running = busy || queues
  const voiceHold = !agentId
    ? "Choose an agent first."
    : running
      ? `${name} is still working.`
      : (blockedReason ??
        (voice?.model ? undefined : "No voice model is set up."))
  // A call takes the chat's environment and none of the other settings.
  const typed = !spoken
  const advanced =
    !externalMode &&
    (onPickEnvironment ||
      (typed &&
        (settled.length > 0 ||
          onPickReasoningEffort ||
          onPickAutonomy ||
          onPickEffort)))
  const customized = Boolean(
    environment ||
    (typed &&
      (reasoningEffort || effort || (autonomy && autonomy !== "default")))
  )
  const chosenModel = models?.find((m) => m.id === model)
  // The choice itself is folded away under Advanced settings.
  const chosenEnvironment =
    onPickEnvironment && environments?.find((e) => e.id === environment)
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
      <ComposerFrame variant={variant}>
        {typed && attachments.previews}
        {spoken ? (
          <VoiceLine
            name={name}
            call={call}
            hold={voiceHold}
            className={variant === "landing" ? "min-h-[2lh]" : "min-h-[1lh]"}
          />
        ) : (
          <textarea
            onPaste={attachments.onPaste}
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
              queues
                ? `Add to what ${name} is working on…`
                : `Ask ${name} anything about your data…`
            }
            aria-label={`Message ${name}`}
            disabled={disabled}
            className={cn(
              "resize-none bg-transparent text-base leading-relaxed outline-none placeholder:text-faint disabled:cursor-not-allowed md:text-[14.5px]",
              variant === "landing" ? "min-h-[44px]" : "min-h-[22px]"
            )}
          />
        )}
        {typed && blockedReason && (
          <span role="status" className="text-xs text-muted-foreground">
            {blockedReason}
          </span>
        )}
        {/* The ends of the row hold their places. Where the choices do not fit
         * between them, they have a row of their own above. */}
        <div className="flex flex-wrap items-center gap-x-1 gap-y-1.5 text-xs text-muted-foreground">
          {voice && (
            <ChatMode
              className={cn(PILL, "-ml-1")}
              buttonClass={(selected) =>
                cn(PILL_BUTTON, selected ? PILL_ON : PILL_OFF)
              }
              chatIcon={<MessageSquareIcon className="size-3.5" />}
              voiceIcon={<AudioLinesIcon className="size-3.5" />}
              voice={voice.selected}
              unavailable={voice.unavailable}
              disabled={Boolean(voice.unavailable)}
              onSelect={(next) => {
                typesNext.current = !next
                voice.onSelect(next)
                if (!next) ref.current?.focus()
              }}
            />
          )}
          <div
            className={cn(
              "flex min-w-0 flex-1 flex-wrap items-center gap-x-1",
              // Out by a choice's own padding, so its text lines up.
              voice
                ? "@max-[34rem]:order-first @max-[34rem]:-ml-2 @max-[34rem]:basis-full"
                : "-ml-2"
            )}
          >
            {canPickAgent && agents && onPickAgent ? (
              <DropdownMenu>
                <DropdownMenuTrigger
                  disabled={Boolean(call)}
                  className={cn(CHOICE, "text-foreground")}
                >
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
            ) : agentId && onHandoff ? (
              <button
                type="button"
                aria-label={`${name}, continue with another agent`}
                title="Continue with another agent"
                disabled={Boolean(call)}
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
            {spoken && spoken.models.length > 0 ? (
              <ModelMenu
                disabled={Boolean(call)}
                name="Voice model for this chat"
                heading="Voice model for this chat"
                label={spoken.model?.label ?? "Voice model"}
                value={spoken.model?.id ?? ""}
                options={spoken.models.map((m) => ({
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
                onPick={spoken.onPickModel}
              />
            ) : externalMode ? (
              <>
                {onPickExternalTarget && externalTargets && (
                  <DropdownMenu>
                    <DropdownMenuTrigger
                      aria-label={`Target, ${externalTargets.find((t) => t.id === externalTarget)?.label ?? "Choose target"}`}
                      disabled={running}
                      className={CHOICE}
                    >
                      <TerminalIcon />
                      <span className="max-w-44 truncate">
                        {externalTargets.find((t) => t.id === externalTarget)
                          ?.label ?? "Choose target"}
                      </span>
                      <ChevronDownIcon className="text-faint" />
                    </DropdownMenuTrigger>
                    <DropdownMenuContent
                      side="top"
                      align="start"
                      className="max-h-72 w-64"
                    >
                      <DropdownMenuRadioGroup
                        value={externalTarget ?? ""}
                        onValueChange={(id) =>
                          onPickExternalTarget(
                            externalTargets.find((t) => t.id === id)?.id
                          )
                        }
                      >
                        <DropdownMenuLabel>Target workspace</DropdownMenuLabel>
                        {externalTargets.map((t) => (
                          <DropdownMenuRadioItem
                            closeOnClick
                            key={t.id}
                            value={t.id}
                            className="py-1.5"
                          >
                            <span className="min-w-0">
                              <span className="block truncate">{t.label}</span>
                              {t.detail && (
                                <span className="block text-xs text-muted-foreground">
                                  {t.detail}
                                </span>
                              )}
                            </span>
                          </DropdownMenuRadioItem>
                        ))}
                      </DropdownMenuRadioGroup>
                    </DropdownMenuContent>
                  </DropdownMenu>
                )}
                {onPickExternalModel && externalModels?.length ? (
                  <ModelMenu
                    disabled={running}
                    name="Model for this session"
                    heading="Model for this chat"
                    label={
                      externalModels.find((m) => m.id === externalModel)
                        ?.label ?? "Default model"
                    }
                    value={externalModel ?? "default"}
                    options={[
                      {
                        id: "default",
                        label: "Harness default",
                        detail: "Use the target or bridge default model",
                        available: true,
                      },
                      ...externalModels.map((m) => ({
                        id: m.id,
                        label: m.label,
                        detail: m.providerLabel,
                        available: m.available !== false,
                      })),
                    ]}
                    onPick={(id) =>
                      onPickExternalModel(id === "default" ? undefined : id)
                    }
                  />
                ) : null}
                {onPickExternalMode && externalModes?.length ? (
                  <DropdownMenu>
                    <DropdownMenuTrigger
                      aria-label={`Mode, ${externalModes.find((m) => m.id === externalSessionMode)?.label ?? "Default mode"}`}
                      disabled={running}
                      className={CHOICE}
                    >
                      <SlidersHorizontalIcon />
                      <span className="max-w-36 truncate">
                        {externalModes.find((m) => m.id === externalSessionMode)
                          ?.label ?? "Default mode"}
                      </span>
                      <ChevronDownIcon className="text-faint" />
                    </DropdownMenuTrigger>
                    <DropdownMenuContent
                      side="top"
                      align="start"
                      className="max-h-72 w-56"
                    >
                      <DropdownMenuRadioGroup
                        value={externalSessionMode ?? "default"}
                        onValueChange={(id) =>
                          onPickExternalMode(
                            id === "default"
                              ? undefined
                              : externalModes.find((m) => m.id === id)?.id
                          )
                        }
                      >
                        <DropdownMenuLabel>Session mode</DropdownMenuLabel>
                        <DropdownMenuRadioItem closeOnClick value="default">
                          Default mode
                        </DropdownMenuRadioItem>
                        {externalModes.map((m) => (
                          <DropdownMenuRadioItem
                            closeOnClick
                            key={m.id}
                            value={m.id}
                          >
                            {m.label}
                          </DropdownMenuRadioItem>
                        ))}
                      </DropdownMenuRadioGroup>
                    </DropdownMenuContent>
                  </DropdownMenu>
                ) : null}
              </>
            ) : typed && onPickModel && models?.length ? (
              <ModelMenu
                disabled={running}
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
              typed &&
              runsOn && (
                <span className={SETTLED}>
                  <CpuIcon />
                  <span className="[overflow-wrap:anywhere]">{runsOn}</span>
                </span>
              )
            )}
            {!externalMode && chosenEnvironment && (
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
                  {typed && onPickReasoningEffort && (
                    <ReasoningMenu
                      disabled={running}
                      value={reasoningEffort}
                      onPick={onPickReasoningEffort}
                    />
                  )}
                  {typed && onPickEffort && (
                    <EffortMenu
                      disabled={running}
                      effort={effort}
                      onPick={onPickEffort}
                    />
                  )}
                  {typed &&
                    (onPickAutonomy || onPickEnvironment) &&
                    (onPickEffort || onPickReasoningEffort) && (
                      <div className="mx-2 my-1 border-t" />
                    )}
                  {typed && onPickAutonomy && (
                    <ReviewMenu
                      disabled={running}
                      choice={autonomy}
                      onPick={onPickAutonomy}
                    />
                  )}
                  {onPickEnvironment && (
                    <EnvironmentMenu
                      disabled={Boolean(call) || running}
                      environment={environment}
                      environments={environments ?? []}
                      canDisableSandbox={canDisableSandbox}
                      agentChooses={
                        agentChoosesSandbox && Boolean(environments?.length)
                      }
                      onPick={onPickEnvironment}
                    />
                  )}
                  {typed && settled.length > 0 && (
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
                  {typed &&
                    running &&
                    (onPickReasoningEffort ||
                      onPickEffort ||
                      onPickAutonomy ||
                      onPickEnvironment) && (
                      <p className="px-2.5 py-1.5 text-xs text-muted-foreground">
                        These can change when the reply is done.
                      </p>
                    )}
                </PopoverContent>
              </Popover>
            )}
            {typed && advanced && (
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
            {call?.speech && (
              <button
                type="button"
                aria-pressed={call.speech.on}
                title="Speak up about background work"
                className={cn(CHOICE, call.speech.on && "text-primary-text")}
                onClick={call.speech.onToggle}
              >
                {call.speech.on ? <BellIcon /> : <BellOffIcon />}
                Spoken updates
              </button>
            )}
          </div>
          <div className="ml-auto flex shrink-0 items-center gap-1">
            {spoken ? (
              <VoiceActions
                voice={spoken}
                onStopWork={onStop}
                stopping={stopping}
                hold={Boolean(voiceHold)}
              />
            ) : (
              <>
                {onStop && !busy && (
                  <StopButton
                    onStop={onStop}
                    stopping={stopping}
                    className={cn(
                      buttonVariants({ size: "icon-sm", variant: "outline" }),
                      ACTION
                    )}
                    busyIcon={<Spinner className="size-3.5" />}
                  >
                    <SquareIcon />
                  </StopButton>
                )}
                {attachments.picker}
                {onStop && busy ? (
                  <StopButton
                    onStop={onStop}
                    stopping={stopping}
                    className={cn(
                      buttonVariants({ size: "icon-sm", variant: "default" }),
                      ACTION
                    )}
                    busyIcon={<Spinner className="size-3.5" />}
                  >
                    <SquareIcon />
                  </StopButton>
                ) : (
                  <Button
                    size="icon-sm"
                    aria-label="Send"
                    disabled={!canSend}
                    onClick={onSend}
                    className={ACTION}
                  >
                    {busy || (blockedReason && !blockedForGood) ? (
                      <Spinner className="size-3.5" />
                    ) : (
                      <ArrowUpIcon />
                    )}
                  </Button>
                )}
              </>
            )}
          </div>
        </div>
      </ComposerFrame>
    </div>
  )
}
