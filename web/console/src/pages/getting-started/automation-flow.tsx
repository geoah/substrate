import type { ReactNode } from "react"

import { propertyLabel } from "@/lib/grid-values"
import { displayPlural } from "@/lib/kind-names"

import { PrimitiveIcon } from "./primitive-icon"
import type { Plan } from "./recipes"

function Step({
  type,
  title,
  children,
}: {
  type: "trigger" | "function" | "record"
  title: ReactNode
  children: ReactNode
}) {
  return (
    <li className="flex gap-3">
      <div className="flex shrink-0 flex-col items-center">
        <PrimitiveIcon type={type} />
        {type !== "record" && (
          <span aria-hidden className="my-1 w-px flex-1 bg-border" />
        )}
      </div>
      <div className={type === "record" ? "min-w-0" : "min-w-0 pb-3"}>
        <div className="flex flex-wrap items-baseline gap-x-2">
          <span className="text-[13px] text-muted-foreground capitalize">
            {type}
          </span>
          <span className="min-w-0 font-medium">{title}</span>
        </div>
        <p className="text-[13px] leading-5 text-muted-foreground">
          {children}
        </p>
      </div>
    </li>
  )
}

/** Lesson reviews use the proposed collection label. A Moss revision also
 * keeps the full reference in view while the owner requests changes. */
export function AutomationFlow({
  watch,
  resultKind,
  target,
  history,
  mail,
  extractLinks,
}: {
  watch: NonNullable<Plan["watch"]>
  resultKind?: string
  target?: string
  history?: boolean
  mail?: boolean
  extractLinks?: boolean
}) {
  const field = propertyLabel(watch.property)
  const phrase = (
    <bdi className="font-medium text-foreground">“{watch.keyword.trim()}”</bdi>
  )
  return (
    <ol aria-label="Automation" className="min-w-0 text-sm wrap-anywhere">
      <Step
        type="trigger"
        title={`${displayPlural(watch.sourceKind)} · ${field}`}
      >
        {history ? (
          "New records or changes to this field."
        ) : mail ? (
          <>
            {extractLinks
              ? "New mail or edits to the subject or body."
              : "New mail or subject changes."}{" "}
            Match {phrase} as a whole phrase in the subject, ignoring case.
          </>
        ) : (
          <>New or edited values containing {phrase}, ignoring case.</>
        )}
      </Step>
      {history ? (
        <Step type="function" title="Capture the current value">
          Save the text, record version and a link to the original.
        </Step>
      ) : extractLinks ? (
        <Step type="function" title="Collect HTTPS links">
          Keep up to 10 distinct links without opening them.
        </Step>
      ) : (
        <Step
          type="function"
          title={mail ? "Save the subject" : "Save the matching text"}
        >
          Link the follow-up to the original {mail ? "email" : "record"}.
        </Step>
      )}
      <Step type="record" title={target ?? "Follow-ups"}>
        {history
          ? "Rapid edits may share a snapshot."
          : extractLinks
            ? "One linked entry per message with links."
            : mail
              ? "At most one follow-up per message."
              : "At most one follow-up per record."}
        {resultKind && (
          <>
            {" "}
            <code>{resultKind}</code>
          </>
        )}
      </Step>
    </ol>
  )
}
