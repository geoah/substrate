import { defineComponent } from "@openuidev/react-lang"
import { z } from "zod/v4"
import { textOf } from "./shared"

const ProgressSchema = z.object({
  // A record that has not started holds null here, and draws an empty bar.
  value: z.number().nullable(),
  max: z.number().nullable().optional(),
  label: z.string().optional(),
})

export const Progress = defineComponent({
  name: "Progress",
  props: ProgressSchema,
  description:
    'How far along something is, as a bar: Progress(b.currentPage, b.pages, "Page " + b.currentPage). max is 100 when absent. label stands over the bar, with the share as a percentage beside it.',
  component: function ProgressView({ props }) {
    const value = typeof props.value === "number" ? props.value : 0
    const max = typeof props.max === "number" ? props.max : 100
    // With no whole to be a share of, the bar is empty and says no share.
    const known = max > 0 && Number.isFinite(max) && Number.isFinite(value)
    const share = known ? Math.min(1, Math.max(0, value / max)) : 0
    const label = textOf(props.label)
    const percent = `${Math.round(share * 100)}%`
    return (
      <div className="sa-progress">
        {label !== "" && (
          <div className="sa-progress-head">
            <span>{label}</span>
            {known && <span className="sa-progress-share">{percent}</span>}
          </div>
        )}
        <div
          className="sa-progress-track"
          role="progressbar"
          aria-label={label || "Progress"}
          aria-valuemin={0}
          aria-valuemax={known ? max : undefined}
          aria-valuenow={known ? Math.min(max, Math.max(0, value)) : undefined}
          aria-valuetext={known ? percent : undefined}
        >
          <div
            className="sa-progress-fill"
            style={{ inlineSize: `${share * 100}%` }}
          />
        </div>
      </div>
    )
  },
})
