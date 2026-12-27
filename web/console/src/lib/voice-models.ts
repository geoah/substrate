/** The live voice models a chat may be spoken with: what each live provider
 * offers in `GET /api/v1/voice`, and which one a call starts on. */

import type {
  VoiceAgentCapability,
  VoiceCapabilitiesResponse,
} from "@substrate/client"

import { modelFacts, modelTitle } from "@/lib/llm-models"
import type { SubstrateRecord } from "@/lib/api/types"

import {
  type VoiceModelOption,
  voiceModelId,
  voiceModelOptions as options,
} from "@substrate/chat"
export {
  voiceModelId,
  chooseVoiceModel,
  type VoiceModelOption,
} from "@substrate/chat"

/** Every model the live providers offer, the agent's own first. A server that
 * lists no providers still says what the agent itself speaks with. */
export function voiceModelOptions(
  capabilities: VoiceCapabilitiesResponse | undefined,
  agent: VoiceAgentCapability | undefined,
  records: readonly SubstrateRecord[] = []
): VoiceModelOption[] {
  const labels = new Map(
    records
      .filter((r) => !r.deletedAt)
      .map(modelFacts)
      .map((f) => [voiceModelId(f.row, f.model), modelTitle(f)])
  )
  return options(capabilities?.providers, agent, labels)
}
