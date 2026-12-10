import { defineComponent } from "@openuidev/react-lang"
import { createPortal } from "react-dom"
import { z } from "zod/v4"
import { children, filled, useAppRuntime } from "./shared"

const IslandSchema = z.object({
  children,
  float: z.enum(["bottom", "bottom-end"]).optional(),
})

export const Island = defineComponent({
  name: "Island",
  props: IslandSchema,
  description:
    'A capsule of glass around a few controls, as one group: Island([IconButton(...), IconButton(...)]). With float it stays in the window over what scrolls under it: "bottom-end" in the corner, for one round main action, "bottom" in the middle, for the actions or the total a long screen keeps in reach.',
  component: function IslandView({ props, renderNode }) {
    const { dock } = useAppRuntime()
    if (!filled(props.children)) return null
    const float =
      props.float === "bottom" || props.float === "bottom-end"
        ? props.float
        : undefined
    const island = (
      <div className="sa-island sa-glass" role="group" data-float={float}>
        {renderNode(props.children)}
      </div>
    )
    // Floating, it is drawn in the renderer's dock, wherever in the
    // program it was written. With no dock (inside a Dialog) it stays
    // where it is and holds to the bottom of what scrolls around it.
    return float && dock ? createPortal(island, dock) : island
  },
})
