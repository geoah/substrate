/** One bundle's settings as a form: every `setting` and `secret` record under
 * the bundle's id prefix, one control each (decision record 0076), on the
 * bundle's own page under Providers.
 *
 * The controls are `PropertyField`'s, the same ones every other typed surface
 * renders, so a datatype looks and validates the same wherever it is edited.
 * A secret is chosen or typed in the `SecretPicker`. A save PATCHES each
 * changed record's `value` or `valueFrom` alone: the bundle owns the rest of
 * the record, and a blank secret is never sent, because that would seal an
 * empty string over the stored one. */

import { useRef, useState } from "react"
import { useQueryClient } from "@tanstack/react-query"

import { PropertyField } from "@/components/record/property-field"
import { writeError } from "@/components/property-sheet/use-record-patch"
import { SecretPicker } from "@/components/secrets/secret-picker"
import { Button } from "@/components/ui/button"
import { FieldGroup } from "@/components/ui/field"
import { Spinner } from "@/components/ui/spinner"
import { toast } from "@/components/ui/toast"
import { useSavedSecrets } from "@/hooks/use-saved-secrets"
import { useSecretMutation } from "@/hooks/use-secret-mutation"
import { secretsQueryOptions } from "@/lib/api/secrets"
import { saveSetting } from "@/lib/api/settings"
import { deleteRecord } from "@/lib/api/sync"
import type { SubstrateRecord } from "@/lib/api/types"
import type { FormValue } from "@/lib/record-form"
import { storedChoice, writes, type SecretChoice } from "@/lib/secret-choice"
import { heldValue } from "@/lib/secrets"
import { unset, type SettingField } from "@/lib/settings"

/** The value a control holds, as the record stores it: `value` is a string on
 * both kinds, so a checkbox's boolean is spelled out. */
function stored(value: FormValue): string {
  if (typeof value === "boolean") return value ? "true" : "false"
  return typeof value === "string" ? value : ""
}

function seedOf(fields: SettingField[]): Record<string, FormValue> {
  return Object.fromEntries(
    fields.map((f) => [
      f.key,
      f.field.control === "bool" ? f.value === "true" : f.value,
    ])
  )
}

function choicesOf(fields: SettingField[]): Record<string, SecretChoice> {
  return Object.fromEntries(
    fields
      .filter((f) => f.secret)
      .map((f) => [f.key, storedChoice(f.record, "value")])
  )
}

/** Whether this field carries a write. */
function changed(field: SettingField, value: FormValue): boolean {
  return stored(value) !== field.value
}

