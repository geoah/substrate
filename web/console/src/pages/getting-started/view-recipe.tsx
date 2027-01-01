import { useId, useState, type ReactNode } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { stringify } from "yaml"

import { PropertyChoice } from "@/components/record/property-choice"
import { Button, buttonVariants } from "@/components/ui/button"
import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { useUnits } from "@/hooks/use-units"
import { splitKind } from "@/lib/api/http"
import {
  putRecord,
  recordsQueryOptions,
  recordWriteReaches,
} from "@/lib/api/records"
import type { KindInfo, SubstrateRecord } from "@/lib/api/types"
import { collectionViewOf } from "@/lib/collection-views"
import { filterableProperties } from "@/lib/definition"
import { saveBrowsePrefs } from "@/lib/filters"
import { cellValue } from "@/lib/format"
import { propertyLabel } from "@/lib/grid-values"
import { displayPlural } from "@/lib/kind-names"
import { newViewId } from "@/lib/saved-views"
import { loadTablePrefs, saveTablePrefs } from "@/lib/table-prefs"
import {
  buildColumns,
  columnIdOf,
  columnValue,
} from "@/pages/kind-browse-columns"

import { Snippet } from "./preview"
import {
  viewFields,
  viewFilters,
  viewPlan,
  type ViewDraft,
} from "./view-fields"
export type { ViewDraft } from "./view-fields"

type ViewCallbacks = {
  setGuard?: (guard: "applying" | "idle") => void
  onApplied?: () => void
}

function sortLabel(sort: string) {
  const [name, direction] = sort.split(":")
  return `${propertyLabel(name)} · ${direction === "asc" ? "Ascending" : "Descending"}`
}

export function ViewRecipe({
  local,
  initial,
  ...callbacks
}: ViewCallbacks & {
  local: KindInfo[]
  initial?: ViewDraft
}) {
  const [collection, setCollection] = useState(
    initial?.collection ?? local[0]?.identity
  )
  const kind = local.find((k) => k.identity === collection)
  const id = useId()
  if (!local.length)
    return (
      <p>
        Create a collection first. A saved view changes how you see its records.
      </p>
    )
  const selector = (
    <Field>
      <FieldLabel htmlFor={id}>Your collection</FieldLabel>
      <PropertyChoice
        id={id}
        label="Your collection"
        value={kind?.identity ?? ""}
        choices={local.map((k) => ({
          value: k.identity,
          label: displayPlural(k),
          hint: k.identity,
        }))}
        onChange={setCollection}
      />
    </Field>
  )
  return (
    <div className="min-w-0 space-y-4 text-sm">
      <p>
        A saved view adds a tab to a collection. It keeps your columns, filter
        and sort order without changing the records.
      </p>
      {kind ? (
        <ViewEditor
          key={kind.identity}
          kind={kind}
          selector={selector}
          {...callbacks}
          initial={initial?.collection === collection ? initial : undefined}
        />
      ) : (
        <>
          {selector}
          <p role="alert">Choose an available collection.</p>
        </>
      )}
    </div>
  )
}

function ViewEditor({
  kind,
  initial,
  selector,
  ...callbacks
}: ViewCallbacks & {
  kind: KindInfo
  initial?: ViewDraft
  selector: ReactNode
}) {
  const id = useId()
  const fields = viewFields(kind)
  const [name, setName] = useState(initial?.name ?? "")
  const [columns, setColumns] = useState(() => [
    ...new Set([fields.columns[0], ...(initial?.columns ?? fields.columns)]),
  ])
  const [sort, setSort] = useState(initial?.sort ?? "updatedAt:desc")
  const [filter, setFilter] = useState(initial?.filter ?? "all")
  const [error, setError] = useState("")
  const [plan, setPlan] = useState<ReturnType<typeof viewPlan>>()
  const filters = viewFilters(kind)
  const choices = [{ value: "all", label: "All records" }, ...filters]
  if (plan)
    return (
      <ReviewView
        kind={kind}
        plan={plan}
        {...callbacks}
        filter={choices.find((c) => c.value === filter)?.label}
        back={() => setPlan(undefined)}
      />
    )
  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        try {
          setPlan(
            viewPlan(
              kind,
              {
                collection: kind.identity,
                name,
                columns,
                sort,
                filter: filter === "all" ? undefined : filter,
              },
              "recipe-" + newViewId([])
            )
          )
          setError("")
        } catch (err) {
          setError((err as Error).message)
        }
      }}
    >
      {selector}
      <Field>
        <FieldLabel htmlFor={id}>View name</FieldLabel>
        <Input
          id={id}
          required
          maxLength={80}
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder="Recent updates"
        />
      </Field>
      <fieldset>
        <legend className="mb-2 font-medium">Columns to show</legend>
        <div className="flex max-h-44 flex-wrap gap-x-5 gap-y-2 overflow-auto">
          {fields.columns.map((field, i) => (
            <label key={field} className="flex items-center gap-2">
              <input
                type="checkbox"
                className="size-4"
                disabled={i === 0}
                checked={columns.includes(field)}
                onChange={(e) =>
                  setColumns(
                    e.target.checked
                      ? [...columns, field]
                      : columns.filter((c) => c !== field)
                  )
                }
              />
              {propertyLabel(field)}
            </label>
          ))}
        </div>
      </fieldset>
      <Field>
        <FieldLabel htmlFor={id + "-filter"}>Show records</FieldLabel>
        <PropertyChoice
          id={id + "-filter"}
          label="Show records"
          choices={choices}
          value={filter}
          showValues={false}
          onChange={setFilter}
        />
      </Field>
      <Field>
        <FieldLabel htmlFor={id + "-sort"}>Sort by</FieldLabel>
        <PropertyChoice
          id={id + "-sort"}
          label="Sort by"
          choices={fields.sorts.map((s) => ({ value: s, label: sortLabel(s) }))}
          value={sort}
          onChange={setSort}
        />
      </Field>
      {error && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
      <Button type="submit" disabled={!name.trim()}>
        Review changes
      </Button>
    </form>
  )
}

