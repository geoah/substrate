import { defineComponent } from "@openuidev/react-lang"
import { CircleAlert, CircleCheck, Info, TriangleAlert } from "lucide-react"
import { z } from "zod/v4"
import { children, filled, Glyph } from "./shared"

const NoticeSchema = z.object({
  title: z.string(),
  text: z.string().optional(),
  tone: z.enum(["info", "success", "warning", "danger"]).optional(),
  children: children.optional(),
})

const ICON = {
  info: Info,
  success: CircleCheck,
  warning: TriangleAlert,
  danger: CircleAlert,
} as const

export const Notice = defineComponent({
  name: "Notice",
  props: NoticeSchema,
  description:
    "A message in a tinted box: a warning, a limit reached, something overdue. children are its buttons. Draw it only while it has something to say, never for a write that worked.",
  component: function NoticeView({ props, renderNode }) {
    const tone =
      props.tone && Object.hasOwn(ICON, props.tone) ? props.tone : "info"
    const Icon = ICON[tone]
    return (
      <div
        className={`sa-notice sa-notice-${tone}`}
        role={tone === "danger" ? "alert" : "status"}
      >
        <Icon className="sa-notice-icon" size={18} aria-hidden />
        <div className="sa-notice-text">
          <strong>{props.title}</strong>
          {props.text ? <span>{props.text}</span> : null}
          {filled(props.children) && (
            <div className="sa-notice-actions">
              {renderNode(props.children)}
            </div>
          )}
        </div>
      </div>
    )
  },
})

const EmptySchema = z.object({
  title: z.string(),
  text: z.string().optional(),
  icon: z.string().optional(),
  children: children.optional(),
})

export const Empty = defineComponent({
  name: "Empty",
  props: EmptySchema,
  description:
    "What a list shows in place of nothing: a lucide icon, a line saying there is nothing yet, a second line, and as children the button that adds the first one.",
  component: function EmptyView({ props, renderNode }) {
    return (
      <div className="sa-empty">
        {props.icon ? (
          <span className="sa-empty-icon">
            <Glyph name={props.icon} size={22} />
          </span>
        ) : null}
        <strong>{props.title}</strong>
        {props.text ? <span>{props.text}</span> : null}
        {filled(props.children) && (
          <div className="sa-empty-actions">{renderNode(props.children)}</div>
        )}
      </div>
    )
  },
})
