/** Machines and the environments on them, read off records: how each
 * stands, in one word with its colour, and what the owner can do about it. */

import type { SubstrateRecord } from "@/lib/api/types"
import type { WatchStatusTone } from "@/lib/sandbox"
import { refId } from "@/lib/tools"

type Row = Pick<SubstrateRecord, "properties">

function text(value: unknown): string {
  return typeof value === "string" ? value : ""
}

function object(value: unknown): Record<string, unknown> {
  return value && typeof value === "object" && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {}
}

/** Whether a provider is a machine that runs Substrate's agent, and not
 * workers reached by an address each. */
export function isMachine(provider: Row | undefined): boolean {
  const connect = provider?.properties.connect
  return connect === "agent" || connect === "ssh"
}

export interface Standing {
  word: string
  tone: WatchStatusTone
  /** Something is under way. */
  live?: boolean
}

const PAUSED: Standing = { word: "Paused", tone: "neutral" }

/** Whether a machine that connects by itself was here before and is not now,
 * as when it is switched off. A new token makes the server forget that. */
export function isAway(machine: Row): boolean {
  const p = machine.properties
  return (
    p.connect === "agent" &&
    p.enabled === true &&
    p.status === "waiting" &&
    !!text(p.lastSeen)
  )
}

export function machineStanding(machine: Row): Standing {
  const p = machine.properties
  if (p.enabled !== true) return PAUSED
  switch (p.status) {
    case "connected":
      return { word: "Connected", tone: "ok" }
    case "confirm":
      return { word: "Confirm its key", tone: "warn" }
    case "error":
      return { word: "Not connected", tone: "bad" }
    default:
      return isAway(machine)
        ? { word: "Not connected", tone: "warn" }
        : { word: "Waiting", tone: "accent", live: true }
  }
}

/** What of an environment holds secrets that are bound to the machine and the
 * repository they were saved for. */
export type EnvironmentSecret = "variables" | "token"

/** What the owner has to save again before commands run in an environment, as
 * the server says it. */
export function environmentNeeds(env: Row): EnvironmentSecret[] {
  const { needs } = env.properties
  return Array.isArray(needs)
    ? (["variables", "token"] as const).filter((what) => needs.includes(what))
    : []
}

/** What of an environment holds secrets now. */
export function environmentSecrets(env: Row): EnvironmentSecret[] {
  const { variables, checkoutToken, checkoutTokenFrom } = env.properties
  const secret =
    Array.isArray(variables) && variables.some((v) => !!object(v).from)
  return [
    ...(secret ? (["variables"] as const) : []),
    ...(checkoutToken || checkoutTokenFrom ? (["token"] as const) : []),
  ]
}

/** "its variables and its key or token", or for several environments "their
 * variables and their keys or tokens". */
export function secretsWords(each: readonly EnvironmentSecret[][]): string {
  const all = each.flat()
  const variables = all.includes("variables")
  const token = all.includes("token")
  const whose = each.length > 1 ? "their" : "its"
  const credential = each.length > 1 ? "keys or tokens" : "key or token"
  return [variables && `${whose} variables`, token && `${whose} ${credential}`]
    .filter(Boolean)
    .join(" and ")
}

/** The server starts nothing on a paused machine, so its environments are
 * paused with it. */
export function environmentStanding(env: Row, machine: Row): Standing {
  const p = env.properties
  if (p.enabled !== true || machine.properties.enabled !== true) return PAUSED
  switch (p.status) {
    case "preparing":
      return { word: "Preparing", tone: "accent", live: true }
    case "ready":
      return environmentNeeds(env).length
        ? { word: "Needs you", tone: "warn" }
        : { word: "Ready", tone: "ok" }
    case "failed":
      return { word: "Failed", tone: "bad" }
    case "unreachable":
      return { word: "Not reachable", tone: "warn" }
    default:
      return { word: "Waiting", tone: "accent", live: true }
  }
}

/** Why a preparation failed, and the end of what it printed. The server
 * keeps both in one text with an empty line between them. */
export function preparationReport(env: Row): {
  reason: string
  output: string
} {
  const detail = text(env.properties.statusDetail).trim()
  if (env.properties.status !== "failed") return { reason: detail, output: "" }
  const cut = detail.indexOf("\n\n")
  return cut < 0
    ? { reason: detail, output: "" }
    : { reason: detail.slice(0, cut).trim(), output: detail.slice(cut + 2) }
}

