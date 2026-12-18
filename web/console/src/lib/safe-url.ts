/** Safe URL validation for external links rendered by the console: only
 * `https:`, `http:`, and `mailto:` addresses (or explicit root-relative
 * console paths) become clickable links; anything else stays inert text. */

function hasControlChar(value: string): boolean {
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i)
    if (code < 0x20 || code === 0x7f) return true
  }
  return false
}

export function safeExternalHref(
  href: string,
  options?: { allowRelative?: boolean }
): string | null {
  const trimmed = href.trim()
  if (!trimmed || hasControlChar(trimmed)) return null
  if (options?.allowRelative && /^\/(?![/\\])/.test(trimmed)) {
    return trimmed
  }
  try {
    const url = new URL(trimmed)
    if (url.protocol === "https:" || url.protocol === "http:") {
      return url.hostname.length > 0 ? trimmed : null
    }
    if (url.protocol === "mailto:") {
      return url.pathname.trim().length > 0 ? trimmed : null
    }
    return null
  } catch {
    return null
  }
}
