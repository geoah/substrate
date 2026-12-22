import { request, rootPath } from "./http"
import { oauthStart } from "./oauth"
import type {
  LLMProviderDisconnect,
  LLMProviderDiscoverModels,
  LLMProviderOAuthStart,
  LLMProviderVerify,
  LLMProviderVerifyInput,
} from "./types"

export function startLLMProviderOAuth(
  id: string
): Promise<LLMProviderOAuthStart> {
  return oauthStart<LLMProviderOAuthStart>(
    rootPath("llm", "providers", id, "oauth", "start"),
    undefined,
    (result) => result.authorizeURL
  )
}

export function disconnectLLMProvider(
  id: string
): Promise<LLMProviderDisconnect> {
  return request<LLMProviderDisconnect>(
    "POST",
    rootPath("llm", "providers", id, "disconnect")
  )
}

export function discoverLLMProviderModels(
  id: string
): Promise<LLMProviderDiscoverModels> {
  return request<LLMProviderDiscoverModels>(
    "POST",
    rootPath("llm", "providers", id, "models", "discover")
  )
}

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
