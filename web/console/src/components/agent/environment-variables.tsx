/** The environment variables of one environment: a list of names, each with
 * plain text or one of the owner's saved secrets. */

import { useState } from "react"
import { useQueryClient } from "@tanstack/react-query"
import { PlusIcon, XIcon } from "lucide-react"

import { SectionHead } from "@/components/identity/section-head"
import { SecretPicker } from "@/components/secrets/secret-picker"
import { Button } from "@/components/ui/button"
import { Callout } from "@/components/ui/callout"
import { Input } from "@/components/ui/input"
import { Segmented } from "@/components/ui/segmented"
import { Spinner } from "@/components/ui/spinner"
import {
  settledVariables,
  useSavedSecrets,
  type SavedSecrets,
} from "@/hooks/use-saved-secrets"
import { useSecretMutation } from "@/hooks/use-secret-mutation"
import { splitKind } from "@/lib/api/http"
import { patchRecord } from "@/lib/api/records"
import { ApiError, type SubstrateRecord } from "@/lib/api/types"
import { ENVIRONMENT_KIND } from "@/lib/core-kinds"
import {
  refusedRow,
  variableProblems,
  variableRows,
  type VariableRow,
} from "@/lib/environment-variables"
import { NOTHING_TYPED } from "@/lib/secret-choice"
import type { CatalogWorker } from "@/lib/sandbox-catalog"

const quiet = "text-[13px] text-muted-foreground"

const VALUE_KINDS = [
  { value: "text", label: "Text" },
  { value: "secret", label: "Secret" },
] as const

function same(a: readonly VariableRow[], b: readonly VariableRow[]) {
  const shape = (rows: readonly VariableRow[]) =>
    JSON.stringify(
      rows.map((row) => [
        row.name,
        row.kind,
        row.kind === "text" ? row.text : row.secret,
      ])
    )
  return shape(a) === shape(b)
}

export function EnvironmentVariables({
  env,
  worker,
  needed,
}: {
  env: SubstrateRecord
  worker?: CatalogWorker
  /** The same list has to be saved again, which ties its secrets to where
   * they go now. */
  needed: boolean
}) {
  const client = useQueryClient()
  const saved = useSavedSecrets()
  // The version the edit began from, so that a change made elsewhere
  // meanwhile is refused and not undone.
  const [base, setBase] = useState(env)
  const [rows, setRows] = useState(() => variableRows(env))
  const [attempted, setAttempted] = useState(false)
  const changed = !same(rows, variableRows(base))
  const reset = (record: SubstrateRecord) => {
    setBase(record)
    setRows(variableRows(record))
    setAttempted(false)
  }
  if (env.version > base.version) {
    if (!changed) reset(env)
    // Something else of the environment moved, such as how it stands.
    else if (same(variableRows(env), variableRows(base))) setBase(env)
  }

  const change = (key: number, part: Partial<VariableRow>) =>
    setRows((held) =>
      held.map((row) => (row.key === key ? { ...row, ...part } : row))
    )

  const save = useSecretMutation({
    mutationKey: ["environment-variables", env.id],
    mutationFn: async (draft: VariableRow[]) => {
      const variables = await settledVariables(draft, saved, (key, secret) =>
        change(key, { secret })
      )
      const { authority, pkg, name } = splitKind(ENVIRONMENT_KIND)
      return patchRecord(authority, pkg, name, env.id, {
        ifVersion: base.version,
        properties: { variables: variables.length ? variables : null },
      })
    },
    onSuccess: async (record) => {
      reset(record)
      await client.invalidateQueries({ queryKey: ["records"] })
    },
  })

  const problems = attempted
    ? variableProblems(rows)
    : new Map<number | "", string>()
  const refused = save.error
    ? save.error instanceof ApiError && save.error.code === "conflict"
      ? "This environment changed meanwhile. Reload the page and try again."
      : save.error.message
    : undefined
  const about = refused ? refusedRow(rows, refused) : undefined
  // Without saved secrets a variable cannot hold one, and neither can its
  // server hold variables.
  if (!saved.supported && !rows.length) return null

  return (
    <section aria-labelledby="environment-variables">
      <SectionHead id="environment-variables" title="Variables" />
      <p className={quiet + " max-w-prose"}>
        Commands here get these as environment variables, so the agent can read
        them. Substrate takes secret values out of what it shows. A command with
        network access could still send one away.
      </p>
      {worker && !worker.variables && (
        <Callout tone="warn" className="mt-3">
          The worker of this environment is too old for variables. Update it,
          then refresh the tools of its connection. Until then, commands fail
          while the list below holds something.
        </Callout>
      )}
      <form
        autoComplete="off"
        className="mt-3"
        onSubmit={(event) => {
          event.preventDefault()
          if (save.isPending) return
          setAttempted(true)
          if (!variableProblems(rows).size) save.mutate(rows)
        }}
      >
        <fieldset disabled={save.isPending} className="min-w-0">
          <VariableList
            rows={rows}
            saved={saved}
            problem={(row) =>
              problems.get(row.key) ??
              (about?.key === row.key ? refused : undefined)
            }
            onChange={(update) => {
              if (save.error) save.reset()
              setRows(update)
            }}
          />
          {(problems.get("") ?? (refused && !about)) && (
            <Callout tone="bad" className="mt-3">
              {problems.get("") ?? refused}
            </Callout>
          )}
          {(changed || needed) && (
            <div className="mt-3 flex justify-end gap-2">
              {changed && (
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    save.reset()
                    reset(env)
                  }}
                >
                  Undo changes
                </Button>
              )}
              <Button
                type="submit"
                size="sm"
                variant={changed ? "default" : "outline"}
              >
                {save.isPending && <Spinner className="size-3" />}
                {changed ? "Save variables" : "Save as they are"}
              </Button>
            </div>
          )}
        </fieldset>
      </form>
    </section>
  )
}