function ReviewView({
  kind,
  plan,
  filter,
  back,
  setGuard,
  onApplied,
}: ViewCallbacks & {
  kind: KindInfo
  plan: ReturnType<typeof viewPlan>
  filter?: string
  back: () => void
}) {
  const client = useQueryClient()
  const units = useUnits()
  const { properties } = plan.data
  const { name, columns, sort, where } = properties
  const preview = useQuery({
    ...recordsQueryOptions({
      kinds: [kind.identity],
      first: 3,
      orderBy: sort,
      filter: where ? { properties: where } : undefined,
    }),
    placeholderData: undefined,
    retry: false,
  })
  const apply = useMutation({
    onMutate: () => setGuard?.("applying"),
    onSettled: () => setGuard?.("idle"),
    mutationFn: () => {
      const { authority, pkg, name } = splitKind(plan.kind)
      return putRecord(authority, pkg, name, plan.metadata.id, {
        ifVersion: plan.metadata.ifVersion,
        properties,
      })
    },
    onSuccess: (record) => {
      onApplied?.()
      return client.invalidateQueries({
        predicate: (q) =>
          recordWriteReaches(q.queryKey, record.kind, record.id),
      })
    },
  })

  // A collection opens its last picked tab at a bare address. Remember the
  // pick only on Open, preserving the reader’s column widths.
  function open(record: SubstrateRecord) {
    const view = collectionViewOf(
      record,
      kind.identity,
      filterableProperties(kind),
      {
        idOf: columnIdOf,
        all: buildColumns(units, kind, [kind]).map((c) => c.id!),
      }
    )
    saveBrowsePrefs(`${kind.authority}/${kind.package}`, kind.name, {
      view: view.id,
      sort: view.sort,
      filter: view.filter,
    })
    const key = "browse:" + kind.identity
    saveTablePrefs(key, {
      order: view.columns,
      hidden: view.hidden,
      sizing: loadTablePrefs(key)?.sizing,
    })
  }

  if (apply.isSuccess)
    return (
      <div className="space-y-3">
        <p role="status">
          Saved “{name}” as a tab in {displayPlural(kind)}.
        </p>
        <Link
          className={buttonVariants()}
          to="/data/$authority/$pkg/$name"
          params={splitKind(kind.identity)}
          onClick={() => open(apply.data)}
        >
          Open {name}
        </Link>
      </div>
    )

  return (
    <div className="min-w-0 space-y-4">
      <Tabs defaultValue="visual" className="gap-3">
        <TabsList aria-label="Review changes">
          <TabsTrigger value="visual">Preview</TabsTrigger>
          <TabsTrigger value="yaml">YAML & commands</TabsTrigger>
        </TabsList>
        <TabsContent value="visual" className="min-w-0 space-y-3">
          <p>
            <strong>{name}</strong> in {displayPlural(kind)} · {filter} ·{" "}
            {sortLabel(sort)}
          </p>
          <div className="overflow-auto rounded-lg border">
            <table className="w-full text-left text-sm">
              <caption className="sr-only">
                Up to three matching records
              </caption>
              <thead className="bg-panel text-muted-foreground">
                <tr>
                  {columns.map((c) => (
                    <th
                      key={c}
                      className="px-3 py-2 font-medium whitespace-nowrap"
                    >
                      {propertyLabel(c)}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody className="divide-y">
                {preview.data?.records.map((record) => (
                  <tr key={record.id}>
                    {columns.map((c, i) => (
                      <td key={c} className="max-w-52 truncate px-3 py-2">
                        {cellValue(
                          units,
                          columnValue(record, i === 0 ? "title" : columnIdOf(c))
                        ) || "—"}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {preview.isPending ? (
            <p role="status">Loading records…</p>
          ) : (
            preview.data && (
              <p className="text-muted-foreground">
                {preview.data.records.length
                  ? "Up to three matching records shown."
                  : "No matching records yet. New matches will appear here."}
              </p>
            )
          )}
        </TabsContent>
        <TabsContent value="yaml" className="min-w-0 space-y-3">
          <Snippet title="view.yaml" text={stringify(plan, { lineWidth: 0 })} />
          <Snippet title="CLI command" text="substratectl apply -f view.yaml" />
        </TabsContent>
      </Tabs>
      {(preview.error || apply.error) && (
        <p role="alert" className="text-destructive">
          {(preview.error ?? apply.error)?.message}
        </p>
      )}
      <div className="flex gap-2">
        <Button
          disabled={!preview.isSuccess || apply.isPending}
          onClick={() => apply.mutate()}
        >
          {apply.isPending ? "Applying…" : "Apply"}
        </Button>
        <Button variant="outline" disabled={apply.isPending} onClick={back}>
          Edit view
        </Button>
      </div>
    </div>
  )
}
