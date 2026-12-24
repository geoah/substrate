/** Adds or edits one code repository, on a server that prepares
 * environments. */

import { useState } from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { Link, useNavigate } from "@tanstack/react-router"

import { RepositoryForm } from "@/components/machines/repository-fields"
import { SectionHead } from "@/components/identity/section-head"
import { Button, buttonVariants } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { ConfirmDialog } from "@/components/ui/confirm-dialog"
import { Spinner } from "@/components/ui/spinner"
import { splitKind } from "@/lib/api/http"
import { createRecord, patchRecord } from "@/lib/api/records"
import { deleteRecord } from "@/lib/api/sync"
import { ApiError, type SubstrateRecord } from "@/lib/api/types"
import { CODE_REPOSITORY_KIND } from "@/lib/core-kinds"
import { environmentSecrets, secretsWords } from "@/lib/machines"
import {
  changesCheckout,
  repositoryFields,
  repositoryProperties,
} from "@/lib/repository-form"
import { catalogLabel, machineOf, type Catalog } from "@/lib/sandbox-catalog"
import { listWords, refId } from "@/lib/tools"

function names(environments: SubstrateRecord[]): string {
  return listWords(environments.map(catalogLabel))
}

export function RepositoryEditor({
  row: opened,
  catalog,
}: {
  row?: SubstrateRecord
  catalog: Catalog
}) {
  const [row] = useState(opened)
  const client = useQueryClient()
  const navigate = useNavigate()
  const [fields, setFields] = useState(() => repositoryFields(row))
  const [removing, setRemoving] = useState(false)
  const users = row
    ? catalog.environments.filter(
        (env) => refId(env.properties.codeRepository) === row.id
      )
    : []
  const onMachines = users.filter((env) => machineOf(env, catalog))
  const byHand = users.filter((env) => !machineOf(env, catalog))
  const atStake = onMachines.filter((env) => environmentSecrets(env).length)
  const otherCode = !!row && changesCheckout(fields, row)
  const close = async () => {
    void navigate({ to: "/sandboxes/repositories", replace: true })
    await client.invalidateQueries({ queryKey: ["records"] })
  }
  const save = useMutation({
    mutationFn: async () => {
      const { authority, pkg, name } = splitKind(CODE_REPOSITORY_KIND)
      const properties = repositoryProperties(fields, row)
      if (row && !Object.keys(properties).length) return row
      return row
        ? patchRecord(authority, pkg, name, row.id, {
            properties,
            ifVersion: row.version,
          })
        : createRecord(authority, pkg, name, { properties })
    },
    onSuccess: async (made) => {
      if (row) return close()
      await client.invalidateQueries({ queryKey: ["records"] })
      void navigate({
        to: "/sandboxes/environments/new",
        search: { repository: made.id },
        replace: true,
      })
    },
  })
  const remove = useMutation({
    mutationFn: () => deleteRecord(row!),
    onSuccess: close,
  })
  return (
    <form
      className="mt-6 max-w-2xl min-w-0"
      onSubmit={(event) => {
        event.preventDefault()
        if (!save.isPending) save.mutate()
      }}
    >
      <fieldset disabled={save.isPending} className="min-w-0">
        <RepositoryForm
          id="repository"
          autoFocus={!row}
          fields={fields}
          onChange={(part) => setFields((held) => ({ ...held, ...part }))}
        />
      </fieldset>
      {users.length > 0 && (
        <p className="mt-5 text-[13px] text-muted-foreground">
          Used by {names(users)}.
          {onMachines.length > 0 &&
            ` A new command to set up or start makes ${names(onMachines)} ready anew.`}
        </p>
      )}
      {otherCode && users.length > 0 && (
        <Callout tone="warn" className="mt-3 space-y-2">
          {onMachines.length > 0 && (
            <p>
              Publish or close the open drafts in {names(onMachines)} before you
              save. With a draft open, the new code can’t be set up there. Chats
              that work there can’t go on after this change. New chats can.
            </p>
          )}
          {atStake.length > 0 && (
            <p>
              The secrets of {names(atStake)} were saved for the code as it is
              now. Open {atStake.length === 1 ? "its page" : "their pages"}{" "}
              after this change and save{" "}
              {secretsWords(atStake.map(environmentSecrets))} again. No commands
              run there before that.
            </p>
          )}
          {byHand.length > 0 && (
            <p>
              No agent can work in {names(byHand)} after this change until you
              edit {byHand.length === 1 ? "it" : "each of them"}, look at the
              settings and save.
            </p>
          )}
        </Callout>
      )}
      {save.error && (
        <Callout tone="bad" className="mt-5">
          {save.error instanceof ApiError && save.error.code === "conflict"
            ? "This repository changed meanwhile. Reload the page and try again."
            : save.error.message}
        </Callout>
      )}
      <div className="mt-6 flex flex-wrap justify-end gap-2 border-t pt-4">
        <Link
          className={buttonVariants({ variant: "outline" })}
          to="/sandboxes/repositories"
          replace
        >
          Cancel
        </Link>
        <Button type="submit" disabled={save.isPending}>
          {save.isPending && <Spinner className="size-3.5" />}
          {row ? "Save" : "Add repository"}
        </Button>
      </div>
      {row && (
        <>
          <SectionHead title="Remove" />
          {users.length ? (
            <p className="text-[13px] text-muted-foreground">
              Remove {names(users)} first. The code on GitHub is not touched.
            </p>
          ) : (
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="text-destructive"
              onClick={() => setRemoving(true)}
            >
              Remove repository
            </Button>
          )}
          <ConfirmDialog
            open={removing}
            title={`Remove ${catalogLabel(row)}?`}
            consequence="Substrate forgets the repository and its commands. The code on GitHub is not touched."
            confirm="Remove"
            destructive
            pending={remove.isPending}
            error={remove.error?.message}
            onConfirm={() => remove.mutate()}
            onClose={() => setRemoving(false)}
          />
        </>
      )}
    </form>
  )
}
