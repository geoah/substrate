/** What the form for a code repository holds, and what it writes. */

import type { SubstrateRecord } from "@/lib/api/types"
import {
  catalogText,
  githubSlug,
  repositoryDirectory,
} from "@/lib/sandbox-catalog"

/** The commands and notes of a repository, by property. */
export const REPOSITORY_TEXTS = [
  "setupCommand",
  "checkCommand",
  "startCommand",
  "instructions",
  "setup",
  "check",
] as const

/** How many bytes the program on a machine takes for each command
 * (`agentenvironment.go`, `validEnvironment`). The server takes more. */
const COMMAND_BYTES: Partial<Record<RepositoryText, number>> = {
  setupCommand: 8 * 1024,
  checkCommand: 4 * 1024,
  startCommand: 4 * 1024,
}

/** What is wrong with a command that is longer than a machine takes. */
export function commandProblem(
  name: RepositoryText,
  command: string
): string | undefined {
  const most = COMMAND_BYTES[name]
  if (!most) return undefined
  const bytes = new TextEncoder().encode(command.trim()).length
  if (bytes <= most) return undefined
  return `This command is too long: ${bytes.toLocaleString("en")} bytes, and a machine takes ${most.toLocaleString("en")} at most. Put it in a script in the repository and run that here.`
}

export type RepositoryText = (typeof REPOSITORY_TEXTS)[number]

export interface RepositoryFields extends Record<RepositoryText, string> {
  address: string
  base: string
  /** Empty while the repository's own name stands for it. */
  label: string
  scope: "all" | "folder"
  directory: string
  /** One path per line. */
  setupInputs: string
  setupMinutes: string
}

export function repositoryFields(row?: SubstrateRecord): RepositoryFields {
  const directory = catalogText(row, "directory")
  const inputs = row?.properties.setupInputs
  const minutes = row?.properties.setupMinutes
  const label = catalogText(row, "label")
  const address = catalogText(row, "repository")
  const texts = Object.fromEntries(
    REPOSITORY_TEXTS.map((name) => [name, catalogText(row, name)])
  ) as Record<RepositoryText, string>
  return {
    ...texts,
    address,
    base: catalogText(row, "base") || "main",
    label: label === address ? "" : label,
    scope: directory && directory !== "." ? "folder" : "all",
    directory: directory === "." ? "" : directory,
    setupInputs: Array.isArray(inputs) ? inputs.join("\n") : "",
    setupMinutes: typeof minutes === "number" ? String(minutes) : "",
  }
}

/** Lines of text without the empty ones. */
export function lines(text: string): string[] {
  return text
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean)
}

/** Whether the form names other code than the record `row`: what a draft
 * stands on. */
export function changesCheckout(
  fields: RepositoryFields,
  row: SubstrateRecord
): boolean {
  const saved = repositoryFields(row)
  const scope = (f: RepositoryFields) =>
    f.scope === "folder" ? f.directory.trim() : "."
  const slug = githubSlug(fields.address)
  return (
    (slug || fields.address.trim()) !== saved.address ||
    fields.base.trim() !== saved.base ||
    scope(fields) !== scope(saved)
  )
}

/** The properties to write, or an error in words for the owner. For the
 * record `row` these are only the ones that were changed in the form, and
 * what it emptied is removed: a command that only lost its last line break
 * would prepare each environment anew. */
export function repositoryProperties(
  fields: RepositoryFields,
  row?: SubstrateRecord
): Record<string, unknown> {
  const slug = githubSlug(fields.address)
  if (!slug)
    throw new Error(
      "Enter the repository as owner/name or paste its GitHub link."
    )
  if (!fields.base.trim()) throw new Error("Enter the branch to start from.")
  const scope = new FormData()
  scope.set("scope", fields.scope)
  scope.set("directory", fields.directory.trim())
  const minutes = fields.setupMinutes.trim()
  if (minutes && !(Number(minutes) >= 1 && Number(minutes) <= 180))
    throw new Error("Setting up may take from 1 to 180 minutes.")
  for (const name of REPOSITORY_TEXTS) {
    const problem = commandProblem(name, fields[name])
    if (problem) throw new Error(problem)
  }
  const out: Record<string, unknown> = {
    label: fields.label.trim() || slug,
    repository: slug,
    base: fields.base.trim(),
    directory: repositoryDirectory(scope),
  }
  const optional: Record<string, unknown> = {
    setupMinutes: minutes ? Math.round(Number(minutes)) : undefined,
  }
  const inputs = lines(fields.setupInputs)
  optional.setupInputs = inputs.length ? inputs : undefined
  for (const name of REPOSITORY_TEXTS)
    optional[name] = fields[name].trim() || undefined
  for (const [name, value] of Object.entries(optional))
    if (value !== undefined) out[name] = value
    else if (row?.properties[name] !== undefined) out[name] = null
  if (!row) return out
  const saved = repositoryFields(row)
  const from: Partial<Record<string, (keyof RepositoryFields)[]>> = {
    label: ["label", "address"],
    repository: ["address"],
    directory: ["scope", "directory"],
  }
  return Object.fromEntries(
    Object.entries(out).filter(([name]) =>
      (from[name] ?? [name as keyof RepositoryFields]).some(
        (field) => fields[field] !== saved[field]
      )
    )
  )
}
