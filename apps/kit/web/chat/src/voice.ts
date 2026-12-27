export interface VoiceModelOption {
  /** Names one model of one provider in a menu; nothing reads it apart. */
  id: string
  provider: string
  model: string
  label: string
  providerLabel: string
  /** Whether a call can start on it now. */
  available: boolean
  /** The model the agent speaks with where nobody chooses. */
  agentDefault: boolean
}

export function voiceModelId(provider: string, model: string): string {
  return `${provider}/${model}`
}

/** Every model the live providers offer, the agent's own first. A server that
 * lists no providers still says what the agent itself speaks with. */
export function voiceModelOptions(
  providers:
    | readonly {
        id: string
        label: string
        ready: boolean
        defaultModel?: string
        models?: readonly string[]
      }[]
    | undefined,
  agent: { provider: string; model: string; ready: boolean } | undefined,
  labels: ReadonlyMap<string, string> = new Map()
): VoiceModelOption[] {
  // Without a declaration of its own the agent takes no call at all.
  if (!agent) return []
  const out = new Map<string, VoiceModelOption>()
  const add = (
    provider: string,
    providerLabel: string,
    model: string,
    available: boolean,
    agentDefault = false
  ) => {
    const id = voiceModelId(provider, model)
    if (!model || out.has(id)) return
    out.set(id, {
      id,
      provider,
      model,
      label: labels.get(id) ?? model,
      providerLabel,
      available,
      agentDefault,
    })
  }

  add(
    agent.provider,
    providers?.find((p) => p.id === agent.provider)?.label ?? agent.provider,
    agent.model,
    agent.ready,
    true
  )
  for (const p of providers ?? []) {
    for (const model of [p.defaultModel ?? "", ...(p.models ?? [])])
      add(p.id, p.label, model, p.ready)
  }
  return [...out.values()]
}

/** The model a call starts on: the first of `wanted` that can take one (what
 * was picked, then what the chat last spoke with), else the agent's own, else
 * any that works. */
export function chooseVoiceModel(
  options: readonly VoiceModelOption[],
  wanted: readonly (string | undefined)[]
): VoiceModelOption | undefined {
  const ready = options.filter((o) => o.available)
  for (const id of wanted) {
    const found = id && ready.find((o) => o.id === id)
    if (found) return found
  }
  return ready.find((o) => o.agentDefault) ?? ready[0]
}
