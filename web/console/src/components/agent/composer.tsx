/** Where you write to the agent: a growing text box, the agent it goes to
 * (chosen on a new chat, fixed on an existing one, since a thread keeps its
 * agent), the send button, and a stop button while a turn runs. Enter sends;
 * Shift+Enter starts a new line.
 *
 * While a turn runs on a server that takes a message meanwhile (`queues`),
 * the box stays usable and Send sits beside Stop: what is sent is read by
 * the agent at its next step. On an older server Stop takes Send's place. */

import { useEffect, useRef } from "react"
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
  UsersIcon,
  XIcon,
} from "lucide-react"

import { AgentMark } from "@/components/agent/agent-mark"
import { Button, buttonVariants } from "@/components/ui/button"
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Spinner } from "@/components/ui/spinner"
import { agentName } from "@/lib/agent-chat"
import type { ChatRequest } from "@/lib/api/agents"
import { cn } from "@/lib/utils"

const MAX_HEIGHT = 200

const EFFORTS = [
  { value: "default", label: "Default", hint: "Use the agent’s usual limits" },
  { value: "low", label: "Low", hint: "Quick questions and lookups" },
  { value: "medium", label: "Medium", hint: "Research across several sources" },
  { value: "high", label: "High", hint: "Longer tasks that may cost more" },
] as const

const REVIEW = [
  {
    value: "default",
    label: "Default",
    hint: "Use each tool’s usual review rules",
  },
  {
    value: "ask",
    label: "Ask every time",
    hint: "Review reads and changes before they run",
  },
  {
    value: "read",
    label: "Ask before writes",
    hint: "Let the agent read without asking",
  },
  {
    value: "auto",
    label: "Auto",
    hint: "Allow granted actions. Required reviews still apply.",
  },
] as const