export type Runtime = "docker" | "host" | "agentsubstrate"

/** Where commands can run, in the order they are offered. */
export const RUNTIMES: readonly {
  id: Runtime
  label: string
  /** What a machine must have for it, where the machine does not say. */
  needs: string
}[] = [
  {
    id: "docker",
    label: "Docker container",
    needs: "It needs Docker, which the machine’s user may use.",
  },
  {
    id: "host",
    label: "Directly on the machine",
    needs: "It needs a newer version of Substrate’s program there.",
  },
  {
    id: "agentsubstrate",
    label: "Agent Substrate",
    needs:
      "It needs Docker, and a cluster with Agent Substrate that the machine reaches.",
  },
]

export interface RuntimeReport {
  id: Runtime
  label: string
  available: boolean
  version: string
  /** Why it cannot be used, in the machine's own words. */
  detail: string
}

/** What a machine says can run there; empty until it has reported. */
export function machineRuntimes(machine: Row | undefined): RuntimeReport[] {
  const reported = object(machine?.properties.machine).runtimes
  if (!Array.isArray(reported)) return []
  return RUNTIMES.flatMap(({ id, label }) => {
    const report = reported.map(object).find((item) => item.name === id)
    return report
      ? [
          {
            id,
            label,
            available: report.available === true,
            version: text(report.version),
            detail: text(report.detail),
          },
        ]
      : []
  })
}

const GB = 1024 ** 3

function amount(bytes: unknown): string {
  if (typeof bytes !== "number" || !(bytes > 0)) return ""
  const gb = bytes / GB
  return gb >= 1024
    ? `${(gb / 1024).toFixed(1).replace(/\.0$/, "")} TB`
    : gb >= 1
      ? `${Math.round(gb)} GB`
      : "less than 1 GB"
}

/** "8 processors, 16 GB memory, 40 GB free"; empty until it reported. */
export function machineHardware(machine: Row): string {
  const m = object(machine.properties.machine)
  const memory = amount(m.memoryBytes)
  const disk = amount(m.diskFreeBytes)
  return [
    typeof m.cpus === "number" &&
      m.cpus > 0 &&
      `${m.cpus} ${m.cpus === 1 ? "processor" : "processors"}`,
    memory && `${memory} memory`,
    disk && `${disk} free`,
  ]
    .filter(Boolean)
    .join(", ")
}

const SYSTEMS: Record<string, string> = { linux: "Linux", darwin: "macOS" }
const PROCESSORS: Record<string, string> = {
  amd64: "x86-64",
  arm64: "ARM64",
}

/** "Linux on x86-64"; empty until it reported. */
export function machineSystem(machine: Row): string {
  const m = object(machine.properties.machine)
  const os = text(m.os)
  const arch = text(m.arch)
  if (!os) return ""
  const system = SYSTEMS[os] ?? os
  return arch ? `${system} on ${PROCESSORS[arch] ?? arch}` : system
}

export function agentVersion(machine: Row): string {
  return text(object(machine.properties.machine).agentVersion)
}

/** Whether a machine runs the program of another version than the server that
 * it is connected to. */
export function otherVersion(machine: Row, server: string | undefined) {
  const { enabled, status } = machine.properties
  const version = agentVersion(machine)
  return (
    enabled === true &&
    status === "connected" &&
    !!version &&
    !!server &&
    version !== server
  )
}

export interface SSHSettings {
  host: string
  port: number
  user: string
  /** The id of the secret with the private key. */
  key: string
  /** The key the owner confirmed. */
  hostKey: string
}

export function sshSettings(machine: Row | undefined): SSHSettings {
  const ssh = object(machine?.properties.ssh)
  return {
    host: text(ssh.host),
    port: typeof ssh.port === "number" ? ssh.port : 22,
    user: text(ssh.user),
    key: refId(ssh.key) ?? "",
    hostKey: text(ssh.hostKey),
  }
}

/** Where a machine finds Agent Substrate, by property of its record. */
export const CLUSTER_SETTINGS = [
  "context",
  "space",
  "registry",
  "workers",
] as const

