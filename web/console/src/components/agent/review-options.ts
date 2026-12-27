import { chatReviews as REVIEW } from "@substrate/chat"
export { REVIEW }

export type ReviewValue = (typeof REVIEW)[number]["value"]

/** What an agent's new chats can start with. */
export const STARTING_REVIEW = REVIEW.filter((item) => !("chatOnly" in item))

export function reviewOption(value: unknown) {
  return REVIEW.find((option) => option.value === value) ?? REVIEW[0]
}
