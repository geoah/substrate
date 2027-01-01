import type { KindInfo } from "@/lib/api/types"
import { propertyLabel } from "@/lib/grid-values"
import { displayPlural } from "@/lib/kind-names"

import { AutomationFlow } from "./automation-flow"
import { Example, FunctionPreview, PreviewTitle } from "./preview"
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
  const { example, resultKind, watch, cleanup, view } = plan
  if (example)
    return (
      <>
        <Example plan={plan} />
        <code className="block text-xs text-muted-foreground">
          {resultKind}
        </code>
      </>
    )
  if (watch) return <AutomationFlow watch={watch} resultKind={resultKind} />
  if (cleanup) return <FunctionPreview plan={plan} />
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
        <PreviewTitle
          type="view"
          title={view.name}
          detail={displayPlural(kind ?? view.collection)}
        />
        <p>{[...columns].map(propertyLabel).join(", ")}</p>
        <p className="text-[13px] text-muted-foreground">
          {filter ?? view.filter ?? "All records"} · {propertyLabel(sort)},{" "}
          {direction === "asc" ? "ascending" : "descending"}
        </p>
      </>
    )
  }
  return null
}
