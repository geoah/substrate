/** The owner's saved secrets for the forms that can use one, and the step
 * that turns a form's choice into what the record stores. */

import { useQuery, useQueryClient } from "@tanstack/react-query"

import { discoveryQueryOptions } from "@/lib/api/discovery"
import { createSecret, secretsQueryOptions } from "@/lib/api/secrets"
import type { SubstrateRecord } from "@/lib/api/types"
import type { VariableRow } from "@/lib/environment-variables"
import type { SecretChoice } from "@/lib/secret-choice"
import {
  cleanSecretValue,
  freeSecretName,
  isOwnSecret,
  savesSecrets,
  secretCalled,
  secretName,
  SecretNameError,
  secretRef,
} from "@/lib/secrets"

/** What a write puts into the record: a value of its own, a reference to a
 * saved secret, or nothing. */
export type SettledSecret =
  | { value: string }
  | {
      ref: string
      /** The secret that this save made, for a form that takes it back when
       * the record refuses it. */
      made?: SubstrateRecord
    }
  | undefined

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

function ownSecrets(records: SubstrateRecord[] = []): SubstrateRecord[] {
  return records
    .filter((record) => isOwnSecret(record) && !record.deletedAt)
    .sort((a, b) => secretName(a).localeCompare(secretName(b)))
}

export function useSavedSecrets(): SavedSecrets {
  const client = useQueryClient()
  const discovery = useQuery(discoveryQueryOptions)
  const supported = savesSecrets(discovery.data)
  const read = useQuery({ ...secretsQueryOptions, enabled: supported })
  return {
    supported,
    secrets: ownSecrets(read.data),
    settle: async (choice, proposed, chosen) => {
      if (choice.from === "kept") return undefined
      if (choice.from === "saved") return { ref: secretRef(choice.id) }
      const value = cleanSecretValue(choice.value)
      if (!value) return undefined
      if (!supported || !choice.save) return { value }
      // The list now: one form can save several, each with a name of its own.
      const secrets = ownSecrets(
        client.getQueryData(secretsQueryOptions.queryKey)
      )
      const name = (choice.name ?? freeSecretName(proposed, secrets)).trim()
      if (!name) throw new SecretNameError("Give the secret a name.")
      const used = () =>
        new SecretNameError(
          `You already have a secret called ${name}. Choose it from the list, or give this one another name.`
        )
      if (secretCalled(name, secrets)) throw used()
      const saved = await createSecret({ name, value }, secrets).catch(
        async (error: unknown) => {
          if (!(error instanceof SecretNameError)) throw error
          await client.invalidateQueries({
            queryKey: secretsQueryOptions.queryKey,
          })
          throw used()
        }
      )
      chosen({ from: "saved", id: saved.id })
      await client.invalidateQueries({ queryKey: secretsQueryOptions.queryKey })
      return { ref: secretRef(saved.id), made: saved }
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

/** What a record stores for a list of environment variables. A value typed
 * for a secret is saved first, and `chosen` hears which row has it now. */
export async function settledVariables(
  rows: readonly VariableRow[],
  saved: SavedSecrets,
  chosen: (key: number, secret: SecretChoice) => void
): Promise<Record<string, unknown>[]> {
  const variables: Record<string, unknown>[] = []
  for (const row of rows) {
    const name = row.name.trim()
    if (row.kind === "text") {
      variables.push({ name, value: row.text })
      continue
    }
    const settled = await saved.settle(row.secret, name, (secret) =>
      chosen(row.key, secret)
    )
    if (!settled || !("ref" in settled))
      throw new Error(`Choose a secret for ${name}.`)
    variables.push({ name, from: settled.ref })
  }
  return variables
}
