import type {
  VoiceAgentCapability,
  VoiceProviderCapability,
} from "@substrate/client"
import { expect, it } from "vitest"

import { chooseVoiceModel, voiceModelOptions } from "@/lib/voice-models"

const moss: VoiceAgentCapability = {
  agent: "moss",
  name: "moss",
  provider: "gemini",
  model: "gemini-4-live",
  voice: "Aoede",
  mode: "dualbrain",
  source: "owner",
  ready: true,
  idleTimeoutSeconds: 60,
  maxSessionSeconds: 600,
  proactive: false,
  storeAudio: false,
}
const provider = (
  id: string,
  models: string[],
  ready = true
): VoiceProviderCapability => ({
  id,
  label: id.toUpperCase(),
  wire: id,
  defaultModel: models[0],
  models,
  source: "owner",
  ready,
})
const providers = [
  provider("gemini", ["gemini-4-live"]),
  provider("openai", ["gpt-live-1.2", "gpt-live-1.1"]),
  provider("soniox", ["omnio"], false),
]

it("lists each live model once, the agent's own first", () => {
  const options = voiceModelOptions({ agents: [moss], providers }, moss)
  expect(options.map((o) => [o.id, o.available, o.agentDefault])).toEqual([
    ["gemini/gemini-4-live", true, true],
    ["openai/gpt-live-1.2", true, false],
    ["openai/gpt-live-1.1", true, false],
    ["soniox/omnio", false, false],
  ])
})

it("offers the agent's own model where the server lists no providers", () => {
  expect(
    voiceModelOptions({ agents: [moss] }, moss).map((o) => o.model)
  ).toEqual(["gemini-4-live"])
  expect(voiceModelOptions({ agents: [], providers }, undefined)).toEqual([])
})

it("starts on the first wanted model that works, then the agent's own", () => {
  const options = voiceModelOptions({ agents: [moss], providers }, moss)
  const pick = (...wanted: (string | undefined)[]) =>
    chooseVoiceModel(options, wanted)?.id
  expect(pick()).toBe("gemini/gemini-4-live")
  expect(pick(undefined, "openai/gpt-live-1.1")).toBe("openai/gpt-live-1.1")
  expect(pick("soniox/omnio", "openai/gpt-live-1.2")).toBe(
    "openai/gpt-live-1.2"
  )
  expect(pick("soniox/omnio")).toBe("gemini/gemini-4-live")
})

it("falls to another provider when the agent's own is not set up", () => {
  const down = { ...moss, ready: false }
  const options = voiceModelOptions({ agents: [down], providers }, down)
  expect(chooseVoiceModel(options, [])?.id).toBe("openai/gpt-live-1.2")
})
