import type { SubstrateClient, SubstrateRecord } from "@substrate/client"
import {
  PACKAGE_DOCUMENT_SUMMARIES,
  PACKAGE_ID,
  PACKAGE_KIND,
  packageDocuments,
  type VocabularyDocument,
} from "./documents"

declare const __SUBSTRATE_APPS_PACKAGE_STAMP__: string | undefined

const PACKAGE_CACHE_KEY = "substrate.apps.package.v1"

interface CachedPackageState {
  stamp: string
  records: Record<string, string>
}

function recordSignature(record: SubstrateRecord): string {
  const version =
    typeof record.properties?.version === "number"
      ? String(record.properties.version)
      : ""
  return `${version}:${record.createdAt ?? ""}:${record.updatedAt ?? ""}`
}

function readCachedPackageState(): CachedPackageState | null {
  try {
    if (typeof globalThis.localStorage === "undefined") return null
    const raw = globalThis.localStorage.getItem(PACKAGE_CACHE_KEY)
    if (!raw) return null
    const parsed = JSON.parse(raw) as Partial<CachedPackageState>
    if (
      typeof parsed?.stamp === "string" &&
      parsed.records &&
      typeof parsed.records === "object"
    ) {
      return { stamp: parsed.stamp, records: parsed.records }
    }
  } catch {
    // Storage may be disabled or contain corrupt JSON.
  }
  return null
}

function writeCachedPackageState(entry: CachedPackageState): void {
  try {
    if (typeof globalThis.localStorage === "undefined") return
    globalThis.localStorage.setItem(PACKAGE_CACHE_KEY, JSON.stringify(entry))
  } catch {
    // Ignore storage quota / private mode failures.
  }
}

export function clearPackageStateCache(): void {
  try {
    if (typeof globalThis.localStorage === "undefined") return
    globalThis.localStorage.removeItem(PACKAGE_CACHE_KEY)
  } catch {
    // Ignore storage failures.
  }
}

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
  signal?: AbortSignal,
  options?: { stamp?: string }
): Promise<PackageState> {
  const header = await client.record(PACKAGE_KIND, PACKAGE_ID, signal)
  if (!header) {
    return {
      state: "missing",
      ids: PACKAGE_DOCUMENT_SUMMARIES.map((d) => d.id),
    }
  }
  const stamp =
    options?.stamp ??
    (typeof __SUBSTRATE_APPS_PACKAGE_STAMP__ === "string"
      ? __SUBSTRATE_APPS_PACKAGE_STAMP__
      : "")
  const fetched = new Map<string, SubstrateRecord | null>([
    [PACKAGE_ID, header],
  ])
  if (stamp) {
    const cached = readCachedPackageState()
    if (
      cached &&
      cached.stamp === stamp &&
      cached.records[PACKAGE_ID] === recordSignature(header)
    ) {
      let allMatch = true
      for (const summary of PACKAGE_DOCUMENT_SUMMARIES.slice(1)) {
        const rec = await client.record(summary.kind, summary.id, signal)
        fetched.set(summary.id, rec)
        if (!rec || cached.records[summary.id] !== recordSignature(rec)) {
          allMatch = false
          break
        }
      }
      if (allMatch) return { state: "current" }
    }
  }

  const docs = await packageDocuments()
  const differs: string[] = []
  const signatures: Record<string, string> = {}
  for (const doc of docs) {
    const id = doc.metadata.id
    const stored = fetched.has(id)
      ? fetched.get(id)!
      : await client.record(doc.kind, id, signal)
    if (!stored || !declarationMatches(doc, stored.properties)) differs.push(id)
    else signatures[id] = recordSignature(stored)
  }
  if (differs.length) return { state: "outdated", ids: differs }
  if (stamp) writeCachedPackageState({ stamp, records: signatures })
  return { state: "current" }
}

/** Applies every document of `~/apps` in one batch. A refusal throws the
 * server's `SubstrateError`, whose `problems` say what it refused. */
export async function applyPackage(
  client: SubstrateClient,
  signal?: AbortSignal
): Promise<void> {
  clearPackageStateCache()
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
