/** The owner's own secrets: `core/secret` records whose id is one name. A
 * package's secret has the id `<authority>/<package>/<name>` and is one of
 * its settings (settings.ts).
 *
 * A value goes to the server and never comes back, so nothing here returns
 * one, and no caller keeps one in a query or a mutation. */

import { queryOptions } from "@tanstack/react-query"

import { fetchChangesPage } from "./changes"
import { walkPages } from "./compacted"
import { CORE_AUTHORITY, CORE_PACKAGE_NAME, request, rootPath } from "./http"
import { createRecord, fetchRecordsPage, patchRecord } from "./records"
import { SECRET_KIND, SECRET_NAME } from "./settings"
import type { SubstrateRecord } from "./types"
import {
  ENVIRONMENT_KIND,
  ENVIRONMENT_PROVIDER_KIND,
  GRANT_KIND,
  MCP_SERVER_KIND,
  MODEL_PROVIDER_KIND,
} from "@/lib/core-kinds"

/** What can use a secret, and the grants that say which agents reach it. */
export const SECRET_USER_KINDS: readonly string[] = [
  SECRET_KIND,
  MCP_SERVER_KIND,
  MODEL_PROVIDER_KIND,
  ENVIRONMENT_KIND,
  ENVIRONMENT_PROVIDER_KIND,
  GRANT_KIND,
]

function every(kinds: readonly string[], key: string) {
  return queryOptions({
    // Under the kinds' own list key, so whatever re-reads those lists after
    // a write re-reads this one.
    queryKey: ["records", kinds, key],
    queryFn: async ({ signal }) => {
      const { pages } = await walkPages(
        `secrets ${key}`,
        (after: string | undefined) =>
          fetchRecordsPage({ kinds: [...kinds], first: 500, after }, signal),
        (page) => page.cursor || undefined
      )
      return pages.flatMap((page) => page.records)
    },
  })
}

/** Every secret, the owner's own and the packages'. */
export const secretsQueryOptions = every([SECRET_KIND], "secrets")

/** Every record that may use a secret, and the grants. */
export const secretUsersQueryOptions = every(SECRET_USER_KINDS, "secret-users")

/** When each secret's value last changed, by record id: the newest entry of
 * the changelog that names `value`. A secret whose change lies below the
 * page read here is missing. */
export const secretChangesQueryOptions = queryOptions({
  queryKey: ["records", [SECRET_KIND], "value-changes"],
  queryFn: async ({ signal }) => {
    const page = await fetchChangesPage({
      first: 200,
      filter: { kinds: [SECRET_KIND] },
      signal,
    })
    const out: Record<string, string> = {}
    for (const change of page.changes ?? []) {
      const moved = change.payload?.properties
      if (!moved || typeof moved !== "object" || !("value" in moved)) continue
      out[change.recordId] ??= change.ts
    }
    return out
  },
})

/** Saves a new secret under an id nobody has yet. */
export function createSecret(input: {
  id: string
  name: string
  value: string
}): Promise<SubstrateRecord> {
  return createRecord(CORE_AUTHORITY, CORE_PACKAGE_NAME, SECRET_NAME, {
    id: input.id,
    ifVersion: 0,
    properties: { displayName: input.name, value: input.value },
  })
}

export function patchSecret(
  record: SubstrateRecord,
  properties: Record<string, unknown>
): Promise<SubstrateRecord> {
  return patchRecord(
    CORE_AUTHORITY,
    CORE_PACKAGE_NAME,
    SECRET_NAME,
    record.id,
    { properties, ifVersion: record.version }
  )
}

/** Has the server make an SSH key pair. The private half becomes the
 * secret's value; the public half is the record's `publicKey`. */
export function createSSHKey(input: {
  id: string
  name: string
}): Promise<unknown> {
  return request("POST", rootPath("secrets", "ssh-key"), {
    secret: input.id,
    displayName: input.name,
  })
}