export function BundleSettingsForm({ fields }: { fields: SettingField[] }) {
  const queryClient = useQueryClient()
  const [values, setValues] = useState<Record<string, FormValue>>(() =>
    seedOf(fields)
  )
  const saved = useSavedSecrets()
  const [choices, setChoices] = useState(() => choicesOf(fields))
  // What the person actually touched. A control has a value whether or not
  // anybody typed into it — an empty bool renders as `false` — so a save that
  // went by the value alone would fill in every unset checkbox on the card and
  // clear its setup item behind the person's back.
  const [edited, setEdited] = useState<string[]>([])
  // A required setting's error waits for the person: it says so once they
  // have touched the control or tried to save, not on a form nobody has used.
  const [attempted, setAttempted] = useState(false)
  // Reseed when the records move under the form (a save, a fresh read): the
  // stored value is the truth, and a secret input always returns to blank.
  const seedKey = fields
    .map((f) => `${f.key}:${f.record.version}`)
    .join("\u0000")
  const [seeded, setSeeded] = useState(seedKey)
  if (seeded !== seedKey) {
    setSeeded(seedKey)
    setValues(seedOf(fields))
    setChoices(choicesOf(fields))
    setEdited([])
    setAttempted(false)
  }

  const touch = (key: string) =>
    setEdited((prev) => (prev.includes(key) ? prev : [...prev, key]))
  const choose = (key: string, choice: SecretChoice) => {
    setChoices((prev) => ({ ...prev, [key]: choice }))
    touch(key)
  }
  const missing = (field: SettingField) =>
    unset(field) &&
    (attempted || edited.includes(field.key)) &&
    !pending.includes(field)
      ? "Required. This has no value yet."
      : undefined

  const pending = fields.filter(
    (f) =>
      edited.includes(f.key) &&
      (f.secret ? writes(choices[f.key]) : changed(f, values[f.key]))
  )

  // A secret's value is among the writes, so they go through
  // useSecretMutation and nothing of them stays in the mutation cache.
  // A save that stops half way leaves the records it wrote at a newer
  // version than the form was opened with.
  const wrote = useRef(new Map<string, number>())
  const write = async (
    field: SettingField,
    properties: Parameters<typeof saveSetting>[1]
  ) => {
    const { record } = field
    const saved = await saveSetting(
      record,
      properties,
      Math.max(record.version, wrote.current.get(field.key) ?? 0)
    )
    wrote.current.set(field.key, saved.version)
  }
  /** Deletes a secret made for a setting that then refused it, and puts what
   * was typed back into the field. The server keeps one that is in use, which
   * is how a write whose answer got lost stays whole. */
  const takeBack = async (
    made: SubstrateRecord,
    field: SettingField,
    typed: SecretChoice
  ) => {
    try {
      await deleteRecord(made)
    } catch {
      return
    }
    choose(field.key, typed)
    await queryClient.invalidateQueries({
      queryKey: secretsQueryOptions.queryKey,
    })
  }
  const save = useSecretMutation({
    mutationKey: ["bundle-settings"],
    mutationFn: async (
      changes: { field: SettingField; choice?: SecretChoice; value: string }[]
    ) => {
      for (const { field, choice, value } of changes) {
        if (!choice) {
          await write(field, { value })
          continue
        }
        const settled = await saved.settle(choice, field.field.label, (next) =>
          choose(field.key, next)
        )
        if (!settled) continue
        if (!("ref" in settled)) {
          await write(field, settled)
          continue
        }
        try {
          await write(field, { valueFrom: settled.ref })
        } catch (error) {
          if (settled.made) await takeBack(settled.made, field, choice)
          throw error
        }
      }
      return changes.length
    },
    onSuccess: (count) => {
      toast.add({
        type: "success",
        title: count === 1 ? "1 setting saved." : `${count} settings saved.`,
      })
      // A setting clears a setup item and feeds the bundle's functions, so the
      // status surfaces and the record reads both move.
      void queryClient.invalidateQueries()
    },
    onError: (error) => {
      toast.add({
        type: "error",
        title: "Saving the settings failed",
        description: writeError(error),
      })
    },
  })

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        setAttempted(true)
        if (pending.length)
          save.mutate(
            pending.map((f) => ({
              field: f,
              choice: f.secret ? choices[f.key] : undefined,
              value: stored(values[f.key]),
            }))
          )
      }}
    >
      <FieldGroup className="gap-5">
        {fields.map((field) =>
          field.secret ? (
            <div key={field.key} className="flex flex-col gap-1.5">
              <SecretPicker
                id={`setting-${field.key}`}
                label={field.field.label}
                help={field.field.description}
                saved={saved}
                choice={choices[field.key]}
                onChange={(next) => choose(field.key, next)}
                proposed={field.field.label}
                kept={
                  field.record.properties.value
                    ? "The value saved here"
                    : undefined
                }
                held={heldValue(field.record, "value")}
                lines
                placeholder={
                  field.set
                    ? "Saved. Paste a new value to replace it"
                    : "Not saved yet"
                }
              />
              {missing(field) && (
                <p role="alert" className="text-[12.5px] text-destructive">
                  {missing(field)}
                </p>
              )}
            </div>
          ) : (
            <PropertyField
              key={field.key}
              field={field.field}
              idPrefix="setting"
              value={values[field.key] ?? ""}
              onChange={(next) => {
                setValues((prev) => ({ ...prev, [field.key]: next }))
                touch(field.key)
              }}
              mode="patch"
              error={missing(field)}
            />
          )
        )}
      </FieldGroup>
      <div className="flex justify-end">
        <Button
          type="submit"
          size="sm"
          disabled={save.isPending || pending.length === 0}
        >
          {save.isPending && <Spinner className="size-3.5" />}
          Save
        </Button>
      </div>
    </form>
  )
}
