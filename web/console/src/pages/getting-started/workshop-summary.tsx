import type { KindInfo } from "@/lib/api/types"
import { propertyLabel } from "@/lib/grid-values"
import { displayPlural } from "@/lib/kind-names"

import { Example } from "./preview"
import type { Plan } from "./recipes"
import { viewFields, viewFilters } from "./view-fields"

/** Keep the proposed settings at hand while requesting a revision. Only
 * Review again opens the editable view or the server's apply preview. */
export function WorkshopSummary({
  plan,
  kind,
}: {
  plan: Plan
  kind?: KindInfo
}) {
  const { example, resultKind, watch, cleanup, tool, view } = plan
  if (example)
    return (
      <>
        <p>
          <code>{resultKind}</code> · {example.description}
        </p>
        <Example plan={plan} />
      </>
    )
  if (watch)
    return (
      <p>
        When a new or edited <strong>{propertyLabel(watch.property)}</strong>{" "}
        field in {displayPlural(watch.sourceKind)} contains “{watch.keyword}”,
        ignoring case, save a linked follow-up in <code>{resultKind}</code>.
      </p>
    )
  if (cleanup)
    return (
      <p>
        <code>{tool}</code> trims each line and drops empty lines.{" "}
        {cleanup.contains &&
          `Keep only lines containing “${cleanup.contains}”, ignoring case. `}
        {cleanup.unique ? "Remove exact duplicates." : "Keep duplicates."}{" "}
        {cleanup.sort
          ? "Sort alphabetically, ignoring case."
          : "Keep the original order."}
      </p>
    )
  if (view) {
    const columns = new Set(kind ? [viewFields(kind).columns[0]] : [])
    view.columns.forEach((column) => columns.add(column))
    const filter =
      view.filter && kind
        ? viewFilters(kind).find((f) => f.value === view.filter)?.label
        : undefined
    const [sort, direction] = (view.sort ?? "updatedAt:desc").split(":")
    return (
      <>
        <p>
          <strong>{view.name}</strong> in{" "}
          {displayPlural(kind ?? view.collection)}
        </p>
        <p>{[...columns].map(propertyLabel).join(", ")}</p>
        <p>
          {filter ?? view.filter ?? "All records"} · {propertyLabel(sort)},{" "}
          {direction === "asc" ? "ascending" : "descending"}
        </p>
      </>
    )
  }
  return null
}
