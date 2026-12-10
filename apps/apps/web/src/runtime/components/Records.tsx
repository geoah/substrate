import { action, defineComponent, useIsStreaming } from "@openuidev/react-lang"
import { ChevronRight } from "lucide-react"
import type { ReactNode } from "react"
import { z } from "zod/v4"
import {
  children,
  elementsOf,
  filled,
  textOf,
  useRun,
  type ElementValue,
} from "./shared"

const RecordItemSchema = z.object({
  title: z.string(),
  subtitle: z.string().optional(),
  leading: children.optional(),
  // A number is drawn too (a count, a year), though a program is told
  // of text: the prompt both builders carry is capped.
  trailing: z.union([z.string(), children]).optional(),
  action: action().optional(),
})

export const RecordItem = defineComponent({
  name: "RecordItem",
  props: RecordItemSchema,
  description:
    "One record in Records: its title, a second line, what leads it (an Image or an Icon), what trails it (a date or an amount as text, or components: a Badge, an IconButton), and the action a tap elsewhere on it runs.",
  // Drawn by Records, which knows whether it is a row or a tile.
  component: () => null,
})

const RecordsSchema = z.object({
  items: z.array(RecordItem.ref),
  layout: z.enum(["list", "grid"]).optional(),
  columns: z.number().optional(),
})

function Item(props: {
  item: ElementValue
  grid: boolean
  disabled: boolean
  renderNode: (value: unknown) => ReactNode
}) {
  const { item, grid, renderNode } = props
  const run = useRun()
  const p = item.props
  const title = textOf(p.title)
  const subtitle = textOf(p.subtitle)
  const tappable = p.action != null
  const text = (
    <>
      <span className="sa-record-title">{title}</span>
      {subtitle !== "" && (
        <span className="sa-record-subtitle">{subtitle}</span>
      )}
    </>
  )
  // A row with an action is tapped anywhere on it, yet is not itself a
  // button: its words are, and the button's reach is stretched over the
  // row (components.css). So what a row trails with may be a button of
  // its own, which a button inside a button could not be.
  return (
    <li className="sa-record">
      <div
        className={
          tappable ? "sa-record-row sa-record-tappable" : "sa-record-row"
        }
      >
        {filled(p.leading) && (
          <span className="sa-record-leading">{renderNode(p.leading)}</span>
        )}
        {tappable ? (
          <button
            type="button"
            className="sa-record-text sa-record-tap"
            disabled={props.disabled}
            onClick={() => run(title, p.action)}
          >
            {text}
          </button>
        ) : (
          <span className="sa-record-text">{text}</span>
        )}
        {filled(p.trailing) && (
          <span className="sa-record-trailing">
            {typeof p.trailing === "string" || typeof p.trailing === "number"
              ? String(p.trailing)
              : renderNode(p.trailing)}
          </span>
        )}
        {tappable && !grid && (
          <ChevronRight className="sa-record-chevron" size={16} aria-hidden />
        )}
      </div>
    </li>
  )
}

export const Records = defineComponent({
  name: "Records",
  props: RecordsSchema,
  description:
    'A list of records, one RecordItem each. layout "grid" draws them as tiles, the leading picture over the text: a wall of covers or photos. columns is how many fit across a phone (3 by default); a wider screen fits more.',
  component: function RecordsView({ props, renderNode }) {
    const streaming = useIsStreaming()
    const items = elementsOf(props.items, "RecordItem")
    const grid = props.layout === "grid"
    const columns = Math.min(6, Math.max(2, Math.round(props.columns ?? 3)))
    return (
      <ul
        className={grid ? "sa-records sa-records-grid" : "sa-records"}
        style={
          grid
            ? ({
                "--sa-columns": String(columns),
                // The least a tile is drawn at. Up to three across, a
                // tile keeps room for the words under its picture, and a
                // narrow phone draws one fewer; asked for more across (a
                // wall of photos), a program gets them.
                "--sa-tile": `${columns <= 3 ? 92 : columns === 4 ? 72 : 56}px`,
              } as React.CSSProperties)
            : undefined
        }
      >
        {items.map((item, n) => (
          <Item
            key={n}
            item={item}
            grid={grid}
            disabled={streaming}
            renderNode={renderNode}
          />
        ))}
      </ul>
    )
  },
})
