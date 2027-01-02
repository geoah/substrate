/** Chat messages whose send started no turn, kept per conversation for the
 * page's life. The agents page remounts the conversation on every switch,
 * so a message held in the component would be gone by the time somebody
 * came back to copy it. Memory only: nothing is written to storage and
 * nothing here is ever sent. The key carries the repository, so a sign-in
 * as somebody else in the same tab never shows another repository's text. */

import { useSyncExternalStore } from "react"

import type { ChatRequest } from "@/lib/api/agents"
import type { AllowanceLimit } from "@/lib/allowance"
import { getRepository } from "@/lib/api/session"

/** How long the chat waits before each time it sends an unanswered message
 * again, under the same `messageId`. After the last one the message is kept
 * in a notice, with a button that sends it once more. */
export const RESEND_DELAYS_MS = [1_000, 3_000, 8_000]

/** A chat request as it was sent: where it went and under which id. A
 * request is sent again exactly as it was, never rebuilt from the page it
 * is shown on, which may have moved to another chat since. */
export interface SentRequest {
  agent: string
  /** The thread it continued; empty for a message that opens a chat. */
  thread: string
  messageId: string
  images?: string[]
  effort?: ChatRequest["effort"]
  autonomy?: ChatRequest["autonomy"]
  model?: string
  reasoningEffort?: string
  environment?: string
  external?: ChatRequest["external"]
  accounts?: string[]
  handoffFrom?: string
  context?: string[]
  /** The question the message answers in the person's own words. */
  repliesTo?: string
}

/** The words Continue sends to a server that has no `continue` route (below
 * revision 3 of its `agents` feature), where going on is a message. */
export const CONTINUE_MESSAGE = "Continue where you left off."

/** What a refused send's notice says for a `messageId` the server holds for
 * another message (the reason `message_id_taken`). The message is given
 * back, and the next send mints a new id. */
export const ID_TAKEN_REFUSAL =
  "another message already has the id this one was sent under. Send it again, and it goes under a new id."

/** The words a refused send's notice shows: the console's own for a refusal
 * it knows by its reason, the server's for any other. */
export function refusalWords(err: {
  reason?: string
  message: string
}): string {
  return err.reason === "message_id_taken" ? ID_TAKEN_REFUSAL : err.message
}

/** What became of one send that started no turn. */
export interface Unsent {
  id: number
  /** `refused`: the server's own 4xx refusal, so nothing ran. `unanswered`:
   * anything else (a connection failure, a gateway's answer, a 5xx) on the
   * send and on each time it was sent again, so the message may or may not
   * have arrived. */
  kind: "refused" | "unanswered"
  /** The server's words (refusalWords), or what failed. */
  reason: string
  /** Kept across chat switches so an old refusal can show a past reset. */
  allowance?: AllowanceLimit & { provider?: string }
  message: string
  /** The request an unanswered message went out as, whole: sending that
   * same request again cannot send the message twice, because the server
   * knows its `messageId`. Absent where the server takes no such id, and the
   * message can then only be copied. */
  request?: SentRequest
  /** The message was also put back into the composer. Its notice shows the
   * saved copy either way, because the composer may be cleared since. */
  restored: boolean
}

const EMPTY: Unsent[] = []
const lists = new Map<string, Unsent[]>()
const listeners = new Set<() => void>()
let seq = 0

/** The store key for a conversation: its thread, or `new:<agent>` for a new
 * chat whose thread is not known. */
export function unsentKey(thread: string, agentId?: string): string {
  const conversation = thread || (agentId ? `new:${agentId}` : "")
  return conversation ? `${getRepository() ?? ""}|${conversation}` : ""
}

function write(key: string, list: Unsent[]) {
  if (list.length) lists.set(key, list)
  else lists.delete(key)
  for (const listener of listeners) listener()
}

/** One conversation's unsent messages, oldest first. */
export function useUnsent(key: string): Unsent[] {
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
    () => lists.get(key) ?? EMPTY
  )
}

export function addUnsent(key: string, entry: Omit<Unsent, "id">): number {
  const id = ++seq
  if (key) write(key, [...(lists.get(key) ?? []), { ...entry, id }])
  return id
}

/** Replaces one entry, or drops it with null. */
export function setUnsent(
  key: string,
  id: number,
  entry: Omit<Unsent, "id"> | null
) {
  const list = lists.get(key)
  if (!list) return
  write(
    key,
    entry
      ? list.map((x) => (x.id === id ? { ...entry, id } : x))
      : list.filter((x) => x.id !== id)
  )
}

/** Keeps only the entries `keep` answers true for. */
export function keepUnsent(key: string, keep: (entry: Unsent) => boolean) {
  const list = lists.get(key)
  if (list) write(key, list.filter(keep))
}

/** Moves a new chat's entries to its thread once the thread is named. */
export function moveUnsent(from: string, to: string) {
  const list = lists.get(from)
  if (!list || from === to || !to) return
  lists.delete(from)
  write(to, [...(lists.get(to) ?? []), ...list])
}

/** Forget unsent messages when the sign-in ends. */
export function resetUnsent() {
  lists.clear()
  for (const listener of listeners) listener()
}
