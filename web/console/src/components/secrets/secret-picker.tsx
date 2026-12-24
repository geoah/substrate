/** A value that must stay secret, in a form: one of the owner's saved
 * secrets, or a value typed here, which becomes a saved secret unless they
 * say otherwise. Every form that needs a token, a key or a password uses it.
 *
 * On a server without saved secrets it is a password field. */

import { useState } from "react"
import { Link } from "@tanstack/react-router"

import { PropertyChoice } from "@/components/record/property-choice"
import { MoveSecretDialog } from "@/components/secrets/move-secret"
import { SecretTextarea } from "@/components/secrets/secret-textarea"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import type { SavedSecrets } from "@/hooks/use-saved-secrets"
import { NOTHING_TYPED, type SecretChoice } from "@/lib/secret-choice"
import {
  freeSecretName,
  publicKeyOf,
  secretCalled,
  secretName,
  type HeldValue,
} from "@/lib/secrets"

const KEPT = "@kept"
const NEW = "@new"
const action =
  "inline-block text-[12.5px] font-medium text-primary-text hover:underline"

export function SecretPicker({
  id,
  label,
  hideLabel = false,
  help,
  saved,
  choice,
  onChange,
  proposed,
  kept,
  held,
  mustSave = false,
  lines = false,
  accepts = "token",
  placeholder,
  required,
  disabled,
  autoFocus,
}: {
  id: string
  label: string
  /** The label is for a screen reader alone, where the row says it. */
  hideLabel?: boolean
  help?: string
  saved: SavedSecrets
  choice: SecretChoice
  onChange: (choice: SecretChoice) => void
  /** The name a typed value is saved under unless they change it. Where a
   * secret is called that already, a number follows. */
  proposed: string
  /** What to call the value that the record already holds, where it holds
   * one. */
  kept?: string
  /** That value, where it can become a secret without being typed again. */
  held?: HeldValue
  /** The record can hold a reference alone, so a typed value is always
   * saved. */
  mustSave?: boolean
  /** The value may have several lines. */
  lines?: boolean
  /** Which saved secrets to offer: an SSH key is no token, and only an SSH
   * key opens a machine. A key has many lines, so it is made or added in
   * Secrets and only chosen here. */
  accepts?: "token" | "ssh-key" | "any"
  placeholder?: string
  required?: boolean
  disabled?: boolean
  /** Puts the cursor into the field for a typed value. */
  autoFocus?: boolean
}) {
  const { supported } = saved
  const [moving, setMoving] = useState(false)
  const [manyLines, setManyLines] = useState(false)
  const used = choice.from === "saved" ? choice.id : undefined
  const secrets = saved.secrets.filter(
    (secret) =>
      secret.id === used ||
      accepts === "any" ||
      (accepts === "ssh-key") === !!publicKeyOf(secret)
  )
  const typeable = accepts !== "ssh-key"
  const options = [
    ...(kept ? [{ value: KEPT, label: kept }] : []),
    ...secrets.map((secret) => ({
      value: secret.id,
      label: secretName(secret),
    })),
    ...(used && !secrets.some((secret) => secret.id === used)
      ? [{ value: used, label: used }]
      : []),
    ...(typeable ? [{ value: NEW, label: "Type a new value" }] : []),
  ]
  const choosing = supported && (options.length > 1 || !typeable)
  const typed = choice.from === "typed" ? choice : undefined
  const value = used ?? (typed ? (typeable ? NEW : "") : KEPT)
  const typing = typeable && (!!typed || !supported)
  const inputLabel = choosing ? `${label}: new value` : label
  const name = typed?.name ?? freeSecretName(proposed, saved.secrets)
  const same = secretCalled(name, saved.secrets)
  const field = {
    id,
    "aria-label": inputLabel,
    value: typed?.value ?? "",
    placeholder,
    required,
    disabled,
    autoFocus,
    onChange: (event: { target: { value: string } }) => {
      setManyLines(false)
      onChange({
        ...(typed ?? { from: "typed", save: true }),
        value: event.target.value,
      })
    },
  }

  return (
    <div className="min-w-0 space-y-1.5">
      <Label
        htmlFor={choosing ? `${id}-choice` : id}
        className={hideLabel ? "sr-only" : undefined}
      >
        {label}
      </Label>
      {choosing && (
        <PropertyChoice
          id={`${id}-choice`}
          label={label}
          choices={options}
          value={value}
          showValues={false}
          disabled={disabled}
          onChange={(next) =>
            onChange(
              next === KEPT
                ? { from: "kept" }
                : next === NEW
                  ? NOTHING_TYPED
                  : { from: "saved", id: next }
            )
          }
        />
      )}
      {typing &&
        (lines ? (
          <SecretTextarea rows={1} {...field} className="min-h-9" />
        ) : (
          <Input
            type="password"
            autoComplete="new-password"
            spellCheck={false}
            {...field}
            // The field would join the lines without a word.
            onPaste={(event) => {
              const pasted = event.clipboardData.getData("text").trim()
              if (!/[\r\n]/.test(pasted)) return
              event.preventDefault()
              setManyLines(true)
            }}
          />
        ))}
      {typing && manyLines && (
        <p role="alert" className="text-[12.5px] text-destructive">
          What you pasted has several lines, and this field takes one.
          {supported && (
            <>
              {" "}
              If the value is meant to have them, save it with{" "}
              <strong>Add secret</strong> in{" "}
              <Link to="/secrets" className="underline">
                Secrets
              </Link>
              , then choose it here.
            </>
          )}
        </p>
      )}
      {help && <p className="text-[12.5px] text-muted-foreground">{help}</p>}
      {used && (
        <Link to="/secrets/$id" params={{ id: used }} className={action}>
          Open {options.find((o) => o.value === used)?.label}
        </Link>
      )}
      {held && supported && choice.from === "kept" && (
        <button
          type="button"
          disabled={disabled}
          className={action}
          onClick={() => setMoving(true)}
        >
          Save as a secret
        </button>
      )}
      {held && moving && (
        <MoveSecretDialog
          value={held}
          secrets={saved.secrets}
          inForm
          onClose={() => setMoving(false)}
        />
      )}
      {typed && typeable && supported && (typed.value || mustSave) && (
        <div className="space-y-2 rounded-lg bg-muted/40 px-3 py-2.5">
          {!mustSave && (
            <label className="flex items-center gap-2 text-[13px]">
              <input
                type="checkbox"
                className="size-4 shrink-0 rounded border-border"
                checked={typed.save}
                disabled={disabled}
                onChange={(event) =>
                  onChange({ ...typed, save: event.target.checked })
                }
              />
              Save it in Secrets, to use it elsewhere too
            </label>
          )}
          {(typed.save || mustSave) && (
            <div className="space-y-1">
              <Label htmlFor={`${id}-name`} className="text-[12.5px]">
                {mustSave ? "Save it in Secrets as" : "Name"}
              </Label>
              <Input
                id={`${id}-name`}
                value={name}
                aria-invalid={!!same || undefined}
                aria-describedby={same ? `${id}-same` : undefined}
                maxLength={160}
                disabled={disabled}
                required
                onChange={(event) =>
                  onChange({ ...typed, name: event.target.value })
                }
              />
              {same && (
                <p
                  id={`${id}-same`}
                  role="alert"
                  className="text-[12.5px] text-destructive"
                >
                  You already have a secret called {secretName(same)}. Choose it
                  from the list, or give this one another name.
                </p>
              )}
            </div>
          )}
        </div>
      )}
    </div>
  )
}
