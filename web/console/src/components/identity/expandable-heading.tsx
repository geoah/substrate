import { useEffect, useRef, useState, type ReactNode, type Ref } from "react"
import { ChevronDownIcon, ChevronUpIcon } from "lucide-react"

import { pageTitleClass } from "./page-title"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"

/** Renders a page or record heading clamped strictly to a single line by
 * default, with an expand/collapse control when the title contains line
 * breaks or overflows the available width. */
export function ExpandableHeading({
  text,
  size = "page",
  muted = false,
  className,
  trailing,
  buttonRef,
  editSlot,
  onEdit,
}: {
  text: string
  size?: "page" | "record"
  muted?: boolean
  className?: string
  trailing?: ReactNode
  buttonRef?: Ref<HTMLButtonElement>
  editSlot?: string
  onEdit?: () => void
}) {
  const [tracked, setTracked] = useState(text)
  const [expanded, setExpanded] = useState(false)
  const [measuredOverflow, setMeasuredOverflow] = useState(false)
  if (tracked !== text) {
    setTracked(text)
    setExpanded(false)
    setMeasuredOverflow(false)
  }

  const headingRef = useRef<HTMLHeadingElement>(null)
  const buttonTextRef = useRef<HTMLSpanElement>(null)
  const oneLine = text.replace(/\s+/g, " ").trim()
  const hasNewlines = /[\r\n]/.test(text)

  useEffect(() => {
    const el = onEdit ? buttonTextRef.current : headingRef.current
    if (!el || expanded || hasNewlines) return undefined
    const measure = () => {
      const next =
        el.clientWidth > 0
          ? el.scrollWidth > el.clientWidth + 1
          : oneLine.length > 100
      setMeasuredOverflow(next)
    }
    if (typeof ResizeObserver !== "undefined") {
      const observer = new ResizeObserver(measure)
      observer.observe(el)
      const frame = requestAnimationFrame(measure)
      return () => {
        observer.disconnect()
        cancelAnimationFrame(frame)
      }
    }
    const timer = setTimeout(measure, 0)
    return () => clearTimeout(timer)
  }, [oneLine, expanded, hasNewlines, onEdit])

  const overflows = hasNewlines || measuredOverflow

  if (expanded) {
    return (
      <div className={cn("min-w-0", className)}>
        <h1
          className={cn(
            pageTitleClass(size, false),
            "whitespace-pre-wrap",
            muted && "text-faint"
          )}
        >
          {onEdit ? (
            <button
              ref={buttonRef}
              type="button"
              data-slot={editSlot}
              onClick={onEdit}
              className="-mx-1 block w-[calc(100%+0.5rem)] cursor-text rounded-md px-1 text-left whitespace-pre-wrap outline-none hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring"
            >
              {text}
              <span className="sr-only">, edit</span>
            </button>
          ) : (
            <>
              {text}
              {trailing && (
                <span className="ml-2.5 inline-block align-middle">
                  {trailing}
                </span>
              )}
            </>
          )}
        </h1>
        <Button
          type="button"
          variant="ghost"
          size="xs"
          aria-expanded={true}
          aria-label="Collapse title"
          onClick={() => setExpanded(false)}
          className="mt-1 -ml-1.5 gap-1 text-muted-foreground hover:text-foreground"
        >
          <ChevronUpIcon className="size-3.5" />
          Show less
        </Button>
      </div>
    )
  }

  return (
    <div className={cn("flex min-w-0 items-center gap-1.5", className)}>
      <h1
        ref={onEdit ? undefined : headingRef}
        className={cn(
          pageTitleClass(size, true),
          "min-w-0 flex-1",
          muted && "text-faint"
        )}
        title={text}
      >
        {onEdit ? (
          <button
            ref={buttonRef}
            type="button"
            data-slot={editSlot}
            title={text}
            onClick={onEdit}
            className="-mx-1 block w-[calc(100%+0.5rem)] cursor-text truncate rounded-md px-1 text-left outline-none hover:bg-hover focus-visible:ring-2 focus-visible:ring-ring"
          >
            <span ref={buttonTextRef} className="block truncate">
              {oneLine}
            </span>
            <span className="sr-only">, edit</span>
          </button>
        ) : (
          oneLine
        )}
      </h1>
      {trailing && <span className="shrink-0">{trailing}</span>}
      {overflows && (
        <Button
          type="button"
          variant="ghost"
          size="xs"
          aria-expanded={false}
          aria-label="Show full title"
          title="Show full title"
          onClick={() => setExpanded(true)}
          className="shrink-0 gap-1 text-muted-foreground hover:text-foreground"
        >
          <ChevronDownIcon className="size-3.5" />
          <span className="hidden sm:inline">More</span>
        </Button>
      )}
    </div>
  )
}
