/** The operator's allowance is separate from a provider's rate limit and
 * the owner's rolling spend cap. Older servers only say that it refused the
 * call. A newer one may name a limit this console doesn't know yet. */
export interface AllowanceLimit {
  limitKind?: string
  /** The reset of a daily limit, in UTC. */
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

/** Only a known daily limit can promise a reset. A stored failure may be
 * read days later, when the right action is to try the turn again. */
export function allowanceWords(
  { limitKind, retryAt }: AllowanceLimit,
  now = Date.now()
) {
  if (limitKind === "concurrent") {
    return {
      title: "Too many requests are using the shared keys at once.",
      detail: "Try again shortly.",
      retry: true,
    }
  }
  if (limitKind === "paused") {
    return {
      title: "The operator has paused use of the shared keys.",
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
  const reset = allowanceReset(retryAt)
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
