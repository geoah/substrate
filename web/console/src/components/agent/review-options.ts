export const REVIEW = [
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
    hint: "Allow granted actions. Required reviews still apply.",
  },
] as const

export type ReviewValue = (typeof REVIEW)[number]["value"]

/** What an agent's new chats can start with. */
export const STARTING_REVIEW = REVIEW.filter((item) => !("chatOnly" in item))

export function reviewOption(value: unknown) {
  return REVIEW.find((option) => option.value === value) ?? REVIEW[0]
}
