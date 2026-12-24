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
  TRIGGER_KIND,
} from "@/lib/core-kinds"
import { mcpServerDetails } from "@/lib/mcp-providers"
import { modelName } from "@/lib/operator-defaults"
import { humanizeName } from "@/lib/record-schema"
import { bundleIdOf, settingNameOf } from "@/lib/settings"
import { cappedListWords, refId } from "@/lib/tools"

/** A record can refer to one of the owner's own secrets, whose id is one
 * name, and to no other. */
export function isOwnSecret(record: Pick<SubstrateRecord, "id">): boolean {
  return !record.id.includes("/")
}

/** The ids that the server makes a secret under. An older one can be spelled
 * otherwise. */
export function takesMoves(record: Pick<SubstrateRecord, "id">): boolean {
  return /^[a-z0-9][a-z0-9-]{0,62}$/.test(record.id)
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
  const name = text(record.properties.displayName)
  if (name) return name
  const setting = settingNameOf(record.id)
  // An id of the owner's own making is what they know it by.
  return setting || takesMoves(record)
    ? humanizeName(setting || record.id)
    : record.id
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

/** A name that a new secret can't have, in words for the owner. */
export class SecretNameError extends Error {}

/** The secret of `secrets` that is already called `name`. Two of one name
 * could not be told apart where one is chosen. */
export function secretCalled(
  name: string,
  secrets: readonly SubstrateRecord[]
): SubstrateRecord | undefined {
  const wanted = name.trim().toLowerCase()
  return secrets.find(
    (secret) => secretName(secret).trim().toLowerCase() === wanted
  )
}

/** `name`, or `name` with a number after it where it is taken. */
export function freeSecretName(
  name: string,
  secrets: readonly SubstrateRecord[]
): string {
  let free = name.trim()
  for (let n = 2; free && secretCalled(free, secrets); n++)
    free = `${name.trim()} ${n}`
  return free
}

/** What a typed or pasted value is saved as. The line break a paste ends with
 * is no part of a token. A private key needs its last one. */
export function cleanSecretValue(value: string): string {
  const clean = value.trim()
  return clean.includes("PRIVATE KEY") ? clean + "\n" : clean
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
  /** The name of the environment's variable that takes the value. */
  variable?: string
  /** A connection that needs no grant. */
  anyAgent?: boolean
}

function list(value: unknown): Record<string, unknown>[] {
  return Array.isArray(value)
    ? value.filter(
        (item): item is Record<string, unknown> =>
          !!item && typeof item === "object" && !Array.isArray(item)
      )
    : []
}

/** The secret a webhook trigger checks its calls with. */
function signingSecret(source: unknown): string | undefined {
  const { webhook } = (source ?? {}) as { webhook?: { signature?: unknown } }
  const { secret } = (webhook?.signature ?? {}) as { secret?: unknown }
  return refId(secret)
}

/** What a page calls a record that has or uses a secret. */
function ownerLabel(record: SubstrateRecord): string {
  switch (record.kind) {
    case SECRET_KIND:
      return bundleName(bundleIdOf(record.id))
    case MODEL_PROVIDER_KIND:
      return modelName(record)
    case TRIGGER_KIND:
      return humanizeName(record.id.split("/").at(-1) ?? record.id)
    default:
      return text(record.properties.label) || humanizeName(record.id)
  }
}

type Reference = [secret: string | undefined, as: string, variable?: string]

/** Each secret a record uses, with what for. */
function references(record: SubstrateRecord): Reference[] {
  const p = record.properties
  switch (record.kind) {
    case MCP_SERVER_KIND:
      return [
        [refId(p.authTokenFrom), "Bearer token"],
        [refId(p.oauthClientSecretFrom), "Client secret"],
        ...list(p.secretHeadersFrom).map((h): Reference => [
          refId(h.secret),
          `Header ${text(h.name)}`,
        ]),
      ]
    case MODEL_PROVIDER_KIND:
      return [[refId(p.apiKeyFrom), "API key"]]
    case ENVIRONMENT_KIND:
      return [
        [refId(p.checkoutTokenFrom), "Repository token"],
        ...list(p.variables).map((v): Reference => [
          refId(v.from),
          `Variable ${text(v.name)}`,
          text(v.name),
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
    case TRIGGER_KIND:
      return [[signingSecret(p.source), "Webhook signature"]]
    default:
      return []
  }
}

/** What uses each secret, by the secret's id. */
export function secretUses(
  records: SubstrateRecord[]
): Map<string, SecretUse[]> {
  const agents = new Map<string, string[]>()
  const environments = new Set(
    records.filter((r) => r.kind === ENVIRONMENT_KIND).map((r) => r.id)
  )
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
    // The server asks for a grant where the connection says so, and for the
    // connection of an environment.
    const anyAgent =
      record.kind === MCP_SERVER_KIND &&
      record.properties.requireGrant !== true &&
      !environments.has(record.id)
    for (const [secret, as, variable] of references(record)) {
      if (!secret) continue
      const uses = out.get(secret) ?? []
      uses.push({
        kind: record.kind,
        id: record.id,
        label: ownerLabel(record),
        as,
        // An environment and its connection share one id, and grants name
        // the connection.
        agents:
          !anyAgent &&
          (record.kind === MCP_SERVER_KIND || record.kind === ENVIRONMENT_KIND)
            ? (agents.get(record.id) ?? [])
            : [],
        ...(variable && { variable }),
        ...(anyAgent && { anyAgent }),
      })
      out.set(secret, uses)
    }
  }
  return out
}

/** The agents that reach a secret through what uses it, in words. Empty for
 * none. */
export function secretAgents(uses: readonly SecretUse[], max: number): string {
  const names = [...new Set(uses.flatMap((use) => use.agents))].sort((a, b) =>
    a.localeCompare(b)
  )
  // Beside other uses, the connection needs its name.
  const open = [
    ...new Set(
      uses
        .filter((use) => use.anyAgent)
        .map((use) => (uses.length > 1 ? use.label : "this connection"))
    ),
  ]
  const any = open.length
    ? `any agent that may use ${cappedListWords(open, max)}`
    : ""
  if (!names.length) return any ? any.replace(/^a/, "A") : ""
  return cappedListWords(names, max) + (any ? `, and ${any}` : "")
}

function bundleName(bundle: string): string {
  return humanizeName(bundle.split("/")[1] ?? bundle)
}

/** What the forms propose to call each secret of a connection. */
export function connectionSecretNames(label: string) {
  const name = label.trim() || "Connection"
  return {
    bearer: `${name} token`,
    clientSecret: `${name} client secret`,
    header: (header: string) => `${name} ${header}`.trim(),
  }
}

/** A value that a record keeps to itself and that can become a secret of the
 * owner's own. */
export interface HeldValue {
  kind: string
  id: string
  property: string
  /** Which header, where the property holds several. */
  header?: string
  /** What the record is called, and what it uses the value for. */
  label: string
  as: string
  /** The name to propose for the secret. */
  proposed: string
  /** A sandbox is reached with it. */
  sandbox: boolean
}

export function heldValues(record: SubstrateRecord): HeldValue[] {
  const p = record.properties
  const label = ownerLabel(record)
  const names = connectionSecretNames(label)
  const held = (
    property: string,
    as: string,
    proposed: string,
    header?: string
  ): HeldValue[] =>
    p[property]
      ? [
          {
            kind: record.kind,
            id: record.id,
            property,
            header,
            label,
            as,
            proposed,
            sandbox: record.kind === ENVIRONMENT_KIND || p.preset === "sandbox",
          },
        ]
      : []
  switch (record.kind) {
    case MCP_SERVER_KIND: {
      const saved = new Set(
        list(p.secretHeadersFrom).map((h) => text(h.name).toLowerCase())
      )
      return [
        ...held("authToken", "Bearer token", names.bearer),
        ...held("oauthClientSecret", "Client secret", names.clientSecret),
        ...mcpServerDetails(record)
          .secretHeaderNames.filter((name) => !saved.has(name.toLowerCase()))
          .flatMap((name) =>
            held(
              "authSecretHeaders",
              `Header ${name}`,
              names.header(name),
              name
            )
          ),
      ]
    }
    case MODEL_PROVIDER_KIND:
      return held("apiKey", "API key", `${label} API key`)
    case ENVIRONMENT_KIND:
      return held(
        "checkoutToken",
        "Repository token",
        `${label} repository token`
      )
    case SECRET_KIND:
      return bundleIdOf(record.id)
        ? held("value", secretName(record), secretName(record))
        : []
    default:
      return []
  }
}

/** The value `property` of a record, where the record holds it itself. */
export function heldValue(
  record: SubstrateRecord | undefined,
  property: string,
  header?: string
): HeldValue | undefined {
  return (
    record &&
    heldValues(record).find(
      (value) =>
        value.property === property &&
        value.header?.toLowerCase() === header?.toLowerCase()
    )
  )
}

/** A package's secret, and the package it belongs to. */
export interface PackageSecret {
  record: SubstrateRecord
  bundle: string
  packageName: string
}

/** The secrets that are neither the owner's own nor a package's, such as one
 * made for a webhook under an id of two parts. */
export function otherSecrets(records: SubstrateRecord[]): SubstrateRecord[] {
  return records.filter(
    (r) => r.kind === SECRET_KIND && !isOwnSecret(r) && !bundleIdOf(r.id)
  )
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
