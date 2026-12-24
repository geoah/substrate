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
  type SecretChoice,
} from "@/lib/secret-choice"
import { secretRef } from "@/lib/secrets"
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

/** The secret headers of a stored connection, by name. */
function storedHeaders(record: SubstrateRecord): Record<string, SecretChoice> {
  const out: Record<string, SecretChoice> = {}
  for (const name of mcpServerDetails(record).secretHeaderNames)
    out[name] = { from: "kept" }
  const from = record.properties.secretHeadersFrom
  for (const item of Array.isArray(from) ? (from as unknown[]) : []) {
    if (!item || typeof item !== "object") continue
    const { name, secret } = item as Record<string, unknown>
    const id = refId(secret)
    if (typeof name === "string" && id) out[name] = { from: "saved", id }
  }
  return out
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
        ? [[h.name, h.secret.ref]]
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
    named,
    setHeader: (name: string, choice: SecretChoice) =>
      setNamed((held) => ({ ...held, [name]: choice })),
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
        for (const name of headerNames)
          headers.push({
            name,
            secret: await saved.settle(
              named[name] ?? NOTHING_TYPED,
              secretNames(label).header(name),
              (choice) => setNamed((held) => ({ ...held, [name]: choice }))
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
                    secretNames(label).header(name),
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
                secretNames(label).bearer,
                setBearer
              )
            : undefined,
        clientSecret:
          authType === "oauth2"
            ? await saved.settle(
                changed(clientSecret, "oauthClientSecret"),
                secretNames(label).clientSecret,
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

/** What the form proposes to call each secret of a connection. */
export function secretNames(label: string) {
  const name = label.trim() || "Connection"
  return {
    bearer: `${name} token`,
    clientSecret: `${name} client secret`,
    header: (header: string) => `${name} ${header}`.trim(),
  }
}
