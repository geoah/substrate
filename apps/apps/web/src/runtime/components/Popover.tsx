import * as intelligent from "@openuidev/intelligent-ui-library"
import { defineComponent } from "@openuidev/react-lang"
import { useLayoutEffect, useRef } from "react"
import type { z } from "zod/v4"
import type { ElementValue } from "./shared"

// The page library's own Popover, drawn as it draws it, under the same
// schema and description: a program and a prompt read the same. What is
// added is a name. The kit calls every trigger "Show details", so an icon
// that sorts and one that filters, side by side in a head, were both
// read out as that; here a trigger is named for what its panel holds.
const kit = intelligent.library.components.Popover
// The kit's own schema object, so the two cannot drift apart.
const schema = kit.props as z.ZodObject

/** What a panel's first control is called (a RadioGroup's "Sort by", a
 * Select's label), wherever in the panel it is laid out, or "" where
 * nothing in it has a label. */
function nameOf(content: unknown, depth = 0): string {
  if (depth > 6) return ""
  const all = Array.isArray(content) ? content.flat() : [content]
  for (const value of all) {
    const el = value as Partial<ElementValue> | null
    if (!el || typeof el !== "object" || el.type !== "element") continue
    const label = el.props?.label
    if (typeof label === "string" && label.trim() !== "") return label.trim()
    // A control in a Col or a Row is still the panel's.
    const inside = nameOf(el.props?.children, depth + 1)
    if (inside !== "") return inside
  }
  return ""
}

export const Popover = defineComponent({
  name: "Popover",
  props: schema,
  description: kit.description,
  component: function PopoverView(args) {
    const Kit = kit.component
    const frame = useRef<HTMLSpanElement>(null)
    const name = nameOf((args.props as { content?: unknown }).content)
    useLayoutEffect(() => {
      const trigger = frame.current?.querySelector<HTMLElement>(
        ".openui-intelligent-popover-trigger"
      )
      if (!trigger || name === "") return
      trigger.setAttribute("aria-label", name)
      trigger.title = name
    })
    return (
      // Around the kit's own without a box of its own (components.css),
      // so a trigger in a Row or an Island is laid out as before.
      <span ref={frame} className="sa-popover">
        <Kit {...args} />
      </span>
    )
  },
})
