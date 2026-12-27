import { Fragment, type ReactNode } from "react"

export const chatReviews = [
  {
    value: "default",
    label: "Default",
    hint: "Use each tool’s usual review rules",
  },
  {
    value: "plan",
    label: "Plan only",
    hint: "Read records and update the plan. No commands, delegation or external actions.",
    // An agent that always started here would never act.
    chatOnly: true,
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
    hint: "Only preapproved actions can run without asking. Required reviews still apply.",
  },
] as const

export const chatEfforts = [
  { value: "default", label: "Default", hint: "Use the agent’s usual limits" },
  { value: "low", label: "Low", hint: "Quick questions and lookups" },
  { value: "medium", label: "Medium", hint: "Research across several sources" },
  { value: "high", label: "High", hint: "Longer tasks that may cost more" },
] as const

export function ChatOptionsHelp({
  planOnly = true,
  className,
  automatic,
  sandbox,
}: {
  planOnly?: boolean
  className?: string
  automatic?: ReactNode
  sandbox?: ReactNode
}) {
  return (
    <div className={className}>
      <h4>Permissions</h4>
      <dl>
        {chatReviews
          .filter((item) => planOnly || item.value !== "plan")
          .map((item) => (
            <Fragment key={item.value}>
              <dt>{item.label}</dt>
              <dd>
                {item.value === "auto" ? (automatic ?? item.hint) : item.hint}
              </dd>
            </Fragment>
          ))}
      </dl>
      <h4>Effort</h4>
      <dl>
        {chatEfforts.map((item) => (
          <Fragment key={item.value}>
            <dt>{item.label}</dt>
            <dd>{item.hint}</dd>
          </Fragment>
        ))}
      </dl>
      <h4>Sandbox</h4>
      <p>
        Choose where the agent can work on files and run commands. A
        conversation keeps its sandbox.
      </p>
      {sandbox}
    </div>
  )
}

export function StopButton({
  onStop,
  stopping,
  disabled,
  children,
  busyIcon,
  className,
}: {
  onStop: () => void
  stopping?: boolean
  disabled?: boolean
  children: ReactNode
  busyIcon?: ReactNode
  className?: string
}) {
  return (
    <button
      type="button"
      aria-label={stopping ? "Stopping" : "Stop"}
      title={stopping ? "Stopping" : "Stop current turn"}
      className={className}
      disabled={disabled || stopping}
      onClick={onStop}
    >
      {stopping ? (busyIcon ?? children) : children}
    </button>
  )
}

/** Separate inspection from consent. Hosts supply their button, undo and busy states. */
export function ApprovalActions({
  details,
  deny,
  approve,
  disabled,
  canApprove = true,
  render,
  approveLabel = "Approve",
  denyLabel = "Deny",
}: {
  details?: () => void
  deny: () => void
  approve: () => void
  disabled?: boolean
  canApprove?: boolean
  approveLabel?: string
  denyLabel?: string
  render: (action: {
    id: "details" | "deny" | "approve"
    label: string
    disabled: boolean
    run: () => void
  }) => ReactNode
}) {
  return (
    <>
      {details &&
        render({
          id: "details",
          label: "Details",
          disabled: false,
          run: details,
        })}
      {render({
        id: "deny",
        label: denyLabel,
        disabled: !!disabled,
        run: deny,
      })}
      {render({
        id: "approve",
        label: approveLabel,
        disabled: !!disabled || !canApprove,
        run: approve,
      })}
    </>
  )
}

/** Choosing voice never opens the microphone. Only Start does. */
export function ChatMode({
  voice,
  disabled,
  unavailable,
  onSelect,
  className,
  buttonClass,
  chatIcon,
  voiceIcon,
}: {
  voice: boolean
  disabled?: boolean
  unavailable?: string
  onSelect: (voice: boolean) => void
  className?: string
  buttonClass?: (selected: boolean) => string
  chatIcon?: ReactNode
  voiceIcon?: ReactNode
}) {
  return (
    <div role="group" aria-label="Conversation mode" className={className}>
      {[false, true].map((mode) => (
        <button
          key={String(mode)}
          type="button"
          aria-pressed={mode === voice}
          // A narrow box can hide the word beside the icon.
          aria-label={mode ? "Voice" : "Chat"}
          title={
            mode ? unavailable || "Talk, and hear the answer" : "Type messages"
          }
          disabled={mode && !voice && disabled}
          onClick={() => {
            if (mode !== voice || !mode) onSelect(mode)
          }}
          className={buttonClass?.(mode === voice)}
        >
          {mode ? voiceIcon : chatIcon}
          <span>{mode ? "Voice" : "Chat"}</span>
        </button>
      ))}
    </div>
  )
}