function ReviewMenu({
  choice,
  onPick,
}: {
  choice: ChatRequest["autonomy"]
  onPick: (choice: ChatRequest["autonomy"]) => void
}) {
  const selected = REVIEW.find((item) => item.value === choice) ?? REVIEW[0]
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        className={cn(
          buttonVariants({ variant: "ghost", size: "xs" }),
          selected.value === "default" && "text-muted-foreground"
        )}
        aria-label={`Tool review for this chat, ${selected.label}`}
        title={selected.label}
      >
        <ShieldCheckIcon />
        <span className={selected.value === "auto" ? "" : "hidden sm:inline"}>
          {selected.value === "default" ? "Review" : selected.label}
        </span>
        <ChevronDownIcon className="hidden sm:block" />
      </DropdownMenuTrigger>
      <DropdownMenuContent side="top" align="end" className="w-64">
        <DropdownMenuRadioGroup
          value={selected.value}
          onValueChange={(value) =>
            onPick(REVIEW.find((item) => item.value === value)?.value)
          }
        >
          <DropdownMenuLabel>Tool review for this chat</DropdownMenuLabel>
          {REVIEW.map(({ value, label, hint }) => (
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
        <DropdownMenuSeparator />
        <p className="px-2 py-1 text-xs text-muted-foreground">
          Applies when you send your next message.
        </p>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function EffortMenu({
  effort,
  onPick,
}: {
  effort: ChatRequest["effort"]
  onPick: (value: ChatRequest["effort"]) => void
}) {
  const choice = EFFORTS.find((e) => e.value === effort) ?? EFFORTS[0]
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={`${choice.label} effort for this message`}
        className={cn(
          buttonVariants({ variant: "ghost", size: "xs" }),
          !effort && "text-muted-foreground"
        )}
      >
        {effort ? `${choice.label} effort` : "Effort"}
        <ChevronDownIcon />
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

function ModelMenu({
  model,
  models,
  onPick,
}: {
  model?: string
  models: Array<{
    id: string
    label: string
    providerLabel: string
    billingLabel?: string
    accountLabel?: string
    unavailableReason?: string
    available?: boolean
  }>
  onPick: (id: string | undefined) => void
}) {
  const chosen = models.find((m) => m.id === model)
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={`Model for this session, ${chosen?.label ?? "Agent default"}`}
        title={chosen?.label ?? "Agent default model"}
        className={cn(
          buttonVariants({ variant: "ghost", size: "xs" }),
          !chosen && "text-muted-foreground"
        )}
      >
        <CpuIcon />
        <span className="max-w-28 truncate">{chosen?.label ?? "Model"}</span>
        <ChevronDownIcon className="hidden sm:block" />
      </DropdownMenuTrigger>
      <DropdownMenuContent side="top" align="end" className="max-h-72 w-64">
        <DropdownMenuRadioGroup
          value={chosen ? chosen.id : "default"}
          onValueChange={(value) =>
            onPick(models.find((m) => m.id === value)?.id)
          }
        >
          <DropdownMenuLabel>Model for this chat</DropdownMenuLabel>
          <DropdownMenuRadioItem value="default" className="py-1.5">
            <span>
              Agent default
              <span className="block text-xs text-muted-foreground">
                Use the agent’s configured model order
              </span>
            </span>
          </DropdownMenuRadioItem>
          {models.map((m) => (
            <DropdownMenuRadioItem
              key={m.id}
              value={m.id}
              disabled={m.available === false}
              className="py-1.5"
            >
              <span className="min-w-0">
                <span className="block truncate">{m.label}</span>
                <span className="block text-xs text-muted-foreground">
                  {m.providerLabel}
                  {m.accountLabel ? ` · ${m.accountLabel}` : ""}
                  {m.billingLabel ? ` · ${m.billingLabel}` : ""}
                  {m.available === false
                    ? ` · ${m.unavailableReason ?? "no key"}`
                    : ""}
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
  onPick,
}: {
  value?: string
  onPick: (value: string | undefined) => void
}) {
  const chosen =
    REASONING_LEVELS.find((l) => l.value === value) ?? REASONING_LEVELS[0]
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={`Reasoning effort for this session, ${chosen.label}`}
        title={`Reasoning: ${chosen.label}`}
        className={cn(
          buttonVariants({ variant: "ghost", size: "xs" }),
          !value && "text-muted-foreground"
        )}
      >
        <SparklesIcon />
        <span className={value ? "" : "hidden sm:inline"}>
          {value ? chosen.label : "Reasoning"}
        </span>
        <ChevronDownIcon className="hidden sm:block" />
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
  onPick,
}: {
  environment?: string
  environments: Array<{ id: string; label: string; detail?: string }>
  onPick: (id: string | undefined) => void
}) {
  const chosen = environments.find((e) => e.id === environment)
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={`Environment for this session, ${chosen?.label ?? "Any granted"}`}
        title={chosen?.label ?? "Sandbox environment"}
        className={cn(
          buttonVariants({ variant: "ghost", size: "xs" }),
          !chosen && "text-muted-foreground"
        )}
      >
        <TerminalIcon />
        <span className="max-w-28 truncate">
          {chosen?.label ?? "Environment"}
        </span>
        <ChevronDownIcon className="hidden sm:block" />
      </DropdownMenuTrigger>
      <DropdownMenuContent side="top" align="end" className="max-h-72 w-64">
        <DropdownMenuRadioGroup
          value={chosen ? chosen.id : "any"}
          onValueChange={(value) =>
            onPick(environments.find((e) => e.id === value)?.id)
          }
        >
          <DropdownMenuLabel>Sandbox environment</DropdownMenuLabel>
          <DropdownMenuRadioItem value="any" className="py-1.5">
            <span>
              Any granted
              <span className="block text-xs text-muted-foreground">
                Allow every sandbox granted to this agent
              </span>
            </span>
          </DropdownMenuRadioItem>
          {environments.map((env) => (
            <DropdownMenuRadioItem
              key={env.id}
              value={env.id}
              className="py-1.5"
            >
              <span className="min-w-0">
                <span className="block truncate">{env.label}</span>
                {env.detail && (
                  <span className="block truncate text-xs text-muted-foreground">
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

function AccountsMenu({
  selected,
  accounts,
  onPick,
}: {
  selected?: string[]
  accounts: Array<{ path: string; label: string; provider: string }>
  onPick: (paths: string[] | undefined) => void
}) {
  const set = new Set(selected ?? [])
  const count = set.size
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={`Accounts for this session, ${count ? `${count} selected` : "All"}`}
        title={count ? `${count} accounts selected` : "All connected accounts"}
        className={cn(
          buttonVariants({ variant: "ghost", size: "xs" }),
          count === 0 && "text-muted-foreground"
        )}
      >
        <UsersIcon />
        <span className={count ? "" : "hidden sm:inline"}>
          {count
            ? `${count} ${count === 1 ? "account" : "accounts"}`
            : "Accounts"}
        </span>
        <ChevronDownIcon className="hidden sm:block" />
      </DropdownMenuTrigger>
      <DropdownMenuContent side="top" align="end" className="max-h-72 w-64">
        <DropdownMenuGroup>
          <DropdownMenuLabel>Allowed provider accounts</DropdownMenuLabel>
          <DropdownMenuItem onClick={() => onPick(undefined)}>
            All connected accounts
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          {accounts.map((acc) => {
            const checked = set.has(acc.path)
            return (
              <DropdownMenuCheckboxItem
                key={acc.path}
                checked={checked}
                onCheckedChange={() => {
                  const nextSet = new Set(set)
                  if (checked) nextSet.delete(acc.path)
                  else nextSet.add(acc.path)
                  const list = [...nextSet]
                  onPick(list.length > 0 ? list : undefined)
                }}
              >
                <span className="min-w-0">
                  <span className="block truncate">{acc.label}</span>
                  <span className="block truncate text-xs text-muted-foreground">
                    {acc.provider}
                  </span>
                </span>
              </DropdownMenuCheckboxItem>
            )
          })}
        </DropdownMenuGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export function Composer({
  value,
  onChange,
  onSend,
  effort,
  onPickEffort,
  autonomy,
  onPickAutonomy,
  model,
  models,
  onPickModel,
  reasoningEffort,
  onPickReasoningEffort,
  environment,
  environments,
  onPickEnvironment,
  accounts,
  availableAccounts,
  onPickAccounts,
  agentId,
  agents,
  secondaryAgents,
  onPickAgent,
  onCreateAgent,
  busy,
  blockedReason,
  disabled,
  onStop,
  stopping = false,
  /** Whether a running turn accepts queued messages mid-turn. */
  queues = false,
  /** Puts the cursor in the box each time it changes to a new number: a
   * card asked for the next message. */
  focusOn = 0,
  voiceAvailable = false,
  voiceActive = false,
  voicePhase,
  voiceMuted = false,
  onVoiceToggle,
  onVoiceMuteToggle,
  onVoiceInterrupt,
  onVoiceSpeechToggle,
  voiceSpeech,
  variant = "docked",
}: {
  value: string
  onChange: (value: string) => void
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
    billingLabel?: string
    accountLabel?: string
    unavailableReason?: string
    available?: boolean
  }>
  onPickModel?: (value: string | undefined) => void
  reasoningEffort?: string
  onPickReasoningEffort?: (value: string | undefined) => void
  environment?: string
  environments?: Array<{ id: string; label: string; detail?: string }>
  onPickEnvironment?: (value: string | undefined) => void
  accounts?: string[]
  availableAccounts?: Array<{ path: string; label: string; provider: string }>
  onPickAccounts?: (paths: string[] | undefined) => void
  agentId?: string
  /** Primary agents a new chat may go to; absent on an existing thread. */
  agents?: string[]
  /** Supporting agents offered under "Other agents" in the picker. */
  secondaryAgents?: string[]
  onPickAgent?: (agent: string) => void
  onCreateAgent?: () => void
  /** A run is in flight. */
  busy: boolean
  /** Why a send cannot go right now, shown beside the button while the
   * text stays in the box. Nothing is sent later on its own. */
  blockedReason?: string
  /** Sending cannot work at all (no agent, no key). */
  disabled?: boolean
  /** Stops the running turn; set while one streams. */
  onStop?: () => void
  /** A stop was asked for and the turn has not settled yet. */
  stopping?: boolean
  /** A turn runs and a message sent now joins it: Send stays beside Stop. */
  queues?: boolean
  /** Puts the cursor in the box each time it changes to a new number: a
   * card asked for the next message. */
  focusOn?: number
  voiceAvailable?: boolean
  voiceActive?: boolean
  voicePhase?: string
  voiceMuted?: boolean
  onVoiceToggle?: () => void
  onVoiceMuteToggle?: () => void
  onVoiceInterrupt?: () => void
  onVoiceSpeechToggle?: () => void
  voiceSpeech?: boolean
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
  const canSend =
    (voiceActive ? voicePhase !== "connecting" : !busy) &&
    !blockedReason &&
    !disabled &&
    value.trim().length > 0
  const voiceStatusLabel =
    voicePhase === "connecting"
      ? "Connecting…"
      : voicePhase === "speaking"
        ? "Speaking"
        : voicePhase === "thinking"
          ? "Thinking"
          : voicePhase === "approval"
            ? "Waiting for you"
            : voicePhase === "working"
              ? "Working"
              : voiceMuted
                ? "Muted"
                : "Listening"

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
          "flex flex-col gap-2 rounded-2xl border border-border-strong bg-background transition-shadow focus-within:border-ring/60 focus-within:ring-2 focus-within:ring-ring/15",
          variant === "landing"
            ? "px-4 py-3 shadow-card"
            : "px-3.5 py-2.5 shadow-[0_1px_3px_rgba(0,0,0,0.04)]"
        )}
      >
        {voiceActive && (
          <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
            <AudioLinesIcon aria-hidden="true" className="size-4 shrink-0" />
            <span role="status">{voiceStatusLabel}</span>
            {voiceMuted && voiceStatusLabel !== "Muted" && (
              <span>Mic muted</span>
            )}
            {voicePhase === "speaking" && onVoiceInterrupt && (
              <Button
                size="sm"
                variant="outline"
                className="ml-auto"
                onClick={onVoiceInterrupt}
              >
                Interrupt
              </Button>
            )}
          </div>
        )}
        <textarea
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
            voiceActive
              ? "Speak or type a note…"
              : queues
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
        <div className="flex flex-wrap items-center gap-2 text-xs text-faint">
          {!voiceActive && canPickAgent && agents && onPickAgent ? (
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <button
                    type="button"
                    className="inline-flex cursor-pointer items-center gap-1.5 rounded-md border border-border-strong px-2 py-0.5 text-[12.5px] text-foreground hover:bg-hover"
                  />
                }
              >
                {agentId && <AgentMark id={agentId} size="xs" />}
                {agentId ? agentName(agentId) : "Choose an agent"}
                <ChevronDownIcon className="size-3.5 text-faint" />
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
          ) : (variant === "docked" || voiceActive) && agentId ? (
            <span className="inline-flex min-w-0 items-center gap-1.5 [overflow-wrap:anywhere]">
              <AgentMark id={agentId} size="xs" />
              {agentName(agentId)}
            </span>
          ) : null}
          <span className="flex-1" />
          {onPickModel &&
            models &&
            models.length > 0 &&
            !voiceActive &&
            !busy &&
            !queues && (
              <ModelMenu model={model} models={models} onPick={onPickModel} />
            )}
          {onPickReasoningEffort && !voiceActive && !busy && !queues && (
            <ReasoningMenu
              value={reasoningEffort}
              onPick={onPickReasoningEffort}
            />
          )}
          {onPickEnvironment &&
            environments &&
            environments.length > 0 &&
            !voiceActive &&
            !busy &&
            !queues && (
              <EnvironmentMenu
                environment={environment}
                environments={environments}
                onPick={onPickEnvironment}
              />
            )}
          {onPickAccounts &&
            availableAccounts &&
            availableAccounts.length > 0 &&
            !voiceActive &&
            !busy &&
            !queues && (
              <AccountsMenu
                selected={accounts}
                accounts={availableAccounts}
                onPick={onPickAccounts}
              />
            )}
          {onPickAutonomy && !voiceActive && !busy && !queues && (
            <ReviewMenu choice={autonomy} onPick={onPickAutonomy} />
          )}
          {onPickEffort && !voiceActive && !busy && !queues && (
            <EffortMenu effort={effort} onPick={onPickEffort} />
          )}
          {voiceActive ? (
            onVoiceSpeechToggle && (
              <Button
                size="icon-sm"
                variant={voiceSpeech ? "outline" : "ghost"}
                aria-pressed={Boolean(voiceSpeech)}
                aria-label="Speak background updates during this session"
                title={
                  voiceSpeech
                    ? "Silence background updates"
                    : "Speak background updates during this session"
                }
                onClick={onVoiceSpeechToggle}
              >
                {voiceSpeech ? <BellIcon /> : <BellOffIcon />}
              </Button>
            )
          ) : blockedReason ? (
            <span role="status" className="text-muted-foreground">
              {blockedReason}
            </span>
          ) : queues ? (
            <span className="hidden sm:inline">
              {name} reads a message you send now at its next step
            </span>
          ) : null}
          {voiceActive && onVoiceMuteToggle && (
            <Button
              size="icon-sm"
              variant={voiceMuted ? "destructive" : "outline"}
              aria-label={voiceMuted ? "Unmute" : "Mute"}
              onClick={onVoiceMuteToggle}
            >
              {voiceMuted ? <MicOffIcon /> : <MicIcon />}
            </Button>
          )}
          {voiceActive && onVoiceToggle && (
            <Button
              size="icon-sm"
              variant="destructive"
              aria-label="End live voice"
              onClick={onVoiceToggle}
            >
              <XIcon />
            </Button>
          )}
          {!voiceActive && voiceAvailable && onVoiceToggle && (
            <Button
              size="icon-sm"
              variant="ghost"
              aria-label="Start live voice"
              disabled={!agentId || Boolean(blockedReason)}
              onClick={onVoiceToggle}
            >
              <AudioLinesIcon />
            </Button>
          )}
          {onStop && (
            <Button
              size="icon-sm"
              variant={queues ? "outline" : "default"}
              aria-label={stopping ? "Stopping" : "Stop"}
              disabled={stopping}
              onClick={onStop}
              className="rounded-xl"
            >
              {stopping ? <Spinner className="size-3.5" /> : <SquareIcon />}
            </Button>
          )}
          {(!onStop || queues || voiceActive) && (
            <Button
              size="icon-sm"
              aria-label="Send"
              disabled={!canSend}
              onClick={onSend}
              className="rounded-xl"
            >
              {(!voiceActive && busy) || blockedReason ? (
                <Spinner className="size-3.5" />
              ) : (
                <ArrowUpIcon />
              )}
            </Button>
          )}
        </div>
      </div>
    </div>
  )
}
