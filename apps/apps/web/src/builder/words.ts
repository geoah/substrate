import { SubstrateError } from "@substrate/client"
import { TransportError } from "./stream"

const KIND_KIND = "substrate.reamde.dev/core/kind"
const PACKAGE_KIND = "substrate.reamde.dev/core/package"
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

/** The kinds a `query` call names, wherever it names them. */
function queriedKinds(args: Record<string, unknown>): string[] {
  const out: string[] = []
  if (typeof args.kind === "string") out.push(args.kind)
  let filter = args.filter
  if (typeof filter === "string") {
    try {
      filter = JSON.parse(filter)
    } catch {
      filter = undefined
    }
  }
  const kinds = (filter as { kinds?: unknown } | undefined)?.kinds
  if (Array.isArray(kinds))
    for (const k of kinds) if (typeof k === "string") out.push(k)
  return out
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

/** A declaration document's id as the owner knows it: a kind's full
 * reference, a package's name. */
function declared(
  doc: unknown
): { what: "kind" | "package"; ref: string } | null {
  if (!doc || typeof doc !== "object") return null
  const d = doc as { kind?: unknown; metadata?: { id?: unknown } }
  const id = typeof d.metadata?.id === "string" ? d.metadata.id : ""
  if (!id) return null
  if (d.kind === PACKAGE_KIND) return { what: "package", ref: id }
  if (d.kind === KIND_KIND) return { what: "kind", ref: id }
  return null
}

/** One tool call as a line of the chat, from what its event carries: the
 * tool's name and its arguments. */
export function toolWords(tool: string | undefined, args?: string): string {
  const a = parseArgs(args)
  const name = (tool ?? "").split("/").pop() ?? ""
  switch (name) {
    case "query": {
      const kinds = queriedKinds(a)
      if (kinds.includes(KIND_KIND) || kinds.length === 0)
        return typeof a.q === "string" && a.q
          ? `Searching for “${a.q}”`
          : "Reading your kinds"
      if (typeof a.id === "string" && a.id) return `Reading ${kinds[0]} ${a.id}`
      return `Reading ${kinds.join(", ")}`
    }
    case "vocabulary": {
      const docs = Array.isArray(a.documents) ? a.documents : []
      const kinds = docs.map(declared).filter((d) => d?.what === "kind")
      const verb = a.plan === true ? "Checking" : "Declaring"
      if (kinds.length) return `${verb} ${kinds.map((d) => d!.ref).join(", ")}`
      const pkg = docs.map(declared).find((d) => d?.what === "package")
      if (pkg) return `${verb} the package ${pkg.ref}`
      return `${verb} a collection`
    }
    case "write":
      return typeof a.kind === "string"
        ? `Writing ${a.kind}`
        : "Writing a record"
    case "edit": {
      const what =
        a.kind === DRAFT_KIND
          ? "the program"
          : typeof a.kind === "string"
            ? a.kind
            : "a record"
      if (a.op === "view") return `Reading ${what}`
      const n = editCount(a.edits)
      return n > 0
        ? `Changing ${what}: ${n} ${n === 1 ? "edit" : "edits"}`
        : `Changing ${what}`
    }
    case "propose":
      return "Proposing a change"
    case "ask":
      return "Asking you a question"
    default:
      return name ? `Using ${name}` : "Using a tool"
  }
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