/** The rows of a list of variables and the button that adds one. The form
 * around it saves them. */
export function VariableList({
  rows,
  saved,
  problem,
  onChange,
}: {
  rows: readonly VariableRow[]
  saved: SavedSecrets
  problem: (row: VariableRow) => string | undefined
  onChange: (update: (rows: VariableRow[]) => VariableRow[]) => void
}) {
  return (
    <>
      {rows.length > 0 && (
        <ul className="mb-3 divide-y rounded-surface border bg-background">
          {rows.map((row) => (
            <VariableFields
              key={row.key}
              row={row}
              saved={saved}
              problem={problem(row)}
              onChange={(part) =>
                onChange((held) =>
                  held.map((r) => (r.key === row.key ? { ...r, ...part } : r))
                )
              }
              onRemove={() =>
                onChange((held) => held.filter((r) => r.key !== row.key))
              }
            />
          ))}
        </ul>
      )}
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() =>
          onChange((held) => [
            ...held,
            {
              key: Math.max(-1, ...held.map((r) => r.key)) + 1,
              name: "",
              kind: "text",
              text: "",
              secret: NOTHING_TYPED,
            },
          ])
        }
      >
        <PlusIcon /> Add variable
      </Button>
    </>
  )
}

function VariableFields({
  row,
  saved,
  problem,
  onChange,
  onRemove,
}: {
  row: VariableRow
  saved: SavedSecrets
  problem?: string
  onChange: (part: Partial<VariableRow>) => void
  onRemove: () => void
}) {
  const id = `variable-${row.key}`
  const called = row.name || "this variable"
  return (
    <li className="space-y-2 px-3 py-3">
      <div className="flex flex-wrap items-start gap-2 sm:flex-nowrap">
        <Input
          aria-label="Name"
          placeholder="NAME"
          className="min-w-0 flex-1 basis-40 font-mono sm:max-w-60"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
          value={row.name}
          aria-invalid={!!problem || undefined}
          aria-describedby={problem ? `${id}-problem` : undefined}
          onChange={(event) => onChange({ name: event.target.value })}
        />
        <Button
          type="button"
          size="icon"
          variant="ghost"
          className="sm:order-last"
          aria-label={`Remove ${called}`}
          onClick={onRemove}
        >
          <XIcon />
        </Button>
        <Segmented
          label={`Value of ${called}`}
          value={row.kind}
          options={VALUE_KINDS}
          onChange={(kind) => onChange({ kind })}
        />
        <div className="min-w-0 flex-1 basis-full sm:basis-60">
          {row.kind === "text" ? (
            <Input
              aria-label={`Text of ${called}`}
              placeholder="Value"
              spellCheck={false}
              autoCapitalize="none"
              autoCorrect="off"
              value={row.text}
              onChange={(event) => onChange({ text: event.target.value })}
            />
          ) : (
            <SecretPicker
              id={`${id}-secret`}
              label={`Secret for ${called}`}
              hideLabel
              saved={saved}
              choice={row.secret}
              onChange={(secret) => onChange({ secret })}
              proposed={row.name}
              placeholder="Paste the value"
              mustSave
              lines
              accepts="any"
            />
          )}
        </div>
      </div>
      {problem && (
        <p
          id={`${id}-problem`}
          role="alert"
          className="text-[12.5px] text-destructive"
        >
          {problem}
        </p>
      )}
    </li>
  )
}
