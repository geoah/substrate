/** The secrets of one MCP connection's form: its bearer token, its OAuth
 * client secret and its headers. Setting a connection up and editing one
 * share it. */

import { useState } from "react"

import { useSavedSecrets, type SettledSecret } from "@/hooks/use-saved-secrets"
import type { SubstrateRecord } from "@/lib/api/types"
import { mcpServerDetails } from "@/lib/mcp-providers"
import {
  NOTHING_TYPED,
  storedChoice,
  writes,
  type SecretChoice,
} from "@/lib/secret-choice"
import { connectionSecretNames, secretRef } from "@/lib/secrets"
import { refId } from "@/lib/tools"

/** One header added by hand. */
export interface HeaderDraft {
  name: string
  /** The value of a header that is no secret. */
  text: string
  /** Set for a header whose value is secret. */
  secret?: SecretChoice
}

export type SettledHeader =
  { name: string; text: string } | { name: string; secret: SettledSecret }

export interface SettledConnection {
  bearer: SettledSecret
  clientSecret: SettledSecret
  headers: SettledHeader[]
  /** The headers from saved secrets are the ones the connection has. */
  sameSavedHeaders: boolean
}

export const NEW_HEADER: HeaderDraft = {
  name: "",
  text: "",
  secret: NOTHING_TYPED,
}

/** Two spellings of a header's name are one header. */
const headerKey = (name: string) => name.trim().toLowerCase()

/** The headers of a connection that come from saved secrets. */
export function headersFromSecrets(
  record: SubstrateRecord
): { name: string; id: string }[] {
  const from = record.properties.secretHeadersFrom
  return (Array.isArray(from) ? (from as unknown[]) : []).flatMap((item) => {
    if (!item || typeof item !== "object") return []
    const { name, secret } = item as Record<string, unknown>
    const id = refId(secret)
    return typeof name === "string" && id ? [{ name, id }] : []
  })
}

/** The secret headers of a stored connection, by key. */
function storedHeaders(record: SubstrateRecord): Record<string, SecretChoice> {
  const out: Record<string, SecretChoice> = {}
  for (const name of mcpServerDetails(record).secretHeaderNames)
    out[headerKey(name)] = { from: "kept" }
  for (const { name, id } of headersFromSecrets(record))
    out[headerKey(name)] = { from: "saved", id }
  return out
}

/** The secret headers a form asks for: those its template names, then those
 * the connection has. */
export function secretHeaderFields<T extends { name: string; label: string }>(
  template: readonly T[],
  record: SubstrateRecord
): (T | { name: string; label: string })[] {
  const out = new Map<string, T | { name: string; label: string }>()
  for (const header of template) out.set(headerKey(header.name), header)
  for (const name of [
    ...mcpServerDetails(record).secretHeaderNames,
    ...headersFromSecrets(record).map((header) => header.name),
  ])
    if (!out.has(headerKey(name)))
      out.set(headerKey(name), { name, label: name })
  return [...out.values()]
}

function plainHeaders(record: SubstrateRecord): HeaderDraft[] {
  return mcpServerDetails(record).headers.map((h) => ({
    name: h.name,
    text: h.value,
  }))
}

/** The names and references of the headers that come from saved secrets. */
function savedHeaders(headers: SettledHeader[]): string[][] {
  return headers
    .flatMap((h) =>
      "secret" in h && h.secret && "ref" in h.secret
        ? [[headerKey(h.name), h.secret.ref]]
        : []
    )
    .sort()
}

