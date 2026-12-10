import {
  tagSchemaId,
  useFormName,
  useTriggerAction,
} from "@openuidev/react-lang"
import { DynamicIcon, iconNames, type IconName } from "lucide-react/dynamic"
import { useLayoutEffect, type KeyboardEvent, type RefObject } from "react"
import { z } from "zod/v4"
export {
  AppRuntimeContext,
  useAppRuntime,
  type AppRuntime,
  type Refusals,
} from "./context"

/** A child slot: any component, or a list of them (from @Each). Tagged
 * `Node`, the name the page library's own slots print under, so a prompt
 * shows one word for both. */
export const node = z.any()
tagSchemaId(node, "Node")
export const children = z.array(node)

/** Runs an action prop, if there is one. `label` is what the event says
 * was pressed. */
export function useRun(): (label: string, plan: unknown) => void {
  const trigger = useTriggerAction()
  const formName = useFormName()
  return (label, plan) => {
    if (!plan) return
    void trigger(label, formName, plan)
  }
}

const known = new Set<string>(iconNames)

/** A lucide icon by its name; nothing for a name lucide lacks. */
export function Glyph(props: { name?: string; size?: number }) {
  const { name, size = 18 } = props
  if (!name || !known.has(name)) return null
  return (
    <DynamicIcon
      name={name as IconName}
      size={size}
      aria-hidden
      fallback={() => (
        <span style={{ width: size, height: size, display: "inline-block" }} />
      )}
    />
  )
}

/** A value as the text a person reads; "" for nothing. */
export function textOf(value: unknown): string {
  if (value == null) return ""
  if (typeof value === "string") return value
  if (typeof value === "number" || typeof value === "boolean")
    return String(value)
  return ""
}

/** An element as a parent reads one of its own sub-components. */
export interface ElementValue {
  type: "element"
  typeName: string
  props: Record<string, unknown>
}

export function elementsOf(value: unknown, typeName: string): ElementValue[] {
  const list = Array.isArray(value) ? value.flat() : []
  return list.filter(
    (v): v is ElementValue =>
      !!v &&
      typeof v === "object" &&
      (v as ElementValue).type === "element" &&
      (v as ElementValue).typeName === typeName
  )
}

/** Whether a slot holds anything to draw. */
export function filled(value: unknown): boolean {
  if (value == null || value === "") return false
  return !Array.isArray(value) || value.flat().some((v) => v != null)
}

/** Where a key moves the choice in a row of them, of which one is chosen:
 * an arrow to the next or the one before, round the ends and the other
 * way about where text runs right to left, Home and End to the ends. -1
 * for any other key. A row of radios also takes the arrows up and down. */
export function keyStep(
  e: KeyboardEvent<HTMLElement>,
  at: number,
  count: number,
  vertical = false
): number {
  if (count === 0) return -1
  if (e.key === "Home") return 0
  if (e.key === "End") return count - 1
  const rtl =
    typeof getComputedStyle === "function" &&
    getComputedStyle(e.currentTarget).direction === "rtl"
  const step =
    e.key === "ArrowRight"
      ? rtl
        ? -1
        : 1
      : e.key === "ArrowLeft"
        ? rtl
          ? 1
          : -1
        : vertical && e.key === "ArrowDown"
          ? 1
          : vertical && e.key === "ArrowUp"
            ? -1
            : 0
  return step ? (at + step + count) % count : -1
}

/** Scrolls a row sideways, and nothing else, until one of its items is
 * wholly in it, clear of the fade at an end that has more. An element's
 * own scrollIntoView would also move the page to a row that is off the
 * screen. Measured as drawn, so it holds whichever way the text runs. */
export function reveal(row: HTMLElement, item: HTMLElement): void {
  if (row.scrollWidth <= row.clientWidth) return
  const room = row.getBoundingClientRect()
  const box = item.getBoundingClientRect()
  if (box.left < room.left + FADE_PX)
    row.scrollLeft -= room.left + FADE_PX - box.left
  else if (box.right > room.right - FADE_PX)
    row.scrollLeft += box.right - (room.right - FADE_PX)
}

/** How far in from an end a row's fade reaches (components.css). */
const FADE_PX = 32

/** Says on a row that scrolls sideways which of its ends has more beyond
 * it, as data-more ("left", "right", "both"), and the stylesheet fades
 * that end: a choice the edge cuts through then reads as one of more to
 * come, and not as a label cut short. `changes` is whatever the row's
 * width depends on. */
export function useMore(
  ref: RefObject<HTMLElement | null>,
  changes: unknown
): void {
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const mark = () => {
      const hidden = el.scrollWidth - el.clientWidth
      // Counted from the left whichever way the text runs: a row of text
      // that runs right to left scrolls into negative numbers.
      const at = el.scrollLeft < 0 ? hidden + el.scrollLeft : el.scrollLeft
      const left = at > 1
      const right = hidden - at > 1
      const more = left && right ? "both" : left ? "left" : right ? "right" : ""
      if (more) el.dataset.more = more
      else delete el.dataset.more
    }
    mark()
    el.addEventListener("scroll", mark, { passive: true })
    const sized =
      typeof ResizeObserver === "undefined" ? null : new ResizeObserver(mark)
    sized?.observe(el)
    return () => {
      el.removeEventListener("scroll", mark)
      sized?.disconnect()
    }
  }, [ref, changes])
}
