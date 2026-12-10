import { BuiltinActionType, type ActionEvent } from "@openuidev/react-lang"

/** Whether an address is one `@OpenUrl` may open: an absolute `http:` or
 * `https:` URL. Anything else (`javascript:`, `data:`, a relative path that
 * would land inside this app) is never opened. */
export function isOpenableUrl(url: unknown): url is string {
  if (typeof url !== "string") return false
  try {
    const parsed = new URL(url)
    return parsed.protocol === "http:" || parsed.protocol === "https:"
  } catch {
    return false
  }
}

/** One event a program's action sent. `@OpenUrl` opens its address in a
 * new tab with no opener, so the page it opens cannot reach this one or
 * the owner's token, and nothing else; every other event goes to
 * `onAction`. */
export function handleAction(
  event: ActionEvent,
  onAction?: (event: ActionEvent) => void
): void {
  if (event.type === BuiltinActionType.OpenUrl) {
    const url = (event.params as { url?: unknown } | undefined)?.url
    if (isOpenableUrl(url)) window.open(url, "_blank", "noopener,noreferrer")
    return
  }
  onAction?.(event)
}
