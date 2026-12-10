import {
  defineComponent,
  reactive,
  useIsStreaming,
  useStateField,
} from "@openuidev/react-lang"
import { useId, useLayoutEffect, useRef, type KeyboardEvent } from "react"
import { z } from "zod/v4"
import { keyStep, reveal, textOf, useMore } from "./shared"

const ChipsSchema = z.object({
  value: reactive(z.string()),
  options: z.array(
    z.union([
      z.string(),
      z.object({
        value: z.string(),
        label: z.string(),
        count: z.union([z.number(), z.string()]).optional(),
      }),
    ])
  ),
})

interface Chip {
  value: string
  label: string
  count: string
}

/** One option as the row draws it. A model writes options loosely (a bare
 * string, a number for a value), so each comes out with a string value and
 * label, and one with neither is dropped. */
function chipOf(option: unknown): Chip | null {
  if (option == null) return null
  if (typeof option !== "object")
    return { value: textOf(option), label: textOf(option), count: "" }
  const o = option as { value?: unknown; label?: unknown; count?: unknown }
  const label = textOf(o.label ?? o.value)
  if (label === "") return null
  return { value: textOf(o.value ?? o.label), label, count: textOf(o.count) }
}

export const Chips = defineComponent({
  name: "Chips",
  props: ChipsSchema,
  description:
    'One row of choices for a filter over a list, which scrolls sideways and never wraps. Each may carry a count: Chips($status, [{value: "all", label: "All", count: all.count}]). value is a $variable holding the chosen value.',
  component: function ChipsView({ props, statementId }) {
    const id = useId()
    const field = useStateField(statementId || id, props.value)
    const streaming = useIsStreaming()
    const chips = (Array.isArray(props.options) ? props.options.flat() : [])
      .map(chipOf)
      .filter((c): c is Chip => c !== null)
    const chosen = textOf(field.value)
    const at = chips.findIndex((c) => c.value === chosen)
    const row = useRef<HTMLDivElement>(null)
    // The chosen one is in sight, wherever in the row it is: now, and
    // again once the page's own letters have arrived, which move every
    // chip after the first.
    useLayoutEffect(() => {
      const show = () => {
        const el = row.current
        const chip = el?.querySelectorAll<HTMLElement>('[role="radio"]')[at]
        if (el && chip) reveal(el, chip)
      }
      show()
      let live = true
      void document.fonts?.ready.then(() => live && show())
      return () => {
        live = false
      }
    }, [at, chips.length])
    useMore(row, chips.map((c) => c.label + c.count).join("\n"))
    // One choice of several is a group of radios: one stop for Tab, and
    // the arrows choose.
    const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
      const next = keyStep(e, Math.max(0, at), chips.length, true)
      const chip = chips[next]
      if (!chip || streaming) return
      e.preventDefault()
      field.setValue(chip.value)
      e.currentTarget
        .querySelectorAll<HTMLButtonElement>('[role="radio"]')
        [next]?.focus()
    }
    return (
      <div
        ref={row}
        className="sa-chips"
        role="radiogroup"
        aria-label="Filter"
        onKeyDown={onKeyDown}
      >
        {chips.map((chip, n) => (
          <button
            key={n}
            type="button"
            role="radio"
            aria-checked={n === at}
            tabIndex={n === Math.max(0, at) ? 0 : -1}
            className="sa-chip"
            disabled={streaming}
            onClick={() => field.setValue(chip.value)}
          >
            <span>{chip.label}</span>
            {chip.count !== "" && (
              <span className="sa-chip-count">{chip.count}</span>
            )}
          </button>
        ))}
      </div>
    )
  },
})
