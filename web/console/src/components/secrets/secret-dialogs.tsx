/** The four things to do to a saved secret: add one, make an SSH key,
 * replace the value, rename. A typed value leaves the form as it is sent and
 * is in no query, mutation or message. */

import { useState, type FormEvent, type ReactNode } from "react"
import { useQueryClient } from "@tanstack/react-query"

import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Spinner } from "@/components/ui/spinner"
import { SecretTextarea } from "@/components/secrets/secret-textarea"
import { useSecretMutation } from "@/hooks/use-secret-mutation"
import { createSecret, createSSHKey, patchSecret } from "@/lib/api/secrets"
import type { SubstrateRecord } from "@/lib/api/types"
import { ApiError } from "@/lib/api/types"
import { weakSecret } from "@/lib/environment-variables"
import { cleanSecretValue, secretCalled, secretName } from "@/lib/secrets"

export type SecretDialogState =
  | { what: "add" | "ssh" }
  | { what: "replace" | "rename"; secret: SubstrateRecord }

/** A field and the button that sends it, as a dialog that stays while the
 * write runs. */
export function FormDialog({
  title,
  description,
  action,
  pending,
  error,
  children,
  onSubmit,
  onClose,
}: {
  title: string
  description?: ReactNode
  action: string
  pending: boolean
  error?: string
  children: ReactNode
  onSubmit: (event: FormEvent<HTMLFormElement>) => void
  onClose: () => void
}) {
  return (
    <Dialog open onOpenChange={(open) => !open && !pending && onClose()}>
      <DialogContent className="sm:max-w-md">
        <form
          className="contents"
          autoComplete="off"
          onSubmit={(event) => {
            // The dialog may stand inside another form's tree.
            event.stopPropagation()
            onSubmit(event)
          }}
        >
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            {description && (
              <DialogDescription>{description}</DialogDescription>
            )}
          </DialogHeader>
          {children}
          {error && (
            <p role="alert" className="text-sm text-destructive">
              {error}
            </p>
          )}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={pending}
              onClick={onClose}
            >
              Cancel
            </Button>
            <Button type="submit" disabled={pending}>
              {pending && <Spinner className="size-3.5" />}
              {action}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function ValueField({
  id,
  label,
  value,
  onChange,
  autoFocus,
}: {
  id: string
  label: string
  value: string
  onChange: (value: string) => void
  autoFocus?: boolean
}) {
  return (
    <div className="space-y-1.5">
      <Label htmlFor={id}>{label}</Label>
      <SecretTextarea
        id={id}
        rows={3}
        required
        autoFocus={autoFocus}
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
    </div>
  )
}

export function NameField({
  value,
  onChange,
  placeholder,
}: {
  value: string
  onChange: (value: string) => void
  placeholder?: string
}) {
  return (
    <div className="space-y-1.5">
      <Label htmlFor="secret-name">Name</Label>
      <Input
        id="secret-name"
        required
        autoFocus
        maxLength={160}
        placeholder={placeholder}
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
    </div>
  )
}

function reason(error: Error | null): string | undefined {
  if (!error) return undefined
  if (error instanceof ApiError && error.code === "conflict")
    return "This secret changed meanwhile. Close this and try again."
  return error.message
}

export function SecretDialog({
  state,
  secrets,
  variable,
  onClose,
  onMade,
}: {
  state: SecretDialogState
  /** The owner's own secrets. */
  secrets: SubstrateRecord[]
  /** An environment's variable that takes the secret's value. */
  variable?: string
  onClose: () => void
  /** A new secret was made; hears its id. */
  onMade: (id: string) => void
}) {
  const client = useQueryClient()
  const secret = "secret" in state ? state.secret : undefined
  const [name, setName] = useState(
    state.what === "rename" && secret ? secretName(secret) : ""
  )
  const [value, setValue] = useState("")
  const [weak, setWeak] = useState<string>()
  const same = state.what !== "replace" && secretCalled(name, secrets)
  const save = useSecretMutation({
    mutationKey: ["secret", state.what],
    mutationFn: async (input: { name: string; value: string }) => {
      if (secret) {
        await patchSecret(
          secret,
          state.what === "rename"
            ? { displayName: input.name }
            : { value: input.value }
        )
        return undefined
      }
      return state.what === "add"
        ? (await createSecret(input, secrets)).id
        : createSSHKey(input.name, secrets)
    },
    onSuccess: async (id) => {
      await client.invalidateQueries({ queryKey: ["records"] })
      onClose()
      if (id) onMade(id)
    },
  })
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (save.isPending) return
    const cleanName = name.trim()
    const cleanValue = cleanSecretValue(value)
    if (state.what !== "replace" && !cleanName) return
    if ((state.what === "add" || state.what === "replace") && !cleanValue)
      return
    if (same && same.id !== secret?.id) return
    const problem =
      state.what === "replace" && variable
        ? weakSecret(variable, cleanValue)
        : undefined
    setWeak(problem && `${problem}.`)
    if (problem) return
    save.mutate({ name: cleanName, value: cleanValue })
  }
  const shared = {
    pending: save.isPending,
    // The list has the new secret before the dialog closes.
    error:
      same && same.id !== secret?.id && !save.isPending
        ? `You already have a secret called ${secretName(same)}. Choose another name.`
        : (weak ?? reason(save.error)),
    onSubmit: submit,
    onClose,
  }
  switch (state.what) {
    case "add":
      return (
        <FormDialog
          title="Add a secret"
          description="You can’t read the value here again after saving it."
          action="Save secret"
          {...shared}
        >
          <NameField
            value={name}
            onChange={setName}
            placeholder="GitHub token"
          />
          <ValueField
            id="secret-value"
            label="Value"
            value={value}
            onChange={setValue}
          />
        </FormDialog>
      )
    case "ssh":
      return (
        <FormDialog
          title="Make an SSH key"
          description="Substrate makes the key and keeps the private half. You get the public half to put on your machine or in GitHub."
          action="Make key"
          {...shared}
        >
          <NameField value={name} onChange={setName} placeholder="Deploy key" />
        </FormDialog>
      )
    case "replace":
      return (
        <FormDialog
          title={`Replace the value of ${secretName(state.secret)}`}
          description="Everything that uses this secret gets the new value from now on."
          action="Replace value"
          {...shared}
        >
          <ValueField
            id="secret-value"
            label="New value"
            value={value}
            onChange={setValue}
            autoFocus
          />
        </FormDialog>
      )
    case "rename":
      return (
        <FormDialog title="Rename secret" action="Rename" {...shared}>
          <NameField value={name} onChange={setName} />
        </FormDialog>
      )
  }
}
