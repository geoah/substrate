/** The spend limits a run can meet: the operator's allowance, and the daily
 * spend caps the person sets. Neither is a provider's rate limit. Older
 * servers only say that one refused the call. A newer one may name a limit
 * this console doesn't know yet. */

import { timeAhead } from "@/lib/format"

export interface AllowanceLimit {
  limitKind?: string
  /** When the limit lets a run start, in UTC: the reset of a daily
   * allowance, or when the spend of the last 24 hours falls under a cap. */
  retryAt?: string
}

export function allowanceFields(source: {
  limitKind?: unknown
  retryAt?: unknown
}): AllowanceLimit {
  return {
    ...(typeof source.limitKind === "string" && {
      limitKind: source.limitKind,
    }),
    ...(typeof source.retryAt === "string" && { retryAt: source.retryAt }),
  }
}

const DAILY_LIMITS = new Map([
  ["repository_spend", "this repository’s daily allowance"],
  ["shared_spend", "the shared daily spending limit"],
  ["shared_requests", "the shared daily request limit"],
  ["shared_tokens", "the shared daily token limit"],
])

/** The repository's cap where the setting holds no amount, which holds every
 * agent until somebody corrects it. */
const CAP_UNREADABLE = "cap_unreadable"

/** Whether the limit is a daily spend cap the person sets: one agent's, or
 * the repository's over all of them. */
export function isSpendCap({ limitKind }: AllowanceLimit): boolean {
  return (
    limitKind === "agent_cap" ||
    limitKind === "repository_cap" ||
    limitKind === CAP_UNREADABLE
  )
}

/** Date.parse alone accepts local dates and rolls invalid days into the next month. */
export function allowanceReset(retryAt: unknown): number | undefined {
  if (
    typeof retryAt !== "string" ||
    !/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|\+00:00)$/.test(retryAt)
  )
    return undefined
  const reset = Date.parse(retryAt)
  if (
    !Number.isFinite(reset) ||
    new Date(reset).toISOString().slice(0, 10) !== retryAt.slice(0, 10)
  )
    return undefined
  return reset
}

const BUSY = "Too many requests are using the shared keys at once."
const OPERATOR_PAUSED = "The operator has paused use of the shared keys."

function capHolds(limitKind: string | undefined, name: string): string {
  if (limitKind === CAP_UNREADABLE) return "The daily spend cap can’t be read."
  return limitKind === "agent_cap"
    ? `${name} has reached its daily spend cap.`
    : "Your agents have reached the daily spend cap."
}

/** What a refused request says. Only a known daily limit or cap can promise
 * a time. A stored failure may be read days later, when the right action is
 * to try the turn again. */
export function allowanceWords(
  limit: AllowanceLimit,
  now = Date.now(),
  name = "The agent"
) {
  const { limitKind, retryAt } = limit
  const reset = allowanceReset(retryAt)
  if (isSpendCap(limit)) {
    const title = capHolds(limitKind, name)
    if (limitKind === CAP_UNREADABLE) {
      return {
        title,
        detail: "Your agents can run again once you correct it.",
        retry: false,
      }
    }
    const they = limitKind === "agent_cap" ? "It" : "They"
    if (reset === undefined) {
      return {
        title,
        detail: `${they} can run again once you raise the cap.`,
        retry: false,
      }
    }
    if (reset <= now) {
      return { title, detail: `${they} can run again now.`, retry: true }
    }
    return {
      title,
      detail: `${they} can run again from ${timeAhead(reset, now)}, or as soon as you raise the cap.`,
      retry: false,
    }
  }
  if (limitKind === "concurrent") {
    return { title: BUSY, detail: "Try again shortly.", retry: true }
  }
  if (limitKind === "paused") {
    return {
      title: OPERATOR_PAUSED,
      detail: "Wait for the operator to resume access.",
      retry: false,
    }
  }
  const daily = limitKind && DAILY_LIMITS.get(limitKind)
  if (!daily) {
    return {
      title: "The server’s allowance couldn’t cover this request.",
      detail: "Try again later.",
      retry: false,
    }
  }
  const title = `This request would have exceeded ${daily}.`
  if (reset === undefined) {
    return { title, detail: "Try again later.", retry: false }
  }
  if (reset <= now) {
    return { title, detail: "The daily limit has since reset.", retry: true }
  }
  const when = new Date(reset).toLocaleString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
    timeZoneName: "short",
  })
  return { title, detail: `The limit resets on ${when}.`, retry: false }
}

export function allowanceMessage(limit: AllowanceLimit, now?: number): string {
  const { title, detail } = allowanceWords(limit, now)
  return `${title} ${detail}`
}

/** Why a chat waits at a limit, and when it goes on. The server starts the
 * run that waits by itself, and looks for one every two minutes. */
export function pausedWords(
  limit: AllowanceLimit,
  now: number,
  name: string
): string {
  const { limitKind } = limit
  const reset = allowanceReset(limit.retryAt)
  const soon = `${name} goes on by itself within a few minutes.`
  if (reset !== undefined && reset <= now) return soon
  const at = reset === undefined ? "" : `around ${timeAhead(reset, now)}`
  if (isSpendCap(limit)) {
    const changed = `a few minutes after you ${limitKind === CAP_UNREADABLE ? "correct it" : "raise the cap"}`
    return `${capHolds(limitKind, name)} ${name} goes on by itself ${at ? `${at}, or ${changed}` : changed}.`
  }
  if (limitKind === "concurrent") return `${BUSY} ${soon}`
  if (limitKind === "paused")
    return `${OPERATOR_PAUSED} ${name} goes on by itself once the operator resumes access.`
  const daily = limitKind && DAILY_LIMITS.get(limitKind)
  return daily
    ? `The next run would exceed ${daily}. ${name} goes on by itself ${at || "once the limit resets"}.`
    : `The server’s allowance couldn’t cover the next run. ${name} goes on by itself once it can.`
}
