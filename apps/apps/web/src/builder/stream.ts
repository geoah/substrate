import { SubstrateClient, SubstrateError, failure } from "@substrate/client"

/** One line of an agent's chat stream (`substrate.AgentEvent`), as far as
 * a build reads it. Every field but `kind` rides only some kinds. */
export interface ChatEvent {
  kind:
    | "thread"
    | "delta"
    | "reasoning"
    | "toolStarted"
    | "toolFinished"
    | "compacted"
    | "truncated"
    | "idle"
    | "done"
    | "error"
    | "lagged"
    | "messageQueued"
    | "messageTaken"
    | (string & {})
  thread?: string
  text?: string
  id?: string
  tool?: string
  callable?: string
  /** How the call reads, absent from an older server. */
  line?: unknown
  args?: string
  ok?: boolean
  output?: string
  tokensBefore?: number
  covered?: number
  result?: ChatResult
  error?: string
  code?: string
  cause?: string
  retryAfter?: number
  turn?: number
  at?: number
  status?: string
}

/** The settled run a `done` event carries (`substrate.AgentResult`). */
export interface ChatResult {
  reply: string
  thread: string
  status: string
  reason?: string
  cause?: string
  retryAfter?: number
}

/** One ndjson line, or null for a blank line, a heartbeat (`{}`) or one
 * that is not an event. A number field spelled otherwise is dropped, so no
 * sentence formats it. */
export function parseChatEvent(line: string): ChatEvent | null {
  const trimmed = line.trim()
  if (!trimmed) return null
  let parsed: unknown
  try {
    parsed = JSON.parse(trimmed)
  } catch {
    return null
  }
  if (typeof parsed !== "object" || parsed === null) return null
  const obj = parsed as Record<string, unknown>
  if (typeof obj.kind !== "string") return null
  for (const key of ["tokensBefore", "covered", "turn", "retryAfter", "at"])
    if (key in obj && typeof obj[key] !== "number") delete obj[key]
  return obj as unknown as ChatEvent
}

/** Reads an ndjson body to its end, handing each event over as its line
 * completes: a line split across chunks waits for its newline, and a last
 * line with none is read at the end. */
export async function readChatStream(
  body: ReadableStream<Uint8Array>,
  onEvent: (event: ChatEvent) => void
): Promise<void> {
  const reader = body.getReader()
  const decoder = new TextDecoder()
  let buffer = ""
  for (;;) {
    const { done, value } = await reader.read()
    if (done) break
    buffer += decoder.decode(value, { stream: true })
    for (let nl = buffer.indexOf("\n"); nl >= 0; nl = buffer.indexOf("\n")) {
      const event = parseChatEvent(buffer.slice(0, nl))
      buffer = buffer.slice(nl + 1)
      if (event) onEvent(event)
    }
  }
  buffer += decoder.decode()
  const tail = parseChatEvent(buffer)
  if (tail) onEvent(tail)
}

/** The chat route's path for one agent: its id one segment, `%2F` for its
 * slashes. */
export function chatPath(agent: string): string {
  return `api/v1/substrate.reamde.dev/core/agent/${encodeURIComponent(agent)}/chat`
}

/** The path of a verb on one `llm/thread` record. */
export function threadVerbPath(thread: string, verb: string): string {
  return `api/v1/substrate.reamde.dev/llm/thread/${encodeURIComponent(thread)}/${verb}`
}

/** The answer came, but not from the server: a gateway's page, or the
 * connection failing. Whether the request took effect is unknown. */
export class TransportError extends Error {
  constructor(message: string) {
    super(message)
    this.name = "TransportError"
  }
}

/** Opens one ndjson stream: the chat route, a thread's `continue`, or an
 * attach (`events`). A refusal before the run starts throws the server's
 * envelope as a `SubstrateError`; an answer without one throws a
 * `TransportError`. Answers the body to read. */
export async function openStream(
  client: SubstrateClient,
  method: "GET" | "POST",
  path: string,
  body: unknown,
  signal: AbortSignal
): Promise<ReadableStream<Uint8Array>> {
  const headers = client.headers("application/x-ndjson")
  if (body !== undefined) headers.set("Content-Type", "application/json")
  let res: Response
  try {
    res = await fetch(client.url(path), {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      signal,
      redirect: "error",
    })
  } catch (e) {
    if (signal.aborted) throw e
    throw new TransportError(
      "Couldn't reach your substrate. Check your connection and try again."
    )
  }
  if (!res.ok) {
    if (res.status === 401) client.onUnauthorized?.()
    const err = await failure(res)
    // A status line with no envelope is a gateway's, not the server's.
    if (err.code === "http")
      throw new TransportError(
        `The request ended with HTTP ${res.status} and no answer from your substrate.`
      )
    throw err
  }
  if (!res.body) throw new TransportError("Your substrate answered no stream.")
  return res.body
}

/** Stops the chat turn running on a thread. A thread with nothing running
 * (409) is not a failure: the turn ended first. */
export async function stopThread(
  client: SubstrateClient,
  thread: string
): Promise<void> {
  await client.send("POST", threadVerbPath(thread, "stop"), { accept: [409] })
}

export { SubstrateError }
