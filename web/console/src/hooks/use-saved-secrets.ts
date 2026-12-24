/** The owner's saved secrets for the forms that can use one, and the step
 * that turns a form's choice into what the record stores. */

import { useQuery, useQueryClient } from "@tanstack/react-query"

import { discoveryQueryOptions } from "@/lib/api/discovery"
import { createSecret, secretsQueryOptions } from "@/lib/api/secrets"
import type { SubstrateRecord } from "@/lib/api/types"
import type { SecretChoice } from "@/lib/secret-choice"
import {
  isOwnSecret,
  savesSecrets,
  secretIdFor,
  secretName,
  secretRef,
} from "@/lib/secrets"

/** What a write puts into the record: a value of its own, a reference to a
 * saved secret, or nothing. */
export type SettledSecret = { value: string } | { ref: string } | undefined

export interface SavedSecrets {
  /** The server saves secrets. */
  supported: boolean
  /** The owner's own, by name. */
  secrets: SubstrateRecord[]
  /** Saves a typed value that is to be a secret, under the name they gave or
   * the `proposed` one, then says what the record stores. `chosen` hears the
   * new secret, so that trying a refused form again uses it instead of saving
   * a second one. */
  settle: (
    choice: SecretChoice,
    proposed: string,
    chosen: (choice: SecretChoice) => void
  ) => Promise<SettledSecret>
}

export function useSavedSecrets(): SavedSecrets {
  const client = useQueryClient()
  const discovery = useQuery(discoveryQueryOptions)
  const supported = savesSecrets(discovery.data)
  const read = useQuery({ ...secretsQueryOptions, enabled: supported })
  const secrets = (read.data ?? [])
    .filter((record) => isOwnSecret(record) && !record.deletedAt)
    .sort((a, b) => secretName(a).localeCompare(secretName(b)))
  return {
    supported,
    secrets,
    settle: async (choice, proposed, chosen) => {
      if (choice.from === "kept") return undefined
      if (choice.from === "saved") return { ref: secretRef(choice.id) }
      const value = choice.value.trim()
      if (!value) return undefined
      if (!supported || !choice.save) return { value }
      const name = (choice.name ?? proposed).trim()
      if (!name) throw new Error("Give the secret a name.")
      const saved = await createSecret({
        id: secretIdFor(
          name,
          secrets.map((record) => record.id)
        ),
        name,
        value,
      })
      chosen({ from: "saved", id: saved.id })
      await client.invalidateQueries({ queryKey: secretsQueryOptions.queryKey })
      return { ref: secretRef(saved.id) }
    },
  }
}

/** The properties a settled choice writes for the secret `property`. The
 * server empties the other side of the pair. */
export function secretProperties(
  property: string,
  settled: SettledSecret
): Record<string, unknown> {
  if (!settled) return {}
  return "ref" in settled
    ? { [`${property}From`]: settled.ref }
    : { [property]: settled.value }
}
