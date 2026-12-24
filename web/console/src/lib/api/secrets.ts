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
import { ApiError, type SubstrateRecord } from "./types"
import {
  ENVIRONMENT_KIND,
  ENVIRONMENT_PROVIDER_KIND,
  GRANT_KIND,
  MCP_SERVER_KIND,
  MODEL_PROVIDER_KIND,
  TRIGGER_KIND,
} from "@/lib/core-kinds"
import {
  isOwnSecret,
  secretCalled,
  secretIdFor,
  SecretNameError,
} from "@/lib/secrets"

/** What can use a secret, and the grants that say which agents reach it. */
export const SECRET_USER_KINDS: readonly string[] = [
  SECRET_KIND,
  MCP_SERVER_KIND,
  MODEL_PROVIDER_KIND,
  ENVIRONMENT_KIND,
  ENVIRONMENT_PROVIDER_KIND,
  TRIGGER_KIND,
  GRANT_KIND,
]

async function readEvery(
  kinds: readonly string[],
  key: string,
  signal?: AbortSignal
): Promise<SubstrateRecord[]> {
  const { pages } = await walkPages(
    `secrets ${key}`,
    (after: string | undefined) =>
      fetchRecordsPage({ kinds: [...kinds], first: 500, after }, signal),
    (page) => page.cursor || undefined
  )
  return pages.flatMap((page) => page.records)
}

function every(kinds: readonly string[], key: string) {
  return queryOptions({
    // Under the kinds' own list key, so whatever re-reads those lists after
    // a write re-reads this one.
    queryKey: ["records", kinds, key],
    queryFn: ({ signal }) => readEvery(kinds, key, signal),
  })
}

/** Every secret, the owner's own and the packages'. */
export const secretsQueryOptions = every([SECRET_KIND], "secrets")

/** Every record that may use a secret, and the grants. */
export const secretUsersQueryOptions = every(SECRET_USER_KINDS, "secret-users")

/** When each secret's value last changed, by record id: the newest entry of
 * the changelog that names `value`. A change lists the properties it wrote by
 * name. A secret whose change lies below the page read here is missing. */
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
      if (!Array.isArray(moved) || !moved.includes("value")) continue
      out[change.recordId] ??= change.ts
    }
    return out
  },
})

/** Makes a new secret called `name` under an id that follows the name and none
 * of `secrets` has. A deleted secret keeps its id, which no list shows, so a
 * refused id makes room for the next, unless the name was given to another
 * secret since `secrets` was read. */
async function underFreeId<T>(
  name: string,
  secrets: readonly SubstrateRecord[],
  make: (id: string) => Promise<T>
): Promise<T> {
  const used = new Set(secrets.map((secret) => secret.id))
  for (let left = 20; ; left--) {
    const id = secretIdFor(name, used)
    try {
      return await make(id)
    } catch (error) {
      if (!(error instanceof ApiError) || error.code !== "conflict" || !left)
        throw error
      used.add(id)
      const now = (await readEvery([SECRET_KIND], "secrets")).filter(
        (secret) => isOwnSecret(secret) && !secret.deletedAt
      )
      if (secretCalled(name, now))
        throw new SecretNameError(
          `You already have a secret called ${name}. Choose another name.`
        )
    }
  }
}

/** Saves a new secret. `secrets` are the ones the owner has. */
export function createSecret(
  input: { name: string; value: string },
  secrets: readonly SubstrateRecord[]
): Promise<SubstrateRecord> {
  return underFreeId(input.name, secrets, (id) =>
    createRecord(CORE_AUTHORITY, CORE_PACKAGE_NAME, SECRET_NAME, {
      id,
      ifVersion: 0,
      properties: { displayName: input.name, value: input.value },
    })
  )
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

/** Has the server make an SSH key pair, and answers the new secret's id. The
 * private half becomes the secret's value; the public half is the record's
 * `publicKey`. */
export function createSSHKey(
  name: string,
  secrets: readonly SubstrateRecord[]
): Promise<string> {
  return underFreeId(name, secrets, async (id) => {
    await request("POST", rootPath("secrets", "ssh-key"), {
      secret: id,
      displayName: name,
    })
    return id
  })
}

/** Has the server make a value that a record holds one of the owner's
 * secrets, and leave the record a reference to it. The value is in neither
 * the request nor the answer. An existing secret `id` must hold the same
 * value, or the server refuses with a conflict. */
export function moveSecret(input: {
  kind: string
  record: string
  /** The property that holds the value now. */
  property: string
  /** Which header, where the property holds several. */
  header?: string
  id: string
  name?: string
}): Promise<SubstrateRecord> {
  return request("POST", rootPath("secrets", "move"), {
    kind: input.kind,
    id: input.record,
    property: input.property,
    header: input.header,
    secret: input.id,
    displayName: input.name,
  })
}
