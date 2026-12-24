/** A key for one AI model row, chosen or typed in place on its Providers
 * card: the row's `apiKey`, or a saved secret in `apiKeyFrom`, written as one property under the version the row had when
 * the form opened (`useEditBase`), so a key someone else wrote meanwhile is
 * refused as a conflict instead of overwritten. The write is the secret one
 * (`useSecretPatch`): the typed key is cleared from the form as it is sent,
 * and nothing of it stays in the mutation cache, whether the write succeeds
 * or fails. The words say what the key changes: switching from the
 * operator's key, replacing your own, or adding the first. */

import { useId, useState } from "react"
import { useQueryClient } from "@tanstack/react-query"

import {
  useEditBase,
  useSecretPatch,
  writeError,
} from "@/components/property-sheet/use-record-patch"
import { SecretPicker } from "@/components/secrets/secret-picker"
import { Button } from "@/components/ui/button"
import { Spinner } from "@/components/ui/spinner"
import { secretProperties, useSavedSecrets } from "@/hooks/use-saved-secrets"
import { operatorDefaultsQueryOptions } from "@/lib/api/operator"
import type { SubstrateRecord } from "@/lib/api/types"
import type { OperatorWords } from "@/lib/operator-defaults"
import {
  NOTHING_TYPED,
  storedChoice,
  writes,
  type SecretChoice,
} from "@/lib/secret-choice"

export type KeyFormMode = "switch" | "replace" | "add"

function consequence(mode: KeyFormMode, name: string, words: OperatorWords) {
  switch (mode) {
    case "switch":
      return `Your agents will call ${name} with this key, billed to your ${name} account, and those calls stop counting toward ${words.possessive} allowance. The key is stored sealed and never shown again.`
    case "replace":
      return `The new key replaces the one stored for ${name}. It is never shown again.`
    case "add":
      return `Your agents will call ${name} with this key, billed to your ${name} account. It is stored sealed and never shown again.`
  }
}

export function ModelKeyForm({
  row,
  name,
  words,
  mode,
  onDone,
}: {
  /** The llm/provider row the key is written to. */
  row: SubstrateRecord
  /** The card's name: "OpenAI". */
  name: string
  words: OperatorWords
  mode: KeyFormMode
  onDone: () => void
}) {
  const saved = useSavedSecrets()
  const [choice, setChoice] = useState<SecretChoice>(() => {
    const stored = storedChoice(row, "apiKey")
    return stored.from === "saved" ? stored : NOTHING_TYPED
  })
  const [settling, setSettling] = useState(false)
  const [refused, setRefused] = useState<Error | null>(null)
  const write = useSecretPatch(row, "apiKey", useEditBase(row))
  const client = useQueryClient()
  const id = `model-key-${useId()}`
  const pending = settling || write.pending
  const error = refused ?? write.error

  async function save() {
    setRefused(null)
    setSettling(true)
    try {
      const settled = await saved.settle(choice, `${name} API key`, setChoice)
      if (settled && "value" in settled)
        setChoice({ ...NOTHING_TYPED, save: false })
      await write.write(secretProperties("apiKey", settled))
      void client.invalidateQueries({
        queryKey: operatorDefaultsQueryOptions.queryKey,
      })
      onDone()
    } catch (failure) {
      setRefused(
        failure instanceof Error ? failure : new Error(String(failure))
      )
    } finally {
      setSettling(false)
    }
  }

  return (
    <form
      className="relative z-10 rounded-lg border border-border bg-panel p-3"
      onSubmit={(e) => {
        e.preventDefault()
        if (writes(choice)) void save()
      }}
    >
      <SecretPicker
        id={id}
        label={`Your ${name} API key`}
        saved={saved}
        choice={choice}
        onChange={setChoice}
        proposed={`${name} API key`}
        disabled={pending}
        autoFocus
      />
      <p className="mt-2 text-[12px] text-faint">
        {consequence(mode, name, words)}
      </p>
      {error && (
        <p role="alert" className="mt-2 text-[12.5px] text-destructive">
          {writeError(error)}
        </p>
      )}
      <div className="mt-2.5 flex flex-wrap gap-2">
        <Button size="sm" type="submit" disabled={!writes(choice) || pending}>
          {pending && <Spinner className="size-3" />}
          Save key
        </Button>
        <Button
          variant="ghost"
          size="sm"
          type="button"
          disabled={pending}
          onClick={onDone}
        >
          Cancel
        </Button>
      </div>
    </form>
  )
}
