import {
  evaluateMCPToolAllowed,
  mcpServerDetails,
  type MCPServerDetails,
} from "@/lib/mcp-providers"
import { readReference, type SubstrateRecord } from "@/lib/api/types"
import { refId } from "@/lib/tools"

export function sameCheckout(a: SubstrateRecord, b: SubstrateRecord) {
  return ["repository", "base", "directory"].every(
    (key) => a.properties[key] === b.properties[key]
  )
}

export function workerIds(row?: SubstrateRecord) {
  const refs = row?.properties.connections
  return Array.isArray(refs)
    ? refs.map(refId).filter((id): id is string => !!id)
    : []
}

// An existing standalone registration has no catalog references. Once a
// profile has been selected, missing or changed records block new work until
// the owner reviews the environment. The engine checks the same pins at use.
export function catalogMatches(
  env: SubstrateRecord,
  provider: SubstrateRecord | undefined,
  repo: SubstrateRecord | undefined
): boolean {
  const p = env.properties
  if (!p.environmentProvider) return !p.codeRepository
  if (
    !provider ||
    provider.deletedAt ||
    provider.id !== refId(p.environmentProvider) ||
    provider.properties.enabled !== true ||
    !p.runtime ||
    provider.properties.runtime !== p.runtime ||
    refId(p.provider) !== env.id ||
    !workerIds(provider).includes(env.id)
  )
    return false
  if (!p.codeRepository)
    return !p.repository && !p.base && !p.directory && !p.githubAccount
  return (
    !!repo &&
    !repo.deletedAt &&
    repo.id === refId(p.codeRepository) &&
    sameCheckout(env, repo)
  )
}

export type CatalogWorker = MCPServerDetails & {
  checkout?: Record<string, unknown>
  invalidCheckout?: boolean
}

function object(input: unknown): Record<string, unknown> | undefined {
  if (input && typeof input === "object" && !Array.isArray(input))
    return input as Record<string, unknown>
  return undefined
}

export function catalogWorker(row: SubstrateRecord): CatalogWorker {
  // The ordinary connection view deliberately omits tool schemas.
  const tools = row.properties.discoveredTools
  const preflight = Array.isArray(tools)
    ? tools.map(object).filter((tool) => tool?.name === "workspace_preflight")
    : []
  const schema =
    preflight.length === 1 ? object(preflight[0]?.inputSchema) : undefined
  const checkout = object(schema?.["x-substrate-checkout"])
  return {
    ...mcpServerDetails(row),
    checkout,
    invalidCheckout:
      preflight.length > 1 ||
      (!!schema && "x-substrate-checkout" in schema && !checkout),
  }
}

export function checkoutMismatch(env: SubstrateRecord, worker?: CatalogWorker) {
  if (worker?.invalidCheckout) return true
  const checkout = worker?.checkout
  return (
    !!checkout &&
    (env.properties.runtime !== "docker" ||
      !refId(env.properties.codeRepository) ||
      ["repository", "base", "directory"].some(
        (key) => !env.properties[key] || checkout[key] !== env.properties[key]
      ))
  )
}

export function checkoutOrigin(worker: CatalogWorker) {
  if (
    worker.authType !== "bearer" ||
    worker.transport !== "streamablehttp" ||
    !worker.url.startsWith("https://") ||
    !worker.grantBinding ||
    worker.checkout?.token !== true
  )
    return
  try {
    const url = new URL(worker.url)
    return url.protocol === "https:" && !url.username && !url.password
      ? url.origin
      : undefined
  } catch {
    return
  }
}

// Older connections can fetch with their own credentials. Sending a
// Substrate-managed token requires explicit support and a reviewed binding.
export function workerMatches(
  env: SubstrateRecord,
  server: SubstrateRecord,
  worker = catalogWorker(server)
): boolean {
  if (env.id !== server.id || server.deletedAt) return false
  const p = env.properties
  if (!p.environmentProvider) return !p.checkoutBinding
  if (checkoutMismatch(env, worker)) return false
  return (
    !p.checkoutBinding ||
    (p.checkoutBinding === worker.grantBinding && !!checkoutOrigin(worker))
  )
}

