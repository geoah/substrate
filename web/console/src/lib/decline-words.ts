/** What a person has typed to say with a declined call, by approval. The card
 * and the page that shows its change offer the same field, and either may go
 * away before the words are sent, so they are held here until they are. */

import { useSyncExternalStore } from "react"

/** The longest `reason` that llm/approval takes, in characters. */
export const DECLINE_WORDS_MAX = 2000

const typed = new Map<string, string>()
const listeners = new Set<() => void>()

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function setDeclineWords(approval: string, words: string) {
  if (words) typed.set(approval, words)
  else typed.delete(approval)
  for (const listener of listeners) listener()
}

export function useDeclineWords(approval: string): string {
  return useSyncExternalStore(subscribe, () => typed.get(approval) ?? "")
}
