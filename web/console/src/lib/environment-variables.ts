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

/** How long a secret must be to be kept out of an answer without taking
 * ordinary words with it, and how long when it has only letters. */
const MIN_SECRET = 8
const MIN_SECRET_WORD = 16

/** Why the worker refuses a value as the secret of a variable. */
export function weakSecret(name: string, value: string): string | undefined {
  const characters = [...value.trim()]
  const min = characters.every((c) => /\p{L}/u.test(c))
    ? MIN_SECRET_WORD
    : MIN_SECRET
  return characters.length < min
    ? `The secret value of ${name} cannot be told from ordinary words, so it cannot be kept out of an answer. Use a random one of ${MIN_SECRET} characters or more, ${MIN_SECRET_WORD} when it has only letters`
    : undefined
}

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
  "OPTIND",
  "PPID",
  "UID",
  "EUID",
  "SHELLOPTS",
  "BASHOPTS",
  "BASH_VERSINFO",
])

/** Begins the names that the worker uses for itself. */
const RESERVED_PREFIX = "SUBSTRATE_"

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
        "A variable’s name starts with a letter or an underscore and has only letters, digits and underscores, 128 at most."
      )
    else if (RESERVED.has(name) || name.startsWith(RESERVED_PREFIX))
      out.set(
        row.key,
        `${name} is set by the sandbox itself. Choose another name.`
      )
    else if (seen.has(name)) out.set(row.key, `${name} is in the list twice.`)
    else if (row.kind === "secret" && !writes(row.secret))
      out.set(row.key, "Choose a secret or type a value.")
    else if (
      row.kind === "secret" &&
      row.secret.from === "typed" &&
      weakSecret(name, row.secret.value)
    )
      out.set(
        row.key,
        `${weakSecret(name, row.secret.value)}, or enter it as a plain value.`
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