// A grant can outlive discovery or a policy change. Show only operations
// the connection still offers to this agent. Dispatch rechecks live rows.
export function sandboxChoice(
  env: SubstrateRecord,
  included: Record<string, SubstrateRecord> | undefined,
  server: SubstrateRecord | undefined,
  grants: SubstrateRecord[],
  agentId: string,
  model?: { row?: string; model?: string }
) {
  const p = env.properties
  const linked = (value: unknown) =>
    included?.[readReference(value)?.path ?? ""]
  const provider = linked(p.environmentProvider)
  if (
    env.deletedAt ||
    p.enabled !== true ||
    p.lifecycle !== "ondemand" ||
    refId(p.provider) !== env.id ||
    !catalogMatches(env, provider, linked(p.codeRepository)) ||
    !server
  )
    return
  if (
    Array.isArray(p.allowedModels) &&
    p.allowedModels.length &&
    model?.row &&
    model.model &&
    !p.allowedModels.includes(`${model.row}:${model.model}`)
  )
    return
  const worker = catalogWorker(server)
  if (
    worker.preset !== "sandbox" ||
    !worker.enabled ||
    worker.status !== "connected" ||
    !worker.grantBinding ||
    !workerMatches(env, server, worker)
  )
    return
  const matching = grants.filter(
    (g) =>
      !g.deletedAt &&
      refId(g.properties.agent) === agentId &&
      refId(g.properties.provider) === env.id
  )
  if (
    matching.length !== 1 ||
    matching[0].properties.binding !== worker.grantBinding
  )
    return
  const tools = matching[0].properties.tools
  if (!Array.isArray(tools)) return
  const permission = (name: string) => {
    if (!tools.includes(name)) return
    const tool = worker.discoveredTools.find((t) => t.name === name)
    if (!tool) return
    const result = evaluateMCPToolAllowed(worker.policy, tool, worker.preset)
    return result.allowed ? result.effect : undefined
  }

  const details: string[] = []
  const providerName = provider?.properties.label
  if (typeof providerName === "string" && providerName)
    details.push(providerName)
  if (
    typeof p.repository === "string" &&
    p.repository &&
    permission("workspace_open")
  ) {
    const base = typeof p.base === "string" && p.base ? "@" + p.base : ""
    const dir =
      typeof p.directory === "string" && p.directory && p.directory !== "."
        ? " · " + p.directory
        : ""
    details.push(p.repository + base + dir)
    if (permission("workspace_edit")) details.push("Edit")
    else if (permission("workspace_read")) details.push("Read")
    if (permission("workspace_check")) details.push("Test")
    // The broker requires an approval-free diff to prepare a publication.
    details.push(
      p.githubAccount &&
        permission("workspace_publish") &&
        permission("workspace_diff") === "read"
        ? "PR by approval"
        : "No PR"
    )
  } else if (
    !p.repository &&
    (permission("run_script") || permission("workspace_cloud"))
  ) {
    if (permission("run_script")) details.push("Run scripts")
    if (permission("workspace_cloud")) details.push("Cloud status")
  } else if (
    !p.repository &&
    !p.environmentProvider &&
    permission("workspace_open")
  ) {
    details.push("Open workspace")
  } else if (
    (!p.environmentProvider || p.codeRepository) &&
    (permission("workspace_source") || permission("workspace_run"))
  ) {
    // Image workers can offer a prepared checkout without a mutable draft.
    if (typeof p.repository === "string" && p.repository)
      details.push(p.repository)
    details.push(
      permission("workspace_run")
        ? "Run on repository image"
        : "Read repository image"
    )
  } else if (
    !p.repository &&
    permission("desktop_start") &&
    permission("desktop_stop") === "write"
  ) {
    details.push("Desktop")
  } else return

  return {
    id: env.id,
    label: typeof p.label === "string" && p.label ? p.label : env.id,
    detail: details.join(" · "),
  }
}
