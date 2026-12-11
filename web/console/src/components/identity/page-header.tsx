/** Every page's head, in one of two layouts. `page`: the glyph beside the
 * title, the actions on the right. `record`: the glyph to the left of the
 * title and the actions to the right of it on one row, with the meta line and
 * description below — the head of a record, a merge, a change request and a
 * new record alike. Left-aligned; the breadcrumb is the shell's, never the
 * page's.
 *
 * On a phone (under 560px) the page layout's actions drop below the title,
 * so a long title keeps the full width and wraps between words; it breaks
 * inside a word only when one word alone is wider than the page. */

import type { ReactNode } from "react"

import { ExpandableHeading } from "./expandable-heading"
import { pageTitleClass } from "./page-title"
import { StageTag } from "@/components/nav/stage-tag"
import type { Stage } from "@/lib/stage"
import { cn } from "@/lib/utils"

export function PageHeader({
  title,
  heading,
  meta,
  description,
  actions,
  glyph,
  stage,
  size = "page",
  children,
  className,
}: {
  /** The words of the `h1`. */
  title?: ReactNode
  /** A heading the page draws itself, in place of the `h1` from `title`:
   * a title edited in place. It should use `pageTitleClass(size)`. */
  heading?: ReactNode
  /** One quiet line under the title: counts, who and when, a reference in
   * technical mode. */
  meta?: ReactNode
  /** A sentence or two about what the page holds. */
  description?: ReactNode
  actions?: ReactNode
  /** A `KindGlyph` (size lg) or another mark. */
  glyph?: ReactNode
  /** The place's release stage, as a pill after the title. */
  stage?: Stage
  /** `record` sets the glyph to the left of the larger title and actions to
   * the right. */
  size?: "page" | "record"
  /** What else belongs to the head, under the description: a callout. */
  children?: ReactNode
  className?: string
}) {
  const h1 =
    heading ??
    (typeof title === "string" ? (
      <ExpandableHeading
        text={title}
        size={size}
        trailing={
          stage && <StageTag stage={stage} className="leading-[18px]" />
        }
      />
    ) : (
      <h1 className={pageTitleClass(size)}>
        {title}
        {stage && (
          <StageTag
            stage={stage}
            className="ml-2.5 inline-block align-middle leading-[18px]"
          />
        )}
      </h1>
    ))
  const metaAndDescription = (
    <>
      {meta && (
        <div
          data-slot="page-meta"
          className={cn(
            "flex flex-wrap items-center gap-x-3.5 gap-y-1.5 text-[12.5px] text-faint",
            size === "record" ? "mt-2" : "mt-1.5"
          )}
        >
          {meta}
        </div>
      )}
      {description && (
        <p className="mt-1.5 max-w-[68ch] text-pretty text-muted-foreground">
          {description}
        </p>
      )}
    </>
  )
  const text = (
    <>
      {h1}
      {metaAndDescription}
    </>
  )
  const actionRow = actions && (
    <div data-slot="page-actions" className="flex flex-wrap items-center gap-2">
      {actions}
    </div>
  )

  if (size === "record") {
    return (
      <header
        data-slot="page-header"
        data-layout="record"
        className={cn("min-w-0", className)}
      >
        <div className="flex items-start gap-3">
          {glyph && <div className="shrink-0 pt-0.5 sm:pt-1">{glyph}</div>}
          <div className="min-w-0 flex-1">{h1}</div>
          {actionRow && <div className="shrink-0 pt-0.5">{actionRow}</div>}
        </div>
        {metaAndDescription}
        {children}
      </header>
    )
  }
  return (
    <header data-slot="page-header" data-layout="page" className={className}>
      <div className="flex flex-wrap items-start gap-x-3.5 gap-y-3 min-[560px]:flex-nowrap">
        {glyph && <div className="shrink-0 pt-0.5">{glyph}</div>}
        <div className="min-w-0 flex-1">{text}</div>
        {actions && (
          <div className="basis-full min-[560px]:shrink-0 min-[560px]:basis-auto">
            {actionRow}
          </div>
        )}
      </div>
      {children}
    </header>
  )
}
