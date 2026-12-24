/** New records whose id follows the name their owner gives them. */

import { splitKind } from "./http"
import { createRecord } from "./records"
import { ApiError, type SubstrateRecord } from "./types"
import { idFromName } from "@/lib/name-id"

/** Makes something under an id that follows `name` and is not `taken`. A
 * removed record keeps its id, which no list shows, so a refused id makes
 * room for the next, unless `refused` throws. */
export async function underFreeId<T>(
  name: string,
  taken: Iterable<string>,
  fallback: string,
  make: (id: string) => Promise<T>,
  refused?: () => Promise<void>
): Promise<T> {
  const used = new Set(taken)
  for (let left = 20; ; left--) {
    const id = idFromName(name, used, fallback)
    try {
      return await make(id)
    } catch (error) {
      if (!(error instanceof ApiError) || error.code !== "conflict" || !left)
        throw error
      used.add(id)
      await refused?.()
    }
  }
}

/** Creates a record under such an id. */
export function createNamed(
  kind: string,
  name: string,
  taken: Iterable<string>,
  fallback: string,
  properties: Record<string, unknown>
): Promise<SubstrateRecord> {
  const { authority, pkg, name: kindName } = splitKind(kind)
  return underFreeId(name, taken, fallback, (id) =>
    createRecord(authority, pkg, kindName, { id, ifVersion: 0, properties })
  )
}
