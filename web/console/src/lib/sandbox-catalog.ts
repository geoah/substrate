import { mcpServerDetails, type MCPServerDetails } from "@/lib/mcp-providers"
import type { SubstrateRecord } from "@/lib/api/types"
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
  return {
    ...mcpServerDetails(row),
    checkout: object(schema?.["x-substrate-checkout"]),
  }
}

export function checkoutMismatch(env: SubstrateRecord, worker?: CatalogWorker) {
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
  server: SubstrateRecord
): boolean {
  if (env.id !== server.id || server.deletedAt) return false
  const p = env.properties
  if (!p.environmentProvider) return !p.checkoutBinding
  const worker = catalogWorker(server)
  if (checkoutMismatch(env, worker)) return false
  return (
    !p.checkoutBinding ||
    (p.checkoutBinding === worker.grantBinding && !!checkoutOrigin(worker))
  )
}
