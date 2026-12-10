import type { SubstrateClient } from "@substrate/client"
import {
  PACKAGE_DOCUMENT_SUMMARIES,
  PACKAGE_ID,
  PACKAGE_KIND,
  packageDocuments,
  type VocabularyDocument,
} from "./documents"

/** How the repository's `~/apps` stands against the documents this build
 * carries. `missing` is a repository without the package header, which
 * the owner has not approved yet; `outdated` one holding the package where
 * a declaration is absent or differs, which a later build added or
 * changed. Both name the declarations that differ, by id. */
export type PackageState =
  | { state: "current" }
  | { state: "missing"; ids: string[] }
  | { state: "outdated"; ids: string[] }

// The keys the server writes onto a declaration it stores, which no
// document carries; `version` is the engine's to maintain on every apply.
const SERVER_KEYS = new Set(["version", "source", "title", "declaredBy"])

/** A stored reference, `{ref: "<kind>/<id>"}`, as the id a document names:
 * the server stores an agent's `provider`, `runsOn`, tool functions and
 * granted kinds as references to the records they name, where the
 * document wrote the bare id (`"*"` for
 * `substrate.reamde.dev/core/kind/*`). A kind is three segments, and an id
 * may hold slashes of its own. */
function storedId(v: unknown): string | undefined {
  if (!v || typeof v !== "object" || Array.isArray(v)) return undefined
  const entries = Object.entries(v as Record<string, unknown>)
  if (entries.length !== 1 || entries[0][0] !== "ref") return undefined
  const ref = entries[0][1]
  if (typeof ref !== "string") return undefined
  const segments = ref.split("/")
  return segments.length > 3 ? segments.slice(3).join("/") : undefined
}

/** JSON with its object keys sorted and stored references read as ids, so
 * two values compare by content. */
function canonical(value: unknown): string {
  return JSON.stringify(value, (_key, v: unknown) => {
    const id = storedId(v)
    if (id !== undefined) return id
    return v && typeof v === "object" && !Array.isArray(v)
      ? Object.fromEntries(
          Object.entries(v as Record<string, unknown>).sort(([a], [b]) =>
            a < b ? -1 : a > b ? 1 : 0
          )
        )
      : v
  })
}

/** Whether a stored declaration's properties hold what a document says:
 * every key the document names, equal, the server's own keys aside. An
 * apply merges and never prunes, so a key the stored row has beyond them
 * is not a difference an apply could settle. */
export function declarationMatches(
  doc: VocabularyDocument,
  stored: Record<string, unknown>
): boolean {
  return Object.entries(doc.data).every(
    ([key, value]) =>
      SERVER_KEYS.has(key) || canonical(stored[key]) === canonical(value)
  )
}

/** Reads every declaration of `~/apps` and compares it with
 * `packageDocuments()`. The package header is the owner's approval: once
 * it is there, a declaration a later build added (the builder agent) is an
 * update, not a second install to ask about. */
export async function readPackageState(
  client: SubstrateClient,
  signal?: AbortSignal
): Promise<PackageState> {
  const header = await client.record(PACKAGE_KIND, PACKAGE_ID, signal)
  if (!header) {
    return {
      state: "missing",
      ids: PACKAGE_DOCUMENT_SUMMARIES.map((d) => d.id),
    }
  }
  const docs = await packageDocuments()
  const differs: string[] = []
  for (const [i, doc] of docs.entries()) {
    const stored =
      i === 0 ? header : await client.record(doc.kind, doc.metadata.id, signal)
    if (!stored || !declarationMatches(doc, stored.properties))
      differs.push(doc.metadata.id)
  }
  if (differs.length) return { state: "outdated", ids: differs }
  return { state: "current" }
}

/** Applies every document of `~/apps` in one batch. A refusal throws the
 * server's `SubstrateError`, whose `problems` say what it refused. */
export async function applyPackage(
  client: SubstrateClient,
  signal?: AbortSignal
): Promise<void> {
  await client.send("POST", "api/v1/vocabulary/apply", {
    body: { documents: await packageDocuments() },
    signal,
  })
}

/** Reads how `~/apps` stands and applies it when it is missing or differs.
 * Answers the state it found before applying. */
export async function ensurePackage(
  client: SubstrateClient,
  signal?: AbortSignal
): Promise<PackageState> {
  const found = await readPackageState(client, signal)
  if (found.state !== "current") await applyPackage(client, signal)
  return found
}
