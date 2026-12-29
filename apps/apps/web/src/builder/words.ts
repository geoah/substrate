import { toolLine, type ToolLineCall, type ToolLineForm } from "@substrate/chat"
import { SubstrateError } from "@substrate/client"
import { TransportError } from "./stream"

// The draft of an app's program, which the builder's edit calls change.
const DRAFT_KIND = "~/apps/draft"

function parseArgs(args: string | undefined): Record<string, unknown> {
  if (!args) return {}
  try {
    const v = JSON.parse(args) as unknown
    return v && typeof v === "object" ? (v as Record<string, unknown>) : {}
  } catch {
    return {}
  }
}

/** How many replacements an `edit` call carries: its `edits` is a list, or
 * the same list as a JSON string. */
function editCount(edits: unknown): number {
  let list = edits
  if (typeof list === "string") {
    try {
      list = JSON.parse(list)
    } catch {
      return 0
    }
  }
  return Array.isArray(list) ? list.length : 0
}

/** One tool call as a line of the chat: the server's line for it, or the chat
 * package's where the server sent none. A call on the app's draft says "the
 * program", since the owner never sees the draft's record. */
export function toolWords(call: ToolLineCall, form: ToolLineForm): string {
  const args = parseArgs(call.arguments)
  if (!isEdit(call.callable ?? call.name) || args.kind !== DRAFT_KIND)
    return toolLine(call)[form]
  if (args.op === "view") return READ_PROGRAM[form]
  const n = editCount(args.edits)
  const count = n > 0 ? `: ${n} ${n === 1 ? "edit" : "edits"}` : ""
  return CHANGE_PROGRAM[form] + count
}

const READ_PROGRAM: Record<ToolLineForm, string> = {
  action: "Read the program",
  doing: "Reading the program",
  done: "Read the program",
}

const CHANGE_PROGRAM: Record<ToolLineForm, string> = {
  action: "Change the program",
  doing: "Changing the program",
  done: "Changed the program",
}

/** Whether a call's callable, or its name, is the engine's `edit`. */
export function isEdit(tool: string | undefined): boolean {
  return tool === "edit" || Boolean(tool?.endsWith("/edit"))
}

/** Words for a run that did not finish, by the cause its thread settled
 * with: what happened, and what the owner can do. */
export function causeWords(
  cause: string | undefined,
  status: string | undefined,
  retryAfter?: number
): string {
  const wait = retryAfter
    ? ` Try again in ${retryAfter} seconds.`
    : " Try again in a moment."
  switch (cause) {
    case "provider_key_refused":
      return "The AI provider refused its key. Check the key on your substrate's Providers page."
    case "provider_rate_limited":
      return `The AI provider is limiting requests.${wait}`
    case "provider_billing":
      return "The AI provider's account is out of credit or over its quota."
    case "provider_overloaded":
      return `The AI provider is overloaded.${wait}`
    case "provider_unavailable":
      return `The AI provider could not be reached.${wait}`
    case "provider_rejected":
      return "The AI provider refused the request as it stands."
    case "model_unavailable":
      return "The AI provider does not offer the builder's model to this key."
    case "context_too_long":
      return "This chat is too long for the model. Start a new app to begin a fresh chat."
    case "allowance_spent":
      return "Today's AI allowance on your substrate is used up."
    case "interrupted":
      return "Your substrate stopped before the builder finished."
    case "turn_limit":
    case "tool_call_limit":
      return "The builder used all its steps for one answer. Continue lets it go on."
    case "deadline":
      return "The builder ran out of time for one answer. Continue lets it go on."
    case "requested":
      return "Stopped."
    case "shutdown":
      return "Your substrate shut down while the builder worked."
  }
  if (status === "stopped") return "Stopped."
  if (status === "overbudget")
    return "The builder ran out of room for one answer. Continue lets it go on."
  return "The builder failed to answer."
}

/** Whether a cause is worth Continue, rather than nothing the owner can
 * change from here. */
export function canContinue(
  cause: string | undefined,
  status: string | undefined
): boolean {
  if (status === "overbudget" || status === "stopped") return true
  return [
    "provider_rate_limited",
    "provider_overloaded",
    "provider_unavailable",
    "interrupted",
    "internal",
    "write_failed",
    "shutdown",
  ].includes(cause ?? "")
}

/** A refusal before a run starts, or a failure to reach the server, as
 * what the owner sees: a title, words, and a link where one helps. */
export interface Refusal {
  title: string
  message: string
  /** Where the owner fixes it, on their substrate's console. */
  link?: { label: string; href: string }
}

export function refusalWords(error: unknown, server: string): Refusal {
  const providers = {
    label: "Open Providers",
    href: `${server.replace(/\/+$/, "")}/providers`,
  }
  if (error instanceof TransportError)
    return { title: "No answer", message: error.message }
  if (error instanceof SubstrateError) {
    switch (error.reason) {
      case "provider_key_missing":
        return {
          title: "No AI provider key",
          message:
            "The builder runs on an AI provider whose row on your substrate has no key. Add one on the Providers page, then send again.",
          link: providers,
        }
      case "key_refused":
        return {
          title: "The AI provider refused its key",
          message:
            "Check the key on your substrate's Providers page, then send again.",
          link: providers,
        }
      case "spend_cap":
        return {
          title: "The builder's spend cap is reached",
          message:
            "The builder has spent what it may today. It can answer again tomorrow, or raise its cap in your substrate's console.",
        }
      case "quota":
        return {
          title: "Today's AI allowance is used up",
          message:
            "Your substrate's allowance for AI runs is spent for today. Try again tomorrow.",
        }
      case "thread_busy":
        return {
          title: "The builder is still answering",
          message:
            "Another answer is running on this chat. Wait for it, or stop it, then send again.",
        }
      case "turn_cap":
        return {
          title: "Too many answers running",
          message:
            "Your other chats are answering right now. Wait for one to finish, then send again.",
        }
      case "nothing_to_continue":
        return {
          title: "Nothing to continue",
          message:
            "The builder's last answer finished. Say what to change next.",
        }
      case "message_id_taken":
        return {
          title: "Not sent",
          message: "That message was already sent. Send it again.",
        }
    }
    // An agent on a list of models names no reason, only the rows it
    // found without a key.
    if (error.status === 422 && /has no key/.test(error.message))
      return {
        title: "No AI provider key",
        message:
          "None of the AI providers the builder can run on has a key on your substrate. Add one on the Providers page, then send again.",
        link: providers,
      }
    if (error.status === 401)
      return {
        title: "Signed out",
        message:
          "Your access to the substrate ended. Sign in again from Settings.",
      }
    if (
      error.status === 404 ||
      (error.status === 422 && /agent/i.test(error.message))
    )
      return {
        title: "The builder is not installed",
        message:
          "Your substrate has no builder agent for Substrate Apps. Go back to Apps and reload, which installs it again.",
      }
    if (error.transient)
      return {
        title: "Your substrate is busy",
        message: `${error.words} Try again in a moment.`,
      }
    return { title: "The builder could not start", message: error.words }
  }
  if (error instanceof Error)
    return { title: "The builder could not start", message: error.message }
  return { title: "The builder could not start", message: String(error) }
}
