/** Makes a value that one record holds a secret of the owner's own. The
 * server moves the value, so nobody types it again and none passes through
 * here. */

import { useState } from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"

import { FormDialog, NameField } from "@/components/secrets/secret-dialogs"
import { toast } from "@/components/ui/toast"
import { recordWriteReaches } from "@/lib/api/records"
import { moveSecret, secretsQueryOptions } from "@/lib/api/secrets"
import { SECRET_KIND } from "@/lib/api/settings"
import { ApiError, type SubstrateRecord } from "@/lib/api/types"
import {
  secretCalled,
  secretIdFor,
  secretName,
  takesMoves,
  type HeldValue,
} from "@/lib/secrets"

export function MoveSecretDialog({
  value,
  secrets,
  inForm = false,
  onClose,
}: {
  value: HeldValue
  /** The owner's own secrets. */
  secrets: SubstrateRecord[]
  /** It opens over a form, which starts again from the stored record. */
  inForm?: boolean
  onClose: () => void
}) {
  const client = useQueryClient()
  const [name, setName] = useState(value.proposed)
  const wanted = name.trim()
  // Two places often hold the same token. A name they already use means that
  // secret, and the server compares the values.
  const existing = secretCalled(wanted, secrets)
  const joins = !existing || takesMoves(existing)
  const move = useMutation({
    mutationFn: () =>
      moveSecret({
        kind: value.kind,
        record: value.id,
        property: value.property,
        header: value.header,
        ...(existing
          ? { id: existing.id }
          : {
              id: secretIdFor(
                wanted,
                secrets.map((secret) => secret.id)
              ),
              name: wanted,
            }),
      }),
    onSuccess: async (secret) => {
      await client.invalidateQueries({
        predicate: ({ queryKey }) =>
          queryKey[0] === "settings" ||
          recordWriteReaches(queryKey, value.kind, value.id) ||
          recordWriteReaches(queryKey, SECRET_KIND, secret.id),
      })
      onClose()
      toast.add({
        type: "success",
        title: `${value.label} now uses the secret ${secretName(secret)}.`,
      })
    },
    // Another secret may have the name by now.
    onError: () =>
      client.invalidateQueries({ queryKey: secretsQueryOptions.queryKey }),
  })
  function refused() {
    if (existing && !joins)
      return `You already have a secret called ${secretName(existing)}. Choose another name.`
    if (!(move.error instanceof ApiError)) return move.error?.message
    if (move.error.code === "conflict" && existing)
      return `${secretName(existing)} holds another value. Choose another name.`
    // The connection names the header, and only the server knows whether a
    // value was ever given for it.
    if (move.error.code === "validation" && value.header)
      return `No value is saved for ${value.header} yet. Type one in the connection’s settings.`
    return move.error.message
  }
  return (
    <FormDialog
      title="Save as a secret"
      description={`This moves the value to Secrets. ${value.label} keeps using it, and you don’t need to type it again.`}
      action="Save as a secret"
      pending={move.isPending}
      error={refused()}
      onSubmit={(event) => {
        event.preventDefault()
        if (wanted && joins && !move.isPending) move.mutate()
      }}
      onClose={onClose}
    >
      <NameField
        value={name}
        onChange={(next) => {
          setName(next)
          move.reset()
        }}
      />
      {existing && joins && move.isIdle && (
        <p className="text-[12.5px] text-muted-foreground">
          You have a secret with this name. If it holds the same value,{" "}
          {value.label} uses it from now on.
        </p>
      )}
      {value.sandbox && (
        <p className="text-[12.5px] text-muted-foreground">
          Do this when no agent works in this sandbox. Chats that have it open
          can’t go on, and their open work can’t be found again. Start a new
          chat afterwards.
        </p>
      )}
      {inForm && (
        <p className="text-[12.5px] text-muted-foreground">
          If you changed something else on this page, save that first.
        </p>
      )}
    </FormDialog>
  )
}