export type ClusterSettings = Record<(typeof CLUSTER_SETTINGS)[number], string>

/** What the owner set of that; empty where the machine finds it itself. */
export function clusterSettings(machine: Row | undefined): ClusterSettings {
  const held = object(machine?.properties.agentSubstrate)
  return {
    context: text(held.context),
    space: text(held.space),
    registry: text(held.registry),
    workers: text(held.workers),
  }
}

/** A host key's fingerprint as `ssh-keygen -lf` prints it, or nothing where
 * the browser cannot compute one (a page served without encryption). */
export async function hostKeyFingerprint(key: string): Promise<string> {
  const body = key.trim().split(/\s+/)[1]
  const { subtle } = globalThis.crypto ?? {}
  if (!body || !subtle) return ""
  let bytes: Uint8Array<ArrayBuffer>
  try {
    bytes = Uint8Array.from(atob(body), (c) => c.charCodeAt(0))
  } catch {
    return ""
  }
  const sum = new Uint8Array(await subtle.digest("SHA-256", bytes))
  return "SHA256:" + btoa(String.fromCharCode(...sum)).replace(/=+$/, "")
}

/** The command that prints the fingerprint of the same key on the machine. */
export function fingerprintCommand(key: string): string {
  const type = key.trim().split(/\s+/)[0]
  const file = type.startsWith("ecdsa")
    ? "ecdsa"
    : type.includes("rsa")
      ? "rsa"
      : "ed25519"
  return `ssh-keygen -lf /etc/ssh/ssh_host_${file}_key.pub`
}

/** The command that lets a public key sign in to a machine, for the user who
 * runs it. */
export function authorizeKeyCommand(publicKey: string): string {
  const key = publicKey.trim().replaceAll("'", "")
  return `mkdir -p -m 700 ~/.ssh && echo '${key}' >> ~/.ssh/authorized_keys && chmod 600 ~/.ssh/authorized_keys`
}

/** The command that brings the program of this server to a machine that has
 * one already. It keeps the machine's token. */
export function updateCommand(server: string): string {
  return `curl -fsSL ${server}/agent/install.sh | sh`
}

/** The command that takes Substrate's program off a machine again. */
export function uninstallCommand(server: string): string {
  return `curl -fsSL ${server}/agent/install.sh | sh -s -- --uninstall`
}

/** The commands that take the program off a machine reached over SSH, as
 * `docs/machines.md` has them. The server put it there itself, where the
 * installer does not look. */
export const REMOVE_OVER_SSH = `systemctl --user stop 'substrate-agent-*'
pkill -f "$HOME/[.]substrate-agent/"
rm -rf ~/.substrate-agent
rm -f ~/.config/systemd/user/substrate-agent-* ~/.config/systemd/user/default.target.wants/substrate-agent-*`

/** Every tool an agent needs to work on a repository, from its draft to the
 * pull request. */
export const WORK_TOOLS: readonly string[] = [
  "sandbox_info",
  "workspace_preflight",
  "workspace_open",
  "workspace_read",
  "workspace_search",
  "workspace_status",
  "workspace_diff",
  "workspace_edit",
  "workspace_take",
  "workspace_checkpoint",
  "workspace_check",
  "workspace_exec",
  "workspace_cancel",
  "workspace_publish",
  "workspace_ci",
  "workspace_close",
]

/** What of that runs without a question in a chat that is on Auto. */
export const AUTOMATIC_TOOLS: readonly string[] = [
  "workspace_open",
  "workspace_check",
  "workspace_exec",
]

/** What the server notes on a record about how it stands. */
const NOTES = new Set([
  "status",
  "statusDetail",
  "statusAt",
  "needs",
  "checkoutBinding",
  "variablesBinding",
  "commit",
  "machine",
  "lastSeen",
  "offeredHostKey",
  "tokenHash",
])

/** Whether two versions of a machine or an environment differ only in how it
 * stands, so that a form opened on one may save over the other. */
export function sameSettings(a: Row, b: Row): boolean {
  const settings = (row: Row) =>
    JSON.stringify(
      Object.entries(row.properties)
        .filter(([name]) => !NOTES.has(name))
        .sort(([x], [y]) => (x < y ? -1 : 1))
    )
  return settings(a) === settings(b)
}