/** `headers` are the empty rows a new connection starts with. */
export function useConnectionSecrets(
  record?: SubstrateRecord,
  headers: HeaderDraft[] = []
) {
  const saved = useSavedSecrets()
  const [bearer, setBearer] = useState<SecretChoice>(() =>
    record ? storedChoice(record, "authToken") : NOTHING_TYPED
  )
  const [clientSecret, setClientSecret] = useState<SecretChoice>(() =>
    record ? storedChoice(record, "oauthClientSecret") : NOTHING_TYPED
  )
  const [named, setNamed] = useState(() =>
    record ? storedHeaders(record) : {}
  )
  const [custom, setCustom] = useState<HeaderDraft[]>(() =>
    record ? plainHeaders(record) : headers
  )
  /** What is chosen, unless the connection uses that saved secret already. */
  const changed = (choice: SecretChoice, property: string): SecretChoice => {
    const stored = record && storedChoice(record, property)
    return choice.from === "saved" &&
      stored?.from === "saved" &&
      stored.id === choice.id
      ? { from: "kept" }
      : choice
  }
  return {
    saved,
    record,
    bearer,
    setBearer,
    clientSecret,
    setClientSecret,
    /** Saving gives the connection another client secret. */
    newClientSecret: writes(changed(clientSecret, "oauthClientSecret")),
    header: (name: string) => named[headerKey(name)] ?? NOTHING_TYPED,
    setHeader: (name: string, choice: SecretChoice) =>
      setNamed((held) => ({ ...held, [headerKey(name)]: choice })),
    custom,
    setCustom,
    /** Back to an empty form, for another template. */
    clear: (headers: HeaderDraft[]) => {
      setBearer(NOTHING_TYPED)
      setClientSecret(NOTHING_TYPED)
      setNamed({})
      setCustom(headers)
    },
    /** Shows what the connection holds after a save. */
    load: (stored: SubstrateRecord) => {
      setBearer(storedChoice(stored, "authToken"))
      setClientSecret(storedChoice(stored, "oauthClientSecret"))
      setNamed(storedHeaders(stored))
      setCustom(plainHeaders(stored))
    },
    /** Saves what is to be a secret of its own, and says what the
     * connection stores. Only the kind of authentication in use counts. A
     * saved secret that the connection already uses is left out: the server
     * withdraws it when the connection moves to another host, unless the same
     * write names it. */
    settle: async (
      authType: string,
      label: string,
      headerNames: string[]
    ): Promise<SettledConnection> => {
      const headers: SettledHeader[] = []
      if (authType === "headers") {
        const stored = record ? storedHeaders(record) : {}
        // The list of headers is written whole, so one left empty is named
        // as it stands.
        const chosen = (key: string): SecretChoice => {
          const choice = named[key] ?? NOTHING_TYPED
          return writes(choice) ? choice : (stored[key] ?? choice)
        }
        for (const name of headerNames)
          headers.push({
            name,
            secret: await saved.settle(
              chosen(headerKey(name)),
              connectionSecretNames(label).header(name),
              (choice) =>
                setNamed((held) => ({ ...held, [headerKey(name)]: choice }))
            ),
          })
        for (const [index, header] of custom.entries()) {
          const name = header.name.trim()
          if (!name) continue
          headers.push(
            header.secret
              ? {
                  name,
                  secret: await saved.settle(
                    header.secret,
                    connectionSecretNames(label).header(name),
                    (secret) =>
                      setCustom((held) =>
                        held.map((h, i) => (i === index ? { ...h, secret } : h))
                      )
                  ),
                }
              : { name, text: header.text }
          )
        }
      }
      return {
        bearer:
          authType === "bearer"
            ? await saved.settle(
                changed(bearer, "authToken"),
                connectionSecretNames(label).bearer,
                setBearer
              )
            : undefined,
        clientSecret:
          authType === "oauth2"
            ? await saved.settle(
                changed(clientSecret, "oauthClientSecret"),
                connectionSecretNames(label).clientSecret,
                setClientSecret
              )
            : undefined,
        headers,
        sameSavedHeaders:
          !!record &&
          JSON.stringify(savedHeaders(headers)) ===
            JSON.stringify(
              Object.entries(storedHeaders(record))
                .flatMap(([name, choice]) =>
                  choice.from === "saved" ? [[name, secretRef(choice.id)]] : []
                )
                .sort()
            ),
      }
    },
  }
}

export type ConnectionSecrets = ReturnType<typeof useConnectionSecrets>
