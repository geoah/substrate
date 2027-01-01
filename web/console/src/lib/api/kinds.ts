/** The KIND registry: the `kind` collection of the core package, read whole
 * (it is registry-shaped — tens of rows, changing when a bundle is imported,
 * not while a page is open) and folded into the sidebar's nav shape: every
 * authority at one flat level (repository authorities first, then the
 * substrate's own machinery), each authority holding its packages, with no
 * "System" grouping bucket.
 *
 * NOT the Registry PAGE. That surface (`/registry`, pages/registry.tsx) lists
 * bundles; this module is the vocabulary the console routes on, and it is
 * named for the collection it reads — `substrate.reamde.dev/core/kind`, since the
 * entity→record rename retired `entitykinds`. */

import { queryOptions } from "@tanstack/react-query"

import { KIND_KIND, PACKAGE_KIND, RETENTION_KIND } from "@/lib/core-kinds"
import { scalarText } from "@/lib/format"
import { rememberKindLabels } from "@/lib/kind-names"

import { walkPages } from "./compacted"
import {
  CORE_AUTHORITY,
  CORE_PACKAGE_NAME,
  request,
  rootPath,
  splitKind,
} from "./http"
import { listPath } from "./records"
import type {
  KindInfo,
  KindRetention,
  OperationalList,
  Page,
  SubstrateRecord,
  VocabularyPlan,
} from "./types"

// The registry is the core `kind` kind's records, named in `filter.kinds`.
const KINDS = "kind"
/** One page comfortably above any real registry; the fetch still follows the
 * cursor if a substrate ever outgrows it. */
const REGISTRY_PAGE = 500

/** A declaration record → the flat `KindInfo` the console routes on. The
 * record's ID is the kind reference (`<authority>/<package>/<name>`); its
 * properties carry the rest. */
function kindFromRecord(item: Record<string, unknown>): KindInfo | undefined {
  const properties = (item?.properties ?? {}) as Record<string, unknown>
  const identity = scalarText(item?.id)
  if (!identity) return undefined
  const { authority, pkg, name } = splitKind(identity)
  // THE PROPERTIES ARE THE DECLARATION. `definition` was the blob a declaration
  // row used to carry; a row's own properties are the declaration now, and the
  // blob is read only where a repository still holds one an older substrate
  // wrote.
  const legacy = properties.definition as Record<string, unknown> | undefined
  const definition = legacy ?? properties
  const names = (definition.names ?? {}) as Record<string, unknown>
  // The display label is set only when the declaration carries both forms as
  // strings, so a caller can tell "no label declared" from a partial one.
  const label = definition.label as Record<string, unknown> | undefined
  return {
    identity,
    name: scalarText(names.singular ?? properties.name, name),
    authority: scalarText(properties.authority, authority),
    package: scalarText(properties.package, pkg),
    // The declaration version is an incremental int64; 0 (absent) covers a
    // declaration written before the server versioned them.
    version: Number(properties.version) || 0,
    source: scalarText(properties.source, "builtin"),
    // A STRING or nothing — this renders as prose, and `String()` would turn a
    // malformed declaration's object into "[object Object]" on the page.
    description:
      typeof definition.description === "string" ? definition.description : "",
    ...(typeof label?.singular === "string" && typeof label?.plural === "string"
      ? { label: { singular: label.singular, plural: label.plural } }
      : {}),
    definition,
  }
}

/** The registry serves `kind` records; a bare flat `KindInfo` list is
 * also a legal shape of the same resource, so both normalize. */
export function normalizeKinds(payload: unknown): KindInfo[] {
  const raw = Array.isArray(payload)
    ? payload
    : ((payload as { kinds?: unknown[]; records?: unknown[] })?.kinds ??
      (payload as { records?: unknown[] })?.records ??
      [])
  const out: KindInfo[] = []
  for (const item of raw as Array<Record<string, unknown>>) {
    if (typeof item?.identity === "string" && typeof item?.name === "string") {
      out.push(item as unknown as KindInfo)
      continue
    }
    const kind = kindFromRecord(item)
    if (kind) out.push(kind)
  }
  return out
}

export async function fetchKinds(signal?: AbortSignal): Promise<KindInfo[]> {
  const { pages } = await walkPages(
    `${CORE_AUTHORITY}/${CORE_PACKAGE_NAME}/${KINDS}`,
    (after: string | undefined) =>
      request<Page>(
        "GET",
        listPath({
          authority: CORE_AUTHORITY,
          package: CORE_PACKAGE_NAME,
          name: KINDS,
          first: REGISTRY_PAGE,
          after,
        }),
        undefined,
        { signal }
      ),
    (page) => page.cursor || undefined
  )
  const out = pages.flatMap(normalizeKinds)
  rememberKindLabels(out)
  return out
}

/** How long each kind's history is kept here, by kind reference. */
export async function fetchRetention(
  signal?: AbortSignal
): Promise<Map<string, KindRetention>> {
  const list = await request<OperationalList<KindRetention>>(
    "GET",
    rootPath("retention"),
    undefined,
    { signal }
  )
  return new Map(list.items.map((r) => [r.kind, r]))
}

/** The key names the kinds whose writes move the answer, an override and a
 * declaration of a kind or a package, so a write of any of them through the
 * console refreshes it (recordWriteReaches). */
