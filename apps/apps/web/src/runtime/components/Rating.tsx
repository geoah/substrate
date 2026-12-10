import {
  action,
  defineComponent,
  reactive,
  useIsStreaming,
  useStateField,
} from "@openuidev/react-lang"
import { Star } from "lucide-react"
import { useId, type KeyboardEvent } from "react"
import { z } from "zod/v4"
import { keyStep, useRun } from "./shared"

const RatingSchema = z.object({
  value: reactive(z.number()),
  max: z.number().optional(),
  action: action().optional(),
})

export const Rating = defineComponent({
  name: "Rating",
  props: RatingSchema,
  description:
    "Stars, five unless max says otherwise. A number (b.rating) is shown. A $variable is set by a tap, a tap on its own star clearing it to 0, and action then runs: the Mutation that saves it.",
  component: function RatingView({ props, statementId }) {
    const id = useId()
    const field = useStateField(statementId || id, props.value)
    const run = useRun()
    const streaming = useIsStreaming()
    const max = Math.min(10, Math.max(1, Math.round(props.max ?? 5)))
    const value = typeof field.value === "number" ? field.value : 0
    const stars = Array.from({ length: max }, (_, n) => n + 1)
    if (!field.isReactive)
      return (
        <span
          className="sa-rating"
          role="img"
          aria-label={`${value} out of ${max}`}
        >
          {stars.map((n) => (
            <Star
              key={n}
              size={16}
              className={n <= value ? "sa-star sa-star-on" : "sa-star"}
              aria-hidden
            />
          ))}
        </span>
      )
    const set = (n: number) => {
      field.setValue(n)
      // The action reads the $variable, so it runs once the set has landed.
      if (props.action)
        setTimeout(
          () => run(n === 0 ? "No stars" : `${n} stars`, props.action),
          0
        )
    }
    // The star Tab stops on: the chosen one, or the first while none is.
    const stop = Math.min(max, Math.max(1, Math.round(value)))
    // The arrows choose, as in any group of radios, and with no star to
    // press for none, Backspace and Delete clear it.
    const onKeyDown = (e: KeyboardEvent<HTMLSpanElement>) => {
      if (streaming) return
      const clears = e.key === "Backspace" || e.key === "Delete"
      const next = clears ? 0 : keyStep(e, stop - 1, max, true) + 1
      if (!clears && next === 0) return
      e.preventDefault()
      set(next)
      e.currentTarget
        .querySelectorAll<HTMLButtonElement>('[role="radio"]')
        [Math.max(0, next - 1)]?.focus()
    }
    return (
      <span
        className="sa-rating"
        role="radiogroup"
        aria-label="Rating"
        onKeyDown={onKeyDown}
      >
        {stars.map((n) => (
          <button
            key={n}
            type="button"
            role="radio"
            aria-checked={n === value}
            aria-label={`${n} of ${max}`}
            tabIndex={n === stop ? 0 : -1}
            className="sa-star-button"
            disabled={streaming}
            onClick={() => set(n === value ? 0 : n)}
          >
            <Star
              size={22}
              className={n <= value ? "sa-star sa-star-on" : "sa-star"}
              aria-hidden
            />
          </button>
        ))}
      </span>
    )
  },
})
