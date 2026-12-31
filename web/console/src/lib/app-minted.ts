/** Tokens an app made (decision 0344). The native Console signs in as an app
 * the owner approved, and what its token mints is held by it: the server ends
 * it when the app's own token is revoked or expires. `mintedUnder` names the
 * token each one was made by, so a chain is followed one step at a time. */

import type { TokenInfo } from "@/lib/api/types"

/** The app's token that holds `id`: the token itself where it is the app's
 * own, else the nearest one above it that is. Undefined for a sign-in, and
 * where the list does not hold the token. */
export function appHolding(
  tokens: TokenInfo[],
  id: string | null | undefined
): TokenInfo | undefined {
  const seen = new Set<string>()
  let at = tokens.find((t) => t.id === id)
  while (at && !at.clientId && at.mintedUnder && !seen.has(at.id)) {
    seen.add(at.id)
    const parent = at.mintedUnder
    at = tokens.find((t) => t.id === parent)
  }
  return at?.clientId ? at : undefined
}

/** The tokens that end when `id` does: itself, those made by it, and those
 * made by one it made. */
export function endingWith(tokens: TokenInfo[], id: string): Set<string> {
  const ending = new Set([id])
  for (let grew = true; grew;) {
    grew = false
    for (const t of tokens) {
      if (t.mintedUnder && ending.has(t.mintedUnder) && !ending.has(t.id)) {
        ending.add(t.id)
        grew = true
      }
    }
  }
  return ending
}
