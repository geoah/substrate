import {
  newMessageId,
  stopThread,
  streamChat,
  TurnFailedError,
  type AgentResult,
} from "@/lib/api/agents"
import { sessionRequest } from "@/lib/api/session"
import { ApiError } from "@/lib/api/types"
import { ASSISTANT_AGENT } from "@/lib/core-kinds"
import { turnOutcome } from "@/lib/turn-outcome"

/** Only local guidance is safe to send back on the owner's next attempt. */
export class InvalidPlanReply extends Error {
  readonly thread: string

  constructor(message: string, thread: string) {
    super(message)
    this.thread = thread
  }
}

function parseReply(reply: string, thread: string): unknown {
  const parts = reply.split("```")
  try {
    if (parts.length === 1) return JSON.parse(reply) as unknown
    if (parts.length === 3)
      return JSON.parse(parts[1].replace(/^json\b/i, "")) as unknown
  } catch {
    // A parse error can contain part of the reply. Keep it out of retries.
  }
  throw new InvalidPlanReply(
    "Moss didn’t return a usable reply. The reply must be a single JSON object.",
    thread
  )
}

/** Keep each turn in the same plan-only conversation. The engine blocks
 * writes and delegation even when the agent normally acts on its own. */
export async function planTurn({
  message,
  model,
  thread: priorThread,
  signal,
}: {
  message: string
  model: string
  thread?: string
  signal: AbortSignal
}) {
  const session = sessionRequest()
  session.check()
  signal.throwIfAborted()
  let cleanup: (() => void) | undefined
  const result = await new Promise<AgentResult>((resolve, reject) => {
    let thread: string | undefined
    let stopping: string | undefined
    const chat = streamChat({
      agent: ASSISTANT_AGENT,
      message,
      model,
      thread: priorThread,
      messageId: newMessageId(),
      autonomy: "plan",
      environment: "@none",
      effort: "low",
      onEvent(event) {
        if (event.kind === "thread") {
          thread = event.thread
          if (stopping) stopWhenReady(stopping)
        }
        if (event.kind === "done" && event.result) {
          if (stopping) reject(new Error(stopping))
          else resolve(event.result)
        }
      },
      onError(error) {
        if (stopping) return unconfirmed()
        if (error instanceof TurnFailedError) {
          const outcome = turnOutcome(
            { ...error, status: "error", cause: error.turnCause },
            "Moss"
          )
          if (outcome) return reject(new Error(outcome.title))
        }
        reject(error)
      },
      onDone() {
        if (stopping) return unconfirmed()
        reject(
          new Error("The connection closed before Moss finished the draft.")
        )
      },
    })
    function unconfirmed() {
      reject(
        new Error(
          "Moss may still be running and using your budget. Check the conversation in Agents."
        )
      )
    }
    // A billable turn outlives its stream. Even after unmount, wait for
    // the first event so we can stop that turn under the original sign-in.
    function stopWhenReady(reason: string) {
      if (!thread || !session.active()) return
      chat.stop()
      void stopThread(thread).then(
        () => reject(new Error(reason)),
        (error: unknown) => {
          // A 409 means the turn finished before the stop arrived.
          if (error instanceof ApiError && error.status === 409)
            reject(new Error(reason))
          else unconfirmed()
        }
      )
    }
    function stop(reason: string) {
      if (stopping) return
      stopping = reason
      clearTimeout(timer)
      timer = setTimeout(unconfirmed, 15_000)
      stopWhenReady(reason)
    }
    const cancel = () => stop("Draft canceled.")
    // Just beyond the engine's two-minute ceiling for a low-effort chat.
    let timer = setTimeout(
      () => stop("Moss took too long. Try a shorter description."),
      125_000
    )
    session.signal.addEventListener("abort", unconfirmed)
    signal.addEventListener("abort", cancel)
    cleanup = () => {
      clearTimeout(timer)
      session.signal.removeEventListener("abort", unconfirmed)
      signal.removeEventListener("abort", cancel)
      chat.stop()
    }
  }).finally(() => cleanup?.())
  session.check()
  if (
    result.status !== "ok" ||
    result.cutBy ||
    typeof result.reply !== "string" ||
    !result.reply
  ) {
    throw new Error(
      turnOutcome(result, "Moss")?.title ??
        "Moss didn’t finish the draft. Try again."
    )
  }
  if (!result.thread || (priorThread && result.thread !== priorThread)) {
    throw new Error("Moss lost the planning chat. Start over to try again.")
  }
  return {
    thread: result.thread,
    reply: parseReply(result.reply, result.thread),
  }
}
