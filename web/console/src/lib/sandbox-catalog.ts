import {
  evaluateMCPToolAllowed,
  mcpServerDetails,
  type MCPServerDetails,
} from "@/lib/mcp-providers"
import { readReference, type SubstrateRecord } from "@/lib/api/types"
import { takesVariables } from "@/lib/environment-variables"
import {
  environmentNeeds,
  environmentStanding,
  isMachine,
  machineStanding,
  type Standing,
} from "@/lib/machines"
import { refId } from "@/lib/tools"

// Match agentgithub.ValidRepository. Checkout pins use the exact stored slug.
function validGithubSlug(slug: string) {
  const repo = /^[A-Za-z0-9][A-Za-z0-9-]{0,38}\/([A-Za-z0-9_.-]{1,100})$/.exec(
    slug
  )?.[1]
  return !!repo && repo !== "." && repo !== ".."
}

export function githubCloneUrl(slug: string): string {
  return validGithubSlug(slug) ? "https://github.com/" + slug + ".git" : ""
}

/** The page of a commit; empty where the repository is not on GitHub. */
export function githubCommitUrl(slug: string, commit: string): string {
  return validGithubSlug(slug) && /^[0-9a-f]{7,64}$/.test(commit)
    ? `https://github.com/${slug}/commit/${commit}`
    : ""
}

/** Where a repository's owner adds a deploy key; empty where it is not on
 * GitHub. */
export function githubDeployKeyUrl(slug: string): string {
  return validGithubSlug(slug)
    ? `https://github.com/${slug}/settings/keys/new`
    : ""
}

export function githubSlug(input: string): string {
  const value = input.trim()
  // Check the raw path before a URL parser can resolve dot segments. Only
  // clone URLs have a suffix to strip. A stored name can itself end in .git.
  const prefix = /^(?:https:\/\/github\.com\/|git@github\.com:)/i.exec(value)
  const slug = prefix
    ? value
        .slice(prefix[0].length)
        .replace(/\/$/, "")
        .replace(/\.git$/, "")
    : value
  return validGithubSlug(slug) ? slug : ""
}

// Only an explicit whole-repository selection may grant root access.
export function repositoryDirectory(form: FormData, allowUnset = false) {
  const scope = form.get("scope")
  if (scope === "all") return "."
  if (allowUnset && scope === "unset") return ""
  const dir = form.get("directory")
  if (scope !== "folder" || typeof dir !== "string" || !dir.trim())
    throw new Error("Choose a folder inside the repository.")
  const parts = dir.split("/")
  const bytes = new TextEncoder()
  if (
    parts.length > 8 ||
    parts[0].toLowerCase() === ".github" ||
    bytes.encode(dir).length > 512 ||
    /[\\:\p{Cc}\p{Cf}\u2028\u2029]/u.test(dir) ||
    parts.some(
      (part) =>
        !part ||
        part !== part.trim() ||
        part.endsWith(".") ||
        part.toLowerCase() === ".git" ||
        bytes.encode(part).length > 255
    )
  )
    throw new Error(
      "Enter a relative folder path such as services/api, outside .github."
    )
  return dir
}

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
    refId(p.provider) !== env.id ||
    // A machine takes each environment it is given, and runs it in what the
    // environment names.
    (!isMachine(provider) &&
      (provider.properties.runtime !== p.runtime ||
        !workerIds(provider).includes(env.id)))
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
  /** The worker gives commands the environment's variables. */
  variables: boolean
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
    variables: takesVariables(row),
    invalidCheckout:
      preflight.length > 1 ||
      (!!schema && "x-substrate-checkout" in schema && !checkout),
  }
}

export function checkoutRuntime(worker: CatalogWorker) {
  if (!worker.checkout || worker.invalidCheckout) return
  const value = worker.checkout.runtime
  if (value === undefined || value === "docker") return "docker"
  if (value === "agentsubstrate" || value === "host") return value
  return undefined
}

export function checkoutMismatch(
  env: Pick<SubstrateRecord, "properties">,
  worker?: CatalogWorker
) {
  if (worker?.invalidCheckout) return true
  const checkout = worker?.checkout
  return (
    !!checkout &&
    (!checkoutRuntime(worker) ||
      env.properties.runtime !== checkoutRuntime(worker) ||
      !refId(env.properties.codeRepository) ||
      ["repository", "base", "directory"].some(
        (key) => !env.properties[key] || checkout[key] !== env.properties[key]
      ))
  )
}

