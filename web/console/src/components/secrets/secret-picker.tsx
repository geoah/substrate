/** A value that must stay secret, in a form: one of the owner's saved
 * secrets, or a value typed here, which becomes a saved secret unless they
 * say otherwise. Every form that needs a token, a key or a password uses it.
 *
 * On a server without saved secrets it is a password field. */

import { Link } from "@tanstack/react-router"

import { PropertyChoice } from "@/components/record/property-choice"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import type { SavedSecrets } from "@/hooks/use-saved-secrets"
import { NOTHING_TYPED, type SecretChoice } from "@/lib/secret-choice"
import { publicKeyOf, secretName } from "@/lib/secrets"

const KEPT = "@kept"
const NEW = "@new"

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
  mustSave = false,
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
  /** The name a typed value is saved under unless they change it. */
  proposed: string
  /** What to call the value that the record already holds, where it holds
   * one. */
  kept?: string
  /** The record can hold a reference alone, so a typed value is always
   * saved. */
  mustSave?: boolean
  /** Which saved secrets to offer: an SSH key is no token, and only an SSH
   * key opens a machine. */
  accepts?: "token" | "ssh-key" | "any"
  placeholder?: string
  required?: boolean
  disabled?: boolean
  /** Puts the cursor into the field for a typed value. */
  autoFocus?: boolean
}) {
  const { supported } = saved
  const held = choice.from === "saved" ? choice.id : undefined
  const secrets = saved.secrets.filter(
    (secret) =>
      secret.id === held ||
      accepts === "any" ||
      (accepts === "ssh-key") === !!publicKeyOf(secret)
  )
  const options = [
    ...(kept ? [{ value: KEPT, label: kept }] : []),
    ...secrets.map((secret) => ({
      value: secret.id,
      label: secretName(secret),
    })),
    ...(held && !secrets.some((secret) => secret.id === held)
      ? [{ value: held, label: held }]
      : []),
    { value: NEW, label: "Type a new value" },
  ]
  const choosing = supported && options.length > 1
  const typed = choice.from === "typed" ? choice : undefined
  const value = held ?? (typed ? NEW : KEPT)
  const typing = !!typed || !supported
  const inputLabel = choosing ? `${label}: new value` : label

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
      {typing && (
        <Input
          id={id}
          type="password"
          autoComplete="new-password"
          spellCheck={false}
          aria-label={inputLabel}
          value={typed?.value ?? ""}
          placeholder={placeholder}
          required={required}
          disabled={disabled}
          autoFocus={autoFocus}
          onChange={(event) =>
            onChange({
              ...(typed ?? { from: "typed", save: true }),
              value: event.target.value,
            })
          }
        />
      )}
      {help && <p className="text-[12.5px] text-muted-foreground">{help}</p>}
      {held && (
        <Link
          to="/secrets/$id"
          params={{ id: held }}
          className="inline-block text-[12.5px] font-medium text-primary-text hover:underline"
        >
          Open {options.find((o) => o.value === held)?.label}
        </Link>
      )}
      {typed && supported && (typed.value || mustSave) && (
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
                value={typed.name ?? proposed}
                maxLength={160}
                disabled={disabled}
                required
                onChange={(event) =>
                  onChange({ ...typed, name: event.target.value })
                }
              />
            </div>
          )}
        </div>
      )}
    </div>
  )
}
