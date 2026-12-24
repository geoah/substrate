/** The owner's own secrets, read off records: what each is called, what uses
 * it, and which agents reach it through that. */

import { agentName } from "@/lib/actor-identity"
import { hasFeature } from "@/lib/api/discovery"
import { SECRET_KIND } from "@/lib/api/settings"
import type { SubstrateRecord } from "@/lib/api/types"
import {
  ENVIRONMENT_KIND,
  ENVIRONMENT_PROVIDER_KIND,
  GRANT_KIND,
  MCP_SERVER_KIND,
  MODEL_PROVIDER_KIND,
} from "@/lib/core-kinds"
import { humanizeName } from "@/lib/record-schema"
import { bundleIdOf, settingNameOf } from "@/lib/settings"
import { refId } from "@/lib/tools"

/** The id of a secret of the owner's own; the server refuses any other. */
const OWN_ID = /^[a-z0-9][a-z0-9-]{0,62}$/

export function isOwnSecret(record: Pick<SubstrateRecord, "id">): boolean {
  return OWN_ID.test(record.id)
}

/** Whether the server saves secrets and opens one where a record refers to
 * it. A console bundled in an app also meets servers that don't. */
export function savesSecrets(
  server: Parameters<typeof hasFeature>[0]
): boolean {
  return hasFeature(server, "secrets", 1)
}

function text(value: unknown): string {
  return typeof value === "string" ? value : ""
}

export function secretName(record: SubstrateRecord): string {
  return (
    text(record.properties.displayName) ||
    humanizeName(settingNameOf(record.id) || record.id)
  )
}

export function publicKeyOf(record: SubstrateRecord): string {
  return text(record.properties.publicKey)
}

/** An id for a secret called `name`, which none of `taken` has. */
export function secretIdFor(name: string, taken: Iterable<string>): string {
  const used = new Set(taken)
  const base =
    name
      .normalize("NFKD")
      .replace(/\p{M}+/gu, "")
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, "-")
      .slice(0, 56)
      .replace(/^-+|-+$/g, "") || "secret"
  let id = base
  for (let n = 2; used.has(id); n++) id = `${base}-${n}`
  return id
}

export function secretRef(id: string): string {
  return `${SECRET_KIND}/${id}`
}

/** One record that uses a secret. */
export interface SecretUse {
  kind: string
  id: string
  /** The user's own name: "GitHub tools". */
  label: string
  /** What it uses the secret for: "Bearer token". */
  as: string
  /** The agents with a grant on it. */
  agents: string[]
}

function list(value: unknown): Record<string, unknown>[] {
  return Array.isArray(value)
    ? value.filter(
        (item): item is Record<string, unknown> =>
          !!item && typeof item === "object" && !Array.isArray(item)
      )
    : []
}

/** Each secret a record uses, with what for. */
function references(record: SubstrateRecord): [string | undefined, string][] {
  const p = record.properties
  switch (record.kind) {
    case MCP_SERVER_KIND:
      return [
        [refId(p.authTokenFrom), "Bearer token"],
        [refId(p.oauthClientSecretFrom), "Client secret"],
        ...list(p.secretHeadersFrom).map((h): [string | undefined, string] => [
          refId(h.secret),
          `Header ${text(h.name)}`,
        ]),
      ]
    case MODEL_PROVIDER_KIND:
      return [[refId(p.apiKeyFrom), "API key"]]
    case ENVIRONMENT_KIND:
      return [
        [refId(p.checkoutTokenFrom), "Repository token"],
        ...list(p.variables).map((v): [string | undefined, string] => [
          refId(v.from),
          `Variable ${text(v.name)}`,
        ]),
      ]
    case ENVIRONMENT_PROVIDER_KIND: {
      const ssh = p.ssh
      return ssh && typeof ssh === "object" && "key" in ssh
        ? [[refId(ssh.key), "SSH key"]]
        : []
    }
    case SECRET_KIND:
      return [[refId(p.valueFrom), secretName(record)]]
    default:
      return []
  }
}

/** What uses each secret, by the secret's id. */
export function secretUses(
  records: SubstrateRecord[]
): Map<string, SecretUse[]> {
  const agents = new Map<string, string[]>()
  for (const grant of records) {
    if (grant.kind !== GRANT_KIND || grant.deletedAt) continue
    const target = refId(grant.properties.provider)
    const agent = refId(grant.properties.agent)
    const tools = grant.properties.tools
    if (!target || !agent || !Array.isArray(tools) || !tools.length) continue
    const names = agents.get(target) ?? []
    const name = agentName(agent)
    if (!names.includes(name)) names.push(name)
    agents.set(target, names)
  }
  const out = new Map<string, SecretUse[]>()
  for (const record of records) {
    if (record.deletedAt) continue
    for (const [secret, as] of references(record)) {
      if (!secret) continue
      const uses = out.get(secret) ?? []
      uses.push({
        kind: record.kind,
        id: record.id,
        label:
          record.kind === SECRET_KIND
            ? bundleName(bundleIdOf(record.id))
            : text(record.properties.label) || humanizeName(record.id),
        as,
        // An environment and its connection share one id, and grants name
        // the connection.
        agents:
          record.kind === MCP_SERVER_KIND || record.kind === ENVIRONMENT_KIND
            ? (agents.get(record.id) ?? [])
            : [],
      })
      out.set(secret, uses)
    }
  }
  return out
}

/** The agents that reach a secret through what uses it. */
export function secretAgents(uses: readonly SecretUse[]): string[] {
  return [...new Set(uses.flatMap((use) => use.agents))].sort((a, b) =>
    a.localeCompare(b)
  )
}

function bundleName(bundle: string): string {
  return humanizeName(bundle.split("/")[1] ?? bundle)
}

/** A package's secret, and the package it belongs to. */
export interface PackageSecret {
  record: SubstrateRecord
  bundle: string
  packageName: string
}

export function packageSecrets(records: SubstrateRecord[]): PackageSecret[] {
  return records
    .filter((r) => r.kind === SECRET_KIND && bundleIdOf(r.id))
    .map((record) => ({
      record,
      bundle: bundleIdOf(record.id),
      packageName: bundleName(bundleIdOf(record.id)),
    }))
    .sort(
      (a, b) =>
        a.packageName.localeCompare(b.packageName) ||
        secretName(a.record).localeCompare(secretName(b.record))
    )
}