/** The address of an environment on a machine, which leads nowhere but
 * through the server's own connection to that machine
 * (`internal/machine/protocol.go`). */
const MACHINE_ORIGIN = "https://machines.invalid"

export function checkoutOrigin(worker: CatalogWorker) {
  if (
    worker.authType === "none" &&
    worker.url.startsWith(MACHINE_ORIGIN + "/") &&
    worker.grantBinding &&
    worker.checkout?.token === true
  )
    return MACHINE_ORIGIN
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
  const grantedOpen = tools.includes("workspace_open")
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
    details.push(
      isMachine(provider)
        ? `${providerName}, ${runtimeName(env)}`
        : providerName
    )
  const repository =
    typeof p.repository === "string" && p.repository
      ? githubCloneUrl(p.repository) || "Invalid GitHub repository"
      : ""
  if (repository && permission("workspace_open")) {
    details.push(repository)
    if (typeof p.base === "string" && p.base)
      details.push(
        worker.checkout && p.environmentProvider
          ? "New worktree from origin/" + p.base
          : "Branch " + p.base
      )
    if (typeof p.directory === "string" && p.directory && p.directory !== ".")
      details.push(p.directory)
    if (permission("workspace_edit")) details.push("Edit")
    else if (permission("workspace_read")) details.push("Read")
    if (permission("workspace_check")) details.push("Test")
    // The broker requires an approval-free diff to prepare a publication.
    details.push(
      p.githubAccount &&
        permission("workspace_publish") &&
        permission("workspace_diff") === "read"
        ? "PR by approval"
        : "No pull requests"
    )
  } else if (
    !grantedOpen &&
    (permission("run_script") || permission("workspace_cloud"))
  ) {
    // A script-only grant can run on a repository worker without revealing
    // which checkout is mounted there. A blocked workspace_open is not a
    // workspace capability; only an independently granted tool is shown.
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
    if (repository) details.push(repository)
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

/** A text property of a catalog record; empty where it holds none. */
export function catalogText(row: SubstrateRecord | undefined, key: string) {
  const text = row?.properties[key]
  return typeof text === "string" ? text : ""
}

export function catalogLabel(row: SubstrateRecord) {
  return catalogText(row, "label") || row.id
}

export function checkoutDetails(row: SubstrateRecord) {
  const directory = catalogText(row, "directory")
  const base = catalogText(row, "base")
  return [
    base && "Branch " + base,
    directory === "." ? "Whole repository" : directory && "Folder " + directory,
  ]
    .filter(Boolean)
    .join(", ")
}

export function catalogScope(row: SubstrateRecord) {
  const url = githubCloneUrl(catalogText(row, "repository"))
  return url
    ? [url, checkoutDetails(row)].filter(Boolean).join(", ")
    : "No repository"
}

export function runtimeName(row: SubstrateRecord) {
  return row.properties.runtime === "docker"
    ? "Docker"
    : row.properties.runtime === "agentsubstrate"
      ? "Agent Substrate"
      : row.properties.runtime === "host"
        ? "directly on the machine"
        : "Runtime unspecified"
}

/** Where an environment runs its commands, in the owner's words. */
export interface SandboxPlace {
  /** The environment, and the machine or provider it runs on. */
  words: string
  /** Empty where it has no repository. */
  repository: string
  /** The machine whose user a command runs as, with nothing around it. */
  bare?: string
}

export function sandboxPlace(
  env: SubstrateRecord,
  included?: Record<string, SubstrateRecord>
): SandboxPlace {
  const provider =
    included?.[readReference(env.properties.environmentProvider)?.path ?? ""]
  const label = catalogLabel(env)
  const branch = catalogText(env, "base")
  return {
    words: provider
      ? `${label} on ${catalogLabel(provider)}${env.properties.runtime ? `, ${runtimeName(env)}` : ""}`
      : label,
    repository: [catalogText(env, "repository"), branch && `branch ${branch}`]
      .filter(Boolean)
      .join(", "),
    ...(env.properties.runtime === "host"
      ? { bare: provider ? catalogLabel(provider) : "the machine" }
      : {}),
  }
}

export type Catalog = {
  repositories: SubstrateRecord[]
  providers: SubstrateRecord[]
  environments: SubstrateRecord[]
  workers: CatalogWorker[]
}

/** Where a key or token for the repository goes, as the owner reviews it. */
type CheckoutTarget = {
  origin: string
  worker: string
  binding: string
  /** It takes an SSH key too. The server itself looks after the program on a
   * machine. */
  keys: boolean
}

/** The provider of an environment that runs on a machine. */
export function machineOf(
  env: SubstrateRecord,
  catalog: Pick<Catalog, "providers">
): SubstrateRecord | undefined {
  const id = refId(env.properties.environmentProvider)
  return catalog.providers.find((p) => p.id === id && isMachine(p))
}

/** How a provider stands. A machine says so itself; one that is reached by
 * worker address stands as its connections do. */
export function providerStanding(
  provider: SubstrateRecord,
  workers: readonly CatalogWorker[]
): Standing {
  if (isMachine(provider) || provider.properties.enabled !== true)
    return machineStanding(provider)
  const ids = workerIds(provider)
  const ready = workers.filter(
    (w) => ids.includes(w.id) && w.enabled && w.status === "connected"
  ).length
  return ready && ready === ids.length
    ? { word: "Connected", tone: "ok" }
    : ready
      ? { word: "Partly connected", tone: "warn" }
      : { word: "Not connected", tone: "bad" }
}

/** How an environment on a worker's address stands. */
export function workerStanding(
  env: SubstrateRecord,
  catalog: Catalog
): Standing {
  const review = (word: string): Standing => ({ word, tone: "warn" })
  if (!env.properties.enabled) return { word: "Paused", tone: "neutral" }
  const provider = catalog.providers.find(
    (p) => p.id === refId(env.properties.environmentProvider)
  )
  const worker = catalog.workers.find((w) => w.id === env.id)
  const repo = catalog.repositories.find(
    (r) => r.id === refId(env.properties.codeRepository)
  )
  if (provider && !provider.properties.enabled)
    return { word: "Provider paused", tone: "neutral" }
  if (!catalogMatches(env, provider, repo)) return review("Review settings")
  if (!worker?.enabled || worker.status !== "connected")
    return review("Check connection")
  if (env.properties.environmentProvider && checkoutMismatch(env, worker))
    return review("Incompatible worker")
  if (
    env.properties.checkoutBinding &&
    (env.properties.checkoutBinding !== worker.grantBinding ||
      !checkoutOrigin(worker))
  )
    return review("Review access")
  if (environmentNeeds(env).length) return review("Needs you")
  return { word: "Enabled", tone: "ok" }
}

/** How an environment stands, on a machine or at a worker's address. */
export function standingOf(env: SubstrateRecord, catalog: Catalog): Standing {
  const machine = machineOf(env, catalog)
  return machine
    ? environmentStanding(env, machine)
    : workerStanding(env, catalog)
}

/** The environments that run on a provider, by name. */
export function environmentsOn(
  provider: SubstrateRecord,
  environments: readonly SubstrateRecord[]
): SubstrateRecord[] {
  return environments.filter(
    (env) => refId(env.properties.environmentProvider) === provider.id
  )
}

export function checkoutTarget(
  env: SubstrateRecord,
  catalog: Catalog
): CheckoutTarget | string {
  const machine = machineOf(env, catalog)
  // The server binds the key or token to the environment's own connection.
  if (machine)
    return {
      origin: "",
      worker: catalogLabel(machine),
      binding: machine.id,
      keys: true,
    }
  const worker = catalog.workers.find((w) => w.id === env.id)
  if (!env.properties.environmentProvider || !env.properties.codeRepository)
    return "Select a provider and code repository in the environment first."
  if (checkoutMismatch(env, worker))
    return "The worker checkout differs from this environment. Check the runtime, repository, branch and folder."
  const provider = catalog.providers.find(
    (p) => p.id === refId(env.properties.environmentProvider)
  )
  const repo = catalog.repositories.find(
    (r) => r.id === refId(env.properties.codeRepository)
  )
  if (!catalogMatches(env, provider, repo))
    return "Review the provider and repository settings before adding a key or token."
  if (!worker?.enabled || worker.status !== "connected" || !worker.grantBinding)
    return "Connect the worker to add a key or token."
  if (worker.checkout?.token !== true)
    return "This worker does not say that it can read a private repository. Refresh the connection after upgrading it."
  const origin = checkoutOrigin(worker)
  if (!origin)
    return "Choose a trusted worker with Streamable HTTP over HTTPS and bearer authentication."
  return {
    origin,
    worker: worker.label,
    binding: worker.grantBinding,
    keys: worker.checkout.key === true,
  }
}
