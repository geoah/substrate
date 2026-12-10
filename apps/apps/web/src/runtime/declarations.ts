import { SubstrateClient, parseKind } from "@substrate/client"

/** One declared property of a kind, as its declaration record holds it. */
export interface PropertyDeclaration {
  type: string
  /** The kind a reference points at. */
  kind?: string
  repeated?: boolean
  values?: unknown[]
}

/** What the tools read of a kind's declaration: its purpose and its
 * properties. */
export interface KindDeclaration {
  kind: string
  /** `primary`, `supporting` or `internal`; an undeclared purpose reads as
   * `primary`. */
  purpose: string
  properties: Record<string, PropertyDeclaration>
}

export const KIND_KIND = "substrate.reamde.dev/core/kind"
const PROPERTY_TYPE_KIND = "substrate.reamde.dev/core/propertytype"

// Built-in datatypes from internal/vocabulary/types.go (`builtinKinds` + object, reference).
// Anything else names a `substrate.reamde.dev/core/propertytype` refinement whose
// `base` gives the underlying datatype for coercion and *Number enrichment.
const BUILTIN_DATATYPES = new Set([
  "blobref",
  "bool",
  "date",
  "datetime",
  "decimal",
  "digest",
  "duration",
  "email",
  "enum",
  "float",
  "int",
  "json",
  "markdown",
  "money",
  "object",
  "phone",
  "quantity",
  "recurrence",
  "reference",
  "secret",
  "state",
  "string",
  "text",
  "timezone",
  "url",
])

/** A refusal the runtime makes itself, before anything is sent. */
export class ToolRefusal extends Error {
  constructor(message: string) {
    super(message)
    this.name = "ToolRefusal"
  }
}

// Kept per client for the page's life, so every program and preview a page
// draws reads a kind's declaration once. A miss is never kept: the builder
// may declare the kind a moment after a program first asks for it.
const caches = new WeakMap<
  SubstrateClient,
  Map<string, Promise<KindDeclaration>>
>()

const propertyTypeCaches = new WeakMap<
  SubstrateClient,
  Map<string, Promise<{ base: string; values?: unknown[] } | null>>
>()

function resolvePropertyTypeId(kind: string, typeName: string): string {
  if (parseKind(typeName)) return typeName
  const parsed = parseKind(kind)
  if (!parsed) return typeName
  return `${parsed.authority}/${parsed.package}/${typeName}`
}

async function resolveCustomPropertyType(
  client: SubstrateClient,
  kind: string,
  typeName: string,
  fresh?: boolean
): Promise<{ base: string; values?: unknown[] }> {
  if (!typeName || BUILTIN_DATATYPES.has(typeName)) return { base: typeName }
  let ptCache = propertyTypeCaches.get(client)
  if (!ptCache)
    propertyTypeCaches.set(
      client,
      (ptCache = new Map<
        string,
        Promise<{ base: string; values?: unknown[] } | null>
      >())
    )

  let current = typeName
  let values: unknown[] | undefined
  const seen = new Set<string>()
  for (let hop = 0; hop < 8; hop++) {
    if (!current || BUILTIN_DATATYPES.has(current)) break
    const id = resolvePropertyTypeId(kind, current)
    if (seen.has(id)) break
    seen.add(id)
    let pending = fresh ? undefined : ptCache.get(id)
    if (!pending) {
      pending = client
        .record(PROPERTY_TYPE_KIND, id)
        .then((rec) => {
          if (!rec) {
            if (ptCache.get(id) === pending) ptCache.delete(id)
            return null
          }
          const base =
            typeof rec.properties.base === "string" ? rec.properties.base : ""
          const ptValues = Array.isArray(rec.properties.values)
            ? rec.properties.values
            : undefined
          return base ? { base, values: ptValues } : null
        })
        .catch(() => {
          if (ptCache.get(id) === pending) ptCache.delete(id)
          return null
        })
      ptCache.set(id, pending)
    }
    const resolved = await pending
    if (!resolved) break
    if (!values && resolved.values) values = resolved.values
    current = resolved.base
    if (BUILTIN_DATATYPES.has(current)) return { base: current, values }
  }
  return { base: typeName, ...(values ? { values } : {}) }
}

async function readDeclaration(
  client: SubstrateClient,
  value: Record<string, unknown>,
  kind: string,
  fresh?: boolean
): Promise<KindDeclaration> {
  const props = value.properties
  const properties = Object.create(null) as Record<string, PropertyDeclaration>
  if (props && typeof props === "object" && !Array.isArray(props)) {
    const entries = await Promise.all(
      Object.entries(props).map(async ([name, raw]) => {
        if (!raw || typeof raw !== "object") return null
        const p = raw as Record<string, unknown>
        const rawType = typeof p.type === "string" ? p.type : ""
        const resolved = await resolveCustomPropertyType(
          client,
          kind,
          rawType,
          fresh
        )
        const decl: PropertyDeclaration = {
          type: resolved.base,
          kind: typeof p.kind === "string" ? p.kind : undefined,
          repeated: p.repeated === true,
          values: Array.isArray(p.values) ? p.values : resolved.values,
        }
        return [name, decl] as const
      })
    )
    for (const entry of entries) {
      if (entry) properties[entry[0]] = entry[1]
    }
  }
  return {
    kind,
    purpose: typeof value.purpose === "string" ? value.purpose : "primary",
    properties,
  }
}

/** The declaration of a kind a built app may touch, or a `ToolRefusal`:
 * for a name that is not a kind reference in full, for a kind the
 * repository does not declare, and for an `internal` kind (tokens, agents,
 * threads, provider rows, the apps themselves), which no built app reads
 * or writes whatever its program says. `fresh` reads the declaration
 * again, for a property the kept one lacks: the builder may have just
 * added it. */
export async function declarationOf(
  client: SubstrateClient,
  kind: unknown,
  tool: string,
  options: { fresh?: boolean } = {}
): Promise<KindDeclaration> {
  if (typeof kind !== "string" || kind === "")
    throw new ToolRefusal(
      `${tool} needs a kind, named in full, such as ~/library/book.`
    )
  if (!parseKind(kind))
    throw new ToolRefusal(
      `${kind} is not a kind named in full: <authority>/<package>/<name>, such as ~/library/book.`
    )
  let cache = caches.get(client)
  if (!cache)
    caches.set(client, (cache = new Map<string, Promise<KindDeclaration>>()))
  let pending = options.fresh ? undefined : cache.get(kind)
  if (!pending) {
    pending = client.record(KIND_KIND, kind).then((record) => {
      if (!record) {
        cache.delete(kind)
        throw new ToolRefusal(`${kind} is not a kind this repository declares.`)
      }
      return readDeclaration(client, record.properties, kind, options.fresh)
    })
    cache.set(kind, pending)
    // A failed read is not a fact about the kind: the next call reads again.
    pending.catch(() => {
      if (cache.get(kind) === pending) cache.delete(kind)
    })
  }
  const declaration = await pending
  if (declaration.purpose === "internal")
    throw new ToolRefusal(
      `${kind} is internal to the substrate, and a built app never reads or writes it.`
    )
  return declaration
}