export const retentionQueryOptions = queryOptions({
  queryKey: ["registry", "retention", RETENTION_KIND, KIND_KIND, PACKAGE_KIND],
  queryFn: ({ signal }) => fetchRetention(signal),
  staleTime: 5 * 60_000,
})

export const kindsQueryOptions = queryOptions({
  queryKey: ["registry", "kinds"],
  queryFn: ({ signal }) => fetchKinds(signal),
  staleTime: 5 * 60_000,
})

/** One sidebar package: the authority it belongs to, its own word, and its
 * kinds, name-sorted. */
export interface PackageNav {
  authority: string
  package: string
  /** The package IDENTITY, `<authority>/<package>` — the key a route and a
   * `requires:` entry both spell. */
  identity: string
  kinds: KindInfo[]
}

/** One sidebar authority: its name and its packages, package-name-sorted. */
export interface AuthorityNav {
  authority: string
  packages: PackageNav[]
  /** Every kind under the authority, across its packages, name-sorted. */
  kinds: KindInfo[]
}

export interface KindNav {
  /** Every authority at ONE flat level — no "System" grouping bucket (owner
   * ruling: the nav lists all authorities flat, machinery included), each one
   * holding its packages. Repository-declared authorities sort first, then the
   * substrate's own machinery (substrate.reamde.dev and the authorities bundles
   * install), core leading; that ordering is purely for reading order — there
   * is no nesting between them. A repository-local kind (empty authority) is
   * grouped under "". */
  authorities: AuthorityNav[]
}

/** An authority is machinery-shaped when it is the core authority itself or
 * when every kind under it is `published`: an installed provider, whose
 * declarations only an install or an upgrade writes. It orders the flat nav
 * list, and the dashboard's Data zone reads it to stay off the machinery's
 * count probes.
 *
 * The test is "published", not "not builtin": the server writes `installed`
 * for the repository's own kinds and for every imported sample, so those are
 * the user's data, and only the seed carries `builtin`. */
export function isMachineryAuthority(
  authority: string,
  kinds: KindInfo[]
): boolean {
  if (authority === CORE_AUTHORITY) return true
  return kinds.length > 0 && kinds.every((k) => k.source === "published")
}

function byNameOf(a: KindInfo, b: KindInfo): number {
  return a.name.localeCompare(b.name)
}

/** One authority's kinds folded into its packages, package-name-sorted. */
function packagesOf(authority: string, kinds: KindInfo[]): PackageNav[] {
  const byPackage = new Map<string, KindInfo[]>()
  for (const k of kinds) {
    const list = byPackage.get(k.package)
    if (list) list.push(k)
    else byPackage.set(k.package, [k])
  }
  const out: PackageNav[] = []
  for (const [name, packageKinds] of byPackage) {
    packageKinds.sort(byNameOf)
    out.push({
      authority,
      package: name,
      identity: authority ? `${authority}/${name}` : name,
      kinds: packageKinds,
    })
  }
  return out.sort((a, b) => a.package.localeCompare(b.package))
}

export function buildKindNav(kinds: KindInfo[]): KindNav {
  const byAuthority = new Map<string, KindInfo[]>()
  for (const k of kinds) {
    const list = byAuthority.get(k.authority)
    if (list) list.push(k)
    else byAuthority.set(k.authority, [k])
  }
  const schema: AuthorityNav[] = []
  const machinery: AuthorityNav[] = []
  for (const [authority, authorityKinds] of byAuthority) {
    authorityKinds.sort(byNameOf)
    const nav = {
      authority,
      packages: packagesOf(authority, authorityKinds),
      kinds: authorityKinds,
    }
    if (isMachineryAuthority(authority, authorityKinds)) machinery.push(nav)
    else schema.push(nav)
  }
  const byName = (a: AuthorityNav, b: AuthorityNav) =>
    a.authority.localeCompare(b.authority)
  schema.sort(byName)
  // core first among machinery authorities — it is the substrate's own.
  machinery.sort(
    (a, b) =>
      Number(b.authority === CORE_AUTHORITY) -
        Number(a.authority === CORE_AUTHORITY) || byName(a, b)
  )
  return { authorities: [...schema, ...machinery] }
}

/** Takes a package over (decision 0212): a document-published package
 * becomes the owner's to edit, and its publisher's releases stop. The
 * confirmation repeats the identity, as the server requires. */
export function takeOverPackage(packageId: string): Promise<SubstrateRecord> {
  return request<SubstrateRecord>("POST", rootPath("vocabulary", "takeover"), {
    package: packageId,
    confirm: packageId,
  })
}

/** Apply declaration documents (e.g. a new core/package or core/agent)
 * through the vocabulary apply route. */
export function applyVocabulary(
  documents: Array<Record<string, unknown>>
): Promise<{ records?: SubstrateRecord[] }> {
  return request<{ records?: SubstrateRecord[] }>(
    "POST",
    rootPath("vocabulary", "apply"),
    { documents }
  )
}

export function planVocabulary(documents: Array<Record<string, unknown>>) {
  return request<VocabularyPlan>("POST", rootPath("vocabulary", "plan"), {
    documents,
  })
}
