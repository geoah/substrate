import { defineComponent } from "@openuidev/react-lang"
import { z } from "zod/v4"
import type { ReactNode } from "react"
import { children, filled, textOf } from "./shared"

const FactsSchema = z.object({
  items: z.array(
    z.object({
      label: z.string(),
      value: z
        .union([z.string(), z.number(), z.boolean(), children])
        .nullable()
        .optional(),
    })
  ),
})

/** A fact's value as a row shows it, or null for one with nothing to
 * show. A program passes every property of a record, so a value is
 * whatever a row holds: a yes or no, the row of a record it refers to
 * (shown by its title), or a reference nobody expanded, which has nothing
 * a person reads. */
function shown(
  value: unknown,
  renderNode: (value: unknown) => ReactNode
): ReactNode {
  if (!filled(value)) return null
  if (typeof value === "string" || typeof value === "number")
    return String(value)
  if (typeof value === "boolean") return value ? "Yes" : "No"
  if (Array.isArray(value)) {
    // A property that holds several values (tags) reads as a list.
    const all = value.flat()
    return all.every((v) => typeof v === "string" || typeof v === "number")
      ? all.join(", ")
      : renderNode(value)
  }
  const o = value as { type?: unknown; title?: unknown }
  if (o.type === "element") return renderNode(value)
  return typeof o.title === "string" && o.title !== "" ? o.title : null
}

export const Facts = defineComponent({
  name: "Facts",
  props: FactsSchema,
  description:
    'One record\'s facts as rows of a label and a value: Facts([{label: "Pages", value: b.pages}]). A row whose value is null or "" is left out, so pass every property. A value is text, a number, true or false, or components.',
  component: function FactsView({ props, renderNode }) {
    const rows = (Array.isArray(props.items) ? props.items : [])
      .map((item) => ({
        label: item ? textOf(item.label) : "",
        value: item ? shown(item.value, renderNode) : null,
      }))
      .filter((row) => row.value !== null)
    if (rows.length === 0) return null
    return (
      <dl className="sa-facts">
        {rows.map((row, n) => (
          <div key={n} className="sa-fact">
            <dt>{row.label}</dt>
            <dd>{row.value}</dd>
          </div>
        ))}
      </dl>
    )
  },
})
