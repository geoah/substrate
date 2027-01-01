import type { KindInfo } from "@/lib/api/types"
import { COLLECTION_VIEW_KIND } from "@/lib/collection-views"
import {
  columnProperties,
  filterableProperties,
  temporalProperties,
} from "@/lib/definition"
import { propertyLabel, titleBacking } from "@/lib/grid-values"
import { kindDeclarationPath } from "@/lib/record-view"
import { viewNameProblem } from "@/lib/saved-views"
import { columnIdOf, propertyColumnId } from "@/pages/kind-browse-columns"

export type ViewDraft = {
  collection: string
  name: string
  columns: string[]
  sort?: string
  filter?: string
}

/** A view names properties. A property shadowed by a system column can't
 * be addressed separately. The grid always shows the title first. */
export function viewFields(kind: KindInfo) {
  const backing = titleBacking(kind)
  const properties = columnProperties(kind).filter(
    (p) => columnIdOf(p.name) === propertyColumnId(p.name)
  )
  const title = properties.find((p) => p.name === backing)?.name ?? "title"
  const columns = [
    ...new Set([
      title,
      ...temporalProperties(kind),
      ...properties.map((p) => p.name),
      "updatedAt",
    ]),
  ]
  const sorts = columns
    .filter(
      (name) =>
        !properties.some((p) => p.name === name && (p.repeated || p.keyed))
    )
    .flatMap((name) => [name + ":asc", name + ":desc"])
  return { columns, sorts }
}

export function viewFilters(kind: KindInfo) {
  return filterableProperties(kind).flatMap((p) => {
    const label = propertyLabel(p.name)
    const flag = p.kind === "bool" && !p.keyed && !p.repeated
    return [true, false].map((value) => ({
      value: p.name + (value ? "-yes" : "-no"),
      label: flag
        ? `${label} is ${value ? "yes" : "no"}`
        : `${label} is ${value ? "set" : "missing"}`,
      where: { [p.name]: flag ? { eq: value } : { exists: value } },
    }))
  })
}

/** The editor and Moss can only choose the same named options. Only the
 * console constructs a query condition, never the model. */
export function viewProperties(kind: KindInfo, draft: ViewDraft) {
  const fields = viewFields(kind)
  const name = draft.name.trim()
  const problem = viewNameProblem(name, [])
  if (problem) throw new Error(problem)
  if (name.length > 80 || /[\p{Cc}\p{Bidi_Control}]/u.test(name))
    throw new Error("Give the view a short name on one line.")
  if (
    kind.identity !== draft.collection ||
    !draft.columns.length ||
    draft.columns.some((c) => !fields.columns.includes(c))
  )
    throw new Error("Choose columns from this collection.")
  const sort = draft.sort ?? "updatedAt:desc"
  if (!fields.sorts.includes(sort))
    throw new Error("Choose an available sort order.")
  const where = viewFilters(kind).find((f) => f.value === draft.filter)?.where
  if (draft.filter !== undefined && !where)
    throw new Error("Choose a filter from this collection.")
  return {
    appliesTo: { ref: kindDeclarationPath(kind.identity) },
    name,
    columns: [...new Set([fields.columns[0], ...draft.columns])],
    sort,
    ...(where && { where }),
  }
}

export function viewPlan(kind: KindInfo, draft: ViewDraft, id: string) {
  return {
    kind: COLLECTION_VIEW_KIND,
    metadata: { id, ifVersion: 0 },
    data: { properties: viewProperties(kind, draft) },
  }
}
