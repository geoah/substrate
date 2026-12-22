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

/** What a new chat can start with. Planning alone is one chat's choice: an
 * agent that always started there would never act. */
export const STARTING_REVIEW = REVIEW.filter((item) => item.value !== "plan")

export function reviewOption(value: unknown) {
  return REVIEW.find((option) => option.value === value) ?? REVIEW[0]
}
