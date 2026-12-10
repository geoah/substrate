import type { SubstrateClient } from "@substrate/client"
import { CHOOSER_AGENT_ID, chosenLibrary } from "../package"
import { DEFAULT_LIBRARY, type LibraryId } from "../runtime"

/** How long the chooser may take before the build goes on without it. */
const PATIENCE_MS = 20_000

/** Which library a new app is drawn with, from what the owner asked for:
 * one call of the chooser agent, which answers one word. Whatever goes
 * wrong (no model with a key, a budget spent, a slow answer), the app
 * library is the answer: the choice never stands between the owner and a
 * build. */
export async function chooseLibrary(
  client: SubstrateClient,
  request: string
): Promise<LibraryId> {
  const abort = new AbortController()
  const timer = setTimeout(() => abort.abort(), PATIENCE_MS)
  try {
    const answer = await client.json<{ reply?: string }>(
      "POST",
      `api/v1/substrate.reamde.dev/core/agent/${encodeURIComponent(CHOOSER_AGENT_ID)}/call`,
      { body: { input: request }, signal: abort.signal }
    )
    return chosenLibrary(answer.reply ?? "")
  } catch {
    return DEFAULT_LIBRARY
  } finally {
    clearTimeout(timer)
  }
}
