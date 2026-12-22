import { request, rootPath } from "./http"
import type { LLMProviderVerify, LLMProviderVerifyInput } from "./types"

/** Asks Anthropic which models a plan-credit row's key can call, and records
 * the answer on the row. `syncModels` adds the model records it lacks. */
export function verifyLLMProvider(
  id: string,
  input?: LLMProviderVerifyInput
): Promise<LLMProviderVerify> {
  return request<LLMProviderVerify>(
    "POST",
    rootPath("llm", "providers", id, "verify"),
    input ?? {}
  )
}
