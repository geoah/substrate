import { nativeShell } from "@/lib/shell"

import { request, rootPath } from "./http"
import type { OAuthConsent } from "./types"

/** A native window opens links in the system browser, which has its own
 * sign-in and cookie store. Only a paired browser can start the redirect. */
export async function oauthStart<T>(
  path: string,
  body: unknown,
  link: (result: T) => string
): Promise<T> {
  const shell = typeof window !== "undefined" && nativeShell()
  const result = await request<T>(
    "POST",
    path + (shell ? "?pair=1" : "?pair=0"),
    body
  )
  if (shell) {
    const url = new URL(link(result))
    if (
      url.origin !== new URL(shell.server).origin ||
      !url.pathname.startsWith("/connect/pair-")
    ) {
      throw new Error("Update the server to pair this browser.")
    }
  }
  return result
}

export function oauthConsent(
  id: string,
  action: "review" | "pair" | "confirm" | "cancel",
  signal?: AbortSignal
): Promise<OAuthConsent> {
  return request(
    "POST",
    rootPath("oauth", "consent"),
    { id, action },
    { signal }
  )
}
