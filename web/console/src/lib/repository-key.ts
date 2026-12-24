/** An SSH key or a token that reads a private repository, in a form. */

import type { SubstrateRecord } from "@/lib/api/types"
import type { SecretChoice } from "@/lib/secret-choice"
import { publicKeyOf } from "@/lib/secrets"

/** The public half of the saved SSH key that is chosen, or nothing. */
export function chosenKey(
  choice: SecretChoice,
  secrets: readonly SubstrateRecord[]
): string {
  const secret =
    choice.from === "saved" && secrets.find((s) => s.id === choice.id)
  return secret ? publicKeyOf(secret) : ""
}

/** What is wrong with a value that was typed, which can only be a token. */
export function tokenProblem(choice: SecretChoice, keys: boolean): string {
  if (
    choice.from !== "typed" ||
    /^[A-Za-z0-9._-]{16,4096}$/.test(choice.value.trim())
  )
    return ""
  return keys
    ? "Enter a valid GitHub token without spaces, or choose an SSH key from Secrets."
    : "Enter a valid GitHub token without spaces."
}
