/** The text being typed into a chat's composer, held outside React state: a
 * keystroke draws the composer, which follows it (`useDraft`), and not the
 * conversation around it. Whoever sends or clears it reads it when they do. */

import { useSyncExternalStore } from "react"

export interface Draft {
  get: () => string
  set: (text: string) => void
  subscribe: (notify: () => void) => () => void
}

export function createDraft(text = ""): Draft {
  const listeners = new Set<() => void>()
  return {
    get: () => text,
    set: (next) => {
      if (next === text) return
      text = next
      for (const notify of [...listeners]) notify()
    },
    subscribe: (notify) => {
      listeners.add(notify)
      return () => void listeners.delete(notify)
    },
  }
}

/** The draft's text, drawn again as it changes. */
export function useDraft(draft: Draft): string {
  return useSyncExternalStore(draft.subscribe, draft.get)
}
