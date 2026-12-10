import { refProp, stringProp, type SubstrateClient } from "@substrate/client"
import { useSubstrate } from "@substrate/react"
import { useEffect, useState } from "react"
import { BUILDER_AGENT_ID, BUILDER_MODELS } from "../package"

const AGENT_KIND = "substrate.reamde.dev/core/agent"
const MODEL_KIND = "substrate.reamde.dev/llm/model"
const PROVIDER_KIND = "substrate.reamde.dev/llm/provider"
const MODEL_KIND_PREFIX = `${MODEL_KIND}/`
const PROVIDER_KIND_PREFIX = `${PROVIDER_KIND}/`

/** The provider rows the builder can run on, in the order it prefers them:
 * the row each of its model records names (`anthropic:claude-opus-5-5` is
 * the `anthropic` row's). */
export const BUILDER_ROWS: string[] = [
  ...new Set(BUILDER_MODELS.map((m) => m.slice(0, m.indexOf(":")))),
]

/** What the note calls each row, where the row itself is not there to say. */
const ROW_LABELS: Record<string, string> = {
  anthropic: "Anthropic",
  openai: "OpenAI",
  gemini: "Gemini",
}

export function rowLabel(id: string): string {
  return ROW_LABELS[id] ?? id
}

/** One provider row + optional model id resolved from the builder agent. */
interface BuilderTarget {
  rows: Set<string>
  models: Map<string, string[]>
}

function refOrStringId(raw: unknown, prefix: string): string | undefined {
  if (typeof raw === "string" && raw !== "")
    return raw.startsWith(prefix) ? raw.slice(prefix.length) : raw
  if (raw && typeof raw === "object" && !Array.isArray(raw)) {
    const ref = (raw as { ref?: unknown }).ref
    if (typeof ref === "string" && ref !== "")
      return ref.startsWith(prefix) ? ref.slice(prefix.length) : ref
  }
  return undefined
}

const DEFAULT_TARGETS: BuilderTarget = (() => {
  const rows = new Set<string>()
  const models = new Map<string, string[]>()
  for (const m of BUILDER_MODELS) {
    const at = m.indexOf(":")
    const row = m.slice(0, at)
    const model = m.slice(at + 1)
    rows.add(row)
    models.set(row, [...(models.get(row) ?? []), model])
  }
  return { rows, models }
})()

async function resolveBuilderTargets(
  client: SubstrateClient,
  signal?: AbortSignal
): Promise<BuilderTarget> {
  const agent = await client.record(AGENT_KIND, BUILDER_AGENT_ID, signal)
  if (!agent) return DEFAULT_TARGETS

  const rows = new Set<string>()
  const models = new Map<string, string[]>()
  const add = (row: string, model?: string) => {
    rows.add(row)
    const list = models.get(row) ?? []
    if (model && !list.includes(model)) list.push(model)
    models.set(row, list)
  }

  const runsOn = Array.isArray(agent.properties.runsOn)
    ? agent.properties.runsOn
    : []
  for (const entry of runsOn) {
    const modelId = refOrStringId(entry, MODEL_KIND_PREFIX)
    if (!modelId) continue
    const modelRecord = await client.record(MODEL_KIND, modelId, signal)
    if (!modelRecord) continue
    const row =
      refProp(modelRecord, "provider")?.id ??
      refOrStringId(modelRecord.properties.provider, PROVIDER_KIND_PREFIX)
    if (!row) continue
    const modelName =
      stringProp(modelRecord, "model") ??
      (modelId.includes(":")
        ? modelId.slice(modelId.indexOf(":") + 1)
        : undefined)
    add(row, modelName)
  }

  const directProvider =
    refProp(agent, "provider")?.id ??
    refOrStringId(agent.properties.provider, PROVIDER_KIND_PREFIX)
  if (directProvider) {
    add(directProvider, stringProp(agent, "model"))
  }

  return rows.size > 0 ? { rows, models } : DEFAULT_TARGETS
}

/** As much of `GET /api/v1/operator/defaults` as is read here: one item per
 * slot the repository spends a key through, `llm/<row id>` for a provider
 * row. */
interface OperatorDefaults {
  items?: {
    id: string
    source: "operator" | "own" | "none"
    readiness: string
    models?: string[]
  }[]
}

/** Whether the operator's key serves a row the builder runs on, with the
 * builder's model for that row among the ones it allows. A server without
 * the route, or without an operator defaults file, serves none. */
async function operatorServesBuilder(
  client: SubstrateClient,
  targets: BuilderTarget,
  signal?: AbortSignal
): Promise<boolean> {
  const res = await client.send("GET", "api/v1/operator/defaults", {
    accept: [404, 405, 501],
    signal,
  })
  if (!res.ok) return false
  const read = (await res.json()) as OperatorDefaults
  return (read.items ?? []).some((item) => {
    if (!item.id.startsWith("llm/")) return false
    const row = item.id.slice("llm/".length)
    if (!targets.rows.has(row)) return false
    if (item.source !== "operator" || item.readiness !== "ready") return false
    if (item.models === undefined) return true
    const wanted = targets.models.get(row) ?? []
    return wanted.length === 0 || wanted.some((m) => item.models!.includes(m))
  })
}

/** Whether the builder has a key to run on: a provider row it runs on holds
 * one of its own (a set secret reads back redacted, so present is all a read
 * can tell), or the operator serves such a row with its key. */
export async function builderRowHasKey(
  client: SubstrateClient,
  signal?: AbortSignal
): Promise<boolean> {
  const [page, targets] = await Promise.all([
    client.listAll({ kinds: [PROVIDER_KIND] }, 200, signal),
    resolveBuilderTargets(client, signal),
  ])
  const own = page.records.some((r) => {
    const key = r.properties.apiKey
    return targets.rows.has(r.id) && typeof key === "string" && key !== ""
  })
  return own || (await operatorServesBuilder(client, targets, signal))
}

/** `true` or `false` once read, `undefined` until then or when the read
 * failed: a failed read says nothing either way. */
export function useProviderKey(): boolean | undefined {
  const { client } = useSubstrate()
  const [has, setHas] = useState<boolean | undefined>(undefined)
  useEffect(() => {
    const ctrl = new AbortController()
    builderRowHasKey(client, ctrl.signal).then(setHas, () => undefined)
    return () => ctrl.abort()
  }, [client])
  return has
}
