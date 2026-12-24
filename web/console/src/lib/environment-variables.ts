/** The environment variables of an `llm/environment`: what a form holds, and
 * the limits the server and the worker hold them to
 * (`internal/machine/variables.go`). */

import type { SubstrateRecord } from "@/lib/api/types"
import { NOTHING_TYPED, writes, type SecretChoice } from "@/lib/secret-choice"
import { refId } from "@/lib/tools"

/** One row of the form. `secret` is what stands while `kind` is `secret`,
 * and `text` while it is `text`; switching keeps the other. */
export interface VariableRow {
  /** For React alone. */
  key: number
  name: string
  kind: "text" | "secret"
  text: string
  secret: SecretChoice
}

const NAME = /^[A-Za-z_][A-Za-z0-9_]{0,127}$/
const MAX = 64
const MAX_BYTES = 32 * 1024

/** The shortest secret that can be kept out of an answer. */
const MIN_SECRET_BYTES = 4

/** The names that the worker, its container or the shell sets. */
const RESERVED = new Set([
  "HOME",
  "PWD",
  "OLDPWD",
  "USER",
  "LOGNAME",
  "SHELL",
  "TMPDIR",
  "_",
  "IFS",
  "PPID",
  "UID",
  "EUID",
  "SHELLOPTS",
  "BASHOPTS",
  "BASH_VERSINFO",
])

export function variableRows(env: SubstrateRecord): VariableRow[] {
  const stored = env.properties.variables
  if (!Array.isArray(stored)) return []
  return stored.flatMap((item: unknown, key): VariableRow[] => {
    if (!item || typeof item !== "object") return []
    const { name, value, from } = item as Record<string, unknown>
    if (typeof name !== "string") return []
    const secret = refId(from)
    return [
      {
        key,
        name,
        kind: secret ? "secret" : "text",
        text: typeof value === "string" ? value : "",
        secret: secret ? { from: "saved", id: secret } : NOTHING_TYPED,
      },
    ]
  })
}

/** What is wrong with the rows, by row key, in words for the owner. The
 * empty key is about the list as a whole. */
export function variableProblems(
  rows: readonly VariableRow[]
): Map<number | "", string> {
  const out = new Map<number | "", string>()
  const seen = new Set<string>()
  const encoder = new TextEncoder()
  for (const row of rows) {
    const name = row.name.trim()
    if (!name) out.set(row.key, "Enter a name.")
    else if (!NAME.test(name))
      out.set(
        row.key,
        "Use letters, digits and underscores, and don’t start with a digit."
      )
    else if (RESERVED.has(name))
      out.set(row.key, `The sandbox sets ${name} itself. Choose another name.`)
    else if (seen.has(name)) out.set(row.key, `${name} is in the list twice.`)
    else if (row.kind === "secret" && !writes(row.secret))
      out.set(row.key, "Choose a secret or type a value.")
    else if (
      row.kind === "secret" &&
      row.secret.from === "typed" &&
      encoder.encode(row.secret.value.trim()).length < MIN_SECRET_BYTES
    )
      out.set(
        row.key,
        "Too short to be kept out of what an agent sees. Use at least 4 characters."
      )
    else if (row.kind === "text" && row.text.includes("\0"))
      out.set(row.key, "A value can’t hold a null character.")
    seen.add(name)
  }
  // The server measures what it sends: the list as JSON.
  const bytes = encoder.encode(
    JSON.stringify(
      rows.map((row) => ({
        name: row.name.trim(),
        value: row.kind === "text" ? row.text : "",
      }))
    )
  ).length
  if (rows.length > MAX) out.set("", `Keep to ${MAX} variables.`)
  else if (bytes > MAX_BYTES)
    out.set("", "Together the values may take up to 32 KB.")
  return out
}

/** The row a refusal of the server is about: the one its path or its words
 * name. */
export function refusedRow(
  rows: readonly VariableRow[],
  message: string
): VariableRow | undefined {
  const index = /variables\[(\d+)\]/.exec(message)?.[1]
  if (index !== undefined && rows[Number(index)]) return rows[Number(index)]
  const words = new Set(message.split(/[^A-Za-z0-9_]+/))
  return rows.find((row) => words.has(row.name.trim()))
}

/** Whether a worker takes an environment's variables: it marks the tools
 * that do in their input schema. */
export function takesVariables(server: SubstrateRecord): boolean {
  const tools = server.properties.discoveredTools
  return (
    Array.isArray(tools) &&
    tools.some((tool: unknown) => {
      if (!tool || typeof tool !== "object") return false
      const schema = (tool as Record<string, unknown>).inputSchema
      return (
        !!schema &&
        typeof schema === "object" &&
        (schema as Record<string, unknown>)["x-substrate-variables"] === true
      )
    })
  )
}
