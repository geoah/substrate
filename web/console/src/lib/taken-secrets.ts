/** The secrets that the server takes back from an environment as it applies a
 * request: the owner chose them for what ran there before, and whoever made
 * the request chose what would run with them now (decision 0370). */

import { readReference, type SubstrateRecord } from "@/lib/api/types"
import { deriveChangeRows, type ChangeTargetRef } from "@/lib/changerequests"
import { CODE_REPOSITORY_KIND, ENVIRONMENT_KIND } from "@/lib/core-kinds"
import {
  environmentNeeds,
  environmentSecrets,
  isMachine,
  type EnvironmentSecret,
} from "@/lib/machines"
import { refId } from "@/lib/tools"

const COMMANDS = ["setupCommand", "startCommand", "checkCommand"]
const CHECKOUT = ["repository", "base", "directory"]
const CONTAINER = ["image", "packages", "network"]

/** Whether a request can cost an environment its secrets, before anything
 * else is read for it. */
export function mayTakeSecrets(
  target: ChangeTargetRef | undefined,
  properties: Record<string, unknown>
): boolean {
  const names =
    target?.kind === CODE_REPOSITORY_KIND
      ? [...COMMANDS, ...CHECKOUT]
      : target?.kind === ENVIRONMENT_KIND
        ? [...CONTAINER, "runtime"]
        : []
  return names.some((name) => name in properties)
}

/** What of an environment such a request takes back. */
function taken(kind: string, changed: ReadonlySet<string>) {
  const any = (names: string[]) => names.some((name) => changed.has(name))
  const what: EnvironmentSecret[] = []
  if (kind === CODE_REPOSITORY_KIND) {
    if (any([...COMMANDS, ...CHECKOUT])) what.push("variables")
    if (any(CHECKOUT)) what.push("token")
  } else if (any(CONTAINER)) what.push("variables")
  return what
}

function environmentsOf(
  target: ChangeTargetRef,
  environments: readonly SubstrateRecord[],
  included: Record<string, SubstrateRecord> | undefined
) {
  return environments.filter(
    (env) =>
      !env.deletedAt &&
      (target.kind === ENVIRONMENT_KIND
        ? env.id === target.id
        : refId(env.properties.codeRepository) === target.id) &&
      isMachine(
        included?.[
          readReference(env.properties.environmentProvider)?.path ?? ""
        ]
      )
  )
}

export interface TakenSecrets {
  env: SubstrateRecord
  what: EnvironmentSecret[]
}

/** What applying `properties` to the target as it is now would take back. */
export function wouldTake(
  target: ChangeTargetRef,
  record: SubstrateRecord,
  properties: Record<string, unknown>,
  environments: readonly SubstrateRecord[],
  included?: Record<string, SubstrateRecord>
): TakenSecrets[] {
  const changed = new Set(
    deriveChangeRows(properties, record)
      // An absent value and an empty one run the same.
      .filter((row) => row.effect !== "unchanged" && !bothEmpty(row))
      .map((row) => row.key)
  )
  const what = taken(target.kind, changed)
  return environmentsOf(target, environments, included).flatMap((env) => {
    const needs = environmentNeeds(env)
    const has = environmentSecrets(env)
    const lost = what.filter((w) => has.includes(w) && !needs.includes(w))
    return lost.length ? [{ env, what: lost }] : []
  })
}

function bothEmpty({ before, after }: { before?: unknown; after: unknown }) {
  const empty = (v: unknown) =>
    v === undefined ||
    v === null ||
    v === "" ||
    v === false ||
    (Array.isArray(v) && !v.length)
  return empty(before) && empty(after)
}

/** The environments of an applied request that wait for their owner. */
export function stillTaken(
  target: ChangeTargetRef,
  environments: readonly SubstrateRecord[],
  included?: Record<string, SubstrateRecord>
): TakenSecrets[] {
  return environmentsOf(target, environments, included).flatMap((env) => {
    const what = environmentNeeds(env)
    return what.length ? [{ env, what }] : []
  })
}
