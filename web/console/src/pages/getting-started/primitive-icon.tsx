import { Pill } from "@/components/identity/pill"
import { HUE_CLASSES } from "@/lib/kind-glyph"
import { cn } from "@/lib/utils"

import { marks, type Primitive } from "./primitives"

export function PrimitiveIcon({
  type,
  className,
}: {
  type: Primitive
  className?: string
}) {
  const { icon: Icon, hue } = marks[type]
  return (
    <span
      aria-hidden
      className={cn(
        "inline-grid size-8 shrink-0 place-items-center rounded-lg",
        HUE_CLASSES[hue].tile,
        className
      )}
    >
      <Icon className="size-4" />
    </span>
  )
}

export function PrimitivePills({
  id,
  topics,
}: {
  id: string
  topics: Primitive[]
}) {
  return (
    <span className="flex flex-wrap gap-1">
      <span id={id} hidden>
        {topics.map((type) => marks[type].label).join(", ")}
      </span>
      {topics.map((type) => {
        const { hue, label } = marks[type]
        return (
          <Pill
            key={type}
            tone="neutral"
            dot={false}
            className={HUE_CLASSES[hue].tile}
          >
            {label}
          </Pill>
        )
      })}
    </span>
  )
}
